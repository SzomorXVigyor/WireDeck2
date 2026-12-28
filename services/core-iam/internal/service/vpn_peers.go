package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
)

// VPNPeerView projects a managed WireGuard peer with live WireGate handshake telemetry and caller-scoped download permission.
type VPNPeerView struct {
	ID                  uuid.UUID                   `json:"id"`
	SiteID              uuid.UUID                   `json:"siteId"`
	ParentPeerID        *uuid.UUID                  `json:"parentPeerId,omitempty"`
	ParentPeerName      string                      `json:"parentPeerName,omitempty"`
	WgInterfaceIndex    *int                        `json:"wgInterfaceIndex,omitempty"`
	WgInterfaceName     string                      `json:"wgInterfaceName,omitempty"`
	Name                string                      `json:"name"`
	PeerType            string                      `json:"peerType"`
	IsSystem            bool                        `json:"isSystem"`
	AssignedIP          string                      `json:"assignedIp"`
	PublicKey           string                      `json:"publicKey"`
	IsEnabled           bool                        `json:"isEnabled"`
	ConfigFormat        string                      `json:"configFormat"`
	DeviceTemplateKey   string                      `json:"deviceTemplateKey,omitempty"`
	DeviceSettings      *wireguard.MikrotikSettings `json:"deviceSettings,omitempty"`
	Notes               string                      `json:"notes,omitempty"`
	Connected           bool                        `json:"connected"`
	Endpoint            string                      `json:"endpoint,omitempty"`
	LastHandshakeAt     *time.Time                  `json:"lastHandshakeAt,omitempty"`
	HandshakeAgeSeconds *int64                      `json:"handshakeAgeSeconds,omitempty"`
	RxBytes             uint64                      `json:"rxBytes"`
	TxBytes             uint64                      `json:"txBytes"`
	CanDownloadConfig   bool                        `json:"canDownloadConfig"`
	CreatedAt           time.Time                   `json:"createdAt"`
}

func isRouterCapablePeerType(peerType string) bool {
	return peerType == wireguard.PeerTypeSite || peerType == wireguard.PeerTypeManagement
}

func peerUsesMikrotikRSC(p models.SiteVPNPeer) bool {
	return isRouterCapablePeerType(p.PeerType) && p.ConfigFormat == wireguard.ConfigFormatMikrotik
}

func canDownloadPeerConfig(p models.SiteVPNPeer, isPlatformAdmin bool) bool {
	if p.PeerType == wireguard.PeerTypeSystemRelay {
		return false
	}
	if isPlatformAdmin {
		return true
	}
	// Site Operators can download any non-system endpoint config (USER, MANAGEMENT, SITE).
	// Hidden system peers (SYSTEM_RELAY, SYSTEM_ADMIN) are never downloadable by Site Operators.
	return !p.IsSystem
}

// orderPeersGrouped places each primary router peer immediately ahead of its child WireGuard interfaces (ordered by WgInterfaceIndex).
func orderPeersGrouped(peers []models.SiteVPNPeer) []models.SiteVPNPeer {
	if len(peers) <= 1 {
		return peers
	}
	childrenByParent := make(map[uuid.UUID][]models.SiteVPNPeer)
	roots := make([]models.SiteVPNPeer, 0, len(peers))
	rootIDs := make(map[uuid.UUID]struct{}, len(peers))
	for _, p := range peers {
		if p.ParentPeerID != nil {
			childrenByParent[*p.ParentPeerID] = append(childrenByParent[*p.ParentPeerID], p)
		} else {
			roots = append(roots, p)
			rootIDs[p.ID] = struct{}{}
		}
	}
	for pid := range childrenByParent {
		list := childrenByParent[pid]
		sort.Slice(list, func(i, j int) bool {
			ai, aj := 0, 0
			if list[i].WgInterfaceIndex != nil {
				ai = *list[i].WgInterfaceIndex
			}
			if list[j].WgInterfaceIndex != nil {
				aj = *list[j].WgInterfaceIndex
			}
			if ai != aj {
				return ai < aj
			}
			return list[i].CreatedAt.Before(list[j].CreatedAt)
		})
		childrenByParent[pid] = list
	}

	out := make([]models.SiteVPNPeer, 0, len(peers))
	for _, r := range roots {
		out = append(out, r)
		if kids := childrenByParent[r.ID]; len(kids) > 0 {
			out = append(out, kids...)
		}
	}
	for pid, kids := range childrenByParent {
		if _, ok := rootIDs[pid]; !ok {
			out = append(out, kids...)
		}
	}
	return out
}

func buildVPNPeerView(p models.SiteVPNPeer, isPlatformAdmin bool, peerNameByID map[uuid.UUID]string) VPNPeerView {
	cfgFormat := p.ConfigFormat
	if cfgFormat == "" {
		cfgFormat = wireguard.ConfigFormatWireguard
	}
	pv := VPNPeerView{
		ID:                p.ID,
		SiteID:            p.SiteID,
		ParentPeerID:      p.ParentPeerID,
		WgInterfaceIndex:  p.WgInterfaceIndex,
		Name:              p.Name,
		PeerType:          p.PeerType,
		IsSystem:          p.IsSystem,
		AssignedIP:        p.AssignedIP,
		PublicKey:         p.PublicKey,
		IsEnabled:         p.IsEnabled,
		ConfigFormat:      cfgFormat,
		Notes:             p.Notes,
		CanDownloadConfig: canDownloadPeerConfig(p, isPlatformAdmin),
		CreatedAt:         p.CreatedAt,
	}
	if p.ParentPeerID != nil && peerNameByID != nil {
		pv.ParentPeerName = peerNameByID[*p.ParentPeerID]
	}
	if p.WgInterfaceIndex != nil && *p.WgInterfaceIndex >= 1 {
		pv.WgInterfaceName = wireguard.MikrotikInterfaceName(*p.WgInterfaceIndex)
	}
	if p.DeviceTemplateKey != nil {
		pv.DeviceTemplateKey = *p.DeviceTemplateKey
		if p.ParentPeerID == nil && p.ConfigFormat == wireguard.ConfigFormatMikrotik {
			settings := p.DeviceSettings
			pv.DeviceSettings = &settings
		}
	}
	return pv
}

