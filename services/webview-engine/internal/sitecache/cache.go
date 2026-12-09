package sitecache

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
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
	limits    map[uuid.UUID]internalclient.SiteLimits
	authz     map[string]authzEntry
	userSites map[uuid.UUID]userSitesEntry
	authzTTL  time.Duration
	onChange  func(siteID uuid.UUID, prev, cur internalclient.SiteRuntimeState)
}

func New(coreIAM *internalclient.HTTPClient, onChange func(uuid.UUID, internalclient.SiteRuntimeState, internalclient.SiteRuntimeState)) *Cache {
	return &Cache{
		coreIAM:   coreIAM,
		states:    make(map[uuid.UUID]internalclient.SiteRuntimeState),
		limits:    make(map[uuid.UUID]internalclient.SiteLimits),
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
	nextLimits := make(map[uuid.UUID]internalclient.SiteLimits, len(list))
	for _, st := range list {
		next[st.SiteID] = st
		nextLimits[st.SiteID] = st.Limits
	}

	c.mu.Lock()
	prevMap := c.states
	c.states = next
	c.limits = nextLimits
	c.mu.Unlock()

	if c.onChange != nil {
		firstSync := len(prevMap) == 0
		for id, cur := range next {
			prev := prevMap[id]
			if firstSync || prev.IsActive != cur.IsActive || prev.WebviewEnabled != cur.WebviewEnabled || prev.Status != cur.Status {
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

// GetSiteLimits returns the most recent resource limits known for siteID.
func (c *Cache) GetSiteLimits(siteID uuid.UUID) internalclient.SiteLimits {
	if c == nil {
		return internalclient.SiteLimits{}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if lim, ok := c.limits[siteID]; ok {
		return lim
	}
	if st, ok := c.states[siteID]; ok {
		return st.Limits
	}
	return internalclient.SiteLimits{}
}

func (c *Cache) recordSiteLimits(siteID uuid.UUID, lim internalclient.SiteLimits) {
	if siteID == uuid.Nil {
		return
	}
	c.mu.Lock()
	c.limits[siteID] = lim
	if st, ok := c.states[siteID]; ok {
		st.Limits = lim
		c.states[siteID] = st
	}
	c.mu.Unlock()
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
			c.recordSiteLimits(resp.SiteID, resp.Limits)
			return &resp, nil
		}
	} else {
		key := siteID.String() + ":" + userID.String()
		c.mu.RLock()
		if e, ok := c.authz[key]; ok && time.Since(e.fetchedAt) < c.authzTTL {
			resp := e.resp
			c.mu.RUnlock()
			c.recordSiteLimits(resp.SiteID, resp.Limits)
			return &resp, nil
		}
		c.mu.RUnlock()
	}

	var resp internalclient.SiteAuthzResponse
	path := fmt.Sprintf("/internal/sites/%s/authz?user_id=%s", siteID.String(), userID.String())
	if _, err := c.coreIAM.DoJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	c.recordSiteLimits(resp.SiteID, resp.Limits)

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
func (c *Cache) GetRunnerAuth(ctx context.Context, siteID uuid.UUID) (string, string, error) {
	var resp internalclient.RunnerAuthResponse
	if _, err := c.coreIAM.DoJSON(ctx, http.MethodGet, "/internal/sites/"+siteID.String()+"/runner-auth", nil, &resp); err != nil {
		return "", "", fmt.Errorf("fetch runner auth: %w", err)
	}
	return resp.Address, resp.AuthToken, nil
}
