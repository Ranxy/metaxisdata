# e2e lineage fixture: MySQL → PostgreSQL → StarRocks / MSSQL / Doris / Hive / ClickHouse, plus a dbt branch and a Flink CDC branch

A reproducible, seven-engine ETL chain whose only purpose is to exercise
Metaxisdata's table- and column-level lineage end to end, plus a terminal dbt
branch on PostgreSQL and an independent Flink CDC branch over MySQL:

```
                        Airflow (localhost:8080)
                               │
  MySQL  e2e_ods                │   DAG e2e_01 (DataX mysqlreader → postgresqlwriter)
  ┌──────────────────┐          │   ┌──────────────────────────────────────────────┐
  │ regions          │──────────┼──▶│ PG  e2e.e2e_ods  (landing, 8 tables)         │
  │ sales_reps       │          │   └──────────────────────────────────────────────┘
  │ customers        │          │                    │  DAG e2e_02 (SQL views + INSERT…SELECT)
  │ products         │          │                    ▼
  │ orders           │          │   ┌──────────────────────────────────────────────┐
  │ order_items      │          │   │ PG  e2e.e2e_dwd  6 views + 1 matview + 2 tbs │
  │ payments         │          │   │ PG  e2e.e2e_ads  1 view + 2 tables           │
  │ refunds          │          │   └──────────────────────────────────────────────┘
  └──────────────────┘          │         │                          │
                                │  e2e_03 (DataX pg → sr)    e2e_05 (DataX pg → sqlserver)
                                │         ▼                          ▼
                                │  ┌───────────────────┐   ┌──────────────────────────────┐
                                │  │ StarRocks e2e_ods │   │ MSSQL e2e.e2e_ods  2 tables  │
                                │  │ StarRocks e2e_ads │   │ MSSQL e2e.e2e_dwd  2 tables  │
                                │  │            e2e_04 │   │ MSSQL e2e.e2e_ads 10 views   │
                                │  └───────────────────┘   └──────────────────────────────┘
                                │                                     │  DAG e2e_06 (DataX
                                │                                     ▼   sqlserver → starrocks)
                                │  ┌────────────────────────────────────────────────────┐
                                │  │ StarRocks e2e_ods.mssql_kpi_daily + 1 view over it │
                                │  └────────────────────────────────────────────────────┘
                                │
                                │  e2e_07 (DataX pg → doris)    e2e_08 (DataX doris → starrocks)
                                │         ▼                              ▼
                                │  ┌──────────────────────────┐  ┌──────────────────────────────┐
                                │  │ Doris e2e_ods 2 tables   │─▶│ StarRocks e2e_ods            │
                                │  │ Doris e2e_ads 6 views +  │  │  .doris_kpi_daily + 1 view   │
                                │  │  1 async matview         │  └──────────────────────────────┘
                                │  └──────────────────────────┘
                                │
                                │  e2e_09 (psql → CSV, then LOAD DATA into Hive)
                                │         ▼
                                │  ┌──────────────────────────────────────────────────────────┐
                                │  │ Hive e2e_ods 3 tables   e2e_dwd 2 tables + 7 views       │
                                │  │ Hive e2e_ads 2 views + 3 serving tables                  │
                                │  └──────────────────────────────────────────────────────────┘
                                │
                                │  e2e_10 (DataX pg → clickhouse, then the ClickHouse layer)
                                │         ▼
                                │  ┌──────────────────────────────────────────────────────────┐
                                │  │ ClickHouse e2e_ods 3 tables + 1 dictionary               │
                                │  │ ClickHouse e2e_dwd 11 views                              │
                                │  │ ClickHouse e2e_ads 3 targets + 3 matviews + 7 views      │
                                 │  └──────────────────────────────────────────────────────────┘
```

The dbt branch is independent of the ten DataX hops:

```
  e2e_11 (dbt, artifact OpenLineage)
  PG e2e.e2e_ods ──▶ PG e2e.e2e_dbt
    2 staging views + 1 dim table + 1 incremental fact + 1 mart view
    dbt tests gate each build; the second build exercises the incremental path
```

The Flink CDC branch is independent of the eleven DataX/dbt hops:

```
  e2e_12 (Flink 2.2.0 session cluster, OpenLineage from openlineage-flink)
  MySQL e2e_ods (8 tables) ──Flink CDC 3.7 YAML──▶ StarRocks e2e_flink (8 tables)
  MySQL e2e_ods.customers ──Flink SQL mysql-cdc → JDBC──▶ PG e2e.e2e_flink.customers
    both jobs are cancelled once the target row counts match MySQL (terminal ABORT)
```

Row counts are deterministic (seed `20260407`): 300 customers, 100 products,
2 000 orders, 4 407 order items, 1 823 payments, 89 refunds, 12 regions,
12 sales reps; the DWD/ADS layers derive 2 000 order-fact rows, 300 customer
rows and 1 921 daily-sales rows. The MSSQL and Doris hops land 300 + 1 921 of
them, and the view each of their last hops copies returns one row per region
(3 in both cases). The Hive hop lands the same 300 + 1 921, explodes 6 seeded events into
10 fact rows, and its terminal view returns one row per region (6). The ClickHouse hop
lands the same 300 + 1 921 and seeds 6 native events (6 rows in `v_event_props`); its
materialized views leave 3 rows in `ads_region_revenue`, 5 in `mv_customer_tier` and 3 in
`ads_daily_refresh`. The event views return 6 / 9 / 4 (`v_event_props` / `v_event_summary`
/ `v_event_rollup`), `v_customer_qualified` 21, `v_customer_gold` 183, `v_sales_union`
793, `v_clickhouse_kpi_daily` 1 050, and the terminal `v_customer_value_high` 7.
The dbt branch reads the same landing rows and builds 300 `dim_customers`,
2 000 `fct_orders` and 1 921 `mart_daily_sales` rows; its second build leaves the
incremental fact at 2 000 rows and both dbt test suites pass.
The Flink branch lands the eight MySQL `e2e_ods` tables into StarRocks
`e2e_flink` with those same counts and copies the 300 customers into
`e2e.e2e_flink.customers`.

## Layout

