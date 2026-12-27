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
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
)

// SiteVPNServerView combines a site's managed WireGate config with observed runtime status and aggregate peer counts.
type SiteVPNServerView struct {
	ID             uuid.UUID  `json:"id"`
	SiteID         uuid.UUID  `json:"siteId"`
	SiteName       string     `json:"siteName,omitempty"`
	SiteSlug       string     `json:"siteSlug,omitempty"`
	NodeID         uuid.UUID  `json:"nodeId"`
	NodeName       string     `json:"nodeName"`
	NodeLabel      string     `json:"nodeLabel"`
	PublicHost     string     `json:"publicHost"`
	ListenPort     int        `json:"listenPort"`
	SubnetCIDR     string     `json:"subnetCidr"`
	ServerIP       string     `json:"serverIp"`
	MTU            int        `json:"mtu"`
	PublicKey      string     `json:"publicKey"`
	IsActive       bool       `json:"isActive"`
	Status         string     `json:"status"`
	ObservedState  string     `json:"observedState,omitempty"`
	UptimeSeconds  int64      `json:"uptimeSeconds"`
	RxBytes        uint64     `json:"rxBytes"`
	TxBytes        uint64     `json:"txBytes"`
	ConnectedPeers int        `json:"connectedPeers"`
	TotalPeers     int        `json:"totalPeers"`
	LastCheckedAt  *time.Time `json:"lastCheckedAt,omitempty"`
	LastError      string     `json:"lastError,omitempty"`
}

type SiteVPNDetails struct {
	Server SiteVPNServerView `json:"server"`
	Peers  []VPNPeerView     `json:"peers"`
}

// Managed site creation

