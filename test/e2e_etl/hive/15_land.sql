-- Hive e2e_ods: the two loads this hop is fed by, and the seed of the complex
-- source.
--
-- A load names no relation: the file's fields map onto the table's columns
-- positionally. The analyzer records that as the file source every engine shares —
-- `__file__` reading the table — so the landing tables' rows are attributed to the
-- CSV tools/hive_pg_export.sh wrote, and verify_chain.sql pins that edge. A beeline
-- run reports nothing to OpenLineage, so the statement reaches the analyzer through
-- tools/trigger_manual_sql.py.
--
-- Apply with tools/hive_beeline.sh 15_land.sql.

-- The exported files are directories holding one CSV each, because
-- tools/hive_pg_export.sh writes <table>/data.csv and LOAD DATA takes a path.
LOAD DATA LOCAL INPATH '/tmp/e2e_etl_hive/dwd_customer_360'
INTO TABLE e2e_ods.dwd_customer_360;

LOAD DATA LOCAL INPATH '/tmp/e2e_etl_hive/ads_daily_sales'
INTO TABLE e2e_ods.ads_daily_sales;

-- The complex-typed source six rows, inserted rather than loaded: a MAP, an ARRAY
-- and a STRUCT cannot survive a CSV round trip, so this table is Hive's own and
-- the views over it are what exercises the three types.
INSERT INTO e2e_ods.event_props
SELECT event_id, uid, event_date,
       map('name', user_name, 'tier', tier),
       tags,
       named_struct('amount', cast(amount AS DOUBLE), 'tier', tier)
FROM (
  SELECT 1 AS event_id, 'u001' AS uid, cast('2026-04-07' AS DATE) AS event_date,
         'alice' AS user_name, 'gold' AS tier, array('gold', 'vip') AS tags, 12.5 AS amount
  UNION ALL
  SELECT 2, 'u002', cast('2026-04-07' AS DATE), 'bob', 'silver', array('silver'), 7.0
  UNION ALL
  SELECT 3, 'u003', cast('2026-04-07' AS DATE), 'carol', 'gold', array('gold', 'vip', 'referral'), 31.25
  UNION ALL
  SELECT 4, 'u004', cast('2026-04-08' AS DATE), 'dave', 'bronze', array('bronze'), 4.75
  UNION ALL
  SELECT 5, 'u005', cast('2026-04-08' AS DATE), 'erin', 'silver', array('silver', 'referral'), 19.0
  UNION ALL
  SELECT 6, 'u006', cast('2026-04-08' AS DATE), 'frank', 'gold', array('gold'), 55.5
) seeded;
