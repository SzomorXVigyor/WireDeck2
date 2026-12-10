package sitesweep

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestRunSweepsOnlySitesUnknownOnTwoConsecutiveRuns(t *testing.T) {
	var sw Sweeper
	known, gone, fresh := uuid.New(), uuid.New(), uuid.New()
	var deleted []uuid.UUID
	del := func(_ context.Context, id uuid.UUID) error { deleted = append(deleted, id); return nil }

	sw.Run(context.Background(), map[uuid.UUID]struct{}{known: {}}, []uuid.UUID{known, gone, fresh}, del)
	if len(deleted) != 0 {
		t.Fatalf("first sighting deleted %v", deleted)
	}
	// An hour later the new site has synced; the deleted one is still unknown.
	sw.Run(context.Background(), map[uuid.UUID]struct{}{known: {}, fresh: {}}, []uuid.UUID{known, gone, fresh}, del)
	if len(deleted) != 1 || deleted[0] != gone {
		t.Fatalf("deleted %v, want only %v", deleted, gone)
	}
	// Before the first sync, nothing is known and nothing is swept (and suspects are kept).
	deleted = nil
	sw.Run(context.Background(), nil, []uuid.UUID{gone}, del)
	if len(deleted) != 0 {
		t.Fatalf("swept without a sync: %v", deleted)
	}
}
