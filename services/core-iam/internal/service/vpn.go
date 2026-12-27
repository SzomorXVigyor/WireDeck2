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
	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
)

// VPN node and managed VPN view DTOs

// VPNNodeView merges persisted node port ranges with live heartbeat online status and active allocation counts.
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

type VPNPeerConfigDownload struct {
	PeerID      uuid.UUID `json:"peerId"`
	PeerName    string    `json:"peerName"`
	PeerType    string    `json:"peerType"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"contentType"`
	Format      string    `json:"format"` // wg_conf | mikrotik_rsc
	Content     string    `json:"content"`
}

// Orchestrator node registration and management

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
	return internalclient.NewHTTPClient(node.APIURL, s.cfg.InternalAPIToken, 20*time.Second)
}

func (s *IAMService) tunnelClientForSite(ctx context.Context, site *models.Site) *internalclient.HTTPClient {
	if site == nil {
		return nil
	}
	node := new(models.VPNNode)
	if err := s.db.NewSelect().Model(node).Where("id = ?", site.TunnelNodeID).Scan(ctx); err == nil && node.APIURL != "" {
		return s.vpnNodeClient(node)
	}
	return nil
}

// resolveTunnelNodeAndPortTx selects and row-locks (FOR UPDATE) a tunnel-enabled node so concurrent site creations
// cannot allocate the same gRPC port.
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
		Where("tunnel_node_id = ?", node.ID).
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

// Managed VPN details and peer CRUD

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

	secrets, err := s.decryptPeerSecrets(peer.SecretsEncrypted)
	if err != nil {
		return nil, err
	}
	return s.renderPeerConfigObject(ctx, srv, node, peer, secrets)
}

func peerConfigFileSlug(peer *models.SiteVPNPeer, siteName string) string {
	name := peer.Name
	if peer.PeerType == wireguard.PeerTypeUser {
		name = siteName
	}
	if slug := sanitizeSlug(name); slug != "" {
		return slug
	}
	return "endpoint"
}

