package wgmanager

import (
	"bytes"
	"context"
	"fmt"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"wiredeck/pkg/vpnagent"
	"wiredeck/services/wg-agent/internal/firewall"
)

const connectedHandshakeThreshold = 180 * time.Second

// CommandRunner abstracts exec.CommandContext for deterministic unit testing.
type CommandRunner interface {
	Run(ctx context.Context, stdin string, name string, args ...string) (string, error)
}

type OSRunner struct{}

func (OSRunner) Run(ctx context.Context, stdin string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return stdout.String(), fmt.Errorf("%s %s: %w (%s)", name, strings.Join(args, " "), err, msg)
	}
	return stdout.String(), nil
}

// Manager controls the kernel WireGuard interface (wg0) and iptables isolation inside a site-vpn container.
// Zero private keys or configs are ever written to disk; all secrets are piped strictly via stdin.
type Manager struct {
	mu           sync.Mutex
	runner       CommandRunner
	iface        string
	ethIface     string
	agentPort    int
	startedAt    time.Time
	configured   bool
	publicKey    string
	listenPort   int
	nowFn        func() time.Time
}

func NewManager(runner CommandRunner, iface, ethIface string, agentPort int) *Manager {
	if runner == nil {
		runner = OSRunner{}
	}
	if iface == "" {
		iface = "wg0"
	}
	if ethIface == "" {
		ethIface = "eth0"
	}
	if agentPort <= 0 {
		agentPort = 9100
	}
	return &Manager{
		runner:    runner,
		iface:     iface,
		ethIface:  ethIface,
		agentPort: agentPort,
		startedAt: time.Now().UTC(),
		nowFn:     func() time.Time { return time.Now().UTC() },
	}
}

// ConfigureServer idempotently brings up wg0, applies the full peer set via kernel netlink (wg CLI stdin),
// and atomically loads the L3 isolation firewall via iptables-restore.
func (m *Manager) ConfigureServer(ctx context.Context, req vpnagent.ConfigureServerRequest) (*vpnagent.ConfigureServerResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	priv := strings.TrimSpace(req.PrivateKey)
	if priv == "" {
		return nil, fmt.Errorf("privateKey is required")
	}
	pfx, err := netip.ParsePrefix(strings.TrimSpace(req.SubnetCIDR))
	if err != nil || !pfx.Addr().Is4() || pfx.Bits() != 16 {
		return nil, fmt.Errorf("subnetCidr must be an IPv4 /16 prefix")
	}
	srvAddr, err := netip.ParseAddr(strings.TrimSpace(req.ServerIP))
	if err != nil || !srvAddr.Is4() || !pfx.Masked().Contains(srvAddr) {
		return nil, fmt.Errorf("serverIp %q must be inside %s", req.ServerIP, pfx.Masked())
	}
	listenPort := req.ListenPort
	if listenPort < 1 || listenPort > 65535 {
		listenPort = 51820
	}
	mtu := req.MTU
	if mtu < 1280 || mtu > 1420 {
		mtu = 1420
	}

	// 1. Ensure wg0 link exists (ignore error if it already exists)
	if _, err := m.runner.Run(ctx, "", "ip", "link", "show", "dev", m.iface); err != nil {
		if _, err := m.runner.Run(ctx, "", "ip", "link", "add", "dev", m.iface, "type", "wireguard"); err != nil {
			return nil, fmt.Errorf("create wireguard interface: %w", err)
		}
	}

	// 2. Assign server /16 address and MTU, bring interface UP
	if _, err := m.runner.Run(ctx, "", "ip", "address", "replace", fmt.Sprintf("%s/16", srvAddr.String()), "dev", m.iface); err != nil {
		return nil, fmt.Errorf("assign wg address: %w", err)
	}
	if _, err := m.runner.Run(ctx, "", "ip", "link", "set", "mtu", strconv.Itoa(mtu), "up", "dev", m.iface); err != nil {
		return nil, fmt.Errorf("bring up wg link: %w", err)
	}

	// 3. Configure server listen port and private key purely via stdin (zero disk writes)
	if _, err := m.runner.Run(ctx, priv+"\n", "wg", "set", m.iface, "listen-port", strconv.Itoa(listenPort), "private-key", "/dev/stdin"); err != nil {
		return nil, fmt.Errorf("set wg private key: %w", err)
	}

	// 4. Reconcile peers in place (remove stale peers, upsert desired peers) without dropping active handshakes
	existingPeersOut, err := m.runner.Run(ctx, "", "wg", "show", m.iface, "peers")
	if err != nil {
		return nil, fmt.Errorf("list existing wg peers: %w", err)
	}
	desiredSet := make(map[string]struct{}, len(req.Peers))
	for _, p := range req.Peers {
		pk := strings.TrimSpace(p.PublicKey)
		if pk != "" {
			desiredSet[pk] = struct{}{}
		}
	}
	for _, line := range strings.Split(existingPeersOut, "\n") {
		pk := strings.TrimSpace(line)
		if pk == "" {
			continue
		}
		if _, keep := desiredSet[pk]; !keep {
			if _, err := m.runner.Run(ctx, "", "wg", "set", m.iface, "peer", pk, "remove"); err != nil {
				return nil, fmt.Errorf("remove stale peer %s: %w", pk, err)
			}
		}
	}
	for _, p := range req.Peers {
		if err := m.applyPeerLocked(ctx, p); err != nil {
			return nil, err
		}
	}

	// 5. Apply atomic iptables L3 isolation rules + TCP MSS clamping
	rules, err := firewall.BuildIPTablesRestore(pfx.Masked().String(), req.SystemRelayIP, listenPort, m.agentPort, m.iface, m.ethIface)
	if err != nil {
		return nil, fmt.Errorf("build iptables rules: %w", err)
	}
	if _, err := m.runner.Run(ctx, rules, "iptables-restore"); err != nil {
		return nil, fmt.Errorf("apply iptables-restore: %w", err)
	}

	// 6. Read derived public key from kernel
	pubOut, err := m.runner.Run(ctx, "", "wg", "show", m.iface, "public-key")
	if err != nil {
		return nil, fmt.Errorf("read wg public key: %w", err)
	}
	m.publicKey = strings.TrimSpace(pubOut)
	m.listenPort = listenPort
	m.configured = true

	return &vpnagent.ConfigureServerResponse{
		Applied:   true,
		Interface: m.iface,
		PublicKey: m.publicKey,
		PeerCount: len(req.Peers),
	}, nil
}

