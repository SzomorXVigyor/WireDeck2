package orchestrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/version"
	"wiredeck/pkg/vpnagent"
	"wiredeck/services/runner-orchestrator/internal/models"
	"wiredeck/services/runner-orchestrator/internal/vpnbackend"
)

var ErrVPNDisabled = errors.New("vpn server orchestration is disabled on this node")

func (s *Service) saveVPNRuntime(ctx context.Context, rt valkey.VPNServerRuntime) {
	rt.NodeName = s.cfg.NodeName
	s.vpnRTMu.Lock()
	s.vpnRuntime[rt.SiteID] = rt
	s.vpnRTMu.Unlock()

	if s.vk != nil {
		if err := s.vk.SetJSON(ctx, valkey.KeyVPNRuntime(rt.SiteID), rt, valkey.TTLVPNRuntime); err != nil {
			slog.Warn("valkey_save_vpn_runtime_failed", "site_id", rt.SiteID, "error", err)
		}
	}
}

func (s *Service) getVPNRuntime(ctx context.Context, siteID uuid.UUID) (valkey.VPNServerRuntime, bool) {
	if s.vk != nil {
		if rt, ok, err := valkey.GetJSON[valkey.VPNServerRuntime](ctx, s.vk, valkey.KeyVPNRuntime(siteID)); err == nil && ok {
			return rt, true
		}
	}
	s.vpnRTMu.RLock()
	rt, ok := s.vpnRuntime[siteID]
	s.vpnRTMu.RUnlock()
	return rt, ok
}

func (s *Service) deleteVPNRuntime(ctx context.Context, siteID uuid.UUID) {
	s.vpnRTMu.Lock()
	delete(s.vpnRuntime, siteID)
	s.vpnRTMu.Unlock()
	if s.vk != nil {
		_ = s.vk.Del(ctx, valkey.KeyVPNRuntime(siteID))
	}
}

func (s *Service) saveNodeVPNDesired(ctx context.Context, payload internalclient.VPNServerConfPayload) error {
	desired := payload.DesiredState
	if desired != "STOPPED" {
		desired = "RUNNING"
	}
	payload.DesiredState = desired
	rawJSON, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	enc, err := s.nodeCipher.Encrypt(rawJSON)
	if err != nil {
		return fmt.Errorf("encrypt local node vpn conf: %w", err)
	}
	now := time.Now().UTC()
	row := &models.NodeVPNServer{
		SiteID:        payload.SiteID,
		DesiredHash:   payload.DesiredHash,
		DesiredState:  desired,
		ListenPort:    payload.ListenPort,
		ConfEncrypted: enc,
		SyncedAt:      now,
		UpdatedAt:     now,
	}
	_, err = s.db.NewInsert().Model(row).
		On("CONFLICT (site_id) DO UPDATE").
		Set("desired_hash = EXCLUDED.desired_hash").
		Set("desired_state = EXCLUDED.desired_state").
		Set("listen_port = EXCLUDED.listen_port").
		Set("conf_encrypted = EXCLUDED.conf_encrypted").
		Set("synced_at = EXCLUDED.synced_at").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx)
	return err
}

func (s *Service) loadNodeVPNDesired(ctx context.Context, siteID uuid.UUID) (*internalclient.VPNServerConfPayload, error) {
	row := new(models.NodeVPNServer)
	if err := s.db.NewSelect().Model(row).Where("site_id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return s.decryptNodeVPNRow(row)
}

func (s *Service) decryptNodeVPNRow(row *models.NodeVPNServer) (*internalclient.VPNServerConfPayload, error) {
	plain, err := s.nodeCipher.Decrypt(row.ConfEncrypted)
	if err != nil {
		return nil, fmt.Errorf("decrypt local node vpn conf: %w", err)
	}
	var payload internalclient.VPNServerConfPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return nil, fmt.Errorf("decode local node vpn conf: %w", err)
	}
	return &payload, nil
}

// EnsureVPNServer persists the desired VPN server config in local Postgres, ensures the
// site-vpn container state, and configures wg0 and iptables via WireGate's HTTP API.
func (s *Service) EnsureVPNServer(ctx context.Context, siteID uuid.UUID, payload internalclient.VPNServerConfPayload) (*internalclient.VPNServerRecord, error) {
	if !s.cfg.EnableVPNServers || s.vpnBackend == nil {
		return nil, ErrVPNDisabled
	}
	sl := s.vpnLocks.lock(siteID)
	defer sl.unlock()

	payload.SiteID = siteID
	if err := s.saveNodeVPNDesired(ctx, payload); err != nil {
		return nil, err
	}
	return s.applyVPNServerLocked(ctx, payload)
}