| Path | What it is |
| --- | --- |
| `mysql/10_schema.sql` | source DDL (8 tables) |
| `mysql/20_seed.sql` | generated deterministic seed (do not edit by hand) |
| `mysql/90_views.sql` | 2 MySQL views (MySQL analyzer coverage) |
| `pg/05_ods_ddl.sql` | landing tables, `e2e_ods` schema |
| `pg/10_dwd_ddl.sql` | 6 analysable views, 1 materialized view, 2 fact tables |
| `pg/20_dwd_load.sql` | `INSERT … SELECT` loads (fully schema-qualified on purpose) |
| `pg/30_ads_ddl.sql`, `pg/40_ads_load.sql` | serving layer, cross-schema loads |
| `pg/50_experimental_pg_features.sql` | deliberately exotic PG definitions (GROUPING SETS, LATERAL, generate_series, `FILTER` on a window, arrays/jsonb) |
| `starrocks/10_ods_ddl.sql` | landing tables (must exist before the DataX Stream Load) |
| `starrocks/20_ads_ddl.sql` | StarRocks views + async materialized view |
| `starrocks/30_mssql_serving_ddl.sql` | the StarRocks table the MSSQL hop loads, plus a view over it |
| `mssql/00_bootstrap.sql` | the `e2e` database and its three schemas |
| `mssql/10_ods_ddl.sql` | landing tables, one column per PostgreSQL column they copy |
| `mssql/20_dwd_ddl.sql`, `mssql/30_dwd_load.sql` | MSSQL-side dimension and fact, loaded with `MERGE` and an `INSERT … SELECT` over a window |
| `mssql/40_dwd_views.sql`, `mssql/50_ads_views.sql` | the analysable MSSQL views: CTE joins, aggregates over windows, a wildcard, CUBE / ROLLUP / GROUPING SETS, PIVOT, CROSS APPLY |
| `mssql/60_gap_fixtures.sql` | the shapes the analyzer is not expected to model, each left visible as a reported gap or a recorded failure |
| `mssql/70_modelled_fixtures.sql` | the MSSQL shapes the analyzer models because the statement declares its columns: an `UNPIVOT`'s pass-through columns and an `OPENJSON … WITH` schema. `60_gap_fixtures.sql` is the mirror image — what it answers, and where it stops |
| `starrocks/40_doris_serving_ddl.sql` | the StarRocks table the Doris hop loads, plus a view over it |
| `doris/10_ods_ddl.sql` | landing tables for the PostgreSQL hop (a Stream Load needs them to exist) |
| `doris/20_ads_ddl.sql` | the read-only user the copy out of Doris needs, a VARIANT/ARRAY source table, six analysable views and one async materialized view |
| `hive/00_bootstrap.sql` | the three databases of the Hive hop |
| `hive/10_ods_ddl.sql` | the two landing tables (plain text, one CSV field per column) and the MAP/ARRAY/STRUCT source |
| `hive/15_land.sql` | two `LOAD DATA` loads and the six seeded rows of the complex source |
| `hive/20_dwd_ddl.sql` | the DWD tables (one partitioned on the event day) and the ADS serving tables |
| `hive/30_dwd_load.sql` | `INSERT … SELECT` loads, one of them a dynamic partition write |
| `hive/40_dwd_views.sql` | seven analysable views: a join to a derived aggregate, a window over a group, the three complex types, both grouping-clause spellings, a set operation and a short CTE column list |
| `hive/50_ads_views.sql` | the terminal view and one over the grouping-sets view |
| `hive/60_ads_load.sql` | the serving `INSERT … SELECT` and one multi-insert |
| `clickhouse/00_bootstrap.sql` | drops and recreates the three e2e databases (a rerun starts clean) |
| `clickhouse/10_ods_ddl.sql` | the landing tables (PostgreSQL columns in order), the native event source with its 6 seeds, and the three e2e_ads target tables |
| `clickhouse/20_mv_ddl.sql` | the two materialized views created before the copy: one with a `TO` target table, one with its own storage |
| `clickhouse/30_dwd_views.sql` | eleven analysable views: a CTE join with a window, a declared column list, `* EXCEPT`, a parameterized view and its caller, the complex types, both grouping-clause spellings, `PREWHERE` + `WHERE`, `UNION ALL` and `QUALIFY` |
| `clickhouse/40_ads_views.sql` | five serving views: over the `TO` target table, over the own-storage materialized view, over the refresh target, a window over an aggregate and a view over a view |
| `clickhouse/50_refresh_mv.sql` | the refreshable materialized view, created after the load; the DAG waits until its target carries 3 rows |
| `clickhouse/60_gap_fixtures.sql` | the two wildcard-transformer gap views (`* APPLY`, `* REPLACE`) and the dictionary the sync skips |
| `datax/` | generated DataX job configs, one file per table and hop |
| `dbt/` | dbt project for the PG branch: staging views, dim table, incremental fact, mart view, schema and singular tests, `profiles.yml`, pinned `requirements.txt` |
| `flink/Dockerfile`, `flink/conf/config.yaml` | the Flink 2.2.0 + Flink CDC 3.7.0 + `openlineage-flink` 1.56.0 image and the session-cluster config (listener, detached tracking, checkpointing, parent-first class loading) |
| `flink/pipelines/mysql_to_starrocks.yaml` | the Flink CDC YAML pipeline: MySQL `e2e_ods` (8 tables) → StarRocks `e2e_flink` |
| `flink/sql/mysql_cdc_to_pg.sql`, `flink/pg/10_e2e_flink.sql` | the Flink SQL job (`mysql-cdc` → JDBC) and the PostgreSQL target it writes |
| `dags/` | the twelve Airflow DAGs |
| `tools/gen_mysql_seed.py`, `tools/gen_datax_jobs.py`, `tools/make_ol_key.py` | generators |
| `tools/mssql_sqlcmd.sh` | runs T-SQL in the local MSSQL container, credential from the environment |
| `tools/datax_lineage_mssql.py` | the DataX lineage plugin for `sqlserverreader` / `sqlserverwriter`, which the provider does not ship |
| `tools/datax_lineage_doris.py` | the DataX lineage plugin for `doriswriter`, which the provider does not ship |
| `tools/clickhouse_client.sh` | runs ClickHouse SQL in the local `clickhouse` container, credential forwarded through the environment (like `mssql_sqlcmd.sh`) |
| `tools/datax_lineage_clickhouse.py` | the DataX lineage plugin for `clickhousereader` / `clickhousewriter`, which the provider does not ship |
| `tools/hive_beeline.sh` | runs HiveQL in the local HiveServer2 container, the way `mssql_sqlcmd.sh` runs T-SQL in SQL Server's |
| `tools/hive_pg_export.sh` | writes the two PostgreSQL serving tables as CSV and copies them into the Hive container, where `LOAD DATA` reads them |
| `tools/trigger_sync.py` | syncs instances, so the objects the chain just created are discovered and analysed |
| `tools/trigger_manual_sql.py` | attaches the statements no view body can hold — the four MySQL/PostgreSQL/MSSQL DML ones, the three Hive ones and the four ClickHouse ones (two inserts, an `ALTER … UPDATE` and an `ALTER … DELETE`) — and lets their analysis run |
| `tools/flink_cdc_e2e.py` | starts/stops the `e2e-flink` container and session cluster, writes its OpenLineage transport at start-up, submits the Flink jobs, waits for counts, cancels and verifies |
| `verify_chain.sql` | lineage-chain verification queries (run against the metadata DB) |
| `run_chain.sh` | triggers the twelve DAGs in order and waits for each (no cross-DAG dependencies exist, so firing them together can copy a half-loaded table; `e2e_11` is the terminal dbt branch and `e2e_12` the terminal Flink branch) |