func (s *IAMService) createManagedSite(ctx context.Context, in CreateSiteInput) (*models.Site, []string, error) {
	subnetStr := strings.TrimSpace(in.VPNSubnetCIDR)
	if subnetStr == "" {
		subnetStr = "172.22.0.0/16"
	}
	subnet16, err := wireguard.ParseSubnet16(subnetStr, s.cfg.ReservedCIDRs)
	if err != nil {
		return nil, nil, api.WrapValidationError(err)
	}
	mtu := in.VPNMTU
	if mtu == 0 {
		mtu = 1420
	}
	if mtu < 1280 || mtu > 1420 {
		return nil, nil, api.ValidationErrorf("VPN MTU %d must be between 1280 and 1420", mtu)
	}

	slug := sanitizeSlug(in.Slug)
	if slug == "" {
		slug = sanitizeSlug(in.Name)
	}

	srvPriv, srvPub, err := wireguard.GenerateKeypair()
	if err != nil {
		return nil, nil, err
	}
	relayPriv, relayPub, err := wireguard.GenerateKeypair()
	if err != nil {
		return nil, nil, err
	}
	relayPSK, err := wireguard.GeneratePresharedKey()
	if err != nil {
		return nil, nil, err
	}
	adminPriv, adminPub, err := wireguard.GenerateKeypair()
	if err != nil {
		return nil, nil, err
	}
	adminPSK, err := wireguard.GeneratePresharedKey()
	if err != nil {
		return nil, nil, err
	}

	encSrvPriv, err := s.wgCipher.Encrypt([]byte(srvPriv))
	if err != nil {
		return nil, nil, fmt.Errorf("encrypt vpn server private key: %w", err)
	}
	encRelaySecrets, err := s.encryptPeerSecrets(models.VPNPeerSecrets{
		PrivateKey:   relayPriv,
		PresharedKey: relayPSK,
	})
	if err != nil {
		return nil, nil, err
	}
	encAdminSecrets, err := s.encryptPeerSecrets(models.VPNPeerSecrets{
		PrivateKey:   adminPriv,
		PresharedKey: adminPSK,
	})
	if err != nil {
		return nil, nil, err
	}

	deviceCIDRs, err := wireguard.DeviceRangeCIDRs(subnet16)
	if err != nil {
		return nil, nil, err
	}

	siteID := uuid.New()
	serverIP := wireguard.ServerIP(subnet16).String()
	relayIP := wireguard.SystemRelayIP(subnet16).String()
	adminIP := wireguard.SystemAdminIP(subnet16).String()

	var (
		site          *models.Site
		vpnNode       = new(models.VPNNode)
		tunnelNode    *models.VPNNode
		relayConfText string
		vpnPayload    internalclient.VPNServerConfPayload
		warnings      []string
	)

	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// This tx locks up to two node rows (VPN node, tunnel node). Taking every node row in id order first means two
		// creates with swapped nodes queue instead of deadlocking; the per-node FOR UPDATEs below then re-lock rows
		// this tx already holds.
		// ponytail: serializes all site creates, fine for an admin-only operation on a handful of nodes.
		var nodeIDs []uuid.UUID
		if err := tx.NewSelect().Model((*models.VPNNode)(nil)).Column("id").Order("id").For("UPDATE").Scan(ctx, &nodeIDs); err != nil {
			return err
		}

		// Resolve target VPN server node (must be active with VPN servers enabled)
		qVPN := tx.NewSelect().Model(vpnNode)
		if in.VPNNodeID != nil && *in.VPNNodeID != uuid.Nil {
			qVPN = qVPN.Where("id = ?", *in.VPNNodeID)
		} else {
			qVPN = qVPN.Where("is_active = TRUE AND enable_vpn_servers = TRUE").Order("created_at ASC").Limit(1)
		}
		if err := qVPN.For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return api.NewValidationError("no active orchestrator with VPN server deployment enabled")
			}
			return err
		}
		if !vpnNode.IsActive {
			return api.ValidationErrorf("selected VPN orchestrator %q is frozen", vpnNode.Name)
		}
		if !vpnNode.EnableVPNServers {
			return api.ValidationErrorf("orchestrator %q does not have VPN server deployment enabled", vpnNode.Name)
		}

		// Resolve target tunnel node (same node or a separate orchestrator)
		if in.TunnelNodeID != nil && *in.TunnelNodeID == vpnNode.ID {
			if !vpnNode.EnableTunnels {
				return api.ValidationErrorf("orchestrator %q does not have tunnel deployment enabled", vpnNode.Name)
			}
			tunnelNode = vpnNode
		} else if in.TunnelNodeID != nil && *in.TunnelNodeID != uuid.Nil {
			tn := new(models.VPNNode)
			if err := tx.NewSelect().Model(tn).Where("id = ?", *in.TunnelNodeID).For("UPDATE").Scan(ctx); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return api.NewValidationError("selected tunnel orchestrator not found")
				}
				return err
			}
			if !tn.IsActive {
				return api.ValidationErrorf("selected tunnel orchestrator %q is frozen", tn.Name)
			}
			if !tn.EnableTunnels {
				return api.ValidationErrorf("orchestrator %q does not have tunnel deployment enabled", tn.Name)
			}
			tunnelNode = tn
		} else if vpnNode.EnableTunnels {
			tunnelNode = vpnNode
		} else {
			tn := new(models.VPNNode)
			if err := tx.NewSelect().Model(tn).Where("is_active = TRUE AND enable_tunnels = TRUE").Order("created_at ASC").Limit(1).For("UPDATE").Scan(ctx); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return api.NewValidationError("no active orchestrator with tunnel deployment enabled")
				}
				return err
			}
			tunnelNode = tn
		}

		tunnelGRPCPort, err := allocateTunnelPortTx(ctx, tx, tunnelNode)
		if err != nil {
			return err
		}

		// Allocate or validate unique VPN UDP listen port on vpnNode
		var usedPorts []int
		if err := tx.NewSelect().Table("site_vpn_servers").Column("listen_port").Where("node_id = ?", vpnNode.ID).Scan(ctx, &usedPorts); err != nil {
			return err
		}
		usedSet := make(map[int]struct{}, len(usedPorts))
		for _, p := range usedPorts {
			usedSet[p] = struct{}{}
		}
		listenPort := in.VPNListenPort
		if listenPort > 0 {
			if listenPort < vpnNode.PortMin || listenPort > vpnNode.PortMax {
				return api.ValidationErrorf("listenPort %d is outside orchestrator %s pool (%d-%d)", listenPort, vpnNode.Name, vpnNode.PortMin, vpnNode.PortMax)
			}
			if _, taken := usedSet[listenPort]; taken {
				return fmt.Errorf("%w: port %d is already in use on orchestrator %s", ErrConflict, listenPort, vpnNode.Name)
			}
		} else {
			for p := vpnNode.PortMin; p <= vpnNode.PortMax; p++ {
				if _, taken := usedSet[p]; !taken {
					listenPort = p
					break
				}
			}
			if listenPort == 0 {
				return api.ValidationErrorf("no free UDP ports left on orchestrator %s (%d-%d)", vpnNode.Name, vpnNode.PortMin, vpnNode.PortMax)
			}
		}

		// Build WireRelay client config (same node uses Docker DNS; separate nodes use vpnNode.AccessHost:port)
		relayEndpointHost, relayEndpointPort := relayEndpointForNodes(vpnNode, tunnelNode, siteID, listenPort)
		relayConfText = wireguard.BuildClientConfig(wireguard.ClientConfigParams{
			PrivateKey:          relayPriv,
			AddressIP:           relayIP,
			MTU:                 mtu,
			ServerPublicKey:     srvPub,
			PresharedKey:        relayPSK,
			EndpointHost:        relayEndpointHost,
			EndpointPort:        relayEndpointPort,
			AllowedIPs:          deviceCIDRs,
			PersistentKeepalive: 25,
		})
		encRelayConf, err := s.wgCipher.Encrypt([]byte(relayConfText))
		if err != nil {
			return fmt.Errorf("encrypt relay conf: %w", err)
		}

		tunnelNodeID := tunnelNode.ID
		site = &models.Site{
			ID:                     siteID,
			Name:                   strings.TrimSpace(in.Name),
			Slug:                   slug,
			VPNMode:                models.VPNModeManaged,
			TunnelNodeID:           tunnelNodeID,
			TunnelGRPCPort:         tunnelGRPCPort,
			WireguardConfEncrypted: encRelayConf,
			WireguardMeta: wireguard.Meta{
				PublicKey:           srvPub,
				ClientPublicKey:     relayPub,
				EndpointHost:        vpnNode.PublicHost,
				EndpointPort:        listenPort,
				LanSubnets:          deviceCIDRs,
				ConfFingerprint:     wireguard.ConfFingerprint(relayConfText),
				MTU:                 mtu,
				PersistentKeepalive: 25,
			},
			VncEnabled:     in.VncEnabled,
			WebviewEnabled: in.WebviewEnabled,
			IsActive:       in.Activate,
			Limits:         in.Limits,
			Status:         "UNKNOWN",
			HandshakeState: "UNSPECIFIED",
		}
		if _, err := tx.NewInsert().Model(site).Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return ErrConflict
			}
			return err
		}

		vpnSrv := &models.SiteVPNServer{
			ID:                  uuid.New(),
			SiteID:              siteID,
			NodeID:              vpnNode.ID,
			ListenPort:          listenPort,
			SubnetCIDR:          subnet16.String(),
			ServerIP:            serverIP,
			MTU:                 mtu,
			PrivateKeyEncrypted: encSrvPriv,
			PublicKey:           srvPub,
			IsActive:            true,
		}
		if _, err := tx.NewInsert().Model(vpnSrv).Exec(ctx); err != nil {
			return err
		}

		systemPeers := []models.SiteVPNPeer{
			{
				ID:               uuid.New(),
				VPNServerID:      vpnSrv.ID,
				SiteID:           siteID,
				Name:             "WireDeck System Relay",
				PeerType:         wireguard.PeerTypeSystemRelay,
				IsSystem:         true,
				AssignedIP:       relayIP,
				PublicKey:        relayPub,
				SecretsEncrypted: encRelaySecrets,
				IsEnabled:        true,
				ConfigFormat:     wireguard.ConfigFormatWireguard,
				Notes:            "Auto-managed WireRelay tunnel client for WebView and WebVNC",
			},
			{
				ID:               uuid.New(),
				VPNServerID:      vpnSrv.ID,
				SiteID:           siteID,
				Name:             "Platform Admin Operator",
				PeerType:         wireguard.PeerTypeSystemAdmin,
				IsSystem:         true,
				AssignedIP:       adminIP,
				PublicKey:        adminPub,
				SecretsEncrypted: encAdminSecrets,
				IsEnabled:        true,
				ConfigFormat:     wireguard.ConfigFormatWireguard,
				Notes:            "Auto-managed Platform Admin direct VPN access client",
			},
		}
		if _, err := tx.NewInsert().Model(&systemPeers).Exec(ctx); err != nil {
			return err
		}

		vpnPayload = buildVPNServerConfPayload(vpnSrv, srvPriv, []vpnPeerWithSecrets{
			{Peer: systemPeers[0], Secrets: models.VPNPeerSecrets{PrivateKey: relayPriv, PresharedKey: relayPSK}},
			{Peer: systemPeers[1], Secrets: models.VPNPeerSecrets{PrivateKey: adminPriv, PresharedKey: adminPSK}},
		})
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	// Provision site-vpn first (best-effort; node syncs automatically if offline)
	if _, err := s.vpnNodeClient(vpnNode).DoJSON(ctx, http.MethodPut, "/vpn-servers/"+siteID.String(), vpnPayload, nil); err != nil {
		slog.Warn("vpn_server_sync_on_create_failed", "site_id", siteID, "node", vpnNode.Name, "error", err)
		warnings = append(warnings, fmt.Sprintf("VPN orchestrator %s could not be reached immediately; it will sync automatically when online.", vpnNode.Name))
	}

	// Provision WireRelay tunnel on assigned tunnel orchestrator if site is active
	if site.IsActive {
		if err := s.syncRunner(ctx, site, relayConfText); err != nil {
			slog.Warn("runner_sync_on_managed_create_failed", "site_id", siteID, "node", tunnelNode.Name, "error", err)
			warnings = append(warnings, fmt.Sprintf("Tunnel orchestrator %s sync will retry automatically on next reconcile.", tunnelNode.Name))
		}
	}

	s.invalidateSiteCache(ctx, site.ID)
	s.hydrateSiteRuntime(ctx, site)
	return site, warnings, nil
}

