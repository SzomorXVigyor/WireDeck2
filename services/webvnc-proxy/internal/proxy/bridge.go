package proxy

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/sitecache"
	"wiredeck/pkg/sitesweep"
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/wireguard"
	"wiredeck/pkg/wirerelay"
	pb "wiredeck/pkg/wirerelay/v1"
	"wiredeck/services/webvnc-proxy/internal/models"
	"wiredeck/services/webvnc-proxy/internal/rfb"
)

var (
	ErrNotFound             = errors.New("not found")
	ErrConflict             = errors.New("target name already exists on this site")
	ErrHostOutOfSubnets     = errors.New("target host IP is outside the site's allowed LAN subnets")
	ErrInvalidTicket        = errors.New("invalid or expired WebSocket ticket")
	ErrForbidden            = errors.New("site VNC access denied")
	ErrSessionLimitExceeded = errors.New("concurrent VNC session limit reached")
)

type Config struct {
	IdleTimeout               time.Duration
	MaxSession                time.Duration
	TicketTTL                 time.Duration
	MaxSessionsPerUserPerSite int
	MaxSessionsPerSite        int
	DevDirectDial             bool // Dev-only: bypass WireRelay gRPC and dial TCP directly
}

type Ticket struct {
	SiteID                uuid.UUID  `json:"siteId"`
	ScopeID               uuid.UUID  `json:"scopeId"`
	PortalID              *uuid.UUID `json:"portalId,omitempty"`
	TransportID           uuid.UUID  `json:"transportId"`
	TargetID              uuid.UUID  `json:"targetId"`
	UserID                uuid.UUID  `json:"userId"`
	UserRole              string     `json:"userRole,omitempty"`
	IsPlatformAdmin       bool       `json:"isPlatformAdmin,omitempty"`
	ViewOnly              bool       `json:"viewOnly"`
	MaxConcurrentSessions int        `json:"maxConcurrentSessions,omitempty"`
	MaxSessionMinutes     int        `json:"maxSessionMinutes,omitempty"`
	ExpiresAt             time.Time  `json:"expiresAt"`
	SessionID             uuid.UUID  `json:"sessionId"` // handed to the browser for idle status/keepalive calls
}

type activeSession struct {
	siteID     uuid.UUID
	scopeID    uuid.UUID
	portalID   *uuid.UUID
	targetID   uuid.UUID
	userID     uuid.UUID
	targetHost string
	targetPort int
	viewOnly   bool
	lastInput  *atomic.Int64 // unix nanos of the last human input or keepalive
	cancel     func(reason string)
	done       chan struct{}
}

type Service struct {
	orphanSweep sitesweep.Sweeper
	db          *bun.DB
	vk          *valkey.Client
	cipher      *wcrypto.Cipher
	cache       *sitecache.Cache
	cfg         Config

	ticketMu sync.Mutex
	tickets  map[string]Ticket

	sessMu   sync.Mutex
	sessions map[uuid.UUID]map[uuid.UUID]*activeSession // siteID -> sessionID -> handle
}

// SetValkey enables Valkey-backed single-use WS tickets and live active-session telemetry.
func (s *Service) SetValkey(vk *valkey.Client) {
	s.vk = vk
}

func NewService(db *bun.DB, cipher *wcrypto.Cipher, cache *sitecache.Cache, cfg Config) *Service {
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = time.Hour
	}
	if cfg.MaxSession <= 0 {
		cfg.MaxSession = 8 * time.Hour
	}
	if cfg.TicketTTL <= 0 {
		cfg.TicketTTL = 30 * time.Second
	}
	if cfg.MaxSessionsPerUserPerSite <= 0 {
		cfg.MaxSessionsPerUserPerSite = 5
	}
	if cfg.MaxSessionsPerSite <= 0 {
		cfg.MaxSessionsPerSite = 32
	}
	return &Service{
		db:       db,
		cipher:   cipher,
		cache:    cache,
		cfg:      cfg,
		tickets:  make(map[string]Ticket),
		sessions: make(map[uuid.UUID]map[uuid.UUID]*activeSession),
	}
}

func normalizeIPHost(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexByte(s, '/'); idx > 0 {
		s = s[:idx]
	}
	if addr, err := netip.ParseAddr(s); err == nil {
		return addr.Unmap().String()
	}
	return s
}

func isBlockedManagementPort(port int) bool {
	return wireguard.IsMikroTikManagementPort(port)
}

// Target CRUD

func (s *Service) ListTargets(ctx context.Context, siteID uuid.UUID, portalID *uuid.UUID, activeOnly bool) ([]models.VncTarget, error) {
	var list []models.VncTarget
	q := s.db.NewSelect().Model(&list).Where("site_id = ?", siteID).Order("sort_order ASC", "name ASC")
	if portalID == nil {
		q = q.Where("portal_id IS NULL")
	} else {
		q = q.Where("portal_id = ?", *portalID)
	}
	if activeOnly {
		q = q.Where("is_active = TRUE")
	}
	return list, q.Scan(ctx)
}

type CreateTargetInput struct {
	SiteID     uuid.UUID
	PortalID   *uuid.UUID
	Name       string
	Host       string
	Port       int
	AccessMode string // VIEW_ONLY | INTERACTIVE (defaults to INTERACTIVE)
	Password   string
	LanSubnets []string
}

