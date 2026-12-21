-- +goose Up
-- Audit trail of operational WebView register writes (Site Members and Site Operators).
-- Device and register metadata are snapshotted so rows survive deletions;
-- user email lives solely in core-iam (platform_iam.users) and is resolved on read.
CREATE TABLE IF NOT EXISTS webview_write_audits (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id             UUID NOT NULL,
    portal_id           UUID,
    device_id           UUID REFERENCES devices(id) ON DELETE SET NULL,
    device_name         TEXT NOT NULL DEFAULT '',
    register_mapping_id UUID REFERENCES register_mappings(id) ON DELETE SET NULL,
    register_name       TEXT NOT NULL DEFAULT '',
    unit                TEXT NOT NULL DEFAULT '',
    precision           INTEGER NOT NULL DEFAULT 0,
    data_type           TEXT NOT NULL DEFAULT '',
    value               DOUBLE PRECISION NOT NULL,
    pulse_ms            INTEGER NOT NULL DEFAULT 0,
    status              TEXT NOT NULL CHECK (status IN ('OK', 'FAILED')),
    error_message       TEXT NOT NULL DEFAULT '',
    user_id             UUID NOT NULL,
    user_role           TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_webview_write_audits_site_time
    ON webview_write_audits (site_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_webview_write_audits_portal_time
    ON webview_write_audits (portal_id, created_at DESC)
    WHERE portal_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_webview_write_audits_device
    ON webview_write_audits (device_id)
    WHERE device_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_webview_write_audits_mapping
    ON webview_write_audits (register_mapping_id)
    WHERE register_mapping_id IS NOT NULL;

-- Stop duplicating user email in alarm_events; resolve on read from core-iam via acknowledged_by_user_id.
ALTER TABLE alarm_events
    DROP COLUMN IF EXISTS acknowledged_by_email;

-- +goose Down
ALTER TABLE alarm_events
    ADD COLUMN IF NOT EXISTS acknowledged_by_email TEXT NOT NULL DEFAULT '';

DROP TABLE IF EXISTS webview_write_audits;
