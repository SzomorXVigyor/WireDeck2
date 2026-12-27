package engine

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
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

func TestSummarizeActiveAlarmsDeduplicatesSharedEvents(t *testing.T) {
	sharedID := uuid.New()
	otherID := uuid.New()
	ack := time.Now().UTC()
	rows := []activeAlarmRow{
		{ID: sharedID, Severity: models.AlarmSeverityCritical},
		{ID: sharedID, Severity: models.AlarmSeverityCritical}, // sibling portal referencing same alarm event
		{ID: otherID, Severity: models.AlarmSeverityWarning, AcknowledgedAt: &ack},
	}
	sum := summarizeActiveAlarms(rows)
	if sum.ActiveCount != 2 || sum.ActiveCritical != 1 || sum.ActiveWarning != 1 || sum.UnacknowledgedCount != 1 {
		t.Fatalf("unexpected deduplicated summary: %+v", sum)
	}
}

func TestMergeAndPaginateAlarmViewsOffsetLimitAndDedupe(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	id1, id2, id3, id4 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	events := []AlarmEventView{
		{ID: id4, State: models.AlarmStateCleared, TriggeredAt: t0.Add(4 * time.Minute)},
		{ID: id2, State: models.AlarmStateActive, TriggeredAt: t0.Add(2 * time.Minute)},
		{ID: id1, State: models.AlarmStateActive, TriggeredAt: t0.Add(3 * time.Minute)},
		{ID: id1, State: models.AlarmStateActive, TriggeredAt: t0.Add(3 * time.Minute)}, // duplicate across sibling portals
		{ID: id3, State: models.AlarmStateActive, TriggeredAt: t0.Add(1 * time.Minute)},
	}
	// Sorted deduped order: id1 (ACTIVE +3m), id2 (ACTIVE +2m), id3 (ACTIVE +1m), id4 (CLEARED +4m)
	page := mergeAndPaginateAlarmViews(events, 1, 2)
	if len(page) != 2 || page[0].ID != id2 || page[1].ID != id3 {
		t.Fatalf("expected [id2, id3] for offset=1 limit=2, got %+v", page)
	}
	if empty := mergeAndPaginateAlarmViews(events, 10, 5); len(empty) != 0 {
		t.Fatalf("expected empty slice past end, got %d items", len(empty))
	}
}

func TestQueryPortalHistoryEmptyMappingIDsReturnsEmptyWithoutExpansion(t *testing.T) {
	// Zero-value Service has nil db/historyStore; if QueryPortalHistory tried to expand
	// empty mappingIDs via DB/historyStore it would panic or fail.
	svc := &Service{}
	pid := uuid.New()
	az := &internalclient.SiteAuthzResponse{
		SiteID:           uuid.New(),
		PortalID:         &pid,
		ScopeType:        "PORTAL",
		AllowedEndpoints: []string{"10.0.0.10/32"},
	}
	from := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)

	res, err := svc.QueryPortalHistory(context.Background(), az, nil, from, to)
	if err != nil {
		t.Fatalf("expected nil error for empty mappingIDs, got %v", err)
	}
	if res == nil || len(res.Series) != 0 {
		t.Fatalf("expected empty series response, got %+v", res)
	}
}

func TestQueryHistoryAndPortalHistoryEnforceMaxHistorySeries(t *testing.T) {
	svc := &Service{}
	ids := make([]uuid.UUID, MaxHistorySeries+1)
	for i := range ids {
		ids[i] = uuid.New()
	}
	from := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)

	if _, err := svc.QueryHistory(context.Background(), uuid.New(), ids, from, to); !api.IsValidationError(err) {
		t.Fatalf("QueryHistory: expected validation error for %d series, got %v", len(ids), err)
	}
	pid := uuid.New()
	az := &internalclient.SiteAuthzResponse{SiteID: uuid.New(), PortalID: &pid, ScopeType: "PORTAL"}
	if _, err := svc.QueryPortalHistory(context.Background(), az, ids, from, to); !api.IsValidationError(err) {
		t.Fatalf("QueryPortalHistory: expected validation error for %d series, got %v", len(ids), err)
	}
}

