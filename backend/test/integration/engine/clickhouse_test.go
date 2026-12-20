//go:build integration

package engine

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
	"github.com/Ranxy/metaxisdata/backend/plugin/db/clickhouse"
	"github.com/Ranxy/metaxisdata/backend/store"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

func TestClickHouseConformanceRealServerIntegration(t *testing.T) {
	source := integrationenv.StartEngineSource(t, storepb.Engine_CLICKHOUSE)
	run := runEngineConformance(t, source, engineFixture{
		Engine: storepb.Engine_CLICKHOUSE,
		Setup:  setupClickHouseFixture,
	})

	t.Run("column metadata keeps type spelling and nullability", func(t *testing.T) {
		assertClickHouseColumnMetadata(t, run)
	})
	t.Run("data-skipping index and partition are synced", func(t *testing.T) {
		assertClickHouseIndexAndPartition(t, run)
	})
	t.Run("the HTTP interface carries the same metadata", func(t *testing.T) {
		assertClickHouseHTTPTransport(t, source, run)
	})
	t.Run("materialized view is registered under its own object type", func(t *testing.T) {
		assertClickHouseMaterializedView(t, run)
	})
	t.Run("object definition is the server's own statement", func(t *testing.T) {
		assertClickHouseObjectDefinition(t, run)
	})
	t.Run("data quality rules execute against the engine", func(t *testing.T) {
		assertClickHouseQuality(t, run)
	})
	t.Run("referential integrity counts an orphan against a non-nullable parent key", func(t *testing.T) {
		assertClickHouseReferentialIntegrity(t, run)
	})
	t.Run("empty-set aggregates and freshness follow on_empty", func(t *testing.T) {
		assertClickHouseEmptySetRules(t, run)
	})
	t.Run("an unsupported sampling method is rejected at save time", func(t *testing.T) {
		assertClickHouseRejectsPercentSampling(t, run)
	})
	// The shared harness asserts the view's column edges, which is the same contract
	// every other engine meets. The manual-SQL subtest next to this one is written
	// against the MySQL wire's own text, so ClickHouse's manual-SQL path is covered by
	// the analyzer's unit tests instead.
}

func setupClickHouseFixture(ctx context.Context, t *testing.T, source integrationenv.EngineSource, database string) {
	t.Helper()

	for _, statement := range []string{
		clickhouseUsersDDL,
		clickhouseOrdersDDL,
		clickhouseMaterializedViewTargetDDL,
		clickhouseDqParentDDL,
		clickhouseDqChildDDL,
		clickhouseDqEmptyDDL,
		clickhouseUsersSeed,
		clickhouseOrdersSeed,
		clickhouseDqParentSeed,
		clickhouseDqChildSeed,
		clickhouseViewDDL,
		clickhouseMaterializedViewDDL,
	} {
		require.NoError(t, source.Exec(ctx, database, statement))
	}
}

func assertClickHouseColumnMetadata(t *testing.T, run *engineRun) {
	t.Helper()

	users := run.env.GetMetadata(run.ctx, t, run.usersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	require.Equal(t, []string{"id", "name", "age"}, columnNames(users.GetColumns()))
	require.Equal(t, "UInt32", users.GetColumns()[0].GetType())
	require.False(t, users.GetColumns()[0].GetNullable())
	require.Equal(t, "String", users.GetColumns()[1].GetType())
	require.False(t, users.GetColumns()[1].GetNullable())
	require.Equal(t, "UInt8", users.GetColumns()[2].GetType())
	require.False(t, users.GetColumns()[2].GetNullable())

	orders := run.env.GetMetadata(run.ctx, t, run.ordersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	require.Len(t, orders.GetColumns(), 5)
	// ClickHouse writes nullability into the type and spells a decimal with a
	// space after the comma; both are the server's spellings, not the generic
	// SQL ones.
	require.Equal(t, "Decimal(10, 2)", orders.GetColumns()[2].GetType())
	require.False(t, orders.GetColumns()[2].GetNullable())
	note := noteColumn(orders.GetColumns())
	require.NotNil(t, note)
	require.Equal(t, "Nullable(String)", note.GetType())
	require.True(t, note.GetNullable())
	require.Equal(t, "DateTime", orders.GetColumns()[4].GetType())
	require.False(t, orders.GetColumns()[4].GetNullable())
}

func assertClickHouseMaterializedView(t *testing.T, run *engineRun) {
	t.Helper()

	mvGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_MATERIALIZED_VIEW, "mv_user_order")
	require.Equal(t, run.fixture.guid("mv_user_order"), mvGUID)

	// ClickHouse names the kind of an object in its engine, and a materialized
	// view is the one kind that must never be filed as an ordinary table: it is
	// neither readable as one nor counted as one.
	tableType := storepb.MetaType_TABLE
	asTable, err := run.env.Store.GetMetaRegistry(run.ctx, &store.FindMetaRegistryResourceMessage{
		GUID:       &mvGUID,
		ObjectType: &tableType,
	})
	require.NoError(t, err)
	require.Nil(t, asTable, "a materialized view must not be registered as a table")

	mv := run.env.GetMetadata(run.ctx, t, mvGUID, v1pb.MetaType_MATERIALIZED_VIEW).GetMaterializedViewMetadata()
	require.Equal(t, []string{"user_id", "user_name", "order_amount"}, columnNames(mv.GetColumns()))
}

func assertClickHouseObjectDefinition(t *testing.T, run *engineRun) {
	t.Helper()

	// The metadata cannot express an engine or a sorting key, so a definition
	// rebuilt from it loses both; the stored definition is the server's own.
	tableDDL := run.env.GetSchemaString(run.ctx, t, run.usersGUID, v1pb.MetaType_TABLE)
	require.Contains(t, tableDDL, "ENGINE = MergeTree")
	require.Contains(t, tableDDL, "ORDER BY")

	mvGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_MATERIALIZED_VIEW, "mv_user_order")
	mvDDL := run.env.GetSchemaString(run.ctx, t, mvGUID, v1pb.MetaType_MATERIALIZED_VIEW)
	require.Contains(t, mvDDL, "MATERIALIZED VIEW")
	require.Contains(t, mvDDL, "TO ")
	require.Contains(t, mvDDL, "mv_user_order_target")
}

