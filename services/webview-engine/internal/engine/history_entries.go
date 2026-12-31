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

	wdb "wiredeck/pkg/db"
	"wiredeck/services/webview-engine/internal/models"
)

// History entries (per-register key, poll interval, retention)

func (s *Service) ListHistoryEntries(ctx context.Context, siteID uuid.UUID) ([]models.HistoryEntry, error) {
	var list []models.HistoryEntry
	err := s.db.NewSelect().Model(&list).Where("site_id = ?", siteID).Order("created_at ASC").Scan(ctx)
	return list, err
}

func (s *Service) CreateHistoryEntry(ctx context.Context, siteID, mappingID uuid.UUID, pollSec, retentionDays int) (*models.HistoryEntry, error) {
	lim, err := s.requireSiteLimits(siteID)
	if err != nil {
		return nil, err
	}
	maxEntries := effectiveMaxHistoryPerDevice(lim)
	if pollSec < 1 {
		pollSec = 60
		if lim.MinHistoryPollSeconds != nil && pollSec < *lim.MinHistoryPollSeconds {
			pollSec = *lim.MinHistoryPollSeconds
		}
	}
	if lim.MinHistoryPollSeconds != nil && pollSec < *lim.MinHistoryPollSeconds {
		return nil, fmt.Errorf("%w: minimum history poll interval for this site is %d seconds", ErrQuotaExceeded, *lim.MinHistoryPollSeconds)
	}
	if retentionDays < 1 {
		retentionDays = 30
		if lim.MaxHistoryRetentionDays != nil && retentionDays > *lim.MaxHistoryRetentionDays {
			retentionDays = *lim.MaxHistoryRetentionDays
		}
	}
	if lim.MaxHistoryRetentionDays != nil && retentionDays > *lim.MaxHistoryRetentionDays {
		return nil, fmt.Errorf("%w: maximum history retention for this site is %d days", ErrQuotaExceeded, *lim.MaxHistoryRetentionDays)
	}
	now := time.Now().UTC()
	he := &models.HistoryEntry{
		ID:                  uuid.New(),
		SiteID:              siteID,
		RegisterMappingID:   mappingID,
		PollIntervalSeconds: pollSec,
		RetentionDays:       retentionDays,
		IsActive:            true,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := wdb.LockSiteQuota(ctx, tx, siteID, "history_entries"); err != nil {
			return err
		}
		var targetDeviceID uuid.UUID
		if err := tx.NewSelect().Model((*models.RegisterMapping)(nil)).
			Column("device_id").
			Where("id = ? AND site_id = ?", mappingID, siteID).Scan(ctx, &targetDeviceID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		entryCount, err := tx.NewSelect().Model((*models.HistoryEntry)(nil)).
			Join("JOIN register_mappings AS rm ON rm.id = he.register_mapping_id").
			Where("he.site_id = ? AND rm.device_id = ?", siteID, targetDeviceID).Count(ctx)
		if err != nil {
			return err
		}
		if int(entryCount) >= maxEntries {
			return fmt.Errorf("%w: device history limit reached (%d/%d)", ErrQuotaExceeded, entryCount, maxEntries)
		}
		if _, err := tx.NewInsert().Model(he).Exec(ctx); err != nil {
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
	return he, nil
}

func (s *Service) UpdateHistoryEntry(ctx context.Context, siteID, entryID uuid.UUID, pollSec *int, retentionDays *int, isActive *bool) (*models.HistoryEntry, error) {
	he := new(models.HistoryEntry)
	if err := s.db.NewSelect().Model(he).Where("id = ? AND site_id = ?", entryID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	lim, err := s.requireSiteLimits(siteID)
	if err != nil {
		return nil, err
	}
	if pollSec != nil {
		// Allow preserving an unchanged legacy interval (e.g. when pausing an older entry);
		// runtime clamping in the scheduler/ingester still enforces MinHistoryPollSeconds.
		if lim.MinHistoryPollSeconds != nil && *pollSec < *lim.MinHistoryPollSeconds && *pollSec != he.PollIntervalSeconds {
			return nil, fmt.Errorf("%w: minimum history poll interval for this site is %d seconds", ErrQuotaExceeded, *lim.MinHistoryPollSeconds)
		}
		he.PollIntervalSeconds = *pollSec
	}
	if retentionDays != nil {
		if lim.MaxHistoryRetentionDays != nil && *retentionDays > *lim.MaxHistoryRetentionDays && *retentionDays != he.RetentionDays {
			return nil, fmt.Errorf("%w: maximum history retention for this site is %d days", ErrQuotaExceeded, *lim.MaxHistoryRetentionDays)
		}
		he.RetentionDays = *retentionDays
	}
	if isActive != nil {
		he.IsActive = *isActive
	}
	he.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(he).WherePK().Exec(ctx); err != nil {
		return nil, err
	}
	s.reloadAsync()
	return he, nil
}

func (s *Service) DeleteHistoryEntry(ctx context.Context, siteID, entryID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.HistoryEntry)(nil)).
		Where("id = ? AND site_id = ?", entryID, siteID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.reloadAsync()
	return nil
}
