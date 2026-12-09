-- +goose Up
-- The sub-site write allowlist and history/alarm grants were stored but never enforced: portal access is decided
-- by resource links (portal_*_links) plus the member write policy. Drop the dead tables.
DROP TABLE IF EXISTS portal_alarm_grants;
DROP TABLE IF EXISTS portal_history_grants;
DROP TABLE IF EXISTS portal_register_writes;

-- +goose Down
CREATE TABLE IF NOT EXISTS portal_register_writes (
  portal_id           UUID NOT NULL,
  site_id             UUID NOT NULL,
  register_mapping_id UUID NOT NULL REFERENCES register_mappings(id) ON DELETE CASCADE,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (portal_id, register_mapping_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_register_writes_site ON portal_register_writes (site_id);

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