// UpsertPeer live-adds, updates, or atomically replaces a WireGuard peer on kernel wg0.
func (m *Manager) UpsertPeer(ctx context.Context, req vpnagent.UpsertPeerRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.configured {
		return fmt.Errorf("vpn server interface %s is not configured yet", m.iface)
	}
	replacePK := strings.TrimSpace(req.ReplacePublicKey)
	newPK := strings.TrimSpace(req.Peer.PublicKey)
	if replacePK != "" && replacePK != newPK {
		_, _ = m.runner.Run(ctx, "", "wg", "set", m.iface, "peer", replacePK, "remove")
	}
	return m.applyPeerLocked(ctx, req.Peer)
}

// RemovePeer live-removes a peer public key from kernel wg0.
func (m *Manager) RemovePeer(ctx context.Context, publicKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.configured {
		return nil
	}
	pk := strings.TrimSpace(publicKey)
	if pk == "" {
		return fmt.Errorf("publicKey is required")
	}
	_, err := m.runner.Run(ctx, "", "wg", "set", m.iface, "peer", pk, "remove")
	return err
}

func (m *Manager) applyPeerLocked(ctx context.Context, p vpnagent.PeerSpec) error {
	pk := strings.TrimSpace(p.PublicKey)
	if pk == "" {
		return fmt.Errorf("peer publicKey is required")
	}
	if len(p.AllowedIPs) == 0 {
		return fmt.Errorf("peer %s requires at least one allowedIp", pk)
	}
	allowed := strings.Join(p.AllowedIPs, ",")
	psk := strings.TrimSpace(p.PresharedKey)
	if psk != "" {
		_, err := m.runner.Run(ctx, psk+"\n", "wg", "set", m.iface, "peer", pk, "preshared-key", "/dev/stdin", "allowed-ips", allowed)
		return err
	}
	_, err := m.runner.Run(ctx, "", "wg", "set", m.iface, "peer", pk, "allowed-ips", allowed)
	return err
}

