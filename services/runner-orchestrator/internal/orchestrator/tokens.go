package orchestrator

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/wireguard"
	"wiredeck/pkg/wirerelay"
	pb "wiredeck/pkg/wirerelay/v1"
	"wiredeck/services/runner-orchestrator/internal/models"
)

const (
	SiteDataTokenID = "site-data"
)

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func clampUint64ToInt64(v uint64) int64 {
	if v > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(v)
}

func clampInt64ToUint64(v int64) uint64 {
	if v <= 0 {
		return 0
	}
	return uint64(v)
}

func clampIntToUint32(v, minVal int) uint32 {
	if v < minVal {
		v = minVal
	}
	if v > math.MaxInt32 {
		v = math.MaxInt32
	}
	return uint32(v)
}

func clampUint32ToInt(v uint32, fallback int) int {
	if v == 0 {
		return fallback
	}
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	return int(v)
}

func tokenModelToProto(m models.RunnerToken) *pb.TokenPolicy {
	return &pb.TokenPolicy{
		TokenId:              m.TokenID,
		TokenHash:            m.TokenHash,
		AllowedCidrs:         append([]string(nil), m.AllowedCIDRs...),
		DeniedPorts:          append([]uint32(nil), m.DeniedPorts...),
		MaxConcurrentStreams: clampIntToUint32(m.MaxConcurrentStreams, 1),
		MaxBps:               clampInt64ToUint64(m.MaxBps),
		AllowPing:            m.AllowPing,
		AllowTunnel:          m.AllowTunnel,
		IsReservedPool:       m.IsReservedPool,
	}
}

func tokenModelToSpec(m models.RunnerToken) internalclient.RunnerTokenPolicySpec {
	return internalclient.RunnerTokenPolicySpec{
		TokenID:              m.TokenID,
		ScopeType:            m.ScopeType,
		AllowedCIDRs:         append([]string(nil), m.AllowedCIDRs...),
		DeniedPorts:          append([]uint32(nil), m.DeniedPorts...),
		MaxConcurrentStreams: clampIntToUint32(m.MaxConcurrentStreams, 1),
		MaxBps:               clampInt64ToUint64(m.MaxBps),
		AllowPing:            m.AllowPing,
		AllowTunnel:          m.AllowTunnel,
		IsReservedPool:       m.IsReservedPool,
	}
}

// computeTokensFingerprintFromRows derives the site token fingerprint strictly from this node's own
// persisted runner_tokens rows, using the same canonical algorithm as core-iam.
func computeTokensFingerprintFromRows(rows []models.RunnerToken) string {
	if len(rows) == 0 {
		return ""
	}
	specs := make([]internalclient.RunnerTokenPolicySpec, len(rows))
	for i, r := range rows {
		specs[i] = tokenModelToSpec(r)
	}
	return internalclient.ComputeTokensFingerprint(specs)
}

func (s *Service) loadSiteTokenRows(ctx context.Context, siteID uuid.UUID) ([]models.RunnerToken, error) {
	var rows []models.RunnerToken
	if err := s.db.NewSelect().Model(&rows).Where("site_id = ?", siteID).Scan(ctx); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *Service) saveTokensFingerprint(ctx context.Context, siteID uuid.UUID, fp string) error {
	_, err := s.db.NewUpdate().Model((*models.Runner)(nil)).
		Set("tokens_fingerprint = ?, updated_at = ?", fp, time.Now().UTC()).
		Where("site_id = ?", siteID).
		Exec(ctx)
	return err
}

func (s *Service) getAdminRunnerToken(ctx context.Context, siteID uuid.UUID) (string, error) {
	r := new(models.Runner)
	if err := s.db.NewSelect().Model(r).Where("site_id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	if len(r.AuthTokenEncrypted) == 0 {
		return "", nil
	}
	dec, err := s.tokenCipher.Decrypt(r.AuthTokenEncrypted)
	if err != nil {
		return "", err
	}
	return string(dec), nil
}

func (s *Service) runnerDialAddress(r *models.Runner) string {
	addr := wirerelay.RunnerAddress(r.SiteID.String())
	if s.cfg.TunnelPublishPorts && r.GRPCPort > 0 && s.cfg.NodeAccessHost != "" {
		addr = fmt.Sprintf("%s:%d", s.cfg.NodeAccessHost, r.GRPCPort)
	}
	return addr
}

