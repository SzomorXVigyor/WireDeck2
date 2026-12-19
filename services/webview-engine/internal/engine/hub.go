package engine

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
)

const (
	QualityGood               = "GOOD"
	QualityStale              = "STALE"
	QualityBad                = "BAD"
	maxSubscriptionsPerClient = 500
)

// ValueSample represents a live telemetry reading pushed to subscribers and downstream hooks.
type ValueSample struct {
	SiteID    uuid.UUID `json:"siteId"`
	MappingID uuid.UUID `json:"mappingId"`
	Value     *float64  `json:"value"`
	Quality   string    `json:"quality"` // GOOD | STALE | BAD
	Error     string    `json:"error,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// WSTicket binds a single-use 30s WebSocket handshake ticket to a user and site or sub-site portal.
type WSTicket struct {
	UserID               uuid.UUID  `json:"userId"`
	SiteID               uuid.UUID  `json:"siteId"`
	ScopeID              uuid.UUID  `json:"scopeId,omitempty"`
	PortalID             *uuid.UUID `json:"portalId,omitempty"`
	AllowedEndpoints     []string   `json:"allowedEndpoints,omitempty"`
	DisplayName          string     `json:"displayName,omitempty"`
	HideOperatorIdentity bool       `json:"hideOperatorIdentity,omitempty"`
	ExpiresAt            time.Time  `json:"expiresAt"`
}

type wsClientMsg struct {
	Type           string      `json:"type"` // subscribe | unsubscribe | ping
	MappingIDs     []uuid.UUID `json:"mappingIds,omitempty"`
	PollIntervalMs int         `json:"pollIntervalMs,omitempty"`
}

type wsServerMsg struct {
	Type    string        `json:"type"` // snapshot | value_update | alarm_event | pong | error
	Samples []ValueSample `json:"samples,omitempty"`
	Alarm   any           `json:"alarm,omitempty"`
	Message string        `json:"message,omitempty"`
}

type wsClient struct {
	id                   uuid.UUID
	userID               uuid.UUID
	siteID               uuid.UUID
	scopeID              uuid.UUID
	portalID             *uuid.UUID
	allowedEndpoints     []string
	displayName          string
	hideOperatorIdentity bool
	connectedAt          time.Time
	conn                 *websocket.Conn
	sendCh               chan []byte
	cancel               context.CancelFunc
	revoke               func(reason string)
	slow                 func()                 // closes the connection with 1013 so the browser reconnects
	subs                 map[uuid.UUID]struct{} // guarded by TelemetryHub.mu
	pollIntervalMs       int                    // guarded by TelemetryHub.mu
}

// AuthzRecheckResult carries refreshed authorization and portal endpoint state for periodic WS re-checks.
type AuthzRecheckResult struct {
	Allowed              bool
	AllowedEndpoints     []string
	DisplayName          string
	HideOperatorIdentity bool
}

// TelemetryHub manages single-use WS tickets, multiplexed browser WebSocket clients,
// subscription counts (driving demand-driven polling), and live ValueSample fan-out.
type TelemetryHub struct {
	ticketTTL            time.Duration
	onSubChange          func(siteID uuid.UUID, mappingIDs []uuid.UUID)
	filterSiteMappings   func(ctx context.Context, siteID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
	filterPortalMappings func(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, ids []uuid.UUID) ([]uuid.UUID, error)
	projectPortalAlarm   func(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, displayName string, hideOp bool, payload any) (any, bool)
	recheckAuthz         func(ctx context.Context, scopeID, userID uuid.UUID) (AuthzRecheckResult, error)
	recheckInterval      time.Duration
	vk                   *valkey.Client

	// portalAlarmQ moves portal alarm projection (DB lookups) off the publisher's goroutine, which is the device
	// poll path. One FIFO worker keeps per-client event order (raise before clear).
	portalAlarmQ chan portalAlarmJob

	ticketMu sync.Mutex
	tickets  map[string]WSTicket

	mu          sync.RWMutex
	clients     map[uuid.UUID]*wsClient
	mappingSubs map[uuid.UUID]map[uuid.UUID]*wsClient // mappingID -> clientID -> client
	latest      map[uuid.UUID]ValueSample             // mappingID -> last known sample
}

// SetValkey enables Valkey-backed single-use WS tickets and warm latest-value mirroring.
func (h *TelemetryHub) SetValkey(vk *valkey.Client) {
	h.vk = vk
}

// SetSiteMappingFilter registers a callback that filters requested subscription mapping IDs
// down to those owned by the client's site, preventing cross-site subscription leaks and polling.
func (h *TelemetryHub) SetSiteMappingFilter(fn func(ctx context.Context, siteID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)) {
	h.filterSiteMappings = fn
}

// SetPortalMappingFilter registers a callback restricting portal WS subscriptions to dashboard
// registers belonging to the portal's attached VPN endpoints.
func (h *TelemetryHub) SetPortalMappingFilter(fn func(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, ids []uuid.UUID) ([]uuid.UUID, error)) {
	h.filterPortalMappings = fn
}

// SetPortalAlarmProjector registers a callback that filters and aliases live alarm events for portal WS clients.
func (h *TelemetryHub) SetPortalAlarmProjector(fn func(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, displayName string, hideOp bool, payload any) (any, bool)) {
	h.projectPortalAlarm = fn
}

// SetAuthzRechecker registers a callback used by ServeConn to periodically re-verify that a
// connected WebSocket user still has active site WebView authorization and fresh portal endpoints.
func (h *TelemetryHub) SetAuthzRechecker(fn func(ctx context.Context, siteID, userID uuid.UUID) (AuthzRecheckResult, error)) {
	h.recheckAuthz = fn
}

func sanitizeSamplesForClient(portalID *uuid.UUID, batch []ValueSample) []ValueSample {
	if portalID == nil || len(batch) == 0 {
		return batch
	}
	sanitized := make([]ValueSample, len(batch))
	for i, sm := range batch {
		sm.SiteID = *portalID
		if sm.Error != "" {
			sm.Error = "Device temporarily unavailable"
		}
		sanitized[i] = sm
	}
	return sanitized
}

type SiteClientSummary struct {
	Clients            int
	SubscribedMappings int
	Sessions           []valkey.WebviewActiveSession
}

// SiteClientStats returns active WebSocket client counts, active sessions, and unique subscribed mapping counts per site.
func (h *TelemetryHub) SiteClientStats() map[uuid.UUID]SiteClientSummary {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[uuid.UUID]SiteClientSummary)
	uniqueMappings := make(map[uuid.UUID]map[uuid.UUID]struct{})
	for _, c := range h.clients {
		subCount := len(c.subs)
		pollMs := c.pollIntervalMs
		for mid := range c.subs {
			if uniqueMappings[c.siteID] == nil {
				uniqueMappings[c.siteID] = make(map[uuid.UUID]struct{})
			}
			uniqueMappings[c.siteID][mid] = struct{}{}
		}

		st := out[c.siteID]
		st.Clients++
		st.Sessions = append(st.Sessions, valkey.WebviewActiveSession{
			ClientID:        c.id,
			UserID:          c.userID,
			ConnectedAt:     c.connectedAt,
			SubscribedCount: subCount,
			PollIntervalMs:  pollMs,
		})
		out[c.siteID] = st
	}
	for sid, m := range uniqueMappings {
		st := out[sid]
		st.SubscribedMappings = len(m)
		out[sid] = st
	}
	return out
}

func NewTelemetryHub(ticketTTL time.Duration, onSubChange func(uuid.UUID, []uuid.UUID)) *TelemetryHub {
	if ticketTTL <= 0 {
		ticketTTL = 30 * time.Second
	}
	h := &TelemetryHub{
		ticketTTL:       ticketTTL,
		recheckInterval: 45 * time.Second,
		onSubChange:     onSubChange,
		tickets:      make(map[string]WSTicket),
		clients:      make(map[uuid.UUID]*wsClient),
		mappingSubs:  make(map[uuid.UUID]map[uuid.UUID]*wsClient),
		latest:       make(map[uuid.UUID]ValueSample),
		portalAlarmQ: make(chan portalAlarmJob, portalAlarmQueueSize),
	}
	// ponytail: process-lifetime worker with no stop; the hub is a process singleton. Add a Close if hubs
	// ever get created and discarded at runtime.
	go h.runPortalAlarmFanout()
	return h
}

func (h *TelemetryHub) IssueTicket(siteID, userID uuid.UUID) (string, time.Time, error) {
	return h.IssueScopedTicket(WSTicket{UserID: userID, SiteID: siteID, ScopeID: siteID})
}

func (h *TelemetryHub) IssueScopedTicket(ticket WSTicket) (string, time.Time, error) {
	raw, _, err := wcrypto.GenerateToken(32)
	if err != nil {
		return "", time.Time{}, err
	}
	exp := time.Now().UTC().Add(h.ticketTTL)
	ticket.ExpiresAt = exp
	if ticket.ScopeID == uuid.Nil {
		ticket.ScopeID = ticket.SiteID
	}

	if h.vk != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := h.vk.SetJSON(ctx, valkey.KeyWebviewWSTicket(raw), ticket, h.ticketTTL)
		cancel()
		if err != nil {
			return "", time.Time{}, err
		}
		return raw, exp, nil
	}

	now := time.Now().UTC()
	h.ticketMu.Lock()
	for k, v := range h.tickets {
		if now.After(v.ExpiresAt) {
			delete(h.tickets, k)
		}
	}
	h.tickets[raw] = ticket
	h.ticketMu.Unlock()
	return raw, exp, nil
}

func (h *TelemetryHub) ConsumeTicket(raw string) (WSTicket, error) {
	if h.vk != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		t, ok, err := valkey.ConsumeJSON[WSTicket](ctx, h.vk, valkey.KeyWebviewWSTicket(raw))
		cancel()
		if err != nil || !ok || time.Now().UTC().After(t.ExpiresAt) {
			return WSTicket{}, errors.New("invalid or expired WebSocket ticket")
		}
		return t, nil
	}

	h.ticketMu.Lock()
	t, ok := h.tickets[raw]
	if ok {
		delete(h.tickets, raw)
	}
	h.ticketMu.Unlock()
	if !ok || time.Now().UTC().After(t.ExpiresAt) {
		return WSTicket{}, errors.New("invalid or expired WebSocket ticket")
	}
	return t, nil
}

// ActiveMappingIntervals returns the fastest requested interactive poll interval
// across all connected browser tabs subscribed to each mapping ID.
func (h *TelemetryHub) ActiveMappingIntervals() map[uuid.UUID]time.Duration {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[uuid.UUID]time.Duration, len(h.mappingSubs))
	for id, m := range h.mappingSubs {
		if len(m) == 0 {
			continue
		}
		var bestMs int
		for _, c := range m {
			ms := c.pollIntervalMs
			if ms < 1000 {
				ms = 1000
			} else if ms > 60000 {
				ms = 60000
			}
			if bestMs == 0 || ms < bestMs {
				bestMs = ms
			}
		}
		out[id] = time.Duration(bestMs) * time.Millisecond
	}
	return out
}

// LatestSample returns the most recently published sample for mappingID on siteID, if cached in memory.
func (h *TelemetryHub) LatestSample(siteID, mappingID uuid.UUID) (ValueSample, bool) {
	h.mu.RLock()
	s, ok := h.latest[mappingID]
	h.mu.RUnlock()
	if !ok || s.SiteID != siteID {
		return ValueSample{}, false
	}
	return s, true
}

// Publish stores the latest sample and fans it out to subscribed WebSocket clients.
func (h *TelemetryHub) Publish(samples []ValueSample) {
	if len(samples) == 0 {
		return
	}

	// Group samples per client so each WS frame batches updates cleanly
	perClient := make(map[*wsClient][]ValueSample)

	h.mu.Lock()
	for _, s := range samples {
		h.latest[s.MappingID] = s
		for _, c := range h.mappingSubs[s.MappingID] {
			if c.siteID != s.SiteID {
				continue
			}
			perClient[c] = append(perClient[c], s)
		}
	}
	h.mu.Unlock()

	// Mirror latest readings to Valkey asynchronously (non-blocking) for warm snapshots across restarts.
	if h.vk != nil {
		bySite := make(map[uuid.UUID]map[string]any)
		for _, s := range samples {
			if bySite[s.SiteID] == nil {
				bySite[s.SiteID] = make(map[string]any)
			}
			bySite[s.SiteID][s.MappingID.String()] = s
		}
		go func(siteBatches map[uuid.UUID]map[string]any) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			for sid, fields := range siteBatches {
				_ = h.vk.HSetManyJSON(ctx, valkey.KeyWebviewLatest(sid), fields, valkey.TTLWebviewLatest)
			}
		}(bySite)
	}

	for c, batch := range perClient {
		outBatch := sanitizeSamplesForClient(c.portalID, batch)
		raw, err := json.Marshal(wsServerMsg{Type: "value_update", Samples: outBatch})
		if err != nil {
			continue
		}
		c.send(raw)
	}
}

// MarkSiteStale marks all cached samples for a site as STALE and notifies live subscribers.
func (h *TelemetryHub) MarkSiteStale(siteID uuid.UUID, reason string) {
	now := time.Now().UTC()
	var updates []ValueSample

	h.mu.RLock()
	for _, s := range h.latest {
		if s.SiteID == siteID && s.Quality != QualityStale {
			cp := s
			cp.Quality = QualityStale
			cp.Error = reason
			cp.Timestamp = now
			updates = append(updates, cp)
		}
	}
	h.mu.RUnlock()

	if len(updates) > 0 {
		h.Publish(updates)
	}
}

const portalAlarmQueueSize = 256

type portalAlarmJob struct {
	siteID  uuid.UUID
	payload any
	clients []*wsClient
}

// PublishAlarmEvent fans out a live alarm state change to WebSocket clients connected to siteID.
// Physical-site clients are sent inline; portal clients are queued for projection (filtering ungranted alarms
// and operator PII), which needs DB lookups and must not block the caller.
func (h *TelemetryHub) PublishAlarmEvent(siteID uuid.UUID, alarmPayload any) {
	rawSite, err := json.Marshal(wsServerMsg{Type: "alarm_event", Alarm: alarmPayload})
	if err != nil {
		return
	}
	h.mu.RLock()
	var portalClients []*wsClient
	for _, c := range h.clients {
		if c.siteID != siteID {
			continue
		}
		if c.portalID != nil {
			portalClients = append(portalClients, c)
			continue
		}
		c.send(rawSite)
	}
	h.mu.RUnlock()

	if len(portalClients) == 0 || h.projectPortalAlarm == nil {
		return
	}
	select {
	case h.portalAlarmQ <- portalAlarmJob{siteID: siteID, payload: alarmPayload, clients: portalClients}:
	default:
		slog.Warn("portal_alarm_fanout_queue_full_dropped", "site_id", siteID, "clients", len(portalClients))
	}
}

func (h *TelemetryHub) runPortalAlarmFanout() {
	for job := range h.portalAlarmQ {
		h.fanoutPortalAlarm(job)
	}
}

// fanoutPortalAlarm projects the event once per distinct portal scope (not once per open tab) and sends it.
func (h *TelemetryHub) fanoutPortalAlarm(job portalAlarmJob) {
	type scopeKey struct {
		portalID  uuid.UUID
		endpoints string
		name      string
		hideOp    bool
	}
	frames := make(map[scopeKey][]byte) // nil frame: event not visible to that scope
	for _, c := range job.clients {
		h.mu.RLock()
		eps := append([]string(nil), c.allowedEndpoints...)
		k := scopeKey{portalID: *c.portalID, endpoints: strings.Join(eps, ","), name: c.displayName, hideOp: c.hideOperatorIdentity}
		h.mu.RUnlock()

		raw, done := frames[k]
		if !done {
			pctx, pcancel := context.WithTimeout(context.Background(), 2*time.Second)
			projected, ok := h.projectPortalAlarm(pctx, job.siteID, k.portalID, eps, k.name, k.hideOp, job.payload)
			pcancel()
			if ok {
				raw, _ = json.Marshal(wsServerMsg{Type: "alarm_event", Alarm: projected})
			}
			frames[k] = raw
		}
		if raw == nil {
			continue
		}
		c.send(raw)
	}
}

// DisconnectPortal drops all active WebSocket clients bound to portalID.
func (h *TelemetryHub) DisconnectPortal(portalID uuid.UUID) {
	h.mu.RLock()
	var targets []*wsClient
	for _, c := range h.clients {
		if c.portalID != nil && *c.portalID == portalID {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()

	for _, c := range targets {
		if c.revoke != nil {
			c.revoke("sub-site access updated")
		} else {
			c.cancel()
		}
	}
}

// send queues raw for c without blocking the caller. A client whose buffer is full is too far behind to catch up:
// it is closed with 1013, so the browser reconnects and gets a fresh snapshot instead of silently missing frames
// (alarm frames included).
func (c *wsClient) send(raw []byte) {
	select {
	case c.sendCh <- raw:
	default:
		if c.slow != nil {
			c.slow()
		}
	}
}

// DisconnectSite drops all active WebSocket clients bound to siteID and forgets its cached latest samples.
func (h *TelemetryHub) DisconnectSite(siteID uuid.UUID) {
	h.mu.Lock()
	var targets []*wsClient
	for _, c := range h.clients {
		if c.siteID == siteID {
			targets = append(targets, c)
		}
	}
	for id, s := range h.latest {
		if s.SiteID == siteID {
			delete(h.latest, id)
		}
	}
	h.mu.Unlock()

	for _, c := range targets {
		c.cancel()
	}
}

// DisconnectUserSite drops active WebSocket clients for a specific user on siteID or portalID with Policy Violation (1008).
func (h *TelemetryHub) DisconnectUserSite(siteOrPortalID, userID uuid.UUID) {
	h.mu.RLock()
	var targets []*wsClient
	for _, c := range h.clients {
		if (c.siteID == siteOrPortalID || c.scopeID == siteOrPortalID) && c.userID == userID {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()

	for _, c := range targets {
		if c.revoke != nil {
			c.revoke("membership revoked")
		} else {
			c.cancel()
		}
	}
}

// DisconnectUser drops all active WebSocket clients for userID across all sites with Policy Violation (1008).
func (h *TelemetryHub) DisconnectUser(userID uuid.UUID) {
	h.mu.RLock()
	var targets []*wsClient
	for _, c := range h.clients {
		if c.userID == userID {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()

	for _, c := range targets {
		if c.revoke != nil {
			c.revoke("user access revoked")
		} else {
			c.cancel()
		}
	}
}

// ServeConn runs the read/write pumps for an authenticated WebSocket client until close.
func (h *TelemetryHub) ServeConn(ctx context.Context, conn *websocket.Conn, ticket WSTicket) {
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()

	closeStatus := websocket.StatusNormalClosure
	closeReason := "closed"
	var closeMu sync.Mutex
	setCloseStatus := func(code websocket.StatusCode, reason string) {
		closeMu.Lock()
		closeStatus = code
		closeReason = reason
		closeMu.Unlock()
	}

	scopeID := ticket.ScopeID
	if scopeID == uuid.Nil {
		scopeID = ticket.SiteID
	}
	client := &wsClient{
		id:                   uuid.New(),
		userID:               ticket.UserID,
		siteID:               ticket.SiteID,
		scopeID:              scopeID,
		portalID:             ticket.PortalID,
		allowedEndpoints:     ticket.AllowedEndpoints,
		displayName:          ticket.DisplayName,
		hideOperatorIdentity: ticket.HideOperatorIdentity,
		connectedAt:          time.Now().UTC(),
		conn:                 conn,
		sendCh:               make(chan []byte, 64),
		cancel:               cancel,
		revoke: func(reason string) {
			setCloseStatus(websocket.StatusPolicyViolation, reason)
			cancel()
		},
		slow: func() {
			setCloseStatus(websocket.StatusTryAgainLater, "client too slow")
			cancel()
		},
		subs: make(map[uuid.UUID]struct{}),
	}

	h.mu.Lock()
	h.clients[client.id] = client
	h.mu.Unlock()

	defer func() {
		h.removeClient(client)
		closeMu.Lock()
		st, rs := closeStatus, closeReason
		closeMu.Unlock()
		_ = conn.Close(st, rs)
	}()

	// Writer goroutine + periodic 45s authz re-check (no max lifetime so authorized wallboards stay connected)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-cctx.Done():
				return
			case msg := <-client.sendCh:
				wctx, wcancel := context.WithTimeout(cctx, 5*time.Second)
				err := conn.Write(wctx, websocket.MessageText, msg)
				wcancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

	if h.recheckAuthz != nil {
		interval := h.recheckInterval
		if interval <= 0 {
			interval = 45 * time.Second
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-cctx.Done():
					return
				case <-ticker.C:
					rctx, rcancel := context.WithTimeout(cctx, 5*time.Second)
					res, err := h.recheckAuthz(rctx, scopeID, ticket.UserID)
					rcancel()
					if err != nil {
						if internalclient.IsStatus(err, http.StatusNotFound) {
							slog.Info("webview_ws_authz_revoked", "site_id", ticket.SiteID, "user_id", ticket.UserID, "reason", "scope_not_found")
							setCloseStatus(websocket.StatusPolicyViolation, "authorization revoked")
							cancel()
							return
						}
						// Ignore transient control-plane blips so healthy wallboards are not dropped
						continue
					}
					if !res.Allowed {
						slog.Info("webview_ws_authz_revoked", "site_id", ticket.SiteID, "user_id", ticket.UserID)
						setCloseStatus(websocket.StatusPolicyViolation, "authorization revoked")
						cancel()
						return
					}
					if client.portalID != nil {
						h.refreshPortalClientScope(client, res)
					}
				}
			}
		}()
	}

	// Reader loop (handles subscribe, unsubscribe, ping)
	for {
		_, data, err := conn.Read(cctx)
		if err != nil {
			break
		}
		var msg wsClientMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "ping":
			if raw, err := json.Marshal(wsServerMsg{Type: "pong"}); err == nil {
				client.send(raw)
			}
		case "subscribe":
			h.subscribeClient(client, msg.MappingIDs, msg.PollIntervalMs)
		case "unsubscribe":
			h.unsubscribeClient(client, msg.MappingIDs)
		}
	}

	cancel()
	wg.Wait()
	slog.Debug("webview_ws_disconnected", "site_id", ticket.SiteID, "user_id", ticket.UserID)
}

func (h *TelemetryHub) refreshPortalClientScope(c *wsClient, res AuthzRecheckResult) {
	if c.portalID == nil {
		return
	}
	h.mu.Lock()
	c.allowedEndpoints = append([]string(nil), res.AllowedEndpoints...)
	if res.DisplayName != "" {
		c.displayName = res.DisplayName
	}
	c.hideOperatorIdentity = res.HideOperatorIdentity
	curSubs := make([]uuid.UUID, 0, len(c.subs))
	for id := range c.subs {
		curSubs = append(curSubs, id)
	}
	h.mu.Unlock()

	if len(curSubs) == 0 || h.filterPortalMappings == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	stillAllowed, err := h.filterPortalMappings(ctx, c.siteID, *c.portalID, res.AllowedEndpoints, curSubs)
	cancel()
	if err != nil {
		return
	}
	allowedSet := make(map[uuid.UUID]struct{}, len(stillAllowed))
	for _, id := range stillAllowed {
		allowedSet[id] = struct{}{}
	}
	var toDrop []uuid.UUID
	for _, id := range curSubs {
		if _, ok := allowedSet[id]; !ok {
			toDrop = append(toDrop, id)
		}
	}
	if len(toDrop) > 0 {
		h.unsubscribeClient(c, toDrop)
	}
}

func (h *TelemetryHub) subscribeClient(c *wsClient, ids []uuid.UUID, pollIntervalMs int) {
	if len(ids) == 0 {
		return
	}
	if c.portalID != nil {
		if h.filterPortalMappings == nil {
			return
		}
		h.mu.RLock()
		eps := append([]string(nil), c.allowedEndpoints...)
		h.mu.RUnlock()

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		allowed, err := h.filterPortalMappings(ctx, c.siteID, *c.portalID, eps, ids)
		cancel()
		if err != nil {
			slog.Warn("webview_ws_portal_subscribe_filter_failed", "site_id", c.siteID, "portal_id", *c.portalID, "error", err)
			return
		}
		ids = allowed
		if len(ids) == 0 {
			return
		}
	} else if h.filterSiteMappings != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		allowed, err := h.filterSiteMappings(ctx, c.siteID, ids)
		cancel()
		if err != nil {
			slog.Warn("webview_ws_subscribe_filter_failed", "site_id", c.siteID, "error", err)
			return
		}
		ids = allowed
		if len(ids) == 0 {
			return
		}
	}
	if pollIntervalMs < 1000 {
		pollIntervalMs = 1000
	} else if pollIntervalMs > 60000 {
		pollIntervalMs = 60000
	}

	var snapshot []ValueSample
	var newlyActive []uuid.UUID
	var missingFromLocal bool
	var capped bool
	accepted := make([]uuid.UUID, 0, len(ids))

	h.mu.Lock()
	c.pollIntervalMs = pollIntervalMs
	for _, id := range ids {
		if _, already := c.subs[id]; !already {
			if len(c.subs) >= maxSubscriptionsPerClient {
				capped = true
				continue
			}
			c.subs[id] = struct{}{}
		}
		accepted = append(accepted, id)
		m := h.mappingSubs[id]
		if m == nil {
			m = make(map[uuid.UUID]*wsClient)
			h.mappingSubs[id] = m
		}
		if len(m) == 0 {
			newlyActive = append(newlyActive, id)
		}
		m[c.id] = c
		if s, ok := h.latest[id]; ok {
			if s.SiteID == c.siteID {
				snapshot = append(snapshot, s)
			}
		} else {
			missingFromLocal = true
		}
	}
	h.mu.Unlock()

	if capped {
		if raw, err := json.Marshal(wsServerMsg{Type: "error", Message: "subscription limit reached"}); err == nil {
			c.send(raw)
		}
	}

	// Warm-hydrate any missing latest samples from Valkey (e.g. immediately after service restart).
	if missingFromLocal && h.vk != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		vkLatest, err := valkey.HGetAllJSON[ValueSample](ctx, h.vk, valkey.KeyWebviewLatest(c.siteID))
		cancel()
		if err == nil && len(vkLatest) > 0 {
			h.mu.Lock()
			for _, id := range accepted {
				if _, ok := h.latest[id]; ok {
					continue
				}
				if s, ok := vkLatest[id.String()]; ok && s.SiteID == c.siteID {
					h.latest[id] = s
					snapshot = append(snapshot, s)
				}
			}
			h.mu.Unlock()
		}
	}

	if len(snapshot) > 0 {
		outSnap := sanitizeSamplesForClient(c.portalID, snapshot)
		if raw, err := json.Marshal(wsServerMsg{Type: "snapshot", Samples: outSnap}); err == nil {
			c.send(raw)
		}
	}

	if len(newlyActive) > 0 && h.onSubChange != nil {
		h.onSubChange(c.siteID, newlyActive)
	}
}

func (h *TelemetryHub) unsubscribeClient(c *wsClient, ids []uuid.UUID) {
	h.mu.Lock()
	if len(ids) == 0 {
		for id := range c.subs {
			if m := h.mappingSubs[id]; m != nil {
				delete(m, c.id)
				if len(m) == 0 {
					delete(h.mappingSubs, id)
				}
			}
		}
		clear(c.subs)
	} else {
		for _, id := range ids {
			delete(c.subs, id)
			if m := h.mappingSubs[id]; m != nil {
				delete(m, c.id)
				if len(m) == 0 {
					delete(h.mappingSubs, id)
				}
			}
		}
	}
	h.mu.Unlock()
}

func (h *TelemetryHub) removeClient(c *wsClient) {
	h.unsubscribeClient(c, nil)
	h.mu.Lock()
	delete(h.clients, c.id)
	h.mu.Unlock()
}