// applyVPNServerFromDB acquires the per-site VPN config lock, reloads the freshest desired snapshot
// from local Postgres (preventing stale-snapshot overwrites), and applies it to the container/WireGate.
func (s *Service) applyVPNServerFromDB(ctx context.Context, siteID uuid.UUID) (*internalclient.VPNServerRecord, error) {
	sl := s.vpnLocks.lock(siteID)
	defer sl.unlock()

	payload, err := s.loadNodeVPNDesired(ctx, siteID)
	if err != nil {
		// Recovery for rotated NODE_ENCRYPTION_KEY or restored node DB: re-fetch from Main Server if reachable.
		if !errors.Is(err, ErrNotFound) && s.coreIAM != nil && s.coreIAM.BaseURL != "" && s.cfg.NodeName != "" {
			var fetched internalclient.VPNServerConfPayload
			if _, fetchErr := s.coreIAM.DoJSON(ctx, http.MethodGet, "/internal/vpn-nodes/"+s.cfg.NodeName+"/sites/"+siteID.String()+"/vpn-conf", nil, &fetched); fetchErr == nil {
				fetched.SiteID = siteID
				if saveErr := s.saveNodeVPNDesired(ctx, fetched); saveErr == nil {
					slog.Info("vpn_local_conf_recovered_from_main", "site_id", siteID)
					payload = &fetched
					err = nil
				}
			}
		}
		if err != nil {
			return nil, err
		}
	}
	return s.applyVPNServerLocked(ctx, *payload)
}

func (s *Service) applyVPNServerLocked(ctx context.Context, payload internalclient.VPNServerConfPayload) (*internalclient.VPNServerRecord, error) {
	siteID := payload.SiteID

	desired := payload.DesiredState
	if desired != "STOPPED" {
		desired = "RUNNING"
	}

	existing := new(models.VPNServer)
	err := s.db.NewSelect().Model(existing).Where("site_id = ?", siteID).Scan(ctx)
	isNew := errors.Is(err, sql.ErrNoRows)
	if err != nil && !isNew {
		return nil, err
	}

	var plainToken string
	var encToken []byte
	if !isNew && len(existing.AuthTokenEncrypted) > 0 {
		if dec, decErr := s.tokenCipher.Decrypt(existing.AuthTokenEncrypted); decErr == nil {
			plainToken = string(dec)
			encToken = existing.AuthTokenEncrypted
		} else {
			slog.Warn("vpn_agent_token_decrypt_failed_rotating", "site_id", siteID, "error", decErr)
		}
	}
	if plainToken == "" {
		raw, _, err := wcrypto.GenerateToken(32)
		if err != nil {
			return nil, err
		}
		enc, err := s.tokenCipher.Encrypt([]byte(raw))
		if err != nil {
			return nil, err
		}
		plainToken = raw
		encToken = enc
	}

	var observed vpnbackend.VPNServerState
	var lastErr string
	configured := false
	now := time.Now().UTC()

	if desired == "STOPPED" {
		if err := s.vpnBackend.Stop(ctx, siteID.String()); err != nil {
			lastErr = err.Error()
		}
		observed, _ = s.vpnBackend.Get(ctx, siteID.String())
	} else {
		observed, err = s.vpnBackend.Ensure(ctx, vpnbackend.VPNServerSpec{
			SiteID:           siteID.String(),
			Image:            s.cfg.WireGateImage,
			ListenPort:       payload.ListenPort,
			AuthToken:        plainToken,
			TokenFingerprint: tokenFingerprint(plainToken),
		})
		if err != nil {
			lastErr = err.Error()
		} else {
			if cfgErr := s.configureWGAgentWithRetry(ctx, siteID, payload, plainToken); cfgErr != nil {
				lastErr = cfgErr.Error()
			} else {
				configured = true
			}
		}
	}

	name := vpnbackend.ContainerName(siteID.String())
	fp := payload.DesiredHash
	var cid *string
	if observed.RuntimeID != "" {
		idCopy := observed.RuntimeID
		cid = &idCopy
	}

	rec := &models.VPNServer{
		SiteID:             siteID,
		ContainerName:      name,
		ContainerID:        cid,
		Image:              s.cfg.WireGateImage,
		ListenPort:         payload.ListenPort,
		ConfFingerprint:    &fp,
		AuthTokenEncrypted: encToken,
		DesiredState:       desired,
		UpdatedAt:          now,
	}
	if !isNew {
		rec.ID = existing.ID
		_, err = s.db.NewUpdate().Model(rec).
			Column("container_id", "image", "listen_port", "conf_fingerprint", "auth_token_encrypted", "desired_state", "updated_at").
			WherePK().Exec(ctx)
	} else {
		rec.ID = uuid.New()
		_, err = s.db.NewInsert().Model(rec).Exec(ctx)
	}
	if err != nil {
		return nil, err
	}

	prevRT, hasPrev := s.getVPNRuntime(ctx, siteID)
	rt := valkey.VPNServerRuntime{
		SiteID:           siteID,
		ContainerID:      observed.RuntimeID,
		ObservedState:    observed.ObservedState,
		Configured:       configured,
		Status:           "UNKNOWN",
		TotalPeers:       len(payload.Peers),
		LastError:        lastErr,
		LastReconciledAt: &now,
	}
	if desired == "STOPPED" {
		rt.Status = "OFFLINE"
		rt.Configured = false
	} else if configured {
		rt.Status = "ONLINE"
		if hasPrev {
			rt.Peers = prevRT.Peers
			rt.ConnectedPeers = prevRT.ConnectedPeers
			rt.RxBytes = prevRT.RxBytes
			rt.TxBytes = prevRT.TxBytes
			rt.UptimeSeconds = prevRT.UptimeSeconds
			rt.LastCheckedAt = prevRT.LastCheckedAt
		}
	} else if lastErr != "" {
		rt.Status = "ERROR"
	}
	s.saveVPNRuntime(ctx, rt)

	dto := toVPNDTO(*rec, &rt)
	if lastErr != "" {
		return &dto, fmt.Errorf("vpn server ensure failed: %s", lastErr)
	}
	return &dto, nil
}

