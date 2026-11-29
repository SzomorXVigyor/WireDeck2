-- +goose Up
-- Local autonomous desired-state store for VPN servers assigned to this node (LOCAL or REMOTE).
-- Encrypted at rest with the node's own NODE_ENCRYPTION_KEY so a remote node can reboot and
-- start all its WireGuard VPN servers completely independently when Main/VLAN is unreachable.
CREATE TABLE IF NOT EXISTS node_vpn_servers (
  site_id       UUID PRIMARY KEY,
  desired_hash  TEXT NOT NULL,
  desired_state TEXT NOT NULL DEFAULT 'RUNNING' CHECK (desired_state IN ('RUNNING', 'STOPPED')),
  listen_port   INT NOT NULL,
  conf_encrypted BYTEA NOT NULL,
  synced_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS vpn_servers (
  id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  site_id              UUID NOT NULL UNIQUE,
  container_name       TEXT NOT NULL UNIQUE,
  container_id         TEXT,
  image                TEXT NOT NULL,
  listen_port          INT NOT NULL,
  conf_fingerprint     TEXT,
  auth_token_encrypted BYTEA NOT NULL,
  desired_state        TEXT NOT NULL DEFAULT 'RUNNING' CHECK (desired_state IN ('RUNNING', 'STOPPED')),
  created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS vpn_servers;
DROP TABLE IF EXISTS node_vpn_servers;
