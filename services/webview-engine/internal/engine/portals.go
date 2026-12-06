package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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

type PortalHistoryGrantInput struct {
	RegisterMappingID uuid.UUID `json:"registerMappingId" format:"uuid"`
	DisplayName       string    `json:"displayName,omitempty" maxLength:"120"`
	GroupLabel        string    `json:"groupLabel,omitempty" maxLength:"100"`
	MaxDaysOverride   *int      `json:"maxDaysOverride,omitempty" minimum:"1" maximum:"365"`
}

type PortalAlarmGrantInput struct {
	AlarmRuleID      uuid.UUID `json:"alarmRuleId" format:"uuid"`
	DisplayName      string    `json:"displayName,omitempty" maxLength:"120"`
	RegisterAlias    string    `json:"registerAlias,omitempty" maxLength:"120"`
	AllowAckOverride *bool     `json:"allowAckOverride,omitempty"`
}

type PortalAvailableResources struct {
	Devices        []models.Device
	Mappings       []models.RegisterMapping
	HistoryEntries []models.HistoryEntry
	AlarmRules     []models.AlarmRule
}

type ImportableMappingItem struct {
	models.RegisterMapping
	DeviceName string
	DeviceHost string
}

type ImportableHistoryItem struct {
	models.HistoryEntry
	RegisterName string
	DeviceName   string
	DeviceHost   string
}

type PortalImportableResources struct {
	Devices        []models.Device
	Mappings       []ImportableMappingItem
	HistoryEntries []ImportableHistoryItem
	AlarmRules     []AlarmRuleView
}

type PortalImportInput struct {
	DeviceIDs          []uuid.UUID
	RegisterMappingIDs []uuid.UUID
	HistoryEntryIDs    []uuid.UUID
	AlarmRuleIDs       []uuid.UUID
}

type PortalImportResult struct {
	ImportedDevices        int `json:"importedDevices"`
	ImportedMappings       int `json:"importedMappings"`
	ImportedHistoryEntries int `json:"importedHistoryEntries"`
	ImportedAlarmRules     int `json:"importedAlarmRules"`
}

type PortalWebviewConfig struct {
	Dashboards         []models.Dashboard
	WritableMappingIDs []uuid.UUID
	HistoryGrants      []models.PortalHistoryGrant
	AlarmGrants        []models.PortalAlarmGrant
}

type portalLinkSets struct {
	devices  map[uuid.UUID]struct{}
	mappings map[uuid.UUID]struct{}
	history  map[uuid.UUID]struct{}
	alarms   map[uuid.UUID]struct{}
}

