#!/usr/bin/env python3
"""Run the Flink CDC branch of the e2e chain (e2e_12_flink_cdc) from the host.

Two real streaming Flink jobs run on one session cluster inside the e2e-flink
container:

  cdc  Flink CDC 3.7 YAML pipeline: MySQL e2e_ods (8 tables) -> StarRocks e2e_flink
  sql  Flink SQL: MySQL e2e_ods.customers -> PostgreSQL e2e_flink.customers

Both submit detached and are cancelled once the target rows match the MySQL
source. OpenLineage events come from openlineage-flink's job status listener:
the submitting client emits START, the JobManager emits the terminal ABORT when
the job is cancelled. The transport URL and API key are written into
/opt/flink/conf/openlineage.yml at start-up from the environment, so no secret
is stored in this repository.

Subcommands:
  up       start the container and the session cluster, write openlineage.yml
  prepare  drop/recreate StarRocks e2e_flink; apply flink/pg/10_e2e_flink.sql
  cdc      submit the CDC pipeline, wait for counts, cancel the job
  sql      run the SQL job, wait for the PostgreSQL rows, cancel the job
  verify   compare StarRocks e2e_flink and PostgreSQL e2e_flink.customers with MySQL
  status   show the container, REST jobs and current row counts
  down     stop the cluster and remove the container

Credentials come from the environment; the DAG templates them from Airflow
connections. FLINK_OPENLINEAGE_URL / FLINK_OPENLINEAGE_API_KEY configure the
collector, PGHOST/PGPORT/PGUSER/PGPASSWORD/PGDATABASE the psql client, and
MYSQL_CONTAINER/MYSQL_ROOT_PASSWORD/SR_CONTAINER the docker exec calls. The
defaults match the local fixture. cdc and sql reset their own target before they
load it, so a manual rerun of either subcommand proves its own run.
"""

from __future__ import annotations

import argparse
import json
import os
import shlex
import subprocess
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

FLINK_DIR = Path(os.environ.get("FLINK_E2E_DIR", Path(__file__).resolve().parent.parent / "flink"))
CONTAINER = os.environ.get("FLINK_CONTAINER", "e2e-flink")
IMAGE = os.environ.get("FLINK_IMAGE", "metaxisdata-e2e-flink:3.7.0-2.2")
REST_URL = os.environ.get("FLINK_REST_URL", "http://127.0.0.1:8081").rstrip("/")
OL_URL = os.environ.get("FLINK_OPENLINEAGE_URL", "http://localhost:8083")
OL_API_KEY = os.environ.get("FLINK_OPENLINEAGE_API_KEY") or os.environ.get("OPENLINEAGE_API_KEY", "")

MYSQL_CONTAINER = os.environ.get("MYSQL_CONTAINER", "mysql8-db-1")
MYSQL_ROOT_PASSWORD = os.environ.get("MYSQL_ROOT_PASSWORD", "rootadmin")
SR_CONTAINER = os.environ.get("SR_CONTAINER", "starrocks")
COUNT_TIMEOUT = int(os.environ.get("FLINK_COUNT_TIMEOUT", "300"))

CDC_JOB_NAME = "e2e_flink_cdc_mysql_to_starrocks"
SQL_JOB_NAME = "e2e_flink_sql_mysql_cdc_to_pg"
TABLES = ("customers", "orders", "order_items", "payments", "refunds", "products", "regions", "sales_reps")
PG_TABLE = "e2e_flink.customers"
TERMINAL_STATES = {"CANCELED", "FINISHED", "FAILED"}


def log(message: str) -> None:
    print(message, flush=True)


class RestError(RuntimeError):
    def __init__(self, method: str, path: str, code: int, body: str) -> None:
        super().__init__(f"{method} {path} -> HTTP {code}: {body[:400]}")
        self.code = code


def run(cmd: list[str], *, input: str | None = None, timeout: int = 300, env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        cmd,
        input=input,
        capture_output=True,
        text=True,
        timeout=timeout,
        env=env,
    )


def checked(cmd: list[str], *, input: str | None = None, timeout: int = 300, env: dict[str, str] | None = None) -> str:
    result = run(cmd, input=input, timeout=timeout, env=env)
    if result.returncode != 0:
        raise RuntimeError(
            f"command failed ({result.returncode}): {' '.join(cmd)}\nstdout:\n{result.stdout[-3000:]}\nstderr:\n{result.stderr[-3000:]}"
        )
    return result.stdout


def docker(*args: str, timeout: int = 120) -> str:
    return checked(["docker", *args], timeout=timeout)


