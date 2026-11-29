package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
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
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
)

// --- VPN Node & Managed VPN View DTOs ---

type VPNNodeView struct {
	ID                uuid.UUID  `json:"id"`
	Name              string     `json:"name"`
	Label             string     `json:"label"`
	AccessHost        string     `json:"accessHost"`
	PublicHost        string     `json:"publicHost"`
	APIURL            string     `json:"apiUrl"`
	EnableVPNServers  bool       `json:"enableVpnServers"`
	EnableTunnels     bool       `json:"enableTunnels"`
	PortMin           int        `json:"portMin"`
	PortMax           int        `json:"portMax"`
	TunnelPortMin     int        `json:"tunnelPortMin"`
	TunnelPortMax     int        `json:"tunnelPortMax"`
	IsActive          bool       `json:"isActive"`
	Online            bool       `json:"online"`
	UsedPorts         int        `json:"usedPorts"`
	AvailablePorts    int        `json:"availablePorts"`
	ActiveVPNCount    int        `json:"activeVpnCount"`
	ActiveTunnelCount int        `json:"activeTunnelCount"`
	Version           string     `json:"version,omitempty"`
	LastSeenAt        *time.Time `json:"lastSeenAt,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
}

type VPNPeerView struct {
	ID                  uuid.UUID  `json:"id"`
	SiteID              uuid.UUID  `json:"siteId"`
	Name                string     `json:"name"`
	PeerType            string     `json:"peerType"`
	IsSystem            bool       `json:"isSystem"`
	AssignedIP          string     `json:"assignedIp"`
	PublicKey           string     `json:"publicKey"`
	IsEnabled           bool       `json:"isEnabled"`
	MikrotikConfigMode  string     `json:"mikrotikConfigMode,omitempty"`
	MikrotikTemplateKey string     `json:"mikrotikTemplateKey,omitempty"`
	Notes               string     `json:"notes,omitempty"`
	Connected           bool       `json:"connected"`
	Endpoint            string     `json:"endpoint,omitempty"`
	LastHandshakeAt     *time.Time `json:"lastHandshakeAt,omitempty"`
	HandshakeAgeSeconds *int64     `json:"handshakeAgeSeconds,omitempty"`
	RxBytes             uint64     `json:"rxBytes"`
	TxBytes             uint64     `json:"txBytes"`
	CanDownloadConfig   bool       `json:"canDownloadConfig"`
	CreatedAt           time.Time  `json:"createdAt"`
}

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

type VPNPeerConfigDownload struct {
	PeerID      uuid.UUID `json:"peerId"`
	PeerName    string    `json:"peerName"`
	PeerType    string    `json:"peerType"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"contentType"`
	Format      string    `json:"format"` // wg_conf | mikrotik_rsc
	Content     string    `json:"content"`
}

// --- Universal Orchestrator Node Registration & Management ---

func (s *IAMService) HandleVPNNodeHeartbeat(ctx context.Context, req internalclient.VPNNodeHeartbeatRequest) (*models.VPNNode, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, errors.New("node name is required")
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = "remote"
	}
	pubHost := strings.TrimSpace(req.PublicHost)
	if pubHost == "" {
		pubHost = "localhost"
	}
	accessHost := strings.TrimSpace(req.AccessHost)
	if accessHost == "" {
		accessHost = pubHost
	}
	apiURL := strings.TrimSpace(req.APIURL)
	if apiURL == "" {
		return nil, errors.New("node apiUrl is required")
	}
	portMin := req.PortMin
	if portMin < 1024 || portMin > 65535 {
		portMin = 51820
	}
	portMax := req.PortMax
	if portMax < portMin || portMax > 65535 {
		portMax = portMin + 1000
		if portMax > 65535 {
			portMax = 65535
		}
	}
	tunnelMin := req.TunnelPortMin
	if tunnelMin < 1024 || tunnelMin > 65535 {
		tunnelMin = 19000
	}
	tunnelMax := req.TunnelPortMax
	if tunnelMax < tunnelMin || tunnelMax > 65535 {
		tunnelMax = tunnelMin + 999
		if tunnelMax > 65535 {
			tunnelMax = 65535
		}
	}

	now := time.Now().UTC()
	existing := new(models.VPNNode)
	err := s.db.NewSelect().Model(existing).Where("name = ?", name).Scan(ctx)
	accessChanged := false
	if errors.Is(err, sql.ErrNoRows) {
		node := &models.VPNNode{
			ID:               uuid.New(),
			Name:             name,
			Label:            label,
			AccessHost:       accessHost,
			PublicHost:       pubHost,
			APIURL:           apiURL,
			EnableVPNServers: req.EnableVPNServers,
			EnableTunnels:    req.EnableTunnels,
			PortMin:          portMin,
			PortMax:          portMax,
			TunnelPortMin:    tunnelMin,
			TunnelPortMax:    tunnelMax,
			IsActive:         true,
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		if _, err := s.db.NewInsert().Model(node).Exec(ctx); err != nil {
			return nil, err
		}
		existing = node
	} else if err != nil {
		return nil, err
	} else {
		// Node env vars are authoritative for name, label, hosts, port ranges, and capabilities
		accessChanged = existing.AccessHost != accessHost
		existing.Label = label
		existing.AccessHost = accessHost
		existing.PublicHost = pubHost
		existing.APIURL = apiURL
		existing.EnableVPNServers = req.EnableVPNServers
		existing.EnableTunnels = req.EnableTunnels
		existing.PortMin = portMin
		existing.PortMax = portMax
		existing.TunnelPortMin = tunnelMin
		existing.TunnelPortMax = tunnelMax
		existing.UpdatedAt = now
		_, _ = s.db.NewUpdate().Model(existing).
			Column("label", "access_host", "public_host", "api_url", "enable_vpn_servers", "enable_tunnels", "port_min", "port_max", "tunnel_port_min", "tunnel_port_max", "updated_at").
			WherePK().Exec(ctx)
	}

	if accessChanged {
		var servers []models.SiteVPNServer
		if err := s.db.NewSelect().Model(&servers).Where("node_id = ?", existing.ID).Scan(ctx); err == nil {
			for _, srv := range servers {
				if err := s.refreshSystemRelayConf(ctx, srv.SiteID); err != nil {
					slog.Warn("refresh_relay_conf_after_access_host_change_failed", "site_id", srv.SiteID, "error", err)
				}
			}
		}
	}

	if s.vk != nil {
		hb := valkey.VPNNodeHeartbeat{
			NodeName:          existing.Name,
			Label:             existing.Label,
			EnableVPNServers:  existing.EnableVPNServers,
			EnableTunnels:     existing.EnableTunnels,
			Version:           req.Version,
			ActiveVPNCount:    req.ActiveVPNCount,
			ActiveTunnelCount: req.ActiveTunnelCount,
			UptimeSeconds:     req.UptimeSeconds,
			LastSeenAt:        now,
		}
		_ = s.vk.SetJSON(ctx, valkey.KeyVPNNodeHeartbeat(existing.Name), hb, valkey.TTLNodeHeartbeat)
	}
	return existing, nil
}

func (s *IAMService) ListVPNNodes(ctx context.Context) ([]VPNNodeView, error) {
	var nodes []models.VPNNode
	if err := s.db.NewSelect().Model(&nodes).Order("label ASC", "name ASC").Scan(ctx); err != nil {
		return nil, err
	}

	type countRow struct {
		NodeID uuid.UUID `bun:"node_id"`
		Cnt    int       `bun:"cnt"`
	}
	var vpnCounts []countRow
	_ = s.db.NewSelect().
		Table("site_vpn_servers").
		Column("node_id").
		ColumnExpr("COUNT(*) AS cnt").
		Group("node_id").
		Scan(ctx, &vpnCounts)
	usedByNode := make(map[uuid.UUID]int, len(vpnCounts))
	for _, c := range vpnCounts {
		usedByNode[c.NodeID] = c.Cnt
	}

	type tunnelCountRow struct {
		TunnelNodeID uuid.UUID `bun:"tunnel_node_id"`
		Cnt          int       `bun:"cnt"`
	}
	var tunnelCounts []tunnelCountRow
	_ = s.db.NewSelect().
		Table("sites").
		Column("tunnel_node_id").
		ColumnExpr("COUNT(*) AS cnt").
		Where("tunnel_node_id IS NOT NULL").
		Group("tunnel_node_id").
		Scan(ctx, &tunnelCounts)
	tunnelsByNode := make(map[uuid.UUID]int, len(tunnelCounts))
	for _, c := range tunnelCounts {
		tunnelsByNode[c.TunnelNodeID] = c.Cnt
	}

	out := make([]VPNNodeView, 0, len(nodes))
	for _, n := range nodes {
		totalSlots := n.PortMax - n.PortMin + 1
		if totalSlots < 0 {
			totalSlots = 0
		}
		used := usedByNode[n.ID]
		avail := totalSlots - used
		if avail < 0 {
			avail = 0
		}
		v := VPNNodeView{
			ID:                n.ID,
			Name:              n.Name,
			Label:             n.Label,
			AccessHost:        n.AccessHost,
			PublicHost:        n.PublicHost,
			APIURL:            n.APIURL,
			EnableVPNServers:  n.EnableVPNServers,
			EnableTunnels:     n.EnableTunnels,
			PortMin:           n.PortMin,
			PortMax:           n.PortMax,
			TunnelPortMin:     n.TunnelPortMin,
			TunnelPortMax:     n.TunnelPortMax,
			IsActive:          n.IsActive,
			UsedPorts:         used,
			AvailablePorts:    avail,
			ActiveTunnelCount: tunnelsByNode[n.ID],
			CreatedAt:         n.CreatedAt,
		}
		if s.vk != nil {
			if hb, ok, err := valkey.GetJSON[valkey.VPNNodeHeartbeat](ctx, s.vk, valkey.KeyVPNNodeHeartbeat(n.Name)); err == nil && ok {
				v.Online = time.Since(hb.LastSeenAt) < 90*time.Second
				v.ActiveVPNCount = hb.ActiveVPNCount
				if hb.ActiveTunnelCount > 0 {
					v.ActiveTunnelCount = hb.ActiveTunnelCount
				}
				v.Version = hb.Version
				ts := hb.LastSeenAt
				v.LastSeenAt = &ts
			}
		}
		out = append(out, v)
	}
	return out, nil
}

type UpdateVPNNodeInput struct {
	IsActive *bool
}

// UpdateVPNNode only toggles whether the node accepts new site placements.
// Name, label, hosts, port ranges, and capabilities are owned exclusively by node env vars.
func (s *IAMService) UpdateVPNNode(ctx context.Context, nodeID uuid.UUID, in UpdateVPNNodeInput) (*VPNNodeView, error) {
	node := new(models.VPNNode)
	if err := s.db.NewSelect().Model(node).Where("id = ?", nodeID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if in.IsActive != nil {
		node.IsActive = *in.IsActive
	}
	node.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(node).Column("is_active", "updated_at").WherePK().Exec(ctx); err != nil {
		return nil, err
	}

	list, err := s.ListVPNNodes(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == node.ID {
			return &list[i], nil
		}
	}
	return nil, ErrNotFound
}

// DeleteVPNNode removes an offline orchestrator node with no assigned VPN servers or tunnels.
func (s *IAMService) DeleteVPNNode(ctx context.Context, nodeID uuid.UUID) error {
	node := new(models.VPNNode)
	if err := s.db.NewSelect().Model(node).Where("id = ?", nodeID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if s.vk != nil {
		if hb, ok, err := valkey.GetJSON[valkey.VPNNodeHeartbeat](ctx, s.vk, valkey.KeyVPNNodeHeartbeat(node.Name)); err == nil && ok {
			if time.Since(hb.LastSeenAt) < 90*time.Second {
				return fmt.Errorf("%w: orchestrator %q is currently online; stop it before removing", ErrConflict, node.Name)
			}
		}
	}
	vpnCount, err := s.db.NewSelect().Table("site_vpn_servers").Where("node_id = ?", nodeID).Count(ctx)
	if err != nil {
		return err
	}
	tunnelCount, err := s.db.NewSelect().Table("sites").Where("tunnel_node_id = ?", nodeID).Count(ctx)
	if err != nil {
		return err
	}
	if vpnCount > 0 || tunnelCount > 0 {
		return fmt.Errorf("%w: orchestrator %q still has %d VPN server(s) and %d tunnel(s) assigned", ErrConflict, node.Name, vpnCount, tunnelCount)
	}
	if _, err := s.db.NewDelete().Model(node).WherePK().Exec(ctx); err != nil {
		return err
	}
	if s.vk != nil {
		_ = s.vk.Del(ctx, valkey.KeyVPNNodeHeartbeat(node.Name))
	}
	return nil
}

func (s *IAMService) vpnNodeClient(node *models.VPNNode) *internalclient.HTTPClient {
	token := ""
	if s.orchestrator != nil {
		token = s.orchestrator.Token
	}
	if s.cfg.InternalAPIToken != "" {
		token = s.cfg.InternalAPIToken
	}
	return internalclient.NewHTTPClient(node.APIURL, token, 20*time.Second)
}

func (s *IAMService) tunnelClientForSite(ctx context.Context, site *models.Site) *internalclient.HTTPClient {
	if site == nil || site.TunnelNodeID == nil {
		return nil
	}
	node := new(models.VPNNode)
	if err := s.db.NewSelect().Model(node).Where("id = ?", *site.TunnelNodeID).Scan(ctx); err == nil && node.APIURL != "" {
		return s.vpnNodeClient(node)
	}
	return nil
}

func (s *IAMService) resolveTunnelNodeAndPortTx(ctx context.Context, tx bun.Tx, requestedNodeID *uuid.UUID) (*models.VPNNode, int, error) {
	node := new(models.VPNNode)
	q := tx.NewSelect().Model(node)
	if requestedNodeID != nil && *requestedNodeID != uuid.Nil {
		q = q.Where("id = ?", *requestedNodeID)
	} else {
		q = q.Where("is_active = TRUE AND enable_tunnels = TRUE").Order("created_at ASC").Limit(1)
	}
	if err := q.For("UPDATE").Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if requestedNodeID != nil && *requestedNodeID != uuid.Nil {
				return nil, 0, api.NewValidationError("selected tunnel orchestrator not found")
			}
			return nil, 0, api.NewValidationError("no active tunnel orchestrator is available (register or unfreeze an orchestrator with tunnels enabled)")
		}
		return nil, 0, err
	}
	if !node.IsActive {
		return nil, 0, api.ValidationErrorf("selected tunnel orchestrator %q is frozen", node.Name)
	}
	if !node.EnableTunnels {
		return nil, 0, api.ValidationErrorf("orchestrator %q does not have tunnel deployment enabled", node.Name)
	}
	port, err := allocateTunnelPortTx(ctx, tx, node)
	if err != nil {
		return nil, 0, err
	}
	return node, port, nil
}

func allocateTunnelPortTx(ctx context.Context, tx bun.Tx, node *models.VPNNode) (int, error) {
	var usedPorts []int
	if err := tx.NewSelect().
		Table("sites").
		Column("tunnel_grpc_port").
		Where("tunnel_node_id = ? AND tunnel_grpc_port IS NOT NULL", node.ID).
		Scan(ctx, &usedPorts); err != nil {
		return 0, err
	}
	usedSet := make(map[int]struct{}, len(usedPorts))
	for _, p := range usedPorts {
		usedSet[p] = struct{}{}
	}
	pMin := node.TunnelPortMin
	if pMin <= 0 {
		pMin = 19000
	}
	pMax := node.TunnelPortMax
	if pMax < pMin {
		pMax = pMin + 999
	}
	for p := pMin; p <= pMax; p++ {
		if _, taken := usedSet[p]; !taken {
			return p, nil
		}
	}
	return 0, api.ValidationErrorf("no free tunnel ports left on orchestrator %s (%d-%d)", node.Name, pMin, pMax)
}

// --- Managed Site Creation ---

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
		// 1. Resolve target VPN Server node (must be active & enable_vpn_servers)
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

		// 2. Resolve target Tunnel node (may be the same node or a separate orchestrator)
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

		// 3. Allocate or validate unique VPN UDP listen port on vpnNode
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

		// 4. Build WireRelay client config (same node: internal Docker DNS; separate nodes: vpnNode.AccessHost:port)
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
			TunnelNodeID:           &tunnelNodeID,
			TunnelGRPCPort:         &tunnelGRPCPort,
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

	// 1. Provision site-vpn on assigned VPN orchestrator first (best-effort; node syncs automatically if temporarily offline)
	if _, err := s.vpnNodeClient(vpnNode).DoJSON(ctx, http.MethodPut, "/vpn-servers/"+siteID.String(), vpnPayload, nil); err != nil {
		slog.Warn("vpn_server_sync_on_create_failed", "site_id", siteID, "node", vpnNode.Name, "error", err)
		warnings = append(warnings, fmt.Sprintf("VPN orchestrator %s could not be reached immediately; it will sync automatically when online.", vpnNode.Name))
	}

	// 2. Provision WireRelay tunnel on assigned tunnel orchestrator if site is active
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

// --- Managed VPN Server Lifecycle ---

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
	_, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return err
	}
	_, err = s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+siteID.String()+"/restart", nil, nil)
	return err
}

func (s *IAMService) deleteManagedVPNOnSiteDelete(ctx context.Context, siteID uuid.UUID) {
	_, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return // External site or already deleted
	}
	if _, err := s.vpnNodeClient(node).DoJSON(ctx, http.MethodDelete, "/vpn-servers/"+siteID.String(), nil, nil); err != nil {
		slog.Warn("vpn_node_delete_server_failed", "site_id", siteID, "node", node.Name, "error", err)
	}
	if s.vk != nil {
		_ = s.vk.Del(ctx, valkey.KeyVPNRuntime(siteID))
	}
}

// --- Managed VPN Details & Peer CRUD ---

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

	peerViews := make([]VPNPeerView, 0, len(peers))
	connectedVisible := 0
	for _, p := range peers {
		pv := VPNPeerView{
			ID:                p.ID,
			SiteID:            p.SiteID,
			Name:              p.Name,
			PeerType:          p.PeerType,
			IsSystem:          p.IsSystem,
			AssignedIP:        p.AssignedIP,
			PublicKey:         p.PublicKey,
			IsEnabled:         p.IsEnabled,
			Notes:             p.Notes,
			CanDownloadConfig: canDownloadPeerConfig(p, includeSystem),
			CreatedAt:         p.CreatedAt,
		}
		if p.MikrotikConfigMode != nil {
			pv.MikrotikConfigMode = *p.MikrotikConfigMode
		}
		if p.MikrotikTemplateKey != nil {
			pv.MikrotikTemplateKey = *p.MikrotikTemplateKey
		}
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

func isMikrotikPeerType(peerType string) bool {
	nt := wireguard.NormalizePeerType(peerType)
	return nt == wireguard.PeerTypeSite || nt == wireguard.PeerTypeManagement
}

func canDownloadPeerConfig(p models.SiteVPNPeer, isPlatformAdmin bool) bool {
	if p.PeerType == wireguard.PeerTypeSystemRelay {
		return false
	}
	if isPlatformAdmin {
		return true
	}
	if p.IsSystem {
		return false
	}
	// Site Operators can download USER .conf; MANAGEMENT and SITE (MikroTik routers) are Platform Admin only
	return wireguard.NormalizePeerType(p.PeerType) == wireguard.PeerTypeUser
}

type CreateVPNPeerInput struct {
	Name                string
	PeerType            string // USER | MANAGEMENT | SITE (aliases: ROUTER_4G, MIKROTIK)
	AssignedIP          string // Optional; auto-allocated if empty
	MikrotikConfigMode  string // FULL | WIREGUARD_ONLY (for MANAGEMENT & SITE)
	MikrotikTemplateKey string // Required when FULL
	AdminPassword       string // Optional/used only when FULL
	Notes               string
}

func (s *IAMService) CreateVPNPeer(ctx context.Context, siteID uuid.UUID, in CreateVPNPeerInput) (*VPNPeerView, *VPNPeerConfigDownload, []string, error) {
	name := strings.TrimSpace(in.Name)
	if len(name) < 2 || len(name) > 100 {
		return nil, nil, nil, api.NewValidationError("endpoint name must be 2 to 100 characters")
	}
	peerType := wireguard.NormalizePeerType(in.PeerType)
	if peerType != wireguard.PeerTypeUser && peerType != wireguard.PeerTypeManagement && peerType != wireguard.PeerTypeSite {
		return nil, nil, nil, api.ValidationErrorf("invalid peerType %q (allowed: USER, MANAGEMENT, SITE)", in.PeerType)
	}

	var mkModePtr, mkTplPtr *string
	var adminPass string
	if isMikrotikPeerType(peerType) {
		mode := strings.ToUpper(strings.TrimSpace(in.MikrotikConfigMode))
		if mode == "" {
			mode = wireguard.MikrotikModeFull
		}
		if mode != wireguard.MikrotikModeFull && mode != wireguard.MikrotikModeWireguardOnly {
			return nil, nil, nil, api.ValidationErrorf("invalid mikrotikConfigMode %q (allowed: FULL, WIREGUARD_ONLY)", mode)
		}
		mkModePtr = &mode
		if mode == wireguard.MikrotikModeFull {
			tplKey := strings.TrimSpace(in.MikrotikTemplateKey)
			if tplKey == "" {
				tplKey = wireguard.DefaultMikrotikTemplateKey()
			}
			if _, ok := wireguard.GetMikrotikTemplate(tplKey); !ok {
				return nil, nil, nil, api.ValidationErrorf("unknown MikroTik template %q", tplKey)
			}
			mkTplPtr = &tplKey
			if in.AdminPassword != "" {
				if _, err := wireguard.EscapeRouterOSString(in.AdminPassword); err != nil {
					return nil, nil, nil, api.ValidationErrorf("invalid MikroTik admin password: %v", err)
				}
				adminPass = in.AdminPassword
			}
		}
		// WIREGUARD_ONLY: intentionally store NO template key and NO admin password
	}

	priv, pub, err := wireguard.GenerateKeypair()
	if err != nil {
		return nil, nil, nil, err
	}
	psk, err := wireguard.GeneratePresharedKey()
	if err != nil {
		return nil, nil, nil, err
	}
	secrets := models.VPNPeerSecrets{
		PrivateKey:    priv,
		PresharedKey:  psk,
		AdminPassword: adminPass,
	}
	encSecrets, err := s.encryptPeerSecrets(secrets)
	if err != nil {
		return nil, nil, nil, err
	}

	var (
		srv  = new(models.SiteVPNServer)
		node = new(models.VPNNode)
		peer *models.SiteVPNPeer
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

		peer = &models.SiteVPNPeer{
			ID:                  uuid.New(),
			VPNServerID:         srv.ID,
			SiteID:              siteID,
			Name:                name,
			PeerType:            peerType,
			IsSystem:            false,
			AssignedIP:          assignedAddr.String(),
			PublicKey:           pub,
			SecretsEncrypted:    encSecrets,
			IsEnabled:           true,
			MikrotikConfigMode:  mkModePtr,
			MikrotikTemplateKey: mkTplPtr,
			Notes:               strings.TrimSpace(in.Notes),
		}
		_, err = tx.NewInsert().Model(peer).Exec(ctx)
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
				PublicKey:    peer.PublicKey,
				PresharedKey: psk,
				AllowedIPs:   []string{peer.AssignedIP + "/32"},
			},
			UpdatedServer: fullPayload,
		}
		if _, pushErr := s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+siteID.String()+"/peers", req, nil); pushErr != nil {
			slog.Warn("vpn_live_peer_upsert_failed", "site_id", siteID, "peer_id", peer.ID, "node", node.Name, "error", pushErr)
			warnings = append(warnings, fmt.Sprintf("Saved peer, but node %s is temporarily unreachable. It will sync automatically.", node.Name))
		}
	}

	dl, err := s.renderPeerConfigObject(srv, node, peer, secrets)
	if err != nil {
		return nil, nil, warnings, err
	}
	view := &VPNPeerView{
		ID:                peer.ID,
		SiteID:            peer.SiteID,
		Name:              peer.Name,
		PeerType:          peer.PeerType,
		IsSystem:          false,
		AssignedIP:        peer.AssignedIP,
		PublicKey:         peer.PublicKey,
		IsEnabled:         peer.IsEnabled,
		Notes:             peer.Notes,
		CanDownloadConfig: true,
		CreatedAt:         peer.CreatedAt,
	}
	if peer.MikrotikConfigMode != nil {
		view.MikrotikConfigMode = *peer.MikrotikConfigMode
	}
	if peer.MikrotikTemplateKey != nil {
		view.MikrotikTemplateKey = *peer.MikrotikTemplateKey
	}
	return view, dl, warnings, nil
}

type UpdateVPNPeerInput struct {
	Name                *string
	IsEnabled           *bool
	Notes               *string
	MikrotikConfigMode  *string
	MikrotikTemplateKey *string
	AdminPassword       *string
}

func (s *IAMService) UpdateVPNPeer(ctx context.Context, siteID, peerID uuid.UUID, in UpdateVPNPeerInput) (*VPNPeerView, []string, error) {
	srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return nil, nil, err
	}
	peer := new(models.SiteVPNPeer)
	if err := s.db.NewSelect().Model(peer).Where("id = ? AND site_id = ?", peerID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	if peer.IsSystem && in.IsEnabled != nil && !*in.IsEnabled {
		return nil, nil, api.NewValidationError("system VPN peers cannot be disabled")
	}

	prevEnabled := peer.IsEnabled
	secrets, err := s.decryptPeerSecrets(peer.SecretsEncrypted)
	if err != nil {
		return nil, nil, err
	}
	secretsChanged := false

	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if len(n) < 2 || len(n) > 100 {
			return nil, nil, api.NewValidationError("endpoint name must be 2 to 100 characters")
		}
		peer.Name = n
	}
	if in.Notes != nil {
		peer.Notes = strings.TrimSpace(*in.Notes)
	}
	if in.IsEnabled != nil {
		peer.IsEnabled = *in.IsEnabled
	}

	if isMikrotikPeerType(peer.PeerType) {
		if in.MikrotikConfigMode != nil {
			mode := strings.ToUpper(strings.TrimSpace(*in.MikrotikConfigMode))
			if mode != wireguard.MikrotikModeFull && mode != wireguard.MikrotikModeWireguardOnly {
				return nil, nil, api.ValidationErrorf("invalid mikrotikConfigMode %q", mode)
			}
			peer.MikrotikConfigMode = &mode
			if mode == wireguard.MikrotikModeWireguardOnly {
				peer.MikrotikTemplateKey = nil
				if secrets.AdminPassword != "" {
					secrets.AdminPassword = ""
					secretsChanged = true
				}
			} else if peer.MikrotikTemplateKey == nil {
				def := wireguard.DefaultMikrotikTemplateKey()
				peer.MikrotikTemplateKey = &def
			}
		}
		curMode := wireguard.MikrotikModeFull
		if peer.MikrotikConfigMode != nil {
			curMode = *peer.MikrotikConfigMode
		}
		if curMode == wireguard.MikrotikModeFull {
			if in.MikrotikTemplateKey != nil {
				tplKey := strings.TrimSpace(*in.MikrotikTemplateKey)
				if _, ok := wireguard.GetMikrotikTemplate(tplKey); !ok {
					return nil, nil, api.ValidationErrorf("unknown MikroTik template %q", tplKey)
				}
				peer.MikrotikTemplateKey = &tplKey
			}
			if in.AdminPassword != nil {
				if *in.AdminPassword != "" {
					if _, err := wireguard.EscapeRouterOSString(*in.AdminPassword); err != nil {
						return nil, nil, api.ValidationErrorf("invalid MikroTik admin password: %v", err)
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
			return nil, nil, err
		}
		peer.SecretsEncrypted = enc
	}
	peer.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(peer).
		Column("name", "is_enabled", "notes", "mikrotik_config_mode", "mikrotik_template_key", "secrets_encrypted", "updated_at").
		WherePK().Exec(ctx); err != nil {
		return nil, nil, err
	}

	var warnings []string
	if peer.IsEnabled != prevEnabled {
		if fullPayload, err := s.buildFullVPNServerPayload(ctx, srv); err == nil {
			if peer.IsEnabled {
				req := internalclient.VPNUpsertPeerRequest{
					Peer: internalclient.VPNPeerSyncSpec{
						PublicKey:    peer.PublicKey,
						PresharedKey: secrets.PresharedKey,
						AllowedIPs:   []string{peer.AssignedIP + "/32"},
					},
					UpdatedServer: fullPayload,
				}
				if _, err := s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+siteID.String()+"/peers", req, nil); err != nil {
					warnings = append(warnings, fmt.Sprintf("Updated peer, but node %s will sync when online.", node.Name))
				}
			} else {
				req := internalclient.VPNRemovePeerRequest{
					PublicKey:     peer.PublicKey,
					UpdatedServer: fullPayload,
				}
				if _, err := s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+siteID.String()+"/peers/remove", req, nil); err != nil {
					warnings = append(warnings, fmt.Sprintf("Disabled peer, but node %s will sync when online.", node.Name))
				}
			}
		}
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

func (s *IAMService) RotateVPNPeerKeys(ctx context.Context, siteID, peerID uuid.UUID) (*VPNPeerView, *VPNPeerConfigDownload, []string, error) {
	srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return nil, nil, nil, err
	}
	peer := new(models.SiteVPNPeer)
	if err := s.db.NewSelect().Model(peer).Where("id = ? AND site_id = ?", peerID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, nil, ErrNotFound
		}
		return nil, nil, nil, err
	}

	oldPubKey := peer.PublicKey
	oldSecrets, err := s.decryptPeerSecrets(peer.SecretsEncrypted)
	if err != nil {
		return nil, nil, nil, err
	}
	newPriv, newPub, err := wireguard.GenerateKeypair()
	if err != nil {
		return nil, nil, nil, err
	}
	newPSK, err := wireguard.GeneratePresharedKey()
	if err != nil {
		return nil, nil, nil, err
	}
	newSecrets := models.VPNPeerSecrets{
		PrivateKey:    newPriv,
		PresharedKey:  newPSK,
		AdminPassword: oldSecrets.AdminPassword,
	}
	encSecrets, err := s.encryptPeerSecrets(newSecrets)
	if err != nil {
		return nil, nil, nil, err
	}

	peer.PublicKey = newPub
	peer.SecretsEncrypted = encSecrets
	peer.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(peer).Column("public_key", "secrets_encrypted", "updated_at").WherePK().Exec(ctx); err != nil {
		return nil, nil, nil, err
	}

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
		}
	}

	if peer.PeerType == wireguard.PeerTypeSystemRelay {
		if err := s.refreshSystemRelayConf(ctx, siteID); err != nil {
			warnings = append(warnings, "System relay runner reconfiguration will retry automatically.")
		}
	}

	var dl *VPNPeerConfigDownload
	if peer.PeerType != wireguard.PeerTypeSystemRelay {
		dl, err = s.renderPeerConfigObject(srv, node, peer, newSecrets)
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
	if _, err := s.db.NewDelete().Model(peer).WherePK().Exec(ctx); err != nil {
		return nil, err
	}

	var warnings []string
	fullPayload, err := s.buildFullVPNServerPayload(ctx, srv)
	if err != nil {
		slog.Warn("vpn_peer_delete_build_payload_failed", "site_id", siteID, "peer_id", peerID, "error", err)
		warnings = append(warnings, fmt.Sprintf("Removed peer from database, but could not push live revoke to node %s; it will sync automatically.", node.Name))
		return warnings, nil
	}
	req := internalclient.VPNRemovePeerRequest{
		PublicKey:     peer.PublicKey,
		UpdatedServer: fullPayload,
	}
	if _, err := s.vpnNodeClient(node).DoJSON(ctx, http.MethodPost, "/vpn-servers/"+siteID.String()+"/peers/remove", req, nil); err != nil {
		slog.Warn("vpn_live_peer_remove_failed", "site_id", siteID, "peer_id", peerID, "node", node.Name, "error", err)
		warnings = append(warnings, fmt.Sprintf("Removed peer from database, but node %s was unreachable for live revoke; peer will be revoked automatically when the node reconnects.", node.Name))
	}
	return warnings, nil
}

// RenderVPNPeerConfig enforces strict RBAC and reproduces the peer's .conf or MikroTik .rsc on demand.
func (s *IAMService) RenderVPNPeerConfig(ctx context.Context, siteID, peerID uuid.UUID, isPlatformAdmin bool) (*VPNPeerConfigDownload, error) {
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
	if peer.IsSystem && !isPlatformAdmin {
		// Return 404 (not 403) so Site Operators cannot enumerate hidden system peer UUIDs
		return nil, ErrNotFound
	}
	if peer.PeerType == wireguard.PeerTypeSystemRelay {
		return nil, ErrForbidden
	}
	if isMikrotikPeerType(peer.PeerType) && !isPlatformAdmin {
		return nil, ErrForbidden
	}

	secrets, err := s.decryptPeerSecrets(peer.SecretsEncrypted)
	if err != nil {
		return nil, err
	}
	return s.renderPeerConfigObject(srv, node, peer, secrets)
}

func (s *IAMService) renderPeerConfigObject(srv *models.SiteVPNServer, node *models.VPNNode, peer *models.SiteVPNPeer, secrets models.VPNPeerSecrets) (*VPNPeerConfigDownload, error) {
	subnet16, err := netip.ParsePrefix(srv.SubnetCIDR)
	if err != nil {
		return nil, err
	}
	fileSlug := sanitizeSlug(peer.Name)
	if fileSlug == "" {
		fileSlug = "endpoint"
	}

	if isMikrotikPeerType(peer.PeerType) {
		mode := wireguard.MikrotikModeFull
		if peer.MikrotikConfigMode != nil && *peer.MikrotikConfigMode != "" {
			mode = *peer.MikrotikConfigMode
		}
		tplKey := ""
		if peer.MikrotikTemplateKey != nil {
			tplKey = *peer.MikrotikTemplateKey
		}
		rsc, err := wireguard.RenderMikrotikConfig(wireguard.MikrotikRenderParams{
			Mode:            mode,
			TemplateKey:     tplKey,
			AdminPassword:   secrets.AdminPassword,
			PrivateKey:      secrets.PrivateKey,
			PeerPublicKey:   peer.PublicKey,
			ServerPublicKey: srv.PublicKey,
			PresharedKey:    secrets.PresharedKey,
			EndpointHost:    node.PublicHost,
			EndpointPort:    srv.ListenPort,
			PeerIP:          peer.AssignedIP,
			SubnetMaskBits:  16,
			MTU:             srv.MTU,
		})
		if err != nil {
			return nil, err
		}
		return &VPNPeerConfigDownload{
			PeerID:      peer.ID,
			PeerName:    peer.Name,
			PeerType:    peer.PeerType,
			Filename:    fileSlug + ".rsc",
			ContentType: "text/plain; charset=utf-8",
			Format:      "mikrotik_rsc",
			Content:     rsc,
		}, nil
	}

	allowed := []string{subnet16.Masked().String()}
	conf := wireguard.BuildClientConfig(wireguard.ClientConfigParams{
		PrivateKey:          secrets.PrivateKey,
		AddressIP:           peer.AssignedIP,
		MTU:                 srv.MTU,
		ServerPublicKey:     srv.PublicKey,
		PresharedKey:        secrets.PresharedKey,
		EndpointHost:        node.PublicHost,
		EndpointPort:        srv.ListenPort,
		AllowedIPs:          allowed,
		PersistentKeepalive: 25,
	})
	return &VPNPeerConfigDownload{
		PeerID:      peer.ID,
		PeerName:    peer.Name,
		PeerType:    peer.PeerType,
		Filename:    fileSlug + ".conf",
		ContentType: "text/plain; charset=utf-8",
		Format:      "wg_conf",
		Content:     conf,
	}, nil
}

// refreshSystemRelayConf regenerates and syncs the site's WireRelay client config for a Managed site
// (called when SYSTEM_RELAY keys are rotated or a VPN orchestrator's access_host changes).
func (s *IAMService) refreshSystemRelayConf(ctx context.Context, siteID uuid.UUID) error {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		return err
	}
	srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return err
	}
	relayPeer := new(models.SiteVPNPeer)
	if err := s.db.NewSelect().Model(relayPeer).
		Where("vpn_server_id = ? AND peer_type = ?", srv.ID, wireguard.PeerTypeSystemRelay).
		Scan(ctx); err != nil {
		return err
	}
	secrets, err := s.decryptPeerSecrets(relayPeer.SecretsEncrypted)
	if err != nil {
		return err
	}
	subnet16, err := netip.ParsePrefix(srv.SubnetCIDR)
	if err != nil {
		return err
	}
	deviceCIDRs, err := wireguard.DeviceRangeCIDRs(subnet16)
	if err != nil {
		return err
	}
	var tunnelNode *models.VPNNode
	if site.TunnelNodeID != nil {
		tn := new(models.VPNNode)
		if err := s.db.NewSelect().Model(tn).Where("id = ?", *site.TunnelNodeID).Scan(ctx); err == nil {
			tunnelNode = tn
		}
	}
	epHost, epPort := relayEndpointForNodes(node, tunnelNode, siteID, srv.ListenPort)
	confText := wireguard.BuildClientConfig(wireguard.ClientConfigParams{
		PrivateKey:          secrets.PrivateKey,
		AddressIP:           relayPeer.AssignedIP,
		MTU:                 srv.MTU,
		ServerPublicKey:     srv.PublicKey,
		PresharedKey:        secrets.PresharedKey,
		EndpointHost:        epHost,
		EndpointPort:        epPort,
		AllowedIPs:          deviceCIDRs,
		PersistentKeepalive: 25,
	})
	encConf, err := s.wgCipher.Encrypt([]byte(confText))
	if err != nil {
		return err
	}
	site.WireguardConfEncrypted = encConf
	site.WireguardMeta.ClientPublicKey = relayPeer.PublicKey
	site.WireguardMeta.EndpointHost = node.PublicHost
	site.WireguardMeta.EndpointPort = srv.ListenPort
	site.WireguardMeta.ConfFingerprint = wireguard.ConfFingerprint(confText)
	site.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(site).Column("wireguard_conf_encrypted", "wireguard_meta", "updated_at").WherePK().Exec(ctx); err != nil {
		return err
	}
	s.invalidateSiteCache(ctx, siteID)
	if site.IsActive {
		return s.syncRunner(ctx, site, confText)
	}
	return nil
}

// --- Internal :8081 Node Sync & Telemetry Endpoints ---

func (s *IAMService) InternalVPNNodeDesired(ctx context.Context, nodeName string) ([]internalclient.DesiredVPNServerSpec, error) {
	node := new(models.VPNNode)
	if err := s.db.NewSelect().Model(node).Where("name = ?", strings.TrimSpace(nodeName)).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var servers []models.SiteVPNServer
	if err := s.db.NewSelect().Model(&servers).Where("node_id = ?", node.ID).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]internalclient.DesiredVPNServerSpec, 0, len(servers))
	for _, srv := range servers {
		payload, err := s.buildFullVPNServerPayload(ctx, &srv)
		if err != nil {
			slog.Error("build_desired_vpn_hash_failed", "site_id", srv.SiteID, "error", err)
			return nil, fmt.Errorf("build desired vpn payload for site %s: %w", srv.SiteID, err)
		}
		out = append(out, internalclient.DesiredVPNServerSpec{
			SiteID:       srv.SiteID,
			DesiredState: payload.DesiredState,
			DesiredHash:  payload.DesiredHash,
			ListenPort:   srv.ListenPort,
		})
	}
	return out, nil
}

func (s *IAMService) InternalVPNNodeSiteConf(ctx context.Context, nodeName string, siteID uuid.UUID) (*internalclient.VPNServerConfPayload, error) {
	srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return nil, err
	}
	if node.Name != strings.TrimSpace(nodeName) {
		return nil, ErrNotFound
	}
	payload, err := s.buildFullVPNServerPayload(ctx, srv)
	if err != nil {
		return nil, err
	}
	return &payload, nil
}

func (s *IAMService) InternalVPNNodeTelemetry(ctx context.Context, nodeName string, batch internalclient.VPNNodeTelemetryBatch) error {
	if s.vk == nil {
		return nil
	}
	cleanName := strings.TrimSpace(nodeName)
	for _, rt := range batch.Servers {
		rt.NodeName = cleanName
		_ = s.vk.SetJSON(ctx, valkey.KeyVPNRuntime(rt.SiteID), rt, valkey.TTLVPNRuntime)
	}
	if len(batch.Runners) > 0 {
		for _, rrt := range batch.Runners {
			rrt.NodeName = cleanName
			_ = s.vk.SetJSON(ctx, valkey.KeyRunnerRuntime(rrt.SiteID), rrt, valkey.TTLRunnerRuntime)
		}
		_ = s.vk.Del(ctx, valkey.KeySitesRuntime())
	}
	return nil
}

// --- Helpers ---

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

type vpnPeerWithSecrets struct {
	Peer    models.SiteVPNPeer
	Secrets models.VPNPeerSecrets
}

func (s *IAMService) buildFullVPNServerPayload(ctx context.Context, srv *models.SiteVPNServer) (internalclient.VPNServerConfPayload, error) {
	srvPrivBytes, err := s.wgCipher.Decrypt(srv.PrivateKeyEncrypted)
	if err != nil {
		return internalclient.VPNServerConfPayload{}, fmt.Errorf("decrypt vpn server key: %w", err)
	}
	var peers []models.SiteVPNPeer
	if err := s.db.NewSelect().Model(&peers).
		Where("vpn_server_id = ? AND is_enabled = TRUE", srv.ID).
		Order("assigned_ip ASC").
		Scan(ctx); err != nil {
		return internalclient.VPNServerConfPayload{}, err
	}
	withSec := make([]vpnPeerWithSecrets, 0, len(peers))
	for _, p := range peers {
		sec, err := s.decryptPeerSecrets(p.SecretsEncrypted)
		if err != nil {
			return internalclient.VPNServerConfPayload{}, fmt.Errorf("decrypt peer %s secrets: %w", p.ID, err)
		}
		withSec = append(withSec, vpnPeerWithSecrets{Peer: p, Secrets: sec})
	}
	return buildVPNServerConfPayload(srv, string(srvPrivBytes), withSec), nil
}

func buildVPNServerConfPayload(srv *models.SiteVPNServer, srvPriv string, enabledPeers []vpnPeerWithSecrets) internalclient.VPNServerConfPayload {
	desired := "STOPPED"
	if srv.IsActive {
		desired = "RUNNING"
	}
	subnet16, _ := netip.ParsePrefix(srv.SubnetCIDR)
	relayIP := wireguard.SystemRelayIP(subnet16).String()

	peerSpecs := make([]internalclient.VPNPeerSyncSpec, 0, len(enabledPeers))
	for _, item := range enabledPeers {
		if !item.Peer.IsEnabled {
			continue
		}
		peerSpecs = append(peerSpecs, internalclient.VPNPeerSyncSpec{
			PublicKey:    item.Peer.PublicKey,
			PresharedKey: item.Secrets.PresharedKey,
			AllowedIPs:   []string{item.Peer.AssignedIP + "/32"},
		})
	}
	sort.Slice(peerSpecs, func(i, j int) bool {
		return peerSpecs[i].PublicKey < peerSpecs[j].PublicKey
	})

	payload := internalclient.VPNServerConfPayload{
		SiteID:        srv.SiteID,
		DesiredState:  desired,
		ListenPort:    srv.ListenPort,
		SubnetCIDR:    srv.SubnetCIDR,
		ServerIP:      srv.ServerIP,
		SystemRelayIP: relayIP,
		MTU:           srv.MTU,
		PrivateKey:    srvPriv,
		PublicKey:     srv.PublicKey,
		Peers:         peerSpecs,
	}
	payload.DesiredHash = computeVPNDesiredHash(payload)
	return payload
}

func computeVPNDesiredHash(p internalclient.VPNServerConfPayload) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%d|%s|%s|%d|%s", p.SiteID, p.DesiredState, p.ListenPort, p.SubnetCIDR, p.ServerIP, p.MTU, p.PublicKey)
	for _, peer := range p.Peers {
		fmt.Fprintf(h, "|%s:%s:%s", peer.PublicKey, peer.PresharedKey, strings.Join(peer.AllowedIPs, ","))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *IAMService) encryptPeerSecrets(sec models.VPNPeerSecrets) ([]byte, error) {
	b, err := json.Marshal(sec)
	if err != nil {
		return nil, err
	}
	return s.wgCipher.Encrypt(b)
}

func (s *IAMService) decryptPeerSecrets(enc []byte) (models.VPNPeerSecrets, error) {
	plain, err := s.wgCipher.Decrypt(enc)
	if err != nil {
		return models.VPNPeerSecrets{}, err
	}
	var sec models.VPNPeerSecrets
	if err := json.Unmarshal(plain, &sec); err != nil {
		return models.VPNPeerSecrets{}, err
	}
	return sec, nil
}