func (s *Service) CreateTarget(ctx context.Context, in CreateTargetInput) (*models.VncTarget, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 100 {
		return nil, api.NewValidationError("display name must be between 1 and 100 characters")
	}
	host := strings.TrimSpace(in.Host)
	if _, err := netip.ParseAddr(host); err != nil {
		return nil, api.NewValidationError("host must be a valid IPv4 or IPv6 address")
	}
	if in.PortalID != nil && len(in.LanSubnets) == 0 {
		return nil, api.NewValidationError("attach at least one VPN endpoint to this sub-site before adding VNC edge points")
	}
	if (!s.cfg.DevDirectDial || in.PortalID != nil) && !wireguard.ContainsHost(host, in.LanSubnets) {
		return nil, ErrHostOutOfSubnets
	}
	port := in.Port
	if port == 0 {
		port = 5900
	}
	if port < 1 || port > 65535 {
		return nil, api.NewValidationError("port must be between 1 and 65535")
	}
	if isBlockedManagementPort(port) {
		return nil, api.NewValidationError("router management ports (21, 22, 23, 80, 443, 8291, 8728, 8729) are reserved and cannot be used as VNC targets")
	}
	accessMode := strings.TrimSpace(in.AccessMode)
	if accessMode == "" {
		accessMode = models.AccessModeInteractive
	}
	if accessMode != models.AccessModeViewOnly && accessMode != models.AccessModeInteractive {
		return nil, api.NewValidationError("accessMode must be VIEW_ONLY or INTERACTIVE")
	}
	var encPass []byte
	if in.Password != "" {
		var err error
		encPass, err = s.cipher.Encrypt([]byte(in.Password))
		if err != nil {
			return nil, fmt.Errorf("encrypt vnc password: %w", err)
		}
	}

	t := &models.VncTarget{
		ID:                uuid.New(),
		SiteID:            in.SiteID,
		PortalID:          in.PortalID,
		Name:              name,
		Host:              host,
		Port:              port,
		AccessMode:        accessMode,
		PasswordEncrypted: encPass,
		IsActive:          true,
	}
	// New targets go to the end of the site or portal list.
	ordQ := s.db.NewSelect().Model((*models.VncTarget)(nil)).
		ColumnExpr("COALESCE(MAX(sort_order) + 1, 0)").
		Where("site_id = ?", in.SiteID)
	if in.PortalID == nil {
		ordQ = ordQ.Where("portal_id IS NULL")
	} else {
		ordQ = ordQ.Where("portal_id = ?", *in.PortalID)
	}
	if err := ordQ.Scan(ctx, &t.SortOrder); err != nil {
		return nil, err
	}
	if _, err := s.db.NewInsert().Model(t).Exec(ctx); err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, ErrConflict
		}
		return nil, err
	}
	return t, nil
}

type UpdateTargetInput struct {
	SiteID        uuid.UUID
	PortalID      *uuid.UUID
	TargetID      uuid.UUID
	Name          *string
	Host          *string
	Port          *int
	AccessMode    *string
	Password      *string
	ClearPassword bool
	IsActive      *bool
	LanSubnets    []string
}

func (s *Service) UpdateTarget(ctx context.Context, in UpdateTargetInput) (*models.VncTarget, error) {
	t := new(models.VncTarget)
	endpointChanged := false
	modeChanged := false
	deactivated := false

	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		q := tx.NewSelect().Model(t).Where("id = ? AND site_id = ?", in.TargetID, in.SiteID)
		if in.PortalID == nil {
			q = q.Where("portal_id IS NULL")
		} else {
			q = q.Where("portal_id = ?", *in.PortalID)
		}
		if err := q.For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		cols := []string{"updated_at"}
		if in.Name != nil {
			name := strings.TrimSpace(*in.Name)
			if name == "" || len(name) > 100 {
				return api.NewValidationError("display name must be between 1 and 100 characters")
			}
			t.Name = name
			cols = append(cols, "name")
		}
		if in.Host != nil {
			h := strings.TrimSpace(*in.Host)
			if _, err := netip.ParseAddr(h); err != nil {
				return api.NewValidationError("host must be a valid IPv4 or IPv6 address")
			}
			if in.PortalID != nil && len(in.LanSubnets) == 0 {
				return ErrHostOutOfSubnets
			}
			if (!s.cfg.DevDirectDial || in.PortalID != nil) && !wireguard.ContainsHost(h, in.LanSubnets) {
				return ErrHostOutOfSubnets
			}
			if normalizeIPHost(t.Host) != normalizeIPHost(h) {
				endpointChanged = true
			}
			t.Host = h
			cols = append(cols, "host")
		}
		if in.Port != nil {
			if *in.Port < 1 || *in.Port > 65535 {
				return api.NewValidationError("port must be between 1 and 65535")
			}
			if isBlockedManagementPort(*in.Port) {
				return api.NewValidationError("router management ports (21, 22, 23, 80, 443, 8291, 8728, 8729) are reserved and cannot be used as VNC targets")
			}
			if t.Port != *in.Port {
				endpointChanged = true
			}
			t.Port = *in.Port
			cols = append(cols, "port")
		}
		if in.AccessMode != nil {
			m := strings.TrimSpace(*in.AccessMode)
			if m != models.AccessModeViewOnly && m != models.AccessModeInteractive {
				return api.NewValidationError("accessMode must be VIEW_ONLY or INTERACTIVE")
			}
			if t.AccessMode != m {
				modeChanged = true
			}
			t.AccessMode = m
			cols = append(cols, "access_mode")
		}
		if in.ClearPassword {
			t.PasswordEncrypted = nil
			cols = append(cols, "password_encrypted")
		} else if in.Password != nil && *in.Password != "" {
			enc, err := s.cipher.Encrypt([]byte(*in.Password))
			if err != nil {
				return err
			}
			t.PasswordEncrypted = enc
			cols = append(cols, "password_encrypted")
		} else if endpointChanged && len(t.PasswordEncrypted) > 0 {
			// Never replay a stored VNC DES credential against a changed host or port.
			t.PasswordEncrypted = nil
			cols = append(cols, "password_encrypted")
		}
		if in.IsActive != nil {
			if t.IsActive && !*in.IsActive {
				deactivated = true
			}
			t.IsActive = *in.IsActive
			cols = append(cols, "is_active")
		}
		t.UpdatedAt = time.Now().UTC()

		if _, err := tx.NewUpdate().Model(t).Column(cols...).WherePK().Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return ErrConflict
			}
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if endpointChanged || modeChanged || deactivated {
		reason := "target_changed"
		if deactivated {
			reason = "target_disabled"
		}
		go s.DrainTarget(context.Background(), in.SiteID, in.TargetID, reason)
	}
	return t, nil
}