func assertClickHouseQuality(t *testing.T, run *engineRun) {
	t.Helper()

	rowCount := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		run.usersGUID, qualityRowCountConfig(2))
	nullCount := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		run.ordersGUID, qualityNullPercentConfig("note"))

	executions := run.runQualityRules(t, rowCount, nullCount)
	byRule := make(map[string]*v1pb.QualityExecution, len(executions))
	for _, execution := range executions {
		byRule[execution.GetRule()] = run.waitForQualityExecution(t, execution.GetName())
	}

	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, byRule[rowCount.GetName()].GetOutcome())
	require.Equal(t, int64(2), byRule[rowCount.GetName()].GetTotalRows())

	// orders.note carries one NULL out of three rows, and the rule allows none.
	nulls := byRule[nullCount.GetName()]
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, nulls.GetOutcome())
	require.Equal(t, int64(1), nulls.GetFailedRows())
	require.Equal(t, int64(3), nulls.GetTotalRows())
}

// assertClickHouseReferentialIntegrity runs both allow_null modes against a
// non-Nullable parent key and an orphan. The LEFT JOIN used to see the unmatched
// key as its empty-string default and counted no orphan; the NOT EXISTS predicate
// is what finds the 'zzz' seed and, when nulls are not allowed, the NULL one.
func assertClickHouseReferentialIntegrity(t *testing.T, run *engineRun) {
	t.Helper()

	childGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "dq_child")
	require.Equal(t, run.fixture.guid("dq_child"), childGUID)

	nullsAreOrphans := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		childGUID, qualityReferentialIntegrityConfig(false))
	nullsAllowed := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		childGUID, qualityReferentialIntegrityConfig(true))

	executions := run.runQualityRules(t, nullsAreOrphans, nullsAllowed)
	byRule := make(map[string]*v1pb.QualityExecution, len(executions))
	for _, execution := range executions {
		byRule[execution.GetRule()] = run.waitForQualityExecution(t, execution.GetName())
	}

	orphans := byRule[nullsAreOrphans.GetName()]
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, orphans.GetOutcome())
	require.Equal(t, int64(3), orphans.GetTotalRows())
	require.Equal(t, int64(2), orphans.GetFailedRows(), "the orphan 'zzz' and the NULL child value")
	require.Contains(t, orphans.GetExecutedSql(), "NOT EXISTS (SELECT 1 FROM")

	allowed := byRule[nullsAllowed.GetName()]
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, allowed.GetOutcome())
	require.Equal(t, int64(3), allowed.GetTotalRows())
	require.Equal(t, int64(1), allowed.GetFailedRows(), "only the orphan 'zzz'")
}