// GetStatus reads live interface & peer handshake/traffic telemetry via `wg show wg0 dump`.
func (m *Manager) GetStatus(ctx context.Context) (*vpnagent.ServerStatusResponse, error) {
	m.mu.Lock()
	configured := m.configured
	uptime := int64(m.nowFn().Sub(m.startedAt).Seconds())
	iface := m.iface
	m.mu.Unlock()

	if !configured {
		return &vpnagent.ServerStatusResponse{
			Configured:    false,
			Interface:     iface,
			UptimeSeconds: uptime,
			Peers:         []vpnagent.PeerStatus{},
		}, nil
	}

	dump, err := m.runner.Run(ctx, "", "wg", "show", iface, "dump")
	if err != nil {
		return nil, fmt.Errorf("wg dump failed: %w", err)
	}
	resp, err := ParseWGDump(dump, iface, uptime, m.nowFn())
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// Teardown removes wg0 cleanly on container shutdown.
func (m *Manager) Teardown(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.configured {
		_, _ = m.runner.Run(ctx, "", "ip", "link", "delete", "dev", m.iface)
		m.configured = false
	}
}

// ParseWGDump parses the tab-separated output of `wg show <iface> dump`.
// Line 1 (interface): private-key \t public-key \t listen-port \t fwmark
// Line 2+ (peers):    public-key \t preshared-key \t endpoint \t allowed-ips \t latest-handshake \t transfer-rx \t transfer-tx \t persistent-keepalive
func ParseWGDump(dump, iface string, uptimeSeconds int64, now time.Time) (*vpnagent.ServerStatusResponse, error) {
	resp := &vpnagent.ServerStatusResponse{
		Configured:    true,
		Interface:     iface,
		UptimeSeconds: uptimeSeconds,
		Peers:         []vpnagent.PeerStatus{},
	}

	lines := strings.Split(strings.TrimSpace(dump), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		resp.Configured = false
		return resp, nil
	}

	ifaceCols := strings.Split(lines[0], "\t")
	if len(ifaceCols) >= 3 {
		resp.PublicKey = strings.TrimSpace(ifaceCols[1])
		if port, err := strconv.Atoi(strings.TrimSpace(ifaceCols[2])); err == nil {
			resp.ListenPort = port
		}
	}

	for _, rawLine := range lines[1:] {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 7 {
			continue
		}
		ep := strings.TrimSpace(cols[2])
		if ep == "(none)" {
			ep = ""
		}
		var allowed []string
		if rawAllowed := strings.TrimSpace(cols[3]); rawAllowed != "" && rawAllowed != "(none)" {
			for _, a := range strings.Split(rawAllowed, ",") {
				if s := strings.TrimSpace(a); s != "" {
					allowed = append(allowed, s)
				}
			}
		}

		var lastHS *time.Time
		var agePtr *int64
		connected := false
		if hsEpoch, err := strconv.ParseInt(strings.TrimSpace(cols[4]), 10, 64); err == nil && hsEpoch > 0 {
			ts := time.Unix(hsEpoch, 0).UTC()
			lastHS = &ts
			age := int64(now.Sub(ts).Seconds())
			if age < 0 {
				age = 0
			}
			agePtr = &age
			if now.Sub(ts) <= connectedHandshakeThreshold {
				connected = true
			}
		}

		rx, _ := strconv.ParseUint(strings.TrimSpace(cols[5]), 10, 64)
		tx, _ := strconv.ParseUint(strings.TrimSpace(cols[6]), 10, 64)
		resp.RxBytes += rx
		resp.TxBytes += tx

		resp.Peers = append(resp.Peers, vpnagent.PeerStatus{
			PublicKey:           strings.TrimSpace(cols[0]),
			Endpoint:            ep,
			AllowedIPs:          allowed,
			LastHandshakeAt:     lastHS,
			HandshakeAgeSeconds: agePtr,
			Connected:           connected,
			RxBytes:             rx,
			TxBytes:             tx,
		})
	}
	return resp, nil
}
