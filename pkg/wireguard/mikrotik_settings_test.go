package wireguard

import (
	"strings"
	"testing"
)

func TestMikrotikSettingsNormalize(t *testing.T) {
	hap, _ := GetMikrotikTemplate("hap")
	wapR, _ := GetMikrotikTemplate("wap-r")
	static := func(addr, gw string, dns ...string) MikrotikSettings {
		return MikrotikSettings{WanMode: "static", WanAddress: addr, WanGateway: gw, WanDNS: dns}
	}
	cases := []struct {
		name    string
		tpl     MikrotikTemplate
		in      MikrotikSettings
		wantErr string
	}{
		{"empty is template default", hap, MikrotikSettings{}, ""},
		{"lan in 192.168/16", hap, MikrotikSettings{LanSubnet: "192.168.10.0/24"}, ""},
		{"lan in 10.200/16", hap, MikrotikSettings{LanSubnet: "10.200.5.0/26"}, ""},
		{"whole 10.200/16", hap, MikrotikSettings{LanSubnet: "10.200.0.0/16"}, ""},
		{"lan outside allowed ranges", hap, MikrotikSettings{LanSubnet: "10.201.0.0/24"}, "inside 192.168.0.0/16 or 10.200.0.0/16"},
		{"lan larger than parent", hap, MikrotikSettings{LanSubnet: "192.168.0.0/15"}, "between /16 and /28"},
		{"lan too small", hap, MikrotikSettings{LanSubnet: "192.168.1.0/29"}, "between /16 and /28"},
		{"lan host bits", hap, MikrotikSettings{LanSubnet: "192.168.1.1/24"}, "use 192.168.1.0/24"},
		{"static ok", hap, static("203.0.113.10/24", "203.0.113.1", "1.1.1.1"), ""},
		{"static needs dns", hap, static("203.0.113.10/24", "203.0.113.1"), "1 to 3 DNS"},
		{"gateway outside subnet", hap, static("203.0.113.10/24", "198.51.100.1", "1.1.1.1"), "inside 203.0.113.0/24"},
		{"address is network", hap, static("203.0.113.0/24", "203.0.113.1", "1.1.1.1"), "network or broadcast"},
		{"wan overlaps default lan", hap, static("192.168.42.10/24", "192.168.42.1", "1.1.1.1"), "overlaps the LAN subnet 192.168.42.0/24"},
		{"wan overlap resolved by moving lan", hap, MikrotikSettings{LanSubnet: "10.200.1.0/24", WanMode: "STATIC", WanAddress: "192.168.42.10/24", WanGateway: "192.168.42.1", WanDNS: []string{"1.1.1.1"}}, ""},
		{"no wired wan on wap-r", wapR, static("203.0.113.10/24", "203.0.113.1", "1.1.1.1"), "no wired WAN port"},
		{"bad mode", hap, MikrotikSettings{WanMode: "PPPOE"}, "DHCP or STATIC"},
	}
	for _, c := range cases {
		_, err := c.in.Normalize(c.tpl)
		if c.wantErr == "" && err != nil {
			t.Errorf("%s: unexpected error %v", c.name, err)
		}
		if c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)) {
			t.Errorf("%s: error %v, want it to mention %q", c.name, err, c.wantErr)
		}
	}

	// DHCP drops any leftover static fields.
	got, _ := MikrotikSettings{WanMode: "DHCP", WanAddress: "203.0.113.10/24"}.Normalize(hap)
	if got.WanMode != "" || got.WanAddress != "" {
		t.Errorf("DHCP should store no static fields, got %+v", got)
	}
}

func TestMikrotikSettingsRender(t *testing.T) {
	priv, _, _ := GenerateKeypair()
	_, srvPub, _ := GenerateKeypair()
	render := func(key string, s MikrotikSettings) string {
		t.Helper()
		out, err := RenderMikrotikRouterConfig(MikrotikRouterRenderParams{
			TemplateKey: key,
			Settings:    s,
			Interfaces: []MikrotikWireguardInterface{{
				Index: 1, PrivateKey: priv, ServerPublicKey: srvPub,
				EndpointHost: "vpn.example.com", EndpointPort: 51820, PeerIP: "172.22.1.1",
			}},
		})
		if err != nil {
			t.Fatalf("render %s: %v", key, err)
		}
		if strings.Contains(out, "{{") {
			t.Fatalf("render %s left a placeholder:\n%s", key, out)
		}
		return out
	}
	expect := func(out string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("missing %q in:\n%s", w, out)
			}
		}
	}

	for _, tpl := range ListMikrotikTemplates() {
		render(tpl.Key, MikrotikSettings{})
	}

	small := render("hap-lite", MikrotikSettings{LanSubnet: "10.200.7.16/28"})
	expect(small,
		"add address=10.200.7.17/28 interface=bridge1 network=10.200.7.16",
		"add name=dhcp ranges=10.200.7.18-10.200.7.26",
		"add address=10.200.7.16/28 domain=remoteconnect.hu gateway=10.200.7.17",
		`add interface=ether1 default-route-distance=1 comment="primary"`,
	)

	st := render("hap-wan5", MikrotikSettings{WanMode: WanModeStatic, WanAddress: "203.0.113.10/24", WanGateway: "203.0.113.1", WanDNS: []string{"1.1.1.1", "9.9.9.9"}})
	expect(st,
		`add address=203.0.113.10/24 interface=ether5 comment="WAN"`,
		`add dst-address=0.0.0.0/0 gateway=203.0.113.1 distance=1 comment="primary"`,
		"set servers=1.1.1.1,9.9.9.9",
		"add address=192.168.42.1/24 interface=bridge1 network=192.168.42.0",
	)
	if strings.Contains(st, "dhcp-client") {
		t.Errorf("static WAN must not add a DHCP client:\n%s", st)
	}
}
