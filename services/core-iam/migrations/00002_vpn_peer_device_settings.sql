-- +goose Up
-- Per-router setup groups (LAN subnet, WAN DHCP/static). Empty object = template defaults.
ALTER TABLE site_vpn_peers ADD COLUMN IF NOT EXISTS device_settings JSONB NOT NULL DEFAULT '{}'::jsonb;

-- +goose Down
ALTER TABLE site_vpn_peers DROP COLUMN IF EXISTS device_settings;
