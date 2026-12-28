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
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/mailgopher"
	"wiredeck/services/core-iam/internal/models"
	"wiredeck/services/core-iam/internal/password"
)

// User management (Platform Admin)

type InitialMembership struct {
	SiteID uuid.UUID
	Role   string
}

// UserSiteMembershipView describes a user's explicit site or sub-site role for Platform Admin listings.
type UserSiteMembershipView struct {
	SiteID         uuid.UUID
	SiteName       string
	SiteSlug       string
	Role           string
	ScopeType      string // "SITE" | "PORTAL"
	ParentSiteID   *uuid.UUID
	ParentSiteName string
}

// AdminUserView pairs a user record with their explicit site memberships.
// Platform Administrators implicitly act as Site Operators on all sites and never hold explicit rows.
type AdminUserView struct {
	User        models.User
	Memberships []UserSiteMembershipView
}

func validateInitialMemberships(isPlatformAdmin bool, memberships []InitialMembership) error {
	if isPlatformAdmin && len(memberships) > 0 {
		return api.NewValidationError("platform administrators already have operator access to all sites and cannot be assigned site roles")
	}
	seen := make(map[uuid.UUID]struct{}, len(memberships))
	for _, m := range memberships {
		if m.SiteID == uuid.Nil {
			return api.NewValidationError("siteId is required for each membership")
		}
		if m.Role != models.RoleSiteOperator && m.Role != models.RoleSiteMember {
			return api.ValidationErrorf("invalid site role %q", m.Role)
		}
		if _, dup := seen[m.SiteID]; dup {
			return api.NewValidationError("duplicate site assignment in memberships")
		}
		seen[m.SiteID] = struct{}{}
	}
	return nil
}

func (s *IAMService) GetUser(ctx context.Context, id uuid.UUID) (*models.User, error) {
	u := new(models.User)
	if err := s.db.NewSelect().Model(u).Where("id = ?", id).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return u, nil
}

func (s *IAMService) ListUsers(ctx context.Context) ([]models.User, error) {
	var users []models.User
	err := s.db.NewSelect().Model(&users).Order("created_at DESC").Scan(ctx)
	return users, err
}

