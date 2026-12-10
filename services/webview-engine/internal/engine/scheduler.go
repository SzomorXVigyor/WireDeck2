package engine

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/sitecache"
	"wiredeck/pkg/valkey"
	"wiredeck/services/webview-engine/internal/models"
	"wiredeck/services/webview-engine/internal/ownership"
	"wiredeck/services/webview-engine/internal/provider"
)

const (
	defaultInteractiveInterval = 1000 * time.Millisecond
	maxInteractiveInterval     = 60000 * time.Millisecond
	deviceFastPollThreshold    = 100 // Up to 100 active registers per device run at full requested rate
)

// effectiveInteractiveFloor computes the minimum safe interactive poll interval
// for a device based on how many active registers are currently demanded on it:
//   - 1..100 registers: 1000ms (honors dashboard setting down to 1000ms)
//   - >100 registers: scales up by +1000ms per additional 100 registers (capped at 60000ms)
//     so querying large register sets never overloads the remote PLC/gateway.
func effectiveInteractiveFloor(activeRegisterCount int) time.Duration {
	if activeRegisterCount <= deviceFastPollThreshold {
		return defaultInteractiveInterval
	}
	blocks := (activeRegisterCount + deviceFastPollThreshold - 1) / deviceFastPollThreshold
	floor := time.Duration(blocks) * defaultInteractiveInterval
	if floor > maxInteractiveInterval {
		return maxInteractiveInterval
	}
	return floor
}

// SampleHook lets the history ingester and alarm engine subscribe to polled samples.
type SampleHook func(sample ValueSample, mapping models.RegisterMapping, historyEntry *models.HistoryEntry)

// Scheduler polls registers only when demanded (active WS tab/grace, active history entry, or active alarm rule),
// priming new subscriptions immediately and backing off failed devices from 1s to 60s.
type Scheduler struct {
	reloadMu      sync.Mutex
	db            *bun.DB
	providers     *provider.Registry
	cache         *sitecache.Cache
	hub           *TelemetryHub
	owner         ownership.Provider
	graceDuration time.Duration
	devDirectDial bool

	mu             sync.Mutex
	devices        map[uuid.UUID]models.Device
	mappings       map[uuid.UUID]models.RegisterMapping
	historyEntries map[uuid.UUID]models.HistoryEntry // keyed by register_mapping_id
	alarmIntervals map[uuid.UUID]time.Duration       // keyed by register_mapping_id (min poll interval across active rules)
	graceUntil     map[uuid.UUID]time.Time
	graceInterval  map[uuid.UUID]time.Duration
	lastPolled     map[uuid.UUID]time.Time
	deviceBackoff  map[uuid.UUID]backoffState
	deviceInFlight map[uuid.UUID]bool
	hooks          []SampleHook

	primeCh          chan struct{}
	lastTickUnixNano atomic.Int64
	reapInFlight     atomic.Bool
}

type backoffState struct {
	failures  int
	nextRetry time.Time
}

func NewScheduler(
	db *bun.DB,
	providers *provider.Registry,
	cache *sitecache.Cache,
	hub *TelemetryHub,
	owner ownership.Provider,
	graceDuration time.Duration,
	devDirectDial bool,
) *Scheduler {
	if graceDuration <= 0 {
		graceDuration = 30 * time.Second
	}
	return &Scheduler{
		db:             db,
		providers:      providers,
		cache:          cache,
		hub:            hub,
		owner:          owner,
		graceDuration:  graceDuration,
		devDirectDial:  devDirectDial,
		devices:        make(map[uuid.UUID]models.Device),
		mappings:       make(map[uuid.UUID]models.RegisterMapping),
		historyEntries: make(map[uuid.UUID]models.HistoryEntry),
		alarmIntervals: make(map[uuid.UUID]time.Duration),
		graceUntil:     make(map[uuid.UUID]time.Time),
		graceInterval:  make(map[uuid.UUID]time.Duration),
		lastPolled:     make(map[uuid.UUID]time.Time),
		deviceBackoff:  make(map[uuid.UUID]backoffState),
		deviceInFlight: make(map[uuid.UUID]bool),
		primeCh:        make(chan struct{}, 1),
	}
}

func (s *Scheduler) AddSampleHook(h SampleHook) {
	s.mu.Lock()
	s.hooks = append(s.hooks, h)
	s.mu.Unlock()
}

