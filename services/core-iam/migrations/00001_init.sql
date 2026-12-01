-- +goose Up
CREATE TABLE IF NOT EXISTS users (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email             CITEXT NOT NULL UNIQUE,
  password_hash     TEXT,
  status            TEXT NOT NULL DEFAULT 'INVITED' CHECK (status IN ('INVITED', 'ACTIVE', 'DISABLED')),
  is_platform_admin BOOLEAN NOT NULL DEFAULT FALSE,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS user_tokens (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  type        TEXT NOT NULL CHECK (type IN ('INVITE', 'PASSWORD_RESET')),
  token_hash  TEXT NOT NULL UNIQUE,
  expires_at  TIMESTAMPTZ NOT NULL,
  used_at     TIMESTAMPTZ,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS user_tokens_user_idx ON user_tokens (user_id, type);

CREATE TABLE IF NOT EXISTS refresh_tokens (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash     TEXT NOT NULL UNIQUE,
  expires_at     TIMESTAMPTZ NOT NULL,
  revoked_at     TIMESTAMPTZ,
  replaced_by_id UUID,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS refresh_tokens_user_idx ON refresh_tokens (user_id);
CREATE INDEX IF NOT EXISTS refresh_tokens_expires_idx ON refresh_tokens (expires_at);

-- Universal orchestrator nodes. Every field except is_active is owned by the node's own env vars
-- and refreshed on each heartbeat.
CREATE TABLE IF NOT EXISTS vpn_nodes (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name               TEXT NOT NULL UNIQUE,
  label              TEXT NOT NULL DEFAULT 'remote',
  access_host        TEXT NOT NULL,
  public_host        TEXT NOT NULL,
  api_url            TEXT NOT NULL,
  enable_vpn_servers BOOLEAN NOT NULL DEFAULT TRUE,
  enable_tunnels     BOOLEAN NOT NULL DEFAULT TRUE,
  port_min           INT NOT NULL DEFAULT 51820,
  port_max           INT NOT NULL DEFAULT 52820,
  tunnel_port_min    INT NOT NULL DEFAULT 19000,
  tunnel_port_max    INT NOT NULL DEFAULT 19999,
  is_active          BOOLEAN NOT NULL DEFAULT TRUE,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Runtime status (status, handshake) lives in Valkey, not here.
CREATE TABLE IF NOT EXISTS sites (
  id                       UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name                     TEXT NOT NULL,
  slug                     TEXT NOT NULL UNIQUE,
  vpn_mode                 TEXT NOT NULL CHECK (vpn_mode IN ('EXTERNAL', 'MANAGED')),
  tunnel_node_id           UUID NOT NULL REFERENCES vpn_nodes(id),
  tunnel_grpc_port         INT NOT NULL,
  wireguard_conf_encrypted BYTEA NOT NULL,
  wireguard_meta           JSONB NOT NULL,
  vnc_enabled              BOOLEAN NOT NULL DEFAULT FALSE,
  webview_enabled          BOOLEAN NOT NULL DEFAULT FALSE,
  is_active                BOOLEAN NOT NULL DEFAULT FALSE,
  created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tunnel_node_id, tunnel_grpc_port)
);

CREATE TABLE IF NOT EXISTS site_memberships (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  site_id    UUID NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
  role       TEXT NOT NULL CHECK (role IN ('SITE_OPERATOR', 'SITE_MEMBER')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (user_id, site_id)
);
CREATE INDEX IF NOT EXISTS site_memberships_site_idx ON site_memberships (site_id);

CREATE TABLE IF NOT EXISTS site_vpn_servers (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  site_id               UUID NOT NULL UNIQUE REFERENCES sites(id) ON DELETE CASCADE,
  node_id               UUID NOT NULL REFERENCES vpn_nodes(id),
  listen_port           INT NOT NULL,
  subnet_cidr           TEXT NOT NULL,
  server_ip             TEXT NOT NULL,
  mtu                   INT NOT NULL DEFAULT 1420,
  private_key_encrypted BYTEA NOT NULL,
  public_key            TEXT NOT NULL,
  is_active             BOOLEAN NOT NULL DEFAULT TRUE,
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (node_id, listen_port)
);
CREATE INDEX IF NOT EXISTS site_vpn_servers_node_idx ON site_vpn_servers (node_id);

-- parent_peer_id + wg_interface_index: extra WireGuard interfaces on one MikroTik router
-- (the primary router peer has wg_interface_index = 1 and no parent).
CREATE TABLE IF NOT EXISTS site_vpn_peers (
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  vpn_server_id       UUID NOT NULL REFERENCES site_vpn_servers(id) ON DELETE CASCADE,
  site_id             UUID NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
  parent_peer_id      UUID REFERENCES site_vpn_peers(id) ON DELETE CASCADE,
  wg_interface_index  INT CHECK (wg_interface_index IS NULL OR wg_interface_index >= 1),
  name                TEXT NOT NULL,
  peer_type           TEXT NOT NULL CHECK (peer_type IN ('SYSTEM_RELAY', 'SYSTEM_ADMIN', 'USER', 'MANAGEMENT', 'SITE')),
  is_system           BOOLEAN NOT NULL DEFAULT FALSE,
  assigned_ip         TEXT NOT NULL,
  public_key          TEXT NOT NULL,
  secrets_encrypted   BYTEA NOT NULL,
  is_enabled          BOOLEAN NOT NULL DEFAULT TRUE,
  config_format       TEXT NOT NULL DEFAULT 'WIREGUARD' CHECK (config_format IN ('WIREGUARD', 'MIKROTIK')),
  device_template_key TEXT,
  notes               TEXT NOT NULL DEFAULT '',
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (vpn_server_id, assigned_ip),
  UNIQUE (vpn_server_id, public_key)
);
CREATE INDEX IF NOT EXISTS site_vpn_peers_site_idx ON site_vpn_peers (site_id);
CREATE INDEX IF NOT EXISTS site_vpn_peers_parent_idx ON site_vpn_peers (parent_peer_id) WHERE parent_peer_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS site_vpn_peers_parent_iface_uidx
  ON site_vpn_peers (parent_peer_id, wg_interface_index)
  WHERE parent_peer_id IS NOT NULL AND wg_interface_index IS NOT NULL;

-- +goose Down
DROP TABLE IF EXISTS site_vpn_peers;
DROP TABLE IF EXISTS site_vpn_servers;
DROP TABLE IF EXISTS site_memberships;
DROP TABLE IF EXISTS sites;
DROP TABLE IF EXISTS vpn_nodes;
DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS user_tokens;
DROP TABLE IF EXISTS users;
