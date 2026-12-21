package engine

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/api"
)

func TestExtractMappingAuditMeta(t *testing.T) {
	u, p, dt := extractMappingAuditMeta(map[string]any{
		"unit":      " C ",
		"precision": float64(2),
		"dataType":  "INT16",
	})
	if u != "C" || p != 2 || dt != "INT16" {
		t.Fatalf("unexpected meta: unit=%q precision=%d dataType=%q", u, p, dt)
	}
	u, p, dt = extractMappingAuditMeta(nil)
	if u != "" || p != 0 || dt != "" {
		t.Fatalf("nil attrs: got unit=%q precision=%d dataType=%q", u, p, dt)
	}
}

func TestSafeWriteAuditError(t *testing.T) {
	if got := safeWriteAuditError(nil); got != "" {
		t.Fatalf("nil: got %q", got)
	}
	if got := safeWriteAuditError(ErrReadOnlyMapping); got != "read-only register" {
		t.Fatalf("read-only: got %q", got)
	}
	if got := safeWriteAuditError(api.NewValidationError("value exceeds writeMax")); got != "value exceeds writeMax" {
		t.Fatalf("validation: got %q", got)
	}
	// Must never leak raw internal runner address from ErrDeviceCommunication
	commErr := fmt.Errorf("%w: dial tcp site-runner-abc:9000: connection refused", ErrDeviceCommunication)
	if got := safeWriteAuditError(commErr); got != "device communication failed" {
		t.Fatalf("comm error leaked details: got %q", got)
	}
	if got := safeWriteAuditError(errors.New("internal secret detail")); got != "write failed" {
		t.Fatalf("unknown error leaked details: got %q", got)
	}
}

func TestWriteRateLimit(t *testing.T) {
	s := &Service{}
	siteID := uuid.New()
	userA := uuid.New()
	userB := uuid.New()
	now := time.Now().UTC()

	for i := range writeRateLimit {
		if err := s.checkWriteRateLimit(siteID, userA, now); err != nil {
			t.Fatalf("write %d should be allowed, got %v", i+1, err)
		}
	}
	if err := s.checkWriteRateLimit(siteID, userA, now); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on write %d, got %v", writeRateLimit+1, err)
	}
	// Different user on the same site is independent.
	if err := s.checkWriteRateLimit(siteID, userB, now); err != nil {
		t.Fatalf("other user should not be rate limited, got %v", err)
	}
	// After window expires, userA can write again.
	if err := s.checkWriteRateLimit(siteID, userA, now.Add(writeRateWindow+time.Millisecond)); err != nil {
		t.Fatalf("userA should recover after window, got %v", err)
	}
}