// Hardcoded practical ceilings per site for VPN endpoints and router interfaces.
const (
	MaxManagementRoutersPerSite = 250
	MaxSiteRoutersPerSite       = 500
	MaxVpnUsersPerSite          = 200
	DefaultChildPeersPerRouter  = 3
	MaxChildPeersPerRouter      = 5
	MaxMikrotikWGInterfaces     = 1 + MaxChildPeersPerRouter // 1 primary + up to 5 extra wgN interfaces
)

func effectiveMaxChildPeers(limits internalclient.SiteLimits) int {
	if limits.MaxChildPeersPerRouter == nil {
		return DefaultChildPeersPerRouter
	}
	if *limits.MaxChildPeersPerRouter < 0 {
		return 0
	}
	if *limits.MaxChildPeersPerRouter > MaxChildPeersPerRouter {
		return MaxChildPeersPerRouter
	}
	return *limits.MaxChildPeersPerRouter
}

type ExtraWGInterfaceInput struct {
	Name       string `json:"name,omitempty" maxLength:"100"`
	AssignedIP string `json:"assignedIp,omitempty" maxLength:"32"`
	Notes      string `json:"notes,omitempty" maxLength:"500"`
}

type CreateVPNPeerInput struct {
	Name              string
	PeerType          string                     // USER | MANAGEMENT | SITE
	AssignedIP        string                     // Optional; auto-allocated if empty (applies to primary endpoint)
	ConfigFormat      string                     // MIKROTIK (default for MANAGEMENT & SITE) | WIREGUARD
	DeviceTemplateKey string                     // Board template key when MIKROTIK (hap-lite, hap, hap-wan5, wap-r)
	AdminPassword     string                     // Optional/used only when MIKROTIK
	DeviceSettings    wireguard.MikrotikSettings // LAN / WAN setup groups, used only when MIKROTIK
	ExtraInterfaces   []ExtraWGInterfaceInput
	Notes             string
}

