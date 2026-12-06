package wireguard

import (
	"embed"
	"fmt"
	"net/netip"
	"strings"
)

//go:embed mikrotik_templates/*.txt
var mikrotikTemplatesFS embed.FS

// Config formats for VPN endpoints.
const (
	ConfigFormatWireguard = "WIREGUARD" // Standard WireGuard client .conf
	ConfigFormatMikrotik  = "MIKROTIK"  // MikroTik RouterOS .rsc

	// MikrotikServiceUser is the dedicated RouterOS user the platform logs in with (REST API)
	// for version checks and updates. It is created by the 05-service-access script section.
	MikrotikServiceUser = "wiredeck"
	// MikrotikRESTPort is the router's www service port used for the REST API.
	MikrotikRESTPort = 80
)

const (
	mikrotikBaseCommonFile    = "mikrotik_templates/02-base-common.txt"
	mikrotikAdminPasswordFile = "mikrotik_templates/03-admin-password.txt"
	mikrotikWGPeerFile        = "mikrotik_templates/04-wg-peer-template.txt"
	mikrotikServiceAccessFile = "mikrotik_templates/05-service-access.txt"
	mikrotikWanDHCPFile       = "mikrotik_templates/wan-dhcp.txt"
	mikrotikWanStaticFile     = "mikrotik_templates/wan-static.txt"
)

// MikrotikTemplate describes an embedded RouterOS board base configuration.
// To add more models later, drop a 01-board-<key>.txt file into
// pkg/wireguard/mikrotik_templates/ and add an entry below.
type MikrotikTemplate struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	DeviceType  string `json:"deviceType"`
	Description string `json:"description"`
	FileName    string `json:"-"`

	// DefaultLANSubnet is used when a router has no LAN subnet set.
	DefaultLANSubnet string `json:"defaultLanSubnet"`
	// WANInterface is the wired WAN port, or empty for boards without one (LTE).
	WANInterface string `json:"wanInterface,omitempty"`
}

// MikrotikTemplateSummary is returned to Platform Admin UI dropdowns.
type MikrotikTemplateSummary struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	DeviceType  string `json:"deviceType"`
	Description string `json:"description"`

	DefaultLANSubnet string `json:"defaultLanSubnet"`
	WANInterface     string `json:"wanInterface,omitempty"`
}

var mikrotikTemplateRegistry = []MikrotikTemplate{
	{
		Key:         "hap-lite",
		Name:        "MikroTik hAP lite",
		DeviceType:  "hAP lite (RB941-2nD)",
		Description: "4-port Ethernet (ether1 WAN, ether2-4 bridge1, status LEDs).",
		FileName:    "mikrotik_templates/01-board-hap-lite.txt",

		DefaultLANSubnet: "192.168.42.0/24",
		WANInterface:     "ether1",
	},
	{
		Key:         "hap",
		Name:        "MikroTik hAP",
		DeviceType:  "hAP (5-port Ethernet)",
		Description: "5-port Ethernet (ether1 WAN, ether2-5 bridge1).",
		FileName:    "mikrotik_templates/01-board-hap.txt",

		DefaultLANSubnet: "192.168.42.0/24",
		WANInterface:     "ether1",
	},
	{
		Key:         "hap-wan5",
		Name:        "MikroTik hAP (WAN on ether5)",
		DeviceType:  "hAP (5-port Ethernet)",
		Description: "5-port Ethernet (ether5 WAN, PoE-out left at factory auto-on, ether1-4 bridge1).",
		FileName:    "mikrotik_templates/01-board-hap-wan5.txt",

		DefaultLANSubnet: "192.168.42.0/24",
		WANInterface:     "ether5",
	},
	{
		Key:         "wap-r",
		Name:        "MikroTik wAP R",
		DeviceType:  "wAP R (4G LTE/PPP)",
		Description: "4G LTE/PPP WAN uplink (usb1) with ether1 bridge1.",
		FileName:    "mikrotik_templates/01-board-wap-r.txt",

		DefaultLANSubnet: "192.168.43.0/24",
	},
}