## Prerequisites

- Docker instances registered in Metaxisdata as `mysql-dev-1` (127.0.0.1:4417),
  `test-pg-1`, `starrocks-dev-1` (127.0.0.1:9030), `ms-sql-1` (127.0.0.1:1433) and
  `doris-dev-1` (127.0.0.1:9031, engine `DORIS`, user `root`, no password).
- Airflow home `/home/ran/airflow` with the DataX OpenLineage provider
  (`airflow_provider_datax_openlineage`) and DataX at `/home/ran/source/datax`.
- A `pg_e2e` Airflow connection pointing at PostgreSQL database `e2e`, login
  `dev` / `dev`. Its host must be the instance's registered data source host;
  the loopback spellings (`localhost`, `127.0.0.1`, `::1`) are interchangeable,
  but any other spelling still needs a namespace mapping.
- The MSSQL container `mssql` (`mcr.microsoft.com/mssql/server:2019-latest`, with
  `sqlcmd` at `/opt/mssql-tools18/bin/sqlcmd`) and the `sa` password. The DAGs read
  it from the `mssql_e2e` Airflow connection, and `install.sh --bootstrap` creates
  that connection from `MSSQL_SA_PASSWORD` when it is set. No password is committed:
  the DataX job configs under `datax/` are deployed without one and `install.sh`
  fills it into the deployed copies.
- A HiveServer2 container (`hive-hiveserver2`) with its metastore, registered in
  Metaxisdata as `hive-dev-1` (127.0.0.1:10000, user `root`, no password). The hop runs
  `beeline` inside that container, and `tools/hive_pg_export.sh` copies its CSV files into
  it, so the container's name is the only thing the fixture assumes; `HIVE_CONTAINER`
  overrides it. A deployment whose warehouse is on HDFS works the same way, because
  nothing here reads the warehouse's files directly.
- The Doris containers `doris-fe` and `doris-be`
  (`apache/doris:fe-4.1.4` / `be-4.1.4`, one of each). The FE's MySQL-protocol port
  is published as 9031 and its HTTP port as 8031; Stream Load is the HTTP one. The
  copy out of Doris reads as the `e2e_reader` user `doris/20_ads_ddl.sql` creates,
  because DataX's rdbms readers refuse an empty password and root has none here.
- The ClickHouse container `clickhouse` (`clickhouse/clickhouse-server:26.3`),
  registered in Metaxisdata as `clickhouse-dev-1` at 127.0.0.1:9000 (the native
  transport; the HTTP port 8123 is published too and is the only one DataX's
  `clickhousewriter` speaks). The user is `default`; the DAGs read its password from
  the `clickhouse_e2e` Airflow connection, and `install.sh --bootstrap` creates that
  connection from `CLICKHOUSE_PASSWORD` when it is set. No password is committed: the
  DataX job configs under `datax/` are deployed without one and `install.sh` fills
  the deployed copies, and `tools/clickhouse_client.sh` forwards it through the
  environment. `CLICKHOUSE_CONTAINER` overrides the container name.
- A dbt environment: `install.sh` creates `$AIRFLOW_HOME/e2e_etl/.venv-dbt` with
  `uv` from `dbt/requirements.txt` (pinned dbt-core, dbt-postgres and
  `openlineage-dbt`). It needs PyPI access on the first install. The DAG reads the
  `pg_e2e` connection at task time (host, port, login, password and database), so
  `dbt/profiles.yml` carries no credential. Set `DBT_INDEX_URL` to a PyPI mirror
  when the default index is slow.
- A Flink environment: `install.sh` builds the `metaxisdata-e2e-flink:3.7.0-2.2`
  image from `flink/` (Flink 2.2.0, Flink CDC 3.7.0-2.2, `openlineage-flink`
  1.56.0 and the SQL connectors) after the existing connection/bootstrap work,
  so an unavailable image or mirror does not block the eleven existing hops. It
  is about 1.8 GB and the first build needs access to Maven Central and an Apache
  Flink CDC mirror; later deploys reuse it (`FLINK_REBUILD=1` rebuilds it,
  `FLINK_CDC_URL` overrides the CDC mirror, `MAVEN_REPO` overrides Maven Central).
  The DAG reads `FLINK_IMAGE` from the Airflow environment (default
  `metaxisdata-e2e-flink:3.7.0-2.2`); export it where the scheduler and API server
  run when overriding the tag. The branch runs one container, `e2e-flink`, with
  `--network host` and recreates it on every run, so host port 8081 must be free
  and the MySQL, StarRocks and PostgreSQL ports are reached at 127.0.0.1. The
  DAG's final `stop_flink_cluster` task (`all_done`) stops and removes the
  container on success and failure. The jobs send their OpenLineage events to the
  same endpoint and API key as the dbt branch, read from the Airflow
  `[openlineage] transport`.

## Run

```bash
MSSQL_SA_PASSWORD=… CLICKHOUSE_PASSWORD=… ./install.sh --bootstrap   # MySQL fixture + PG/MSSQL/Doris/Hive/ClickHouse databases + DAGs + DataX jobs + dbt environment + Flink image (built last)
./run_chain.sh                                 # e2e_01 … e2e_12, waiting on each
python3 tools/trigger_sync.py --email … --password …          # every instance: what the chain created
python3 tools/trigger_manual_sql.py --email … --password …    # the attached statements
```

`run_chain.sh` takes several minutes, fails loudly on the first non-success task and
prints the per-DAG duration. Equivalent by hand:

```bash
cd /home/ran/pycode/airflow
uv run airflow dags unpause e2e_01_mysql_to_pg   # only if dags_are_paused_at_creation=True
uv run airflow dags trigger e2e_01_mysql_to_pg   # wait for success, then e2e_02 … e2e_12
```

`e2e_11_dbt_pg` is the terminal dbt branch: it only needs the `e2e_ods` tables
`e2e_01` landed, and runs last so it cannot delay a DataX hop. Its two dbt builds
are `dbt_build` and `dbt_build_incremental`; both emit OpenLineage events to the
same server the DataX hops use.

