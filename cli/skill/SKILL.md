---
name: mxd-cli
description: Answers questions about a metaxisdata deployment with the mxd command line client — what a table or view looks like, what a SQL statement reads and writes, and what depends on what. Use when the user asks about schema structure, column-level or table-level lineage, up/downstream impact, where a column comes from, or hands over a SQL statement to analyze, and expects an answer from the platform rather than from the source files. Do not use it to read a codebase; open the files directly for that.
---

# Querying metaxisdata with `mxd`

`mxd` is the client for a metaxisdata deployment. It answers metadata and lineage
questions from the registry, so prefer it over reading SQL files by hand: the
registry is what the lineage runner actually analyzed.

`mxd --help` and `mxd <command> --help` are the authoritative reference for
flags. This skill is the agent-facing condensation: the rules that decide
whether a call works, and the shapes to parse. `mxd skill show` prints it.

## If your environment offers metaxisdata's MCP tools

A deployment may also serve the same capabilities over the Model Context Protocol
(`/mcp`), which an MCP-capable harness uses instead of shelling out. Prefer those
tools when they are available; the three rules below still decide whether a call
works, with two differences worth knowing:

- **The scope is a tool argument.** `analyze_sql` takes
  `scopes: [{instance, database, schema?}]` rather than reading
  `METAXISDATA_SCOPES`. Omitting it is not guessed at: the tool answers with the
  databases that exist so you can pick one.
- **Objects are addressed by name.** The tools take
  `{instance, database, schema?, name}` and resolve it server-side, so there is no
  GUID to copy — though a `guid` from an earlier result still works.

The error envelope (`code`, `message`, `hint`, and candidates for a name that was
unknown or ambiguous) and the partial-analysis reporting are the same contract
described below.

## The three rules that decide success

### 1. Signing in needs a human

`mxd auth login --server <url>` prints a URL and a code. **Someone must approve
the request in a browser.** An agent cannot complete this alone.

- `mxd auth status` says who the CLI is signed in as, if anyone.
- A CLI login renews itself: it is a connected app whose rotating refresh
  credential `mxd` exchanges when the access token expires, so a signed-in
  machine keeps working without another approval.
- If a command exits **2**, the session is gone — expired, revoked from the
  server's Connected apps page, ended by a password change, or the device login
  was denied: ask the user to run `mxd auth login`, then retry. Do not retry in a
  loop.

### 2. Analysis scopes come from the user, never from you

A SQL statement is resolved against a *scope* — one database, or one schema. The
statement itself cannot say which instance it belongs to, so there is no way to
guess correctly.

Scopes are read from `METAXISDATA_SCOPES`, which the user (or their harness)
exports. **Never invent a scope, and never construct a GUID.**

- Missing scope → exit **1**, `code: "scope_required"`. Report the `hint` to the
  user verbatim and **ask which scopes this project uses**. Do not try a nearby
  database, and do not fall back to guessing.
- `mxd config show` prints the scopes this process actually has, with
  `scopeSource` = `env:METAXISDATA_SCOPES` or `none`. Check it before concluding
  anything about a scope error.
- `--scope <name>` narrows the selection for one call; `--scope all` uses every
  configured one. Both are per-invocation, and neither invents a scope.

### 3. GUIDs are copied from output, never built

A GUID is `instance;database;schema;object`, but the layout depends on the
engine — MySQL-family databases, ClickHouse and Hive have an *empty* schema segment (`1;shop;;orders`)
while PostgreSQL and SQL Server need it (`1;shop;public;orders`). Hand-building one produces a
GUID that silently matches nothing.

Get them from the server:

```bash
mxd database list --instance 1          # each row: name, guid, ...
mxd meta list '1;shop' --type SCHEMA    # each row carries its own guid
mxd meta search orders --type TABLE     # search by name when the GUID is unknown
```

`meta search` is the entry point when you only have a name.

## Workflow: discover → locate → analyze

