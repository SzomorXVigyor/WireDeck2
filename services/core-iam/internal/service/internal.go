package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
)

func escapeILIKE(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// InternalLookupUsers returns current email addresses for the requested user IDs and/or matching user IDs
// for a case-insensitive email substring query. Deleted users are omitted.
func (s *IAMService) InternalLookupUsers(ctx context.Context, userIDs []uuid.UUID, query string) (map[string]string, []uuid.UUID, error) {
	emails := make(map[string]string)
	if len(userIDs) > 0 {
		ids := userIDs
		if len(ids) > 500 {
			ids = ids[:500]
		}
		var users []models.User
		if err := s.db.NewSelect().Model(&users).
			Column("id", "email").
			Where("id IN (?)", bun.List(ids)).
			Scan(ctx); err != nil {
			return nil, nil, err
		}
		for _, u := range users {
			emails[u.ID.String()] = u.Email
		}
	}

	var matching []uuid.UUID
	if q := strings.TrimSpace(query); q != "" {
		var found []models.User
		if err := s.db.NewSelect().Model(&found).
			Column("id").
			Where("email ILIKE ? ESCAPE '\\'", "%"+escapeILIKE(q)+"%").
			Limit(200).
			Scan(ctx); err != nil {
			return nil, nil, err
		}
		matching = make([]uuid.UUID, len(found))
		for i, u := range found {
			matching[i] = u.ID
		}
	}

	return emails, matching, nil
}

func (s *IAMService) InternalDrainSite(ctx context.Context, siteID uuid.UUID) {
	drainCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for name, client := range map[string]*internalclient.HTTPClient{
		"webview-engine": s.webview,
		"webvnc-proxy":   s.webvnc,
	} {
		if client == nil || client.BaseURL == "" {
			continue
		}
		if _, err := client.DoJSON(drainCtx, http.MethodPost, "/internal/sites/"+siteID.String()+"/drain", nil, nil); err != nil {
			slog.Debug("main_drain_downstream_failed", "target", name, "site_id", siteID, "error", err)
		}
	}
}

func targetLanSubnetsForSite(site *models.Site) []string {
	if site.VPNMode == models.VPNModeManaged && len(site.WireguardMeta.LanSubnets) == 1 {
		if pfx, err := netip.ParsePrefix(strings.TrimSpace(site.WireguardMeta.LanSubnets[0])); err == nil && pfx.Addr().Is4() && pfx.Bits() == 16 {
			if restricted, err := wireguard.TargetDeviceSubnets(pfx); err == nil {
				return restricted
			}
		}
	}
	return site.WireguardMeta.LanSubnets
}

func (s *IAMService) InternalAuthz(ctx context.Context, siteID, userID uuid.UUID) (*internalclient.SiteAuthzResponse, error) {
	u, err := s.GetUser(ctx, userID)
	if err != nil || u.Status != models.UserStatusActive {
		return &internalclient.SiteAuthzResponse{Allowed: false}, nil
	}
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return s.portalAuthz(ctx, siteID, u)
		}
		return nil, err
	}
	s.hydrateSiteRuntime(ctx, site)

	role := ""
	allowed := false
	if u.IsPlatformAdmin {
		role = models.RoleSiteOperator
		allowed = true
	} else {
		m := new(models.SiteMembership)
		if err := s.db.NewSelect().Model(m).Where("site_id = ? AND user_id = ?", siteID, userID).Scan(ctx); err == nil {
			role = m.Role
			allowed = true
		}
	}

	var managedEndpoints []string
	if site.VPNMode == models.VPNModeManaged {
		var assignedIPs []string
		if err := s.db.NewSelect().
			Table("site_vpn_peers").
			Column("assigned_ip").
			Where("site_id = ? AND is_system = FALSE AND is_enabled = TRUE AND peer_type IN (?)",
				site.ID, bun.List([]string{wireguard.PeerTypeSite, wireguard.PeerTypeManagement})).
			Order("assigned_ip ASC").
			Scan(ctx, &assignedIPs); err != nil {
			return nil, err
		}
		managedEndpoints = make([]string, 0, len(assignedIPs))
		for _, raw := range assignedIPs {
			ipStr := strings.TrimSpace(raw)
			if i := strings.IndexByte(ipStr, '/'); i >= 0 {
				ipStr = ipStr[:i]
			}
			if addr, err := netip.ParseAddr(ipStr); err == nil {
				bits := 32
				if addr.Is6() {
					bits = 128
				}
				managedEndpoints = append(managedEndpoints, netip.PrefixFrom(addr, bits).String())
			}
		}
	}

	return &internalclient.SiteAuthzResponse{
		Allowed:          allowed,
		ScopeType:        "SITE",
		SiteID:           site.ID,
		TransportID:      site.ID,
		DisplayName:      site.Name,
		Role:             role,
		IsPlatformAdmin:  u.IsPlatformAdmin,
		IsActive:         site.IsActive,
		Status:           site.Status,
		VncEnabled:       site.VncEnabled,
		WebviewEnabled:   site.WebviewEnabled,
		VPNMode:          site.VPNMode,
		LanSubnets:       targetLanSubnetsForSite(site),
		ManagedEndpoints: managedEndpoints,
		Limits:           site.Limits,
	}, nil
}

