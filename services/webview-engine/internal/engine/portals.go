package engine

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/webview-engine/internal/models"
)

type PortalAvailableResources struct {
	Devices        []models.Device
	Mappings       []models.RegisterMapping
	Dashboards     []models.Dashboard
	HistoryEntries []models.HistoryEntry
	AlarmRules     []models.AlarmRule
}

type ImportableMappingItem struct {
	models.RegisterMapping
	DeviceName string
	DeviceHost string
}

type ImportableDashboardItem struct {
	models.Dashboard
	WidgetCount        int
	RegisterMappingIDs []uuid.UUID
}

type ImportableHistoryItem struct {
	models.HistoryEntry
	DeviceID     uuid.UUID
	RegisterName string
	DeviceName   string
	DeviceHost   string
}

type ImportableAlarmItem struct {
	AlarmRuleView
	DeviceID uuid.UUID `json:"deviceId"`
}

type PortalImportableResources struct {
	Devices        []models.Device
	Mappings       []ImportableMappingItem
	Dashboards     []ImportableDashboardItem
	HistoryEntries []ImportableHistoryItem
	AlarmRules     []ImportableAlarmItem
}

type PortalImportInput struct {
	DeviceIDs          []uuid.UUID
	RegisterMappingIDs []uuid.UUID
	DashboardIDs       []uuid.UUID
	HistoryEntryIDs    []uuid.UUID
	AlarmRuleIDs       []uuid.UUID
}

type PortalImportResult struct {
	ImportedDevices        int `json:"importedDevices"`
	ImportedMappings       int `json:"importedMappings"`
	ImportedDashboards     int `json:"importedDashboards"`
	ImportedHistoryEntries int `json:"importedHistoryEntries"`
	ImportedAlarmRules     int `json:"importedAlarmRules"`
}

type PortalWebviewConfig struct {
	Dashboards []models.Dashboard
}

type portalLinkSets struct {
	devices    map[uuid.UUID]struct{}
	mappings   map[uuid.UUID]struct{}
	dashboards map[uuid.UUID]struct{}
	history    map[uuid.UUID]struct{}
	alarms     map[uuid.UUID]struct{}
}

func (s *Service) loadPortalLinkSets(ctx context.Context, siteID, portalID uuid.UUID) (*portalLinkSets, error) {
	out := &portalLinkSets{
		devices:    make(map[uuid.UUID]struct{}),
		mappings:   make(map[uuid.UUID]struct{}),
		dashboards: make(map[uuid.UUID]struct{}),
		history:    make(map[uuid.UUID]struct{}),
		alarms:     make(map[uuid.UUID]struct{}),
	}
	var devLinks []models.PortalDeviceLink
	if err := s.db.NewSelect().Model(&devLinks).Where("portal_id = ? AND site_id = ?", portalID, siteID).Scan(ctx); err != nil {
		return nil, err
	}
	for _, l := range devLinks {
		out.devices[l.DeviceID] = struct{}{}
	}

	var mapLinks []models.PortalMappingLink
	if err := s.db.NewSelect().Model(&mapLinks).Where("portal_id = ? AND site_id = ?", portalID, siteID).Scan(ctx); err != nil {
		return nil, err
	}
	for _, l := range mapLinks {
		out.mappings[l.RegisterMappingID] = struct{}{}
	}

	var dashLinks []models.PortalDashboardLink
	if err := s.db.NewSelect().Model(&dashLinks).Where("portal_id = ? AND site_id = ?", portalID, siteID).Scan(ctx); err != nil {
		return nil, err
	}
	for _, l := range dashLinks {
		out.dashboards[l.DashboardID] = struct{}{}
	}

	var histLinks []models.PortalHistoryLink
	if err := s.db.NewSelect().Model(&histLinks).Where("portal_id = ? AND site_id = ?", portalID, siteID).Scan(ctx); err != nil {
		return nil, err
	}
	for _, l := range histLinks {
		out.history[l.HistoryEntryID] = struct{}{}
	}

	var alarmLinks []models.PortalAlarmLink
	if err := s.db.NewSelect().Model(&alarmLinks).Where("portal_id = ? AND site_id = ?", portalID, siteID).Scan(ctx); err != nil {
		return nil, err
	}
	for _, l := range alarmLinks {
		out.alarms[l.AlarmRuleID] = struct{}{}
	}
	return out, nil
}

// endpointDevices returns parent-site devices whose host falls inside allowedEndpoints.
func (s *Service) endpointDevices(ctx context.Context, siteID uuid.UUID, allowedEndpoints []string) ([]models.Device, map[uuid.UUID]models.Device, error) {
	if len(allowedEndpoints) == 0 {
		return []models.Device{}, map[uuid.UUID]models.Device{}, nil
	}
	var all []models.Device
	if err := s.db.NewSelect().Model(&all).Where("site_id = ?", siteID).Order("name ASC").Scan(ctx); err != nil {
		return nil, nil, err
	}
	filtered := make([]models.Device, 0, len(all))
	byID := make(map[uuid.UUID]models.Device, len(all))
	for _, d := range all {
		if wireguard.ContainsHost(d.Host, allowedEndpoints) {
			filtered = append(filtered, d)
			byID[d.ID] = d
		}
	}
	return filtered, byID, nil
}

// ListPortalAvailableResources returns all parent-site devices, register mappings, dashboards,
// history entries, and alarm rules eligible by the portal's attached VPN endpoints (importable pool).
func (s *Service) ListPortalAvailableResources(ctx context.Context, siteID uuid.UUID, allowedEndpoints []string) (*PortalAvailableResources, error) {
	devs, devMap, err := s.endpointDevices(ctx, siteID, allowedEndpoints)
	if err != nil {
		return nil, err
	}

	if len(devs) == 0 {
		return &PortalAvailableResources{
			Devices:        []models.Device{},
			Mappings:       []models.RegisterMapping{},
			Dashboards:     []models.Dashboard{},
			HistoryEntries: []models.HistoryEntry{},
			AlarmRules:     []models.AlarmRule{},
		}, nil
	}

	var parentDashboards []models.Dashboard
	if err := s.db.NewSelect().Model(&parentDashboards).
		Relation("Widgets", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.Order("sort_order ASC", "created_at ASC")
		}).
		Where("db.site_id = ? AND db.portal_id IS NULL", siteID).
		Order("db.sort_order ASC", "db.created_at ASC").
		Scan(ctx); err != nil {
		return nil, err
	}
	if parentDashboards == nil {
		parentDashboards = []models.Dashboard{}
	}

	devIDs := make([]uuid.UUID, len(devs))
	for i, d := range devs {
		devIDs[i] = d.ID
	}

	var mappings []models.RegisterMapping
	if err := s.db.NewSelect().Model(&mappings).
		Where("site_id = ? AND device_id IN (?)", siteID, bun.List(devIDs)).
		Order("name ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	mapIDs := make([]uuid.UUID, 0, len(mappings))
	for _, m := range mappings {
		if _, ok := devMap[m.DeviceID]; ok {
			mapIDs = append(mapIDs, m.ID)
		}
	}

	var hist []models.HistoryEntry
	var rules []models.AlarmRule
	if len(mapIDs) > 0 {
		if err := s.db.NewSelect().Model(&hist).
			Where("site_id = ? AND register_mapping_id IN (?)", siteID, bun.List(mapIDs)).
			Order("created_at ASC").
			Scan(ctx); err != nil {
			return nil, err
		}
		if err := s.db.NewSelect().Model(&rules).
			Where("site_id = ? AND register_mapping_id IN (?)", siteID, bun.List(mapIDs)).
			Order("name ASC").
			Scan(ctx); err != nil {
			return nil, err
		}
	}
	if hist == nil {
		hist = []models.HistoryEntry{}
	}
	if rules == nil {
		rules = []models.AlarmRule{}
	}

	return &PortalAvailableResources{
		Devices:        devs,
		Mappings:       mappings,
		Dashboards:     parentDashboards,
		HistoryEntries: hist,
		AlarmRules:     rules,
	}, nil
}