// ListMikrotikTemplates returns all embedded MikroTik board templates.
func ListMikrotikTemplates() []MikrotikTemplateSummary {
	out := make([]MikrotikTemplateSummary, 0, len(mikrotikTemplateRegistry))
	for _, t := range mikrotikTemplateRegistry {
		out = append(out, MikrotikTemplateSummary{
			Key:         t.Key,
			Name:        t.Name,
			DeviceType:  t.DeviceType,
			Description: t.Description,

			DefaultLANSubnet: t.DefaultLANSubnet,
			WANInterface:     t.WANInterface,
		})
	}
	return out
}

// GetMikrotikTemplate looks up an embedded board template by key.
func GetMikrotikTemplate(key string) (MikrotikTemplate, bool) {
	k := strings.TrimSpace(key)
	for _, t := range mikrotikTemplateRegistry {
		if t.Key == k {
			return t, true
		}
	}
	return MikrotikTemplate{}, false
}

// DefaultMikrotikTemplateKey returns the default board template key.
func DefaultMikrotikTemplateKey() string {
	return mikrotikTemplateRegistry[0].Key
}

// MikrotikInterfaceName returns the incremental RouterOS WireGuard interface name (wg1, wg2, ...).
func MikrotikInterfaceName(index int) string {
	if index < 1 {
		index = 1
	}
	return fmt.Sprintf("wg%d", index)
}

// MikrotikWireguardInterface holds the parameters for a single WireGuard interface/peer block on a MikroTik router.
type MikrotikWireguardInterface struct {
	Index           int // 1 -> wg1, 2 -> wg2, ...
	PrivateKey      string
	ServerPublicKey string
	PresharedKey    string
	EndpointHost    string
	EndpointPort    int
	PeerIP          string // e.g. 172.22.2.1 (rendered as /32)
	MTU             int    // default 1420
}

// MikrotikRouterRenderParams holds the inputs needed to render a full MikroTik RouterOS .rsc configuration.
type MikrotikRouterRenderParams struct {
	TemplateKey   string
	AdminPassword string
	Interfaces    []MikrotikWireguardInterface
	// ServicePassword enables the trailing "service access" section (dedicated REST user).
	// ServiceAllowedIP is the only source address that user may log in from (the site relay IP).
	ServicePassword  string
	ServiceAllowedIP string
	// Settings fill the LAN and WAN parts of the board template; zero value = template defaults.
	Settings MikrotikSettings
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

func readEmbeddedTemplate(path string) (string, error) {
	raw, err := mikrotikTemplatesFS.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("load embedded MikroTik template %q: %w", path, err)
	}
	return strings.TrimRight(string(raw), "\r\n"), nil
}

func renderMikrotikWGBlock(iface MikrotikWireguardInterface) (string, error) {
	escPriv, err := EscapeRouterOSString(strings.TrimSpace(iface.PrivateKey))
	if err != nil {
		return "", fmt.Errorf("invalid private key: %w", err)
	}
	escSrvPub, err := EscapeRouterOSString(strings.TrimSpace(iface.ServerPublicKey))
	if err != nil {
		return "", fmt.Errorf("invalid server public key: %w", err)
	}
	escPSK, err := EscapeRouterOSString(strings.TrimSpace(iface.PresharedKey))
	if err != nil {
		return "", fmt.Errorf("invalid preshared key: %w", err)
	}
	escHost, err := EscapeRouterOSString(strings.TrimSpace(iface.EndpointHost))
	if err != nil {
		return "", fmt.Errorf("invalid endpoint host: %w", err)
	}

	mtu := iface.MTU
	if mtu < 1280 || mtu > 1420 {
		mtu = 1420
	}
	peerIP := strings.TrimSpace(iface.PeerIP)
	if slash := strings.IndexByte(peerIP, '/'); slash >= 0 {
		peerIP = peerIP[:slash]
	}
	escIP, err := EscapeRouterOSString(peerIP)
	if err != nil {
		return "", fmt.Errorf("invalid peer IP: %w", err)
	}

	idx := iface.Index
	if idx < 1 {
		idx = 1
	}
	wgName := MikrotikInterfaceName(idx)

	pskPart := ""
	if escPSK != "" {
		pskPart = fmt.Sprintf(` preshared-key="%s"`, escPSK)
	}

	tplText, err := readEmbeddedTemplate(mikrotikWGPeerFile)
	if err != nil {
		return "", err
	}
	replacer := strings.NewReplacer(
		"{{WG_NAME}}", wgName,
		"{{WG_MTU}}", fmt.Sprintf("%d", mtu),
		"{{WG_PRIVATE_KEY}}", escPriv,
		"{{WG_PUBLIC_KEY}}", escSrvPub,
		"{{WG_PSK_PART}}", pskPart,
		"{{WG_ENDPOINT}}", escHost,
		"{{WG_ENDPOINT_PORT}}", fmt.Sprintf("%d", iface.EndpointPort),
		"{{WG_IP}}", escIP,
	)
	return replacer.Replace(tplText), nil
}

