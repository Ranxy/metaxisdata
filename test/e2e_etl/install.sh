#!/usr/bin/env bash
# Deploy the e2e lineage fixture into the local Airflow home and (optionally)
# bootstrap the database instances.
#
#   ./install.sh              # deploy DAGs + DataX jobs + fixtures + the dbt environment; build the Flink image last
#   ./install.sh --bootstrap  # also load the MySQL fixture and create the PG, MSSQL, Doris, Hive and ClickHouse databases; the Flink image follows
#
# Airflow Home is /home/ran/airflow; the fixture is deployed to
# $AIRFLOW_HOME/e2e_etl and the DAG files to $AIRFLOW_HOME/dags.
#
# The MSSQL and ClickHouse hops need the local containers' passwords. This script
# reads them from MSSQL_SA_PASSWORD / CLICKHOUSE_PASSWORD, or from the mssql_e2e /
# clickhouse_e2e Airflow connections when those variables are not set, and ensures
# the connections exist - the DAGs render their credential from that connection,
# because a task process cannot read the metadata database itself. The passwords are
# written into the deployed DataX job copies only: the copies under
# test/e2e_etl/datax carry no credential, because this repository is public.
# dbt reads the pg_e2e connection at task time and its profile file carries only
# environment-variable names, so no credential is deployed for it either.
set -euo pipefail

SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
AIRFLOW_HOME="${AIRFLOW_HOME:-/home/ran/airflow}"
AIRFLOW_DIR="${AIRFLOW_DIR:-/home/ran/pycode/airflow}"
DEST="$AIRFLOW_HOME/e2e_etl"
DAGS_DIR="$AIRFLOW_HOME/dags"
DBT_VENV="${DBT_VENV:-$DEST/.venv-dbt}"
DBT_REQUIREMENTS="$SRC/dbt/requirements.txt"
DBT_INDEX_URL="${DBT_INDEX_URL:-}"

MYSQL_CONTAINER="${MYSQL_CONTAINER:-mysql8-db-1}"
MYSQL_ROOT_PASSWORD="${MYSQL_ROOT_PASSWORD:-rootadmin}"
PG_CONTAINER="${PG_CONTAINER:-pg16-db-1}"
SR_CONTAINER="${SR_CONTAINER:-starrocks}"
DORIS_CONTAINER="${DORIS_CONTAINER:-doris-fe}"
HIVE_CONTAINER="${HIVE_CONTAINER:-hive-hiveserver2}"
CH_CONTAINER="${CLICKHOUSE_CONTAINER:-clickhouse}"
# Built last so an unavailable image or mirror cannot block the existing hops.
# The DAG reads FLINK_IMAGE from the Airflow environment too; export it there
# when overriding this tag.
FLINK_IMAGE="${FLINK_IMAGE:-metaxisdata-e2e-flink:3.7.0-2.2}"

airflow() { (cd "$AIRFLOW_DIR" && uv run airflow "$@"); }

# mssql_password prints the local SQL Server password, or nothing.
#
# install.sh runs outside a task, so unlike a DAG task it can read the Airflow
# connection itself; MSSQL_SA_PASSWORD wins when it is set, so a deployment that
# already exports the credential needs nothing else.
mssql_password() {
  if [ -n "${MSSQL_SA_PASSWORD:-}" ]; then
    printf '%s' "$MSSQL_SA_PASSWORD"
    return
  fi
  airflow connections get mssql_e2e -o json 2>/dev/null |
    python3 -c 'import json,sys
try:
    found = json.load(sys.stdin)
    if isinstance(found, list):
        found = found[0] if found else {}
    print(found.get("password") or "", end="")
except Exception:
    pass' 2>/dev/null || true
}

# clickhouse_password prints the local ClickHouse password, or nothing.
#
# Same two sources as mssql_password, in the same order: CLICKHOUSE_PASSWORD wins
# when it is set, and an existing clickhouse_e2e connection supplies it otherwise.
clickhouse_password() {
  if [ -n "${CLICKHOUSE_PASSWORD:-}" ]; then
    printf '%s' "$CLICKHOUSE_PASSWORD"
    return
  fi
  airflow connections get clickhouse_e2e -o json 2>/dev/null |
    python3 -c 'import json,sys
try:
    found = json.load(sys.stdin)
    if isinstance(found, list):
        found = found[0] if found else {}
    print(found.get("password") or "", end="")
except Exception:
    pass' 2>/dev/null || true
}

