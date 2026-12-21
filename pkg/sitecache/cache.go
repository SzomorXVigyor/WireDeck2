// Package sitecache is the consumer-side cache of core-iam state shared by webview-engine and webvnc-proxy:
// periodic site runtime states (with an onChange hook), per-user site authz, user site lists and runner auth.
package sitecache

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
)

type authzEntry struct {
	resp      internalclient.SiteAuthzResponse
	fetchedAt time.Time
}

type userSitesEntry struct {
	resp      internalclient.UserSitesResponse
	fetchedAt time.Time
}

type Cache struct {
	coreIAM *internalclient.HTTPClient
	vk      *valkey.Client

	mu        sync.RWMutex
	states    map[uuid.UUID]internalclient.SiteRuntimeState
	authz     map[string]authzEntry
	userSites map[uuid.UUID]userSitesEntry
	authzTTL  time.Duration
	onChange  func(siteID uuid.UUID, prev, cur internalclient.SiteRuntimeState)
}

func New(coreIAM *internalclient.HTTPClient, onChange func(uuid.UUID, internalclient.SiteRuntimeState, internalclient.SiteRuntimeState)) *Cache {
	return &Cache{
		coreIAM:   coreIAM,
		states:    make(map[uuid.UUID]internalclient.SiteRuntimeState),
		authz:     make(map[string]authzEntry),
		userSites: make(map[uuid.UUID]userSitesEntry),
		authzTTL:  valkey.TTLAuthzCache,
		onChange:  onChange,
	}
}

// SetValkey enables shared Valkey caching with immediate invalidation from core-iam.
func (c *Cache) SetValkey(vk *valkey.Client) {
	c.vk = vk
}

func (c *Cache) SyncRuntimeStates(ctx context.Context) {
	var list []internalclient.SiteRuntimeState
	var got bool

	if c.vk != nil {
		if cached, ok, err := valkey.GetJSON[[]internalclient.SiteRuntimeState](ctx, c.vk, valkey.KeySitesRuntime()); err == nil && ok {
			list = cached
			got = true
		}
	}

	if !got {
		if c.coreIAM == nil || c.coreIAM.BaseURL == "" {
			return
		}
		if _, err := c.coreIAM.DoJSON(ctx, http.MethodGet, "/internal/sites/runtime-state", nil, &list); err != nil {
			slog.Warn("runtime_state_sync_failed", "error", err)
			return
		}
		if c.vk != nil {
			_ = c.vk.SetJSON(ctx, valkey.KeySitesRuntime(), list, valkey.TTLSitesRuntime)
		}
	}

	// Overlay freshest live runner statuses directly from Valkey so tunnel state changes propagate immediately.
	if c.vk != nil && len(list) > 0 {
		keys := make([]string, len(list))
		for i, st := range list {
			keys[i] = valkey.KeyRunnerRuntime(st.SiteID)
		}
		if rtMap, err := valkey.MGetJSON[valkey.RunnerRuntime](ctx, c.vk, keys); err == nil {
			for i := range list {
				if !list[i].IsActive {
					list[i].Status = "OFFLINE"
					continue
				}
				if rt, ok := rtMap[keys[i]]; ok && rt.Status != "" {
					list[i].Status = rt.Status
				}
			}
		}
	}

	next := make(map[uuid.UUID]internalclient.SiteRuntimeState, len(list))
	for _, st := range list {
		next[st.SiteID] = st
	}

	c.mu.Lock()
	prevMap := c.states
	c.states = next
	c.mu.Unlock()

	if c.onChange != nil {
		firstSync := len(prevMap) == 0
		for id, cur := range next {
			prev := prevMap[id]
			if firstSync || prev.IsActive != cur.IsActive || prev.WebviewEnabled != cur.WebviewEnabled ||
				prev.VncEnabled != cur.VncEnabled || prev.Status != cur.Status {
				c.onChange(id, prev, cur)
			}
		}
	}
}

func (c *Cache) GetRuntimeState(siteID uuid.UUID) (internalclient.SiteRuntimeState, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	st, ok := c.states[siteID]
	return st, ok
}

// GetSiteLimits returns the site's resource limits from the last runtime-state sync (empty if unknown).
func (c *Cache) GetSiteLimits(siteID uuid.UUID) internalclient.SiteLimits {
	lim, _ := c.GetSiteLimitsChecked(siteID)
	return lim
}

// GetSiteLimitsChecked returns the site's resource limits and whether the site was in the last sync.
// ponytail: limits only refresh with the runtime sync (15s tick + 30s Valkey TTL), so a change
// can take ~45s to apply; add versioned limits to the authz response if that ever matters.
func (c *Cache) GetSiteLimitsChecked(siteID uuid.UUID) (internalclient.SiteLimits, bool) {
	if c == nil {
		return internalclient.SiteLimits{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	st, ok := c.states[siteID]
	return st.Limits, ok
}

// AllSiteIDs returns a snapshot set of all site IDs known to core-iam from the last successful sync.
// Returns (nil, false) before the first successful sync or when no sites are cached.
func (c *Cache) AllSiteIDs() (map[uuid.UUID]struct{}, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.states) == 0 {
		return nil, false
	}
	out := make(map[uuid.UUID]struct{}, len(c.states))
	for id := range c.states {
		out[id] = struct{}{}
	}
	return out, true
}

func (c *Cache) SiteName(siteID uuid.UUID) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if st, ok := c.states[siteID]; ok && st.Name != "" {
		return st.Name
	}
	return siteID.String()[:8]
}