// ListPortalLinkedResources returns ONLY resources explicitly linked to portalID AND still inside allowedEndpoints.
func (s *Service) ListPortalLinkedResources(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string) (*PortalAvailableResources, error) {
	avail, err := s.ListPortalAvailableResources(ctx, siteID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	links, err := s.loadPortalLinkSets(ctx, siteID, portalID)
	if err != nil {
		return nil, err
	}

	out := &PortalAvailableResources{
		Devices:        make([]models.Device, 0, len(links.devices)),
		Mappings:       make([]models.RegisterMapping, 0, len(links.mappings)),
		HistoryEntries: make([]models.HistoryEntry, 0, len(links.history)),
		AlarmRules:     make([]models.AlarmRule, 0, len(links.alarms)),
	}
	for _, d := range avail.Devices {
		if _, ok := links.devices[d.ID]; ok {
			out.Devices = append(out.Devices, d)
		}
	}
	for _, m := range avail.Mappings {
		if _, ok := links.mappings[m.ID]; ok {
			out.Mappings = append(out.Mappings, m)
		}
	}
	for _, h := range avail.HistoryEntries {
		if _, ok := links.history[h.ID]; ok {
			out.HistoryEntries = append(out.HistoryEntries, h)
		}
	}
	for _, r := range avail.AlarmRules {
		if _, ok := links.alarms[r.ID]; ok {
			out.AlarmRules = append(out.AlarmRules, r)
		}
	}
	return out, nil
}

// dashboardReferencedMappingIDs returns all unique register_mapping_ids referenced by d's widgets and graph series.
func dashboardReferencedMappingIDs(d models.Dashboard) []uuid.UUID {
	var all []uuid.UUID
	for _, w := range d.Widgets {
		all = append(all, extractWidgetMappingIDs(w.RegisterMappingID, w.Extra)...)
	}
	return uniqueUUIDs(all)
}

// dashboardRefsSatisfied reports whether every register mapping referenced by d's widgets
// is present in allowedMappings.
func dashboardRefsSatisfied(d models.Dashboard, allowedMappings map[uuid.UUID]struct{}) bool {
	for _, mid := range dashboardReferencedMappingIDs(d) {
		if _, ok := allowedMappings[mid]; !ok {
			return false
		}
	}
	return true
}

// filterDashboardWidgetsToLinkedMappings returns a copy of d whose widgets (and multi-series graph
// series) are restricted strictly to register mappings present in allowedMappings.
func filterDashboardWidgetsToLinkedMappings(d models.Dashboard, allowedMappings map[uuid.UUID]struct{}) models.Dashboard {
	kept := make([]models.Widget, 0, len(d.Widgets))
	for _, w := range d.Widgets {
		if w.WidgetType == "graph" {
			rawSeries, ok := w.Extra["series"].([]any)
			if !ok {
				if w.RegisterMappingID != nil && *w.RegisterMappingID != uuid.Nil {
					if _, ok := allowedMappings[*w.RegisterMappingID]; !ok {
						continue
					}
				}
				kept = append(kept, w)
				continue
			}
			filteredSeries := make([]any, 0, len(rawSeries))
			for _, item := range rawSeries {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				rawID, _ := m["registerMappingId"].(string)
				if strings.TrimSpace(rawID) == "" {
					rawID, _ = m["mappingId"].(string)
				}
				parsed, err := uuid.Parse(strings.TrimSpace(rawID))
				if err != nil {
					continue
				}
				if _, ok := allowedMappings[parsed]; ok {
					filteredSeries = append(filteredSeries, item)
				}
			}
			if len(filteredSeries) == 0 {
				continue
			}
			clonedExtra := make(map[string]any, len(w.Extra))
			for k, v := range w.Extra {
				clonedExtra[k] = v
			}
			clonedExtra["series"] = filteredSeries
			w.Extra = clonedExtra
			kept = append(kept, w)
			continue
		}

		if w.RegisterMappingID != nil && *w.RegisterMappingID != uuid.Nil {
			if _, ok := allowedMappings[*w.RegisterMappingID]; !ok {
				continue
			}
		}
		kept = append(kept, w)
	}
	d.Widgets = kept
	return d
}

// filterImportablePortalResources returns all parent-site resources eligible by this sub-site's
// attached VPN endpoints that are NOT yet linked to the portal (ready for cascade import):
//   - Devices: eligible parent devices not yet linked
//   - Mappings: eligible parent mappings not yet linked (even if their device is not linked yet)
//   - Dashboards: parent dashboards not yet linked whose widgets ONLY reference registers belonging
//     to devices on this sub-site's attached VPN endpoints (multi-device dashboards with any device
//     outside allowedEndpoints are excluded)
//   - HistoryEntries / AlarmRules: eligible parent entries/rules not yet linked
func filterImportablePortalResources(avail *PortalAvailableResources, links *portalLinkSets) (*PortalImportableResources, []models.AlarmRule, map[uuid.UUID]uuid.UUID) {
	devByID := make(map[uuid.UUID]models.Device, len(avail.Devices))
	for _, d := range avail.Devices {
		devByID[d.ID] = d
	}
	mapByID := make(map[uuid.UUID]models.RegisterMapping, len(avail.Mappings))
	eligibleMappings := make(map[uuid.UUID]struct{}, len(avail.Mappings))
	mapDeviceByID := make(map[uuid.UUID]uuid.UUID, len(avail.Mappings))
	for _, m := range avail.Mappings {
		mapByID[m.ID] = m
		eligibleMappings[m.ID] = struct{}{}
		mapDeviceByID[m.ID] = m.DeviceID
	}

	out := &PortalImportableResources{
		Devices:        []models.Device{},
		Mappings:       []ImportableMappingItem{},
		Dashboards:     []ImportableDashboardItem{},
		HistoryEntries: []ImportableHistoryItem{},
		AlarmRules:     []ImportableAlarmItem{},
	}

	for _, d := range avail.Devices {
		if _, already := links.devices[d.ID]; !already {
			out.Devices = append(out.Devices, d)
		}
	}
	for _, m := range avail.Mappings {
		if _, already := links.mappings[m.ID]; already {
			continue
		}
		d := devByID[m.DeviceID]
		out.Mappings = append(out.Mappings, ImportableMappingItem{
			RegisterMapping: m,
			DeviceName:      d.Name,
			DeviceHost:      d.Host,
		})
	}
	for _, dash := range avail.Dashboards {
		if _, already := links.dashboards[dash.ID]; already {
			continue
		}
		if !dashboardRefsSatisfied(dash, eligibleMappings) {
			continue
		}
		refIDs := dashboardReferencedMappingIDs(dash)
		if refIDs == nil {
			refIDs = []uuid.UUID{}
		}
		out.Dashboards = append(out.Dashboards, ImportableDashboardItem{
			Dashboard:          dash,
			WidgetCount:        len(dash.Widgets),
			RegisterMappingIDs: refIDs,
		})
	}
	for _, h := range avail.HistoryEntries {
		if _, already := links.history[h.ID]; already {
			continue
		}
		m, ok := mapByID[h.RegisterMappingID]
		if !ok {
			continue
		}
		d := devByID[m.DeviceID]
		out.HistoryEntries = append(out.HistoryEntries, ImportableHistoryItem{
			HistoryEntry: h,
			DeviceID:     m.DeviceID,
			RegisterName: m.Name,
			DeviceName:   d.Name,
			DeviceHost:   d.Host,
		})
	}

	var unlinkedRules []models.AlarmRule
	for _, r := range avail.AlarmRules {
		if _, already := links.alarms[r.ID]; already {
			continue
		}
		if _, ok := mapByID[r.RegisterMappingID]; !ok {
			continue
		}
		unlinkedRules = append(unlinkedRules, r)
	}
	return out, unlinkedRules, mapDeviceByID
}

// ListPortalImportableResources returns parent-site resources eligible by VPN endpoints that are NOT yet linked to portalID.
func (s *Service) ListPortalImportableResources(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string) (*PortalImportableResources, error) {
	avail, err := s.ListPortalAvailableResources(ctx, siteID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	links, err := s.loadPortalLinkSets(ctx, siteID, portalID)
	if err != nil {
		return nil, err
	}

	out, unlinkedRules, mapDeviceByID := filterImportablePortalResources(avail, links)
	if len(unlinkedRules) > 0 {
		views, err := s.enrichAlarmRules(ctx, siteID, unlinkedRules)
		if err != nil {
			return nil, err
		}
		out.AlarmRules = make([]ImportableAlarmItem, len(views))
		for i, v := range views {
			out.AlarmRules[i] = ImportableAlarmItem{
				AlarmRuleView: v,
				DeviceID:      mapDeviceByID[v.RegisterMappingID],
			}
		}
	}
	return out, nil
}

type resolvedPortalImportBatch struct {
	devIDs  []uuid.UUID
	mapIDs  []uuid.UUID
	dashIDs []uuid.UUID
	histIDs []uuid.UUID
	ruleIDs []uuid.UUID
}

// resolvePortalImportCascade validates that every requested ID is eligible within allowedEndpoints
// (including that every device referenced by a multi-device dashboard is inside allowedEndpoints),
// expands required upstream dependencies (dashboard/history/alarm -> registers -> devices),
// and omits IDs already linked to the portal.
func resolvePortalImportCascade(avail *PortalAvailableResources, links *portalLinkSets, in PortalImportInput) (*resolvedPortalImportBatch, error) {
	devByID := make(map[uuid.UUID]models.Device, len(avail.Devices))
	for _, d := range avail.Devices {
		devByID[d.ID] = d
	}
	mapByID := make(map[uuid.UUID]models.RegisterMapping, len(avail.Mappings))
	eligibleMappings := make(map[uuid.UUID]struct{}, len(avail.Mappings))
	for _, m := range avail.Mappings {
		mapByID[m.ID] = m
		eligibleMappings[m.ID] = struct{}{}
	}
	dashByID := make(map[uuid.UUID]models.Dashboard, len(avail.Dashboards))
	for _, dash := range avail.Dashboards {
		dashByID[dash.ID] = dash
	}
	histByID := make(map[uuid.UUID]models.HistoryEntry, len(avail.HistoryEntries))
	for _, h := range avail.HistoryEntries {
		histByID[h.ID] = h
	}
	ruleByID := make(map[uuid.UUID]models.AlarmRule, len(avail.AlarmRules))
	for _, r := range avail.AlarmRules {
		ruleByID[r.ID] = r
	}

	devSet := make(map[uuid.UUID]struct{})
	mapSet := make(map[uuid.UUID]struct{})
	dashSet := make(map[uuid.UUID]struct{})
	histSet := make(map[uuid.UUID]struct{})
	ruleSet := make(map[uuid.UUID]struct{})

	batch := &resolvedPortalImportBatch{}

	addDevice := func(id uuid.UUID) {
		if _, already := links.devices[id]; already {
			return
		}
		if _, dup := devSet[id]; dup {
			return
		}
		devSet[id] = struct{}{}
		batch.devIDs = append(batch.devIDs, id)
	}
	addMapping := func(m models.RegisterMapping) {
		addDevice(m.DeviceID)
		if _, already := links.mappings[m.ID]; already {
			return
		}
		if _, dup := mapSet[m.ID]; dup {
			return
		}
		mapSet[m.ID] = struct{}{}
		batch.mapIDs = append(batch.mapIDs, m.ID)
	}

	for _, id := range in.DeviceIDs {
		if _, ok := devByID[id]; !ok {
			return nil, api.ValidationErrorf("device %s is not eligible for import on this sub-site", id)
		}
		addDevice(id)
	}
	for _, id := range in.RegisterMappingIDs {
		m, ok := mapByID[id]
		if !ok {
			return nil, api.ValidationErrorf("register mapping %s is not eligible for import on this sub-site", id)
		}
		addMapping(m)
	}
	for _, id := range in.DashboardIDs {
		dash, ok := dashByID[id]
		if !ok {
			return nil, api.ValidationErrorf("dashboard %s does not exist on the parent site", id)
		}
		if !dashboardRefsSatisfied(dash, eligibleMappings) {
			return nil, api.ValidationErrorf("dashboard %q references registers on devices not attached to this sub-site", dash.Name)
		}
		for _, mid := range dashboardReferencedMappingIDs(dash) {
			if m, ok := mapByID[mid]; ok {
				addMapping(m)
			}
		}
		if _, already := links.dashboards[id]; !already {
			if _, dup := dashSet[id]; !dup {
				dashSet[id] = struct{}{}
				batch.dashIDs = append(batch.dashIDs, id)
			}
		}
	}
	for _, id := range in.HistoryEntryIDs {
		h, ok := histByID[id]
		if !ok {
			return nil, api.ValidationErrorf("history entry %s is not eligible for import on this sub-site", id)
		}
		if m, ok := mapByID[h.RegisterMappingID]; ok {
			addMapping(m)
		}
		if _, already := links.history[id]; !already {
			if _, dup := histSet[id]; !dup {
				histSet[id] = struct{}{}
				batch.histIDs = append(batch.histIDs, id)
			}
		}
	}
	for _, id := range in.AlarmRuleIDs {
		r, ok := ruleByID[id]
		if !ok {
			return nil, api.ValidationErrorf("alarm rule %s is not eligible for import on this sub-site", id)
		}
		if m, ok := mapByID[r.RegisterMappingID]; ok {
			addMapping(m)
		}
		if _, already := links.alarms[id]; !already {
			if _, dup := ruleSet[id]; !dup {
				ruleSet[id] = struct{}{}
				batch.ruleIDs = append(batch.ruleIDs, id)
			}
		}
	}

	return batch, nil
}

// ImportPortalResources links selected parent-site resources (and cascades any missing upstream
// devices/registers) into portalID after validating every referenced device is inside allowedEndpoints.
func (s *Service) ImportPortalResources(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, in PortalImportInput) (*PortalImportResult, error) {
	if len(in.DeviceIDs) == 0 && len(in.RegisterMappingIDs) == 0 && len(in.DashboardIDs) == 0 && len(in.HistoryEntryIDs) == 0 && len(in.AlarmRuleIDs) == 0 {
		return &PortalImportResult{}, nil
	}
	if len(allowedEndpoints) == 0 {
		return nil, api.NewValidationError("attach at least one VPN endpoint to this sub-site before importing resources")
	}

	avail, err := s.ListPortalAvailableResources(ctx, siteID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	links, err := s.loadPortalLinkSets(ctx, siteID, portalID)
	if err != nil {
		return nil, err
	}

	batch, err := resolvePortalImportCascade(avail, links, in)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if len(batch.devIDs) > 0 {
			rows := make([]models.PortalDeviceLink, 0, len(batch.devIDs))
			for _, id := range batch.devIDs {
				rows = append(rows, models.PortalDeviceLink{PortalID: portalID, SiteID: siteID, DeviceID: id, CreatedAt: now})
			}
			if _, err := tx.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
				return err
			}
		}
		if len(batch.mapIDs) > 0 {
			rows := make([]models.PortalMappingLink, 0, len(batch.mapIDs))
			for _, id := range batch.mapIDs {
				rows = append(rows, models.PortalMappingLink{PortalID: portalID, SiteID: siteID, RegisterMappingID: id, CreatedAt: now})
			}
			if _, err := tx.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
				return err
			}
		}
		if len(batch.dashIDs) > 0 {
			existingCnt, err := tx.NewSelect().Model((*models.PortalDashboardLink)(nil)).
				Where("portal_id = ? AND site_id = ?", portalID, siteID).
				Count(ctx)
			if err != nil {
				return err
			}
			hasDefault, err := tx.NewSelect().Model((*models.PortalDashboardLink)(nil)).
				Where("portal_id = ? AND site_id = ? AND is_default = TRUE", portalID, siteID).
				Exists(ctx)
			if err != nil {
				return err
			}
			rows := make([]models.PortalDashboardLink, 0, len(batch.dashIDs))
			for i, id := range batch.dashIDs {
				isDef := !hasDefault && i == 0
				rows = append(rows, models.PortalDashboardLink{
					PortalID:    portalID,
					SiteID:      siteID,
					DashboardID: id,
					SortOrder:   int(existingCnt) + i,
					IsDefault:   isDef,
					CreatedAt:   now,
				})
			}
			if _, err := tx.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
				return err
			}
		}
		if len(batch.histIDs) > 0 {
			rows := make([]models.PortalHistoryLink, 0, len(batch.histIDs))
			for _, id := range batch.histIDs {
				rows = append(rows, models.PortalHistoryLink{PortalID: portalID, SiteID: siteID, HistoryEntryID: id, CreatedAt: now})
			}
			if _, err := tx.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
				return err
			}
		}
		if len(batch.ruleIDs) > 0 {
			rows := make([]models.PortalAlarmLink, 0, len(batch.ruleIDs))
			for _, id := range batch.ruleIDs {
				rows = append(rows, models.PortalAlarmLink{PortalID: portalID, SiteID: siteID, AlarmRuleID: id, CreatedAt: now})
			}
			if _, err := tx.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &PortalImportResult{
		ImportedDevices:        len(batch.devIDs),
		ImportedMappings:       len(batch.mapIDs),
		ImportedDashboards:     len(batch.dashIDs),
		ImportedHistoryEntries: len(batch.histIDs),
		ImportedAlarmRules:     len(batch.ruleIDs),
	}, nil
}