// PublishRuntime writes ephemeral per-site WebView runtime stats (WS clients, subscriptions, device poller health) to Valkey.
func (s *Scheduler) PublishRuntime(ctx context.Context, vk *valkey.Client) {
	if vk == nil {
		return
	}
	clientStats := s.hub.SiteClientStats()
	now := time.Now().UTC()

	s.mu.Lock()
	// Compute latest poll timestamp per device from lastPolled[mappingID]
	lastPollByDevice := make(map[uuid.UUID]time.Time)
	for mid, m := range s.mappings {
		if ts, ok := s.lastPolled[mid]; ok {
			if prev, exists := lastPollByDevice[m.DeviceID]; !exists || ts.After(prev) {
				lastPollByDevice[m.DeviceID] = ts
			}
		}
	}

	bySite := make(map[uuid.UUID]*valkey.WebviewRuntime)
	ensureSite := func(sid uuid.UUID) *valkey.WebviewRuntime {
		rt := bySite[sid]
		if rt == nil {
			cs := clientStats[sid]
			rt = &valkey.WebviewRuntime{
				SiteID:             sid,
				ActiveWSClients:    cs.Clients,
				SubscribedMappings: cs.SubscribedMappings,
				Sessions:           cs.Sessions,
				UpdatedAt:          now,
			}
			bySite[sid] = rt
		}
		return rt
	}

	for _, dev := range s.devices {
		rt := ensureSite(dev.SiteID)
		bo := s.deviceBackoff[dev.ID]
		ds := valkey.DeviceRuntimeState{
			DeviceID: dev.ID,
			Name:     dev.Name,
			Healthy:  bo.failures == 0,
			Failures: bo.failures,
			InFlight: s.deviceInFlight[dev.ID],
		}
		if !bo.nextRetry.IsZero() && bo.failures > 0 {
			nr := bo.nextRetry.UTC()
			ds.NextRetryAt = &nr
		}
		if lp, ok := lastPollByDevice[dev.ID]; ok {
			lpUTC := lp.UTC()
			ds.LastPolledAt = &lpUTC
		}
		rt.Devices = append(rt.Devices, ds)
	}
	for sid := range clientStats {
		ensureSite(sid)
	}
	s.mu.Unlock()

	for sid, rt := range bySite {
		_ = vk.SetJSON(ctx, valkey.KeyWebviewRuntime(sid), rt, valkey.TTLWebviewRuntime)
	}
}

func (s *Scheduler) NotifySubscribed(siteID uuid.UUID, mappingIDs []uuid.UUID) {
	now := time.Now()
	shouldPrime := false
	s.mu.Lock()
	for _, id := range mappingIDs {
		m, known := s.mappings[id]
		if !known || (siteID != uuid.Nil && m.SiteID != siteID) {
			continue
		}
		s.graceUntil[id] = now.Add(s.graceDuration)
		// Respect the interactive floor so unsubscribe/subscribe loops cannot bypass rate limiting.
		if prev, ok := s.lastPolled[id]; !ok || now.Sub(prev) >= defaultInteractiveInterval {
			delete(s.lastPolled, id)
			shouldPrime = true
		}
	}
	s.mu.Unlock()
	if shouldPrime {
		s.TriggerImmediate()
	}
}

// pruneStaleTracking removes expired grace window entries and deleted mapping metadata
// so long-running deployments cannot accumulate unbounded map entries.
func (s *Scheduler) pruneStaleTracking(now time.Time) {
	s.mu.Lock()
	for id, exp := range s.graceUntil {
		_, exists := s.mappings[id]
		if !exists || !now.Before(exp) {
			delete(s.graceUntil, id)
			delete(s.graceInterval, id)
		}
	}
	for id := range s.graceInterval {
		if _, ok := s.graceUntil[id]; !ok {
			delete(s.graceInterval, id)
		}
	}
	for id, ts := range s.lastPolled {
		if _, exists := s.mappings[id]; !exists && now.Sub(ts) > s.graceDuration {
			delete(s.lastPolled, id)
		}
	}
	for devID := range s.deviceBackoff {
		if _, exists := s.devices[devID]; !exists {
			delete(s.deviceBackoff, devID)
		}
	}
	s.mu.Unlock()
}

func (s *Scheduler) TriggerImmediate() {
	select {
	case s.primeCh <- struct{}{}:
	default:
	}
}

