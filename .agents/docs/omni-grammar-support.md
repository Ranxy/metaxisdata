# What the pinned grammar reads — Reference

> Maintenance reference for the SQL the analyzers inherit from
> `github.com/bytebase/omni`. A statement an analyzer "cannot do" is either the
> analyzer's gap or the parser's, and only a measurement tells them apart — which is
> why this page exists and why nothing else states it. The defect ledger
> ([omni-upstream-defects.md](omni-upstream-defects.md)) owns what is *wrong* with the
> parser; this page owns how much of each engine's grammar it *covers*, and what the
> coverage cost when it changed.
>
> Re-measure after every omni bump. The numbers are properties of one pin.

## How it was measured

- **Breadth.** Each grammar ships rows its real engine judged:
  `<engine>/parser/testdata/compat.tsv` in the module cache, `expected=accept`. Every
  such row was fed to the previous pin and to the pinned one, and the two verdicts
  compared. Rows dedupe by statement.
- **Analyzer.** The repository's own corpus format — a YAML case with a `catalog`,
  `expected_edges`, `expect_error` and `error_contains` — run through
  `lineage.Analyzer.Analyze` for one engine. Each case is `ok` (edges, nothing dropped),
  `partial` (edges beside `not modelled:` / `unresolved reference` diagnostics) or
  `hard-fail` (nothing usable, in practice a parse error).
- **Engine truth.** A shape the parser refuses is a *loss* only if the engine runs it.
  Every shape named as one below was executed on the pinned container of that engine.

## Breadth

Unique engine-validated statements per grammar, and how many each pin read. A statement
is one row's every field after the rule column, joined back together with tabs: some
statements contain a tab, and splitting on it would count two of them as one.
Unique engine-validated statements per grammar, and how many each pin read. The table
covers the grammars whose tree an analyzer walks. The Hive grammar ships an acceptance
record of its own, counted in the Hive section below rather than here: its analyzer reads
the token stream, so the two comparisons answer different questions and do not add up.

| Engine | Rows | Previous pin | This pin | Gained | Refused by both | Lost |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| PostgreSQL | 6,891 | 6,459 (93.7%) | 6,891 (100%) | 432 | 0 | 0 |
| MySQL | 3,249 | 2,572 (79.2%) | 3,203 (98.6%) | 649 | 28 | 18 |
| TiDB | 34,837 | 28,361 (81.4%) | 34,837 (100%) | 6,476 | 0 | 0 |
| MariaDB | 2,921 | 2,236 (76.5%) | 2,921 (100%) | 685 | 0 | 0 |
| StarRocks | 3,974 | 2,754 (69.3%) | 3,974 (100%) | 1,220 | 0 | 0 |
| Doris | 3,660 | 3,034 (82.9%) | 3,660 (100%) | 626 | 0 | 0 |
| MSSQL | 2,490 | 1,773 (71.2%) | 2,490 (100%) | 717 | 0 | 0 |
| ClickHouse | 1,688 | — | 1,688 (100%) | 1,688 | 0 | 0 |
| **All** | **59,710** | **47,189 (79.0%)** | **59,664 (99.9%)** | **12,493** | **28** | **18** |

ClickHouse is a dash rather than a count in the previous column: the grammar does not
exist at the previous pin, so every row of it is gained.

The 28 MySQL rows the pin still refuses are one thing, not 28: the grammar resolves a
collation name while it parses (`checkCollation`) and answers MySQL's 1273 for a name
its table lacks, so `ALTER DATABASE COLLATE utf8mb4` is refused on the name rather than
read as SQL. MySQL refuses those statements too, which is why they count as neither
coverage nor loss. The 18 "lost" rows are the same lookup applied to statements the
previous pin happened to read.

## Hive

Hive is the one engine whose analyzer does not walk an omni tree: `hive/parser` validates
a statement and keeps no AST, so `backend/plugin/lineage/hive` reads the token stream into
a tree of its own. The breadth table above therefore does not describe Hive's analyzer, and
a statement Hive runs but that tree cannot represent is a reported gap rather than a wrong
edge — `hive/analyze_test.go`'s corpus and `backend-open-items.md` list the shapes.

The grammar's own acceptance record is what the token stream rests on: the Hive package
ships a corpus of 8,719 statements taken from Hive 4.0.1's grammar and records agreement
with the engine on every one at this pin (`hive/parser/testdata/README.md`). Re-check that
record after a bump, then the analyzer's own corpus, which is where a lost token kind shows
up as a changed edge.

## What the upgrade made readable

The families that matter to lineage, by engine. Everything here was a parse failure
before. The shapes that carry lineage have a case asserting their edges; a DDL or
`EXPLAIN` form no analyzer reads has none, because nothing but a future bump depends on it.