func relayEndpointForNodes(vpnNode, tunnelNode *models.VPNNode, siteID uuid.UUID, listenPort int) (string, int) {
	// Same orchestrator node: connect directly over the shared local Docker network (avoids hairpin NAT).
	if vpnNode != nil && tunnelNode != nil && vpnNode.ID == tunnelNode.ID {
		return fmt.Sprintf("site-vpn-%s", siteID.String()), 51820
	}
	host := ""
	if vpnNode != nil {
		host = strings.TrimSpace(vpnNode.AccessHost)
		if host == "" {
			host = strings.TrimSpace(vpnNode.PublicHost)
		}
	}
	return host, listenPort
}

// Managed VPN server lifecycle

func (s *IAMService) SetSiteVPNActive(ctx context.Context, siteID uuid.UUID, active bool) (*SiteVPNDetails, error) {
	srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return nil, err
	}
	srv.IsActive = active
	srv.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(srv).Column("is_active", "updated_at").WherePK().Exec(ctx); err != nil {
		return nil, err
	}

	payload, err := s.buildFullVPNServerPayload(ctx, srv)
	if err != nil {
		return nil, err
	}
	if _, err := s.vpnNodeClient(node).DoJSON(ctx, http.MethodPut, "/vpn-servers/"+siteID.String(), payload, nil); err != nil {
		return nil, fmt.Errorf("sync vpn server state on node %s: %w", node.Name, err)
	}
	return s.GetSiteVPNDetails(ctx, siteID, true)
}

