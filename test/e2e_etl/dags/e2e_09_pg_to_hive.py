"""e2e step 9/9 — PostgreSQL e2e_dwd/e2e_ads -> Hive, and the Hive layer over it.

Hive is the sixth engine of this chain and the only one no DataX job reaches: DataX
ships no Hive reader and no Hive writer, and HiveServer2 speaks the Hive Thrift
protocol rather than a SQL wire protocol a rdbms plugin could drive. The hop into it is
therefore a file drop -- tools/hive_pg_export.sh writes the two serving tables as CSV,
and 15_land.sql loads them with LOAD DATA -- and every step that changes rows runs
through tools/hive_beeline.sh inside the HiveServer2 container.

Like the MSSQL hop, beeline reports nothing to OpenLineage: no event, no SQL facet. What
this hop contributes to the lineage is the objects themselves. The definition analyzer
reads the views after a schema sync stores them, which is why the views here are the
interesting part, and tools/trigger_manual_sql.py attaches the statements no view body
can hold -- the landing load, the serving insert and the multi-insert.
"""

from __future__ import annotations

import logging
import os
from datetime import datetime
from pathlib import Path

from airflow import DAG
from airflow.operators.bash import BashOperator

E2E_ROOT = Path(os.environ.get("E2E_ROOT", "/home/ran/airflow/e2e_etl"))
HIVE_BEELINE = E2E_ROOT / "tools" / "hive_beeline.sh"
HIVE_DIR = E2E_ROOT / "hive"

# The objects the hop creates, in the order a reader wants them: the landing tables,
# then the layer, then the serving objects. Counted one statement at a time because a
# UNION ALL over all twelve runs out of Tez counters on this deployment.
HIVE_OBJECTS = [
    "e2e_ods.dwd_customer_360",
    "e2e_ods.ads_daily_sales",
    "e2e_ods.event_props",
    "e2e_dwd.dwd_customer_360",
    "e2e_dwd.dwd_event_fact",
    "e2e_dwd.v_customer_value",
    "e2e_dwd.v_channel_revenue",
    "e2e_dwd.v_event_props",
    "e2e_dwd.v_event_fact_rollup",
    "e2e_dwd.v_customer_segment_rollup",
    "e2e_dwd.v_sales_union",
    "e2e_dwd.v_customer_pipeline",
    "e2e_ads.v_hive_kpi_daily",
    "e2e_ads.v_hive_segment",
    "e2e_ads.ads_kpi_daily",
    "e2e_ads.ads_event_daily",
    "e2e_ads.ads_event_tag",
]

log = logging.getLogger(__name__)


def hive_sql(name: str, task_id: str) -> BashOperator:
    # Every fixture script qualifies its objects, so the session's database never decides
    # what a name means and the tool can stay on Hive's `default`.
    return BashOperator(
        task_id=task_id,
        bash_command=f"set -euo pipefail; {HIVE_BEELINE} {HIVE_DIR}/{name}",
    )


with DAG(
    dag_id="e2e_09_pg_to_hive",
    description="PostgreSQL e2e_dwd/e2e_ads -> Hive e2e_ods, then the HiveQL layer over it",
    start_date=datetime(2026, 1, 1),
    schedule=None,
    catchup=False,
    is_paused_upon_creation=False,
    max_active_runs=1,
    tags=["e2e", "lineage", "hive", "postgres"],
) as dag:
    # The export runs before the tables exist: it only writes files, and 15_land.sql is
    # what hands them to Hive.
    # A `bash_command` whose text ends with `.sh` is read as a template *file* rather than
    # a command, so the tool is invoked through bash with its path quoted: the value then
    # ends with a quote, and the task log names the script it ran.
    export_pg_tables = BashOperator(
        task_id="export_pg_serving_tables",
        bash_command=f'set -euo pipefail; bash "{E2E_ROOT}/tools/hive_pg_export.sh"',
    )

    databases = hive_sql("00_bootstrap.sql", "hive_databases")
    ods_ddl = hive_sql("10_ods_ddl.sql", "hive_ods_ddl")
    land = hive_sql("15_land.sql", "hive_land")
    dwd_ddl = hive_sql("20_dwd_ddl.sql", "hive_dwd_ddl")
    dwd_load = hive_sql("30_dwd_load.sql", "hive_dwd_load")
    dwd_views = hive_sql("40_dwd_views.sql", "hive_dwd_views")
    ads_views = hive_sql("50_ads_views.sql", "hive_ads_views")
    ads_load = hive_sql("60_ads_load.sql", "hive_ads_load")

    rows = "\n".join(
        f'printf \'%-34s \' "{name}"; {HIVE_BEELINE} -q "select count(*) from {name};" | tail -1'
        for name in HIVE_OBJECTS
    )
    verify = BashOperator(
        task_id="verify_counts",
        bash_command=f"""
set -euo pipefail
echo "--- PostgreSQL e2e_dwd/e2e_ads"
PGPASSWORD=dev psql -h localhost -U dev -d e2e -t -A -c "
  select 'e2e_dwd.dwd_customer_360', count(*) from e2e_dwd.dwd_customer_360
  union all select 'e2e_ads.ads_daily_sales', count(*) from e2e_ads.ads_daily_sales"
echo "--- Hive e2e_ods/e2e_dwd/e2e_ads"
{rows}
""",
    )

    export_pg_tables >> databases >> ods_ddl >> land >> dwd_ddl >> dwd_load
    dwd_load >> dwd_views >> ads_views >> ads_load >> verify
