-- +goose Up
CREATE TABLE IF NOT EXISTS vpn_nodes (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name        TEXT NOT NULL UNIQUE,
  mode        TEXT NOT NULL DEFAULT 'LOCAL' CHECK (mode IN ('LOCAL', 'REMOTE')),
  public_host TEXT NOT NULL,
  vlan_host   TEXT NOT NULL DEFAULT '',
  api_url     TEXT NOT NULL,
  port_min    INT NOT NULL DEFAULT 51820,
  port_max    INT NOT NULL DEFAULT 52820,
  is_active   BOOLEAN NOT NULL DEFAULT TRUE,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE sites
  ADD COLUMN IF NOT EXISTS vpn_mode TEXT NOT NULL DEFAULT 'EXTERNAL' CHECK (vpn_mode IN ('EXTERNAL', 'MANAGED'));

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

CREATE TABLE IF NOT EXISTS site_vpn_peers (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  vpn_server_id         UUID NOT NULL REFERENCES site_vpn_servers(id) ON DELETE CASCADE,
  site_id               UUID NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
  name                  TEXT NOT NULL,
  peer_type             TEXT NOT NULL CHECK (peer_type IN ('SYSTEM_RELAY', 'SYSTEM_ADMIN', 'USER', 'ROUTER_4G', 'MIKROTIK')),
  is_system             BOOLEAN NOT NULL DEFAULT FALSE,
  assigned_ip           TEXT NOT NULL,
  public_key            TEXT NOT NULL,
  secrets_encrypted     BYTEA NOT NULL,
  is_enabled            BOOLEAN NOT NULL DEFAULT TRUE,
  mikrotik_config_mode  TEXT CHECK (mikrotik_config_mode IS NULL OR mikrotik_config_mode IN ('FULL', 'WIREGUARD_ONLY')),
  mikrotik_template_key TEXT,
  notes                 TEXT NOT NULL DEFAULT '',
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (vpn_server_id, assigned_ip),
  UNIQUE (vpn_server_id, public_key)
);
CREATE INDEX IF NOT EXISTS site_vpn_peers_site_idx ON site_vpn_peers (site_id);

-- +goose Down
DROP TABLE IF EXISTS site_vpn_peers;
DROP TABLE IF EXISTS site_vpn_servers;
ALTER TABLE sites DROP COLUMN IF EXISTS vpn_mode;
DROP TABLE IF EXISTS vpn_nodes;