`e2e_12_flink_cdc` is the terminal Flink branch: it only needs the MySQL
`e2e_ods` tables (the seeded MySQL is its source of truth) and runs after the
DataX hops. Its tasks start the Flink session cluster, recreate the StarRocks
`e2e_flink` database and the PostgreSQL `e2e_flink.customers` table, submit the
CDC pipeline and the SQL job, cancel each once the target counts match MySQL, and
print both sides. A final `stop_flink_cluster` task runs `down` with
`trigger_rule=all_done`, so the container is stopped and removed on success and on
failure. The manual `cdc` and `sql` subcommands still leave the container up:
run `down` after them, or `up` first, which recreates it. `up`, `prepare`, `cdc`,
`sql`, `verify`, `status` and `down` rerun one piece by hand with
`FLINK_OPENLINEAGE_URL` and `FLINK_OPENLINEAGE_API_KEY` set.

Each DAG ends in a `verify_counts` task that prints both sides of its hop, so the
Airflow task log is itself the reconciliation evidence; `e2e_12` adds the
`stop_flink_cluster` teardown task after it. Re-running is safe: the DataX hops
delete/truncate their targets first, and every SQL script is idempotent.

The sync is not optional: the platform only analyses what a schema sync has
registered, and an instance with no sync interval is never synced on its own — the
MSSQL instance has none, so the `e2e` database and its views stay invisible until
something syncs `ms-sql-1`. `tools/trigger_sync.py` is that something, and it runs
before the statements are attached: a `CREATE DATABASE` the chain made is a database
no sync has seen, and an attached statement over an object the registry does not hold
resolves its source to nothing. Syncing every instance also reaches `hive-dev-1`,
which the Hive hop creates three databases on, and `clickhouse-dev-1`, which the
ClickHouse hop creates three databases on (and whose dictionary the sync skips on
purpose, section 56). The two hops that end on StarRocks (`e2e_06`, `e2e_08`) also
create tables and views there, so `starrocks-dev-1` is named too: it carries a sync
interval, but waiting out the interval is not the same as a gate. The analysis runs
behind the sync and behind each attached statement; give it a few seconds before
running `verify_chain.sql`.

## Verify lineage

```bash
PGPASSWORD=dev psql -h localhost -U dev -d metaxisdata -f verify_chain.sql
```

Re-running the chain after changing an analyzer is not enough on its own: an object is
re-analysed when its definition changes, and a `CREATE OR REPLACE` that writes the same
text leaves the fingerprint — and the stored lineage — where it was. Drop and recreate the
object whose answer you want to re-check (or drop the whole fixture schema and rerun the
chain from an empty registry) before reading the sections below.

It answers, in order: edges per hop (the dbt and Flink branches have their own `2b` and `12b` rows); the
downstream closure of `mysql e2e_ods.orders`, which now also reaches the dbt
branch through the PostgreSQL landing tables; the upstream column provenance of a StarRocks column
(the same query twice — once for the GUID the metadata registry knows, once for
the GUID the DataX event actually wrote); lineage endpoints that are not
registered objects (section 4: empty after the fixes — its `e2e` filter covers
ClickHouse fixture GUIDs too, so a phantom source such as the old unqualified
parameterized-view call would show up there, but it leaves `external:%` out by
design, which is why the ClickHouse port defect has its own gate in section 49);
ingested target columns that do not exist on the target table; phantom CTE
sources; analyzer failures (section 7: four rows are expected — the two MSSQL
shapes sections 19-20 document and the two ClickHouse wildcard transformers
section 55 documents; the dbt views add none).

Sections 64-67 are the Flink branch's: the two jobs as one `JOB` task each —
section 64 pins that a terminal bare `ABORT` neither splits a run into a second
`UNSPECIFIED` task nor wipes the `START`'s datasets and lineage flag, and that
the CDC task is `BATCH` with no lineage run while the SQL task is `STREAMING`
with every run a lineage run, with task counters equal to the runs and every run
ended `ABORT` with its job's processing type; section 65 pins that the Flink CDC
YAML pipeline has no dataset lineage at all, because its connectors implement no
FLIP-314 `LineageVertexProvider`; section 66 pins the Flink SQL job's two job
edges, the external dataset row, both dataset references and all 13 same-name
column edges per run (the MySQL side is an external dataset, the PostgreSQL side
is `test-pg-1;e2e;e2e_flink;customers`); section 67 pins the exact registry shape
under the Flink-created targets: the PostgreSQL schema, table and 13 columns, and
the StarRocks database, schema and eight tables, with no unexpected
schema/table/database rows. Every "must be empty" query there is a gate.

Sections 14-22 are the MSSQL hop's: how many edges each pair carries, that the
positional copy maps same-name columns, that the edge into StarRocks starts at the
MSSQL *view* the analyzer produced, that CUBE/ROLLUP/GROUPING SETS keep base-table
grouping keys, and that the two shapes the analyzer cannot model are reported instead
of guessed. Sections 4, 6, 11, 15 and 21 must be empty. Section 22 pins the other side of
that boundary: the parenthesised view body resolves, and its numbers turn red when a
pin stops reading one again instead of leaving a view that silently has less lineage.

Sections 33-39 are the shapes the analyzer answers because the statement declares what it
produces rather than because a relation or a catalogue exposes it — the ones this fixture
pins on the analyzer side of the boundary that `60_gap_fixtures.sql` and section 19 pin on
the other. Section 33 reads the DML statements `trigger_manual_sql.py` attached — the four
MySQL/PostgreSQL/MSSQL ones (a leading `WITH` before an `UPDATE` and before a `DELETE`, a
`DELETE … WHERE EXISTS`, an `UPDATE … OUTPUT … INTO`), the three Hive ones (sections
44-45) and the four ClickHouse ones (two inserts, an `ALTER … UPDATE` and an
`ALTER … DELETE`; section 58) — and 34 must be empty: a statement whose lineage was
recovered must not also report a gap. Section 35 reads the four PostgreSQL views
(`pg/50`) that used to carry nothing — a whole-row reference, a record function whose columns the alias
declares, the same inside `ROWS FROM`, and `unnest … WITH ORDINALITY` — and 36 must be
empty, because the row number `WITH ORDINALITY` adds reads no source column. Section 37
reads the two MSSQL fixtures `70_modelled_fixtures.sql` creates (`UNPIVOT` pass-through
columns, `OPENJSON … WITH`), and 38 pins the MSSQL gap set at the two documented shapes so
a modelled fixture cannot add one and a gap fixture cannot quietly become modelled.
Section 39 mirrors 28 for StarRocks: a grouping set's keys name columns, never the grouped
expression.

