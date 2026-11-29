-- +goose Up
ALTER TABLE vnc_sessions
  ADD COLUMN IF NOT EXISTS target_name TEXT NOT NULL DEFAULT '';

UPDATE vnc_sessions AS vs
SET target_name = vt.name
FROM vnc_targets AS vt
WHERE vs.target_id = vt.id
  AND vs.target_name = '';

ALTER TABLE vnc_sessions
  ALTER COLUMN target_id DROP NOT NULL;

-- +goose StatementBegin
DO $$
DECLARE
  fk_name TEXT;
BEGIN
  FOR fk_name IN
    SELECT conname
    FROM pg_constraint
    WHERE conrelid = 'vnc_sessions'::regclass
      AND contype = 'f'
      AND confrelid = 'vnc_targets'::regclass
  LOOP
    EXECUTE format('ALTER TABLE vnc_sessions DROP CONSTRAINT %I', fk_name);
  END LOOP;
END $$;
-- +goose StatementEnd

ALTER TABLE vnc_sessions
  ADD CONSTRAINT vnc_sessions_target_id_fkey
  FOREIGN KEY (target_id) REFERENCES vnc_targets(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS vnc_sessions_target_idx
  ON vnc_sessions (target_id)
  WHERE target_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS vnc_sessions_target_idx;
ALTER TABLE vnc_sessions DROP CONSTRAINT IF EXISTS vnc_sessions_target_id_fkey;
DELETE FROM vnc_sessions WHERE target_id IS NULL;
ALTER TABLE vnc_sessions ALTER COLUMN target_id SET NOT NULL;
ALTER TABLE vnc_sessions
  ADD CONSTRAINT vnc_sessions_target_id_fkey
  FOREIGN KEY (target_id) REFERENCES vnc_targets(id) ON DELETE CASCADE;
ALTER TABLE vnc_sessions DROP COLUMN IF EXISTS target_name;
