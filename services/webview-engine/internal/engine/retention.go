package engine

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"

	"wiredeck/services/webview-engine/internal/history"
	"wiredeck/services/webview-engine/internal/models"
)

// alarmEventRetention is how long CLEARED alarm events are kept; ACTIVE events are never purged.
const alarmEventRetention = 365 * 24 * time.Hour

// PurgeOldAlarmEvents deletes CLEARED alarm events triggered more than alarmEventRetention ago.
func (s *Service) PurgeOldAlarmEvents(ctx context.Context) {
	if s.db == nil {
		return
	}
	res, err := s.db.NewDelete().Model((*models.AlarmEvent)(nil)).
		Where("state = ? AND triggered_at < ?", models.AlarmStateCleared, time.Now().UTC().Add(-alarmEventRetention)).
		Exec(ctx)
	if err != nil {
		slog.Warn("alarm_event_retention_purge_failed", "error", err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		slog.Info("alarm_event_retention_purged", "deleted", n)
	}
}

// Per-entry history retention is enforced loosely: deletes on compressed chunks cost CPU and I/O, storage is cheap.
// Pruning runs weekly, batches every entry with the same retention into one statement per table, and keeps a week
// of slack so each chunk is touched about once. Data lives 7-14 days past its retention.
const (
	historyPruneEvery = 7 * 24 * time.Hour
	historyPruneSlack = 7 * 24 * time.Hour
)

type historyPrune struct {
	cutoff     time.Time
	mappingIDs []uuid.UUID
	raw        bool // raw rows too; from RawRetention on, the global raw policy is already at least as strict
}

// planHistoryPrunes groups entries by retention. Entries at or beyond the global aggregate retention need nothing.
func planHistoryPrunes(entries []models.HistoryEntry, now time.Time) []historyPrune {
	byDays := make(map[int][]uuid.UUID)
	for _, he := range entries {
		keep := time.Duration(he.RetentionDays) * 24 * time.Hour
		if keep >= history.AggregateRetention {
			continue
		}
		byDays[he.RetentionDays] = append(byDays[he.RetentionDays], he.RegisterMappingID)
	}
	days := make([]int, 0, len(byDays))
	for d := range byDays {
		days = append(days, d)
	}
	slices.Sort(days)
	plan := make([]historyPrune, 0, len(days))
	for _, d := range days {
		keep := time.Duration(d) * 24 * time.Hour
		plan = append(plan, historyPrune{
			cutoff:     now.UTC().Add(-keep - historyPruneSlack).Truncate(24 * time.Hour),
			mappingIDs: byDays[d],
			raw:        keep < history.RawRetention,
		})
	}
	return plan
}

// PruneExpiredHistory is called hourly but only does work once per historyPruneEvery (and once after a restart).
func (s *Service) PruneExpiredHistory(ctx context.Context) {
	histStore := s.getHistoryStore()
	if histStore == nil || s.db == nil {
		return
	}
	if !s.lastHistoryPrune.IsZero() && time.Since(s.lastHistoryPrune) < historyPruneEvery {
		return
	}
	var entries []models.HistoryEntry
	if err := s.db.NewSelect().Model(&entries).Column("site_id", "register_mapping_id", "retention_days").Scan(ctx); err != nil {
		slog.Warn("history_prune_list_failed", "error", err)
		return
	}
	// A site's history retention limit caps the retention of each of its entries.
	for i := range entries {
		if lim := s.siteLimits(entries[i].SiteID); lim.MaxHistoryRetentionDays != nil && *lim.MaxHistoryRetentionDays > 0 && *lim.MaxHistoryRetentionDays < entries[i].RetentionDays {
			entries[i].RetentionDays = *lim.MaxHistoryRetentionDays
		}
	}
	s.lastHistoryPrune = time.Now()
	for _, p := range planHistoryPrunes(entries, time.Now()) {
		if err := histStore.PruneMappingsBefore(ctx, p.mappingIDs, p.cutoff, p.raw); err != nil {
			slog.Warn("history_prune_failed", "cutoff", p.cutoff, "mappings", len(p.mappingIDs), "error", err)
			continue
		}
		slog.Info("history_pruned", "cutoff", p.cutoff, "mappings", len(p.mappingIDs), "raw", p.raw)
	}
}
