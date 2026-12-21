package alarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/mailgopher"
	"wiredeck/pkg/valkey"
	"wiredeck/services/webview-engine/internal/models"
)

// Mailer is satisfied by *mailgopher.Client.
type Mailer interface {
	Send(ctx context.Context, recipients []string, e mailgopher.Email) error
}

// severityColors accents alarm emails; INFO keeps the default brand colour.
var severityColors = map[string]string{
	models.AlarmSeverityCritical: "#e11d48",
	models.AlarmSeverityWarning:  "#d97706",
}

// Repository abstracts OLTP persistence for the Alarm Engine (enabling pure unit tests).
type Repository interface {
	LoadActiveRules(ctx context.Context) ([]models.AlarmRule, error)
	LoadActiveEvents(ctx context.Context) ([]models.AlarmEvent, error)
	LoadPendingStates(ctx context.Context) ([]models.AlarmPendingState, error)
	UpsertPendingState(ctx context.Context, ps models.AlarmPendingState) error
	DeletePendingState(ctx context.Context, ruleID uuid.UUID) error
	DeleteSitePendingStates(ctx context.Context, siteID uuid.UUID) error
	InsertEvent(ctx context.Context, evt *models.AlarmEvent) error
	UpdateEventMetrics(ctx context.Context, eventID uuid.UUID, lastVal float64, peakDelta float64, stale bool) error
	ClearEvent(ctx context.Context, eventID uuid.UUID, clearedAt time.Time, clearedVal *float64) error
	ClearOrphanedActiveEvents(ctx context.Context, clearedAt time.Time) (int64, error)
	DeleteSiteActiveEvents(ctx context.Context, siteID uuid.UUID) (int64, error)
	MarkEventStale(ctx context.Context, eventID uuid.UUID, stale bool) error
	MarkSiteEventsStale(ctx context.Context, siteID uuid.UUID) ([]models.AlarmEvent, error)
	UpdateEventNotification(ctx context.Context, eventID uuid.UUID, notifiedAt *time.Time, failed bool, errMsg string) error
}

// BunRepository implements Repository on *bun.DB (durable rules & events) and *valkey.Client (transient pending hold timers).
type BunRepository struct {
	db *bun.DB
	vk *valkey.Client
}

func NewBunRepository(db *bun.DB, vk *valkey.Client) *BunRepository {
	return &BunRepository{db: db, vk: vk}
}

func (r *BunRepository) LoadActiveRules(ctx context.Context) ([]models.AlarmRule, error) {
	var rules []models.AlarmRule
	err := r.db.NewSelect().Model(&rules).Where("is_active = TRUE").Scan(ctx)
	return rules, err
}

func (r *BunRepository) LoadActiveEvents(ctx context.Context) ([]models.AlarmEvent, error) {
	var events []models.AlarmEvent
	err := r.db.NewSelect().Model(&events).Where("state = ?", models.AlarmStateActive).Scan(ctx)
	return events, err
}

func (r *BunRepository) LoadPendingStates(ctx context.Context) ([]models.AlarmPendingState, error) {
	if r.vk == nil {
		return nil, nil
	}
	records, err := valkey.HGetAllJSON[valkey.AlarmPendingRecord](ctx, r.vk, valkey.KeyAlarmPending())
	if err != nil {
		return nil, err
	}
	out := make([]models.AlarmPendingState, 0, len(records))
	for _, rec := range records {
		out = append(out, models.AlarmPendingState{
			RuleID:    rec.RuleID,
			SiteID:    rec.SiteID,
			SinceAt:   rec.SinceAt,
			LastValue: rec.LastValue,
		})
	}
	return out, nil
}

func (r *BunRepository) UpsertPendingState(ctx context.Context, ps models.AlarmPendingState) error {
	if r.vk == nil {
		return nil
	}
	return r.vk.HSetJSON(ctx, valkey.KeyAlarmPending(), ps.RuleID.String(), valkey.AlarmPendingRecord{
		RuleID:    ps.RuleID,
		SiteID:    ps.SiteID,
		SinceAt:   ps.SinceAt,
		LastValue: ps.LastValue,
	}, valkey.TTLAlarmPending)
}

func (r *BunRepository) DeletePendingState(ctx context.Context, ruleID uuid.UUID) error {
	if r.vk == nil {
		return nil
	}
	return r.vk.HDel(ctx, valkey.KeyAlarmPending(), ruleID.String())
}

