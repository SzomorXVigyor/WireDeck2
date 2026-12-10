-- +goose Up
-- Optional tier-agnostic per-site resource limits stored as JSONB ({} = unlimited / platform defaults).
ALTER TABLE sites
  ADD COLUMN IF NOT EXISTS limits JSONB NOT NULL DEFAULT '{}'::jsonb;

-- +goose Down
ALTER TABLE sites
  DROP COLUMN IF EXISTS limits;