bootstrap() {
  echo "== bootstrap PostgreSQL database e2e"
  docker exec "$PG_CONTAINER" psql -U postgres -tAc \
    "select 1 from pg_database where datname='e2e'" | grep -q 1 || \
    docker exec "$PG_CONTAINER" psql -U postgres -c "CREATE DATABASE e2e OWNER dev;"
  docker exec "$PG_CONTAINER" psql -U postgres -d e2e -c \
    "CREATE SCHEMA IF NOT EXISTS e2e_ods AUTHORIZATION dev;
     CREATE SCHEMA IF NOT EXISTS e2e_dwd AUTHORIZATION dev;
     CREATE SCHEMA IF NOT EXISTS e2e_ads AUTHORIZATION dev;"

  echo "== bootstrap MySQL e2e_ods"
  docker exec -i "$MYSQL_CONTAINER" mysql -uroot -p"$MYSQL_ROOT_PASSWORD" < "$SRC/mysql/10_schema.sql"
  docker exec -i "$MYSQL_CONTAINER" mysql -uroot -p"$MYSQL_ROOT_PASSWORD" < "$SRC/mysql/20_seed.sql"
  docker exec -i "$MYSQL_CONTAINER" mysql -uroot -p"$MYSQL_ROOT_PASSWORD" < "$SRC/mysql/90_views.sql"
  docker exec "$MYSQL_CONTAINER" mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e \
    "select 'customers', count(*) from e2e_ods.customers union all select 'orders', count(*) from e2e_ods.orders;"

  echo "== bootstrap StarRocks e2e_ods/e2e_ads (empty tables)"
  docker exec -i "$SR_CONTAINER" mysql -uroot -h127.0.0.1 -P9030 < "$SRC/starrocks/10_ods_ddl.sql"
  docker exec -i "$SR_CONTAINER" mysql -uroot -h127.0.0.1 -P9030 < "$SRC/starrocks/20_ads_ddl.sql"

  echo "== bootstrap Doris e2e_ods/e2e_ads (landing tables + the analyzer layer)"
  docker exec -i "$DORIS_CONTAINER" mysql -uroot -h127.0.0.1 -P9030 < "$SRC/doris/10_ods_ddl.sql"
  docker exec -i "$DORIS_CONTAINER" mysql -uroot -h127.0.0.1 -P9030 < "$SRC/doris/20_ads_ddl.sql"

  # Only the databases: e2e_09 creates the objects, and a Hive hop is a file drop, so
  # there is nothing to pre-load. The databases are created here so the instance has
  # something to answer a full sync with before the first chain run.
  echo "== bootstrap Hive e2e_ods/e2e_dwd/e2e_ads (empty databases)"
  HIVE_CONTAINER="$HIVE_CONTAINER" "$SRC/tools/hive_beeline.sh" "$SRC/hive/00_bootstrap.sql"

  echo "== bootstrap MSSQL database e2e (empty schemas)"
  if [ -z "$MSSQL_PASSWORD" ]; then
    echo "   skipped: no SQL Server password (set MSSQL_SA_PASSWORD, or create the mssql_e2e connection)"
  else
    MSSQL_SA_PASSWORD="$MSSQL_PASSWORD" "$SRC/tools/mssql_sqlcmd.sh" "$SRC/mssql/00_bootstrap.sql" >/dev/null
    echo "   the e2e database and its three schemas are there; 10_ods_ddl creates the tables"
  fi

  # Only the databases: e2e_10 creates the objects. 00_bootstrap drops and
  # recreates them so a bootstrap always starts from an empty ClickHouse; the DAG
  # runs the same script as its first task.
  echo "== bootstrap ClickHouse e2e_ods/e2e_dwd/e2e_ads (empty databases)"
  if [ -z "$CLICKHOUSE_PASSWORD" ]; then
    echo "   skipped: no ClickHouse password (set CLICKHOUSE_PASSWORD, or create the clickhouse_e2e connection)"
  else
    CLICKHOUSE_CONTAINER="$CH_CONTAINER" CLICKHOUSE_PASSWORD="$CLICKHOUSE_PASSWORD" \
      "$SRC/tools/clickhouse_client.sh" "$SRC/clickhouse/00_bootstrap.sql" >/dev/null
    echo "   the three databases are there; 10_ods_ddl creates the objects"
  fi
}

# mssql_connection ensures the Airflow connection the sqlcmd wrapper falls back to
# exists, so a DAG task does not have to depend on the environment the scheduler was
# started from. An existing connection is left alone: it may point elsewhere on purpose.
mssql_connection() {
  [ -n "$MSSQL_PASSWORD" ] || return 0
  if airflow connections get mssql_e2e >/dev/null 2>&1; then
    echo "   the mssql_e2e connection already exists; left as it is"
    return 0
  fi
  airflow connections add mssql_e2e \
    --conn-type generic --conn-host 127.0.0.1 --conn-port 1433 --conn-login sa \
    --conn-password "$MSSQL_PASSWORD" --conn-description "local MSSQL container (e2e_etl)" >/dev/null
  echo "   added the mssql_e2e connection"
}

