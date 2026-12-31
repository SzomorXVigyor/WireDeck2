package engine

import (
	"testing"

	"wiredeck/pkg/internalclient"
)

func TestEffectiveSiteLimits(t *testing.T) {
	intPtr := func(v int) *int { return &v }

	if got := effectiveMaxMappings(internalclient.SiteLimits{}); got != 2000 {
		t.Fatalf("default effectiveMaxMappings = %d, want 2000", got)
	}
	if got := effectiveMaxMappings(internalclient.SiteLimits{MaxRegisters: intPtr(0)}); got != 0 {
		t.Fatalf("zero effectiveMaxMappings = %d, want 0", got)
	}
	if got := effectiveMaxMappings(internalclient.SiteLimits{MaxRegisters: intPtr(500)}); got != 500 {
		t.Fatalf("override effectiveMaxMappings = %d, want 500", got)
	}

	if got := effectiveMaxHistoryEntries(internalclient.SiteLimits{}); got != 100 {
		t.Fatalf("default effectiveMaxHistoryEntries = %d, want 100", got)
	}
	if got := effectiveMaxHistoryEntries(internalclient.SiteLimits{MaxHistoryEntries: intPtr(0)}); got != 0 {
		t.Fatalf("zero effectiveMaxHistoryEntries = %d, want 0", got)
	}
	if got := effectiveMaxHistoryEntries(internalclient.SiteLimits{MaxHistoryEntries: intPtr(50)}); got != 50 {
		t.Fatalf("override effectiveMaxHistoryEntries = %d, want 50", got)
	}
}

func TestEffectiveLimits(t *testing.T) {
	intPtr := func(v int) *int { return &v }

	want := WebviewLimits{MaxDevices: 100, MaxRegisters: 2000, MaxHistoryEntries: 100, MaxDashboards: 50, MaxWidgetsPerDashboard: 100, MaxAlarmRules: 200, MinHistoryPollSeconds: 60, MaxHistoryRetentionDays: 365}
	if got := effectiveLimits(internalclient.SiteLimits{}); got != want {
		t.Fatalf("defaults = %+v, want %+v", got, want)
	}

	want.MaxDevices, want.MaxRegisters, want.MaxHistoryEntries, want.MinHistoryPollSeconds, want.MaxHistoryRetentionDays = 0, 3, 4, 5, 90
	if got := effectiveLimits(internalclient.SiteLimits{
		MaxDevices: intPtr(0), MaxRegisters: intPtr(3), MaxHistoryEntries: intPtr(4),
		MinHistoryPollSeconds: intPtr(5), MaxHistoryRetentionDays: intPtr(90),
	}); got != want {
		t.Fatalf("site settings = %+v, want %+v", got, want)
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
