package alarm

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/mailgopher"
	"wiredeck/services/webview-engine/internal/models"
)

type memRepo struct {
	mu            sync.Mutex
	rules         []models.AlarmRule
	events        map[uuid.UUID]models.AlarmEvent
	pending       map[uuid.UUID]models.AlarmPendingState
	failPendingUp bool
}

func newMemRepo(rules ...models.AlarmRule) *memRepo {
	return &memRepo{
		rules:   rules,
		events:  make(map[uuid.UUID]models.AlarmEvent),
		pending: make(map[uuid.UUID]models.AlarmPendingState),
	}
}

func (m *memRepo) LoadActiveRules(context.Context) ([]models.AlarmRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]models.AlarmRule(nil), m.rules...), nil
}

func (m *memRepo) LoadActiveEvents(context.Context) ([]models.AlarmEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []models.AlarmEvent
	for _, ev := range m.events {
		if ev.State == models.AlarmStateActive {
			out = append(out, ev)
		}
	}
	return out, nil
}

func (m *memRepo) LoadPendingStates(context.Context) ([]models.AlarmPendingState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []models.AlarmPendingState
	for _, ps := range m.pending {
		out = append(out, ps)
	}
	return out, nil
}

func (m *memRepo) UpsertPendingState(_ context.Context, ps models.AlarmPendingState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failPendingUp {
		return errors.New("valkey unavailable")
	}
	m.pending[ps.RuleID] = ps
	return nil
}

func (m *memRepo) DeletePendingState(_ context.Context, ruleID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pending, ruleID)
	return nil
}

func (m *memRepo) DeleteSitePendingStates(_ context.Context, siteID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, ps := range m.pending {
		if ps.SiteID == siteID {
			delete(m.pending, id)
		}
	}
	return nil
}

func (m *memRepo) InsertEvent(_ context.Context, evt *models.AlarmEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events[evt.ID] = *evt
	return nil
}

func (m *memRepo) UpdateEventMetrics(_ context.Context, eventID uuid.UUID, lastVal float64, peakDelta float64, stale bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ev, ok := m.events[eventID]; ok {
		lv := lastVal
		pd := peakDelta
		ev.LastValue = &lv
		ev.PeakDelta = &pd
		ev.IsStale = stale
		m.events[eventID] = ev
	}
	return nil
}

func (m *memRepo) ClearEvent(_ context.Context, eventID uuid.UUID, clearedAt time.Time, clearedVal *float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ev, ok := m.events[eventID]; ok {
		ev.State = models.AlarmStateCleared
		ev.ClearedAt = &clearedAt
		ev.ClearedValue = clearedVal
		ev.IsStale = false
		m.events[eventID] = ev
	}
	return nil
}

func (m *memRepo) ClearOrphanedActiveEvents(_ context.Context, clearedAt time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	activeRules := make(map[uuid.UUID]struct{}, len(m.rules))
	for _, r := range m.rules {
		if r.IsActive {
			activeRules[r.ID] = struct{}{}
		}
	}
	var n int64
	for id, ev := range m.events {
		if ev.State != models.AlarmStateActive {
			continue
		}
		if ev.RuleID == nil {
			ev.State = models.AlarmStateCleared
			ev.ClearedAt = &clearedAt
			ev.IsStale = false
			m.events[id] = ev
			n++
			continue
		}
		if _, ok := activeRules[*ev.RuleID]; !ok {
			ev.State = models.AlarmStateCleared
			ev.ClearedAt = &clearedAt
			ev.IsStale = false
			m.events[id] = ev
			n++
		}
	}
	return n, nil
}

func (m *memRepo) DeleteSiteActiveEvents(_ context.Context, siteID uuid.UUID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for id, ev := range m.events {
		if ev.SiteID == siteID && ev.State == models.AlarmStateActive {
			delete(m.events, id)
			n++
		}
	}
	return n, nil
}

func (m *memRepo) MarkEventStale(_ context.Context, eventID uuid.UUID, stale bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ev, ok := m.events[eventID]; ok {
		ev.IsStale = stale
		m.events[eventID] = ev
	}
	return nil
}

func (m *memRepo) MarkSiteEventsStale(_ context.Context, siteID uuid.UUID) ([]models.AlarmEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []models.AlarmEvent
	for id, ev := range m.events {
		if ev.SiteID == siteID && ev.State == models.AlarmStateActive && !ev.IsStale {
			ev.IsStale = true
			m.events[id] = ev
			out = append(out, ev)
		}
	}
	return out, nil
}

