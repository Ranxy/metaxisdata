#!/usr/bin/env python3
"""Attach the statements no view body can hold, so the chain also covers DML.

The analyzers read three surfaces: a view's definition, a manual SQL entry, and the
application SQL a client reports. The fixture's views cover the first. A statement that
modifies rows — a leading `WITH` clause before an UPDATE or a DELETE, a `DELETE ... WHERE
EXISTS`, an `UPDATE ... OUTPUT ... INTO` — is a statement, not a definition, so it can only
be exercised through the second. This tool creates one manual SQL entry per shape, which
queues its analysis, and leaves the rows in place; re-running it updates the same entries.

The ClickHouse entries cover the DML shapes of that dialect: `INSERT ... SELECT` with no
declared column list (the target's registry columns decide the mapping), a leading `WITH`
before an `INSERT` whose declared list spells a keyword column (`date`), and the engine's
`ALTER TABLE ... UPDATE` / `ALTER TABLE ... DELETE` mutations (a lightweight `UPDATE` is
refused on a default MergeTree).

The shapes are here rather than in a SQL file because none of them is meant to run against
the databases: they describe what the analyzer should be able to read, and executing them
would change the chain's row counts.

Usage:
    python3 trigger_manual_sql.py --email admin@example.com --password …
    METAXISDATA_EMAIL=… METAXISDATA_PASSWORD=… python3 trigger_manual_sql.py

The server comes from METAXISDATA_URL (default http://localhost:8083). The credentials
are the same ones tools/trigger_sync.py takes.

Then run verify_chain.sql: sections 33-34 and the ClickHouse sections read what these
entries produced.
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import urllib.error
import urllib.request

# One entry per shape. `parent` names the instance and database the statement's
# unqualified names resolve against; `schema` is the search path the analyzer uses.
# A Hive entry names the database its target lives in and leaves `schema` empty: Hive has
# no schema below a database, and every relation the statements write is qualified anyway.
SHAPES = [
    {
        "id": "e2e-dml-with-update",
        "title": "A leading WITH clause before an UPDATE",
        "instance": "mysql-dev-1",
        "database": "e2e_ods",
        "schema": "",
        # The clause is not part of MySQL's grammar for an UPDATE, so the parser reads
        # the statement and drops it. The analyzer reads it back out of the text.
        "sql": (
            "WITH c AS (SELECT order_id, net_amount FROM orders) "
            "UPDATE orders o SET net_amount = "
            "(SELECT c.net_amount FROM c WHERE c.order_id = o.order_id) "
            "WHERE o.order_id = 1"
        ),
    },
    {
        "id": "e2e-dml-with-delete",
        "title": "A leading WITH clause before a DELETE",
        "instance": "mysql-dev-1",
        "database": "e2e_ods",
        "schema": "",
        "sql": (
            "WITH recent AS (SELECT order_id FROM orders WHERE status = 'paid') "
            "DELETE FROM order_items WHERE order_id IN (SELECT order_id FROM recent)"
        ),
    },
    {
        "id": "e2e-dml-delete-exists",
        "title": "A DELETE whose predicate is an EXISTS subquery",
        "instance": "test-pg-1",
        "database": "e2e",
        "schema": "e2e_dwd",
        # The correlated columns live in the subquery's WHERE. The IN spelling of the
        # same predicate was already read; EXISTS was not, so the statement carried no
        # edge at all.
        "sql": (
            "DELETE FROM e2e_dwd.dwd_order_fact d WHERE EXISTS "
            "(SELECT 1 FROM e2e_ods.orders o WHERE o.order_id = d.order_id)"
        ),
    },
    {
        "id": "e2e-dml-output-into",
        "title": "An UPDATE that writes its output rows into another table",
        "instance": "ms-sql-1",
        "database": "e2e",
        "schema": "e2e_dwd",
        # The rows the statement writes to kpi_audit used to be dropped: the analysis
        # reported the target's own edge and nothing into the table the rows land in.
        "sql": (
            "UPDATE e2e_dwd.fact_daily_sales SET units = units "
            "OUTPUT inserted.units INTO e2e_ads.kpi_audit (units)"
        ),
    },
    {
        "id": "e2e-dml-hive-insert",
        "title": "A Hive table written from a select",
        "instance": "hive-dev-1",
        "database": "e2e_ads",
        "schema": "",
        # The serving load of the last hop: the view's columns map onto the table's. A
        # load is a statement, and beeline reports nothing to OpenLineage, so attaching it
        # is the only way the analyzer's reading of it is covered at all.
        "sql": (
            "INSERT INTO e2e_ads.ads_kpi_daily SELECT region, net_line_amount, "
            "customer_count, region_pool, top_rank, revenue_band FROM e2e_ads.v_hive_kpi_daily"
        ),
    },
    {
        "id": "e2e-dml-hive-multi-insert",
        "title": "A Hive statement whose one FROM clause feeds two tables",
        "instance": "hive-dev-1",
        "database": "e2e_ads",
        "schema": "",
        # Hive's multi-insert: no view body holds a statement with two targets, and the
        # second write used to be dropped. Section 44 reads both.
        "sql": (
            "FROM e2e_dwd.dwd_event_fact "
            "INSERT INTO e2e_ads.ads_event_daily SELECT dt, count(*) AS events, "
            "sum(amount) AS amount GROUP BY dt "
            "INSERT INTO e2e_ads.ads_event_tag SELECT tag, tier, count(*) AS events, "
            "sum(amount) AS amount GROUP BY tag, tier"
        ),
    },
    {
        "id": "e2e-dml-hive-load",
        "title": "A Hive landing load, whose source is a file rather than a relation",
        "instance": "hive-dev-1",
        "database": "e2e_ods",
        "schema": "",
        # The hop's landing step. A file names no relation, so the model has one source for
        # it: the edge is `__file__` reading the table's whole row, the shape PostgreSQL's
        # `COPY` and MySQL's `LOAD DATA` record. Section 45 pins that edge.
        "sql": (
            "LOAD DATA LOCAL INPATH '/tmp/e2e_etl_hive/dwd_customer_360' "
            "INTO TABLE e2e_ods.dwd_customer_360"
        ),
    },
    {
        "id": "e2e-dml-clickhouse-insert",
        "title": "A ClickHouse INSERT ... SELECT with no declared column list",
        "instance": "clickhouse-dev-1",
        "database": "e2e_ads",
        "schema": "",
        # The target names no columns, so the registry's three columns (event_type,
        # total, date) map the select's outputs positionally.
        "sql": (
            "INSERT INTO e2e_ads.ads_event_totals "
            "SELECT event_type, sum(value) AS total, max(toDate(event_time)) AS date "
            "FROM e2e_ods.event_props GROUP BY event_type"
        ),
    },
    {
        "id": "e2e-dml-clickhouse-with-insert",
        "title": "A leading WITH clause before a ClickHouse INSERT",
        "instance": "clickhouse-dev-1",
        "database": "e2e_ads",
        "schema": "",
        # `date` is keyword-spelled: the declared target list has to keep it or the
        # mapping shifts by one (event_type->event_type, value->total,
        # event_time->date).
        "sql": (
            "WITH c AS (SELECT event_type, value, event_time FROM e2e_ods.event_props WHERE value > 0) "
            "INSERT INTO e2e_ads.ads_event_totals (event_type, total, date) "
            "SELECT event_type, sum(value), max(toDate(event_time)) FROM c GROUP BY event_type"
        ),
    },
    {
        "id": "e2e-dml-clickhouse-update",
        "title": "A ClickHouse ALTER TABLE ... UPDATE",
        "instance": "clickhouse-dev-1",
        "database": "e2e_ods",
        "schema": "",
        # A lightweight UPDATE is refused on a default MergeTree, so the mutation is
        # an ALTER TABLE ... UPDATE. The assignment reads and writes one column.
        "sql": (
            "ALTER TABLE e2e_ods.dwd_customer_360 UPDATE lifetime_net = lifetime_net + 1 "
            "WHERE customer_id = 1"
        ),
    },
    {
        "id": "e2e-dml-clickhouse-delete",
        "title": "A ClickHouse ALTER TABLE ... DELETE",
        "instance": "clickhouse-dev-1",
        "database": "e2e_ods",
        "schema": "",
        # DELETE names no columns; the predicate's column is the delete's source.
        "sql": "ALTER TABLE e2e_ods.event_props DELETE WHERE value < 0",
    },
]


def connect_call(url: str, service: str, method: str, payload: dict, token: str = "") -> tuple[int, object]:
    request = urllib.request.Request(
        f"{url.rstrip('/')}/metaxisdata.v1.{service}/{method}",
        data=json.dumps(payload).encode(),
        method="POST",
    )
    request.add_header("Content-Type", "application/json")
    if token:
        request.add_header("Authorization", f"Bearer {token}")
    try:
        with urllib.request.urlopen(request, timeout=120) as response:
            body = response.read().decode()
            return response.status, json.loads(body or "{}")
    except urllib.error.HTTPError as error:
        return error.code, error.read().decode()


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default=os.environ.get("METAXISDATA_URL", "http://localhost:8083"))
    parser.add_argument("--email", default=os.environ.get("METAXISDATA_EMAIL", ""))
    parser.add_argument("--password", default=os.environ.get("METAXISDATA_PASSWORD", ""))
    args = parser.parse_args()

    if not args.email or not args.password:
        print("pass --email and --password (or set METAXISDATA_EMAIL / METAXISDATA_PASSWORD)", file=sys.stderr)
        return 2

    status, body = connect_call(args.url, "AuthService", "Login", {"email": args.email, "password": args.password})
    if status != 200 or not isinstance(body, dict) or not body.get("token"):
        print(f"sign-in failed: {status} {body}", file=sys.stderr)
        return 1
    token = body["token"]

    created = 0
    for shape in SHAPES:
        status, body = connect_call(
            args.url,
            "DatabaseService",
            "CreateManualSQL",
            {
                "parent": f"instances/{shape['instance']}/databases/{shape['database']}",
                "manualSqlId": shape["id"],
                "manualSql": {
                    "title": shape["title"],
                    "schemaName": shape["schema"],
                    "sqlText": shape["sql"],
                },
            },
            token,
        )
        if status != 200:
            print(f"  {shape['id']}: failed {status} {body}", file=sys.stderr)
            return 1
        created += 1
        print(f"  {shape['id']}: attached")

    print(f"attached {created} statement(s); their analysis runs behind it")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
