-- +goose Up
-- Dedicated sub-site portal dashboards reference parent physical site register_mappings
-- (zero duplicate Modbus devices, single PLC poller, single TSDB time series).
ALTER TABLE dashboards
  ADD COLUMN IF NOT EXISTS portal_id UUID;

ALTER TABLE dashboards
  DROP CONSTRAINT IF EXISTS dashboards_site_id_name_key;

CREATE UNIQUE INDEX IF NOT EXISTS dashboards_site_name_uidx
  ON dashboards (site_id, name)
  WHERE portal_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS dashboards_portal_name_uidx
  ON dashboards (portal_id, name)
  WHERE portal_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_dashboards_portal
  ON dashboards (portal_id)
  WHERE portal_id IS NOT NULL;

-- Per-register write allowlist for a sub-site portal when capabilities.webview.writeMode = 'ALLOWLIST'.
CREATE TABLE IF NOT EXISTS portal_register_writes (
  portal_id           UUID NOT NULL,
  site_id             UUID NOT NULL,
  register_mapping_id UUID NOT NULL REFERENCES register_mappings(id) ON DELETE CASCADE,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (portal_id, register_mapping_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_register_writes_site ON portal_register_writes (site_id);

-- Scoped history register grants with customer-facing display aliases and optional lookback override.
CREATE TABLE IF NOT EXISTS portal_history_grants (
  portal_id           UUID NOT NULL,
  site_id             UUID NOT NULL,
  register_mapping_id UUID NOT NULL REFERENCES register_mappings(id) ON DELETE CASCADE,
  display_name        TEXT NOT NULL DEFAULT '',
  group_label         TEXT NOT NULL DEFAULT '',
  max_days_override   INT CHECK (max_days_override IS NULL OR max_days_override BETWEEN 1 AND 365),
  created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (portal_id, register_mapping_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_history_grants_site ON portal_history_grants (site_id);

-- Scoped alarm rule grants with customer-facing rule/register aliases and optional ack override.
CREATE TABLE IF NOT EXISTS portal_alarm_grants (
  portal_id          UUID NOT NULL,
  site_id            UUID NOT NULL,
  alarm_rule_id      UUID NOT NULL REFERENCES alarm_rules(id) ON DELETE CASCADE,
  display_name       TEXT NOT NULL DEFAULT '',
  register_alias     TEXT NOT NULL DEFAULT '',
  allow_ack_override BOOLEAN,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (portal_id, alarm_rule_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_alarm_grants_site ON portal_alarm_grants (site_id);

-- +goose Down
DROP TABLE IF EXISTS portal_alarm_grants;
DROP TABLE IF EXISTS portal_history_grants;
DROP TABLE IF EXISTS portal_register_writes;
DROP INDEX IF EXISTS idx_dashboards_portal;
DROP INDEX IF EXISTS dashboards_portal_name_uidx;
DROP INDEX IF EXISTS dashboards_site_name_uidx;
DELETE FROM dashboards WHERE portal_id IS NOT NULL;
ALTER TABLE dashboards DROP COLUMN IF EXISTS portal_id;
ALTER TABLE dashboards ADD CONSTRAINT dashboards_site_id_name_key UNIQUE (site_id, name);
