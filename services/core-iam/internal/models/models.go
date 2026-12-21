package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/wireguard"
)

const (
	UserStatusInvited  = "INVITED"
	UserStatusActive   = "ACTIVE"
	UserStatusDisabled = "DISABLED"

	TokenTypeInvite        = "INVITE"
	TokenTypePasswordReset = "PASSWORD_RESET"

	RoleSiteOperator = "SITE_OPERATOR"
	RoleSiteMember   = "SITE_MEMBER"

	VPNModeExternal = "EXTERNAL"
	VPNModeManaged  = "MANAGED"
)

// User represents a platform account; invited users have a nil PasswordHash until activation.
type User struct {
	bun.BaseModel `bun:"table:users,alias:u"`

	ID              uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	Email           string    `bun:"email,notnull,unique"`
	PasswordHash    *string   `bun:"password_hash"`
	Status          string    `bun:"status,notnull"`
	IsPlatformAdmin bool      `bun:"is_platform_admin,notnull"`
	CreatedAt       time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt       time.Time `bun:"updated_at,notnull,default:now()"`
}

// UserToken stores hashed single-use invite and password-reset tokens; UsedAt marks consumption.
type UserToken struct {
	bun.BaseModel `bun:"table:user_tokens,alias:ut"`

	ID        uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	UserID    uuid.UUID  `bun:"user_id,notnull,type:uuid"`
	Type      string     `bun:"type,notnull"`
	TokenHash string     `bun:"token_hash,notnull,unique"`
	ExpiresAt time.Time  `bun:"expires_at,notnull"`
	UsedAt    *time.Time `bun:"used_at"`
	CreatedAt time.Time  `bun:"created_at,notnull,default:now()"`
}

// PendingEmailScrub records a deleted user email pending downstream notification-list removal.
type PendingEmailScrub struct {
	bun.BaseModel `bun:"table:pending_email_scrubs,alias:pes"`

	Email     string    `bun:"email,pk"`
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`
}

// RefreshToken tracks rotating browser sessions; ReplacedByID chains rotations to detect token reuse.
type RefreshToken struct {
	bun.BaseModel `bun:"table:refresh_tokens,alias:rt"`

	ID           uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	UserID       uuid.UUID  `bun:"user_id,notnull,type:uuid"`
	TokenHash    string     `bun:"token_hash,notnull,unique"`
	ExpiresAt    time.Time  `bun:"expires_at,notnull"`
	RevokedAt    *time.Time `bun:"revoked_at"`
	ReplacedByID *uuid.UUID `bun:"replaced_by_id,type:uuid"`
	CreatedAt    time.Time  `bun:"created_at,notnull,default:now()"`
}

// Site is the persisted site record; Status, HandshakeState, and LastHandshakeAt are computed from live runner telemetry.
type Site struct {
	bun.BaseModel `bun:"table:sites,alias:s"`

	ID                     uuid.UUID                 `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	Name                   string                    `bun:"name,notnull"`
	Slug                   string                    `bun:"slug,notnull,unique"`
	VPNMode                string                    `bun:"vpn_mode,notnull"`
	TunnelNodeID           uuid.UUID                 `bun:"tunnel_node_id,notnull,type:uuid"`
	TunnelGRPCPort         int                       `bun:"tunnel_grpc_port,notnull"`
	WireguardConfEncrypted []byte                    `bun:"wireguard_conf_encrypted,notnull"`
	WireguardMeta          wireguard.Meta            `bun:"wireguard_meta,type:jsonb,notnull"`
	VncEnabled             bool                      `bun:"vnc_enabled,notnull"`
	WebviewEnabled         bool                      `bun:"webview_enabled,notnull"`
	IsActive               bool                      `bun:"is_active,notnull"`
	Limits                 internalclient.SiteLimits `bun:"limits,type:jsonb,notnull,default:'{}'"`
	Status                 string                    `bun:"-"`
	HandshakeState         string                    `bun:"-"`
	LastHandshakeAt        *time.Time                `bun:"-"`
	CreatedAt              time.Time                 `bun:"created_at,notnull,default:now()"`
	UpdatedAt              time.Time                 `bun:"updated_at,notnull,default:now()"`
}

