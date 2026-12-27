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

func TestFilterImportablePortalResources_CascadePoolAndMultiDeviceVPNFilter(t *testing.T) {
	devBoiler := models.Device{ID: uuid.New(), Name: "Boiler PLC", Host: "172.22.2.10"}
	devChiller := models.Device{ID: uuid.New(), Name: "Chiller PLC", Host: "172.22.2.11"}
	// Unattached device's mapping is NOT in avail.Mappings (filtered by allowedEndpoints).
	offEndpointMapID := uuid.New()

	mapSupply := models.RegisterMapping{ID: uuid.New(), DeviceID: devBoiler.ID, Name: "Supply Temp"}
	mapReturn := models.RegisterMapping{ID: uuid.New(), DeviceID: devBoiler.ID, Name: "Return Temp"}
	mapFlow := models.RegisterMapping{ID: uuid.New(), DeviceID: devChiller.ID, Name: "Chiller Flow"}

	histLinked := models.HistoryEntry{ID: uuid.New(), RegisterMappingID: mapSupply.ID}
	histChiller := models.HistoryEntry{ID: uuid.New(), RegisterMappingID: mapFlow.ID}

	alarmLinked := models.AlarmRule{ID: uuid.New(), RegisterMappingID: mapSupply.ID, Name: "Already"}
	alarmChiller := models.AlarmRule{ID: uuid.New(), RegisterMappingID: mapFlow.ID, Name: "Low Flow"}

	dashLinked := models.Dashboard{
		ID:   uuid.New(),
		Name: "Already Linked",
		Widgets: []models.Widget{
			{ID: uuid.New(), RegisterMappingID: &mapSupply.ID, WidgetType: "display"},
		},
	}
	// Multi-device dashboard where BOTH devices are on attached VPN endpoints -> ELIGIBLE even if Chiller PLC isn't linked yet!
	dashMultiDeviceEligible := models.Dashboard{
		ID:   uuid.New(),
		Name: "HVAC Combined",
		Widgets: []models.Widget{
			{ID: uuid.New(), RegisterMappingID: &mapSupply.ID, WidgetType: "display"},
			{ID: uuid.New(), RegisterMappingID: &mapFlow.ID, WidgetType: "display"},
		},
	}
	// Multi-device dashboard referencing one register on a device NOT attached to this sub-site -> HIDDEN!
	dashOffEndpointTile := models.Dashboard{
		ID:   uuid.New(),
		Name: "Full Site Executive",
		Widgets: []models.Widget{
			{ID: uuid.New(), RegisterMappingID: &mapSupply.ID, WidgetType: "display"},
			{ID: uuid.New(), RegisterMappingID: &offEndpointMapID, WidgetType: "display"},
		},
	}
	// Multi-series graph dashboard referencing one register on an unattached device -> HIDDEN!
	dashOffEndpointGraph := models.Dashboard{
		ID:   uuid.New(),
		Name: "Cross-Tenant Graph",
		Widgets: []models.Widget{
			{
				ID:         uuid.New(),
				WidgetType: "graph",
				Extra: map[string]any{
					"series": []any{
						map[string]any{"registerMappingId": mapSupply.ID.String()},
						map[string]any{"registerMappingId": offEndpointMapID.String()},
					},
				},
			},
		},
	}

	avail := &PortalAvailableResources{
		Devices:        []models.Device{devBoiler, devChiller},
		Mappings:       []models.RegisterMapping{mapSupply, mapReturn, mapFlow},
		Dashboards:     []models.Dashboard{dashLinked, dashMultiDeviceEligible, dashOffEndpointTile, dashOffEndpointGraph},
		HistoryEntries: []models.HistoryEntry{histLinked, histChiller},
		AlarmRules:     []models.AlarmRule{alarmLinked, alarmChiller},
	}
	links := &portalLinkSets{
		devices:    map[uuid.UUID]struct{}{devBoiler.ID: {}},
		mappings:   map[uuid.UUID]struct{}{mapSupply.ID: {}},
		dashboards: map[uuid.UUID]struct{}{dashLinked.ID: {}},
		history:    map[uuid.UUID]struct{}{histLinked.ID: {}},
		alarms:     map[uuid.UUID]struct{}{alarmLinked.ID: {}},
	}

	out, rules, mapDev := filterImportablePortalResources(avail, links)

	if len(out.Devices) != 1 || out.Devices[0].ID != devChiller.ID {
		t.Fatalf("expected only devChiller in importable devices, got %+v", out.Devices)
	}
	if len(out.Mappings) != 2 {
		t.Fatalf("expected 2 unlinked mappings (mapReturn, mapFlow), got %+v", out.Mappings)
	}
	if len(out.Dashboards) != 1 || out.Dashboards[0].ID != dashMultiDeviceEligible.ID || len(out.Dashboards[0].RegisterMappingIDs) != 2 {
		t.Fatalf("expected only dashMultiDeviceEligible with 2 refs, got %+v", out.Dashboards)
	}
	if len(out.HistoryEntries) != 1 || out.HistoryEntries[0].ID != histChiller.ID || out.HistoryEntries[0].DeviceID != devChiller.ID {
		t.Fatalf("expected histChiller with DeviceID=devChiller, got %+v", out.HistoryEntries)
	}
	if len(rules) != 1 || rules[0].ID != alarmChiller.ID || mapDev[rules[0].RegisterMappingID] != devChiller.ID {
		t.Fatalf("expected alarmChiller mapped to devChiller, got %+v", rules)
	}

	// Cascade resolution: selecting dashMultiDeviceEligible cascades mapFlow + devChiller (and skips already-linked mapSupply + devBoiler)
	batch, err := resolvePortalImportCascade(avail, links, PortalImportInput{
		DashboardIDs: []uuid.UUID{dashMultiDeviceEligible.ID},
	})
	if err != nil {
		t.Fatalf("unexpected cascade error: %v", err)
	}
	if len(batch.dashIDs) != 1 || batch.dashIDs[0] != dashMultiDeviceEligible.ID {
		t.Fatalf("expected 1 cascaded dashboard, got %+v", batch.dashIDs)
	}
	if len(batch.mapIDs) != 1 || batch.mapIDs[0] != mapFlow.ID {
		t.Fatalf("expected only unlinked mapFlow cascaded, got %+v", batch.mapIDs)
	}
	if len(batch.devIDs) != 1 || batch.devIDs[0] != devChiller.ID {
		t.Fatalf("expected only unlinked devChiller cascaded, got %+v", batch.devIDs)
	}

	// Off-endpoint dashboard must be rejected by cascade resolver even if requested directly
	if _, err := resolvePortalImportCascade(avail, links, PortalImportInput{
		DashboardIDs: []uuid.UUID{dashOffEndpointTile.ID},
	}); !api.IsValidationError(err) {
		t.Fatalf("expected validation error for off-endpoint dashboard, got %v", err)
	}
}

