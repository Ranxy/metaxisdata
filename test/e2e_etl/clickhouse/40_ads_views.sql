-- ClickHouse e2e_ads: the serving views over the materialized views and the
-- landing tables.
--
-- Apply with: tools/clickhouse_client.sh clickhouse/40_ads_views.sql
--
-- Two of these views read a materialized view: v_region_revenue reads the TO
-- target table mv_region_revenue feeds, and v_customer_tier reads the
-- own-storage MV directly. The remaining three are the windows/ratios a serving
-- layer needs and the view-over-view edge.

DROP VIEW IF EXISTS e2e_ads.v_region_revenue;
DROP VIEW IF EXISTS e2e_ads.v_customer_tier;
DROP VIEW IF EXISTS e2e_ads.v_clickhouse_kpi_daily;
DROP VIEW IF EXISTS e2e_ads.v_daily_refresh;
DROP VIEW IF EXISTS e2e_ads.v_customer_value_high;

-- 1) A view over the TO target table, with the region's share of all revenue.
CREATE VIEW e2e_ads.v_region_revenue
AS
SELECT region,
       net_line_amount,
       net_line_amount / nullIf(sum(net_line_amount) OVER (), 0) AS share
FROM e2e_ads.ads_region_revenue;

-- 2) A view over an own-storage materialized view.
CREATE VIEW e2e_ads.v_customer_tier
AS
SELECT customer_segment,
       customer_count,
       net_line_amount
FROM e2e_ads.mv_customer_tier;

-- 3) A window rank over the grouped aggregate, plus a ratio of two sums. The
--    expressions qualify the source because the output aliases reuse the column
--    names: an unqualified `sum(order_count)` inside the ratio would resolve
--    `order_count` to the `sum(order_count) AS order_count` alias and ClickHouse
--    26.3 rejects the nested aggregate with ILLEGAL_AGGREGATION.
CREATE VIEW e2e_ads.v_clickhouse_kpi_daily
AS
SELECT s.sales_date,
       s.region,
       sum(s.net_line_amount) AS net_line_amount,
       sum(s.order_count) AS order_count,
       sum(s.order_count) / nullIf(sum(s.customer_count), 0) AS orders_per_customer,
       rank() OVER (PARTITION BY s.sales_date ORDER BY sum(s.net_line_amount) DESC) AS region_rank
FROM e2e_ods.ads_daily_sales s
GROUP BY s.sales_date, s.region;

-- 4) A view over the refreshable MV's target table.
CREATE VIEW e2e_ads.v_daily_refresh
AS
SELECT revenue_band,
       net_line_amount,
       order_count
FROM e2e_ads.ads_daily_refresh;

-- 5) A view over a view: the customers whose region share is above 1%.
CREATE VIEW e2e_ads.v_customer_value_high
AS
SELECT customer_id,
       region_share
FROM e2e_dwd.v_customer_value
WHERE region_share > 0.01;