// ReorderTargets stores the display order of a site or portal's targets.
func (s *Service) ReorderTargets(ctx context.Context, siteID uuid.UUID, portalID *uuid.UUID, orderedIDs []uuid.UUID) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now().UTC()
		for idx, id := range orderedIDs {
			q := tx.NewUpdate().Model((*models.VncTarget)(nil)).
				Set("sort_order = ?, updated_at = ?", idx, now).
				Where("id = ? AND site_id = ?", id, siteID)
			if portalID == nil {
				q = q.Where("portal_id IS NULL")
			} else {
				q = q.Where("portal_id = ?", *portalID)
			}
			if _, err := q.Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) DeleteTarget(ctx context.Context, siteID uuid.UUID, portalID *uuid.UUID, targetID uuid.UUID) error {
	q := s.db.NewDelete().Model((*models.VncTarget)(nil)).
		Where("id = ? AND site_id = ?", targetID, siteID)
	if portalID == nil {
		q = q.Where("portal_id IS NULL")
	} else {
		q = q.Where("portal_id = ?", *portalID)
	}
	res, err := q.Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	go s.DrainTarget(context.Background(), siteID, targetID, "target_deleted")
	return nil
}

type ListSessionsFilter struct {
	SiteID          uuid.UUID
	PortalID        *uuid.UUID
	Role            string
	Query           string
	MatchingUserIDs []uuid.UUID
	Before          *time.Time
	Limit           int
}

func escapeILIKE(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func (s *Service) ListSessions(ctx context.Context, f ListSessionsFilter) ([]models.VncSession, bool, error) {
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var list []models.VncSession
	q := s.db.NewSelect().Model(&list).
		Relation("Target").
		Where("vs.site_id = ?", f.SiteID)
	if f.PortalID != nil {
		q = q.Where("vs.portal_id = ?", *f.PortalID)
	} else {
		q = q.Where("vs.portal_id IS NULL")
	}
	if role := strings.TrimSpace(f.Role); role == "SITE_MEMBER" || role == "SITE_OPERATOR" {
		q = q.Where("vs.user_role = ?", role)
	}
	if f.Before != nil {
		q = q.Where("vs.started_at < ?", f.Before.UTC())
	}
	if rawQ := strings.TrimSpace(f.Query); rawQ != "" {
		pat := "%" + escapeILIKE(rawQ) + "%"
		hexPrefix := internalclient.ExtractUserIDSearchPrefix(rawQ)
		q = q.WhereGroup(" AND ", func(sq *bun.SelectQuery) *bun.SelectQuery {
			sq = sq.
				Where("vs.target_name ILIKE ? ESCAPE '\\'", pat).
				WhereOr("COALESCE(vs.close_reason, '') ILIKE ? ESCAPE '\\'", pat)
			if hexPrefix != "" {
				sq = sq.WhereOr("REPLACE(CAST(vs.user_id AS TEXT), '-', '') ILIKE ? ESCAPE '\\'", hexPrefix+"%")
			}
			if len(f.MatchingUserIDs) > 0 {
				sq = sq.WhereOr("vs.user_id IN (?)", bun.List(f.MatchingUserIDs))
			}
			return sq
		})
	}
	err := q.Order("vs.started_at DESC", "vs.id DESC").
		Limit(int64(limit + 1)).
		Scan(ctx)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(list) > limit
	if hasMore {
		list = list[:limit]
	}
	return list, hasMore, nil
}

// Single-use WS ticket

func (s *Service) IssueTicket(ctx context.Context, scopeID uuid.UUID, az *internalclient.SiteAuthzResponse, targetID, userID uuid.UUID) (string, Ticket, error) {
	physSiteID := scopeID
	if az != nil && az.SiteID != uuid.Nil {
		physSiteID = az.SiteID
	}
	var portalID *uuid.UUID
	var maxConcurrent, maxMins int
	transportID := physSiteID

	if az != nil && az.ScopeType == "PORTAL" && az.PortalID != nil {
		pid := *az.PortalID
		portalID = &pid
		if az.TransportID != uuid.Nil {
			transportID = az.TransportID
		} else {
			transportID = pid
		}
		if az.Capabilities != nil {
			maxConcurrent = az.Capabilities.Vnc.MaxConcurrentSessions
			maxMins = az.Capabilities.Vnc.MaxSessionMinutes
		}
	}

	if err := s.checkSessionLimits(physSiteID, portalID, maxConcurrent, userID); err != nil {
		return "", Ticket{}, err
	}

	target := new(models.VncTarget)
	q := s.db.NewSelect().Model(target).Where("id = ? AND site_id = ? AND is_active = TRUE", targetID, physSiteID)
	if portalID == nil {
		q = q.Where("portal_id IS NULL")
	} else {
		q = q.Where("portal_id = ?", *portalID)
	}
	if err := q.Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", Ticket{}, ErrNotFound
		}
		return "", Ticket{}, err
	}
	if portalID != nil {
		if len(az.AllowedEndpoints) == 0 || !wireguard.ContainsHost(target.Host, az.AllowedEndpoints) {
			return "", Ticket{}, ErrForbidden
		}
	}

	raw, _, err := wcrypto.GenerateToken(32)
	if err != nil {
		return "", Ticket{}, err
	}
	exp := time.Now().UTC().Add(s.cfg.TicketTTL)
	ticket := Ticket{
		SiteID:                physSiteID,
		ScopeID:               scopeID,
		PortalID:              portalID,
		TransportID:           transportID,
		TargetID:              targetID,
		UserID:                userID,
		UserRole:              az.AuditRole(),
		IsPlatformAdmin:       az != nil && az.IsPlatformAdmin,
		ViewOnly:              target.AccessMode == models.AccessModeViewOnly,
		MaxConcurrentSessions: maxConcurrent,
		MaxSessionMinutes:     maxMins,
		ExpiresAt:             exp,
		SessionID:             uuid.New(),
	}

	if s.vk != nil {
		if err := s.vk.SetJSON(ctx, valkey.KeyVncWSTicket(raw), ticket, s.cfg.TicketTTL); err != nil {
			return "", Ticket{}, err
		}
		return raw, ticket, nil
	}

	s.ticketMu.Lock()
	now := time.Now().UTC()
	for k, v := range s.tickets {
		if now.After(v.ExpiresAt) {
			delete(s.tickets, k)
		}
	}
	s.tickets[raw] = ticket
	s.ticketMu.Unlock()

	return raw, ticket, nil
}