| Step | Command | Gives you |
|---|---|---|
| Find the object | `mxd meta search <keyword> [--type TABLE]` | GUIDs matching a name |
| List a level | `mxd meta list <parent-guid> [--type TABLE]` | direct children, each with a GUID |
| Read the structure | `mxd meta get <guid> [--type]` | columns, indexes, keys, partitions |
| Read the DDL | `mxd meta ddl <guid> [--type]` | the definition as the source engine reports it |
| Trace stored lineage | `mxd lineage graph <guid> --depth 3 --direction both` | the multi-level graph |
| Analyze a statement | `mxd lineage sql --file q.sql [--depth N]` | what the statement reads and writes |

```bash
# Structure of a table, then what depends on it.
mxd meta search orders --type TABLE
mxd meta get '1;shop;;orders' --type TABLE
mxd lineage graph '1;shop;;orders' --depth 3 --direction down

# A statement. --file is required; use - for stdin. There is no positional SQL.
mxd lineage sql --file etl.sql --depth 2
mxd lineage sql --file - <<'SQL'
INSERT INTO daily (amount) SELECT amount FROM orders;
SQL
```

## Workflow: is this data fit to use

A quality check announces its failures. A check someone marked as **blocking** can
also stop a pipeline, and the command that asks is the gate.

| Step | Command | Gives you |
|---|---|---|
| Ask the gate | `mxd quality gate --target <guid>` | PASSED, BLOCKED or UNDECIDED, with one row per blocking check |
| Judge freshly loaded data | `mxd quality run --target <guid>` | runs the target's checks now, waits, then asks the same question |

```bash
# The target's own schedule already judged it; just read the answer.
mxd quality gate --target '1;shop;;orders' --max-age 2h

# The data was loaded a moment ago, so judge that data.
mxd quality run --target '1;shop;;orders' --wait-timeout 10m
```

**UNDECIDED is not a pass.** It means nothing decided: a blocking check has never
run, is paused, its newest result is older than `--max-age`, it judged an older
revision of the check — or the target has no blocking check at all. A **failure is
never invalidated by age**, so a FAIL from three days ago still exits 7.

The document's `verdict` is the proto enum name (`QUALITY_GATE_VERDICT_BLOCKED`,
`_PASSED`, `_UNDECIDED`), so match on that rather than on the short word.
`--fail-on block` (the default) fails only on blocked; `--fail-on undecided` also
fails on undecided, which is what a release step usually wants. `quality run` nests
the same object under `gate`, next to the `executions` it waited for.

## Reading the output

stdout is **exactly one JSON document**; progress, warnings and errors go to
**stderr**. Parse stdout only.

- Field names are lowerCamelCase (`sourceGuid`), enum values are names
  (`"TABLE"`, `"DIRECT"`), and unset fields are present rather than omitted: an
  empty list is `[]`, an unset string is `""`.
- Lists page themselves; `"truncated": true` plus `"nextPageToken"` means the
  cap (`--max-items`, default 1000) was reached.
- `lineage sql` always groups by scope, even for one scope:
  `{"results": [{"scopeName", "scopeGuid", "relations", "graphs", "warnings", "diagnostics"}]}`.

### Temporary relations

`lineage sql` hides relations whose target exists only inside the statement.
They matter in one case: the statement's result is not written anywhere — any
bare `SELECT`. Then the entry says so, rather than looking empty:

```json
{"scopeName": "dev", "scopeGuid": "1;shop", "relations": [],
 "tempRelationsHidden": 2,
 "warnings": ["all 2 relations of this scope are temporary: ... pass --include-temp to see them"]}
```

If the question is "which tables does this query read", that answer is already
in the relations; if it is "where do these output columns come from", re-run
with `--include-temp` — the `targetColumn` is then the output alias.

### Partial analyses

A statement the analyzer cannot fully represent still returns the relations it
did resolve. `diagnostics` says what it could not, one entry per gap, so a gap
never reads as "this statement has no lineage"; `omittedDiagnosticCount` appears
when the server's bound dropped some:

