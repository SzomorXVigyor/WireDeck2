package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
	"wiredeck/services/core-iam/internal/models"
)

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
