package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
)

const (
	siteDataTokenID = "site-data"
)

// defaultDeniedPorts blocks MikroTik RouterOS management ports on scoped SITE_DATA and PORTAL
// WireRelay tokens; privileged router-management services use the runner admin token instead.
var defaultDeniedPorts = wireguard.DefaultDeniedPorts()

type PortalEndpointInput struct {
	VPNPeerID *uuid.UUID `json:"vpnPeerId,omitempty"`
	CIDR      string     `json:"cidr,omitempty"`
	Label     string     `json:"label,omitempty"`
}

type PortalEndpointView struct {
	ID        uuid.UUID  `json:"id"`
	VPNPeerID *uuid.UUID `json:"vpnPeerId,omitempty"`
	CIDR      string     `json:"cidr"`
	Label     string     `json:"label"`
	CreatedAt time.Time  `json:"createdAt"`
}

type PortalMemberView struct {
	UserID    uuid.UUID `json:"userId"`
	Email     string    `json:"email"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

type PortalSummary struct {
	ID                   uuid.UUID                `json:"id"`
	SiteID               uuid.UUID                `json:"siteId"`
	ParentSiteName       string                   `json:"parentSiteName,omitempty"`
	ParentVPNMode        string                   `json:"parentVpnMode,omitempty"`
	ParentVncEnabled     bool                     `json:"parentVncEnabled"`
	ParentWebviewEnabled bool                     `json:"parentWebviewEnabled"`
	ParentLanSubnets     []string                 `json:"parentLanSubnets,omitempty"`
	Name                 string                   `json:"name"`
	Slug                 string                   `json:"slug"`
	Description          string                   `json:"description"`
	IsActive             bool                     `json:"isActive"`
	Status               string                   `json:"status"`
	VncEnabled           bool                     `json:"vncEnabled"`
	WebviewEnabled       bool                     `json:"webviewEnabled"`
	EndpointCount        int                      `json:"endpointCount"`
	MemberCount          int                      `json:"memberCount"`
	TokenStats           *valkey.RunnerTokenStats `json:"tokenStats,omitempty"`
	CreatedAt            time.Time                `json:"createdAt"`
	UpdatedAt            time.Time                `json:"updatedAt"`
}

type PortalDetail struct {
	PortalSummary
	Endpoints []PortalEndpointView `json:"endpoints"`
	Members   []PortalMemberView   `json:"members"`
	Warnings  []string             `json:"warnings,omitempty"`
}

type CreatePortalInput struct {
	Name           string
	Description    string
	VncEnabled     bool
	WebviewEnabled bool
	IsActive       *bool
}

type UpdatePortalInput struct {
	Name           *string
	Description    *string
	IsActive       *bool
	VncEnabled     *bool
	WebviewEnabled *bool
}

// capabilitiesFromFlags maps normal-site module flags (vncEnabled, webviewEnabled) to
// standard portal capabilities bounded by the parent physical site's enabled modules.
func capabilitiesFromFlags(vncEnabled, webviewEnabled bool, site *models.Site) internalclient.PortalCapabilities {
	maxLookbackDays := 365
	if site != nil {
		vncEnabled = vncEnabled && site.VncEnabled
		webviewEnabled = webviewEnabled && site.WebviewEnabled
		if site.Limits.MaxHistoryRetentionDays != nil && *site.Limits.MaxHistoryRetentionDays < maxLookbackDays {
			maxLookbackDays = *site.Limits.MaxHistoryRetentionDays
		}
	}
	return internalclient.PortalCapabilities{
		Vnc: internalclient.VncCapability{
			Enabled: vncEnabled,
		},
		Webview: internalclient.WebviewCapability{
			Enabled: webviewEnabled,
		},
		History: internalclient.HistoryCapability{
			Enabled:         webviewEnabled,
			MaxLookbackDays: maxLookbackDays,
			AllowCsvExport:  true,
		},
		Alarms: internalclient.AlarmsCapability{
			Enabled:              webviewEnabled,
			AllowAcknowledge:     true,
			HideOperatorIdentity: true,
		},
	}
}

// normalizePortalCapabilities derives effective normal-site module flags from stored JSON
// capabilities and clamps them against the parent physical site.
func normalizePortalCapabilities(in internalclient.PortalCapabilities, site *models.Site) internalclient.PortalCapabilities {
	vnc := in.Vnc.Enabled
	wv := in.Webview.Enabled || in.History.Enabled || in.Alarms.Enabled
	return capabilitiesFromFlags(vnc, wv, site)
}

func (s *IAMService) buildSiteTokenPolicies(ctx context.Context, site *models.Site) ([]internalclient.RunnerTokenPolicySpec, string, error) {
	bySite, err := s.activePortalCIDRsBySite(ctx, []uuid.UUID{site.ID})
	if err != nil {
		return nil, "", err
	}
	specs := siteTokenPolicies(site, bySite[site.ID])
	return specs, internalclient.ComputeTokensFingerprint(specs), nil
}

// portalCIDRs is an active portal together with its endpoint CIDRs.
type portalCIDRs struct {
	portal models.SitePortal
	cidrs  []string
}

// activePortalCIDRsBySite loads the active portals of siteIDs and their endpoints in two queries.
func (s *IAMService) activePortalCIDRsBySite(ctx context.Context, siteIDs []uuid.UUID) (map[uuid.UUID][]portalCIDRs, error) {
	out := make(map[uuid.UUID][]portalCIDRs)
	if len(siteIDs) == 0 {
		return out, nil
	}
	var portals []models.SitePortal
	if err := s.db.NewSelect().Model(&portals).Where("site_id IN (?) AND is_active = TRUE", bun.List(siteIDs)).Scan(ctx); err != nil {
		return nil, err
	}
	portalIDs := make([]uuid.UUID, len(portals))
	for i, p := range portals {
		portalIDs[i] = p.ID
	}
	cidrs, err := s.portalCIDRsByID(ctx, portalIDs)
	if err != nil {
		return nil, err
	}
	for _, p := range portals {
		out[p.SiteID] = append(out[p.SiteID], portalCIDRs{portal: p, cidrs: cidrs[p.ID]})
	}
	return out, nil
}

// portalCIDRsByID returns each portal's endpoint CIDRs (oldest first) in one query.
func (s *IAMService) portalCIDRsByID(ctx context.Context, portalIDs []uuid.UUID) (map[uuid.UUID][]string, error) {
	out := make(map[uuid.UUID][]string, len(portalIDs))
	if len(portalIDs) == 0 {
		return out, nil
	}
	var eps []models.SitePortalEndpoint
	if err := s.db.NewSelect().Model(&eps).Where("portal_id IN (?)", bun.List(portalIDs)).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	for _, ep := range eps {
		out[ep.PortalID] = append(out[ep.PortalID], ep.CIDR)
	}
	return out, nil
}

func siteTokenPolicies(site *models.Site, portals []portalCIDRs) []internalclient.RunnerTokenPolicySpec {
	specs := []internalclient.RunnerTokenPolicySpec{
		{
			TokenID:              siteDataTokenID,
			ScopeType:            "SITE_DATA",
			AllowedCIDRs:         targetLanSubnetsForSite(site),
			DeniedPorts:          append([]uint32(nil), defaultDeniedPorts...),
			MaxConcurrentStreams: 192,
			AllowPing:            true,
			AllowTunnel:          true,
			IsReservedPool:       true,
		},
	}

	for _, pc := range portals {
		p, cidrs := pc.portal, pc.cidrs
		if len(cidrs) == 0 {
			continue
		}
		maxStreams := p.MaxStreams
		if maxStreams < 1 {
			maxStreams = 16
		}
		specs = append(specs, internalclient.RunnerTokenPolicySpec{
			TokenID:              p.ID.String(),
			ScopeType:            "PORTAL",
			AllowedCIDRs:         cidrs,
			DeniedPorts:          append([]uint32(nil), defaultDeniedPorts...),
			MaxConcurrentStreams: uint32(maxStreams),
			MaxBps:               uint64(max(p.MaxBps, 0)),
			AllowPing:            true,
			AllowTunnel:          true,
			IsReservedPool:       false,
		})
	}
	return specs
}

func (s *IAMService) pushPortalTokenPolicy(ctx context.Context, site *models.Site, portal *models.SitePortal, cidrs []string) string {
	client := s.tunnelClientForSite(ctx, site)
	if client == nil || client.BaseURL == "" {
		return ""
	}

	shouldExist := portal != nil && portal.IsActive && len(cidrs) > 0
	pCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	// Do not pass a whole-site TokensFingerprint on single-portal pushes: runner-orchestrator
	// computes and persists the fingerprint strictly from its own accepted runner_tokens rows.
	if !shouldExist {
		if portal == nil {
			return ""
		}
		_, err := client.DoJSON(pCtx, http.MethodDelete, "/runners/"+site.ID.String()+"/tokens/"+portal.ID.String(), internalclient.DeleteRunnerTokenRequest{}, nil)
		if err != nil {
			slog.Warn("push_delete_portal_token_failed", "site_id", site.ID, "portal_id", portal.ID, "error", err)
			return "tunnel policy removal will converge on next node reconcile"
		}
		return ""
	}

	maxStreams := portal.MaxStreams
	if maxStreams < 1 {
		maxStreams = 16
	}
	_, err := client.DoJSON(pCtx, http.MethodPut, "/runners/"+site.ID.String()+"/tokens/"+portal.ID.String(), internalclient.UpsertRunnerTokenRequest{
		Policy: internalclient.RunnerTokenPolicySpec{
			TokenID:              portal.ID.String(),
			ScopeType:            "PORTAL",
			AllowedCIDRs:         cidrs,
			DeniedPorts:          append([]uint32(nil), defaultDeniedPorts...),
			MaxConcurrentStreams: uint32(maxStreams),
			MaxBps:               uint64(max(portal.MaxBps, 0)),
			AllowPing:            true,
			AllowTunnel:          true,
			IsReservedPool:       false,
		},
	}, nil)
	if err != nil {
		slog.Warn("push_upsert_portal_token_failed", "site_id", site.ID, "portal_id", portal.ID, "error", err)
		return "tunnel policy sync will converge on next node reconcile"
	}
	return ""
}

func (s *IAMService) invalidatePortalCache(ctx context.Context, portalID uuid.UUID) {
	if s.vk == nil {
		return
	}
	_ = s.vk.DelByPrefix(ctx, valkey.PrefixAuthzPortal(portalID))
	_ = s.vk.DelByPrefix(ctx, valkey.PrefixUserSitesAll())
}

func (s *IAMService) notifyDownstreamPortalDeleted(ctx context.Context, portalID uuid.UUID) {
	dCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for name, client := range map[string]*internalclient.HTTPClient{
		"webview-engine": s.webview,
		"webvnc-proxy":   s.webvnc,
	} {
		if client == nil || client.BaseURL == "" {
			continue
		}
		if _, err := client.DoJSON(dCtx, http.MethodDelete, "/internal/portals/"+portalID.String(), nil, nil); err != nil {
			slog.Debug("downstream_portal_delete_failed", "target", name, "portal_id", portalID, "error", err)
		}
	}
}

func (s *IAMService) notifyDownstreamPortalDisconnect(ctx context.Context, portalID uuid.UUID, disconnectWebview, disconnectWebvnc bool) {
	dCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	targets := make(map[string]*internalclient.HTTPClient, 2)
	if disconnectWebview {
		targets["webview-engine"] = s.webview
	}
	if disconnectWebvnc {
		targets["webvnc-proxy"] = s.webvnc
	}
	for name, client := range targets {
		if client == nil || client.BaseURL == "" {
			continue
		}
		if _, err := client.DoJSON(dCtx, http.MethodPost, "/internal/portals/"+portalID.String()+"/disconnect", nil, nil); err != nil {
			slog.Debug("downstream_portal_disconnect_failed", "target", name, "portal_id", portalID, "error", err)
		}
	}
}

func (s *IAMService) notifyDownstreamPortalEndpointsChanged(ctx context.Context, portalID uuid.UUID, cidrs []string) {
	dCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	payload := internalclient.PortalEndpointsChangedRequest{AllowedEndpoints: cidrs}
	for name, client := range map[string]*internalclient.HTTPClient{
		"webview-engine": s.webview,
		"webvnc-proxy":   s.webvnc,
	} {
		if client == nil || client.BaseURL == "" {
			continue
		}
		if _, err := client.DoJSON(dCtx, http.MethodPost, "/internal/portals/"+portalID.String()+"/endpoints-changed", payload, nil); err != nil {
			slog.Debug("downstream_portal_endpoints_changed_failed", "target", name, "portal_id", portalID, "error", err)
		}
	}
}

func (s *IAMService) loadPortalEndpoints(ctx context.Context, portalID uuid.UUID) ([]models.SitePortalEndpoint, []string, error) {
	var eps []models.SitePortalEndpoint
	if err := s.db.NewSelect().Model(&eps).Where("portal_id = ?", portalID).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, nil, err
	}
	cidrs := make([]string, 0, len(eps))
	for _, ep := range eps {
		cidrs = append(cidrs, ep.CIDR)
	}
	return eps, cidrs, nil
}

func (s *IAMService) buildPortalSummaries(ctx context.Context, portals []models.SitePortal, parentsByID map[uuid.UUID]*models.Site) []PortalSummary {
	if len(portals) == 0 {
		return []PortalSummary{}
	}
	portalIDs := make([]uuid.UUID, len(portals))
	siteIDSet := make(map[uuid.UUID]struct{})
	for i, p := range portals {
		portalIDs[i] = p.ID
		siteIDSet[p.SiteID] = struct{}{}
	}

	epCounts := make(map[uuid.UUID]int, len(portals))
	var epRows []struct {
		PortalID uuid.UUID `bun:"portal_id"`
		Cnt      int       `bun:"cnt"`
	}
	_ = s.db.NewSelect().
		Table("site_portal_endpoints").
		Column("portal_id").
		ColumnExpr("COUNT(*) AS cnt").
		Where("portal_id IN (?)", bun.List(portalIDs)).
		Group("portal_id").
		Scan(ctx, &epRows)
	for _, r := range epRows {
		epCounts[r.PortalID] = r.Cnt
	}

	memCounts := make(map[uuid.UUID]int, len(portals))
	var memRows []struct {
		PortalID uuid.UUID `bun:"portal_id"`
		Cnt      int       `bun:"cnt"`
	}
	_ = s.db.NewSelect().
		Table("site_portal_members").
		Column("portal_id").
		ColumnExpr("COUNT(*) AS cnt").
		Where("portal_id IN (?)", bun.List(portalIDs)).
		Group("portal_id").
		Scan(ctx, &memRows)
	for _, r := range memRows {
		memCounts[r.PortalID] = r.Cnt
	}

	tokenStatsByID := make(map[string]valkey.RunnerTokenStats)
	if s.vk != nil {
		for sid := range siteIDSet {
			if rt, ok, err := valkey.GetJSON[valkey.RunnerRuntime](ctx, s.vk, valkey.KeyRunnerRuntime(sid)); err == nil && ok && rt.Stats != nil {
				for _, ts := range rt.Stats.TokenStats {
					tokenStatsByID[ts.TokenID] = ts
				}
			}
		}
	}

	out := make([]PortalSummary, len(portals))
	for i, p := range portals {
		parent := parentsByID[p.SiteID]
		caps := normalizePortalCapabilities(p.Capabilities, parent)
		status := "UNKNOWN"
		parentName := ""
		parentMode := ""
		parentVnc := false
		parentWv := false
		var parentSubnets []string
		if parent != nil {
			status = parent.Status
			parentName = parent.Name
			parentMode = parent.VPNMode
			parentVnc = parent.VncEnabled
			parentWv = parent.WebviewEnabled
			parentSubnets = targetLanSubnetsForSite(parent)
		}
		var tsPtr *valkey.RunnerTokenStats
		if ts, ok := tokenStatsByID[p.ID.String()]; ok {
			tsCopy := ts
			tsPtr = &tsCopy
		}
		out[i] = PortalSummary{
			ID:                   p.ID,
			SiteID:               p.SiteID,
			ParentSiteName:       parentName,
			ParentVPNMode:        parentMode,
			ParentVncEnabled:     parentVnc,
			ParentWebviewEnabled: parentWv,
			ParentLanSubnets:     parentSubnets,
			Name:                 p.Name,
			Slug:                 p.Slug,
			Description:          p.Description,
			IsActive:             p.IsActive,
			Status:               status,
			VncEnabled:           caps.Vnc.Enabled,
			WebviewEnabled:       caps.Webview.Enabled,
			EndpointCount:        epCounts[p.ID],
			MemberCount:          memCounts[p.ID],
			TokenStats:           tsPtr,
			CreatedAt:            p.CreatedAt,
			UpdatedAt:            p.UpdatedAt,
		}
	}
	return out
}

func (s *IAMService) ListAllPortals(ctx context.Context) ([]PortalSummary, error) {
	var portals []models.SitePortal
	if err := s.db.NewSelect().Model(&portals).Order("name ASC").Scan(ctx); err != nil {
		return nil, err
	}
	if len(portals) == 0 {
		return []PortalSummary{}, nil
	}
	var sites []models.Site
	if err := s.db.NewSelect().Model(&sites).Scan(ctx); err != nil {
		return nil, err
	}
	ptrs := make([]*models.Site, len(sites))
	parentsByID := make(map[uuid.UUID]*models.Site, len(sites))
	for i := range sites {
		ptrs[i] = &sites[i]
		parentsByID[sites[i].ID] = &sites[i]
	}
	s.hydrateSitesRuntime(ctx, ptrs)
	return s.buildPortalSummaries(ctx, portals, parentsByID), nil
}

func (s *IAMService) ListSitePortals(ctx context.Context, siteID uuid.UUID) ([]PortalSummary, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.hydrateSiteRuntime(ctx, site)

	var portals []models.SitePortal
	if err := s.db.NewSelect().Model(&portals).Where("site_id = ?", siteID).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	return s.buildPortalSummaries(ctx, portals, map[uuid.UUID]*models.Site{site.ID: site}), nil
}

func (s *IAMService) GetSitePortal(ctx context.Context, siteID, portalID uuid.UUID) (*PortalDetail, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.hydrateSiteRuntime(ctx, site)

	portal := new(models.SitePortal)
	if err := s.db.NewSelect().Model(portal).Where("id = ? AND site_id = ?", portalID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	eps, _, err := s.loadPortalEndpoints(ctx, portal.ID)
	if err != nil {
		return nil, err
	}
	var members []models.SitePortalMember
	if err := s.db.NewSelect().Model(&members).Relation("User").Where("spm.portal_id = ?", portal.ID).Order("spm.created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}

	epViews := make([]PortalEndpointView, len(eps))
	for i, ep := range eps {
		epViews[i] = PortalEndpointView{
			ID:        ep.ID,
			VPNPeerID: ep.VPNPeerID,
			CIDR:      ep.CIDR,
			Label:     ep.Label,
			CreatedAt: ep.CreatedAt,
		}
	}
	memViews := make([]PortalMemberView, 0, len(members))
	for _, m := range members {
		email := ""
		st := ""
		if m.User != nil {
			email = m.User.Email
			st = m.User.Status
		}
		memViews = append(memViews, PortalMemberView{
			UserID:    m.UserID,
			Email:     email,
			Status:    st,
			CreatedAt: m.CreatedAt,
		})
	}

	summaries := s.buildPortalSummaries(ctx, []models.SitePortal{*portal}, map[uuid.UUID]*models.Site{site.ID: site})
	return &PortalDetail{
		PortalSummary: summaries[0],
		Endpoints:     epViews,
		Members:       memViews,
	}, nil
}

func (s *IAMService) CreateSitePortal(ctx context.Context, siteID uuid.UUID, in CreatePortalInput) (*PortalDetail, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 120 {
		return nil, api.NewValidationError("sub-site name must be between 1 and 120 characters")
	}

	var portal *models.SitePortal
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		site := new(models.Site)
		if err := tx.NewSelect().Model(site).Where("id = ?", siteID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if site.Limits.MaxSubSites != nil {
			portalCount, err := tx.NewSelect().Model((*models.SitePortal)(nil)).Where("site_id = ?", site.ID).Count(ctx)
			if err != nil {
				return err
			}
			if int(portalCount) >= *site.Limits.MaxSubSites {
				if *site.Limits.MaxSubSites == 0 {
					return fmt.Errorf("%w: sub-sites are disabled for this site", ErrLimitExceeded)
				}
				return fmt.Errorf("%w: sub-site limit reached (%d/%d)", ErrLimitExceeded, portalCount, *site.Limits.MaxSubSites)
			}
		}

		caps := capabilitiesFromFlags(in.VncEnabled, in.WebviewEnabled, site)
		isActive := true
		if in.IsActive != nil {
			isActive = *in.IsActive
		}

		id := uuid.New()
		baseSlug := sanitizeSlug(name)
		if baseSlug == "" {
			baseSlug = "subsite"
		}
		slug := fmt.Sprintf("%s-%s", baseSlug, id.String()[:8])

		now := time.Now().UTC()
		portal = &models.SitePortal{
			ID:           id,
			SiteID:       site.ID,
			Name:         name,
			Slug:         slug,
			Description:  strings.TrimSpace(in.Description),
			IsActive:     isActive,
			Capabilities: caps,
			MaxStreams:   16,
			MaxBps:       0,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if _, err := tx.NewInsert().Model(portal).Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return fmt.Errorf("%w: a sub-site with that name already exists on this site", ErrConflict)
			}
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.invalidatePortalCache(ctx, portal.ID)
	return s.GetSitePortal(ctx, siteID, portal.ID)
}

func (s *IAMService) UpdateSitePortal(ctx context.Context, siteID, portalID uuid.UUID, in UpdatePortalInput) (*PortalDetail, error) {
	site := new(models.Site)
	portal := new(models.SitePortal)
	var (
		disconnectWebview bool
		disconnectWebvnc  bool
	)
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(site).Where("id = ?", siteID).For("SHARE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if err := tx.NewSelect().Model(portal).Where("id = ? AND site_id = ?", portalID, siteID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		cols := []string{"updated_at"}
		if in.Name != nil {
			name := strings.TrimSpace(*in.Name)
			if name == "" || len(name) > 120 {
				return api.NewValidationError("sub-site name must be between 1 and 120 characters")
			}
			portal.Name = name
			cols = append(cols, "name")
		}
		if in.Description != nil {
			portal.Description = strings.TrimSpace(*in.Description)
			cols = append(cols, "description")
		}
		if in.IsActive != nil {
			portal.IsActive = *in.IsActive
			cols = append(cols, "is_active")
		}
		curEffective := normalizePortalCapabilities(portal.Capabilities, site)
		if in.VncEnabled != nil || in.WebviewEnabled != nil {
			// Start from the raw stored portal flags so toggling one service while the parent's
			// other service is temporarily off never permanently wipes the untouched flag.
			nextVnc := portal.Capabilities.Vnc.Enabled
			nextWebview := portal.Capabilities.Webview.Enabled || portal.Capabilities.History.Enabled || portal.Capabilities.Alarms.Enabled
			if in.VncEnabled != nil {
				nextVnc = *in.VncEnabled && site.VncEnabled
			}
			if in.WebviewEnabled != nil {
				nextWebview = *in.WebviewEnabled && site.WebviewEnabled
			}
			caps := capabilitiesFromFlags(nextVnc, nextWebview, nil)
			if site.Limits.MaxHistoryRetentionDays != nil && *site.Limits.MaxHistoryRetentionDays < caps.History.MaxLookbackDays {
				caps.History.MaxLookbackDays = *site.Limits.MaxHistoryRetentionDays
			}
			portal.Capabilities = caps
			cols = append(cols, "capabilities")
		}
		if portal.ExpiresAt != nil {
			portal.ExpiresAt = nil
			cols = append(cols, "expires_at")
		}
		portal.UpdatedAt = time.Now().UTC()

		if _, err := tx.NewUpdate().Model(portal).
			Column(cols...).
			WherePK().
			Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return fmt.Errorf("%w: a sub-site with that name already exists on this site", ErrConflict)
			}
			return err
		}
		nextEffective := normalizePortalCapabilities(portal.Capabilities, site)
		disconnectWebview = !portal.IsActive || (curEffective.Webview.Enabled && !nextEffective.Webview.Enabled)
		disconnectWebvnc = !portal.IsActive || (curEffective.Vnc.Enabled && !nextEffective.Vnc.Enabled)
		return nil
	}); err != nil {
		return nil, err
	}

	_, cidrs, _ := s.loadPortalEndpoints(ctx, portal.ID)
	var warnings []string
	if w := s.pushPortalTokenPolicy(ctx, site, portal, cidrs); w != "" {
		warnings = append(warnings, w)
	}
	s.invalidatePortalCache(ctx, portal.ID)
	if disconnectWebview || disconnectWebvnc {
		s.notifyDownstreamPortalDisconnect(ctx, portal.ID, disconnectWebview, disconnectWebvnc)
	}

	detail, err := s.GetSitePortal(ctx, siteID, portal.ID)
	if err != nil {
		return nil, err
	}
	detail.Warnings = warnings
	return detail, nil
}

func (s *IAMService) DeleteSitePortal(ctx context.Context, siteID, portalID uuid.UUID) ([]string, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	portal := new(models.SitePortal)
	if err := s.db.NewSelect().Model(portal).Where("id = ? AND site_id = ?", portalID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if _, err := s.db.NewDelete().Model(portal).WherePK().Exec(ctx); err != nil {
		return nil, err
	}

	var warnings []string
	portal.IsActive = false
	if w := s.pushPortalTokenPolicy(ctx, site, portal, nil); w != "" {
		warnings = append(warnings, w)
	}
	s.invalidatePortalCache(ctx, portalID)
	s.notifyDownstreamPortalDeleted(ctx, portalID)
	return warnings, nil
}

func cidrContainedInAny(sub netip.Prefix, parents []string) bool {
	sub = sub.Masked()
	for _, raw := range parents {
		p, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil {
			continue
		}
		p = p.Masked()
		if p.Addr().Is4() != sub.Addr().Is4() {
			continue
		}
		if p.Bits() <= sub.Bits() && p.Contains(sub.Addr()) {
			return true
		}
	}
	return false
}

// filterOutOfBoundsPortalEndpoints identifies portal endpoint rows whose CIDR is invalid or no longer
// contained within the parent site's allowed LAN subnets.
func filterOutOfBoundsPortalEndpoints(eps []models.SitePortalEndpoint, allowedParents []string) (staleEndpointIDs []uuid.UUID, affectedPortalIDs []uuid.UUID) {
	seenPortals := make(map[uuid.UUID]struct{})
	for _, ep := range eps {
		pfx, err := netip.ParsePrefix(strings.TrimSpace(ep.CIDR))
		if err == nil && cidrContainedInAny(pfx, allowedParents) {
			continue
		}
		staleEndpointIDs = append(staleEndpointIDs, ep.ID)
		if _, dup := seenPortals[ep.PortalID]; !dup {
			seenPortals[ep.PortalID] = struct{}{}
			affectedPortalIDs = append(affectedPortalIDs, ep.PortalID)
		}
	}
	return staleEndpointIDs, affectedPortalIDs
}

// pruneOutOfBoundsPortalEndpointsTx deletes any sub-site endpoint rows on site.ID whose CIDR falls
// outside targetLanSubnetsForSite(site), returning affected portal IDs and removed endpoint count.
func pruneOutOfBoundsPortalEndpointsTx(ctx context.Context, tx bun.IDB, site *models.Site) ([]uuid.UUID, int, error) {
	var portalIDs []uuid.UUID
	if err := tx.NewSelect().
		Table("site_portals").
		Column("id").
		Where("site_id = ?", site.ID).
		Scan(ctx, &portalIDs); err != nil {
		return nil, 0, err
	}
	if len(portalIDs) == 0 {
		return nil, 0, nil
	}

	var eps []models.SitePortalEndpoint
	if err := tx.NewSelect().
		Model(&eps).
		Where("portal_id IN (?)", bun.List(portalIDs)).
		Order("created_at ASC").
		Scan(ctx); err != nil {
		return nil, 0, err
	}
	staleIDs, affectedPortals := filterOutOfBoundsPortalEndpoints(eps, targetLanSubnetsForSite(site))
	if len(staleIDs) == 0 {
		return nil, 0, nil
	}
	if _, err := tx.NewDelete().
		Model((*models.SitePortalEndpoint)(nil)).
		Where("id IN (?)", bun.List(staleIDs)).
		Exec(ctx); err != nil {
		return nil, 0, err
	}
	return affectedPortals, len(staleIDs), nil
}

// syncAffectedPortals refreshes Valkey authz caches, pushes updated WireRelay token policies (when
// pushRunnerTokens is true), and notifies WebView/WebVNC for each affected sub-site portal.
func (s *IAMService) syncAffectedPortals(ctx context.Context, siteID uuid.UUID, portalIDs []uuid.UUID, pushRunnerTokens bool) []string {
	if s.db == nil || len(portalIDs) == 0 {
		return nil
	}
	uniq := make([]uuid.UUID, 0, len(portalIDs))
	seen := make(map[uuid.UUID]struct{}, len(portalIDs))
	for _, pid := range portalIDs {
		if pid == uuid.Nil {
			continue
		}
		if _, dup := seen[pid]; !dup {
			seen[pid] = struct{}{}
			uniq = append(uniq, pid)
		}
	}
	if len(uniq) == 0 {
		return nil
	}

	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		return nil
	}
	var portals []models.SitePortal
	if err := s.db.NewSelect().
		Model(&portals).
		Where("site_id = ? AND id IN (?)", siteID, bun.List(uniq)).
		Scan(ctx); err != nil {
		return nil
	}

	ids := make([]uuid.UUID, len(portals))
	for i, p := range portals {
		ids[i] = p.ID
	}
	cidrsByPortal, err := s.portalCIDRsByID(ctx, ids)
	if err != nil {
		return nil
	}
	var warnings []string
	for i := range portals {
		p := &portals[i]
		cidrs := cidrsByPortal[p.ID]
		if pushRunnerTokens {
			if w := s.pushPortalTokenPolicy(ctx, site, p, cidrs); w != "" {
				warnings = append(warnings, w)
			}
		}
		s.invalidatePortalCache(ctx, p.ID)
		s.notifyDownstreamPortalEndpointsChanged(ctx, p.ID, cidrs)
	}
	return warnings
}

// SetPortalEndpoints replaces the attached VPN endpoints for a sub-site and pushes the updated
// IP allowlist live to WireRelay (<5ms, zero container restart).
func (s *IAMService) SetPortalEndpoints(ctx context.Context, siteID, portalID uuid.UUID, items []PortalEndpointInput) (*PortalDetail, error) {
	site := new(models.Site)
	portal := new(models.SitePortal)
	var rows []models.SitePortalEndpoint

	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(site).Where("id = ?", siteID).For("SHARE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if err := tx.NewSelect().Model(portal).Where("id = ? AND site_id = ?", portalID, siteID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		allowedParents := targetLanSubnetsForSite(site)
		rows = make([]models.SitePortalEndpoint, 0, len(items))
		seenCIDR := make(map[string]struct{}, len(items))

		if site.VPNMode == models.VPNModeManaged {
			peerMap := make(map[uuid.UUID]models.SiteVPNPeer)
			var peers []models.SiteVPNPeer
			if err := tx.NewSelect().Model(&peers).
				Where("site_id = ? AND is_system = FALSE AND peer_type IN (?)", siteID, bun.List([]string{wireguard.PeerTypeSite, wireguard.PeerTypeManagement})).
				Scan(ctx); err != nil {
				return err
			}
			for _, p := range peers {
				peerMap[p.ID] = p
			}
			for _, item := range items {
				if item.VPNPeerID == nil {
					return api.NewValidationError("vpnPeerId is required for managed VPN sites")
				}
				peer, ok := peerMap[*item.VPNPeerID]
				if !ok {
					return api.ValidationErrorf("vpnPeerId %s is not an eligible SITE or MANAGEMENT VPN endpoint on this site", item.VPNPeerID.String())
				}
				addr, err := netip.ParseAddr(strings.TrimSpace(peer.AssignedIP))
				if err != nil || !addr.Is4() {
					return api.ValidationErrorf("invalid peer IP %q", peer.AssignedIP)
				}
				cidr := netip.PrefixFrom(addr, 32).String()
				if _, dup := seenCIDR[cidr]; dup {
					continue
				}
				seenCIDR[cidr] = struct{}{}
				label := strings.TrimSpace(item.Label)
				if label == "" {
					label = peer.Name
				}
				pid := peer.ID
				rows = append(rows, models.SitePortalEndpoint{
					ID:        uuid.New(),
					PortalID:  portal.ID,
					SiteID:    site.ID,
					VPNPeerID: &pid,
					CIDR:      cidr,
					Label:     label,
					CreatedAt: time.Now().UTC(),
				})
			}
		} else {
			for _, item := range items {
				raw := strings.TrimSpace(item.CIDR)
				if raw == "" {
					return api.NewValidationError("cidr (or IP address) is required for external VPN endpoints")
				}
				var pfx netip.Prefix
				var err error
				if strings.Contains(raw, "/") {
					pfx, err = netip.ParsePrefix(raw)
				} else {
					var addr netip.Addr
					addr, err = netip.ParseAddr(raw)
					if err == nil {
						pfx = netip.PrefixFrom(addr, addr.BitLen())
					}
				}
				if err != nil || !pfx.Addr().Is4() {
					return api.ValidationErrorf("invalid IPv4 endpoint %q", raw)
				}
				pfx = pfx.Masked()
				if !cidrContainedInAny(pfx, allowedParents) {
					return api.ValidationErrorf("endpoint %s is outside the parent site's allowed LAN subnets", pfx.String())
				}
				cidr := pfx.String()
				if _, dup := seenCIDR[cidr]; dup {
					continue
				}
				seenCIDR[cidr] = struct{}{}
				label := strings.TrimSpace(item.Label)
				if label == "" {
					label = cidr
				}
				rows = append(rows, models.SitePortalEndpoint{
					ID:        uuid.New(),
					PortalID:  portal.ID,
					SiteID:    site.ID,
					CIDR:      cidr,
					Label:     label,
					CreatedAt: time.Now().UTC(),
				})
			}
		}

		if _, err := tx.NewDelete().Model((*models.SitePortalEndpoint)(nil)).Where("portal_id = ?", portal.ID).Exec(ctx); err != nil {
			return err
		}
		if len(rows) > 0 {
			if _, err := tx.NewInsert().Model(&rows).Exec(ctx); err != nil {
				return err
			}
		}
		_, err := tx.NewUpdate().Model((*models.SitePortal)(nil)).
			Set("updated_at = ?", time.Now().UTC()).
			Where("id = ?", portal.ID).
			Exec(ctx)
		return err
	}); err != nil {
		return nil, err
	}

	cidrs := make([]string, len(rows))
	for i, r := range rows {
		cidrs[i] = r.CIDR
	}

	var warnings []string
	if w := s.pushPortalTokenPolicy(ctx, site, portal, cidrs); w != "" {
		warnings = append(warnings, w)
	}
	s.invalidatePortalCache(ctx, portal.ID)
	s.notifyDownstreamPortalEndpointsChanged(ctx, portal.ID, cidrs)

	detail, err := s.GetSitePortal(ctx, siteID, portal.ID)
	if err != nil {
		return nil, err
	}
	detail.Warnings = warnings
	return detail, nil
}

// InvitePortalMember adds an existing non-admin user or invites a brand-new email strictly to portalID.
func (s *IAMService) InvitePortalMember(ctx context.Context, siteID, portalID uuid.UUID, email string) (*PortalMemberView, bool, bool, error) {
	portal := new(models.SitePortal)
	if err := s.db.NewSelect().Model(portal).Where("id = ? AND site_id = ?", portalID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, false, ErrNotFound
		}
		return nil, false, false, err
	}

	normEmail := strings.ToLower(strings.TrimSpace(email))
	if normEmail == "" {
		return nil, false, false, api.NewValidationError("email is required")
	}

	existing := new(models.User)
	err := s.db.NewSelect().Model(existing).Where("email = ?", normEmail).Scan(ctx)
	if err == nil {
		if existing.IsPlatformAdmin {
			return nil, false, false, api.NewValidationError("platform administrators already have access to all sites and cannot be added as members")
		}
		pm := new(models.SitePortalMember)
		mErr := s.db.NewSelect().Model(pm).Where("portal_id = ? AND user_id = ?", portal.ID, existing.ID).Scan(ctx)
		if mErr == nil {
			s.invalidatePortalCache(ctx, portal.ID)
			return &PortalMemberView{
				UserID:    existing.ID,
				Email:     existing.Email,
				Status:    existing.Status,
				CreatedAt: pm.CreatedAt,
			}, false, false, nil
		}
		if !errors.Is(mErr, sql.ErrNoRows) {
			return nil, false, false, mErr
		}
		pm = &models.SitePortalMember{
			ID:        uuid.New(),
			PortalID:  portal.ID,
			UserID:    existing.ID,
			CreatedAt: time.Now().UTC(),
		}
		if _, err := s.db.NewInsert().Model(pm).Exec(ctx); err != nil {
			return nil, false, false, err
		}
		s.invalidatePortalCache(ctx, portal.ID)
		return &PortalMemberView{
			UserID:    existing.ID,
			Email:     existing.Email,
			Status:    existing.Status,
			CreatedAt: pm.CreatedAt,
		}, false, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, false, err
	}

	rawTok, hashTok, err := wcrypto.GenerateToken(32)
	if err != nil {
		return nil, false, false, err
	}
	now := time.Now().UTC()
	u := &models.User{
		ID:              uuid.New(),
		Email:           normEmail,
		Status:          models.UserStatusInvited,
		IsPlatformAdmin: false,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	pm := &models.SitePortalMember{
		ID:        uuid.New(),
		PortalID:  portal.ID,
		UserID:    u.ID,
		CreatedAt: now,
	}
	ut := &models.UserToken{
		ID:        uuid.New(),
		UserID:    u.ID,
		Type:      models.TokenTypeInvite,
		TokenHash: hashTok,
		ExpiresAt: now.Add(s.cfg.InviteTTL),
		CreatedAt: now,
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(u).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewInsert().Model(pm).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewInsert().Model(ut).Exec(ctx); err != nil {
			return err
		}
		return nil
	}); err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, false, false, ErrConflict
		}
		return nil, false, false, err
	}

	inviteSent := s.sendInviteEmail(ctx, u.Email, rawTok)
	s.invalidatePortalCache(ctx, portal.ID)
	return &PortalMemberView{
		UserID:    u.ID,
		Email:     u.Email,
		Status:    u.Status,
		CreatedAt: pm.CreatedAt,
	}, true, inviteSent, nil
}

func (s *IAMService) RemovePortalMember(ctx context.Context, siteID, portalID, targetUserID uuid.UUID) error {
	exists, err := s.db.NewSelect().Model((*models.SitePortal)(nil)).Where("id = ? AND site_id = ?", portalID, siteID).Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	res, err := s.db.NewDelete().Model((*models.SitePortalMember)(nil)).
		Where("portal_id = ? AND user_id = ?", portalID, targetUserID).
		Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.invalidatePortalCache(ctx, portalID)
	if s.vk != nil {
		_ = s.vk.Del(ctx, valkey.KeyAuthz(portalID, targetUserID), valkey.KeyUserSites(targetUserID))
	}
	s.notifyWebviewMemberRemoved(ctx, portalID, targetUserID)
	return nil
}

func (s *IAMService) ResendPortalMemberInvite(ctx context.Context, siteID, portalID, targetUserID uuid.UUID) (bool, error) {
	pm := new(models.SitePortalMember)
	if err := s.db.NewSelect().Model(pm).Relation("User").Relation("Portal").
		Where("spm.portal_id = ? AND spm.user_id = ?", portalID, targetUserID).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, err
	}
	if pm.Portal == nil || pm.Portal.SiteID != siteID {
		return false, ErrNotFound
	}
	if pm.User == nil || pm.User.Status != models.UserStatusInvited {
		return false, fmt.Errorf("%w: user has already accepted their invitation", ErrConflict)
	}
	return s.ResendInvite(ctx, targetUserID)
}

func (s *IAMService) findPortalByID(ctx context.Context, id uuid.UUID) (*models.SitePortal, error) {
	portal := new(models.SitePortal)
	if err := s.db.NewSelect().Model(portal).Where("id = ?", id).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return portal, nil
}

// GetSiteVPNDetailsForScope resolves VPN details for a physical site, or returns ONLY the
// attached VPN peers when scopeID refers to a sub-site portal (so HostIpInput autocompletes
// only eligible endpoints on managed sub-sites).
func (s *IAMService) GetSiteVPNDetailsForScope(ctx context.Context, scopeID uuid.UUID, includeSystem bool) (*SiteVPNDetails, error) {
	portal, err := s.findPortalByID(ctx, scopeID)
	if err == nil {
		details, err := s.GetSiteVPNDetails(ctx, portal.SiteID, false)
		if err != nil {
			return nil, err
		}
		eps, _, err := s.loadPortalEndpoints(ctx, portal.ID)
		if err != nil {
			return nil, err
		}
		allowedPeers := make(map[uuid.UUID]struct{}, len(eps))
		for _, ep := range eps {
			if ep.VPNPeerID != nil {
				allowedPeers[*ep.VPNPeerID] = struct{}{}
			}
		}
		filtered := make([]VPNPeerView, 0, len(allowedPeers))
		for _, pv := range details.Peers {
			if _, ok := allowedPeers[pv.ID]; ok {
				filtered = append(filtered, pv)
			}
		}
		details.Peers = filtered
		return details, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return s.GetSiteVPNDetails(ctx, scopeID, includeSystem)
}

// portalAuthz resolves InternalAuthz when scopeID matches a SitePortal rather than a physical Site.
func (s *IAMService) portalAuthz(ctx context.Context, portalID uuid.UUID, u *models.User) (*internalclient.SiteAuthzResponse, error) {
	portal := new(models.SitePortal)
	if err := s.db.NewSelect().Model(portal).Where("id = ?", portalID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", portal.SiteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.hydrateSiteRuntime(ctx, site)

	_, cidrs, err := s.loadPortalEndpoints(ctx, portal.ID)
	if err != nil {
		return nil, err
	}

	caps := normalizePortalCapabilities(portal.Capabilities, site)
	portalActive := site.IsActive && portal.IsActive

	role := ""
	allowed := false

	if u.IsPlatformAdmin {
		role = models.RoleSiteOperator
		allowed = true
	} else {
		sm := new(models.SiteMembership)
		if err := s.db.NewSelect().Model(sm).Where("site_id = ? AND user_id = ? AND role = ?", site.ID, u.ID, models.RoleSiteOperator).Scan(ctx); err == nil {
			role = models.RoleSiteOperator
			allowed = true
		} else {
			pm := new(models.SitePortalMember)
			if err := s.db.NewSelect().Model(pm).Where("portal_id = ? AND user_id = ?", portal.ID, u.ID).Scan(ctx); err == nil {
				if portalActive {
					role = models.RoleSiteMember
					allowed = true
				}
			}
		}
	}

	pid := portal.ID
	return &internalclient.SiteAuthzResponse{
		Allowed:          allowed,
		ScopeType:        "PORTAL",
		SiteID:           site.ID,
		PortalID:         &pid,
		TransportID:      portal.ID,
		DisplayName:      portal.Name,
		Role:             role,
		IsPlatformAdmin:  u.IsPlatformAdmin,
		IsActive:         portalActive,
		Status:           site.Status,
		VncEnabled:       caps.Vnc.Enabled,
		WebviewEnabled:   caps.Webview.Enabled,
		LanSubnets:       cidrs,
		AllowedEndpoints: cidrs,
		Capabilities:     &caps,
		Limits:           site.Limits,
	}, nil
}