func (r *BunRepository) DeleteSitePendingStates(ctx context.Context, siteID uuid.UUID) error {
	if r.vk == nil {
		return nil
	}
	records, err := valkey.HGetAllJSON[valkey.AlarmPendingRecord](ctx, r.vk, valkey.KeyAlarmPending())
	if err != nil {
		return err
	}
	var fields []string
	for field, rec := range records {
		if rec.SiteID == siteID {
			fields = append(fields, field)
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return r.vk.HDel(ctx, valkey.KeyAlarmPending(), fields...)
}

func (r *BunRepository) InsertEvent(ctx context.Context, evt *models.AlarmEvent) error {
	_, err := r.db.NewInsert().Model(evt).Exec(ctx)
	return err
}

func (r *BunRepository) UpdateEventMetrics(ctx context.Context, eventID uuid.UUID, lastVal float64, peakDelta float64, stale bool) error {
	_, err := r.db.NewUpdate().Model((*models.AlarmEvent)(nil)).
		Set("last_value = ?", lastVal).
		Set("peak_delta = ?", peakDelta).
		Set("is_stale = ?", stale).
		Where("id = ?", eventID).
		Exec(ctx)
	return err
}

func (r *BunRepository) ClearEvent(ctx context.Context, eventID uuid.UUID, clearedAt time.Time, clearedVal *float64) error {
	q := r.db.NewUpdate().Model((*models.AlarmEvent)(nil)).
		Set("state = ?", models.AlarmStateCleared).
		Set("cleared_at = ?", clearedAt).
		Set("cleared_value = ?", clearedVal).
		Set("is_stale = FALSE")
	if clearedVal != nil {
		q = q.Set("last_value = ?", *clearedVal)
	}
	_, err := q.Where("id = ?", eventID).Exec(ctx)
	return err
}

func (r *BunRepository) ClearOrphanedActiveEvents(ctx context.Context, clearedAt time.Time) (int64, error) {
	res, err := r.db.NewUpdate().Model((*models.AlarmEvent)(nil)).
		Set("state = ?", models.AlarmStateCleared).
		Set("cleared_at = ?", clearedAt).
		Set("is_stale = FALSE").
		Where("state = ?", models.AlarmStateActive).
		Where("(rule_id IS NULL OR rule_id NOT IN (SELECT id FROM alarm_rules WHERE is_active = TRUE))").
		Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (r *BunRepository) DeleteSiteActiveEvents(ctx context.Context, siteID uuid.UUID) (int64, error) {
	res, err := r.db.NewDelete().Model((*models.AlarmEvent)(nil)).
		Where("site_id = ? AND state = ?", siteID, models.AlarmStateActive).
		Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (r *BunRepository) MarkEventStale(ctx context.Context, eventID uuid.UUID, stale bool) error {
	_, err := r.db.NewUpdate().Model((*models.AlarmEvent)(nil)).
		Set("is_stale = ?", stale).
		Where("id = ?", eventID).
		Exec(ctx)
	return err
}

func (r *BunRepository) MarkSiteEventsStale(ctx context.Context, siteID uuid.UUID) ([]models.AlarmEvent, error) {
	var updated []models.AlarmEvent
	_, err := r.db.NewUpdate().Model((*models.AlarmEvent)(nil)).
		Set("is_stale = TRUE").
		Where("site_id = ? AND state = ? AND is_stale = FALSE", siteID, models.AlarmStateActive).
		Returning("*").
		Exec(ctx, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return updated, err
}

func (r *BunRepository) UpdateEventNotification(ctx context.Context, eventID uuid.UUID, notifiedAt *time.Time, failed bool, errMsg string) error {
	_, err := r.db.NewUpdate().Model((*models.AlarmEvent)(nil)).
		Set("notified_at = ?", notifiedAt).
		Set("notify_failed = ?", failed).
		Set("notify_error = ?", errMsg).
		Where("id = ?", eventID).
		Exec(ctx)
	return err
}

// Scaling and evaluation helpers

// ExtractUnitAndPrecision extracts optional unit and precision (-5..5) from protocolAttributes.
func ExtractUnitAndPrecision(attrs map[string]any) (string, int) {
	if attrs == nil {
		return "", 0
	}
	unit := ""
	if u, ok := attrs["unit"].(string); ok {
		unit = strings.TrimSpace(u)
	}
	prec := 0
	switch p := attrs["precision"].(type) {
	case float64:
		prec = int(p)
	case int:
		prec = p
	case int64:
		prec = int(p)
	}
	if prec < -5 {
		prec = -5
	} else if prec > 5 {
		prec = 5
	}
	return unit, prec
}

// ScaleValue converts a raw register reading into scaled engineering units using 10^(-precision).
func ScaleValue(raw float64, precision int) float64 {
	if precision < -5 {
		precision = -5
	} else if precision > 5 {
		precision = 5
	}
	if precision == 0 {
		return raw
	}
	return raw * math.Pow10(-precision)
}

const floatEps = 1e-9

// IsViolated reports whether scaled value v violates the rule condition against threshold.
func IsViolated(cond string, v, threshold float64) bool {
	switch cond {
	case models.AlarmCondGT:
		return v > threshold
	case models.AlarmCondGTE:
		return v >= threshold
	case models.AlarmCondLT:
		return v < threshold
	case models.AlarmCondLTE:
		return v <= threshold
	case models.AlarmCondEQ:
		return math.Abs(v-threshold) <= floatEps
	case models.AlarmCondNEQ:
		return math.Abs(v-threshold) > floatEps
	default:
		return false
	}
}

// IsCleared reports whether scaled value v has returned past the clear deadband to re-arm the latch.
func IsCleared(cond string, v, threshold, deadband float64) bool {
	if deadband < 0 {
		deadband = 0
	}
	switch cond {
	case models.AlarmCondGT:
		return v <= threshold-deadband
	case models.AlarmCondGTE:
		if deadband > 0 {
			return v <= threshold-deadband
		}
		return v < threshold
	case models.AlarmCondLT:
		return v >= threshold+deadband
	case models.AlarmCondLTE:
		if deadband > 0 {
			return v >= threshold+deadband
		}
		return v > threshold
	case models.AlarmCondEQ:
		return math.Abs(v-threshold) > floatEps
	case models.AlarmCondNEQ:
		return math.Abs(v-threshold) <= floatEps
	default:
		return true
	}
}

// ViolationDelta computes the signed delta from threshold when v is on the violating side of the condition.
func ViolationDelta(cond string, v, threshold float64) (float64, bool) {
	switch cond {
	case models.AlarmCondGT, models.AlarmCondGTE:
		if v >= threshold {
			return v - threshold, true
		}
		return 0, false
	case models.AlarmCondLT, models.AlarmCondLTE:
		if v <= threshold {
			return v - threshold, true
		}
		return 0, false
	case models.AlarmCondEQ:
		return 0, true
	case models.AlarmCondNEQ:
		return v - threshold, true
	default:
		return v - threshold, true
	}
}

func ConditionSymbol(cond string) string {
	switch cond {
	case models.AlarmCondGT:
		return ">"
	case models.AlarmCondGTE:
		return ">="
	case models.AlarmCondLT:
		return "<"
	case models.AlarmCondLTE:
		return "<="
	case models.AlarmCondEQ:
		return "=="
	case models.AlarmCondNEQ:
		return "!="
	default:
		return cond
	}
}

func formatVal(v float64, unit string) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if unit != "" {
		return s + " " + unit
	}
	return s
}

const (
	defaultRuleEmailCooldown   = 60 * time.Second
	defaultRuleEmailHourlyCap  = 12
	defaultSiteEmailHourlyCap  = 60
	defaultSiteCriticalReserve = 20
)

type deferredEmail struct {
	job     emailJob
	readyAt time.Time
}

type emailJob struct {
	eventID      uuid.UUID
	ruleID       uuid.UUID
	siteID       uuid.UUID
	deviceID     uuid.UUID
	recipients   []string
	isClear      bool
	severity     string
	ruleName     string
	registerName string
	condition    string
	threshold    float64
	value        float64
	unit         string
	holdSeconds  int
	occurredAt   time.Time
	triggeredAt  time.Time
	clearedAt    *time.Time
	template     EmailTemplateConfig
	enqueuedAt   time.Time
}

// Engine evaluates incoming telemetry samples against active alarm rules using a
// persistent latch/re-arm state machine with site-offline freeze semantics.
type Engine struct {
	repo         Repository
	mailer       Mailer
	siteNameFn   func(siteID uuid.UUID) string
	deviceNameFn func(deviceID uuid.UUID) string
	publishFn    func(siteID uuid.UUID, evt models.AlarmEvent)

	mu             sync.RWMutex
	rulesByID      map[uuid.UUID]models.AlarmRule
	rulesByMapping map[uuid.UUID][]models.AlarmRule
	activeByRule   map[uuid.UUID]models.AlarmEvent
	pendingByRule  map[uuid.UUID]models.AlarmPendingState
	// siteGen is bumped (under mu) whenever a site's alarm state is dropped or purged. evaluateRuleSample does its
	// DB I/O outside mu and re-checks the rule and site generation before writing back, so a concurrent
	// deactivate/drop/purge is never undone by a stale write-back.
	siteGen map[uuid.UUID]uint64

	reloadMu sync.Mutex // serializes ReloadRules so an older snapshot can never be applied last

	rateMu               sync.Mutex
	ruleEmailCooldown    time.Duration
	ruleEmailHourlyCap   int
	siteEmailHourlyCap   int
	siteCriticalReserve  int
	lastTriggerByRule    map[uuid.UUID]time.Time
	lastClearByRule      map[uuid.UUID]time.Time
	ruleEmailTimes       map[uuid.UUID][]time.Time
	siteEmailTimes       map[uuid.UUID][]time.Time
	deferredEmails       map[uuid.UUID]deferredEmail
	deferredWakeCh       chan struct{}
	scrubbedAt           map[string]time.Time

	emailCh chan emailJob
	stopCh  chan struct{}
	wg      sync.WaitGroup
	started bool
}

func NewEngine(
	repo Repository,
	mailer Mailer,
	siteNameFn func(siteID uuid.UUID) string,
	publishFn func(siteID uuid.UUID, evt models.AlarmEvent),
) *Engine {
	return &Engine{
		repo:                repo,
		mailer:              mailer,
		siteNameFn:          siteNameFn,
		publishFn:           publishFn,
		rulesByID:           make(map[uuid.UUID]models.AlarmRule),
		rulesByMapping:      make(map[uuid.UUID][]models.AlarmRule),
		activeByRule:        make(map[uuid.UUID]models.AlarmEvent),
		pendingByRule:       make(map[uuid.UUID]models.AlarmPendingState),
		siteGen:             make(map[uuid.UUID]uint64),
		ruleEmailCooldown:   defaultRuleEmailCooldown,
		ruleEmailHourlyCap:  defaultRuleEmailHourlyCap,
		siteEmailHourlyCap:  defaultSiteEmailHourlyCap,
		siteCriticalReserve: defaultSiteCriticalReserve,
		lastTriggerByRule:   make(map[uuid.UUID]time.Time),
		lastClearByRule:     make(map[uuid.UUID]time.Time),
		ruleEmailTimes:      make(map[uuid.UUID][]time.Time),
		siteEmailTimes:      make(map[uuid.UUID][]time.Time),
		deferredEmails:      make(map[uuid.UUID]deferredEmail),
		deferredWakeCh:      make(chan struct{}, 1),
		scrubbedAt:          make(map[string]time.Time),
		emailCh:             make(chan emailJob, 128),
		stopCh:              make(chan struct{}),
	}
}

// SetEmailRateLimits overrides per-rule re-notification cooldown and per-site hourly email cap (0 disables).
// Per-rule hourly cap and CRITICAL reserve scale automatically with siteHourlyCap.
func (e *Engine) SetEmailRateLimits(ruleCooldown time.Duration, siteHourlyCap int) {
	ruleCap := 0
	reserve := 0
	if siteHourlyCap > 0 {
		ruleCap = defaultRuleEmailHourlyCap
		if half := max(2, siteHourlyCap/2); half < ruleCap {
			ruleCap = half
		}
		if siteHourlyCap < ruleCap {
			ruleCap = siteHourlyCap
		}
		if siteHourlyCap >= 2 {
			reserve = min(defaultSiteCriticalReserve, max(1, siteHourlyCap/3))
		}
	}
	e.SetEmailRateLimitsDetailed(ruleCooldown, ruleCap, siteHourlyCap, reserve)
}

// SetEmailRateLimitsDetailed configures cooldown, per-rule hourly cap, per-site hourly cap, and
// the portion of the site hourly cap reserved exclusively for CRITICAL alarms (0 disables a limit).
func (e *Engine) SetEmailRateLimitsDetailed(ruleCooldown time.Duration, ruleHourlyCap, siteHourlyCap, criticalReserve int) {
	if criticalReserve < 0 {
		criticalReserve = 0
	}
	if siteHourlyCap > 0 && criticalReserve >= siteHourlyCap {
		criticalReserve = siteHourlyCap - 1
	}
	e.rateMu.Lock()
	e.ruleEmailCooldown = ruleCooldown
	e.ruleEmailHourlyCap = ruleHourlyCap
	e.siteEmailHourlyCap = siteHourlyCap
	e.siteCriticalReserve = criticalReserve
	e.rateMu.Unlock()
}

// SetDeviceNameResolver registers an optional lookup for device names used in alarm email templates.
func (e *Engine) SetDeviceNameResolver(fn func(deviceID uuid.UUID) string) {
	e.mu.Lock()
	e.deviceNameFn = fn
	e.mu.Unlock()
}

// Start rehydrates active rules, active latched events, and pending hold timers from OLTP/Valkey,
// and starts the async MailGopher notification worker.
func (e *Engine) Start(ctx context.Context) error {
	rules, err := e.repo.LoadActiveRules(ctx)
	if err != nil {
		return fmt.Errorf("load active alarm rules: %w", err)
	}
	events, err := e.repo.LoadActiveEvents(ctx)
	if err != nil {
		return fmt.Errorf("load active alarm events: %w", err)
	}
	pending, err := e.repo.LoadPendingStates(ctx)
	if err != nil {
		// Valkey may be temporarily unreachable at boot; proceed with empty pending map rather than failing startup.
		slog.Warn("alarm_load_pending_failed_continuing_degraded", "error", err)
		pending = nil
	}

	e.mu.Lock()
	e.setRulesLocked(rules)
	e.activeByRule = make(map[uuid.UUID]models.AlarmEvent, len(events))
	for _, ev := range events {
		if ev.RuleID != nil {
			e.activeByRule[*ev.RuleID] = ev
		}
	}
	e.pendingByRule = make(map[uuid.UUID]models.AlarmPendingState, len(pending))
	for _, ps := range pending {
		if _, ok := e.rulesByID[ps.RuleID]; ok {
			e.pendingByRule[ps.RuleID] = ps
		}
	}
	if !e.started {
		e.started = true
		e.wg.Add(3)
		go e.emailWorker()
		go e.deferredEmailLoop()
		go e.reloadLoop()
	}
	e.mu.Unlock()

	e.reconcileOrphanedActiveEvents(ctx)

	slog.Info("alarm_engine_started", "rules", len(rules), "active_events", len(events), "pending_holds", len(pending))
	return nil
}

// Shutdown drains pending notification emails gracefully.
func (e *Engine) Shutdown(ctx context.Context) {
	e.mu.Lock()
	if !e.started {
		e.mu.Unlock()
		return
	}
	e.started = false
	close(e.stopCh)
	close(e.emailCh)
	e.mu.Unlock()

	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (e *Engine) ReloadRules(ctx context.Context) error {
	e.reloadMu.Lock()
	defer e.reloadMu.Unlock()
	rules, err := e.repo.LoadActiveRules(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.setRulesLocked(rules)
	e.mu.Unlock()

	e.reconcileOrphanedActiveEvents(ctx)
	return nil
}

// alarmRuleReloadInterval is the retry/convergence period for rule changes whose on-mutation reload failed,
// and for clearing ACTIVE events orphaned by deleted rules or mappings.
const alarmRuleReloadInterval = 60 * time.Second

func (e *Engine) reloadLoop() {
	defer e.wg.Done()
	t := time.NewTicker(alarmRuleReloadInterval)
	defer t.Stop()
	for {
		select {
		case <-e.stopCh:
			return
		case <-t.C:
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := e.ReloadRules(ctx); err != nil {
				slog.Warn("alarm_periodic_reload_failed", "error", err)
			}
			cancel()
		}
	}
}

// liveLocked reports whether rule is still loaded and its site was not dropped/purged since gen was read.
// Caller holds e.mu.
func (e *Engine) liveLocked(rule models.AlarmRule, gen uint64) bool {
	_, ok := e.rulesByID[rule.ID]
	return ok && e.siteGen[rule.SiteID] == gen
}

// reconcileOrphanedActiveEvents clears any ACTIVE alarm events whose rule was deleted or disabled
// (including cascading deletes of devices/mappings that set alarm_events.rule_id = NULL).
func (e *Engine) reconcileOrphanedActiveEvents(ctx context.Context) {
	now := time.Now().UTC()

	var orphanedActive []models.AlarmEvent
	var orphanedPending []uuid.UUID
	e.mu.Lock()
	for ruleID, ev := range e.activeByRule {
		if _, ok := e.rulesByID[ruleID]; !ok {
			orphanedActive = append(orphanedActive, ev)
			delete(e.activeByRule, ruleID)
		}
	}
	for ruleID := range e.pendingByRule {
		if _, ok := e.rulesByID[ruleID]; !ok {
			orphanedPending = append(orphanedPending, ruleID)
			delete(e.pendingByRule, ruleID)
		}
	}
	e.mu.Unlock()

	for _, ruleID := range orphanedPending {
		_ = e.repo.DeletePendingState(ctx, ruleID)
	}
	for _, ev := range orphanedActive {
		if err := e.repo.ClearEvent(ctx, ev.ID, now, nil); err != nil {
			slog.Warn("alarm_clear_orphaned_event_failed", "event_id", ev.ID, "error", err)
			continue
		}
		ev.State = models.AlarmStateCleared
		ev.ClearedAt = &now
		ev.IsStale = false
		e.emit(ev.SiteID, ev)
	}
	if n, err := e.repo.ClearOrphanedActiveEvents(ctx, now); err != nil {
		slog.Warn("alarm_clear_orphaned_db_events_failed", "error", err)
	} else if n > 0 {
		slog.Info("alarm_cleared_orphaned_active_events", "count", n)
	}
}

// ClearRulePending cancels any in-flight pending hold timer for ruleID (used when rule condition/threshold changes).
func (e *Engine) ClearRulePending(ctx context.Context, ruleID uuid.UUID) {
	e.mu.Lock()
	delete(e.pendingByRule, ruleID)
	e.mu.Unlock()
	if err := e.repo.DeletePendingState(ctx, ruleID); err != nil {
		slog.Warn("alarm_delete_pending_failed", "rule_id", ruleID, "error", err)
	}
}

// DeleteSitePendingStates removes all pending hold timers for a site from Valkey and memory.
func (e *Engine) DeleteSitePendingStates(ctx context.Context, siteID uuid.UUID) {
	e.mu.Lock()
	for id, ps := range e.pendingByRule {
		if ps.SiteID == siteID {
			delete(e.pendingByRule, id)
		}
	}
	e.mu.Unlock()
	e.cancelDeferredSiteEmails(siteID)
	if err := e.repo.DeleteSitePendingStates(ctx, siteID); err != nil {
		slog.Warn("alarm_delete_site_pending_failed", "site_id", siteID, "error", err)
	}
}

func (e *Engine) setRulesLocked(rules []models.AlarmRule) {
	byID := make(map[uuid.UUID]models.AlarmRule, len(rules))
	byMap := make(map[uuid.UUID][]models.AlarmRule)
	for _, r := range rules {
		byID[r.ID] = r
		byMap[r.RegisterMappingID] = append(byMap[r.RegisterMappingID], r)
	}
	e.rulesByID = byID
	e.rulesByMapping = byMap
}

// RuleRuntimeStatus returns "ACTIVE", "PENDING", or "NORMAL" for UI display.
func (e *Engine) RuleRuntimeStatus(ruleID uuid.UUID) string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if _, ok := e.activeByRule[ruleID]; ok {
		return "ACTIVE"
	}
	if _, ok := e.pendingByRule[ruleID]; ok {
		return "PENDING"
	}
	return "NORMAL"
}

// SyncAckEvent keeps the in-memory active event cache consistent after a user acknowledges it.
func (e *Engine) SyncAckEvent(evt models.AlarmEvent) {
	if evt.RuleID == nil || evt.State != models.AlarmStateActive {
		return
	}
	e.mu.Lock()
	if cur, ok := e.activeByRule[*evt.RuleID]; ok && cur.ID == evt.ID {
		e.activeByRule[*evt.RuleID] = evt
	}
	e.mu.Unlock()
}

// EvaluateSample processes a single polled register sample against all active alarm rules for that mapping.
func (e *Engine) EvaluateSample(ctx context.Context, mapping models.RegisterMapping, quality string, rawVal *float64, ts time.Time) {
	e.mu.RLock()
	rules := append([]models.AlarmRule(nil), e.rulesByMapping[mapping.ID]...)
	e.mu.RUnlock()

	if len(rules) == 0 {
		return
	}

	// Non-GOOD sample: cancel pending holds and mark active latched events stale.
	if quality != "GOOD" || rawVal == nil {
		for _, rule := range rules {
			e.handleBadSampleForRule(ctx, rule)
		}
		return
	}

	unit, prec := ExtractUnitAndPrecision(mapping.ProtocolAttributes)
	scaledVal := ScaleValue(*rawVal, prec)

	for _, rule := range rules {
		e.evaluateRuleSample(ctx, rule, mapping.DeviceID, mapping.Name, unit, scaledVal, ts.UTC())
	}
}

func (e *Engine) handleBadSampleForRule(ctx context.Context, rule models.AlarmRule) {
	e.mu.Lock()
	_, hasPending := e.pendingByRule[rule.ID]
	if hasPending {
		delete(e.pendingByRule, rule.ID)
	}
	activeEvt, hasActive := e.activeByRule[rule.ID]
	needMarkStale := hasActive && !activeEvt.IsStale
	if needMarkStale {
		activeEvt.IsStale = true
		e.activeByRule[rule.ID] = activeEvt
	}
	e.mu.Unlock()

	if hasPending {
		if err := e.repo.DeletePendingState(ctx, rule.ID); err != nil {
			slog.Warn("alarm_delete_pending_failed", "rule_id", rule.ID, "error", err)
		}
	}
	if needMarkStale {
		if err := e.repo.MarkEventStale(ctx, activeEvt.ID, true); err != nil {
			slog.Warn("alarm_mark_stale_failed", "event_id", activeEvt.ID, "error", err)
		}
		e.emit(activeEvt.SiteID, activeEvt)
	}
}

func ruleTemplateConfig(r models.AlarmRule) EmailTemplateConfig {
	return EmailTemplateConfig{
		SubjectTemplate:      r.EmailSubjectTemplate,
		BodyTemplate:         r.EmailBodyTemplate,
		ClearSubjectTemplate: r.ClearEmailSubjectTemplate,
		ClearBodyTemplate:    r.ClearEmailBodyTemplate,
		Timezone:             r.EmailTimezone,
		IncludeDetails:       r.EmailIncludeDetails,
	}
}

func (e *Engine) evaluateRuleSample(ctx context.Context, rule models.AlarmRule, deviceID uuid.UUID, regName, unit string, val float64, ts time.Time) {
	e.mu.Lock()
	activeEvt, isActive := e.activeByRule[rule.ID]
	pending, isPending := e.pendingByRule[rule.ID]
	gen := e.siteGen[rule.SiteID]
	e.mu.Unlock()

	if isActive {
		if IsCleared(rule.Condition, val, rule.Threshold, rule.ClearDeadband) {
			clearedVal := val
			if err := e.repo.ClearEvent(ctx, activeEvt.ID, ts, &clearedVal); err != nil {
				slog.Warn("alarm_clear_event_failed", "event_id", activeEvt.ID, "error", err)
				return
			}
			activeEvt.State = models.AlarmStateCleared
			activeEvt.ClearedAt = &ts
			activeEvt.ClearedValue = &clearedVal
			activeEvt.LastValue = &clearedVal
			activeEvt.IsStale = false

			e.mu.Lock()
			delete(e.activeByRule, rule.ID)
			e.mu.Unlock()

			e.emit(activeEvt.SiteID, activeEvt)
			if rule.NotifyOnClear && len(rule.NotifyEmails) > 0 {
				clearedAtCopy := ts
				occurredAt := activeEvt.OccurredAt
				if occurredAt.IsZero() {
					occurredAt = activeEvt.TriggeredAt
				}
				e.enqueueEmail(emailJob{
					eventID:      activeEvt.ID,
					ruleID:       rule.ID,
					siteID:       rule.SiteID,
					deviceID:     deviceID,
					recipients:   append([]string(nil), rule.NotifyEmails...),
					isClear:      true,
					severity:     rule.Severity,
					ruleName:     rule.Name,
					registerName: regName,
					condition:    rule.Condition,
					threshold:    rule.Threshold,
					value:        val,
					unit:         unit,
					holdSeconds:  rule.HoldSeconds,
					occurredAt:   occurredAt,
					triggeredAt:  activeEvt.TriggeredAt,
					clearedAt:    &clearedAtCopy,
					template:     ruleTemplateConfig(rule),
				})
			} else {
				e.cancelDeferredEmail(rule.ID)
			}
			return
		}

		// Still active and violating (or inside deadband): update current value, peak delta, and un-stale.
		curLast := activeEvt.TriggeredValue
		if activeEvt.LastValue != nil {
			curLast = *activeEvt.LastValue
		}
		curPeak := activeEvt.TriggeredValue - rule.Threshold
		if activeEvt.PeakDelta != nil {
			curPeak = *activeEvt.PeakDelta
		}
		nextPeak := curPeak
		if d, ok := ViolationDelta(rule.Condition, val, rule.Threshold); ok && math.Abs(d) > math.Abs(curPeak) {
			nextPeak = d
		}
		valChanged := activeEvt.LastValue == nil || math.Abs(val-curLast) > floatEps
		peakChanged := activeEvt.PeakDelta == nil || math.Abs(nextPeak-curPeak) > floatEps
		wasStale := activeEvt.IsStale
		if wasStale || valChanged || peakChanged {
			if err := e.repo.UpdateEventMetrics(ctx, activeEvt.ID, val, nextPeak, false); err != nil {
				slog.Warn("alarm_update_metrics_failed", "event_id", activeEvt.ID, "error", err)
				return
			}
			vCopy := val
			pCopy := nextPeak
			// Merge into the current entry (not our stale copy): keeps a concurrent acknowledgement, and never
			// re-adds an event that a deactivate/drop/purge removed meanwhile.
			e.mu.Lock()
			cur, still := e.activeByRule[rule.ID]
			still = still && cur.ID == activeEvt.ID && e.liveLocked(rule, gen)
			if still {
				cur.LastValue = &vCopy
				cur.PeakDelta = &pCopy
				cur.IsStale = false
				e.activeByRule[rule.ID] = cur
			}
			e.mu.Unlock()
			if still && wasStale {
				e.emit(cur.SiteID, cur)
			}
		}
		return
	}

	if !IsViolated(rule.Condition, val, rule.Threshold) {
		if isPending {
			e.mu.Lock()
			delete(e.pendingByRule, rule.ID)
			e.mu.Unlock()
			if err := e.repo.DeletePendingState(ctx, rule.ID); err != nil {
				slog.Warn("alarm_delete_pending_failed", "rule_id", rule.ID, "error", err)
			}
		}
		return
	}

	if rule.HoldSeconds > 0 {
		if !isPending {
			ps := models.AlarmPendingState{
				RuleID:    rule.ID,
				SiteID:    rule.SiteID,
				SinceAt:   ts,
				LastValue: val,
			}
			// Persist to Valkey best-effort; always record in memory so hold-time alarms fire during Valkey outages.
			if err := e.repo.UpsertPendingState(ctx, ps); err != nil {
				slog.Warn("alarm_upsert_pending_failed", "rule_id", rule.ID, "error", err)
			}
			e.mu.Lock()
			live := e.liveLocked(rule, gen)
			if live {
				e.pendingByRule[rule.ID] = ps
			}
			e.mu.Unlock()
			if !live {
				_ = e.repo.DeletePendingState(ctx, rule.ID) // undo the upsert for a rule/site that went away
			}
			return
		}
		if ts.Sub(pending.SinceAt) < time.Duration(rule.HoldSeconds)*time.Second {
			e.mu.Lock()
			if cur, ok := e.pendingByRule[rule.ID]; ok && e.liveLocked(rule, gen) {
				cur.LastValue = val
				e.pendingByRule[rule.ID] = cur
			}
			e.mu.Unlock()
			return
		}
	}

	occurredAt := ts
	if rule.HoldSeconds > 0 {
		if isPending && !pending.SinceAt.IsZero() {
			occurredAt = pending.SinceAt.UTC()
		} else {
			occurredAt = ts.Add(-time.Duration(rule.HoldSeconds) * time.Second)
		}
	}

	ruleID := rule.ID
	mapID := rule.RegisterMappingID
	initLast := val
	initPeak := val - rule.Threshold
	evt := models.AlarmEvent{
		ID:                uuid.New(),
		SiteID:            rule.SiteID,
		RuleID:            &ruleID,
		RegisterMappingID: &mapID,
		RuleName:          rule.Name,
		RegisterName:      regName,
		Condition:         rule.Condition,
		Threshold:         rule.Threshold,
		Unit:              unit,
		Severity:          rule.Severity,
		State:             models.AlarmStateActive,
		IsStale:           false,
		OccurredAt:        occurredAt,
		TriggeredAt:       ts,
		TriggeredValue:    val,
		LastValue:         &initLast,
		PeakDelta:         &initPeak,
	}
	if err := e.repo.InsertEvent(ctx, &evt); err != nil {
		slog.Warn("alarm_insert_event_failed", "rule_id", rule.ID, "error", err)
		return
	}
	if isPending {
		if err := e.repo.DeletePendingState(ctx, rule.ID); err != nil {
			slog.Warn("alarm_delete_pending_failed", "rule_id", rule.ID, "error", err)
		}
	}

	e.mu.Lock()
	live := e.liveLocked(rule, gen)
	delete(e.pendingByRule, rule.ID)
	if live {
		e.activeByRule[rule.ID] = evt
	}
	e.mu.Unlock()

	if !live {
		// The rule was deactivated or the site dropped while this event was being inserted: close it instead of
		// latching an ACTIVE alarm nothing will ever evaluate or clear.
		if err := e.repo.ClearEvent(ctx, evt.ID, time.Now().UTC(), nil); err != nil {
			slog.Warn("alarm_clear_raced_event_failed", "event_id", evt.ID, "error", err)
		}
		return
	}

	e.emit(evt.SiteID, evt)

	if len(rule.NotifyEmails) > 0 {
		e.enqueueEmail(emailJob{
			eventID:      evt.ID,
			ruleID:       rule.ID,
			siteID:       rule.SiteID,
			deviceID:     deviceID,
			recipients:   append([]string(nil), rule.NotifyEmails...),
			isClear:      false,
			severity:     rule.Severity,
			ruleName:     rule.Name,
			registerName: regName,
			condition:    rule.Condition,
			threshold:    rule.Threshold,
			value:        val,
			unit:         unit,
			holdSeconds:  rule.HoldSeconds,
			occurredAt:   occurredAt,
			triggeredAt:  ts,
			template:     ruleTemplateConfig(rule),
		})
	}
}

// FreezeSiteOffline marks all ACTIVE alarms for a site stale and cancels pending hold timers.
func (e *Engine) FreezeSiteOffline(ctx context.Context, siteID uuid.UUID) {
	if err := e.repo.DeleteSitePendingStates(ctx, siteID); err != nil {
		slog.Warn("alarm_freeze_delete_pending_failed", "site_id", siteID, "error", err)
	}
	updated, err := e.repo.MarkSiteEventsStale(ctx, siteID)
	if err != nil {
		slog.Warn("alarm_freeze_mark_stale_failed", "site_id", siteID, "error", err)
	}

	e.mu.Lock()
	for ruleID, ps := range e.pendingByRule {
		if ps.SiteID == siteID {
			delete(e.pendingByRule, ruleID)
		}
	}
	for _, ev := range updated {
		if ev.RuleID != nil {
			e.activeByRule[*ev.RuleID] = ev
		}
	}
	e.mu.Unlock()

	for _, ev := range updated {
		e.emit(siteID, ev)
	}
}

// HandleRuleDeactivated synchronously removes the rule from evaluation maps, clears pending holds,
// and auto-clears any open ACTIVE event when a rule is disabled or deleted.
func (e *Engine) HandleRuleDeactivated(ctx context.Context, ruleID uuid.UUID) {
	e.mu.Lock()
	if r, ok := e.rulesByID[ruleID]; ok {
		delete(e.rulesByID, ruleID)
		if list := e.rulesByMapping[r.RegisterMappingID]; len(list) > 0 {
			kept := make([]models.AlarmRule, 0, len(list)-1)
			for _, item := range list {
				if item.ID != ruleID {
					kept = append(kept, item)
				}
			}
			if len(kept) == 0 {
				delete(e.rulesByMapping, r.RegisterMappingID)
			} else {
				e.rulesByMapping[r.RegisterMappingID] = kept
			}
		}
	}
	_, hasPending := e.pendingByRule[ruleID]
	delete(e.pendingByRule, ruleID)
	activeEvt, hasActive := e.activeByRule[ruleID]
	delete(e.activeByRule, ruleID)
	e.mu.Unlock()
	e.cancelDeferredEmail(ruleID)

	if hasPending {
		_ = e.repo.DeletePendingState(ctx, ruleID)
	}
	if hasActive {
		now := time.Now().UTC()
		if err := e.repo.ClearEvent(ctx, activeEvt.ID, now, nil); err != nil {
			slog.Warn("alarm_autoclear_on_deactivate_failed", "event_id", activeEvt.ID, "error", err)
			return
		}
		activeEvt.State = models.AlarmStateCleared
		activeEvt.ClearedAt = &now
		activeEvt.IsStale = false
		e.emit(activeEvt.SiteID, activeEvt)
	}
}

// HasSiteActiveOrPending reports whether the engine currently tracks any ACTIVE event or PENDING hold for siteID.
func (e *Engine) HasSiteActiveOrPending(siteID uuid.UUID) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, ev := range e.activeByRule {
		if ev.SiteID == siteID {
			return true
		}
	}
	for _, ps := range e.pendingByRule {
		if ps.SiteID == siteID {
			return true
		}
	}
	return false
}

// DropSiteActiveAlarms deletes all ACTIVE alarm events and PENDING hold timers for a site
// (used when the WebView module is disabled on the site). Historical CLEARED events and
// alarm rule definitions are preserved intact.
func (e *Engine) DropSiteActiveAlarms(ctx context.Context, siteID uuid.UUID) {
	if err := e.repo.DeleteSitePendingStates(ctx, siteID); err != nil {
		slog.Warn("alarm_drop_delete_pending_failed", "site_id", siteID, "error", err)
	}
	deleted, err := e.repo.DeleteSiteActiveEvents(ctx, siteID)
	if err != nil {
		slog.Warn("alarm_drop_delete_active_failed", "site_id", siteID, "error", err)
	}

	e.mu.Lock()
	e.siteGen[siteID]++
	for ruleID, ps := range e.pendingByRule {
		if ps.SiteID == siteID {
			delete(e.pendingByRule, ruleID)
		}
	}
	for ruleID, ev := range e.activeByRule {
		if ev.SiteID == siteID {
			delete(e.activeByRule, ruleID)
		}
	}
	e.mu.Unlock()
	e.cancelDeferredSiteEmails(siteID)

	if deleted > 0 {
		slog.Info("alarm_dropped_active_on_webview_disable", "site_id", siteID, "deleted_active", deleted)
	}
}

// PurgeSiteMemory removes cached rules/events/pending states for a deleted site.
func (e *Engine) PurgeSiteMemory(siteID uuid.UUID) {
	e.mu.Lock()
	e.siteGen[siteID]++
	for id, r := range e.rulesByID {
		if r.SiteID == siteID {
			delete(e.rulesByID, id)
		}
	}
	for mid, list := range e.rulesByMapping {
		kept := list[:0]
		for _, r := range list {
			if r.SiteID != siteID {
				kept = append(kept, r)
			}
		}
		if len(kept) == 0 {
			delete(e.rulesByMapping, mid)
		} else {
			e.rulesByMapping[mid] = kept
		}
	}
	for id, ev := range e.activeByRule {
		if ev.SiteID == siteID {
			delete(e.activeByRule, id)
		}
	}
	for id, ps := range e.pendingByRule {
		if ps.SiteID == siteID {
			delete(e.pendingByRule, id)
		}
	}
	e.mu.Unlock()
	e.cancelDeferredSiteEmails(siteID)
}

func (e *Engine) emit(siteID uuid.UUID, evt models.AlarmEvent) {
	if e.publishFn != nil {
		e.publishFn(siteID, evt)
	}
}

func pruneWindow(times []time.Time, cutoff time.Time) []time.Time {
	kept := times[:0]
	for _, ts := range times {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	return kept
}

// tryAcquireEmailSlot checks per-rule cooldown (for both triggers and clears), per-rule hourly cap,
// and per-site hourly cap (with capacity reserved for CRITICAL alarms). When allowed, it consumes
// the slot immediately; when limited, it returns the earliest time the job can be retried without
// consuming any budget.
func (e *Engine) tryAcquireEmailSlot(job emailJob, now time.Time) (bool, time.Time) {
	e.rateMu.Lock()
	defer e.rateMu.Unlock()

	var waitUntil time.Time
	recordWait := func(t time.Time) {
		if t.After(now) && t.After(waitUntil) {
			waitUntil = t
		}
	}

	if e.ruleEmailCooldown > 0 && job.ruleID != uuid.Nil {
		if job.isClear {
			if last, ok := e.lastClearByRule[job.ruleID]; ok && now.Sub(last) < e.ruleEmailCooldown {
				recordWait(last.Add(e.ruleEmailCooldown))
			}
		} else {
			if last, ok := e.lastTriggerByRule[job.ruleID]; ok && now.Sub(last) < e.ruleEmailCooldown {
				recordWait(last.Add(e.ruleEmailCooldown))
			}
		}
	}

	cutoff := now.Add(-time.Hour)

	var ruleKept []time.Time
	if e.ruleEmailHourlyCap > 0 && job.ruleID != uuid.Nil {
		ruleKept = pruneWindow(e.ruleEmailTimes[job.ruleID], cutoff)
		e.ruleEmailTimes[job.ruleID] = ruleKept
		if len(ruleKept) >= e.ruleEmailHourlyCap {
			oldestIdx := len(ruleKept) - e.ruleEmailHourlyCap
			recordWait(ruleKept[oldestIdx].Add(time.Hour))
		}
	}

	var siteKept []time.Time
	if e.siteEmailHourlyCap > 0 {
		siteKept = pruneWindow(e.siteEmailTimes[job.siteID], cutoff)
		e.siteEmailTimes[job.siteID] = siteKept
		effectiveCap := e.siteEmailHourlyCap
		if job.severity != models.AlarmSeverityCritical && e.siteCriticalReserve > 0 {
			effectiveCap = max(1, e.siteEmailHourlyCap-e.siteCriticalReserve)
		}
		if len(siteKept) >= effectiveCap {
			oldestIdx := len(siteKept) - effectiveCap
			recordWait(siteKept[oldestIdx].Add(time.Hour))
		}
	}

	if !waitUntil.IsZero() {
		return false, waitUntil
	}

	if e.siteEmailHourlyCap > 0 {
		e.siteEmailTimes[job.siteID] = append(siteKept, now)
	}
	if e.ruleEmailHourlyCap > 0 && job.ruleID != uuid.Nil {
		e.ruleEmailTimes[job.ruleID] = append(ruleKept, now)
	}
	if job.ruleID != uuid.Nil {
		if job.isClear {
			e.lastClearByRule[job.ruleID] = now
		} else {
			e.lastTriggerByRule[job.ruleID] = now
		}
	}
	return true, time.Time{}
}

func (e *Engine) cancelDeferredEmail(ruleID uuid.UUID) {
	if ruleID == uuid.Nil {
		return
	}
	e.rateMu.Lock()
	delete(e.deferredEmails, ruleID)
	e.rateMu.Unlock()
}

func (e *Engine) cancelDeferredSiteEmails(siteID uuid.UUID) {
	e.rateMu.Lock()
	for id, d := range e.deferredEmails {
		if d.job.siteID == siteID {
			delete(e.deferredEmails, id)
		}
	}
	e.rateMu.Unlock()
}

func (e *Engine) scheduleDeferredEmail(job emailJob, readyAt time.Time) {
	if job.ruleID == uuid.Nil {
		return
	}
	e.rateMu.Lock()
	e.deferredEmails[job.ruleID] = deferredEmail{job: job, readyAt: readyAt}
	e.rateMu.Unlock()
	select {
	case e.deferredWakeCh <- struct{}{}:
	default:
	}
}

// trySendEmailJob atomically checks running state and enqueues onto emailCh without risking send-on-closed-channel.
func (e *Engine) trySendEmailJob(job emailJob) (sent bool, stopped bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if !e.started {
		return false, true
	}
	select {
	case e.emailCh <- job:
		return true, false
	default:
		return false, false
	}
}

func (e *Engine) enqueueEmail(job emailJob) {
	if e.mailer == nil || len(job.recipients) == 0 {
		return
	}
	e.mu.RLock()
	running := e.started
	e.mu.RUnlock()
	if !running {
		return
	}

	now := time.Now().UTC()
	if job.enqueuedAt.IsZero() {
		job.enqueuedAt = now
	}
	allowed, retryAt := e.tryAcquireEmailSlot(job, now)
	if !allowed {
		slog.Warn("alarm_email_deferred", "event_id", job.eventID, "rule_id", job.ruleID, "site_id", job.siteID, "severity", job.severity, "is_clear", job.isClear, "retry_at", retryAt)
		e.scheduleDeferredEmail(job, retryAt)
		return
	}

	// Sending the latest state immediately supersedes any older deferred job for this rule.
	e.cancelDeferredEmail(job.ruleID)
	sent, stopped := e.trySendEmailJob(job)
	if !sent && !stopped {
		slog.Warn("alarm_email_queue_full_deferred", "event_id", job.eventID, "rule_id", job.ruleID)
		e.scheduleDeferredEmail(job, now.Add(2*time.Second))
	}
}

// deferredEmailLoop flushes rate-limited alarm emails once their cooldown or hourly budget reopens,
// coalescing rapid flaps to the latest state and skipping triggers whose event has already cleared.
func (e *Engine) deferredEmailLoop() {
	defer e.wg.Done()
	for {
		var nextAt time.Time
		e.rateMu.Lock()
		for _, entry := range e.deferredEmails {
			if nextAt.IsZero() || entry.readyAt.Before(nextAt) {
				nextAt = entry.readyAt
			}
		}
		e.rateMu.Unlock()

		if nextAt.IsZero() {
			select {
			case <-e.stopCh:
				return
			case <-e.deferredWakeCh:
				continue
			}
		}

		wait := time.Until(nextAt)
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-e.stopCh:
				timer.Stop()
				return
			case <-e.deferredWakeCh:
				timer.Stop()
				continue
			case <-timer.C:
			}
		}

		now := time.Now().UTC()
		var due []deferredEmail
		e.rateMu.Lock()
		for id, entry := range e.deferredEmails {
			if !now.Before(entry.readyAt) {
				due = append(due, entry)
				delete(e.deferredEmails, id)
			}
		}
		e.rateMu.Unlock()

		// Dispatch CRITICAL alarms before non-critical ones when slots reopen.
		for _, passCritical := range []bool{true, false} {
			for _, entry := range due {
				isCrit := entry.job.severity == models.AlarmSeverityCritical
				if isCrit != passCritical {
					continue
				}
				// Skip a delayed trigger if the rule was deactivated or the event already cleared.
				if !entry.job.isClear && entry.job.ruleID != uuid.Nil {
					e.mu.RLock()
					act, ok := e.activeByRule[entry.job.ruleID]
					e.mu.RUnlock()
					if !ok || act.ID != entry.job.eventID {
						continue
					}
				}
				allowed, retryAt := e.tryAcquireEmailSlot(entry.job, time.Now().UTC())
				if !allowed {
					e.scheduleDeferredEmail(entry.job, retryAt)
					continue
				}
				sent, stopped := e.trySendEmailJob(entry.job)
				if stopped {
					return
				}
				if !sent {
					e.scheduleDeferredEmail(entry.job, time.Now().UTC().Add(2*time.Second))
				}
			}
		}
	}
}

// ScrubRecipientEmail removes email (case-insensitively) from all deferred alarm emails and marks it
// so any already-queued jobs in emailCh skip sending to that address.
func (e *Engine) ScrubRecipientEmail(email string) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return
	}
	now := time.Now().UTC()
	e.rateMu.Lock()
	defer e.rateMu.Unlock()

	if e.scrubbedAt == nil {
		e.scrubbedAt = make(map[string]time.Time)
	}
	// Prune old scrub entries (>2h) since no queued/deferred job outlives the 1h budget window.
	cutoff := now.Add(-2 * time.Hour)
	for k, ts := range e.scrubbedAt {
		if ts.Before(cutoff) {
			delete(e.scrubbedAt, k)
		}
	}
	e.scrubbedAt[norm] = now

	for ruleID, entry := range e.deferredEmails {
		filtered := entry.job.recipients[:0]
		for _, r := range entry.job.recipients {
			if strings.ToLower(strings.TrimSpace(r)) != norm {
				filtered = append(filtered, r)
			}
		}
		if len(filtered) == 0 {
			delete(e.deferredEmails, ruleID)
		} else {
			entry.job.recipients = filtered
			e.deferredEmails[ruleID] = entry
		}
	}
}

func (e *Engine) filterScrubbedRecipients(recipients []string, enqueuedAt time.Time) []string {
	e.rateMu.Lock()
	defer e.rateMu.Unlock()
	if len(e.scrubbedAt) == 0 {
		return recipients
	}
	out := make([]string, 0, len(recipients))
	for _, r := range recipients {
		if ts, ok := e.scrubbedAt[strings.ToLower(strings.TrimSpace(r))]; ok && !enqueuedAt.After(ts) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (e *Engine) emailWorker() {
	defer e.wg.Done()
	backoffs := []time.Duration{1 * time.Second, 3 * time.Second}
	for job := range e.emailCh {
		recipients := e.filterScrubbedRecipients(job.recipients, job.enqueuedAt)
		if len(recipients) == 0 {
			continue
		}
		siteName := job.siteID.String()[:8]
		if e.siteNameFn != nil {
			siteName = e.siteNameFn(job.siteID)
		}
		deviceName := ""
		e.mu.RLock()
		devFn := e.deviceNameFn
		e.mu.RUnlock()
		if devFn != nil && job.deviceID != uuid.Nil {
			deviceName = devFn(job.deviceID)
		}

		mail := BuildAlarmEmail(EmailRenderInput{
			SiteName:     siteName,
			DeviceName:   deviceName,
			RuleName:     job.ruleName,
			RegisterName: job.registerName,
			Severity:     job.severity,
			Condition:    job.condition,
			Threshold:    job.threshold,
			Value:        job.value,
			Unit:         job.unit,
			HoldSeconds:  job.holdSeconds,
			IsClear:      job.isClear,
			OccurredAt:   job.occurredAt,
			TriggeredAt:  job.triggeredAt,
			ClearedAt:    job.clearedAt,
			Template:     job.template,
		})

		var err error
		for attempt := 0; attempt <= len(backoffs); attempt++ {
			sendCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			err = e.mailer.Send(sendCtx, recipients, mail)
			cancel()
			if err == nil || attempt == len(backoffs) {
				break
			}
			timer := time.NewTimer(backoffs[attempt])
			select {
			case <-e.stopCh:
				timer.Stop()
				attempt = len(backoffs)
			case <-timer.C:
			}
		}

		if !job.isClear {
			updCtx, updCancel := context.WithTimeout(context.Background(), 5*time.Second)
			if err != nil {
				slog.Warn("alarm_email_send_failed", "event_id", job.eventID, "error", err)
				_ = e.repo.UpdateEventNotification(updCtx, job.eventID, nil, true, err.Error())
			} else {
				now := time.Now().UTC()
				_ = e.repo.UpdateEventNotification(updCtx, job.eventID, &now, false, "")
			}
			updCancel()
		} else if err != nil {
			slog.Warn("alarm_clear_email_send_failed", "event_id", job.eventID, "error", err)
		}
	}
}