func (s *Service) LinkPortalDevice(ctx context.Context, siteID, portalID, deviceID uuid.UUID) error {
	row := &models.PortalDeviceLink{PortalID: portalID, SiteID: siteID, DeviceID: deviceID, CreatedAt: time.Now().UTC()}
	_, err := s.db.NewInsert().Model(row).On("CONFLICT DO NOTHING").Exec(ctx)
	return err
}

func (s *Service) LinkPortalMapping(ctx context.Context, siteID, portalID, deviceID, mappingID uuid.UUID) error {
	now := time.Now().UTC()
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		dRow := &models.PortalDeviceLink{PortalID: portalID, SiteID: siteID, DeviceID: deviceID, CreatedAt: now}
		if _, err := tx.NewInsert().Model(dRow).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
			return err
		}
		mRow := &models.PortalMappingLink{PortalID: portalID, SiteID: siteID, RegisterMappingID: mappingID, CreatedAt: now}
		_, err := tx.NewInsert().Model(mRow).On("CONFLICT DO NOTHING").Exec(ctx)
		return err
	})
}

func (s *Service) LinkPortalHistoryEntry(ctx context.Context, siteID, portalID, entryID uuid.UUID) error {
	row := &models.PortalHistoryLink{PortalID: portalID, SiteID: siteID, HistoryEntryID: entryID, CreatedAt: time.Now().UTC()}
	_, err := s.db.NewInsert().Model(row).On("CONFLICT DO NOTHING").Exec(ctx)
	return err
}

