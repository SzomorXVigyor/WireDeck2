package orchestrator

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

// siteLocks serializes every lifecycle operation on one site (push handlers, pull reconcile, GC) and remembers
// when each site's lock was last released. A reconcile loop that acts on a desired-state snapshot taken at T
// checks touchedSince(T) under the lock: true means a concurrent push already changed the site after the
// snapshot, so the stale snapshot must not be applied (the next cycle sees the fresh state).
// The zero value is ready to use.
// ponytail: entries are never pruned (one small struct per site ever seen by this node); deleting them safely
// would need refcounting, add it only if a node ever cycles through a very large number of sites.
type siteLocks struct {
	mu sync.Mutex
	m  map[uuid.UUID]*siteLock
}

type siteLock struct {
	mu         sync.Mutex
	releasedAt time.Time // guarded by mu; monotonic reading
}

func (l *siteLocks) get(siteID uuid.UUID) *siteLock {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = make(map[uuid.UUID]*siteLock)
	}
	sl, ok := l.m[siteID]
	if !ok {
		sl = &siteLock{}
		l.m[siteID] = sl
	}
	return sl
}

func (l *siteLocks) lock(siteID uuid.UUID) *siteLock {
	sl := l.get(siteID)
	sl.mu.Lock()
	return sl
}

// tryLock is for opportunistic work (health fast paths) that should yield to an in-flight lifecycle operation.
func (l *siteLocks) tryLock(siteID uuid.UUID) (*siteLock, bool) {
	sl := l.get(siteID)
	if !sl.mu.TryLock() {
		return nil, false
	}
	return sl, true
}

func (sl *siteLock) unlock() {
	sl.releasedAt = time.Now()
	sl.mu.Unlock()
}

// touchedSince reports whether another holder released this site's lock after t. Call while holding the lock,
// with t taken from time.Now() (not .UTC(), which strips the monotonic reading) before the snapshot was read.
func (sl *siteLock) touchedSince(t time.Time) bool {
	return sl.releasedAt.After(t)
}