func (m *memRepo) UpdateEventNotification(_ context.Context, eventID uuid.UUID, notifiedAt *time.Time, failed bool, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ev, ok := m.events[eventID]; ok {
		ev.NotifiedAt = notifiedAt
		ev.NotifyFailed = failed
		ev.NotifyError = errMsg
		m.events[eventID] = ev
	}
	return nil
}

type fakeMailer struct {
	mu     sync.Mutex
	sent   []string
	emails []mailgopher.Email
}

func (f *fakeMailer) Send(_ context.Context, _ []string, e mailgopher.Email) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, e.Subject)
	f.emails = append(f.emails, e)
	return nil
}

func ptr(v float64) *float64 { return &v }

func TestAlarmLatchHoldDeadbandAndScaledUnits(t *testing.T) {
	ctx := context.Background()
	siteID := uuid.New()
	mapID := uuid.New()
	ruleID := uuid.New()

	// Register has precision=1 (raw 850 -> 85.0 C). Rule triggers > 80.0 C, hold 10s, deadband 5.0 C (clears <= 75.0 C).
	rule := models.AlarmRule{
		ID:                ruleID,
		SiteID:            siteID,
		RegisterMappingID: mapID,
		Name:              "Boiler Overtemp",
		Condition:         models.AlarmCondGT,
		Threshold:         80.0,
		ClearDeadband:     5.0,
		HoldSeconds:       10,
		Severity:          models.AlarmSeverityCritical,
		NotifyEmails:      []string{"ops@example.com"},
		NotifyOnClear:     true,
		IsActive:          true,
	}
	mapping := models.RegisterMapping{
		ID:     mapID,
		SiteID: siteID,
		Name:   "Boiler Temp",
		ProtocolAttributes: map[string]any{
			"unit":      "C",
			"precision": 1,
		},
	}

	repo := newMemRepo(rule)
	mailer := &fakeMailer{}
	var published []models.AlarmEvent
	eng := NewEngine(repo, mailer, func(uuid.UUID) string { return "Plant A" }, func(_ uuid.UUID, ev models.AlarmEvent) {
		published = append(published, ev)
	})
	if err := eng.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer eng.Shutdown(ctx)

	t0 := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

	// 79.0 C -> NORMAL
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(790), t0)
	if st := eng.RuleRuntimeStatus(ruleID); st != "NORMAL" {
		t.Fatalf("expected NORMAL, got %s", st)
	}

	// 85.0 C at t0 -> PENDING (hold 10s)
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(850), t0)
	if st := eng.RuleRuntimeStatus(ruleID); st != "PENDING" {
		t.Fatalf("expected PENDING, got %s", st)
	}

	// 86.0 C at t0+5s -> still PENDING
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(860), t0.Add(5*time.Second))
	if st := eng.RuleRuntimeStatus(ruleID); st != "PENDING" {
		t.Fatalf("expected PENDING at +5s, got %s", st)
	}

	// 85.5 C at t0+10s -> ACTIVE!
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(855), t0.Add(10*time.Second))
	if st := eng.RuleRuntimeStatus(ruleID); st != "ACTIVE" {
		t.Fatalf("expected ACTIVE at +10s, got %s", st)
	}
	if len(published) != 1 || published[0].TriggeredValue != 85.5 || published[0].Unit != "C" {
		t.Fatalf("unexpected active event: %+v", published)
	}

	// Still 86.0 C -> latched (no duplicate event)
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(860), t0.Add(15*time.Second))
	if len(published) != 1 {
		t.Fatalf("expected latch (1 event), got %d", len(published))
	}

	// 78.0 C -> below threshold 80.0 but still inside deadband (must reach <= 75.0 C)
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(780), t0.Add(20*time.Second))
	if st := eng.RuleRuntimeStatus(ruleID); st != "ACTIVE" {
		t.Fatalf("expected ACTIVE inside deadband, got %s", st)
	}

	// 75.0 C -> CLEARED & re-armed!
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(750), t0.Add(25*time.Second))
	if st := eng.RuleRuntimeStatus(ruleID); st != "NORMAL" {
		t.Fatalf("expected NORMAL after deadband clear, got %s", st)
	}
	if len(published) != 2 || published[1].State != models.AlarmStateCleared {
		t.Fatalf("expected CLEARED event, got %+v", published)
	}

	eng.Shutdown(ctx)
	mailer.mu.Lock()
	defer mailer.mu.Unlock()
	if len(mailer.sent) != 2 {
		t.Fatalf("expected 2 emails (trigger + clear), got %d: %v", len(mailer.sent), mailer.sent)
	}
}