func (s *Service) LinkPortalAlarmRule(ctx context.Context, siteID, portalID, ruleID uuid.UUID) error {
	row := &models.PortalAlarmLink{PortalID: portalID, SiteID: siteID, AlarmRuleID: ruleID, CreatedAt: time.Now().UTC()}
	_, err := s.db.NewInsert().Model(row).On("CONFLICT DO NOTHING").Exec(ctx)
	return err
}

// UnlinkPortalDevice removes deviceID (and its dependent register/history/alarm links and single-register widgets)
// from portalID WITHOUT deleting the underlying parent site device.
func (s *Service) UnlinkPortalDevice(ctx context.Context, siteID, portalID, deviceID uuid.UUID) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewDelete().Model((*models.PortalDeviceLink)(nil)).
			Where("portal_id = ? AND site_id = ? AND device_id = ?", portalID, siteID, deviceID).
			Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}

		var mapIDs []uuid.UUID
		if err := tx.NewSelect().Table("register_mappings").Column("id").
			Where("site_id = ? AND device_id = ?", siteID, deviceID).
			Scan(ctx, &mapIDs); err != nil {
			return err
		}
		if len(mapIDs) > 0 {
			if err := unlinkPortalMappingsTx(ctx, tx, siteID, portalID, mapIDs); err != nil {
				return err
			}
		}
		return nil
	})
}

// UnlinkPortalMapping removes mappingID (and its dependent history/alarm links and single-register widgets)
// from portalID WITHOUT deleting the underlying parent site register mapping.
func (s *Service) UnlinkPortalMapping(ctx context.Context, siteID, portalID, mappingID uuid.UUID) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		exists, err := tx.NewSelect().Model((*models.PortalMappingLink)(nil)).
			Where("portal_id = ? AND site_id = ? AND register_mapping_id = ?", portalID, siteID, mappingID).
			Exists(ctx)
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return unlinkPortalMappingsTx(ctx, tx, siteID, portalID, []uuid.UUID{mappingID})
	})
}

// pruneWidgetSeriesMappings removes any series entries whose registerMappingId (or legacy mappingId)
// is in removedSet. Returns empty=true when all series in a graph widget were removed.
func pruneWidgetSeriesMappings(extra map[string]any, removedSet map[uuid.UUID]struct{}) (next map[string]any, changed bool, empty bool) {
	if extra == nil || len(removedSet) == 0 {
		return extra, false, false
	}
	rawSeries, ok := extra["series"].([]any)
	if !ok {
		return extra, false, false
	}
	kept := make([]any, 0, len(rawSeries))
	for _, item := range rawSeries {
		m, ok := item.(map[string]any)
		if !ok {
			kept = append(kept, item)
			continue
		}
		rawID, _ := m["registerMappingId"].(string)
		if strings.TrimSpace(rawID) == "" {
			rawID, _ = m["mappingId"].(string)
		}
		parsed, err := uuid.Parse(strings.TrimSpace(rawID))
		if err == nil {
			if _, drop := removedSet[parsed]; drop {
				changed = true
				continue
			}
		}
		kept = append(kept, item)
	}
	if !changed {
		return extra, false, false
	}
	if len(kept) == 0 {
		return nil, true, true
	}
	cloned := make(map[string]any, len(extra))
	for k, v := range extra {
		cloned[k] = v
	}
	cloned["series"] = kept
	return cloned, true, false
}

func unlinkPortalMappingsTx(ctx context.Context, tx bun.Tx, siteID, portalID uuid.UUID, mappingIDs []uuid.UUID) error {
	if len(mappingIDs) == 0 {
		return nil
	}
	if _, err := tx.NewDelete().Model((*models.PortalMappingLink)(nil)).
		Where("portal_id = ? AND site_id = ? AND register_mapping_id IN (?)", portalID, siteID, bun.List(mappingIDs)).
		Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.NewDelete().Model((*models.PortalHistoryLink)(nil)).
		Where("portal_id = ? AND site_id = ? AND history_entry_id IN (SELECT id FROM history_entries WHERE site_id = ? AND register_mapping_id IN (?))",
			portalID, siteID, siteID, bun.List(mappingIDs)).
		Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.NewDelete().Model((*models.PortalAlarmLink)(nil)).
		Where("portal_id = ? AND site_id = ? AND alarm_rule_id IN (SELECT id FROM alarm_rules WHERE site_id = ? AND register_mapping_id IN (?))",
			portalID, siteID, siteID, bun.List(mappingIDs)).
		Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.NewDelete().Model((*models.Widget)(nil)).
		Where("dashboard_id IN (SELECT id FROM dashboards WHERE site_id = ? AND portal_id = ?) AND register_mapping_id IN (?)",
			siteID, portalID, bun.List(mappingIDs)).
		Exec(ctx); err != nil {
		return err
	}

	// Also scrub unlinked register references from multi-series graph widgets on this sub-site.
	var graphWidgets []models.Widget
	if err := tx.NewSelect().Model(&graphWidgets).
		Where("dashboard_id IN (SELECT id FROM dashboards WHERE site_id = ? AND portal_id = ?) AND widget_type = 'graph'",
			siteID, portalID).
		Scan(ctx); err != nil {
		return err
	}
	if len(graphWidgets) > 0 {
		removedSet := make(map[uuid.UUID]struct{}, len(mappingIDs))
		for _, id := range mappingIDs {
			removedSet[id] = struct{}{}
		}
		now := time.Now().UTC()
		for i := range graphWidgets {
			gw := &graphWidgets[i]
			nextExtra, changed, empty := pruneWidgetSeriesMappings(gw.Extra, removedSet)
			if !changed {
				continue
			}
			if empty {
				if _, err := tx.NewDelete().Model((*models.Widget)(nil)).Where("id = ?", gw.ID).Exec(ctx); err != nil {
					return err
				}
				continue
			}
			gw.Extra = nextExtra
			gw.UpdatedAt = now
			if _, err := tx.NewUpdate().Model(gw).Column("extra", "updated_at").WherePK().Exec(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) UnlinkPortalHistoryEntry(ctx context.Context, siteID, portalID, entryID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.PortalHistoryLink)(nil)).
		Where("portal_id = ? AND site_id = ? AND history_entry_id = ?", portalID, siteID, entryID).
		Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) UnlinkPortalAlarmRule(ctx context.Context, siteID, portalID, ruleID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.PortalAlarmLink)(nil)).
		Where("portal_id = ? AND site_id = ? AND alarm_rule_id = ?", portalID, siteID, ruleID).
		Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListPortalDashboards returns parent physical-site dashboards explicitly linked to portalID via portal_dashboards,