func (s *IAMService) CreateVPNPeer(ctx context.Context, siteID uuid.UUID, in CreateVPNPeerInput) (*VPNPeerView, []VPNPeerView, *VPNPeerConfigDownload, []string, error) {
	name := strings.TrimSpace(in.Name)
	if len(name) < 2 || len(name) > 100 {
		return nil, nil, nil, nil, api.NewValidationError("endpoint name must be 2 to 100 characters")
	}
	peerType := in.PeerType
	if peerType != wireguard.PeerTypeUser && peerType != wireguard.PeerTypeManagement && peerType != wireguard.PeerTypeSite {
		return nil, nil, nil, nil, api.ValidationErrorf("invalid peerType %q (allowed: USER, MANAGEMENT, SITE)", in.PeerType)
	}

	var (
		cfgFormat      = wireguard.ConfigFormatWireguard
		devTplPtr      *string
		devSettings    wireguard.MikrotikSettings
		adminPass      string
		extraSpecs     []ExtraWGInterfaceInput
		wgCount        = 1
		primaryWGIndex *int
	)
	if isRouterCapablePeerType(peerType) {
		fmtVal := strings.ToUpper(strings.TrimSpace(in.ConfigFormat))
		if fmtVal == "" {
			fmtVal = wireguard.ConfigFormatMikrotik
		}
		if fmtVal != wireguard.ConfigFormatMikrotik && fmtVal != wireguard.ConfigFormatWireguard {
			return nil, nil, nil, nil, api.ValidationErrorf("invalid configFormat %q (allowed: MIKROTIK, WIREGUARD)", fmtVal)
		}
		cfgFormat = fmtVal
		if cfgFormat == wireguard.ConfigFormatMikrotik {
			tplKey := strings.TrimSpace(in.DeviceTemplateKey)
			if tplKey == "" {
				tplKey = wireguard.DefaultMikrotikTemplateKey()
			}
			tpl, ok := wireguard.GetMikrotikTemplate(tplKey)
			if !ok {
				return nil, nil, nil, nil, api.ValidationErrorf("unknown device template %q", tplKey)
			}
			devTplPtr = &tplKey
			settings, err := in.DeviceSettings.Normalize(tpl)
			if err != nil {
				return nil, nil, nil, nil, api.WrapValidationError(err)
			}
			devSettings = settings
			if in.AdminPassword != "" {
				if _, err := wireguard.EscapeRouterOSString(in.AdminPassword); err != nil {
					return nil, nil, nil, nil, api.ValidationErrorf("invalid MikroTik admin password: %v", err)
				}
				adminPass = in.AdminPassword
			}
			if len(in.ExtraInterfaces) > 0 {
				if len(in.ExtraInterfaces) > MaxChildPeersPerRouter {
					return nil, nil, nil, nil, api.ValidationErrorf("a MikroTik router can have at most %d extra WireGuard interfaces", MaxChildPeersPerRouter)
				}
				extraSpecs = make([]ExtraWGInterfaceInput, len(in.ExtraInterfaces))
				for i, spec := range in.ExtraInterfaces {
					trimmed := strings.TrimSpace(spec.Name)
					if trimmed != "" && (len(trimmed) < 2 || len(trimmed) > 100) {
						return nil, nil, nil, nil, api.ValidationErrorf("extra interface %d name must be 2 to 100 characters", i+2)
					}
					extraSpecs[i] = ExtraWGInterfaceInput{
						Name:       trimmed,
						AssignedIP: strings.TrimSpace(spec.AssignedIP),
						Notes:      strings.TrimSpace(spec.Notes),
					}
				}
				wgCount = 1 + len(extraSpecs)
			}
			idx1 := 1
			primaryWGIndex = &idx1
		}
	}

	type generatedPeerCreds struct {
		pub        string
		secrets    models.VPNPeerSecrets
		encSecrets []byte
	}
	creds := make([]generatedPeerCreds, wgCount)
	for i := 0; i < wgCount; i++ {
		priv, pub, err := wireguard.GenerateKeypair()
		if err != nil {
			return nil, nil, nil, nil, err
		}
		psk, err := wireguard.GeneratePresharedKey()
		if err != nil {
			return nil, nil, nil, nil, err
		}
		sec := models.VPNPeerSecrets{
			PrivateKey:   priv,
			PresharedKey: psk,
		}
		if i == 0 {
			sec.AdminPassword = adminPass
		}
		enc, err := s.encryptPeerSecrets(sec)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		creds[i] = generatedPeerCreds{pub: pub, secrets: sec, encSecrets: enc}
	}

	var (
		srv        = new(models.SiteVPNServer)
		node       = new(models.VPNNode)
		peer       *models.SiteVPNPeer
		extraPeers []models.SiteVPNPeer
	)

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(srv).Where("site_id = ?", siteID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if err := tx.NewSelect().Model(node).Where("id = ?", srv.NodeID).Scan(ctx); err != nil {
			return err
		}
		site := new(models.Site)
		if err := tx.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if peerType == wireguard.PeerTypeSite {
			effectiveMax := MaxSiteRoutersPerSite
			if site.Limits.MaxRouters != nil && *site.Limits.MaxRouters < effectiveMax {
				effectiveMax = *site.Limits.MaxRouters
			}
			routerCount, err := tx.NewSelect().
				Table("site_vpn_peers").
				Where("site_id = ? AND peer_type = ? AND parent_peer_id IS NULL AND is_system = FALSE", siteID, wireguard.PeerTypeSite).
				Count(ctx)
			if err != nil {
				return err
			}
			if int(routerCount) >= effectiveMax {
				return fmt.Errorf("%w: physical site router limit reached (%d/%d)", ErrLimitExceeded, routerCount, effectiveMax)
			}
		}
		if peerType == wireguard.PeerTypeManagement {
			effectiveMax := MaxManagementRoutersPerSite
			if site.Limits.MaxRouters != nil && *site.Limits.MaxRouters < effectiveMax {
				effectiveMax = *site.Limits.MaxRouters
			}
			mgmtCount, err := tx.NewSelect().
				Table("site_vpn_peers").
				Where("site_id = ? AND peer_type = ? AND parent_peer_id IS NULL AND is_system = FALSE", siteID, wireguard.PeerTypeManagement).
				Count(ctx)
			if err != nil {
				return err
			}
			if int(mgmtCount) >= effectiveMax {
				return fmt.Errorf("%w: management router limit reached (%d/%d)", ErrLimitExceeded, mgmtCount, effectiveMax)
			}
		}
		if peerType == wireguard.PeerTypeUser {
			effectiveMax := MaxVpnUsersPerSite
			if site.Limits.MaxVpnUsers != nil && *site.Limits.MaxVpnUsers < effectiveMax {
				effectiveMax = *site.Limits.MaxVpnUsers
			}
			vpnUserCount, err := tx.NewSelect().
				Table("site_vpn_peers").
				Where("site_id = ? AND peer_type = ? AND is_system = FALSE", siteID, wireguard.PeerTypeUser).
				Count(ctx)
			if err != nil {
				return err
			}
			if int(vpnUserCount) >= effectiveMax {
				return fmt.Errorf("%w: VPN user config limit reached (%d/%d)", ErrLimitExceeded, vpnUserCount, effectiveMax)
			}
		}
		if len(extraSpecs) > 0 {
			maxChild := effectiveMaxChildPeers(site.Limits)
			if len(extraSpecs) > maxChild {
				return fmt.Errorf("%w: a router can have at most %d extra WireGuard interfaces", ErrLimitExceeded, maxChild)
			}
		}
		subnet16, err := netip.ParsePrefix(srv.SubnetCIDR)
		if err != nil {
			return err
		}

		var existingIPs []string
		if err := tx.NewSelect().Table("site_vpn_peers").Column("assigned_ip").Where("vpn_server_id = ?", srv.ID).Scan(ctx, &existingIPs); err != nil {
			return err
		}
		used := make(map[string]struct{}, len(existingIPs)+wgCount)
		for _, ip := range existingIPs {
			used[ip] = struct{}{}
		}

		var assignedAddr netip.Addr
		if strings.TrimSpace(in.AssignedIP) != "" {
			assignedAddr, err = wireguard.ValidatePeerIP(subnet16, peerType, in.AssignedIP)
			if err != nil {
				return api.WrapValidationError(err)
			}
			if _, taken := used[assignedAddr.String()]; taken {
				return fmt.Errorf("%w: IP %s is already assigned", ErrConflict, assignedAddr.String())
			}
		} else {
			assignedAddr, err = wireguard.AllocateNextPeerIP(subnet16, peerType, used)
			if err != nil {
				return api.WrapValidationError(err)
			}
		}
		used[assignedAddr.String()] = struct{}{}

		notes := strings.TrimSpace(in.Notes)
		peer = &models.SiteVPNPeer{
			ID:                uuid.New(),
			VPNServerID:       srv.ID,
			SiteID:            siteID,
			WgInterfaceIndex:  primaryWGIndex,
			Name:              name,
			PeerType:          peerType,
			IsSystem:          false,
			AssignedIP:        assignedAddr.String(),
			PublicKey:         creds[0].pub,
			SecretsEncrypted:  creds[0].encSecrets,
			IsEnabled:         true,
			ConfigFormat:      cfgFormat,
			DeviceTemplateKey: devTplPtr,
			DeviceSettings:    devSettings,
			Notes:             notes,
		}
		if _, err := tx.NewInsert().Model(peer).Exec(ctx); err != nil {
			return err
		}

		if len(extraSpecs) > 0 {
			parentID := peer.ID
			extraPeers = make([]models.SiteVPNPeer, 0, len(extraSpecs))
			for i, spec := range extraSpecs {
				ifaceIdx := i + 2
				var extraAddr netip.Addr
				if spec.AssignedIP != "" {
					extraAddr, err = wireguard.ValidatePeerIP(subnet16, peerType, spec.AssignedIP)
					if err != nil {
						return api.WrapValidationError(err)
					}
					if _, taken := used[extraAddr.String()]; taken {
						return fmt.Errorf("%w: IP %s is already assigned", ErrConflict, extraAddr.String())
					}
				} else {
					extraAddr, err = wireguard.AllocateNextPeerIP(subnet16, peerType, used)
					if err != nil {
						return api.WrapValidationError(err)
					}
				}
				used[extraAddr.String()] = struct{}{}
				extraName := spec.Name
				if extraName == "" {
					extraName = formatRouterExtraInterfaceName(name, ifaceIdx)
				}
				ep := models.SiteVPNPeer{
					ID:               uuid.New(),
					VPNServerID:      srv.ID,
					SiteID:           siteID,
					ParentPeerID:     &parentID,
					WgInterfaceIndex: &ifaceIdx,
					Name:             extraName,
					PeerType:         peerType,
					IsSystem:         false,
					AssignedIP:       extraAddr.String(),
					PublicKey:        creds[ifaceIdx-1].pub,
					SecretsEncrypted: creds[ifaceIdx-1].encSecrets,
					IsEnabled:        true,
					ConfigFormat:     wireguard.ConfigFormatMikrotik,
					Notes:            spec.Notes,
				}
				extraPeers = append(extraPeers, ep)
			}
			if _, err := tx.NewInsert().Model(&extraPeers).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, nil, nil, err
	}

	var warnings []string
	fullPayload, err := s.buildFullVPNServerPayload(ctx, srv)
	if err == nil {
		created := make([]vpnPeerWithSecrets, 0, 1+len(extraPeers))
		created = append(created, vpnPeerWithSecrets{Peer: *peer, Secrets: creds[0].secrets})
		for i := range extraPeers {
			created = append(created, vpnPeerWithSecrets{Peer: extraPeers[i], Secrets: creds[i+1].secrets})
		}
		pushFailed := false
		for _, item := range created {
			req := internalclient.VPNUpsertPeerRequest{
				Peer: internalclient.VPNPeerSyncSpec{
					PublicKey:    item.Peer.PublicKey,
					PresharedKey: item.Secrets.PresharedKey,
					AllowedIPs:   []string{item.Peer.AssignedIP + "/32"},
				},
				UpdatedServer: fullPayload,
			}
			if _, pushErr := s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+siteID.String()+"/peers", req, nil); pushErr != nil {
				slog.Warn("vpn_live_peer_upsert_failed", "site_id", siteID, "peer_id", item.Peer.ID, "node", node.Name, "error", pushErr)
				pushFailed = true
			}
		}
		if pushFailed {
			warnings = append(warnings, fmt.Sprintf("Saved endpoint(s), but node %s is temporarily unreachable. It will sync automatically.", node.Name))
		}
	} else {
		warnings = append(warnings, vpnPayloadBuildFailed(siteID, node.Name, err))
	}

	s.invalidateSiteCache(ctx, siteID)

	dl, err := s.renderPeerConfigObject(ctx, srv, node, peer, creds[0].secrets)
	if err != nil {
		return nil, nil, nil, warnings, err
	}
	nameMap := map[uuid.UUID]string{peer.ID: peer.Name}
	primaryView := buildVPNPeerView(*peer, true, nameMap)
	extraViews := make([]VPNPeerView, 0, len(extraPeers))
	for _, ep := range extraPeers {
		extraViews = append(extraViews, buildVPNPeerView(ep, true, nameMap))
	}
	return &primaryView, extraViews, dl, warnings, nil
}

