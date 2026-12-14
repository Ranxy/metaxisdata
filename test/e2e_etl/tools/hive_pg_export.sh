#!/usr/bin/env bash
# Export the two PostgreSQL serving tables as CSV and hand them to the Hive
# container, where hive/15_land.sql loads them with LOAD DATA.
#
# This is the hop into Hive, and it is a file drop rather than a column-mapped copy
# because DataX ships no Hive reader and no Hive writer. psql writes the file and
# LOAD DATA maps its fields onto the table's columns by position, so the SELECT
# below lists every column in the order hive/10_ods_ddl.sql declares them.
#
# That positional mapping is also why the file is checked afterwards. A CSV field
# that psql had to quote (one holding a comma, a quote or a newline) would reach
# Hive with its quotes in it, and the landing tables are plain text read with
# `FIELDS TERMINATED BY ','`; a row with the wrong number of fields would shift
# every value after it. Either one lands without failing, so the check looks at
# the CSV's shape instead of trusting the data to be comma-free.
#
#   ./hive_pg_export.sh
#
# PGHOST/PGPORT/PGUSER/PGPASSWORD/PGDATABASE, HIVE_CONTAINER and HIVE_EXPORT_DIR
# override the defaults below.
set -euo pipefail

HOST_DIR="${HIVE_EXPORT_DIR:-/tmp/e2e_etl_hive}"
CONTAINER="${HIVE_CONTAINER:-hive-hiveserver2}"
PGHOST="${PGHOST:-localhost}"
PGPORT="${PGPORT:-5432}"
PGUSER="${PGUSER:-dev}"
PGPASSWORD="${PGPASSWORD:-dev}"
PGDATABASE="${PGDATABASE:-e2e}"
export PGPASSWORD

# <source table>|<target directory>|<columns, in the order the Hive table declares>
TABLES=(
  "e2e_dwd.dwd_customer_360|dwd_customer_360|customer_id,customer_code,customer_name,country,region,sub_region,city,status,loyalty_tier,tenure_days,order_count,lifetime_gross,lifetime_net,avg_order_value,lifetime_units,paid_amount,refund_amount,net_collected,balance_due,collection_rate,customer_segment,value_rank,loaded_at"
  "e2e_ads.ads_daily_sales|ads_daily_sales|sales_date,channel,region,currency,order_count,customer_count,units,gross_amount,discount_amount,net_line_amount,avg_line_amount,order_share_pct,revenue_band,loaded_at"
)

mkdir -p "$HOST_DIR"
# The container's copy of the directory is where 15_land.sql reads from. Only the two
# landing directories are cleared, so a rerun cannot load a file a previous run left
# behind and the tool's own scratch directory (tools/hive_beeline.sh copies scripts there)
# is left alone.
docker exec "$CONTAINER" rm -rf /tmp/e2e_etl_hive/dwd_customer_360 /tmp/e2e_etl_hive/ads_daily_sales
docker exec "$CONTAINER" mkdir -p /tmp/e2e_etl_hive

for entry in "${TABLES[@]}"; do
  IFS='|' read -r table dir columns <<<"$entry"
  mkdir -p "$HOST_DIR/$dir"
  file="$HOST_DIR/$dir/data.csv"
  psql -h "$PGHOST" -p "$PGPORT" -U "$PGUSER" -d "$PGDATABASE" -v ON_ERROR_STOP=1 -q \
    -c "\\copy (SELECT $columns FROM $table ORDER BY 1) TO '$file' WITH (FORMAT csv, HEADER false)"
  want=$(awk -F',' '{print NF}' <<<"$columns")
  awk -F',' -v want="$want" -v table="$table" '
    /"/ { printf "%s:%d: a quoted field reaches Hive with the quotes in it\n", table, NR; bad = 1 }
    NF != want { printf "%s:%d: %d fields, the table declares %d\n", table, NR, NF, want; bad = 1 }
    END { exit bad }' "$file"
  rows=$(wc -l <"$file")
  printf '%-28s %6s rows -> %s\n' "$table" "$rows" "/tmp/e2e_etl_hive/$dir/data.csv"
done

docker cp "$HOST_DIR/." "$CONTAINER:/tmp/e2e_etl_hive/" >/dev/null
echo "the files are in $CONTAINER:/tmp/e2e_etl_hive; hive/15_land.sql loads them"
