package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"

	"github.com/google/uuid"

	"wiredeck/pkg/valkey"
	"wiredeck/services/core-iam/internal/models"
)

func (s *IAMService) hydrateSitesRuntime(ctx context.Context, sites []*models.Site) {
	if len(sites) == 0 {
		return
	}
	var rtByKey map[string]valkey.RunnerRuntime
	if s.vk != nil {
		keys := make([]string, len(sites))
		for i, site := range sites {
			keys[i] = valkey.KeyRunnerRuntime(site.ID)
		}
		if res, err := valkey.MGetJSON[valkey.RunnerRuntime](ctx, s.vk, keys); err == nil {
			rtByKey = res
		} else {
			slog.Warn("valkey_mget_site_runtime_failed", "error", err)
		}
	}
	for _, site := range sites {
		if !site.IsActive {
			site.Status = "OFFLINE"
			site.HandshakeState = "UNSPECIFIED"
			site.LastHandshakeAt = nil
			continue
		}
		if rt, ok := rtByKey[valkey.KeyRunnerRuntime(site.ID)]; ok {
			if rt.Status != "" {
				site.Status = rt.Status
			} else {
				site.Status = "UNKNOWN"
			}
			if rt.HandshakeState != "" {
				site.HandshakeState = rt.HandshakeState
			} else {
				site.HandshakeState = "UNSPECIFIED"
			}
			site.LastHandshakeAt = rt.LastHandshakeAt
		} else {
			site.Status = "UNKNOWN"
			site.HandshakeState = "UNSPECIFIED"
			site.LastHandshakeAt = nil
		}
	}
}

func (s *IAMService) hydrateSiteRuntime(ctx context.Context, site *models.Site) {
	if site == nil {
		return
	}
	s.hydrateSitesRuntime(ctx, []*models.Site{site})
}

func (s *IAMService) childPortalIDs(ctx context.Context, siteID uuid.UUID) []uuid.UUID {
	if s.db == nil {
		return nil
	}
	var ids []uuid.UUID
	_ = s.db.NewSelect().
		Table("site_portals").
		Column("id").
		Where("site_id = ?", siteID).
		Scan(ctx, &ids)
	return ids
}

func (s *IAMService) invalidateSiteCache(ctx context.Context, siteID uuid.UUID, extraPortalIDs ...uuid.UUID) {
	if s.vk == nil {
		return
	}
	_ = s.vk.Del(ctx, valkey.KeySitesRuntime())
	_ = s.vk.DelByPrefix(ctx, valkey.PrefixAuthzSite(siteID))
	seen := make(map[uuid.UUID]struct{})
	for _, pid := range append(s.childPortalIDs(ctx, siteID), extraPortalIDs...) {
		if pid == uuid.Nil {
			continue
		}
		if _, dup := seen[pid]; !dup {
			seen[pid] = struct{}{}
			_ = s.vk.DelByPrefix(ctx, valkey.PrefixAuthzPortal(pid))
		}
	}
	_ = s.vk.DelByPrefix(ctx, valkey.PrefixUserSitesAll())
}

func (s *IAMService) invalidateMembershipCache(ctx context.Context, siteID, userID uuid.UUID) {
	if s.vk == nil {
		return
	}
	keys := []string{valkey.KeyAuthz(siteID, userID), valkey.KeyUserSites(userID)}
	for _, pid := range s.childPortalIDs(ctx, siteID) {
		keys = append(keys, valkey.KeyAuthz(pid, userID))
	}
	_ = s.vk.Del(ctx, keys...)
}

func (s *IAMService) invalidateUserCache(ctx context.Context, userID uuid.UUID) {
	if s.vk == nil {
		return
	}
	_ = s.vk.Del(ctx, valkey.KeyUserSites(userID), valkey.KeyUserState(userID))
	_ = s.vk.DelByPrefix(ctx, valkey.PrefixAuthzAll())
}

// ResolveLiveUserState returns the user's current status and platform-admin flag,
// backed by a short-lived Valkey cache invalidated on every UpdateUser/DeleteUser.
// Returns (nil, nil) only when s.db is nil (router-level unit tests without DB).
func (s *IAMService) ResolveLiveUserState(ctx context.Context, userID uuid.UUID) (*valkey.CachedUserState, error) {
	if s.db == nil {
		return nil, nil
	}
	if s.vk != nil {
		if cached, ok, err := valkey.GetJSON[valkey.CachedUserState](ctx, s.vk, valkey.KeyUserState(userID)); err == nil && ok {
			return &cached, nil
		}
	}
	var row struct {
		Status          string `bun:"status"`
		IsPlatformAdmin bool   `bun:"is_platform_admin"`
	}
	if err := s.db.NewSelect().
		Table("users").
		Column("status", "is_platform_admin").
		Where("id = ?", userID).
		Scan(ctx, &row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	state := &valkey.CachedUserState{
		Status:          row.Status,
		IsPlatformAdmin: row.IsPlatformAdmin,
	}
	if s.vk != nil {
		_ = s.vk.SetJSON(ctx, valkey.KeyUserState(userID), state, valkey.TTLUserStateCache)
	}
	return state, nil
}