func (s *IAMService) InternalRuntimeStates(ctx context.Context) ([]internalclient.SiteRuntimeState, error) {
	var sites []models.Site
	if err := s.db.NewSelect().Model(&sites).Scan(ctx); err != nil {
		return nil, err
	}
	ptrs := make([]*models.Site, len(sites))
	for i := range sites {
		ptrs[i] = &sites[i]
	}
	s.hydrateSitesRuntime(ctx, ptrs)

	out := make([]internalclient.SiteRuntimeState, len(sites))
	for i, site := range sites {
		sCopy := site
		out[i] = internalclient.SiteRuntimeState{
			SiteID:         site.ID,
			Name:           site.Name,
			IsActive:       site.IsActive,
			Status:         site.Status,
			VncEnabled:     site.VncEnabled,
			WebviewEnabled: site.WebviewEnabled,
			LanSubnets:     targetLanSubnetsForSite(&sCopy),
			Limits:         site.Limits,
		}
	}
	return out, nil
}

// InternalUserWebviewSites returns all site IDs the active user may view WebView/Alarms for.
func (s *IAMService) InternalUserWebviewSites(ctx context.Context, userID uuid.UUID) (*internalclient.UserSitesResponse, error) {
	u, err := s.GetUser(ctx, userID)
	if err != nil || u.Status != models.UserStatusActive {
		return &internalclient.UserSitesResponse{Active: false, SiteIDs: []uuid.UUID{}}, nil
	}
	var ids []uuid.UUID
	if u.IsPlatformAdmin {
		if err := s.db.NewSelect().
			Table("sites").
			Column("id").
			Where("webview_enabled = TRUE").
			Scan(ctx, &ids); err != nil {
			return nil, err
		}
	} else {
		if err := s.db.NewSelect().
			TableExpr("site_memberships AS sm").
			Join("JOIN sites AS s ON s.id = sm.site_id").
			Column("s.id").
			Where("sm.user_id = ? AND s.webview_enabled = TRUE", userID).
			Scan(ctx, &ids); err != nil {
			return nil, err
		}
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}

	var portalScopes []internalclient.UserPortalScope
	if !u.IsPlatformAdmin {
		parentSiteSet := make(map[uuid.UUID]struct{}, len(ids))
		for _, id := range ids {
			parentSiteSet[id] = struct{}{}
		}
		var pms []models.SitePortalMember
		if err := s.db.NewSelect().Model(&pms).
			Relation("Portal").
			Relation("Portal.Site").
			Where("spm.user_id = ?", userID).
			Scan(ctx); err != nil {
			return nil, err
		}
		for _, pm := range pms {
			if pm.Portal == nil || pm.Portal.Site == nil {
				continue
			}
			p := pm.Portal
			parent := p.Site
			if _, covered := parentSiteSet[parent.ID]; covered {
				continue
			}
			if !parent.IsActive || !p.IsActive || !parent.WebviewEnabled {
				continue
			}
			caps := normalizePortalCapabilities(p.Capabilities, parent)
			if !caps.Webview.Enabled {
				continue
			}
			_, cidrs, _ := s.loadPortalEndpoints(ctx, p.ID)
			portalScopes = append(portalScopes, internalclient.UserPortalScope{
				PortalID:             p.ID,
				SiteID:               parent.ID,
				DisplayName:          p.Name,
				WebviewEnabled:       caps.Webview.Enabled,
				AlarmsEnabled:        caps.Alarms.Enabled,
				AllowAcknowledge:     caps.Alarms.AllowAcknowledge,
				HideOperatorIdentity: caps.Alarms.HideOperatorIdentity,
				AllowedEndpoints:     cidrs,
			})
		}
	}

	return &internalclient.UserSitesResponse{
		Active:          true,
		IsPlatformAdmin: u.IsPlatformAdmin,
		SiteIDs:         ids,
		PortalScopes:    portalScopes,
	}, nil
}