Sections 23-32 are the Doris hop's: the same per-pair count and same-name mapping,
that the edge into StarRocks starts at the Doris view, that the analyzer resolved
every object with no error, that a grouping-set key names the columns rather than the
grouped expression, that a VARIANT sub-path and an ARRAY LATERAL VIEW stay attributed
to the column they read, that a short declared column list on a CTE is exposed
positionally, and that no Doris edge is addressed with a schema segment. Sections 24,
28, 31 and 32 must be empty.

Sections 40-46 are the Hive hop's: the edges per database pair, that no Hive object
carries a schema segment, that a MAP subscript, a STRUCT field and an exploded ARRAY each
read the one column they select inside, that no grouping key names the grouped expression,
that the attached statements write every target they name, that the landing `LOAD DATA` is
read as the shared file source and no analysed Hive object reports a gap, and that the short
CTE column list and the partition column reach the views over them. Sections 41 and 43 must
be empty.

Sections 47-58 are the ClickHouse hop's: the edges per pair; that no ClickHouse GUID
carries a schema segment; that the DataX event lands on the landing tables with its 23 + 14
columns rather than on an external dataset (the native-9000/HTTP-8123 resolver gate); that
a materialized view's edges end at the table it feeds, or at itself when it keeps its own
storage; that the `COMMENT`-carrying view and MVs analyse with no error and keep the
comment; that a grouping set's keys name columns; that a MAP subscript, a tuple field and
an exploded ARRAY each read one column (and the lambda's parameter is not a column); the
customer and sales shapes (CTE join + window, declared column list, `* EXCEPT`, the
parameterized caller, `PREWHERE`/`WHERE`, `UNION`, `QUALIFY`, a window over an aggregate);
the two documented wildcard-transformer gaps and nothing else; the synced metadata
(engines, columns, types and nullability, comments, generated values and defaults, sorting
keys, skip indexes, partitions, and the dictionary the sync skips); that every analyzer
source is a registered object; and the four attached ClickHouse DML statements, including
the two inserts' `date` mapping. Sections 48, 49's gate row, 50's TO-target gate, 52's key
gate, 53's lambda gate, 54's `* EXCEPT` summary (22 / true / true) and parameterized-caller
gate, 55's gap count (2) and names, 56's dictionary row (0 0 0 0), 57 and 58's mapping and
target gates are the assertions: the empty ones must be empty and the counted ones must
read as documented.

Sections 59-63 are the dbt branch's: the wrapper and five model tasks under
integration `DBT` with two runs each, the model event edges being column-level from
the producer's `columnLineage` facet with no table-level fallback, the three dbt
views also carrying analyzer edges while the two dbt tables carry none, every dbt
run finishing with the `TEST` tasks recorded, and the task datasets that back the
job graphs: `fct_orders` reads its four declared inputs and writes itself, the
uniqueness test reads the mart it asserts, and the wrapper JOB references none. The
empty queries in those sections are the gates; the dbt tests are OpenLineage `TEST`
runs, not Metaxisdata Data Quality rules.

## The MSSQL hop

Everything else in the chain addresses a relation with `<instance>;<database>;<schema>;<name>`
like any other engine; MSSQL is the only one here where a producer that writes
`database=schema.table` in the wrong order lands on an object that does not exist.
Two producers have to agree on it, and both are checked: the DataX hop (section 15)
and the last hop, whose source is a view the analyzer itself produced (section 17).

Two of its objects are deliberately beyond the analyzer, because a boundary nobody
writes down is a boundary that quietly halves a graph:

| Object | What the run records |
| --- | --- |
| `e2e_ads.v_pivot_over_derived` | a PIVOT over a derived table cannot enumerate its grouping column: three edges kept, `region` reported unresolved (sections 19-20) |
| `e2e_ads.v_tvf_source` | a table-valued function is not a relation the registry can address: the joined view's edges kept, the function's columns reported unresolved (sections 19-20) |
| `e2e_ads.usp_refresh_kpi`, `e2e_dwd.fn_region_net` | a routine body is not an object the analyzer reads, so they have no analysis row at all (section 22) |

`e2e_ads.v_parenthesised` guards the other side of that boundary. A parenthesised
view body is legal T-SQL, and section 22 pins the three columns the analyzer resolves
from it, because a parser that stopped reading the body would otherwise show up as a
view with less lineage rather than as a failure.

## The Doris hop

Doris is addressed by three parts (`<instance>;<database>;;<name>`): it has no schema,
so a producer that names one lands on an object no sync registered. That is what
happened on the first run of this hop; section 31 is now the gate for the shape (it
must stay empty) and section 25 reports the source it has to be on — the DataX reader's
JDBC URL named `e2e_ods` while its table was written as `e2e_ads.v_doris_kpi_daily`, the
provider's MySQL plugin prefixed the URL's database to the qualified table, and the
resulting three-part dataset name resolved to `doris-dev-1;e2e_ods;e2e_ads;…`, a GUID no sync registers.
The fixture now names the database once, in the reader URL, and the hop lands on the
GUID the analyzer owns.

Four engine facts shape the fixture:

| Fact | What it means here |
| --- | --- |
| Doris stores a view body with every column qualified by catalog and database (`internal`.`e2e_ods`.`t`.`c`) | the analyzer has to read that back as a relation in the same database; the definitions in `doris/20_ads_ddl.sql` are the ones the engine keeps, not the ones written |
| `information_schema.tables` reports an async materialized view as `BASE TABLE`, and its body lives only in `mv_infos()` | the schema sync branches on the engine for it, and a fresh MV is empty until it refreshes — the DAG refreshes it and waits before the copy |
| A DataX rdbms reader refuses an empty password, and Stream Load is an HTTP API that redirects to a BE | the fixture creates the read-only `e2e_reader` user, and the writer carries both the FE HTTP port (8031) and the MySQL port (9031) |
| One FE and one BE refuse the engine's default three-way replication | every table `doris/*.sql` creates is `replication_num=1` / `BUCKETS 1`; the StarRocks tables are a different deployment and keep three buckets |

The analysable layer is engine-valid SQL only; the shapes it adds are the ones that
are Doris's own: a VARIANT subcolumn path (`props['user']['name']`), an ARRAY LATERAL
VIEW over a derived table (which omni's Doris grammar rejects, so the analyzer
recovers it), a CTE with a short declared column list, `GROUP BY ROLLUP(...)`, a
window rank over an aggregate, an async materialized view, and a view over that
matview and another view as the object the last hop copies.

## The Hive hop

Hive is the one engine no DataX job reaches, and the fixture records that rather than
working around it. DataX ships no Hive reader and no Hive writer, and HiveServer2 speaks
the Hive Thrift protocol rather than a SQL wire protocol a rdbms plugin could drive, so
the hop into Hive is a file drop: `tools/hive_pg_export.sh` writes the two serving tables
as CSV, copies them into the container, and `15_land.sql` loads them with `LOAD DATA`.
Everything after that runs through `tools/hive_beeline.sh`.

The landing step is not a boundary: `LOAD DATA` names no relation, and the analyzer records
that as the file source every engine shares — `__file__` reading the table — so the landing
tables' rows are attributed to the CSV the export wrote and section 45 pins that edge.

One shape is still a boundary, written down where a reader will trip over it:

| Object | What the run records |
| --- | --- |
| `GROUP BY GROUPING SETS ((…), (…))` with no key list before it | valid HiveQL the pinned grammar refuses, so a view written that way stores an error rather than a partial answer; `GROUP BY a, b GROUPING SETS (…)` parses and is what the fixture uses |

Four engine facts shape the fixture:

| Fact | What it means here |
| --- | --- |
| Hive has no schema level below a database | an object is `<instance>;<database>;;<name>`, and a view's stored definition qualifies every relation with its database — so the layer reads across `e2e_ods`, `e2e_dwd` and `e2e_ads` by name, and a qualifier that names another database is a relation of that database |
| A `LOAD DATA` reads delimited text, and the CSV writer quotes only when it must | the export tool checks the file's shape — a quoted field, or a row with the wrong number of fields — and fails loudly, because either one lands without the engine complaining |
| A managed table is an external table in Hive 4, and partition columns are columns | the fact table is partitioned on the event day and loaded with a dynamic partition write; `e2e_dwd.dwd_event_fact.dt` is a column of the table the view over it reads |
| `MAP`, `ARRAY` and `STRUCT` have no equivalent in this chain's other engines | `event_props` is Hive's own source, inserted rather than loaded, and its views exercise a subscript, a field and a `LATERAL VIEW explode` |

The analysable layer is engine-valid SQL only. Its shapes are the ones this dialect
adds: a join to a derived aggregate across databases, a window over a grouped clause, a
MAP subscript and a STRUCT field, an ARRAY exploded by a LATERAL VIEW, `GROUP BY … WITH
ROLLUP` and `GROUPING SETS`, a `UNION ALL` of two views, a CTE with a short declared
column list, a partitioned fact table, and a multi-insert whose one FROM clause feeds two
tables.

## The ClickHouse hop

ClickHouse is the seventh engine and the end of the chain: DataX's `clickhousereader` in
the build this machine runs is missing its `LocalStrings` resource bundle and fails
before it reads a row, so there is no outbound hop. `tools/datax_lineage_clickhouse.py`
still names the reader, for a build that fixes it; the hop's OpenLineage events come from
the PostgreSQL side.

It is addressed by three parts (`<instance>;<database>;;<name>`), like Hive: there is no
schema below a database, so a producer that names one lands on an object no sync
registers. Section 48 is the gate for the shape, and section 47's `other` row is where an
edge that left the fixture's databases would land.

Two ports are needed for the copy: the instance is registered at the native 9000, and
DataX's `clickhousewriter` speaks only HTTP (`jdbc:clickhouse://127.0.0.1:8123`), so the
event namespace is `clickhouse://127.0.0.1:8123`. The server's resolver treats a
ClickHouse server's native and HTTP ports (9000/8123, 9440/8443) as the same endpoint, so
the event lands on the synced tables instead of an external dataset. Section 49 is the
gate for that (no `external:clickhouse` GUID, no ClickHouse external dataset, and only the
two landing tables reached from PostgreSQL); section 4 leaves `external:%` out by design.

Two shapes are boundaries written down where a reader will trip over them:

| Object | What the run records |
| --- | --- |
| `e2e_ads.v_gap_apply`, `e2e_ads.v_gap_replace` | `SELECT * APPLY (toString)` and `SELECT * REPLACE (lifetime_net * 2 AS lifetime_net)` are engine-valid SQL whose output columns are not modelled: the documented `not modelled: a wildcard transformer` gap is stored on the version row, with the wildcard edges kept (section 55) |
| `e2e_ods.kind_dict` | a dictionary (`SOURCE(NULL())`, `LAYOUT(FLAT())`, `LIFETIME(0)`) has no metadata model: the sync skips it, so there is no registry row, no lineage and no analysis row (section 56) |

Seven engine facts shape the fixture:

| Fact | What it means here |
| --- | --- |
| A materialized view is a write trigger, not a stored query | with `TO` its rows land in the target table and the edges end there; with `ENGINE = MergeTree` it keeps its own storage and the edges end at the view. Both MVs are created before the copy so they capture it; `mv_region_revenue` (TO) leaves 3 rows and `mv_customer_tier` (own storage) 5 |
| The server stores a view's or MV's `COMMENT` before the body's `AS`, and a refreshable MV as `REFRESH … TO … DEFINER … SQL SECURITY …` | the analyzer recovers both; the commented objects are `v_customer_value`, `mv_region_revenue` and `mv_customer_tier`, and `mv_daily_refresh` pins the refresh/TO recovery (sections 50-51) |
| `SELECT *` omits `MATERIALIZED` and `ALIAS` columns, although the registry stores them | the wildcard expansion uses the synced columns minus the generated ones: `v_customer_star` (`* EXCEPT (loaded_at)`) has 22 edges and the gap views 23 each, never a target the view does not expose (section 54) |
| `GROUP BY GROUPING SETS ((a, b), (a), ())` stores the sets verbatim, and the key list has to name columns | `v_event_summary` records `["event_type","user_id"]` and `v_event_rollup` `["event_type"]`; section 52 is the gate against parentheses and ROLLUP/CUBE/GROUPING SETS text |
| A lightweight `UPDATE t SET …` is refused on a default MergeTree; `ALTER TABLE … UPDATE` / `DELETE` are the mutations | the two attached ClickHouse mutations are an `ALTER TABLE … UPDATE` and an `ALTER TABLE … DELETE`; their assignment and `__deletion__` edges are read in section 58 |
| A nullable PostgreSQL column needs a `Nullable(...)` target: DataX writes a NULL into a non-Nullable `Decimal` as 0 without complaining | `avg_order_value`, `collection_rate`, `avg_line_amount` and `order_share_pct` are `Nullable(Decimal(…))`; section 56 pins the synced types and nullability |
| A DataX copy is one INSERT block (`batchSize` 65536), so a materialized view aggregates each table once | `ads_region_revenue` carries 3 rows and `mv_customer_tier` 5 rather than one row per insert batch; the refreshable `mv_daily_refresh` is created after the load and its initial refresh is asynchronous, so the DAG polls `ads_daily_refresh` to 3 rows |

The analysable layer is engine-valid SQL only. Its shapes are the ones this dialect
adds: a CTE aggregate joined back with a window, a view whose header declares its output
names, `* EXCEPT`, a parameterized view and its caller, Map subscript / Tuple field /
`ARRAY JOIN` with a lambda, both grouping-clause spellings, `PREWHERE` + `WHERE`,
`UNION ALL`, `QUALIFY`, a window over an aggregate, a view over a `TO` target table, a
view over an own-storage MV, a refreshable MV, and the two wildcard-transformer gaps.
`v_sales_prewhere` and `v_clickhouse_kpi_daily` qualify their source columns with an
alias because the output alias reuses the column name (`sum(s.order_count) AS
order_count`): ClickHouse 26.3 rejects the unqualified spelling with
`ILLEGAL_AGGREGATION`.

## The dbt branch

`e2e_11_dbt_pg` is a terminal branch over `e2e.e2e_ods`; it is not a DataX hop and
does not touch `e2e_dwd`, `e2e_ads` or any other engine's tables. It exercises a
second transform tool and a second OpenLineage producer:

| Model | Materialization | What it does | Rows |
| --- | --- | --- | --- |
| `stg_customers` | view | selects the landing customers | 300 |
| `stg_orders` | view | selects the landing orders | 2 000 |
| `dim_customers` | table | joins `stg_customers` to the landing `regions` | 300 |
| `fct_orders` | incremental | joins `stg_orders` with order-item, payment and refund aggregates; `unique_key` `order_id`, `delete+insert` | 2 000 |
| `mart_daily_sales` | view | groups `fct_orders` by date, channel, region and currency | 1 921 |

The schema tests and the two singular tests (`assert_mart_daily_sales_reconciles`,
`assert_mart_daily_sales_unique`) run as part of `dbt build`; a failing test fails
the Airflow task. The first build creates `fct_orders`; the second exercises
`is_incremental()` and rewrites the 2026 order tail through
`delete+insert`, leaving the same 2 000 rows. The model, test and wrapper events
are sent in the default artifact mode with `openlineage-dbt`: the wrapper job is
`e2e_dbt_build` in namespace `e2e-dbt`, model tasks are
`e2e.e2e_dbt.e2e_dbt.<model>.build.run` (database, schema, project and model,
as artifact mode names them), and tests are `TEST` tasks.

dbt-ol sends to the ingestion endpoint directly, so the DAG passes the API key
configured on the Airflow `[openlineage] transport` (the same key the
Airflow/DataX events use). `OPENLINEAGE_API_KEY` in the scheduler environment
overrides it; no key is stored in the repository.

dbt compiles a model to its SELECT body, so the SQL facet names no stored target.
The platform's OpenLineage path uses the output's `columnLineage` facet before the
table-level fallback, which is what gives the dbt tables column-level event edges.
The three views also get the PostgreSQL analyzer's column edges from their stored
definitions after `trigger_sync.py`; the two tables have no stored definition and
rely on the event edges. The wrapper, model and test facets are stored and visible
through the OpenLineage APIs, but the platform has no dbt-specific UI or manifest
ingestion, and dbt tests are not Metaxisdata Data Quality rules.

The branch is deliberately limited to PostgreSQL: `openlineage-dbt` supports
`postgres`, `clickhouse` and `sqlserver`, not MySQL, StarRocks, Doris or Hive.
Snapshot, seed, exposure, structured-log and dbt Core v2 OTel coverage belong to a
later phase; the current fixture uses the default artifact mode.

## The Flink CDC branch

`e2e_12_flink_cdc` is an independent branch over the MySQL `e2e_ods` tables
`install.sh --bootstrap` seeds; it does not touch the PostgreSQL, StarRocks
`e2e_ods`/`e2e_ads`, MSSQL, Doris or Hive tables of the DataX hops. It runs two
real streaming jobs on one Flink 2.2.0 session cluster (`e2e-flink`), with the
OpenLineage events coming from the official `openlineage-flink` 1.56.0 job status
listener:

| Job | Tool | Input → output | Rows | OpenLineage result |
| --- | --- | --- | --- | --- |
| `e2e_flink_cdc_mysql_to_starrocks` | Flink CDC 3.7.0 YAML pipeline | MySQL `e2e_ods` (8 tables) → StarRocks `e2e_flink` (same names) | 300 / 100 / 2 000 / 4 407 / 1 823 / 89 / 12 / 12 | `START` with no inputs/outputs, then `ABORT`: no table lineage |
| `e2e_flink_sql_mysql_cdc_to_pg` | Flink SQL (`mysql-cdc` → JDBC) | MySQL `e2e_ods.customers` → PG `e2e.e2e_flink.customers` | 300 | `START` with both datasets and 13-field schemas, then `ABORT`: table + 13 same-name column edges per run |

Both jobs are submitted detached and cancelled once the target row counts match
the MySQL source, so each run's terminal event is the bare `ABORT` (detached
tracking maps `CANCELED` to `ABORT` and requires
`openlineage.flink.enableDetachedJobTracking`). Checkpoint-driven `RUNNING`
events are disabled because they carry no datasets; checkpoints still run every
5s so StarRocks transaction stream loads commit. `openlineage-flink` states the
`jobType` facet (`JOB` / `FLINK` / `STREAMING` or `BATCH`) on START only and
sends every later state without it; the platform therefore derives the job type
from the `processing_engine` run facet when the `jobType` facet is absent and
keeps the START's integration, processing type, counts and lineage flag across a
dataset-less event. Without either, a Flink run would split into a `JOB` START
task and an `UNSPECIFIED` ABORT task and lose its lineage.