func (c *Cache) GetUserSites(ctx context.Context, userID uuid.UUID) (*internalclient.UserSitesResponse, error) {
	if c.vk != nil {
		if resp, ok, err := valkey.GetJSON[internalclient.UserSitesResponse](ctx, c.vk, valkey.KeyUserSites(userID)); err == nil && ok {
			return &resp, nil
		}
	} else {
		c.mu.RLock()
		if e, ok := c.userSites[userID]; ok && time.Since(e.fetchedAt) < valkey.TTLUserSitesCache {
			resp := e.resp
			c.mu.RUnlock()
			return &resp, nil
		}
		c.mu.RUnlock()
	}

	var resp internalclient.UserSitesResponse
	path := fmt.Sprintf("/internal/users/%s/sites", userID.String())
	if _, err := c.coreIAM.DoJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}

	if c.vk != nil {
		_ = c.vk.SetJSON(ctx, valkey.KeyUserSites(userID), resp, valkey.TTLUserSitesCache)
	} else {
		c.mu.Lock()
		c.userSites[userID] = userSitesEntry{resp: resp, fetchedAt: time.Now()}
		c.mu.Unlock()
	}
	return &resp, nil
}

func (c *Cache) CheckAuthz(ctx context.Context, siteID, userID uuid.UUID) (*internalclient.SiteAuthzResponse, error) {
	if c.vk != nil {
		if resp, ok, err := valkey.GetJSON[internalclient.SiteAuthzResponse](ctx, c.vk, valkey.KeyAuthz(siteID, userID)); err == nil && ok {
			return &resp, nil
		}
	} else {
		key := siteID.String() + ":" + userID.String()
		c.mu.RLock()
		if e, ok := c.authz[key]; ok && time.Since(e.fetchedAt) < c.authzTTL {
			resp := e.resp
			c.mu.RUnlock()
			return &resp, nil
		}
		c.mu.RUnlock()
	}

	var resp internalclient.SiteAuthzResponse
	path := fmt.Sprintf("/internal/sites/%s/authz?user_id=%s", siteID.String(), userID.String())
	statusCode, err := c.coreIAM.DoJSON(ctx, http.MethodGet, path, nil, &resp)
	if err != nil {
		if statusCode == http.StatusNotFound {
			return &internalclient.SiteAuthzResponse{Allowed: false}, nil
		}
		return nil, err
	}

	ttl := c.authzTTL
	if resp.ExpiresAt != nil {
		rem := time.Until(*resp.ExpiresAt)
		if rem <= 0 {
			ttl = time.Second
		} else if rem < ttl {
			ttl = rem
		}
	}
	if c.vk != nil {
		_ = c.vk.SetJSON(ctx, valkey.KeyAuthz(siteID, userID), resp, ttl)
	} else {
		key := siteID.String() + ":" + userID.String()
		c.mu.Lock()
		c.authz[key] = authzEntry{resp: resp, fetchedAt: time.Now()}
		c.mu.Unlock()
	}
	return &resp, nil
}

// GetRunnerAuth resolves the site runner's dial address and token through core-iam,
// which routes to whichever orchestrator node hosts the tunnel.
func (c *Cache) GetRunnerAuth(ctx context.Context, siteID uuid.UUID) (*internalclient.RunnerAuthResponse, error) {
	var resp internalclient.RunnerAuthResponse
	if _, err := c.coreIAM.DoJSON(ctx, http.MethodGet, "/internal/sites/"+siteID.String()+"/runner-auth", nil, &resp); err != nil {
		return nil, fmt.Errorf("fetch runner auth: %w", err)
	}
	return &resp, nil
}

// LookupUserEmails resolves a batch of user UUIDs to their current email addresses via core-iam.
// Results are intentionally not cached so account deletions immediately revoke PII across all views.
func (c *Cache) LookupUserEmails(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]string, error) {
	out := make(map[uuid.UUID]string)
	if c == nil || c.coreIAM == nil || len(userIDs) == 0 {
		return out, nil
	}
	seen := make(map[uuid.UUID]struct{}, len(userIDs))
	unique := make([]uuid.UUID, 0, len(userIDs))
	for _, id := range userIDs {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return out, nil
	}

	lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var resp internalclient.UserLookupResponse
	if _, err := c.coreIAM.DoJSON(lctx, http.MethodPost, "/internal/users/lookup", internalclient.UserLookupRequest{
		UserIDs: unique,
	}, &resp); err != nil {
		return out, err
	}
	for k, email := range resp.Emails {
		if id, err := uuid.Parse(k); err == nil && email != "" {
			out[id] = email
		}
	}
	return out, nil
}

// SearchUserIDsByEmail finds active user UUIDs in core-iam whose email matches query (case-insensitive substring).
func (c *Cache) SearchUserIDsByEmail(ctx context.Context, query string) ([]uuid.UUID, error) {
	query = strings.TrimSpace(query)
	if c == nil || c.coreIAM == nil || query == "" {
		return nil, nil
	}
	lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var resp internalclient.UserLookupResponse
	if _, err := c.coreIAM.DoJSON(lctx, http.MethodPost, "/internal/users/lookup", internalclient.UserLookupRequest{
		Query: query,
	}, &resp); err != nil {
		return nil, err
	}
	return resp.MatchingUserIDs, nil
}
