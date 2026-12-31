package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	wdb "wiredeck/pkg/db"
	"wiredeck/services/webview-engine/internal/models"
)

// FilterSiteMappingIDs returns only the subset of ids that belong to siteID.
func (s *Service) FilterSiteMappingIDs(ctx context.Context, siteID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	uniq := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniq = append(uniq, id)
	}
	var allowed []uuid.UUID
	if err := s.db.NewSelect().
		Table("register_mappings").
		Column("id").
		Where("site_id = ? AND id IN (?)", siteID, bun.List(uniq)).
		Scan(ctx, &allowed); err != nil {
		return nil, err
	}
	return allowed, nil
}

// Register mappings CRUD (protocolAttributes validated by provider)

func (s *Service) ListMappings(ctx context.Context, siteID uuid.UUID) ([]models.RegisterMapping, error) {
	var list []models.RegisterMapping
	err := s.db.NewSelect().Model(&list).Where("site_id = ?", siteID).Order("name ASC").Scan(ctx)
	return list, err
}

func (s *Service) CreateMapping(ctx context.Context, siteID, deviceID uuid.UUID, name string, rawAttrs map[string]any) (*models.RegisterMapping, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" || len(trimmedName) > 100 {
		return nil, api.NewValidationError("register name must be between 1 and 100 characters")
	}
	dev := new(models.Device)
	if err := s.db.NewSelect().Model(dev).Where("id = ? AND site_id = ?", deviceID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	prov, err := s.providers.Get(dev.Protocol)
	if err != nil {
		return nil, api.WrapValidationError(err)
	}
	normAttrs, err := prov.ValidateAttributes(rawAttrs)
	if err != nil {
		return nil, api.WrapValidationError(err)
	}
	lim, err := s.requireSiteLimits(siteID)
	if err != nil {
		return nil, err
	}
	maxRegs := effectiveMaxMappingsPerDevice(lim)

	now := time.Now().UTC()
	m := &models.RegisterMapping{
		ID:                 uuid.New(),
		DeviceID:           deviceID,
		SiteID:             siteID,
		Name:               trimmedName,
		ProtocolAttributes: normAttrs,
		IsActive:           true,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := wdb.LockSiteQuota(ctx, tx, siteID, "mappings"); err != nil {
			return err
		}
		mapCount, err := tx.NewSelect().Model((*models.RegisterMapping)(nil)).
			Where("site_id = ? AND device_id = ?", siteID, deviceID).Count(ctx)
		if err != nil {
			return err
		}
		if int(mapCount) >= maxRegs {
			return fmt.Errorf("%w: device register limit reached (%d/%d)", ErrQuotaExceeded, mapCount, maxRegs)
		}
		if _, err := tx.NewInsert().Model(m).Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return ErrConflict
			}
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}
	s.reloadAsync()
	return m, nil
}

type UpdateMappingInput struct {
	DeviceID           *uuid.UUID
	Name               *string
	ProtocolAttributes map[string]any
	IsActive           *bool
}

