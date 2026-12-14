-- Hive e2e_dwd: the views the Hive definition analyzer reads, and the point of
-- this hop.
--
-- Every view here is HiveQL the engine accepts and the analyzer has to resolve;
-- none is a diagnostic fixture, because a definition the engine refuses never
-- reaches the registry. The shapes are the ones this dialect has and the others
-- in the chain do not: a MAP subscript, a STRUCT field, an ARRAY exploded by a
-- LATERAL VIEW, a grouped clause that names more than one grouping, a partitioned
-- table's partition column, and the CTE-with-a-short-column-list rename.
--
-- Apply with tools/hive_beeline.sh 40_dwd_views.sql.

DROP VIEW IF EXISTS e2e_dwd.v_customer_value;
DROP VIEW IF EXISTS e2e_dwd.v_channel_revenue;
DROP VIEW IF EXISTS e2e_dwd.v_event_props;
DROP VIEW IF EXISTS e2e_dwd.v_event_fact_rollup;
DROP VIEW IF EXISTS e2e_dwd.v_customer_segment_rollup;
DROP VIEW IF EXISTS e2e_dwd.v_sales_union;
DROP VIEW IF EXISTS e2e_dwd.v_customer_pipeline;

-- 1) A join to a derived aggregate in another database, a window rank and a CASE
--    band. Both sources are landing tables, so this is the hop's first edge.
CREATE VIEW e2e_dwd.v_customer_value AS
SELECT c.customer_id,
       c.customer_code,
       c.customer_name,
       c.country,
       c.region,
       c.sub_region,
       c.customer_segment,
       c.lifetime_net,
       c.balance_due,
       r.region_net_line_amount,
       CASE WHEN c.balance_due > 0 THEN 'open' ELSE 'settled' END AS balance_state,
       row_number() OVER (PARTITION BY c.region ORDER BY c.lifetime_net DESC) AS region_net_rank
FROM e2e_ods.dwd_customer_360 c
JOIN (
  SELECT region, sum(net_line_amount) AS region_net_line_amount
  FROM e2e_ods.ads_daily_sales
  GROUP BY region
) r ON r.region = c.region;

-- 2) A window over an aggregate, and a CASE band over the same aggregate: the
--    window's ordering reads what the grouped clause produced.
CREATE VIEW e2e_dwd.v_channel_revenue AS
SELECT s.sales_date,
       s.channel,
       s.region,
       s.currency,
       sum(s.net_line_amount) AS net_line_amount,
       sum(s.order_count) AS order_count,
       CASE WHEN sum(s.net_line_amount) >= 100000 THEN 'A'
            WHEN sum(s.net_line_amount) >= 10000 THEN 'B'
            ELSE 'C' END AS revenue_tier,
       rank() OVER (PARTITION BY s.sales_date ORDER BY sum(s.net_line_amount) DESC) AS day_revenue_rank
FROM e2e_ods.ads_daily_sales s
GROUP BY s.sales_date, s.channel, s.region, s.currency;

-- 3) Hive's three complex types in one body. A MAP subscript and a STRUCT field
--    each select inside one column, so that column is the whole source of the
--    value; the LATERAL VIEW's declared column comes from the array it exploded.
CREATE VIEW e2e_dwd.v_event_props AS
SELECT e.event_id,
       e.uid,
       e.event_date,
       e.props['tier'] AS tier,
       e.props['name'] AS user_name,
       e.metrics.amount AS amount,
       t.tag AS tag
FROM e2e_ods.event_props e
LATERAL VIEW explode(e.tags) t AS tag;

-- 4) GROUP BY ... WITH ROLLUP over the partitioned fact table: a grouping set is a
--    set of groupings, so the keys the aggregate records have to name the columns
--    and never the grouped expression.
CREATE VIEW e2e_dwd.v_event_fact_rollup AS
SELECT f.dt,
       f.tag,
       count(*) AS events,
       sum(f.amount) AS amount
FROM e2e_dwd.dwd_event_fact f
GROUP BY f.dt, f.tag WITH ROLLUP;

-- 5) The same boundary in Hive's other spelling. GROUPING SETS names the groupings
--    explicitly, including the empty one, so one statement produces a detail row per
--    grouping plus the subtotals and the grand total, and the keys still name columns.
CREATE VIEW e2e_dwd.v_customer_segment_rollup AS
SELECT c.region,
       c.country,
       c.customer_segment,
       count(*) AS customer_count,
       sum(c.lifetime_net) AS total_net,
       max(c.value_rank) AS top_value_rank
FROM e2e_ods.dwd_customer_360 c
GROUP BY c.region, c.country, c.customer_segment
GROUPING SETS ((c.region, c.country, c.customer_segment),
               (c.region, c.customer_segment),
               (c.customer_segment),
               ());

-- 6) A set operation over two views. Both arms read the DWD layer, so the merged
--    operation's output columns have two sources each.
CREATE VIEW e2e_dwd.v_sales_union AS
SELECT v.region, sum(v.net_line_amount) AS net_line_amount
FROM e2e_dwd.v_channel_revenue v
GROUP BY v.region
UNION ALL
SELECT r.region, sum(r.region_net_line_amount) AS net_line_amount
FROM e2e_dwd.v_customer_value r
GROUP BY r.region;

-- 7) A CTE with a SHORT declared column list: the first two body columns are
--    renamed and the rest keep the aliases the body gave them. That positional
--    exposure is what the analyzer has to reproduce; a name it invents shows up as
--    a source that is not a registered object.
CREATE VIEW e2e_dwd.v_customer_pipeline AS
WITH scored (cid, cname) AS (
  SELECT customer_id,
         customer_name,
         region,
         customer_segment,
         balance_state,
         region_net_rank,
         region_net_line_amount
  FROM e2e_dwd.v_customer_value
)
SELECT scored.region,
       scored.customer_segment,
       count(*) AS customer_count,
       sum(scored.region_net_line_amount) AS region_pool,
       min(scored.region_net_rank) AS top_rank,
       max(scored.cname) AS top_customer
FROM scored
GROUP BY scored.region, scored.customer_segment;
