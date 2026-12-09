-- +goose Up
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
