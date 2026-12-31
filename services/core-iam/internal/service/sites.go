package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
)

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

type AccessibleSite struct {
	Site           models.Site
	Role           string
	ScopeType      string // SITE | PORTAL
	ParentSiteID   *uuid.UUID
	ParentSiteName string
	Description    string
	LanSubnets     []string
}

// buildPortalAccessibleSite builds a portal's entry; cidrs are its endpoints, shown to its operators only.
func buildPortalAccessibleSite(p *models.SitePortal, parent *models.Site, role string, cidrs []string) AccessibleSite {
	caps := normalizePortalCapabilities(p.Capabilities, parent)
	parentID := parent.ID
	var vpnMode string
	var parentName string
	var lastHS *time.Time
	var limits internalclient.SiteLimits
	if role != models.RoleSiteOperator {
		cidrs = nil
	} else {
		vpnMode = parent.VPNMode
		parentName = parent.Name
		lastHS = parent.LastHandshakeAt
		limits = parent.Limits
	}
	return AccessibleSite{
		Site: models.Site{
			ID:              p.ID,
			Name:            p.Name,
			VPNMode:         vpnMode,
			VncEnabled:      caps.Vnc.Enabled,
			WebviewEnabled:  caps.Webview.Enabled,
			IsActive:        parent.IsActive && p.IsActive,
			Limits:          limits,
			Status:          parent.Status,
			HandshakeState:  parent.HandshakeState,
			LastHandshakeAt: lastHS,
			CreatedAt:       p.CreatedAt,
		},
		Role:           role,
		ScopeType:      "PORTAL",
		ParentSiteID:   &parentID,
		ParentSiteName: parentName,
		Description:    p.Description,
		LanSubnets:     cidrs,
	}
}

