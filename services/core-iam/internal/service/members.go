package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
	"wiredeck/services/core-iam/internal/models"
)

func (s *IAMService) ListSiteMembers(ctx context.Context, siteID uuid.UUID) ([]models.SiteMembership, error) {
	if portal, err := s.findPortalByID(ctx, siteID); err == nil {
		var pms []models.SitePortalMember
		if err := s.db.NewSelect().
			Model(&pms).
			Relation("User").
			Where("spm.portal_id = ?", portal.ID).
			Order("spm.created_at ASC").
			Scan(ctx); err != nil {
			return nil, err
		}
		out := make([]models.SiteMembership, 0, len(pms))
		for _, pm := range pms {
			if pm.User != nil && pm.User.IsPlatformAdmin {
				continue
			}
			out = append(out, models.SiteMembership{
				ID:        pm.ID,
				SiteID:    portal.ID,
				UserID:    pm.UserID,
				Role:      models.RoleSiteMember,
				CreatedAt: pm.CreatedAt,
				User:      pm.User,
			})
		}
		return out, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	var members []models.SiteMembership
	err := s.db.NewSelect().
		Model(&members).
		Relation("User").
		Where("sm.site_id = ?", siteID).
		Where(`"user".is_platform_admin = FALSE`).
		Order("sm.created_at ASC").
		Scan(ctx)
	return members, err
}

func (s *IAMService) UpsertSiteMember(ctx context.Context, siteID, userID uuid.UUID, role string) (*models.SiteMembership, error) {
	if role != models.RoleSiteOperator && role != models.RoleSiteMember {
		return nil, api.ValidationErrorf("invalid site role %q", role)
	}
	u, err := s.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if u.IsPlatformAdmin {
		return nil, api.NewValidationError("platform administrators already have operator access to all sites and cannot be assigned site roles")
	}
	exists, err := s.db.NewSelect().Model((*models.Site)(nil)).Where("id = ?", siteID).Exists(ctx)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	var prevRole string
	_ = s.db.NewSelect().
		Table("site_memberships").
		Column("role").
		Where("site_id = ? AND user_id = ?", siteID, userID).
		Scan(ctx, &prevRole)

	sm := &models.SiteMembership{
		ID:     uuid.New(),
		SiteID: siteID,
		UserID: userID,
		Role:   role,
	}
	_, err = s.db.NewInsert().Model(sm).
		On("CONFLICT (user_id, site_id) DO UPDATE").
		Set("role = EXCLUDED.role").
		Returning("*").
		Exec(ctx)
	if err == nil {
		s.invalidateMembershipCache(ctx, siteID, userID)
		if prevRole == models.RoleSiteOperator && role != models.RoleSiteOperator {
			s.notifyWebviewMemberRemoved(ctx, siteID, userID)
		}
	}
	return sm, err
}

func (s *IAMService) RemoveSiteMember(ctx context.Context, siteID, userID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.SiteMembership)(nil)).
		Where("site_id = ? AND user_id = ?", siteID, userID).
		Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.invalidateMembershipCache(ctx, siteID, userID)
	s.notifyWebviewMemberRemoved(ctx, siteID, userID)
	return nil
}

// OperatorInviteSiteMember lets a Site Operator add an existing non-admin user
// OR invite a brand-new email directly to a site (or sub-site portal) with the SITE_MEMBER role only.
func (s *IAMService) OperatorInviteSiteMember(ctx context.Context, siteID uuid.UUID, email string) (*models.User, *models.SiteMembership, bool, bool, error) {
	if portal, err := s.findPortalByID(ctx, siteID); err == nil {
		mv, createdNew, inviteSent, err := s.InvitePortalMember(ctx, portal.SiteID, portal.ID, email)
		if err != nil {
			return nil, nil, false, false, err
		}
		u := &models.User{ID: mv.UserID, Email: mv.Email, Status: mv.Status}
		sm := &models.SiteMembership{SiteID: portal.ID, UserID: mv.UserID, Role: models.RoleSiteMember, CreatedAt: mv.CreatedAt}
		return u, sm, createdNew, inviteSent, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, nil, false, false, err
	}

	normEmail := strings.ToLower(strings.TrimSpace(email))
	if normEmail == "" {
		return nil, nil, false, false, api.NewValidationError("email is required")
	}
	existing := new(models.User)
	err := s.db.NewSelect().Model(existing).Where("email = ?", normEmail).Scan(ctx)

	if err == nil {
		if existing.IsPlatformAdmin {
			return nil, nil, false, false, api.NewValidationError("platform administrators already have operator access to all sites and cannot be added as site members")
		}
		// User already exists: ensure membership on site (never downgrade an existing SITE_OPERATOR).
		sm := new(models.SiteMembership)
		mErr := s.db.NewSelect().Model(sm).Where("site_id = ? AND user_id = ?", siteID, existing.ID).Scan(ctx)
		if mErr == nil {
			return existing, sm, false, false, nil
		}
		if !errors.Is(mErr, sql.ErrNoRows) {
			return nil, nil, false, false, mErr
		}
		sm = &models.SiteMembership{
			ID:     uuid.New(),
			SiteID: siteID,
			UserID: existing.ID,
			Role:   models.RoleSiteMember,
		}
		if _, err := s.db.NewInsert().Model(sm).Exec(ctx); err != nil {
			return nil, nil, false, false, err
		}
		s.invalidateMembershipCache(ctx, siteID, existing.ID)
		return existing, sm, false, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, false, false, err
	}

	// Brand-new email: create INVITED user + SITE_MEMBER membership + send invite email.
	u, sent, err := s.CreateInvitedUser(ctx, normEmail, false, []InitialMembership{
		{SiteID: siteID, Role: models.RoleSiteMember},
	})
	if err != nil {
		return nil, nil, false, false, err
	}
	s.invalidateMembershipCache(ctx, siteID, u.ID)
	sm := &models.SiteMembership{SiteID: siteID, UserID: u.ID, Role: models.RoleSiteMember}
	return u, sm, true, sent, nil
}

