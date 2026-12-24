package service

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
)

func TestCanDownloadPeerConfigRBAC(t *testing.T) {
	cases := []struct {
		name      string
		peer      models.SiteVPNPeer
		isAdmin   bool
		wantAllow bool
	}{
		{
			name:      "platform admin can download SYSTEM_ADMIN",
			peer:      models.SiteVPNPeer{PeerType: wireguard.PeerTypeSystemAdmin, IsSystem: true},
			isAdmin:   true,
			wantAllow: true,
		},
		{
			name:      "platform admin cannot download SYSTEM_RELAY",
			peer:      models.SiteVPNPeer{PeerType: wireguard.PeerTypeSystemRelay, IsSystem: true},
			isAdmin:   true,
			wantAllow: false,
		},
		{
			name:      "platform admin can download SITE",
			peer:      models.SiteVPNPeer{PeerType: wireguard.PeerTypeSite, IsSystem: false},
			isAdmin:   true,
			wantAllow: true,
		},
		{
			name:      "site operator can download USER",
			peer:      models.SiteVPNPeer{PeerType: wireguard.PeerTypeUser, IsSystem: false},
			isAdmin:   false,
			wantAllow: true,
		},
		{
			name:      "site operator can download MANAGEMENT (MikroTik)",
			peer:      models.SiteVPNPeer{PeerType: wireguard.PeerTypeManagement, IsSystem: false},
			isAdmin:   false,
			wantAllow: true,
		},
		{
			name:      "site operator can download SITE (MikroTik)",
			peer:      models.SiteVPNPeer{PeerType: wireguard.PeerTypeSite, IsSystem: false},
			isAdmin:   false,
			wantAllow: true,
		},
		{
			name:      "site operator CANNOT download SYSTEM_RELAY",
			peer:      models.SiteVPNPeer{PeerType: wireguard.PeerTypeSystemRelay, IsSystem: true},
			isAdmin:   false,
			wantAllow: false,
		},
		{
			name:      "site operator CANNOT download SYSTEM_ADMIN",
			peer:      models.SiteVPNPeer{PeerType: wireguard.PeerTypeSystemAdmin, IsSystem: true},
			isAdmin:   false,
			wantAllow: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := canDownloadPeerConfig(tc.peer, tc.isAdmin); got != tc.wantAllow {
				t.Fatalf("canDownloadPeerConfig(%+v, admin=%v) = %v, want %v", tc.peer.PeerType, tc.isAdmin, got, tc.wantAllow)
			}
		})
	}
}

func TestRelayEndpointForNodes(t *testing.T) {
	siteID := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	nodeA := &models.VPNNode{ID: uuid.New(), Name: "node-a", Label: "local", AccessHost: "10.50.0.10", PublicHost: "vpn1.example.com"}
	nodeB := &models.VPNNode{ID: uuid.New(), Name: "node-b", Label: "remote", AccessHost: "10.50.0.12", PublicHost: "vpn2.example.com"}

	// Same orchestrator node -> internal Docker DNS
	h, p := relayEndpointForNodes(nodeA, nodeA, siteID, 51825)
	if h != "site-vpn-11111111-2222-3333-4444-555555555555" || p != 51820 {
		t.Fatalf("expected internal docker DNS when VPN and Tunnel share a node, got %s:%d", h, p)
	}

	// Separate orchestrator nodes -> VPN node's AccessHost:listenPort
	h, p = relayEndpointForNodes(nodeB, nodeA, siteID, 51825)
	if h != "10.50.0.12" || p != 51825 {
		t.Fatalf("expected AccessHost:port across distinct nodes, got %s:%d", h, p)
	}
}

func TestPeerUsesMikrotikRSC(t *testing.T) {
	cases := []struct {
		name string
		peer models.SiteVPNPeer
		want bool
	}{
		{name: "USER uses wg conf", peer: models.SiteVPNPeer{PeerType: wireguard.PeerTypeUser, ConfigFormat: wireguard.ConfigFormatWireguard}, want: false},
		{name: "SITE MIKROTIK uses rsc", peer: models.SiteVPNPeer{PeerType: wireguard.PeerTypeSite, ConfigFormat: wireguard.ConfigFormatMikrotik}, want: true},
		{name: "SITE WIREGUARD uses wg conf", peer: models.SiteVPNPeer{PeerType: wireguard.PeerTypeSite, ConfigFormat: wireguard.ConfigFormatWireguard}, want: false},
		{name: "MANAGEMENT MIKROTIK uses rsc", peer: models.SiteVPNPeer{PeerType: wireguard.PeerTypeManagement, ConfigFormat: wireguard.ConfigFormatMikrotik}, want: true},
		{name: "MANAGEMENT WIREGUARD uses wg conf", peer: models.SiteVPNPeer{PeerType: wireguard.PeerTypeManagement, ConfigFormat: wireguard.ConfigFormatWireguard}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := peerUsesMikrotikRSC(tc.peer); got != tc.want {
				t.Fatalf("peerUsesMikrotikRSC(%+v) = %v, want %v", tc.peer, got, tc.want)
			}
		})
	}
}

