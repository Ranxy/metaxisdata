-- Verification queries for the e2e lineage chain
--   MySQL e2e_ods -> PG e2e(e2e_ods) -> PG e2e(e2e_dwd/e2e_ads)
--     -> StarRocks e2e_ods/e2e_ads  and  -> MSSQL e2e(e2e_ods/e2e_dwd/e2e_ads)
--     -> StarRocks e2e_ods/e2e_ads (from the MSSQL view)
--     -> Doris e2e_ods/e2e_ads  and  -> StarRocks e2e_ods/e2e_ads (from the Doris view)
--     -> Hive e2e_ods/e2e_dwd/e2e_ads (a file drop, then the HiveQL layer)
--     -> ClickHouse e2e_ods/e2e_dwd/e2e_ads (DataX + OpenLineage, then the ClickHouse layer)
--     plus the independent dbt branch: PG e2e_ods -> PG e2e_dbt (e2e_11)
--     plus the independent Flink CDC branch: MySQL e2e_ods -> StarRocks e2e_flink
--       (Flink CDC YAML) and MySQL e2e_ods.customers -> PG e2e.e2e_flink.customers
--       (Flink SQL + OpenLineage) (e2e_12)
--
-- Run against the metaxisdata metadata database:
--   PGPASSWORD=dev psql -h localhost -U dev -d metaxisdata -f verify_chain.sql

\echo '=== 1. edge count per hop (table level, e2e objects only)'
WITH e2e_edges AS (
  SELECT DISTINCT source_guid, target_guid, meta_type
  FROM column_lineage
  WHERE (source_guid LIKE '%e2e%' OR target_guid LIKE '%e2e%')
    AND source_guid NOT LIKE 'openlineage:%'
)
SELECT CASE
         WHEN source_guid LIKE 'mysql-dev-1%' AND target_guid LIKE 'test-pg-1%' THEN '1 mysql -> pg (DataX/OL)'
         WHEN source_guid LIKE 'mysql-dev-1%' AND target_guid LIKE 'mysql-dev-1%' THEN '0 mysql internal (analyzer)'
         WHEN source_guid LIKE 'test-pg-1;e2e;e2e_dbt;%' OR target_guid LIKE 'test-pg-1;e2e;e2e_dbt;%' THEN '2b pg dbt branch (dbt OL/analyzer)'
         WHEN source_guid LIKE 'test-pg-1%' AND target_guid LIKE 'test-pg-1%' THEN '2 pg internal (analyzer/OL)'
         WHEN source_guid LIKE 'test-pg-1%' AND target_guid LIKE 'starrocks%' THEN '3 pg -> starrocks (DataX/OL)'
         WHEN source_guid LIKE 'starrocks%' AND target_guid LIKE 'starrocks%' THEN '4 starrocks internal (analyzer)'
         WHEN source_guid LIKE 'test-pg-1%' AND target_guid LIKE 'ms-sql-1%' THEN '5 pg -> mssql (DataX/OL)'
         WHEN source_guid LIKE 'ms-sql-1%' AND target_guid LIKE 'ms-sql-1%' THEN '6 mssql internal (analyzer)'
         WHEN source_guid LIKE 'ms-sql-1%' AND target_guid LIKE 'starrocks%' THEN '7 mssql -> starrocks (DataX/OL)'
         WHEN source_guid LIKE 'test-pg-1%' AND target_guid LIKE 'doris-dev-1%' THEN '8 pg -> doris (DataX/OL)'
         WHEN source_guid LIKE 'doris-dev-1%' AND target_guid LIKE 'doris-dev-1%' THEN '9 doris internal (analyzer)'
         WHEN source_guid LIKE 'doris-dev-1%' AND target_guid LIKE 'starrocks%' THEN '10 doris -> starrocks (DataX/OL)'
         WHEN source_guid LIKE 'hive-dev-1%' AND target_guid LIKE 'hive-dev-1%' THEN '11 hive internal (analyzer)'
         WHEN source_guid LIKE 'test-pg-1%' AND target_guid LIKE 'clickhouse-dev-1%' THEN '15 pg -> clickhouse (DataX/OL)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_ods;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_dwd;%' THEN '16 ods -> dwd (analyzer)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_ods;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_ads;%' THEN '17 ods -> ads (analyzer)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_dwd;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_dwd;%' THEN '18 dwd -> dwd (analyzer)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_dwd;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_ads;%' THEN '19 dwd -> ads (analyzer)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_ads;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_ads;%' THEN '20 ads internal (analyzer)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_ods;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_ods;%' THEN '21 ods internal (attached statements)'
         WHEN source_guid LIKE 'external::%' AND target_guid LIKE 'test-pg-1;e2e;e2e_flink;%' THEN '12b flink sql source -> pg (Flink OL)'
         ELSE 'other'
       END AS hop,
       count(*) AS edges
FROM e2e_edges
GROUP BY 1
ORDER BY 1;

\echo ''
\echo '=== 2. downstream chain reachable from mysql e2e_ods.orders'
WITH RECURSIVE chain AS (
  SELECT source_guid, target_guid, 0 AS depth
  FROM column_lineage
  WHERE source_guid = 'mysql-dev-1;e2e_ods;;orders'
  UNION
  SELECT cl.source_guid, cl.target_guid, c.depth + 1
  FROM chain c
  JOIN column_lineage cl ON cl.source_guid = c.target_guid
  WHERE c.depth < 8
)
SELECT DISTINCT depth, target_guid
FROM chain
ORDER BY depth, target_guid;

\echo ''
\echo '=== 3a. upstream column provenance of the REAL starrocks guid (what the metadata registry knows)'
WITH RECURSIVE up AS (
  SELECT source_guid, source_column, target_guid, target_column, relation_type, 0 AS depth
  FROM column_lineage
  WHERE target_guid = 'starrocks-dev-1;e2e_ods;;mv_daily_sales'
    AND target_column = 'net_line_amount'
  UNION
  SELECT cl.source_guid, cl.source_column, cl.target_guid, cl.target_column, cl.relation_type, up.depth + 1
  FROM up
  JOIN column_lineage cl
    ON cl.target_guid = up.source_guid AND cl.target_column = up.source_column
  WHERE up.depth < 8
)
SELECT DISTINCT depth, source_guid, source_column, target_guid, target_column, relation_type
FROM up
ORDER BY depth, source_guid, source_column;

\echo ''
\echo '=== 3b. same walk reaching the PHANTOM guid the DataX event actually wrote'
WITH RECURSIVE up AS (
  SELECT source_guid, source_column, target_guid, target_column, relation_type, 0 AS depth
  FROM column_lineage
  WHERE target_guid = 'starrocks-dev-1;;e2e_ods;mv_daily_sales'
    AND target_column = 'net_line_amount'
  UNION
  SELECT cl.source_guid, cl.source_column, cl.target_guid, cl.target_column, cl.relation_type, up.depth + 1
  FROM up
  JOIN column_lineage cl
    ON cl.target_guid = up.source_guid AND cl.target_column = up.source_column
  WHERE up.depth < 8
)
SELECT DISTINCT depth, source_guid, source_column, target_guid, target_column, relation_type
FROM up
ORDER BY depth, source_guid, source_column;

\echo ''
\echo '=== 4. lineage endpoints that are NOT registered metadata objects'
-- The local clickhouse-dev-1 instance also carries probe databases that are not part
-- of this chain (e2e_ch_audit_*, e2e_scratch*, ...), and their GUIDs also contain
-- `e2e`; a phantom there is not this gate's to judge. A phantom in one of the three
-- fixture databases is still listed (that is how the unqualified parameterized-view
-- call would show up).
WITH refs AS (
  SELECT DISTINCT source_guid AS guid FROM column_lineage WHERE source_guid LIKE '%e2e%'
  UNION
  SELECT DISTINCT target_guid FROM column_lineage WHERE target_guid LIKE '%e2e%'
)
SELECT r.guid
FROM refs r
WHERE r.guid NOT LIKE 'external:%'
  -- `__file__` is the model's marker for a statement's file source, the relation a
  -- data-loading statement names when it reads no table. It is not an object in any
  -- engine's registry, so it is not a name a producer invented.
  AND split_part(r.guid, ';', 4) <> '__file__'
  AND NOT (split_part(r.guid, ';', 1) = 'clickhouse-dev-1'
           AND split_part(r.guid, ';', 2) NOT IN ('e2e_ods', 'e2e_dwd', 'e2e_ads'))
  AND NOT EXISTS (SELECT 1 FROM meta_registry_resource m WHERE m.guid = r.guid)
ORDER BY 1;

\echo ''
\echo '=== 5. target columns of PG e2e_dwd.dwd_order_fact that do not exist on the table'
-- An empty target_column is a table-level edge (the ingested column mapping was
-- unverifiable and was blanked), not a missing column, so it is excluded here.
SELECT DISTINCT cl.target_column,
       EXISTS (
         SELECT 1 FROM meta_registry_resource m
         WHERE m.guid = 'test-pg-1;e2e;e2e_dwd;dwd_order_fact;' || cl.target_column
       ) AS is_real_column
FROM column_lineage cl
WHERE cl.target_guid = 'test-pg-1;e2e;e2e_dwd;dwd_order_fact'
  AND cl.target_column <> ''
ORDER BY is_real_column, cl.target_column;

\echo ''
\echo '=== 6. edges whose source is a CTE that resolved as a relation (F8)'
-- After F7 the ingested SQL is analyzed per statement, so CTEs resolve properly,
-- and F8 ported the wildcard rule that kept a CTE reference resolvable. This
-- section must be empty: a non-empty result is the defect coming back.
SELECT DISTINCT source_guid, target_guid
FROM column_lineage
WHERE source_guid LIKE 'test-pg-1;e2e;public;%'
ORDER BY 1, 2;

\echo ''
\echo '=== 7. analyzer failures on e2e objects'
-- Four rows are expected: the two MSSQL shapes sections 19-20 document as failures
-- and the two ClickHouse wildcard transformers section 55 documents as gaps. The
-- `e2e%` filter would also match the probe databases on the local clickhouse-dev-1
-- instance (e2e_ch_audit_*, e2e_scratch*); those are not fixture objects and are
-- left out here, the way every ClickHouse section scopes to the three fixture
-- databases.
SELECT meta_guid, meta_type, error_message
FROM column_lineage_version
WHERE meta_guid LIKE '%e2e%' AND error_message IS NOT NULL
  AND NOT (split_part(meta_guid, ';', 1) = 'clickhouse-dev-1'
           AND split_part(meta_guid, ';', 2) NOT IN ('e2e_ods', 'e2e_dwd', 'e2e_ads'))
ORDER BY 1;

\echo ''
\echo '=== 8. the MySQL view over a nested CTE with COUNT(*) (F8) names no CTE'
-- Its definition is the shape that used to make an analyzer emit an edge whose
-- source was the CTE (base/agg). Every source here must be a stored relation.
SELECT DISTINCT cl.source_guid, cl.source_column, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid = 'mysql-dev-1;e2e_ods;;v_region_order_stats'
ORDER BY 1, 2, 3;

-- Sections 9-13 measure what the revalidation passes leave behind: no ingested edge
-- may keep an unknown endpoint or a contradicted column claim after a run.
-- Ingestion files each run's edges under that run's own meta row, so the same
-- logical edge recurs once per run that produced it and every count below is
-- DISTINCT; a raw row count would depend on how many chains have run against
-- this database.

\echo ''
\echo '=== 9. distinct column edges for the e2e objects'
SELECT count(*) AS distinct_edges FROM (
  SELECT DISTINCT source_guid, source_column, target_guid, target_column
  FROM column_lineage
  WHERE source_guid LIKE '%e2e%' OR target_guid LIKE '%e2e%') x;

\echo ''
\echo '=== 10. analysed objects, by instance and type (5 = VIEW, 6 = MATERIALIZED VIEW, 18 = MANUAL_SQL)'
-- The ClickHouse fixture adds 18 views, 3 materialized views and 4 attached
-- statements. Its probe databases (e2e_ch_audit_*, e2e_scratch*) also match `e2e%`,
-- so the ClickHouse instance is restricted to the three fixture databases.
SELECT split_part(meta_guid, ';', 1) AS instance, meta_type, count(*) AS objects
FROM column_lineage_version
WHERE meta_guid LIKE '%e2e%' AND meta_type <> 100
  AND NOT (split_part(meta_guid, ';', 1) = 'clickhouse-dev-1'
           AND split_part(meta_guid, ';', 2) NOT IN ('e2e_ods', 'e2e_dwd', 'e2e_ads'))
GROUP BY 1, 2 ORDER BY 1, 2;

\echo ''
\echo '=== 11. column claims on a TABLE that name a column it does not have'
-- Must be empty. A view keeps its columns in its own metadata rather than as
-- registry rows, so only TABLE targets are judged here. The model's two row markers
-- are not column claims: `__deletion__` is the field a mutation's predicate reads the
-- rows it removes through, and `*` is the wildcard a whole-row load records.
SELECT cl.target_guid, cl.target_column, count(*) AS edges
FROM column_lineage cl
WHERE cl.target_column <> ''
  AND cl.target_column NOT IN ('__deletion__', '*')
  AND EXISTS (SELECT 1 FROM meta_registry_resource t
              WHERE t.guid = cl.target_guid AND t.object_type = 4)
  AND NOT EXISTS (SELECT 1 FROM meta_registry_resource c
                  WHERE c.guid = cl.target_guid || ';' || cl.target_column AND c.object_type = 7)
GROUP BY 1, 2 ORDER BY 1, 2;

\echo ''
\echo '=== 12. positional placeholder columns and external endpoints'
SELECT (SELECT count(*) FROM column_lineage
        WHERE source_column ~ '^_[0-9]+$' OR target_column ~ '^_[0-9]+$') AS positional_columns,
       (SELECT count(DISTINCT g) FROM (
          SELECT source_guid AS g FROM column_lineage WHERE source_guid LIKE 'external:%'
          UNION SELECT target_guid FROM column_lineage WHERE target_guid LIKE 'external:%') e) AS external_endpoints;

