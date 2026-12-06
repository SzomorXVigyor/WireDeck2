package engine

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/services/webview-engine/internal/models"
)

func TestTelemetryHub_CrossSiteIsolation(t *testing.T) {
	siteA := uuid.New()
	siteB := uuid.New()
	mapA := uuid.New()
	mapB := uuid.New()

	var subChangeIDs []uuid.UUID
	hub := NewTelemetryHub(30*time.Second, func(_ uuid.UUID, ids []uuid.UUID) {
		subChangeIDs = append(subChangeIDs, ids...)
	})
	hub.SetSiteMappingFilter(func(_ context.Context, siteID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
		var out []uuid.UUID
		for _, id := range ids {
			if siteID == siteA && id == mapA {
				out = append(out, id)
			} else if siteID == siteB && id == mapB {
				out = append(out, id)
			}
		}
		return out, nil
	})

	valA := 42.0
	valB := 99.5
	hub.Publish([]ValueSample{
		{SiteID: siteA, MappingID: mapA, Value: &valA, Quality: QualityGood, Timestamp: time.Now()},
		{SiteID: siteB, MappingID: mapB, Value: &valB, Quality: QualityGood, Timestamp: time.Now()},
	})

	clientA := &wsClient{
		id:     uuid.New(),
		siteID: siteA,
		sendCh: make(chan []byte, 8),
		subs:   make(map[uuid.UUID]struct{}),
	}
	hub.mu.Lock()
	hub.clients[clientA.id] = clientA
	hub.mu.Unlock()

	// Client on site A tries to subscribe to both mapA (own) and mapB (foreign)
	hub.subscribeClient(clientA, []uuid.UUID{mapA, mapB}, 1000)

	// Only mapA must be registered and trigger onSubChange
	if len(subChangeIDs) != 1 || subChangeIDs[0] != mapA {
		t.Fatalf("expected onSubChange only for mapA, got %v", subChangeIDs)
	}
	select {
	case raw := <-clientA.sendCh:
		var msg wsServerMsg
		if err := json.Unmarshal(raw, &msg); err != nil {
			t.Fatal(err)
		}
		if len(msg.Samples) != 1 || msg.Samples[0].MappingID != mapA || msg.Samples[0].SiteID != siteA {
			t.Fatalf("unexpected snapshot samples: %+v", msg.Samples)
		}
	default:
		t.Fatal("expected snapshot for mapA")
	}

	// Even if mappingSubs were somehow populated with mapB for clientA, Publish must still isolate by siteID
	hub.mu.Lock()
	hub.mappingSubs[mapB] = map[uuid.UUID]*wsClient{clientA.id: clientA}
	hub.mu.Unlock()

	hub.Publish([]ValueSample{
		{SiteID: siteB, MappingID: mapB, Value: &valB, Quality: QualityGood, Timestamp: time.Now()},
	})
	select {
	case leaked := <-clientA.sendCh:
		t.Fatalf("cross-site sample leaked to clientA: %s", string(leaked))
	default:
	}
}

func TestTelemetryHub_NoLockOrderDeadlock(t *testing.T) {
	siteID := uuid.New()
	m1, m2 := uuid.New(), uuid.New()
	hub := NewTelemetryHub(30*time.Second, nil)

	c := &wsClient{
		id:     uuid.New(),
		siteID: siteID,
		sendCh: make(chan []byte, 64),
		subs:   make(map[uuid.UUID]struct{}),
	}
	hub.mu.Lock()
	hub.clients[c.id] = c
	hub.mu.Unlock()

	done := make(chan struct{})
	go func() {
		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				hub.subscribeClient(c, []uuid.UUID{m1, m2}, 1000)
				hub.unsubscribeClient(c, []uuid.UUID{m1})
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				_ = hub.SiteClientStats()
				_ = hub.ActiveMappingIntervals()
			}
		}()
		go func() {
			defer wg.Done()
			v := 1.0
			for i := 0; i < 500; i++ {
				hub.Publish([]ValueSample{{SiteID: siteID, MappingID: m1, Value: &v, Quality: QualityGood, Timestamp: time.Now()}})
			}
		}()
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("TelemetryHub deadlocked under concurrent SiteClientStats + subscribe/unsubscribe")
	}
}