func (s *Service) consumeTicket(ctx context.Context, raw string) (Ticket, error) {
	if s.vk != nil {
		t, ok, err := valkey.ConsumeJSON[Ticket](ctx, s.vk, valkey.KeyVncWSTicket(raw))
		if err != nil || !ok || time.Now().UTC().After(t.ExpiresAt) {
			return Ticket{}, ErrInvalidTicket
		}
		return t, nil
	}

	s.ticketMu.Lock()
	t, ok := s.tickets[raw]
	if ok {
		delete(s.tickets, raw)
	}
	s.ticketMu.Unlock()
	if !ok || time.Now().UTC().After(t.ExpiresAt) {
		return Ticket{}, ErrInvalidTicket
	}
	return t, nil
}

// Startup reaper, periodic revalidation, drain, and site deletion

// vncSessionRetention is how long ended VNC session audit rows are kept.
const vncSessionRetention = 365 * 24 * time.Hour

// PurgeOldSessions deletes ended VNC session rows that started more than vncSessionRetention ago.
func (s *Service) PurgeOldSessions(ctx context.Context) {
	if s.db == nil {
		return
	}
	res, err := s.db.NewDelete().Model((*models.VncSession)(nil)).
		Where("ended_at IS NOT NULL AND started_at < ?", time.Now().UTC().Add(-vncSessionRetention)).
		Exec(ctx)
	if err != nil {
		slog.Warn("vnc_session_retention_purge_failed", "error", err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		slog.Info("vnc_session_retention_purged", "deleted", n)
	}
}

// SweepOrphanedSites deletes local data of sites core-iam no longer knows (known comes from the last successful
// runtime-state sync), covering a site-delete cleanup call that never arrived.
func (s *Service) SweepOrphanedSites(ctx context.Context, known map[uuid.UUID]struct{}) {
	if s.db == nil {
		return
	}
	var localIDs []uuid.UUID
	targets := s.db.NewSelect().Model((*models.VncTarget)(nil)).Distinct().Column("site_id")
	sessions := s.db.NewSelect().Model((*models.VncSession)(nil)).Distinct().Column("site_id")
	if err := targets.Union(sessions).Scan(ctx, &localIDs); err != nil {
		slog.Warn("orphan_site_sweep_query_failed", "error", err)
		return
	}
	s.orphanSweep.Run(ctx, known, localIDs, s.DeleteSiteData)
}

// ReapStaleSessions closes any vnc_sessions rows left with ended_at IS NULL by a prior crash or restart.
func (s *Service) ReapStaleSessions(ctx context.Context) (int64, error) {
	if s.db == nil {
		return 0, nil
	}
	res, err := s.db.NewUpdate().Model((*models.VncSession)(nil)).
		Set("ended_at = ?", time.Now().UTC()).
		Set("close_reason = COALESCE(close_reason, 'proxy_restart')").
		Where("ended_at IS NULL").
		Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *Service) drainMatching(ctx context.Context, reason string, match func(*activeSession) bool) {
	s.sessMu.Lock()
	var handles []*activeSession
	for _, m := range s.sessions {
		for _, h := range m {
			if match(h) {
				handles = append(handles, h)
			}
		}
	}
	s.sessMu.Unlock()

	for _, h := range handles {
		h.cancel(reason)
	}
	for _, h := range handles {
		select {
		case <-h.done:
		case <-ctx.Done():
			return
		}
	}
}

// DrainSite terminates all active VNC sessions on siteID and waits up to ctx deadline for teardown.
func (s *Service) DrainSite(ctx context.Context, siteID uuid.UUID, reason string) {
	s.drainMatching(ctx, reason, func(h *activeSession) bool { return h.siteID == siteID })
}

// DrainAll terminates every active VNC session across all sites (used on SIGTERM graceful shutdown).
func (s *Service) DrainAll(ctx context.Context, reason string) {
	s.drainMatching(ctx, reason, func(*activeSession) bool { return true })
}

// DrainTarget terminates active VNC sessions connected to a specific target.
func (s *Service) DrainTarget(ctx context.Context, siteID, targetID uuid.UUID, reason string) {
	s.drainMatching(ctx, reason, func(h *activeSession) bool {
		return h.siteID == siteID && h.targetID == targetID
	})
}

// DrainUserSite terminates active VNC sessions for a user on a specific site or portal scope.
func (s *Service) DrainUserSite(ctx context.Context, siteOrPortalID, userID uuid.UUID, reason string) {
	s.drainMatching(ctx, reason, func(h *activeSession) bool {
		return (h.siteID == siteOrPortalID || h.scopeID == siteOrPortalID) && h.userID == userID
	})
}

// DrainPortal terminates all active VNC sessions belonging to portalID.
func (s *Service) DrainPortal(ctx context.Context, portalID uuid.UUID, reason string) {
	s.drainMatching(ctx, reason, func(h *activeSession) bool {
		return h.portalID != nil && *h.portalID == portalID
	})
}

// HandlePortalEndpointsChanged terminates active portal VNC sessions whose target host is no longer
// inside allowedEndpoints.
func (s *Service) HandlePortalEndpointsChanged(ctx context.Context, portalID uuid.UUID, allowedEndpoints []string) {
	s.drainMatching(ctx, "endpoint_removed", func(h *activeSession) bool {
		if h.portalID == nil || *h.portalID != portalID {
			return false
		}
		if len(allowedEndpoints) == 0 {
			return true
		}
		return !wireguard.ContainsHost(h.targetHost, allowedEndpoints)
	})
}

// DeletePortalData drains active sessions and purges VNC targets & sessions for portalID.
func (s *Service) DeletePortalData(ctx context.Context, portalID uuid.UUID) error {
	s.DrainPortal(ctx, portalID, "portal_deleted")
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*models.VncSession)(nil)).Where("portal_id = ?", portalID).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().Model((*models.VncTarget)(nil)).Where("portal_id = ?", portalID).Exec(ctx); err != nil {
			return err
		}
		return nil
	})
}

// DrainUser terminates all active VNC sessions for a user across all sites.
func (s *Service) DrainUser(ctx context.Context, userID uuid.UUID, reason string) {
	s.drainMatching(ctx, reason, func(h *activeSession) bool { return h.userID == userID })
}