// ordered by the sub-site's own sort_order and carrying the sub-site's own is_default flag.
// When allowedEndpoints is provided, each dashboard's widgets are filtered strictly to registers
// currently linked to portalID and within allowedEndpoints so unlinked parent widgets never leak.
func (s *Service) ListPortalDashboards(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string) ([]models.Dashboard, error) {
	var links []models.PortalDashboardLink
	if err := s.db.NewSelect().Model(&links).
		Where("portal_id = ? AND site_id = ?", portalID, siteID).
		Order("sort_order ASC", "created_at ASC").
		Scan(ctx); err != nil {
		return nil, err
	}
	if len(links) == 0 {
		return []models.Dashboard{}, nil
	}

	dashIDs := make([]uuid.UUID, len(links))
	for i, l := range links {
		dashIDs[i] = l.DashboardID
	}

	var rows []models.Dashboard
	if err := s.db.NewSelect().Model(&rows).
		Relation("Widgets", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.Order("sort_order ASC", "created_at ASC")
		}).
		Where("db.site_id = ? AND db.portal_id IS NULL AND db.id IN (?)", siteID, bun.List(dashIDs)).
		Scan(ctx); err != nil {
		return nil, err
	}

	byID := make(map[uuid.UUID]models.Dashboard, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}

	var allowedMapSet map[uuid.UUID]struct{}
	if allowedEndpoints != nil {
		linked, err := s.ListPortalLinkedResources(ctx, siteID, portalID, allowedEndpoints)
		if err != nil {
			return nil, err
		}
		allowedMapSet = make(map[uuid.UUID]struct{}, len(linked.Mappings))
		for _, m := range linked.Mappings {
			allowedMapSet[m.ID] = struct{}{}
		}
	}

	list := make([]models.Dashboard, 0, len(links))
	for _, l := range links {
		d, ok := byID[l.DashboardID]
		if !ok {
			continue
		}
		d.SortOrder = l.SortOrder
		d.IsDefault = l.IsDefault
		if allowedMapSet != nil {
			d = filterDashboardWidgetsToLinkedMappings(d, allowedMapSet)
		}
		list = append(list, d)
	}
	return list, nil
}

func (s *Service) GetPortalWebviewConfig(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string) (*PortalWebviewConfig, error) {
	dashes, err := s.ListPortalDashboards(ctx, siteID, portalID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	return &PortalWebviewConfig{Dashboards: dashes}, nil
}

// UpdatePortalDashboard updates a linked parent dashboard's shared settings (name, pollIntervalMs, layout)
// while keeping sub-site-specific isDefault and sortOrder isolated on portal_dashboards.
func (s *Service) UpdatePortalDashboard(ctx context.Context, siteID, portalID, dashboardID uuid.UUID, name *string, isDefault *bool, sortOrder *int, pollIntervalMs *int, layout map[string]any) (*models.Dashboard, error) {
	link := new(models.PortalDashboardLink)
	if err := s.db.NewSelect().Model(link).
		Where("portal_id = ? AND site_id = ? AND dashboard_id = ?", portalID, siteID, dashboardID).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	var d *models.Dashboard
	var err error
	if name != nil || pollIntervalMs != nil || layout != nil {
		d, err = s.UpdateDashboard(ctx, siteID, dashboardID, name, nil, nil, pollIntervalMs, layout)
		if err != nil {
			return nil, err
		}
	} else {
		d = new(models.Dashboard)
		if err := s.db.NewSelect().Model(d).
			Relation("Widgets", func(q *bun.SelectQuery) *bun.SelectQuery {
				return q.Order("sort_order ASC", "created_at ASC")
			}).
			Where("db.id = ? AND db.site_id = ? AND db.portal_id IS NULL", dashboardID, siteID).
			Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, err
		}
	}

	if isDefault != nil || sortOrder != nil {
		if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if isDefault != nil {
				if *isDefault {
					if _, err := tx.NewUpdate().Model((*models.PortalDashboardLink)(nil)).
						Set("is_default = FALSE").
						Where("portal_id = ? AND site_id = ? AND dashboard_id <> ?", portalID, siteID, dashboardID).
						Exec(ctx); err != nil {
						return err
					}
				}
				link.IsDefault = *isDefault
			}
			if sortOrder != nil {
				link.SortOrder = *sortOrder
			}
			_, err := tx.NewUpdate().Model(link).
				Column("is_default", "sort_order").
				WherePK().Exec(ctx)
			return err
		}); err != nil {
			return nil, err
		}
	}

	d.IsDefault = link.IsDefault
	d.SortOrder = link.SortOrder
	return d, nil
}

// UnlinkPortalDashboard detaches dashboardID from portalID without deleting the underlying parent dashboard.
func (s *Service) UnlinkPortalDashboard(ctx context.Context, siteID, portalID, dashboardID uuid.UUID) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		link := new(models.PortalDashboardLink)
		if err := tx.NewSelect().Model(link).
			Where("portal_id = ? AND site_id = ? AND dashboard_id = ?", portalID, siteID, dashboardID).
			Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if _, err := tx.NewDelete().Model((*models.PortalDashboardLink)(nil)).
			Where("portal_id = ? AND site_id = ? AND dashboard_id = ?", portalID, siteID, dashboardID).
			Exec(ctx); err != nil {
			return err
		}
		if link.IsDefault {
			var next models.PortalDashboardLink
			if err := tx.NewSelect().Model(&next).
				Where("portal_id = ? AND site_id = ?", portalID, siteID).
				Order("sort_order ASC", "created_at ASC").
				Limit(1).
				Scan(ctx); err == nil {
				_, _ = tx.NewUpdate().Model((*models.PortalDashboardLink)(nil)).
					Set("is_default = TRUE").
					Where("portal_id = ? AND site_id = ? AND dashboard_id = ?", portalID, siteID, next.DashboardID).
					Exec(ctx)
			}
		}
		return nil
	})
}

// verifyPortalMappingsAllowed ensures every referenced register mapping belongs to a parent device
// whose host is inside allowedEndpoints.
func (s *Service) verifyPortalMappingsAllowed(ctx context.Context, siteID uuid.UUID, allowedEndpoints []string, mappingIDs []uuid.UUID) error {
	if len(mappingIDs) == 0 {
		return nil
	}
	if len(allowedEndpoints) == 0 {
		return api.NewValidationError("attach at least one VPN endpoint to this sub-site before binding registers")
	}
	_, devMap, err := s.endpointDevices(ctx, siteID, allowedEndpoints)
	if err != nil {
		return err
	}
	var rows []models.RegisterMapping
	if err := s.db.NewSelect().Model(&rows).Where("site_id = ? AND id IN (?)", siteID, bun.List(mappingIDs)).Scan(ctx); err != nil {
		return err
	}
	found := make(map[uuid.UUID]models.RegisterMapping, len(rows))
	for _, r := range rows {
		found[r.ID] = r
	}
	for _, id := range mappingIDs {
		m, ok := found[id]
		if !ok {
			return api.ValidationErrorf("register mapping %s does not exist on this site", id)
		}
		if _, ok := devMap[m.DeviceID]; !ok {
			return api.ValidationErrorf("register %q belongs to a device outside this sub-site's attached VPN endpoints", m.Name)
		}
	}
	return nil
}

