package wireguard

import (
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"strings"
)

//go:embed mikrotik_templates/*.txt
var mikrotikTemplatesFS embed.FS

// MikroTik provisioning modes.
const (
	MikrotikModeFull          = "FULL"
	MikrotikModeWireguardOnly = "WIREGUARD_ONLY"
)

// MikrotikTemplate describes a hardcoded/embedded RouterOS device base configuration.
// To add more models later (e.g. wAP R, hEX S, hAP ax2), drop a .txt file into
// pkg/wireguard/mikrotik_templates/ and add an entry below.
type MikrotikTemplate struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	DeviceType  string `json:"deviceType"`
	Description string `json:"description"`
	FileName    string `json:"-"`
}

// MikrotikTemplateSummary is returned to Platform Admin UI dropdowns.
type MikrotikTemplateSummary struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	DeviceType  string `json:"deviceType"`
	Description string `json:"description"`
}

var mikrotikTemplateRegistry = []MikrotikTemplate{
	{
		Key:         "hap-lite",
		Name:        "MikroTik hAP lite",
		DeviceType:  "hAP lite (RB941-2nD)",
		Description: "Standard hAP lite RouterOS base config (bridge1, 192.168.42.0/24 DHCP, WAN/LAN lists, firewall, NAT).",
		FileName:    "mikrotik_templates/hap-lite.txt",
	},
}

// ListMikrotikTemplates returns all hardcoded MikroTik device base templates.
func ListMikrotikTemplates() []MikrotikTemplateSummary {
	out := make([]MikrotikTemplateSummary, 0, len(mikrotikTemplateRegistry))
	for _, t := range mikrotikTemplateRegistry {
		out = append(out, MikrotikTemplateSummary{
			Key:         t.Key,
			Name:        t.Name,
			DeviceType:  t.DeviceType,
			Description: t.Description,
		})
	}
	return out
}

// GetMikrotikTemplate looks up a hardcoded template by key.
func GetMikrotikTemplate(key string) (MikrotikTemplate, bool) {
	k := strings.TrimSpace(key)
	for _, t := range mikrotikTemplateRegistry {
		if t.Key == k {
			return t, true
		}
	}
	return MikrotikTemplate{}, false
}

// DefaultMikrotikTemplateKey returns the default device template key for FULL mode.
func DefaultMikrotikTemplateKey() string {
	return mikrotikTemplateRegistry[0].Key
}

const mikrotikWireguardSnippet = `/interface wireguard
add name="#WGIFACE#" private-key="#PVKEY#" mtu=#MTU#
/interface wireguard peers
add name="#WGPEER#" interface="#WGIFACE#" public-key="#PBKEY#" preshared-key="#PSKEY#" endpoint-address="#VPNIP#" endpoint-port=#PORT# allowed-address=0.0.0.0/0 persistent-keepalive=25
/ip/address add address=#IP# interface="#WGIFACE#"

/interface list member
add interface="#WGIFACE#" list=LAN

/ip firewall filter
add chain=input in-interface="#WGIFACE#" protocol=icmp action=accept comment="Allow ICMP from WireGuard" place-before=4`

const mikrotikWireguardSnippetNoPSK = `/interface wireguard
add name="#WGIFACE#" private-key="#PVKEY#" mtu=#MTU#
/interface wireguard peers
add name="#WGPEER#" interface="#WGIFACE#" public-key="#PBKEY#" endpoint-address="#VPNIP#" endpoint-port=#PORT# allowed-address=0.0.0.0/0 persistent-keepalive=25
/ip/address add address=#IP# interface="#WGIFACE#"

/interface list member
add interface="#WGIFACE#" list=LAN

/ip firewall filter
add chain=input in-interface="#WGIFACE#" protocol=icmp action=accept comment="Allow ICMP from WireGuard" place-before=4`

const mikrotikAdminPasswordLine = `/user set [find name="admin"] password="#ADMINPASS#"`

// MikrotikRenderParams holds the inputs needed to reproduce a RouterOS .rsc configuration on demand.
type MikrotikRenderParams struct {
	Mode            string // FULL | WIREGUARD_ONLY
	TemplateKey     string // Required when Mode == FULL
	AdminPassword   string // Optional/used only when Mode == FULL
	PrivateKey      string
	PeerPublicKey   string // Used to derive collision-free deterministic WDC-<6hex> name in WIREGUARD_ONLY mode
	ServerPublicKey string
	PresharedKey    string
	EndpointHost    string
	EndpointPort    int
	PeerIP          string // e.g. 172.22.2.1 (rendered as 172.22.2.1/16)
	SubnetMaskBits  int    // default 16
	MTU             int    // default 1420
}

// EscapeRouterOSString escapes characters with special meaning inside RouterOS double-quoted strings
// and rejects control characters (including CR/LF) to prevent command injection.
func EscapeRouterOSString(s string) (string, error) {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("value contains disallowed control character (0x%02x)", r)
		}
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		switch r {
		case '\\', '"', '$', '?':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String(), nil
}

