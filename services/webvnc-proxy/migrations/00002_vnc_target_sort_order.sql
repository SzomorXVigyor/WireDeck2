-- +goose Up
ALTER TABLE vnc_targets ADD COLUMN IF NOT EXISTS sort_order INTEGER NOT NULL DEFAULT 0;

-- Keep the order existing sites already see (alphabetical) as the starting order.
UPDATE vnc_targets t
SET sort_order = r.pos
FROM (SELECT id, row_number() OVER (PARTITION BY site_id ORDER BY name) - 1 AS pos FROM vnc_targets) r
WHERE t.id = r.id;

-- +goose Down
ALTER TABLE vnc_targets DROP COLUMN IF EXISTS sort_order;
