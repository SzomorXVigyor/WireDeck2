package orchestrator

import (
	"math"
	"testing"

	"wiredeck/pkg/internalclient"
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

func TestComputeTokensFingerprintFromRowsMatchesCanonicalSpec(t *testing.T) {
	specs := []internalclient.RunnerTokenPolicySpec{
		{
			TokenID:              SiteDataTokenID,
			ScopeType:            "SITE_DATA",
			AllowedCIDRs:         []string{"10.20.0.0/16", "192.168.1.0/24"},
			DeniedPorts:          []uint32{8291, 80},
			MaxConcurrentStreams: 192,
			AllowPing:            true,
			AllowTunnel:          true,
			IsReservedPool:       true,
		},
		{
			TokenID:              "portal-a",
			ScopeType:            "PORTAL",
			AllowedCIDRs:         []string{"10.20.1.5/32"},
			DeniedPorts:          []uint32{80, 8291},
			MaxConcurrentStreams: 16,
			MaxBps:               5_000_000,
			AllowPing:            true,
			AllowTunnel:          true,
		},
	}

	// Rows in reversed order and reversed CIDR/port order must produce the exact same fingerprint.
	rows := []models.RunnerToken{
		{
			TokenID:              "portal-a",
			ScopeType:            "PORTAL",
			AllowedCIDRs:         []string{"10.20.1.5/32"},
			DeniedPorts:          []uint32{8291, 80},
			MaxConcurrentStreams: 16,
			MaxBps:               5_000_000,
			AllowPing:            true,
			AllowTunnel:          true,
		},
		{
			TokenID:              SiteDataTokenID,
			ScopeType:            "SITE_DATA",
			AllowedCIDRs:         []string{"192.168.1.0/24", "10.20.0.0/16"},
			DeniedPorts:          []uint32{80, 8291},
			MaxConcurrentStreams: 192,
			AllowPing:            true,
			AllowTunnel:          true,
			IsReservedPool:       true,
		},
	}

	want := internalclient.ComputeTokensFingerprint(specs)
	got := computeTokensFingerprintFromRows(rows)
	if got != want {
		t.Fatalf("row fingerprint %q != canonical spec fingerprint %q", got, want)
	}

	// If core-iam adds portal-b (or changes portal-a), the node's own rows fingerprint must NOT match
	// core-iam's whole-site fingerprint until the node actually has the updated rows.
	driftedSpecs := append(specs, internalclient.RunnerTokenPolicySpec{
		TokenID:              "portal-b",
		ScopeType:            "PORTAL",
		AllowedCIDRs:         []string{"10.20.2.10/32"},
		DeniedPorts:          []uint32{80, 8291},
		MaxConcurrentStreams: 16,
		AllowPing:            true,
		AllowTunnel:          true,
	})
	if computeTokensFingerprintFromRows(rows) == internalclient.ComputeTokensFingerprint(driftedSpecs) {
		t.Fatal("expected node rows fingerprint to differ from drifted whole-site specs")
	}
}