func (s *IAMService) ListAccessibleSites(ctx context.Context, userID uuid.UUID, isPlatformAdmin bool) ([]AccessibleSite, error) {
	if isPlatformAdmin {
		var sites []models.Site
		if err := s.db.NewSelect().Model(&sites).Order("name ASC").Scan(ctx); err != nil {
			return nil, err
		}
		ptrs := make([]*models.Site, len(sites))
		sitesByID := make(map[uuid.UUID]*models.Site, len(sites))
		for i := range sites {
			ptrs[i] = &sites[i]
			sitesByID[sites[i].ID] = &sites[i]
		}
		s.hydrateSitesRuntime(ctx, ptrs)

		var portals []models.SitePortal
		if err := s.db.NewSelect().Model(&portals).Order("name ASC").Scan(ctx); err != nil {
			return nil, err
		}
		ids := make([]uuid.UUID, len(portals))
		for i, p := range portals {
			ids[i] = p.ID
		}
		cidrsByPortal, err := s.portalCIDRsByID(ctx, ids)
		if err != nil {
			return nil, err
		}

		out := make([]AccessibleSite, 0, len(sites)+len(portals))
		for _, site := range sites {
			out = append(out, AccessibleSite{Site: site, Role: models.RoleSiteOperator, ScopeType: "SITE"})
		}
		for i := range portals {
			parent := sitesByID[portals[i].SiteID]
			if parent == nil {
				continue
			}
			out = append(out, buildPortalAccessibleSite(&portals[i], parent, models.RoleSiteOperator, cidrsByPortal[portals[i].ID]))
		}
		return out, nil
	}

	var memberships []models.SiteMembership
	err := s.db.NewSelect().Model(&memberships).
		Relation("Site").
		Where("sm.user_id = ?", userID).
		Order("site.name ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	operatorSiteIDs := make([]uuid.UUID, 0)
	operatorSitesByID := make(map[uuid.UUID]*models.Site)
	for _, m := range memberships {
		if m.Site != nil && m.Role == models.RoleSiteOperator {
			operatorSiteIDs = append(operatorSiteIDs, m.Site.ID)
			operatorSitesByID[m.Site.ID] = m.Site
		}
	}

	var opPortals []models.SitePortal
	if len(operatorSiteIDs) > 0 {
		if err := s.db.NewSelect().Model(&opPortals).
			Where("site_id IN (?)", bun.List(operatorSiteIDs)).
			Order("name ASC").
			Scan(ctx); err != nil {
			return nil, err
		}
	}

	var portalMemberships []models.SitePortalMember
	if err := s.db.NewSelect().Model(&portalMemberships).
		Relation("Portal").
		Relation("Portal.Site").
		Where("spm.user_id = ?", userID).
		Order("portal.name ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	ptrs := make([]*models.Site, 0, len(memberships)+len(portalMemberships))
	for _, m := range memberships {
		if m.Site != nil {
			ptrs = append(ptrs, m.Site)
		}
	}
	for _, pm := range portalMemberships {
		if pm.Portal != nil && pm.Portal.Site != nil {
			ptrs = append(ptrs, pm.Portal.Site)
		}
	}
	s.hydrateSitesRuntime(ctx, ptrs)

	out := make([]AccessibleSite, 0, len(memberships)+len(opPortals)+len(portalMemberships))
	for _, m := range memberships {
		if m.Site != nil {
			out = append(out, AccessibleSite{Site: *m.Site, Role: m.Role, ScopeType: "SITE"})
		}
	}

	opPortalIDs := make([]uuid.UUID, len(opPortals))
	for i, p := range opPortals {
		opPortalIDs[i] = p.ID
	}
	cidrsByPortal, err := s.portalCIDRsByID(ctx, opPortalIDs)
	if err != nil {
		return nil, err
	}
	addedPortals := make(map[uuid.UUID]struct{}, len(opPortals)+len(portalMemberships))
	for i := range opPortals {
		p := &opPortals[i]
		parent := operatorSitesByID[p.SiteID]
		if parent == nil {
			continue
		}
		addedPortals[p.ID] = struct{}{}
		out = append(out, buildPortalAccessibleSite(p, parent, models.RoleSiteOperator, cidrsByPortal[p.ID]))
	}

	for _, pm := range portalMemberships {
		if pm.Portal == nil || pm.Portal.Site == nil {
			continue
		}
		p := pm.Portal
		if _, dup := addedPortals[p.ID]; dup {
			continue
		}
		parent := p.Site
		if !p.IsActive {
			continue
		}
		addedPortals[p.ID] = struct{}{}
		out = append(out, buildPortalAccessibleSite(p, parent, models.RoleSiteMember, nil))
	}
	return out, nil
}

func (s *IAMService) GetSiteForUser(ctx context.Context, siteID, userID uuid.UUID, isPlatformAdmin bool) (*AccessibleSite, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		// Not a physical site: resolve as a sub-site portal (member OR parent operator/admin).
		portal := new(models.SitePortal)
		if pErr := s.db.NewSelect().Model(portal).Where("id = ?", siteID).Scan(ctx); pErr != nil {
			if errors.Is(pErr, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, pErr
		}
		parent := new(models.Site)
		if pErr := s.db.NewSelect().Model(parent).Where("id = ?", portal.SiteID).Scan(ctx); pErr != nil {
			if errors.Is(pErr, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, pErr
		}
		s.hydrateSiteRuntime(ctx, parent)

		isParentOp := isPlatformAdmin
		if !isParentOp {
			sm := new(models.SiteMembership)
			if err := s.db.NewSelect().Model(sm).Where("site_id = ? AND user_id = ? AND role = ?", parent.ID, userID, models.RoleSiteOperator).Scan(ctx); err == nil {
				isParentOp = true
			}
		}
		role := models.RoleSiteOperator
		if !isParentOp {
			if !portal.IsActive {
				return nil, ErrForbidden
			}
			pm := new(models.SitePortalMember)
			if err := s.db.NewSelect().Model(pm).Where("portal_id = ? AND user_id = ?", portal.ID, userID).Scan(ctx); err != nil {
				return nil, ErrForbidden
			}
			role = models.RoleSiteMember
		}
		var cidrs []string
		if role == models.RoleSiteOperator {
			_, cidrs, _ = s.loadPortalEndpoints(ctx, portal.ID)
		}
		acc := buildPortalAccessibleSite(portal, parent, role, cidrs)
		return &acc, nil
	}
	if isPlatformAdmin {
		s.hydrateSiteRuntime(ctx, site)
		return &AccessibleSite{Site: *site, Role: models.RoleSiteOperator, ScopeType: "SITE"}, nil
	}
	m := new(models.SiteMembership)
	if err := s.db.NewSelect().Model(m).Where("site_id = ? AND user_id = ?", siteID, userID).Scan(ctx); err != nil {
		return nil, ErrForbidden
	}
	s.hydrateSiteRuntime(ctx, site)
	return &AccessibleSite{Site: *site, Role: m.Role, ScopeType: "SITE"}, nil
}

func (s *IAMService) CheckSiteRole(ctx context.Context, siteID, userID uuid.UUID, isPlatformAdmin bool) (string, bool, error) {
	if isPlatformAdmin {
		return models.RoleSiteOperator, true, nil
	}
	m := new(models.SiteMembership)
	err := s.db.NewSelect().Model(m).Where("site_id = ? AND user_id = ?", siteID, userID).Scan(ctx)
	if err == nil {
		return m.Role, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	// Check if siteID is a sub-site portal whose parent physical site this user operates.
	portal, pErr := s.findPortalByID(ctx, siteID)
	if pErr != nil {
		if errors.Is(pErr, ErrNotFound) {
			return "", false, nil
		}
		return "", false, pErr
	}
	pm := new(models.SiteMembership)
	err = s.db.NewSelect().Model(pm).Where("site_id = ? AND user_id = ? AND role = ?", portal.SiteID, userID, models.RoleSiteOperator).Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	return models.RoleSiteOperator, true, nil
}

type CreateSiteInput struct {
	Name               string
	Slug               string
	VPNMode            string // EXTERNAL (default) | MANAGED
	VPNNodeID          *uuid.UUID
	TunnelNodeID       *uuid.UUID
	VPNSubnetCIDR      string
	VPNListenPort      int
	VPNMTU             int
	WireguardConf      string
	OverrideAllowedIPs []string
	VncEnabled         bool
	WebviewEnabled     bool
	Activate           bool
	Limits             internalclient.SiteLimits
}

func (s *IAMService) CreateSite(ctx context.Context, in CreateSiteInput) (*models.Site, []string, error) {
	in.Limits = in.Limits.WithNewSiteDefaults()
	if err := in.Limits.Validate(); err != nil {
		return nil, nil, api.WrapValidationError(err)
	}
	if strings.EqualFold(strings.TrimSpace(in.VPNMode), models.VPNModeManaged) {
		return s.createManagedSite(ctx, in)
	}
	parsed, err := wireguard.ParseAndNormalize(ctx, in.WireguardConf, wireguard.Options{
		ReservedCIDRs:      s.cfg.ReservedCIDRs,
		OverrideAllowedIPs: in.OverrideAllowedIPs,
		SkipDNSCheck:       s.cfg.SkipDNSCheck,
	})
	if err != nil {
		return nil, nil, api.WrapValidationError(err)
	}
	enc, err := s.wgCipher.Encrypt([]byte(parsed.NormalizedConf))
	if err != nil {
		return nil, nil, fmt.Errorf("encrypt wireguard conf: %w", err)
	}

	slug := sanitizeSlug(in.Slug)
	if slug == "" {
		slug = sanitizeSlug(in.Name)
	}

	var site *models.Site
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		tunnelNode, grpcPort, err := s.resolveTunnelNodeAndPortTx(ctx, tx, in.TunnelNodeID)
		if err != nil {
			return err
		}
		site = &models.Site{
			ID:                     uuid.New(),
			Name:                   strings.TrimSpace(in.Name),
			Slug:                   slug,
			VPNMode:                models.VPNModeExternal,
			TunnelNodeID:           tunnelNode.ID,
			TunnelGRPCPort:         grpcPort,
			WireguardConfEncrypted: enc,
			WireguardMeta:          parsed.Meta,
			VncEnabled:             in.VncEnabled,
			WebviewEnabled:         in.WebviewEnabled,
			IsActive:               in.Activate,
			Limits:                 in.Limits,
			Status:                 "UNKNOWN",
			HandshakeState:         "UNSPECIFIED",
		}
		if _, err := tx.NewInsert().Model(site).Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return ErrConflict
			}
			return err
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	if site.IsActive {
		if err := s.syncRunner(ctx, site, parsed.NormalizedConf); err != nil {
			slog.Warn("runner_sync_on_create_failed", "site_id", site.ID, "error", err)
		}
	}
	s.invalidateSiteCache(ctx, site.ID)
	s.hydrateSiteRuntime(ctx, site)
	return site, parsed.Warnings, nil
}

func (s *IAMService) UpdateSiteSettings(ctx context.Context, siteID uuid.UUID, name *string, vnc, webview *bool, limits *internalclient.SiteLimits) (*models.Site, error) {
	if limits != nil {
		if err := limits.Validate(); err != nil {
			return nil, api.WrapValidationError(err)
		}
	}
	if name != nil {
		trimmed := strings.TrimSpace(*name)
		if len(trimmed) < 2 || len(trimmed) > 100 {
			return nil, api.NewValidationError("site name must be 2 to 100 characters")
		}
		name = &trimmed
	}
	site := new(models.Site)
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(site).Where("id = ?", siteID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		cols := []string{"updated_at"}
		if name != nil {
			site.Name = *name
			cols = append(cols, "name")
		}
		if vnc != nil {
			site.VncEnabled = *vnc
			cols = append(cols, "vnc_enabled")
		}
		if webview != nil {
			site.WebviewEnabled = *webview
			cols = append(cols, "webview_enabled")
		}
		if limits != nil {
			site.Limits = *limits
			cols = append(cols, "limits")
		}
		site.UpdatedAt = time.Now().UTC()
		_, err := tx.NewUpdate().Model(site).Column(cols...).WherePK().Exec(ctx)
		return err
	}); err != nil {
		return nil, err
	}
	s.invalidateSiteCache(ctx, site.ID)
	s.hydrateSiteRuntime(ctx, site)
	return site, nil
}

// OperatorRenameSite lets a Site Operator rename a physical site (sub-sites use UpdateSitePortal).
func (s *IAMService) OperatorRenameSite(ctx context.Context, siteID uuid.UUID, name string) (*models.Site, error) {
	trimmed := strings.TrimSpace(name)
	if len(trimmed) < 2 || len(trimmed) > 100 {
		return nil, api.NewValidationError("site name must be 2 to 100 characters")
	}
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	site.Name = trimmed
	site.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(site).
		Column("name", "updated_at").
		WherePK().Exec(ctx); err != nil {
		return nil, err
	}
	s.invalidateSiteCache(ctx, site.ID)
	s.hydrateSiteRuntime(ctx, site)
	return site, nil
}

func (s *IAMService) UpdateSiteConf(ctx context.Context, siteID uuid.UUID, rawConf string, overrideAllowedIPs []string) (*models.Site, []string, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	if site.VPNMode == models.VPNModeManaged {
		return nil, nil, api.NewValidationError("managed VPN sites auto-generate their WireRelay config; use peer key rotation instead")
	}
	parsed, err := wireguard.ParseAndNormalize(ctx, rawConf, wireguard.Options{
		ReservedCIDRs:      s.cfg.ReservedCIDRs,
		OverrideAllowedIPs: overrideAllowedIPs,
		SkipDNSCheck:       s.cfg.SkipDNSCheck,
	})
	if err != nil {
		return nil, nil, api.WrapValidationError(err)
	}
	enc, err := s.wgCipher.Encrypt([]byte(parsed.NormalizedConf))
	if err != nil {
		return nil, nil, err
	}
	site.WireguardConfEncrypted = enc
	site.WireguardMeta = parsed.Meta
	site.UpdatedAt = time.Now().UTC()

	var (
		affectedPortals []uuid.UUID
		prunedCount     int
	)
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewUpdate().Model(site).
			Column("wireguard_conf_encrypted", "wireguard_meta", "updated_at").
			WherePK().Exec(ctx); err != nil {
			return err
		}
		var pErr error
		affectedPortals, prunedCount, pErr = pruneOutOfBoundsPortalEndpointsTx(ctx, tx, site)
		return pErr
	}); err != nil {
		return nil, nil, err
	}

	warnings := append([]string(nil), parsed.Warnings...)
	if prunedCount > 0 {
		warnings = append(warnings, fmt.Sprintf("Removed %d sub-site endpoint(s) outside updated parent LAN subnets.", prunedCount))
	}

	runnerSynced := false
	if site.IsActive {
		if err := s.syncRunner(ctx, site, parsed.NormalizedConf); err != nil {
			slog.Warn("runner_sync_on_conf_rotate_failed", "site_id", site.ID, "error", err)
		} else {
			runnerSynced = true
		}
	}
	if len(affectedPortals) > 0 {
		warnings = append(warnings, s.syncAffectedPortals(ctx, site.ID, affectedPortals, !runnerSynced)...)
	}
	s.invalidateSiteCache(ctx, site.ID)
	s.hydrateSiteRuntime(ctx, site)
	return site, warnings, nil
}

