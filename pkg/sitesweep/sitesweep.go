// Package sitesweep removes a service's local data for sites that core-iam no longer knows. It is the safety net
// behind core-iam's best-effort site-delete cleanup calls, shared so every service sweeps the same way.
package sitesweep

import (
	"context"
	"log/slog"
	"sync"

	"github.com/google/uuid"
)

// Sweeper remembers which sites were unknown on the previous run. The zero value is ready to use.
type Sweeper struct {
	mu       sync.Mutex
	suspects map[uuid.UUID]struct{}
}

// Run calls deleteSite for every site in local that is missing from known on this run and was already missing on
// the previous one. Runs are an hour apart, so two consecutive misses keep a site created moments ago (not yet in
// the 15 s runtime-state sync) from being taken for an orphan, whatever the data source. known must come from a
// successful sync; an empty set means "not synced yet" and sweeps nothing.
func (s *Sweeper) Run(ctx context.Context, known map[uuid.UUID]struct{}, local []uuid.UUID, deleteSite func(context.Context, uuid.UUID) error) {
	if len(known) == 0 {
		return
	}
	candidates := make(map[uuid.UUID]struct{})
	for _, id := range local {
		if _, ok := known[id]; !ok {
			candidates[id] = struct{}{}
		}
	}
	s.mu.Lock()
	previous := s.suspects
	s.suspects = candidates
	s.mu.Unlock()

	for id := range candidates {
		if _, ok := previous[id]; !ok {
			continue
		}
		slog.Info("sweeping_orphaned_site_data", "site_id", id)
		if err := deleteSite(ctx, id); err != nil {
			slog.Warn("sweep_orphaned_site_failed", "site_id", id, "error", err)
		}
	}
}
