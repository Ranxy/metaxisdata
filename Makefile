.PHONY: run build build-release build-cli build-embed build-binary frontend-dist docker-build docker-build-dev docker-up docker-down test-integration-smoke test-integration-migrator test-integration-mysql test-integration-data-quality test-integration-quality-agent test-integration-quality-agent-scale test-integration-engine test-integration-engine-mssql test-integration-engine-mariadb test-integration-engine-tidb test-integration-engine-starrocks test-integration-engine-doris test-integration-engine-clickhouse test-integration-engine-hive test-integration-lineage-chain test-integration-shuffle test-integration-compile test-integration

# Build metadata baked into the binary: `metaxisdata --version` and the SPA's
# user menu read it, so a binary built here can be matched to a commit. The
# docker build passes the same three values (scripts/build_init.sh).
VERSION ?= dev
GIT_COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
BUILD_TIME ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
VERSION_PKG := github.com/Ranxy/metaxisdata/backend/common/version
LDFLAGS := -w -s \
	-X $(VERSION_PKG).Version=$(VERSION) \
	-X $(VERSION_PKG).GitCommit=$(GIT_COMMIT) \
	-X $(VERSION_PKG).BuildTime=$(BUILD_TIME)

run:
	go run ./backend/bin/server/main.go

# Development build: the server runs with the dev profile (ReleaseModeDev),
# which adds the two Vite dev origins to the CORS allowlist. Use build-release
# for anything that is not a local development machine: the prod profile is the
# one a deployment was tested as.
build:
	go build -ldflags "$(LDFLAGS)" -p=16 -o ./build/metaxisdata ./backend/bin/server/main.go

# Release build: the release tag selects the prod profile (ReleaseModeProd).
build-release:
	go build -ldflags "$(LDFLAGS)" -p=16 -tags release -o ./build/metaxisdata ./backend/bin/server/main.go

# The agent CLI. It is a separate artifact from the server, so it is not part
# of build-release — and it cannot import the server's version package, so it
# carries no build metadata.
build-cli:
	go build -ldflags "-w -s" -p=16 -o ./build/mxd ./cli

# Build the SPA and stage it where the embed_frontend build picks it up.
frontend-dist:
	pnpm --dir frontend build
	rm -rf backend/server/frontend_dist
	mkdir -p backend/server/frontend_dist
	cp -r frontend/dist/. backend/server/frontend_dist/
	touch backend/server/frontend_dist/.gitkeep

# Self-contained release build: the prod profile plus the built SPA embedded in
# the binary, so the server can be deployed without hosting frontend/dist.
build-embed: frontend-dist
	go build -ldflags "$(LDFLAGS)" -p=16 -tags "release embed_frontend" -o ./build/metaxisdata ./backend/bin/server/main.go

# Same build via scripts/build_metaxisdata.sh: it installs the frontend's
# node_modules when missing, produces a static (CGO disabled) binary, and
# stamps the build metadata — the path the release binaries are produced with.
build-binary:
	scripts/build_metaxisdata.sh

# The deployment image: SPA embedded, prod profile. Tags, mirrors and proxy
# build args: docs/deployment.md.
docker-build:
	scripts/build_metaxisdata_docker.sh

# Dev-profile image for local experiments. It is deliberately not tagged
# :latest, and it overwrites the :dev tag the default build also uses, so run
# `make docker-up` (which rebuilds) rather than a stale `docker compose up`
# after this.
docker-build-dev:
	scripts/build_metaxisdata_docker.sh --dev

# PostgreSQL plus the server, for a look at a built image — the local trial of
# docker-compose.yml, not a production topology. --build so the stack always
# reflects the current checkout instead of a stale image. The build metadata and
# the module proxy/npm registry are derived from this machine, so the image
# reports its real commit and builds where the upstream defaults are
# unreachable; override with VERSION=… GOPROXY=… NPM_REGISTRY=… .
docker-up:
	VERSION="$(VERSION)" \
	GIT_COMMIT="$(GIT_COMMIT)" \
	BUILD_TIME="$(BUILD_TIME)" \
	GOPROXY="$(shell go env GOPROXY 2>/dev/null)" \
	NPM_REGISTRY="$(shell npm config get registry 2>/dev/null)" \
	docker compose up -d --build

docker-down:
	docker compose down

# Every integration-tagged test, including the migrator's fresh-install, upgrade
# and legacy-adoption paths. It therefore pulls every engine image and starts the
# chain's three sources; the per-suite targets exist for narrower runs. Skips
# (exit 0) when Docker is unavailable and no external services are configured.
test-integration-smoke:
	GODEBUG=x509negativeserial=1 go test -count=1 -timeout=30m -tags=integration ./backend/test/integration/... ./backend/migrator/...

# The MySQL real-server scenarios. The shared harness still starts both source
# databases, so this only narrows which tests run.
test-integration-mysql:
	go test -v -count=1 -tags=integration -run 'MySQL.*RealServerIntegration' ./backend/test/integration/runner

# The engine conformance suites. Each top-level test starts only the metadata
# PostgreSQL and the one source engine it names; the MSSQL image needs the
# GODEBUG escape hatch for its certificate under Go 1.23 and later.
test-integration-engine:
	GODEBUG=x509negativeserial=1 go test -v -count=1 -timeout=30m -tags=integration ./backend/test/integration/engine

test-integration-engine-mssql:
	GODEBUG=x509negativeserial=1 go test -v -count=1 -timeout=20m -tags=integration -run '^TestMSSQLConformanceRealServerIntegration$$' ./backend/test/integration/engine

