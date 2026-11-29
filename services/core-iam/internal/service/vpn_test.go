package service

import (
	"testing"

	"github.com/google/uuid"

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
			name:      "site operator CANNOT download MANAGEMENT (MikroTik)",
			peer:      models.SiteVPNPeer{PeerType: wireguard.PeerTypeManagement, IsSystem: false},
			isAdmin:   false,
			wantAllow: false,
		},
		{
			name:      "site operator CANNOT download SITE (MikroTik)",
			peer:      models.SiteVPNPeer{PeerType: wireguard.PeerTypeSite, IsSystem: false},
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