func (s *Service) loadPortalLinkSets(ctx context.Context, siteID, portalID uuid.UUID) (*portalLinkSets, error) {
	out := &portalLinkSets{
		devices:  make(map[uuid.UUID]struct{}),
		mappings: make(map[uuid.UUID]struct{}),
		history:  make(map[uuid.UUID]struct{}),
		alarms:   make(map[uuid.UUID]struct{}),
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

// ListPortalAvailableResources returns all parent-site devices, register mappings, history entries,
// and alarm rules whose device host belongs to the portal's attached VPN endpoints (importable pool).
func (s *Service) ListPortalAvailableResources(ctx context.Context, siteID uuid.UUID, allowedEndpoints []string) (*PortalAvailableResources, error) {
	devs, devMap, err := s.endpointDevices(ctx, siteID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	if len(devs) == 0 {
		return &PortalAvailableResources{
			Devices:        []models.Device{},
			Mappings:       []models.RegisterMapping{},
			HistoryEntries: []models.HistoryEntry{},
			AlarmRules:     []models.AlarmRule{},
		}, nil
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

	devByID := make(map[uuid.UUID]models.Device, len(avail.Devices))
	for _, d := range avail.Devices {
		devByID[d.ID] = d
	}
	mapByID := make(map[uuid.UUID]models.RegisterMapping, len(avail.Mappings))
	for _, m := range avail.Mappings {
		mapByID[m.ID] = m
	}

	out := &PortalImportableResources{
		Devices:        []models.Device{},
		Mappings:       []ImportableMappingItem{},
		HistoryEntries: []ImportableHistoryItem{},
		AlarmRules:     []AlarmRuleView{},
	}

	for _, d := range avail.Devices {
		if _, already := links.devices[d.ID]; !already {
			out.Devices = append(out.Devices, d)
		}
	}
	for _, m := range avail.Mappings {
		if _, already := links.mappings[m.ID]; !already {
			d := devByID[m.DeviceID]
			out.Mappings = append(out.Mappings, ImportableMappingItem{
				RegisterMapping: m,
				DeviceName:      d.Name,
				DeviceHost:      d.Host,
			})
		}
	}
	for _, h := range avail.HistoryEntries {
		if _, already := links.history[h.ID]; !already {
			m := mapByID[h.RegisterMappingID]
			d := devByID[m.DeviceID]
			out.HistoryEntries = append(out.HistoryEntries, ImportableHistoryItem{
				HistoryEntry: h,
				RegisterName: m.Name,
				DeviceName:   d.Name,
				DeviceHost:   d.Host,
			})
		}
	}

	var unlinkedRules []models.AlarmRule
	for _, r := range avail.AlarmRules {
		if _, already := links.alarms[r.ID]; !already {
			unlinkedRules = append(unlinkedRules, r)
		}
	}
	if len(unlinkedRules) > 0 {
		views, err := s.enrichAlarmRules(ctx, siteID, unlinkedRules)
		if err != nil {
			return nil, err
		}
		out.AlarmRules = views
	}
	return out, nil
}

// ImportPortalResources links selected parent-site resources (and their upstream device/register dependencies)
// into portalID after validating every ID is inside allowedEndpoints.
func (s *Service) ImportPortalResources(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, in PortalImportInput) (*PortalImportResult, error) {
	if len(in.DeviceIDs) == 0 && len(in.RegisterMappingIDs) == 0 && len(in.HistoryEntryIDs) == 0 && len(in.AlarmRuleIDs) == 0 {
		return &PortalImportResult{}, nil
	}
	if len(allowedEndpoints) == 0 {
		return nil, api.NewValidationError("attach at least one VPN endpoint to this sub-site before importing resources")
	}

	avail, err := s.ListPortalAvailableResources(ctx, siteID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	devByID := make(map[uuid.UUID]models.Device, len(avail.Devices))
	for _, d := range avail.Devices {
		devByID[d.ID] = d
	}
	mapByID := make(map[uuid.UUID]models.RegisterMapping, len(avail.Mappings))
	for _, m := range avail.Mappings {
		mapByID[m.ID] = m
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
	histSet := make(map[uuid.UUID]struct{})
	ruleSet := make(map[uuid.UUID]struct{})

	for _, id := range in.DeviceIDs {
		if _, ok := devByID[id]; !ok {
			return nil, api.ValidationErrorf("device %s is not eligible for import on this sub-site", id)
		}
		devSet[id] = struct{}{}
	}
	for _, id := range in.RegisterMappingIDs {
		m, ok := mapByID[id]
		if !ok {
			return nil, api.ValidationErrorf("register mapping %s is not eligible for import on this sub-site", id)
		}
		mapSet[id] = struct{}{}
		devSet[m.DeviceID] = struct{}{}
	}
	for _, id := range in.HistoryEntryIDs {
		h, ok := histByID[id]
		if !ok {
			return nil, api.ValidationErrorf("history entry %s is not eligible for import on this sub-site", id)
		}
		histSet[id] = struct{}{}
		mapSet[h.RegisterMappingID] = struct{}{}
		if m, ok := mapByID[h.RegisterMappingID]; ok {
			devSet[m.DeviceID] = struct{}{}
		}
	}
	for _, id := range in.AlarmRuleIDs {
		r, ok := ruleByID[id]
		if !ok {
			return nil, api.ValidationErrorf("alarm rule %s is not eligible for import on this sub-site", id)
		}
		ruleSet[id] = struct{}{}
		mapSet[r.RegisterMappingID] = struct{}{}
		if m, ok := mapByID[r.RegisterMappingID]; ok {
			devSet[m.DeviceID] = struct{}{}
		}
	}

	now := time.Now().UTC()
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if len(devSet) > 0 {
			rows := make([]models.PortalDeviceLink, 0, len(devSet))
			for id := range devSet {
				rows = append(rows, models.PortalDeviceLink{PortalID: portalID, SiteID: siteID, DeviceID: id, CreatedAt: now})
			}
			if _, err := tx.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
				return err
			}
		}
		if len(mapSet) > 0 {
			rows := make([]models.PortalMappingLink, 0, len(mapSet))
			for id := range mapSet {
				rows = append(rows, models.PortalMappingLink{PortalID: portalID, SiteID: siteID, RegisterMappingID: id, CreatedAt: now})
			}
			if _, err := tx.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
				return err
			}
		}
		if len(histSet) > 0 {
			rows := make([]models.PortalHistoryLink, 0, len(histSet))
			for id := range histSet {
				rows = append(rows, models.PortalHistoryLink{PortalID: portalID, SiteID: siteID, HistoryEntryID: id, CreatedAt: now})
			}
			if _, err := tx.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
				return err
			}
		}
		if len(ruleSet) > 0 {
			rows := make([]models.PortalAlarmLink, 0, len(ruleSet))
			for id := range ruleSet {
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
		ImportedDevices:        len(devSet),
		ImportedMappings:       len(mapSet),
		ImportedHistoryEntries: len(histSet),
		ImportedAlarmRules:     len(ruleSet),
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
	if _, err := tx.NewDelete().Model((*models.PortalRegisterWrite)(nil)).
		Where("portal_id = ? AND site_id = ? AND register_mapping_id IN (?)", portalID, siteID, bun.List(mappingIDs)).
		Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.NewDelete().Model((*models.PortalHistoryGrant)(nil)).
		Where("portal_id = ? AND site_id = ? AND register_mapping_id IN (?)", portalID, siteID, bun.List(mappingIDs)).
		Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.NewDelete().Model((*models.PortalAlarmGrant)(nil)).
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

func (s *Service) ListPortalDashboards(ctx context.Context, siteID, portalID uuid.UUID) ([]models.Dashboard, error) {
	var list []models.Dashboard
	err := s.db.NewSelect().Model(&list).
		Relation("Widgets", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.Order("sort_order ASC", "created_at ASC")
		}).
		Where("db.site_id = ? AND db.portal_id = ?", siteID, portalID).
		Order("db.sort_order ASC", "db.created_at ASC").
		Scan(ctx)
	if list == nil {
		list = []models.Dashboard{}
	}
	return list, err
}

func (s *Service) GetPortalWebviewConfig(ctx context.Context, siteID, portalID uuid.UUID) (*PortalWebviewConfig, error) {
	dashes, err := s.ListPortalDashboards(ctx, siteID, portalID)
	if err != nil {
		return nil, err
	}
	var writes []models.PortalRegisterWrite
	if err := s.db.NewSelect().Model(&writes).Where("portal_id = ? AND site_id = ?", portalID, siteID).Scan(ctx); err != nil {
		return nil, err
	}
	writeIDs := make([]uuid.UUID, len(writes))
	for i, w := range writes {
		writeIDs[i] = w.RegisterMappingID
	}
	var hist []models.PortalHistoryGrant
	if err := s.db.NewSelect().Model(&hist).Where("portal_id = ? AND site_id = ?", portalID, siteID).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	if hist == nil {
		hist = []models.PortalHistoryGrant{}
	}
	var alarms []models.PortalAlarmGrant
	if err := s.db.NewSelect().Model(&alarms).Where("portal_id = ? AND site_id = ?", portalID, siteID).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	if alarms == nil {
		alarms = []models.PortalAlarmGrant{}
	}
	return &PortalWebviewConfig{
		Dashboards:         dashes,
		WritableMappingIDs: writeIDs,
		HistoryGrants:      hist,
		AlarmGrants:        alarms,
	}, nil
}

func (s *Service) CreatePortalDashboard(ctx context.Context, siteID, portalID uuid.UUID, name string, isDefault bool, pollIntervalMs int, layout map[string]any) (*models.Dashboard, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return nil, api.NewValidationError("dashboard name must be between 1 and 100 characters")
	}
	if pollIntervalMs == 0 {
		pollIntervalMs = 1000
	}
	if pollIntervalMs < 1000 || pollIntervalMs > 60000 {
		return nil, api.NewValidationError("pollIntervalMs must be between 1000 and 60000")
	}
	if layout == nil {
		layout = map[string]any{}
	}
	if err := validateJSONSize(layout, "layout", maxJSONFieldBytes); err != nil {
		return nil, err
	}

	cnt, err := s.db.NewSelect().Model((*models.Dashboard)(nil)).
		Where("site_id = ? AND portal_id = ?", siteID, portalID).
		Count(ctx)
	if err != nil {
		return nil, err
	}
	if cnt >= maxDashboardsPerSite {
		return nil, fmt.Errorf("%w: at most %d dashboards per site", ErrQuotaExceeded, maxDashboardsPerSite)
	}

	now := time.Now().UTC()
	pid := portalID
	d := &models.Dashboard{
		ID:             uuid.New(),
		SiteID:         siteID,
		PortalID:       &pid,
		Name:           name,
		Layout:         layout,
		IsDefault:      isDefault,
		SortOrder:      int(cnt),
		PollIntervalMs: pollIntervalMs,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if isDefault {
			if _, err := tx.NewUpdate().Model((*models.Dashboard)(nil)).
				Set("is_default = FALSE, updated_at = ?", now).
				Where("site_id = ? AND portal_id = ? AND is_default = TRUE", siteID, portalID).
				Exec(ctx); err != nil {
				return err
			}
		}
		_, err := tx.NewInsert().Model(d).Exec(ctx)
		return err
	})
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, ErrConflict
		}
		return nil, err
	}
	return d, nil
}

func (s *Service) UpdatePortalDashboard(ctx context.Context, siteID, portalID, dashboardID uuid.UUID, name *string, isDefault *bool, sortOrder *int, pollIntervalMs *int, layout map[string]any) (*models.Dashboard, error) {
	d := new(models.Dashboard)
	if err := s.db.NewSelect().Model(d).Where("id = ? AND site_id = ? AND portal_id = ?", dashboardID, siteID, portalID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if name != nil {
		n := strings.TrimSpace(*name)
		if n == "" || len(n) > 100 {
			return nil, api.NewValidationError("dashboard name must be between 1 and 100 characters")
		}
		d.Name = n
	}
	if isDefault != nil {
		d.IsDefault = *isDefault
	}
	if sortOrder != nil {
		d.SortOrder = *sortOrder
	}
	if pollIntervalMs != nil {
		if *pollIntervalMs < 1000 || *pollIntervalMs > 60000 {
			return nil, api.NewValidationError("pollIntervalMs must be between 1000 and 60000")
		}
		d.PollIntervalMs = *pollIntervalMs
	}
	if layout != nil {
		if err := validateJSONSize(layout, "layout", maxJSONFieldBytes); err != nil {
			return nil, err
		}
		d.Layout = layout
	}
	d.UpdatedAt = time.Now().UTC()

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if isDefault != nil && *isDefault {
			if _, err := tx.NewUpdate().Model((*models.Dashboard)(nil)).
				Set("is_default = FALSE").
				Where("site_id = ? AND portal_id = ? AND id <> ?", siteID, portalID, dashboardID).
				Exec(ctx); err != nil {
				return err
			}
		}
		_, err := tx.NewUpdate().Model(d).
			Column("name", "is_default", "sort_order", "poll_interval_ms", "layout", "updated_at").
			WherePK().Exec(ctx)
		return err
	})
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, ErrConflict
		}
		return nil, err
	}
	return d, nil
}

