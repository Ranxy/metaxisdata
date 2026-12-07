# backend/plugin/lineage/AGENTS.md

Table- and column-level lineage analyzers. The root [AGENTS.md](../../../AGENTS.md) and [backend/AGENTS.md](../../AGENTS.md) still apply; this file wins for anything under `backend/plugin/lineage/`.

## How Analyzers Are Wired

- Each dialect exports a `Registration`; the supported set is assembled explicitly in `engines/` and built into one `lineage.Analyzer` at startup. Nothing self-registers from `init`.
- Registered dialects: MySQL, TiDB, MariaDB, PostgreSQL, StarRocks, Doris, MSSQL. OceanBase is deliberately absent.
- A partial analysis reports structured `model.Diagnostic` gaps beside the edges it did find. Do not turn a gap into a silent drop or a hard failure — downstream callers rely on diagnostics to distinguish "no lineage" from "could not analyze".
- A scope option belongs to the dialect whose engine justifies it, never to everyone: `scope.SetFoldNames` (identifier case) and `scope.SetVerifyQualifiedColumns` (a qualified column is answered from the catalog) are set on a dialect's root scope and inherited by its child scopes. The second asks only relations the catalog describes — a query-local relation's column list is the analyzer's own account of what the query exposes, so it is never the ground for a gap. Turning an option on for a dialect that cannot support it drops real lineage — see [.agents/docs/lineage-semantics.md](../../../.agents/docs/lineage-semantics.md).

## Generated Analyzer Families

Two families share one traversal each, and the shared body is generated, not copied:

- **MySQL family** — TiDB and MariaDB. The body below the `// == MYSQL-FAMILY SHARED BODY ==` sentinel in `mysql/analyzer.go` is written into `tidb/analyzer_body_gen.go` and `mariadb/analyzer_body_gen.go`.
- **Doris family** — StarRocks. Doris is the superset; the bodies below the `// == DORIS-FAMILY SHARED BODY ==` sentinel in `doris/{analyzer,expr,predicate,rawsql,tokenname,viewbody}.go` are written into the matching `starrocks/*_body_gen.go` files, and `starrocks/dialect.go` supplies the seam.

- Edit the shared body in the source package (`mysql/analyzer.go`, or the Doris file whose concern changes); never hand-edit a `*_body_gen.go` file.
- The seam is checked in both directions: generation fails when a body names a hook the dialect header does not declare, and when a header declares one the body no longer uses. A new variation point changes the body and both dialect headers together.
- After editing a body below its sentinel, regenerate that family:

```bash
go generate ./backend/plugin/lineage/mysql
go generate ./backend/plugin/lineage/doris
```

## Design Docs

- [.agents/docs/lineage-analyzer.md](../../../.agents/docs/lineage-analyzer.md) — package layout, assembly, runner lifecycle, the MySQL-family generator, and the AST coverage audit method.
- [.agents/docs/lineage-semantics.md](../../../.agents/docs/lineage-semantics.md) — what each dialect must keep producing: the transformation model, per-dialect semantics, engine-measured clause visibility.
- [.agents/docs/lineage-graph.md](../../../.agents/docs/lineage-graph.md) — the field trail and field-scoped expansion on the graph page.
- [.agents/docs/lineage-dialects.md](../../../.agents/docs/lineage-dialects.md) — the engine-specific analyzers (StarRocks, Doris, MSSQL): what each AST and parser forces, the decisions that follow, and what each reports as a gap.
- [.agents/docs/omni-upstream-defects.md](../../../.agents/docs/omni-upstream-defects.md) — upstream parser/AST defects and the deliberate no-patch policy.