func TestSiteOfflineFreezeD12AndRestartRehydration(t *testing.T) {
	ctx := context.Background()
	siteID := uuid.New()
	mapID := uuid.New()
	rActive := models.AlarmRule{
		ID: uuid.New(), SiteID: siteID, RegisterMappingID: mapID,
		Name: "Active Rule", Condition: models.AlarmCondGTE, Threshold: 10,
		HoldSeconds: 0, Severity: models.AlarmSeverityWarning, IsActive: true,
	}
	rPending := models.AlarmRule{
		ID: uuid.New(), SiteID: siteID, RegisterMappingID: mapID,
		Name: "Pending Rule", Condition: models.AlarmCondGTE, Threshold: 10,
		HoldSeconds: 30, Severity: models.AlarmSeverityInfo, IsActive: true,
	}
	mapping := models.RegisterMapping{ID: mapID, SiteID: siteID, Name: "Pressure"}
	repo := newMemRepo(rActive, rPending)

	eng := NewEngine(repo, nil, nil, nil)
	if err := eng.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}

	t0 := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(12), t0)

	if eng.RuleRuntimeStatus(rActive.ID) != "ACTIVE" {
		t.Fatalf("expected rActive ACTIVE")
	}
	if eng.RuleRuntimeStatus(rPending.ID) != "PENDING" {
		t.Fatalf("expected rPending PENDING")
	}

	// Simulate restart before OFFLINE: new engine rehydrates both active event and pending hold!
	eng2 := NewEngine(repo, nil, nil, nil)
	if err := eng2.Start(ctx); err != nil {
		t.Fatalf("rehydrate start: %v", err)
	}
	defer eng2.Shutdown(ctx)
	if eng2.RuleRuntimeStatus(rActive.ID) != "ACTIVE" || eng2.RuleRuntimeStatus(rPending.ID) != "PENDING" {
		t.Fatalf("rehydration failed: active=%s pending=%s", eng2.RuleRuntimeStatus(rActive.ID), eng2.RuleRuntimeStatus(rPending.ID))
	}

	// Site goes OFFLINE (D12): pending cancelled, active frozen as is_stale=true
	eng2.FreezeSiteOffline(ctx, siteID)
	if eng2.RuleRuntimeStatus(rPending.ID) != "NORMAL" {
		t.Fatalf("expected pending cancelled on offline, got %s", eng2.RuleRuntimeStatus(rPending.ID))
	}
	if eng2.RuleRuntimeStatus(rActive.ID) != "ACTIVE" {
		t.Fatalf("expected active kept frozen on offline, got %s", eng2.RuleRuntimeStatus(rActive.ID))
	}
	events, _ := repo.LoadActiveEvents(ctx)
	if len(events) != 1 || !events[0].IsStale {
		t.Fatalf("expected active event marked stale=true, got %+v", events)
	}
}