# clickhouse_connection ensures the Airflow connection the DAGs render their
# credential from exists. An existing connection is left alone: it may point
# elsewhere on purpose, and install.sh reads its password back for the job copies.
clickhouse_connection() {
  [ -n "$CLICKHOUSE_PASSWORD" ] || return 0
  if airflow connections get clickhouse_e2e >/dev/null 2>&1; then
    echo "   the clickhouse_e2e connection already exists; left as it is"
    return 0
  fi
  airflow connections add clickhouse_e2e \
    --conn-type generic --conn-host 127.0.0.1 --conn-port 9000 --conn-login default \
    --conn-password "$CLICKHOUSE_PASSWORD" --conn-description "local ClickHouse container (e2e_etl)" >/dev/null
  echo "   added the clickhouse_e2e connection"
}

# mssql_job_passwords fills the SQL Server password into the deployed DataX jobs.
# DataX reads its configuration from a file and cannot read a variable, and the
# committed copies must stay credential-free, so the deploy makes that substitution.
mssql_job_passwords() {
  [ -n "$MSSQL_PASSWORD" ] || return 0
  python3 - "$DEST/datax" "$MSSQL_PASSWORD" <<'PY'
import json
import pathlib
import sys

root, password = pathlib.Path(sys.argv[1]), sys.argv[2]
filled = []
for job in sorted(root.glob("*/[!_]*.json")):
    config = json.loads(job.read_text())
    touched = False
    for content in config.get("job", {}).get("content", []):
        for side in ("reader", "writer"):
            plugin = content.get(side, {})
            if plugin.get("name") in ("sqlserverreader", "sqlserverwriter"):
                plugin.setdefault("parameter", {})["password"] = password
                touched = True
    if touched:
        job.write_text(json.dumps(config, indent=2) + "\n")
        filled.append(f"{job.parent.name}/{job.name}")
print(f"   filled the SQL Server password into {len(filled)} deployed jobs: {', '.join(filled)}")
PY
}

# clickhouse_job_passwords fills the ClickHouse password into the deployed DataX
# jobs. Like the SQL Server writer, clickhousewriter reads its credential from the
# job file and the committed copies carry none, so the deploy makes that
# substitution. The reader is filled too, for a build whose clickhousereader works.
clickhouse_job_passwords() {
  [ -n "$CLICKHOUSE_PASSWORD" ] || return 0
  python3 - "$DEST/datax" "$CLICKHOUSE_PASSWORD" <<'PY'
import json
import pathlib
import sys

root, password = pathlib.Path(sys.argv[1]), sys.argv[2]
filled = []
for job in sorted(root.glob("*/[!_]*.json")):
    config = json.loads(job.read_text())
    touched = False
    for content in config.get("job", {}).get("content", []):
        for side in ("reader", "writer"):
            plugin = content.get(side, {})
            if plugin.get("name") in ("clickhousereader", "clickhousewriter"):
                plugin.setdefault("parameter", {})["password"] = password
                touched = True
    if touched:
        job.write_text(json.dumps(config, indent=2) + "\n")
        filled.append(f"{job.parent.name}/{job.name}")
print(f"   filled the ClickHouse password into {len(filled)} deployed jobs: {', '.join(filled)}")
PY
}

# dbt_venv installs the pinned dbt CLI and its OpenLineage wrapper into a
# virtualenv the DAG can call. dbt brings its own dependency tree, so it lives
# beside the fixture rather than in the Airflow environment.
dbt_venv() {
  echo "== dbt virtualenv at $DBT_VENV"
  if [ ! -x "$DBT_VENV/bin/dbt-ol" ] || [ ! -x "$DBT_VENV/bin/dbt" ]; then
    rm -rf "$DBT_VENV"
    uv venv --python 3.12 "$DBT_VENV" >/dev/null
  fi
  if [ -n "$DBT_INDEX_URL" ]; then
    uv pip install --python "$DBT_VENV/bin/python" --index-url "$DBT_INDEX_URL" -q -r "$DBT_REQUIREMENTS"
  else
    uv pip install --python "$DBT_VENV/bin/python" -q -r "$DBT_REQUIREMENTS"
  fi
  # Import the packages instead of running `dbt --version`: the version command
  # does its own PyPI lookup, which is not the network the deploy needs.
  "$DBT_VENV/bin/python" -c 'import dbt.version, openlineage.dbt' >/dev/null
  echo "   dbt CLI and openlineage-dbt installed"
}

