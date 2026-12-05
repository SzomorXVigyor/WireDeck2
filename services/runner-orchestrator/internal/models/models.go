package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

type Runner struct {
	bun.BaseModel `bun:"table:runners,alias:r"`

	ID                 uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	SiteID             uuid.UUID `bun:"site_id,notnull,type:uuid,unique"`
	ContainerName      string    `bun:"container_name,notnull,unique"`
	ContainerID        *string   `bun:"container_id"`
	Image              string    `bun:"image,notnull"`
	ConfFingerprint    *string   `bun:"conf_fingerprint"`
	TokensFingerprint  string    `bun:"tokens_fingerprint,notnull,default:''"`
	AuthTokenEncrypted []byte    `bun:"auth_token_encrypted"`
	GRPCPort           int       `bun:"grpc_port,notnull,default:0"`
	DesiredState       string    `bun:"desired_state,notnull"`
	CreatedAt          time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt          time.Time `bun:"updated_at,notnull,default:now()"`
}

// RunnerToken stores a scoped data-plane WireRelay bearer token and its L3/L4 dial policy.
type RunnerToken struct {
	bun.BaseModel `bun:"table:runner_tokens,alias:rt"`

	SiteID               uuid.UUID `bun:"site_id,pk,type:uuid"`
	TokenID              string    `bun:"token_id,pk"`
	ScopeType            string    `bun:"scope_type,notnull"`
	TokenEncrypted       []byte    `bun:"token_encrypted,notnull"`
	TokenHash            string    `bun:"token_hash,notnull"`
	AllowedCIDRs         []string  `bun:"allowed_cidrs,type:jsonb,notnull,default:'[]'"`
	DeniedPorts          []uint32  `bun:"denied_ports,type:jsonb,notnull"`
	MaxConcurrentStreams int       `bun:"max_concurrent_streams,notnull,default:16"`
	MaxBps               int64     `bun:"max_bps,notnull,default:0"`
	AllowPing            bool      `bun:"allow_ping,notnull,default:true"`
	AllowTunnel          bool      `bun:"allow_tunnel,notnull,default:true"`
	IsReservedPool       bool      `bun:"is_reserved_pool,notnull,default:false"`
	UpdatedAt            time.Time `bun:"updated_at,notnull,default:now()"`
}

// NodeVPNServer stores the encrypted desired VPN server configuration on the node's local Postgres DB
// so the node can boot and reconcile all assigned VPN servers autonomously even when Main is offline.
type NodeVPNServer struct {
	bun.BaseModel `bun:"table:node_vpn_servers,alias:nvs"`

	SiteID        uuid.UUID `bun:"site_id,pk,type:uuid"`
	DesiredHash   string    `bun:"desired_hash,notnull"`
	DesiredState  string    `bun:"desired_state,notnull"`
	ListenPort    int       `bun:"listen_port,notnull"`
	ConfEncrypted []byte    `bun:"conf_encrypted,notnull"`
	SyncedAt      time.Time `bun:"synced_at,notnull,default:now()"`
	UpdatedAt     time.Time `bun:"updated_at,notnull,default:now()"`
}

// VPNServer tracks the local container & per-container WireGate agent auth token for a managed site VPN server.
type VPNServer struct {
	bun.BaseModel `bun:"table:vpn_servers,alias:vs"`

	ID                 uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	SiteID             uuid.UUID `bun:"site_id,notnull,type:uuid,unique"`
	ContainerName      string    `bun:"container_name,notnull,unique"`
	ContainerID        *string   `bun:"container_id"`
	Image              string    `bun:"image,notnull"`
	ListenPort         int       `bun:"listen_port,notnull"`
	ConfFingerprint    *string   `bun:"conf_fingerprint"`
	AuthTokenEncrypted []byte    `bun:"auth_token_encrypted,notnull"`
	DesiredState       string    `bun:"desired_state,notnull"`
	CreatedAt          time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt          time.Time `bun:"updated_at,notnull,default:now()"`
}
