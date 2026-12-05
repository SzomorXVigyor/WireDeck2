package wireguard

import (
	"net/netip"
	"strings"
	"testing"
)

func TestGenerateKeypairAndPSK(t *testing.T) {
	priv, pub, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("GenerateKeypair failed: %v", err)
	}
	if _, err := validateWGKey("priv", priv); err != nil {
		t.Fatalf("invalid generated priv key: %v", err)
	}
	if _, err := validateWGKey("pub", pub); err != nil {
		t.Fatalf("invalid generated pub key: %v", err)
	}
	psk, err := GeneratePresharedKey()
	if err != nil {
		t.Fatalf("GeneratePresharedKey failed: %v", err)
	}
	if _, err := validateWGKey("psk", psk); err != nil {
		t.Fatalf("invalid generated psk: %v", err)
	}
}

func TestSubnet16AndDeviceRangeCIDRs(t *testing.T) {
	reserved, err := ParseReservedCIDRs("172.30.248.0/24,172.30.252.0/22")
	if err != nil {
		t.Fatalf("ParseReservedCIDRs: %v", err)
	}
	pfx, err := ParseSubnet16("172.22.0.0/16", reserved)
	if err != nil {
		t.Fatalf("ParseSubnet16 valid failed: %v", err)
	}
	if _, err := ParseSubnet16("172.30.0.0/16", reserved); err == nil {
		t.Fatal("expected overlap error with reserved CIDRs")
	}
	if _, err := ParseSubnet16("172.22.0.0/24", reserved); err == nil {
		t.Fatal("expected /16 requirement error")
	}
	if _, err := ParseSubnet16("8.8.0.0/16", reserved); err == nil {
		t.Fatal("expected RFC1918 private requirement error")
	}

	cidrs, err := DeviceRangeCIDRs(pfx)
	if err != nil {
		t.Fatalf("DeviceRangeCIDRs failed: %v", err)
	}
	if len(cidrs) != 1 || cidrs[0] != "172.22.0.0/16" {
		t.Fatalf("expected [172.22.0.0/16], got %v", cidrs)
	}
	for _, allowed := range []string{"172.22.0.1", "172.22.1.1", "172.22.2.1", "172.22.255.254"} {
		if !ContainsHost(allowed, cidrs) {
			t.Fatalf("host %s SHOULD be contained in DeviceRangeCIDRs", allowed)
		}
	}
	if ContainsHost("172.23.0.1", cidrs) {
		t.Fatal("host outside /16 should NOT be contained in DeviceRangeCIDRs")
	}

	targetSubnets, err := TargetDeviceSubnets(pfx)
	if err != nil {
		t.Fatalf("TargetDeviceSubnets failed: %v", err)
	}
	for _, blocked := range []string{"172.22.0.1", "172.22.0.2", "172.22.0.3", "172.22.0.10", "172.22.0.254"} {
		if ContainsHost(blocked, targetSubnets) {
			t.Fatalf("user/system IP %s MUST be excluded from TargetDeviceSubnets", blocked)
		}
	}
	for _, allowed := range []string{"172.22.1.1", "172.22.1.254", "172.22.2.1", "172.22.50.10", "172.22.255.254"} {
		if !ContainsHost(allowed, targetSubnets) {
			t.Fatalf("management/site IP %s SHOULD be contained in TargetDeviceSubnets", allowed)
		}
	}
	if ContainsHost("172.23.1.1", targetSubnets) {
		t.Fatal("host outside /16 must NOT be contained in TargetDeviceSubnets")
	}
}

