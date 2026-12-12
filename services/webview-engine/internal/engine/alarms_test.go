package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/services/webview-engine/internal/models"
)

func TestSummarizeActiveAlarmsExcludesAcknowledgedFromUnackedCounts(t *testing.T) {
	now := time.Now().UTC()
	dupID := uuid.New()
	rows := []activeAlarmRow{
		{ID: dupID, Severity: models.AlarmSeverityCritical, AcknowledgedAt: nil},
		{ID: dupID, Severity: models.AlarmSeverityCritical, AcknowledgedAt: nil}, // duplicate across site+portal
		{ID: uuid.New(), Severity: models.AlarmSeverityCritical, AcknowledgedAt: &now},
		{ID: uuid.New(), Severity: models.AlarmSeverityWarning, AcknowledgedAt: nil},
		{ID: uuid.New(), Severity: models.AlarmSeverityInfo, AcknowledgedAt: &now},
		{ID: uuid.New(), Severity: models.AlarmSeverityInfo, AcknowledgedAt: nil},
	}

	got := summarizeActiveAlarms(rows)
	if got.ActiveCount != 5 {
		t.Fatalf("ActiveCount = %d, want 5", got.ActiveCount)
	}
	if got.ActiveCritical != 2 || got.ActiveWarning != 1 || got.ActiveInfo != 2 {
		t.Fatalf("Active severities = (%d, %d, %d), want (2, 1, 2)", got.ActiveCritical, got.ActiveWarning, got.ActiveInfo)
	}
	if got.UnacknowledgedCount != 3 {
		t.Fatalf("UnacknowledgedCount = %d, want 3", got.UnacknowledgedCount)
	}
	if got.UnacknowledgedCritical != 1 || got.UnacknowledgedWarning != 1 || got.UnacknowledgedInfo != 1 {
		t.Fatalf("Unacknowledged severities = (%d, %d, %d), want (1, 1, 1)", got.UnacknowledgedCritical, got.UnacknowledgedWarning, got.UnacknowledgedInfo)
	}
}

func TestAcquireTestEmailSlotRateLimit(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()
	siteA := uuid.New()
	siteB := uuid.New()
	user1 := uuid.New()
	user2 := uuid.New()

	t0 := time.Date(2026, 12, 11, 22, 0, 0, 0, time.UTC)

	// First request succeeds
	if rem, err := svc.acquireTestEmailSlot(ctx, siteA, user1, t0); err != nil || rem != 0 {
		t.Fatalf("first call failed: rem=%d err=%v", rem, err)
	}

	// Second request 10s later for same (site, user) is rate-limited (~20s left)
	rem, err := svc.acquireTestEmailSlot(ctx, siteA, user1, t0.Add(10*time.Second))
	if !errors.Is(err, ErrRateLimited) || rem != 20 {
		t.Fatalf("second call within 30s: got (rem=%d, err=%v), want (20, ErrRateLimited)", rem, err)
	}

	// Different user or different site is not blocked
	if _, err := svc.acquireTestEmailSlot(ctx, siteA, user2, t0.Add(10*time.Second)); err != nil {
		t.Fatalf("different user should not be rate limited: %v", err)
	}
	if _, err := svc.acquireTestEmailSlot(ctx, siteB, user1, t0.Add(10*time.Second)); err != nil {
		t.Fatalf("different site should not be rate limited: %v", err)
	}

	// After 30s window elapses, same (site, user) succeeds again
	if _, err := svc.acquireTestEmailSlot(ctx, siteA, user1, t0.Add(30*time.Second)); err != nil {
		t.Fatalf("call after 30s cooldown should succeed: %v", err)
	}
}
