package vpnbackend

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"sync"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/jsonmessage"
	"github.com/docker/go-connections/nat"

	"wiredeck/pkg/api"
)

const (
	labelVPNManaged = "wiredeck2.vpn_managed"
	labelVPNNode    = "wiredeck2.node"
	labelVPNSiteID  = "wiredeck2.site_id"
	labelVPNPort    = "wiredeck2.vpn_port"
	labelVPNTokenFP = "wiredeck2.vpn.token_fp"
	labelVPNOrchIP  = "wiredeck2.vpn.orchestrator_ip"
)

type DockerConfig struct {
	NetworkName string
	NodeName    string
	BindIP      string
}

type DockerVPNBackend struct {
	cli    *client.Client
	cfg    DockerConfig
	pullMu sync.Mutex
}

func NewDockerVPNBackend(cfg DockerConfig) (*DockerVPNBackend, error) {
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, fmt.Errorf("init docker client for vpn backend: %w", err)
	}
	return &DockerVPNBackend{cli: cli, cfg: cfg}, nil
}

func (d *DockerVPNBackend) Close() error {
	return d.cli.Close()
}

func (d *DockerVPNBackend) EnsureImage(ctx context.Context, imageRef string) error {
	ref := strings.TrimSpace(imageRef)
	if ref == "" {
		return fmt.Errorf("WireGate image reference is empty")
	}
	if _, err := d.cli.ImageInspect(ctx, ref); err == nil {
		return nil
	} else if !errdefs.IsNotFound(err) {
		return fmt.Errorf("inspect WireGate image %s: %w", ref, err)
	}

	d.pullMu.Lock()
	defer d.pullMu.Unlock()

	if _, err := d.cli.ImageInspect(ctx, ref); err == nil {
		return nil
	} else if !errdefs.IsNotFound(err) {
		return fmt.Errorf("inspect WireGate image %s: %w", ref, err)
	}

	slog.Info("pulling_wiregate_image", "image", ref)
	rc, err := d.cli.ImagePull(ctx, ref, image.PullOptions{})
	if err != nil {
		return fmt.Errorf("pull WireGate image %s: %w", ref, err)
	}
	defer rc.Close()

	// The pull API answers 200 and reports failures (auth, manifest unknown, disk full) inside the JSON
	// stream; jsonmessage surfaces those as errors instead of silently draining them.
	if err := jsonmessage.DisplayJSONMessagesStream(rc, io.Discard, 0, false, nil); err != nil {
		return fmt.Errorf("pull WireGate image %s: %w", ref, err)
	}
	slog.Info("wiregate_image_pulled", "image", ref)
	return nil
}

func (d *DockerVPNBackend) resolveOrchestratorIP(ctx context.Context) string {
	netRes, err := d.cli.NetworkInspect(ctx, d.cfg.NetworkName, network.InspectOptions{})
	if err != nil {
		return ""
	}
	for _, cfg := range netRes.IPAM.Config {
		if cfg.Subnet == "" {
			continue
		}
		if pfx, err := netip.ParsePrefix(strings.TrimSpace(cfg.Subnet)); err != nil || !pfx.Addr().Is4() {
			continue
		}
		if ip, err := api.ResolveSubnetIP(cfg.Subnet); err == nil && ip != "" {
			if addr, err := netip.ParseAddr(ip); err == nil && addr.Is4() && !addr.IsUnspecified() {
				return addr.String()
			}
		}
	}
	return ""
}

