-- +goose Up
-- Explicit opt-in links from a sub-site portal to parent physical site devices,
-- register mappings, history entries, and alarm rules.
-- Nothing on the parent site is shown automatically on a sub-site: operators either
-- create resources in the sub-site (which creates them on the parent and links them here)
-- or explicitly import eligible parent resources whose device IP is in the sub-site's VPN endpoints.

CREATE TABLE IF NOT EXISTS portal_devices (
  portal_id  UUID NOT NULL,
  site_id    UUID NOT NULL,
  device_id  UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (portal_id, device_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_devices_site ON portal_devices (site_id);

CREATE TABLE IF NOT EXISTS portal_register_mappings (
  portal_id           UUID NOT NULL,
  site_id             UUID NOT NULL,
  register_mapping_id UUID NOT NULL REFERENCES register_mappings(id) ON DELETE CASCADE,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (portal_id, register_mapping_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_register_mappings_site ON portal_register_mappings (site_id);

CREATE TABLE IF NOT EXISTS portal_history_entries (
  portal_id        UUID NOT NULL,
  site_id          UUID NOT NULL,
  history_entry_id UUID NOT NULL REFERENCES history_entries(id) ON DELETE CASCADE,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (portal_id, history_entry_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_history_entries_site ON portal_history_entries (site_id);

CREATE TABLE IF NOT EXISTS portal_alarm_rules (
  portal_id     UUID NOT NULL,
  site_id       UUID NOT NULL,
  alarm_rule_id UUID NOT NULL REFERENCES alarm_rules(id) ON DELETE CASCADE,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (portal_id, alarm_rule_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_alarm_rules_site ON portal_alarm_rules (site_id);

-- +goose Down
DROP TABLE IF EXISTS portal_alarm_rules;
DROP TABLE IF EXISTS portal_history_entries;
DROP TABLE IF EXISTS portal_register_mappings;
DROP TABLE IF EXISTS portal_devices;