// verifyPortalMappingsLinked ensures every referenced register mapping is explicitly linked to portalID
// AND its parent device host is inside allowedEndpoints.
func (s *Service) verifyPortalMappingsLinked(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, mappingIDs []uuid.UUID) error {
	if len(mappingIDs) == 0 {
		return nil
	}
	if err := s.verifyPortalMappingsAllowed(ctx, siteID, allowedEndpoints, mappingIDs); err != nil {
		return err
	}
	unique := uniqueUUIDs(mappingIDs)
	var linked []models.PortalMappingLink
	if err := s.db.NewSelect().Model(&linked).
		Where("portal_id = ? AND site_id = ? AND register_mapping_id IN (?)", portalID, siteID, bun.List(unique)).
		Scan(ctx); err != nil {
		return err
	}
	if len(linked) != len(unique) {
		return api.NewValidationError("one or more registers are not added or imported into this sub-site")
	}
	return nil
}

func extractWidgetMappingIDs(registerMappingID *uuid.UUID, extra map[string]any) []uuid.UUID {
	var ids []uuid.UUID
	if registerMappingID != nil && *registerMappingID != uuid.Nil {
		ids = append(ids, *registerMappingID)
	}
	if extra != nil {
		if rawSeries, ok := extra["series"].([]any); ok {
			for _, item := range rawSeries {
				if m, ok := item.(map[string]any); ok {
					rawID, _ := m["registerMappingId"].(string)
					if strings.TrimSpace(rawID) == "" {
						rawID, _ = m["mappingId"].(string)
					}
					if parsed, err := uuid.Parse(strings.TrimSpace(rawID)); err == nil {
						ids = append(ids, parsed)
					}
				}
			}
		}
	}
	return ids
}

func (s *Service) UpdatePortalWidget(ctx context.Context, siteID, portalID, widgetID uuid.UUID, allowedEndpoints []string, patch func(*models.Widget)) (*models.Widget, error) {
	w := new(models.Widget)
	if err := s.db.NewSelect().Model(w).
		Join("JOIN portal_dashboards AS pdb ON pdb.dashboard_id = w.dashboard_id").
		Where("w.id = ? AND pdb.site_id = ? AND pdb.portal_id = ?", widgetID, siteID, portalID).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	preview := *w
	patch(&preview)
	refIDs := extractWidgetMappingIDs(preview.RegisterMappingID, preview.Extra)
	if err := s.verifyPortalMappingsLinked(ctx, siteID, portalID, allowedEndpoints, refIDs); err != nil {
		return nil, err
	}
	return s.UpdateWidget(ctx, siteID, widgetID, patch)
}

func (s *Service) DeletePortalWidget(ctx context.Context, siteID, portalID, widgetID uuid.UUID) error {
	exists, err := s.db.NewSelect().Model((*models.Widget)(nil)).
		Join("JOIN portal_dashboards AS pdb ON pdb.dashboard_id = w.dashboard_id").
		Where("w.id = ? AND pdb.site_id = ? AND pdb.portal_id = ?", widgetID, siteID, portalID).
		Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	_, err = s.db.NewDelete().Model((*models.Widget)(nil)).Where("id = ?", widgetID).Exec(ctx)
	return err
}

func uniqueUUIDs(in []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(in))
	out := make([]uuid.UUID, 0, len(in))
	for _, id := range in {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}

// PortalAllowedDashboardMappingIDs returns the set of register_mapping_ids referenced by portalID's
// linked dashboards that are explicitly linked to portalID AND whose parent device host is inside allowedEndpoints.
func (s *Service) PortalAllowedDashboardMappingIDs(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string) (map[uuid.UUID]struct{}, error) {
	if len(allowedEndpoints) == 0 {
		return map[uuid.UUID]struct{}{}, nil
	}
	dashes, err := s.ListPortalDashboards(ctx, siteID, portalID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	allowed := make(map[uuid.UUID]struct{})
	for _, d := range dashes {
		for _, w := range d.Widgets {
			for _, id := range extractWidgetMappingIDs(w.RegisterMappingID, w.Extra) {
				allowed[id] = struct{}{}
			}
		}
	}
	return allowed, nil
}

// FilterPortalMappingIDs restricts a portal WebSocket's subscribe request strictly to registers
// bound to that portal's dashboards, linked to the portal, and within its attached VPN endpoints.
func (s *Service) FilterPortalMappingIDs(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, requested []uuid.UUID) ([]uuid.UUID, error) {
	if len(requested) == 0 {
		return nil, nil
	}
	allowed, err := s.PortalAllowedDashboardMappingIDs(ctx, siteID, portalID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, 0, len(requested))
	for _, id := range requested {
		if _, ok := allowed[id]; ok {
			out = append(out, id)
		}
	}
	return out, nil
}

// PortalWorkspaceData returns linked parent dashboards (with widgets restricted to linked & endpoint-allowed registers)
// and referenced linked mappings for a sub-site portal.
func (s *Service) PortalWorkspaceData(ctx context.Context, az *internalclient.SiteAuthzResponse) ([]models.Dashboard, []models.RegisterMapping, error) {
	if az == nil || az.PortalID == nil || !az.WebviewEnabled {
		return []models.Dashboard{}, []models.RegisterMapping{}, nil
	}
	siteID := az.SiteID
	portalID := *az.PortalID

	dashes, err := s.ListPortalDashboards(ctx, siteID, portalID, az.AllowedEndpoints)
	if err != nil {
		return nil, nil, err
	}

	allowedSet := make(map[uuid.UUID]struct{})
	for _, d := range dashes {
		for _, w := range d.Widgets {
			for _, id := range extractWidgetMappingIDs(w.RegisterMappingID, w.Extra) {
				allowedSet[id] = struct{}{}
			}
		}
	}

	ids := make([]uuid.UUID, 0, len(allowedSet))
	for id := range allowedSet {
		ids = append(ids, id)
	}
	var mappings []models.RegisterMapping
	if len(ids) > 0 {
		if err := s.db.NewSelect().Model(&mappings).Where("site_id = ? AND id IN (?)", siteID, bun.List(ids)).Order("name ASC").Scan(ctx); err != nil {
			return nil, nil, err
		}
	}
	for i := range dashes {
		dashes[i].SiteID = portalID
	}
	return dashes, mappings, nil
}

// WritePortalRegister lets any sub-site member write, limited to mappings linked to the sub-site and inside its VPN endpoints.
func (s *Service) WritePortalRegister(ctx context.Context, userID uuid.UUID, az *internalclient.SiteAuthzResponse, mappingID uuid.UUID, value float64, pulseMs int) error {
	if az == nil || az.PortalID == nil || !az.WebviewEnabled {
		return ErrWriteForbidden
	}
	if err := s.verifyPortalMappingsLinked(ctx, az.SiteID, *az.PortalID, az.AllowedEndpoints, []uuid.UUID{mappingID}); err != nil {
		return ErrWriteForbidden
	}
	return s.WriteRegister(ctx, az.SiteID, userID, az, mappingID, value, pulseMs)
}

func (s *Service) portalAllowedHistoryMappingIDs(ctx context.Context, az *internalclient.SiteAuthzResponse) (map[uuid.UUID]struct{}, error) {
	if az == nil || az.PortalID == nil || !az.WebviewEnabled || len(az.AllowedEndpoints) == 0 {
		return map[uuid.UUID]struct{}{}, nil
	}
	res, err := s.ListPortalLinkedResources(ctx, az.SiteID, *az.PortalID, az.AllowedEndpoints)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]struct{}, len(res.HistoryEntries))
	for _, he := range res.HistoryEntries {
		out[he.RegisterMappingID] = struct{}{}
	}
	return out, nil
}

func (s *Service) ListPortalHistoryKeys(ctx context.Context, az *internalclient.SiteAuthzResponse) ([]HistoryKeyInfo, error) {
	allowed, err := s.portalAllowedHistoryMappingIDs(ctx, az)
	if err != nil {
		return nil, err
	}
	if len(allowed) == 0 {
		return []HistoryKeyInfo{}, nil
	}
	allKeys, err := s.ListHistoryKeys(ctx, az.SiteID)
	if err != nil {
		return nil, err
	}
	isOp := az.Role == "SITE_OPERATOR" || az.IsPlatformAdmin
	out := make([]HistoryKeyInfo, 0, len(allowed))
	for _, k := range allKeys {
		if _, ok := allowed[k.RegisterMappingID]; !ok {
			continue
		}
		if !isOp {
			k.DeviceID = uuid.Nil
			k.Protocol = ""
			k.DeviceName = az.DisplayName
		}
		out = append(out, k)
	}
	return out, nil
}

