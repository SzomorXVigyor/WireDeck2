-- +goose Up
-- Support multi-interface MikroTik routers (parent_peer_id + incremental wg_interface_index)
-- and standard WireGuard .conf mode (WIREGUARD_CONF) for MANAGEMENT and SITE endpoints.
ALTER TABLE site_vpn_peers DROP CONSTRAINT IF EXISTS site_vpn_peers_mikrotik_config_mode_check;
ALTER TABLE site_vpn_peers
  ADD CONSTRAINT site_vpn_peers_mikrotik_config_mode_check
  CHECK (mikrotik_config_mode IS NULL OR mikrotik_config_mode IN ('FULL', 'WIREGUARD_ONLY', 'WIREGUARD_CONF'));

ALTER TABLE site_vpn_peers
  ADD COLUMN IF NOT EXISTS parent_peer_id UUID REFERENCES site_vpn_peers(id) ON DELETE CASCADE,
  ADD COLUMN IF NOT EXISTS wg_interface_index INT CHECK (wg_interface_index IS NULL OR wg_interface_index >= 1);

-- Backfill existing full MikroTik router peers as wg1 (index 1)
UPDATE site_vpn_peers
  SET wg_interface_index = 1
  WHERE mikrotik_config_mode = 'FULL' AND wg_interface_index IS NULL;

CREATE INDEX IF NOT EXISTS site_vpn_peers_parent_idx
  ON site_vpn_peers (parent_peer_id)
  WHERE parent_peer_id IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS site_vpn_peers_parent_iface_uidx
  ON site_vpn_peers (parent_peer_id, wg_interface_index)
  WHERE parent_peer_id IS NOT NULL AND wg_interface_index IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS site_vpn_peers_parent_iface_uidx;
DROP INDEX IF EXISTS site_vpn_peers_parent_idx;

ALTER TABLE site_vpn_peers
  DROP COLUMN IF EXISTS wg_interface_index,
  DROP COLUMN IF EXISTS parent_peer_id;

ALTER TABLE site_vpn_peers DROP CONSTRAINT IF EXISTS site_vpn_peers_mikrotik_config_mode_check;
UPDATE site_vpn_peers SET mikrotik_config_mode = NULL WHERE mikrotik_config_mode = 'WIREGUARD_CONF';
ALTER TABLE site_vpn_peers
  ADD CONSTRAINT site_vpn_peers_mikrotik_config_mode_check
  CHECK (mikrotik_config_mode IS NULL OR mikrotik_config_mode IN ('FULL', 'WIREGUARD_ONLY'));
