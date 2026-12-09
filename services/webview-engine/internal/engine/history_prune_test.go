package engine

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/services/webview-engine/internal/models"
)

func TestPlanHistoryPrunesBatchesByRetentionWithSlack(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 30, 0, 0, time.UTC)
	a, b, c, d, e := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	plan := planHistoryPrunes([]models.HistoryEntry{
		{RegisterMappingID: a, RetentionDays: 7},
		{RegisterMappingID: b, RetentionDays: 90},
		{RegisterMappingID: c, RetentionDays: 7},
		{RegisterMappingID: d, RetentionDays: 365}, // global 1y policy covers it
		{RegisterMappingID: e, RetentionDays: 30},
	}, now)

	if len(plan) != 3 {
		t.Fatalf("got %d batches, want 3 (7d, 30d, 90d)", len(plan))
	}
	want := []struct {
		ids    int
		cutoff time.Time
		raw    bool
	}{
		{2, time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), true}, // 7d + 7d slack, raw too
		{1, time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), false}, // 30d: raw left to the global 30d policy
		{1, time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC), false},  // 90d
	}
	for i, w := range want {
		p := plan[i]
		if len(p.mappingIDs) != w.ids || !p.cutoff.Equal(w.cutoff) || p.raw != w.raw {
			t.Fatalf("batch %d = {%d ids, %v, raw=%v}, want {%d, %v, %v}", i, len(p.mappingIDs), p.cutoff, p.raw, w.ids, w.cutoff, w.raw)
		}
	}
}
