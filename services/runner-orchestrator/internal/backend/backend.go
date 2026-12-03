package backend

import (
	"context"
	"fmt"
)

const (
	// ConfigModeGRPC marks runner containers configured in-memory via WireRelay's gRPC Configure RPC
	// (no host bind-mounted WireGuard config file).
	ConfigModeGRPC = "grpc"
)

// RunnerSpec is backend-agnostic (no container IDs, host paths, or IPs).
type RunnerSpec struct {
	SiteID           string
	Image            string
	ConfFingerprint  string
	AuthToken        string
	TokenFingerprint string
	GRPCPort         int
	DisableIPv6      bool
}

// RunnerState represents the observed runtime state of a site runner.
type RunnerState struct {
	SiteID           string
	Name             string
	RuntimeID        string
	Image            string
	ConfFingerprint  string
	TokenFingerprint string
	ConfigMode       string
	GRPCPort         int
	ObservedState    string // running | exited | missing | ...
}

// RunnerBackend abstracts site runner lifecycle (Docker in Compose; Deployments and Services on Kubernetes).
// Ensure is idempotent and recreates the workload if image, port, or token fingerprints drift.
type RunnerBackend interface {
	EnsureImage(ctx context.Context, imageRef string) error
	Ensure(ctx context.Context, spec RunnerSpec) (RunnerState, error)
	Stop(ctx context.Context, siteID string) error
	Remove(ctx context.Context, siteID string) error
	Get(ctx context.Context, siteID string) (RunnerState, error)
	List(ctx context.Context) ([]RunnerState, error)
}

// ContainerName returns the canonical runner hostname & container name.
func ContainerName(siteID string) string {
	return fmt.Sprintf("site-runner-%s", siteID)
}
