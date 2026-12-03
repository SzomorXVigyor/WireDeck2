package proxy

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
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
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/wireguard"
	"wiredeck/pkg/wirerelay"
	pb "wiredeck/pkg/wirerelay/v1"
	"wiredeck/services/webvnc-proxy/internal/models"
	"wiredeck/services/webvnc-proxy/internal/rfb"
	"wiredeck/services/webvnc-proxy/internal/sitecache"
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
	SiteID    uuid.UUID
	TargetID  uuid.UUID
	UserID    uuid.UUID
	ExpiresAt time.Time
}

type activeSession struct {
	siteID     uuid.UUID
	targetID   uuid.UUID
	userID     uuid.UUID
	targetHost string
	targetPort int
	cancel     func(reason string)
	done       chan struct{}
}

type Service struct {
	db     *bun.DB
	vk     *valkey.Client
	cipher *wcrypto.Cipher
	cache  *sitecache.Cache
	cfg    Config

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
		cfg.IdleTimeout = 15 * time.Minute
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

// --- Target CRUD ---

func (s *Service) ListTargets(ctx context.Context, siteID uuid.UUID, activeOnly bool) ([]models.VncTarget, error) {
	var list []models.VncTarget
	q := s.db.NewSelect().Model(&list).Where("site_id = ?", siteID).Order("sort_order ASC", "name ASC")
	if activeOnly {
		q = q.Where("is_active = TRUE")
	}
	return list, q.Scan(ctx)
}

type CreateTargetInput struct {
	SiteID     uuid.UUID
	Name       string
	Host       string
	Port       int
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
	if !s.cfg.DevDirectDial && len(in.LanSubnets) > 0 && !wireguard.ContainsHost(host, in.LanSubnets) {
		return nil, ErrHostOutOfSubnets
	}
	port := in.Port
	if port == 0 {
		port = 5900
	}
	if port < 1 || port > 65535 {
		return nil, api.NewValidationError("port must be between 1 and 65535")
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
		Name:              name,
		Host:              host,
		Port:              port,
		PasswordEncrypted: encPass,
		IsActive:          true,
	}
	// New targets go to the end of the site's list.
	if err := s.db.NewSelect().Model((*models.VncTarget)(nil)).
		ColumnExpr("COALESCE(MAX(sort_order) + 1, 0)").
		Where("site_id = ?", in.SiteID).
		Scan(ctx, &t.SortOrder); err != nil {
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
	TargetID      uuid.UUID
	Name          *string
	Host          *string
	Port          *int
	Password      *string
	ClearPassword bool
	IsActive      *bool
	LanSubnets    []string
}

func (s *Service) UpdateTarget(ctx context.Context, in UpdateTargetInput) (*models.VncTarget, error) {
	t := new(models.VncTarget)
	if err := s.db.NewSelect().Model(t).Where("id = ? AND site_id = ?", in.TargetID, in.SiteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	endpointChanged := false
	deactivated := false

	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len(name) > 100 {
			return nil, api.NewValidationError("display name must be between 1 and 100 characters")
		}
		t.Name = name
	}
	if in.Host != nil {
		h := strings.TrimSpace(*in.Host)
		if _, err := netip.ParseAddr(h); err != nil {
			return nil, api.NewValidationError("host must be a valid IPv4 or IPv6 address")
		}
		if !s.cfg.DevDirectDial && len(in.LanSubnets) > 0 && !wireguard.ContainsHost(h, in.LanSubnets) {
			return nil, ErrHostOutOfSubnets
		}
		if normalizeIPHost(t.Host) != normalizeIPHost(h) {
			endpointChanged = true
		}
		t.Host = h
	}
	if in.Port != nil {
		if *in.Port < 1 || *in.Port > 65535 {
			return nil, api.NewValidationError("port must be between 1 and 65535")
		}
		if t.Port != *in.Port {
			endpointChanged = true
		}
		t.Port = *in.Port
	}
	if in.ClearPassword {
		t.PasswordEncrypted = nil
	} else if in.Password != nil && *in.Password != "" {
		enc, err := s.cipher.Encrypt([]byte(*in.Password))
		if err != nil {
			return nil, err
		}
		t.PasswordEncrypted = enc
	} else if endpointChanged && len(t.PasswordEncrypted) > 0 {
		// Security (P2-V2): never replay a stored VNC DES credential against a new host/port.
		t.PasswordEncrypted = nil
	}
	if in.IsActive != nil {
		if t.IsActive && !*in.IsActive {
			deactivated = true
		}
		t.IsActive = *in.IsActive
	}
	t.UpdatedAt = time.Now().UTC()

	_, err := s.db.NewUpdate().Model(t).
		Column("name", "host", "port", "password_encrypted", "is_active", "updated_at").
		WherePK().Exec(ctx)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, ErrConflict
		}
		return nil, err
	}
	if endpointChanged || deactivated {
		reason := "target_changed"
		if deactivated {
			reason = "target_disabled"
		}
		go s.DrainTarget(context.Background(), in.SiteID, in.TargetID, reason)
	}
	return t, nil
}