func (s *IAMService) renderPeerConfigObject(ctx context.Context, srv *models.SiteVPNServer, node *models.VPNNode, peer *models.SiteVPNPeer, secrets models.VPNPeerSecrets) (*VPNPeerConfigDownload, error) {
	subnet16, err := netip.ParsePrefix(srv.SubnetCIDR)
	if err != nil {
		return nil, err
	}
	siteName := ""
	if peer.PeerType == wireguard.PeerTypeUser {
		if err := s.db.NewSelect().Table("sites").Column("name").Where("id = ?", srv.SiteID).Scan(ctx, &siteName); err != nil {
			return nil, err
		}
	}
	fileSlug := peerConfigFileSlug(peer, siteName)

	if peerUsesMikrotikRSC(*peer) {
		// Extra WG interface (child of a router): render standalone WG interface .rsc snippet
		if peer.ParentPeerID != nil {
			idx := 1
			if peer.WgInterfaceIndex != nil && *peer.WgInterfaceIndex >= 1 {
				idx = *peer.WgInterfaceIndex
			}
			rsc, err := wireguard.RenderMikrotikWireguardInterface(wireguard.MikrotikWireguardInterface{
				Index:           idx,
				PrivateKey:      secrets.PrivateKey,
				ServerPublicKey: srv.PublicKey,
				PresharedKey:    secrets.PresharedKey,
				EndpointHost:    node.PublicHost,
				EndpointPort:    srv.ListenPort,
				PeerIP:          peer.AssignedIP,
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

		// Full MikroTik RouterOS config: board + base + password + wg1 + all child wgN interfaces + service access
		if err := s.ensureRouterServicePassword(ctx, peer, &secrets); err != nil {
			return nil, fmt.Errorf("prepare router service account: %w", err)
		}
		tplKey := ""
		if peer.DeviceTemplateKey != nil {
			tplKey = *peer.DeviceTemplateKey
		}
		primaryIdx := 1
		if peer.WgInterfaceIndex != nil && *peer.WgInterfaceIndex >= 1 {
			primaryIdx = *peer.WgInterfaceIndex
		}
		ifaces := []wireguard.MikrotikWireguardInterface{
			{
				Index:           primaryIdx,
				PrivateKey:      secrets.PrivateKey,
				ServerPublicKey: srv.PublicKey,
				PresharedKey:    secrets.PresharedKey,
				EndpointHost:    node.PublicHost,
				EndpointPort:    srv.ListenPort,
				PeerIP:          peer.AssignedIP,
				MTU:             srv.MTU,
			},
		}

		var children []models.SiteVPNPeer
		if err := s.db.NewSelect().Model(&children).
			Where("parent_peer_id = ?", peer.ID).
			Order("wg_interface_index ASC", "created_at ASC").
			Scan(ctx); err != nil {
			return nil, fmt.Errorf("load child wireguard interfaces: %w", err)
		}
		for i, ch := range children {
			chSec, err := s.decryptPeerSecrets(ch.SecretsEncrypted)
			if err != nil {
				return nil, fmt.Errorf("decrypt child interface %s secrets: %w", ch.ID, err)
			}
			idx := primaryIdx + i + 1
			if ch.WgInterfaceIndex != nil && *ch.WgInterfaceIndex >= 1 {
				idx = *ch.WgInterfaceIndex
			}
			ifaces = append(ifaces, wireguard.MikrotikWireguardInterface{
				Index:           idx,
				PrivateKey:      chSec.PrivateKey,
				ServerPublicKey: srv.PublicKey,
				PresharedKey:    chSec.PresharedKey,
				EndpointHost:    node.PublicHost,
				EndpointPort:    srv.ListenPort,
				PeerIP:          ch.AssignedIP,
				MTU:             srv.MTU,
			})
		}

		rsc, err := wireguard.RenderMikrotikRouterConfig(wireguard.MikrotikRouterRenderParams{
			TemplateKey:      tplKey,
			AdminPassword:    secrets.AdminPassword,
			Interfaces:       ifaces,
			ServicePassword:  secrets.ServicePassword,
			ServiceAllowedIP: wireguard.SystemRelayIP(subnet16).String(),
			Settings:         peer.DeviceSettings,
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

// ensureRouterServicePassword generates and stores the RouterOS REST service password on first config render.
// Locks and re-reads the peer row inside a transaction so concurrent key rotations cannot be overwritten
// with stale secrets from an earlier unlocked read.
func (s *IAMService) ensureRouterServicePassword(ctx context.Context, peer *models.SiteVPNPeer, sec *models.VPNPeerSecrets) error {
	if sec.ServicePassword != "" {
		return nil
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		fresh := new(models.SiteVPNPeer)
		if err := tx.NewSelect().Model(fresh).Where("id = ?", peer.ID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		freshSec, err := s.decryptPeerSecrets(fresh.SecretsEncrypted)
		if err != nil {
			return err
		}
		if freshSec.ServicePassword == "" {
			raw, _, err := wcrypto.GenerateToken(32)
			if err != nil {
				return err
			}
			freshSec.ServicePassword = raw
			enc, err := s.encryptPeerSecrets(freshSec)
			if err != nil {
				return err
			}
			fresh.SecretsEncrypted = enc
			if _, err := tx.NewUpdate().Model(fresh).Column("secrets_encrypted").WherePK().Exec(ctx); err != nil {
				return err
			}
		}
		*peer = *fresh
		*sec = freshSec
		return nil
	})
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
	tn := new(models.VPNNode)
	if err := s.db.NewSelect().Model(tn).Where("id = ?", site.TunnelNodeID).Scan(ctx); err == nil {
		tunnelNode = tn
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

// Internal :8081 node sync and telemetry endpoints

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

type vpnPeerWithSecrets struct {
	Peer    models.SiteVPNPeer
	Secrets models.VPNPeerSecrets
}

// vpnPayloadBuildFailed logs a failed server payload build (the live push is skipped) and returns the warning for
// the response; the node's periodic desired-state pull still converges.
func vpnPayloadBuildFailed(siteID uuid.UUID, nodeName string, err error) string {
	slog.Warn("vpn_build_payload_failed", "site_id", siteID, "node", nodeName, "error", err)
	return fmt.Sprintf("Saved, but the change could not be pushed to node %s right now. It will sync automatically.", nodeName)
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

// buildVPNServerConfPayload constructs the canonical WireGate sync payload from enabled peers sorted by public key
// and attaches a deterministic DesiredHash for drift detection.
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

// computeVPNDesiredHash hashes server parameters and sorted peer specs so orchestrators skip redundant WireGate reloads.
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
