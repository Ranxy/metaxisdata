-- Hive e2e_dwd: the loads that fill the DWD tables from the landing tables.
--
-- A load is a statement, not a definition: beeline reports nothing to
-- OpenLineage, and the registry only analyses a stored definition or an attached
-- statement. So these INSERTs add no lineage by themselves — the DWD fact table's
-- partition column is what they add to the graph, and tools/trigger_manual_sql.py
-- attaches the same INSERT text so the analyzer's reading of it is covered too.
--
-- The partition column is written from a column of the row, so the dynamic
-- partition mode has to be nonstrict: the strict default demands every partition
-- be named in the statement, which a load from an arbitrary date cannot do.
--
-- Apply with tools/hive_beeline.sh 30_dwd_load.sql.

SET hive.exec.dynamic.partition.mode=nonstrict;

INSERT INTO e2e_dwd.dwd_customer_360
SELECT customer_id,
       customer_code,
       customer_name,
       country,
       region,
       sub_region,
       city,
       status,
       loyalty_tier,
       tenure_days,
       order_count,
       lifetime_gross,
       lifetime_net,
       avg_order_value,
       lifetime_units,
       paid_amount,
       refund_amount,
       net_collected,
       balance_due,
       collection_rate,
       customer_segment,
       value_rank,
       loaded_at
FROM e2e_ods.dwd_customer_360;

-- The MAP, STRUCT and ARRAY are read here rather than carried: the fact table has
-- one row per (event, tag), which is what exploding the tags produces.
INSERT INTO e2e_dwd.dwd_event_fact PARTITION (dt)
SELECT e.event_id,
       e.uid,
       e.event_date,
       e.props['tier'] AS tier,
       e.metrics.amount AS amount,
       t.tag AS tag,
       date_format(e.event_date, 'yyyy-MM-dd') AS dt
FROM e2e_ods.event_props e
LATERAL VIEW explode(e.tags) t AS tag;