- **PostgreSQL** — a parenthesised query as an INSERT source (`INSERT INTO t ((SELECT 1)
  UNION (SELECT 2))`), `ANY`/`ALL`/`SOME` over an array expression or a subquery,
  `MERGE … WHEN NOT MATCHED THEN INSERT … VALUES (…)`, `FETCH`, `SECURITY` clauses.
- **MySQL** — `INSERT … SET a = (SELECT …)`, `VALUES ROW((SELECT …))` as an insert source
  and as a table source, the named `WINDOW w AS (…)` clause, `JSON_TABLE`, and the row
  alias in an upsert (`VALUES (…) AS new ON DUPLICATE KEY UPDATE b = new.a`). Every one
  is a case an earlier AST-field audit recorded as a MySQL-family gap; the grammar now
  produces the field, and the traversal reads it without a change.
- **TiDB** — the widest gain by count, almost all of it DDL and `EXPLAIN`/`ADMIN`
  statements that carry no lineage; `EXPLAIN`'s many forms account for most of the 6,476.
- **MariaDB** — `ALTER`/`DROP` forms, `ANALYZE`, `CALL`, and the `DO` statement.
- **StarRocks** — a view body in every shape (`WITH`, a set operation, a parenthesised
  body, a parenthesised set-operation arm), which the analyzer used to recover with
  `extractViewDDL`; CTAS with `PARTITION BY`/`ORDER BY` before `AS`; a
  `LOAD … INTO TABLE t (a, b)` column list with or without `WITH BROKER`; a tuple-`IN`
  subquery; `INSERT … PROPERTIES(…)`; a materialized view's column list and `INDEX`.
- **Doris** — `LATERAL VIEW` over a derived table, `WITH` before INSERT/UPDATE/DELETE
  (including the clauses the statement reads), `SELECT … INTO OUTFILE`, a mixed VARIANT
  path (`v['a'].b`, `a[1].b`), and every view-body shape; `LOAD`'s `SET`/`WHERE` now
  parse but still carry no column lineage, which is the analyzer's documented gap.
- **MSSQL** — a parenthesised view body and everything from the same rule (nested
  parentheses, a parenthesised set-operation arm, `WITH CHECK OPTION`), and — the one
  real family — **qualified columns inside `PIVOT`/`UNPIVOT`**, which used to be a
  syntax error at the `.` while the unqualified spelling parsed.

## What the grammar refuses

Engine-valid statements the pinned grammar refuses. A refusal is a hard failure with no
edges, so the analyzer recovers these instead of answering with a partial reading; what a
recovery may and may not do is in the analyzers' own
[AGENTS.md](../../backend/plugin/lineage/AGENTS.md). Every recovered shape carries a case
in its dialect's corpus, so a pin that starts reading it turns that case red. A row whose
last column says `hard-fail` is one no analyzer has recovered yet;
[backend-open-items.md](backend-open-items.md) tracks it.

| Engine | Shape | Engine | Analyzer |
| --- | --- | --- | --- |
| Doris | `QUALIFY ROW_NUMBER() OVER (PARTITION BY b) = 1` | returns the row | recovered as a `HAVING` filter |
| Doris | `QUALIFY rn = 1`, naming a select-list alias | returns the row | recovered as a `HAVING` filter |
| Doris | `WITH RECURSIVE c(n) AS (…) SELECT n FROM c` | returns rows | recovered as its anchor arm, with the recursive arm reported as unmodelled |
| Doris | `FROM t, unnest(t.arr) AS u` | returns rows | recovered as a `LATERAL VIEW explode(…)` generator |
| Doris | `insert('abc', 2, 1, 'X')` as a string function | answers `aXc` | recovered by quoting the name so it is not read as a keyword |
| StarRocks | `SELECT * EXCEPT (a) FROM t` and `t.* EXCEPT (a)` | returns the other columns | recovered: the list is cut out and its columns are put back on the star |
| MariaDB | `WITH c AS (…) UPDATE u SET b = (SELECT … FROM c) WHERE …` | updates the row | recovered: the clause is read out of the statement and its CTEs modelled |
| MariaDB | `WITH c AS (…) DELETE FROM u WHERE u.a IN (SELECT …)` | deletes the row | recovered the same way |
| MSSQL | `SELECT * FROM @tv.fn()` | parses | hard-fail |
| ClickHouse | `CREATE MATERIALIZED VIEW … REFRESH EVERY 1 MINUTE … AS …` | refreshes the view | recovered: the refresh clause and the `DEFINER … SQL SECURITY …` tail are blanked, and a `DEPENDS ON` inside the clause is reported |
| ClickHouse | `CREATE MATERIALIZED VIEW name AS …`, with neither `TO` nor `ENGINE` | stores the rows itself | recovered: the keyword is blanked, which leaves a view — the same lineage answer |
| ClickHouse | `CREATE [MATERIALIZED] VIEW … COMMENT 'note' AS …`, including the forms with `TO`, `ENGINE` or a refresh clause | stores the comment | recovered: the top-level `COMMENT` clause is blanked; a column's own `COMMENT` inside the typed list and an identifier named `comment` are left alone |
| ClickHouse | `FROM db.v(1)`, a parameterized view behind a database qualifier, including the server's backticked `db.v(1)` spelling | returns rows | recovered: the qualifier is blanked (the backticked name is split at its dot), and reported when it named another database |
| ClickHouse | `WITH c AS (…) INSERT INTO t [(cols)] SELECT …` | inserts the rows | recovered: the `INSERT INTO …` head is blanked and the rest read as the query it already is, with the target taken from the blanked span, including keyword-spelled column names such as `id`, `date` and `order` |
| ClickHouse | `CREATE VIEW v (a, b) AS …`, a column list with no type per entry | renames the view's columns by position | recovered: the list is blanked and its names are applied to the body's output columns in order |

