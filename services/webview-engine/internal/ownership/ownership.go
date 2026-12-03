package ownership

import "github.com/google/uuid"

// Provider abstracts site polling, alarm, and ingest ownership.
// Always returns true in single-replica Compose; swaps to Kubernetes Lease sharding when scaled.
type Provider interface {
	OwnsSite(siteID uuid.UUID) bool
	OnOwnershipChanged(cb func(siteID uuid.UUID, owned bool))
}

// SingleReplicaOwnership owns all sites unconditionally.
type SingleReplicaOwnership struct{}

func (SingleReplicaOwnership) OwnsSite(_ uuid.UUID) bool                        { return true }
func (SingleReplicaOwnership) OnOwnershipChanged(_ func(uuid.UUID, bool))       {}
