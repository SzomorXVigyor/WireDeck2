package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
	"wiredeck/services/core-iam/internal/models"
)

func (s *IAMService) syncRunner(ctx context.Context, site *models.Site, normalizedConf string) error {
	client := s.tunnelClientForSite(ctx, site)
	if client == nil || client.BaseURL == "" {
		return nil
	}
	desired := "STOPPED"
	if site.IsActive {
		desired = "RUNNING"
	}
	tokens, tokensFP, err := s.buildSiteTokenPolicies(ctx, site)
	if err != nil {
		slog.Warn("build_site_token_policies_failed", "site_id", site.ID, "error", err)
	}
	_, err = client.DoJSON(ctx, http.MethodPut, "/runners/"+site.ID.String(), internalclient.EnsureRunnerRequest{
		Conf:              normalizedConf,
		ConfFingerprint:   site.WireguardMeta.ConfFingerprint,
		TokensFingerprint: tokensFP,
		Tokens:            tokens,
		DesiredState:      desired,
		GRPCPort:          site.TunnelGRPCPort,
	}, nil)
	return err
}

func (s *IAMService) ListRunners(ctx context.Context) ([]internalclient.RunnerRecord, error) {
	var sites []models.Site
	if err := s.db.NewSelect().Model(&sites).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	var nodes []models.VPNNode
	_ = s.db.NewSelect().Model(&nodes).Scan(ctx)
	nodeByID := make(map[uuid.UUID]models.VPNNode, len(nodes))
	for _, n := range nodes {
		nodeByID[n.ID] = n
	}

	// Collect live runner records from all tunnel-enabled orchestrator nodes (best-effort)
	bySite := make(map[uuid.UUID]internalclient.RunnerRecord, len(sites))
	for _, n := range nodes {
		if !n.EnableTunnels || n.APIURL == "" {
			continue
		}
		var nodeRunners []internalclient.RunnerRecord
		if _, err := s.vpnNodeClient(&n).DoJSON(ctx, http.MethodGet, "/runners", nil, &nodeRunners); err != nil {
			slog.Debug("list_runners_node_unreachable", "node", n.Name, "error", err)
			continue
		}
		for _, rec := range nodeRunners {
			idCopy := n.ID
			rec.NodeID = &idCopy
			rec.NodeName = n.Name
			rec.NodeLabel = n.Label
			bySite[rec.SiteID] = rec
		}
	}
	out := make([]internalclient.RunnerRecord, 0, len(sites))
	for _, site := range sites {
		if rec, ok := bySite[site.ID]; ok {
			if rec.GRPCPort == 0 {
				rec.GRPCPort = site.TunnelGRPCPort
			}
			out = append(out, rec)
			continue
		}
		// Fallback from Main Server site metadata + Valkey telemetry (e.g. if remote orchestrator is temporarily offline)
		desired := "STOPPED"
		status := "OFFLINE"
		if site.IsActive {
			desired = "RUNNING"
			status = "UNKNOWN"
		}
		rec := internalclient.RunnerRecord{
			ID:              site.ID,
			SiteID:          site.ID,
			ContainerName:   fmt.Sprintf("site-runner-%s", site.ID.String()),
			ConfFingerprint: site.WireguardMeta.ConfFingerprint,
			DesiredState:    desired,
			Status:          status,
			HandshakeState:  "UNSPECIFIED",
			GRPCPort:        site.TunnelGRPCPort,
		}
		if n, ok := nodeByID[site.TunnelNodeID]; ok {
			idCopy := n.ID
			rec.NodeID = &idCopy
			rec.NodeName = n.Name
			rec.NodeLabel = n.Label
		}
		if s.vk != nil {
			if rt, ok, err := valkey.GetJSON[valkey.RunnerRuntime](ctx, s.vk, valkey.KeyRunnerRuntime(site.ID)); err == nil && ok {
				rec.ContainerID = rt.ContainerID
				rec.ObservedState = rt.ObservedState
				rec.Configured = rt.Configured
				if rt.Status != "" {
					rec.Status = rt.Status
				}
				if rt.HandshakeState != "" {
					rec.HandshakeState = rt.HandshakeState
				}
				rec.HandshakeAgeSeconds = rt.HandshakeAgeSeconds
				rec.LastHandshakeAt = rt.LastHandshakeAt
				rec.LastCheckedAt = rt.LastCheckedAt
				rec.LastReconciledAt = rt.LastReconciledAt
				rec.LastError = rt.LastError
				rec.Stats = rt.Stats
			}
		}
		out = append(out, rec)
	}
	return out, nil
}