func TestDropSiteActiveAlarmsOnWebviewDisabled(t *testing.T) {
	ctx := context.Background()
	siteA := uuid.New()
	siteB := uuid.New()
	mapA := uuid.New()
	mapB := uuid.New()

	rActiveA := models.AlarmRule{
		ID: uuid.New(), SiteID: siteA, RegisterMappingID: mapA,
		Name: "SiteA Active", Condition: models.AlarmCondGT, Threshold: 10,
		HoldSeconds: 0, Severity: models.AlarmSeverityCritical, IsActive: true,
	}
	rPendingA := models.AlarmRule{
		ID: uuid.New(), SiteID: siteA, RegisterMappingID: mapA,
		Name: "SiteA Pending", Condition: models.AlarmCondGT, Threshold: 10,
		HoldSeconds: 30, Severity: models.AlarmSeverityWarning, IsActive: true,
	}
	rClearedA := models.AlarmRule{
		ID: uuid.New(), SiteID: siteA, RegisterMappingID: mapA,
		Name: "SiteA Historical", Condition: models.AlarmCondLT, Threshold: 5,
		HoldSeconds: 0, Severity: models.AlarmSeverityInfo, IsActive: true,
	}
	rActiveB := models.AlarmRule{
		ID: uuid.New(), SiteID: siteB, RegisterMappingID: mapB,
		Name: "SiteB Active", Condition: models.AlarmCondGT, Threshold: 10,
		HoldSeconds: 0, Severity: models.AlarmSeverityCritical, IsActive: true,
	}

	mappingA := models.RegisterMapping{ID: mapA, SiteID: siteA, Name: "Temp A"}
	mappingB := models.RegisterMapping{ID: mapB, SiteID: siteB, Name: "Temp B"}
	repo := newMemRepo(rActiveA, rPendingA, rClearedA, rActiveB)
	eng := NewEngine(repo, nil, nil, nil)
	if err := eng.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer eng.Shutdown(ctx)

	t0 := time.Date(2026, 11, 24, 21, 0, 0, 0, time.UTC)
	// Trigger & clear rClearedA so siteA has a historical CLEARED event
	eng.EvaluateSample(ctx, mappingA, "GOOD", ptr(2), t0)
	eng.EvaluateSample(ctx, mappingA, "GOOD", ptr(6), t0.Add(time.Second))
	// Trigger ACTIVE + PENDING on siteA, and ACTIVE on siteB
	eng.EvaluateSample(ctx, mappingA, "GOOD", ptr(20), t0.Add(2*time.Second))
	eng.EvaluateSample(ctx, mappingB, "GOOD", ptr(20), t0.Add(2*time.Second))

	if !eng.HasSiteActiveOrPending(siteA) {
		t.Fatalf("expected siteA to have active/pending alarms")
	}

	// Disable WebView on siteA -> drops ONLY active alarms + pending holds on siteA
	eng.DropSiteActiveAlarms(ctx, siteA)

	if eng.HasSiteActiveOrPending(siteA) {
		t.Fatalf("expected siteA to have no active/pending alarms after drop")
	}
	if eng.RuleRuntimeStatus(rActiveA.ID) != "NORMAL" || eng.RuleRuntimeStatus(rPendingA.ID) != "NORMAL" {
		t.Fatalf("expected siteA rules NORMAL after drop, got active=%s pending=%s", eng.RuleRuntimeStatus(rActiveA.ID), eng.RuleRuntimeStatus(rPendingA.ID))
	}
	if eng.RuleRuntimeStatus(rActiveB.ID) != "ACTIVE" {
		t.Fatalf("expected siteB active alarm untouched, got %s", eng.RuleRuntimeStatus(rActiveB.ID))
	}

	// Verify DB state: siteA CLEARED preserved, siteA ACTIVE deleted, siteB ACTIVE preserved
	repo.mu.Lock()
	var siteACleared, siteAActive, siteBActive int
	for _, ev := range repo.events {
		if ev.SiteID == siteA && ev.State == models.AlarmStateCleared {
			siteACleared++
		}
		if ev.SiteID == siteA && ev.State == models.AlarmStateActive {
			siteAActive++
		}
		if ev.SiteID == siteB && ev.State == models.AlarmStateActive {
			siteBActive++
		}
	}
	repo.mu.Unlock()

	if siteAActive != 0 {
		t.Fatalf("expected 0 active events on siteA, got %d", siteAActive)
	}
	if siteACleared != 1 {
		t.Fatalf("expected 1 historical cleared event preserved on siteA, got %d", siteACleared)
	}
	if siteBActive != 1 {
		t.Fatalf("expected 1 active event preserved on siteB, got %d", siteBActive)
	}
}