// RenderMikrotikWireguardInterface renders a standalone RouterOS .rsc snippet for one WireGuard interface
// (used when exporting an extra WG interface to paste into an already-provisioned router).
func RenderMikrotikWireguardInterface(iface MikrotikWireguardInterface) (string, error) {
	block, err := renderMikrotikWGBlock(iface)
	if err != nil {
		return "", err
	}
	return block + "\n", nil
}

// RenderMikrotikRouterConfig reproduces a complete RouterOS .rsc configuration:
// board config (01-board-*) + common base config (02-base-common) + optional admin password (03-admin-password)
// + all WireGuard interfaces belonging to the router (04-wg-peer-template for wg1, wg2, ...).
func RenderMikrotikRouterConfig(p MikrotikRouterRenderParams) (string, error) {
	if len(p.Interfaces) == 0 {
		return "", fmt.Errorf("at least one WireGuard interface is required")
	}

	tplKey := strings.TrimSpace(p.TemplateKey)
	if tplKey == "" {
		tplKey = DefaultMikrotikTemplateKey()
	}
	tpl, ok := GetMikrotikTemplate(tplKey)
	if !ok {
		return "", fmt.Errorf("unknown MikroTik template %q", tplKey)
	}

	boardText, err := readEmbeddedTemplate(tpl.FileName)
	if err != nil {
		return "", err
	}
	settings, err := p.Settings.Normalize(tpl)
	if err != nil {
		return "", fmt.Errorf("invalid router settings: %w", err)
	}
	if boardText, err = settings.renderBoard(tpl, boardText); err != nil {
		return "", err
	}
	commonText, err := readEmbeddedTemplate(mikrotikBaseCommonFile)
	if err != nil {
		return "", err
	}

	parts := make([]string, 0, 3+len(p.Interfaces))
	if boardText != "" {
		parts = append(parts, boardText)
	}
	if commonText != "" {
		parts = append(parts, commonText)
	}
	if p.AdminPassword != "" {
		escPass, err := EscapeRouterOSString(p.AdminPassword)
		if err != nil {
			return "", fmt.Errorf("invalid admin password: %w", err)
		}
		passTpl, err := readEmbeddedTemplate(mikrotikAdminPasswordFile)
		if err != nil {
			return "", err
		}
		parts = append(parts, strings.ReplaceAll(passTpl, "{{ADMIN_PASSWORD}}", escPass))
	}

	for _, iface := range p.Interfaces {
		block, err := renderMikrotikWGBlock(iface)
		if err != nil {
			return "", err
		}
		parts = append(parts, block)
	}

	// Service access goes last so it can also be pasted on its own into an already-provisioned router.
	if p.ServicePassword != "" {
		section, err := renderMikrotikServiceAccess(p.ServicePassword, p.ServiceAllowedIP, p.Interfaces[0].Index)
		if err != nil {
			return "", err
		}
		parts = append(parts, section)
	}
	return strings.Join(parts, "\n\n") + "\n", nil
}

func renderMikrotikServiceAccess(password, allowedIP string, primaryIndex int) (string, error) {
	escPass, err := EscapeRouterOSString(password)
	if err != nil {
		return "", fmt.Errorf("invalid service password: %w", err)
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(allowedIP))
	if err != nil || !addr.Is4() {
		return "", fmt.Errorf("invalid service allowed IP %q", allowedIP)
	}
	tplText, err := readEmbeddedTemplate(mikrotikServiceAccessFile)
	if err != nil {
		return "", err
	}
	return strings.NewReplacer(
		"{{SERVICE_USER}}", MikrotikServiceUser,
		"{{SERVICE_PASSWORD}}", escPass,
		"{{RELAY_IP}}", addr.String(),
		"{{WG_NAME}}", MikrotikInterfaceName(primaryIndex),
	).Replace(tplText), nil
}
