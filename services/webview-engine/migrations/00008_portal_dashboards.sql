-- +goose Up
-- Explicit opt-in links from a sub-site portal to parent physical site dashboards.
-- Dashboards are referenced (not copied), matching portal_devices, portal_register_mappings,
-- portal_history_entries, and portal_alarm_rules.

CREATE TABLE IF NOT EXISTS portal_dashboards (
  portal_id    UUID NOT NULL,
  site_id      UUID NOT NULL,
  dashboard_id UUID NOT NULL REFERENCES dashboards(id) ON DELETE CASCADE,
  sort_order   INTEGER NOT NULL DEFAULT 0,
  is_default   BOOLEAN NOT NULL DEFAULT FALSE,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (portal_id, dashboard_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_dashboards_site ON portal_dashboards (site_id);
CREATE INDEX IF NOT EXISTS idx_portal_dashboards_portal_order ON portal_dashboards (portal_id, sort_order, created_at);

-- +goose Down
DROP TABLE IF EXISTS portal_dashboards;
