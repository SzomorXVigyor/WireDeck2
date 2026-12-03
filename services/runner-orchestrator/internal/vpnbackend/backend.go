package vpnbackend

import (
	"context"
	"fmt"
)

// VPNServerSpec describes a managed per-site WireGate container.
type VPNServerSpec struct {
	SiteID           string
	Image            string
	ListenPort       int // Host published UDP port -> container 51820/udp
	AuthToken        string
	TokenFingerprint string
}

// VPNServerState represents observed runtime state of a managed site-vpn container.
type VPNServerState struct {
	SiteID           string
	Name             string
	RuntimeID        string
	Image            string
	ListenPort       int
	TokenFingerprint string
	OrchestratorIP   string
	ObservedState    string // running | exited | missing | ...
}

// VPNBackend abstracts container lifecycle for managed site-vpn servers (Docker in v1).
// Ensure is idempotent and recreates the container if image, published UDP port, or auth token drifts.
type VPNBackend interface {
	EnsureImage(ctx context.Context, imageRef string) error
	Ensure(ctx context.Context, spec VPNServerSpec) (VPNServerState, error)
	Stop(ctx context.Context, siteID string) error
	Remove(ctx context.Context, siteID string) error
	Get(ctx context.Context, siteID string) (VPNServerState, error)
	List(ctx context.Context) ([]VPNServerState, error)
}

// ContainerName returns the canonical DNS hostname & Docker container name for a managed VPN server.
func ContainerName(siteID string) string {
	return fmt.Sprintf("site-vpn-%s", siteID)
}
