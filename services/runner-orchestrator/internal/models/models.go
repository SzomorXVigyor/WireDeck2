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
	AuthTokenEncrypted []byte    `bun:"auth_token_encrypted"`
	GRPCPort           int       `bun:"grpc_port,notnull,default:0"`
	DesiredState       string    `bun:"desired_state,notnull"`
	CreatedAt          time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt          time.Time `bun:"updated_at,notnull,default:now()"`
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