func (s *Service) QueryPortalHistory(ctx context.Context, az *internalclient.SiteAuthzResponse, mappingIDs []uuid.UUID, from, to time.Time) (*HistoryQueryResponse, error) {
	if len(mappingIDs) == 0 {
		return &HistoryQueryResponse{From: from.UTC(), To: to.UTC(), Resolution: "raw", Series: []HistorySeries{}}, nil
	}
	uniqueIDs := dedupeUUIDs(mappingIDs)
	if len(uniqueIDs) > MaxHistorySeries {
		return nil, api.ValidationErrorf("at most %d series may be queried at once", MaxHistorySeries)
	}
	allowed, err := s.portalAllowedHistoryMappingIDs(ctx, az)
	if err != nil {
		return nil, err
	}
	if len(allowed) == 0 {
		return &HistoryQueryResponse{From: from.UTC(), To: to.UTC(), Resolution: "raw", Series: []HistorySeries{}}, nil
	}
	filteredIDs := make([]uuid.UUID, 0, len(uniqueIDs))
	for _, id := range uniqueIDs {
		if _, ok := allowed[id]; ok {
			filteredIDs = append(filteredIDs, id)
		}
	}
	if len(filteredIDs) == 0 {
		return &HistoryQueryResponse{From: from.UTC(), To: to.UTC(), Resolution: "raw", Series: []HistorySeries{}}, nil
	}

	res, err := s.QueryHistory(ctx, az.SiteID, filteredIDs, from, to)
	if err != nil {
		return nil, err
	}
	isOp := az.Role == "SITE_OPERATOR" || az.IsPlatformAdmin
	if !isOp {
		for i := range res.Series {
			res.Series[i].DeviceName = az.DisplayName
		}
	}
	return res, nil
}

func (s *Service) portalLinkedAlarmRuleIDs(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string) (map[uuid.UUID]struct{}, error) {
	if len(allowedEndpoints) == 0 {
		return map[uuid.UUID]struct{}{}, nil
	}
	res, err := s.ListPortalLinkedResources(ctx, siteID, portalID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]struct{}, len(res.AlarmRules))
	for _, r := range res.AlarmRules {
		out[r.ID] = struct{}{}
	}
	return out, nil
}

func shouldHidePortalOperatorIdentity(az *internalclient.SiteAuthzResponse) bool {
	if az == nil {
		return true
	}
	if az.IsPlatformAdmin || az.Role == "SITE_OPERATOR" {
		return false
	}
	if az.Capabilities != nil {
		return az.Capabilities.Alarms.HideOperatorIdentity
	}
	return true
}

func projectAlarmViewForPortal(view AlarmEventView, portalID uuid.UUID, displayName string, hideOperatorIdentity bool) AlarmEventView {
	view.SiteID = portalID
	view.SiteName = displayName
	if hideOperatorIdentity {
		view.AcknowledgedByUserID = nil
		view.AcknowledgedByEmail = ""
		view.NotifiedAt = nil
		view.NotifyFailed = false
		view.NotifyError = ""
	}
	return view
}

// ProjectAlarmForPortalWS filters a live AlarmEventView for one portal WebSocket client.
func (s *Service) ProjectAlarmForPortalWS(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, displayName string, hideOp bool, payload any) (any, bool) {
	ev, ok := payload.(AlarmEventView)
	if !ok || ev.RuleID == nil {
		return nil, false
	}
	allowed, err := s.portalLinkedAlarmRuleIDs(ctx, siteID, portalID, allowedEndpoints)
	if err != nil {
		return nil, false
	}
	if _, ok := allowed[*ev.RuleID]; !ok {
		return nil, false
	}
	return projectAlarmViewForPortal(ev, portalID, displayName, hideOp), true
}

func (s *Service) queryPortalActiveAlarmRows(ctx context.Context, az *internalclient.SiteAuthzResponse) ([]activeAlarmRow, error) {
	if az == nil || az.PortalID == nil || !az.WebviewEnabled {
		return nil, nil
	}
	allowed, err := s.portalLinkedAlarmRuleIDs(ctx, az.SiteID, *az.PortalID, az.AllowedEndpoints)
	if err != nil || len(allowed) == 0 {
		return nil, err
	}
	ruleIDs := make([]uuid.UUID, 0, len(allowed))
	for rid := range allowed {
		ruleIDs = append(ruleIDs, rid)
	}
	var active []activeAlarmRow
	err = s.db.NewSelect().
		Table("alarm_events").
		Column("id", "site_id", "severity", "acknowledged_at").
		Where("site_id = ? AND rule_id IN (?) AND state = ?", az.SiteID, bun.List(ruleIDs), models.AlarmStateActive).
		Scan(ctx, &active)
	return active, err
}

func (s *Service) listPortalAlarmEventsWithActive(ctx context.Context, az *internalclient.SiteAuthzResponse, filter AlarmEventFilter) ([]activeAlarmRow, []AlarmEventView, bool, error) {
	if az == nil || az.PortalID == nil || !az.WebviewEnabled {
		return nil, []AlarmEventView{}, true, nil
	}
	allowed, err := s.portalLinkedAlarmRuleIDs(ctx, az.SiteID, *az.PortalID, az.AllowedEndpoints)
	if err != nil {
		return nil, nil, false, err
	}
	if len(allowed) == 0 {
		return nil, []AlarmEventView{}, true, nil
	}
	ruleIDs := make([]uuid.UUID, 0, len(allowed))
	for rid := range allowed {
		ruleIDs = append(ruleIDs, rid)
	}

	var active []activeAlarmRow
	if err := s.db.NewSelect().
		Table("alarm_events").
		Column("id", "site_id", "severity", "acknowledged_at").
		Where("site_id = ? AND rule_id IN (?) AND state = ?", az.SiteID, bun.List(ruleIDs), models.AlarmStateActive).
		Scan(ctx, &active); err != nil {
		return nil, nil, false, err
	}

	limit := filter.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	q := s.db.NewSelect().Model((*models.AlarmEvent)(nil)).
		Where("site_id = ? AND rule_id IN (?)", az.SiteID, bun.List(ruleIDs))
	switch strings.ToUpper(strings.TrimSpace(filter.State)) {
	case models.AlarmStateActive:
		q = q.Where("state = ?", models.AlarmStateActive)
	case models.AlarmStateCleared:
		q = q.Where("state = ?", models.AlarmStateCleared)
	}
	if sev := strings.ToUpper(strings.TrimSpace(filter.Severity)); sev != "" && sev != "ALL" {
		q = q.Where("severity = ?", sev)
	}
	switch strings.ToLower(strings.TrimSpace(filter.Acknowledged)) {
	case "true":
		q = q.Where("acknowledged_at IS NOT NULL")
	case "false":
		q = q.Where("acknowledged_at IS NULL")
	}

	var rows []models.AlarmEvent
	if err := q.OrderExpr("CASE WHEN state = 'ACTIVE' THEN 0 ELSE 1 END ASC, triggered_at DESC").
		Limit(int64(limit)).
		Offset(int64(offset)).
		Scan(ctx, &rows); err != nil {
		return nil, nil, false, err
	}

	hideOp := shouldHidePortalOperatorIdentity(az)
	out := make([]AlarmEventView, 0, len(rows))
	for _, ev := range rows {
		if ev.RuleID == nil {
			continue
		}
		if _, ok := allowed[*ev.RuleID]; !ok {
			continue
		}
		out = append(out, s.ToAlarmEventView(ev))
	}
	usersResolved := true
	if !hideOp {
		usersResolved = s.enrichAlarmEventUserEmails(ctx, out)
	}
	for i := range out {
		out[i] = projectAlarmViewForPortal(out[i], *az.PortalID, az.DisplayName, hideOp)
	}
	return active, out, usersResolved, nil
}