// OperatorRemoveSiteMember revokes a SITE_MEMBER's access to siteID (or sub-site portal) without deleting the user.
// Strictly limited to SITE_MEMBER rows; removing a SITE_OPERATOR happens only via the Platform Admin API.
func (s *IAMService) OperatorRemoveSiteMember(ctx context.Context, siteID, targetUserID uuid.UUID) error {
	if portal, err := s.findPortalByID(ctx, siteID); err == nil {
		return s.RemovePortalMember(ctx, portal.SiteID, portal.ID, targetUserID)
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}

	sm := new(models.SiteMembership)
	if err := s.db.NewSelect().Model(sm).Relation("User").Where("sm.site_id = ? AND sm.user_id = ?", siteID, targetUserID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if sm.Role != models.RoleSiteMember || (sm.User != nil && sm.User.IsPlatformAdmin) {
		return ErrForbidden
	}
	_, err := s.db.NewDelete().Model(sm).WherePK().Exec(ctx)
	if err == nil {
		s.invalidateMembershipCache(ctx, siteID, targetUserID)
		s.notifyWebviewMemberRemoved(ctx, siteID, targetUserID)
	}
	return err
}

// OperatorResendInvite resends the invitation email for an INVITED SITE_MEMBER of siteID (or sub-site portal).
// Strictly limited to non-admin SITE_MEMBER rows; resending invites for SITE_OPERATORs or admins
// happens via the Platform Admin API.
func (s *IAMService) OperatorResendInvite(ctx context.Context, siteID, targetUserID uuid.UUID) (bool, error) {
	if portal, err := s.findPortalByID(ctx, siteID); err == nil {
		return s.ResendPortalMemberInvite(ctx, portal.SiteID, portal.ID, targetUserID)
	} else if !errors.Is(err, ErrNotFound) {
		return false, err
	}

	sm := new(models.SiteMembership)
	if err := s.db.NewSelect().Model(sm).Relation("User").Where("sm.site_id = ? AND sm.user_id = ?", siteID, targetUserID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, err
	}
	if sm.Role != models.RoleSiteMember || (sm.User != nil && sm.User.IsPlatformAdmin) {
		return false, ErrForbidden
	}
	return s.ResendInvite(ctx, targetUserID)
}

func (s *IAMService) notifyWebviewMemberRemoved(ctx context.Context, siteID, userID uuid.UUID) {
	nctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	path := fmt.Sprintf("/internal/sites/%s/members/%s", siteID.String(), userID.String())
	for name, client := range map[string]*internalclient.HTTPClient{
		"webview-engine": s.webview,
		"webvnc-proxy":   s.webvnc,
	} {
		if client == nil || client.BaseURL == "" {
			continue
		}
		if _, err := client.DoJSON(nctx, http.MethodDelete, path, nil, nil); err != nil {
			slog.Warn("downstream_member_removed_hook_failed", "target", name, "site_id", siteID, "user_id", userID, "error", err)
		}
	}
}

func (s *IAMService) notifyWebviewUserRevoked(ctx context.Context, userID uuid.UUID) {
	nctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	path := fmt.Sprintf("/internal/users/%s", userID.String())
	for name, client := range map[string]*internalclient.HTTPClient{
		"webview-engine": s.webview,
		"webvnc-proxy":   s.webvnc,
	} {
		if client == nil || client.BaseURL == "" {
			continue
		}
		if _, err := client.DoJSON(nctx, http.MethodDelete, path, nil, nil); err != nil {
			slog.Warn("downstream_user_revoked_hook_failed", "target", name, "user_id", userID, "error", err)
		}
	}
}