func TestAllocateAndValidatePeerIPs(t *testing.T) {
	pfx := netip.MustParsePrefix("172.22.0.0/16")

	used := map[string]struct{}{}
	u1, err := AllocateNextPeerIP(pfx, PeerTypeUser, used)
	if err != nil || u1.String() != "172.22.0.10" {
		t.Fatalf("expected 172.22.0.10, got %s (%v)", u1, err)
	}
	used[u1.String()] = struct{}{}
	u2, err := AllocateNextPeerIP(pfx, PeerTypeUser, used)
	if err != nil || u2.String() != "172.22.0.11" {
		t.Fatalf("expected 172.22.0.11, got %s (%v)", u2, err)
	}

	r1, err := AllocateNextPeerIP(pfx, PeerTypeManagement, used)
	if err != nil || r1.String() != "172.22.1.1" {
		t.Fatalf("expected 172.22.1.1, got %s (%v)", r1, err)
	}

	m1, err := AllocateNextPeerIP(pfx, PeerTypeSite, used)
	if err != nil || m1.String() != "172.22.2.1" {
		t.Fatalf("expected 172.22.2.1, got %s (%v)", m1, err)
	}

	for h := 1; h <= 254; h++ {
		used[SubnetIP(pfx, 2, byte(h)).String()] = struct{}{}
	}
	mNext, err := AllocateNextPeerIP(pfx, PeerTypeSite, used)
	if err != nil || mNext.String() != "172.22.3.1" {
		t.Fatalf("expected 172.22.3.1 after .2.x full, got %s (%v)", mNext, err)
	}

	if _, err := ValidatePeerIP(pfx, PeerTypeUser, "172.22.0.2"); err == nil {
		t.Fatal("USER must not allow reserved .0.2")
	}
	if _, err := ValidatePeerIP(pfx, PeerTypeSite, "172.22.2.0"); err == nil {
		t.Fatal("SITE must not allow .0 host octet")
	}
	if _, err := ValidatePeerIP(pfx, PeerTypeSite, "172.22.2.255"); err == nil {
		t.Fatal("SITE must not allow .255 host octet")
	}
}

