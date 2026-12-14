#!/usr/bin/env bash
# Run HiveQL against the local HiveServer2 container.
#
#   ./hive_beeline.sh hive/40_dwd_views.sql   # apply a script (the script names its database)
#   ./hive_beeline.sh -q "select count(*) from e2e_ads.v_hive_kpi_daily"
#
# HiveServer2 speaks the Hive Thrift protocol, and the host has neither beeline nor
# a client that would reach it, so the statement runs inside the container the way
# tools/mssql_sqlcmd.sh runs T-SQL there. A script is copied in first: beeline reads
# `-f` from its own filesystem, not the caller's.
#
# A failing statement exits non-zero (`-f` stops the script, `-e` reports the
# error), which is what a DAG task reads as a failure.
#
# The URL names Hive's `default` database and no fixture script relies on it: every
# object they touch is database-qualified, so the search database never decides
# what a name means.
set -euo pipefail

CONTAINER="${HIVE_CONTAINER:-hive-hiveserver2}"
REMOTE_DIR="${HIVE_REMOTE_DIR:-/tmp/e2e_etl_hive/scripts}"
URL="${HIVE_URL:-jdbc:hive2://localhost:10000/default}"

usage() {
  echo "usage: $0 <file.sql> | $0 -q '<query>'" >&2
  exit 2
}

case "${1:-}" in
  -q | --query)
    [ $# -ge 2 ] || usage
    # The beeline client's JVM prints two SLF4J binding warnings on every run. They are
    # classpath noise rather than part of the answer, so they are dropped from stderr and
    # everything else passes through, with the client's exit status kept.
    err="$(mktemp)"
    status=0
    docker exec "$CONTAINER" beeline -u "$URL" --silent=true --outputformat=csv2 -e "$2" 2>"$err" || status=$?
    grep -v '^SLF4J: ' "$err" >&2 || true
    rm -f "$err"
    exit "$status"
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
    NAME="$(basename "$FILE")"
    docker exec "$CONTAINER" mkdir -p "$REMOTE_DIR"
    docker cp "$FILE" "$CONTAINER:$REMOTE_DIR/$NAME" >/dev/null
    exec docker exec "$CONTAINER" beeline -u "$URL" --silent=true -f "$REMOTE_DIR/$NAME"
    ;;
esac