func formatRouterExtraInterfaceName(routerName string, idx int) string {
	suffix := " - " + wireguard.MikrotikInterfaceName(idx)
	maxBase := 100 - len(suffix)
	base := routerName
	if len(base) > maxBase {
		base = strings.TrimSpace(base[:maxBase])
	}
	return base + suffix
}

type AddRouterWGInterfaceInput struct {
	Name       string // Optional; defaults to "<RouterName> - wg<N>"
	AssignedIP string // Optional; auto-allocated in parent's pool
	Notes      string // Optional
}

// AddRouterWireguardInterface adds an incremental WireGuard interface (wg2, wg3, ...) to an existing
// MikroTik router endpoint. It is stored as an extra VPN endpoint linked via parent_peer_id.
func (s *IAMService) AddRouterWireguardInterface(ctx context.Context, siteID, parentPeerID uuid.UUID, in AddRouterWGInterfaceInput) (*VPNPeerView, *VPNPeerConfigDownload, []string, error) {
	priv, pub, err := wireguard.GenerateKeypair()
	if err != nil {
		return nil, nil, nil, err
	}
	psk, err := wireguard.GeneratePresharedKey()
	if err != nil {
		return nil, nil, nil, err
	}
	secrets := models.VPNPeerSecrets{
		PrivateKey:   priv,
		PresharedKey: psk,
	}
	encSecrets, err := s.encryptPeerSecrets(secrets)
	if err != nil {
		return nil, nil, nil, err
	}

	var (
		srv    = new(models.SiteVPNServer)
		node   = new(models.VPNNode)
		parent = new(models.SiteVPNPeer)
		child  *models.SiteVPNPeer
	)

	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(srv).Where("site_id = ?", siteID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if err := tx.NewSelect().Model(node).Where("id = ?", srv.NodeID).Scan(ctx); err != nil {
			return err
		}
		if err := tx.NewSelect().Model(parent).Where("id = ? AND site_id = ?", parentPeerID, siteID).Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if parent.IsSystem || !isRouterCapablePeerType(parent.PeerType) || parent.ParentPeerID != nil || parent.ConfigFormat != wireguard.ConfigFormatMikrotik {
			return api.NewValidationError("extra WireGuard interfaces can only be added to a MikroTik router endpoint")
		}
		site := new(models.Site)
		if err := tx.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		// Ensure parent has wg_interface_index = 1 if missing
		maxIdx := 1
		if parent.WgInterfaceIndex != nil && *parent.WgInterfaceIndex > maxIdx {
			maxIdx = *parent.WgInterfaceIndex
		}
		var childIndices []int
		if err := tx.NewSelect().
			Table("site_vpn_peers").
			ColumnExpr("COALESCE(wg_interface_index, 0)").
			Where("parent_peer_id = ?", parent.ID).
			Scan(ctx, &childIndices); err != nil {
			return err
		}
		maxChild := effectiveMaxChildPeers(site.Limits)
		if len(childIndices) >= maxChild {
			return fmt.Errorf("%w: a router can have at most %d extra WireGuard interfaces", ErrLimitExceeded, maxChild)
		}
		for _, ci := range childIndices {
			if ci > maxIdx {
				maxIdx = ci
			}
		}
		nextIdx := maxIdx + 1

		peerName := strings.TrimSpace(in.Name)
		if peerName == "" {
			peerName = formatRouterExtraInterfaceName(parent.Name, nextIdx)
		} else if len(peerName) < 2 || len(peerName) > 100 {
			return api.NewValidationError("endpoint name must be 2 to 100 characters")
		}

		subnet16, err := netip.ParsePrefix(srv.SubnetCIDR)
		if err != nil {
			return err
		}
		var existingIPs []string
		if err := tx.NewSelect().Table("site_vpn_peers").Column("assigned_ip").Where("vpn_server_id = ?", srv.ID).Scan(ctx, &existingIPs); err != nil {
			return err
		}
		used := make(map[string]struct{}, len(existingIPs))
		for _, ip := range existingIPs {
			used[ip] = struct{}{}
		}

		var assignedAddr netip.Addr
		if strings.TrimSpace(in.AssignedIP) != "" {
			assignedAddr, err = wireguard.ValidatePeerIP(subnet16, parent.PeerType, in.AssignedIP)
			if err != nil {
				return api.WrapValidationError(err)
			}
			if _, taken := used[assignedAddr.String()]; taken {
				return fmt.Errorf("%w: IP %s is already assigned", ErrConflict, assignedAddr.String())
			}
		} else {
			assignedAddr, err = wireguard.AllocateNextPeerIP(subnet16, parent.PeerType, used)
			if err != nil {
				return api.WrapValidationError(err)
			}
		}

		pID := parent.ID
		child = &models.SiteVPNPeer{
			ID:               uuid.New(),
			VPNServerID:      srv.ID,
			SiteID:           siteID,
			ParentPeerID:     &pID,
			WgInterfaceIndex: &nextIdx,
			Name:             peerName,
			PeerType:         parent.PeerType,
			IsSystem:         false,
			AssignedIP:       assignedAddr.String(),
			PublicKey:        pub,
			SecretsEncrypted: encSecrets,
			IsEnabled:        true,
			ConfigFormat:     wireguard.ConfigFormatMikrotik,
			Notes:            strings.TrimSpace(in.Notes),
		}
		_, err = tx.NewInsert().Model(child).Exec(ctx)
		return err
	})
	if err != nil {
		return nil, nil, nil, err
	}

	var warnings []string
	fullPayload, err := s.buildFullVPNServerPayload(ctx, srv)
	if err == nil {
		req := internalclient.VPNUpsertPeerRequest{
			Peer: internalclient.VPNPeerSyncSpec{
				PublicKey:    child.PublicKey,
				PresharedKey: psk,
				AllowedIPs:   []string{child.AssignedIP + "/32"},
			},
			UpdatedServer: fullPayload,
		}
		if _, pushErr := s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+siteID.String()+"/peers", req, nil); pushErr != nil {
			slog.Warn("vpn_live_peer_upsert_failed", "site_id", siteID, "peer_id", child.ID, "node", node.Name, "error", pushErr)
			warnings = append(warnings, fmt.Sprintf("Saved interface endpoint, but node %s is temporarily unreachable. It will sync automatically.", node.Name))
		}
	} else {
		warnings = append(warnings, vpnPayloadBuildFailed(siteID, node.Name, err))
	}

	s.invalidateSiteCache(ctx, siteID)

	dl, err := s.renderPeerConfigObject(ctx, srv, node, child, secrets)
	if err != nil {
		return nil, nil, warnings, err
	}
	view := buildVPNPeerView(*child, true, map[uuid.UUID]string{parent.ID: parent.Name})
	return &view, dl, warnings, nil
}

