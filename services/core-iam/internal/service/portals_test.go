package service

import (
	"net/netip"
	"testing"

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
	if got.Vnc.DefaultMode != "INTERACTIVE" || !got.Vnc.AllowCtrlAltDel {
		t.Fatalf("expected standard interactive VNC capability, got %+v", got.Vnc)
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