func (s *Service) DeletePortalDashboard(ctx context.Context, siteID, portalID, dashboardID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.Dashboard)(nil)).
		Where("id = ? AND site_id = ? AND portal_id = ?", dashboardID, siteID, portalID).
		Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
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

func (s *Service) CreatePortalWidget(ctx context.Context, siteID, portalID, dashboardID uuid.UUID, allowedEndpoints []string, w *models.Widget) (*models.Widget, error) {
	exists, err := s.db.NewSelect().Model((*models.Dashboard)(nil)).
		Where("id = ? AND site_id = ? AND portal_id = ?", dashboardID, siteID, portalID).
		Exists(ctx)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	refIDs := extractWidgetMappingIDs(w.RegisterMappingID, w.Extra)
	if err := s.verifyPortalMappingsLinked(ctx, siteID, portalID, allowedEndpoints, refIDs); err != nil {
		return nil, err
	}
	return s.CreateWidget(ctx, siteID, dashboardID, w)
}

func (s *Service) UpdatePortalWidget(ctx context.Context, siteID, portalID, widgetID uuid.UUID, allowedEndpoints []string, patch func(*models.Widget)) (*models.Widget, error) {
	w := new(models.Widget)
	if err := s.db.NewSelect().Model(w).
		Join("JOIN dashboards AS db ON db.id = w.dashboard_id").
		Where("w.id = ? AND db.site_id = ? AND db.portal_id = ?", widgetID, siteID, portalID).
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
		Join("JOIN dashboards AS db ON db.id = w.dashboard_id").
		Where("w.id = ? AND db.site_id = ? AND db.portal_id = ?", widgetID, siteID, portalID).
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

func (s *Service) SetPortalRegisterWrites(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, mappingIDs []uuid.UUID) ([]uuid.UUID, error) {
	if err := s.verifyPortalMappingsLinked(ctx, siteID, portalID, allowedEndpoints, mappingIDs); err != nil {
		return nil, err
	}
	seen := make(map[uuid.UUID]struct{}, len(mappingIDs))
	rows := make([]models.PortalRegisterWrite, 0, len(mappingIDs))
	out := make([]uuid.UUID, 0, len(mappingIDs))
	for _, id := range mappingIDs {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		rows = append(rows, models.PortalRegisterWrite{
			PortalID:          portalID,
			SiteID:            siteID,
			RegisterMappingID: id,
			CreatedAt:         time.Now().UTC(),
		})
		out = append(out, id)
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*models.PortalRegisterWrite)(nil)).Where("portal_id = ? AND site_id = ?", portalID, siteID).Exec(ctx); err != nil {
			return err
		}
		if len(rows) > 0 {
			if _, err := tx.NewInsert().Model(&rows).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) SetPortalHistoryGrants(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, grants []PortalHistoryGrantInput) ([]models.PortalHistoryGrant, error) {
	ids := make([]uuid.UUID, len(grants))
	for i, g := range grants {
		ids[i] = g.RegisterMappingID
	}
	if err := s.verifyPortalMappingsLinked(ctx, siteID, portalID, allowedEndpoints, ids); err != nil {
		return nil, err
	}
	seen := make(map[uuid.UUID]struct{}, len(grants))
	rows := make([]models.PortalHistoryGrant, 0, len(grants))
	for _, g := range grants {
		if _, dup := seen[g.RegisterMappingID]; dup {
			continue
		}
		seen[g.RegisterMappingID] = struct{}{}
		rows = append(rows, models.PortalHistoryGrant{
			PortalID:          portalID,
			SiteID:            siteID,
			RegisterMappingID: g.RegisterMappingID,
			DisplayName:       strings.TrimSpace(g.DisplayName),
			GroupLabel:        strings.TrimSpace(g.GroupLabel),
			MaxDaysOverride:   g.MaxDaysOverride,
			CreatedAt:         time.Now().UTC(),
		})
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*models.PortalHistoryGrant)(nil)).Where("portal_id = ? AND site_id = ?", portalID, siteID).Exec(ctx); err != nil {
			return err
		}
		if len(rows) > 0 {
			if _, err := tx.NewInsert().Model(&rows).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *Service) SetPortalAlarmGrants(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, grants []PortalAlarmGrantInput) ([]models.PortalAlarmGrant, error) {
	if len(grants) > 0 {
		if len(allowedEndpoints) == 0 {
			return nil, api.NewValidationError("attach at least one VPN endpoint before granting alarms")
		}
		ruleIDs := make([]uuid.UUID, len(grants))
		for i, g := range grants {
			ruleIDs[i] = g.AlarmRuleID
		}
		var rules []models.AlarmRule
		if err := s.db.NewSelect().Model(&rules).Where("site_id = ? AND id IN (?)", siteID, bun.List(ruleIDs)).Scan(ctx); err != nil {
			return nil, err
		}
		if len(rules) != len(uniqueUUIDs(ruleIDs)) {
			return nil, api.NewValidationError("one or more alarm rules do not exist on this site")
		}
		mapIDs := make([]uuid.UUID, len(rules))
		for i, r := range rules {
			mapIDs[i] = r.RegisterMappingID
		}
		if err := s.verifyPortalMappingsAllowed(ctx, siteID, allowedEndpoints, mapIDs); err != nil {
			return nil, err
		}
	}

	seen := make(map[uuid.UUID]struct{}, len(grants))
	rows := make([]models.PortalAlarmGrant, 0, len(grants))
	for _, g := range grants {
		if _, dup := seen[g.AlarmRuleID]; dup {
			continue
		}
		seen[g.AlarmRuleID] = struct{}{}
		rows = append(rows, models.PortalAlarmGrant{
			PortalID:         portalID,
			SiteID:           siteID,
			AlarmRuleID:      g.AlarmRuleID,
			DisplayName:      strings.TrimSpace(g.DisplayName),
			RegisterAlias:    strings.TrimSpace(g.RegisterAlias),
			AllowAckOverride: g.AllowAckOverride,
			CreatedAt:        time.Now().UTC(),
		})
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*models.PortalAlarmGrant)(nil)).Where("portal_id = ? AND site_id = ?", portalID, siteID).Exec(ctx); err != nil {
			return err
		}
		if len(rows) > 0 {
			if _, err := tx.NewInsert().Model(&rows).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return rows, nil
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
// dashboards that are explicitly linked to portalID AND whose parent device host is inside allowedEndpoints.
func (s *Service) PortalAllowedDashboardMappingIDs(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string) (map[uuid.UUID]struct{}, error) {
	if len(allowedEndpoints) == 0 {
		return map[uuid.UUID]struct{}{}, nil
	}
	dashes, err := s.ListPortalDashboards(ctx, siteID, portalID)
	if err != nil {
		return nil, err
	}
	var candidateIDs []uuid.UUID
	for _, d := range dashes {
		for _, w := range d.Widgets {
			candidateIDs = append(candidateIDs, extractWidgetMappingIDs(w.RegisterMappingID, w.Extra)...)
		}
	}
	candidateIDs = uniqueUUIDs(candidateIDs)
	if len(candidateIDs) == 0 {
		return map[uuid.UUID]struct{}{}, nil
	}

	linked, err := s.ListPortalLinkedResources(ctx, siteID, portalID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	linkedMapSet := make(map[uuid.UUID]struct{}, len(linked.Mappings))
	for _, m := range linked.Mappings {
		linkedMapSet[m.ID] = struct{}{}
	}

	allowed := make(map[uuid.UUID]struct{}, len(candidateIDs))
	for _, id := range candidateIDs {
		if _, ok := linkedMapSet[id]; ok {
			allowed[id] = struct{}{}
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

// PortalWorkspaceData returns dashboards, referenced linked mappings, and normal-site member write capability
// for a sub-site portal scoped strictly to linked registers and attached VPN endpoints.
func (s *Service) PortalWorkspaceData(ctx context.Context, userID uuid.UUID, az *internalclient.SiteAuthzResponse) ([]models.Dashboard, []models.RegisterMapping, bool, error) {
	if az == nil || az.PortalID == nil || !az.WebviewEnabled {
		return []models.Dashboard{}, []models.RegisterMapping{}, false, nil
	}
	siteID := az.SiteID
	portalID := *az.PortalID

	dashes, err := s.ListPortalDashboards(ctx, siteID, portalID)
	if err != nil {
		return nil, nil, false, err
	}
	allowedSet, err := s.PortalAllowedDashboardMappingIDs(ctx, siteID, portalID, az.AllowedEndpoints)
	if err != nil {
		return nil, nil, false, err
	}
	canWrite, err := s.CanUserWrite(ctx, portalID, userID, az)
	if err != nil {
		return nil, nil, false, err
	}

	ids := make([]uuid.UUID, 0, len(allowedSet))
	for id := range allowedSet {
		ids = append(ids, id)
	}
	var mappings []models.RegisterMapping
	if len(ids) > 0 {
		if err := s.db.NewSelect().Model(&mappings).Where("site_id = ? AND id IN (?)", siteID, bun.List(ids)).Order("name ASC").Scan(ctx); err != nil {
			return nil, nil, false, err
		}
	}
	for i := range dashes {
		dashes[i].SiteID = portalID
	}
	return dashes, mappings, canWrite, nil
}

// WritePortalRegister enforces normal-site member write policy (keyed by portalID), link membership, and VPN endpoint containment.
func (s *Service) WritePortalRegister(ctx context.Context, userID uuid.UUID, az *internalclient.SiteAuthzResponse, mappingID uuid.UUID, value float64, pulseMs int) error {
	if az == nil || az.PortalID == nil || !az.WebviewEnabled {
		return ErrWriteForbidden
	}
	canWrite, err := s.CanUserWrite(ctx, *az.PortalID, userID, az)
	if err != nil {
		return err
	}
	if !canWrite {
		slog.Warn("portal_register_write_denied", "user_id", userID, "portal_id", *az.PortalID, "mapping_id", mappingID)
		return ErrWriteForbidden
	}
	if err := s.verifyPortalMappingsLinked(ctx, az.SiteID, *az.PortalID, az.AllowedEndpoints, []uuid.UUID{mappingID}); err != nil {
		return ErrWriteForbidden
	}
	execAuthz := &internalclient.SiteAuthzResponse{
		Allowed:        true,
		Role:           "SITE_OPERATOR",
		IsActive:       az.IsActive,
		WebviewEnabled: true,
	}
	return s.WriteRegister(ctx, az.SiteID, userID, execAuthz, mappingID, value, pulseMs)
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
	allowed, err := s.portalAllowedHistoryMappingIDs(ctx, az)
	if err != nil {
		return nil, err
	}
	if len(allowed) == 0 {
		return &HistoryQueryResponse{From: from, To: to, Resolution: "raw", Series: []HistorySeries{}}, nil
	}
	filteredIDs := make([]uuid.UUID, 0, len(mappingIDs))
	if len(mappingIDs) == 0 {
		for id := range allowed {
			filteredIDs = append(filteredIDs, id)
		}
	} else {
		for _, id := range mappingIDs {
			if _, ok := allowed[id]; ok {
				filteredIDs = append(filteredIDs, id)
			}
		}
	}
	if len(filteredIDs) == 0 {
		return &HistoryQueryResponse{From: from, To: to, Resolution: "raw", Series: []HistorySeries{}}, nil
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

func (s *Service) listPortalAlarmEventsWithActive(ctx context.Context, az *internalclient.SiteAuthzResponse, filter AlarmEventFilter) ([]activeAlarmRow, []AlarmEventView, error) {
	if az == nil || az.PortalID == nil || !az.WebviewEnabled {
		return nil, []AlarmEventView{}, nil
	}
	allowed, err := s.portalLinkedAlarmRuleIDs(ctx, az.SiteID, *az.PortalID, az.AllowedEndpoints)
	if err != nil {
		return nil, nil, err
	}
	if len(allowed) == 0 {
		return nil, []AlarmEventView{}, nil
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
		return nil, nil, err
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
		return nil, nil, err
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
		out = append(out, projectAlarmViewForPortal(s.ToAlarmEventView(ev), *az.PortalID, az.DisplayName, hideOp))
	}
	return active, out, nil
}

func (s *Service) ListPortalAlarmEvents(ctx context.Context, az *internalclient.SiteAuthzResponse, filter AlarmEventFilter) ([]AlarmEventView, AlarmSummary, error) {
	active, out, err := s.listPortalAlarmEventsWithActive(ctx, az, filter)
	if err != nil {
		return nil, AlarmSummary{}, err
	}
	return out, summarizeActiveAlarms(active), nil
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
			if _, err := tx.NewUpdate().Model((*models.Dashboard)(nil)).
				Set("sort_order = ?, updated_at = NOW()", idx).
				Where("id = ? AND site_id = ? AND portal_id = ?", id, siteID, portalID).
				Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) ReorderPortalWidgets(ctx context.Context, siteID, portalID, dashboardID uuid.UUID, orderedIDs []uuid.UUID) error {
	exists, err := s.db.NewSelect().Model((*models.Dashboard)(nil)).
		Where("id = ? AND site_id = ? AND portal_id = ?", dashboardID, siteID, portalID).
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

// DeletePortalData disconnects portal WebSocket clients and purges all portal-owned dashboards, links, and member policies.
func (s *Service) DeletePortalData(ctx context.Context, portalID uuid.UUID) error {
	if s.hub != nil {
		s.hub.DisconnectPortal(portalID)
	}
	if s.db == nil {
		return nil
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, m := range []any{
			(*models.PortalAlarmLink)(nil),
			(*models.PortalHistoryLink)(nil),
			(*models.PortalMappingLink)(nil),
			(*models.PortalDeviceLink)(nil),
			(*models.PortalAlarmGrant)(nil),
			(*models.PortalHistoryGrant)(nil),
			(*models.PortalRegisterWrite)(nil),
			(*models.Dashboard)(nil),
		} {
			if _, err := tx.NewDelete().Model(m).Where("portal_id = ?", portalID).Exec(ctx); err != nil {
				return err
			}
		}
		_, err := tx.NewDelete().Model((*models.MemberPolicy)(nil)).Where("site_id = ?", portalID).Exec(ctx)
		return err
	})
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
