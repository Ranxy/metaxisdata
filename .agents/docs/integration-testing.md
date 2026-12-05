# Integration testing — Reference

> Maintenance reference for `backend/test/integration/`: the execution model, the
> guarantees the tree is allowed to make, and the rules a new scenario must follow.
> Related: [schemasync.md](schemasync.md), [lineage-analyzer.md](lineage-analyzer.md),
> [openlineage-lineage.md](openlineage-lineage.md),
> [instance-connections.md](instance-connections.md). Execution instructions, engine
> inventory and per-target commands live in
> [backend/test/integration/README.md](../../backend/test/integration/README.md); this
> page does not repeat them.

## Why the tree exists

The hermetic suites replace the database drivers, the store and the server wiring with
fakes, so they cannot answer whether a real engine, a real migration chain and the real
binary agree. This tree exists for the failures only that combination produces: a catalog
column that is NULL on one engine, an auth plugin a client library drops, a DDL spelling
the engine normalizes, a migration that runs against data written by an older schema, a
runner that loses a race with the API, a resolver that maps a producer's dataset name to a
different GUID than the schema sync wrote.

It is therefore a **wiring and dialect contract**, not a coverage tier. A change to schema
sync, lineage analysis, OpenLineage ingestion, the migration chain or server startup is
expected to be proven here; a change inside one pure function belongs in the hermetic
suite. A scenario that can pass with the real dependency replaced by a fake is in the wrong
tree.

Scenarios stay credential-free by default. The single opt-in real-provider scenario reads
its key from the environment only: a real model makes a red run non-reproducible and costs
money, so it cannot become the normal path.

## The execution model

The tree's contract is the deployment path: the embedded migration chain must create the
schema the server expects, and the server must serve the asserted behavior through its
public ConnectRPC and HTTP surfaces. Local runs start the databases in containers and
external runs point at already-running services; only where the databases come from
changes, never the path. External mode is not a shortcut—readiness, migration and fixtures
still run—so a CI service and a developer's throwaway container exercise the same behavior.
The server runs as a child process, not as in-process handlers: startup ordering,
interceptors and the background runners are part of what a scenario exercises, and replacing
them with direct handler calls would stop covering the deployment path.

The invariants that follow from this model:

- External configuration is validated per service group. A suite that needs only the
  metadata PostgreSQL may leave the source engines unset and start them in containers, but
  half of a group is a wiring mistake and fails before any test runs.
- No container runtime and no external service means **skip (exit 0)**, not failure. That
  is what makes the make targets safe on a laptop. A configured endpoint is a promise, so
  it never degrades into a skip.
- A failure must name its cause: helper waits fail with the state that was observed (the
  analysis version, the stored database row, the source's error) and print the server logs,
  rather than timing out silently.

### The shared environment

Every suite starts its own metadata environment and does not reset it between scenarios.
The runner package starts two source groups—MySQL and PostgreSQL—each with its own metadata
database and server process, and runs its scenarios in parallel; the metadata-only engine
and chain packages run their scenarios sequentially against one environment. Within one
environment the workspace is shared, which forces these rules:

- A scenario's names must be derived from its own test name (instance id, source database,
  manual SQL id) so parallel runs cannot collide; engine limits bound the length, and a
  long test name is hashed rather than truncated ambiguously.
- A scenario must never assert on a listing that another scenario can extend, nor on a
  setting another scenario changes: scope the read to its own instance or GUID. The nightly
  shuffled-order pass exists to make that failure loud instead of intermittent.
- A scenario that changes workspace settings owns them and restores them. A suite that must
  change switches the rest of its environment reads needs its own environment.
- Destructive SQL only touches databases the harness derived itself; an external service is
  disposable, not permission to clean house.

### The shared source server

On an engine server the harness shares, every registered instance enumerates **every**
database on that server, because that is what an instance is. Scenarios therefore see each
other's databases through background syncs, and the consequences are part of the harness
contract:

- Readiness and setup must wait for the intended state, never assume another scenario is
  finished or absent. A listing is scoped to the scenario's own GUID prefix.
- A live `DROP DATABASE` can race a background sync that reconnects between the terminate
  and the drop. `DropPostgresSourceDatabase` retries that named transient condition;
  arbitrary errors are not retried, and an assertion is never weakened to get past it.
- Setup paths can lose the per-instance connection budget to the background database
  checker. Only that limiter's refusal is retried, with a bounded window; a different
  failure surfaces at once. Masking other errors here would hide real sync defects.
- A scenario waits on a predicate (a stored row, a successful sync time, an emitted edge),
  not on elapsed time. A sleep that is "long enough" is a flake with a schedule.

## Writing a scenario

