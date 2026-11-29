package wireguard

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"golang.org/x/crypto/curve25519"
)

// PeerType constants for Managed VPN Server endpoints.
const (
	PeerTypeSystemRelay = "SYSTEM_RELAY"
	PeerTypeSystemAdmin = "SYSTEM_ADMIN"
	PeerTypeUser        = "USER"
	PeerTypeManagement  = "MANAGEMENT"
	PeerTypeSite        = "SITE"
)

// NormalizePeerType normalizes user-supplied peer types (accepting legacy aliases ROUTER_4G -> MANAGEMENT, MIKROTIK -> SITE).
func NormalizePeerType(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "ROUTER_4G", PeerTypeManagement:
		return PeerTypeManagement
	case "MIKROTIK", PeerTypeSite:
		return PeerTypeSite
	default:
		return strings.ToUpper(strings.TrimSpace(raw))
	}
}

// GenerateKeypair creates a fresh WireGuard Curve25519 keypair (base64-encoded 32-byte keys).
func GenerateKeypair() (privateKeyB64, publicKeyB64 string, err error) {
	var priv [32]byte
	if _, err := rand.Read(priv[:]); err != nil {
		return "", "", fmt.Errorf("read random private key: %w", err)
	}
	// Standard WireGuard Curve25519 clamping
	priv[0] &= 248
	priv[31] = (priv[31] & 127) | 64

	pub, err := curve25519.X25519(priv[:], curve25519.Basepoint)
	if err != nil {
		return "", "", fmt.Errorf("derive public key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(priv[:]), base64.StdEncoding.EncodeToString(pub), nil
}

// GeneratePresharedKey generates a 32-byte random base64-encoded WireGuard preshared key.
func GeneratePresharedKey() (string, error) {
	var psk [32]byte
	if _, err := rand.Read(psk[:]); err != nil {
		return "", fmt.Errorf("read random preshared key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(psk[:]), nil
}

// ParseSubnet16 validates a site VPN /16 IPv4 private CIDR and ensures it does not overlap reservedCIDRs.
func ParseSubnet16(cidr string, reservedCIDRs []netip.Prefix) (netip.Prefix, error) {
	pfx, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("invalid VPN subnet CIDR %q: %w", cidr, err)
	}
	if !pfx.Addr().Is4() {
		return netip.Prefix{}, fmt.Errorf("VPN subnet %q must be IPv4", cidr)
	}
	if pfx.Bits() != 16 {
		return netip.Prefix{}, fmt.Errorf("VPN subnet %q must be a /16 network (e.g. 172.22.0.0/16)", cidr)
	}
	masked := pfx.Masked()
	if !masked.Addr().IsPrivate() {
		return netip.Prefix{}, fmt.Errorf("VPN subnet %s must be an RFC1918 private network", masked)
	}
	for _, res := range reservedCIDRs {
		if masked.Overlaps(res) {
			return netip.Prefix{}, fmt.Errorf("VPN subnet %s overlaps reserved platform CIDR %s", masked, res)
		}
	}
	return masked, nil
}

// SubnetIP returns <A>.<B>.<third>.<fourth> inside a /16 IPv4 prefix.
func SubnetIP(subnet16 netip.Prefix, third, fourth byte) netip.Addr {
	b := subnet16.Masked().Addr().As4()
	return netip.AddrFrom4([4]byte{b[0], b[1], third, fourth})
}

// ServerIP returns <A>.<B>.0.1 for the VPN server wg0 interface.
func ServerIP(subnet16 netip.Prefix) netip.Addr {
	return SubnetIP(subnet16, 0, 1)
}

// SystemRelayIP returns <A>.<B>.0.2 for the hidden WireDeck WireRelay tunnel client.
func SystemRelayIP(subnet16 netip.Prefix) netip.Addr {
	return SubnetIP(subnet16, 0, 2)
}

// SystemAdminIP returns <A>.<B>.0.3 for the hidden Platform Admin operator VPN client.
func SystemAdminIP(subnet16 netip.Prefix) netip.Addr {
	return SubnetIP(subnet16, 0, 3)
}

// UsersSubnetCIDR returns <A>.<B>.0.0/24 (real users + system peers).
func UsersSubnetCIDR(subnet16 netip.Prefix) string {
	return netip.PrefixFrom(SubnetIP(subnet16, 0, 0), 24).String()
}

// DeviceRangeCIDRs returns the canonical site /16 CIDR for WireRelay AllowedIPs and display metadata.
// L3 isolation between .0.0/24 peers (users/relay/admin) is enforced in kernel iptables by wg-agent.
func DeviceRangeCIDRs(subnet16 netip.Prefix) ([]string, error) {
	if !subnet16.IsValid() || !subnet16.Addr().Is4() || subnet16.Bits() != 16 {
		return nil, fmt.Errorf("expected valid IPv4 /16 prefix, got %q", subnet16)
	}
	return []string{subnet16.Masked().String()}, nil
}

// TargetDeviceSubnets returns the exact minimal CIDR cover of <A>.<B>.1.0 - <A>.<B>.255.255,
// excluding the <A>.<B>.0.0/24 user/system pool so Site Operators cannot point WebVNC or
// WebView targets at VPN user clients or system peers while still allowing management (.1.x)
// and site (.2.x+) routers/devices.
func TargetDeviceSubnets(subnet16 netip.Prefix) ([]string, error) {
	if !subnet16.IsValid() || !subnet16.Addr().Is4() || subnet16.Bits() != 16 {
		return nil, fmt.Errorf("expected valid IPv4 /16 prefix, got %q", subnet16)
	}
	masked := subnet16.Masked()
	return []string{
		netip.PrefixFrom(SubnetIP(masked, 1, 0), 24).String(),
		netip.PrefixFrom(SubnetIP(masked, 2, 0), 23).String(),
		netip.PrefixFrom(SubnetIP(masked, 4, 0), 22).String(),
		netip.PrefixFrom(SubnetIP(masked, 8, 0), 21).String(),
		netip.PrefixFrom(SubnetIP(masked, 16, 0), 20).String(),
		netip.PrefixFrom(SubnetIP(masked, 32, 0), 19).String(),
		netip.PrefixFrom(SubnetIP(masked, 64, 0), 18).String(),
		netip.PrefixFrom(SubnetIP(masked, 128, 0), 17).String(),
	}, nil
}

// ValidatePeerIP verifies that ip belongs to the designated pool for peerType inside subnet16.
func ValidatePeerIP(subnet16 netip.Prefix, peerType string, rawIP string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(rawIP))
	if err != nil || !addr.Is4() {
		return netip.Addr{}, fmt.Errorf("invalid IPv4 address %q", rawIP)
	}
	masked := subnet16.Masked()
	if !masked.Contains(addr) {
		return netip.Addr{}, fmt.Errorf("IP %s is outside site VPN subnet %s", addr, masked)
	}
	oct := addr.As4()
	switch NormalizePeerType(peerType) {
	case PeerTypeSystemRelay:
		if oct[2] != 0 || oct[3] != 2 {
			return netip.Addr{}, fmt.Errorf("SYSTEM_RELAY must use %s", SystemRelayIP(masked))
		}
	case PeerTypeSystemAdmin:
		if oct[2] != 0 || oct[3] != 3 {
			return netip.Addr{}, fmt.Errorf("SYSTEM_ADMIN must use %s", SystemAdminIP(masked))
		}
	case PeerTypeUser:
		if oct[2] != 0 || oct[3] < 10 || oct[3] > 254 {
			return netip.Addr{}, fmt.Errorf("USER IP must be in %s - %s", SubnetIP(masked, 0, 10), SubnetIP(masked, 0, 254))
		}
	case PeerTypeManagement:
		if oct[2] != 1 || oct[3] < 1 || oct[3] > 254 {
			return netip.Addr{}, fmt.Errorf("MANAGEMENT IP must be in %s - %s", SubnetIP(masked, 1, 1), SubnetIP(masked, 1, 254))
		}
	case PeerTypeSite:
		if oct[2] < 2 || oct[3] == 0 || oct[3] == 255 {
			return netip.Addr{}, fmt.Errorf("SITE IP must be in %s - %s (excluding .0 and .255)", SubnetIP(masked, 2, 1), SubnetIP(masked, 255, 254))
		}
	default:
		return netip.Addr{}, fmt.Errorf("unsupported peer type %q", peerType)
	}
	return addr, nil
}

// AllocateNextPeerIP returns the lowest unused IPv4 address for peerType inside subnet16.
func AllocateNextPeerIP(subnet16 netip.Prefix, peerType string, usedIPs map[string]struct{}) (netip.Addr, error) {
	masked := subnet16.Masked()
	switch NormalizePeerType(peerType) {
	case PeerTypeUser:
		for host := 10; host <= 254; host++ {
			cand := SubnetIP(masked, 0, byte(host))
			if _, taken := usedIPs[cand.String()]; !taken {
				return cand, nil
			}
		}
		return netip.Addr{}, errors.New("USER IP pool exhausted (.0.10 - .0.254)")
	case PeerTypeManagement:
		for host := 1; host <= 254; host++ {
			cand := SubnetIP(masked, 1, byte(host))
			if _, taken := usedIPs[cand.String()]; !taken {
				return cand, nil
			}
		}
		return netip.Addr{}, errors.New("MANAGEMENT IP pool exhausted (.1.1 - .1.254)")
	case PeerTypeSite:
		for third := 2; third <= 255; third++ {
			for host := 1; host <= 254; host++ {
				cand := SubnetIP(masked, byte(third), byte(host))
				if _, taken := usedIPs[cand.String()]; !taken {
					return cand, nil
				}
			}
		}
		return netip.Addr{}, errors.New("SITE IP pool exhausted (.2.1 - .255.254)")
	default:
		return netip.Addr{}, fmt.Errorf("cannot auto-allocate IP for peer type %q", peerType)
	}
}

// ClientConfigParams holds inputs for rendering a standard WireGuard client .conf file.
type ClientConfigParams struct {
	PrivateKey          string
	AddressIP           string // e.g. 172.22.0.10 (rendered as /32)
	MTU                 int
	ServerPublicKey     string
	PresharedKey        string
	EndpointHost        string
	EndpointPort        int
	AllowedIPs          []string
	PersistentKeepalive int
}

// BuildClientConfig renders a canonical WireGuard client configuration.
func BuildClientConfig(p ClientConfigParams) string {
	addr := strings.TrimSpace(p.AddressIP)
	if !strings.Contains(addr, "/") {
		addr += "/32"
	}
	keepalive := p.PersistentKeepalive
	if keepalive <= 0 {
		keepalive = 25
	}

	var b strings.Builder
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "PrivateKey = %s\n", strings.TrimSpace(p.PrivateKey))
	fmt.Fprintf(&b, "Address = %s\n", addr)
	if p.MTU >= 1280 && p.MTU <= 1420 {
		fmt.Fprintf(&b, "MTU = %d\n", p.MTU)
	}
	b.WriteString("\n[Peer]\n")
	fmt.Fprintf(&b, "PublicKey = %s\n", strings.TrimSpace(p.ServerPublicKey))
	if strings.TrimSpace(p.PresharedKey) != "" {
		fmt.Fprintf(&b, "PresharedKey = %s\n", strings.TrimSpace(p.PresharedKey))
	}
	fmt.Fprintf(&b, "Endpoint = %s:%d\n", strings.TrimSpace(p.EndpointHost), p.EndpointPort)
	fmt.Fprintf(&b, "AllowedIPs = %s\n", strings.Join(p.AllowedIPs, ", "))
	fmt.Fprintf(&b, "PersistentKeepalive = %d\n", keepalive)
	return b.String()
}

// ConfFingerprint returns the canonical lowercase hex SHA-256 hash of a config string.
func ConfFingerprint(conf string) string {
	sum := sha256.Sum256([]byte(conf))
	return hex.EncodeToString(sum[:])
}
