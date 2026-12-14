-- Hive e2e_ods: the landing tables the PostgreSQL export is loaded into, and the
-- one table this hop owns rather than copies.
--
-- Hive's landing is a file drop, not a column-mapped copy: DataX ships no Hive
-- reader or writer, so tools/hive_pg_export.sh writes two CSV files and
-- 15_land.sql loads them with LOAD DATA, which maps the file's fields onto the
-- table's columns positionally. The column list below is therefore the source's
-- order, and a column that moved would land in the wrong place without failing:
-- the export tool checks the field count per row for that reason.
--
-- Both landed tables are ROW FORMAT DELIMITED ... STORED AS TEXTFILE because that
-- is the format LOAD DATA reads without a serde. Hive 4 creates a table as
-- external unless told otherwise, so these carry `external.table.purge` and the
-- sync records them as tables with the EXTERNAL property, not as a separate
-- object type.
--
-- The third table is this engine's own: MAP, ARRAY and STRUCT have no PostgreSQL
-- or MySQL equivalent in this chain, and the DWD views read them.

DROP TABLE IF EXISTS e2e_ods.dwd_customer_360;
CREATE TABLE e2e_ods.dwd_customer_360 (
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
ROW FORMAT DELIMITED FIELDS TERMINATED BY ','
STORED AS TEXTFILE;

DROP TABLE IF EXISTS e2e_ods.ads_daily_sales;
CREATE TABLE e2e_ods.ads_daily_sales (
  sales_date      DATE,
  channel         STRING,
  region          STRING,
  currency        STRING,
  order_count     BIGINT,
  customer_count  BIGINT,
  units           BIGINT,
  gross_amount    DECIMAL(16,2),
  discount_amount DECIMAL(16,2),
  net_line_amount DECIMAL(16,2),
  avg_line_amount DECIMAL(14,2),
  order_share_pct DECIMAL(9,4),
  revenue_band    STRING,
  loaded_at       TIMESTAMP
)
ROW FORMAT DELIMITED FIELDS TERMINATED BY ','
STORED AS TEXTFILE;

DROP TABLE IF EXISTS e2e_ods.event_props;
CREATE TABLE e2e_ods.event_props (
  event_id   BIGINT,
  uid        STRING,
  event_date DATE,
  props      MAP<STRING, STRING>,
  tags       ARRAY<STRING>,
  metrics    STRUCT<amount: DOUBLE, tier: STRING>
)
STORED AS PARQUET;