test-integration-engine-mariadb:
	go test -v -count=1 -timeout=20m -tags=integration -run '^TestMariaDBConformanceRealServerIntegration$$' ./backend/test/integration/engine

test-integration-engine-tidb:
	go test -v -count=1 -timeout=20m -tags=integration -run '^TestTiDBConformanceRealServerIntegration$$' ./backend/test/integration/engine

test-integration-engine-starrocks:
	go test -v -count=1 -timeout=20m -tags=integration -run '^TestStarRocksConformanceRealServerIntegration$$' ./backend/test/integration/engine

test-integration-engine-doris:
	go test -v -count=1 -timeout=20m -tags=integration -run '^TestDorisConformanceRealServerIntegration$$' ./backend/test/integration/engine

test-integration-engine-clickhouse:
	go test -v -count=1 -timeout=20m -tags=integration -run '^TestClickHouseConformanceRealServerIntegration$$' ./backend/test/integration/engine
# Hive's image starts HiveServer2 on an in-process Derby metastore, so one
# container serves the scenario; it takes about two minutes to accept a session.
test-integration-engine-hive:
	go test -v -count=1 -timeout=20m -tags=integration -run '^TestHiveConformanceRealServerIntegration$$' ./backend/test/integration/engine

# The cross-engine OpenLineage chain: a producer edge from MySQL into PostgreSQL,
# the analyzer edge inside PostgreSQL, and a second producer edge into SQL Server,
# asserted through the public lineage graph. It starts MySQL, PostgreSQL and SQL
# Server, so the MSSQL certificate needs the same GODEBUG escape hatch.
test-integration-lineage-chain:
	GODEBUG=x509negativeserial=1 go test -v -count=1 -timeout=20m -tags=integration -run '^TestCrossEngineOpenLineageChainRealServerIntegration$$' ./backend/test/integration/chain

# Compile the integration-tagged packages without running them. This is the
# pull-request gate for code that only `go test -tags=integration` would build.
test-integration-compile:
	go vet -tags=integration ./backend/test/integration/... ./backend/migrator/...

# The data-quality end-to-end journey plus the scheduling scenarios: the whole
# module against the real server. A new DQ scenario belongs here; the per-area
# gates are what a developer runs before sending a change.
# The regex anchor needs a doubled dollar: make would otherwise read `$'` as a
# one-character variable and hand the shell an unterminated quote.
test-integration-data-quality:
	go test -v -count=1 -tags=integration -run '^(TestDataQualityEnumValidationRealServerIntegration|TestDataQualityJourneyMySQLRealServerIntegration|TestDataQualityScheduleTiersRealServerIntegration|TestDataQualityIntervalCadenceSlotsRealServerIntegration|TestDataQualityTargetWithoutScheduleRowRealServerIntegration|TestDataQualityPersonalDataRedactionRealServerIntegration|TestDataQualityRuleTemplateRealServerIntegration|TestDataQualityCodeTableRealServerIntegration|TestPostgresQualityRulesExecuteRealServerIntegration)$$' ./backend/test/integration/runner

# The quality-agent suite owns a PostgreSQL service environment: real store contracts,
# the engine loop, and one real-server owner path. It never needs MySQL.
test-integration-quality-agent:
	go test -v -count=1 -race -timeout=15m -tags=integration ./backend/test/integration/qualityagent

# The opt-in enrollment queue scale smoke; not part of the normal gate.
test-integration-quality-agent-scale:
	QUALITYAGENT_SCALE=1 go test -v -count=1 -tags=integration -run '^TestQualityAgentEnrollmentQueueHandlesTenThousandTargets$$' ./backend/test/integration/qualityagent

# The migrator gate: six scenarios, each starting its own PostgreSQL, ~30s in
# all. LATEST.sql and the increment chain describing different schemas is the
# failure that breaks every user's upgrade, so this is the one part of the
# integration surface a pull request still runs.
test-integration-migrator:
	go test -count=1 -tags=integration ./backend/migrator/...

# The integration gate: every real-server scenario in this package plus the
# migrator paths. Selection is by package, not by test-name substring: a test
# whose name does not match the old 'RealServerIntegration' filter used to be
# skipped silently, and renaming one is not a contract. -race matters here more
# than in the hermetic suite: the refresh-token rotation, grant revocation and
# limiter paths only run against a real server.
#
# Pull requests do not run this: it is the merge-to-main and nightly gate. The
# suite is the only place that can grow (extra engines, repeated runs), and its
# cost belongs where nobody waits for it. -timeout is explicit because a slow
# runner can push the package past go test's 10m default, which then fails as a
# panic rather than as a test.
test-integration:
	go test -v -count=1 -race -timeout=20m -tags=integration ./backend/test/integration/runner
	go test -v -count=1 -race -timeout=15m -tags=integration ./backend/test/integration/qualityagent
	go test -count=1 -tags=integration ./backend/migrator/...

# The runner suite with a shuffled order. The package shares one workspace and one
# source server, so a scenario that depends on another scenario's rows or on a
# particular interleaving must fail here; -shuffle prints its seed, so a red run
# can be reproduced with -shuffle=<seed>.
test-integration-shuffle:
	go test -v -count=1 -race -timeout=20m -tags=integration -shuffle=on ./backend/test/integration/runner

# The documentation gate: links, index coverage, size budgets, the English rule,
# the bilingual pairs, and the bans on line-number anchors and process history.
# A new reference is added to `.agents/docs/README.md`; this is what fails when it
# is not, or when a doc drifts back into a plan, a phase table or a `file.go:123`.
check-docs:
	node scripts/check-docs.mjs