func TestFilterImportablePortalResources_RequiresParentEntityLinked(t *testing.T) {
	devLinked := models.Device{ID: uuid.New(), Name: "PLC-1", Host: "10.0.0.10"}
	devUnlinked := models.Device{ID: uuid.New(), Name: "PLC-2", Host: "10.0.0.11"}

	mapLinked := models.RegisterMapping{ID: uuid.New(), DeviceID: devLinked.ID, Name: "Temp1"}
	mapOnLinkedDev := models.RegisterMapping{ID: uuid.New(), DeviceID: devLinked.ID, Name: "Temp2"}
	mapOnUnlinkedDev := models.RegisterMapping{ID: uuid.New(), DeviceID: devUnlinked.ID, Name: "Temp3"}

	histLinked := models.HistoryEntry{ID: uuid.New(), RegisterMappingID: mapLinked.ID}
	histOnLinkedMap := models.HistoryEntry{ID: uuid.New(), RegisterMappingID: mapLinked.ID}
	histOnUnlinkedMap := models.HistoryEntry{ID: uuid.New(), RegisterMappingID: mapOnLinkedDev.ID}
	histOnUnlinkedDev := models.HistoryEntry{ID: uuid.New(), RegisterMappingID: mapOnUnlinkedDev.ID}

	alarmLinked := models.AlarmRule{ID: uuid.New(), RegisterMappingID: mapLinked.ID, Name: "Already"}
	alarmOnLinkedMap := models.AlarmRule{ID: uuid.New(), RegisterMappingID: mapLinked.ID, Name: "Eligible"}
	alarmOnUnlinkedMap := models.AlarmRule{ID: uuid.New(), RegisterMappingID: mapOnLinkedDev.ID, Name: "BlockedByMap"}
	alarmOnUnlinkedDev := models.AlarmRule{ID: uuid.New(), RegisterMappingID: mapOnUnlinkedDev.ID, Name: "BlockedByDev"}

	avail := &PortalAvailableResources{
		Devices:        []models.Device{devLinked, devUnlinked},
		Mappings:       []models.RegisterMapping{mapLinked, mapOnLinkedDev, mapOnUnlinkedDev},
		HistoryEntries: []models.HistoryEntry{histLinked, histOnLinkedMap, histOnUnlinkedMap, histOnUnlinkedDev},
		AlarmRules:     []models.AlarmRule{alarmLinked, alarmOnLinkedMap, alarmOnUnlinkedMap, alarmOnUnlinkedDev},
	}
	links := &portalLinkSets{
		devices:  map[uuid.UUID]struct{}{devLinked.ID: {}},
		mappings: map[uuid.UUID]struct{}{mapLinked.ID: {}},
		history:  map[uuid.UUID]struct{}{histLinked.ID: {}},
		alarms:   map[uuid.UUID]struct{}{alarmLinked.ID: {}},
	}

	out, rules := filterImportablePortalResources(avail, links)

	if len(out.Devices) != 1 || out.Devices[0].ID != devUnlinked.ID {
		t.Fatalf("expected only devUnlinked in importable devices, got %+v", out.Devices)
	}
	if len(out.Mappings) != 1 || out.Mappings[0].ID != mapOnLinkedDev.ID {
		t.Fatalf("expected only mapOnLinkedDev in importable mappings, got %+v", out.Mappings)
	}
	if len(out.HistoryEntries) != 1 || out.HistoryEntries[0].ID != histOnLinkedMap.ID {
		t.Fatalf("expected only histOnLinkedMap in importable history, got %+v", out.HistoryEntries)
	}
	if len(rules) != 1 || rules[0].ID != alarmOnLinkedMap.ID {
		t.Fatalf("expected only alarmOnLinkedMap in importable alarms, got %+v", rules)
	}
}
