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

func (s *Service) DeleteSiteData(ctx context.Context, siteID uuid.UUID) error {
	s.DrainSite(siteID)
	if s.alarmEng != nil {
		s.alarmEng.PurgeSiteMemory(siteID)
		s.alarmEng.DeleteSitePendingStates(ctx, siteID)
	}
	if s.db != nil {
		if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, model := range []any{
				(*models.WebviewWriteAudit)(nil),
				(*models.AlarmEvent)(nil),
				(*models.AlarmRule)(nil),
				(*models.HistoryEntry)(nil),
				(*models.Dashboard)(nil),
				(*models.Device)(nil),
			} {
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

// SweepOrphanedSites removes residual OLTP and TSDB data for sites that no longer exist in core-iam
// (e.g. if a previous site-delete hook failed while webview-engine or TSDB was temporarily down).
// SweepOrphanedSites deletes local data of sites core-iam no longer knows (known comes from the last successful
// runtime-state sync), covering a site-delete cleanup call that never arrived.
func (s *Service) SweepOrphanedSites(ctx context.Context, known map[uuid.UUID]struct{}) {
	if s.db == nil {
		return
	}
	var localIDs []uuid.UUID
	if err := s.db.NewRaw(`
		SELECT DISTINCT site_id FROM devices
		UNION
		SELECT DISTINCT site_id FROM dashboards
		UNION
		SELECT DISTINCT site_id FROM alarm_rules
		UNION
		SELECT DISTINCT site_id FROM alarm_events
		UNION
		SELECT DISTINCT site_id FROM history_entries
		UNION
		SELECT DISTINCT site_id FROM webview_write_audits
	`).Scan(ctx, &localIDs); err != nil {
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
