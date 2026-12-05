package service

import (
	"net/netip"
	"testing"

	"github.com/google/uuid"

	"wiredeck/pkg/internalclient"
	"wiredeck/services/core-iam/internal/models"
)

func TestCapabilitiesFromFlagsBoundedByParentSite(t *testing.T) {
	parent := &models.Site{
		VncEnabled:     false,
		WebviewEnabled: true,
	}

	got := capabilitiesFromFlags(true, true, parent)
	if got.Vnc.Enabled {
		t.Fatalf("expected portal VNC to be disabled when parent VncEnabled=false")
	}
	if !got.Webview.Enabled || !got.History.Enabled || !got.Alarms.Enabled {
		t.Fatalf("expected webview/history/alarms to follow parent webviewEnabled=true")
	}

	// Verify normalizePortalCapabilities clamps legacy stored capabilities against parent flags.
	parent2 := &models.Site{VncEnabled: true, WebviewEnabled: false}
	got2 := normalizePortalCapabilities(internalclient.PortalCapabilities{
		Vnc:     internalclient.VncCapability{Enabled: true},
		Webview: internalclient.WebviewCapability{Enabled: true},
	}, parent2)
	if !got2.Vnc.Enabled {
		t.Fatalf("expected VNC enabled")
	}
	if got2.Webview.Enabled || got2.History.Enabled || got2.Alarms.Enabled {
		t.Fatalf("expected webview/history/alarms disabled when parent webviewEnabled=false")
	}
}

func TestCidrContainedInAny(t *testing.T) {
	parents := []string{"172.22.1.0/24", "172.22.2.0/24"}
	cases := []struct {
		cidr string
		want bool
	}{
		{"172.22.1.10/32", true},
		{"172.22.2.0/25", true},
		{"172.22.2.0/24", true},
		{"172.22.0.0/16", false},
		{"172.22.0.1/32", false},
		{"10.0.0.1/32", false},
	}
	for _, tc := range cases {
		pfx := netip.MustParsePrefix(tc.cidr)
		if got := cidrContainedInAny(pfx, parents); got != tc.want {
			t.Errorf("cidrContainedInAny(%s) = %v, want %v", tc.cidr, got, tc.want)
		}
	}
}

func TestFilterOutOfBoundsPortalEndpoints(t *testing.T) {
	portalA := uuid.New()
	portalB := uuid.New()
	portalC := uuid.New()

	epKeep1 := uuid.New()
	epStale1 := uuid.New()
	epStale2 := uuid.New()
	epKeep2 := uuid.New()
	epMalformed := uuid.New()

	eps := []models.SitePortalEndpoint{
		{ID: epKeep1, PortalID: portalA, CIDR: "192.168.10.5/32"},
		{ID: epStale1, PortalID: portalA, CIDR: "192.168.20.5/32"},
		{ID: epStale2, PortalID: portalB, CIDR: "192.168.20.0/24"},
		{ID: epKeep2, PortalID: portalC, CIDR: "192.168.10.128/25"},
		{ID: epMalformed, PortalID: portalA, CIDR: "not-a-cidr"},
	}

	// Narrow parent LAN subnets to 192.168.10.0/24 only.
	staleIDs, affectedPortals := filterOutOfBoundsPortalEndpoints(eps, []string{"192.168.10.0/24"})
	if len(staleIDs) != 3 {
		t.Fatalf("expected 3 stale endpoint IDs, got %d (%v)", len(staleIDs), staleIDs)
	}
	if staleIDs[0] != epStale1 || staleIDs[1] != epStale2 || staleIDs[2] != epMalformed {
		t.Fatalf("unexpected stale endpoint order/contents: %v", staleIDs)
	}
	// portalA had 2 stale endpoints but should appear once; portalC had none.
	if len(affectedPortals) != 2 || affectedPortals[0] != portalA || affectedPortals[1] != portalB {
		t.Fatalf("expected affectedPortals [portalA, portalB], got %v", affectedPortals)
	}
}
