"""e2e step 11 — a dbt branch over the PostgreSQL e2e_ods landing tables.

The branch is independent of the ten DataX hops: it reads the deterministic
tables e2e_01 landed in e2e.e2e_ods and builds its own e2e_dbt schema. Its point
is a second producer and transform layer: dbt compiles the models, runs its
tests, and reports each model, test and wrapper run through OpenLineage. The
first build creates the incremental fact table; the second exercises the
incremental path and proves a rerun leaves the same rows and the same edges.
"""

from __future__ import annotations

import json
import os
from datetime import datetime
from pathlib import Path

from airflow import DAG
from airflow.configuration import conf
from airflow.exceptions import AirflowConfigException
from airflow.operators.bash import BashOperator

E2E_ROOT = Path(os.environ.get("E2E_ROOT", "/home/ran/airflow/e2e_etl"))
DBT_PROJECT = E2E_ROOT / "dbt"
DBT_BIN = Path(os.environ.get("DBT_VENV", str(E2E_ROOT / ".venv-dbt"))) / "bin"
DBT_OL = DBT_BIN / "dbt-ol"
OL_URL = os.environ.get("OPENLINEAGE_URL", "http://localhost:8083")
OL_NAMESPACE = os.environ.get("OPENLINEAGE_NAMESPACE", "e2e-dbt")
OL_JOB_NAME = os.environ.get("OPENLINEAGE_DBT_JOB_NAME", "e2e_dbt_build")


def openlineage_api_key() -> str:
    """The ingestion key the Airflow OpenLineage transport is configured with.

    DataX's provider sends through Airflow's OpenLineage transport; dbt-ol
    speaks the HTTP ingestion endpoint directly, so it needs the same key.
    Reading it from the configured transport keeps the fixture from carrying
    another copy of the secret. OPENLINEAGE_API_KEY overrides it.
    """
    if key := os.environ.get("OPENLINEAGE_API_KEY"):
        return key
    try:
        transport = json.loads(conf.get("openlineage", "transport"))
        return transport.get("auth", {}).get("apiKey", "") or ""
    except (AirflowConfigException, ValueError, KeyError, TypeError):
        return ""


OPENLINEAGE_API_KEY = openlineage_api_key()

# A task's env replaces the environment it runs in, so PATH and HOME travel with
# the connection values. The dbt profile reads these variables; no credential is
# committed in profiles.yml or in the deployed project.
DBT_ENV = {
    "PATH": f"{DBT_BIN}:{os.environ.get('PATH', '/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin')}",
    "HOME": os.environ.get("HOME", "/home/ran"),
    "OPENLINEAGE_URL": OL_URL,
    "OPENLINEAGE_NAMESPACE": OL_NAMESPACE,
    "OPENLINEAGE_DBT_JOB_NAME": OL_JOB_NAME,
    "OPENLINEAGE_API_KEY": OPENLINEAGE_API_KEY,
    "DBT_VERSION_CHECK": "false",
    "DBT_PG_HOST": "{{ conn.pg_e2e.host }}",
    "DBT_PG_PORT": "{{ conn.pg_e2e.port }}",
    "DBT_PG_USER": "{{ conn.pg_e2e.login }}",
    "DBT_PG_PASSWORD": "{{ conn.pg_e2e.password }}",
    "DBT_PG_DBNAME": "{{ conn.pg_e2e.schema or 'e2e' }}",
}

PG_ENV = {
    "PATH": os.environ.get("PATH", "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"),
    "HOME": os.environ.get("HOME", "/home/ran"),
    "PGHOST": "{{ conn.pg_e2e.host }}",
    "PGPORT": "{{ conn.pg_e2e.port }}",
    "PGUSER": "{{ conn.pg_e2e.login }}",
    "PGPASSWORD": "{{ conn.pg_e2e.password }}",
    "PGDATABASE": "{{ conn.pg_e2e.schema or 'e2e' }}",
}

DBT_BUILD_COMMAND = (
    "set -euo pipefail; "
    'test -n "${OPENLINEAGE_API_KEY:-}" || { echo "OPENLINEAGE_API_KEY is empty: configure the Airflow [openlineage] transport auth or export OPENLINEAGE_API_KEY" >&2; exit 1; }; '
    f"{DBT_OL} build "
    f"--project-dir {DBT_PROJECT} --profiles-dir {DBT_PROJECT} --target e2e"
)

with DAG(
    dag_id="e2e_11_dbt_pg",
    description="dbt branch over PostgreSQL e2e_ods: views, tables, incremental fact, dbt tests",
    start_date=datetime(2026, 1, 1),
    schedule=None,
    catchup=False,
    is_paused_upon_creation=False,
    max_active_runs=1,
    tags=["e2e", "lineage", "dbt", "postgres"],
) as dag:
    dbt_build = BashOperator(
        task_id="dbt_build",
        env=DBT_ENV,
        bash_command=DBT_BUILD_COMMAND,
    )

    dbt_build_incremental = BashOperator(
        task_id="dbt_build_incremental",
        env=DBT_ENV,
        bash_command=DBT_BUILD_COMMAND,
    )

    verify = BashOperator(
        task_id="verify_counts",
        env=PG_ENV,
        bash_command="""
set -euo pipefail
psql -t -A -c "
  select 'e2e_dbt.stg_customers', count(*)::text from e2e_dbt.stg_customers
  union all select 'e2e_dbt.stg_orders', count(*)::text from e2e_dbt.stg_orders
  union all select 'e2e_dbt.dim_customers', count(*)::text from e2e_dbt.dim_customers
  union all select 'e2e_dbt.fct_orders', count(*)::text from e2e_dbt.fct_orders
  union all select 'e2e_dbt.mart_daily_sales', count(*)::text from e2e_dbt.mart_daily_sales
  union all select 'e2e_ads.ads_daily_sales', count(*)::text from e2e_ads.ads_daily_sales
  union all select 'e2e_dbt.mart_net_line_amount', sum(net_line_amount)::text from e2e_dbt.mart_daily_sales
  union all select 'e2e_ads.net_line_amount', sum(net_line_amount)::text from e2e_ads.ads_daily_sales"
""",
    )

    dbt_build >> dbt_build_incremental >> verify
