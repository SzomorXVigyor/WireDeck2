package orchestrator

import (
	"math"
	"testing"

	"wiredeck/services/runner-orchestrator/internal/models"
)

func TestClampTokenPolicyBounds(t *testing.T) {
	if got := clampUint64ToInt64(math.MaxUint64); got != math.MaxInt64 {
		t.Fatalf("expected MaxInt64 for MaxUint64, got %d", got)
	}
	if got := clampUint64ToInt64(10_000_000); got != 10_000_000 {
		t.Fatalf("expected 10_000_000, got %d", got)
	}
	if got := clampInt64ToUint64(-5); got != 0 {
		t.Fatalf("expected 0 for negative int64, got %d", got)
	}
	if got := clampUint32ToInt(0, 16); got != 16 {
		t.Fatalf("expected fallback 16, got %d", got)
	}
	if got := clampUint32ToInt(math.MaxUint32, 16); got != math.MaxInt32 {
		t.Fatalf("expected MaxInt32 clamp, got %d", got)
	}

	proto := tokenModelToProto(models.RunnerToken{
		TokenID:              "portal-1",
		MaxConcurrentStreams: -3,
		MaxBps:               -100,
	})
	if proto.MaxConcurrentStreams != 1 || proto.MaxBps != 0 {
		t.Fatalf("expected clamped proto values (1, 0), got (%d, %d)", proto.MaxConcurrentStreams, proto.MaxBps)
	}
}