func TestEngineTracksCurrentValueAndPeakDelta(t *testing.T) {
	ctx := context.Background()
	siteID := uuid.New()
	mapID := uuid.New()
	rule := models.AlarmRule{
		ID:                uuid.New(),
		SiteID:            siteID,
		RegisterMappingID: mapID,
		Name:              "High Temp",
		Condition:         models.AlarmCondGT,
		Threshold:         80,
		ClearDeadband:     5,
		Severity:          models.AlarmSeverityCritical,
		IsActive:          true,
	}
	repo := newMemRepo(rule)
	eng := NewEngine(repo, nil, nil, nil)
	if err := eng.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer eng.Shutdown(ctx)

	mapping := models.RegisterMapping{ID: mapID, SiteID: siteID, Name: "Boiler Temp"}
	t0 := time.Now().UTC()

	// Trigger at 84 -> delta +4
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(84), t0)
	// Spike to 95 -> current 95, peak delta +15
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(95), t0.Add(time.Second))
	// Drop into deadband (78, still latched since clear <= 75) -> current 78, peak delta remains +15
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(78), t0.Add(2*time.Second))

	repo.mu.Lock()
	var ev models.AlarmEvent
	for _, e := range repo.events {
		ev = e
	}
	repo.mu.Unlock()

	if ev.TriggeredValue != 84 {
		t.Fatalf("expected TriggeredValue=84, got %v", ev.TriggeredValue)
	}
	if ev.LastValue == nil || *ev.LastValue != 78 {
		t.Fatalf("expected LastValue=78, got %v", ev.LastValue)
	}
	if ev.PeakDelta == nil || *ev.PeakDelta != 15 {
		t.Fatalf("expected PeakDelta=15, got %v", ev.PeakDelta)
	}
}

func TestAlarmHoldWorksWhenPendingStoreFails(t *testing.T) {
	ctx := context.Background()
	siteID := uuid.New()
	mapID := uuid.New()
	rule := models.AlarmRule{
		ID:                uuid.New(),
		SiteID:            siteID,
		RegisterMappingID: mapID,
		Name:              "Valkey Outage Hold Test",
		Condition:         models.AlarmCondGT,
		Threshold:         50,
		HoldSeconds:       10,
		Severity:          models.AlarmSeverityWarning,
		IsActive:          true,
	}
	repo := newMemRepo(rule)
	repo.failPendingUp = true // simulate Valkey unreachable

	eng := NewEngine(repo, nil, nil, nil)
	if err := eng.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer eng.Shutdown(ctx)

	mapping := models.RegisterMapping{ID: mapID, SiteID: siteID, Name: "Pressure"}
	t0 := time.Now().UTC()

	// Violation starts while Valkey UpsertPendingState errors -> must still enter PENDING in memory
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(60), t0)
	if st := eng.RuleRuntimeStatus(rule.ID); st != "PENDING" {
		t.Fatalf("expected PENDING even when Valkey fails, got %s", st)
	}

	// After hold time elapses -> must latch ACTIVE!
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(65), t0.Add(11*time.Second))
	if st := eng.RuleRuntimeStatus(rule.ID); st != "ACTIVE" {
		t.Fatalf("expected ACTIVE after hold elapsed despite Valkey failure, got %s", st)
	}
}

func TestAlarmDeactivateSyncAndEmailRateLimit(t *testing.T) {
	ctx := context.Background()
	siteID := uuid.New()
	mapID := uuid.New()
	rule := models.AlarmRule{
		ID:                uuid.New(),
		SiteID:            siteID,
		RegisterMappingID: mapID,
		Name:              "Flapping Rule",
		Condition:         models.AlarmCondGT,
		Threshold:         10,
		Severity:          models.AlarmSeverityCritical,
		NotifyEmails:      []string{"ops@example.com"},
		NotifyOnClear:     false,
		IsActive:          true,
	}
	repo := newMemRepo(rule)
	mailer := &fakeMailer{}
	eng := NewEngine(repo, mailer, nil, nil)
	eng.SetEmailRateLimits(60*time.Second, 60)
	if err := eng.Start(ctx); err != nil {
		t.Fatal(err)
	}

	mapping := models.RegisterMapping{ID: mapID, SiteID: siteID, Name: "Switch"}
	t0 := time.Now().UTC()

	// Flap 10 times within a second: only 1 trigger email should be enqueued due to 60s rule cooldown!
	for i := 0; i < 10; i++ {
		eng.EvaluateSample(ctx, mapping, "GOOD", ptr(20), t0.Add(time.Duration(i*2)*time.Millisecond))
		eng.EvaluateSample(ctx, mapping, "GOOD", ptr(0), t0.Add(time.Duration(i*2+1)*time.Millisecond))
	}

	// Latch once more, deactivate synchronously, then immediately feed a violating sample without ReloadRules:
	// must NOT re-latch!
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(20), t0.Add(time.Second))
	eng.HandleRuleDeactivated(ctx, rule.ID)
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(25), t0.Add(2*time.Second))

	if st := eng.RuleRuntimeStatus(rule.ID); st != "NORMAL" {
		t.Fatalf("expected NORMAL after synchronous HandleRuleDeactivated, got %s", st)
	}

	eng.Shutdown(ctx)

	mailer.mu.Lock()
	sentCount := len(mailer.sent)
	mailer.mu.Unlock()
	if sentCount != 1 {
		t.Fatalf("expected 1 rate-limited email across 10 rapid flaps, got %d", sentCount)
	}
}

