package engine

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/services/webview-engine/internal/models"
)

func TestProjectAlarmViewForPortalRewritesSiteIdentity(t *testing.T) {
	portalID := uuid.New()
	now := time.Now().UTC()

	raw := AlarmEventView{
		ID:           uuid.New(),
		SiteID:       uuid.New(),
		SiteName:     "DE-MUN-INTERNAL-CORE",
		RuleName:     "Boiler High Temp",
		RegisterName: "Supply Temperature",
		Severity:     models.AlarmSeverityCritical,
		State:        models.AlarmStateActive,
		TriggeredAt:  now,
	}

	proj := projectAlarmViewForPortal(raw, portalID, "North Wing HVAC", true)
	if proj.SiteID != portalID || proj.SiteName != "North Wing HVAC" {
		t.Fatalf("expected portal site identity, got id=%s name=%q", proj.SiteID, proj.SiteName)
	}
	if proj.RuleName != "Boiler High Temp" || proj.RegisterName != "Supply Temperature" {
		t.Fatalf("expected rule/register preserved, got %q / %q", proj.RuleName, proj.RegisterName)
	}
}

func TestExtractWidgetMappingIDsIncludesGraphSeries(t *testing.T) {
	primary := uuid.New()
	s1 := uuid.New()
	s2 := uuid.New()
	extra := map[string]any{
		"series": []any{
			map[string]any{"mappingId": s1.String()},
			map[string]any{"mappingId": s2.String()},
			map[string]any{"mappingId": "not-a-uuid"},
		},
	}
	got := extractWidgetMappingIDs(&primary, extra)
	if len(got) != 3 || got[0] != primary || got[1] != s1 || got[2] != s2 {
		t.Fatalf("unexpected extracted mapping IDs: %+v", got)
	}
}
