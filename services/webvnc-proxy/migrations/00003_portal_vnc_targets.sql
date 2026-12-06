-- +goose Up
ALTER TABLE vnc_targets
  ADD COLUMN IF NOT EXISTS portal_id UUID,
  ADD COLUMN IF NOT EXISTS access_mode TEXT NOT NULL DEFAULT 'INTERACTIVE'
    CHECK (access_mode IN ('VIEW_ONLY', 'INTERACTIVE'));

ALTER TABLE vnc_targets
  DROP CONSTRAINT IF EXISTS vnc_targets_site_id_name_key;

CREATE UNIQUE INDEX IF NOT EXISTS vnc_targets_site_name_uidx
  ON vnc_targets (site_id, name)
  WHERE portal_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS vnc_targets_portal_name_uidx
  ON vnc_targets (portal_id, name)
  WHERE portal_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS vnc_targets_portal_idx
  ON vnc_targets (portal_id)
  WHERE portal_id IS NOT NULL;

ALTER TABLE vnc_sessions
  ADD COLUMN IF NOT EXISTS portal_id UUID;

CREATE INDEX IF NOT EXISTS vnc_sessions_portal_time_idx
  ON vnc_sessions (portal_id, started_at DESC)
  WHERE portal_id IS NOT NULL;

-- +goose Down
DELETE FROM vnc_sessions WHERE portal_id IS NOT NULL;
DROP INDEX IF EXISTS vnc_sessions_portal_time_idx;
ALTER TABLE vnc_sessions DROP COLUMN IF EXISTS portal_id;
DELETE FROM vnc_targets WHERE portal_id IS NOT NULL;
DROP INDEX IF EXISTS vnc_targets_portal_idx;
DROP INDEX IF EXISTS vnc_targets_portal_name_uidx;
DROP INDEX IF EXISTS vnc_targets_site_name_uidx;
ALTER TABLE vnc_targets DROP COLUMN IF EXISTS access_mode;
ALTER TABLE vnc_targets DROP COLUMN IF EXISTS portal_id;
ALTER TABLE vnc_targets ADD CONSTRAINT vnc_targets_site_id_name_key UNIQUE (site_id, name);
