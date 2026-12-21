-- +goose Up
-- Non-PII audit metadata on VNC sessions; user email lives solely in core-iam (platform_iam.users)
-- and is resolved on read so account deletion revokes personal data immediately.
ALTER TABLE vnc_sessions
  ADD COLUMN IF NOT EXISTS user_role TEXT NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS portal_name TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE vnc_sessions
  DROP COLUMN IF EXISTS portal_name,
  DROP COLUMN IF EXISTS user_role;
