package engine

import (
	"testing"

	"wiredeck/pkg/internalclient"
)

func TestEffectivePerDeviceLimits(t *testing.T) {
	intPtr := func(v int) *int { return &v }

	if got := effectiveMaxMappingsPerDevice(internalclient.SiteLimits{}); got != 200 {
		t.Fatalf("default effectiveMaxMappingsPerDevice = %d, want 200", got)
	}
	if got := effectiveMaxMappingsPerDevice(internalclient.SiteLimits{MaxRegisters: intPtr(0)}); got != 0 {
		t.Fatalf("zero effectiveMaxMappingsPerDevice = %d, want 0", got)
	}
	if got := effectiveMaxMappingsPerDevice(internalclient.SiteLimits{MaxRegisters: intPtr(500)}); got != 500 {
		t.Fatalf("override effectiveMaxMappingsPerDevice = %d, want 500", got)
	}

	if got := effectiveMaxHistoryPerDevice(internalclient.SiteLimits{}); got != 20 {
		t.Fatalf("default effectiveMaxHistoryPerDevice = %d, want 20", got)
	}
	if got := effectiveMaxHistoryPerDevice(internalclient.SiteLimits{MaxHistoryPerDevice: intPtr(0)}); got != 0 {
		t.Fatalf("zero effectiveMaxHistoryPerDevice = %d, want 0", got)
	}
	if got := effectiveMaxHistoryPerDevice(internalclient.SiteLimits{MaxHistoryPerDevice: intPtr(50)}); got != 50 {
		t.Fatalf("override effectiveMaxHistoryPerDevice = %d, want 50", got)
	}
}

func TestCheckRemainingBatchQuota(t *testing.T) {
	if rem, ok := checkRemainingBatchQuota(180, 200, 20); !ok || rem != 20 {
		t.Fatalf("got (rem=%d, ok=%v), want (20, true)", rem, ok)
	}
	if rem, ok := checkRemainingBatchQuota(180, 200, 21); ok || rem != 20 {
		t.Fatalf("got (rem=%d, ok=%v), want (20, false)", rem, ok)
	}
	if rem, ok := checkRemainingBatchQuota(250, 200, 1); ok || rem != 0 {
		t.Fatalf("legacy over-limit device: got (rem=%d, ok=%v), want (0, false)", rem, ok)
	}
	if rem, ok := checkRemainingBatchQuota(250, 200, 0); !ok || rem != 0 {
		t.Fatalf("zero incoming on over-limit device: got (rem=%d, ok=%v), want (0, true)", rem, ok)
	}
}