type UpdateVPNPeerInput struct {
	Name              *string
	IsEnabled         *bool
	Notes             *string
	ConfigFormat      *string
	DeviceTemplateKey *string
	AdminPassword     *string
	DeviceSettings    *wireguard.MikrotikSettings // replaces the whole LAN / WAN setup when set
}

func dedupeStrings(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func (s *IAMService) UpdateVPNPeer(ctx context.Context, siteID, peerID uuid.UUID, in UpdateVPNPeerInput) (*VPNPeerView, []string, error) {
	srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return nil, nil, err
	}

	var (
		peer        models.SiteVPNPeer
		secrets     models.VPNPeerSecrets
		prevName    string
		prevEnabled bool
	)
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(&peer).Where("id = ? AND site_id = ?", peerID, siteID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if peer.IsSystem && in.IsEnabled != nil && !*in.IsEnabled {
			return api.NewValidationError("system VPN peers cannot be disabled")
		}

		prevName = peer.Name
		prevEnabled = peer.IsEnabled
		decSecrets, err := s.decryptPeerSecrets(peer.SecretsEncrypted)
		if err != nil {
			return err
		}
		secrets = decSecrets
		secretsChanged := false
		cols := []string{"updated_at"}

		if in.Name != nil {
			n := strings.TrimSpace(*in.Name)
			if len(n) < 2 || len(n) > 100 {
				return api.NewValidationError("endpoint name must be 2 to 100 characters")
			}
			peer.Name = n
			cols = append(cols, "name")
		}
		if in.Notes != nil {
			peer.Notes = strings.TrimSpace(*in.Notes)
			cols = append(cols, "notes")
		}
		if in.IsEnabled != nil {
			peer.IsEnabled = *in.IsEnabled
			cols = append(cols, "is_enabled")
		}

		routerInputProvided := in.ConfigFormat != nil || in.DeviceTemplateKey != nil || in.AdminPassword != nil || in.DeviceSettings != nil
		if peer.ParentPeerID != nil {
			// Extra WG interface on a router: device template & password belong to the parent router
			if routerInputProvided {
				return api.NewValidationError("device template, config format, router settings, and admin password are managed on the parent MikroTik router")
			}
		} else if isRouterCapablePeerType(peer.PeerType) && routerInputProvided {
			if in.ConfigFormat != nil {
				fmtVal := strings.ToUpper(strings.TrimSpace(*in.ConfigFormat))
				if fmtVal != wireguard.ConfigFormatMikrotik && fmtVal != wireguard.ConfigFormatWireguard {
					return api.ValidationErrorf("invalid configFormat %q", fmtVal)
				}
				if fmtVal == wireguard.ConfigFormatWireguard {
					childCount, err := tx.NewSelect().Table("site_vpn_peers").Where("parent_peer_id = ?", peer.ID).Count(ctx)
					if err != nil {
						return err
					}
					if childCount > 0 {
						return api.NewValidationError("remove extra WireGuard interfaces from this router before switching to standard WireGuard")
					}
					peer.DeviceTemplateKey = nil
					peer.DeviceSettings = wireguard.MikrotikSettings{}
					peer.WgInterfaceIndex = nil
					if secrets.AdminPassword != "" || secrets.ServicePassword != "" {
						secrets.AdminPassword = ""
						secrets.ServicePassword = ""
						secretsChanged = true
					}
				} else {
					if peer.DeviceTemplateKey == nil {
						def := wireguard.DefaultMikrotikTemplateKey()
						peer.DeviceTemplateKey = &def
					}
					if peer.WgInterfaceIndex == nil {
						idx1 := 1
						peer.WgInterfaceIndex = &idx1
					}
				}
				peer.ConfigFormat = fmtVal
				cols = append(cols, "config_format", "device_template_key", "device_settings", "wg_interface_index")
			}
			if peer.ConfigFormat == wireguard.ConfigFormatMikrotik {
				if peer.WgInterfaceIndex == nil {
					idx1 := 1
					peer.WgInterfaceIndex = &idx1
					cols = append(cols, "wg_interface_index")
				}
				if in.DeviceTemplateKey != nil {
					tplKey := strings.TrimSpace(*in.DeviceTemplateKey)
					if _, ok := wireguard.GetMikrotikTemplate(tplKey); !ok {
						return api.ValidationErrorf("unknown device template %q", tplKey)
					}
					peer.DeviceTemplateKey = &tplKey
					cols = append(cols, "device_template_key")
				}
				// Re-check the settings against the (possibly new) template, e.g. a static WAN
				// is refused when switching to a board without a wired WAN port.
				if peer.DeviceTemplateKey == nil {
					def := wireguard.DefaultMikrotikTemplateKey()
					peer.DeviceTemplateKey = &def
					cols = append(cols, "device_template_key")
				}
				tpl, ok := wireguard.GetMikrotikTemplate(*peer.DeviceTemplateKey)
				if !ok {
					return api.ValidationErrorf("unknown device template %q", *peer.DeviceTemplateKey)
				}
				settings := peer.DeviceSettings
				if in.DeviceSettings != nil {
					settings = *in.DeviceSettings
				}
				normalized, err := settings.Normalize(tpl)
				if err != nil {
					return api.WrapValidationError(err)
				}
				peer.DeviceSettings = normalized
				cols = append(cols, "device_settings")
				if in.AdminPassword != nil {
					if *in.AdminPassword != "" {
						if _, err := wireguard.EscapeRouterOSString(*in.AdminPassword); err != nil {
							return api.ValidationErrorf("invalid MikroTik admin password: %v", err)
						}
					}
					secrets.AdminPassword = *in.AdminPassword
					secretsChanged = true
				}
			}
		}

		if secretsChanged {
			enc, err := s.encryptPeerSecrets(secrets)
			if err != nil {
				return err
			}
			peer.SecretsEncrypted = enc
			cols = append(cols, "secrets_encrypted")
		}
		peer.UpdatedAt = time.Now().UTC()
		if _, err := tx.NewUpdate().Model(&peer).
			Column(dedupeStrings(cols)...).
			WherePK().Exec(ctx); err != nil {
			return err
		}
		if peer.Name != prevName {
			if _, err := tx.NewUpdate().Model((*models.SitePortalEndpoint)(nil)).
				Set("label = ?", peer.Name).
				Where("vpn_peer_id = ?", peer.ID).
				Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}

	var warnings []string
	if peer.IsEnabled != prevEnabled {
		s.invalidateSiteCache(ctx, siteID)
		warnings = s.syncVPNPeerEnabledState(ctx, srv, node, peer, secrets.PresharedKey, true)
	}

	details, err := s.GetSiteVPNDetails(ctx, siteID, true)
	if err != nil {
		return nil, warnings, err
	}
	for i := range details.Peers {
		if details.Peers[i].ID == peer.ID {
			return &details.Peers[i], warnings, nil
		}
	}
	return nil, warnings, ErrNotFound
}

type OperatorUpdateVPNPeerInput struct {
	Name      *string
	Notes     *string
	IsEnabled *bool
}

func vpnPeerSyncWarning(enabled bool, nodeName string, includeNodeName bool) string {
	if includeNodeName {
		if enabled {
			return fmt.Sprintf("Updated peer, but node %s will sync when online.", nodeName)
		}
		return fmt.Sprintf("Disabled peer, but node %s will sync when online.", nodeName)
	}
	if enabled {
		return "Updated endpoint, but the VPN server will sync automatically when reachable."
	}
	return "Disabled endpoint, but the VPN server will sync automatically when reachable."
}

func vpnPayloadBuildWarning(siteID uuid.UUID, nodeName string, err error, includeNodeName bool) string {
	if includeNodeName {
		return vpnPayloadBuildFailed(siteID, nodeName, err)
	}
	slog.Warn("vpn_build_payload_failed", "site_id", siteID, "node", nodeName, "error", err)
	return "Saved, but the change could not be pushed to the VPN server right now. It will sync automatically."
}

func (s *IAMService) syncVPNPeerEnabledState(
	ctx context.Context,
	srv *models.SiteVPNServer,
	node *models.VPNNode,
	peer models.SiteVPNPeer,
	presharedKey string,
	includeNodeName bool,
) []string {
	var warnings []string
	fullPayload, err := s.buildFullVPNServerPayload(ctx, srv)
	if err != nil {
		return append(warnings, vpnPayloadBuildWarning(srv.SiteID, node.Name, err, includeNodeName))
	}

	if peer.IsEnabled {
		req := internalclient.VPNUpsertPeerRequest{
			Peer: internalclient.VPNPeerSyncSpec{
				PublicKey:    peer.PublicKey,
				PresharedKey: presharedKey,
				AllowedIPs:   []string{peer.AssignedIP + "/32"},
			},
			UpdatedServer: fullPayload,
		}
		if _, err := s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+srv.SiteID.String()+"/peers", req, nil); err != nil {
			slog.Warn("vpn_peer_sync_failed", "site_id", srv.SiteID, "peer_id", peer.ID, "node", node.Name, "enabled", true, "error", err)
			warnings = append(warnings, vpnPeerSyncWarning(true, node.Name, includeNodeName))
		}
	} else {
		req := internalclient.VPNRemovePeerRequest{
			PublicKey:     peer.PublicKey,
			UpdatedServer: fullPayload,
		}
		if _, err := s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+srv.SiteID.String()+"/peers/remove", req, nil); err != nil {
			slog.Warn("vpn_peer_sync_failed", "site_id", srv.SiteID, "peer_id", peer.ID, "node", node.Name, "enabled", false, "error", err)
			warnings = append(warnings, vpnPeerSyncWarning(false, node.Name, includeNodeName))
		}
	}
	return warnings
}

