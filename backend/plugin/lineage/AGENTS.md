# backend/plugin/lineage/AGENTS.md

Table- and column-level lineage analyzers. The root [AGENTS.md](../../../AGENTS.md) and [backend/AGENTS.md](../../AGENTS.md) still apply; this file wins for anything under `backend/plugin/lineage/`.

## How Analyzers Are Wired

- Each dialect exports a `Registration`; the supported set is assembled explicitly in `engines/` and built into one `lineage.Analyzer` at startup. Nothing self-registers from `init`.
- Registered dialects: MySQL, TiDB, MariaDB, PostgreSQL, StarRocks, Doris, MSSQL, ClickHouse, Hive. OceanBase is deliberately absent. Hive is the one dialect without a typed tree: the pinned grammar validates HiveQL and keeps no AST, so `hive/parse.go` reads the token stream into its own small tree, and a statement the grammar accepts but that tree cannot represent is reported as a gap.
- A partial analysis reports structured `model.Diagnostic` gaps beside the edges it did find. Do not turn a gap into a silent drop or a hard failure — downstream callers rely on diagnostics to distinguish "no lineage" from "could not analyze".
- A scope option belongs to the dialect whose engine justifies it, never to everyone: `scope.SetFoldNames` (identifier case), `scope.SetVerifyQualifiedColumns` (a qualified column is answered from the catalog) and `scope.SetWholeRowReferences` (a bare name that matches only a relation is that relation's whole row) are set on a dialect's root scope and inherited by its child scopes. The second asks only relations the catalog describes — a query-local relation's column list is the analyzer's own account of what the query exposes, so it is never the ground for a gap. Turning an option on for a dialect that cannot support it drops real lineage.

## Generated Analyzer Families

Two families share one traversal each, and the shared body is generated, not copied:

- **MySQL family** — TiDB and MariaDB. The body below the `// == MYSQL-FAMILY SHARED BODY ==` sentinel in `mysql/analyzer.go` is written into `tidb/analyzer_body_gen.go` and `mariadb/analyzer_body_gen.go`.
- **Doris family** — StarRocks. Doris is the superset; the bodies below the `// == DORIS-FAMILY SHARED BODY ==` sentinel in `doris/{analyzer,expr,predicate,rawsql,viewbody}.go` are written into the matching `starrocks/*_body_gen.go` files, and `starrocks/dialect.go` supplies the seam.

- Edit the shared body in the source package (`mysql/analyzer.go`, or the Doris file whose concern changes); never hand-edit a `*_body_gen.go` file.
- The seam is checked in both directions: generation fails when a body names a hook the dialect header does not declare, and when a header declares one the body no longer uses. The check enforces the hook names listed in the family's generator, so a new variation point changes the body, both dialect headers and that list together.
- After editing a body below its sentinel, regenerate that family:

```bash
go generate ./backend/plugin/lineage/mysql
go generate ./backend/plugin/lineage/doris
```

## What a Modification's Predicate Is Worth

Only DELETE models the row set a modification selects, as `model.DeletionColumnName`: the
columns its predicate reads reach the deleted table's `__deletion__`, because a deletion
writes no column of its own. An INSERT's or an UPDATE's predicate is not modelled and is not
reported as a gap — its writes come from the assignment or source list, which is the lineage
a consumer acts on, and the model has no column an unwritten row-set influence could reach.
A multi-table DELETE is the exception that proves the rule: its join *is* its predicate and
is not modelled, so it is reported.

This holds for every dialect. A dialect that starts modelling such a predicate has changed
the model rather than its traversal, which is `model`'s decision to make first — the
PostgreSQL comment on `processUpdateStmt` states the rule and
`TestAWithBeforeDMLKeepsItsLineage` in `doris/analyze_test.go` pins the answer.

## Grammar Refusals and Drops the Engine Accepts

The pinned grammar refuses some statements their engine runs, and accepts others while
dropping a clause the statement keeps. Both are recovered in the analyzer that owns the
grammar, never by loosening the traversal or by letting a half-read statement through:

- The recovery is a seam, so a dialect that needs none answers it with "nothing applies":
  the Doris family parses rewritten text and takes over the source (`recoverParseError`,
  `rewriteQuery`, `adoptRewriteDetail`), and the MySQL family has two — one for a
  statement that failed to parse (`recoverStatement`) and one for a statement that parsed
  but whose grammar dropped a leading `WITH` clause (`recoverLeadingWith`).
- A rewrite is verified by re-parsing and applies whole or not at all. A rewrite that
  cannot put back what it took out leaves the statement's own failure in place, because a
  statement recovered only in part would answer a different question.
- A rewrite that approximates — drops a clause, an arm or an ordering — reports a
  `not modelled` diagnostic. One that only respells the statement reports nothing.
- No byte the statement keeps may move. Expression text is read at the AST's offsets, and
  the engine names an output column after the text the query holds, so a rewritten spelling
  that leaked into that text would put a column in the registry the engine never reports.
  The Doris and StarRocks rewrites map offsets back to the original; the MariaDB one blanks
  tokens out so every offset still names the text it was written with.
- A detail the rewrite cannot express in the grammar has to travel with the text, because a
  query body omni exposes only as text — a derived table, a view body — is parsed again from
  the rewritten statement. The StarRocks rewrite leaves its list as a comment that the parse
  which finally holds the star reads back.
- Every recovered shape carries a case in the dialect's corpus asserting the edges it
  produces. That pins the answer, not always the mechanism: a recovery that only respells a
  token leaves the same edges once the grammar reads it, so a bump also has to check that
  each rewrite is still reached.
