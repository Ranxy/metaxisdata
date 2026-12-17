"""e2e step 12 — a Flink CDC branch over the MySQL e2e_ods tables.

Independent of the eleven DataX/dbt hops: it reads the deterministic MySQL
e2e_ods tables install.sh --bootstrap seeds and writes its own targets — StarRocks
e2e_flink (eight tables through a real Flink CDC YAML pipeline) and PostgreSQL
e2e.e2e_flink.customers (through a Flink SQL job). Two real streaming jobs run on
one Flink session cluster; both are submitted detached and cancelled once the
target row counts match MySQL. OpenLineage events come from openlineage-flink's
job status listener: the client emits START with the job's inputs/outputs and the
JobManager emits the terminal ABORT on cancel.

The fixture lives in flink/ and tools/flink_cdc_e2e.py; the Flink image is built
by install.sh. FLINK_OPENLINEAGE_URL, FLINK_IMAGE and the API key travel in the
task environment; the URL and key are read from the Airflow [openlineage]
transport the same way e2e_11_dbt_pg.py reads it, so no key is written into this
repository. A final all_done task runs the tool's down, so the container is
stopped and removed on success and on failure.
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
from airflow.task.trigger_rule import TriggerRule

E2E_ROOT = Path(os.environ.get("E2E_ROOT", "/home/ran/airflow/e2e_etl"))
TOOL = E2E_ROOT / "tools" / "flink_cdc_e2e.py"
PYTHON = os.environ.get("PYTHON", "python3")
OL_URL = os.environ.get("OPENLINEAGE_URL", "http://localhost:8083")
FLINK_IMAGE = os.environ.get("FLINK_IMAGE", "metaxisdata-e2e-flink:3.7.0-2.2")


def openlineage_api_key() -> str:
    """The ingestion key the Airflow OpenLineage transport is configured with.

    The Flink listener posts to the same ingestion endpoint, so it needs the same
    key. Reading it from the configured transport keeps the fixture from carrying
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
# the connection values. The tool needs the pg_e2e connection for psql and the
# OpenLineage credentials; the containers' MySQL/StarRocks endpoints are the
# fixture defaults and the pipeline YAML carries them as the other hops do.
FLINK_ENV = {
    "PATH": os.environ.get("PATH", "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"),
    "HOME": os.environ.get("HOME", "/home/ran"),
    "FLINK_E2E_DIR": str(E2E_ROOT / "flink"),
    "FLINK_IMAGE": FLINK_IMAGE,
    "FLINK_OPENLINEAGE_URL": OL_URL,
    "FLINK_OPENLINEAGE_API_KEY": OPENLINEAGE_API_KEY,
    "PGHOST": "{{ conn.pg_e2e.host }}",
    "PGPORT": "{{ conn.pg_e2e.port }}",
    "PGUSER": "{{ conn.pg_e2e.login }}",
    "PGPASSWORD": "{{ conn.pg_e2e.password }}",
    "PGDATABASE": "{{ conn.pg_e2e.schema or 'e2e' }}",
}

# `down` only talks to Docker and the Flink REST API. Keeping the teardown env
# free of the pg_e2e Jinja templates means a broken connection cannot stop the
# container from being removed after a failed run.
TEARDOWN_ENV = {
    "PATH": FLINK_ENV["PATH"],
    "HOME": FLINK_ENV["HOME"],
    "FLINK_E2E_DIR": FLINK_ENV["FLINK_E2E_DIR"],
}

with DAG(
    dag_id="e2e_12_flink_cdc",
    description="Flink CDC branch: MySQL e2e_ods -> StarRocks e2e_flink (8 tables) and -> PG e2e_flink.customers",
    start_date=datetime(2026, 1, 1),
    schedule=None,
    catchup=False,
    is_paused_upon_creation=False,
    max_active_runs=1,
    tags=["e2e", "lineage", "flink", "cdc"],
) as dag:
    start_flink_cluster = BashOperator(
        task_id="start_flink_cluster",
        env=FLINK_ENV,
        bash_command=f"""
set -euo pipefail
test -n "${{FLINK_OPENLINEAGE_API_KEY:-}}" || {{
  echo "OPENLINEAGE_API_KEY is empty: configure the Airflow [openlineage] transport auth or export OPENLINEAGE_API_KEY" >&2
  exit 1
}}
{PYTHON} {TOOL} up
""",
    )

    prepare_targets = BashOperator(
        task_id="prepare_targets",
        env=FLINK_ENV,
        bash_command=f"set -euo pipefail; {PYTHON} {TOOL} prepare",
    )

    flink_cdc_pipeline = BashOperator(
        task_id="flink_cdc_pipeline",
        env=FLINK_ENV,
        bash_command=f"set -euo pipefail; {PYTHON} {TOOL} cdc",
    )

    flink_sql_job = BashOperator(
        task_id="flink_sql_job",
        env=FLINK_ENV,
        bash_command=f"set -euo pipefail; {PYTHON} {TOOL} sql",
    )

    verify_counts = BashOperator(
        task_id="verify_counts",
        env=FLINK_ENV,
        bash_command=f"set -euo pipefail; {PYTHON} {TOOL} verify",
    )

    # all_done keeps the teardown running even when a task above it failed; down
    # treats an absent or already-stopped container as success.
    stop_flink_cluster = BashOperator(
        task_id="stop_flink_cluster",
        env=TEARDOWN_ENV,
        trigger_rule=TriggerRule.ALL_DONE,
        bash_command=f"set -euo pipefail; {PYTHON} {TOOL} down",
    )

    start_flink_cluster >> prepare_targets >> flink_cdc_pipeline >> flink_sql_job >> verify_counts >> stop_flink_cluster