func (s *Service) ListPortalAlarmEvents(ctx context.Context, az *internalclient.SiteAuthzResponse, filter AlarmEventFilter) ([]AlarmEventView, AlarmSummary, bool, error) {
	active, out, resolved, err := s.listPortalAlarmEventsWithActive(ctx, az, filter)
	if err != nil {
		return nil, AlarmSummary{}, false, err
	}
	return out, summarizeActiveAlarms(active), resolved, nil
}

func (s *Service) AcknowledgePortalAlarmEvent(ctx context.Context, az *internalclient.SiteAuthzResponse, eventID, userID uuid.UUID, userEmail, note string) (*AlarmEventView, error) {
	if az == nil || az.PortalID == nil || !az.WebviewEnabled {
		return nil, ErrForbidden
	}
	isOp := az.IsPlatformAdmin || az.Role == "SITE_OPERATOR"
	if !isOp && az.Capabilities != nil && !az.Capabilities.Alarms.AllowAcknowledge {
		return nil, ErrForbidden
	}
	allowed, err := s.portalLinkedAlarmRuleIDs(ctx, az.SiteID, *az.PortalID, az.AllowedEndpoints)
	if err != nil {
		return nil, err
	}
	ev := new(models.AlarmEvent)
	if err := s.db.NewSelect().Model(ev).Where("id = ? AND site_id = ?", eventID, az.SiteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if ev.RuleID == nil {
		return nil, ErrForbidden
	}
	if _, ok := allowed[*ev.RuleID]; !ok {
		return nil, ErrForbidden
	}

	view, err := s.AcknowledgeAlarmEvent(ctx, az.SiteID, eventID, userID, userEmail, note)
	if err != nil {
		return nil, err
	}
	proj := projectAlarmViewForPortal(*view, *az.PortalID, az.DisplayName, shouldHidePortalOperatorIdentity(az))
	return &proj, nil
}

// Portal operator scope guards so standard SiteWebViewManageView routes operate safely inside
// a sub-site portal's explicitly linked resources and attached VPN endpoints.

func (s *Service) VerifyPortalDeviceLinked(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, deviceID uuid.UUID) error {
	_, devMap, err := s.endpointDevices(ctx, siteID, allowedEndpoints)
	if err != nil {
		return err
	}
	if _, ok := devMap[deviceID]; !ok {
		return ErrHostOutOfSubnets
	}
	exists, err := s.db.NewSelect().Model((*models.PortalDeviceLink)(nil)).
		Where("portal_id = ? AND site_id = ? AND device_id = ?", portalID, siteID, deviceID).
		Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func (s *Service) VerifyPortalMappingLinked(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, mappingID uuid.UUID) error {
	return s.verifyPortalMappingsLinked(ctx, siteID, portalID, allowedEndpoints, []uuid.UUID{mappingID})
}

func (s *Service) VerifyPortalHistoryEntryLinked(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, entryID uuid.UUID) error {
	he := new(models.HistoryEntry)
	if err := s.db.NewSelect().Model(he).Where("id = ? AND site_id = ?", entryID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if err := s.verifyPortalMappingsAllowed(ctx, siteID, allowedEndpoints, []uuid.UUID{he.RegisterMappingID}); err != nil {
		return err
	}
	exists, err := s.db.NewSelect().Model((*models.PortalHistoryLink)(nil)).
		Where("portal_id = ? AND site_id = ? AND history_entry_id = ?", portalID, siteID, entryID).
		Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func (s *Service) VerifyPortalAlarmRuleLinked(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, ruleID uuid.UUID) error {
	r := new(models.AlarmRule)
	if err := s.db.NewSelect().Model(r).Where("id = ? AND site_id = ?", ruleID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if err := s.verifyPortalMappingsAllowed(ctx, siteID, allowedEndpoints, []uuid.UUID{r.RegisterMappingID}); err != nil {
		return err
	}
	exists, err := s.db.NewSelect().Model((*models.PortalAlarmLink)(nil)).
		Where("portal_id = ? AND site_id = ? AND alarm_rule_id = ?", portalID, siteID, ruleID).
		Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func (s *Service) ListPortalAlarmRuleViews(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string) ([]AlarmRuleView, error) {
	allowed, err := s.portalLinkedAlarmRuleIDs(ctx, siteID, portalID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	if len(allowed) == 0 {
		return []AlarmRuleView{}, nil
	}
	all, err := s.ListAlarmRules(ctx, siteID)
	if err != nil {
		return nil, err
	}
	out := make([]AlarmRuleView, 0, len(allowed))
	for _, r := range all {
		if _, ok := allowed[r.ID]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *Service) ReorderPortalDashboards(ctx context.Context, siteID, portalID uuid.UUID, orderedIDs []uuid.UUID) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for idx, id := range orderedIDs {
			if _, err := tx.NewUpdate().Model((*models.PortalDashboardLink)(nil)).
				Set("sort_order = ?", idx).
				Where("dashboard_id = ? AND site_id = ? AND portal_id = ?", id, siteID, portalID).
				Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) ReorderPortalWidgets(ctx context.Context, siteID, portalID, dashboardID uuid.UUID, orderedIDs []uuid.UUID) error {
	exists, err := s.db.NewSelect().Model((*models.PortalDashboardLink)(nil)).
		Where("dashboard_id = ? AND site_id = ? AND portal_id = ?", dashboardID, siteID, portalID).
		Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for idx, id := range orderedIDs {
			if _, err := tx.NewUpdate().Model((*models.Widget)(nil)).
				Set("sort_order = ?, updated_at = NOW()", idx).
				Where("id = ? AND dashboard_id = ?", id, dashboardID).
				Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeletePortalData disconnects portal WebSocket clients and purges all portal links, legacy portal dashboards, and write audits.
func (s *Service) DeletePortalData(ctx context.Context, portalID uuid.UUID) error {
	if s.hub != nil {
		s.hub.DisconnectPortal(portalID)
	}
	if s.db == nil {
		return nil
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, m := range []any{
			(*models.WebviewWriteAudit)(nil),
			(*models.PortalAlarmLink)(nil),
			(*models.PortalHistoryLink)(nil),
			(*models.PortalDashboardLink)(nil),
			(*models.PortalMappingLink)(nil),
			(*models.PortalDeviceLink)(nil),
			(*models.Dashboard)(nil),
		} {
			if _, err := tx.NewDelete().Model(m).Where("portal_id = ?", portalID).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

// DisconnectPortalSessions drops active WebSocket clients bound to portalID without modifying linked resources or dashboards.
func (s *Service) DisconnectPortalSessions(portalID uuid.UUID) {
	if s.hub != nil {
		s.hub.DisconnectPortal(portalID)
	}
}

// HandlePortalEndpointsChanged drops live WebSocket clients on portalID and prunes any linked resources
// whose parent device IP is no longer inside allowedEndpoints.
func (s *Service) HandlePortalEndpointsChanged(ctx context.Context, portalID uuid.UUID, allowedEndpoints []string) {
	if s.hub != nil {
		s.hub.DisconnectPortal(portalID)
	}
	if s.db == nil {
		return
	}
	var devLinks []models.PortalDeviceLink
	if err := s.db.NewSelect().Model(&devLinks).Where("portal_id = ?", portalID).Scan(ctx); err != nil || len(devLinks) == 0 {
		return
	}
	siteID := devLinks[0].SiteID
	_, eligibleDevs, err := s.endpointDevices(ctx, siteID, allowedEndpoints)
	if err != nil {
		slog.Warn("prune_portal_links_endpoint_lookup_failed", "portal_id", portalID, "error", err)
		return
	}
	for _, dl := range devLinks {
		if _, ok := eligibleDevs[dl.DeviceID]; !ok {
			if err := s.UnlinkPortalDevice(ctx, siteID, portalID, dl.DeviceID); err != nil && !errors.Is(err, ErrNotFound) {
				slog.Warn("prune_portal_device_link_failed", "portal_id", portalID, "device_id", dl.DeviceID, "error", err)
			}
		}
	}
}

// sortAlarmViews sorts combined physical-site and portal alarm views consistently.
func sortAlarmViews(events []AlarmEventView) {
	sort.Slice(events, func(i, j int) bool {
		iAct := events[i].State == models.AlarmStateActive
		jAct := events[j].State == models.AlarmStateActive
		if iAct != jAct {
			return iAct
		}
		return events[i].TriggeredAt.After(events[j].TriggeredAt)
	})
}
