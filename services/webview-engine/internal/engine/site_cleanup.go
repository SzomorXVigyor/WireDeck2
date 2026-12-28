package engine

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/valkey"
	"wiredeck/services/webview-engine/internal/models"
)

var siteOwnedModels = []any{
	(*models.WebviewWriteAudit)(nil),
	(*models.AlarmEvent)(nil),
	(*models.AlarmRule)(nil),
	(*models.HistoryEntry)(nil),
	(*models.Dashboard)(nil),
	(*models.Device)(nil),
}

func (s *Service) DeleteSiteData(ctx context.Context, siteID uuid.UUID) error {
	s.DrainSite(siteID)
	if s.alarmEng != nil {
		s.alarmEng.PurgeSiteMemory(siteID)
		s.alarmEng.DeleteSitePendingStates(ctx, siteID)
	}
	if s.db != nil {
		if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, model := range siteOwnedModels {
				if _, err := tx.NewDelete().Model(model).Where("site_id = ?", siteID).Exec(ctx); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return fmt.Errorf("delete site OLTP data: %w", err)
		}
	}
	if histStore := s.getHistoryStore(); histStore != nil {
		if err := histStore.DeleteSiteHistory(ctx, siteID); err != nil {
			slog.Warn("delete_site_tsdb_history_failed", "site_id", siteID, "error", err)
			return fmt.Errorf("delete site TSDB history: %w", err)
		}
	}
	if s.vk != nil {
		_ = s.vk.Del(ctx,
			valkey.KeyTSDBUsageCache(),
			valkey.KeyWebviewLatest(siteID),
			valkey.KeyWebviewRuntime(siteID),
		)
	}
	s.reloadAsync()
	return nil
}

// SweepOrphanedSites deletes local OLTP and TSDB data for sites core-iam no longer knows
// (known comes from the last successful runtime-state sync), covering a site-delete hook that never arrived.
func (s *Service) SweepOrphanedSites(ctx context.Context, known map[uuid.UUID]struct{}) {
	if s.db == nil {
		return
	}
	var localIDs []uuid.UUID
	var q *bun.SelectQuery
	for _, model := range siteOwnedModels {
		part := s.db.NewSelect().Model(model).Distinct().Column("site_id")
		if q == nil {
			q = part
		} else {
			q = q.Union(part)
		}
	}
	if err := q.Scan(ctx, &localIDs); err != nil {
		slog.Warn("orphan_site_sweep_query_failed", "error", err)
		return
	}
	if histStore := s.getHistoryStore(); histStore != nil {
		if report, err := histStore.GetUsageReport(ctx); err == nil && report != nil {
			for _, st := range report.Sites {
				localIDs = append(localIDs, st.SiteID)
			}
		}
	}
	s.orphanSweep.Run(ctx, known, localIDs, s.DeleteSiteData)
}