// ReloadConfig refreshes active devices, mappings, history entries, and alarm intervals atomically;
// when multiple alarm rules watch one register, the shortest poll interval wins.
func (s *Scheduler) ReloadConfig(ctx context.Context) error {
	// Serialized so concurrent callers (30s tick, mutation reloads) always apply snapshots in load order.
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	var devs []models.Device
	if err := s.db.NewSelect().Model(&devs).Where("is_active = TRUE").Scan(ctx); err != nil {
		return err
	}
	var maps []models.RegisterMapping
	if err := s.db.NewSelect().Model(&maps).Where("is_active = TRUE").Scan(ctx); err != nil {
		return err
	}
	var entries []models.HistoryEntry
	if err := s.db.NewSelect().Model(&entries).Where("is_active = TRUE").Scan(ctx); err != nil {
		return err
	}
	var alarmRules []models.AlarmRule
	if err := s.db.NewSelect().Model(&alarmRules).Where("is_active = TRUE").Scan(ctx); err != nil {
		return err
	}

	devMap := make(map[uuid.UUID]models.Device, len(devs))
	for _, d := range devs {
		devMap[d.ID] = d
	}
	mapMap := make(map[uuid.UUID]models.RegisterMapping, len(maps))
	for _, m := range maps {
		if _, ok := devMap[m.DeviceID]; ok {
			mapMap[m.ID] = m
		}
	}
	histMap := make(map[uuid.UUID]models.HistoryEntry, len(entries))
	for _, he := range entries {
		if _, ok := mapMap[he.RegisterMappingID]; ok {
			histMap[he.RegisterMappingID] = he
		}
	}
	alarmMap := make(map[uuid.UUID]time.Duration)
	for _, ar := range alarmRules {
		if _, ok := mapMap[ar.RegisterMappingID]; !ok {
			continue
		}
		sec := ar.PollIntervalSeconds
		if sec < 1 {
			sec = 10
		}
		dur := time.Duration(sec) * time.Second
		if prev, exists := alarmMap[ar.RegisterMappingID]; !exists || dur < prev {
			alarmMap[ar.RegisterMappingID] = dur
		}
	}

	s.mu.Lock()
	s.devices = devMap
	s.mappings = mapMap
	s.historyEntries = histMap
	s.alarmIntervals = alarmMap
	s.mu.Unlock()
	return nil
}

// CheckAlive verifies that the scheduler Run loop has ticked within maxStale.
func (s *Scheduler) CheckAlive(maxStale time.Duration) error {
	last := s.lastTickUnixNano.Load()
	if last == 0 {
		return nil // scheduler has not entered Run loop yet
	}
	age := time.Since(time.Unix(0, last))
	if age > maxStale {
		return fmt.Errorf("scheduler loop stalled for %s", age.Round(time.Second))
	}
	return nil
}

func (s *Scheduler) Run(ctx context.Context) {
	s.lastTickUnixNano.Store(time.Now().UnixNano())
	_ = s.ReloadConfig(ctx)

	tick := time.NewTicker(250 * time.Millisecond)
	reloadTick := time.NewTicker(30 * time.Second)
	reapTick := time.NewTicker(60 * time.Second)
	defer tick.Stop()
	defer reloadTick.Stop()
	defer reapTick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-reloadTick.C:
			if err := s.ReloadConfig(ctx); err != nil {
				slog.Warn("scheduler_reload_failed", "error", err)
			}
		case <-reapTick.C:
			s.pruneStaleTracking(time.Now())
			if s.providers != nil && s.reapInFlight.CompareAndSwap(false, true) {
				go func() {
					defer s.reapInFlight.Store(false)
					s.providers.ReapIdle()
				}()
			}
		case <-s.primeCh:
			s.pollDue(ctx)
			s.lastTickUnixNano.Store(time.Now().UnixNano())
		case <-tick.C:
			s.pollDue(ctx)
			s.lastTickUnixNano.Store(time.Now().UnixNano())
		}
	}
}

