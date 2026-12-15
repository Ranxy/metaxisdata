-- ClickHouse e2e_ods: the landing tables the PostgreSQL copy writes, the
-- ClickHouse-native source table, and the e2e_ads target tables the materialized
-- views in 20_mv_ddl.sql feed.
--
-- Apply with: tools/clickhouse_client.sh clickhouse/10_ods_ddl.sql
--
-- The two landing tables have the PostgreSQL columns in PostgreSQL order, so the
-- DataX column list and this DDL can be read side by side. Every nullable
-- PostgreSQL column is Nullable() here: DataX writes a NULL into a non-Nullable
-- Decimal as 0 without complaining, which is how a copy that looks successful
-- loses its nulls (the probe report records the same observation).
--
-- Extra generated columns (MATERIALIZED net_band, ALIAS customer_label, DEFAULT
-- is_buy) are deliberately absent from the DataX column lists: the writer only
-- inserts the columns it is told about, and ClickHouse fills the rest.

-- ---------------------------------------------------------------------------
-- e2e_ods.dwd_customer_360 (300 rows via DataX from e2e_dwd.dwd_customer_360)
-- ---------------------------------------------------------------------------

DROP TABLE IF EXISTS e2e_ods.dwd_customer_360;

CREATE TABLE e2e_ods.dwd_customer_360
(
    customer_id Int64 COMMENT 'PostgreSQL e2e_dwd.dwd_customer_360.customer_id, the order key',
    customer_code String,
    customer_name String,
    country String,
    region String,
    sub_region String,
    city String,
    status String,
    loyalty_tier String,
    tenure_days Int32,
    order_count Int32,
    lifetime_gross Decimal(14, 2),
    lifetime_net Decimal(14, 2) COMMENT 'net lifetime value; net_band derives from this column',
    avg_order_value Nullable(Decimal(14, 2)),
    lifetime_units Int32,
    paid_amount Decimal(14, 2),
    refund_amount Decimal(14, 2),
    net_collected Decimal(14, 2),
    balance_due Decimal(14, 2),
    collection_rate Nullable(Decimal(9, 4)),
    customer_segment String COMMENT 'bronze/gold/platinum/prospect/silver; also the partition key',
    value_rank Int32,
    loaded_at DateTime,
    net_band String MATERIALIZED multiIf(lifetime_net >= 5000, 'platinum', lifetime_net >= 1000, 'gold', 'standard'),
    customer_label String ALIAS concat(customer_code, '-', customer_name),
    INDEX idx_segment customer_segment TYPE set(8) GRANULARITY 4,
    INDEX idx_net lifetime_net TYPE minmax GRANULARITY 1
)
ENGINE = MergeTree
PARTITION BY customer_segment
ORDER BY (customer_segment, customer_id)
COMMENT 'PostgreSQL e2e_dwd.dwd_customer_360 copied by DataX; 300 rows, one per customer';

-- ---------------------------------------------------------------------------
-- e2e_ods.ads_daily_sales (1921 rows via DataX from e2e_ads.ads_daily_sales)
-- ---------------------------------------------------------------------------

DROP TABLE IF EXISTS e2e_ods.ads_daily_sales;