// assertClickHouseEmptySetRules runs the five aggregates and a freshness check
// over an empty table. A plain non-Nullable aggregate answers with a type default
// (0, NaN or the epoch) that would read as an observation; the *OrNull combinators
// make the empty set NULL so on_empty decides. SUM/MIN/MAX also fail on 0 only by
// accident of the exclusive lower bound, so the executed SQL is asserted too.
func assertClickHouseEmptySetRules(t *testing.T, run *engineRun) {
	t.Helper()

	emptyGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "dq_empty")
	require.Equal(t, run.fixture.guid("dq_empty"), emptyGUID)

	aggregateFunctions := []v1pb.QualityAggregateFunction{
		v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
		v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_AVG,
		v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MIN,
		v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MAX,
		v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_STDDEV,
	}
	rules := make([]*v1pb.QualityRule, 0, len(aggregateFunctions)+1)
	for _, function := range aggregateFunctions {
		rules = append(rules, run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
			v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
			emptyGUID, qualityAggregateEmptyConfig(function, v1pb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_FAIL)))
	}
	// PASS here proves the epoch MAX(DateTime) used to return is gone; the epoch
	// would compute a huge lag and fail the check.
	freshness := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		v1pb.QualityDimension_QUALITY_DIMENSION_TIMELINESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		emptyGUID, qualityFreshnessEmptyConfig(v1pb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_PASS))
	rules = append(rules, freshness)

	executions := run.runQualityRules(t, rules...)
	byRule := make(map[string]*v1pb.QualityExecution, len(executions))
	for _, execution := range executions {
		byRule[execution.GetRule()] = run.waitForQualityExecution(t, execution.GetName())
	}
	for index, function := range aggregateFunctions {
		execution := byRule[rules[index].GetName()]
		require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, execution.GetOutcome(), function.String())
		require.Contains(t, execution.GetExecutedSql(), "OrNull(`amount`)", function.String())
	}
	emptyFreshness := byRule[freshness.GetName()]
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, emptyFreshness.GetOutcome())
	require.Contains(t, emptyFreshness.GetExecutedSql(), "maxOrNull(`created_at`)")
}

// qualityAggregateEmptyConfig builds an aggregate rule whose empty-set verdict is
// decided by onEmpty.
func qualityAggregateEmptyConfig(function v1pb.QualityAggregateFunction, onEmpty v1pb.QualityEmptyBehavior) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{
		Config: &v1pb.QualityRuleConfig_Aggregate{Aggregate: &v1pb.AggregateConfig{
			Column:   "amount",
			Function: function,
			Min:      qualityPtr(0.0),
			Max:      qualityPtr(100.0),
		}},
		OnEmpty: onEmpty,
	}
}

// qualityFreshnessEmptyConfig builds a freshness rule whose empty-set verdict is
// decided by onEmpty.
func qualityFreshnessEmptyConfig(onEmpty v1pb.QualityEmptyBehavior) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{
		Config: &v1pb.QualityRuleConfig_Freshness{Freshness: &v1pb.FreshnessConfig{
			TimestampColumn: "created_at",
			MaxLagSeconds:   3600,
		}},
		OnEmpty: onEmpty,
	}
}

// qualityReferentialIntegrityConfig builds a rule over the dq_child/dq_parent
// fixture tables.
func qualityReferentialIntegrityConfig(allowNull bool) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{
		Config: &v1pb.QualityRuleConfig_ReferentialIntegrity{ReferentialIntegrity: &v1pb.ReferentialIntegrityConfig{
			ChildColumn:  "status",
			ParentTable:  "dq_parent",
			ParentColumn: "code",
			AllowNull:    allowNull,
		}},
	}
}