// GetScopedRunnerAuth returns the dial address and decrypted scoped bearer token for tokenID
// on siteID. When tokenID is SiteDataTokenID and no row exists yet (rolling upgrade), it falls
// back to the runner's legacy token until the next reconcile syncs runner_tokens.
func (s *Service) GetScopedRunnerAuth(ctx context.Context, siteID uuid.UUID, tokenID string) (*internalclient.RunnerAuthResponse, error) {
	tokenID = strings.TrimSpace(tokenID)
	if tokenID == "" {
		tokenID = SiteDataTokenID
	}
	r := new(models.Runner)
	if err := s.db.NewSelect().Model(r).Where("site_id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	rt := new(models.RunnerToken)
	err := s.db.NewSelect().Model(rt).
		Where("site_id = ? AND token_id = ?", siteID, tokenID).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if tokenID == SiteDataTokenID && len(r.AuthTokenEncrypted) > 0 {
				dec, decErr := s.tokenCipher.Decrypt(r.AuthTokenEncrypted)
				if decErr != nil {
					return nil, decErr
				}
				return &internalclient.RunnerAuthResponse{
					SiteID:    siteID,
					Address:   s.runnerDialAddress(r),
					AuthToken: string(dec),
				}, nil
			}
			return nil, ErrNotFound
		}
		return nil, err
	}

	dec, err := s.tokenCipher.Decrypt(rt.TokenEncrypted)
	if err != nil {
		return nil, err
	}
	return &internalclient.RunnerAuthResponse{
		SiteID:    siteID,
		Address:   s.runnerDialAddress(r),
		AuthToken: string(dec),
	}, nil
}

// upsertTokenRow persists a RunnerToken row while preserving its existing secret token if present.
func (s *Service) upsertTokenRow(ctx context.Context, siteID uuid.UUID, spec internalclient.RunnerTokenPolicySpec) (*models.RunnerToken, error) {
	tokenID := strings.TrimSpace(spec.TokenID)
	if tokenID == "" {
		return nil, fmt.Errorf("tokenId is required")
	}
	scopeType := strings.TrimSpace(spec.ScopeType)
	if scopeType != "SITE_DATA" && scopeType != "PORTAL" {
		if tokenID == SiteDataTokenID {
			scopeType = "SITE_DATA"
		} else {
			scopeType = "PORTAL"
		}
	}

	existing := new(models.RunnerToken)
	err := s.db.NewSelect().Model(existing).
		Where("site_id = ? AND token_id = ?", siteID, tokenID).
		Scan(ctx)
	isNew := errors.Is(err, sql.ErrNoRows)
	if err != nil && !isNew {
		return nil, err
	}

	var encToken []byte
	var tokenHash string
	if !isNew && len(existing.TokenEncrypted) > 0 && existing.TokenHash != "" {
		encToken = existing.TokenEncrypted
		tokenHash = existing.TokenHash
	} else {
		raw, _, genErr := wcrypto.GenerateToken(32)
		if genErr != nil {
			return nil, genErr
		}
		enc, encErr := s.tokenCipher.Encrypt([]byte(raw))
		if encErr != nil {
			return nil, encErr
		}
		encToken = enc
		tokenHash = sha256Hex(raw)
	}

	cidrs := spec.AllowedCIDRs
	if cidrs == nil {
		cidrs = []string{}
	}
	denied := spec.DeniedPorts
	if denied == nil {
		denied = wireguard.DefaultDeniedPorts()
	}
	maxStreams := clampUint32ToInt(spec.MaxConcurrentStreams, 16)

	row := &models.RunnerToken{
		SiteID:               siteID,
		TokenID:              tokenID,
		ScopeType:            scopeType,
		TokenEncrypted:       encToken,
		TokenHash:            tokenHash,
		AllowedCIDRs:         cidrs,
		DeniedPorts:          denied,
		MaxConcurrentStreams: maxStreams,
		MaxBps:               clampUint64ToInt64(spec.MaxBps),
		AllowPing:            spec.AllowPing,
		AllowTunnel:          spec.AllowTunnel,
		IsReservedPool:       spec.IsReservedPool,
		UpdatedAt:            time.Now().UTC(),
	}
	if isNew {
		if _, err := s.db.NewInsert().Model(row).Exec(ctx); err != nil {
			return nil, err
		}
	} else {
		if _, err := s.db.NewUpdate().Model(row).
			Column("scope_type", "token_encrypted", "token_hash", "allowed_cidrs", "denied_ports", "max_concurrent_streams", "max_bps", "allow_ping", "allow_tunnel", "is_reserved_pool", "updated_at").
			Where("site_id = ? AND token_id = ?", siteID, tokenID).
			Exec(ctx); err != nil {
			return nil, err
		}
	}
	return row, nil
}

