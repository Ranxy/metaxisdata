-- ClickHouse materialized views. They are created BEFORE the DataX load so they
-- capture the rows the copy inserts; an MV only sees what is inserted after it
-- exists (POPULATE is not used here).
--
-- Apply with: tools/clickhouse_client.sh clickhouse/20_mv_ddl.sql
--
-- Two storage shapes are covered on purpose:
--   mv_region_revenue  TO e2e_ads.ads_region_revenue   edges end at the target table
--   mv_customer_tier   ENGINE = MergeTree              own storage, edges end at the MV
--
-- A ClickHouse materialized view with GROUP BY aggregates each inserted block;
-- the DataX jobs write their tables in one block (batchSize >= row count), which
-- is why the TO target carries one row per region (3) and the own-storage MV one
-- row per customer segment (5), not one row per insert batch.
--
-- Both MVs keep a COMMENT before AS - the server stores it after the target or
-- engine clause, and the definition analyzer has to recover from that order.

DROP VIEW IF EXISTS e2e_ads.mv_region_revenue;
DROP VIEW IF EXISTS e2e_ads.mv_customer_tier;

CREATE MATERIALIZED VIEW e2e_ads.mv_region_revenue
TO e2e_ads.ads_region_revenue
COMMENT 'region revenue rollup'
AS
SELECT region,
       sum(net_line_amount) AS net_line_amount,
       sum(order_count) AS order_count,
       sum(customer_count) AS customer_count
FROM e2e_ods.ads_daily_sales
GROUP BY region;

CREATE MATERIALIZED VIEW e2e_ads.mv_customer_tier
ENGINE = MergeTree
ORDER BY customer_segment
COMMENT 'customer tier rollup'
AS
SELECT customer_segment,
       count() AS customer_count,
       sum(lifetime_net) AS net_line_amount
FROM e2e_ods.dwd_customer_360
GROUP BY customer_segment;
