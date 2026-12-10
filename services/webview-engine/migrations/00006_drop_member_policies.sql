-- +goose Up
-- Register write access is decided by site role alone: every Site Member of a site or sub-site may write.
DROP TABLE IF EXISTS member_policies;

-- +goose Down
CREATE TABLE IF NOT EXISTS member_policies (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id UUID NOT NULL,
    user_id UUID NOT NULL,
    can_write BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (site_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_member_policies_site ON member_policies (site_id);
