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
		id:      uuid.New(),
		siteID:  siteA,
		sendCh:  make(chan []byte, 8),
		subs:    make(map[uuid.UUID]struct{}),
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
