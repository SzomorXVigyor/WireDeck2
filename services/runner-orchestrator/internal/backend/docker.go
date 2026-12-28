package backend

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"sync"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

const (
	labelManaged     = "wiredeck2.managed"
	labelNodeName    = "wiredeck2.node"
	labelSiteID      = "wiredeck2.site_id"
	labelFingerprint = "wiredeck2.conf_fingerprint"
	labelTokenFP     = "wiredeck2.token_fp"
	labelConfigMode  = "wiredeck2.config_mode"
	labelGRPCPort    = "wiredeck2.grpc_port"
)

type DockerConfig struct {
	NetworkName  string
	NodeName     string
	PublishPorts bool
	BindIP       string
}

type DockerBackend struct {
	cli    *client.Client
	cfg    DockerConfig
	pullMu sync.Mutex
}

func NewDockerBackend(cfg DockerConfig) (*DockerBackend, error) {
	cli, err := client.New(client.FromEnv)
	if err != nil {
		return nil, fmt.Errorf("init docker client: %w", err)
	}
	return &DockerBackend{cli: cli, cfg: cfg}, nil
}

func (d *DockerBackend) Close() error {
	return d.cli.Close()
}

// EnsureImage checks whether imageRef exists in the local Docker daemon and pulls it
// from its registry if missing. Concurrent calls are serialized to avoid duplicate pulls.
func (d *DockerBackend) EnsureImage(ctx context.Context, imageRef string) error {
	ref := strings.TrimSpace(imageRef)
	if ref == "" {
		return fmt.Errorf("runner image reference is empty")
	}
	if _, err := d.cli.ImageInspect(ctx, ref); err == nil {
		return nil
	} else if !errdefs.IsNotFound(err) {
		return fmt.Errorf("inspect runner image %s: %w", ref, err)
	}

	d.pullMu.Lock()
	defer d.pullMu.Unlock()

	// Re-check after acquiring lock in case another goroutine just completed the pull.
	if _, err := d.cli.ImageInspect(ctx, ref); err == nil {
		return nil
	} else if !errdefs.IsNotFound(err) {
		return fmt.Errorf("inspect runner image %s: %w", ref, err)
	}

	slog.Info("pulling_runner_image", "image", ref)
	rc, err := d.cli.ImagePull(ctx, ref, client.ImagePullOptions{})
	if err != nil {
		return fmt.Errorf("pull runner image %s: %w", ref, err)
	}
	defer rc.Close()

	// The pull API answers 200 and reports failures (auth, manifest unknown, disk full) inside the JSON
	// stream; Wait drains the stream and surfaces any errorDetail entries as errors.
	if err := rc.Wait(ctx); err != nil {
		return fmt.Errorf("pull runner image %s: %w", ref, err)
	}
	slog.Info("runner_image_pulled", "image", ref)
	return nil
}

