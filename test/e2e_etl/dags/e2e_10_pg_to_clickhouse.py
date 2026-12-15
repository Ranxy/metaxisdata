"""e2e step 10/10 — PostgreSQL e2e_dwd/e2e_ads -> ClickHouse, and the ClickHouse layer over it.

ClickHouse is the seventh engine of this chain and the end of it: this DataX build's
``clickhousereader`` is missing its LocalStrings resource bundle and fails before
reading a row, so no outbound hop leaves ClickHouse.

Two ports matter. The instance ``clickhouse-dev-1`` is registered on the native
transport (127.0.0.1:9000), while DataX's ``clickhousewriter`` speaks only HTTP and
addresses the same server at 127.0.0.1:8123; the OpenLineage event therefore names
``clickhouse://127.0.0.1:8123``, and the server's resolver treats the two ports as
the same ClickHouse server. The provider ships no plugin for ``clickhousewriter``,
so tools/datax_lineage_clickhouse.py names the landing table and the copy's columns.

Everything below the landing tables is ClickHouse SQL this DAG runs through
tools/clickhouse_client.sh. The views, materialized views and the refreshable
materialized view contribute through their definitions, read after a schema sync.
The task order is the dependency order: the materialized views are created before
the DataX load so they capture its rows; the refreshable MV is created after it so
its initial refresh reads the loaded tables; the two gap fixtures go last.
"""

from __future__ import annotations

import logging
import os
import sys
from datetime import datetime
from pathlib import Path

from airflow import DAG
from airflow.operators.bash import BashOperator
from airflow_provider_datax_openlineage.operators.datax import DataXOperator

E2E_ROOT = Path(os.environ.get("E2E_ROOT", "/home/ran/airflow/e2e_etl"))
DATAX_HOME = os.environ.get("DATAX_HOME", "/home/ran/source/datax")
OL_URL = os.environ.get("OPENLINEAGE_URL", "http://localhost:8083")
CLICKHOUSE_CLIENT = E2E_ROOT / "tools" / "clickhouse_client.sh"
CLICKHOUSE_DIR = E2E_ROOT / "clickhouse"

# The credential the SQL tasks run clickhouse-client with. It is templated from the
# connection because a task cannot read the metadata database itself: Airflow points
# a task's AIRFLOW__DATABASE__SQL_ALCHEMY_CONN at a non-url on purpose, so a hook or
# the CLI inside the task fails, and the task runner is what has to render the
# connection in.
#
# PATH travels with it because a BashOperator's `env` replaces the task's environment
# rather than extending it (the standard provider passes `env if env else os.environ`),
# and psql/the wrapper resolve their own executables through PATH.
CLICKHOUSE_ENV = {
    "PATH": os.environ.get("PATH", "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"),
    "HOME": os.environ.get("HOME", "/home/ran"),
    "CLICKHOUSE_PASSWORD": "{{ conn.clickhouse_e2e.password }}",
}

# The provider ships no plugin for clickhousewriter, and a hop it cannot name is a
# hop that emits no datasets at all. The fixture supplies the plugin; it is deployed
# beside the fixtures rather than installed.
sys.path.insert(0, str(E2E_ROOT / "tools"))
from datax_lineage_clickhouse import ClickhouseLineagePlugin  # noqa: E402

JOB_DIR = E2E_ROOT / "datax" / "pg_to_clickhouse"
TABLES = sorted(p.stem for p in JOB_DIR.glob("*.json"))

# The views verify_counts walks one at a time. v_customer_by_segment is left out on
# purpose: it is parameterized, so querying it without the call syntax has no
# columns. v_customer_gold is the caller that reads it with `segment = 'gold'`.
CH_VIEWS = [
    "e2e_dwd.v_customer_value",
    "e2e_dwd.v_customer_columns",
    "e2e_dwd.v_customer_star",
    "e2e_dwd.v_customer_gold",
    "e2e_dwd.v_event_props",
    "e2e_dwd.v_event_summary",
    "e2e_dwd.v_event_rollup",
    "e2e_dwd.v_sales_prewhere",
    "e2e_dwd.v_sales_union",
    "e2e_dwd.v_customer_qualified",
    "e2e_ads.v_region_revenue",
    "e2e_ads.v_customer_tier",
    "e2e_ads.v_clickhouse_kpi_daily",
    "e2e_ads.v_daily_refresh",
    "e2e_ads.v_customer_value_high",
    "e2e_ads.v_gap_apply",
    "e2e_ads.v_gap_replace",
]

log = logging.getLogger(__name__)
log.info("e2e_10: found %d DataX jobs in %s", len(TABLES), JOB_DIR)


def apply_sql(name: str, task_id: str) -> BashOperator:
    # Every fixture script qualifies its objects, so the client's default database
    # never decides what a name means.
    return BashOperator(
        task_id=task_id,
        env=CLICKHOUSE_ENV,
        bash_command=f"set -euo pipefail; {CLICKHOUSE_CLIENT} {CLICKHOUSE_DIR}/{name}",
    )