def exec_in(*args: str, input: str | None = None, timeout: int = 300) -> str:
    prefix = ["docker", "exec", "-i", CONTAINER] if input is not None else ["docker", "exec", CONTAINER]
    return checked([*prefix, *args], input=input, timeout=timeout)


def rest(method: str, path: str, timeout: int = 30) -> dict:
    request = urllib.request.Request(REST_URL + path, method=method)
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            raw = response.read().decode()
    except urllib.error.HTTPError as error:
        raise RestError(method, path, error.code, error.read().decode()) from None
    except urllib.error.URLError as error:
        raise RuntimeError(f"Flink REST {REST_URL}{path} unreachable: {error.reason}") from None
    return json.loads(raw) if raw else {}


def jobs() -> list[dict]:
    return rest("GET", "/jobs/overview").get("jobs", [])


def job_state(jid: str) -> str:
    details = rest("GET", f"/jobs/{jid}")
    return details.get("state") or details.get("status", {}).get("state") or ""


def job_exceptions(jid: str) -> str:
    try:
        details = rest("GET", f"/jobs/{jid}/exceptions")
    except Exception:  # noqa: BLE001 - diagnostics only
        return ""
    root = details.get("root-exception")
    if root:
        return root
    entries = details.get("exceptionHistory", {}).get("entries") or []
    if entries:
        return json.dumps(entries[0].get("exception", entries[0]), ensure_ascii=False)[:2000]
    return ""


def container_ready() -> bool:
    try:
        overview = rest("GET", "/overview", timeout=5)
    except Exception:  # noqa: BLE001 - polling
        return False
    return overview.get("taskmanagers", 0) >= 1 and overview.get("slots-total", 0) >= 1


def require_cluster() -> None:
    if not container_ready():
        raise RuntimeError(f"Flink session cluster is not ready at {REST_URL}; run `flink_cdc_e2e.py up` first")


def require_image() -> None:
    result = run(["docker", "image", "inspect", IMAGE], timeout=60)
    if result.returncode != 0:
        raise RuntimeError(
            f"image {IMAGE} is missing; run `install.sh` (or `docker build -t {IMAGE} {FLINK_DIR}`) first"
        )


def openlineage_config() -> str:
    if not OL_API_KEY:
        raise RuntimeError(
            "FLINK_OPENLINEAGE_API_KEY is empty: export the Airflow [openlineage] transport apiKey "
            "(or set FLINK_OPENLINEAGE_API_KEY) before starting the cluster"
        )
    return (
        "# Written by tools/flink_cdc_e2e.py from the environment; never committed.\n"
        "transport:\n"
        "  type: http\n"
        f"  url: {json.dumps(OL_URL)}\n"
        "  endpoint: api/v1/lineage\n"
        "  auth:\n"
        "    type: api_key\n"
        f"    apiKey: {json.dumps(OL_API_KEY)}\n"
    )


def wait_rest_ready(timeout: int = 180) -> None:
    deadline = time.time() + timeout
    while time.time() < deadline:
        if container_ready():
            overview = rest("GET", "/overview")
            log(
                f"   Flink REST ready: {overview.get('taskmanagers')} taskmanager(s), "
                f"{overview.get('slots-total')} slot(s)"
            )
            return
        time.sleep(2)
    logs = run(["docker", "logs", "--tail", "40", CONTAINER], timeout=60)
    raise RuntimeError(f"Flink session cluster did not become ready within {timeout}s\n{logs.stdout}\n{logs.stderr}")


def wait_new_job(name: str, existing: set[str], timeout: int = 120) -> dict:
    deadline = time.time() + timeout
    while time.time() < deadline:
        for entry in jobs():
            if entry.get("name") == name and entry.get("jid") not in existing:
                state = entry.get("state", "")
                if state in ("FAILED", "FAILING"):
                    raise RuntimeError(f"job {name} ({entry.get('jid')}) is {state}:\n{job_exceptions(entry['jid'])}")
                return entry
        time.sleep(1)
    logs = run(["docker", "logs", "--tail", "40", CONTAINER], timeout=60)
    raise RuntimeError(f"job {name} did not appear on the Flink REST API within {timeout}s\n{logs.stdout}\n{logs.stderr}")


def wait_state(jid: str, states: set[str], timeout: int = 120) -> str:
    deadline = time.time() + timeout
    while time.time() < deadline:
        state = job_state(jid)
        if state in states:
            return state
        time.sleep(1)
    raise RuntimeError(f"job {jid} did not reach {sorted(states)} within {timeout}s (last state {state})")


