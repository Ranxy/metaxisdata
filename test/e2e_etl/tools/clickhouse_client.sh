#!/usr/bin/env bash
# Run ClickHouse SQL against the local `clickhouse` container.
#
#   ./clickhouse_client.sh clickhouse/30_dwd_views.sql   # apply a script
#   ./clickhouse_client.sh -q "select count() from e2e_ods.dwd_customer_360"
#
# The host has no clickhouse-client, so the statement runs inside the container the
# way tools/mssql_sqlcmd.sh runs T-SQL in SQL Server's. The password travels in the
# environment: `docker exec -e CLICKHOUSE_PASSWORD` (with no value) forwards it into
# the container from the caller's environment, and the container's bash reads it
# into `--password` there, so it never appears in a host command line (`ps`).
#
#   CLICKHOUSE_PASSWORD   the credential; the DAG renders it from the clickhouse_e2e
#                         connection and install.sh reads it from the environment
#   CLICKHOUSE_CONTAINER  container name (default `clickhouse`)
#   CLICKHOUSE_USER       login (default `default`)
#   CLICKHOUSE_HOST/PORT  where the client connects inside the container
#                         (default 127.0.0.1:9000, the native transport)
#
# A script is piped to `clickhouse-client --multiquery`, which runs its statements
# in order and exits non-zero on the first failure; `-q` takes a query (or several
# `;`-separated statements, with the same flag). The client's non-interactive output
# is TabSeparated with no header, which is what the DAG's verification rows expect.
set -euo pipefail

CONTAINER="${CLICKHOUSE_CONTAINER:-clickhouse}"
export CLICKHOUSE_PASSWORD="${CLICKHOUSE_PASSWORD:-}"
export CLICKHOUSE_USER="${CLICKHOUSE_USER:-default}"
export CLICKHOUSE_HOST="${CLICKHOUSE_HOST:-127.0.0.1}"
export CLICKHOUSE_PORT="${CLICKHOUSE_PORT:-9000}"

usage() {
  echo "usage: $0 <file.sql> | $0 -q '<query>'" >&2
  exit 2
}

if [ -z "$CLICKHOUSE_PASSWORD" ]; then
  echo "$0: no ClickHouse password: set CLICKHOUSE_PASSWORD" >&2
  exit 1
fi

# The client command runs inside the container's bash, where the password is read
# from the forwarded environment; the arguments are the query flags (empty for
# stdin), never the credential.
client() {
  docker exec -i \
    -e CLICKHOUSE_PASSWORD \
    -e CLICKHOUSE_USER \
    -e CLICKHOUSE_HOST \
    -e CLICKHOUSE_PORT \
    "$CONTAINER" bash -c '
      exec clickhouse-client \
        --host "$CLICKHOUSE_HOST" --port "$CLICKHOUSE_PORT" \
        --user "$CLICKHOUSE_USER" --password "$CLICKHOUSE_PASSWORD" \
        --multiquery "$@"
    ' bash "$@"
}

case "${1:-}" in
  -q | --query)
    [ $# -ge 2 ] || usage
    client --query "$2"
    ;;
  "" | -*)
    usage
    ;;
  *)
    FILE="$1"
    [ -f "$FILE" ] || {
      echo "$0: no such file: $FILE" >&2
      exit 1
    }
    client <"$FILE"
    ;;
esac