// ListUsersWithMemberships returns all platform users along with their assigned sites and roles.
// Platform Administrators always have an empty membership list because they implicitly have access to all sites.
// Sub-site (portal) assignments are included when the user does not already hold direct membership on the parent site.
func (s *IAMService) ListUsersWithMemberships(ctx context.Context) ([]AdminUserView, error) {
	users, err := s.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	var allMemberships []models.SiteMembership
	if err := s.db.NewSelect().
		Model(&allMemberships).
		Relation("Site").
		Order("site.name ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	var allPortalMemberships []models.SitePortalMember
	if err := s.db.NewSelect().
		Model(&allPortalMemberships).
		Relation("Portal").
		Relation("Portal.Site").
		Order("portal.name ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	byUser := make(map[uuid.UUID][]UserSiteMembershipView, len(users))
	directSitesByUser := make(map[uuid.UUID]map[uuid.UUID]struct{}, len(users))
	for _, m := range allMemberships {
		if m.Site == nil {
			continue
		}
		if directSitesByUser[m.UserID] == nil {
			directSitesByUser[m.UserID] = make(map[uuid.UUID]struct{})
		}
		directSitesByUser[m.UserID][m.SiteID] = struct{}{}
		byUser[m.UserID] = append(byUser[m.UserID], UserSiteMembershipView{
			SiteID:    m.SiteID,
			SiteName:  m.Site.Name,
			SiteSlug:  m.Site.Slug,
			Role:      m.Role,
			ScopeType: "SITE",
		})
	}

	for _, pm := range allPortalMemberships {
		if pm.Portal == nil || pm.Portal.Site == nil {
			continue
		}
		if _, hasParent := directSitesByUser[pm.UserID][pm.Portal.SiteID]; hasParent {
			continue
		}
		parentID := pm.Portal.SiteID
		byUser[pm.UserID] = append(byUser[pm.UserID], UserSiteMembershipView{
			SiteID:         pm.Portal.ID,
			SiteName:       pm.Portal.Name,
			SiteSlug:       pm.Portal.Slug,
			Role:           models.RoleSiteMember,
			ScopeType:      "PORTAL",
			ParentSiteID:   &parentID,
			ParentSiteName: pm.Portal.Site.Name,
		})
	}

	out := make([]AdminUserView, len(users))
	for i, u := range users {
		var mems []UserSiteMembershipView
		if !u.IsPlatformAdmin {
			mems = byUser[u.ID]
		}
		if mems == nil {
			mems = []UserSiteMembershipView{}
		}
		out[i] = AdminUserView{
			User:        u,
			Memberships: mems,
		}
	}
	return out, nil
}

// GetUserMemberships returns the explicit site and sub-site memberships for a non-admin user.
// Sub-site memberships are included only when the user does not already have direct access on the parent site.
func (s *IAMService) GetUserMemberships(ctx context.Context, userID uuid.UUID, isPlatformAdmin bool) ([]UserSiteMembershipView, error) {
	if isPlatformAdmin {
		return []UserSiteMembershipView{}, nil
	}
	var memberships []models.SiteMembership
	if err := s.db.NewSelect().
		Model(&memberships).
		Relation("Site").
		Where("sm.user_id = ?", userID).
		Order("site.name ASC").
		Scan(ctx); err != nil {
		return nil, err
	}
	var portalMemberships []models.SitePortalMember
	if err := s.db.NewSelect().
		Model(&portalMemberships).
		Relation("Portal").
		Relation("Portal.Site").
		Where("spm.user_id = ?", userID).
		Order("portal.name ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	directSites := make(map[uuid.UUID]struct{}, len(memberships))
	out := make([]UserSiteMembershipView, 0, len(memberships)+len(portalMemberships))
	for _, m := range memberships {
		if m.Site == nil {
			continue
		}
		directSites[m.SiteID] = struct{}{}
		out = append(out, UserSiteMembershipView{
			SiteID:    m.SiteID,
			SiteName:  m.Site.Name,
			SiteSlug:  m.Site.Slug,
			Role:      m.Role,
			ScopeType: "SITE",
		})
	}
	for _, pm := range portalMemberships {
		if pm.Portal == nil || pm.Portal.Site == nil {
			continue
		}
		if _, hasParent := directSites[pm.Portal.SiteID]; hasParent {
			continue
		}
		parentID := pm.Portal.SiteID
		out = append(out, UserSiteMembershipView{
			SiteID:         pm.Portal.ID,
			SiteName:       pm.Portal.Name,
			SiteSlug:       pm.Portal.Slug,
			Role:           models.RoleSiteMember,
			ScopeType:      "PORTAL",
			ParentSiteID:   &parentID,
			ParentSiteName: pm.Portal.Site.Name,
		})
	}
	return out, nil
}

func (s *IAMService) CreateInvitedUser(ctx context.Context, email string, isPlatformAdmin bool, memberships []InitialMembership) (*models.User, bool, error) {
	normEmail := strings.ToLower(strings.TrimSpace(email))
	if normEmail == "" {
		return nil, false, api.NewValidationError("email is required")
	}
	if err := validateInitialMemberships(isPlatformAdmin, memberships); err != nil {
		return nil, false, err
	}
	raw, hash, err := wcrypto.GenerateToken(32)
	if err != nil {
		return nil, false, err
	}

	u := &models.User{
		ID:              uuid.New(),
		Email:           normEmail,
		Status:          models.UserStatusInvited,
		IsPlatformAdmin: isPlatformAdmin,
	}

	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if len(memberships) > 0 {
			siteIDs := make([]uuid.UUID, len(memberships))
			for i, m := range memberships {
				siteIDs[i] = m.SiteID
			}
			existingCount, err := tx.NewSelect().Model((*models.Site)(nil)).Where("id IN (?)", bun.List(siteIDs)).Count(ctx)
			if err != nil {
				return err
			}
			if existingCount != int64(len(siteIDs)) {
				return api.NewValidationError("one or more selected sites do not exist")
			}
		}
		if _, err := tx.NewInsert().Model(u).Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return ErrConflict
			}
			return err
		}
		for _, m := range memberships {
			sm := &models.SiteMembership{
				UserID: u.ID,
				SiteID: m.SiteID,
				Role:   m.Role,
			}
			if _, err := tx.NewInsert().Model(sm).Exec(ctx); err != nil {
				return err
			}
		}
		ut := &models.UserToken{
			UserID:    u.ID,
			Type:      models.TokenTypeInvite,
			TokenHash: hash,
			ExpiresAt: time.Now().UTC().Add(s.cfg.InviteTTL),
		}
		_, err := tx.NewInsert().Model(ut).Exec(ctx)
		return err
	})
	if err != nil {
		return nil, false, err
	}

	sent := s.sendInviteEmail(ctx, u.Email, raw)
	return u, sent, nil
}

