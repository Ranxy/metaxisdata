# Integration Tests

This directory contains the backend integration test harnesses and runner-level end-to-end scenarios. The runner suites carry the `integration` build tag, start the real server and run against real PostgreSQL + MySQL; the separate `engine/` suite adds the other supported engines one at a time. The `env/` and `dockerutil/` unit tests are hermetic.

This README covers how to run the suite.

## Execution modes

### Local mode

Local runs use `testcontainers-go`. With no integration service environment variables present, the harness starts PostgreSQL and MySQL containers, runs the backend schema migrator against PostgreSQL, and seeds the MySQL fixture schema. This is the default for `make test-integration-mysql` and for a direct `go test -count=1 -tags=integration ./backend/test/integration/runner`.

### External service mode

When `INTEGRATION_POSTGRES_HOST`, `INTEGRATION_POSTGRES_PORT`, `INTEGRATION_MYSQL_HOST` and `INTEGRATION_MYSQL_PORT` are set, the harness skips container creation and connects to already-running services instead. `INTEGRATION_POSTGRES_DB` is optional (default `metaxisdata`); credentials default to the container image defaults and can be overridden with `INTEGRATION_POSTGRES_USER`/`INTEGRATION_POSTGRES_PASSWORD` and `INTEGRATION_MYSQL_USER`/`INTEGRATION_MYSQL_PASSWORD`.

The engine conformance suite uses the same mode per engine. Each group is validated on its own: `INTEGRATION_MSSQL_HOST`/`INTEGRATION_MSSQL_PORT` point at a SQL Server source (`INTEGRATION_MSSQL_USER` default `sa`, `INTEGRATION_MSSQL_PASSWORD`, `INTEGRATION_MSSQL_DB` optional); `INTEGRATION_MARIADB_*`, `INTEGRATION_TIDB_*`, `INTEGRATION_STARROCKS_*` and `INTEGRATION_DORIS_*` point at those MySQL-wire sources (user `root`; MariaDB's image default password is `root`, the others' are empty); `INTEGRATION_CLICKHOUSE_HOST`/`INTEGRATION_CLICKHOUSE_PORT` point at a ClickHouse server's native TCP port (`INTEGRATION_CLICKHOUSE_USER` default `default`, `INTEGRATION_CLICKHOUSE_PASSWORD`, `INTEGRATION_CLICKHOUSE_DB` optional). The ClickHouse image refuses a passwordless network login, so the container is started with a test-only password, and readiness runs a real query rather than a port check. A StarRocks account other than `root` also needs the `OPERATE` or `NODE` privilege on `SYSTEM`, because the readiness wait runs `SHOW BACKENDS`. A suite that needs only the metadata PostgreSQL may set just `INTEGRATION_POSTGRES_*`; the source engine then starts with `testcontainers`. Setting one half of any group still fails fast.

`INTEGRATION_CLICKHOUSE_HTTP_PORT` is optional and defaults to `8123`. It is the port the ClickHouse HTTP-transport subtest dials, so set it when the server's HTTP interface does not listen on the default. External mode always resolves a value, so a wrong port fails that subtest instead of skipping it; the skip only covers a container whose HTTP port could not be mapped.
The engine conformance suite uses the same mode per engine. Each group is validated on its own: `INTEGRATION_MSSQL_HOST`/`INTEGRATION_MSSQL_PORT` point at a SQL Server source (`INTEGRATION_MSSQL_USER` default `sa`, `INTEGRATION_MSSQL_PASSWORD`, `INTEGRATION_MSSQL_DB` optional); `INTEGRATION_MARIADB_*`, `INTEGRATION_TIDB_*`, `INTEGRATION_STARROCKS_*` and `INTEGRATION_DORIS_*` point at those MySQL-wire sources (user `root`; MariaDB's image default password is `root`, the others' are empty). A StarRocks account other than `root` also needs the `OPERATE` or `NODE` privilege on `SYSTEM`, because the readiness wait runs `SHOW BACKENDS`. A suite that needs only the metadata PostgreSQL may set just `INTEGRATION_POSTGRES_*`; the source engine then starts with `testcontainers`. `INTEGRATION_HIVE_HOST`/`INTEGRATION_HIVE_PORT` point at a HiveServer2 (`INTEGRATION_HIVE_USER` default `root`, `INTEGRATION_HIVE_PASSWORD`, `INTEGRATION_HIVE_DB` optional); the container runs HiveServer2 on an in-process Derby metastore, so one container is enough and it takes about two minutes to accept a session. Setting one half of any group still fails fast.

The runner harness still performs its readiness checks, PostgreSQL migration and MySQL schema seeding; only container creation is skipped. CI systems that provide database services directly use this mode. Setting only part of a group fails fast instead of silently mixing external services with `testcontainers`.

### Real model runs (opt-in)