// VPNNode represents a runner/VPN host with dedicated UDP (PortMin..PortMax) and WireRelay gRPC (TunnelPortMin..TunnelPortMax) port pools.
type VPNNode struct {
	bun.BaseModel `bun:"table:vpn_nodes,alias:vn"`

	ID               uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	Name             string    `bun:"name,notnull,unique"`
	Label            string    `bun:"label,notnull,default:'remote'"`
	AccessHost       string    `bun:"access_host,notnull"`
	PublicHost       string    `bun:"public_host,notnull"`
	APIURL           string    `bun:"api_url,notnull"`
	EnableVPNServers bool      `bun:"enable_vpn_servers,notnull,default:true"`
	EnableTunnels    bool      `bun:"enable_tunnels,notnull,default:true"`
	PortMin          int       `bun:"port_min,notnull,default:51820"`
	PortMax          int       `bun:"port_max,notnull,default:52820"`
	TunnelPortMin    int       `bun:"tunnel_port_min,notnull,default:19000"`
	TunnelPortMax    int       `bun:"tunnel_port_max,notnull,default:19999"`
	IsActive         bool      `bun:"is_active,notnull,default:true"`
	CreatedAt        time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt        time.Time `bun:"updated_at,notnull,default:now()"`
}

// SiteVPNServer holds the managed WireGate server configuration (1:1 with a MANAGED site); PrivateKeyEncrypted is AES-256-GCM sealed.
type SiteVPNServer struct {
	bun.BaseModel `bun:"table:site_vpn_servers,alias:svs"`

	ID                  uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	SiteID              uuid.UUID `bun:"site_id,notnull,type:uuid,unique"`
	NodeID              uuid.UUID `bun:"node_id,notnull,type:uuid"`
	ListenPort          int       `bun:"listen_port,notnull"`
	SubnetCIDR          string    `bun:"subnet_cidr,notnull"`
	ServerIP            string    `bun:"server_ip,notnull"`
	MTU                 int       `bun:"mtu,notnull,default:1420"`
	PrivateKeyEncrypted []byte    `bun:"private_key_encrypted,notnull"`
	PublicKey           string    `bun:"public_key,notnull"`
	IsActive            bool      `bun:"is_active,notnull,default:true"`
	CreatedAt           time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt           time.Time `bun:"updated_at,notnull,default:now()"`

	Node *VPNNode `bun:"rel:belongs-to,join:node_id=id"`
}

// VPNPeerSecrets is stored as an AES-256-GCM encrypted JSON blob in site_vpn_peers.secrets_encrypted.
// AdminPassword and ServicePassword apply only to primary MikroTik router peers; ServicePassword is never shown in the UI.
type VPNPeerSecrets struct {
	PrivateKey      string `json:"privateKey"`
	PresharedKey    string `json:"presharedKey,omitempty"`
	AdminPassword   string `json:"adminPassword,omitempty"`
	ServicePassword string `json:"servicePassword,omitempty"`
}

// SiteVPNPeer is a WireGuard peer on a managed SiteVPNServer; IsSystem peers back WireRelay tunnels, and child peers link via ParentPeerID.
type SiteVPNPeer struct {
	bun.BaseModel `bun:"table:site_vpn_peers,alias:svp"`

	ID                uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	VPNServerID       uuid.UUID  `bun:"vpn_server_id,notnull,type:uuid"`
	SiteID            uuid.UUID  `bun:"site_id,notnull,type:uuid"`
	ParentPeerID      *uuid.UUID `bun:"parent_peer_id,type:uuid"`
	WgInterfaceIndex  *int       `bun:"wg_interface_index"`
	Name              string     `bun:"name,notnull"`
	PeerType          string     `bun:"peer_type,notnull"`
	IsSystem          bool       `bun:"is_system,notnull,default:false"`
	AssignedIP        string     `bun:"assigned_ip,notnull"`
	PublicKey         string     `bun:"public_key,notnull"`
	SecretsEncrypted  []byte     `bun:"secrets_encrypted,notnull"`
	IsEnabled         bool       `bun:"is_enabled,notnull,default:true"`
	ConfigFormat      string     `bun:"config_format,notnull,default:'WIREGUARD'"`
	DeviceTemplateKey *string    `bun:"device_template_key"`
	// DeviceSettings is the MikroTik setup (LAN subnet, WAN mode) of a primary router peer.
	DeviceSettings wireguard.MikrotikSettings `bun:"device_settings,type:jsonb,notnull,default:'{}'"`
	Notes          string                     `bun:"notes,notnull,default:''"`
	CreatedAt      time.Time                  `bun:"created_at,notnull,default:now()"`
	UpdatedAt      time.Time                  `bun:"updated_at,notnull,default:now()"`
}