func (s *IAMService) ResendInvite(ctx context.Context, userID uuid.UUID) (bool, error) {
	u, err := s.GetUser(ctx, userID)
	if err != nil {
		return false, err
	}
	if u.Status != models.UserStatusInvited {
		return false, fmt.Errorf("%w: user is already %s", ErrConflict, u.Status)
	}
	raw, hash, err := wcrypto.GenerateToken(32)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	ut := &models.UserToken{
		UserID:    u.ID,
		Type:      models.TokenTypeInvite,
		TokenHash: hash,
		ExpiresAt: now.Add(s.cfg.InviteTTL),
		CreatedAt: now,
	}
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewUpdate().Model((*models.User)(nil)).
			Set("updated_at = ?", now).
			Where("id = ? AND status = ?", u.ID, models.UserStatusInvited).
			Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("%w: user is no longer in INVITED state", ErrConflict)
		}
		_, err = tx.NewInsert().Model(ut).Exec(ctx)
		return err
	})
	if err != nil {
		return false, err
	}
	return s.sendInviteEmail(ctx, u.Email, raw), nil
}

// BuildInviteEmail builds the invitation email including link expiry and retention policy.
func (s *IAMService) BuildInviteEmail(rawToken string) mailgopher.Email {
	link := fmt.Sprintf("%s/accept-invite?token=%s", strings.TrimRight(s.cfg.PublicBaseURL, "/"), rawToken)
	inviteHours := int(s.cfg.InviteTTL / time.Hour)
	if inviteHours <= 0 {
		inviteHours = 48
	}
	retentionHours := int(s.cfg.InviteRetentionTTL / time.Hour)
	if retentionHours <= 0 {
		retentionHours = 168
	}
	return mailgopher.Email{
		Subject: "You are invited to WireDeck",
		Title:   "Welcome to WireDeck",
		Body:    fmt.Sprintf("An administrator has created an account for you. Open the link below within %d hours to set your password and activate your account.", inviteHours),
		Action:  "Activate account",
		URL:     link,
		Note:    fmt.Sprintf("This activation link expires after %d hours. If registration is not completed or a new invitation link is not resent within %d hours, your email address and pending invitation will be automatically deleted from the system.", inviteHours, retentionHours),
	}
}

func (s *IAMService) sendInviteEmail(ctx context.Context, email, rawToken string) bool {
	if err := s.mailer.Send(ctx, []string{email}, s.BuildInviteEmail(rawToken)); err != nil {
		slog.Warn("invite_email_failed", "email", email, "error", err)
		return false
	}
	return true
}

// PurgeExpiredInvites deletes INVITED users whose latest invitation (or initial invite) is older than InviteRetentionTTL (168h).
func (s *IAMService) PurgeExpiredInvites(ctx context.Context) (int, error) {
	return s.PurgeExpiredInvitesAt(ctx, time.Now().UTC())
}