def cancel_job(jid: str, timeout: int = 90) -> str:
    try:
        rest("PATCH", f"/jobs/{jid}?mode=cancel")
    except RestError as error:
        if error.code not in (400, 404, 405):
            raise
        rest("DELETE", f"/jobs/{jid}")
    state = wait_state(jid, TERMINAL_STATES, timeout)
    if state == "FAILED":
        raise RuntimeError(f"job {jid} failed while cancelling:\n{job_exceptions(jid)}")
    # The JobManager listener posts the terminal OpenLineage event on the status
    # change; give that HTTP call a moment to land before the next task starts.
    time.sleep(2)
    return state


def mysql_counts() -> dict[str, int]:
    query = " UNION ALL ".join(f"SELECT '{table}', COUNT(*) FROM e2e_ods.{table}" for table in TABLES)
    out = docker(
        "exec", "-i", MYSQL_CONTAINER, "mysql", "-uroot", f"-p{MYSQL_ROOT_PASSWORD}", "-N", "-B", "-e", query
    )
    return parse_counts(out)


def starrocks_tables() -> set[str]:
    query = "SELECT table_name FROM information_schema.tables WHERE table_schema = 'e2e_flink'"
    out = docker("exec", "-i", SR_CONTAINER, "mysql", "-uroot", "-h127.0.0.1", "-P9030", "-N", "-B", "-e", query)
    return {line.strip() for line in out.splitlines() if line.strip()}


def starrocks_counts() -> dict[str, int]:
    present = starrocks_tables()
    tables = [table for table in TABLES if table in present]
    if not tables:
        return {}
    query = " UNION ALL ".join(f"SELECT '{table}', COUNT(*) FROM e2e_flink.{table}" for table in tables)
    out = docker("exec", "-i", SR_CONTAINER, "mysql", "-uroot", "-h127.0.0.1", "-P9030", "-N", "-B", "-e", query)
    return parse_counts(out)


def parse_counts(out: str) -> dict[str, int]:
    counts: dict[str, int] = {}
    for line in out.splitlines():
        parts = line.strip().split("\t")
        if len(parts) == 2 and parts[1].lstrip("-").isdigit():
            counts[parts[0]] = int(parts[1])
    return counts


def pg_env() -> dict[str, str]:
    env = dict(os.environ)
    env.setdefault("PGHOST", "localhost")
    env.setdefault("PGPORT", "5432")
    env.setdefault("PGUSER", "dev")
    env.setdefault("PGPASSWORD", "dev")
    env.setdefault("PGDATABASE", "e2e")
    return env


def psql(sql: str) -> str:
    return checked(["psql", "-X", "-v", "ON_ERROR_STOP=1", "-t", "-A", "-c", sql], env=pg_env(), timeout=60).strip()


def pg_counts() -> dict[str, int]:
    value = psql(f"SELECT count(*) FROM {PG_TABLE}")
    return {PG_TABLE: int(value)} if value.isdigit() else {}


def apply_pg_ddl() -> None:
    checked(["psql", "-X", "-v", "ON_ERROR_STOP=1", "-f", str(FLINK_DIR / "pg" / "10_e2e_flink.sql")], env=pg_env(), timeout=60)


def reset_starrocks_target() -> None:
    docker(
        "exec", "-i", SR_CONTAINER, "mysql", "-uroot", "-h127.0.0.1", "-P9030",
        "-e", "DROP DATABASE IF EXISTS e2e_flink; CREATE DATABASE e2e_flink;",
    )


def wait_counts(label: str, targets: dict[str, int], fetch, timeout: int = COUNT_TIMEOUT) -> dict[str, int]:
    deadline = time.time() + timeout
    last: dict[str, int] | None = None
    while True:
        counts = fetch()
        if counts != last:
            shown = ", ".join(f"{table}={counts.get(table, 'missing')}" for table in targets)
            log(f"   {label}: {shown}")
            last = counts
        if all(counts.get(table) == expected for table, expected in targets.items()):
            return counts
        if time.time() > deadline:
            raise RuntimeError(f"{label} did not reach the expected counts within {timeout}s: {counts} != {targets}")
        time.sleep(1)


def submit_cdc_pipeline() -> None:
    # The image puts the CDC runtime and pipeline connectors in /opt/flink/lib:
    # a remote session cluster loads them on its own classpath, while --jar only
    # reaches the submitting CLI and leaves the JobManager unable to deserialize
    # the job graph.
    cmd = [
        "/opt/flink-cdc/bin/flink-cdc.sh", "--flink-home", "/opt/flink", "--target", "remote",
        "/opt/flink/e2e/pipelines/mysql_to_starrocks.yaml",
    ]
    output = exec_in(*cmd, timeout=300)
    for line in output.splitlines():
        if line.strip():
            log(f"   flink-cdc: {line.strip()}")


