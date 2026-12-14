-- Hive e2e_ads: the serving loads.
--
-- The first statement copies the terminal view into a table, so the serving layer
-- ends in an object a verification can read a row count from. The second is Hive's
-- multi-insert: one FROM clause feeding two writes, the statement shape of this hop
-- that no view body can hold, and the reason tools/trigger_manual_sql.py attaches the
-- same text — the registry analyses definitions and attached statements, so a
-- statement that produces two targets is only covered through the second.
--
-- Hive accepts neither a view nor a table alias as a multi-insert's shared source, so
-- it reads the DWD fact table and writes the two aggregates the ADS layer keeps.
--
-- Apply with tools/hive_beeline.sh 60_ads_load.sql.

INSERT INTO e2e_ads.ads_kpi_daily
SELECT region,
       net_line_amount,
       customer_count,
       region_pool,
       top_rank,
       revenue_band
FROM e2e_ads.v_hive_kpi_daily;

FROM e2e_dwd.dwd_event_fact
INSERT INTO e2e_ads.ads_event_daily
SELECT dt, count(*) AS events, sum(amount) AS amount
GROUP BY dt
INSERT INTO e2e_ads.ads_event_tag
SELECT tag, tier, count(*) AS events, sum(amount) AS amount
GROUP BY tag, tier;