\echo ''
\echo '=== 13. OpenLineage runs per day'
-- A single chain adds a run for every DAG task and one DAG-level run per DAG; the
-- chain itself spans one to two minutes, so count from its start rather than
-- grouping by the minute. The dbt branch adds a wrapper, model and test run for
-- each of its two builds.
SELECT date_trunc('day', created_at) AS day, count(*) AS runs
FROM openlineage_run GROUP BY 1 ORDER BY 1 DESC LIMIT 5;

-- Sections 14-22 are the MSSQL hop's. They rest on one fact that sections 1-13 do
-- not: an MSSQL object is addressed by four parts (instance;database;schema;name),
-- so every producer - the DataX job, the analyzer, and the schema sync - has to
-- write the same four parts or the chain gets two disconnected nodes with the same
-- name. Section 15 is where a mismatch would show as a shifted column mapping.

\echo ''
\echo '=== 14. the MSSQL hop: distinct edges per pair'
SELECT CASE
         WHEN source_guid LIKE 'test-pg-1%' AND target_guid LIKE 'ms-sql-1%' THEN '5 pg -> mssql (DataX/OL)'
         WHEN source_guid LIKE 'ms-sql-1%' AND target_guid LIKE 'ms-sql-1%' THEN '6 mssql internal (analyzer)'
         WHEN source_guid LIKE 'ms-sql-1%' AND target_guid LIKE 'starrocks%' THEN '7 mssql -> starrocks (DataX/OL)'
         ELSE 'other'
       END AS hop,
       count(*) AS edges
FROM (SELECT DISTINCT source_guid, source_column, target_guid, target_column
      FROM column_lineage
      WHERE source_guid LIKE 'ms-sql-1%' OR target_guid LIKE 'ms-sql-1%') e
GROUP BY 1 ORDER BY 1;

\echo ''
\echo '=== 15. the PG -> MSSQL copy is a same-name, same-column mapping'
-- The copy lists every column explicitly and maps them positionally. A shifted
-- mapping still produces edges, and every one of them would name a column that
-- exists, so the only thing that catches it is comparing the two names.
SELECT DISTINCT source_column, target_column
FROM column_lineage
WHERE target_guid IN ('ms-sql-1;e2e;e2e_ods;dwd_customer_360',
                      'ms-sql-1;e2e;e2e_ods;ads_daily_sales')
  AND source_column <> target_column;

\echo ''
\echo '=== 16. upstream of the MSSQL view the last hop copies into StarRocks'
WITH RECURSIVE up AS (
  SELECT source_guid, source_column, target_guid, target_column, relation_type, 0 AS depth
  FROM column_lineage
  WHERE target_guid = 'ms-sql-1;e2e;e2e_ads;v_kpi_daily'
    AND target_column = 'net_line_amount'
  UNION
  SELECT cl.source_guid, cl.source_column, cl.target_guid, cl.target_column, cl.relation_type, up.depth + 1
  FROM up
  JOIN column_lineage cl
    ON cl.target_guid = up.source_guid AND cl.target_column = up.source_column
  WHERE up.depth < 6
)
SELECT DISTINCT depth, source_guid, source_column, relation_type
FROM up ORDER BY depth, source_guid, source_column;

\echo ''
\echo '=== 17. the edge into StarRocks starts at the MSSQL VIEW, not at a table of that name'
-- The analyzer owns ms-sql-1;e2e;e2e_ads;v_kpi_daily; the DataX event has to write
-- the same GUID. A second row here, or a source that is a table, is the defect.
SELECT DISTINCT source_guid, target_guid
FROM column_lineage
WHERE target_guid = 'starrocks-dev-1;e2e_ods;;mssql_kpi_daily'
ORDER BY 1, 2;

\echo ''
\echo '=== 18. grouping keys of the grouped-clause views name base columns'
-- CUBE / ROLLUP / GROUPING SETS are what the key list is derived from; a key that
-- names the grouped expression ("CUBE(channel, region)") or a pseudo-column is the
-- shape that used to be recorded, and nothing else in this file would show it.
SELECT DISTINCT cl.target_guid, cl.target_column,
       t.value ->> 'expression' AS expression,
       t.value -> 'group_keys' AS group_keys
FROM column_lineage cl
CROSS JOIN LATERAL jsonb_array_elements(cl.transformation) AS t(value)
WHERE cl.target_guid IN ('ms-sql-1;e2e;e2e_dwd;v_channel_cube',
                         'ms-sql-1;e2e;e2e_dwd;v_daily_rollup',
                         'ms-sql-1;e2e;e2e_dwd;v_segment_grouping_sets')
  AND t.value ->> 'operation' = 'AGGREGATE'
ORDER BY 1, 2;

\echo ''
\echo '=== 19. what the MSSQL analysis reported instead of guessing'
-- Three objects, three answers: a view whose body the parser cannot read, a PIVOT
-- over a derived table whose grouping column cannot be enumerated, and a view that
-- reads a table-valued function. Each must say so on its version row.
SELECT meta_guid, meta_type, error_message
FROM column_lineage_version
WHERE meta_guid LIKE 'ms-sql-1;e2e;%' AND error_message IS NOT NULL AND error_message <> ''
ORDER BY 1;

\echo ''
\echo '=== 20. a view with a reported gap keeps the edges it did find'
SELECT cl.meta_guid, cl.source_guid, cl.source_column, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid IN ('ms-sql-1;e2e;e2e_ads;v_pivot_over_derived',
                       'ms-sql-1;e2e;e2e_ads;v_tvf_source')
ORDER BY 1, 2, 3, 4;

\echo ''
\echo '=== 21. no edge is attributed to a relation the analyzer cannot address'
-- Nothing may name the pivot alias, the function call or the table variable as a
-- source: those are the shapes a guess would invent.
SELECT DISTINCT source_guid, target_guid
FROM column_lineage
WHERE (source_guid LIKE 'ms-sql-1%' OR target_guid LIKE 'ms-sql-1%')
  AND (source_guid ~ ';@' OR target_guid ~ ';@'
       OR source_guid LIKE '%;e2e;e2e_ads;p' OR source_guid LIKE '%;e2e;e2e_ads;f'
       OR target_guid LIKE '%;e2e;e2e_ads;p' OR target_guid LIKE '%;e2e;e2e_ads;f')
ORDER BY 1, 2;

\echo ''
\echo '=== 22. a parenthesised view body is read, and a routine is analysed at all'
-- The three numbers pin the boundary between "no lineage" and "could not read
-- this". A parenthesised view body is legal T-SQL and the analyzer resolves three
-- columns from it, so a recorded failure for this view means a reader refused a
-- definition the engine accepts, and zero edges beside zero failures would mean a
-- view that silently lost its lineage — both turn the case red. The third number
-- stays 0: a procedure and a function are registry objects, but not ones the
-- analyzer reads, so no analysis row exists for them either way.
SELECT (SELECT count(*) FROM column_lineage
        WHERE meta_guid = 'ms-sql-1;e2e;e2e_ads;v_parenthesised') AS edges_from_the_parenthesised_view,
       (SELECT count(*) FROM column_lineage_version
        WHERE meta_guid = 'ms-sql-1;e2e;e2e_ads;v_parenthesised'
          AND error_message IS NOT NULL) AS failures_recorded_for_it,
       (SELECT count(*) FROM column_lineage_version
        WHERE meta_guid IN ('ms-sql-1;e2e;e2e_ads;usp_refresh_kpi',
                            'ms-sql-1;e2e;e2e_dwd;fn_region_net')) AS analysis_rows_for_routines;

-- Sections 23-32 are the Doris hop's. They rest on two facts the MSSQL sections do
-- not: a Doris object is addressed by three parts (instance;database;;name) because
-- Doris has no schema, and the engine stores a view definition with every column
-- qualified by its catalog and database (`internal`.`e2e_ods`.`c`.`region`), which
-- the analyzer has to read back as a relation in the same database.

\echo ''
\echo '=== 23. the Doris hop: distinct edges per pair'
SELECT CASE
         WHEN source_guid LIKE 'test-pg-1%' AND target_guid LIKE 'doris-dev-1%' THEN '8 pg -> doris (DataX/OL)'
         WHEN source_guid LIKE 'doris-dev-1%' AND target_guid LIKE 'doris-dev-1%' THEN '9 doris internal (analyzer)'
         WHEN source_guid LIKE 'doris-dev-1%' AND target_guid LIKE 'starrocks%' THEN '10 doris -> starrocks (DataX/OL)'
         WHEN source_guid LIKE 'hive-dev-1%' AND target_guid LIKE 'hive-dev-1%' THEN '11 hive internal (analyzer)'
         ELSE 'other'
       END AS hop,
       count(*) AS edges
FROM (SELECT DISTINCT source_guid, source_column, target_guid, target_column
      FROM column_lineage
      WHERE source_guid LIKE 'doris-dev-1%' OR target_guid LIKE 'doris-dev-1%') e
GROUP BY 1 ORDER BY 1;

\echo ''
\echo '=== 24. the PG -> Doris copy is a same-name, same-column mapping'
-- Like section 15: the copy lists every column explicitly and maps them
-- positionally, so only a source/target name comparison catches a shifted mapping.
SELECT DISTINCT source_column, target_column
FROM column_lineage
WHERE target_guid IN ('doris-dev-1;e2e_ods;;dwd_customer_360',
                      'doris-dev-1;e2e_ods;;ads_daily_sales')
  AND source_column <> target_column;

\echo ''
\echo '=== 25. the edge into StarRocks starts at the Doris VIEW the analyzer owns'
-- One row with three numbers: one distinct source, that source being the view's GUID,
-- and eight column edges (distinct, so running the chain again does not inflate it).
-- A producer that wrote the three-part name F10 describes would show up here as a
-- second source or as source_is_the_analyzer_view = false, and section 31 forbids the
-- shifted GUID outright.
SELECT count(DISTINCT source_guid) AS sources,
       bool_and(source_guid = 'doris-dev-1;e2e_ads;;v_doris_kpi_daily') AS source_is_the_analyzer_view,
       -- The same column name may be written twice, once per target table, so the
       -- target's GUID is part of what makes an edge distinct.
       count(DISTINCT source_column || '|' || target_guid || '|' || target_column) AS column_edges
FROM column_lineage
WHERE target_guid = 'starrocks-dev-1;e2e_ods;;doris_kpi_daily';

\echo ''
\echo '=== 26. the Doris analyzer ran on every e2e analysable object, with no errors'
-- 5 = VIEW (6 of them), 6 = MATERIALIZED VIEW (the async one). The two fixture
-- databases are named explicitly, and so is the instance: another engine also has
-- `e2e_ods`/`e2e_ads` databases, and `doris-dev-1;e2e%` would also match any other
-- database someone left on the instance.
SELECT meta_type, count(*) AS objects, count(error_message) AS with_error
FROM column_lineage_version
WHERE split_part(meta_guid, ';', 1) = 'doris-dev-1'
  AND split_part(meta_guid, ';', 2) IN ('e2e_ods', 'e2e_ads')
GROUP BY 1 ORDER BY 1;

\echo ''
\echo '=== 27. a grouping-set key names the columns, not the grouped expression'
-- `GROUP BY ROLLUP(a, b)` and `GROUP BY a, b WITH ROLLUP` group by the same columns;
-- the first used to record the grouped expression itself as one key (F11).
SELECT DISTINCT cl.target_column, t.value ->> 'expression' AS expression,
       t.value -> 'group_keys' AS group_keys
FROM column_lineage cl
CROSS JOIN LATERAL jsonb_array_elements(cl.transformation) AS t(value)
WHERE cl.target_guid = 'doris-dev-1;e2e_ads;;v_customer_segment_rollup'
  AND t.value ->> 'operation' = 'AGGREGATE'
ORDER BY 1;

\echo ''
\echo '=== 28. no Doris e2e grouping key names the grouped expression'
-- Must be empty: a key may be a column (however qualified) and never ROLLUP/CUBE/
-- GROUPING SETS text. Section 27 shows the shape; this covers every object.
SELECT DISTINCT cl.target_guid, k.group_key
FROM column_lineage cl
CROSS JOIN LATERAL jsonb_array_elements(cl.transformation) AS t(value)
CROSS JOIN LATERAL jsonb_array_elements_text(t.value -> 'group_keys') AS k(group_key)
WHERE cl.target_guid LIKE 'doris-dev-1;%'
  AND split_part(cl.target_guid, ';', 2) IN ('e2e_ods', 'e2e_ads')
  AND k.group_key ~* '(rollup|cube|grouping[_ ]?sets)'
ORDER BY 1, 2;

\echo ''
\echo '=== 29. the VARIANT sub-path and the ARRAY LATERAL VIEW keep their own column'
-- Doris stores the body as `props['user']['name']` and an `explode(tags)` LATERAL VIEW
-- over a derived table. A sub-path selects inside one column, so that column is the
-- whole source, and the LATERAL VIEW's declared column comes from the array it
-- exploded: five rows, all from event_props.
SELECT DISTINCT cl.source_guid, cl.source_column, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid = 'doris-dev-1;e2e_ads;;v_event_props_exploded'
ORDER BY 1, 2, 3;

\echo ''
\echo '=== 30. a CTE with a short declared column list is exposed positionally'
-- `WITH scored (cid, cname) AS (SELECT customer_id, customer_name, ...)` renames the
-- first two body columns and leaves the rest as the body aliased them. The edge that
-- proves the rename is the one below; a name the analyzer invented would appear as a
-- source that is not a registered object (section 32), and a name it missed as no row.
SELECT DISTINCT cl.source_guid, cl.source_column, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid = 'doris-dev-1;e2e_ads;;v_customer_sales_cte'
  AND cl.target_column = 'top_customer'
ORDER BY 1, 2, 3;

