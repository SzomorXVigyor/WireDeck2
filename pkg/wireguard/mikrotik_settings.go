package wireguard

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"strings"
)

// WAN modes for routers with a wired WAN port.
const (
	WanModeDHCP   = "DHCP"
	WanModeStatic = "STATIC"
)

// lanParents are the only ranges a router LAN may use. The VPN side always uses 172.x,
// so these never collide with it.
var lanParents = []netip.Prefix{
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("10.200.0.0/16"),
}

// MikrotikSettings are the per-router setup values that change the generated board config.
// Empty fields mean "template default", so routers without settings render as before.
type MikrotikSettings struct {
	// LAN group (every template): bridge1 subnet, router address and DHCP pool.
	LanSubnet string `json:"lanSubnet,omitempty" maxLength:"18"`

	// WAN group (templates with a wired WAN port only): DHCP client or static address.
	WanMode    string   `json:"wanMode,omitempty" enum:"DHCP,STATIC"`
	WanAddress string   `json:"wanAddress,omitempty" maxLength:"18"`
	WanGateway string   `json:"wanGateway,omitempty" maxLength:"15"`
	WanDNS     []string `json:"wanDns,omitempty" maxItems:"3"`
}

// Normalize validates s for tpl and returns the canonical form to store. DHCP WAN mode is
// the default and is stored as empty, dropping any static fields.
func (s MikrotikSettings) Normalize(tpl MikrotikTemplate) (MikrotikSettings, error) {
	var out MikrotikSettings
	if v := strings.TrimSpace(s.LanSubnet); v != "" {
		lan, err := parseLanSubnet(v)
		if err != nil {
			return MikrotikSettings{}, err
		}
		out.LanSubnet = lan.String()
	}

	switch mode := strings.ToUpper(strings.TrimSpace(s.WanMode)); mode {
	case "", WanModeDHCP:
		return out, nil
	case WanModeStatic:
	default:
		return MikrotikSettings{}, fmt.Errorf("WAN mode must be DHCP or STATIC, got %q", s.WanMode)
	}
	if tpl.WANInterface == "" {
		return MikrotikSettings{}, fmt.Errorf("%s has no wired WAN port, so it cannot use a static WAN address", tpl.Name)
	}

	addr, err := netip.ParsePrefix(strings.TrimSpace(s.WanAddress))
	if err != nil || !addr.Addr().Is4() || addr.Bits() < 8 || addr.Bits() > 30 {
		return MikrotikSettings{}, fmt.Errorf("WAN address must be IPv4 with a /8 to /30 prefix, e.g. 203.0.113.10/24")
	}
	wanNet := addr.Masked()
	if addr.Addr() == wanNet.Addr() || addr.Addr() == lastAddr(wanNet) {
		return MikrotikSettings{}, fmt.Errorf("WAN address %s is the network or broadcast address of %s", addr.Addr(), wanNet)
	}
	gw, err := netip.ParseAddr(strings.TrimSpace(s.WanGateway))
	if err != nil || !gw.Is4() || !wanNet.Contains(gw) || gw == addr.Addr() || gw == wanNet.Addr() || gw == lastAddr(wanNet) {
		return MikrotikSettings{}, fmt.Errorf("WAN gateway must be a host address inside %s other than the WAN address", wanNet)
	}
	lan, err := out.EffectiveLAN(tpl)
	if err != nil {
		return MikrotikSettings{}, err
	}
	if wanNet.Overlaps(lan) {
		return MikrotikSettings{}, fmt.Errorf("WAN subnet %s overlaps the LAN subnet %s", wanNet, lan)
	}
	var dns []string
	for _, d := range s.WanDNS {
		if d = strings.TrimSpace(d); d == "" {
			continue
		}
		ip, err := netip.ParseAddr(d)
		if err != nil || !ip.Is4() {
			return MikrotikSettings{}, fmt.Errorf("DNS server %q is not an IPv4 address", d)
		}
		dns = append(dns, ip.String())
	}
	if len(dns) == 0 || len(dns) > 3 {
		return MikrotikSettings{}, fmt.Errorf("a static WAN needs 1 to 3 DNS servers")
	}

	out.WanMode = WanModeStatic
	out.WanAddress = addr.String()
	out.WanGateway = gw.String()
	out.WanDNS = dns
	return out, nil
}

// EffectiveLAN returns the LAN subnet the router will use: the configured one, else the
// template default.
func (s MikrotikSettings) EffectiveLAN(tpl MikrotikTemplate) (netip.Prefix, error) {
	if s.LanSubnet != "" {
		return parseLanSubnet(s.LanSubnet)
	}
	return netip.ParsePrefix(tpl.DefaultLANSubnet)
}

func parseLanSubnet(v string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(v)
	if err != nil || !p.Addr().Is4() {
		return netip.Prefix{}, fmt.Errorf("LAN subnet %q is not an IPv4 CIDR, e.g. 192.168.42.0/24", v)
	}
	if p != p.Masked() {
		return netip.Prefix{}, fmt.Errorf("LAN subnet %s has host bits set, use %s", p, p.Masked())
	}
	if p.Bits() < 16 || p.Bits() > 28 {
		return netip.Prefix{}, fmt.Errorf("LAN subnet %s must be between /16 and /28", p)
	}
	for _, parent := range lanParents {
		if parent.Contains(p.Addr()) {
			return p, nil
		}
	}
	return netip.Prefix{}, fmt.Errorf("LAN subnet %s must be inside 192.168.0.0/16 or 10.200.0.0/16", p)
}

// renderBoard fills the LAN and WAN placeholders of a board template.
func (s MikrotikSettings) renderBoard(tpl MikrotikTemplate, board string) (string, error) {
	lan, err := s.EffectiveLAN(tpl)
	if err != nil {
		return "", err
	}
	// Router takes the first address; DHCP hands out from the second up to 5 before the
	// broadcast (.2-.250 on a /24), leaving the top few for static devices.
	routerIP := lan.Addr().Next()
	poolStart := routerIP.Next()
	poolEnd := addrFromU32(addrToU32(lastAddr(lan)) - 5)

	wan := ""
	if tpl.WANInterface != "" {
		file := mikrotikWanDHCPFile
		if s.WanMode == WanModeStatic {
			file = mikrotikWanStaticFile
		}
		wanTpl, err := readEmbeddedTemplate(file)
		if err != nil {
			return "", err
		}
		wan = strings.NewReplacer(
			"{{WAN_INTERFACE}}", tpl.WANInterface,
			"{{WAN_ADDRESS}}", s.WanAddress,
			"{{WAN_GATEWAY}}", s.WanGateway,
			"{{WAN_DNS}}", strings.Join(s.WanDNS, ","),
		).Replace(wanTpl)
	}

	return strings.NewReplacer(
		"{{WAN_CONFIG}}", wan,
		"{{LAN_CIDR}}", lan.String(),
		"{{LAN_NETWORK}}", lan.Addr().String(),
		"{{LAN_PREFIX_LEN}}", fmt.Sprintf("%d", lan.Bits()),
		"{{LAN_ROUTER_IP}}", routerIP.String(),
		"{{LAN_POOL}}", poolStart.String()+"-"+poolEnd.String(),
	).Replace(board), nil
}

func lastAddr(p netip.Prefix) netip.Addr {
	return addrFromU32(addrToU32(p.Masked().Addr()) | (1<<(32-p.Bits()) - 1))
}

func addrToU32(a netip.Addr) uint32 {
	b := a.As4()
	return binary.BigEndian.Uint32(b[:])
}

func addrFromU32(v uint32) netip.Addr {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return netip.AddrFrom4(b)
}