// syncSiteTokens reconciles runner_tokens for siteID against specs (preserving existing secrets),
// pushes the full snapshot atomically to WireRelay via SyncTokenPolicies, and only persists
// tokens_fingerprint (computed from the pushed rows) after WireRelay accepts the snapshot.
func (s *Service) syncSiteTokens(ctx context.Context, siteID uuid.UUID, specs []internalclient.RunnerTokenPolicySpec, _ string) error {
	// Clear the persisted fingerprint before pushing so a failed push (e.g. right after a runner
	// container restart) cannot leave a stale matching fingerprint that causes reconcile to skip it.
	if err := s.saveTokensFingerprint(ctx, siteID, ""); err != nil {
		return err
	}
	if len(specs) == 0 {
		// No policy snapshot supplied (e.g., older caller); still re-push any persisted tokens to WireRelay.
		pushedFP, err := s.pushAllTokensToRunner(ctx, siteID)
		if err != nil {
			return err
		}
		if pushedFP != "" {
			return s.saveTokensFingerprint(ctx, siteID, pushedFP)
		}
		return nil
	}

	keepIDs := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		row, err := s.upsertTokenRow(ctx, siteID, spec)
		if err != nil {
			return err
		}
		keepIDs[row.TokenID] = struct{}{}
	}

	existing, err := s.loadSiteTokenRows(ctx, siteID)
	if err != nil {
		return err
	}
	for _, row := range existing {
		if _, keep := keepIDs[row.TokenID]; !keep {
			if _, err := s.db.NewDelete().Model((*models.RunnerToken)(nil)).
				Where("site_id = ? AND token_id = ?", siteID, row.TokenID).
				Exec(ctx); err != nil {
				return err
			}
		}
	}

	pushedFP, err := s.pushAllTokensToRunner(ctx, siteID)
	if err != nil {
		return err
	}
	return s.saveTokensFingerprint(ctx, siteID, pushedFP)
}

// pushAllTokensToRunner sends all persisted runner_tokens for siteID to WireRelay via SyncTokenPolicies
// and returns the fingerprint of the rows actually accepted by WireRelay.
func (s *Service) pushAllTokensToRunner(ctx context.Context, siteID uuid.UUID) (string, error) {
	adminTok, err := s.getAdminRunnerToken(ctx, siteID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", nil
		}
		return "", err
	}
	rows, err := s.loadSiteTokenRows(ctx, siteID)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", nil
	}
	protos := make([]*pb.TokenPolicy, 0, len(rows))
	for _, row := range rows {
		protos = append(protos, tokenModelToProto(row))
	}

	client, err := s.getGRPCClient(siteID)
	if err != nil {
		return "", err
	}
	callCtx, cancel := context.WithTimeout(wirerelay.WithAuthToken(ctx, adminTok), 5*time.Second)
	defer cancel()
	resp, err := client.SyncTokenPolicies(callCtx, &pb.SyncTokenPoliciesRequest{Policies: protos})
	if err != nil {
		if status.Code(err) == codes.Unimplemented {
			slog.Warn("wirerelay_sync_token_policies_unimplemented", "site_id", siteID)
			return computeTokensFingerprintFromRows(rows), nil
		}
		return "", err
	}
	slog.Info("wirerelay_tokens_synced", "site_id", siteID, "policies", resp.GetActivePolicies(), "terminated", resp.GetStreamsTerminated())
	return computeTokensFingerprintFromRows(rows), nil
}