func TestCustomEmailTemplatesAndOccurredAt(t *testing.T) {
	ctx := context.Background()
	siteID := uuid.New()
	devID := uuid.New()
	mapID := uuid.New()
	ruleID := uuid.New()

	rule := models.AlarmRule{
		ID:                        ruleID,
		SiteID:                    siteID,
		RegisterMappingID:         mapID,
		Name:                      "Kazán túlmelegedés",
		Condition:                 models.AlarmCondGT,
		Threshold:                 80.0,
		ClearDeadband:             5.0,
		HoldSeconds:               30,
		Severity:                  models.AlarmSeverityCritical,
		NotifyEmails:              []string{"ops@example.com"},
		NotifyOnClear:             true,
		EmailSubjectTemplate:      "[{{site_name}}] {{rule_name}} - {{value}}",
		EmailBodyTemplate:         "Eszköz: {{device_name}}\nÉrték: {{value}}\nKezdet: {{occurred_at}}\nRiasztás: {{triggered_at}}",
		ClearEmailSubjectTemplate: "[RENDBEN] {{rule_name}} ({{value}})",
		ClearEmailBodyTemplate:    "Helyreállt: {{cleared_at}} (időtartam: {{duration}})",
		EmailTimezone:             "Europe/Budapest",
		EmailIncludeDetails:       false,
		IsActive:                  true,
	}
	mapping := models.RegisterMapping{
		ID:       mapID,
		DeviceID: devID,
		SiteID:   siteID,
		Name:     "Előremenő hőfok",
		ProtocolAttributes: map[string]any{
			"unit":      "°C",
			"precision": 1,
		},
	}

	repo := newMemRepo(rule)
	mailer := &fakeMailer{}
	eng := NewEngine(repo, mailer, func(uuid.UUID) string { return "Északi Üzem" }, nil)
	eng.SetDeviceNameResolver(func(id uuid.UUID) string {
		if id == devID {
			return "Kazán PLC #1"
		}
		return ""
	})
	if err := eng.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}

	t0 := time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)  // 21:00:00 CET (occurred_at)
	t1 := time.Date(2026, 12, 11, 20, 0, 35, 0, time.UTC) // 21:00:35 CET (triggered_at)
	t2 := time.Date(2026, 12, 11, 20, 5, 30, 0, time.UTC) // 21:05:30 CET (cleared_at, 5m 30s from occurred_at)

	// Raw 855 with precision 1 -> 85.5 °C
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(855), t0)
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(875), t1)
	// Recover below threshold - deadband (75.0 °C): raw 720 -> 72 °C
	eng.EvaluateSample(ctx, mapping, "GOOD", ptr(720), t2)

	eng.Shutdown(ctx)

	// Verify persisted event recorded occurred_at == t0 and triggered_at == t1
	repo.mu.Lock()
	var evs []models.AlarmEvent
	for _, ev := range repo.events {
		evs = append(evs, ev)
	}
	repo.mu.Unlock()
	if len(evs) != 1 {
		t.Fatalf("expected 1 persisted event, got %d", len(evs))
	}
	if !evs[0].OccurredAt.Equal(t0) || !evs[0].TriggeredAt.Equal(t1) {
		t.Fatalf("event timestamps mismatch: occurred=%v (want %v), triggered=%v (want %v)", evs[0].OccurredAt, t0, evs[0].TriggeredAt, t1)
	}

	mailer.mu.Lock()
	defer mailer.mu.Unlock()
	if len(mailer.emails) != 2 {
		t.Fatalf("expected 2 emails (trigger + clear), got %d", len(mailer.emails))
	}
	trig := mailer.emails[0]
	if trig.Subject != "[Északi Üzem] Kazán túlmelegedés - 87.5 °C" {
		t.Errorf("unexpected trigger subject: %q", trig.Subject)
	}
	for _, want := range []string{
		"Eszköz: Kazán PLC #1",
		"Érték: 87.5 °C",
		"Kezdet: 2026-12-11 21:00:00 CET",
		"Riasztás: 2026-12-11 21:00:35 CET",
	} {
		if !strings.Contains(trig.Body, want) {
			t.Errorf("trigger body missing %q:\n%s", want, trig.Body)
		}
	}
	if len(trig.Fields) != 0 {
		t.Errorf("expected no Fields table when EmailIncludeDetails=false, got %v", trig.Fields)
	}

	clr := mailer.emails[1]
	if clr.Subject != "[RENDBEN] Kazán túlmelegedés (72 °C)" {
		t.Errorf("unexpected clear subject: %q", clr.Subject)
	}
	if clr.Body != "Helyreállt: 2026-12-11 21:05:30 CET (időtartam: 5m 30s)" {
		t.Errorf("unexpected clear body: %q", clr.Body)
	}
}

