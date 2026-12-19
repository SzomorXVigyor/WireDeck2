package wireguard

// MikroTikManagementPorts lists all standard MikroTik RouterOS /ip service management ports:
// FTP (21), SSH (22), Telnet (23), WWW/REST (80), WWW-SSL/REST-SSL (443),
// Winbox (8291), API (8728), and API-SSL (8729).
//
// WebView devices, WebVNC targets, and scoped WireRelay tokens (SITE_DATA / PORTAL)
// must never connect to these ports. Privileged router-management services (such as
// RouterOS REST or future firmware update workflows) authenticate with the runner
// admin token and remain unaffected.
var MikroTikManagementPorts = []uint32{21, 22, 23, 80, 443, 8291, 8728, 8729}

// IsMikroTikManagementPort reports whether port is a reserved MikroTik RouterOS management port.
func IsMikroTikManagementPort(port int) bool {
	switch port {
	case 21, 22, 23, 80, 443, 8291, 8728, 8729:
		return true
	default:
		return false
	}
}

// DefaultDeniedPorts returns a fresh slice copy of MikroTikManagementPorts for WireRelay TokenPolicy.DeniedPorts.
func DefaultDeniedPorts() []uint32 {
	out := make([]uint32, len(MikroTikManagementPorts))
	copy(out, MikroTikManagementPorts)
	return out
}