// PurgeExpiredInvitesAt deletes unaccepted INVITED users older than InviteRetentionTTL relative to now.
func (s *IAMService) PurgeExpiredInvitesAt(ctx context.Context, now time.Time) (int, error) {
	if s.db == nil {
		return 0, nil
	}
	cutoff := now.UTC().Add(-s.cfg.InviteRetentionTTL)
	var purged []struct {
		ID    uuid.UUID `bun:"id"`
		Email string    `bun:"email"`
	}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		lastInvite := tx.NewSelect().
			Model((*models.UserToken)(nil)).
			ColumnExpr("MAX(ut.created_at)").
			Where("ut.user_id = u.id").
			Where("ut.type = ?", models.TokenTypeInvite)

		if err := tx.NewDelete().
			Model((*models.User)(nil)).
			Where("u.status = ?", models.UserStatusInvited).
			Where("COALESCE((?), u.created_at) <= ?", lastInvite, cutoff).
			Returning("id, email").
			Scan(ctx, &purged); err != nil {
			return err
		}
		for _, p := range purged {
			if err := enqueuePendingEmailScrubTx(ctx, tx, p.Email); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, p := range purged {
		s.invalidateUserCache(ctx, p.ID)
		s.flushPendingEmailScrub(ctx, p.Email)
		slog.Info("expired_invite_purged", "user_id", p.ID)
	}
	return len(purged), nil
}

// PurgeExpiredTokens prunes expired refresh tokens, refresh tokens revoked more than 7 days ago
// (retaining recent revocations for reuse-family detection), and expired/used user tokens older than 7 days.
func (s *IAMService) PurgeExpiredTokens(ctx context.Context) (int64, int64, error) {
	if s.db == nil {
		return 0, 0, nil
	}
	now := time.Now().UTC()
	revokedCutoff := now.Add(-7 * 24 * time.Hour)

	resRT, err := s.db.NewDelete().
		Model((*models.RefreshToken)(nil)).
		Where("expires_at < ? OR (revoked_at IS NOT NULL AND revoked_at < ?)", now, revokedCutoff).
		Exec(ctx)
	if err != nil {
		return 0, 0, err
	}
	rtDeleted, _ := resRT.RowsAffected()

	resUT, err := s.db.NewDelete().
		Model((*models.UserToken)(nil)).
		Where("expires_at < ? OR (used_at IS NOT NULL AND used_at < ?)", revokedCutoff, revokedCutoff).
		Exec(ctx)
	if err != nil {
		return rtDeleted, 0, err
	}
	utDeleted, _ := resUT.RowsAffected()
	return rtDeleted, utDeleted, nil
}

// DeleteOwnAccount permanently deletes the authenticated non-admin user's profile.
// Platform Administrators cannot self-delete. Deleting a Site Operator removes only their
// user record and memberships; sites remain intact for other Site Operators and Platform Admins.
func (s *IAMService) DeleteOwnAccount(ctx context.Context, userID uuid.UUID, currentPassword string) error {
	u, err := s.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	if u.IsPlatformAdmin {
		return fmt.Errorf("%w: platform administrators cannot delete their own profile", ErrForbidden)
	}
	if u.Status != models.UserStatusActive || u.PasswordHash == nil {
		return ErrUserDisabled
	}
	ok, verr := password.VerifyContext(ctx, currentPassword, *u.PasswordHash)
	if errors.Is(verr, password.ErrBusy) {
		return ErrTooManyRequests
	}
	if verr != nil || !ok {
		return ErrInvalidCurrentPassword
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewDelete().Model((*models.User)(nil)).
			Where("id = ? AND is_platform_admin = FALSE", userID).
			Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return enqueuePendingEmailScrubTx(ctx, tx, u.Email)
	}); err != nil {
		return err
	}
	s.invalidateUserCache(ctx, userID)
	s.notifyWebviewUserRevoked(ctx, userID)
	s.flushPendingEmailScrub(ctx, u.Email)
	slog.Info("user_self_deleted", "user_id", u.ID)
	return nil
}

func (s *IAMService) UpdateUser(ctx context.Context, userID uuid.UUID, status *string, isPlatformAdmin *bool) (*models.User, error) {
	u := new(models.User)
	var wasAdmin bool
	mayLoseActiveAdmin := (status != nil && *status != models.UserStatusActive) || (isPlatformAdmin != nil && !*isPlatformAdmin)

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// Lock active admins in deterministic ID order before locking the target row so concurrent
		// admin demotions/disables never deadlock and never leave zero active Platform Admins.
		if mayLoseActiveAdmin {
			if err := ensureAnotherActiveAdmin(ctx, tx, userID); err != nil {
				return err
			}
		}
		if err := tx.NewSelect().Model(u).Where("id = ?", userID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		wasAdmin = u.IsPlatformAdmin
		cols := []string{"updated_at"}
		if status != nil && *status != u.Status {
			if u.Status == models.UserStatusInvited {
				return fmt.Errorf("%w: invited user status cannot be changed until the invitation is accepted", ErrConflict)
			}
			if *status == models.UserStatusActive && u.PasswordHash == nil {
				return fmt.Errorf("%w: user cannot be activated without a password", ErrConflict)
			}
			u.Status = *status
			cols = append(cols, "status")
		}
		if isPlatformAdmin != nil {
			u.IsPlatformAdmin = *isPlatformAdmin
			cols = append(cols, "is_platform_admin")
		}
		u.UpdatedAt = time.Now().UTC()
		if _, err := tx.NewUpdate().Model(u).Column(cols...).WherePK().Exec(ctx); err != nil {
			return err
		}
		// Platform Administrators act as Site Operators on all sites and sub-sites implicitly and never hold explicit site roles.
		if !wasAdmin && u.IsPlatformAdmin {
			if _, err := tx.NewDelete().Model((*models.SiteMembership)(nil)).Where("user_id = ?", u.ID).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().Model((*models.SitePortalMember)(nil)).Where("user_id = ?", u.ID).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if u.Status == models.UserStatusDisabled || (wasAdmin && !u.IsPlatformAdmin) {
		_, _ = s.db.NewUpdate().Model((*models.RefreshToken)(nil)).
			Set("revoked_at = ?", time.Now().UTC()).
			Where("user_id = ? AND revoked_at IS NULL", u.ID).
			Exec(ctx)
	}
	s.invalidateUserCache(ctx, u.ID)
	if u.Status == models.UserStatusDisabled || (wasAdmin && !u.IsPlatformAdmin) {
		s.notifyWebviewUserRevoked(ctx, userID)
	}
	return u, nil
}

func (s *IAMService) DeleteUser(ctx context.Context, userID uuid.UUID) error {
	var deletedEmail string
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := ensureAnotherActiveAdmin(ctx, tx, userID); err != nil {
			return err
		}
		var deleted []models.User
		_, err := tx.NewDelete().Model((*models.User)(nil)).
			Where("id = ?", userID).
			Returning("email").
			Exec(ctx, &deleted)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if len(deleted) == 0 {
			return ErrNotFound
		}
		deletedEmail = deleted[0].Email
		return enqueuePendingEmailScrubTx(ctx, tx, deletedEmail)
	})
	if err != nil {
		return err
	}
	s.invalidateUserCache(ctx, userID)
	s.notifyWebviewUserRevoked(ctx, userID)
	s.flushPendingEmailScrub(ctx, deletedEmail)
	return nil
}