func TestAlarmClearEmailsRateLimitedAndCriticalReserved(t *testing.T) {
	ctx := context.Background()
	siteID := uuid.New()
	mapWarn1 := uuid.New()
	mapWarn2 := uuid.New()
	mapCrit := uuid.New()

	warnRule1 := models.AlarmRule{
		ID:                uuid.New(),
		SiteID:            siteID,
		RegisterMappingID: mapWarn1,
		Name:              "Flapping Warning 1",
		Condition:         models.AlarmCondGT,
		Threshold:         10,
		Severity:          models.AlarmSeverityWarning,
		NotifyEmails:      []string{"ops@example.com"},
		NotifyOnClear:     true,
		IsActive:          true,
	}
	warnRule2 := models.AlarmRule{
		ID:                uuid.New(),
		SiteID:            siteID,
		RegisterMappingID: mapWarn2,
		Name:              "Flapping Warning 2",
		Condition:         models.AlarmCondGT,
		Threshold:         10,
		Severity:          models.AlarmSeverityWarning,
		NotifyEmails:      []string{"ops@example.com"},
		NotifyOnClear:     true,
		IsActive:          true,
	}
	critRule := models.AlarmRule{
		ID:                uuid.New(),
		SiteID:            siteID,
		RegisterMappingID: mapCrit,
		Name:              "Critical Boiler Overtemp",
		Condition:         models.AlarmCondGT,
		Threshold:         100,
		Severity:          models.AlarmSeverityCritical,
		NotifyEmails:      []string{"ops@example.com"},
		NotifyOnClear:     false,
		IsActive:          true,
	}

	repo := newMemRepo(warnRule1, warnRule2, critRule)
	mailer := &fakeMailer{}
	eng := NewEngine(repo, mailer, nil, nil)
	// Site cap 5, CRITICAL reserve 2 (so non-critical capped at 3), per-rule cap 2, cooldown 60s.
	eng.SetEmailRateLimitsDetailed(60*time.Second, 2, 5, 2)
	if err := eng.Start(ctx); err != nil {
		t.Fatal(err)
	}

	m1 := models.RegisterMapping{ID: mapWarn1, SiteID: siteID, Name: "W1"}
	m2 := models.RegisterMapping{ID: mapWarn2, SiteID: siteID, Name: "W2"}
	mCrit := models.RegisterMapping{ID: mapCrit, SiteID: siteID, Name: "Boiler"}
	t0 := time.Now().UTC()

	// Rapidly flap warnRule1 20 times with NotifyOnClear=true: previously sent 1 trigger + 20 clears.
	// Now capped at 1 trigger + 1 clear due to per-rule clear cooldown & per-rule hourly cap=2.
	for i := 0; i < 20; i++ {
		eng.EvaluateSample(ctx, m1, "GOOD", ptr(20), t0.Add(time.Duration(i*2)*time.Millisecond))
		eng.EvaluateSample(ctx, m1, "GOOD", ptr(0), t0.Add(time.Duration(i*2+1)*time.Millisecond))
	}
	// Trigger warnRule2 to consume the remaining non-critical slot (total non-critical = 3 = siteCap - reserve).
	eng.EvaluateSample(ctx, m2, "GOOD", ptr(20), t0.Add(100*time.Millisecond))
	eng.EvaluateSample(ctx, m2, "GOOD", ptr(0), t0.Add(101*time.Millisecond))

	// Now CRITICAL alarm fires: must still send immediately using reserved CRITICAL capacity!
	eng.EvaluateSample(ctx, mCrit, "GOOD", ptr(150), t0.Add(200*time.Millisecond))

	eng.Shutdown(ctx)

	mailer.mu.Lock()
	defer mailer.mu.Unlock()

	var critSent, warnSent int
	for _, em := range mailer.emails {
		if strings.Contains(em.Subject, "Critical Boiler Overtemp") {
			critSent++
		} else {
			warnSent++
		}
	}
	if critSent != 1 {
		t.Fatalf("expected CRITICAL alarm email to be delivered despite non-critical saturation, got %d", critSent)
	}
	if warnSent > 3 {
		t.Fatalf("expected non-critical emails to stay within shared budget (<=3), got %d", warnSent)
	}
}

