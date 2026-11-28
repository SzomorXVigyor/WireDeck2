-- NO_TRANSACTION
-- (TimescaleDB continuous aggregate compression DDL and add_compression_policy
--  cannot execute inside a single transaction block.)
--
-- 004_compress_continuous_aggregates.sql
-- Enable lossless TimescaleDB columnar compression after 7 days on both
-- continuous aggregates (data_value_1m and data_value_1h) to match the
-- 7-day compression policy already active on data_value_histories.

SET ROLE svc_webview_history;

ALTER MATERIALIZED VIEW platform_webview_history.data_value_1m
  SET (timescaledb.compress = true);

SELECT add_compression_policy(
  'platform_webview_history.data_value_1m',
  compress_after => INTERVAL '7 days',
  if_not_exists  => TRUE
);

ALTER MATERIALIZED VIEW platform_webview_history.data_value_1h
  SET (timescaledb.compress = true);

SELECT add_compression_policy(
  'platform_webview_history.data_value_1h',
  compress_after => INTERVAL '7 days',
  if_not_exists  => TRUE
);

RESET ROLE;
