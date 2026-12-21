-- +goose Up
-- Durable queue of deleted user emails waiting to be scrubbed from downstream alarm notification lists.
-- Inserted atomically in the same transaction as user deletion and removed once webview-engine confirms scrub.
CREATE TABLE IF NOT EXISTS pending_email_scrubs (
  email      CITEXT PRIMARY KEY,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS pending_email_scrubs;
