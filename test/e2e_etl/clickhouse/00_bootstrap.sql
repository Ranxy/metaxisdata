-- e2e_etl ClickHouse hop: start from an empty database set.
--
-- Apply with: tools/clickhouse_client.sh clickhouse/00_bootstrap.sql
--
-- Dropping the three databases is what keeps a rerun clean. The materialized
-- views in e2e_ads read tables in e2e_ods (and the refreshable one reads
-- e2e_ods.ads_daily_sales too), which is why the databases are dropped as a
-- set rather than emptied: ClickHouse accepts the drops in this order even with
-- cross-database materialized views in place, and the DAG runs this script
-- before 10_ods_ddl recreates the objects.
--
-- `e2e_ads` is dropped first because it owns the materialized views; a drop of
-- the databases does not need to wait for the views to be dropped separately.

DROP DATABASE IF EXISTS e2e_ads;
DROP DATABASE IF EXISTS e2e_dwd;
DROP DATABASE IF EXISTS e2e_ods;

CREATE DATABASE IF NOT EXISTS e2e_ods;
CREATE DATABASE IF NOT EXISTS e2e_dwd;
CREATE DATABASE IF NOT EXISTS e2e_ads;
