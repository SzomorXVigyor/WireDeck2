-- +goose Up
-- Pending alarm hold timers live in Valkey; history samples live in TimescaleDB (db/tsdb).

CREATE TABLE IF NOT EXISTS member_policies (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id UUID NOT NULL,
    user_id UUID NOT NULL,
    can_write BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (site_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_member_policies_site ON member_policies (site_id);

CREATE TABLE IF NOT EXISTS devices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id UUID NOT NULL,
    name TEXT NOT NULL,
    host INET NOT NULL,
    port INTEGER NOT NULL DEFAULT 502 CHECK (port BETWEEN 1 AND 65535),
    protocol TEXT NOT NULL DEFAULT 'MODBUS_TCP' CHECK (protocol IN ('MODBUS_TCP')),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (site_id, name)
);
CREATE INDEX IF NOT EXISTS idx_devices_site ON devices (site_id);

-- protocol_attributes is the single source of truth for register addressing, data type,
-- word order, access mode, unit, precision and write bounds (validated per protocol in Go).
CREATE TABLE IF NOT EXISTS register_mappings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    site_id UUID NOT NULL,
    name TEXT NOT NULL,
    protocol_attributes JSONB NOT NULL DEFAULT '{}'::jsonb,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (site_id, name)
);
CREATE INDEX IF NOT EXISTS idx_register_mappings_site ON register_mappings (site_id);
CREATE INDEX IF NOT EXISTS idx_register_mappings_device ON register_mappings (device_id);

CREATE TABLE IF NOT EXISTS history_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id UUID NOT NULL,
    register_mapping_id UUID NOT NULL REFERENCES register_mappings(id) ON DELETE CASCADE,
    poll_interval_seconds INTEGER NOT NULL DEFAULT 60 CHECK (poll_interval_seconds BETWEEN 1 AND 86400),
    retention_days INTEGER NOT NULL DEFAULT 30 CHECK (retention_days BETWEEN 1 AND 365),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (site_id, register_mapping_id)
);
CREATE INDEX IF NOT EXISTS idx_history_entries_site ON history_entries (site_id);

CREATE TABLE IF NOT EXISTS dashboards (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id UUID NOT NULL,
    name TEXT NOT NULL,
    layout JSONB NOT NULL DEFAULT '{}'::jsonb,
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    sort_order INTEGER NOT NULL DEFAULT 0,
    poll_interval_ms INTEGER NOT NULL DEFAULT 1000 CHECK (poll_interval_ms BETWEEN 1000 AND 60000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (site_id, name)
);
CREATE INDEX IF NOT EXISTS idx_dashboards_site ON dashboards (site_id);

CREATE TABLE IF NOT EXISTS widgets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    dashboard_id UUID NOT NULL REFERENCES dashboards(id) ON DELETE CASCADE,
    register_mapping_id UUID REFERENCES register_mappings(id) ON DELETE SET NULL,
    name TEXT NOT NULL,
    widget_type TEXT NOT NULL CHECK (widget_type IN ('lamp', 'display', 'switch', 'button', 'number_input', 'graph')),
    sort_order INTEGER NOT NULL DEFAULT 0,
    style JSONB NOT NULL DEFAULT '{}'::jsonb,
    extra JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_widgets_dashboard ON widgets (dashboard_id, sort_order);

CREATE TABLE IF NOT EXISTS alarm_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id UUID NOT NULL,
    register_mapping_id UUID NOT NULL REFERENCES register_mappings(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    condition TEXT NOT NULL CHECK (condition IN ('GT', 'GTE', 'LT', 'LTE', 'EQ', 'NEQ')),
    threshold DOUBLE PRECISION NOT NULL,
    clear_deadband DOUBLE PRECISION NOT NULL DEFAULT 0.0 CHECK (clear_deadband >= 0.0),
    hold_seconds INTEGER NOT NULL DEFAULT 0 CHECK (hold_seconds BETWEEN 0 AND 86400),
    poll_interval_seconds INTEGER NOT NULL DEFAULT 10 CHECK (poll_interval_seconds BETWEEN 1 AND 3600),
    severity TEXT NOT NULL DEFAULT 'WARNING' CHECK (severity IN ('INFO', 'WARNING', 'CRITICAL')),
    notify_emails TEXT[] NOT NULL DEFAULT '{}'::text[],
    notify_on_clear BOOLEAN NOT NULL DEFAULT FALSE,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (site_id, name)
);
CREATE INDEX IF NOT EXISTS idx_alarm_rules_site ON alarm_rules (site_id);
CREATE INDEX IF NOT EXISTS idx_alarm_rules_mapping ON alarm_rules (register_mapping_id);

CREATE TABLE IF NOT EXISTS alarm_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id UUID NOT NULL,
    rule_id UUID REFERENCES alarm_rules(id) ON DELETE SET NULL,
    register_mapping_id UUID REFERENCES register_mappings(id) ON DELETE SET NULL,
    rule_name TEXT NOT NULL,
    register_name TEXT NOT NULL,
    condition TEXT NOT NULL,
    threshold DOUBLE PRECISION NOT NULL,
    unit TEXT NOT NULL DEFAULT '',
    severity TEXT NOT NULL CHECK (severity IN ('INFO', 'WARNING', 'CRITICAL')),
    state TEXT NOT NULL CHECK (state IN ('ACTIVE', 'CLEARED')),
    is_stale BOOLEAN NOT NULL DEFAULT FALSE,
    triggered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    triggered_value DOUBLE PRECISION NOT NULL,
    last_value DOUBLE PRECISION,
    peak_delta DOUBLE PRECISION,
    cleared_at TIMESTAMPTZ,
    cleared_value DOUBLE PRECISION,
    acknowledged_at TIMESTAMPTZ,
    acknowledged_by_user_id UUID,
    acknowledged_by_email TEXT NOT NULL DEFAULT '',
    ack_note TEXT NOT NULL DEFAULT '',
    notified_at TIMESTAMPTZ,
    notify_failed BOOLEAN NOT NULL DEFAULT FALSE,
    notify_error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_alarm_events_site_state ON alarm_events (site_id, state, triggered_at DESC);
CREATE INDEX IF NOT EXISTS idx_alarm_events_triggered ON alarm_events (triggered_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_alarm_events_one_active_per_rule
    ON alarm_events (rule_id)
    WHERE state = 'ACTIVE' AND rule_id IS NOT NULL;

-- +goose Down
DROP TABLE IF EXISTS alarm_events;
DROP TABLE IF EXISTS alarm_rules;
DROP TABLE IF EXISTS widgets;
DROP TABLE IF EXISTS dashboards;
DROP TABLE IF EXISTS history_entries;
DROP TABLE IF EXISTS register_mappings;
DROP TABLE IF EXISTS devices;
DROP TABLE IF EXISTS member_policies;
