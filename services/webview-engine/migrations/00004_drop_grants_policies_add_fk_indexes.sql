-- +goose Up
-- The sub-site write allowlist and history/alarm grants were stored but never enforced: portal access is decided
-- by resource links (portal_*_links). Drop the dead tables.
DROP TABLE IF EXISTS portal_alarm_grants;
DROP TABLE IF EXISTS portal_history_grants;
DROP TABLE IF EXISTS portal_register_writes;

-- Register write access is decided by site role alone: every Site Member of a site or sub-site may write.
DROP TABLE IF EXISTS member_policies;

-- Indexes on the FK columns that ON DELETE CASCADE / SET NULL look up. Without them, deleting a device, mapping,
-- history entry or alarm rule scans every referencing table (alarm_events grows without bound until purged).
CREATE INDEX IF NOT EXISTS idx_history_entries_mapping ON history_entries (register_mapping_id);
CREATE INDEX IF NOT EXISTS idx_widgets_mapping ON widgets (register_mapping_id) WHERE register_mapping_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_alarm_events_rule ON alarm_events (rule_id) WHERE rule_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_alarm_events_mapping ON alarm_events (register_mapping_id) WHERE register_mapping_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_portal_devices_device ON portal_devices (device_id);
CREATE INDEX IF NOT EXISTS idx_portal_register_mappings_mapping ON portal_register_mappings (register_mapping_id);
CREATE INDEX IF NOT EXISTS idx_portal_history_entries_entry ON portal_history_entries (history_entry_id);
CREATE INDEX IF NOT EXISTS idx_portal_alarm_rules_rule ON portal_alarm_rules (alarm_rule_id);

-- +goose Down
DROP INDEX IF EXISTS idx_portal_alarm_rules_rule;
DROP INDEX IF EXISTS idx_portal_history_entries_entry;
DROP INDEX IF EXISTS idx_portal_register_mappings_mapping;
DROP INDEX IF EXISTS idx_portal_devices_device;
DROP INDEX IF EXISTS idx_alarm_events_mapping;
DROP INDEX IF EXISTS idx_alarm_events_rule;
DROP INDEX IF EXISTS idx_widgets_mapping;
DROP INDEX IF EXISTS idx_history_entries_mapping;

CREATE TABLE IF NOT EXISTS member_policies (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id UUID NOT NULL,
    user_id UUID NOT NULL,
    can_write BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (site_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_member_policies_site ON member_policies (site_id);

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