func (s *Service) UpdateMapping(ctx context.Context, siteID, mappingID uuid.UUID, in UpdateMappingInput) (*models.RegisterMapping, error) {
	m := new(models.RegisterMapping)
	if err := s.db.NewSelect().Model(m).Where("id = ? AND site_id = ?", mappingID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	origDeviceID := m.DeviceID
	if in.DeviceID != nil {
		m.DeviceID = *in.DeviceID
	}
	deviceChanged := m.DeviceID != origDeviceID
	dev := new(models.Device)
	if err := s.db.NewSelect().Model(dev).Where("id = ? AND site_id = ?", m.DeviceID, siteID).Scan(ctx); err != nil {
		return nil, ErrNotFound
	}
	if in.Name != nil {
		trimmedName := strings.TrimSpace(*in.Name)
		if trimmedName == "" || len(trimmedName) > 100 {
			return nil, api.NewValidationError("register name must be between 1 and 100 characters")
		}
		m.Name = trimmedName
	}
	if in.ProtocolAttributes != nil {
		prov, err := s.providers.Get(dev.Protocol)
		if err != nil {
			return nil, api.WrapValidationError(err)
		}
		normAttrs, err := prov.ValidateAttributes(in.ProtocolAttributes)
		if err != nil {
			return nil, api.WrapValidationError(err)
		}
		m.ProtocolAttributes = normAttrs
	}
	if in.IsActive != nil {
		m.IsActive = *in.IsActive
	}
	m.UpdatedAt = time.Now().UTC()

	if deviceChanged {
		lim, err := s.requireSiteLimits(siteID)
		if err != nil {
			return nil, err
		}
		maxRegs := effectiveMaxMappingsPerDevice(lim)
		maxHists := effectiveMaxHistoryPerDevice(lim)
		if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if err := wdb.LockSiteQuota(ctx, tx, siteID, "mappings"); err != nil {
				return err
			}
			if err := wdb.LockSiteQuota(ctx, tx, siteID, "history_entries"); err != nil {
				return err
			}
			mapCount, err := tx.NewSelect().Model((*models.RegisterMapping)(nil)).
				Where("site_id = ? AND device_id = ?", siteID, m.DeviceID).Count(ctx)
			if err != nil {
				return err
			}
			if int(mapCount) >= maxRegs {
				return fmt.Errorf("%w: device register limit reached (%d/%d)", ErrQuotaExceeded, mapCount, maxRegs)
			}
			hasHistory, err := tx.NewSelect().Model((*models.HistoryEntry)(nil)).
				Where("site_id = ? AND register_mapping_id = ?", siteID, m.ID).Exists(ctx)
			if err != nil {
				return err
			}
			if hasHistory {
				histCount, err := tx.NewSelect().Model((*models.HistoryEntry)(nil)).
					Join("JOIN register_mappings AS rm ON rm.id = he.register_mapping_id").
					Where("he.site_id = ? AND rm.device_id = ?", siteID, m.DeviceID).
					Count(ctx)
				if err != nil {
					return err
				}
				if int(histCount) >= maxHists {
					return fmt.Errorf("%w: device history limit reached (%d/%d)", ErrQuotaExceeded, histCount, maxHists)
				}
			}
			if _, err := tx.NewUpdate().Model(m).
				Column("device_id", "name", "protocol_attributes", "is_active", "updated_at").
				WherePK().Exec(ctx); err != nil {
				if strings.Contains(err.Error(), "duplicate key") {
					return ErrConflict
				}
				return err
			}
			return nil
		}); err != nil {
			return nil, err
		}
	} else {
		if _, err := s.db.NewUpdate().Model(m).
			Column("device_id", "name", "protocol_attributes", "is_active", "updated_at").
			WherePK().Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return nil, ErrConflict
			}
			return nil, err
		}
	}
	s.reloadAsync()
	return m, nil
}

func (s *Service) DeleteMapping(ctx context.Context, siteID, mappingID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.RegisterMapping)(nil)).
		Where("id = ? AND site_id = ?", mappingID, siteID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if s.alarmEng != nil {
		_ = s.alarmEng.ReloadRules(ctx)
	}
	s.reloadAsync()
	return nil
}

// TestRead performs a live single-register read via the device's protocol Provider.
func (s *Service) TestRead(ctx context.Context, siteID, mappingID uuid.UUID) (*ValueSample, error) {
	m := new(models.RegisterMapping)
	if err := s.db.NewSelect().Model(m).Where("id = ? AND site_id = ?", mappingID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	dev := new(models.Device)
	if err := s.db.NewSelect().Model(dev).Where("id = ?", m.DeviceID).Scan(ctx); err != nil {
		return nil, ErrNotFound
	}
	prov, err := s.providers.Get(dev.Protocol)
	if err != nil {
		return nil, err
	}
	val, err := prov.ReadOne(ctx, *dev, *m)
	if err != nil {
		return &ValueSample{SiteID: siteID, MappingID: mappingID, Quality: QualityBad, Error: err.Error(), Timestamp: time.Now().UTC()}, nil
	}
	sample := ValueSample{SiteID: siteID, MappingID: mappingID, Value: &val, Quality: QualityGood, Timestamp: time.Now().UTC()}
	s.hub.Publish([]ValueSample{sample})
	return &sample, nil
}

// dataTypeOf returns the normalized dataType stored in a mapping's protocol attributes.
func dataTypeOf(m models.RegisterMapping) string {
	dt, _ := m.ProtocolAttributes["dataType"].(string)
	return dt
}