// ClickHouse's SAMPLE clause needs a per-table SAMPLE BY declaration and samples
// granules rather than rows, so a percentage sample is refused before it could
// silently read every row.
func assertClickHouseRejectsPercentSampling(t *testing.T, run *engineRun) {
	t.Helper()

	_, err := run.qualityClient().CreateQualityRule(run.ctx, engineAuthorizedRequest(run.env.AdminToken(), &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:     "percentage sampling is unsupported",
			Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
			RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
			Target:    &v1pb.QualityTarget{MetaGuid: run.ordersGUID, MetaType: v1pb.MetaType_TABLE},
			Config: &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_NullPercent{NullPercent: &v1pb.NullPercentConfig{
					Column: "note", MaxNullCount: qualityPtr(int64(0)),
				}},
				Sampling: &v1pb.QualityRuleSampling{
					Method: &v1pb.QualityRuleSampling_Percent{Percent: 10},
				},
			},
			Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a sampling method the engine cannot run is refused at save time")
	require.Contains(t, err.Error(), "cannot sample by percentage")
}

const clickhouseUsersDDL = `
CREATE TABLE users (
  id UInt32,
  name String,
  age UInt8
) ENGINE = MergeTree ORDER BY id;`

const clickhouseOrdersDDL = `
CREATE TABLE orders (
  id UInt32,
  user_id UInt32,
  amount Decimal(10,2),
  note Nullable(String),
  created_at DateTime,
  INDEX idx_amount amount TYPE minmax GRANULARITY 1
) ENGINE = MergeTree PARTITION BY toYYYYMM(created_at) ORDER BY id;`

// A materialized view with an explicit TO target stores its rows in a table the
// caller names; the view itself only carries the transformation.
const clickhouseMaterializedViewTargetDDL = `
CREATE TABLE mv_user_order_target (
  user_id UInt32,
  user_name String,
  order_amount Decimal(10,2)
) ENGINE = MergeTree ORDER BY user_id;`

// The referential-integrity fixture pairs a non-Nullable parent key with a child
// holding one valid value, one orphan and one NULL.
const clickhouseDqParentDDL = `
CREATE TABLE dq_parent (
  code String
) ENGINE = Memory;`

const clickhouseDqChildDDL = `
CREATE TABLE dq_child (
  id UInt32,
  status Nullable(String)
) ENGINE = Memory;`

// The empty-set fixture has no rows so every aggregate and the freshness MAX
// see zero rows.
const clickhouseDqEmptyDDL = `
CREATE TABLE dq_empty (
  id UInt32,
  amount Decimal(10,2),
  created_at DateTime
) ENGINE = Memory;`

const clickhouseUsersSeed = `
INSERT INTO users (id, name, age) VALUES (1, 'alice', 31), (2, 'bob', 25);`

const clickhouseDqParentSeed = `
INSERT INTO dq_parent (code) VALUES ('a'), ('b');`

const clickhouseDqChildSeed = `
INSERT INTO dq_child (id, status) VALUES (1, 'a'), (2, 'zzz'), (3, NULL);`

// assertClickHouseHTTPTransport dials the server's HTTP interface through the driver.
//
// The HTTP transport is the only way through a reverse proxy or ClickHouse Cloud, and it is
// selected by a connection parameter rather than by the port. Nothing else drives it, so a
// break here would leave that deployment shape silently unusable — and the transport picks
// TLS by whether a config is present, which a parameter-level unit test cannot check.
func assertClickHouseHTTPTransport(t *testing.T, source integrationenv.EngineSource, run *engineRun) {
	t.Helper()

	if source.HTTPPort == "" {
		t.Skip("the ClickHouse source publishes no HTTP port")
	}
	driver := &clickhouse.Driver{}
	opened, err := driver.Open(run.ctx, storepb.Engine_CLICKHOUSE, db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Host:     source.Host,
			Port:     source.HTTPPort,
			Username: source.User,
			// `protocol=http` is what selects the HTTP transport; the port alone does not.
			ExtraConnectionParameters: map[string]string{"protocol": "http"},
		},
		// The fixture's own database, not the metadata path the API addresses it by.
		ConnectionContext: db.ConnectionContext{InstanceID: "clickhouse-http", DatabaseName: run.fixture.database},
		Password:          source.Password,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = opened.Close(context.Background())
	})

	require.NoError(t, opened.Ping(run.ctx))
	schema, err := opened.SyncDBSchema(run.ctx)
	require.NoError(t, err)
	require.Len(t, schema.Schemas, 1)
	require.NotEmpty(t, schema.Schemas[0].Tables, "the HTTP transport must read the same catalog")
}

// assertClickHouseIndexAndPartition pins the two table facts a MergeTree table has that no
// other engine spells the same way: its data-skipping index (its ORDER BY is the sorting key,
// not an index) and the partitions that currently hold rows.
func assertClickHouseIndexAndPartition(t *testing.T, run *engineRun) {
	t.Helper()

	orders := run.env.GetMetadata(run.ctx, t, run.ordersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	require.Equal(t, []string{"id"}, orders.GetSortingKeys())

	indexes := orders.GetIndexes()
	require.Len(t, indexes, 1)
	require.Equal(t, "idx_amount", indexes[0].GetName())
	require.Equal(t, "minmax", indexes[0].GetType())
	require.Equal(t, []string{"amount"}, indexes[0].GetExpressions())

	// The seed writes its three rows into one month, so the table has exactly one partition,
	// named the way the server names it.
	partitions := orders.GetPartitions()
	require.Len(t, partitions, 1)
	require.Equal(t, "202601", partitions[0].GetName())
}

const clickhouseOrdersSeed = `
INSERT INTO orders (id, user_id, amount, note, created_at) VALUES
  (1, 1, 9.99, NULL, '2026-01-01 00:00:00'),
  (2, 2, 19.99, 'second', '2026-01-02 00:00:00'),
  (3, 1, 29.99, 'third', '2026-01-03 00:00:00');`

const clickhouseViewDDL = `
CREATE VIEW user_order_view AS
SELECT u.id AS user_id, u.name AS user_name, o.amount AS order_amount
FROM users u
JOIN orders o ON u.id = o.user_id;`

const clickhouseMaterializedViewDDL = `
CREATE MATERIALIZED VIEW mv_user_order TO mv_user_order_target AS
SELECT u.id AS user_id, u.name AS user_name, o.amount AS order_amount
FROM users u
JOIN orders o ON u.id = o.user_id;`