\echo ''
\echo '=== 31. no Doris object is addressed with a schema segment'
-- Must be empty, and this is the gate for F10: Doris has no schema, so an edge naming
-- `doris-dev-1;e2e_ods;e2e_ads;…` is a shifted three-part dataset name
-- (`<URL database>.<qualified table>`) that no synced object has. Section 25 shows the
-- source it must not appear on.
SELECT DISTINCT guid FROM (
  SELECT source_guid AS guid FROM column_lineage
  WHERE source_guid LIKE 'doris-dev-1%' OR target_guid LIKE 'doris-dev-1%'
  UNION
  SELECT target_guid FROM column_lineage
  WHERE source_guid LIKE 'doris-dev-1%' OR target_guid LIKE 'doris-dev-1%'
) g
WHERE split_part(guid, ';', 1) = 'doris-dev-1' AND split_part(guid, ';', 3) <> ''
ORDER BY 1;

\echo ''
\echo '=== 32. every source of a Doris analyzer edge is a registered object'
-- Must be empty. The analyzer only ever records a relation it resolved, so a source
-- here that the registry does not know is a name it invented. External datasets are
-- excluded because an analyzer edge never passes through the resolver, so one
-- reaching here would be a different defect than this section judges.
SELECT DISTINCT cl.source_guid
FROM column_lineage cl
WHERE cl.meta_guid LIKE 'doris-dev-1;%'
  AND split_part(cl.meta_guid, ';', 2) IN ('e2e_ods', 'e2e_ads')
  AND cl.source_guid NOT LIKE 'external:%'
  AND NOT EXISTS (SELECT 1 FROM meta_registry_resource m WHERE m.guid = cl.source_guid)
ORDER BY 1;

-- Sections 33-39 are the shapes the analyzer answers because the statement declares
-- what it produces, rather than because a relation or a catalogue exposes it. The
-- fixture pins both sides of that boundary: what is answered here, and (in sections 19
-- and 38) the two MSSQL shapes that are still reported instead of guessed.