One scenario drives a real OpenAI-compatible provider so the model-assisted label pass and the deterministic recommendation pass can be proven against each other end to end. It is skipped unless an API key is present:

```bash
export METAXISDATA_INTEGRATION_LLM_API_KEY=...                                # required
export METAXISDATA_INTEGRATION_LLM_BASE_URL=https://api.deepseek.com          # default
export METAXISDATA_INTEGRATION_LLM_MODEL=deepseek-flash                       # default
export METAXISDATA_INTEGRATION_LLM_PROVIDER_TYPE=LLM_PROVIDER_TYPE_DEEPSEEK   # default

go test -v -count=1 -tags=integration \
  -run '^TestDataQualityLLMRecommendationPrecedenceRealServerIntegration$' \
  ./backend/test/integration/runner
```

The scenario creates a temporary provider profile and enables the workspace model switch, then removes the profile and restores the switch. It never runs by default, so the other suites stay free and hermetic. The credential is read from the environment only; the scenario never writes it to the repository or its output.

### ExplainSQL tool wiring (no provider credential)

`runner/explain_sql_service_test.go` drives the shipping ExplainSQL loop against the real server with a local OpenAI-compatible `httptest` stub registered as a throwaway provider profile: no real model, no API key. The refusal branch is covered hermetically by `TestExplainSQLToolCallsArePermissionGated` in `backend/api/v1`, because every authenticated principal holds `databases.read` through the workspace-member baseline, so the public API cannot construct a caller who may explain SQL yet fails the tool's permission check.

### Quality agent suite

`qualityagent/` is a dedicated PostgreSQL service environment for the built-in quality agent. It does not need MySQL: the
store contract cases use the metadata database directly, the engine suite drives the shipping loop with a scripted Chat,
and the HTTP case points an OpenAI-compatible `httptest` provider at a real server so the enrollment/session runners,
the lead and the target subagent all use their real paths. It owns the workspace switches (`agent_runner_enabled` and
`enable_llm_analysis`) so the broad data-quality suite never sees them change.

```bash
make test-integration-quality-agent        # store contracts + engine loop + HTTP owner path, with -race
make test-integration-quality-agent-scale  # opt-in ten-thousand-target enrollment queue smoke
```

The package is also part of `make test-integration`, which runs on merge to main and in the nightly matrix. The
pull-request gate stays on the migrator target: the agent suite is the expensive tier, so run
`make test-integration-quality-agent` locally before sending a change that needs it.

### Engine conformance suite