func (s *IAMService) RestartSiteVPN(ctx context.Context, siteID uuid.UUID) error {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if !site.IsActive {
		return fmt.Errorf("%w: cannot restart VPN server for a disabled site", ErrConflict)
	}
	_, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return err
	}
	_, err = s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+siteID.String()+"/restart", nil, nil)
	return err
}

// Managed VPN details

func (s *IAMService) GetSiteVPNDetails(ctx context.Context, siteID uuid.UUID, includeSystem bool) (*SiteVPNDetails, error) {
	srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return nil, err
	}

	var peers []models.SiteVPNPeer
	q := s.db.NewSelect().Model(&peers).Where("vpn_server_id = ?", srv.ID)
	if !includeSystem {
		q = q.Where("is_system = FALSE")
	}
	if err := q.Order("is_system DESC", "peer_type ASC", "created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}

	var rt *valkey.VPNServerRuntime
	if s.vk != nil {
		if r, ok, err := valkey.GetJSON[valkey.VPNServerRuntime](ctx, s.vk, valkey.KeyVPNRuntime(siteID)); err == nil && ok {
			rt = &r
		}
	}
	peerRTByPub := make(map[string]valkey.VPNPeerRuntime)
	if rt != nil {
		for _, pr := range rt.Peers {
			peerRTByPub[pr.PublicKey] = pr
		}
	}

	srvView := SiteVPNServerView{
		ID:         srv.ID,
		SiteID:     srv.SiteID,
		NodeID:     node.ID,
		NodeName:   node.Name,
		NodeLabel:  node.Label,
		PublicHost: node.PublicHost,
		ListenPort: srv.ListenPort,
		SubnetCIDR: srv.SubnetCIDR,
		ServerIP:   srv.ServerIP,
		MTU:        srv.MTU,
		PublicKey:  srv.PublicKey,
		IsActive:   srv.IsActive,
		Status:     "UNKNOWN",
		TotalPeers: len(peers),
	}
	if !srv.IsActive {
		srvView.Status = "OFFLINE"
	}
	if rt != nil {
		if rt.Status != "" {
			srvView.Status = rt.Status
		}
		srvView.ObservedState = rt.ObservedState
		srvView.UptimeSeconds = rt.UptimeSeconds
		srvView.RxBytes = rt.RxBytes
		srvView.TxBytes = rt.TxBytes
		srvView.LastCheckedAt = rt.LastCheckedAt
		srvView.LastError = rt.LastError
	}

	peerNameByID := make(map[uuid.UUID]string, len(peers))
	for _, p := range peers {
		peerNameByID[p.ID] = p.Name
	}
	orderedPeers := orderPeersGrouped(peers)

	peerViews := make([]VPNPeerView, 0, len(orderedPeers))
	connectedVisible := 0
	for _, p := range orderedPeers {
		pv := buildVPNPeerView(p, includeSystem, peerNameByID)
		if pr, ok := peerRTByPub[p.PublicKey]; ok {
			pv.Connected = pr.Connected
			pv.Endpoint = pr.Endpoint
			pv.LastHandshakeAt = pr.LastHandshakeAt
			pv.HandshakeAgeSeconds = pr.HandshakeAgeSeconds
			pv.RxBytes = pr.RxBytes
			pv.TxBytes = pr.TxBytes
			if pr.Connected {
				connectedVisible++
			}
		}
		peerViews = append(peerViews, pv)
	}
	if includeSystem && rt != nil {
		srvView.ConnectedPeers = rt.ConnectedPeers
	} else {
		srvView.ConnectedPeers = connectedVisible
	}

	return &SiteVPNDetails{
		Server: srvView,
		Peers:  peerViews,
	}, nil
}

