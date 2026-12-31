package internalclient

import (
	"encoding/json"
	"strings"
	"testing"
)

func intPtr(v int) *int       { return &v }
func int64Ptr(v int64) *int64 { return &v }

func TestSiteLimitsValidate(t *testing.T) {
	tests := []struct {
		name    string
		limits  SiteLimits
		wantErr bool
	}{
		{
			name:    "empty (all unlimited)",
			limits:  SiteLimits{},
			wantErr: false,
		},
		{
			name: "zero values explicitly allowed for caps",
			limits: SiteLimits{
				MaxRouters:             intPtr(0),
				MaxChildPeersPerRouter: intPtr(0),
				MaxVpnUsers:            intPtr(0),
				MaxSubSites:            intPtr(0),
				MaxRegisters:           intPtr(0),
				MaxHistoryEntries:      intPtr(0),
			},
			wantErr: false,
		},
		{
			name: "typical populated quotas",
			limits: SiteLimits{
				MaxRouters:              intPtr(25),
				MaxChildPeersPerRouter:  intPtr(5),
				MaxVpnUsers:             intPtr(200),
				MaxSubSites:             intPtr(10),
				MaxDevices:              intPtr(100),
				MaxRegisters:            intPtr(2000),
				MaxHistoryEntries:       intPtr(100),
				MinHistoryPollSeconds:   intPtr(15),
				MaxHistoryRetentionDays: intPtr(365),
				MaxStorageMB:            int64Ptr(10240),
			},
			wantErr: false,
		},
		{
			name:    "negative maxRouters",
			limits:  SiteLimits{MaxRouters: intPtr(-1)},
			wantErr: true,
		},
		{
			name:    "maxRouters exceeds hard ceiling of 500",
			limits:  SiteLimits{MaxRouters: intPtr(501)},
			wantErr: true,
		},
		{
			name:    "maxChildPeersPerRouter exceeds hard ceiling of 5",
			limits:  SiteLimits{MaxChildPeersPerRouter: intPtr(6)},
			wantErr: true,
		},
		{
			name:    "maxVpnUsers exceeds hard ceiling of 200",
			limits:  SiteLimits{MaxVpnUsers: intPtr(201)},
			wantErr: true,
		},
		{
			name:    "maxDevices exceeds ceiling of 1000",
			limits:  SiteLimits{MaxDevices: intPtr(1001)},
			wantErr: true,
		},
		{
			name:    "negative maxHistoryEntries",
			limits:  SiteLimits{MaxHistoryEntries: intPtr(-1)},
			wantErr: true,
		},
		{
			name:    "maxHistoryEntries exceeds ceiling of 100000",
			limits:  SiteLimits{MaxHistoryEntries: intPtr(100001)},
			wantErr: true,
		},
		{
			name:    "zero minHistoryPollSeconds",
			limits:  SiteLimits{MinHistoryPollSeconds: intPtr(0)},
			wantErr: true,
		},
		{
			name:    "retention exceeds 365 days",
			limits:  SiteLimits{MaxHistoryRetentionDays: intPtr(366)},
			wantErr: true,
		},
		{
			name:    "zero maxStorageMb",
			limits:  SiteLimits{MaxStorageMB: int64Ptr(0)},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.limits.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate() err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestSiteLimitsOmitZeroJSON(t *testing.T) {
	b, err := json.Marshal(SiteAuthzResponse{Allowed: true})
	if err != nil {
		t.Fatalf("marshal authz: %v", err)
	}
	if strings.Contains(string(b), `"limits"`) {
		t.Fatalf("expected empty limits to be omitted via omitzero, got %s", string(b))
	}

	b2, err := json.Marshal(SiteRuntimeState{
		IsActive: true,
		Limits:   SiteLimits{MaxRegisters: intPtr(100), MaxHistoryEntries: intPtr(25)},
	})
	if err != nil {
		t.Fatalf("marshal runtime state: %v", err)
	}
	if !strings.Contains(string(b2), `"maxRegisters":100`) || !strings.Contains(string(b2), `"maxHistoryEntries":25`) {
		t.Fatalf("expected populated limits in JSON, got %s", string(b2))
	}
}

func TestSiteLimitsHistoryDefaults(t *testing.T) {
	empty := SiteLimits{}
	if got := empty.EffectiveMaxSubSites(); got != 1 {
		t.Fatalf("default EffectiveMaxSubSites = %d, want 1", got)
	}
	if got := empty.EffectiveMinHistoryPollSeconds(); got != 60 {
		t.Fatalf("default EffectiveMinHistoryPollSeconds = %d, want 60", got)
	}
	if got := empty.EffectiveMaxHistoryRetentionDays(); got != 365 {
		t.Fatalf("default EffectiveMaxHistoryRetentionDays = %d, want 365", got)
	}

	disabled := SiteLimits{MaxSubSites: intPtr(0)}
	if got := disabled.EffectiveMaxSubSites(); got != 0 {
		t.Fatalf("zero EffectiveMaxSubSites = %d, want 0", got)
	}

	custom := SiteLimits{MaxSubSites: intPtr(5), MinHistoryPollSeconds: intPtr(5), MaxHistoryRetentionDays: intPtr(90)}
	if got := custom.EffectiveMaxSubSites(); got != 5 {
		t.Fatalf("custom EffectiveMaxSubSites = %d, want 5", got)
	}
	if got := custom.EffectiveMinHistoryPollSeconds(); got != 5 {
		t.Fatalf("custom EffectiveMinHistoryPollSeconds = %d, want 5", got)
	}
	if got := custom.EffectiveMaxHistoryRetentionDays(); got != 90 {
		t.Fatalf("custom EffectiveMaxHistoryRetentionDays = %d, want 90", got)
	}
}
