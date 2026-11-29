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

func TestRenderMikrotikFullAndWireguardOnly(t *testing.T) {
	priv, srvPub, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	psk, _ := GeneratePresharedKey()

	// 1. FULL mode with hap-lite + escaped admin password + WD-main / WD-main-peer
	fullRSC, err := RenderMikrotikConfig(MikrotikRenderParams{
		Mode:            MikrotikModeFull,
		TemplateKey:     "hap-lite",
		AdminPassword:   `P@ss$w0rd\"?1`,
		PrivateKey:      priv,
		PeerPublicKey:   srvPub,
		ServerPublicKey: srvPub,
		PresharedKey:    psk,
		EndpointHost:    "vpn1.wiredeck.remoteconnect.hu",
		EndpointPort:    51820,
		PeerIP:          "172.22.2.1",
		MTU:             1420,
	})
	if err != nil {
		t.Fatalf("RenderMikrotikConfig FULL failed: %v", err)
	}
	for _, want := range []string{
		`add address=192.168.42.1/24 disabled=no interface=bridge1 network=192.168.42.0`,
		`/user set [find name="admin"] password="P@ss\$w0rd\\\"\?1"`,
		`add name="WD-main" private-key="` + priv + `" mtu=1420`,
		`add name="WD-main-peer" interface="WD-main" public-key="` + srvPub + `" preshared-key="` + psk + `" endpoint-address="vpn1.wiredeck.remoteconnect.hu" endpoint-port=51820 allowed-address=0.0.0.0/0 persistent-keepalive=25`,
		`/ip/address add address=172.22.2.1/16 interface="WD-main"`,
		`add interface="WD-main" list=LAN`,
		`place-before=4`,
	} {
		if !strings.Contains(fullRSC, want) {
			t.Fatalf("FULL .rsc missing %q:\n%s", want, fullRSC)
		}
	}

	// 2. WIREGUARD_ONLY mode: no base config, no admin password line, WDC-<hex> interface/peer names
	wgOnlyRSC, err := RenderMikrotikConfig(MikrotikRenderParams{
		Mode:            MikrotikModeWireguardOnly,
		PrivateKey:      priv,
		PeerPublicKey:   "TEST_PEER_PUBKEY_SEED",
		ServerPublicKey: srvPub,
		PresharedKey:    psk,
		EndpointHost:    "vpn1.wiredeck.remoteconnect.hu",
		EndpointPort:    51820,
		PeerIP:          "172.22.2.2",
		MTU:             1420,
	})
	if err != nil {
		t.Fatalf("RenderMikrotikConfig WIREGUARD_ONLY failed: %v", err)
	}
	if strings.Contains(wgOnlyRSC, "bridge1") || strings.Contains(wgOnlyRSC, "/user set") {
		t.Fatalf("WIREGUARD_ONLY should not include base config or password:\n%s", wgOnlyRSC)
	}
	if !strings.Contains(wgOnlyRSC, `add name="WDC-`) || !strings.Contains(wgOnlyRSC, `-peer"`) || !strings.Contains(wgOnlyRSC, `/ip/address add address=172.22.2.2/16 interface="WDC-`) {
		t.Fatalf("WIREGUARD_ONLY missing expected WDC-<hex> interface/peer names:\n%s", wgOnlyRSC)
	}

	// 3. Reject newline injection in password
	if _, err := RenderMikrotikConfig(MikrotikRenderParams{
		Mode:            MikrotikModeFull,
		TemplateKey:     "hap-lite",
		AdminPassword:   "good\n/system reset-configuration",
		PrivateKey:      priv,
		ServerPublicKey: srvPub,
		EndpointHost:    "vpn1.wiredeck.remoteconnect.hu",
		EndpointPort:    51820,
		PeerIP:          "172.22.2.1",
	}); err == nil {
		t.Fatal("expected error for newline in password")
	}
}
