package alarm

import (
	"strings"
	"testing"
	"time"

	"wiredeck/services/webview-engine/internal/models"
)

func TestValidateTemplate(t *testing.T) {
	valid := []string{
		"",
		"Plain text without placeholders",
		"[{{site_name}}] {{rule_name}}: {{value}} (occurred {{ occurred_at }}, triggered {{triggered_at}})",
		"Cleared at {{cleared_at}} after {{duration}} ({{value_number}} {{unit}}, delta {{delta}})",
	}
	for _, tmpl := range valid {
		if err := ValidateTemplate(tmpl, MaxEmailBodyTemplateLen); err != nil {
			t.Errorf("ValidateTemplate(%q) unexpected error: %v", tmpl, err)
		}
	}

	invalid := []struct {
		name   string
		tmpl   string
		maxLen int
		want   string
	}{
		{"unknown var", "Value is {{valeu}}", 200, "unknown template variable"},
		{"unclosed open brace", "Temp {{value", 200, "unclosed '{{'"},
		{"stray close brace", "Temp value}}", 200, "unmatched closing '}}'"},
		{"empty braces", "Temp {{   }}", 200, "empty '{{}}'"},
		{"nested open brace", "Temp {{a {{value}}}}", 200, "malformed placeholder"},
		{"newline inside brace", "Temp {{value\n}}", 200, "malformed placeholder"},
		{"exceeds max length", strings.Repeat("a", 201), 200, "exceeds maximum length"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateTemplate(tc.tmpl, tc.maxLen)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}
}

func TestValidateTimezone(t *testing.T) {
	if got, err := ValidateTimezone(""); err != nil || got != "UTC" {
		t.Fatalf("empty timezone = (%q, %v), want (UTC, nil)", got, err)
	}
	if got, err := ValidateTimezone("Europe/Budapest"); err != nil || got != "Europe/Budapest" {
		t.Fatalf("Europe/Budapest = (%q, %v), want (Europe/Budapest, nil)", got, err)
	}
	if _, err := ValidateTimezone("Local"); err == nil {
		t.Fatal("expected Local timezone to be rejected")
	}
	if _, err := ValidateTimezone("Mars/Olympus"); err == nil {
		t.Fatal("expected unknown IANA timezone to be rejected")
	}
}

func TestRenderTemplateSingleLineAndNonRecursive(t *testing.T) {
	vars := map[string]string{
		"site_name": "Plant\r\nBcc: evil@example.com",
		"rule_name": "{{value}}", // Must not be re-expanded into value
		"value":     "99 °C",
	}
	gotSubj := RenderTemplate("[{{site_name}}] {{rule_name}}", vars, true)
	if strings.ContainsAny(gotSubj, "\r\n") {
		t.Fatalf("single-line subject must strip CR/LF, got %q", gotSubj)
	}
	if !strings.Contains(gotSubj, "{{value}}") {
		t.Fatalf("substitution must be non-recursive, got %q", gotSubj)
	}
}

func TestBuildAlarmEmailTriggerAndClearWithTimezone(t *testing.T) {
	occurred := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)  // 12:00:00 CEST in Europe/Budapest
	triggered := time.Date(2026, 7, 15, 10, 0, 45, 0, time.UTC) // 12:00:45 CEST (45s hold)
	cleared := time.Date(2026, 7, 15, 10, 12, 30, 0, time.UTC)  // 12:12:30 CEST (12m 30s from occurred)

	cfg := EmailTemplateConfig{
		SubjectTemplate:      "[{{site_name}}] {{rule_name}} = {{value}}",
		BodyTemplate:         "Device {{device_name}}\nValue: {{value}} (delta {{delta}})\nOccurred: {{occurred_at}}\nTriggered: {{triggered_at}}",
		ClearSubjectTemplate: "[OK] {{rule_name}} recovered ({{value}})",
		ClearBodyTemplate:    "Recovered at {{cleared_at}} after {{duration}}.",
		Timezone:             "Europe/Budapest",
		IncludeDetails:       false,
	}

	trigMail := BuildAlarmEmail(EmailRenderInput{
		SiteName:     "Plant North",
		DeviceName:   "Boiler PLC",
		RuleName:     "High Temp",
		RegisterName: "Outlet Temp",
		Severity:     models.AlarmSeverityCritical,
		Condition:    models.AlarmCondGT,
		Threshold:    80,
		Value:        84.5,
		Unit:         "°C",
		HoldSeconds:  45,
		IsClear:      false,
		OccurredAt:   occurred,
		TriggeredAt:  triggered,
		Template:     cfg,
	})

	if trigMail.Subject != "[Plant North] High Temp = 84.5 °C" {
		t.Fatalf("unexpected trigger subject: %q", trigMail.Subject)
	}
	for _, want := range []string{
		"Device Boiler PLC",
		"Value: 84.5 °C (delta +4.5 °C)",
		"Occurred: 2026-07-15 12:00:00 CEST",
		"Triggered: 2026-07-15 12:00:45 CEST",
	} {
		if !strings.Contains(trigMail.Body, want) {
			t.Errorf("trigger body missing %q:\n%s", want, trigMail.Body)
		}
	}
	if len(trigMail.Fields) != 0 {
		t.Errorf("expected Fields omitted when IncludeDetails=false and custom body set, got %v", trigMail.Fields)
	}

	clearMail := BuildAlarmEmail(EmailRenderInput{
		SiteName:     "Plant North",
		DeviceName:   "Boiler PLC",
		RuleName:     "High Temp",
		RegisterName: "Outlet Temp",
		Severity:     models.AlarmSeverityCritical,
		Condition:    models.AlarmCondGT,
		Threshold:    80,
		Value:        72,
		Unit:         "°C",
		HoldSeconds:  45,
		IsClear:      true,
		OccurredAt:   occurred,
		TriggeredAt:  triggered,
		ClearedAt:    &cleared,
		Template:     cfg,
	})

	if clearMail.Subject != "[OK] High Temp recovered (72 °C)" {
		t.Fatalf("unexpected clear subject: %q", clearMail.Subject)
	}
	if clearMail.Body != "Recovered at 2026-07-15 12:12:30 CEST after 12m 30s." {
		t.Fatalf("unexpected clear body: %q", clearMail.Body)
	}
	if clearMail.Color != "#059669" {
		t.Errorf("expected green accent on clear email, got %q", clearMail.Color)
	}
}