// UpsertRunnerToken persists one scoped token policy and pushes it live to WireRelay (<5ms, zero restart).
// tokens_fingerprint is computed from this node's own runner_tokens rows and persisted only after WireRelay accepts the change.
func (s *Service) UpsertRunnerToken(ctx context.Context, siteID uuid.UUID, req internalclient.UpsertRunnerTokenRequest) error {
	if !s.cfg.EnableTunnels || s.backend == nil {
		return ErrTunnelsDisabled
	}
	sl := s.runnerLocks.lock(siteID)
	defer sl.unlock()
	r := new(models.Runner)
	if err := s.db.NewSelect().Model(r).Where("site_id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}

	beforeRows, err := s.loadSiteTokenRows(ctx, siteID)
	if err != nil {
		return err
	}
	wasInSync := r.TokensFingerprint != "" && r.TokensFingerprint == computeTokensFingerprintFromRows(beforeRows)

	row, err := s.upsertTokenRow(ctx, siteID, req.Policy)
	if err != nil {
		return err
	}
	// Mark drifted before pushing so any failed push is retried on the next reconcile.
	if err := s.saveTokensFingerprint(ctx, siteID, ""); err != nil {
		return err
	}

	if r.DesiredState != "RUNNING" {
		return nil
	}

	if !wasInSync {
		// Prior drift exists between DB rows and WireRelay; push the full snapshot so WireRelay matches afterRows.
		pushedFP, pushErr := s.pushAllTokensToRunner(ctx, siteID)
		if pushErr != nil {
			return pushErr
		}
		return s.saveTokensFingerprint(ctx, siteID, pushedFP)
	}

	adminTok, err := s.getAdminRunnerToken(ctx, siteID)
	if err != nil {
		return err
	}
	client, err := s.getGRPCClient(siteID)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(wirerelay.WithAuthToken(ctx, adminTok), 5*time.Second)
	defer cancel()
	resp, err := client.UpsertTokenPolicy(callCtx, &pb.UpsertTokenPolicyRequest{
		Policy: tokenModelToProto(*row),
	})
	if err != nil {
		if status.Code(err) == codes.Unimplemented {
			slog.Warn("wirerelay_upsert_token_policy_unimplemented", "site_id", siteID, "token_id", row.TokenID)
		} else {
			return err
		}
	} else {
		slog.Info("wirerelay_token_upserted", "site_id", siteID, "token_id", row.TokenID, "terminated", resp.GetStreamsTerminated())
	}

	afterRows, err := s.loadSiteTokenRows(ctx, siteID)
	if err != nil {
		return err
	}
	return s.saveTokensFingerprint(ctx, siteID, computeTokensFingerprintFromRows(afterRows))
}

// DeleteRunnerToken removes one scoped token policy and immediately terminates its active streams on WireRelay.
// tokens_fingerprint is computed from this node's own runner_tokens rows and persisted only after WireRelay accepts the deletion.
func (s *Service) DeleteRunnerToken(ctx context.Context, siteID uuid.UUID, tokenID string, _ string) error {
	if !s.cfg.EnableTunnels || s.backend == nil {
		return ErrTunnelsDisabled
	}
	tokenID = strings.TrimSpace(tokenID)
	if tokenID == "" || tokenID == SiteDataTokenID {
		return fmt.Errorf("invalid tokenId %q", tokenID)
	}
	sl := s.runnerLocks.lock(siteID)
	defer sl.unlock()
	r := new(models.Runner)
	if err := s.db.NewSelect().Model(r).Where("site_id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}

	beforeRows, err := s.loadSiteTokenRows(ctx, siteID)
	if err != nil {
		return err
	}
	wasInSync := r.TokensFingerprint != "" && r.TokensFingerprint == computeTokensFingerprintFromRows(beforeRows)

	if _, err := s.db.NewDelete().Model((*models.RunnerToken)(nil)).
		Where("site_id = ? AND token_id = ?", siteID, tokenID).
		Exec(ctx); err != nil {
		return err
	}
	// Mark drifted before pushing so any failed delete push is retried on the next reconcile.
	if err := s.saveTokensFingerprint(ctx, siteID, ""); err != nil {
		return err
	}

	if r.DesiredState != "RUNNING" {
		return nil
	}

	if !wasInSync {
		pushedFP, pushErr := s.pushAllTokensToRunner(ctx, siteID)
		if pushErr != nil {
			return pushErr
		}
		return s.saveTokensFingerprint(ctx, siteID, pushedFP)
	}

	adminTok, err := s.getAdminRunnerToken(ctx, siteID)
	if err != nil {
		return err
	}
	client, err := s.getGRPCClient(siteID)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(wirerelay.WithAuthToken(ctx, adminTok), 5*time.Second)
	defer cancel()
	resp, err := client.DeleteTokenPolicy(callCtx, &pb.DeleteTokenPolicyRequest{TokenId: tokenID})
	if err != nil {
		if status.Code(err) != codes.Unimplemented {
			return err
		}
	} else {
		slog.Info("wirerelay_token_deleted", "site_id", siteID, "token_id", tokenID, "terminated", resp.GetStreamsTerminated())
	}

	afterRows, err := s.loadSiteTokenRows(ctx, siteID)
	if err != nil {
		return err
	}
	return s.saveTokensFingerprint(ctx, siteID, computeTokensFingerprintFromRows(afterRows))
}