func TestAlarmRetriggerWithinCooldownDelayedNotDropped(t *testing.T) {
	ctx := context.Background()
	siteID := uuid.New()
	mapID := uuid.New()
	rule := models.AlarmRule{
		ID:                uuid.New(),
		SiteID:            siteID,
		RegisterMappingID: mapID,
		Name:              "Re-trigger Rule",
		Condition:         models.AlarmCondGT,
		Threshold:         50,
		Severity:          models.AlarmSeverityCritical,
		NotifyEmails:      []string{"ops@example.com"},
		NotifyOnClear:     false,
		IsActive:          true,
	}

	repo := newMemRepo(rule)
	mailer := &fakeMailer{}
	eng := NewEngine(repo, mailer, nil, nil)
	eng.SetEmailRateLimitsDetailed(80*time.Millisecond, 10, 60, 20)
	if err := eng.Start(ctx); err != nil {
		t.Fatal(err)
	}

	m := models.RegisterMapping{ID: mapID, SiteID: siteID, Name: "Temp"}
	t0 := time.Now().UTC()

	// 1st trigger -> sent immediately.
	eng.EvaluateSample(ctx, m, "GOOD", ptr(70), t0)
	// Clears quickly.
	eng.EvaluateSample(ctx, m, "GOOD", ptr(20), t0.Add(5*time.Millisecond))
	// Re-triggers within the 80ms cooldown and stays ACTIVE -> must be delayed and then delivered!
	eng.EvaluateSample(ctx, m, "GOOD", ptr(75), t0.Add(10*time.Millisecond))

	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		mailer.mu.Lock()
		n := len(mailer.emails)
		mailer.mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	eng.Shutdown(ctx)

	mailer.mu.Lock()
	sentCount := len(mailer.emails)
	mailer.mu.Unlock()
	if sentCount != 2 {
		t.Fatalf("expected 2 trigger emails (1 immediate + 1 delayed after cooldown), got %d", sentCount)
	}
}

func TestScrubRecipientEmailStopsDeferredAndQueuedJobs(t *testing.T) {
	eng := NewEngine(newMemRepo(), &fakeMailer{}, nil, nil)
	ruleID := uuid.New()
	now := time.Now().UTC()

	eng.scheduleDeferredEmail(emailJob{
		ruleID:     ruleID,
		recipients: []string{"Deleted@Example.com", "keep@example.com"},
		enqueuedAt: now,
	}, now.Add(time.Minute))

	eng.ScrubRecipientEmail("deleted@example.com")

	eng.rateMu.Lock()
	entry, ok := eng.deferredEmails[ruleID]
	eng.rateMu.Unlock()
	if !ok {
		t.Fatal("expected deferred job with remaining recipient to stay scheduled")
	}
	if len(entry.job.recipients) != 1 || entry.job.recipients[0] != "keep@example.com" {
		t.Fatalf("unexpected remaining recipients: %v", entry.job.recipients)
	}

	// Already-queued job enqueued before scrub must filter out deleted@example.com.
	got := eng.filterScrubbedRecipients([]string{"Deleted@Example.com", "keep@example.com"}, now)
	if len(got) != 1 || got[0] != "keep@example.com" {
		t.Fatalf("queued job filter failed: got %v", got)
	}
	// A future job enqueued strictly after scrub is not blocked.
	gotFuture := eng.filterScrubbedRecipients([]string{"deleted@example.com"}, time.Now().UTC().Add(time.Second))
	if len(gotFuture) != 1 {
		t.Fatalf("future job should not be blocked, got %v", gotFuture)
	}
}
