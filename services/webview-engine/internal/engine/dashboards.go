package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	wdb "wiredeck/pkg/db"
	"wiredeck/services/webview-engine/internal/models"
)

// Dashboards and widgets CRUD and reorder

func (s *Service) ListDashboards(ctx context.Context, siteID uuid.UUID) ([]models.Dashboard, error) {
	var list []models.Dashboard
	err := s.db.NewSelect().Model(&list).
		Relation("Widgets", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.Order("sort_order ASC", "created_at ASC")
		}).
		Where("db.site_id = ?", siteID).
		Order("db.sort_order ASC", "db.created_at ASC").
		Scan(ctx)
	return list, err
}

func (s *Service) CreateDashboard(ctx context.Context, siteID uuid.UUID, name string, isDefault bool, pollIntervalMs int, layout map[string]any) (*models.Dashboard, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" || len(trimmedName) > 100 {
		return nil, api.NewValidationError("dashboard name must be between 1 and 100 characters")
	}
	if pollIntervalMs < 1000 {
		pollIntervalMs = 1000
	} else if pollIntervalMs > 60000 {
		pollIntervalMs = 60000
	}
	if layout == nil {
		layout = map[string]any{}
	}
	if err := validateJSONSize(layout, "layout", maxJSONFieldBytes); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	d := &models.Dashboard{
		ID:             uuid.New(),
		SiteID:         siteID,
		Name:           trimmedName,
		Layout:         layout,
		IsDefault:      isDefault,
		PollIntervalMs: pollIntervalMs,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := wdb.LockSiteQuota(ctx, tx, siteID, "dashboards"); err != nil {
			return err
		}
		cnt, err := tx.NewSelect().Model((*models.Dashboard)(nil)).Where("site_id = ?", siteID).Count(ctx)
		if err != nil {
			return err
		}
		if cnt >= maxDashboardsPerSite {
			return fmt.Errorf("%w: at most %d dashboards per site", ErrQuotaExceeded, maxDashboardsPerSite)
		}
		d.SortOrder = int(cnt)
		if isDefault {
			if _, err := tx.NewUpdate().Model((*models.Dashboard)(nil)).
				Set("is_default = FALSE, updated_at = ?", now).
				Where("site_id = ? AND is_default = TRUE", siteID).
				Exec(ctx); err != nil {
				return err
			}
		}
		_, err = tx.NewInsert().Model(d).Exec(ctx)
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

func (s *Service) UpdateDashboard(ctx context.Context, siteID, dashboardID uuid.UUID, name *string, isDefault *bool, sortOrder *int, pollIntervalMs *int, layout map[string]any) (*models.Dashboard, error) {
	d := new(models.Dashboard)
	if err := s.db.NewSelect().Model(d).Where("id = ? AND site_id = ?", dashboardID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if name != nil {
		trimmedName := strings.TrimSpace(*name)
		if trimmedName == "" || len(trimmedName) > 100 {
			return nil, api.NewValidationError("dashboard name must be between 1 and 100 characters")
		}
		d.Name = trimmedName
	}
	if isDefault != nil {
		d.IsDefault = *isDefault
	}
	if sortOrder != nil {
		d.SortOrder = *sortOrder
	}
	if pollIntervalMs != nil {
		v := *pollIntervalMs
		if v < 1000 {
			v = 1000
		} else if v > 60000 {
			v = 60000
		}
		d.PollIntervalMs = v
	}
	if layout != nil {
		if err := validateJSONSize(layout, "layout", maxJSONFieldBytes); err != nil {
			return nil, err
		}
		d.Layout = layout
	}
	now := time.Now().UTC()
	d.UpdatedAt = now
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if isDefault != nil && *isDefault {
			if _, err := tx.NewUpdate().Model((*models.Dashboard)(nil)).
				Set("is_default = FALSE, updated_at = ?", now).
				Where("site_id = ? AND id <> ? AND is_default = TRUE", siteID, dashboardID).
				Exec(ctx); err != nil {
				return err
			}
		}
		_, err := tx.NewUpdate().Model(d).
			Column("name", "layout", "is_default", "sort_order", "poll_interval_ms", "updated_at").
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

func (s *Service) ReorderDashboards(ctx context.Context, siteID uuid.UUID, orderedIDs []uuid.UUID) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now().UTC()
		for idx, id := range orderedIDs {
			if _, err := tx.NewUpdate().Model((*models.Dashboard)(nil)).
				Set("sort_order = ?, updated_at = ?", idx, now).
				Where("id = ? AND site_id = ?", id, siteID).
				Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) DeleteDashboard(ctx context.Context, siteID, dashboardID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.Dashboard)(nil)).
		Where("id = ? AND site_id = ?", dashboardID, siteID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func validateWidgetConfig(w *models.Widget) error {
	w.Name = strings.TrimSpace(w.Name)
	if w.Name == "" || len(w.Name) > 100 {
		return api.NewValidationError("tile title must be between 1 and 100 characters")
	}
	if err := validateJSONSize(w.Style, "style", maxJSONFieldBytes); err != nil {
		return err
	}
	if err := validateJSONSize(w.Extra, "extra", maxJSONFieldBytes); err != nil {
		return err
	}
	switch w.WidgetType {
	case "multistate_display", "multistate_selector":
		return validateMultiStateWidgetExtra(w.Extra)
	case "lamp", "display", "switch", "button", "number_input", "graph":
	default:
		return api.ValidationErrorf("tile %q has an unknown type %q", w.Name, w.WidgetType)
	}
	if w.WidgetType != "graph" || w.Extra == nil {
		return nil
	}
	if rawSeries, ok := w.Extra["series"]; ok && rawSeries != nil {
		list, ok := rawSeries.([]any)
		if !ok {
			return api.NewValidationError("graph series must be a list of registers")
		}
		if len(list) == 0 || len(list) > 5 {
			return api.NewValidationError("graph tile supports between 1 and 5 registers")
		}
		seen := make(map[string]struct{}, len(list))
		for _, item := range list {
			entry, ok := item.(map[string]any)
			if !ok {
				return api.NewValidationError("invalid graph series entry")
			}
			rawID, _ := entry["registerMappingId"].(string)
			rawID = strings.TrimSpace(rawID)
			if _, err := uuid.Parse(rawID); err != nil {
				return api.NewValidationError("each graph series must reference a valid register")
			}
			if _, dup := seen[rawID]; dup {
				return api.NewValidationError("duplicate registers are not allowed in the same graph tile")
			}
			seen[rawID] = struct{}{}
			if lbl, ok := entry["label"].(string); ok && len(strings.TrimSpace(lbl)) > 64 {
				return api.NewValidationError("graph series label must be 64 characters or fewer")
			}
			if u, ok := entry["unit"].(string); ok && len(strings.TrimSpace(u)) > 32 {
				return api.NewValidationError("graph series unit must be 32 characters or fewer")
			}
			if rawPrec, ok := entry["precision"]; ok && rawPrec != nil {
				if p, ok := rawPrec.(float64); !ok || math.Trunc(p) != p || p < -5 || p > 5 {
					return api.NewValidationError("graph series precision must be an integer between -5 and 5")
				}
			}
		}
	}
	if rawRange, ok := w.Extra["timeRange"].(string); ok && strings.TrimSpace(rawRange) != "" {
		switch strings.TrimSpace(rawRange) {
		case "5m", "15m", "1h", "6h", "24h", "7d":
		default:
			return api.NewValidationError("graph timeRange must be one of 5m, 15m, 1h, 6h, 24h, 7d")
		}
	}
	yMin, hasMin := w.Extra["yMin"].(float64)
	yMax, hasMax := w.Extra["yMax"].(float64)
	if hasMin && (math.IsNaN(yMin) || math.IsInf(yMin, 0)) {
		return api.NewValidationError("graph Y-axis min must be a finite number")
	}
	if hasMax && (math.IsNaN(yMax) || math.IsInf(yMax, 0)) {
		return api.NewValidationError("graph Y-axis max must be a finite number")
	}
	if hasMin && hasMax && yMin >= yMax {
		return api.NewValidationError("graph Y-axis min must be less than max")
	}
	return nil
}

const maxMultiStateEntries = 10

func isValidWidgetStateColor(raw string) bool {
	c := strings.TrimSpace(raw)
	if c == "" {
		return true
	}
	switch c {
	case "tile_accent", "default", "emerald", "sky", "amber", "rose", "slate", "indigo":
		return true
	}
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		ch := c[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

func toFiniteFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func validateMultiStateWidgetExtra(extra map[string]any) error {
	if extra == nil {
		return api.NewValidationError("multistate tile requires between 1 and 10 states")
	}
	rawStates, ok := extra["states"]
	if !ok || rawStates == nil {
		return api.NewValidationError("multistate tile requires between 1 and 10 states")
	}
	list, ok := rawStates.([]any)
	if !ok {
		return api.NewValidationError("multistate states must be a list")
	}
	if len(list) == 0 || len(list) > maxMultiStateEntries {
		return api.NewValidationError(fmt.Sprintf("multistate tile supports between 1 and %d states", maxMultiStateEntries))
	}
	seenValues := make(map[float64]struct{}, len(list))
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			return api.NewValidationError("invalid multistate entry")
		}
		val, ok := toFiniteFloat64(entry["value"])
		if !ok {
			return api.NewValidationError("each state must define a finite numeric register value")
		}
		if val == 0 {
			val = 0 // normalize -0 to +0 for duplicate checks
		}
		if _, dup := seenValues[val]; dup {
			return api.NewValidationError("duplicate register values are not allowed in the same multistate tile")
		}
		seenValues[val] = struct{}{}

		text, ok := entry["text"].(string)
		if !ok {
			return api.NewValidationError("each state must define a non-empty text label")
		}
		trimmedText := strings.TrimSpace(text)
		if trimmedText == "" || utf8.RuneCountInString(trimmedText) > 64 {
			return api.NewValidationError("state text must be between 1 and 64 characters")
		}
		if rawColor, exists := entry["color"]; exists && rawColor != nil {
			colorStr, ok := rawColor.(string)
			if !ok || !isValidWidgetStateColor(colorStr) {
				return api.NewValidationError("state color must be a valid preset or #rrggbb hex value")
			}
		}
	}
	return nil
}

func collectWidgetMappingIDs(w *models.Widget) ([]uuid.UUID, error) {
	seen := make(map[uuid.UUID]struct{})
	var ids []uuid.UUID
	add := func(id uuid.UUID) {
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if w.RegisterMappingID != nil {
		add(*w.RegisterMappingID)
	}
	if w.Extra != nil {
		if rawSeries, ok := w.Extra["series"]; ok && rawSeries != nil {
			if list, ok := rawSeries.([]any); ok {
				for _, item := range list {
					if entry, ok := item.(map[string]any); ok {
						if rawID, ok := entry["registerMappingId"].(string); ok && strings.TrimSpace(rawID) != "" {
							parsed, err := uuid.Parse(strings.TrimSpace(rawID))
							if err != nil {
								return nil, api.NewValidationError("each graph series must reference a valid register")
							}
							add(parsed)
						}
					}
				}
			}
		}
	}
	return ids, nil
}

func (s *Service) validateWidgetMappingsBelongToSite(ctx context.Context, siteID uuid.UUID, w *models.Widget) error {
	ids, err := collectWidgetMappingIDs(w)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	allowed, err := s.FilterSiteMappingIDs(ctx, siteID, ids)
	if err != nil {
		return err
	}
	if len(allowed) != len(ids) {
		return api.NewValidationError("one or more referenced register mappings do not belong to this site")
	}
	return nil
}

func (s *Service) CreateWidget(ctx context.Context, siteID, dashboardID uuid.UUID, w *models.Widget) (*models.Widget, error) {
	w.ID = uuid.New()
	w.DashboardID = dashboardID
	if err := validateWidgetConfig(w); err != nil {
		return nil, err
	}
	if err := s.validateWidgetMappingsBelongToSite(ctx, siteID, w); err != nil {
		return nil, err
	}
	if w.Style == nil {
		w.Style = map[string]any{}
	}
	if w.Extra == nil {
		w.Extra = map[string]any{}
	}
	w.CreatedAt = time.Now().UTC()
	w.UpdatedAt = w.CreatedAt

	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := wdb.LockSiteQuota(ctx, tx, dashboardID, "widgets"); err != nil {
			return err
		}
		exists, err := tx.NewSelect().Model((*models.Dashboard)(nil)).
			Where("id = ? AND site_id = ?", dashboardID, siteID).Exists(ctx)
		if err != nil || !exists {
			return ErrNotFound
		}
		cnt, err := tx.NewSelect().Model((*models.Widget)(nil)).Where("dashboard_id = ?", dashboardID).Count(ctx)
		if err != nil {
			return err
		}
		if cnt >= maxWidgetsPerDashboard {
			return fmt.Errorf("%w: at most %d widgets per dashboard", ErrQuotaExceeded, maxWidgetsPerDashboard)
		}
		if w.SortOrder == 0 {
			w.SortOrder = int(cnt)
		}
		_, err = tx.NewInsert().Model(w).Exec(ctx)
		return err
	}); err != nil {
		return nil, err
	}
	return w, nil
}

func (s *Service) UpdateWidget(ctx context.Context, siteID, widgetID uuid.UUID, patch func(*models.Widget)) (*models.Widget, error) {
	w := new(models.Widget)
	err := s.db.NewSelect().Model(w).
		Join("JOIN dashboards AS d ON d.id = w.dashboard_id").
		Where("w.id = ? AND d.site_id = ?", widgetID, siteID).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	patch(w)
	if err := validateWidgetConfig(w); err != nil {
		return nil, err
	}
	if err := s.validateWidgetMappingsBelongToSite(ctx, siteID, w); err != nil {
		return nil, err
	}
	w.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(w).
		Column("name", "widget_type", "register_mapping_id", "sort_order", "style", "extra", "updated_at").
		WherePK().Exec(ctx); err != nil {
		return nil, err
	}
	return w, nil
}

func (s *Service) ReorderWidgets(ctx context.Context, siteID, dashboardID uuid.UUID, orderedIDs []uuid.UUID) error {
	exists, err := s.db.NewSelect().Model((*models.Dashboard)(nil)).
		Where("id = ? AND site_id = ?", dashboardID, siteID).Exists(ctx)
	if err != nil || !exists {
		return ErrNotFound
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now().UTC()
		for idx, id := range orderedIDs {
			if _, err := tx.NewUpdate().Model((*models.Widget)(nil)).
				Set("sort_order = ?, updated_at = ?", idx, now).
				Where("id = ? AND dashboard_id = ?", id, dashboardID).
				Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) DeleteWidget(ctx context.Context, siteID, widgetID uuid.UUID) error {
	w := new(models.Widget)
	err := s.db.NewSelect().Model(w).
		Join("JOIN dashboards AS d ON d.id = w.dashboard_id").
		Where("w.id = ? AND d.site_id = ?", widgetID, siteID).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	_, err = s.db.NewDelete().Model((*models.Widget)(nil)).Where("id = ?", widgetID).Exec(ctx)
	return err
}