Two upstream boundaries are recorded rather than worked around:

| Boundary | What the run records |
| --- | --- |
| The Flink CDC YAML pipeline carries no dataset lineage | Flink 2.x feeds OpenLineage from FLIP-314, and a connector exposes datasets only by implementing `LineageVertexProvider`. Flink CDC 3.7's MySQL source and StarRocks sink do not (FLINK-39765 is open; `openlineage-flink` resolves identifiers only for `jdbc`, `kafka` and `kinesis`), so the CDC job's START has empty inputs/outputs and `processingType` falls back to `BATCH`. Its eight tables' row movement is verified by `verify_counts`; section 65 pins the empty lineage set |
| The Flink SQL `mysql-cdc` source has no resolvable dataset identity | the connector has no OpenLineage identifier visitor, so the START names it with an empty namespace and the Flink catalog path `default_catalog.default_database.mysql_cdc_customers`; the resolver stores it as `external::default_catalog.default_database.mysql_cdc_customers`. The JDBC sink resolves through `postgres://127.0.0.1:5432` + `e2e.e2e_flink.customers` to `test-pg-1;e2e;e2e_flink;customers`. The event carries no `columnLineage` facet: the 13 same-name column edges are the platform's schema inference, and no edge reaches the MySQL `e2e_ods.customers` table. Section 66 pins the set |