// RevalidateActiveSessions re-checks authorization and target state for every open VNC session
// (called from the 15s sync loop) so revoked members, disabled users, or modified/deleted targets
// are disconnected promptly.
func (s *Service) RevalidateActiveSessions(ctx context.Context) {
	s.sessMu.Lock()
	var snap []*activeSession
	for _, m := range s.sessions {
		for _, h := range m {
			snap = append(snap, h)
		}
	}
	s.sessMu.Unlock()
	if len(snap) == 0 {
		return
	}

	// Re-verify authz per unique (scopeID, userID)
	if s.cache != nil {
		type pair struct {
			scopeID uuid.UUID
			userID  uuid.UUID
		}
		checked := make(map[pair]*internalclient.SiteAuthzResponse)
		for _, h := range snap {
			sid := h.scopeID
			if sid == uuid.Nil {
				sid = h.siteID
			}
			p := pair{scopeID: sid, userID: h.userID}
			az, done := checked[p]
			if !done {
				rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				resp, err := s.cache.CheckAuthz(rctx, sid, h.userID)
				cancel()
				if err != nil {
					if internalclient.IsStatus(err, http.StatusNotFound) {
						az = &internalclient.SiteAuthzResponse{Allowed: false}
						checked[p] = az
					} else {
						// Ignore transient control-plane blips
						continue
					}
				} else {
					az = resp
					checked[p] = az
				}
			}
			allowed := az != nil && az.Allowed && az.VncEnabled && (s.cfg.DevDirectDial || az.IsActive)
			if allowed && h.portalID != nil {
				if len(az.AllowedEndpoints) == 0 || !wireguard.ContainsHost(h.targetHost, az.AllowedEndpoints) {
					allowed = false
				}
			}
			if !allowed {
				h.cancel("access_revoked")
			}
		}
	}

	// Re-verify target active state and unchanged host/port
	if s.db != nil {
		targetIDs := make([]uuid.UUID, 0, len(snap))
		seen := make(map[uuid.UUID]struct{}, len(snap))
		for _, h := range snap {
			if _, ok := seen[h.targetID]; !ok {
				seen[h.targetID] = struct{}{}
				targetIDs = append(targetIDs, h.targetID)
			}
		}
		var targets []models.VncTarget
		qctx, qcancel := context.WithTimeout(ctx, 5*time.Second)
		err := s.db.NewSelect().Model(&targets).Where("id IN (?)", bun.List(targetIDs)).Scan(qctx)
		qcancel()
		if err != nil {
			return
		}
		byID := make(map[uuid.UUID]models.VncTarget, len(targets))
		for _, t := range targets {
			byID[t.ID] = t
		}
		for _, h := range snap {
			t, ok := byID[h.targetID]
			wantViewOnly := t.AccessMode == models.AccessModeViewOnly
			if !ok || !t.IsActive || normalizeIPHost(t.Host) != normalizeIPHost(h.targetHost) || t.Port != h.targetPort || wantViewOnly != h.viewOnly {
				h.cancel("target_changed")
			}
		}
	}
}

// DeleteSiteData drains active sessions and atomically purges all VNC sessions & targets for siteID.
func (s *Service) DeleteSiteData(ctx context.Context, siteID uuid.UUID) error {
	s.DrainSite(ctx, siteID, "site_deleted")
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*models.VncSession)(nil)).Where("site_id = ?", siteID).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().Model((*models.VncTarget)(nil)).Where("site_id = ?", siteID).Exec(ctx); err != nil {
			return err
		}
		return nil
	})
}

// Full-duplex WebSocket to WireRelay tunnel bridge

// PreparedSession holds validated session state resolved before upgrading HTTP to WebSocket.
type PreparedSession struct {
	Ticket    Ticket
	Target    *models.VncTarget
	PlainPass string
}

// PrepareStream atomically consumes the single-use WS ticket, re-verifies site
// authorization, loads the active VNC target, and decrypts any saved VNC password
// before the HTTP handler upgrades the connection to WebSocket.
func (s *Service) PrepareStream(ctx context.Context, rawTicket string) (*PreparedSession, error) {
	ticket, err := s.consumeTicket(ctx, rawTicket)
	if err != nil {
		return nil, ErrInvalidTicket
	}

	scopeID := ticket.ScopeID
	if scopeID == uuid.Nil {
		scopeID = ticket.SiteID
	}
	// Re-verify membership & vncEnabled at connection time
	authz, err := s.cache.CheckAuthz(ctx, scopeID, ticket.UserID)
	if err != nil || !authz.Allowed || !authz.VncEnabled || (!s.cfg.DevDirectDial && !authz.IsActive) {
		return nil, ErrForbidden
	}

	target := new(models.VncTarget)
	tq := s.db.NewSelect().Model(target).Where("id = ? AND site_id = ? AND is_active = TRUE", ticket.TargetID, ticket.SiteID)
	if ticket.PortalID == nil {
		tq = tq.Where("portal_id IS NULL")
	} else {
		tq = tq.Where("portal_id = ?", *ticket.PortalID)
	}
	if err := tq.Scan(ctx); err != nil {
		return nil, ErrNotFound
	}
	if isBlockedManagementPort(target.Port) {
		return nil, ErrForbidden
	}
	if ticket.PortalID != nil {
		if len(authz.AllowedEndpoints) == 0 || !wireguard.ContainsHost(target.Host, authz.AllowedEndpoints) {
			return nil, ErrForbidden
		}
	}
	if target.AccessMode == models.AccessModeViewOnly {
		ticket.ViewOnly = true
	}

	var plainPass string
	if len(target.PasswordEncrypted) > 0 {
		dec, err := s.cipher.Decrypt(target.PasswordEncrypted)
		if err != nil {
			slog.Error("decrypt_vnc_password_failed", "target_id", target.ID, "error", err)
			return nil, fmt.Errorf("decrypt target credential: %w", err)
		}
		plainPass = string(dec)
	}

	return &PreparedSession{
		Ticket:    ticket,
		Target:    target,
		PlainPass: plainPass,
	}, nil
}

const defaultHandshakeTimeout = 20 * time.Second