func TestOrderPeersGroupedAndFormatName(t *testing.T) {
	routerA := uuid.New()
	routerB := uuid.New()
	idx1, idx2, idx3 := 1, 2, 3

	peers := []models.SiteVPNPeer{
		{ID: routerA, Name: "Router A", PeerType: wireguard.PeerTypeSite, WgInterfaceIndex: &idx1},
		{ID: routerB, Name: "Router B", PeerType: wireguard.PeerTypeSite, WgInterfaceIndex: &idx1},
		{ID: uuid.New(), ParentPeerID: &routerA, Name: "Router A - wg3", PeerType: wireguard.PeerTypeSite, WgInterfaceIndex: &idx3},
		{ID: uuid.New(), ParentPeerID: &routerA, Name: "Router A - wg2", PeerType: wireguard.PeerTypeSite, WgInterfaceIndex: &idx2},
	}

	ordered := orderPeersGrouped(peers)
	wantNames := []string{"Router A", "Router A - wg2", "Router A - wg3", "Router B"}
	if len(ordered) != len(wantNames) {
		t.Fatalf("expected %d peers, got %d", len(wantNames), len(ordered))
	}
	for i, want := range wantNames {
		if ordered[i].Name != want {
			t.Fatalf("position %d: got %q, want %q", i, ordered[i].Name, want)
		}
	}

	if got := formatRouterExtraInterfaceName("Pump Router", 2); got != "Pump Router - wg2" {
		t.Fatalf("unexpected extra name: %q", got)
	}
	longBase := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if got := formatRouterExtraInterfaceName(longBase, 12); len(got) > 100 {
		t.Fatalf("extra name exceeded 100 chars: len=%d", len(got))
	}
}

func TestPeerConfigFileSlug(t *testing.T) {
	cases := []struct {
		peerType, peerName, siteName, want string
	}{
		{wireguard.PeerTypeUser, "John Doe", "Plant North #2", "plant-north-2"},
		{wireguard.PeerTypeUser, "John Doe", "", "endpoint"},
		{wireguard.PeerTypeManagement, "Office Router", "Plant North #2", "office-router"},
		{wireguard.PeerTypeSystemAdmin, "", "Plant North #2", "endpoint"},
	}
	for _, c := range cases {
		got := peerConfigFileSlug(&models.SiteVPNPeer{PeerType: c.peerType, Name: c.peerName}, c.siteName)
		if got != c.want {
			t.Errorf("peerConfigFileSlug(%s, %q, site %q) = %q, want %q", c.peerType, c.peerName, c.siteName, got, c.want)
		}
	}
}

func TestEffectiveMaxChildPeers(t *testing.T) {
	intPtr := func(v int) *int { return &v }
	cases := []struct {
		name   string
		limits internalclient.SiteLimits
		want   int
	}{
		{name: "nil uses default 3", limits: internalclient.SiteLimits{}, want: 3},
		{name: "explicit zero disables extra interfaces", limits: internalclient.SiteLimits{MaxChildPeersPerRouter: intPtr(0)}, want: 0},
		{name: "explicit lower value respected", limits: internalclient.SiteLimits{MaxChildPeersPerRouter: intPtr(2)}, want: 2},
		{name: "explicit ceiling value respected", limits: internalclient.SiteLimits{MaxChildPeersPerRouter: intPtr(5)}, want: 5},
		{name: "above ceiling clamped to 5", limits: internalclient.SiteLimits{MaxChildPeersPerRouter: intPtr(8)}, want: 5},
		{name: "negative clamped to 0", limits: internalclient.SiteLimits{MaxChildPeersPerRouter: intPtr(-1)}, want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := effectiveMaxChildPeers(tc.limits); got != tc.want {
				t.Fatalf("effectiveMaxChildPeers(%+v) = %d, want %d", tc.limits, got, tc.want)
			}
		})
	}
}

func TestVPNPeerSyncWarningRedaction(t *testing.T) {
	const nodeName = "vpn-eu-west-01"

	for _, enabled := range []bool{true, false} {
		adminMsg := vpnPeerSyncWarning(enabled, nodeName, true)
		if !strings.Contains(adminMsg, nodeName) {
			t.Fatalf("expected admin warning to contain node name %q, got %q", nodeName, adminMsg)
		}

		opMsg := vpnPeerSyncWarning(enabled, nodeName, false)
		if strings.Contains(opMsg, nodeName) {
			t.Fatalf("operator warning must not leak node name %q, got %q", nodeName, opMsg)
		}
		if strings.TrimSpace(opMsg) == "" {
			t.Fatal("operator warning should not be empty")
		}
	}
}