func TestTelemetryHub_SubscriptionCapAndMemberDisconnect(t *testing.T) {
	siteID := uuid.New()
	userID := uuid.New()
	hub := NewTelemetryHub(30*time.Second, nil)

	var revokedReason string
	c := &wsClient{
		id:     uuid.New(),
		userID: userID,
		siteID: siteID,
		sendCh: make(chan []byte, 8),
		cancel: func() {},
		revoke: func(reason string) { revokedReason = reason },
		subs:   make(map[uuid.UUID]struct{}),
	}
	hub.mu.Lock()
	hub.clients[c.id] = c
	hub.mu.Unlock()

	ids := make([]uuid.UUID, maxSubscriptionsPerClient+25)
	for i := range ids {
		ids[i] = uuid.New()
	}
	hub.subscribeClient(c, ids, 1000)

	hub.mu.RLock()
	subCount := len(c.subs)
	hub.mu.RUnlock()
	if subCount != maxSubscriptionsPerClient {
		t.Fatalf("expected subscriptions capped at %d, got %d", maxSubscriptionsPerClient, subCount)
	}

	hub.DisconnectUserSite(siteID, userID)
	if revokedReason == "" {
		t.Fatal("expected DisconnectUserSite to invoke client revoke")
	}
}

func TestScheduler_NotifySubscribedRespectsFloorAndPrunesGrace(t *testing.T) {
	siteID := uuid.New()
	mapID := uuid.New()
	sched := NewScheduler(nil, nil, nil, nil, nil, 30*time.Second, true)
	sched.mappings[mapID] = models.RegisterMapping{ID: mapID, SiteID: siteID}

	// Simulate a poll 100ms ago (inside defaultInteractiveInterval=1000ms):
	recent := time.Now().Add(-100 * time.Millisecond)
	sched.lastPolled[mapID] = recent

	sched.NotifySubscribed(siteID, []uuid.UUID{mapID})
	if _, stillSet := sched.lastPolled[mapID]; !stillSet {
		t.Fatal("NotifySubscribed inside 1s floor must NOT delete lastPolled")
	}

	// Unknown/foreign mapping ID must not pollute graceUntil
	foreignID := uuid.New()
	sched.NotifySubscribed(siteID, []uuid.UUID{foreignID})
	if _, ok := sched.graceUntil[foreignID]; ok {
		t.Fatal("unknown mapping ID must not be inserted into graceUntil")
	}

	// Expired grace entries must be pruned cleanly
	sched.graceUntil[mapID] = time.Now().Add(-time.Second)
	sched.graceInterval[mapID] = time.Second
	sched.pruneStaleTracking(time.Now())
	if len(sched.graceUntil) != 0 || len(sched.graceInterval) != 0 {
		t.Fatalf("expected expired grace maps to be empty, got until=%d interval=%d", len(sched.graceUntil), len(sched.graceInterval))
	}
}

