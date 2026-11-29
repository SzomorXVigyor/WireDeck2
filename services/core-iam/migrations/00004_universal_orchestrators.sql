-- +goose Up
-- Universal orchestrator nodes: drop hardcoded LOCAL/REMOTE mode and VLAN-specific column;
-- replace with free-form label, generic access_host, per-node feature flags, and tunnel gRPC port range.
ALTER TABLE vpn_nodes
  ADD COLUMN IF NOT EXISTS label TEXT NOT NULL DEFAULT 'remote',
  ADD COLUMN IF NOT EXISTS access_host TEXT NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS enable_vpn_servers BOOLEAN NOT NULL DEFAULT TRUE,
  ADD COLUMN IF NOT EXISTS enable_tunnels BOOLEAN NOT NULL DEFAULT TRUE,
  ADD COLUMN IF NOT EXISTS tunnel_port_min INT NOT NULL DEFAULT 19000,
  ADD COLUMN IF NOT EXISTS tunnel_port_max INT NOT NULL DEFAULT 19999;

-- Migrate existing rows cleanly before dropping legacy columns
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'vpn_nodes' AND column_name = 'mode') THEN
    UPDATE vpn_nodes SET label = CASE WHEN mode = 'LOCAL' THEN 'local' ELSE 'remote' END;
  END IF;
  IF EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'vpn_nodes' AND column_name = 'vlan_host') THEN
    UPDATE vpn_nodes SET access_host = CASE WHEN vlan_host <> '' THEN vlan_host ELSE public_host END WHERE access_host = '';
  END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE vpn_nodes
  DROP COLUMN IF EXISTS mode,
  DROP COLUMN IF EXISTS vlan_host;

-- Separate site tunnel (WireRelay) placement from VPN server placement
ALTER TABLE sites
  ADD COLUMN IF NOT EXISTS tunnel_node_id UUID REFERENCES vpn_nodes(id),
  ADD COLUMN IF NOT EXISTS tunnel_grpc_port INT;

CREATE UNIQUE INDEX IF NOT EXISTS sites_tunnel_node_port_uidx
  ON sites (tunnel_node_id, tunnel_grpc_port)
  WHERE tunnel_node_id IS NOT NULL AND tunnel_grpc_port IS NOT NULL;

-- Rename endpoint peer types: ROUTER_4G -> MANAGEMENT, MIKROTIK -> SITE
ALTER TABLE site_vpn_peers DROP CONSTRAINT IF EXISTS site_vpn_peers_peer_type_check;
UPDATE site_vpn_peers SET peer_type = 'MANAGEMENT' WHERE peer_type = 'ROUTER_4G';
UPDATE site_vpn_peers SET peer_type = 'SITE' WHERE peer_type = 'MIKROTIK';
ALTER TABLE site_vpn_peers
  ADD CONSTRAINT site_vpn_peers_peer_type_check
  CHECK (peer_type IN ('SYSTEM_RELAY', 'SYSTEM_ADMIN', 'USER', 'MANAGEMENT', 'SITE'));

-- +goose Down
ALTER TABLE site_vpn_peers DROP CONSTRAINT IF EXISTS site_vpn_peers_peer_type_check;
UPDATE site_vpn_peers SET peer_type = 'ROUTER_4G' WHERE peer_type = 'MANAGEMENT';
UPDATE site_vpn_peers SET peer_type = 'MIKROTIK' WHERE peer_type = 'SITE';
ALTER TABLE site_vpn_peers
  ADD CONSTRAINT site_vpn_peers_peer_type_check
  CHECK (peer_type IN ('SYSTEM_RELAY', 'SYSTEM_ADMIN', 'USER', 'ROUTER_4G', 'MIKROTIK'));

DROP INDEX IF EXISTS sites_tunnel_node_port_uidx;
ALTER TABLE sites
  DROP COLUMN IF EXISTS tunnel_grpc_port,
  DROP COLUMN IF EXISTS tunnel_node_id;

ALTER TABLE vpn_nodes
  ADD COLUMN IF NOT EXISTS mode TEXT NOT NULL DEFAULT 'LOCAL',
  ADD COLUMN IF NOT EXISTS vlan_host TEXT NOT NULL DEFAULT '';
ALTER TABLE vpn_nodes
  DROP COLUMN IF EXISTS tunnel_port_max,
  DROP COLUMN IF EXISTS tunnel_port_min,
  DROP COLUMN IF EXISTS enable_tunnels,
  DROP COLUMN IF EXISTS enable_vpn_servers,
  DROP COLUMN IF EXISTS access_host,
  DROP COLUMN IF EXISTS label;
