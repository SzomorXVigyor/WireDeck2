package engine

import (
	"testing"

	"wiredeck/pkg/api"
	"wiredeck/services/webview-engine/internal/models"
)

func TestValidateWidgetConfig_MultiState(t *testing.T) {
	validStates := []any{
		map[string]any{"value": float64(0), "text": "Stopped", "color": "#64748b"},
		map[string]any{"value": float64(1), "text": "Running", "color": "emerald"},
		map[string]any{"value": float64(2), "text": "Fault", "color": "tile_accent"},
	}

	for _, wt := range []string{"multistate_display", "multistate_selector"} {
		w := &models.Widget{
			Name:       "Pump Mode",
			WidgetType: wt,
			Extra:      map[string]any{"states": validStates},
		}
		if err := validateWidgetConfig(w); err != nil {
			t.Fatalf("expected valid %s widget, got err: %v", wt, err)
		}
	}

	// Up to 10 states allowed, 11 rejected.
	tenStates := make([]any, 10)
	for i := range 10 {
		tenStates[i] = map[string]any{"value": float64(i), "text": "State", "color": "#0ea5e9"}
	}
	if err := validateWidgetConfig(&models.Widget{
		Name:       "Ten States",
		WidgetType: "multistate_selector",
		Extra:      map[string]any{"states": tenStates},
	}); err != nil {
		t.Fatalf("expected 10 states to be valid, got: %v", err)
	}

	elevenStates := append(append([]any{}, tenStates...), map[string]any{"value": float64(10), "text": "Extra", "color": "#0ea5e9"})
	if err := validateWidgetConfig(&models.Widget{
		Name:       "Eleven States",
		WidgetType: "multistate_selector",
		Extra:      map[string]any{"states": elevenStates},
	}); err == nil {
		t.Fatal("expected 11 states to be rejected")
	}

	// Empty states rejected.
	if err := validateWidgetConfig(&models.Widget{
		Name:       "Empty",
		WidgetType: "multistate_display",
		Extra:      map[string]any{"states": []any{}},
	}); err == nil {
		t.Fatal("expected empty states to be rejected")
	}

	// Duplicate register values rejected.
	if err := validateWidgetConfig(&models.Widget{
		Name:       "Duplicate",
		WidgetType: "multistate_display",
		Extra: map[string]any{
			"states": []any{
				map[string]any{"value": float64(1), "text": "One", "color": "#10b981"},
				map[string]any{"value": float64(1), "text": "Also One", "color": "#f43f5e"},
			},
		},
	}); err == nil {
		t.Fatal("expected duplicate state values to be rejected")
	}

	// Blank text rejected.
	if err := validateWidgetConfig(&models.Widget{
		Name:       "BlankText",
		WidgetType: "multistate_selector",
		Extra: map[string]any{
			"states": []any{
				map[string]any{"value": float64(0), "text": "   ", "color": "#10b981"},
			},
		},
	}); err == nil {
		t.Fatal("expected blank state text to be rejected")
	}

	// Invalid color rejected.
	if err := validateWidgetConfig(&models.Widget{
		Name:       "BadColor",
		WidgetType: "multistate_display",
		Extra: map[string]any{
			"states": []any{
				map[string]any{"value": float64(0), "text": "Idle", "color": "javascript:alert(1)"},
			},
		},
	}); err == nil {
		t.Fatal("expected invalid state color to be rejected")
	}
}

func TestValidateWidgetConfig_UnknownType(t *testing.T) {
	err := validateWidgetConfig(&models.Widget{Name: "Boiler", WidgetType: "gauge"})
	if !api.IsValidationError(err) {
		t.Fatalf("expected validation error for unknown tile type, got %v", err)
	}
}
