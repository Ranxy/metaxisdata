-- Hive e2e_dwd/e2e_ads: the tables this hop's layer writes into.
--
-- Only the views are analysed from a stored definition, so these tables exist to
-- give the loads something to write and the views something to read; what the
-- DWD fact table adds to the graph is its partition column, which is a column of
-- the table like any other and which the views over it must attribute like one.
--
-- e2e_dwd.dwd_event_fact is partitioned on the day the event happened, the shape
-- a Hive warehouse is built around: 30_dwd_load.sql inserts into the partition from
-- a column of the row, which is a dynamic partition write.
--
-- Apply with tools/hive_beeline.sh 20_dwd_ddl.sql.

DROP TABLE IF EXISTS e2e_dwd.dwd_customer_360;
CREATE TABLE e2e_dwd.dwd_customer_360 (
  customer_id      BIGINT,
  customer_code    STRING,
  customer_name    STRING,
  country          STRING,
  region           STRING,
  sub_region       STRING,
  city             STRING,
  status           STRING,
  loyalty_tier     STRING,
  tenure_days      INT,
  order_count      INT,
  lifetime_gross   DECIMAL(14,2),
  lifetime_net     DECIMAL(14,2),
  avg_order_value  DECIMAL(14,2),
  lifetime_units   INT,
  paid_amount      DECIMAL(14,2),
  refund_amount    DECIMAL(14,2),
  net_collected    DECIMAL(14,2),
  balance_due      DECIMAL(14,2),
  collection_rate  DECIMAL(9,4),
  customer_segment STRING,
  value_rank       INT,
  loaded_at        TIMESTAMP
)
STORED AS PARQUET;

DROP TABLE IF EXISTS e2e_dwd.dwd_event_fact;
CREATE TABLE e2e_dwd.dwd_event_fact (
  event_id   BIGINT,
  uid        STRING,
  event_date DATE,
  tier       STRING,
  amount     DOUBLE,
  tag        STRING
)
PARTITIONED BY (dt STRING)
STORED AS PARQUET;

DROP TABLE IF EXISTS e2e_ads.ads_kpi_daily;
CREATE TABLE e2e_ads.ads_kpi_daily (
  region          STRING,
  net_line_amount DECIMAL(16,2),
  customer_count  BIGINT,
  region_pool     DECIMAL(16,2),
  top_rank        INT,
  revenue_band    STRING
)
STORED AS PARQUET;

DROP TABLE IF EXISTS e2e_ads.ads_event_daily;
CREATE TABLE e2e_ads.ads_event_daily (
  dt     STRING,
  events BIGINT,
  amount DOUBLE
)
STORED AS PARQUET;

DROP TABLE IF EXISTS e2e_ads.ads_event_tag;
CREATE TABLE e2e_ads.ads_event_tag (
  tag    STRING,
  tier   STRING,
  events BIGINT,
  amount DOUBLE
)
STORED AS PARQUET;