// pollDue selects mappings whose fastest demanded interval (WS tab/grace, history, or alarm) has elapsed,
// skipping devices already in flight or in backoff, and launches one pollDevice goroutine per due device.
func (s *Scheduler) pollDue(ctx context.Context) {
	now := time.Now()
	activeIntervals := s.hub.ActiveMappingIntervals()

	dueByDevice := make(map[uuid.UUID][]models.RegisterMapping)
	devSnapshots := make(map[uuid.UUID]models.Device)

	s.mu.Lock()
	for id, dur := range activeIntervals {
		s.graceUntil[id] = now.Add(s.graceDuration)
		s.graceInterval[id] = dur
	}

	// Count active demanded registers per device to apply overload protection above 100 entries
	activeCountByDevice := make(map[uuid.UUID]int)
	for id, m := range s.mappings {
		if !s.owner.OwnsSite(m.SiteID) {
			continue
		}
		_, isSub := activeIntervals[id]
		inGrace := now.Before(s.graceUntil[id])
		_, hasHist := s.historyEntries[id]
		_, hasAlarm := s.alarmIntervals[id]
		if isSub || inGrace || hasHist || hasAlarm {
			activeCountByDevice[m.DeviceID]++
		}
	}

	for id, m := range s.mappings {
		if !s.owner.OwnsSite(m.SiteID) {
			continue
		}

		if !s.devDirectDial {
			st, ok := s.cache.GetRuntimeState(m.SiteID)
			if !ok || !st.IsActive || !st.WebviewEnabled || st.Status == "OFFLINE" {
				continue
			}
		}

		// Poll only if demanded by an active dashboard, history entry, or alarm rule.
		var effInterval time.Duration
		subDur, isSub := activeIntervals[id]
		inGrace := now.Before(s.graceUntil[id])
		if isSub || inGrace {
			requested := subDur
			if !isSub {
				requested = s.graceInterval[id]
			}
			if requested < defaultInteractiveInterval {
				requested = defaultInteractiveInterval
			}
			floor := effectiveInteractiveFloor(activeCountByDevice[m.DeviceID])
			if requested < floor {
				requested = floor
			}
			effInterval = requested
		}
		if he, hasHist := s.historyEntries[id]; hasHist {
			pollSec := he.PollIntervalSeconds
			if s.cache != nil {
				if lim := s.cache.GetSiteLimits(m.SiteID); lim.MinHistoryPollSeconds != nil && pollSec < *lim.MinHistoryPollSeconds {
					pollSec = *lim.MinHistoryPollSeconds
				}
			}
			arch := time.Duration(pollSec) * time.Second
			if arch < time.Second {
				arch = time.Second
			}
			if effInterval == 0 || arch < effInterval {
				effInterval = arch
			}
		}
		if alarmDur, hasAlarm := s.alarmIntervals[id]; hasAlarm {
			if alarmDur < time.Second {
				alarmDur = time.Second
			}
			if effInterval == 0 || alarmDur < effInterval {
				effInterval = alarmDur
			}
		}

		if effInterval == 0 {
			continue
		}

		if last, ok := s.lastPolled[id]; ok && now.Sub(last) < effInterval {
			continue
		}
		if s.deviceInFlight[m.DeviceID] {
			continue
		}
		if bo, ok := s.deviceBackoff[m.DeviceID]; ok && now.Before(bo.nextRetry) {
			continue
		}

		dev, ok := s.devices[m.DeviceID]
		if !ok {
			continue
		}
		dueByDevice[m.DeviceID] = append(dueByDevice[m.DeviceID], m)
		devSnapshots[m.DeviceID] = dev
	}

	for devID, list := range dueByDevice {
		s.deviceInFlight[devID] = true
		for _, m := range list {
			s.lastPolled[m.ID] = now
		}
	}
	s.mu.Unlock()

	for devID, list := range dueByDevice {
		dev := devSnapshots[devID]
		go s.pollDevice(ctx, dev, list)
	}
}

// pollDevice runs a coalesced ReadBatch, applies exponential backoff (1s..60s) only on transport failures,
// publishes samples to the WS hub, and invokes history/alarm hooks outside the scheduler mutex.
func (s *Scheduler) pollDevice(ctx context.Context, dev models.Device, mappings []models.RegisterMapping) {
	defer func() {
		s.mu.Lock()
		delete(s.deviceInFlight, dev.ID)
		s.mu.Unlock()
	}()

	prov, err := s.providers.Get(dev.Protocol)
	if err != nil {
		slog.Warn("provider_not_found", "device_id", dev.ID, "protocol", dev.Protocol)
		return
	}

	results, hadTransportErr := prov.ReadBatch(ctx, dev, mappings)
	now := time.Now().UTC()

	samples := make([]ValueSample, 0, len(results))
	for _, r := range results {
		if r.Err != nil {
			samples = append(samples, ValueSample{
				SiteID:    dev.SiteID,
				MappingID: r.MappingID,
				Quality:   QualityBad,
				Error:     r.Err.Error(),
				Timestamp: now,
			})
			continue
		}
		samples = append(samples, ValueSample{
			SiteID:    dev.SiteID,
			MappingID: r.MappingID,
			Value:     r.Value,
			Quality:   QualityGood,
			Timestamp: now,
		})
	}

	s.mu.Lock()
	if hadTransportErr {
		bo := s.deviceBackoff[dev.ID]
		bo.failures++
		delay := time.Second << min(bo.failures-1, 6)
		if delay > 60*time.Second {
			delay = 60 * time.Second
		}
		bo.nextRetry = time.Now().Add(delay)
		s.deviceBackoff[dev.ID] = bo
	} else {
		delete(s.deviceBackoff, dev.ID)
	}
	hooks := append([]SampleHook(nil), s.hooks...)
	mappingLookup := make(map[uuid.UUID]models.RegisterMapping, len(mappings))
	for _, m := range mappings {
		mappingLookup[m.ID] = m
	}
	histLookup := make(map[uuid.UUID]*models.HistoryEntry, len(mappings))
	for _, m := range mappings {
		if he, ok := s.historyEntries[m.ID]; ok {
			cp := he
			histLookup[m.ID] = &cp
		}
	}
	s.mu.Unlock()

	if len(samples) > 0 {
		s.hub.Publish(samples)
		for _, sample := range samples {
			if m, ok := mappingLookup[sample.MappingID]; ok {
				for _, hook := range hooks {
					hook(sample, m, histLookup[sample.MappingID])
				}
			}
		}
	}
}
