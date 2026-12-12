-- +goose Up
ALTER TABLE alarm_rules
    ADD COLUMN IF NOT EXISTS email_subject_template TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS email_body_template TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS clear_email_subject_template TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS clear_email_body_template TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS email_timezone TEXT NOT NULL DEFAULT 'UTC',
    ADD COLUMN IF NOT EXISTS email_include_details BOOLEAN NOT NULL DEFAULT TRUE;

ALTER TABLE alarm_events
    ADD COLUMN IF NOT EXISTS occurred_at TIMESTAMPTZ;

UPDATE alarm_events
SET occurred_at = triggered_at
WHERE occurred_at IS NULL;

ALTER TABLE alarm_events
    ALTER COLUMN occurred_at SET NOT NULL,
    ALTER COLUMN occurred_at SET DEFAULT NOW();

-- +goose Down
ALTER TABLE alarm_events
    DROP COLUMN IF EXISTS occurred_at;

ALTER TABLE alarm_rules
    DROP COLUMN IF EXISTS email_include_details,
    DROP COLUMN IF EXISTS email_timezone,
    DROP COLUMN IF EXISTS clear_email_body_template,
    DROP COLUMN IF EXISTS clear_email_subject_template,
    DROP COLUMN IF EXISTS email_body_template,
    DROP COLUMN IF EXISTS email_subject_template;