func (s *IAMService) GetRunner(ctx context.Context, siteID uuid.UUID) (*internalclient.RunnerRecord, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	node := new(models.VPNNode)
	if err := s.db.NewSelect().Model(node).Where("id = ?", site.TunnelNodeID).Scan(ctx); err != nil {
		return nil, ErrNotFound
	}
	var out internalclient.RunnerRecord
	code, err := s.vpnNodeClient(node).DoJSON(ctx, http.MethodGet, "/runners/"+siteID.String(), nil, &out)
	if err != nil {
		if code == http.StatusNotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	out.NodeID = &node.ID
	out.NodeName = node.Name
	out.NodeLabel = node.Label
	if out.GRPCPort == 0 {
		out.GRPCPort = site.TunnelGRPCPort
	}
	return &out, nil
}

func (s *IAMService) RestartRunner(ctx context.Context, siteID uuid.UUID) error {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if !site.IsActive {
		return fmt.Errorf("%w: cannot restart tunnel for a disabled site", ErrConflict)
	}
	client := s.tunnelClientForSite(ctx, site)
	if client == nil || client.BaseURL == "" {
		return errors.New("tunnel orchestrator is not configured for this site")
	}
	_, err := client.DoJSON(ctx, http.MethodPost, "/runners/"+siteID.String()+"/restart", nil, nil)
	return err
}

func (s *IAMService) InternalRunnerAuth(ctx context.Context, scopeID uuid.UUID) (*internalclient.RunnerAuthResponse, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", scopeID).Scan(ctx); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		// Resolve as sub-site portal and request its dedicated policy-bound token from the parent site's runner.
		portal := new(models.SitePortal)
		if pErr := s.db.NewSelect().Model(portal).Where("id = ?", scopeID).Scan(ctx); pErr != nil {
			if errors.Is(pErr, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, pErr
		}
		if !portal.IsActive {
			return nil, ErrForbidden
		}
		if pErr := s.db.NewSelect().Model(site).Where("id = ?", portal.SiteID).Scan(ctx); pErr != nil {
			if errors.Is(pErr, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, pErr
		}
		client := s.tunnelClientForSite(ctx, site)
		if client == nil || client.BaseURL == "" {
			return nil, ErrNotFound
		}
		var resp internalclient.RunnerAuthResponse
		code, err := client.DoJSON(ctx, http.MethodGet, "/runners/"+site.ID.String()+"/tokens/"+portal.ID.String(), nil, &resp)
		if err != nil {
			if code == http.StatusNotFound {
				return nil, ErrNotFound
			}
			return nil, err
		}
		resp.SiteID = portal.ID
		return &resp, nil
	}
	client := s.tunnelClientForSite(ctx, site)
	if client == nil || client.BaseURL == "" {
		return nil, ErrNotFound
	}
	var resp internalclient.RunnerAuthResponse
	code, err := client.DoJSON(ctx, http.MethodGet, "/runners/"+site.ID.String()+"/token", nil, &resp)
	if err != nil {
		if code == http.StatusNotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &resp, nil
}

func (s *IAMService) InternalDesiredRunnersForNode(ctx context.Context, nodeName string) ([]internalclient.DesiredRunnerSpec, error) {
	node := new(models.VPNNode)
	if err := s.db.NewSelect().Model(node).Where("name = ?", strings.TrimSpace(nodeName)).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if !node.EnableTunnels {
		return []internalclient.DesiredRunnerSpec{}, nil
	}

	var sites []models.Site
	if err := s.db.NewSelect().Model(&sites).Where("tunnel_node_id = ?", node.ID).Scan(ctx); err != nil {
		return nil, err
	}
	siteIDs := make([]uuid.UUID, len(sites))
	for i, site := range sites {
		siteIDs[i] = site.ID
	}
	portalsBySite, err := s.activePortalCIDRsBySite(ctx, siteIDs)
	if err != nil {
		return nil, err // an empty fingerprint would make the node re-push every runner's tokens
	}
	out := make([]internalclient.DesiredRunnerSpec, len(sites))
	for i, site := range sites {
		desired := "STOPPED"
		if site.IsActive {
			desired = "RUNNING"
		}
		tokensFP := internalclient.ComputeTokensFingerprint(siteTokenPolicies(&sites[i], portalsBySite[site.ID]))
		out[i] = internalclient.DesiredRunnerSpec{
			SiteID:            site.ID,
			DesiredState:      desired,
			ConfFingerprint:   site.WireguardMeta.ConfFingerprint,
			TokensFingerprint: tokensFP,
			GRPCPort:          site.TunnelGRPCPort,
		}
	}
	return out, nil
}

func (s *IAMService) InternalRunnerConf(ctx context.Context, siteID uuid.UUID) (*internalclient.RunnerConfResponse, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	plain, err := s.wgCipher.Decrypt(site.WireguardConfEncrypted)
	if err != nil {
		return nil, err
	}
	tokens, tokensFP, err := s.buildSiteTokenPolicies(ctx, site)
	if err != nil {
		slog.Warn("internal_runner_conf_build_tokens_failed", "site_id", site.ID, "error", err)
	}
	desiredState := "RUNNING"
	if !site.IsActive {
		desiredState = "STOPPED"
	}
	return &internalclient.RunnerConfResponse{
		SiteID:            site.ID,
		Conf:              string(plain),
		ConfFingerprint:   site.WireguardMeta.ConfFingerprint,
		TokensFingerprint: tokensFP,
		Tokens:            tokens,
		DesiredState:      desiredState,
		GRPCPort:          site.TunnelGRPCPort,
	}, nil
}