func TestRenderMikrotikRouterAndExtraInterfaces(t *testing.T) {
	priv1, _, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("keygen 1: %v", err)
	}
	priv2, srvPub, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("keygen 2: %v", err)
	}
	psk1, _ := GeneratePresharedKey()
	psk2, _ := GeneratePresharedKey()

	// 0. All 4 board templates are listed and loadable
	tpls := ListMikrotikTemplates()
	if len(tpls) != 4 {
		t.Fatalf("expected 4 board templates, got %d", len(tpls))
	}
	for _, key := range []string{"hap-lite", "hap", "hap-wan5", "wap-r"} {
		if _, ok := GetMikrotikTemplate(key); !ok {
			t.Fatalf("expected template %q to exist", key)
		}
	}

	// 1. Full router config with hap-lite + escaped admin password + 2 WireGuard interfaces (wg1, wg2)
	fullRSC, err := RenderMikrotikRouterConfig(MikrotikRouterRenderParams{
		TemplateKey:      "hap-lite",
		AdminPassword:    `P@ss$w0rd\"?1`,
		ServicePassword:  "svc-Pass_123",
		ServiceAllowedIP: "172.22.0.2",
		Interfaces: []MikrotikWireguardInterface{
			{
				Index:           1,
				PrivateKey:      priv1,
				ServerPublicKey: srvPub,
				PresharedKey:    psk1,
				EndpointHost:    "vpn1.wiredeck.remoteconnect.hu",
				EndpointPort:    51820,
				PeerIP:          "172.22.2.1",
				MTU:             1420,
			},
			{
				Index:           2,
				PrivateKey:      priv2,
				ServerPublicKey: srvPub,
				PresharedKey:    psk2,
				EndpointHost:    "vpn1.wiredeck.remoteconnect.hu",
				EndpointPort:    51820,
				PeerIP:          "172.22.2.2",
				MTU:             1420,
			},
		},
	})
	if err != nil {
		t.Fatalf("RenderMikrotikRouterConfig failed: %v", err)
	}
	for _, want := range []string{
		`add type=interface-status interface=ether1 leds=led1`,
		`add address=192.168.42.1/24 interface=bridge1 network=192.168.42.0`,
		`add action=fasttrack-connection chain=forward comment="defconf: fasttrack" connection-state=established,related connection-mark=no-mark`,
		"/ip neighbor discovery-settings\nset discover-interface-list=LAN",
		"/system package update\nset channel=long-term",
		"/system ntp client\nset enabled=yes servers=hu.pool.ntp.org,pool.ntp.org",
		`/user set [find name="admin"] password="P@ss\$w0rd\\\"\?1"`,
		`add name="wg1" mtu=1420 private-key="` + priv1 + `"`,
		`add name="wg1peer" interface="wg1" public-key="` + srvPub + `" preshared-key="` + psk1 + `" endpoint-address="vpn1.wiredeck.remoteconnect.hu" endpoint-port=51820 allowed-address=0.0.0.0/0 persistent-keepalive=25s`,
		`add address=172.22.2.1/32 interface="wg1"`,
		`add name="to-wg1" fib`,
		`add action=accept chain=dstnat in-interface="wg1" protocol=tcp dst-port=8291`,
		`add action=accept chain=dstnat in-interface="wg1" protocol=icmp`,
		`add name="wg2" mtu=1420 private-key="` + priv2 + `"`,
		`add name="wg2peer" interface="wg2" public-key="` + srvPub + `" preshared-key="` + psk2 + `"`,
		`add address=172.22.2.2/32 interface="wg2"`,
		`add name="to-wg2" fib`,
	} {
		if !strings.Contains(fullRSC, want) {
			t.Fatalf("full router .rsc missing %q:\n%s", want, fullRSC)
		}
	}
	// Service access section: dedicated REST user locked to the relay IP, rendered last so it can be pasted alone
	for _, want := range []string{
		`/ip service set www disabled=no port=80`,
		`/user group add name="wiredeck-api" policy=rest-api,api,read,write,policy,test,reboot`,
		`/user add name="wiredeck" group="wiredeck-api" password="svc-Pass_123" address=172.22.0.2/32 comment="WireDeck service account"`,
		`/ip firewall nat add action=accept chain=dstnat in-interface="wg1" protocol=tcp dst-port=80 comment="Keep WireDeck REST on router (wg1)" place-before=[find comment="Keep Winbox on router (wg1)"]`,
	} {
		if !strings.Contains(fullRSC, want) {
			t.Fatalf("full router .rsc missing service access line %q:\n%s", want, fullRSC)
		}
	}
	svcIdx := strings.Index(fullRSC, "# WireDeck service access")
	if svcIdx < 0 || svcIdx < strings.LastIndex(fullRSC, `add name="to-wg2" fib`) {
		t.Fatalf("service access section must come after all WireGuard blocks:\n%s", fullRSC)
	}
	if strings.Contains(fullRSC, "{{") {
		t.Fatalf("router .rsc still contains an unreplaced placeholder:\n%s", fullRSC)
	}
	if _, err := RenderMikrotikRouterConfig(MikrotikRouterRenderParams{
		TemplateKey:      "hap-lite",
		ServicePassword:  "x",
		ServiceAllowedIP: "not-an-ip",
		Interfaces:       []MikrotikWireguardInterface{{Index: 1, PrivateKey: priv1, ServerPublicKey: srvPub, EndpointHost: "h", EndpointPort: 1, PeerIP: "172.22.2.1"}},
	}); err == nil {
		t.Fatal("expected an error for an invalid service allowed IP")
	}
	if strings.Contains(fullRSC, "hw-offload") {
		t.Fatalf("router .rsc must not set hw-offload on fasttrack rule:\n%s", fullRSC)
	}
	if strings.Contains(fullRSC, "action=dst-nat") || strings.Contains(fullRSC, "TARGET_LAN_IP") {
		t.Fatalf("router .rsc must not contain automatic dst-nat TARGET_LAN_IP rule:\n%s", fullRSC)
	}

	// 1b. hAP with WAN on ether5: ether5 is the only WAN member and DHCP client, ether1-4 are LAN.
	wan5RSC, err := RenderMikrotikRouterConfig(MikrotikRouterRenderParams{
		TemplateKey: "hap-wan5",
		Interfaces: []MikrotikWireguardInterface{{
			Index: 1, PrivateKey: priv1, ServerPublicKey: srvPub,
			EndpointHost: "vpn1.wiredeck.remoteconnect.hu", EndpointPort: 51820, PeerIP: "172.22.1.1/16",
		}},
	})
	if err != nil {
		t.Fatalf("RenderMikrotikRouterConfig hap-wan5 failed: %v", err)
	}
	for _, want := range []string{
		"add interface=ether5 list=WAN",
		"add interface=ether1 bridge=bridge1",
		"add interface=ether5 default-route-distance=1",
	} {
		if !strings.Contains(wan5RSC, want) {
			t.Fatalf("hap-wan5 .rsc missing %q:\n%s", want, wan5RSC)
		}
	}
	for _, bad := range []string{"poe-out", "interface=ether5 bridge=bridge1", "interface=ether5 list=LAN", "interface=ether1 list=WAN", "dhcp-client\nadd interface=ether1"} {
		if strings.Contains(wan5RSC, bad) {
			t.Fatalf("hap-wan5 .rsc must not contain %q:\n%s", bad, wan5RSC)
		}
	}

	// 2. wAP R board template uses 192.168.43.0/24 and 4G PPP/LTE config
	wapRSC, err := RenderMikrotikRouterConfig(MikrotikRouterRenderParams{
		TemplateKey: "wap-r",
		Interfaces: []MikrotikWireguardInterface{
			{
				Index:           1,
				PrivateKey:      priv1,
				ServerPublicKey: srvPub,
				EndpointHost:    "vpn1.wiredeck.remoteconnect.hu",
				EndpointPort:    51820,
				PeerIP:          "172.22.1.1/16",
			},
		},
	})
	if err != nil {
		t.Fatalf("RenderMikrotikRouterConfig wap-r failed: %v", err)
	}
	if !strings.Contains(wapRSC, `add address=192.168.43.1/24 interface=bridge1 network=192.168.43.0`) {
		t.Fatalf("wap-r .rsc missing 192.168.43.1/24:\n%s", wapRSC)
	}
	if !strings.Contains(wapRSC, `add address=172.22.1.1/32 interface="wg1"`) {
		t.Fatalf("wap-r .rsc should strip mask and emit /32:\n%s", wapRSC)
	}
	if strings.Contains(wapRSC, "wiredeck-api") || strings.Contains(wapRSC, "WireDeck service access") {
		t.Fatalf("wap-r .rsc must not contain the service access section when no service password is set:\n%s", wapRSC)
	}
	if strings.Contains(wapRSC, `preshared-key=""`) {
		t.Fatalf("wap-r .rsc should omit preshared-key when empty:\n%s", wapRSC)
	}

	// 3. Standalone extra interface snippet (wg3): no board/base/password
	extraRSC, err := RenderMikrotikWireguardInterface(MikrotikWireguardInterface{
		Index:           3,
		PrivateKey:      priv2,
		ServerPublicKey: srvPub,
		PresharedKey:    psk2,
		EndpointHost:    "vpn1.wiredeck.remoteconnect.hu",
		EndpointPort:    51820,
		PeerIP:          "172.22.2.3",
		MTU:             1420,
	})
	if err != nil {
		t.Fatalf("RenderMikrotikWireguardInterface failed: %v", err)
	}
	if strings.Contains(extraRSC, "/interface bridge") || strings.Contains(extraRSC, "/user set") {
		t.Fatalf("extra WG snippet should not include board/base/password:\n%s", extraRSC)
	}
	if !strings.Contains(extraRSC, `add name="wg3" mtu=1420`) || strings.Contains(extraRSC, "listen-port") || !strings.Contains(extraRSC, `add address=172.22.2.3/32 interface="wg3"`) {
		t.Fatalf("extra WG snippet missing expected wg3 config:\n%s", extraRSC)
	}

	// 4. Reject newline injection in password
	if _, err := RenderMikrotikRouterConfig(MikrotikRouterRenderParams{
		TemplateKey:   "hap-lite",
		AdminPassword: "good\n/system reset-configuration",
		Interfaces: []MikrotikWireguardInterface{
			{
				Index:           1,
				PrivateKey:      priv1,
				ServerPublicKey: srvPub,
				EndpointHost:    "vpn1.wiredeck.remoteconnect.hu",
				EndpointPort:    51820,
				PeerIP:          "172.22.2.1",
			},
		},
	}); err == nil {
		t.Fatal("expected error for newline in password")
	}
}
