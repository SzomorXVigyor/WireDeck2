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

type PortalWebviewConfig struct {
	Dashboards         []models.Dashboard
	WritableMappingIDs []uuid.UUID
	HistoryGrants      []models.PortalHistoryGrant
	AlarmGrants        []models.PortalAlarmGrant
}

// endpointDeviceIDs returns active/configured device IDs on siteID whose host falls inside allowedEndpoints.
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

// ListPortalAvailableResources returns ONLY parent-site devices, register mappings, history entries,
// and alarm rules whose device host belongs to the portal's attached VPN endpoints.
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
		Where("site_id = ? AND device_id IN (?)", siteID, bun.In(devIDs)).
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
			Where("site_id = ? AND register_mapping_id IN (?)", siteID, bun.In(mapIDs)).
			Order("created_at ASC").
			Scan(ctx); err != nil {
			return nil, err
		}
		if err := s.db.NewSelect().Model(&rules).
			Where("site_id = ? AND register_mapping_id IN (?)", siteID, bun.In(mapIDs)).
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

	pid := portalID
	d := &models.Dashboard{
		ID:             uuid.New(),
		SiteID:         siteID,
		PortalID:       &pid,
		Name:           name,
		Layout:         layout,
		IsDefault:      isDefault,
		PollIntervalMs: pollIntervalMs,
	}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if isDefault {
			if _, err := tx.NewUpdate().Model((*models.Dashboard)(nil)).
				Set("is_default = FALSE").
				Where("site_id = ? AND portal_id = ?", siteID, portalID).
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
	if err := s.db.NewSelect().Model(&rows).Where("site_id = ? AND id IN (?)", siteID, bun.In(mappingIDs)).Scan(ctx); err != nil {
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

func extractWidgetMappingIDs(registerMappingID *uuid.UUID, extra map[string]any) []uuid.UUID {
	var ids []uuid.UUID
	if registerMappingID != nil && *registerMappingID != uuid.Nil {
		ids = append(ids, *registerMappingID)
	}
	if extra != nil {
		if rawSeries, ok := extra["series"].([]any); ok {
			for _, item := range rawSeries {
				if m, ok := item.(map[string]any); ok {
					if rawID, ok := m["mappingId"].(string); ok {
						if parsed, err := uuid.Parse(rawID); err == nil {
							ids = append(ids, parsed)
						}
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
	if err := s.verifyPortalMappingsAllowed(ctx, siteID, allowedEndpoints, refIDs); err != nil {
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
	if err := s.verifyPortalMappingsAllowed(ctx, siteID, allowedEndpoints, refIDs); err != nil {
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
	if err := s.verifyPortalMappingsAllowed(ctx, siteID, allowedEndpoints, mappingIDs); err != nil {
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
	if err := s.verifyPortalMappingsAllowed(ctx, siteID, allowedEndpoints, ids); err != nil {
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
		if err := s.db.NewSelect().Model(&rules).Where("site_id = ? AND id IN (?)", siteID, bun.In(ruleIDs)).Scan(ctx); err != nil {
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
// dashboards whose parent device host is currently inside allowedEndpoints.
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
	_, devMap, err := s.endpointDevices(ctx, siteID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	var rows []models.RegisterMapping
	if err := s.db.NewSelect().Model(&rows).Where("site_id = ? AND id IN (?)", siteID, bun.In(candidateIDs)).Scan(ctx); err != nil {
		return nil, err
	}
	allowed := make(map[uuid.UUID]struct{}, len(rows))
	for _, m := range rows {
		if _, ok := devMap[m.DeviceID]; ok {
			allowed[m.ID] = struct{}{}
		}
	}
	return allowed, nil
}

// FilterPortalMappingIDs restricts a portal WebSocket's subscribe request strictly to registers
// bound to that portal's dashboards and currently within its attached VPN endpoints.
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

// PortalWorkspaceData returns dashboards, referenced mappings, and normal-site member write capability
// for a sub-site portal scoped strictly to its attached VPN endpoints.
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
		if err := s.db.NewSelect().Model(&mappings).Where("site_id = ? AND id IN (?)", siteID, bun.In(ids)).Order("name ASC").Scan(ctx); err != nil {
			return nil, nil, false, err
		}
	}
	for i := range dashes {
		dashes[i].SiteID = portalID
	}
	return dashes, mappings, canWrite, nil
}

// WritePortalRegister enforces normal-site member write policy (keyed by portalID) and VPN endpoint containment.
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
	if err := s.verifyPortalMappingsAllowed(ctx, az.SiteID, az.AllowedEndpoints, []uuid.UUID{mappingID}); err != nil {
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
	res, err := s.ListPortalAvailableResources(ctx, az.SiteID, az.AllowedEndpoints)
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

func (s *Service) portalEndpointAlarmRuleIDs(ctx context.Context, siteID uuid.UUID, allowedEndpoints []string) (map[uuid.UUID]struct{}, error) {
	if len(allowedEndpoints) == 0 {
		return map[uuid.UUID]struct{}{}, nil
	}
	res, err := s.ListPortalAvailableResources(ctx, siteID, allowedEndpoints)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]struct{}, len(res.AlarmRules))
	for _, r := range res.AlarmRules {
		out[r.ID] = struct{}{}
	}
	return out, nil
}

func projectAlarmViewForPortal(view AlarmEventView, portalID uuid.UUID, displayName string) AlarmEventView {
	view.SiteID = portalID
	view.SiteName = displayName
	return view
}

// ProjectAlarmForPortalWS filters a live AlarmEventView for one portal WebSocket client.
func (s *Service) ProjectAlarmForPortalWS(ctx context.Context, siteID, portalID uuid.UUID, allowedEndpoints []string, displayName string, _ bool, payload any) (any, bool) {
	ev, ok := payload.(AlarmEventView)
	if !ok || ev.RuleID == nil {
		return nil, false
	}
	allowed, err := s.portalEndpointAlarmRuleIDs(ctx, siteID, allowedEndpoints)
	if err != nil {
		return nil, false
	}
	if _, ok := allowed[*ev.RuleID]; !ok {
		return nil, false
	}
	return projectAlarmViewForPortal(ev, portalID, displayName), true
}

func (s *Service) ListPortalAlarmEvents(ctx context.Context, az *internalclient.SiteAuthzResponse, filter AlarmEventFilter) ([]AlarmEventView, AlarmSummary, error) {
	if az == nil || az.PortalID == nil || !az.WebviewEnabled {
		return []AlarmEventView{}, AlarmSummary{}, nil
	}
	allowed, err := s.portalEndpointAlarmRuleIDs(ctx, az.SiteID, az.AllowedEndpoints)
	if err != nil {
		return nil, AlarmSummary{}, err
	}
	if len(allowed) == 0 {
		return []AlarmEventView{}, AlarmSummary{}, nil
	}
	ruleIDs := make([]uuid.UUID, 0, len(allowed))
	for rid := range allowed {
		ruleIDs = append(ruleIDs, rid)
	}

	var active []struct {
		Severity       string     `bun:"severity"`
		AcknowledgedAt *time.Time `bun:"acknowledged_at"`
	}
	if err := s.db.NewSelect().
		Table("alarm_events").
		Column("severity", "acknowledged_at").
		Where("site_id = ? AND rule_id IN (?) AND state = ?", az.SiteID, bun.In(ruleIDs), models.AlarmStateActive).
		Scan(ctx, &active); err != nil {
		return nil, AlarmSummary{}, err
	}
	var sum AlarmSummary
	sum.ActiveCount = len(active)
	for _, r := range active {
		switch r.Severity {
		case models.AlarmSeverityCritical:
			sum.ActiveCritical++
		case models.AlarmSeverityWarning:
			sum.ActiveWarning++
		case models.AlarmSeverityInfo:
			sum.ActiveInfo++
		}
		if r.AcknowledgedAt == nil {
			sum.UnacknowledgedCount++
		}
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
		Where("site_id = ? AND rule_id IN (?)", az.SiteID, bun.In(ruleIDs))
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
		Limit(limit).
		Offset(offset).
		Scan(ctx, &rows); err != nil {
		return nil, AlarmSummary{}, err
	}

	out := make([]AlarmEventView, 0, len(rows))
	for _, ev := range rows {
		if ev.RuleID == nil {
			continue
		}
		if _, ok := allowed[*ev.RuleID]; !ok {
			continue
		}
		out = append(out, projectAlarmViewForPortal(s.ToAlarmEventView(ev), *az.PortalID, az.DisplayName))
	}
	return out, sum, nil
}

func (s *Service) AcknowledgePortalAlarmEvent(ctx context.Context, az *internalclient.SiteAuthzResponse, eventID, userID uuid.UUID, userEmail, note string) (*AlarmEventView, error) {
	if az == nil || az.PortalID == nil || !az.WebviewEnabled {
		return nil, ErrForbidden
	}
	allowed, err := s.portalEndpointAlarmRuleIDs(ctx, az.SiteID, az.AllowedEndpoints)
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
	proj := projectAlarmViewForPortal(*view, *az.PortalID, az.DisplayName)
	return &proj, nil
}

// Portal operator scope guards so standard SiteWebViewManageView routes operate safely inside
// a sub-site portal's attached VPN endpoints.

func (s *Service) VerifyPortalDeviceAllowed(ctx context.Context, siteID uuid.UUID, allowedEndpoints []string, deviceID uuid.UUID) error {
	_, devMap, err := s.endpointDevices(ctx, siteID, allowedEndpoints)
	if err != nil {
		return err
	}
	if _, ok := devMap[deviceID]; !ok {
		return ErrHostOutOfSubnets
	}
	return nil
}

func (s *Service) VerifyPortalMappingAllowed(ctx context.Context, siteID uuid.UUID, allowedEndpoints []string, mappingID uuid.UUID) error {
	return s.verifyPortalMappingsAllowed(ctx, siteID, allowedEndpoints, []uuid.UUID{mappingID})
}

func (s *Service) VerifyPortalHistoryEntryAllowed(ctx context.Context, siteID uuid.UUID, allowedEndpoints []string, entryID uuid.UUID) error {
	he := new(models.HistoryEntry)
	if err := s.db.NewSelect().Model(he).Where("id = ? AND site_id = ?", entryID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	return s.verifyPortalMappingsAllowed(ctx, siteID, allowedEndpoints, []uuid.UUID{he.RegisterMappingID})
}

func (s *Service) VerifyPortalAlarmRuleAllowed(ctx context.Context, siteID uuid.UUID, allowedEndpoints []string, ruleID uuid.UUID) error {
	r := new(models.AlarmRule)
	if err := s.db.NewSelect().Model(r).Where("id = ? AND site_id = ?", ruleID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	return s.verifyPortalMappingsAllowed(ctx, siteID, allowedEndpoints, []uuid.UUID{r.RegisterMappingID})
}

func (s *Service) ListPortalAlarmRuleViews(ctx context.Context, siteID uuid.UUID, allowedEndpoints []string) ([]AlarmRuleView, error) {
	allowed, err := s.portalEndpointAlarmRuleIDs(ctx, siteID, allowedEndpoints)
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

// DeletePortalData disconnects portal WebSocket clients and purges all portal-owned dashboards and grants.
func (s *Service) DeletePortalData(ctx context.Context, portalID uuid.UUID) error {
	if s.hub != nil {
		s.hub.DisconnectPortal(portalID)
	}
	if s.db == nil {
		return nil
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, m := range []any{
			(*models.PortalAlarmGrant)(nil),
			(*models.PortalHistoryGrant)(nil),
			(*models.PortalRegisterWrite)(nil),
			(*models.Dashboard)(nil),
		} {
			if _, err := tx.NewDelete().Model(m).Where("portal_id = ?", portalID).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

// HandlePortalEndpointsChanged drops live WebSocket clients on portalID so they re-subscribe
// strictly within the newly updated VPN endpoint allowlist.
func (s *Service) HandlePortalEndpointsChanged(ctx context.Context, portalID uuid.UUID) {
	if s.hub != nil {
		s.hub.DisconnectPortal(portalID)
	}
}

// mergeAlarmEventsGlobal sorts combined physical-site and portal alarm views consistently.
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

// formatPortalAuthzErr wraps sentinel errors cleanly for Huma mapping.
func formatPortalErr(msg string) error {
	return fmt.Errorf("%w: %s", ErrForbidden, msg)
}
