-- +goose Up
ALTER TABLE runners
  ADD COLUMN IF NOT EXISTS tokens_fingerprint TEXT NOT NULL DEFAULT '';

-- Scoped data-plane access tokens synced to each site's WireRelay container.
-- Separate from runners.auth_token_encrypted (which remains the orchestrator-only Admin token).
CREATE TABLE IF NOT EXISTS runner_tokens (
  site_id                UUID NOT NULL REFERENCES runners(site_id) ON DELETE CASCADE,
  token_id               TEXT NOT NULL,
  scope_type             TEXT NOT NULL CHECK (scope_type IN ('SITE_DATA', 'PORTAL')),
  token_encrypted        BYTEA NOT NULL,
  token_hash             TEXT NOT NULL,
  allowed_cidrs          JSONB NOT NULL DEFAULT '[]'::jsonb,
  denied_ports           JSONB NOT NULL DEFAULT '[80,8291]'::jsonb,
  max_concurrent_streams INT NOT NULL DEFAULT 16,
  max_bps                BIGINT NOT NULL DEFAULT 0,
  allow_ping             BOOLEAN NOT NULL DEFAULT TRUE,
  allow_tunnel           BOOLEAN NOT NULL DEFAULT TRUE,
  is_reserved_pool       BOOLEAN NOT NULL DEFAULT FALSE,
  updated_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (site_id, token_id)
);
CREATE INDEX IF NOT EXISTS runner_tokens_site_idx ON runner_tokens (site_id);

-- +goose Down
DROP TABLE IF EXISTS runner_tokens;
ALTER TABLE runners DROP COLUMN IF EXISTS tokens_fingerprint;
