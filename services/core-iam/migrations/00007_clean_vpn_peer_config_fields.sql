-- +goose Up
-- Replace legacy mikrotik_config_mode / mikrotik_template_key with clean
-- config_format (WIREGUARD | MIKROTIK) and device_template_key columns.
ALTER TABLE site_vpn_peers DROP CONSTRAINT IF EXISTS site_vpn_peers_mikrotik_config_mode_check;

ALTER TABLE site_vpn_peers RENAME COLUMN mikrotik_config_mode TO config_format;
ALTER TABLE site_vpn_peers RENAME COLUMN mikrotik_template_key TO device_template_key;

UPDATE site_vpn_peers
  SET config_format = CASE
    WHEN config_format IN ('FULL', 'WIREGUARD_ONLY', 'MIKROTIK') THEN 'MIKROTIK'
    ELSE 'WIREGUARD'
  END;

ALTER TABLE site_vpn_peers
  ALTER COLUMN config_format SET DEFAULT 'WIREGUARD',
  ALTER COLUMN config_format SET NOT NULL;

ALTER TABLE site_vpn_peers
  ADD CONSTRAINT site_vpn_peers_config_format_check
  CHECK (config_format IN ('WIREGUARD', 'MIKROTIK'));

-- +goose Down
ALTER TABLE site_vpn_peers DROP CONSTRAINT IF EXISTS site_vpn_peers_config_format_check;
ALTER TABLE site_vpn_peers
  ALTER COLUMN config_format DROP NOT NULL,
  ALTER COLUMN config_format DROP DEFAULT;

UPDATE site_vpn_peers
  SET config_format = CASE
    WHEN config_format = 'MIKROTIK' AND parent_peer_id IS NOT NULL THEN 'WIREGUARD_ONLY'
    WHEN config_format = 'MIKROTIK' THEN 'FULL'
    WHEN peer_type IN ('MANAGEMENT', 'SITE') THEN 'WIREGUARD_CONF'
    ELSE NULL
  END;

ALTER TABLE site_vpn_peers RENAME COLUMN config_format TO mikrotik_config_mode;
ALTER TABLE site_vpn_peers RENAME COLUMN device_template_key TO mikrotik_template_key;

ALTER TABLE site_vpn_peers
  ADD CONSTRAINT site_vpn_peers_mikrotik_config_mode_check
  CHECK (mikrotik_config_mode IS NULL OR mikrotik_config_mode IN ('FULL', 'WIREGUARD_ONLY', 'WIREGUARD_CONF'));