// ReorderTargets stores the display order of a site's targets. IDs that do not
// belong to the site are ignored.
func (s *Service) ReorderTargets(ctx context.Context, siteID uuid.UUID, orderedIDs []uuid.UUID) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now().UTC()
		for idx, id := range orderedIDs {
			if _, err := tx.NewUpdate().Model((*models.VncTarget)(nil)).
				Set("sort_order = ?, updated_at = ?", idx, now).
				Where("id = ? AND site_id = ?", id, siteID).
				Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) DeleteTarget(ctx context.Context, siteID, targetID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.VncTarget)(nil)).
		Where("id = ? AND site_id = ?", targetID, siteID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	go s.DrainTarget(context.Background(), siteID, targetID, "target_deleted")
	return nil
}

func (s *Service) ListSessions(ctx context.Context, siteID uuid.UUID, limit int) ([]models.VncSession, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var list []models.VncSession
	err := s.db.NewSelect().Model(&list).
		Relation("Target").
		Where("vs.site_id = ?", siteID).
		Order("vs.started_at DESC").
		Limit(limit).
		Scan(ctx)
	return list, err
}

// --- Single-Use WS Ticket ---

func (s *Service) IssueTicket(ctx context.Context, siteID, targetID, userID uuid.UUID) (string, time.Time, error) {
	if err := s.checkSessionLimits(siteID, userID); err != nil {
		return "", time.Time{}, err
	}
	exists, err := s.db.NewSelect().Model((*models.VncTarget)(nil)).
		Where("id = ? AND site_id = ? AND is_active = TRUE", targetID, siteID).
		Exists(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	if !exists {
		return "", time.Time{}, ErrNotFound
	}

	raw, _, err := wcrypto.GenerateToken(32)
	if err != nil {
		return "", time.Time{}, err
	}
	exp := time.Now().UTC().Add(s.cfg.TicketTTL)
	ticket := Ticket{
		SiteID:    siteID,
		TargetID:  targetID,
		UserID:    userID,
		ExpiresAt: exp,
	}

	if s.vk != nil {
		if err := s.vk.SetJSON(ctx, valkey.KeyVncWSTicket(raw), ticket, s.cfg.TicketTTL); err != nil {
			return "", time.Time{}, err
		}
		return raw, exp, nil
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

	return raw, exp, nil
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

// --- Startup Reaper, Periodic Revalidation, Drain & Site Deletion ---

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

// DrainUserSite terminates active VNC sessions for a user on a specific site.
func (s *Service) DrainUserSite(ctx context.Context, siteID, userID uuid.UUID, reason string) {
	s.drainMatching(ctx, reason, func(h *activeSession) bool {
		return h.siteID == siteID && h.userID == userID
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

	// 1. Re-verify authz per unique (siteID, userID)
	if s.cache != nil {
		type pair struct {
			siteID uuid.UUID
			userID uuid.UUID
		}
		checked := make(map[pair]bool)
		for _, h := range snap {
			p := pair{siteID: h.siteID, userID: h.userID}
			allowed, done := checked[p]
			if !done {
				rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				az, err := s.cache.CheckAuthz(rctx, h.siteID, h.userID)
				cancel()
				if err != nil {
					// Ignore transient control-plane blips
					continue
				}
				allowed = az.Allowed && az.VncEnabled && (s.cfg.DevDirectDial || az.IsActive)
				checked[p] = allowed
			}
			if !allowed {
				h.cancel("access_revoked")
			}
		}
	}

	// 2. Re-verify target active + host/port unchanged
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
		err := s.db.NewSelect().Model(&targets).Where("id IN (?)", bun.In(targetIDs)).Scan(qctx)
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
			if !ok || !t.IsActive || normalizeIPHost(t.Host) != normalizeIPHost(h.targetHost) || t.Port != h.targetPort {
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

// --- Full-Duplex WebSocket <-> WireRelay Tunnel Bridge ---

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

	// Re-verify membership & vncEnabled at connection time
	authz, err := s.cache.CheckAuthz(ctx, ticket.SiteID, ticket.UserID)
	if err != nil || !authz.Allowed || !authz.VncEnabled || (!s.cfg.DevDirectDial && !authz.IsActive) {
		return nil, ErrForbidden
	}

	target := new(models.VncTarget)
	if err := s.db.NewSelect().Model(target).
		Where("id = ? AND site_id = ? AND is_active = TRUE", ticket.TargetID, ticket.SiteID).
		Scan(ctx); err != nil {
		return nil, ErrNotFound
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

	if s.cfg.MaxSession > 0 {
		maxTimer := time.AfterFunc(s.cfg.MaxSession, func() {
			cancelWithReason("max_duration")
		})
		defer maxTimer.Stop()
	}

	// Register the session BEFORE dialing or handshaking so DrainSite immediately aborts
	// hanging dials and RFB handshakes, and atomically enforce per-user/per-site session caps.
	sessID := uuid.New()
	doneCh := make(chan struct{})
	if !s.registerSession(ticket.SiteID, sessID, &activeSession{
		siteID:     ticket.SiteID,
		targetID:   target.ID,
		userID:     ticket.UserID,
		targetHost: target.Host,
		targetPort: target.Port,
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

	// Dial remote VNC host via WireRelay gRPC TunnelStream (or direct TCP in dev mode)
	targetRW, closeTarget, err := s.openTargetStream(sessCtx, ticket.SiteID, target.Host, target.Port)
	if err != nil {
		slog.Warn("vnc_target_dial_failed", "site_id", ticket.SiteID, "target_id", target.ID, "error", err)
		if sessCtx.Err() != nil {
			_ = ws.CloseNow()
		} else {
			rfb.WriteBrowserFailure(wsConn, false, fmt.Sprintf("Failed to reach VNC target (%s:%d): %v", target.Host, target.Port, err))
			_ = ws.Close(websocket.StatusTryAgainLater, "failed to reach VNC target")
		}
		return
	}
	defer closeTarget()

	// Dual-mode RFB authentication:
	//   - Saved password configured on edge point -> 100% server-side RFB 3.8 DES auth (D25),
	//     saved password never leaves the backend.
	//   - No saved password -> transparent RFB passthrough so noVNC prompts the user
	//     at connection time if the VNC server requests SecurityType 2, or connects directly for None.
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
	}
	handshakeTimer.Stop()

	// Persist VncSession open row (fail closed if OLTP audit INSERT fails).
	tid := target.ID
	sessRow := &models.VncSession{
		ID:         sessID,
		SiteID:     ticket.SiteID,
		TargetID:   &tid,
		TargetName: target.Name,
		UserID:     ticket.UserID,
		StartedAt:  time.Now().UTC(),
	}
	if s.db != nil {
		if _, err := s.db.NewInsert().Model(sessRow).Exec(context.Background()); err != nil {
			slog.Error("insert_vnc_session_failed_aborting", "site_id", ticket.SiteID, "target_id", target.ID, "error", err)
			_ = ws.Close(websocket.StatusInternalError, "failed to record VNC session")
			return
		}
	}

	var bytesIn, bytesOut atomic.Int64
	lastInputActivity := atomic.Int64{}
	lastInputActivity.Store(time.Now().UnixNano())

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

	// Idle timeout watchdog (D14) + live Valkey session heartbeat.
	// Uses browser->target input frames ONLY so live HMI framebuffer updates never defeat idle timeout.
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

	// Browser -> Target
	go func() {
		defer wg.Done()
		buf := make([]byte, 32*1024)
		for {
			n, err := wsConn.Read(buf)
			if n > 0 {
				bytesIn.Add(int64(n))
				lastInputActivity.Store(time.Now().UnixNano())
				if _, werr := targetRW.Write(buf[:n]); werr != nil {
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

	if s.db != nil {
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

func (s *Service) checkSessionLimitsLocked(siteID, userID uuid.UUID) error {
	m := s.sessions[siteID]
	if s.cfg.MaxSessionsPerSite > 0 && len(m) >= s.cfg.MaxSessionsPerSite {
		return ErrSessionLimitExceeded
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

func (s *Service) checkSessionLimits(siteID, userID uuid.UUID) error {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	return s.checkSessionLimitsLocked(siteID, userID)
}

func (s *Service) registerSession(siteID, sessID uuid.UUID, h *activeSession) bool {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	if err := s.checkSessionLimitsLocked(siteID, h.userID); err != nil {
		return false
	}
	if s.sessions[siteID] == nil {
		s.sessions[siteID] = make(map[uuid.UUID]*activeSession)
	}
	s.sessions[siteID][sessID] = h
	return true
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