func (d *DockerBackend) Ensure(ctx context.Context, spec RunnerSpec) (RunnerState, error) {
	name := ContainerName(spec.SiteID)
	existing, err := d.Get(ctx, spec.SiteID)
	if err != nil {
		return RunnerState{}, err
	}

	wantPort := 0
	if d.cfg.PublishPorts && spec.GRPCPort > 0 {
		wantPort = spec.GRPCPort
	}
	needsRecreate := existing.ObservedState == "missing" ||
		existing.Image != spec.Image ||
		existing.ConfFingerprint != spec.ConfFingerprint ||
		(spec.TokenFingerprint != "" && existing.TokenFingerprint != spec.TokenFingerprint) ||
		existing.ConfigMode != ConfigModeGRPC ||
		existing.GRPCPort != wantPort

	if !needsRecreate {
		if existing.ObservedState != "running" {
			if _, err := d.cli.ContainerStart(ctx, existing.RuntimeID, client.ContainerStartOptions{}); err != nil {
				return RunnerState{}, fmt.Errorf("start existing runner: %w", err)
			}
		}
		return d.Get(ctx, spec.SiteID)
	}

	// Ensure the target image is present locally (pulling if absent) BEFORE tearing down
	// any existing running runner container so a failed pull never disrupts an active site.
	if err := d.EnsureImage(ctx, spec.Image); err != nil {
		return RunnerState{}, err
	}

	if existing.ObservedState != "missing" {
		timeoutSec := 10
		// Graceful stop is best-effort; the forced remove below is what must succeed.
		if _, err := d.cli.ContainerStop(ctx, existing.RuntimeID, client.ContainerStopOptions{Timeout: &timeoutSec}); err != nil && !errdefs.IsNotFound(err) {
			slog.Warn("stop_before_recreate_failed", "site_id", spec.SiteID, "error", err)
		}
		if _, err := d.cli.ContainerRemove(ctx, existing.RuntimeID, client.ContainerRemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) {
			// Create would fail on the name conflict anyway; put the old container back rather than leave the site down.
			if _, startErr := d.cli.ContainerStart(ctx, existing.RuntimeID, client.ContainerStartOptions{}); startErr != nil {
				slog.Warn("restart_after_failed_remove_failed", "site_id", spec.SiteID, "error", startErr)
			}
			return RunnerState{}, fmt.Errorf("remove old runner container: %w", err)
		}
	}

	env := []string{
		"WIRERELAY_GRPC_PORT=9000",
		"WIRERELAY_HTTP_PORT=8080",
		"WIRERELAY_WAIT_FOR_CONFIG=true",
	}
	if spec.DisableIPv6 {
		env = append(env, "DISABLE_IPV6=true")
	}
	if spec.AuthToken != "" {
		env = append(env, "WIRERELAY_AUTH_TOKEN="+spec.AuthToken)
	}

	pidsLimit := int64(128)
	labels := map[string]string{
		labelManaged:     "true",
		labelSiteID:      spec.SiteID,
		labelFingerprint: spec.ConfFingerprint,
		labelConfigMode:  ConfigModeGRPC,
	}
	if d.cfg.NodeName != "" {
		labels[labelNodeName] = d.cfg.NodeName
	}
	if spec.TokenFingerprint != "" {
		labels[labelTokenFP] = spec.TokenFingerprint
	}
	var exposed network.PortSet
	var portBindings network.PortMap
	if wantPort > 0 {
		grpcPort := network.MustParsePort("9000/tcp")
		bindAddr := netip.IPv4Unspecified()
		if raw := strings.TrimSpace(d.cfg.BindIP); raw != "" {
			parsed, err := netip.ParseAddr(raw)
			if err != nil {
				return RunnerState{}, fmt.Errorf("invalid runner bind IP %q: %w", raw, err)
			}
			bindAddr = parsed
		}
		exposed = network.PortSet{grpcPort: struct{}{}}
		portBindings = network.PortMap{
			grpcPort: []network.PortBinding{
				{
					HostIP:   bindAddr,
					HostPort: strconv.Itoa(wantPort),
				},
			},
		}
		labels[labelGRPCPort] = strconv.Itoa(wantPort)
	}
	resp, err := d.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config: &container.Config{
			Image:        spec.Image,
			Env:          env,
			ExposedPorts: exposed,
			Labels:       labels,
		},
		HostConfig: &container.HostConfig{
			CapDrop:       []string{"ALL"},
			CapAdd:        []string{"NET_ADMIN"},
			SecurityOpt:   []string{"no-new-privileges:true"},
			Sysctls:       map[string]string{"net.ipv4.ip_forward": "0"},
			RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
			PortBindings:  portBindings,
			LogConfig: container.LogConfig{
				Type: "json-file",
				Config: map[string]string{
					"max-size": "10m",
					"max-file": "3",
				},
			},
			Resources: container.Resources{
				Memory:    128 * 1024 * 1024, // 128 MiB cap
				PidsLimit: &pidsLimit,
			},
			// Container-private RAM tmpfs for WireRelay's ephemeral wg-quick temp file
			// (immediately shredded by WireRelay after wg-quick up; never touches host disk).
			Tmpfs: map[string]string{
				"/run/wireguard": "rw,noexec,nosuid,size=1m,mode=0700",
			},
		},
		NetworkingConfig: &network.NetworkingConfig{
			EndpointsConfig: map[string]*network.EndpointSettings{
				d.cfg.NetworkName: {
					Aliases: []string{name},
				},
			},
		},
		Name: name,
	})
	if err != nil {
		return RunnerState{}, fmt.Errorf("create runner container: %w", err)
	}

	if _, err := d.cli.ContainerStart(ctx, resp.ID, client.ContainerStartOptions{}); err != nil {
		return RunnerState{}, fmt.Errorf("start runner container: %w", err)
	}

	return d.Get(ctx, spec.SiteID)
}

func (d *DockerBackend) Stop(ctx context.Context, siteID string) error {
	name := ContainerName(siteID)
	timeoutSec := 10
	_, err := d.cli.ContainerStop(ctx, name, client.ContainerStopOptions{Timeout: &timeoutSec})
	if err != nil && !errdefs.IsNotFound(err) {
		return err
	}
	return nil
}

func (d *DockerBackend) Remove(ctx context.Context, siteID string) error {
	name := ContainerName(siteID)
	_, err := d.cli.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
	if err != nil && !errdefs.IsNotFound(err) {
		return err
	}
	return nil
}

func (d *DockerBackend) Get(ctx context.Context, siteID string) (RunnerState, error) {
	name := ContainerName(siteID)
	res, err := d.cli.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil {
		if errdefs.IsNotFound(err) {
			return RunnerState{
				SiteID:        siteID,
				Name:          name,
				ObservedState: "missing",
			}, nil
		}
		return RunnerState{}, err
	}
	insp := res.Container
	obs := "unknown"
	if insp.State != nil {
		obs = string(insp.State.Status)
	}
	grpcPort, _ := strconv.Atoi(insp.Config.Labels[labelGRPCPort])
	return RunnerState{
		SiteID:           siteID,
		Name:             name,
		RuntimeID:        insp.ID,
		Image:            insp.Config.Image,
		ConfFingerprint:  insp.Config.Labels[labelFingerprint],
		TokenFingerprint: insp.Config.Labels[labelTokenFP],
		ConfigMode:       insp.Config.Labels[labelConfigMode],
		GRPCPort:         grpcPort,
		ObservedState:    obs,
	}, nil
}

func (d *DockerBackend) List(ctx context.Context) ([]RunnerState, error) {
	f := make(client.Filters).Add("label", labelManaged+"=true")
	res, err := d.cli.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: f})
	if err != nil {
		return nil, err
	}
	out := make([]RunnerState, 0, len(res.Items))
	for _, c := range res.Items {
		// Scope orphan GC to containers owned by this orchestrator node.
		if c.Labels[labelNodeName] != d.cfg.NodeName {
			continue
		}
		siteID := c.Labels[labelSiteID]
		grpcPort, _ := strconv.Atoi(c.Labels[labelGRPCPort])
		out = append(out, RunnerState{
			SiteID:           siteID,
			Name:             ContainerName(siteID),
			RuntimeID:        c.ID,
			Image:            c.Image,
			ConfFingerprint:  c.Labels[labelFingerprint],
			TokenFingerprint: c.Labels[labelTokenFP],
			ConfigMode:       c.Labels[labelConfigMode],
			GRPCPort:         grpcPort,
			ObservedState:    string(c.State),
		})
	}
	return out, nil
}