// OperatorUpdateVPNPeer lets a Site Operator rename, annotate, or enable/disable any non-system VPN endpoint on a managed site.
// Hidden system peers return ErrNotFound to prevent UUID enumeration.
func (s *IAMService) OperatorUpdateVPNPeer(ctx context.Context, siteID, peerID uuid.UUID, in OperatorUpdateVPNPeerInput) (*VPNPeerView, []string, error) {
	var (
		peer         models.SiteVPNPeer
		prevEnabled  bool
		presharedKey string
	)
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(&peer).Where("id = ? AND site_id = ?", peerID, siteID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if peer.IsSystem {
			return ErrNotFound
		}

		prevName := peer.Name
		prevEnabled = peer.IsEnabled
		cols := []string{"updated_at"}
		if in.Name != nil {
			n := strings.TrimSpace(*in.Name)
			if len(n) < 2 || len(n) > 100 {
				return api.NewValidationError("endpoint name must be 2 to 100 characters")
			}
			peer.Name = n
			cols = append(cols, "name")
		}
		if in.Notes != nil {
			trimmedNotes := strings.TrimSpace(*in.Notes)
			if len(trimmedNotes) > 500 {
				return api.NewValidationError("notes must be 500 characters or fewer")
			}
			peer.Notes = trimmedNotes
			cols = append(cols, "notes")
		}
		if in.IsEnabled != nil {
			peer.IsEnabled = *in.IsEnabled
			cols = append(cols, "is_enabled")
			if peer.IsEnabled && !prevEnabled {
				decSecrets, err := s.decryptPeerSecrets(peer.SecretsEncrypted)
				if err != nil {
					return err
				}
				presharedKey = decSecrets.PresharedKey
			}
		}

		peer.UpdatedAt = time.Now().UTC()
		if _, err := tx.NewUpdate().Model(&peer).
			Column(cols...).
			WherePK().Exec(ctx); err != nil {
			return err
		}
		if peer.Name != prevName {
			if _, err := tx.NewUpdate().Model((*models.SitePortalEndpoint)(nil)).
				Set("label = ?", peer.Name).
				Where("vpn_peer_id = ?", peer.ID).
				Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}

	var warnings []string
	if peer.IsEnabled != prevEnabled {
		s.invalidateSiteCache(ctx, siteID)
		srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
		if err != nil {
			slog.Warn("vpn_operator_peer_sync_server_lookup_failed", "site_id", siteID, "peer_id", peer.ID, "error", err)
			warnings = append(warnings, "Saved, but the change could not be pushed to the VPN server right now. It will sync automatically.")
		} else {
			warnings = s.syncVPNPeerEnabledState(ctx, srv, node, peer, presharedKey, false)
		}
	}

	details, err := s.GetSiteVPNDetails(ctx, siteID, false)
	if err != nil {
		return nil, warnings, err
	}
	for i := range details.Peers {
		if details.Peers[i].ID == peer.ID {
			return &details.Peers[i], warnings, nil
		}
	}
	return nil, warnings, ErrNotFound
}

func (s *IAMService) RotateVPNPeerKeys(ctx context.Context, siteID, peerID uuid.UUID) (*VPNPeerView, *VPNPeerConfigDownload, []string, error) {
	srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return nil, nil, nil, err
	}

	peer := new(models.SiteVPNPeer)
	var (
		oldPubKey  string
		newPSK     string
		newSecrets models.VPNPeerSecrets
	)
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(peer).Where("id = ? AND site_id = ?", peerID, siteID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		oldPubKey = peer.PublicKey
		oldSecrets, err := s.decryptPeerSecrets(peer.SecretsEncrypted)
		if err != nil {
			return err
		}
		newPriv, newPub, err := wireguard.GenerateKeypair()
		if err != nil {
			return err
		}
		psk, err := wireguard.GeneratePresharedKey()
		if err != nil {
			return err
		}
		newPSK = psk
		// Copy so every non-key secret (admin and service passwords) survives the rotation.
		newSecrets = oldSecrets
		newSecrets.PrivateKey = newPriv
		newSecrets.PresharedKey = newPSK
		encSecrets, err := s.encryptPeerSecrets(newSecrets)
		if err != nil {
			return err
		}

		peer.PublicKey = newPub
		peer.SecretsEncrypted = encSecrets
		peer.UpdatedAt = time.Now().UTC()
		_, err = tx.NewUpdate().Model(peer).Column("public_key", "secrets_encrypted", "updated_at").WherePK().Exec(ctx)
		return err
	}); err != nil {
		return nil, nil, nil, err
	}

	// The old keys are gone: finish even if the browser hung up, or the site's relay runner is left with a dead key.
	ctx = context.WithoutCancel(ctx)

	var warnings []string
	if peer.IsEnabled {
		if fullPayload, err := s.buildFullVPNServerPayload(ctx, srv); err == nil {
			req := internalclient.VPNUpsertPeerRequest{
				Peer: internalclient.VPNPeerSyncSpec{
					PublicKey:    peer.PublicKey,
					PresharedKey: newPSK,
					AllowedIPs:   []string{peer.AssignedIP + "/32"},
				},
				ReplacePublicKey: oldPubKey,
				UpdatedServer:    fullPayload,
			}
			if _, pushErr := s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+siteID.String()+"/peers", req, nil); pushErr != nil {
				warnings = append(warnings, fmt.Sprintf("Rotated keys in DB, but node %s will sync when online.", node.Name))
			}
		} else {
			warnings = append(warnings, vpnPayloadBuildFailed(siteID, node.Name, err))
		}
	}

	if peer.PeerType == wireguard.PeerTypeSystemRelay {
		if err := s.refreshSystemRelayConf(ctx, siteID); err != nil {
			warnings = append(warnings, "System relay runner reconfiguration will retry automatically.")
		}
	}

	var dl *VPNPeerConfigDownload
	if peer.PeerType != wireguard.PeerTypeSystemRelay {
		dl, err = s.renderPeerConfigObject(ctx, srv, node, peer, newSecrets)
		if err != nil {
			return nil, nil, warnings, err
		}
	}

	details, err := s.GetSiteVPNDetails(ctx, siteID, true)
	if err != nil {
		return nil, dl, warnings, err
	}
	for i := range details.Peers {
		if details.Peers[i].ID == peer.ID {
			return &details.Peers[i], dl, warnings, nil
		}
	}
	return nil, dl, warnings, ErrNotFound
}