```json
{"scopeName": "dev", "scopeGuid": "1;shop",
 "relations": [{"sourceGuid": "1;shop;;orders", "targetGuid": "1;shop;;daily", "...": "..."}],
 "diagnostics": [{"category": "DIAGNOSTIC_CATEGORY_NOT_MODELLED",
                  "subject": "MERGE", "reference": "", "detail": ""}],
 "warnings": []}
```

`category` is one of `DIAGNOSTIC_CATEGORY_NOT_MODELLED` (the analyzer does not
model this shape yet — a coverage gap), `DIAGNOSTIC_CATEGORY_UNRESOLVED_REFERENCE`
(the SQL names something the analyzer cannot see; `reference` is the identifier
as written), `DIAGNOSTIC_CATEGORY_AMBIGUOUS_REFERENCE` (an unqualified name
several relations own) or `DIAGNOSTIC_CATEGORY_CATALOG_UNAVAILABLE` (a metadata
lookup failed, so the relation's columns are unknown and its edges are degraded).
A statement that does not parse is not a partial analysis: it fails the scope.

### What the graph is

`lineage graph` is **column-level**, and the table-level view is the collapse of
those edges. An object whose SQL yields no column-level relation at all — a bare
`SELECT count(*)`, or something never synced — does not appear at all.
`--direction up` is upstream (where data comes from), `down` is downstream
(what it feeds); `distance` is negative upstream, positive downstream.
`--column <name>` keeps only the edges touching that column.

## Failure playbook

| Exit | `code` | What it means | What to do |
|---|---|---|---|
| 1 | `scope_required` | no analysis scope configured | ask the user which scopes this project uses |
| 1 | `server_required` | no server address yet | ask the user to run `mxd auth login --server <url>` |
| 1 | `invalid_argument` | bad flags, or an empty/oversized statement | fix the call; the envelope carries a `hint` |
| 1 | `config_invalid` | the credentials file is unreadable | report the path; the user must fix or remove it |
| 2 | `unauthenticated` | session missing, expired, revoked, or ended by a password change | `mxd auth login` (a human approves) |
| 2 | `device_session_expired` | the login request expired or was denied | start a new `mxd auth login` |
| 3 | `not_found` | no such GUID, or a wrong `--type` | re-run `meta search`; check the type |
| 4 | `permission_denied` | the account lacks the permission | tell the user; do not retry |
| 5 | `unavailable` | the server is not reachable | retry later; it is not a bad request |
| 5 | `resource_exhausted` | rate limited | back off, do not retry immediately |
| 6 | `timeout` | the request, `--wait-timeout` or `--login-timeout` ran out | retry, or raise the timeout |
| 7 | `gate_failed` | a blocking quality check failed, or nothing could decide under `--fail-on undecided` | stop the run; `gate.checks` (`quality run`) or `checks` (`quality gate`) names the check that decided it |

Every failure is one JSON object on stderr: `{"error": {"code", "message",
"hint"}}`. Read `code`; `hint` is written to be passed on to the user.

## Notes that save a round trip

- `--format table` is for humans. Leave the default JSON when parsing.
- `--type` disambiguates a GUID that could be several things; `meta search`
  already returns the type, so pass what it returned.
- `--depth` on `lineage graph` is 1–10 (default 3); on `lineage sql` it is 0–10
  and means levels *beyond* the statement's own relations.
- `--scope all` is a convenience, not a default: prefer asking the user for the
  one or two scopes the question is actually about.
- Selecting several scopes runs the analysis once per scope and reports each
  separately. It does **not** merge contexts, and it does not reveal
  cross-environment flow that is absent from the registry.
- A table-level question ("what feeds this table") is answered by the collapsed
  graph, not by `is_temp` relations; `--direction up --depth 2` is usually
  enough.
- `mxd quality gate` is a read: it runs nothing, so it answers about the newest
  scheduled result. Use `mxd quality run` when the data changed since. Neither
  command blocks anything by itself — the non-zero exit is what a scheduler acts
  on, and `--fail-open` keeps infrastructure trouble from stopping a run.
