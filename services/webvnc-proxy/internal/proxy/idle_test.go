package proxy

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSessionIdleRemainingAndKeepalive(t *testing.T) {
	svc := NewService(nil, nil, nil, Config{IdleTimeout: time.Hour})
	siteID, scopeID, owner, sessID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	last := &atomic.Int64{}
	last.Store(time.Now().Add(-59*time.Minute - 45*time.Second).UnixNano())
	if !svc.registerSession(siteID, nil, 0, sessID, &activeSession{siteID: siteID, scopeID: scopeID, userID: owner, lastInput: last, cancel: func(string) {}, done: make(chan struct{})}) {
		t.Fatal("register")
	}

	left, err := svc.SessionIdleRemaining(scopeID, sessID, owner, false)
	if err != nil || left > 16*time.Second || left < 14*time.Second {
		t.Fatalf("remaining = %v, %v; want ~15s", left, err)
	}
	if _, err := svc.SessionIdleRemaining(scopeID, sessID, uuid.New(), true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's session must not be found, got %v", err)
	}
	if _, err := svc.SessionIdleRemaining(uuid.New(), sessID, owner, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session must not be reachable through another site, got %v", err)
	}
	if left, _ := svc.SessionIdleRemaining(scopeID, sessID, owner, false); left > 16*time.Second {
		t.Fatal("rejected keepalives must not reset the timer")
	}
	if left, err := svc.SessionIdleRemaining(scopeID, sessID, owner, true); err != nil || left < 59*time.Minute {
		t.Fatalf("keepalive should reset to ~1h, got %v, %v", left, err)
	}
}