\echo ''
\echo '=== 33. the attached DML statements carry the edges they recovered'
-- tools/trigger_manual_sql.py attaches the statements no view body can hold: the two
-- MySQL ones (a dropped clause), the PostgreSQL one (no edge at all), the MSSQL one
-- (rows written into a second table, unreported), the three Hive ones (a load, an
-- insert, a multi-insert) and the four ClickHouse ones (two inserts into one table, an
-- ALTER ... UPDATE and an ALTER ... DELETE). Sections 44, 45 and 58 read their targets;
-- this lists the edges.
SELECT replace(split_part(cl.meta_guid, ';', 4), '__manual_sql__/', '') AS statement,
       cl.source_guid,
       cl.source_column,
       cl.target_guid,
       cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid LIKE 'mysql-dev-1;e2e_ods;;__manual_sql__/e2e-dml-%'
   OR cl.meta_guid LIKE 'test-pg-1;e2e;e2e_dwd;__manual_sql__/e2e-dml-%'
   OR cl.meta_guid LIKE 'ms-sql-1;e2e;e2e_dwd;__manual_sql__/e2e-dml-%'
   OR cl.meta_guid LIKE 'hive-dev-1;%;;__manual_sql__/e2e-dml-%'
   OR (cl.meta_guid LIKE 'clickhouse-dev-1;%;;__manual_sql__/e2e-dml-%'
       AND split_part(cl.meta_guid, ';', 2) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads'))
ORDER BY 1, 2, 3;

\echo ''
\echo '=== 34. no attached DML statement reports a gap'
-- The mirror of section 33: a statement that carries lineage because the analyzer
-- recovered it must not also say it could not read part of it. The ClickHouse
-- inserts, ALTER ... UPDATE and ALTER ... DELETE are in this pattern too. Must be
-- empty.
SELECT meta_guid, error_message
FROM column_lineage_version
WHERE (meta_guid LIKE '%;__manual_sql__/e2e-dml-%')
  AND error_message IS NOT NULL;

\echo ''
\echo '=== 35. the PostgreSQL views that declare their own columns answer'
-- Four shapes, each of which used to carry no lineage: a whole-row reference (a bare
-- name that names a relation rather than a column), a record function whose columns the
-- alias declares, the same declaration inside ROWS FROM, and an unnest whose argument
-- is a column. The answer is one row per source column per target column.
SELECT split_part(cl.meta_guid, ';', 4) AS view_name, cl.source_column, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid IN ('test-pg-1;e2e;e2e_dwd;v_experimental_whole_row',
                       'test-pg-1;e2e;e2e_dwd;v_experimental_record_columns',
                       'test-pg-1;e2e;e2e_dwd;v_experimental_rows_from',
                       'test-pg-1;e2e;e2e_dwd;v_experimental_ordinality')
ORDER BY 1, 3, 2;

\echo ''
\echo '=== 36. the row number WITH ORDINALITY adds carries no edge'
-- The one column of a set-returning relation that reads no source column. A wildcard
-- the relation carries used to answer it with the argument's source. Must be empty.
SELECT meta_guid, target_column
FROM column_lineage
WHERE meta_guid = 'test-pg-1;e2e;e2e_dwd;v_experimental_ordinality'
  AND target_column = 'ordinality';

\echo ''
\echo '=== 37. the MSSQL fixtures that declare their own columns answer'
-- An UNPIVOT passes its unlisted columns through, and an OPENJSON WITH schema declares
-- the columns it produces. Both used to report those references as unresolved.
SELECT split_part(cl.meta_guid, ';', 4) AS view_name, cl.source_column, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid IN ('ms-sql-1;e2e;e2e_dwd;v_unpivot_passthrough',
                       'ms-sql-1;e2e;e2e_dwd;v_openjson_schema')
ORDER BY 1, 3, 2;

\echo ''
\echo '=== 38. the MSSQL gap set is the two documented shapes and nothing else'
-- Section 19 lists them. This makes the count checkable: adding a modelled fixture must
-- not add a gap, and a gap fixture that starts being modelled turns this red too.
SELECT count(*) AS analysed_mssql_objects_with_a_gap,
       string_agg(replace(meta_guid, 'ms-sql-1;e2e;', ''), ', ' ORDER BY meta_guid) AS objects
FROM column_lineage_version
WHERE meta_guid LIKE 'ms-sql-1;e2e;%'
  AND meta_guid NOT LIKE 'ms-sql-1;e2e;%;__manual_sql__/%'
  AND error_message IS NOT NULL;

\echo ''
\echo '=== 39. no StarRocks grouping key names the grouped expression'
-- The mirror of section 28 for the Doris hop: a grouping set is a set of groupings, so
-- the key list names the columns and never ROLLUP(...) or GROUPING SETS(...). Empty.
SELECT cl.meta_guid, cl.target_column, key
FROM column_lineage cl
CROSS JOIN LATERAL jsonb_array_elements(cl.transformation) AS t(value)
CROSS JOIN LATERAL jsonb_array_elements_text(t.value -> 'group_keys') AS key
WHERE cl.target_guid = 'starrocks-dev-1;e2e_ads;;v_sr_grouping_sets'
  AND t.value ->> 'operation' = 'AGGREGATE'
  AND (key LIKE 'ROLLUP%' OR key LIKE 'CUBE%' OR key LIKE 'GROUPING SETS%');

-- Sections 40-45 are the Hive hop's. Two facts shape them: a Hive object is addressed by
-- three parts (instance;database;;name), because Hive has no schema level below a database
-- and the driver is opened on one database; and the hop into Hive is a file drop, because
-- DataX ships neither a Hive reader nor a Hive writer. So the edges this hop can carry are
-- the ones its own statements have - the views the definition analyzer reads and the two
-- statements tools/trigger_manual_sql.py attaches - and the landing load is the one shape
-- that stays unread.

\echo ''
\echo '=== 40. the Hive hop: distinct edges per pair'
-- The three fixture databases are named explicitly, as section 26 does for Doris: a Hive
-- instance also holds other databases (`default`, and whatever a reader left behind), and
-- `hive-dev-1;%` would count their edges here. A row under "other" is an edge one of the
-- fixture's objects produced that stayed inside none of the three layers.
SELECT CASE
         WHEN source_guid LIKE 'hive-dev-1;e2e_ods;%' AND target_guid LIKE 'hive-dev-1;e2e_dwd;%' THEN '11 ods -> dwd (analyzer)'
         WHEN source_guid LIKE 'hive-dev-1;e2e_dwd;%' AND target_guid LIKE 'hive-dev-1;e2e_dwd;%' THEN '12 dwd -> dwd (analyzer)'
         WHEN source_guid LIKE 'hive-dev-1;e2e_dwd;%' AND target_guid LIKE 'hive-dev-1;e2e_ads;%' THEN '13 dwd -> ads (analyzer)'
         WHEN source_guid LIKE 'hive-dev-1;e2e_ads;%' AND target_guid LIKE 'hive-dev-1;e2e_ads;%' THEN '14 ads internal (analyzer)'
         ELSE 'other'
       END AS hop,
       count(*) AS edges
FROM (SELECT DISTINCT source_guid, source_column, target_guid, target_column
      FROM column_lineage
      WHERE (source_guid LIKE 'hive-dev-1;e2e_ods;%' OR source_guid LIKE 'hive-dev-1;e2e_dwd;%'
             OR source_guid LIKE 'hive-dev-1;e2e_ads;%')) e
GROUP BY 1 ORDER BY 1;

\echo ''
\echo '=== 41. no Hive object is addressed with a schema segment'
-- Must be empty. Hive has one schema per database, so a GUID whose third segment is not
-- empty names an object the sync never registers, and every edge through it would point
-- at a node the metadata browser cannot open.
SELECT DISTINCT guid FROM (
  SELECT source_guid AS guid FROM column_lineage WHERE source_guid LIKE 'hive-dev-1%'
  UNION
  SELECT target_guid FROM column_lineage WHERE target_guid LIKE 'hive-dev-1%'
) g
WHERE split_part(guid, ';', 1) = 'hive-dev-1'
  AND split_part(guid, ';', 3) <> ''
ORDER BY 1;

\echo ''
\echo '=== 42. a MAP subscript, a STRUCT field and an exploded ARRAY each read one column'
-- The three types no other engine in this chain has. `props['tier']` and `props['name']`
-- select inside one column, so that column is the whole source of the value; the STRUCT
-- field is the struct column; and the LATERAL VIEW's declared column comes from the array
-- it exploded. Four edges, one source column each.
SELECT cl.source_guid, cl.source_column, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid = 'hive-dev-1;e2e_dwd;;v_event_props'
  AND cl.target_column IN ('tier', 'user_name', 'amount', 'tag')
ORDER BY 1, 2, 3;

\echo ''
\echo '=== 43. no Hive grouping key names the grouped expression'
-- Must be empty. `GROUP BY a, b WITH ROLLUP`, `… WITH CUBE`, `ROLLUP(a, b)` and
-- `GROUPING SETS (…)` group by columns; a key carrying the clause's own words names
-- something the engine never groups by, and the two hop views are what used to record it.
SELECT DISTINCT cl.target_guid, k.group_key
FROM column_lineage cl
CROSS JOIN LATERAL jsonb_array_elements(cl.transformation) AS t(value)
CROSS JOIN LATERAL jsonb_array_elements_text(t.value -> 'group_keys') AS k(group_key)
WHERE cl.target_guid IN ('hive-dev-1;e2e_dwd;;v_event_fact_rollup',
                         'hive-dev-1;e2e_dwd;;v_customer_segment_rollup',
                         'hive-dev-1;e2e_ads;;v_hive_kpi_daily')
  AND k.group_key ~* '(rollup|cube|grouping[_ ]?sets)'
ORDER BY 1, 2;

\echo ''
\echo '=== 44. the attached Hive statements write every target they name'
-- A load, an insert and a multi-insert are statements, not definitions: beeline reports
-- nothing to OpenLineage, so attaching their text is the only coverage they have (section 33
-- lists their edges). An attached statement's edges reach the tables it writes through the
-- entry itself, so the rows targeting `__manual_sql__/…` are left out here: what this
-- section pins is the insert's one target in six columns, the multi-insert's BOTH targets —
-- the second of which used to be dropped whole — and the load's single file edge.
SELECT replace(split_part(meta_guid, ';', 4), '__manual_sql__/', '') AS statement,
       count(DISTINCT target_guid) AS targets,
       -- The same column name may be written twice, once per target table, so the
       -- target's GUID is part of what makes an edge distinct.
       count(DISTINCT source_column || '|' || target_guid || '|' || target_column) AS column_edges
FROM column_lineage
WHERE meta_guid LIKE 'hive-dev-1;%;;__manual_sql__/e2e-dml-hive-%'
  AND target_guid NOT LIKE '%__manual_sql__%'
GROUP BY 1 ORDER BY 1;

\echo '=== 45. the landing load is read as a file source'
-- A file names no relation, so the model has one source for a data-loading statement:
-- `__file__`, the same marker PostgreSQL's COPY and MySQL's LOAD DATA record. The attached
-- load therefore reaches its landing table through two edges — the file onto the statement,
-- the statement onto the table — and all three numbers are what says the landing step is in
-- the graph: one file edge, one edge into the landing table, and no analysed Hive object
-- reporting a gap, because a view that lost its lineage silently is what that catches.
-- `PARTITION (…)` values are constants of the statement and add no edge of their own.
SELECT (SELECT count(DISTINCT source_column || '|' || target_column) FROM column_lineage
        WHERE source_guid = 'hive-dev-1;e2e_ods;;__file__'
          AND target_guid LIKE 'hive-dev-1;e2e_ods;;__manual_sql__/e2e-dml-hive-load%') AS file_edges,
       (SELECT count(DISTINCT source_column || '|' || target_column) FROM column_lineage
        WHERE meta_guid = 'hive-dev-1;e2e_ods;;__manual_sql__/e2e-dml-hive-load'
          AND target_guid = 'hive-dev-1;e2e_ods;;dwd_customer_360') AS edges_into_the_landing_table,
       (SELECT count(*) FROM column_lineage_version
        WHERE split_part(meta_guid, ';', 1) = 'hive-dev-1'
          AND error_message IS NOT NULL) AS analysed_hive_objects_with_a_gap;

\echo '=== 46. the CTE rename and the partition column reach the views over them'
-- Two shapes the hop adds. `WITH scored (cid, cname) AS (…)` renames the first two body
-- columns and leaves the rest as the body aliased them, so `top_customer` reads
-- `customer_name`; and a partitioned table's partition column is a column of the table, so
-- the view over the fact table reads `dt` from it rather than from nowhere.
SELECT DISTINCT cl.source_guid, cl.source_column, cl.target_guid, cl.target_column
FROM column_lineage cl
WHERE (cl.meta_guid = 'hive-dev-1;e2e_dwd;;v_customer_pipeline' AND cl.target_column = 'top_customer')
   OR (cl.meta_guid = 'hive-dev-1;e2e_dwd;;v_event_fact_rollup' AND cl.target_column = 'dt')
ORDER BY 1, 2, 4;

-- Sections 47-58 are the ClickHouse hop's. Two facts shape them: ClickHouse has no schema
-- below a database, so an object is addressed as `<instance>;<database>;;<name>`, and the
-- local clickhouse-dev-1 instance also carries unrelated probe databases (e2e_ch_audit_*,
-- e2e_scratch*, lead_probe, acc, ...) whose GUIDs also contain `e2e` or belong to the
-- instance. Every section below names the three fixture databases explicitly. The hop is
-- DataX + OpenLineage from PostgreSQL into e2e_ods, then the ClickHouse layer: views,
-- materialized views (one TO target, one own storage, one refreshable) and the two
-- documented wildcard-transformer gaps. Its engine facts are the README's "The ClickHouse
-- hop": a materialized view is a write trigger onto its target, `COMMENT` is stored before
-- `AS`, `SELECT *` omits generated columns, and the native 9000 and HTTP 8123 ports are the
-- same server.

\echo ''
\echo '=== 47. the ClickHouse hop: distinct edges per pair'
-- The same per-pair count as sections 14/23/40. Expected: 37 (the DataX copy, 23 + 14
-- column edges), 72, 71, 3, 3, 16 and 4, with no `other`. `18 dwd -> dwd` is v_customer_gold
-- reading the parameterized view in its own database; `17` and `20` also carry the two
-- attached e2e_ads inserts (source table -> statement -> ads_event_totals, 7 edges each
-- way); `21 ods internal` is the two attached e2e_ods mutations (ALTER ... UPDATE and
-- ALTER ... DELETE), whose edges stay in e2e_ods and are read in section 58. A row under
-- "other" is an edge that left the fixture's databases or landed in a layer it does not
-- read.
SELECT CASE
         WHEN source_guid LIKE 'test-pg-1%' AND target_guid LIKE 'clickhouse-dev-1;e2e_ods;%' THEN '15 pg -> clickhouse (DataX/OL)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_ods;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_dwd;%' THEN '16 ods -> dwd (analyzer)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_ods;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_ads;%' THEN '17 ods -> ads (analyzer)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_dwd;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_dwd;%' THEN '18 dwd -> dwd (analyzer)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_dwd;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_ads;%' THEN '19 dwd -> ads (analyzer)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_ads;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_ads;%' THEN '20 ads internal (analyzer)'
         WHEN source_guid LIKE 'clickhouse-dev-1;e2e_ods;%' AND target_guid LIKE 'clickhouse-dev-1;e2e_ods;%' THEN '21 ods internal (attached statements)'
         ELSE 'other'
       END AS hop,
       count(*) AS edges
FROM (
  SELECT DISTINCT source_guid, source_column, target_guid, target_column
  FROM column_lineage
  WHERE (split_part(source_guid, ';', 1) = 'clickhouse-dev-1'
         AND split_part(source_guid, ';', 2) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads'))
     OR (split_part(target_guid, ';', 1) = 'clickhouse-dev-1'
         AND split_part(target_guid, ';', 2) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads'))
) e
GROUP BY 1 ORDER BY 1;

\echo ''
\echo '=== 48. no ClickHouse object is addressed with a schema segment'
-- Must be empty. ClickHouse has one schema per database, so a GUID whose third segment
-- is not empty names an object the sync never registers; the fixture's GUIDs are
-- `<instance>;<database>;;<name>`. The gate judges GUIDs that carry a fixture database
-- in the database or the schema segment, so the probe databases on this instance (whose
-- GUIDs have no schema segment) are not picked up.
SELECT DISTINCT guid FROM (
  SELECT source_guid AS guid FROM column_lineage
  WHERE source_guid LIKE 'clickhouse-dev-1;%'
  UNION
  SELECT target_guid FROM column_lineage
  WHERE target_guid LIKE 'clickhouse-dev-1;%'
) g
WHERE split_part(guid, ';', 1) = 'clickhouse-dev-1'
  AND (split_part(guid, ';', 2) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads')
       OR split_part(guid, ';', 3) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads'))
  AND split_part(guid, ';', 3) <> ''
ORDER BY 1;

\echo ''
\echo '=== 49. the DataX copy lands on the landing tables, not on external datasets'
-- The port-equivalence gate. DataX's ClickHouse writer speaks only HTTP, so the event
-- namespace is clickhouse://127.0.0.1:8123, while clickhouse-dev-1 is registered at the
-- native 9000; the resolver has to read the two ports as the same server. Two rows are
-- expected: the two landing tables, each copied from its PostgreSQL table with 23
-- (dwd_customer_360) and 14 (ads_daily_sales) column edges. The gate row must read 0 / 0
-- / 2: no external:clickhouse GUID, no external dataset for a ClickHouse namespace, and
-- exactly the two landing tables reached from PostgreSQL.
SELECT split_part(cl.target_guid, ';', 4) AS landing_table,
       cl.source_guid, cl.target_guid,
       count(DISTINCT cl.source_column) AS source_columns,
       count(DISTINCT cl.target_column) AS target_columns
FROM column_lineage cl
WHERE cl.target_guid IN ('clickhouse-dev-1;e2e_ods;;dwd_customer_360',
                         'clickhouse-dev-1;e2e_ods;;ads_daily_sales')
  AND cl.source_guid LIKE 'test-pg-1;e2e;%'
GROUP BY 1, 2, 3 ORDER BY 1;

-- Must read 0, 0, 2. Section 4 leaves external:% out by design, so the port defect is
-- caught here: a ClickHouse namespace the resolver could not match is stored as an
-- external dataset (`external:clickhouse://127.0.0.1:8123:...`).
SELECT (SELECT count(*) FROM column_lineage
        WHERE source_guid LIKE 'external:clickhouse%'
           OR target_guid LIKE 'external:clickhouse%') AS external_clickhouse_edges,
       (SELECT count(*) FROM external_dataset
        WHERE namespace LIKE 'clickhouse://%') AS clickhouse_external_datasets,
       (SELECT count(DISTINCT target_guid) FROM column_lineage
        WHERE source_guid LIKE 'test-pg-1;e2e;%'
          AND target_guid LIKE 'clickhouse-dev-1;%') AS pg_to_clickhouse_targets;

\echo ''
\echo '=== 50. materialized views target the table they feed'
-- A materialized view is a write trigger: with TO its rows land in the target table and
-- none of its edges may point at the view itself; without TO it keeps its own storage
-- and the edges point at the view. Expected: mv_region_revenue -> ads_region_revenue
-- (4), mv_daily_refresh -> ads_daily_refresh (3), mv_customer_tier -> itself (3).
SELECT replace(cl.meta_guid, 'clickhouse-dev-1;', '') AS analyzed_object,
       replace(cl.target_guid, 'clickhouse-dev-1;', '') AS target_relation,
       count(*) AS edges
FROM column_lineage cl
WHERE cl.meta_guid IN ('clickhouse-dev-1;e2e_ads;;mv_region_revenue',
                       'clickhouse-dev-1;e2e_ads;;mv_daily_refresh',
                       'clickhouse-dev-1;e2e_ads;;mv_customer_tier')
GROUP BY 1, 2 ORDER BY 1, 2;

-- Must be empty: a TO or refreshable MV whose edges still end at the MV itself is the
-- persistence defect this fixture pins.
SELECT cl.meta_guid, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid IN ('clickhouse-dev-1;e2e_ads;;mv_region_revenue',
                       'clickhouse-dev-1;e2e_ads;;mv_daily_refresh')
  AND cl.target_guid = cl.meta_guid
ORDER BY 1, 2;

-- What the target table receives and what the views over the MV targets read. Expected
-- four rows: mv_region_revenue -> ads_region_revenue from e2e_ods.ads_daily_sales (4),
-- and v_customer_tier / v_daily_refresh / v_region_revenue reading the own-storage MV,
-- the refresh target and the TO target respectively (3 each).
SELECT replace(cl.meta_guid, 'clickhouse-dev-1;', '') AS analyzed_object,
       replace(cl.source_guid, 'clickhouse-dev-1;', '') AS source_relation,
       count(DISTINCT cl.source_column || '|' || cl.target_column) AS column_edges
FROM column_lineage cl
WHERE cl.meta_guid IN ('clickhouse-dev-1;e2e_ads;;v_region_revenue',
                       'clickhouse-dev-1;e2e_ads;;v_customer_tier',
                       'clickhouse-dev-1;e2e_ads;;v_daily_refresh')
   OR cl.target_guid = 'clickhouse-dev-1;e2e_ads;;ads_region_revenue'
GROUP BY 1, 2 ORDER BY 1, 2;

\echo ''
\echo '=== 51. the COMMENT-carrying view and materialized views analyse, and keep the comment'
-- The server stores a commented view/MV with COMMENT before the body's AS, which the
-- pinned grammar refuses; the recovery has to blank it. Every listed object must have an
-- analysis row with no error and at least one edge. mv_daily_refresh has no comment: it
-- pins the REFRESH ... TO ... recovery instead. Expected errors empty and edges, in the
-- order below (mv_customer_tier, mv_daily_refresh, mv_region_revenue, v_customer_value):
-- 3 / 3 / 4 / 10.
SELECT replace(v.meta_guid, 'clickhouse-dev-1;', '') AS analyzed_object,
       v.meta_type,
       coalesce(v.error_message, '') AS error_message,
       (SELECT count(*) FROM column_lineage cl WHERE cl.meta_guid = v.meta_guid) AS edges
FROM column_lineage_version v
WHERE v.meta_guid IN ('clickhouse-dev-1;e2e_dwd;;v_customer_value',
                      'clickhouse-dev-1;e2e_ads;;mv_region_revenue',
                      'clickhouse-dev-1;e2e_ads;;mv_customer_tier',
                      'clickhouse-dev-1;e2e_ads;;mv_daily_refresh')
ORDER BY 1;

-- The comments the analysis had to read past are on the registry rows, and the stored
-- definitions are the server's own (COMMENT before AS). mv_daily_refresh has no comment:
-- it reads an empty comment and false. Expected comments, in the order below:
-- 'customer tier rollup', '', 'region revenue rollup', 'customer value against its
-- region'; definition_has_comment is true except for mv_daily_refresh.
SELECT replace(r.guid, 'clickhouse-dev-1;', '') AS analyzed_object,
       coalesce(r.metadata -> 'viewMetadata' ->> 'comment',
                r.metadata -> 'materializedViewMetadata' ->> 'comment', '') AS comment,
       (coalesce(r.metadata -> 'viewMetadata' ->> 'definition',
                 r.metadata -> 'materializedViewMetadata' ->> 'definition') LIKE '%COMMENT ''%') AS definition_has_comment
FROM meta_registry_resource r
WHERE r.guid IN ('clickhouse-dev-1;e2e_dwd;;v_customer_value',
                 'clickhouse-dev-1;e2e_ads;;mv_region_revenue',
                 'clickhouse-dev-1;e2e_ads;;mv_customer_tier',
                 'clickhouse-dev-1;e2e_ads;;mv_daily_refresh')
ORDER BY 1;

\echo ''
\echo '=== 52. ClickHouse grouping keys name the columns, not the grouped expression'
-- GROUPING SETS ((event_type), (event_type, user_id)) groups by those two columns and
-- must record ["event_type","user_id"]; WITH ROLLUP records ["event_type"]. Expected
-- three aggregate rows: v_event_rollup.events ["event_type"], and v_event_summary's
-- amount (sum(value)) and events (count()) ["event_type","user_id"].
SELECT DISTINCT replace(cl.target_guid, 'clickhouse-dev-1;', '') AS analyzed_object,
       cl.target_column,
       t.value ->> 'expression' AS expression,
       t.value -> 'group_keys' AS group_keys
FROM column_lineage cl
CROSS JOIN LATERAL jsonb_array_elements(cl.transformation) AS t(value)
WHERE cl.target_guid IN ('clickhouse-dev-1;e2e_dwd;;v_event_summary',
                         'clickhouse-dev-1;e2e_dwd;;v_event_rollup')
  AND t.value ->> 'operation' = 'AGGREGATE'
ORDER BY 1, 2, 3;

-- Must be empty: a key carrying parentheses or ROLLUP/CUBE/GROUPING SETS text names the
-- grouping clause rather than the column it groups by.
SELECT DISTINCT cl.target_guid, cl.target_column, k.group_key
FROM column_lineage cl
CROSS JOIN LATERAL jsonb_array_elements(cl.transformation) AS t(value)
CROSS JOIN LATERAL jsonb_array_elements_text(t.value -> 'group_keys') AS k(group_key)
WHERE split_part(cl.target_guid, ';', 1) = 'clickhouse-dev-1'
  AND split_part(cl.target_guid, ';', 2) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads')
  AND (k.group_key LIKE '%(%' OR k.group_key LIKE '%)%'
       OR k.group_key ~* '(rollup|cube|grouping[_ ]?sets)')
ORDER BY 1, 2, 3;

\echo ''
\echo '=== 53. a map subscript, a tuple field and an exploded array each read one column'
-- The complex types ClickHouse adds. `props['channel']` / `props['tier']` select inside
-- the map column, so `props` is the whole source; `geo.1` / `geo.2` are tuple fields of
-- `geo`; `ARRAY JOIN tags AS tag` reads `tags`; and the lambda in
-- `arrayMap(x -> upper(x), tags)` is not a column. Expected 13 rows from
-- e2e_ods.event_props: the FILTER rows on kind and props (empty target column), the two
-- ARRAY JOIN rows on tags (one with the empty target column), the arrayMap row and the
-- direct column edges.
SELECT cl.source_guid, cl.source_column, cl.target_column, cl.relation_type,
       coalesce(cl.transformation -> 0 ->> 'operation', '') AS operation,
       coalesce(cl.transformation -> 0 ->> 'function_name', '') AS function_name
FROM column_lineage cl
WHERE cl.meta_guid = 'clickhouse-dev-1;e2e_dwd;;v_event_props'
ORDER BY cl.source_column, cl.target_column, cl.relation_type;

-- Must be empty: every source is the event_props table, and the lambda's parameter `x`
-- (or the lambda text) is never recorded as a column.
SELECT DISTINCT cl.source_guid, cl.source_column
FROM column_lineage cl
WHERE cl.meta_guid = 'clickhouse-dev-1;e2e_dwd;;v_event_props'
  AND (cl.source_guid <> 'clickhouse-dev-1;e2e_ods;;event_props'
       OR cl.source_column = 'x'
       OR cl.source_column LIKE '%->%')
ORDER BY 1, 2;

\echo ''
\echo '=== 54. the customer and sales shapes: CTE join + window, declared names, EXCEPT, parameterized caller, PREWHERE/WHERE, UNION, QUALIFY, window over aggregate'
-- (a) v_customer_value: a CTE aggregate (region_sales) joined back, a window per segment
-- and a ratio. Every source is the landed table — a CTE name must never appear as a
-- source (section 57 is the gate for that) — and the expected 10 rows show the JOIN
-- influence (region -> empty target), the aggregate (lifetime_net -> region_net), the
-- ratio (region_share: AGGREGATE + OPERATOR) and the row_number window
-- (customer_segment/lifetime_net -> value_rank_in_segment).
SELECT replace(cl.target_guid, 'clickhouse-dev-1;', '') AS analyzed_object,
       cl.source_guid, cl.source_column, cl.target_column, cl.relation_type,
       coalesce(cl.transformation -> 0 ->> 'operation', '') AS operation
FROM column_lineage cl
WHERE cl.meta_guid = 'clickhouse-dev-1;e2e_dwd;;v_customer_value'
ORDER BY cl.source_column, cl.target_column, cl.relation_type;

-- (b) the other five shapes, in one listing. Expected:
--   v_customer_columns: customer_id -> cid, customer_name -> cname, lifetime_net -> net
--     (a bare declared list renames by position; 3 rows)
--   v_sales_prewhere: region/channel direct, net_line_amount aggregated, and the two
--     FILTER rows (PREWHERE region, WHERE net_line_amount); 5 rows
--   v_sales_union: two UNION-tagged columns from the arms plus the channel FILTER; 3 rows
--   v_customer_qualified: customer_id and the window's partition/order columns to rn (3
--     rows), the direct customer_segment/lifetime_net edges and the two QUALIFY FILTER
--     rows; 7 rows
--   v_clickhouse_kpi_daily: sales_date/region direct, two AGGREGATE(SUM) rows, the ratio
--     (OPERATOR) and the rank window (WINDOW RANK) over sales_date and net_line_amount;
--     8 rows
SELECT replace(cl.meta_guid, 'clickhouse-dev-1;', '') AS analyzed_object,
       cl.source_column, cl.target_column, cl.relation_type,
       coalesce(cl.transformation -> 0 ->> 'operation', '') AS operation,
       coalesce(cl.transformation -> 0 ->> 'function_name', '') AS function_name
FROM column_lineage cl
WHERE cl.meta_guid IN ('clickhouse-dev-1;e2e_dwd;;v_customer_columns',
                       'clickhouse-dev-1;e2e_dwd;;v_sales_prewhere',
                       'clickhouse-dev-1;e2e_dwd;;v_sales_union',
                       'clickhouse-dev-1;e2e_dwd;;v_customer_qualified',
                       'clickhouse-dev-1;e2e_ads;;v_clickhouse_kpi_daily')
ORDER BY 1, 2, 3, 4;

-- (c) v_customer_star: `SELECT * EXCEPT (loaded_at)`. Expected 22 / true / true: one edge
-- per visible output column of the view, all from the wildcard (`*`). `loaded_at` is
-- excluded, and the two generated columns (net_band MATERIALIZED, customer_label ALIAS)
-- are not exposed by `*` either; an edge naming one would be a target column the view
-- does not have.
SELECT count(*) AS edges,
       bool_and(cl.source_column = '*') AS all_edges_from_the_wildcard,
       bool_and(cl.target_column NOT IN ('loaded_at', 'net_band', 'customer_label')) AS excluded_and_generated_columns_absent
FROM column_lineage cl
WHERE cl.meta_guid = 'clickhouse-dev-1;e2e_dwd;;v_customer_star';

-- (d) v_customer_gold: the stored backticked call `` `e2e_dwd.v_customer_by_segment`(segment = 'gold') ``.
-- Its source has to be the view e2e_dwd.v_customer_by_segment, not a phantom table named
-- after the qualified call. Expected three rows, all from the wildcard (`*`) onto the
-- caller's three columns.
SELECT replace(cl.source_guid, 'clickhouse-dev-1;', '') AS source_relation,
       cl.source_column, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid = 'clickhouse-dev-1;e2e_dwd;;v_customer_gold'
ORDER BY 1, 3, 2;

-- Must be empty: any other source GUID (the old shape was a table literally named
-- `e2e_dwd.v_customer_by_segment`) or any target other than the caller's three columns.
SELECT DISTINCT cl.source_guid, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid = 'clickhouse-dev-1;e2e_dwd;;v_customer_gold'
  AND (cl.source_guid <> 'clickhouse-dev-1;e2e_dwd;;v_customer_by_segment'
       OR cl.target_column NOT IN ('customer_id', 'customer_name', 'lifetime_net'))
ORDER BY 1, 2;

\echo ''
\echo '=== 55. the ClickHouse gap set is the two documented wildcard-transformer views and nothing else'
-- Must read 2 / e2e_ads;;v_gap_apply, e2e_ads;;v_gap_replace / the two "a wildcard
-- transformer" messages. Attached statements are not analysed objects here (section 34
-- gates their errors), the dictionary has no analysis row at all (section 56), and the
-- count covers the three fixture databases only.
SELECT count(*) AS analysed_clickhouse_objects_with_a_gap,
       string_agg(replace(meta_guid, 'clickhouse-dev-1;', ''), ', ' ORDER BY meta_guid) AS objects,
       string_agg(DISTINCT error_message, ' | ' ORDER BY error_message) AS messages
FROM column_lineage_version
WHERE split_part(meta_guid, ';', 1) = 'clickhouse-dev-1'
  AND split_part(meta_guid, ';', 2) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads')
  AND meta_type IN (5, 6)
  AND error_message IS NOT NULL;

\echo ''
\echo '=== 56. ClickHouse schema-sync metadata: engines, columns, generated values, sorting keys, indexes and partitions'
-- Six tables are expected: the two landing tables, the native event source and the three
-- e2e_ads targets. Columns are 25 / 14 / 13 for dwd_customer_360 / ads_daily_sales /
-- event_props (the PostgreSQL columns plus the two generated columns in the first case);
-- indexes 2 / 2 / 1; partitions 5 / 15 / 3 (the partition key's own values: the five
-- customer segments, the fifteen months, the three event months). The three target
-- tables are unpartitioned: ads_daily_refresh and ads_event_totals hold 3 columns each and
-- ads_region_revenue 4. Every sorting key and comment below is what 10_ods_ddl.sql
-- declared.
SELECT replace(r.guid, 'clickhouse-dev-1;', '') AS table_guid,
       r.metadata -> 'tableMetadata' ->> 'engine' AS engine,
       jsonb_array_length(r.metadata -> 'tableMetadata' -> 'columns') AS columns,
       jsonb_array_length(coalesce(r.metadata -> 'tableMetadata' -> 'indexes', '[]'::jsonb)) AS indexes,
       jsonb_array_length(coalesce(r.metadata -> 'tableMetadata' -> 'partitions', '[]'::jsonb)) AS partitions,
       r.metadata -> 'tableMetadata' -> 'sortingKeys' AS sorting_keys,
       r.metadata -> 'tableMetadata' ->> 'comment' AS comment
FROM meta_registry_resource r
WHERE r.guid IN ('clickhouse-dev-1;e2e_ods;;dwd_customer_360',
                 'clickhouse-dev-1;e2e_ods;;ads_daily_sales',
                 'clickhouse-dev-1;e2e_ods;;event_props',
                 'clickhouse-dev-1;e2e_ads;;ads_region_revenue',
                 'clickhouse-dev-1;e2e_ads;;ads_daily_refresh',
                 'clickhouse-dev-1;e2e_ads;;ads_event_totals')
ORDER BY 1;

-- The data-skipping indexes, with the engine's own type spelling (`set`, not `set(8)`).
-- Expected five rows: idx_band set / idx_net_amount minmax on ads_daily_sales, idx_net
-- minmax / idx_segment set on dwd_customer_360, idx_user minmax on event_props.
SELECT replace(r.guid, 'clickhouse-dev-1;', '') AS table_guid,
       i.value ->> 'name' AS index_name,
       i.value ->> 'type' AS index_type,
       i.value -> 'expressions' AS expressions
FROM meta_registry_resource r
CROSS JOIN LATERAL jsonb_array_elements(r.metadata -> 'tableMetadata' -> 'indexes') AS i(value)
WHERE r.guid IN ('clickhouse-dev-1;e2e_ods;;dwd_customer_360',
                 'clickhouse-dev-1;e2e_ods;;ads_daily_sales',
                 'clickhouse-dev-1;e2e_ods;;event_props')
ORDER BY 1, 2;

-- The columns that carry the metadata this fixture pins: every Nullable() column (5),
-- every DEFAULT/MATERIALIZED/ALIAS expression (5), every commented column (7) and the
-- complex typed columns (UUID, DateTime64(3), Map, Array, Tuple, Enum8). Expected 23
-- rows, in table and position order:
--   ads_daily_sales: net_line_amount (Decimal(16, 2), comment), avg_line_amount and
--     order_share_pct Nullable, revenue_band LowCardinality(String) with comment
--   dwd_customer_360: customer_id/lifetime_net/customer_segment comments, the two
--     Nullable decimals, net_band TYPE_STORED multiIf(...), customer_label
--     TYPE_VIRTUAL concat(...)
--   event_props: event_id UUID, event_time DateTime64(3), event_type comment,
--     props Map(String, String), tags Array(String), geo Tuple(String, Float64),
--     value comment, flag Nullable(UInt8), kind Enum8('view' = 1, 'click' = 2,
--     'buy' = 3), is_buy DEFAULT 0, created_day TYPE_STORED toDate(event_time),
--     label TYPE_VIRTUAL concat(event_type, ':', toString(user_id))
SELECT replace(r.guid, 'clickhouse-dev-1;', '') AS table_guid,
       c.value ->> 'name' AS column_name,
       c.value ->> 'type' AS column_type,
       coalesce(c.value ->> 'nullable', 'false') AS nullable,
       coalesce(c.value ->> 'default', '') AS default_expression,
       coalesce(c.value -> 'generation' ->> 'type', '') AS generation_type,
       coalesce(c.value -> 'generation' ->> 'expression', '') AS generation_expression,
       coalesce(c.value ->> 'comment', '') AS comment
FROM meta_registry_resource r
CROSS JOIN LATERAL jsonb_array_elements(r.metadata -> 'tableMetadata' -> 'columns') AS c(value)
WHERE r.guid IN ('clickhouse-dev-1;e2e_ods;;dwd_customer_360',
                 'clickhouse-dev-1;e2e_ods;;ads_daily_sales',
                 'clickhouse-dev-1;e2e_ods;;event_props')
  AND (coalesce(c.value ->> 'nullable', 'false') = 'true'
       OR c.value ->> 'default' IS NOT NULL
       OR c.value -> 'generation' IS NOT NULL
       OR coalesce(c.value ->> 'comment', '') <> ''
       OR c.value ->> 'type' IN ('UUID', 'DateTime64(3)', 'Map(String, String)',
                                 'Array(String)', 'Tuple(String, Float64)',
                                 'Enum8(''view'' = 1, ''click'' = 2, ''buy'' = 3)'))
ORDER BY 1, (c.value ->> 'position')::int;

-- Must read 0, 0, 0, 0: the schema sync has no metadata model for a dictionary and skips
-- it, so e2e_ods.kind_dict is in neither the registry nor the lineage, and no table row
-- in the three databases carries the Dictionary engine.
SELECT (SELECT count(*) FROM meta_registry_resource
        WHERE guid = 'clickhouse-dev-1;e2e_ods;;kind_dict') AS dictionary_registry_rows,
       (SELECT count(*) FROM column_lineage
        WHERE meta_guid = 'clickhouse-dev-1;e2e_ods;;kind_dict') AS dictionary_lineage_rows,
       (SELECT count(*) FROM column_lineage_version
        WHERE meta_guid = 'clickhouse-dev-1;e2e_ods;;kind_dict') AS dictionary_analysis_rows,
       (SELECT count(*) FROM meta_registry_resource
        WHERE split_part(guid, ';', 1) = 'clickhouse-dev-1'
          AND split_part(guid, ';', 2) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads')
          AND metadata -> 'tableMetadata' ->> 'engine' = 'Dictionary') AS dictionary_engine_rows;

\echo ''
\echo '=== 57. every source of a ClickHouse analyzer edge is a registered object'
-- Must be empty. The analyzer only ever records a relation it resolved, so a source
-- here that the registry does not know is a name it invented (the unqualified
-- parameterized call used to resolve to a phantom table). Attached statements count as
-- analyzed objects here: their statement GUID is a registry row too. External datasets
-- are excluded because section 49 is the gate for those.
SELECT DISTINCT cl.meta_guid, cl.source_guid
FROM column_lineage cl
WHERE split_part(cl.meta_guid, ';', 1) = 'clickhouse-dev-1'
  AND split_part(cl.meta_guid, ';', 2) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads')
  AND cl.meta_type IN (5, 6, 18)
  AND cl.source_guid NOT LIKE 'external:%'
  AND NOT EXISTS (SELECT 1 FROM meta_registry_resource m WHERE m.guid = cl.source_guid)
ORDER BY 1, 2;

\echo ''
\echo '=== 58. the attached ClickHouse statements write every target they name'
-- Section 33 lists the edges. The runner stores an attached statement as two edge sets:
-- the source table's column -> the statement (target_guid = the statement's meta_guid,
-- target_column = the column the statement writes), and the statement -> the target
-- table (source_guid = the statement's meta_guid, source_column = target_column = that
-- same column). This section pins both sides. Through their targets the four statements
-- write one table each (ads_event_totals for the two inserts, dwd_customer_360 for the
-- ALTER UPDATE, event_props for the ALTER DELETE), 3 + 3 + 1 + 1 value columns; the
-- WITH-INSERT's row-influence edge (`value > 0`, empty target column) decides rows, not
-- a column, and is left out of the count. Expected four rows:
--   e2e-dml-clickhouse-delete       1 table, 1 column  (event_props.__deletion__)
--   e2e-dml-clickhouse-insert       1 table, 3 columns (event_type, total, date)
--   e2e-dml-clickhouse-update       1 table, 1 column  (dwd_customer_360.lifetime_net)
--   e2e-dml-clickhouse-with-insert  1 table, 3 columns (event_type, total, date)
SELECT replace(split_part(cl.meta_guid, ';', 4), '__manual_sql__/', '') AS statement,
       count(DISTINCT cl.target_guid) AS targets,
       count(DISTINCT cl.source_column || '|' || cl.target_column)
         FILTER (WHERE cl.target_column <> '') AS column_edges
FROM column_lineage cl
WHERE cl.meta_guid LIKE 'clickhouse-dev-1;%;;__manual_sql__/e2e-dml-clickhouse-%'
  AND split_part(cl.meta_guid, ';', 2) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads')
  AND cl.target_guid NOT LIKE '%__manual_sql__%'
GROUP BY 1 ORDER BY 1;

-- The recovered mapping: the edge from the source table's column into the statement
-- carries the column the statement writes. Expected nine rows:
--   delete:       event_props.value -> __deletion__ [DELETE]
--   insert:       event_props.event_type -> event_type []
--                 event_props.value -> total [AGGREGATE SUM]
--                 event_props.event_time -> date [AGGREGATE MAX]
--   update:       dwd_customer_360.lifetime_net -> lifetime_net [OPERATOR]
--   with-insert:  the same three value edges as insert, plus
--                 event_props.value -> (empty target column) [FILTER] for the CTE's
--                 `value > 0` row influence
SELECT replace(split_part(cl.meta_guid, ';', 4), '__manual_sql__/', '') AS statement,
       cl.source_guid, cl.source_column, cl.target_column,
       coalesce(cl.transformation -> 0 ->> 'operation', '') AS operation,
       coalesce(cl.transformation -> 0 ->> 'function_name', '') AS function_name
FROM column_lineage cl
WHERE cl.meta_guid LIKE 'clickhouse-dev-1;%;;__manual_sql__/e2e-dml-clickhouse-%'
  AND split_part(cl.meta_guid, ';', 2) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads')
  AND cl.target_guid LIKE '%__manual_sql__%'
ORDER BY 1, 3, 4, 2;

-- Must be empty: in the recovered mapping of the two inserts, event_type -> event_type,
-- value -> total and event_time -> date are the only column pairs (the empty target
-- column is the row-influence marker). A source paired with any other target column is
-- the shifted mapping the dropped `date` used to produce. Scoped to the two insert
-- statements: the DELETE and UPDATE mappings are legitimate pairs with other names. The edges into the target table
-- are the statement's own columns mapped onto themselves (source_column = target_column),
-- which is the shape the summary above counts; the mapping is on these first edges.
SELECT replace(split_part(cl.meta_guid, ';', 4), '__manual_sql__/', '') AS statement,
       cl.source_guid, cl.source_column, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid IN ('clickhouse-dev-1;e2e_ads;;__manual_sql__/e2e-dml-clickhouse-insert',
                       'clickhouse-dev-1;e2e_ads;;__manual_sql__/e2e-dml-clickhouse-with-insert')
  AND cl.target_guid LIKE '%__manual_sql__%'
  AND cl.target_column <> ''
  AND NOT ((cl.source_column = 'event_type' AND cl.target_column = 'event_type')
           OR (cl.source_column = 'value' AND cl.target_column = 'total')
           OR (cl.source_column = 'event_time' AND cl.target_column = 'date'))
ORDER BY 1, 2, 3;

-- Must be empty: every edge the statements write into their target tables carries the
-- same column name on both sides (the statement's output is the target's column), and
-- for the two inserts those columns are event_type, total and date — `date` present.
SELECT replace(split_part(cl.meta_guid, ';', 4), '__manual_sql__/', '') AS statement,
       cl.source_column, cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid LIKE 'clickhouse-dev-1;%;;__manual_sql__/e2e-dml-clickhouse-%'
  AND split_part(cl.meta_guid, ';', 2) IN ('e2e_ods', 'e2e_dwd', 'e2e_ads')
  AND cl.target_guid = 'clickhouse-dev-1;e2e_ads;;ads_event_totals'
  AND cl.target_column <> ''
  AND (cl.source_column <> cl.target_column
       OR cl.target_column NOT IN ('event_type', 'total', 'date'))
ORDER BY 1, 2, 3;

\echo ''
\echo '=== 59. the dbt branch: OpenLineage tasks (integration DBT)'
-- e2e_11 runs dbt twice: the first build creates the incremental fact table and
-- the second exercises its incremental path. The wrapper job keeps the name
-- OPENLINEAGE_DBT_JOB_NAME gives it (e2e_dbt_build); each model is a MODEL task
-- named by database, schema, project and model, e.g.
-- e2e.e2e_dbt.e2e_dbt.fct_orders.build.run. Tests are TEST tasks, counted in
-- section 62. Expected: one JOB row and five MODEL rows, each
-- with run_count 2; the model rows also have lineage_run_count 2, while the
-- wrapper carries no datasets.
SELECT job_type, job_name, integration, run_count, lineage_run_count
FROM openlineage_task
WHERE job_namespace = 'e2e-dbt' AND integration = 'DBT'
  AND job_type IN ('JOB', 'MODEL', 'SNAPSHOT')
ORDER BY job_type, job_name;

-- Must be empty: a wrapper or model task is missing, or is not named the way
-- artifact mode names it for `dbt build`.
WITH expected(job_type, job_name) AS (
  VALUES
    ('JOB', 'e2e_dbt_build'),
    ('MODEL', 'e2e.e2e_dbt.e2e_dbt.stg_customers.build.run'),
    ('MODEL', 'e2e.e2e_dbt.e2e_dbt.stg_orders.build.run'),
    ('MODEL', 'e2e.e2e_dbt.e2e_dbt.dim_customers.build.run'),
    ('MODEL', 'e2e.e2e_dbt.e2e_dbt.fct_orders.build.run'),
    ('MODEL', 'e2e.e2e_dbt.e2e_dbt.mart_daily_sales.build.run')
)
SELECT e.job_type, e.job_name
FROM expected e
WHERE NOT EXISTS (
  SELECT 1 FROM openlineage_task t
  WHERE t.job_namespace = 'e2e-dbt'
    AND t.job_type = e.job_type
    AND t.job_name = e.job_name
    AND t.integration = 'DBT'
)
ORDER BY 1, 2;

\echo ''
\echo '=== 60. dbt model edges are column-level and read only their expected inputs'
-- A model event carries compiled SQL (a SELECT with no stored target) and dbt's
-- output columnLineage facet. The analyzer cannot anchor that SELECT, so the
-- platform uses the producer's column mapping before the table-level fallback;
-- this section pins that. A row-influence edge (join or filter key) keeps its
-- source column and an empty target column, as it does for any view; a
-- table-level edge names neither column. Expected: five targets, no table-level
-- edge.
SELECT target_guid,
       count(*) AS edges,
       count(*) FILTER (WHERE source_column = '' AND target_column = '') AS table_level_edges,
       count(DISTINCT source_guid) AS source_relations
FROM column_lineage
WHERE target_guid LIKE 'test-pg-1;e2e;e2e_dbt;%'
  AND meta_guid LIKE 'openlineage:%'
GROUP BY 1 ORDER BY 1;

-- Must be empty: a model event edge degraded to table-level. The fallback uses
-- the columnLineage facet, so the event must not end as an input/output pair.
SELECT target_guid, source_guid, source_column, target_column
FROM column_lineage
WHERE target_guid LIKE 'test-pg-1;e2e;e2e_dbt;%'
  AND meta_guid LIKE 'openlineage:%'
  AND source_column = ''
  AND target_column = ''
ORDER BY 1, 2;

-- Must be empty: a dbt model edge whose source is not one of its declared inputs
-- (the source tables and refs the model names).
WITH expected(target, source) AS (
  VALUES
    ('test-pg-1;e2e;e2e_dbt;stg_customers', 'test-pg-1;e2e;e2e_ods;customers'),
    ('test-pg-1;e2e;e2e_dbt;stg_orders', 'test-pg-1;e2e;e2e_ods;orders'),
    ('test-pg-1;e2e;e2e_dbt;dim_customers', 'test-pg-1;e2e;e2e_dbt;stg_customers'),
    ('test-pg-1;e2e;e2e_dbt;dim_customers', 'test-pg-1;e2e;e2e_ods;regions'),
    ('test-pg-1;e2e;e2e_dbt;fct_orders', 'test-pg-1;e2e;e2e_dbt;stg_orders'),
    ('test-pg-1;e2e;e2e_dbt;fct_orders', 'test-pg-1;e2e;e2e_ods;order_items'),
    ('test-pg-1;e2e;e2e_dbt;fct_orders', 'test-pg-1;e2e;e2e_ods;payments'),
    ('test-pg-1;e2e;e2e_dbt;fct_orders', 'test-pg-1;e2e;e2e_ods;refunds'),
    ('test-pg-1;e2e;e2e_dbt;mart_daily_sales', 'test-pg-1;e2e;e2e_dbt;fct_orders'),
    ('test-pg-1;e2e;e2e_dbt;mart_daily_sales', 'test-pg-1;e2e;e2e_dbt;dim_customers')
)
SELECT DISTINCT cl.target_guid, cl.source_guid
FROM column_lineage cl
WHERE cl.target_guid LIKE 'test-pg-1;e2e;e2e_dbt;%'
  AND NOT EXISTS (
    SELECT 1 FROM expected e
    WHERE e.target = cl.target_guid AND e.source = cl.source_guid
  )
ORDER BY 1, 2;

-- Must be empty: a declared model input that produced no edge at all. The dbt
-- event and the view analyzer both contribute edges, so every expected pair has
-- to appear at least once.
WITH expected(target, source) AS (
  VALUES
    ('test-pg-1;e2e;e2e_dbt;stg_customers', 'test-pg-1;e2e;e2e_ods;customers'),
    ('test-pg-1;e2e;e2e_dbt;stg_orders', 'test-pg-1;e2e;e2e_ods;orders'),
    ('test-pg-1;e2e;e2e_dbt;dim_customers', 'test-pg-1;e2e;e2e_dbt;stg_customers'),
    ('test-pg-1;e2e;e2e_dbt;dim_customers', 'test-pg-1;e2e;e2e_ods;regions'),
    ('test-pg-1;e2e;e2e_dbt;fct_orders', 'test-pg-1;e2e;e2e_dbt;stg_orders'),
    ('test-pg-1;e2e;e2e_dbt;fct_orders', 'test-pg-1;e2e;e2e_ods;order_items'),
    ('test-pg-1;e2e;e2e_dbt;fct_orders', 'test-pg-1;e2e;e2e_ods;payments'),
    ('test-pg-1;e2e;e2e_dbt;fct_orders', 'test-pg-1;e2e;e2e_ods;refunds'),
    ('test-pg-1;e2e;e2e_dbt;mart_daily_sales', 'test-pg-1;e2e;e2e_dbt;fct_orders'),
    ('test-pg-1;e2e;e2e_dbt;mart_daily_sales', 'test-pg-1;e2e;e2e_dbt;dim_customers')
)
SELECT e.target, e.source
FROM expected e
WHERE NOT EXISTS (
  SELECT 1 FROM column_lineage cl
  WHERE cl.target_guid = e.target AND cl.source_guid = e.source
)
ORDER BY 1, 2;

\echo ''
\echo '=== 61. dbt views have analyzer column edges; dbt tables have no analyzer row'
-- The three dbt views are stored definitions, so the PostgreSQL analyzer adds its
-- own column edges after the schema sync. The two dbt tables have no stored
-- definition; their lineage is the producer's event edges from section 60.
-- Expected: one row per view (meta_type 5, VIEW), no table-level edge.
SELECT meta_guid, meta_type, count(*) AS edges,
       count(*) FILTER (WHERE source_column = '' AND target_column = '') AS table_level_edges
FROM column_lineage
WHERE meta_guid IN (
  'test-pg-1;e2e;e2e_dbt;stg_customers',
  'test-pg-1;e2e;e2e_dbt;stg_orders',
  'test-pg-1;e2e;e2e_dbt;mart_daily_sales'
)
GROUP BY 1, 2 ORDER BY 1;

-- Must be empty: the analyzer must not have produced an analysis row for a dbt
-- table, which has no stored SELECT definition to read.
SELECT meta_guid, meta_type, source_guid, source_column, target_column
FROM column_lineage
WHERE meta_guid IN (
  'test-pg-1;e2e;e2e_dbt;dim_customers',
  'test-pg-1;e2e;e2e_dbt;fct_orders'
)
ORDER BY 1, 3, 4;

\echo ''
\echo '=== 62. dbt OpenLineage runs: only finished runs, with tests recorded'
-- The two builds produce wrapper, model and test runs. Expected: the wrapper JOB
-- has 2 runs; the five MODEL tasks have 2 runs each; TEST tasks are present; no
-- run is left in START or FAIL. dbt tests are OpenLineage TEST runs here, not
-- Metaxisdata Data Quality rules.
SELECT job_type, count(*) AS runs,
       count(*) FILTER (WHERE event_type <> 'COMPLETE') AS non_complete
FROM openlineage_run
WHERE job_namespace = 'e2e-dbt' AND integration = 'DBT'
GROUP BY 1 ORDER BY 1;

-- Must be empty: a dbt run that never finished.
SELECT job_type, job_name, event_type, run_id
FROM openlineage_run
WHERE job_namespace = 'e2e-dbt'
  AND integration = 'DBT'
  AND event_type <> 'COMPLETE'
ORDER BY 1, 2, 4;

-- dbt's generic and singular tests are TEST tasks; their presence is the
-- evidence that `dbt build` actually ran the suite it gates on.
SELECT count(*) AS dbt_test_tasks
FROM openlineage_task
WHERE job_namespace = 'e2e-dbt'
  AND integration = 'DBT'
  AND job_type = 'TEST';

\echo ''
\echo '=== 63. dbt job lineage: task datasets back the job graph and detail'
-- The graph and task detail derive a job's lineage from openlineage_run_dataset,
-- not from column_lineage: a job node connects to the datasets its runs
-- referenced. fct_orders reads its four declared inputs and writes itself; the
-- uniqueness test reads the mart it asserts; the wrapper JOB references none.
SELECT t.job_name, rd.direction, rd.name, count(DISTINCT r.run_id) AS runs
FROM openlineage_task t
JOIN openlineage_run r ON r.task_guid = t.guid
JOIN openlineage_run_dataset rd ON rd.run_pk = r.id
WHERE t.job_namespace = 'e2e-dbt'
  AND t.job_name IN (
    'e2e.e2e_dbt.e2e_dbt.fct_orders.build.run',
    'test.e2e_dbt.assert_mart_daily_sales_unique'
  )
GROUP BY 1, 2, 3
ORDER BY 1, 2, 3;

-- Must be empty: a dbt MODEL/TEST task with no referenced dataset.
SELECT t.job_type, t.job_name
FROM openlineage_task t
LEFT JOIN openlineage_run_dataset rd ON rd.task_guid = t.guid
WHERE t.job_namespace = 'e2e-dbt'
  AND t.job_type IN ('MODEL', 'TEST')
  AND rd.id IS NULL
ORDER BY 1, 2;

-- Must be empty: the wrapper JOB must not claim a dataset of its own.
SELECT t.job_name, rd.direction, rd.name
FROM openlineage_task t
JOIN openlineage_run_dataset rd ON rd.task_guid = t.guid
WHERE t.job_namespace = 'e2e-dbt'
  AND t.job_type = 'JOB'
ORDER BY 1, 2, 3;

-- Must be empty: a declared fct_orders or assertion dataset is missing or
-- reported in the wrong direction. These are the edges the job graph draws.
WITH expected(job_name, direction, name) AS (
  VALUES
    ('e2e.e2e_dbt.e2e_dbt.fct_orders.build.run', 'input', 'e2e.e2e_dbt.stg_orders'),
    ('e2e.e2e_dbt.e2e_dbt.fct_orders.build.run', 'input', 'e2e.e2e_ods.order_items'),
    ('e2e.e2e_dbt.e2e_dbt.fct_orders.build.run', 'input', 'e2e.e2e_ods.payments'),
    ('e2e.e2e_dbt.e2e_dbt.fct_orders.build.run', 'input', 'e2e.e2e_ods.refunds'),
    ('e2e.e2e_dbt.e2e_dbt.fct_orders.build.run', 'output', 'e2e.e2e_dbt.fct_orders'),
    ('test.e2e_dbt.assert_mart_daily_sales_unique', 'input', 'e2e.e2e_dbt.mart_daily_sales')
)
SELECT e.job_name, e.direction, e.name
FROM expected e
WHERE NOT EXISTS (
  SELECT 1
  FROM openlineage_task t
  JOIN openlineage_run_dataset rd ON rd.task_guid = t.guid
  WHERE t.job_namespace = 'e2e-dbt'
    AND t.job_name = e.job_name
    AND rd.direction = e.direction
    AND rd.name = e.name
)
ORDER BY 1, 2, 3;

\echo ''
\echo '=== 64. Flink branch: two OpenLineage jobs, one JOB task each, finished ABORT'
-- Both Flink jobs are cancelled once their target rows match MySQL, so each
-- run ended at ABORT and the task''s latest run is ABORT. openlineage-flink
-- states the jobType facet on START only; the terminal event carries the
-- processing_engine run facet instead. The platform derives JOB/FLINK from that
-- facet and keeps the START''s integration, processing type, counts and lineage
-- flag across the bare terminal event, so a run stays one JOB task rather than
-- splitting into a JOB START task and an UNSPECIFIED ABORT task. The CDC job is
-- BATCH with no lineage run, the SQL job is STREAMING with every run a lineage
-- run; the counters and latest event below must match the run rows, and a later
-- run adds runs of the same shape.
SELECT t.job_name, t.job_type, t.integration, t.processing_type, t.run_count, t.lineage_run_count,
       r.event_type AS latest_event_type
FROM openlineage_task t
LEFT JOIN openlineage_run r ON r.guid = t.latest_run_guid
WHERE t.job_namespace = 'e2e-flink'
ORDER BY 1;

-- Must be empty: a Flink job that split into a task under another job type, or
-- whose task lost its integration or processing type.
SELECT guid, job_name, job_type, integration, processing_type
FROM openlineage_task
WHERE job_namespace = 'e2e-flink'
  AND (job_type <> 'JOB' OR integration <> 'FLINK' OR processing_type = '')
ORDER BY 1;

-- Must be empty: one of the two Flink jobs is absent.
WITH expected(job_name) AS (
  VALUES ('e2e_flink_cdc_mysql_to_starrocks'), ('e2e_flink_sql_mysql_cdc_to_pg')
)
SELECT e.job_name
FROM expected e
WHERE NOT EXISTS (
  SELECT 1 FROM openlineage_task t
  WHERE t.job_namespace = 'e2e-flink' AND t.job_name = e.job_name AND t.job_type = 'JOB'
)
ORDER BY 1;

-- Must be empty: a Flink task whose job type, integration, processing type,
-- latest event or counters disagree with the expected shape, or a task that is
-- not one of the two Flink jobs. The counters are compared with aggregates over
-- openlineage_run, so a rerun adds runs and both sides move together: the CDC
-- task has no lineage runs and the SQL task has a lineage run for every run.
WITH expected(job_name, processing_type, lineage_runs) AS (
  VALUES
    ('e2e_flink_cdc_mysql_to_starrocks', 'BATCH', FALSE),
    ('e2e_flink_sql_mysql_cdc_to_pg', 'STREAMING', TRUE)
),
counts AS (
  SELECT t.guid,
         count(r.id) AS runs
  FROM openlineage_task t
  LEFT JOIN openlineage_run r ON r.task_guid = t.guid
  WHERE t.job_namespace = 'e2e-flink'
  GROUP BY t.guid
)
SELECT t.guid, t.job_name, t.job_type, t.integration, t.processing_type,
       t.run_count, t.lineage_run_count, latest.event_type AS latest_event_type
FROM openlineage_task t
LEFT JOIN expected e ON e.job_name = t.job_name
LEFT JOIN counts c ON c.guid = t.guid
LEFT JOIN openlineage_run latest ON latest.guid = t.latest_run_guid
WHERE t.job_namespace = 'e2e-flink'
  AND (e.job_name IS NULL
       OR t.job_type <> 'JOB'
       OR t.integration <> 'FLINK'
       OR t.processing_type IS DISTINCT FROM e.processing_type
       OR t.run_count <> c.runs
       OR t.lineage_run_count <> CASE WHEN e.lineage_runs THEN c.runs ELSE 0 END
       OR latest.event_type IS DISTINCT FROM 'ABORT')
ORDER BY 1;

-- The run rows: each row is one distinct run shape; the CDC job is
-- ABORT/FLINK/BATCH/0/0/f and the SQL job ABORT/FLINK/STREAMING/1/1/t. A rerun
-- adds another run of each shape.
SELECT job_name, event_type, integration, processing_type, input_count, output_count, has_lineage, count(*) AS runs
FROM openlineage_run
WHERE job_namespace = 'e2e-flink'
GROUP BY 1, 2, 3, 4, 5, 6, 7
ORDER BY 1;

-- Must be empty: a Flink run that did not end at ABORT, or whose per-run job
-- type, integration or per-job processing type disagrees. Both jobs are
-- cancelled, so ABORT is the only expected terminal state; a rerun adds runs of
-- the same shape.
WITH expected(job_name, processing_type) AS (
  VALUES
    ('e2e_flink_cdc_mysql_to_starrocks', 'BATCH'),
    ('e2e_flink_sql_mysql_cdc_to_pg', 'STREAMING')
)
SELECT r.job_name, r.run_id, r.event_type, r.job_type, r.integration, r.processing_type
FROM openlineage_run r
LEFT JOIN expected e ON e.job_name = r.job_name
WHERE r.job_namespace = 'e2e-flink'
  AND (r.event_type <> 'ABORT'
       OR r.job_type <> 'JOB'
       OR r.integration <> 'FLINK'
       OR e.processing_type IS NULL
       OR r.processing_type IS DISTINCT FROM e.processing_type)
ORDER BY 1, 2;

-- Must be empty: a SQL run whose START datasets, counts or lineage flag did not
-- survive its bare ABORT. This is the shape openlineage-flink sends for every
-- later state, and the platform fix the fixture pins.
SELECT r.job_name, r.run_id, r.event_type, r.has_lineage, r.input_count, r.output_count
FROM openlineage_run r
WHERE r.job_namespace = 'e2e-flink'
  AND r.job_name = 'e2e_flink_sql_mysql_cdc_to_pg'
  AND (r.has_lineage = FALSE OR r.input_count <> 1 OR r.output_count <> 1
       OR NOT EXISTS (SELECT 1 FROM openlineage_run_dataset d WHERE d.run_pk = r.id))
ORDER BY 2;

\echo ''
\echo '=== 65. Flink CDC YAML pipeline: lifecycle only, no dataset lineage (upstream boundary)'
-- Flink 2.x feeds OpenLineage from FLIP-314: a source or sink reports datasets
-- only when it implements LineageVertexProvider. Flink CDC 3.7''s MySQL source
-- and StarRocks sink do not (FLINK-39765 is open, and openlineage-flink 1.56
-- resolves dataset identifiers only for jdbc, kafka and kinesis connectors), so
-- the CDC job''s START carries no inputs or outputs and its job graph has no
-- unbounded source: processingType falls back to BATCH. The eight tables' row
-- movement is verified by the DAG''s verify_counts task; this section pins the
-- lineage boundary the run records.
SELECT count(*) AS cdc_dataset_refs
FROM openlineage_run_dataset
WHERE task_guid = 'openlineage:task:JOB:e2e-flink:e2e_flink_cdc_mysql_to_starrocks';

-- Must be empty: any lineage edge claiming the CDC job reads or writes a dataset.
SELECT meta_guid, meta_type, source_guid, target_guid
FROM column_lineage
WHERE meta_guid = 'openlineage:task:JOB:e2e-flink:e2e_flink_cdc_mysql_to_starrocks'
   OR meta_guid LIKE 'openlineage:run:JOB:e2e-flink:e2e_flink_cdc_mysql_to_starrocks:%'
ORDER BY 1, 3, 4;

-- Must be empty: a CDC run that claimed lineage it has no dataset for.
SELECT job_name, run_id, has_lineage, input_count, output_count
FROM openlineage_run
WHERE job_namespace = 'e2e-flink'
  AND job_name = 'e2e_flink_cdc_mysql_to_starrocks'
  AND (has_lineage = TRUE OR input_count <> 0 OR output_count <> 0)
ORDER BY 2;

\echo ''
\echo '=== 66. Flink SQL job: the START datasets survive the bare ABORT'
-- The JDBC sink resolves to the registered PostgreSQL table through
-- postgres://127.0.0.1:5432 + e2e.e2e_flink.customers; the mysql-cdc source has
-- no OpenLineage identifier visitor, so its dataset is the external Flink SQL
-- table with an empty namespace. Both START datasets carry 13-field schema
-- facets and no columnLineage facet: the same-name column edges below are the
-- platform's schema inference, stored when START arrives and kept through the
-- bare ABORT.
SELECT direction, namespace, name, dataset_guid, dataset_type
FROM openlineage_run_dataset
WHERE task_guid = 'openlineage:task:JOB:e2e-flink:e2e_flink_sql_mysql_cdc_to_pg'
GROUP BY 1, 2, 3, 4, 5
ORDER BY 1;

-- Must be empty: the SQL job has no persisted run. Section 64 already checks the
-- task and its counters; this keeps the per-run gates below from passing
-- vacuously when this section is read on its own.
SELECT 'e2e_flink_sql_mysql_cdc_to_pg' AS job_name
WHERE NOT EXISTS (
  SELECT 1 FROM openlineage_run
  WHERE job_namespace = 'e2e-flink' AND job_name = 'e2e_flink_sql_mysql_cdc_to_pg'
);

-- Must be empty: a SQL run missing its input or output reference, or carrying a
-- different dataset for that direction. Every run must name the external
-- mysql-cdc input and the PostgreSQL table output.
WITH expected(direction, dataset_guid) AS (
  VALUES
    ('input', 'external::default_catalog.default_database.mysql_cdc_customers'),
    ('output', 'test-pg-1;e2e;e2e_flink;customers')
),
runs AS (
  SELECT id, run_id
  FROM openlineage_run
  WHERE job_namespace = 'e2e-flink'
    AND job_name = 'e2e_flink_sql_mysql_cdc_to_pg'
)
SELECT r.run_id, e.direction, e.dataset_guid
FROM runs r
CROSS JOIN expected e
WHERE NOT EXISTS (
  SELECT 1 FROM openlineage_run_dataset d
  WHERE d.run_pk = r.id
    AND d.direction = e.direction
    AND d.dataset_guid = e.dataset_guid
)
ORDER BY 1, 2;

-- The external dataset row the mysql-cdc source resolves to: namespace is the
-- empty string and the name is the Flink catalog path of the SQL table.
SELECT guid, namespace, name, dataset_type
FROM external_dataset
WHERE guid = 'external::default_catalog.default_database.mysql_cdc_customers';

-- Must be empty: the external dataset row is missing, or does not carry the
-- empty namespace and catalog path the mysql-cdc source sends.
WITH expected(guid, namespace, name) AS (
  VALUES
    ('external::default_catalog.default_database.mysql_cdc_customers', '', 'default_catalog.default_database.mysql_cdc_customers')
)
SELECT e.guid, e.namespace, e.name
FROM expected e
WHERE NOT EXISTS (
  SELECT 1 FROM external_dataset d
  WHERE d.guid = e.guid AND d.namespace = e.namespace AND d.name = e.name
)
ORDER BY 1;

-- Job edges: the external input -> job, and the job -> PostgreSQL table.
SELECT source_guid, target_guid
FROM column_lineage
WHERE meta_guid = 'openlineage:task:JOB:e2e-flink:e2e_flink_sql_mysql_cdc_to_pg'
ORDER BY 1, 2;

-- Must be empty: a missing or unexpected job edge.
WITH expected(source_guid, target_guid) AS (
  VALUES
    ('external::default_catalog.default_database.mysql_cdc_customers', 'openlineage:task:JOB:e2e-flink:e2e_flink_sql_mysql_cdc_to_pg'),
    ('openlineage:task:JOB:e2e-flink:e2e_flink_sql_mysql_cdc_to_pg', 'test-pg-1;e2e;e2e_flink;customers')
)
SELECT e.source_guid, e.target_guid
FROM expected e
WHERE NOT EXISTS (
  SELECT 1 FROM column_lineage cl
  WHERE cl.meta_guid = 'openlineage:task:JOB:e2e-flink:e2e_flink_sql_mysql_cdc_to_pg'
    AND cl.source_guid = e.source_guid AND cl.target_guid = e.target_guid
)
UNION ALL
SELECT cl.source_guid, cl.target_guid
FROM column_lineage cl
WHERE cl.meta_guid = 'openlineage:task:JOB:e2e-flink:e2e_flink_sql_mysql_cdc_to_pg'
  AND NOT EXISTS (
    SELECT 1 FROM expected e
    WHERE e.source_guid = cl.source_guid AND e.target_guid = cl.target_guid
  )
ORDER BY 1, 2;

-- Column edges: one per customers column per run; the total grows with each run.
SELECT count(*) AS edges,
       count(DISTINCT source_column) AS columns,
       count(*) FILTER (WHERE source_column = '' OR target_column = '') AS empty_endpoint
FROM column_lineage
WHERE meta_guid LIKE 'openlineage:run:JOB:e2e-flink:e2e_flink_sql_mysql_cdc_to_pg:%'
  AND meta_type = 100;

-- Must be empty: an edge without both columns (a table-level fallback), a
-- renamed column, or an edge to another relation.
SELECT meta_guid, source_guid, source_column, target_guid, target_column
FROM column_lineage
WHERE meta_guid LIKE 'openlineage:run:JOB:e2e-flink:e2e_flink_sql_mysql_cdc_to_pg:%'
  AND (source_guid <> 'external::default_catalog.default_database.mysql_cdc_customers'
       OR target_guid <> 'test-pg-1;e2e;e2e_flink;customers'
       OR source_column = '' OR target_column = ''
       OR source_column <> target_column)
ORDER BY 1, 3;

-- Must be empty: a SQL run missing any of the 13 same-name column edges. The two
-- sides are identically named on purpose; a renamed or dropped column, or a run
-- that lost a column, would show here.
WITH expected(column_name) AS (
  VALUES
    ('customer_id'), ('customer_code'), ('full_name'), ('email'), ('phone'), ('city'),
    ('country'), ('signup_date'), ('status'), ('loyalty_tier'), ('credit_limit'),
    ('created_at'), ('updated_at')
),
runs AS (
  SELECT guid, run_id
  FROM openlineage_run
  WHERE job_namespace = 'e2e-flink'
    AND job_name = 'e2e_flink_sql_mysql_cdc_to_pg'
)
SELECT r.run_id, e.column_name
FROM runs r
CROSS JOIN expected e
WHERE NOT EXISTS (
  SELECT 1 FROM column_lineage cl
  WHERE cl.meta_guid = r.guid
    AND cl.meta_type = 100
    AND cl.source_guid = 'external::default_catalog.default_database.mysql_cdc_customers'
    AND cl.target_guid = 'test-pg-1;e2e;e2e_flink;customers'
    AND cl.source_column = e.column_name
    AND cl.target_column = e.column_name
)
ORDER BY 1, 2;

-- Must be empty: a SQL run whose column edges are not 13 in number. The per-run
-- expected-column gate above and the endpoint/rename gate make the set exact.
SELECT r.run_id, count(cl.id) AS edges
FROM openlineage_run r
LEFT JOIN column_lineage cl ON cl.meta_guid = r.guid AND cl.meta_type = 100 AND cl.source_column <> '' AND cl.target_column <> ''
WHERE r.job_namespace = 'e2e-flink' AND r.job_name = 'e2e_flink_sql_mysql_cdc_to_pg'
GROUP BY 1
HAVING count(cl.id) <> 13
ORDER BY 1;

-- Must be empty: a target column that is not a registered column of the PG table.
SELECT DISTINCT cl.target_column
FROM column_lineage cl
WHERE cl.meta_guid LIKE 'openlineage:run:JOB:e2e-flink:e2e_flink_sql_mysql_cdc_to_pg:%'
  AND cl.target_column <> ''
  AND NOT EXISTS (
    SELECT 1 FROM meta_registry_resource m
    WHERE m.guid = 'test-pg-1;e2e;e2e_flink;customers;' || cl.target_column
  )
ORDER BY 1;

\echo ''
\echo '=== 67. Flink-created targets are registered metadata objects'
-- The CDC pipeline''s StarRocks tables and the SQL job''s PostgreSQL table are
-- created by Flink, not by fixture SQL; the schema sync after the chain has to
-- register them or their names cannot resolve to objects. The gates below pin
-- the exact shape: PostgreSQL e2e_flink has its schema, the customers table and
-- 13 columns (15 rows); StarRocks e2e_flink has its database, schema and eight
-- tables, with the table columns synced too. The printed counts are the evidence
-- to read; the "must be empty" checks are the gates.
SELECT count(*) FILTER (WHERE guid LIKE 'test-pg-1;e2e;e2e_flink;customers;%' AND object_type = 7) AS pg_columns,
       count(*) FILTER (WHERE guid = 'test-pg-1;e2e;e2e_flink' OR guid LIKE 'test-pg-1;e2e;e2e_flink;%') AS pg_rows,
       count(*) FILTER (WHERE (guid = 'starrocks-dev-1;e2e_flink' OR guid LIKE 'starrocks-dev-1;e2e_flink;%') AND object_type = 4) AS starrocks_tables,
       count(*) FILTER (WHERE (guid = 'starrocks-dev-1;e2e_flink' OR guid LIKE 'starrocks-dev-1;e2e_flink;%') AND object_type IN (2, 3)) AS starrocks_database_rows
FROM meta_registry_resource;

-- Must be empty: the target registry row counts are not the exact expected
-- shape. Rerun-safe: the sync updates the same rows, so repeat runs do not add
-- objects.
WITH counts AS (
  SELECT
    (SELECT count(*) FROM meta_registry_resource WHERE guid = 'test-pg-1;e2e;e2e_flink' AND object_type = 3) AS pg_schemas,
    (SELECT count(*) FROM meta_registry_resource WHERE guid = 'test-pg-1;e2e;e2e_flink;customers' AND object_type = 4) AS pg_tables,
    (SELECT count(*) FROM meta_registry_resource WHERE guid LIKE 'test-pg-1;e2e;e2e_flink;customers;%' AND object_type = 7) AS pg_columns,
    (SELECT count(*) FROM meta_registry_resource WHERE guid = 'test-pg-1;e2e;e2e_flink' OR guid LIKE 'test-pg-1;e2e;e2e_flink;%') AS pg_rows,
    (SELECT count(*) FROM meta_registry_resource WHERE (guid = 'starrocks-dev-1;e2e_flink' OR guid LIKE 'starrocks-dev-1;e2e_flink;%') AND object_type = 4) AS starrocks_tables,
    (SELECT count(*) FROM meta_registry_resource WHERE (guid = 'starrocks-dev-1;e2e_flink' OR guid LIKE 'starrocks-dev-1;e2e_flink;%') AND object_type IN (2, 3)) AS starrocks_database_rows
)
SELECT * FROM counts
WHERE pg_schemas <> 1 OR pg_tables <> 1 OR pg_columns <> 13 OR pg_rows <> 15
   OR starrocks_tables <> 8 OR starrocks_database_rows <> 2;

-- Must be empty: the PostgreSQL e2e_flink schema is not exactly the schema row,
-- the customers table and its 13 columns; a missing row, a wrong object type or
-- an unexpected row under the schema would show here.
WITH expected(guid, object_type) AS (
  VALUES
    ('test-pg-1;e2e;e2e_flink', 3),
    ('test-pg-1;e2e;e2e_flink;customers', 4),
    ('test-pg-1;e2e;e2e_flink;customers;customer_id', 7),
    ('test-pg-1;e2e;e2e_flink;customers;customer_code', 7),
    ('test-pg-1;e2e;e2e_flink;customers;full_name', 7),
    ('test-pg-1;e2e;e2e_flink;customers;email', 7),
    ('test-pg-1;e2e;e2e_flink;customers;phone', 7),
    ('test-pg-1;e2e;e2e_flink;customers;city', 7),
    ('test-pg-1;e2e;e2e_flink;customers;country', 7),
    ('test-pg-1;e2e;e2e_flink;customers;signup_date', 7),
    ('test-pg-1;e2e;e2e_flink;customers;status', 7),
    ('test-pg-1;e2e;e2e_flink;customers;loyalty_tier', 7),
    ('test-pg-1;e2e;e2e_flink;customers;credit_limit', 7),
    ('test-pg-1;e2e;e2e_flink;customers;created_at', 7),
    ('test-pg-1;e2e;e2e_flink;customers;updated_at', 7)
)
SELECT 'missing_or_wrong_type' AS problem, e.guid, e.object_type
FROM expected e
WHERE NOT EXISTS (
  SELECT 1 FROM meta_registry_resource m
  WHERE m.guid = e.guid AND m.object_type = e.object_type
)
UNION ALL
SELECT 'unexpected', m.guid, m.object_type
FROM meta_registry_resource m
WHERE (m.guid = 'test-pg-1;e2e;e2e_flink' OR m.guid LIKE 'test-pg-1;e2e;e2e_flink;%')
  AND NOT EXISTS (
    SELECT 1 FROM expected e WHERE e.guid = m.guid AND e.object_type = m.object_type
  )
ORDER BY 1, 2;

-- Must be empty: the StarRocks e2e_flink target is not exactly the database row,
-- the schema row and the eight tables; a missing row, a wrong object type or an
-- unexpected database/schema/table under e2e_flink would show here.
WITH expected(guid, object_type) AS (
  VALUES
    ('starrocks-dev-1;e2e_flink', 2),
    ('starrocks-dev-1;e2e_flink;', 3),
    ('starrocks-dev-1;e2e_flink;;customers', 4),
    ('starrocks-dev-1;e2e_flink;;orders', 4),
    ('starrocks-dev-1;e2e_flink;;order_items', 4),
    ('starrocks-dev-1;e2e_flink;;payments', 4),
    ('starrocks-dev-1;e2e_flink;;refunds', 4),
    ('starrocks-dev-1;e2e_flink;;products', 4),
    ('starrocks-dev-1;e2e_flink;;regions', 4),
    ('starrocks-dev-1;e2e_flink;;sales_reps', 4)
)
SELECT 'missing_or_wrong_type' AS problem, e.guid, e.object_type
FROM expected e
WHERE NOT EXISTS (
  SELECT 1 FROM meta_registry_resource m
  WHERE m.guid = e.guid AND m.object_type = e.object_type
)
UNION ALL
SELECT 'unexpected', m.guid, m.object_type
FROM meta_registry_resource m
WHERE (m.guid = 'starrocks-dev-1;e2e_flink' OR m.guid LIKE 'starrocks-dev-1;e2e_flink;%')
  AND m.object_type IN (2, 3, 4)
  AND NOT EXISTS (
    SELECT 1 FROM expected e WHERE e.guid = m.guid AND e.object_type = m.object_type
  )
ORDER BY 1, 2;

-- Must be empty: an analysis row for a Flink-created table. A table has no
-- stored definition to analyze; its lineage comes from the OpenLineage event.
SELECT meta_guid, meta_type, error_message
FROM column_lineage_version
WHERE meta_guid LIKE 'test-pg-1;e2e;e2e_flink;%'
   OR meta_guid LIKE 'starrocks-dev-1;e2e_flink;%'
ORDER BY 1;