func TestFilterDashboardWidgetsToLinkedMappings(t *testing.T) {
	allowedID := uuid.New()
	blockedID := uuid.New()
	allowed := map[uuid.UUID]struct{}{allowedID: {}}

	dash := models.Dashboard{
		ID:   uuid.New(),
		Name: "Plant",
		Widgets: []models.Widget{
			{ID: uuid.New(), Name: "Allowed Tile", WidgetType: "display", RegisterMappingID: &allowedID},
			{ID: uuid.New(), Name: "Blocked Tile", WidgetType: "display", RegisterMappingID: &blockedID},
			{
				ID:         uuid.New(),
				Name:       "Mixed Graph",
				WidgetType: "graph",
				Extra: map[string]any{
					"series": []any{
						map[string]any{"registerMappingId": allowedID.String()},
						map[string]any{"registerMappingId": blockedID.String()},
					},
				},
			},
			{
				ID:         uuid.New(),
				Name:       "Blocked Graph",
				WidgetType: "graph",
				Extra: map[string]any{
					"series": []any{
						map[string]any{"registerMappingId": blockedID.String()},
					},
				},
			},
		},
	}

	filtered := filterDashboardWidgetsToLinkedMappings(dash, allowed)
	if len(filtered.Widgets) != 2 {
		t.Fatalf("expected 2 kept widgets, got %d: %+v", len(filtered.Widgets), filtered.Widgets)
	}
	if filtered.Widgets[0].Name != "Allowed Tile" || filtered.Widgets[1].Name != "Mixed Graph" {
		t.Fatalf("unexpected widgets kept: %+v", filtered.Widgets)
	}
	series := filtered.Widgets[1].Extra["series"].([]any)
	if len(series) != 1 {
		t.Fatalf("expected mixed graph to keep only 1 allowed series, got %d", len(series))
	}
}

func TestFilterDashboardWidgetsDropsHiddenRegisterReferences(t *testing.T) {
	linked, hidden := uuid.New(), uuid.New()
	series := func(ids ...uuid.UUID) map[string]any {
		list := make([]any, len(ids))
		for i, id := range ids {
			list[i] = map[string]any{"registerMappingId": id.String()}
		}
		return map[string]any{"series": list}
	}
	dash := models.Dashboard{Widgets: []models.Widget{
		{Name: "Tile turned into a graph", WidgetType: "graph", RegisterMappingID: &hidden, Extra: series(linked)},
		{Name: "Graph turned into a tile", WidgetType: "display", RegisterMappingID: &linked, Extra: series(hidden)},
		{Name: "Hidden tile", WidgetType: "display", RegisterMappingID: &hidden},
	}}

	// Everything a sub-site may read is derived from these references.
	got := filterDashboardWidgetsToLinkedMappings(dash, map[uuid.UUID]struct{}{linked: {}})
	if ids := dashboardReferencedMappingIDs(got); len(got.Widgets) != 2 || len(ids) != 1 || ids[0] != linked {
		t.Fatalf("expected 2 tiles referencing only the linked register, got %d tiles, refs %v", len(got.Widgets), ids)
	}
	if dash.Widgets[0].RegisterMappingID == nil || dash.Widgets[1].Extra["series"] == nil {
		t.Fatal("filter must not modify the parent dashboard")
	}

	// No VPN endpoints attached means nothing is linked, so nothing may be shown.
	if none := filterDashboardWidgetsToLinkedMappings(dash, nil); len(none.Widgets) != 0 {
		t.Fatalf("expected no tiles without linked registers, got %+v", none.Widgets)
	}
}
