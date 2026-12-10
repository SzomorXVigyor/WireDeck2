package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Alarm publishing runs on the device poll goroutine: it must not wait on portal projection (DB lookups),
// and projection must run once per portal scope, not once per open tab.
func TestPublishAlarmEventPortalFanoutIsAsyncAndDeduped(t *testing.T) {
	hub := NewTelemetryHub(30*time.Second, nil)
	release := make(chan struct{})
	var calls atomic.Int32
	hub.SetPortalAlarmProjector(func(_ context.Context, _, _ uuid.UUID, _ []string, _ string, _ bool, payload any) (any, bool) {
		calls.Add(1)
		<-release // a slow DB
		return payload, true
	})

	site, portal := uuid.New(), uuid.New()
	newClient := func(portalID *uuid.UUID) *wsClient {
		c := &wsClient{id: uuid.New(), siteID: site, portalID: portalID, allowedEndpoints: []string{"10.0.0.0/24"}, sendCh: make(chan []byte, 4)}
		hub.clients[c.id] = c
		return c
	}
	direct := newClient(nil)
	tabs := []*wsClient{newClient(&portal), newClient(&portal), newClient(&portal)}

	returned := make(chan struct{})
	go func() {
		hub.PublishAlarmEvent(site, map[string]string{"state": "ACTIVE"})
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("PublishAlarmEvent blocked on portal projection")
	}
	select {
	case <-direct.sendCh:
	default:
		t.Fatal("physical-site client did not get the event inline")
	}

	close(release)
	for i, c := range tabs {
		select {
		case <-c.sendCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("portal tab %d never received the event", i)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("projector ran %d times for one portal scope, want 1", n)
	}
}