A recovery approximates only where the statement cannot be read otherwise, and reports
that as a `not modelled` diagnostic: Doris's recursive CTE keeps the anchor arm, the arm
the data really comes from, because keeping the whole clause would make the traversal read
the self-reference as a stored relation and emit edges from a table nobody reads.

Most of ClickHouse's refusals are invisible to the compatibility corpus, and that is worth
knowing for every engine here. `compat.tsv` carries one row per alternative of the engine's
own ANTLR grammar, and that grammar has no `REFRESH`, no `LIVE` or `WINDOW` view and no
leading `WITH … INSERT`, so those constructs have no row to be measured on: the 100% above
is agreement with a grammar that is itself incomplete. The shapes were found by running
them on the pinned server, not by reading the corpus, which is the only way a shape the
official grammar omits can ever surface. The column list is the same story one level down:
the grammar reads a parenthesized list only as a table schema, whose every entry needs a
type, so the bare form the engine accepts never reaches the corpus as an alternative of
its own.

Two more changes are not refusals but still lose information:

- **TiDB accepts an unterminated `/*!` comment**, including a nested unclosed opener, and
  analyses the truncated prefix — a silent empty result where the previous pin's lexer
  panic became a hard failure. See the ledger.

The refusals that *match* the engine are not losses, and the ledger records them as
faithful: Doris `NATURAL JOIN`, `LOAD … COLUMNS (…)`, `COPY INTO t FROM 's3://…'` and
`explode(arr)` in FROM; StarRocks `insert()`, a recursive CTE, a wider `QUALIFY`,
`LOAD … COLUMNS (…)` and `MERGE`; TiDB `SOUNDS LIKE`; MariaDB `->`, `->>` and
`VALUES ROW((SELECT …))`; ClickHouse `CREATE LIVE VIEW` (26.3 dropped the object kind, so
the server answers `SYNTAX_ERROR` and omni's refusal is faithful) and `CREATE WINDOW VIEW`
(the server cannot create one — the feature is blocked behind
`allow_experimental_window_view` — so there is no engine truth to measure a refusal
against).

## What the analyzer does with newly readable syntax

A grammar that reads a statement is not an analyzer that models it. These are the shapes
the pin made reachable where the traversal answers with something weaker than its edges,
found by probing.

- **`UPDATE … WHERE`** (StarRocks and Doris) — the predicate is not modelled, so a CTE the
  WHERE reads stores no edge while DELETE models its own. The new readable `WITH`-prefixed
  statements make the shape reachable on valid SQL. This is the one bullet below that is a
  stated rule rather than a gap: what it costs, and why the cost is accepted, is in the
  analyzers' [AGENTS.md](../../backend/plugin/lineage/AGENTS.md).
- **A parenthesised materialized-view body behind a header clause** (Doris) — refused, so
  `extractViewDDL` stays as its only reader, and it refuses the whole statement when a
  clause it does not know stands between the name and `AS`. Only two headers reproduce the
  refusal, both with a parenthesised body: `PARTITION BY (…)` and `DISTRIBUTED BY … BUCKETS`.
  `COMMENT '…'` and `REFRESH …` before `AS` are read, and so is either header over an
  unparenthesised body.

## Re-measuring

The corpora are the dependency's, so the measurement needs no fixtures of ours: read
`compat.tsv` from the pinned pin's module cache — the previous pin does not ship one —
feed each statement to both pins' parsers and compare the verdicts, then feed the gained
statements to the analyzer through a YAML case with a catalog. A shape the parser refuses
needs the engine to settle whether it is a loss — a probe that only asks the parser will
report a faithful narrowing as a regression.