// ListSiteVPNServers lists all managed per-site WireGuard servers across all deploy nodes
// with live runtime status and peer counts from Valkey (Platform Admin).
func (s *IAMService) ListSiteVPNServers(ctx context.Context) ([]SiteVPNServerView, error) {
	var servers []models.SiteVPNServer
	if err := s.db.NewSelect().Model(&servers).Relation("Node").Order("svs.created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	if len(servers) == 0 {
		return []SiteVPNServerView{}, nil
	}

	var sites []models.Site
	_ = s.db.NewSelect().Model(&sites).Column("id", "name", "slug").Scan(ctx)
	siteByID := make(map[uuid.UUID]models.Site, len(sites))
	for _, st := range sites {
		siteByID[st.ID] = st
	}

	type peerCountRow struct {
		VPNServerID uuid.UUID `bun:"vpn_server_id"`
		Cnt         int       `bun:"cnt"`
	}
	var pCounts []peerCountRow
	_ = s.db.NewSelect().Table("site_vpn_peers").Column("vpn_server_id").ColumnExpr("COUNT(*) AS cnt").Group("vpn_server_id").Scan(ctx, &pCounts)
	peerCountBySrv := make(map[uuid.UUID]int, len(pCounts))
	for _, pc := range pCounts {
		peerCountBySrv[pc.VPNServerID] = pc.Cnt
	}

	out := make([]SiteVPNServerView, 0, len(servers))
	for _, srv := range servers {
		nodeName, nodeLabel, pubHost := "", "", ""
		if srv.Node != nil {
			nodeName = srv.Node.Name
			nodeLabel = srv.Node.Label
			pubHost = srv.Node.PublicHost
		}
		st := siteByID[srv.SiteID]
		v := SiteVPNServerView{
			ID:         srv.ID,
			SiteID:     srv.SiteID,
			SiteName:   st.Name,
			SiteSlug:   st.Slug,
			NodeID:     srv.NodeID,
			NodeName:   nodeName,
			NodeLabel:  nodeLabel,
			PublicHost: pubHost,
			ListenPort: srv.ListenPort,
			SubnetCIDR: srv.SubnetCIDR,
			ServerIP:   srv.ServerIP,
			MTU:        srv.MTU,
			PublicKey:  srv.PublicKey,
			IsActive:   srv.IsActive,
			Status:     "UNKNOWN",
			TotalPeers: peerCountBySrv[srv.ID],
		}
		if !srv.IsActive {
			v.Status = "OFFLINE"
		}
		if s.vk != nil {
			if rt, ok, err := valkey.GetJSON[valkey.VPNServerRuntime](ctx, s.vk, valkey.KeyVPNRuntime(srv.SiteID)); err == nil && ok {
				if rt.Status != "" {
					v.Status = rt.Status
				}
				v.ObservedState = rt.ObservedState
				v.UptimeSeconds = rt.UptimeSeconds
				v.RxBytes = rt.RxBytes
				v.TxBytes = rt.TxBytes
				v.ConnectedPeers = rt.ConnectedPeers
				v.LastCheckedAt = rt.LastCheckedAt
				v.LastError = rt.LastError
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// Helpers

func (s *IAMService) loadSiteVPNServerWithNode(ctx context.Context, siteID uuid.UUID) (*models.SiteVPNServer, *models.VPNNode, error) {
	srv := new(models.SiteVPNServer)
	if err := s.db.NewSelect().Model(srv).Relation("Node").Where("svs.site_id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	if srv.Node == nil {
		node := new(models.VPNNode)
		if err := s.db.NewSelect().Model(node).Where("id = ?", srv.NodeID).Scan(ctx); err != nil {
			return nil, nil, err
		}
		srv.Node = node
	}
	return srv, srv.Node, nil
}