// errLastActiveAdmin keeps the platform from being left without anyone who can reach the admin console.
var errLastActiveAdmin = fmt.Errorf("%w: at least one active platform administrator must remain", ErrConflict)

// ensureAnotherActiveAdmin fails unless an active Platform Admin other than userID exists. It locks every active
// admin row, so concurrent demotions/deletions of the last admins serialize: the later transaction re-reads the
// locked rows after the earlier one commits and sees its change. Non-admin targets pass trivially (the caller
// only needs this when userID may be an active admin, but the check is harmless otherwise).
func ensureAnotherActiveAdmin(ctx context.Context, tx bun.Tx, userID uuid.UUID) error {
	var ids []uuid.UUID
	if err := tx.NewSelect().Model((*models.User)(nil)).Column("id").
		Where("is_platform_admin = TRUE AND status = ?", models.UserStatusActive).
		Order("id ASC").
		For("UPDATE").
		Scan(ctx, &ids); err != nil {
		return err
	}
	targetIsAdmin := false
	for _, id := range ids {
		if id != userID {
			return nil
		}
		targetIsAdmin = true
	}
	if !targetIsAdmin {
		return nil
	}
	return errLastActiveAdmin
}

func enqueuePendingEmailScrubTx(ctx context.Context, tx bun.Tx, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil
	}
	_, err := tx.NewInsert().Model(&models.PendingEmailScrub{Email: email}).
		On("CONFLICT (email) DO NOTHING").
		Exec(ctx)
	return err
}

// flushPendingEmailScrub attempts an immediate scrub using a detached context so client disconnects
// cannot cancel delivery. On success, the durable pending row is deleted; otherwise ProcessPendingEmailScrubs retries it.
func (s *IAMService) flushPendingEmailScrub(ctx context.Context, email string) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || s.webview == nil || s.webview.BaseURL == "" {
		return
	}
	nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := s.webview.DoJSON(nctx, http.MethodPost, "/internal/users/scrub-email", internalclient.ScrubUserEmailRequest{
		Email: email,
	}, nil); err != nil {
		slog.Warn("downstream_user_email_scrub_deferred", "error", err)
		return
	}
	if s.db != nil {
		dctx, dcancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer dcancel()
		if _, err := s.db.NewDelete().Model((*models.PendingEmailScrub)(nil)).Where("email = ?", email).Exec(dctx); err != nil {
			slog.Warn("delete_pending_email_scrub_failed", "error", err)
		}
	}
}

// ProcessPendingEmailScrubs retries any queued deleted-user email scrubs that previously failed
// while webview-engine was unreachable.
func (s *IAMService) ProcessPendingEmailScrubs(ctx context.Context) (int, error) {
	if s.db == nil || s.webview == nil || s.webview.BaseURL == "" {
		return 0, nil
	}
	var rows []models.PendingEmailScrub
	if err := s.db.NewSelect().Model(&rows).Order("created_at ASC").Limit(200).Scan(ctx); err != nil {
		return 0, err
	}
	completed := 0
	for _, row := range rows {
		nctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err := s.webview.DoJSON(nctx, http.MethodPost, "/internal/users/scrub-email", internalclient.ScrubUserEmailRequest{
			Email: row.Email,
		}, nil)
		cancel()
		if err != nil {
			slog.Warn("retry_pending_email_scrub_failed", "error", err)
			continue
		}
		if _, err := s.db.NewDelete().Model((*models.PendingEmailScrub)(nil)).Where("email = ?", row.Email).Exec(ctx); err != nil {
			slog.Warn("delete_pending_email_scrub_failed", "error", err)
			continue
		}
		completed++
	}
	return completed, nil
}