// SetSiteActive commits the flag first; a failed runner push after that is returned as a warning (the tunnel node
// converges on its next desired-state pull) instead of an error that would hide the committed change.
func (s *IAMService) SetSiteActive(ctx context.Context, siteID uuid.UUID, active bool) (*models.Site, []string, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	plainConf, err := s.wgCipher.Decrypt(site.WireguardConfEncrypted)
	if err != nil {
		return nil, nil, fmt.Errorf("decrypt site conf: %w", err)
	}
	site.IsActive = active
	site.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(site).Column("is_active", "updated_at").WherePK().Exec(ctx); err != nil {
		return nil, nil, err
	}
	s.invalidateSiteCache(ctx, site.ID)
	var warnings []string
	if err := s.syncRunner(ctx, site, string(plainConf)); err != nil {
		slog.Warn("runner_sync_on_site_active_failed", "site_id", site.ID, "active", active, "error", err)
		warnings = append(warnings, "Site state saved, but its tunnel node could not be updated right now. It will apply the change on its next sync.")
	}
	s.hydrateSiteRuntime(ctx, site)
	return site, warnings, nil
}

func (s *IAMService) DeleteSite(ctx context.Context, siteID uuid.UUID) error {
	// Resolve everything the cleanup needs while the site row (and its cascaded VPN server row) still exists.
	site := new(models.Site)
	_ = s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx)
	tunnelClient := s.tunnelClientForSite(ctx, site)
	portalIDs := s.childPortalIDs(ctx, siteID)
	cleanup := []siteCleanupCall{
		{"tunnel-node", tunnelClient, "/runners/" + siteID.String()},
		{"webview-engine", s.webview, "/internal/sites/" + siteID.String() + "/data"},
		{"webvnc-proxy", s.webvnc, "/internal/sites/" + siteID.String() + "/data"},
	}
	if _, node, err := s.loadSiteVPNServerWithNode(ctx, siteID); err == nil {
		cleanup = append(cleanup, siteCleanupCall{"vpn-node " + node.Name, s.vpnNodeClient(node), "/vpn-servers/" + siteID.String()})
	}

	res, err := s.db.NewDelete().Model((*models.Site)(nil)).Where("id = ?", siteID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.invalidateSiteCache(ctx, siteID, portalIDs...)
	if s.vk != nil {
		_ = s.vk.Del(ctx,
			valkey.KeyRunnerRuntime(siteID),
			valkey.KeyVPNRuntime(siteID),
			valkey.KeyWebviewLatest(siteID),
			valkey.KeyWebviewRuntime(siteID),
			valkey.KeyVncActiveSessions(siteID),
		)
	}
	// Remote cleanup is best-effort and slow (an unreachable node costs 10-20 s per call), so it runs after the
	// response, in parallel. Whatever it misses converges anyway: nodes remove runner and VPN containers absent from
	// their desired state, and webview-engine and webvnc-proxy sweep orphaned site data hourly.
	go s.cleanupDeletedSite(context.WithoutCancel(ctx), siteID, cleanup)
	return nil
}

type siteCleanupCall struct {
	target string
	client *internalclient.HTTPClient
	path   string
}

func (s *IAMService) cleanupDeletedSite(ctx context.Context, siteID uuid.UUID, calls []siteCleanupCall) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var wg sync.WaitGroup
	for _, c := range calls {
		if c.client == nil || c.client.BaseURL == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.client.DoJSON(ctx, http.MethodDelete, c.path, nil, nil); err != nil {
				slog.Warn("site_delete_cleanup_failed", "target", c.target, "site_id", siteID, "error", err)
			}
		}()
	}
	wg.Wait()
}

func (s *IAMService) GetSiteByID(ctx context.Context, siteID uuid.UUID) (*models.Site, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.hydrateSiteRuntime(ctx, site)
	return site, nil
}

func sanitizeSlug(in string) string {
	s := strings.ToLower(strings.TrimSpace(in))
	s = slugRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}
