-- The refreshable materialized view. It is created AFTER the DataX load, so the
-- initial refresh reads the loaded tables rather than waiting for an insert; the
-- DAG's wait_refresh task then waits until the target carries its three rows.
--
-- Apply with: tools/clickhouse_client.sh clickhouse/50_refresh_mv.sql
--
-- REFRESH EVERY 1 HOUR is a full recompute: the refresh replaces the contents of
-- e2e_ads.ads_daily_refresh with one row per revenue_band (low/medium/high = 3).
-- The initial refresh fires asynchronously within a second or two of CREATE, so
-- the target count is the only reliable readiness signal.
--
-- DROP + CREATE makes the script rerunnable on its own; the refresh then
-- re-populates the target from the current landing data.

DROP VIEW IF EXISTS e2e_ads.mv_daily_refresh;

CREATE MATERIALIZED VIEW e2e_ads.mv_daily_refresh
REFRESH EVERY 1 HOUR
TO e2e_ads.ads_daily_refresh
AS
SELECT revenue_band,
       sum(net_line_amount) AS net_line_amount,
       sum(order_count) AS order_count
FROM e2e_ods.ads_daily_sales
GROUP BY revenue_band;