with DAG(
    dag_id="e2e_10_pg_to_clickhouse",
    description="PostgreSQL e2e_dwd/e2e_ads -> ClickHouse e2e_ods, then the ClickHouse layer over it",
    start_date=datetime(2026, 1, 1),
    schedule=None,
    catchup=False,
    is_paused_upon_creation=False,
    max_active_runs=1,
    tags=["e2e", "lineage", "clickhouse", "postgres", "datax"],
) as dag:
    bootstrap = apply_sql("00_bootstrap.sql", "clickhouse_bootstrap")
    ods_ddl = apply_sql("10_ods_ddl.sql", "clickhouse_ods_ddl")
    # The MVs are created before the copy so they capture the rows DataX inserts.
    mv_ddl = apply_sql("20_mv_ddl.sql", "clickhouse_mv_ddl")

    sync_tasks = []
    for table in TABLES:
        sync_tasks.append(
            DataXOperator(
                task_id=f"sync_{table}",
                job_config=str(JOB_DIR / f"{table}.json"),
                datax_home=DATAX_HOME,
                datax_python=os.environ.get("DATAX_PYTHON", "python"),
                openlineage_url=OL_URL,
                extra_lineage_plugins=[ClickhouseLineagePlugin()],
            )
        )

    dwd_views = apply_sql("30_dwd_views.sql", "clickhouse_dwd_views")
    ads_views = apply_sql("40_ads_views.sql", "clickhouse_ads_views")
    # The refreshable MV is created after the load, and its initial refresh is
    # asynchronous: wait for the target to carry its three rows before verifying.
    refresh_mv = apply_sql("50_refresh_mv.sql", "clickhouse_refresh_mv")
    wait_refresh = BashOperator(
        task_id="wait_refresh",
        env=CLICKHOUSE_ENV,
        bash_command=f"""
set -euo pipefail
count=""
for attempt in $(seq 1 60); do
  count="$({CLICKHOUSE_CLIENT} -q "select count() from e2e_ads.ads_daily_refresh" 2>/dev/null | tail -1 || true)"
  if [ "$count" = "3" ]; then
    echo "ads_daily_refresh has 3 rows after ${{attempt}} attempt(s)"
    exit 0
  fi
  sleep 2
done
echo "timed out waiting for e2e_ads.ads_daily_refresh: last count '${{count}}', expected 3" >&2
exit 1
""",
    )
    gap_fixtures = apply_sql("60_gap_fixtures.sql", "clickhouse_gap_fixtures")

    view_rows = "\n".join(
        f'printf \'%-36s \' "{name}"; {CLICKHOUSE_CLIENT} -q "select count() from {name};"'
        for name in CH_VIEWS
    )
    verify = BashOperator(
        task_id="verify_counts",
        env=CLICKHOUSE_ENV,
        bash_command=f"""
set -euo pipefail
echo "--- PostgreSQL e2e_dwd/e2e_ads"
PGPASSWORD=dev psql -h localhost -U dev -d e2e -t -A -c "
  select 'dwd_customer_360', count(*)::text from e2e_dwd.dwd_customer_360
  union all select 'sum(lifetime_net)', sum(lifetime_net)::text from e2e_dwd.dwd_customer_360
  union all select 'sum(lifetime_gross)', sum(lifetime_gross)::text from e2e_dwd.dwd_customer_360
  union all select 'ads_daily_sales', count(*)::text from e2e_ads.ads_daily_sales
  union all select 'sum(net_line_amount)', sum(net_line_amount)::text from e2e_ads.ads_daily_sales
  union all select 'sum(order_count)', sum(order_count)::text from e2e_ads.ads_daily_sales
  union all select 'sum(gross_amount)', sum(gross_amount)::text from e2e_ads.ads_daily_sales"
echo "--- ClickHouse e2e_ods landing tables"
{CLICKHOUSE_CLIENT} -q "
  select 'dwd_customer_360', toString(count()) from e2e_ods.dwd_customer_360
  union all select 'sum(lifetime_net)', toString(sum(lifetime_net)) from e2e_ods.dwd_customer_360
  union all select 'sum(lifetime_gross)', toString(sum(lifetime_gross)) from e2e_ods.dwd_customer_360
  union all select 'ads_daily_sales', toString(count()) from e2e_ods.ads_daily_sales
  union all select 'sum(net_line_amount)', toString(sum(net_line_amount)) from e2e_ods.ads_daily_sales
  union all select 'sum(order_count)', toString(sum(order_count)) from e2e_ods.ads_daily_sales
  union all select 'sum(gross_amount)', toString(sum(gross_amount)) from e2e_ods.ads_daily_sales"
echo "--- ClickHouse materialized view targets"
{CLICKHOUSE_CLIENT} -q "
  select 'ads_region_revenue', toString(count()) from e2e_ads.ads_region_revenue
  union all select 'mv_customer_tier', toString(count()) from e2e_ads.mv_customer_tier
  union all select 'ads_daily_refresh', toString(count()) from e2e_ads.ads_daily_refresh"
echo "--- ClickHouse views"
{view_rows}
""",
    )

    bootstrap >> ods_ddl >> mv_ddl >> sync_tasks >> dwd_views >> ads_views
    ads_views >> refresh_mv >> wait_refresh >> gap_fixtures >> verify