def run_sql_job() -> None:
    output = exec_in("/opt/flink/bin/sql-client.sh", "-f", "/opt/flink/e2e/sql/mysql_cdc_to_pg.sql", timeout=240)
    if "[ERROR]" in output or "Could not execute SQL statement" in output:
        # sql-client exits 0 even when a statement failed, so check its output.
        raise RuntimeError("sql-client failed:\n" + "\n".join(output.splitlines()[-20:]))
    for line in output.splitlines():
        if line.strip():
            log(f"   sql-client: {line.strip()}")


def cmd_up(_: argparse.Namespace) -> int:
    require_image()
    config = openlineage_config()
    log(f"== start {CONTAINER} from {IMAGE}")
    run(["docker", "rm", "-f", CONTAINER], timeout=60)
    # The container idles so the deployed config, the OpenLineage transport and
    # the pipeline/SQL definitions can be written into it before the JobManager
    # starts. Files are copied through docker exec rather than bind-mounted so a
    # working tree with restrictive permissions (or another checkout) still works.
    docker(
        "run", "-d", "--name", CONTAINER, "--network", "host",
        "-e", "OPENLINEAGE_CONFIG=/opt/flink/conf/openlineage.yml",
        "-e", "FLINK_HOME=/opt/flink",
        "--entrypoint", "bash", IMAGE, "-c", "trap 'exit 0' TERM INT; while :; do sleep 1; done",
    )
    write_container_file("/opt/flink/conf/config.yaml", (FLINK_DIR / "conf" / "config.yaml").read_text(), mode="022")
    write_container_file("/opt/flink/e2e/pipelines/mysql_to_starrocks.yaml", (FLINK_DIR / "pipelines" / "mysql_to_starrocks.yaml").read_text(), mode="022")
    write_container_file("/opt/flink/e2e/sql/mysql_cdc_to_pg.sql", (FLINK_DIR / "sql" / "mysql_cdc_to_pg.sql").read_text(), mode="022")
    write_container_file("/opt/flink/conf/openlineage.yml", config, mode="077")
    docker("exec", "-d", CONTAINER, "/opt/flink/bin/start-cluster.sh")
    log(f"   OpenLineage transport: {OL_URL} (api key from environment)")
    wait_rest_ready()
    return 0


def write_container_file(path: str, content: str, *, mode: str) -> None:
    script = f"umask {mode}; mkdir -p \"$(dirname {shlex.quote(path)})\"; cat > {shlex.quote(path)}"
    exec_in("sh", "-c", script, input=content, timeout=60)


def cmd_prepare(_: argparse.Namespace) -> int:
    log("== prepare targets")
    log("   StarRocks: drop/create database e2e_flink")
    reset_starrocks_target()
    log(f"   PostgreSQL: apply {FLINK_DIR / 'pg' / '10_e2e_flink.sql'}")
    apply_pg_ddl()
    return 0


def cmd_cdc(_: argparse.Namespace) -> int:
    require_cluster()
    log("== Flink CDC pipeline MySQL e2e_ods -> StarRocks e2e_flink")
    # Start from an empty database so the row counts prove this run loaded them.
    reset_starrocks_target()
    targets = mysql_counts()
    log("   MySQL source rows: " + ", ".join(f"{table}={targets[table]}" for table in TABLES))
    existing = {entry["jid"] for entry in jobs() if entry.get("name") == CDC_JOB_NAME}
    submit_cdc_pipeline()
    job = wait_new_job(CDC_JOB_NAME, existing)
    jid = job["jid"]
    log(f"   job {jid} state={job.get('state')}")
    try:
        wait_counts("StarRocks e2e_flink rows", targets, starrocks_counts)
    except Exception:
        state = job_state(jid)
        if state not in TERMINAL_STATES:
            cancel_job(jid)
        raise
    state = cancel_job(jid)
    log(f"   cancelled job {jid}: {state}")
    counts = starrocks_counts()
    missing = [table for table in TABLES if counts.get(table) != targets[table]]
    if missing:
        raise RuntimeError(f"StarRocks row counts changed after cancel: {counts}")
    log("   verified: " + ", ".join(f"{table}={counts[table]}" for table in TABLES))
    return 0


