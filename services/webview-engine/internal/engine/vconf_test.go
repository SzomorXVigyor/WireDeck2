package engine

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/services/webview-engine/internal/models"
	"wiredeck/services/webview-engine/internal/vconf"
)

func TestResolveVConfSelectionCascade(t *testing.T) {
	doc := &vconf.Document{
		Format:  vconf.FormatIdentifier,
		Version: vconf.CurrentVersion,
		Devices: []vconf.Device{
			{Name: "PLC-1", Host: "172.22.2.10", Port: 502, Protocol: "MODBUS_TCP"},
			{Name: "PLC-2", Host: "172.22.2.11", Port: 502, Protocol: "MODBUS_TCP"},
		},
		Mappings: []vconf.Mapping{
			{Name: "Temp1", DeviceName: "PLC-1"},
			{Name: "Flow1", DeviceName: "PLC-2"},
		},
		Dashboards: []vconf.Dashboard{
			{
				Name: "Combined",
				Widgets: []vconf.Widget{
					{Name: "T", WidgetType: "display", RegisterName: "Temp1"},
					{
						Name:       "Graph",
						WidgetType: "graph",
						Extra: map[string]any{
							"series": []any{
								map[string]any{"registerName": "Flow1", "color": "sky"},
							},
						},
					},
				},
			},
		},
	}

	batch, err := resolveVConfSelectionCascade(doc, ImportVConfInput{
		DashboardNames: []string{"Combined"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(batch.dashboards) != 1 || len(batch.mappings) != 2 || len(batch.devices) != 2 {
		t.Fatalf("expected cascade 1 dash + 2 mappings + 2 devices, got %d/%d/%d",
			len(batch.dashboards), len(batch.mappings), len(batch.devices))
	}
}

func TestVConfWidgetExportAndRebindRoundTrip(t *testing.T) {
	oldMap1 := uuid.New()
	oldMap2 := uuid.New()
	newMap1 := uuid.New()
	newMap2 := uuid.New()
	newDash := uuid.New()

	src := models.Widget{
		Name:       "Multi Trend",
		WidgetType: "graph",
		SortOrder:  2,
		Style:      map[string]any{"tileSize": "lg"},
		Extra: map[string]any{
			"series": []any{
				map[string]any{"registerMappingId": oldMap1.String(), "color": "sky"},
				map[string]any{"registerMappingId": oldMap2.String(), "color": "emerald"},
			},
		},
	}

	exported := exportWidgetToVConf(src, map[uuid.UUID]string{
		oldMap1: "Supply Temp",
		oldMap2: "Return Temp",
	})
	refs := vconf.WidgetReferencedRegisterNames(exported)
	if len(refs) != 2 || refs[0] != "Supply Temp" || refs[1] != "Return Temp" {
		t.Fatalf("unexpected exported refs: %+v", refs)
	}

	rebound, err := bindVConfWidgetToSite(exported, newDash, map[string]uuid.UUID{
		"Supply Temp": newMap1,
		"Return Temp": newMap2,
	}, time.Now().UTC())
	if err != nil {
		t.Fatalf("unexpected rebind error: %v", err)
	}
	series := rebound.Extra["series"].([]any)
	s0 := series[0].(map[string]any)
	s1 := series[1].(map[string]any)
	if s0["registerMappingId"] != newMap1.String() || s1["registerMappingId"] != newMap2.String() {
		t.Fatalf("expected rebound UUIDs, got %+v / %+v", s0, s1)
	}
	if _, leaked := s0["registerName"]; leaked {
		t.Fatal("expected portable registerName stripped after binding")
	}

	// Missing register on target site fails cleanly with validation error
	if _, err := bindVConfWidgetToSite(exported, newDash, map[string]uuid.UUID{
		"Supply Temp": newMap1,
	}, time.Now().UTC()); !api.IsValidationError(err) {
		t.Fatalf("expected validation error for missing register, got %v", err)
	}
}

func TestUniqueVConfImportName(t *testing.T) {
	used := map[string]struct{}{
		"PLC-1":     {},
		"PLC-1 (2)": {},
	}
	got1 := uniqueVConfImportName("device", "PLC-1", used)
	if got1 != "PLC-1 (3)" {
		t.Fatalf("expected 'PLC-1 (3)', got %q", got1)
	}
	got2 := uniqueVConfImportName("device", "PLC-1", used)
	if got2 != "PLC-1 (4)" {
		t.Fatalf("expected 'PLC-1 (4)', got %q", got2)
	}

	// Respect byte limit without breaking UTF-8 multi-byte runes.
	longUTF8 := "Hőmérséklet_" + string(make([]byte, 0))
	for len(longUTF8) < 110 {
		longUTF8 += "űő"
	}
	gotLong := uniqueVConfImportName("device", longUTF8, map[string]struct{}{})
	if len(gotLong) > 100 || !utf8.ValidString(gotLong) {
		t.Fatalf("expected <= 100 valid UTF-8 bytes, got %d (%q)", len(gotLong), gotLong)
	}

	// Alarm rules allow 120 characters, so only what the suffix needs is cut.
	gotAlarm := uniqueVConfImportName("alarm", strings.Repeat("é", 120), map[string]struct{}{})
	if gotAlarm != strings.Repeat("é", 116)+" (2)" {
		t.Fatalf("expected a 120-character alarm name, got %d characters (%q)", utf8.RuneCountInString(gotAlarm), gotAlarm)
	}
}

func TestResolveOverlapAction(t *testing.T) {
	actions := map[string]string{
		"device:PLC-1":   "rename",
		"mapping:Temp1":  "skip",
		"alarm:High":     "OVERWRITE",
		"history:Temp1":  "rename",
		"dashboard:Main": "bogus",
	}
	if act, err := resolveOverlapAction(actions, "device", "PLC-1", true); err != nil || act != "rename" {
		t.Fatalf("expected rename, got %q err=%v", act, err)
	}
	if act, err := resolveOverlapAction(actions, "mapping", "Temp1", true); err != nil || act != "skip" {
		t.Fatalf("expected skip, got %q err=%v", act, err)
	}
	if act, err := resolveOverlapAction(actions, "alarm", "High", true); err != nil || act != "overwrite" {
		t.Fatalf("expected overwrite, got %q err=%v", act, err)
	}
	if _, err := resolveOverlapAction(actions, "history", "Temp1", false); !api.IsValidationError(err) {
		t.Fatalf("expected validation error for history rename, got %v", err)
	}
	if _, err := resolveOverlapAction(actions, "dashboard", "Main", true); !api.IsValidationError(err) {
		t.Fatalf("expected validation error for bogus action, got %v", err)
	}
}

func TestResolveTargetImportName(t *testing.T) {
	existing := map[string]struct{}{"PLC-1": {}, "PLC-2": {}}
	assigned := map[string]struct{}{}
	reserved := map[string]struct{}{"PLC-1": {}, "PLC-2": {}}

	// Auto schema rename when no override given
	got, err := resolveTargetImportName("device", "PLC-1", true, "rename", nil, existing, assigned, reserved)
	if err != nil || got != "PLC-1 (2)" {
		t.Fatalf("expected PLC-1 (2), got %q err=%v", got, err)
	}

	// Custom override on rename succeeds when unique
	assigned2 := map[string]struct{}{}
	reserved2 := map[string]struct{}{"PLC-1": {}, "PLC-2": {}}
	got2, err := resolveTargetImportName("device", "PLC-1", true, "rename", map[string]string{"device:PLC-1": "PLC-North"}, existing, assigned2, reserved2)
	if err != nil || got2 != "PLC-North" {
		t.Fatalf("expected PLC-North, got %q err=%v", got2, err)
	}

	// Custom override colliding with an existing site name is rejected
	if _, err := resolveTargetImportName("device", "PLC-1", true, "rename", map[string]string{"device:PLC-1": "PLC-2"}, existing, map[string]struct{}{}, map[string]struct{}{}); !api.IsValidationError(err) {
		t.Fatalf("expected collision validation error, got %v", err)
	}

	// Duplicate custom override within the same batch is rejected
	if _, err := resolveTargetImportName("device", "PLC-3", false, "", map[string]string{"device:PLC-3": "PLC-North"}, existing, assigned2, reserved2); !api.IsValidationError(err) {
		t.Fatalf("expected duplicate target name error, got %v", err)
	}

	// Alarm rules allow 120 characters when created, other resources 100 bytes
	long := strings.Repeat("é", 120)
	if _, err := resolveTargetImportName("alarm", long, false, "", nil, nil, map[string]struct{}{}, map[string]struct{}{}); err != nil {
		t.Fatalf("expected 120-character alarm name to be accepted, got %v", err)
	}
	if _, err := resolveTargetImportName("device", long, false, "", nil, nil, map[string]struct{}{}, map[string]struct{}{}); !api.IsValidationError(err) {
		t.Fatalf("expected 240-byte device name to be rejected, got %v", err)
	}
}

func TestVConfSiteNetworkAllowedHostCIDRs(t *testing.T) {
	ext := VConfSiteNetwork{
		VPNMode:    "EXTERNAL",
		LanSubnets: []string{"192.168.10.0/24"},
	}
	if ext.IsManagedVPN() {
		t.Fatal("expected EXTERNAL not managed")
	}
	if got := ext.AllowedHostCIDRs(); len(got) != 1 || got[0] != "192.168.10.0/24" {
		t.Fatalf("expected EXTERNAL lan subnets, got %+v", got)
	}

	managed := VConfSiteNetwork{
		VPNMode:          "MANAGED",
		LanSubnets:       []string{"172.22.1.0/24", "172.22.2.0/23"},
		ManagedEndpoints: []string{"172.22.2.10/32", "172.22.1.5/32"},
	}
	if !managed.IsManagedVPN() {
		t.Fatal("expected MANAGED to be managed")
	}
	if got := managed.AllowedHostCIDRs(); len(got) != 2 || got[0] != "172.22.2.10/32" {
		t.Fatalf("expected MANAGED existing endpoints only, got %+v", got)
	}
	if err := managed.HostValidationError("PLC-1", "172.22.2.99"); !api.IsValidationError(err) {
		t.Fatalf("expected validation error, got %v", err)
	}
}

func TestPrecheckVConfImportQuotas(t *testing.T) {
	devA := models.Device{ID: uuid.New(), Name: "PLC-A"}
	devB := models.Device{ID: uuid.New(), Name: "PLC-B"}
	regA1 := models.RegisterMapping{ID: uuid.New(), DeviceID: devA.ID, Name: "A1"}
	regB1 := models.RegisterMapping{ID: uuid.New(), DeviceID: devB.ID, Name: "B1"}
	histA1 := models.HistoryEntry{ID: uuid.New(), RegisterMappingID: regA1.ID}

	baseSnap := func() vconfQuotaSnapshot {
		return vconfQuotaSnapshot{
			existingDevByName: map[string]models.Device{"PLC-A": devA, "PLC-B": devB},
			existingMapByName: map[string]models.RegisterMapping{"A1": regA1, "B1": regB1},
			existingDashByName: map[string]models.Dashboard{
				"Main": {ID: uuid.New(), Name: "Main"},
			},
			existingHistByMapID: map[uuid.UUID]models.HistoryEntry{regA1.ID: histA1},
			existingAlarmByName: map[string]models.AlarmRule{
				"HighTemp": {ID: uuid.New(), Name: "HighTemp"},
			},
			curDevCount:   2,
			curMapCount:   1997,
			curDashCount:  1,
			curHistCount:  98,
			curAlarmCount: 1,
		}
	}
	baseLim := WebviewLimits{
		MaxDevices:             3,
		MaxRegisters:           2000,
		MaxDashboards:          2,
		MaxWidgetsPerDashboard: 100,
		MaxHistoryEntries:      100,
		MaxAlarmRules:          2,
	}

	t.Run("fits remaining quotas including overwrite and skip", func(t *testing.T) {
		batch := &vconfSelectedBatch{
			devices: []vconf.Device{
				{Name: "PLC-A"},   // overwrite -> 0 new
				{Name: "PLC-New"}, // +1 new (3/3)
			},
			mappings: []vconf.Mapping{
				{Name: "A1", DeviceName: "PLC-A"},   // overwrite -> 0 new
				{Name: "A2", DeviceName: "PLC-A"},   // +1 -> 1998/2000
				{Name: "A3", DeviceName: "PLC-A"},   // +1 -> 1999/2000
				{Name: "N1", DeviceName: "PLC-New"}, // +1 -> 2000/2000
			},
			dashboards: []vconf.Dashboard{
				{Name: "Main"}, // skip -> 0 new
				{Name: "Sub"},  // +1 -> 2/2
			},
			histories: []vconf.HistoryEntry{
				{RegisterName: "A1"}, // overwrite -> 0 new
				{RegisterName: "A2"}, // +1 -> 99/100 aggregated site total
				{RegisterName: "N1"}, // +1 -> 100/100 aggregated site total
			},
			alarms: []vconf.AlarmRule{
				{Name: "HighTemp", RegisterName: "A1"}, // overwrite -> 0 new
				{Name: "LowTemp", RegisterName: "A2"},  // +1 -> 2/2
			},
		}
		actions := map[string]string{
			"device:PLC-A":   "overwrite",
			"mapping:A1":     "overwrite",
			"dashboard:Main": "skip",
			"history:A1":     "overwrite",
			"alarm:HighTemp": "overwrite",
		}
		if err := precheckVConfImportQuotas(batch, actions, baseSnap(), baseLim); err != nil {
			t.Fatalf("expected batch within remaining quotas to pass, got %v", err)
		}
	})

	t.Run("rejects aggregated site register overflow up front", func(t *testing.T) {
		batch := &vconfSelectedBatch{
			devices: []vconf.Device{{Name: "PLC-New"}},
			mappings: []vconf.Mapping{
				{Name: "A2", DeviceName: "PLC-A"},
				{Name: "A3", DeviceName: "PLC-A"},
				{Name: "A4", DeviceName: "PLC-A"},
				{Name: "N1", DeviceName: "PLC-New"}, // 1997 + 4 > 2000 site-wide
			},
		}
		err := precheckVConfImportQuotas(batch, nil, baseSnap(), baseLim)
		if !errors.Is(err, ErrQuotaExceeded) {
			t.Fatalf("expected ErrQuotaExceeded, got %v", err)
		}
	})

	t.Run("rejects aggregated site history overflow across devices up front", func(t *testing.T) {
		batch := &vconfSelectedBatch{
			devices: []vconf.Device{
				{Name: "PLC-New"},
			},
			mappings: []vconf.Mapping{
				{Name: "A2", DeviceName: "PLC-A"},
				{Name: "A3", DeviceName: "PLC-A"},
				{Name: "N1", DeviceName: "PLC-New"},
			},
			histories: []vconf.HistoryEntry{
				{RegisterName: "A2"},
				{RegisterName: "A3"},
				{RegisterName: "N1"}, // 98 + 3 > 100 site-wide
			},
		}
		err := precheckVConfImportQuotas(batch, nil, baseSnap(), baseLim)
		if !errors.Is(err, ErrQuotaExceeded) {
			t.Fatalf("expected ErrQuotaExceeded, got %v", err)
		}
	})

	t.Run("cross-device overwrite does not consume site register or history quota", func(t *testing.T) {
		snap := baseSnap()
		snap.curMapCount = 2000
		snap.curHistCount = 100
		batch := &vconfSelectedBatch{
			mappings: []vconf.Mapping{
				{Name: "A1", DeviceName: "PLC-B"}, // A1 has histA1, moving keeps site totals unchanged
			},
		}
		if err := precheckVConfImportQuotas(batch, map[string]string{"mapping:A1": "overwrite"}, snap, baseLim); err != nil {
			t.Fatalf("expected cross-device overwrite to keep site counts unchanged, got %v", err)
		}
	})

	t.Run("rejects site device overflow up front", func(t *testing.T) {
		batch := &vconfSelectedBatch{
			devices: []vconf.Device{
				{Name: "PLC-New-1"},
				{Name: "PLC-New-2"}, // 2 + 2 > 3
			},
		}
		err := precheckVConfImportQuotas(batch, nil, baseSnap(), baseLim)
		if !errors.Is(err, ErrQuotaExceeded) {
			t.Fatalf("expected ErrQuotaExceeded, got %v", err)
		}
	})
}