func TestTelemetryHub_PortalSnapshotSanitizesSiteIDAndErrorAndRefreshPrunesSubs(t *testing.T) {
	parentSiteID := uuid.New()
	portalID := uuid.New()
	mapKeep := uuid.New()
	mapDrop := uuid.New()

	hub := NewTelemetryHub(30*time.Second, nil)
	hub.SetPortalMappingFilter(func(_ context.Context, _ uuid.UUID, _ uuid.UUID, allowedEndpoints []string, ids []uuid.UUID) ([]uuid.UUID, error) {
		hasSecondEp := false
		for _, ep := range allowedEndpoints {
			if ep == "172.22.2.10/32" {
				hasSecondEp = true
			}
		}
		var out []uuid.UUID
		for _, id := range ids {
			if id == mapKeep || (id == mapDrop && hasSecondEp) {
				out = append(out, id)
			}
		}
		return out, nil
	})

	hub.Publish([]ValueSample{
		{
			SiteID:    parentSiteID,
			MappingID: mapKeep,
			Quality:   QualityBad,
			Error:     "dial tcp 172.22.1.10:502: connect: connection refused",
			Timestamp: time.Now().UTC(),
		},
		{
			SiteID:    parentSiteID,
			MappingID: mapDrop,
			Quality:   QualityGood,
			Timestamp: time.Now().UTC(),
		},
	})

	pid := portalID
	portalClient := &wsClient{
		id:               uuid.New(),
		siteID:           parentSiteID,
		scopeID:          portalID,
		portalID:         &pid,
		allowedEndpoints: []string{"172.22.1.10/32", "172.22.2.10/32"},
		sendCh:           make(chan []byte, 8),
		subs:             make(map[uuid.UUID]struct{}),
	}
	hub.mu.Lock()
	hub.clients[portalClient.id] = portalClient
	hub.mu.Unlock()

	hub.subscribeClient(portalClient, []uuid.UUID{mapKeep, mapDrop}, 1000)

	select {
	case raw := <-portalClient.sendCh:
		var msg wsServerMsg
		if err := json.Unmarshal(raw, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Type != "snapshot" || len(msg.Samples) != 2 {
			t.Fatalf("expected 2 snapshot samples, got %+v", msg)
		}
		for _, sm := range msg.Samples {
			if sm.SiteID != portalID {
				t.Fatalf("expected snapshot sample siteId rewritten to portalID %s, got %s", portalID, sm.SiteID)
			}
			if sm.MappingID == mapKeep && sm.Error != "Device temporarily unavailable" {
				t.Fatalf("expected internal IP dial error scrubbed in snapshot, got %q", sm.Error)
			}
		}
	default:
		t.Fatal("expected initial snapshot WS message")
	}

	// Ensure hub.latest still holds the parent physical siteId for non-portal clients.
	hub.mu.RLock()
	cached := hub.latest[mapKeep]
	hub.mu.RUnlock()
	if cached.SiteID != parentSiteID {
		t.Fatalf("hub.latest was mutated to %s, want %s", cached.SiteID, parentSiteID)
	}

	// Refreshing portal scope without 172.22.2.10/32 must drop mapDrop subscription while keeping mapKeep.
	hub.refreshPortalClientScope(portalClient, AuthzRecheckResult{
		Allowed:              true,
		AllowedEndpoints:     []string{"172.22.1.10/32"},
		DisplayName:          "Partner Sub-Site",
		HideOperatorIdentity: true,
	})

	hub.mu.RLock()
	_, hasKeep := portalClient.subs[mapKeep]
	_, hasDrop := portalClient.subs[mapDrop]
	hub.mu.RUnlock()
	if !hasKeep || hasDrop {
		t.Fatalf("expected mapKeep=true mapDrop=false after endpoint refresh, got keep=%v drop=%v", hasKeep, hasDrop)
	}
}

func TestPortalHelpers_GraphSeriesExtractPruneAndAlarmScrub(t *testing.T) {
	m1 := uuid.New()
	m2 := uuid.New()
	extra := map[string]any{
		"timeRange": "1h",
		"series": []any{
			map[string]any{"registerMappingId": m1.String(), "label": "Temp"},
			map[string]any{"registerMappingId": m2.String(), "label": "Pressure"},
		},
	}

	gotIDs := extractWidgetMappingIDs(nil, extra)
	if len(gotIDs) != 2 || gotIDs[0] != m1 || gotIDs[1] != m2 {
		t.Fatalf("extractWidgetMappingIDs missed registerMappingId in graph series: %v", gotIDs)
	}

	nextExtra, changed, empty := pruneWidgetSeriesMappings(extra, map[uuid.UUID]struct{}{m1: {}})
	if !changed || empty {
		t.Fatalf("expected partial prune (changed=true, empty=false), got changed=%v empty=%v", changed, empty)
	}
	remIDs := extractWidgetMappingIDs(nil, nextExtra)
	if len(remIDs) != 1 || remIDs[0] != m2 {
		t.Fatalf("expected [m2] remaining, got %v", remIDs)
	}

	_, changedAll, emptyAll := pruneWidgetSeriesMappings(nextExtra, map[uuid.UUID]struct{}{m2: {}})
	if !changedAll || !emptyAll {
		t.Fatalf("expected empty=true when last series removed, got changed=%v empty=%v", changedAll, emptyAll)
	}

	portalID := uuid.New()
	opID := uuid.New()
	now := time.Now().UTC()
	rawView := AlarmEventView{
		ID:                   uuid.New(),
		SiteID:               uuid.New(),
		SiteName:             "Internal Plant A",
		AcknowledgedAt:       &now,
		AcknowledgedByUserID: &opID,
		AcknowledgedByEmail:  "internal-op@corp.local",
		NotifiedAt:           &now,
		NotifyFailed:         true,
		NotifyError:          "post http://mailgopher:8080/send: dial tcp 172.30.0.5:8080: refused",
	}

	scrubbed := projectAlarmViewForPortal(rawView, portalID, "Customer Portal", true)
	if scrubbed.SiteID != portalID || scrubbed.SiteName != "Customer Portal" {
		t.Fatalf("unexpected portal aliasing: %+v", scrubbed)
	}
	if scrubbed.AcknowledgedByUserID != nil || scrubbed.AcknowledgedByEmail != "" {
		t.Fatalf("expected operator identity scrubbed, got uid=%v email=%q", scrubbed.AcknowledgedByUserID, scrubbed.AcknowledgedByEmail)
	}
	if scrubbed.NotifiedAt != nil || scrubbed.NotifyFailed || scrubbed.NotifyError != "" {
		t.Fatalf("expected internal notification state scrubbed, got %+v", scrubbed)
	}

	opProjected := projectAlarmViewForPortal(rawView, portalID, "Customer Portal", false)
	if opProjected.AcknowledgedByEmail != "internal-op@corp.local" {
		t.Fatalf("expected operator view to retain acknowledgedByEmail, got %q", opProjected.AcknowledgedByEmail)
	}
}
