package engine

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// A client that cannot keep up is closed (so it reconnects with a fresh snapshot) rather than silently losing an
// alarm frame; drained sites forget their cached samples.
func TestHubClosesSlowClientAndPrunesDrainedSite(t *testing.T) {
	hub := NewTelemetryHub(30*time.Second, nil)
	site := uuid.New()
	closed := 0
	c := &wsClient{id: uuid.New(), siteID: site, sendCh: make(chan []byte, 1), slow: func() { closed++ }, cancel: func() {}}
	hub.clients[c.id] = c

	hub.PublishAlarmEvent(site, map[string]string{"state": "ACTIVE"}) // fills the buffer
	if closed != 0 {
		t.Fatal("closed a client that still had room")
	}
	hub.PublishAlarmEvent(site, map[string]string{"state": "CLEARED"})
	if closed != 1 {
		t.Fatalf("slow client closed %d times, want 1", closed)
	}

	other := uuid.New()
	hub.latest[uuid.New()] = ValueSample{SiteID: site}
	hub.latest[uuid.New()] = ValueSample{SiteID: other}
	hub.DisconnectSite(site)
	if len(hub.latest) != 1 {
		t.Fatalf("latest has %d entries after draining one of two sites, want 1", len(hub.latest))
	}
}