- Drive behavior through the public API. Reading the store is for the state no API returns
  (an analysis version, a sync timestamp, a row's deleted flag) and for diagnosing a
  failed wait; it is not a shortcut around the contract being tested.
- Assert the observable result: the object the API returns, the edge the graph draws, the
  error code, the row's visible state. Do not snapshot an internal encoding that can change
  without changing behavior.
- A comparison between two independent renders pins the fields that carry render time
  instead of assuming both happened in one second: the quality report embeds its generation
  moment, and a save renders its own document.
- A scenario is an order-independent unit. If it cannot be, it needs a fixed setup that
  owns the whole state, not a dependency on another scenario.
- Cleanup is registered when the resource is created and is best-effort. A run killed
  before cleanup must leave the next run able to recreate its own state (drop derived
  databases before creating them).
- A test that only needs the metadata database starts its sources one at a time; a test
  that spans engines owns every source it starts and tears them down. The engine and chain
  suites follow this metadata-only model so one engine's container cannot affect another
  leg.

## The engine conformance suite's contract

One metadata environment and one real source per scenario. The per-engine fixture provides
the dialect's DDL; the shared conformance run asserts the contract every engine must meet:
the fixture objects exist under the exact GUID address (including an empty schema segment
where the engine has none), the columns are registered, the table and view DDL are
retrievable, and the view carries the expected column edges.

The invariants:

- The shared contract is the invariant; a dialect difference belongs in that engine's
  fixture, not in a forked harness.
- The view-DDL assertion checks that the retrieved DDL is a view of the expected name, not
  its exact spelling: the MySQL-wire engines normalize the statement to
  `CREATE OR REPLACE VIEW`. Tightening it would make the shared contract engine-specific.
- Readiness means "the engine can execute the fixture", not "the port is open". The
  all-in-one analytical images answer on the FE port before the BE is registered, and
  their health check does not wait for a backend that can accept a replica: the BE
  reports its disks in a later, periodic message, so a table created in between fails
  with a "Failed to find enough backend" replica-allocation error. The source starters
  therefore also wait for an alive backend with reported storage before the fixture runs.
- OceanBase is a no-container boundary on purpose: it has a driver and deliberately no
  analyzer. The scenario asserts that the skip is a stored lineage-version message with no
  edges, not a missing row, not an empty success, and not another engine's grammar. That
  stored-skip shape is the contract.
- Test-only connection details never become product behavior: the SQL Server image's
  certificate needs `GODEBUG=x509negativeserial=1` on the test process (the driver still
  disables encryption for the throwaway container), and the MySQL-wire client must be built
  from the library's default config because the zero value drops the auth-plugin defaults
  the server images require. Both are harness facts, not deployment guidance.

## The cross-engine lineage chain's contract

The chain proves the whole path across an engine boundary: a producer's dataset namespace
and name resolve to the same instance and GUID the schema sync wrote, the event's column
mapping is stored, the analyzer's edge on the middle engine joins it, and the public graph
walks from the first engine to the last.

Its assertions are deliberately exact—the node set, each node's object type and distance,
and the complete column-edge set—because containment would still pass on the addressing
defects the scenario exists to catch: a dataset resolved to an external dataset, a second
node carrying the same object name, a GUID missing its database segment. A change that
makes the graph "close" through a different address must fail here and be decided
explicitly.

The namespace host is written with the other spelling of loopback on purpose: producer JDBC
URLs and manually registered data sources routinely disagree between `localhost` and
`127.0.0.1`, and the resolver has to fold them onto one server. The chain is the end-to-end
guard for that normalization; removing it must not be a silent regression.

The chain does not replace engine conformance: it covers addressing, ingestion and graph
closure, not per-dialect DDL or analysis. It runs as its own leg rather than inside every
engine leg because it needs three source engines at once; folding it into the engine matrix
would multiply that cost by the number of engines.

## CI tiers and reporting

The split follows what a failure costs. A pull request normally runs only the migration
chain, and only when its path filter matches: an upgrade-breaking `LATEST.sql`/incremental
drift is the one failure worth blocking a merge, and that chain is cheap to prove against
PostgreSQL. Every pull request still compiles the integration-tagged packages, so a new
scenario cannot merge unbuildable. A pull request that changes the integration tree itself
runs the full suite, because a harness or scenario change is exactly the case where nobody
should have to remember to ask for the run; the path filter is the trigger. The full tier
otherwise runs when a change lands on main, where nobody waits for it. The nightly tier
carries the expensive, environment-dependent work; its database matrix is representative
rather than exhaustive, and a version worth supporting in a deployment belongs there. The
shuffled-order pass runs the runner package because that suite runs scenarios in parallel;
the metadata-only engine and chain packages execute theirs one at a time, so a scenario
there cannot observe another's mid-run write.

Two guards turn a silent pass into a red run, because a missing result is worse than a
failure. A `-run` filter that matches nothing makes `go test` exit 0, so each scenario job
checks that its filter names a test—a renamed scenario therefore has to update its caller
or the leg turns red. The nightly status script fails closed when a result it needs is
unset, so a green tracking issue cannot hide a red run; its own shell tests pin that
decision because the failure it prevents is invisible until someone trusts it.

A red gate is a convention, not a required check: making one required turns every pull
request that skips its path filter into a blocked merge.

## What must not break

- A suite with no Docker and no external service skips; a partially configured external
  environment fails before any test runs.
- External mode exercises the same readiness, migration and fixtures as local mode.
- Scenarios stay order-independent and self-scoped; a workspace-wide listing assertion, a
  global setting read, or a shared name is a latent shuffled-run failure.
- Destructive SQL stays inside databases the harness derived; the configured base database
  is never dropped.
- Only the named transient conditions are retried; an assertion is never weakened to make a
  run pass.
- The engine contract is shared, the dialect differences stay in fixtures, and the
  OceanBase skip stays a stored result with no edges.
- The cross-engine chain asserts exact nodes and edges, not reachability.
- A no-match test filter fails the scenario job, and the nightly report fails closed.

## Keeping this current

Re-check a claim by reading the harness entry points named above and the scenario that
guards it. Execution instructions and the engine inventory are the README's job; phase
plans, run logs and defect histories belong in the pull request or the ignored `temp/`
tree. When a decision here changes, change the scenario that enforces it in the same
change—a rule documented but unenforced is already drifting.