// SiteMembership grants a standard user SITE_OPERATOR or SITE_MEMBER access to a site (platform admins bypass this table).
type SiteMembership struct {
	bun.BaseModel `bun:"table:site_memberships,alias:sm"`

	ID        uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	UserID    uuid.UUID `bun:"user_id,notnull,type:uuid"`
	SiteID    uuid.UUID `bun:"site_id,notnull,type:uuid"`
	Role      string    `bun:"role,notnull"`
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`

	User *User `bun:"rel:belongs-to,join:user_id=id"`
	Site *Site `bun:"rel:belongs-to,join:site_id=id"`
}

// SitePortal is a 3rd-party sub-site view scoped to a subset of a physical site's VPN endpoints.
type SitePortal struct {
	bun.BaseModel `bun:"table:site_portals,alias:sp"`

	ID           uuid.UUID                         `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	SiteID       uuid.UUID                         `bun:"site_id,notnull,type:uuid"`
	Name         string                            `bun:"name,notnull"`
	Slug         string                            `bun:"slug,notnull,unique"`
	Description  string                            `bun:"description,notnull,default:''"`
	IsActive     bool                              `bun:"is_active,notnull,default:true"`
	ExpiresAt    *time.Time                        `bun:"expires_at"`
	Capabilities internalclient.PortalCapabilities `bun:"capabilities,type:jsonb,notnull,default:'{}'"`
	MaxStreams   int                               `bun:"max_streams,notnull,default:16"`
	MaxBps       int64                             `bun:"max_bps,notnull,default:0"`
	CreatedAt    time.Time                         `bun:"created_at,notnull,default:now()"`
	UpdatedAt    time.Time                         `bun:"updated_at,notnull,default:now()"`

	Site *Site `bun:"rel:belongs-to,join:site_id=id"`
}

// SitePortalEndpoint binds one VPN endpoint IP/CIDR from the parent site to a SitePortal.
type SitePortalEndpoint struct {
	bun.BaseModel `bun:"table:site_portal_endpoints,alias:spe"`

	ID        uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	PortalID  uuid.UUID  `bun:"portal_id,notnull,type:uuid"`
	SiteID    uuid.UUID  `bun:"site_id,notnull,type:uuid"`
	VPNPeerID *uuid.UUID `bun:"vpn_peer_id,type:uuid"`
	CIDR      string     `bun:"cidr,notnull"`
	Label     string     `bun:"label,notnull,default:''"`
	CreatedAt time.Time  `bun:"created_at,notnull,default:now()"`
}

// SitePortalMember grants a 3rd-party external user access to a SitePortal (isolated from site_memberships).
type SitePortalMember struct {
	bun.BaseModel `bun:"table:site_portal_members,alias:spm"`

	ID        uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	PortalID  uuid.UUID  `bun:"portal_id,notnull,type:uuid"`
	UserID    uuid.UUID  `bun:"user_id,notnull,type:uuid"`
	ExpiresAt *time.Time `bun:"expires_at"`
	CreatedAt time.Time  `bun:"created_at,notnull,default:now()"`

	User   *User       `bun:"rel:belongs-to,join:user_id=id"`
	Portal *SitePortal `bun:"rel:belongs-to,join:portal_id=id"`
}