// Ensure creates or starts site-vpn-<site_id>. Recreates ONLY on missing/image/port/orchestrator-IP change -
// never on peer updates (which apply live via WireGate's HTTP API).
func (d *DockerVPNBackend) Ensure(ctx context.Context, spec VPNServerSpec) (VPNServerState, error) {
	name := ContainerName(spec.SiteID)
	existing, err := d.Get(ctx, spec.SiteID)
	if err != nil {
		return VPNServerState{}, err
	}

	orchIP := d.resolveOrchestratorIP(ctx)
	needsRecreate := existing.ObservedState == "missing" ||
		existing.Image != spec.Image ||
		existing.ListenPort != spec.ListenPort ||
		(spec.TokenFingerprint != "" && existing.TokenFingerprint != spec.TokenFingerprint) ||
		(orchIP != "" && existing.OrchestratorIP != orchIP)

	if !needsRecreate {
		if existing.ObservedState != "running" {
			if err := d.cli.ContainerStart(ctx, existing.RuntimeID, container.StartOptions{}); err != nil {
				return VPNServerState{}, fmt.Errorf("start existing vpn server: %w", err)
			}
		}
		return d.Get(ctx, spec.SiteID)
	}

	if err := d.EnsureImage(ctx, spec.Image); err != nil {
		return VPNServerState{}, err
	}

	if existing.ObservedState != "missing" {
		timeoutSec := 10
		// Graceful stop is best-effort; the forced remove below is what must succeed.
		if err := d.cli.ContainerStop(ctx, existing.RuntimeID, container.StopOptions{Timeout: &timeoutSec}); err != nil && !errdefs.IsNotFound(err) {
			slog.Warn("stop_before_recreate_failed", "site_id", spec.SiteID, "error", err)
		}
		if err := d.cli.ContainerRemove(ctx, existing.RuntimeID, container.RemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) {
			// Create would fail on the name conflict anyway; put the old container back rather than leave the site down.
			if startErr := d.cli.ContainerStart(ctx, existing.RuntimeID, container.StartOptions{}); startErr != nil {
				slog.Warn("restart_after_failed_remove_failed", "site_id", spec.SiteID, "error", startErr)
			}
			return VPNServerState{}, fmt.Errorf("remove old vpn server container: %w", err)
		}
	}

	wgPort := nat.Port("51820/udp")
	vpnBindIP := strings.TrimSpace(d.cfg.BindIP)
	if vpnBindIP == "" {
		vpnBindIP = "0.0.0.0"
	}
	env := []string{
		"WIREGATE_PORT=9100",
		"WG_INTERFACE=wg0",
		"WG_CONTROL_IFACE=eth0",
		"WIREGATE_AUTH_TOKEN=" + spec.AuthToken,
	}
	labels := map[string]string{
		labelVPNManaged: "true",
		labelVPNSiteID:  spec.SiteID,
		labelVPNPort:    strconv.Itoa(spec.ListenPort),
	}
	if d.cfg.NodeName != "" {
		labels[labelVPNNode] = d.cfg.NodeName
	}
	if spec.TokenFingerprint != "" {
		labels[labelVPNTokenFP] = spec.TokenFingerprint
	}
	if orchIP != "" {
		env = append(env, "WG_ORCHESTRATOR_IP="+orchIP)
		labels[labelVPNOrchIP] = orchIP
	}
	pidsLimit := int64(64)
	resp, err := d.cli.ContainerCreate(
		ctx,
		&container.Config{
			Image: spec.Image,
			Env:   env,
			ExposedPorts: nat.PortSet{
				wgPort: struct{}{},
			},
			Labels: labels,
		},
		&container.HostConfig{
			CapDrop:        []string{"ALL"},
			CapAdd:         []string{"NET_ADMIN"},
			ReadonlyRootfs: true,
			SecurityOpt:    []string{"no-new-privileges:true"},
			RestartPolicy:  container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
			PortBindings: nat.PortMap{
				wgPort: []nat.PortBinding{
					{
						HostIP:   vpnBindIP,
						HostPort: strconv.Itoa(spec.ListenPort),
					},
				},
			},
			Sysctls: map[string]string{
				"net.ipv4.ip_forward":                  "1",
				"net.ipv4.conf.all.send_redirects":     "0",
				"net.ipv4.conf.default.send_redirects": "0",
			},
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
		},
		&network.NetworkingConfig{
			EndpointsConfig: map[string]*network.EndpointSettings{
				d.cfg.NetworkName: {
					Aliases: []string{name},
				},
			},
		},
		nil,
		name,
	)
	if err != nil {
		return VPNServerState{}, fmt.Errorf("create vpn server container: %w", err)
	}

	if err := d.cli.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
		return VPNServerState{}, fmt.Errorf("start vpn server container: %w", err)
	}

	return d.Get(ctx, spec.SiteID)
}

func (d *DockerVPNBackend) Stop(ctx context.Context, siteID string) error {
	name := ContainerName(siteID)
	timeoutSec := 10
	err := d.cli.ContainerStop(ctx, name, container.StopOptions{Timeout: &timeoutSec})
	if err != nil && !errdefs.IsNotFound(err) {
		return err
	}
	return nil
}

func (d *DockerVPNBackend) Remove(ctx context.Context, siteID string) error {
	name := ContainerName(siteID)
	err := d.cli.ContainerRemove(ctx, name, container.RemoveOptions{Force: true})
	if err != nil && !errdefs.IsNotFound(err) {
		return err
	}
	return nil
}

func (d *DockerVPNBackend) Get(ctx context.Context, siteID string) (VPNServerState, error) {
	name := ContainerName(siteID)
	insp, err := d.cli.ContainerInspect(ctx, name)
	if err != nil {
		if errdefs.IsNotFound(err) {
			return VPNServerState{
				SiteID:        siteID,
				Name:          name,
				ObservedState: "missing",
			}, nil
		}
		return VPNServerState{}, err
	}
	obs := "unknown"
	if insp.State != nil {
		obs = insp.State.Status
	}
	port, _ := strconv.Atoi(insp.Config.Labels[labelVPNPort])
	return VPNServerState{
		SiteID:           siteID,
		Name:             name,
		RuntimeID:        insp.ID,
		Image:            insp.Config.Image,
		ListenPort:       port,
		TokenFingerprint: insp.Config.Labels[labelVPNTokenFP],
		OrchestratorIP:   insp.Config.Labels[labelVPNOrchIP],
		ObservedState:    obs,
	}, nil
}

func (d *DockerVPNBackend) List(ctx context.Context) ([]VPNServerState, error) {
	f := filters.NewArgs(filters.Arg("label", labelVPNManaged+"=true"))
	items, err := d.cli.ContainerList(ctx, container.ListOptions{All: true, Filters: f})
	if err != nil {
		return nil, err
	}
	out := make([]VPNServerState, 0, len(items))
	for _, c := range items {
		// Scope orphan GC to containers owned by this orchestrator node.
		if c.Labels[labelVPNNode] != d.cfg.NodeName {
			continue
		}
		siteID := c.Labels[labelVPNSiteID]
		port, _ := strconv.Atoi(c.Labels[labelVPNPort])
		out = append(out, VPNServerState{
			SiteID:           siteID,
			Name:             ContainerName(siteID),
			RuntimeID:        c.ID,
			Image:            c.Image,
			ListenPort:       port,
			TokenFingerprint: c.Labels[labelVPNTokenFP],
			OrchestratorIP:   c.Labels[labelVPNOrchIP],
			ObservedState:    c.State,
		})
	}
	return out, nil
}