`engine/` drives the engines the runner suite does not start. It starts only the metadata PostgreSQL and the real
server; each top-level scenario starts its own source container, creates a private database, syncs it through the
public API, and asserts the shared fixture contract: the `users`/`orders`/`user_order_view` objects, their columns,
the view DDL, and the three column-lineage edges. SQL Server, MariaDB, TiDB, StarRocks and Doris each add column types
and nullability, manual-SQL analysis, data-quality execution, and a save-time rejection (MSSQL's REGEX, the MySQL-wire
engines' percentage sampling). SQL Server also covers a reported PIVOT gap that keeps its edges, and the
drop-view/drop-database boundaries. StarRocks and Doris add an async materialized view, its captured `DISTRIBUTED BY` /
`PARTITION BY` object DDL, and the no-schema object address. ClickHouse adds column types and nullability, data-quality
execution, the percentage-sampling refusal, a materialized view with an explicit `TO` target, and the server's own
`ENGINE = MergeTree ... ORDER BY` object DDL. Its scenario asserts the view's three column edges, the same contract every
other engine meets, because the analyzer has a ClickHouse dialect; what it does not carry is a manual-SQL subtest of its
own, a path the analyzer's unit corpus covers. The next engine adds a fixture and a matrix row, not a second harness.

```bash
make test-integration-engine-mssql      # SQL Server only
make test-integration-engine-mariadb    # MariaDB only
make test-integration-engine-tidb       # TiDB only
make test-integration-engine-starrocks  # StarRocks only
make test-integration-engine-doris      # Doris only
make test-integration-engine-clickhouse # ClickHouse only
make test-integration-engine            # every engine conformance scenario
make test-integration-engine-mssql     # SQL Server only
make test-integration-engine-mariadb   # MariaDB only
make test-integration-engine-tidb      # TiDB only
make test-integration-engine-starrocks # StarRocks only
make test-integration-engine-doris     # Doris only
make test-integration-engine-hive      # Hive only
make test-integration-engine           # every engine conformance scenario
```

The suite skips (exit 0) without Docker or external services, like the runner suites. Its top-level test names are
also the nightly job's `-run` filters, so a failure names the engine rather than the whole package. OceanBase is a
no-container boundary scenario (it asserts the analyzer-skip result on a manual SQL), so it runs in its own short
matrix leg rather than starting a source engine.

### Cross-engine lineage chain

`chain/` drives one lineage chain across engine boundaries: a producer-reported edge from MySQL into PostgreSQL, the analyzer edge from a PostgreSQL table into a view on the same engine, and a second producer-reported edge from that view into SQL Server. It posts OpenLineage `COMPLETE` events with a `columnLineage` facet to the batch API, so each dataset namespace has to resolve to the instance whose data source answers its host and port. The scenario then walks the public `GetLineageGraph` API and asserts the exact node, type, distance and column-edge sets. A dataset that resolves to an external dataset, a second node for the same object name, or a GUID missing its database segment fails those equality assertions; it also checks both runs were ingested with lineage and that the view's analyzer recorded no error.

The package starts its own metadata PostgreSQL and real server, then MySQL, PostgreSQL and SQL Server with `testcontainers`. External-service mode uses `INTEGRATION_MYSQL_*`, `INTEGRATION_POSTGRES_*` and `INTEGRATION_MSSQL_*` the same way as the engine suite.

```bash
make test-integration-lineage-chain    # MySQL -> PostgreSQL -> SQL Server OpenLineage chain
```

### Docker-less runs

Without external services, the harness probes the container runtime before starting anything. When no Docker-compatible daemon is reachable the suite prints `skipping integration tests: docker is unavailable` and exits 0, so all the make targets below are safe on machines without Docker.

### Destructive operations

The harness treats external services as disposable, but only drops databases it derives itself: PostgreSQL metadata databases are named `{INTEGRATION_POSTGRES_DB}_{scope}_integration`, and the configured base database is never dropped. On MySQL it recreates `it_app`, `it_drop_me` and the fixture tables. The engine conformance scenarios create and drop their own `it_app_<hash>` database on the source they own.

## GitHub Actions

CI is split into three tiers, so the slow suite never sits between a change and its merge:

- **Pull request** — [integration.yml](../../../.github/workflows/integration.yml) runs `make test-integration-migrator`, and only when a change touches `backend/migrator/**`, the container probe the migrator shares with the harness, `go.mod`/`go.sum`, the Makefile or any integration workflow. That package is six scenarios — fresh install, upgrade, legacy adoption, LATEST versus the increment chain, concurrent replicas and the profile-budget data migration — and the check costs about a minute. LATEST.sql drifting from the incrementals is the failure that breaks every upgrade. The CI unit job also compiles the integration-tagged packages with `make test-integration-compile`, so a new engine file cannot merge without being buildable. A pull request that changes the integration tree itself — `backend/test/integration/**` or the suite definition — also runs the full `make test-integration` through [integration-pr.yml](../../../.github/workflows/integration-pr.yml): a harness or scenario change is exactly the case where the suite it edits has to run before the merge.
- **Merge to main** — the same workflow calls [integration-suite.yml](../../../.github/workflows/integration-suite.yml) for the full `make test-integration`. Nobody waits on it, and main is verified minutes after the merge instead of at the next nightly; a red run shows as a failed check on the merge commit, while the tracking issue below is the nightly's.
- **Nightly** — [nightly.yml](../../../.github/workflows/nightly.yml) runs that same reusable suite on four legs at 02:00 Asia/Shanghai: the baseline (PostgreSQL 16 + MySQL 8.4), PostgreSQL 17, MySQL 8.0, and a shuffled-order pass of the runner package. The shuffled pass exists because the package shares one metadata workspace and one source server, so a test that asserts on another test's rows or on a particular interleaving is green only in its usual order; `-shuffle` prints the seed, so a red leg is reproduced with `-shuffle=<seed>`. It also calls [integration-engine.yml](../../../.github/workflows/integration-engine.yml) once per engine in a parallel `engines` matrix (SQL Server, MariaDB, TiDB, StarRocks, Doris, ClickHouse), for the no-container OceanBase boundary leg, and for the cross-engine OpenLineage chain, which selects the `chain` package through the call's `package` input. A red core or engine leg opens or refreshes one tracking issue, the pull request that fixes the failure closes it, and a green run leaves it open; [nightly-issue.test.sh](../../../.github/scripts/nightly-issue.test.sh) pins those decisions in the `Scripts` workflow. `workflow_dispatch` takes a `ref`, so a risky branch can be put through the full matrix before it merges.
- **Nightly** — [nightly.yml](../../../.github/workflows/nightly.yml) runs that same reusable suite on four legs at 02:00 Asia/Shanghai: the baseline (PostgreSQL 16 + MySQL 8.4), PostgreSQL 17, MySQL 8.0, and a shuffled-order pass of the runner package. The shuffled pass exists because the package shares one metadata workspace and one source server, so a test that asserts on another test's rows or on a particular interleaving is green only in its usual order; `-shuffle` prints the seed, so a red leg is reproduced with `-shuffle=<seed>`. It also calls [integration-engine.yml](../../../.github/workflows/integration-engine.yml) once per engine in a parallel `engines` matrix (SQL Server, MariaDB, TiDB, StarRocks, Doris, Hive), for the no-container OceanBase boundary leg, and for the cross-engine OpenLineage chain, which selects the `chain` package through the call's `package` input. A red core or engine leg opens or refreshes one tracking issue, the pull request that fixes the failure closes it, and a green run leaves it open; [nightly-issue.test.sh](../../../.github/scripts/nightly-issue.test.sh) pins those decisions in the `Scripts` workflow. `workflow_dispatch` takes a `ref`, so a risky branch can be put through the full matrix before it merges.

The merge and nightly core tiers use GitHub Actions `services` for PostgreSQL and MySQL and pass the endpoints in through the `INTEGRATION_*` variables above; the scenario jobs start their own metadata PostgreSQL and whichever source databases the selected scenario needs with `testcontainers`, and the pull-request gate starts its own containers the same way.

None of these is a required status check on `main`: a red gate is a convention, not a merge barrier. Making one required needs care, because a path-filtered workflow leaves its check pending on every pull request it skips, which blocks that merge.

Publishing a release is manual and does not consult this suite. Check the latest integration run on the commit before publishing one: a red merge-to-main run is a failed check on that commit, and the nightly issue tracks the same state.

## Important harness entry points

- [env/testenv.go](env/testenv.go) and [env/service_env.go](env/service_env.go): the dual-mode database selection, environment validation, readiness, migration and fixtures.
- [env/engine_source.go](env/engine_source.go): the per-engine source descriptor, container startup, readiness and direct SQL execution used by the conformance suite and the lineage chain.
- [engine/main_test.go](engine/main_test.go) and [engine/conformance.go](engine/conformance.go): the metadata-only environment and the shared sync/lineage assertions every engine runs.
- [chain/main_test.go](chain/main_test.go) and [chain/openlineage_chain_test.go](chain/openlineage_chain_test.go): the metadata-only environment and the cross-engine ingestion/graph assertions.
- [dockerutil/dockerutil.go](dockerutil/dockerutil.go): the shared container-runtime probe that turns "no Docker" into a skip rather than a failure.
- [runner/schemasync_lineage_mysql_service_test.go](runner/schemasync_lineage_mysql_service_test.go): the main MySQL real-server scenarios.
- [runner/data_quality_journey_service_test.go](runner/data_quality_journey_service_test.go): the whole data-quality module; [runner/data_quality_service_test.go](runner/data_quality_service_test.go) covers the service surface, including `TestDataQualityScheduleTiersRealServerIntegration`; [runner/data_quality_postgres_service_test.go](runner/data_quality_postgres_service_test.go) proves rule execution on PostgreSQL.

## How to run

```bash
make test-integration-migrator       # LATEST.sql versus the increment chain only; this is the pull-request gate
make test-integration-compile        # compile the integration-tagged packages without starting a container
make test-integration-smoke          # every integration test plus migrator paths (includes the container-heavy engine and chain suites); skips (exit 0) without Docker or external services
make test-integration                # the runner suite's real-server scenarios (-race), plus migrator paths; the merge-to-main and nightly gate
make test-integration-shuffle        # the runner suite in a shuffled order, to catch order dependencies
make test-integration-mysql          # the MySQL real-server scenarios only
make test-integration-engine-mssql      # the SQL Server conformance scenario only
make test-integration-engine-mariadb    # the MariaDB conformance scenario only
make test-integration-engine-tidb       # the TiDB conformance scenario only
make test-integration-engine-starrocks  # the StarRocks conformance scenario only
make test-integration-engine-doris      # the Doris conformance scenario only
make test-integration-engine-clickhouse # the ClickHouse conformance scenario only
make test-integration-engine            # every engine conformance scenario
make test-integration-engine-mssql   # the SQL Server conformance scenario only
make test-integration-engine-mariadb   # the MariaDB conformance scenario only
make test-integration-engine-tidb      # the TiDB conformance scenario only
make test-integration-engine-starrocks # the StarRocks conformance scenario only
make test-integration-engine-doris     # the Doris conformance scenario only
make test-integration-engine-hive      # the Hive conformance scenario only
make test-integration-engine           # every engine conformance scenario
make test-integration-lineage-chain    # the cross-engine OpenLineage chain only
make test-integration-data-quality   # the data-quality journey plus the scheduling scenarios
```

Each selected scenario still boots the shared harness, so the setup time is the same as for the whole package. To run one scenario directly:

```bash
go test -v -count=1 -tags=integration \
  -run '^TestDataQualityScheduleTiersRealServerIntegration$' \
  ./backend/test/integration/runner
```