// mikrotikInterfaceNames returns the WireGuard interface and peer names:
//   - FULL mode: "WD-main" and "WD-main-peer"
//   - WIREGUARD_ONLY mode: "WDC-<6hex>" and "WDC-<6hex>-peer" (collision-free & deterministic per key)
func mikrotikInterfaceNames(mode, seed string) (ifaceName, peerName string) {
	if mode == MikrotikModeWireguardOnly {
		var suffix string
		if s := strings.TrimSpace(seed); s != "" {
			sum := sha256.Sum256([]byte(s))
			suffix = hex.EncodeToString(sum[:3])
		} else {
			var b [3]byte
			_, _ = rand.Read(b[:])
			suffix = hex.EncodeToString(b[:])
		}
		iface := "WDC-" + suffix
		return iface, iface + "-peer"
	}
	return "WD-main", "WD-main-peer"
}

// RenderMikrotikConfig reproduces either a FULL RouterOS config (base device .txt + admin password + WireGuard snippet)
// or a WIREGUARD_ONLY RouterOS snippet (WireGuard interface, peer, address, LAN list member, ICMP rule).
func RenderMikrotikConfig(p MikrotikRenderParams) (string, error) {
	mode := strings.ToUpper(strings.TrimSpace(p.Mode))
	if mode == "" {
		mode = MikrotikModeFull
	}
	if mode != MikrotikModeFull && mode != MikrotikModeWireguardOnly {
		return "", fmt.Errorf("unsupported MikroTik config mode %q", p.Mode)
	}

	escPriv, err := EscapeRouterOSString(strings.TrimSpace(p.PrivateKey))
	if err != nil {
		return "", fmt.Errorf("invalid private key: %w", err)
	}
	escSrvPub, err := EscapeRouterOSString(strings.TrimSpace(p.ServerPublicKey))
	if err != nil {
		return "", fmt.Errorf("invalid server public key: %w", err)
	}
	escPSK, err := EscapeRouterOSString(strings.TrimSpace(p.PresharedKey))
	if err != nil {
		return "", fmt.Errorf("invalid preshared key: %w", err)
	}
	escHost, err := EscapeRouterOSString(strings.TrimSpace(p.EndpointHost))
	if err != nil {
		return "", fmt.Errorf("invalid endpoint host: %w", err)
	}

	mtu := p.MTU
	if mtu < 1280 || mtu > 1420 {
		mtu = 1420
	}
	maskBits := p.SubnetMaskBits
	if maskBits <= 0 || maskBits > 32 {
		maskBits = 16
	}
	peerCIDR := strings.TrimSpace(p.PeerIP)
	if !strings.Contains(peerCIDR, "/") {
		peerCIDR = fmt.Sprintf("%s/%d", peerCIDR, maskBits)
	}

	seed := p.PeerPublicKey
	if seed == "" {
		seed = p.PrivateKey
	}
	wgIface, wgPeer := mikrotikInterfaceNames(mode, seed)

	snippet := mikrotikWireguardSnippet
	if escPSK == "" {
		snippet = mikrotikWireguardSnippetNoPSK
	}
	wgReplacer := strings.NewReplacer(
		"#WGIFACE#", wgIface,
		"#WGPEER#", wgPeer,
		"#PVKEY#", escPriv,
		"#PBKEY#", escSrvPub,
		"#PSKEY#", escPSK,
		"#VPNIP#", escHost,
		"#PORT#", fmt.Sprintf("%d", p.EndpointPort),
		"#IP#", peerCIDR,
		"#MTU#", fmt.Sprintf("%d", mtu),
	)
	renderedWG := wgReplacer.Replace(snippet)

	if mode == MikrotikModeWireguardOnly {
		return renderedWG + "\n", nil
	}

	// FULL mode: embedded base device .txt + admin password + WireGuard snippet
	tplKey := strings.TrimSpace(p.TemplateKey)
	if tplKey == "" {
		tplKey = DefaultMikrotikTemplateKey()
	}
	tpl, ok := GetMikrotikTemplate(tplKey)
	if !ok {
		return "", fmt.Errorf("unknown MikroTik template %q", tplKey)
	}
	rawBase, err := mikrotikTemplatesFS.ReadFile(tpl.FileName)
	if err != nil {
		return "", fmt.Errorf("load embedded MikroTik template %q: %w", tpl.Key, err)
	}
	baseText := strings.TrimRight(string(rawBase), "\r\n")

	var parts []string
	if baseText != "" {
		parts = append(parts, baseText)
	}
	if p.AdminPassword != "" {
		escPass, err := EscapeRouterOSString(p.AdminPassword)
		if err != nil {
			return "", fmt.Errorf("invalid admin password: %w", err)
		}
		parts = append(parts, strings.ReplaceAll(mikrotikAdminPasswordLine, "#ADMINPASS#", escPass))
	}
	parts = append(parts, renderedWG)
	return strings.Join(parts, "\n\n") + "\n", nil
}