func (s *Service) HandleStream(ctx context.Context, ws *websocket.Conn, prep *PreparedSession) {
	ticket := prep.Ticket
	target := prep.Target
	plainPass := prep.PlainPass

	// Session context bounded by max session duration, handshake timeout, idle timeout, and drain signals
	sessCtx, baseCancel := context.WithCancel(ctx)
	var reasonMu sync.Mutex
	closeReason := ""
	setReason := func(r string) {
		if r == "" {
			return
		}
		reasonMu.Lock()
		if closeReason == "" {
			closeReason = r
		}
		reasonMu.Unlock()
	}
	cancelWithReason := func(r string) {
		setReason(r)
		baseCancel()
	}
	defer baseCancel()

	maxDur := s.cfg.MaxSession
	if ticket.MaxSessionMinutes > 0 {
		capDur := time.Duration(ticket.MaxSessionMinutes) * time.Minute
		if maxDur <= 0 || capDur < maxDur {
			maxDur = capDur
		}
	}
	if maxDur > 0 {
		maxTimer := time.AfterFunc(maxDur, func() {
			cancelWithReason("max_duration")
		})
		defer maxTimer.Stop()
	}

	// Register the session BEFORE dialing or handshaking so DrainSite immediately aborts
	// hanging dials and RFB handshakes, and atomically enforce per-user/per-site/per-portal session caps.
	sessID := ticket.SessionID
	if sessID == uuid.Nil {
		sessID = uuid.New()
	}
	doneCh := make(chan struct{})
	lastInputActivity := &atomic.Int64{}
	lastInputActivity.Store(time.Now().UnixNano())
	scopeID := ticket.ScopeID
	if scopeID == uuid.Nil {
		scopeID = ticket.SiteID
	}
	if !s.registerSession(ticket.SiteID, ticket.PortalID, ticket.MaxConcurrentSessions, sessID, &activeSession{
		siteID:     ticket.SiteID,
		scopeID:    scopeID,
		portalID:   ticket.PortalID,
		targetID:   target.ID,
		userID:     ticket.UserID,
		targetHost: target.Host,
		targetPort: target.Port,
		viewOnly:   ticket.ViewOnly,
		lastInput:  lastInputActivity,
		cancel:     cancelWithReason,
		done:       doneCh,
	}) {
		close(doneCh)
		_ = ws.Close(websocket.StatusTryAgainLater, "concurrent VNC session limit reached")
		return
	}
	defer func() {
		s.unregisterSession(ticket.SiteID, sessID)
		close(doneCh)
	}()

	// Wrap WebSocket as an io.ReadWriter using coder/websocket's binary net.Conn adapter.
	// Use ws.CloseNow() on cancellation so a silent/dead peer never stalls teardown for the 5s WS close handshake.
	wsConn := websocket.NetConn(sessCtx, ws, websocket.MessageBinary)
	stopWSClose := context.AfterFunc(sessCtx, func() { _ = ws.CloseNow() })
	defer func() {
		stopWSClose()
		if sessCtx.Err() != nil {
			_ = ws.CloseNow()
		} else {
			_ = wsConn.Close()
		}
	}()

	// Bound dial + RFB handshake so a silent target or stalled browser cannot pin a WireRelay stream
	handshakeTimeout := defaultHandshakeTimeout
	if s.cfg.MaxSession > 0 && s.cfg.MaxSession < handshakeTimeout {
		handshakeTimeout = s.cfg.MaxSession
	}
	handshakeTimer := time.AfterFunc(handshakeTimeout, func() {
		cancelWithReason("handshake_timeout")
	})
	defer handshakeTimer.Stop()

	// Dial remote VNC host via WireRelay gRPC TunnelStream using the scoped transport token
	// (portal scoped token for sub-sites, site-data token for physical sites).
	transportID := ticket.TransportID
	if transportID == uuid.Nil {
		transportID = ticket.SiteID
	}
	targetRW, closeTarget, err := s.openTargetStream(sessCtx, transportID, target.Host, target.Port)
	if err != nil {
		slog.Warn("vnc_target_dial_failed", "site_id", ticket.SiteID, "portal_id", ticket.PortalID, "target_id", target.ID, "error", err)
		if sessCtx.Err() != nil {
			_ = ws.CloseNow()
		} else {
			// The raw error names internal runners and RPCs; it stays in the log above. Host and port are the
			// operator-configured target, already visible to physical-site members in the target list.
			failMsg := fmt.Sprintf("Failed to reach VNC target (%s:%d)", target.Host, target.Port)
			if ticket.PortalID != nil {
				failMsg = "Failed to reach VNC display"
			}
			rfb.WriteBrowserFailure(wsConn, false, failMsg)
			_ = ws.Close(websocket.StatusTryAgainLater, "failed to reach VNC target")
		}
		return
	}
	defer closeTarget()

	// Server-side RFB DES auth when a password is stored; for passwordless targets, require a valid
	// RFB server banner before forwarding any browser traffic so VNC cannot act as a raw TCP tunnel.
	if plainPass != "" {
		if err := rfb.ProxyHandshake(wsConn, targetRW, plainPass); err != nil {
			slog.Warn("rfb_handshake_failed", "site_id", ticket.SiteID, "target_id", target.ID, "error", err)
			if sessCtx.Err() != nil {
				_ = ws.CloseNow()
			} else {
				_ = ws.Close(websocket.StatusPolicyViolation, "VNC authentication failed")
			}
			return
		}
	} else {
		banner, err := rfb.VerifyServerBanner(targetRW)
		if err != nil {
			slog.Warn("rfb_banner_verification_failed", "site_id", ticket.SiteID, "target_id", target.ID, "error", err)
			if sessCtx.Err() != nil {
				_ = ws.CloseNow()
			} else {
				rfb.WriteBrowserFailure(wsConn, false, "Target is not a valid VNC (RFB) server")
				_ = ws.Close(websocket.StatusPolicyViolation, "target did not send a valid RFB banner")
			}
			return
		}
		if _, err := wsConn.Write(banner); err != nil {
			slog.Warn("rfb_banner_forward_failed", "site_id", ticket.SiteID, "target_id", target.ID, "error", err)
			_ = ws.CloseNow()
			return
		}
	}
	handshakeTimer.Stop()

	// Persist VncSession open row (fail closed if OLTP audit INSERT fails).
	// Platform Admin sessions are intentionally excluded from site operator audit logs.
	tid := target.ID
	sessRow := &models.VncSession{
		ID:         sessID,
		SiteID:     ticket.SiteID,
		PortalID:   ticket.PortalID,
		TargetID:   &tid,
		TargetName: target.Name,
		UserID:     ticket.UserID,
		UserRole:   ticket.UserRole,
		StartedAt:  time.Now().UTC(),
	}
	if s.db != nil && !ticket.IsPlatformAdmin {
		if _, err := s.db.NewInsert().Model(sessRow).Exec(context.Background()); err != nil {
			slog.Error("insert_vnc_session_failed_aborting", "site_id", ticket.SiteID, "target_id", target.ID, "error", err)
			_ = ws.Close(websocket.StatusInternalError, "failed to record VNC session")
			return
		}
	}

	var bytesIn, bytesOut atomic.Int64
	lastInputActivity.Store(time.Now().UnixNano()) // the idle clock starts once the session is usable

	publishLiveSession := func() {
		if s.vk == nil {
			return
		}
		pctx, pcancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer pcancel()
		_ = s.vk.HSetJSON(pctx, valkey.KeyVncActiveSessions(ticket.SiteID), sessID.String(), valkey.VncActiveSession{
			SessionID:      sessID,
			SiteID:         ticket.SiteID,
			TargetID:       target.ID,
			TargetName:     target.Name,
			UserID:         ticket.UserID,
			StartedAt:      sessRow.StartedAt,
			LastActivityAt: time.Unix(0, lastInputActivity.Load()).UTC(),
			BytesIn:        bytesIn.Load(),
			BytesOut:       bytesOut.Load(),
			UpdatedAt:      time.Now().UTC(),
		}, valkey.TTLVncActive)
	}
	publishLiveSession()
	defer func() {
		if s.vk != nil {
			dctx, dcancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = s.vk.HDel(dctx, valkey.KeyVncActiveSessions(ticket.SiteID), sessID.String())
			dcancel()
		}
	}()

	// Idle timeout watchdog and Valkey heartbeat; counts browser->target input only so HMI screen updates do not reset idle time.
	idleTickInterval := 10 * time.Second
	if s.cfg.IdleTimeout < idleTickInterval {
		idleTickInterval = max(s.cfg.IdleTimeout/2, 20*time.Millisecond)
	}
	go func() {
		ticker := time.NewTicker(idleTickInterval)
		defer ticker.Stop()
		for {
			select {
			case <-sessCtx.Done():
				return
			case <-ticker.C:
				publishLiveSession()
				idle := time.Since(time.Unix(0, lastInputActivity.Load()))
				if idle >= s.cfg.IdleTimeout {
					cancelWithReason("idle_timeout")
					return
				}
			}
		}
	}()

	var wg sync.WaitGroup
	wg.Add(2)

	// Browser -> Target (wrap in server-side RFB ViewOnlyWriter when target is read-only)
	var browserToTarget io.Writer = targetRW
	if ticket.ViewOnly {
		browserToTarget = rfb.NewViewOnlyWriter(targetRW, plainPass != "")
	}
	// Only human input resets the idle timer; noVNC's per-frame update requests do not.
	browserToTarget = rfb.NewInputActivityWriter(browserToTarget, plainPass != "", func() {
		lastInputActivity.Store(time.Now().UnixNano())
	})
	go func() {
		defer wg.Done()
		buf := make([]byte, 32*1024)
		for {
			n, err := wsConn.Read(buf)
			if n > 0 {
				bytesIn.Add(int64(n))
				if _, werr := browserToTarget.Write(buf[:n]); werr != nil {
					cancelWithReason("target_write_error")
					return
				}
			}
			if err != nil {
				cancelWithReason("client_closed")
				return
			}
		}
	}()

	// Target -> Browser
	go func() {
		defer wg.Done()
		buf := make([]byte, 32*1024)
		for {
			n, err := targetRW.Read(buf)
			if n > 0 {
				bytesOut.Add(int64(n))
				if _, werr := wsConn.Write(buf[:n]); werr != nil {
					cancelWithReason("client_write_error")
					return
				}
			}
			if err != nil {
				cancelWithReason("target_closed")
				return
			}
		}
	}()

	wg.Wait()
	// Close target stream strictly after both pump goroutines have exited (avoids concurrent gRPC Send/CloseSend race).
	closeTarget()

	now := time.Now().UTC()
	reasonMu.Lock()
	finalReason := closeReason
	reasonMu.Unlock()
	if finalReason == "" {
		finalReason = "client_closed"
	}

	if s.db != nil && !ticket.IsPlatformAdmin {
		_, err = s.db.NewUpdate().Model((*models.VncSession)(nil)).
			Set("ended_at = ?, bytes_in = ?, bytes_out = ?, close_reason = ?",
				now, bytesIn.Load(), bytesOut.Load(), finalReason).
			Where("id = ?", sessID).
			Exec(context.Background())
		if err != nil {
			slog.Warn("update_vnc_session_failed", "session_id", sessID, "error", err)
		}
	}
	slog.Info("vnc_session_closed",
		"site_id", ticket.SiteID,
		"target_id", target.ID,
		"user_id", ticket.UserID,
		"bytes_in", bytesIn.Load(),
		"bytes_out", bytesOut.Load(),
		"reason", finalReason,
	)
}