func TestBuildAlarmEmailFallbackToDefault(t *testing.T) {
	occurred := time.Date(2026, 12, 11, 21, 0, 0, 0, time.UTC)
	triggered := time.Date(2026, 12, 11, 21, 0, 30, 0, time.UTC)

	mail := BuildAlarmEmail(EmailRenderInput{
		SiteName:     "Site A",
		RuleName:     "Pump Fault",
		RegisterName: "Fault Bit",
		Severity:     models.AlarmSeverityWarning,
		Condition:    models.AlarmCondEQ,
		Threshold:    1,
		Value:        1,
		HoldSeconds:  30,
		OccurredAt:   occurred,
		TriggeredAt:  triggered,
		Template:     EmailTemplateConfig{IncludeDetails: false}, // Blank body still renders default fields!
	})

	if mail.Subject != "[WireDeck][WARNING] Site A - Pump Fault" {
		t.Fatalf("unexpected default subject: %q", mail.Subject)
	}
	if mail.Body != "" {
		t.Fatalf("expected empty body on default email, got %q", mail.Body)
	}
	foundOccurred := false
	for _, f := range mail.Fields {
		if strings.HasPrefix(f[0], "Occurred At") && strings.Contains(f[1], "2026-12-11 21:00:00 UTC") {
			foundOccurred = true
		}
	}
	if !foundOccurred {
		t.Errorf("expected Occurred At row in default fields when hold > 0, got %v", mail.Fields)
	}
}
