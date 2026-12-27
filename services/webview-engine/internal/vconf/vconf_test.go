package vconf

import (
	"encoding/json"
	"testing"
	"time"

	"wiredeck/pkg/api"
)

func TestParseAndRoundTrip(t *testing.T) {
	doc := Document{
		Format:         FormatIdentifier,
		Version:        CurrentVersion,
		ExportedAt:     time.Date(2026, 12, 27, 16, 30, 0, 0, time.UTC),
		SourceSiteName: "Plant North",
		Devices: []Device{
			{Name: "Boiler PLC", Host: "172.22.2.10", Port: 502, Protocol: "MODBUS_TCP", IsActive: true},
		},
		Mappings: []Mapping{
			{
				DeviceName: "Boiler PLC",
				Name:       "Supply Temp",
				ProtocolAttributes: map[string]any{
					"slaveAddress":    10,
					"functionCode":    "READ_HOLDING",
					"registerAddress": 0,
					"dataType":        "INT16",
					"wordOrder":       "BIG",
					"accessMode":      "READ_WRITE",
				},
				IsActive: true,
			},
		},
		Dashboards: []Dashboard{
			{
				Name:           "Overview",
				IsDefault:      true,
				PollIntervalMs: 2000,
				Widgets: []Widget{
					{Name: "Supply", WidgetType: "display", RegisterName: "Supply Temp"},
					{
						Name:       "Trend",
						WidgetType: "graph",
						Extra: map[string]any{
							"series": []any{
								map[string]any{"registerName": "Supply Temp", "color": "sky"},
							},
						},
					},
				},
			},
		},
		HistoryEntries: []HistoryEntry{
			{RegisterName: "Supply Temp", PollIntervalSeconds: 60, RetentionDays: 30, IsActive: true},
		},
		AlarmRules: []AlarmRule{
			{
				RegisterName:        "Supply Temp",
				Name:                "Overheat",
				Condition:           "GT",
				Threshold:           85,
				PollIntervalSeconds: 10,
				Severity:            "CRITICAL",
				NotifyEmails:        []string{"ops@example.com"},
				EmailIncludeDetails: true,
				IsActive:            true,
			},
		},
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(append([]byte{0xEF, 0xBB, 0xBF}, raw...))
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	refs := DashboardReferencedRegisterNames(parsed.Dashboards[0])
	if len(refs) != 1 || refs[0] != "Supply Temp" {
		t.Fatalf("expected [Supply Temp], got %+v", refs)
	}
	if parsed.AlarmRules[0].NotifyEmails[0] != "ops@example.com" {
		t.Fatalf("expected notifyEmails preserved, got %+v", parsed.AlarmRules[0].NotifyEmails)
	}
}

func TestParseValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"empty", "   "},
		{"bad json", "{not-json"},
		{"wrong format", `{"format":"other","version":1,"devices":[{"name":"A"}]}`},
		{"wrong version", `{"format":"wiredeck.webview.vconf","version":99,"devices":[{"name":"A"}]}`},
		{"empty resources", `{"format":"wiredeck.webview.vconf","version":1}`},
		{"duplicate device", `{"format":"wiredeck.webview.vconf","version":1,"devices":[{"name":"PLC"},{"name":"PLC"}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.raw)); !api.IsValidationError(err) {
				t.Fatalf("expected validation error for %s, got %v", tc.name, err)
			}
		})
	}
}

func TestSlugFilename(t *testing.T) {
	ts := time.Date(2026, 12, 27, 16, 45, 0, 0, time.UTC)
	got := SlugFilename("Plant North #2 (HVAC)", ts)
	want := "plant-north-2-hvac-webview-20261227-1645.vconf"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