# flink_image builds the Flink CDC fixture image (Flink 2.2.0 + Flink CDC 3.7.0)
# last, after the credentials and optional bootstrap work. The image is large and
# the build takes a few minutes, so an existing one is reused; FLINK_REBUILD=1
# forces a rebuild, FLINK_CDC_URL overrides the Flink CDC distribution mirror,
# and MAVEN_REPO overrides Maven Central for the connector jars.
flink_image() {
  echo "== Flink CDC image $FLINK_IMAGE"
  if [ "${FLINK_REBUILD:-0}" != "1" ] && docker image inspect "$FLINK_IMAGE" >/dev/null 2>&1; then
    echo "   the image already exists; set FLINK_REBUILD=1 to rebuild"
    return 0
  fi
  local build_args=()
  if [ -n "${FLINK_CDC_URL:-}" ]; then
    build_args+=(--build-arg "FLINK_CDC_URL=$FLINK_CDC_URL")
  fi
  if [ -n "${MAVEN_REPO:-}" ]; then
    build_args+=(--build-arg "MAVEN_REPO=$MAVEN_REPO")
  fi
  docker build -t "$FLINK_IMAGE" "${build_args[@]}" "$SRC/flink"
  echo "   built $FLINK_IMAGE"
}

MSSQL_PASSWORD="$(mssql_password)"
CLICKHOUSE_PASSWORD="$(clickhouse_password)"

echo "== regenerate DataX job configs"
python3 "$SRC/tools/gen_datax_jobs.py" >/dev/null

echo "== deploy fixtures to $DEST"
mkdir -p "$DEST"
for d in mysql pg starrocks mssql doris hive clickhouse datax tools dbt flink; do
  mkdir -p "$DEST/$d"
  cp -r "$SRC/$d/." "$DEST/$d/"
done

echo "== deploy DAGs to $DAGS_DIR"
mkdir -p "$DAGS_DIR"
cp "$SRC"/dags/e2e_*.py "$DAGS_DIR/"
cp "$SRC/verify_chain.sql" "$DEST/"

echo "== dbt environment"
dbt_venv

echo "== MSSQL credentials"
mssql_connection
mssql_job_passwords

echo "== ClickHouse credentials"
clickhouse_connection
clickhouse_job_passwords

if [[ "${1:-}" == "--bootstrap" ]]; then
  bootstrap
fi

flink_image

cat <<EOF

Deployed.
  fixtures : $DEST
  DAGs     : $DAGS_DIR/e2e_*.py
  Flink    : $FLINK_IMAGE (built last; FLINK_REBUILD=1 rebuilds it)

Run order (all DAGs are manual, schedule=None):
  1) e2e_01_mysql_to_pg   MySQL e2e_ods -> PG e2e.e2e_ods
  2) e2e_02_pg_transform  PG e2e_ods -> e2e_dwd -> e2e_ads
  3) e2e_03_pg_to_sr      PG e2e_dwd/e2e_ads -> StarRocks e2e_ods
  4) e2e_04_sr_transform  StarRocks e2e_ads views + materialized view
  5) e2e_05_pg_to_mssql   PG e2e_dwd/e2e_ads -> MSSQL e2e_ods, then the MSSQL layer
  6) e2e_06_mssql_to_sr   MSSQL e2e_ads.v_kpi_daily -> StarRocks
  7) e2e_07_pg_to_doris   PG e2e_dwd/e2e_ads -> Doris e2e_ods
  8) e2e_08_doris_transform  the Doris e2e_ads layer, then Doris e2e_ads.v_doris_kpi_daily -> StarRocks
  9) e2e_09_pg_to_hive    PG e2e_dwd/e2e_ads -> a CSV, LOAD DATA into Hive, then the HiveQL layer
 10) e2e_10_pg_to_clickhouse  PG e2e_dwd/e2e_ads -> ClickHouse e2e_ods, then the ClickHouse layer
 11) e2e_11_dbt_pg       PG e2e_ods -> dbt e2e_dbt (views, tables, incremental fact, tests)
 12) e2e_12_flink_cdc    MySQL e2e_ods -> Flink CDC -> StarRocks e2e_flink (8 tables),
                         then Flink SQL -> PG e2e.e2e_flink.customers
                         (independent branch over MySQL; needs the Flink image above and port 8081 free;
                         its final all_done task stops and removes the container)

Trigger with:
  cd $AIRFLOW_DIR && uv run airflow dags trigger e2e_01_mysql_to_pg
EOF