func (s *Service) checkSessionLimitsLocked(siteID uuid.UUID, portalID *uuid.UUID, portalMaxConcurrent int, userID uuid.UUID) error {
	m := s.sessions[siteID]
	if s.cfg.MaxSessionsPerSite > 0 && len(m) >= s.cfg.MaxSessionsPerSite {
		return ErrSessionLimitExceeded
	}
	if portalID != nil && portalMaxConcurrent > 0 {
		portalCount := 0
		for _, h := range m {
			if h.portalID != nil && *h.portalID == *portalID {
				portalCount++
			}
		}
		if portalCount >= portalMaxConcurrent {
			return ErrSessionLimitExceeded
		}
	}
	if s.cfg.MaxSessionsPerUserPerSite > 0 {
		userCount := 0
		for _, h := range m {
			if h.userID == userID {
				userCount++
			}
		}
		if userCount >= s.cfg.MaxSessionsPerUserPerSite {
			return ErrSessionLimitExceeded
		}
	}
	return nil
}

func (s *Service) checkSessionLimits(siteID uuid.UUID, portalID *uuid.UUID, portalMaxConcurrent int, userID uuid.UUID) error {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	return s.checkSessionLimitsLocked(siteID, portalID, portalMaxConcurrent, userID)
}

func (s *Service) registerSession(siteID uuid.UUID, portalID *uuid.UUID, portalMaxConcurrent int, sessID uuid.UUID, h *activeSession) bool {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	if err := s.checkSessionLimitsLocked(siteID, portalID, portalMaxConcurrent, h.userID); err != nil {
		return false
	}
	if s.sessions[siteID] == nil {
		s.sessions[siteID] = make(map[uuid.UUID]*activeSession)
	}
	s.sessions[siteID][sessID] = h
	return true
}