Engine facts that shape the fixture:

| Fact | What it means here |
| --- | --- |
| Flink CDC 3.7.0-2.2 requires Flink 1.20 or 2.2, and its pipeline connectors are fat jars | the image installs the CDC distribution and the MySQL/StarRocks pipeline connectors, `flink-sql-connector-mysql-cdc`, the JDBC connectors and drivers, and `openlineage-flink` under `/opt/flink/lib`; `classloader.resolve-order: parent-first` keeps the StarRocks classes in one class loader. Without it the CDC composer's user-jar copy and the cluster copy clash across `EventRecordSerializationSchema` and `RecordSerializationSchema` |
| The CDC pipeline routes by database/table patterns, with `<>` as the table placeholder | `tables: e2e_ods.customers, ...` names the source tables; `route: source-table: e2e_ods.\.*`, `sink-table: e2e_flink.<>`, `replace-symbol: <>` lands them in the dedicated `e2e_flink` database. The sink's `table.create.properties.replication_num: 1` fits the single-BE fixture, and `sink.buffer-flush.interval-ms: 1000` makes the counts visible while the job runs |
| The Flink SQL JDBC sink sees a changelog from `mysql-cdc` | its table declares `PRIMARY KEY (customer_id) NOT ENFORCED`, so the PostgreSQL dialect upserts (`ON CONFLICT`); the source and sink DDL list the same 13 columns in the same order. `SET 'pipeline.name'` fixes the Flink job name the OpenLineage task is keyed by (`e2e_flink_sql_mysql_cdc_to_pg`; the CDC job's name is `pipeline.name` in the YAML) |
| `openlineage-flink` reads its transport from `openlineage.yml`/`OPENLINEAGE_CONFIG` and Flink's `openlineage.*` config, not from `OPENLINEAGE__TRANSPORT__*` | `tools/flink_cdc_e2e.py up` writes `/opt/flink/conf/openlineage.yml` inside the container from `FLINK_OPENLINEAGE_URL` / `FLINK_OPENLINEAGE_API_KEY` (Airflow `[openlineage] transport`) and starts the cluster with `OPENLINEAGE_CONFIG`; non-secret settings (`openlineage.job.namespace=e2e-flink`, the listener class, detached tracking, checkpointing) live in `flink/conf/config.yaml` |
| `sql-client.sh` exits 0 even when a statement fails | the tool scans its combined stdout and stderr for `[ERROR]`/`Could not execute SQL statement` and fails the task instead of waiting for a job that never appears |
| `up` owns port 8081 and the DAG owns the container | after removing the old container `up` waits for 127.0.0.1:8081 to be free and fails with a clear message if another process still owns it; `down` treats an absent container as success and logs the jobs found before stopping the cluster; the DAG's final `all_done` task always runs it |
| Flink-created tables exist only after a schema sync | `trigger_sync.py` registers the StarRocks `e2e_flink` tables and the PostgreSQL `e2e_flink` schema; sections 66-67 read the resolved GUIDs and pin the exact registered shape, so the sync is part of the verification path as it is for every other hop |

The Flink image is built by `install.sh` after the existing connection/bootstrap
work (`flink/` is its build context) and reused afterward; `FLINK_REBUILD=1`
rebuilds it, `FLINK_CDC_URL` overrides the CDC mirror and `MAVEN_REPO` overrides
Maven Central. The DAG reads `FLINK_IMAGE` from the Airflow environment. The
DAG's final `stop_flink_cluster` task runs `down` with `trigger_rule=all_done`, so
the container is stopped and removed on success and on failure; the manual `cdc`
and `sql` subcommands still leave it up until `down` or the next `up`.
`tools/flink_cdc_e2e.py` runs the branch by hand too: `up` (container and
cluster), `prepare` (drop/create the StarRocks database and apply
`flink/pg/10_e2e_flink.sql`), `cdc`, `sql`, `verify`, `status` and `down`. Each
of `cdc` and `sql` cancels a running job of its own name first, then resets its
target before loading, so re-running one subcommand proves its own run; a DAG
rerun adds a new OpenLineage run per job, and the verification queries count per
run.

## Deliberate complexity

The transforms are not decoration — each construct is there to be either
resolved correctly or fail loudly: multi-CTE `INSERT … SELECT`, joins across
three schemas, `row_number`/`rank`/`sum() over` windows, `CASE` bucketing,
`FILTER (WHERE …)` aggregates, `DISTINCT ON`, `GROUPING SETS`, `LATERAL`,
`generate_series`, ratio math with `NULLIF`, scalar subqueries with `LIMIT`,
`UNION`-free but cross-schema reads, a materialized view read by DataX, and
StarRocks async materialized views over landed tables. The MSSQL side adds a
`MERGE` upsert, `CUBE`/`ROLLUP`/`GROUPING SETS`, `PIVOT`, `CROSS APPLY`, a table
hint behind an alias, and a wildcard view over the dimension table. The Doris side
adds `VARIANT` subcolumn paths, an ARRAY `LATERAL VIEW`, `ROLLUP` over the landed
tables, and an async materialized view read through a view by the last hop. The Hive side
adds the three complex types as columns, both grouping-clause spellings, a partitioned
fact table loaded with a dynamic partition write, a multi-insert, and a file drop where
every other hop has a DataX job. The ClickHouse side adds a Map subscript, a Tuple field,
an `ARRAY JOIN` over a lambda, a parameterized view and its caller, `* EXCEPT`,
`PREWHERE` + `WHERE`, `QUALIFY`, a window over an aggregate, a materialized view that
feeds a target table and one that keeps its own storage, a refreshable materialized view,
`* APPLY`/`* REPLACE` as reported gaps, and a dictionary the sync skips. The dbt
branch adds a compiled model graph with view, table, incremental and mart
materializations, producer-side column lineage from a compiled SELECT, two dbt
test suites and a second build that exercises the incremental path. The Flink
branch adds a real Flink CDC YAML pipeline with schema routing and a Flink SQL
`mysql-cdc` → JDBC job, both submitted detached to a session cluster and
cancelled into the bare `ABORT` OpenLineage terminal event, plus the upstream
lineage boundary that leaves the CDC pipeline without datasets and the MySQL
source of the SQL job as an external dataset.
