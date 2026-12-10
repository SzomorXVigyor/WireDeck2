package orchestrator

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/services/runner-orchestrator/internal/vpnbackend"
)

type removeRecorder struct {
	vpnbackend.VPNBackend // unused methods panic
	mu                    sync.Mutex
	removed               []string
}

func (r *removeRecorder) Remove(_ context.Context, siteID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.removed = append(r.removed, siteID)
	return nil
}

// A push that finishes while a reconcile loop is mid-flight must stop GC from acting on the older snapshot;
// once a later snapshot is taken, GC acts normally.
func TestOrphanGCSkipsSiteTouchedAfterSnapshot(t *testing.T) {
	rec := &removeRecorder{}
	s := &Service{vpnBackend: rec}
	site := uuid.New()

	snapshotAt := time.Now()

	// Concurrent push holds the site lock while the reconcile loop reaches GC.
	push := s.vpnLocks.lock(site)
	gcDone := make(chan struct{})
	go func() {
		s.removeOrphanVPNContainer(context.Background(), site, snapshotAt)
		close(gcDone)
	}()
	select {
	case <-gcDone:
		t.Fatal("GC ran while a push held the site lock")
	case <-time.After(50 * time.Millisecond):
	}
	push.unlock()
	<-gcDone
	if len(rec.removed) != 0 {
		t.Fatalf("GC removed a site pushed after the snapshot: %v", rec.removed)
	}

	// Next cycle: snapshot taken after the push, so the site really is an orphan.
	s.removeOrphanVPNContainer(context.Background(), site, time.Now())
	if len(rec.removed) != 1 || rec.removed[0] != site.String() {
		t.Fatalf("GC did not remove a genuine orphan: %v", rec.removed)
	}
}

func TestSiteLockTryLockYields(t *testing.T) {
	var l siteLocks
	site := uuid.New()
	held := l.lock(site)
	if _, ok := l.tryLock(site); ok {
		t.Fatal("tryLock succeeded while the site lock was held")
	}
	if _, ok := l.tryLock(uuid.New()); !ok {
		t.Fatal("tryLock on a different site must not block")
	}
	held.unlock()
	sl, ok := l.tryLock(site)
	if !ok {
		t.Fatal("tryLock failed after release")
	}
	sl.unlock()
}