// IdleTimeout is how long a session may go without human input before it is closed.
func (s *Service) IdleTimeout() time.Duration { return s.cfg.IdleTimeout }

// SessionIdleRemaining reports how long the caller's session sessID (opened on scope scopeID) may stay idle
// before the watchdog closes it; with touch it first resets the idle timer (the browser's "continue" button).
// ponytail: looks only at this replica's sessions; scaling webvnc-proxy past one replica needs the keepalive in Valkey.
func (s *Service) SessionIdleRemaining(scopeID, sessID, userID uuid.UUID, touch bool) (time.Duration, error) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	for _, m := range s.sessions {
		h, ok := m[sessID]
		if !ok || h.userID != userID || h.scopeID != scopeID || h.lastInput == nil {
			continue
		}
		if touch {
			h.lastInput.Store(time.Now().UnixNano())
		}
		return max(s.cfg.IdleTimeout-time.Since(time.Unix(0, h.lastInput.Load())), 0), nil
	}
	return 0, ErrNotFound
}

func (s *Service) unregisterSession(siteID, sessID uuid.UUID) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	if m := s.sessions[siteID]; m != nil {
		delete(m, sessID)
		if len(m) == 0 {
			delete(s.sessions, siteID)
		}
	}
}

// openTargetStream dials targetHost:targetPort through the site's WireRelay runner gRPC TunnelStream
// (or directly via TCP when DevDirectDial is enabled for local development).
func (s *Service) openTargetStream(ctx context.Context, siteID uuid.UUID, host string, port int) (io.ReadWriter, func(), error) {
	if s.cfg.DevDirectDial {
		dialer := net.Dialer{Timeout: 5 * time.Second}
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return nil, nil, err
		}
		stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
		var once sync.Once
		closer := func() {
			once.Do(func() {
				stopClose()
				_ = conn.Close()
			})
		}
		return conn, closer, nil
	}

	runnerAuth, err := s.cache.GetRunnerAuth(ctx, siteID)
	if err != nil {
		return nil, nil, fmt.Errorf("fetch runner auth: %w", err)
	}
	grpcConn, client, err := wirerelay.Dial(runnerAuth.Address)
	if err != nil {
		return nil, nil, fmt.Errorf("dial runner %s: %w", runnerAuth.Address, err)
	}

	streamCtx, streamCancel := context.WithCancel(wirerelay.WithAuthToken(ctx, runnerAuth.AuthToken))
	stream, err := client.TunnelStream(streamCtx)
	if err != nil {
		streamCancel()
		_ = grpcConn.Close()
		return nil, nil, fmt.Errorf("open TunnelStream: %w", err)
	}

	if err := stream.Send(&pb.TunnelFrame{
		Frame: &pb.TunnelFrame_Header{
			Header: &pb.TunnelHeader{
				TargetHost: host,
				TargetPort: uint32(port),
				Protocol:   pb.TransportProtocol_TRANSPORT_PROTOCOL_TCP,
				TimeoutMs:  5000,
			},
		},
	}); err != nil {
		streamCancel()
		_ = grpcConn.Close()
		return nil, nil, fmt.Errorf("send TunnelHeader: %w", err)
	}

	ackFrame, err := stream.Recv()
	if err != nil {
		streamCancel()
		_ = grpcConn.Close()
		return nil, nil, fmt.Errorf("recv TunnelAck: %w", err)
	}
	if ack := ackFrame.GetAck(); ack == nil || !ack.GetSuccess() {
		msg := "tunnel rejected"
		if ack != nil && ack.GetErrorMessage() != "" {
			msg = ack.GetErrorMessage()
		}
		streamCancel()
		_ = grpcConn.Close()
		return nil, nil, errors.New(msg)
	}

	adapter := &tunnelReadWriter{stream: stream}
	var once sync.Once
	closer := func() {
		once.Do(func() {
			if streamCtx.Err() == nil {
				_ = stream.Send(&pb.TunnelFrame{Frame: &pb.TunnelFrame_Close{Close: &pb.TunnelClose{Reason: "proxy_closed"}}})
				_ = stream.CloseSend()
			}
			streamCancel()
			_ = grpcConn.Close()
		})
	}
	return adapter, closer, nil
}

type tunnelReadWriter struct {
	stream pb.WireRelayService_TunnelStreamClient
	rem    []byte
}

func (t *tunnelReadWriter) Read(p []byte) (int, error) {
	if len(t.rem) > 0 {
		n := copy(p, t.rem)
		t.rem = t.rem[n:]
		return n, nil
	}
	for {
		frame, err := t.stream.Recv()
		if err != nil {
			return 0, err
		}
		if frame.GetClose() != nil {
			return 0, io.EOF
		}
		payload := frame.GetPayload()
		if len(payload) == 0 {
			continue
		}
		n := copy(p, payload)
		if n < len(payload) {
			t.rem = append([]byte(nil), payload[n:]...)
		}
		return n, nil
	}
}

func (t *tunnelReadWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	cp := make([]byte, len(p))
	copy(cp, p)
	if err := t.stream.Send(&pb.TunnelFrame{
		Frame: &pb.TunnelFrame_Payload{Payload: cp},
	}); err != nil {
		return 0, err
	}
	return len(p), nil
}