func (s *Service) configureWGAgentWithRetry(ctx context.Context, siteID uuid.UUID, payload internalclient.VPNServerConfPayload, authToken string) error {
	agentClient := vpnagent.NewClient(vpnagent.AgentAddress(vpnbackend.ContainerName(siteID.String())), authToken, 10*time.Second)

	peers := make([]vpnagent.PeerSpec, 0, len(payload.Peers))
	for _, p := range payload.Peers {
		peers = append(peers, vpnagent.PeerSpec{
			PublicKey:    p.PublicKey,
			PresharedKey: p.PresharedKey,
			AllowedIPs:   p.AllowedIPs,
		})
	}
	cfgReq := vpnagent.ConfigureServerRequest{
		PrivateKey:    payload.PrivateKey,
		ListenPort:    51820, // container internal UDP port (published to payload.ListenPort on host)
		SubnetCIDR:    payload.SubnetCIDR,
		ServerIP:      payload.ServerIP,
		SystemRelayIP: payload.SystemRelayIP,
		MTU:           payload.MTU,
		Peers:         peers,
	}

	deadline := time.Now().Add(20 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}

	var lastErr error
	for {
		cCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		_, err := agentClient.ConfigureServer(cCtx, cfgReq)
		cancel()
		if err == nil {
			slog.Info("vpn_server_configured", "site_id", siteID, "port", payload.ListenPort, "peers", len(peers))
			return nil
		}
		// Do not retry permanent 4xx validation/auth errors for 20s.
		var statusErr *vpnagent.HTTPStatusError
		if errors.As(err, &statusErr) && (statusErr.StatusCode == http.StatusBadRequest || statusErr.StatusCode == http.StatusUnauthorized) {
			return fmt.Errorf("configure WireGate for %s rejected: %w", siteID, err)
		}
		lastErr = err
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out configuring WireGate for %s: %w", siteID, lastErr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// UpsertVPNPeer persists the updated full server snapshot into local Postgres and applies
// the peer change live on WireGate in <10ms without restarting the VPN container.
func (s *Service) UpsertVPNPeer(ctx context.Context, siteID uuid.UUID, req internalclient.VPNUpsertPeerRequest) error {
	if !s.cfg.EnableVPNServers || s.vpnBackend == nil {
		return ErrVPNDisabled
	}
	sl := s.vpnLocks.lock(siteID)
	defer sl.unlock()

	req.UpdatedServer.SiteID = siteID
	if err := s.saveNodeVPNDesired(ctx, req.UpdatedServer); err != nil {
		return err
	}
	if req.UpdatedServer.DesiredState == "STOPPED" {
		return nil
	}

	vs, token, err := s.loadVPNServerWithToken(ctx, siteID)
	if err != nil {
		// Container not provisioned yet - fall back to full apply
		_, applyErr := s.applyVPNServerLocked(ctx, req.UpdatedServer)
		return applyErr
	}

	client := vpnagent.NewClient(vpnagent.AgentAddress(vs.ContainerName), token, 8*time.Second)
	err = client.UpsertPeer(ctx, vpnagent.UpsertPeerRequest{
		Peer: vpnagent.PeerSpec{
			PublicKey:    req.Peer.PublicKey,
			PresharedKey: req.Peer.PresharedKey,
			AllowedIPs:   req.Peer.AllowedIPs,
		},
		ReplacePublicKey: req.ReplacePublicKey,
	})
	if err != nil {
		// If WireGate restarted and lost state, heal with full ConfigureServer
		slog.Warn("live_peer_upsert_failed_reconfiguring", "site_id", siteID, "error", err)
		_, applyErr := s.applyVPNServerLocked(ctx, req.UpdatedServer)
		return applyErr
	}
	// Update fingerprint in vpn_servers tracking table
	fp := req.UpdatedServer.DesiredHash
	_, _ = s.db.NewUpdate().Model((*models.VPNServer)(nil)).
		Set("conf_fingerprint = ?, updated_at = ?", fp, time.Now().UTC()).
		Where("site_id = ?", siteID).Exec(ctx)
	return nil
}

// RemoveVPNPeer persists the updated snapshot to local Postgres and live-removes the peer public key.
func (s *Service) RemoveVPNPeer(ctx context.Context, siteID uuid.UUID, req internalclient.VPNRemovePeerRequest) error {
	if !s.cfg.EnableVPNServers || s.vpnBackend == nil {
		return ErrVPNDisabled
	}
	sl := s.vpnLocks.lock(siteID)
	defer sl.unlock()

	req.UpdatedServer.SiteID = siteID
	if err := s.saveNodeVPNDesired(ctx, req.UpdatedServer); err != nil {
		return err
	}
	if req.UpdatedServer.DesiredState == "STOPPED" {
		return nil
	}
	vs, token, err := s.loadVPNServerWithToken(ctx, siteID)
	if err != nil {
		return nil
	}
	client := vpnagent.NewClient(vpnagent.AgentAddress(vs.ContainerName), token, 8*time.Second)
	if err := client.RemovePeer(ctx, req.PublicKey); err != nil {
		slog.Warn("live_peer_remove_failed_reconfiguring", "site_id", siteID, "error", err)
		_, applyErr := s.applyVPNServerLocked(ctx, req.UpdatedServer)
		return applyErr
	}
	fp := req.UpdatedServer.DesiredHash
	_, _ = s.db.NewUpdate().Model((*models.VPNServer)(nil)).
		Set("conf_fingerprint = ?, updated_at = ?", fp, time.Now().UTC()).
		Where("site_id = ?", siteID).Exec(ctx)
	return nil
}

// RestartVPNServer restarts site-vpn-<site_id> and restores its configuration from local Postgres.
func (s *Service) RestartVPNServer(ctx context.Context, siteID uuid.UUID) error {
	if !s.cfg.EnableVPNServers || s.vpnBackend == nil {
		return ErrVPNDisabled
	}
	sl := s.vpnLocks.lock(siteID)
	defer sl.unlock()

	payload, err := s.loadNodeVPNDesired(ctx, siteID)
	if err != nil {
		return err
	}
	if err := s.vpnBackend.Stop(ctx, siteID.String()); err != nil {
		slog.Warn("vpn_stop_before_restart_failed", "site_id", siteID, "error", err)
	}
	if payload.DesiredState == "" {
		payload.DesiredState = "RUNNING"
	}
	_, err = s.applyVPNServerLocked(ctx, *payload)
	return err
}

// DeleteVPNServer stops & removes site-vpn-<site_id> and cleans local DB rows & runtime cache.
func (s *Service) DeleteVPNServer(ctx context.Context, siteID uuid.UUID) error {
	if !s.cfg.EnableVPNServers || s.vpnBackend == nil {
		return nil
	}
	sl := s.vpnLocks.lock(siteID)
	defer sl.unlock()
	return s.deleteVPNServerLocked(ctx, siteID)
}

func (s *Service) deleteVPNServerLocked(ctx context.Context, siteID uuid.UUID) error {
	if err := s.vpnBackend.Remove(ctx, siteID.String()); err != nil {
		slog.Warn("vpn_backend_remove_failed", "site_id", siteID, "error", err)
	}
	s.deleteVPNRuntime(ctx, siteID)
	_, _ = s.db.NewDelete().Model((*models.VPNServer)(nil)).Where("site_id = ?", siteID).Exec(ctx)
	_, err := s.db.NewDelete().Model((*models.NodeVPNServer)(nil)).Where("site_id = ?", siteID).Exec(ctx)
	return err
}

func (s *Service) GetVPNServer(ctx context.Context, siteID uuid.UUID) (*internalclient.VPNServerRecord, error) {
	vs := new(models.VPNServer)
	if err := s.db.NewSelect().Model(vs).Where("site_id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var rtPtr *valkey.VPNServerRuntime
	if rt, ok := s.getVPNRuntime(ctx, siteID); ok {
		rtPtr = &rt
	}
	dto := toVPNDTO(*vs, rtPtr)
	return &dto, nil
}

func (s *Service) ListVPNServers(ctx context.Context) ([]internalclient.VPNServerRecord, error) {
	var rows []models.VPNServer
	if err := s.db.NewSelect().Model(&rows).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]internalclient.VPNServerRecord, len(rows))
	for i, r := range rows {
		var rtPtr *valkey.VPNServerRuntime
		if rt, ok := s.getVPNRuntime(ctx, r.SiteID); ok {
			rtCopy := rt
			rtPtr = &rtCopy
		}
		out[i] = toVPNDTO(r, rtPtr)
	}
	return out, nil
}

func (s *Service) loadVPNServerWithToken(ctx context.Context, siteID uuid.UUID) (*models.VPNServer, string, error) {
	vs := new(models.VPNServer)
	if err := s.db.NewSelect().Model(vs).Where("site_id = ?", siteID).Scan(ctx); err != nil {
		return nil, "", err
	}
	dec, err := s.tokenCipher.Decrypt(vs.AuthTokenEncrypted)
	if err != nil {
		return nil, "", err
	}
	return vs, string(dec), nil
}

// SendNodeHeartbeat registers this universal orchestrator agent with Main Server and reports live status.
// Safe and non-blocking when Main Server is unreachable.
func (s *Service) SendNodeHeartbeat(ctx context.Context) {
	if s.coreIAM == nil || s.coreIAM.BaseURL == "" || s.cfg.NodeName == "" {
		return
	}
	var activeVPNCount int
	if s.cfg.EnableVPNServers {
		cnt, _ := s.db.NewSelect().Model((*models.NodeVPNServer)(nil)).Where("desired_state = ?", "RUNNING").Count(ctx)
		activeVPNCount = int(cnt)
	}
	var activeTunnelCount int
	if s.cfg.EnableTunnels {
		cnt, _ := s.db.NewSelect().Model((*models.Runner)(nil)).Where("desired_state = ?", "RUNNING").Count(ctx)
		activeTunnelCount = int(cnt)
	}
	req := internalclient.VPNNodeHeartbeatRequest{
		Name:              s.cfg.NodeName,
		Label:             s.cfg.NodeLabel,
		AccessHost:        s.cfg.NodeAccessHost,
		PublicHost:        s.cfg.NodePublicHost,
		APIURL:            s.cfg.NodeAPIURL,
		EnableVPNServers:  s.cfg.EnableVPNServers,
		EnableTunnels:     s.cfg.EnableTunnels,
		PortMin:           s.cfg.NodePortMin,
		PortMax:           s.cfg.NodePortMax,
		TunnelPortMin:     s.cfg.TunnelPortMin,
		TunnelPortMax:     s.cfg.TunnelPortMax,
		Version:           version.Version,
		ActiveVPNCount:    activeVPNCount,
		ActiveTunnelCount: activeTunnelCount,
		UptimeSeconds:     int64(time.Since(s.startedAt).Seconds()),
	}
	hCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if _, err := s.coreIAM.DoJSON(hCtx, http.MethodPost, "/internal/nodes/heartbeat", req, nil); err != nil {
		slog.Warn("orchestrator_heartbeat_failed", "node", s.cfg.NodeName, "error", err)
	}
}

// SyncVPNFromMainOnce pulls desired VPN server specs from Main Server into local Postgres.
// If Main Server is unreachable or returns non-200, nothing is deleted so the node keeps running offline.
func (s *Service) SyncVPNFromMainOnce(ctx context.Context) {
	if !s.cfg.EnableVPNServers || s.coreIAM == nil || s.coreIAM.BaseURL == "" || s.cfg.NodeName == "" {
		return
	}

	snapshotAt := time.Now()
	var desiredList []internalclient.DesiredVPNServerSpec
	code, err := s.coreIAM.DoJSON(ctx, http.MethodGet, "/internal/vpn-nodes/"+s.cfg.NodeName+"/desired", nil, &desiredList)
	if err != nil || code != http.StatusOK {
		slog.Warn("vpn_sync_main_unreachable_using_local_db", "node", s.cfg.NodeName, "code", code, "error", err)
		return
	}

	var localRows []models.NodeVPNServer
	if err := s.db.NewSelect().Model(&localRows).Scan(ctx); err != nil {
		slog.Warn("vpn_sync_read_local_db_failed", "error", err)
		return
	}
	localBySite := make(map[uuid.UUID]models.NodeVPNServer, len(localRows))
	for _, r := range localRows {
		localBySite[r.SiteID] = r
	}

	desiredBySite := make(map[uuid.UUID]internalclient.DesiredVPNServerSpec, len(desiredList))
	for _, spec := range desiredList {
		desiredBySite[spec.SiteID] = spec
		loc, exists := localBySite[spec.SiteID]
		if exists && loc.DesiredHash == spec.DesiredHash && loc.DesiredState == spec.DesiredState && loc.ListenPort == spec.ListenPort {
			// Verify local encrypted snapshot still decrypts cleanly (auto-recovers after NODE_ENCRYPTION_KEY rotation).
			if _, decErr := s.decryptNodeVPNRow(&loc); decErr == nil {
				continue
			}
			slog.Warn("vpn_sync_local_decrypt_failed_refetching", "site_id", spec.SiteID)
		}
		s.pullVPNDesired(ctx, spec.SiteID, snapshotAt)
	}

	// Refuse to wipe >1 local VPN servers on an empty Main response (protects against stale DB restores;
	// direct admin DELETE still removes servers immediately).
	if len(desiredList) == 0 && len(localRows) > 1 {
		slog.Error("vpn_sync_refused_mass_delete",
			"node", s.cfg.NodeName,
			"local_count", len(localRows),
		)
		return
	}

	// Only delete local sites explicitly absent from an authoritative HTTP 200 response from Main
	for siteID := range localBySite {
		if _, ok := desiredBySite[siteID]; !ok {
			s.removeVPNAbsentFromMain(ctx, siteID, snapshotAt)
		}
	}
}

// pullVPNDesired refreshes one site's local snapshot from Main. The fetch runs under the site lock so a push
// cannot land between fetch and save (which would let the older fetched snapshot overwrite it).
func (s *Service) pullVPNDesired(ctx context.Context, siteID uuid.UUID, snapshotAt time.Time) {
	sl := s.vpnLocks.lock(siteID)
	defer sl.unlock()
	if sl.touchedSince(snapshotAt) {
		return // a push already stored a snapshot at least as new as the desired list we compared against
	}
	var fullConf internalclient.VPNServerConfPayload
	if _, err := s.coreIAM.DoJSON(ctx, http.MethodGet, "/internal/vpn-nodes/"+s.cfg.NodeName+"/sites/"+siteID.String()+"/vpn-conf", nil, &fullConf); err != nil {
		slog.Warn("vpn_sync_fetch_conf_failed", "site_id", siteID, "error", err)
		return
	}
	fullConf.SiteID = siteID
	if err := s.saveNodeVPNDesired(ctx, fullConf); err != nil {
		slog.Warn("vpn_sync_save_local_failed", "site_id", siteID, "error", err)
	}
}

func (s *Service) removeVPNAbsentFromMain(ctx context.Context, siteID uuid.UUID, snapshotAt time.Time) {
	sl := s.vpnLocks.lock(siteID)
	defer sl.unlock()
	if sl.touchedSince(snapshotAt) {
		slog.Info("vpn_sync_skip_delete_site_changed_after_snapshot", "site_id", siteID)
		return
	}
	slog.Info("vpn_sync_removing_deleted_site", "site_id", siteID)
	if err := s.deleteVPNServerLocked(ctx, siteID); err != nil {
		slog.Warn("vpn_sync_remove_failed", "site_id", siteID, "error", err)
	}
}

// ReconcileVPNLocalOnce reconciles all site-vpn-* containers strictly from the node's local Postgres DB.
// Works identically whether Main Server is online or completely offline (autonomous reboot survivability).
func (s *Service) ReconcileVPNLocalOnce(ctx context.Context) {
	if !s.cfg.EnableVPNServers || s.vpnBackend == nil {
		return
	}
	snapshotAt := time.Now()
	var localRows []models.NodeVPNServer
	if err := s.db.NewSelect().Model(&localRows).Scan(ctx); err != nil {
		slog.Warn("vpn_reconcile_read_local_failed", "error", err)
		return
	}

	desiredBySite := make(map[uuid.UUID]models.NodeVPNServer, len(localRows))
	for _, row := range localRows {
		desiredBySite[row.SiteID] = row
		obs, err := s.vpnBackend.Get(ctx, row.SiteID.String())
		if err != nil {
			slog.Warn("vpn_reconcile_inspect_failed", "site_id", row.SiteID, "error", err)
			continue
		}

		if row.DesiredState == "STOPPED" {
			if obs.ObservedState == "running" {
				s.stopVPNIfStillStopped(ctx, row.SiteID, snapshotAt)
			}
			now := time.Now().UTC()
			s.saveVPNRuntime(ctx, valkey.VPNServerRuntime{
				SiteID:           row.SiteID,
				ContainerID:      obs.RuntimeID,
				ObservedState:    obs.ObservedState,
				Configured:       false,
				Status:           "OFFLINE",
				LastReconciledAt: &now,
			})
			continue
		}

		needsHeal := obs.ObservedState != "running" ||
			obs.Image != s.cfg.WireGateImage ||
			obs.ListenPort != row.ListenPort

		if !needsHeal {
			vs, tok, err := s.loadVPNServerWithToken(ctx, row.SiteID)
			if err != nil || vs.ConfFingerprint == nil || *vs.ConfFingerprint != row.DesiredHash {
				needsHeal = true
			} else {
				stCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
				st, stErr := vpnagent.NewClient(vpnagent.AgentAddress(vs.ContainerName), tok, 4*time.Second).GetStatus(stCtx)
				cancel()
				if stErr != nil || !st.Configured {
					needsHeal = true
				}
			}
		}

		if needsHeal {
			slog.Info("vpn_reconcile_healing", "site_id", row.SiteID, "observed", obs.ObservedState)
			// Lock and reload the freshest desired payload from DB so concurrent peer removals
			// can never be overwritten by an older reconcile snapshot.
			if _, err := s.applyVPNServerFromDB(ctx, row.SiteID); err != nil {
				slog.Warn("vpn_reconcile_apply_failed", "site_id", row.SiteID, "error", err)
			}
		}
	}

	// Garbage-collect orphaned site-vpn-* containers absent from local Postgres DB
	observedAll, err := s.vpnBackend.List(ctx)
	if err != nil {
		return
	}
	for _, obs := range observedAll {
		sid, err := uuid.Parse(obs.SiteID)
		if err != nil {
			continue
		}
		if _, ok := desiredBySite[sid]; !ok {
			s.removeOrphanVPNContainer(ctx, sid, snapshotAt)
		}
	}
}

func (s *Service) stopVPNIfStillStopped(ctx context.Context, siteID uuid.UUID, snapshotAt time.Time) {
	sl := s.vpnLocks.lock(siteID)
	defer sl.unlock()
	if sl.touchedSince(snapshotAt) {
		return // a push changed desired state after our snapshot; next cycle re-evaluates
	}
	slog.Info("vpn_reconcile_stopping", "site_id", siteID)
	if err := s.vpnBackend.Stop(ctx, siteID.String()); err != nil {
		slog.Warn("vpn_reconcile_stop_failed", "site_id", siteID, "error", err)
	}
}

func (s *Service) removeOrphanVPNContainer(ctx context.Context, siteID uuid.UUID, snapshotAt time.Time) {
	sl := s.vpnLocks.lock(siteID)
	defer sl.unlock()
	if sl.touchedSince(snapshotAt) {
		slog.Info("vpn_reconcile_skip_gc_site_changed_after_snapshot", "site_id", siteID)
		return
	}
	slog.Info("vpn_reconcile_removing_orphan", "site_id", siteID)
	if err := s.vpnBackend.Remove(ctx, siteID.String()); err != nil {
		slog.Warn("vpn_reconcile_remove_orphan_failed", "site_id", siteID, "error", err)
	}
}

// CheckVPNHealthOnce polls WireGate GetStatus across all RUNNING VPN servers, stores live peer
// handshake/RX/TX telemetry in Valkey (local node) or pushes a batch to Main core-iam (remote node).
func (s *Service) CheckVPNHealthOnce(ctx context.Context) {
	if !s.cfg.EnableVPNServers || s.vpnBackend == nil {
		return
	}
	var rows []models.VPNServer
	if err := s.db.NewSelect().Model(&rows).Where("desired_state = ?", "RUNNING").Scan(ctx); err != nil {
		slog.Warn("vpn_health_list_failed", "error", err)
		return
	}

	var (
		mu      sync.Mutex
		results = make([]valkey.VPNServerRuntime, 0, len(rows))
		sem     = make(chan struct{}, 16)
		wg      sync.WaitGroup
	)
	for _, row := range rows {
		wg.Add(1)
		sem <- struct{}{}
		go func(vs models.VPNServer) {
			defer wg.Done()
			defer func() { <-sem }()
			rt := s.checkOneVPNServer(ctx, vs)
			mu.Lock()
			results = append(results, rt)
			mu.Unlock()
		}(row)
	}
	wg.Wait()

	// Orchestrators without direct Valkey access push telemetry batches to Main Server
	if s.vk == nil && s.coreIAM != nil && s.coreIAM.BaseURL != "" && s.cfg.NodeName != "" && len(results) > 0 {
		pCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		batch := internalclient.VPNNodeTelemetryBatch{
			NodeName: s.cfg.NodeName,
			Servers:  results,
		}
		if _, err := s.coreIAM.DoJSON(pCtx, http.MethodPost, "/internal/nodes/"+s.cfg.NodeName+"/telemetry", batch, nil); err != nil {
			slog.Debug("vpn_telemetry_push_failed", "node", s.cfg.NodeName, "error", err)
		}
	}
}

func (s *Service) checkOneVPNServer(ctx context.Context, vs models.VPNServer) valkey.VPNServerRuntime {
	now := time.Now().UTC()
	prevRT, _ := s.getVPNRuntime(ctx, vs.SiteID)
	cid := ""
	if vs.ContainerID != nil {
		cid = *vs.ContainerID
	}

	decTok, err := s.tokenCipher.Decrypt(vs.AuthTokenEncrypted)
	if err != nil {
		rt := valkey.VPNServerRuntime{
			SiteID:           vs.SiteID,
			ContainerID:      cid,
			ObservedState:    prevRT.ObservedState,
			Status:           "ERROR",
			LastCheckedAt:    &now,
			LastReconciledAt: prevRT.LastReconciledAt,
			LastError:        "decrypt agent token failed",
		}
		s.saveVPNRuntime(ctx, rt)
		return rt
	}

	client := vpnagent.NewClient(vpnagent.AgentAddress(vs.ContainerName), string(decTok), 5*time.Second)
	stCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	st, err := client.GetStatus(stCtx)
	cancel()

	// Fast-path self-healing: if container restarted on its own and lost in-memory wg0 config,
	// immediately restore from local Postgres under per-site lock (works even if Main is offline!).
	if err == nil && !st.Configured {
		slog.Info("vpn_health_detected_unconfigured_agent", "site_id", vs.SiteID)
		sl := s.vpnLocks.lock(vs.SiteID)
		if payload, loadErr := s.loadNodeVPNDesired(ctx, vs.SiteID); loadErr == nil {
			if cfgErr := s.configureWGAgentWithRetry(ctx, vs.SiteID, *payload, string(decTok)); cfgErr == nil {
				reCtx, reCancel := context.WithTimeout(ctx, 5*time.Second)
				st, err = client.GetStatus(reCtx)
				reCancel()
			}
		}
		sl.unlock()
	}

	if err != nil {
		rt := valkey.VPNServerRuntime{
			SiteID:           vs.SiteID,
			ContainerID:      cid,
			ObservedState:    prevRT.ObservedState,
			Configured:       false,
			Status:           "OFFLINE",
			LastCheckedAt:    &now,
			LastReconciledAt: prevRT.LastReconciledAt,
			LastError:        err.Error(),
		}
		s.saveVPNRuntime(ctx, rt)
		return rt
	}

	peers := make([]valkey.VPNPeerRuntime, 0, len(st.Peers))
	connectedCount := 0
	for _, p := range st.Peers {
		if p.Connected {
			connectedCount++
		}
		peers = append(peers, valkey.VPNPeerRuntime{
			PublicKey:           p.PublicKey,
			Endpoint:            p.Endpoint,
			Connected:           p.Connected,
			LastHandshakeAt:     p.LastHandshakeAt,
			HandshakeAgeSeconds: p.HandshakeAgeSeconds,
			RxBytes:             p.RxBytes,
			TxBytes:             p.TxBytes,
		})
	}

	statusStr := "OFFLINE"
	if st.Configured {
		statusStr = "ONLINE"
	}
	rt := valkey.VPNServerRuntime{
		SiteID:           vs.SiteID,
		ContainerID:      cid,
		ObservedState:    "running",
		Configured:       st.Configured,
		Status:           statusStr,
		UptimeSeconds:    st.UptimeSeconds,
		RxBytes:          st.RxBytes,
		TxBytes:          st.TxBytes,
		ConnectedPeers:   connectedCount,
		TotalPeers:       len(peers),
		Peers:            peers,
		LastCheckedAt:    &now,
		LastReconciledAt: prevRT.LastReconciledAt,
	}
	s.saveVPNRuntime(ctx, rt)
	return rt
}

func toVPNDTO(v models.VPNServer, rt *valkey.VPNServerRuntime) internalclient.VPNServerRecord {
	statusStr := "UNKNOWN"
	if v.DesiredState == "STOPPED" {
		statusStr = "OFFLINE"
	}
	rec := internalclient.VPNServerRecord{
		SiteID:        v.SiteID,
		ContainerName: v.ContainerName,
		Image:         v.Image,
		ListenPort:    v.ListenPort,
		DesiredState:  v.DesiredState,
		Status:        statusStr,
	}
	if v.ContainerID != nil {
		rec.ContainerID = *v.ContainerID
	}
	if rt != nil {
		if rt.ContainerID != "" {
			rec.ContainerID = rt.ContainerID
		}
		rec.ObservedState = rt.ObservedState
		rec.Configured = rt.Configured
		if rt.Status != "" {
			rec.Status = rt.Status
		}
		rec.UptimeSeconds = rt.UptimeSeconds
		rec.RxBytes = rt.RxBytes
		rec.TxBytes = rt.TxBytes
		rec.ConnectedPeers = rt.ConnectedPeers
		rec.TotalPeers = rt.TotalPeers
		rec.Peers = rt.Peers
		rec.LastCheckedAt = rt.LastCheckedAt
		rec.LastReconciledAt = rt.LastReconciledAt
		rec.LastError = rt.LastError
	}
	return rec
}
