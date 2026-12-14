-- Hive e2e_ads: the serving views, and the terminal object of the hop.
--
-- The last view joins the DWD layer's two aggregates back to one row per region,
-- which is the shape the MSSQL and Doris hops end on as well: a single view whose
-- columns are the sum of everything below it, so a verification can read one row
-- per region and reconcile it against the source.
--
-- Apply with tools/hive_beeline.sh 50_ads_views.sql.

DROP VIEW IF EXISTS e2e_ads.v_hive_kpi_daily;
DROP VIEW IF EXISTS e2e_ads.v_hive_segment;

CREATE VIEW e2e_ads.v_hive_kpi_daily AS
SELECT u.region,
       u.net_line_amount,
       u.customer_count,
       u.region_pool,
       u.top_rank,
       CASE WHEN u.net_line_amount >= 100000 THEN 'top' ELSE 'tail' END AS revenue_band
FROM (
  SELECT s.region,
         s.net_line_amount,
         p.customer_count,
         p.region_pool,
         p.top_rank
  FROM e2e_dwd.v_sales_union s
  JOIN (
    SELECT region,
           sum(customer_count) AS customer_count,
           sum(region_pool) AS region_pool,
           min(top_rank) AS top_rank
    FROM e2e_dwd.v_customer_pipeline
    GROUP BY region
  ) p ON p.region = s.region
) u;

-- A view over the grouped-clause view: the rollup's subtotal rows are filtered
-- out by the predicate, which is what makes the row count per grouping readable.
CREATE VIEW e2e_ads.v_hive_segment AS
SELECT r.region,
       r.customer_segment,
       r.total_net,
       r.top_value_rank
FROM e2e_dwd.v_customer_segment_rollup r
WHERE r.total_net > 0 AND r.customer_segment IS NOT NULL;