CREATE TABLE e2e_ods.ads_daily_sales
(
    sales_date Date,
    channel LowCardinality(String),
    region LowCardinality(String),
    currency LowCardinality(String),
    order_count UInt64,
    customer_count UInt64,
    units UInt64,
    gross_amount Decimal(16, 2),
    discount_amount Decimal(16, 2),
    net_line_amount Decimal(16, 2) COMMENT 'line revenue the rollups sum',
    avg_line_amount Nullable(Decimal(14, 2)),
    order_share_pct Nullable(Decimal(9, 4)),
    revenue_band LowCardinality(String) COMMENT 'low/medium/high; the refreshable MV groups by it',
    loaded_at DateTime,
    INDEX idx_net_amount net_line_amount TYPE minmax GRANULARITY 1,
    INDEX idx_band revenue_band TYPE set(8) GRANULARITY 4
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(sales_date)
ORDER BY (sales_date, channel, region, currency)
COMMENT 'PostgreSQL e2e_ads.ads_daily_sales copied by DataX; 1921 rows across 15 months';

-- ---------------------------------------------------------------------------
-- e2e_ods.event_props (ClickHouse-native source, six deterministic rows)
--
-- The complex types and the column defaults are the shapes no PostgreSQL copy
-- carries: Map, Array, Tuple, Enum8, UUID, DateTime64(3), and the generated
-- created_day (MATERIALIZED) and label (ALIAS). The views in 30_dwd_views.sql
-- read them through subscript, tuple-field and ARRAY JOIN access.
-- ---------------------------------------------------------------------------

DROP TABLE IF EXISTS e2e_ods.event_props;

CREATE TABLE e2e_ods.event_props
(
    event_id UUID,
    user_id UInt64,
    event_time DateTime64(3),
    event_type LowCardinality(String) COMMENT 'view/click/buy, also the enum kind in the seeds',
    props Map(String, String),
    tags Array(String),
    geo Tuple(String, Float64),
    value Decimal(12, 2) COMMENT 'event amount; 0.00 for the zero-value row',
    flag Nullable(UInt8),
    kind Enum8('view' = 1, 'click' = 2, 'buy' = 3),
    is_buy UInt8 DEFAULT 0,
    created_day Date MATERIALIZED toDate(event_time),
    label String ALIAS concat(event_type, ':', toString(user_id)),
    INDEX idx_user user_id TYPE minmax GRANULARITY 4
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(event_time)
ORDER BY (event_type, user_id)
COMMENT 'ClickHouse-native source seeded in 10_ods_ddl; 6 events across 3 months';

INSERT INTO e2e_ods.event_props
    (event_id, user_id, event_time, event_type, props, tags, geo, value, flag, kind)
VALUES
    ('00000000-0000-0000-0000-000000000001', 101, '2025-01-05 10:00:00.123', 'view', map('channel', 'web', 'tier', 'gold'), ['a', 'b'], ('US', -122.4), 12.50, 1, 'view'),
    ('00000000-0000-0000-0000-000000000002', 102, '2025-01-06 09:00:00.000', 'click', map('channel', 'web', 'tier', 'silver'), ['a'], ('GB', -0.1), 3.25, NULL, 'click'),
    ('00000000-0000-0000-0000-000000000003', 103, '2025-02-01 08:00:00.000', 'buy', map('channel', 'app', 'tier', 'gold'), ['a', 'b'], ('DE', 13.4), 99.90, 1, 'buy'),
    ('00000000-0000-0000-0000-000000000004', 104, '2025-02-02 07:00:00.000', 'buy', map('channel', 'web', 'tier', 'bronze'), ['c'], ('US', -74.0), 49.50, 0, 'buy'),
    ('00000000-0000-0000-0000-000000000005', 105, '2025-02-03 06:00:00.000', 'click', map('channel', 'app', 'tier', 'silver'), [], ('JP', 139.7), 7.75, 1, 'click'),
    ('00000000-0000-0000-0000-000000000006', 106, '2025-03-01 05:00:00.000', 'view', map('channel', '', 'tier', 'bronze'), ['b', 'c'], ('FR', 2.35), 0.00, NULL, 'view');

-- ---------------------------------------------------------------------------
-- e2e_ads target tables (created here, before the MVs in 20_mv_ddl.sql)
--
-- ads_region_revenue is the TO target of mv_region_revenue, ads_daily_refresh
-- the TO target of the refreshable mv_daily_refresh. ads_event_totals is empty
-- on purpose: the four ClickHouse manual SQL entries in tools/trigger_manual_sql.py
-- write it, and those statements are analysed, not executed.
--
-- `date` is a keyword-spelled column on purpose: the two INSERT entries declare
-- it in a recovered column list, which is where the analyzer's keyword handling
-- is pinned.
-- ---------------------------------------------------------------------------

DROP TABLE IF EXISTS e2e_ads.ads_region_revenue;

CREATE TABLE e2e_ads.ads_region_revenue
(
    region LowCardinality(String),
    net_line_amount Decimal(38, 2),
    order_count Int64,
    customer_count Int64
)
ENGINE = MergeTree
ORDER BY region
COMMENT 'TO target of mv_region_revenue; one row per region after the landings';

DROP TABLE IF EXISTS e2e_ads.ads_daily_refresh;

CREATE TABLE e2e_ads.ads_daily_refresh
(
    revenue_band LowCardinality(String),
    net_line_amount Decimal(38, 2),
    order_count Int64
)
ENGINE = MergeTree
ORDER BY revenue_band
COMMENT 'TO target of the refreshable mv_daily_refresh; one row per revenue_band after its refresh';

DROP TABLE IF EXISTS e2e_ads.ads_event_totals;

CREATE TABLE e2e_ads.ads_event_totals
(
    event_type String,
    total Decimal(38, 2),
    date Date
)
ENGINE = MergeTree
ORDER BY event_type
COMMENT 'ClickHouse manual SQL insert target; intentionally stays empty in the chain';
