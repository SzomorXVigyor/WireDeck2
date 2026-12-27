-- +goose Up
-- Sub-sites show parent dashboards through portal_dashboards (00008), so dashboards owned by a sub-site
-- are unreachable. Delete them first: without portal_id they would turn into parent site dashboards.
DELETE FROM dashboards WHERE portal_id IS NOT NULL;

DROP INDEX IF EXISTS idx_dashboards_portal;
DROP INDEX IF EXISTS dashboards_portal_name_uidx;
DROP INDEX IF EXISTS dashboards_site_name_uidx;
ALTER TABLE dashboards DROP COLUMN IF EXISTS portal_id;
CREATE UNIQUE INDEX IF NOT EXISTS dashboards_site_name_uidx ON dashboards (site_id, name);

-- FK index for dashboard deletes, matching the other portal link tables (00004).
CREATE INDEX IF NOT EXISTS idx_portal_dashboards_dashboard ON portal_dashboards (dashboard_id);

-- +goose Down
DROP INDEX IF EXISTS idx_portal_dashboards_dashboard;
DROP INDEX IF EXISTS dashboards_site_name_uidx;
ALTER TABLE dashboards ADD COLUMN IF NOT EXISTS portal_id UUID;
CREATE UNIQUE INDEX IF NOT EXISTS dashboards_site_name_uidx ON dashboards (site_id, name) WHERE portal_id IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS dashboards_portal_name_uidx ON dashboards (portal_id, name) WHERE portal_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_dashboards_portal ON dashboards (portal_id) WHERE portal_id IS NOT NULL;