func (s *IAMService) DeleteVPNPeer(ctx context.Context, siteID, peerID uuid.UUID) ([]string, error) {
	srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return nil, err
	}
	peer := new(models.SiteVPNPeer)
	if err := s.db.NewSelect().Model(peer).Where("id = ? AND site_id = ?", peerID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if peer.IsSystem {
		return nil, ErrForbidden
	}

	// Collect IDs and public keys of any child WG interfaces before ON DELETE CASCADE removes them
	deletedPeerIDs := []uuid.UUID{peer.ID}
	pubKeysToRevoke := []string{peer.PublicKey}
	var childPeers []struct {
		ID        uuid.UUID `bun:"id"`
		PublicKey string    `bun:"public_key"`
	}
	if err := s.db.NewSelect().
		Table("site_vpn_peers").
		Column("id", "public_key").
		Where("parent_peer_id = ?", peer.ID).
		Scan(ctx, &childPeers); err == nil && len(childPeers) > 0 {
		for _, cp := range childPeers {
			deletedPeerIDs = append(deletedPeerIDs, cp.ID)
			pubKeysToRevoke = append(pubKeysToRevoke, cp.PublicKey)
		}
	}

	var affectedPortalIDs []uuid.UUID
	_ = s.db.NewSelect().
		Table("site_portal_endpoints").
		ColumnExpr("DISTINCT portal_id").
		Where("vpn_peer_id IN (?)", bun.List(deletedPeerIDs)).
		Scan(ctx, &affectedPortalIDs)

	if _, err := s.db.NewDelete().Model(peer).WherePK().Exec(ctx); err != nil {
		return nil, err
	}
	s.invalidateSiteCache(ctx, siteID)

	warnings := s.syncAffectedPortals(ctx, siteID, affectedPortalIDs, true)
	fullPayload, err := s.buildFullVPNServerPayload(ctx, srv)
	if err != nil {
		slog.Warn("vpn_peer_delete_build_payload_failed", "site_id", siteID, "peer_id", peerID, "error", err)
		warnings = append(warnings, fmt.Sprintf("Removed peer from database, but could not push live revoke to node %s; it will sync automatically.", node.Name))
		return warnings, nil
	}
	revokeFailed := false
	for _, pubKey := range pubKeysToRevoke {
		req := internalclient.VPNRemovePeerRequest{
			PublicKey:     pubKey,
			UpdatedServer: fullPayload,
		}
		if _, err := s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+siteID.String()+"/peers/remove", req, nil); err != nil {
			slog.Warn("vpn_live_peer_remove_failed", "site_id", siteID, "peer_id", peerID, "node", node.Name, "error", err)
			revokeFailed = true
		}
	}
	if revokeFailed {
		warnings = append(warnings, fmt.Sprintf("Removed peer from database, but node %s was unreachable for live revoke; peer will be revoked automatically when the node reconnects.", node.Name))
	}
	return warnings, nil
}
