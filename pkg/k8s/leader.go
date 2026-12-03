package k8s

import "context"

// LeaderElector guards singleton background loops; NoopLeader runs immediately in single-replica Compose
// and swaps to Kubernetes Lease election when scaled.
type LeaderElector interface {
	RunAsLeader(ctx context.Context, lockName string, fn func(ctx context.Context))
}

// NoopLeader runs background loops immediately without distributed locking.
type NoopLeader struct{}

func (NoopLeader) RunAsLeader(ctx context.Context, _ string, fn func(ctx context.Context)) {
	fn(ctx)
}