def cmd_sql(_: argparse.Namespace) -> int:
    require_cluster()
    log("== Flink SQL job MySQL e2e_ods.customers -> PostgreSQL e2e_flink.customers")
    # Recreate the target table so the count proves this run loaded it.
    apply_pg_ddl()
    target = mysql_counts()["customers"]
    log(f"   MySQL source rows: customers={target}")
    existing = {entry["jid"] for entry in jobs() if entry.get("name") == SQL_JOB_NAME}
    run_sql_job()
    job = wait_new_job(SQL_JOB_NAME, existing)
    jid = job["jid"]
    log(f"   job {jid} state={job.get('state')}")
    try:
        wait_counts(f"PostgreSQL {PG_TABLE} rows", {PG_TABLE: target}, pg_counts)
    except Exception:
        state = job_state(jid)
        if state not in TERMINAL_STATES:
            cancel_job(jid)
        raise
    state = cancel_job(jid)
    log(f"   cancelled job {jid}: {state}")
    counts = pg_counts()
    if counts.get(PG_TABLE) != target:
        raise RuntimeError(f"PostgreSQL row count changed after cancel: {counts}")
    log(f"   verified: {PG_TABLE}={counts[PG_TABLE]}")
    return 0


def cmd_verify(_: argparse.Namespace) -> int:
    log("== verify rows")
    targets = mysql_counts()
    try:
        landed = starrocks_counts()
    except Exception as error:  # noqa: BLE001 - report as a mismatch
        log(f"   StarRocks e2e_flink: {error}")
        landed = {}
    try:
        pg = pg_counts()
    except Exception as error:  # noqa: BLE001 - report as a mismatch
        log(f"   PostgreSQL {PG_TABLE}: {error}")
        pg = {}
    ok = True
    for table in TABLES:
        expected, actual = targets[table], landed.get(table)
        good = expected == actual
        ok &= good
        log(f"   e2e_flink.{table:<12} {actual if actual is not None else 'missing':>8}  expected {expected:>8}  {'ok' if good else 'MISMATCH'}")
    expected, actual = targets["customers"], pg.get(PG_TABLE)
    good = expected == actual
    ok &= good
    log(f"   PG {PG_TABLE:<22} {actual if actual is not None else 'missing':>8}  expected {expected:>8}  {'ok' if good else 'MISMATCH'}")
    if not ok:
        raise RuntimeError("row counts do not match the MySQL source")
    return 0


def cmd_status(_: argparse.Namespace) -> int:
    state = run(["docker", "inspect", "-f", "{{.State.Status}}", CONTAINER], timeout=30)
    log(f"container {CONTAINER}: {(state.stdout or state.stderr).strip()}")
    if state.returncode == 0:
        try:
            overview = rest("GET", "/overview", timeout=5)
            log(
                f"Flink: {overview.get('taskmanagers')} taskmanager(s), "
                f"{overview.get('slots-total')} slot(s), {overview.get('jobs-running')} job(s) running"
            )
            for entry in jobs():
                log(f"  job {entry.get('jid')} {entry.get('state'):<12} {entry.get('name')}")
        except Exception as error:  # noqa: BLE001 - status is best effort
            log(f"Flink: not ready ({error})")
    try:
        counts = starrocks_counts()
        log("StarRocks e2e_flink: " + (", ".join(f"{t}={counts.get(t, 'missing')}" for t in TABLES) or "no tables"))
    except Exception as error:  # noqa: BLE001 - status is best effort
        log(f"StarRocks e2e_flink: unavailable ({error})")
    try:
        log(f"PostgreSQL {PG_TABLE}: {pg_counts().get(PG_TABLE, 'missing')}")
    except Exception as error:  # noqa: BLE001 - status is best effort
        log(f"PostgreSQL {PG_TABLE}: unavailable ({error})")
    return 0


def cmd_down(_: argparse.Namespace) -> int:
    log(f"== stop {CONTAINER}")
    run(["docker", "exec", CONTAINER, "/opt/flink/bin/stop-cluster.sh"], timeout=90)
    run(["docker", "rm", "-f", CONTAINER], timeout=60)
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    subparsers = parser.add_subparsers(dest="command", required=True)
    commands = {
        "up": cmd_up,
        "prepare": cmd_prepare,
        "cdc": cmd_cdc,
        "sql": cmd_sql,
        "verify": cmd_verify,
        "status": cmd_status,
        "down": cmd_down,
    }
    for name, handler in commands.items():
        subparsers.add_parser(name, help=handler.__doc__ or name)
    args = parser.parse_args()
    try:
        return commands[args.command](args)
    except subprocess.TimeoutExpired as error:
        print(f"error: timed out: {' '.join(error.cmd)}", file=sys.stderr)
        return 1
    except Exception as error:  # noqa: BLE001 - CLI boundary
        print(f"error: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
