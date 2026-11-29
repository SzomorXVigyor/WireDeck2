-- +goose Up
-- Backfill legacy sites that have NULL tunnel_node_id / tunnel_grpc_port onto the first
-- tunnel-capable orchestrator node so reconciliation ownership is explicit and deterministic.
-- +goose StatementBegin
DO $$
DECLARE
  v_node_id UUID;
  v_port_min INT;
  v_port_max INT;
  v_site RECORD;
  v_port INT;
BEGIN
  SELECT id,
         CASE WHEN tunnel_port_min > 0 THEN tunnel_port_min ELSE 19000 END,
         CASE WHEN tunnel_port_max >= tunnel_port_min AND tunnel_port_max > 0 THEN tunnel_port_max ELSE 19999 END
    INTO v_node_id, v_port_min, v_port_max
    FROM vpn_nodes
   WHERE enable_tunnels = TRUE
   ORDER BY is_active DESC, created_at ASC
   LIMIT 1;

  IF v_node_id IS NULL THEN
    RETURN;
  END IF;

  FOR v_site IN
    SELECT id FROM sites WHERE tunnel_node_id IS NULL ORDER BY created_at ASC
  LOOP
    SELECT p INTO v_port
      FROM generate_series(v_port_min, v_port_max) AS p
     WHERE NOT EXISTS (
       SELECT 1 FROM sites s2
        WHERE s2.tunnel_node_id = v_node_id AND s2.tunnel_grpc_port = p
     )
     ORDER BY p ASC
     LIMIT 1;

    UPDATE sites
       SET tunnel_node_id = v_node_id,
           tunnel_grpc_port = v_port
     WHERE id = v_site.id;
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
-- Backfill is data-only and non-destructive; nothing to revert.
