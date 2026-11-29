-- +goose Up
ALTER TABLE runners
  ADD COLUMN IF NOT EXISTS grpc_port INT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE runners
  DROP COLUMN IF EXISTS grpc_port;
