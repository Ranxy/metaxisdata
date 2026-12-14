-- Hive e2e_ods: the two loads this hop is fed by, and the seed of the complex
-- source.
--
-- LOAD DATA is the boundary of this hop, and it is the one statement the Hive
-- analyzer reports instead of reading: the file's fields map onto the table's
-- columns positionally with no relation to name, so there is nothing to draw an
-- edge from. The two landing tables are therefore where the Hive graph starts,
-- and verify_chain.sql pins that boundary rather than pretending the load has
-- lineage. tools/hive_pg_export.sh put the files here.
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
