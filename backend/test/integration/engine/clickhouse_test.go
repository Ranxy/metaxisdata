//go:build integration

package engine

import (
	"context"
	"strings"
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
	t.Run("percentile aggregates use quantileOrNull and follow on_empty", func(t *testing.T) {
		assertClickHousePercentile(t, run)
	})
	t.Run("temporal literals with a time zone or wrong shape are rejected at save time", func(t *testing.T) {
		assertClickHouseRejectsInvalidTemporalLiterals(t, run)
	})
	t.Run("generated columns stay visible through sampled and referential rules", func(t *testing.T) {
		assertClickHouseGeneratedColumns(t, run)
	})
	t.Run("every data quality rule type executes against the engine", func(t *testing.T) {
		assertClickHouseRuleMatrix(t, run)
	})
	t.Run("Date and DateTime64(3) columns execute range rules", func(t *testing.T) {
		assertClickHouseTemporalRules(t, run)
	})
	t.Run("a real ClickHouse server error is classified on the execution", func(t *testing.T) {
		assertClickHouseQualityErrorClassification(t, run)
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
		clickhouseDqGeneratedDDL,
		clickhouseDqGeneratedParentDDL,
		clickhouseDqMatrixDDL,
		clickhouseDqMatrixParentDDL,
		clickhouseDqMatrixCodesDDL,
		clickhouseDqMatrixTotalsDDL,
		clickhouseDqTemporalDDL,
		clickhouseDqChangeDDL,
		clickhouseDqSegmentsDDL,
		clickhouseUsersSeed,
		clickhouseOrdersSeed,
		clickhouseDqParentSeed,
		clickhouseDqChildSeed,
		clickhouseDqGeneratedSeed,
		clickhouseDqGeneratedParentSeed,
		clickhouseDqMatrixSeed,
		clickhouseDqMatrixParentSeed,
		clickhouseDqMatrixCodesSeed,
		clickhouseDqMatrixTotalsSeed,
		clickhouseDqTemporalSeed,
		clickhouseDqChangeSeed,
		clickhouseDqSegmentsSeed,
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
		childGUID, qualityReferentialIntegrityConfig("status", "dq_parent", false))
	nullsAllowed := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		childGUID, qualityReferentialIntegrityConfig("status", "dq_parent", true))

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

// assertClickHousePercentile runs ClickHouse's native quantile through a
// non-empty and an empty target. quantileOrNull keeps the empty answer NULL so
// on_empty decides it, and the bound level proves the parametric placeholder
// binds on the driver path rather than only compiling.
func assertClickHousePercentile(t *testing.T, run *engineRun) {
	t.Helper()

	emptyGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "dq_empty")
	require.Equal(t, run.fixture.guid("dq_empty"), emptyGUID)

	observed := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		run.ordersGUID, qualityAggregatePercentileConfig("amount", 50, 15, 25, v1pb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_FAIL))
	empty := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		emptyGUID, qualityAggregatePercentileConfig("amount", 50, 15, 25, v1pb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_FAIL))

	executions := run.runQualityRules(t, observed, empty)
	byRule := make(map[string]*v1pb.QualityExecution, len(executions))
	for _, execution := range executions {
		byRule[execution.GetRule()] = run.waitForQualityExecution(t, execution.GetName())
	}

	nonEmpty := byRule[observed.GetName()]
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, nonEmpty.GetOutcome(),
		"the three orders' median 19.99 sits inside the open 15..25 interval")
	require.Equal(t, int64(3), nonEmpty.GetTotalRows())
	require.Contains(t, nonEmpty.GetExecutedSql(), "quantileOrNull(")
	require.Contains(t, nonEmpty.GetExecutedSql(), "`amount`")

	emptyExecution := byRule[empty.GetName()]
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, emptyExecution.GetOutcome(),
		"quantile over no rows must be NULL, so on_empty=fail decides the verdict")
	require.Equal(t, int64(0), emptyExecution.GetTotalRows())
	require.Contains(t, emptyExecution.GetExecutedSql(), "quantileOrNull(")
}

// assertClickHouseRejectsInvalidTemporalLiterals proves the save path uses the
// declared temporal type: ClickHouse rejects a time on Date, a time zone suffix
// on DateTime and DateTime64(3), and a fraction on DateTime, so none of them can
// reach the rule store as a rule that only fails at run time.
func assertClickHouseRejectsInvalidTemporalLiterals(t *testing.T, run *engineRun) {
	t.Helper()

	temporalGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "dq_temporal")
	require.Equal(t, run.fixture.guid("dq_temporal"), temporalGUID)

	for _, test := range []struct {
		name    string
		guid    string
		column  string
		value   string
		wantMsg string
	}{
		{name: "time zone suffix", guid: run.ordersGUID, column: "created_at", value: "2026-01-01T00:00:00Z", wantMsg: "UTC offset"},
		{name: "fraction on DateTime", guid: run.ordersGUID, column: "created_at", value: "2026-01-01 00:00:00.123", wantMsg: "not a date or timestamp"},
		{name: "time on Date", guid: temporalGUID, column: "event_date", value: "2026-01-01 00:00:00", wantMsg: "not a date"},
		{name: "time zone suffix on DateTime64", guid: temporalGUID, column: "event_at", value: "2026-01-01T00:00:00.000Z", wantMsg: "UTC offset"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := run.qualityClient().CreateQualityRule(run.ctx, engineAuthorizedRequest(run.env.AdminToken(), &v1pb.CreateQualityRuleRequest{
				Parent: "workspaces/-",
				Rule: &v1pb.QualityRule{
					Title:     "ClickHouse temporal literal " + test.name,
					Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
					RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
					Target:    &v1pb.QualityTarget{MetaGuid: test.guid, MetaType: v1pb.MetaType_TABLE},
					Config: &v1pb.QualityRuleConfig{
						Config: &v1pb.QualityRuleConfig_Range{Range: &v1pb.RangeConfig{
							Column: test.column,
							Min:    qualityPtr(test.value),
						}},
					},
					Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
				},
			}))
			require.Error(t, err)
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
			require.Contains(t, err.Error(), test.wantMsg)
		})
	}
}

// qualityAggregatePercentileConfig builds a percentile aggregate with a fail
// interval and an empty-set verdict.
func qualityAggregatePercentileConfig(column string, percentile, minValue, maxValue float64, onEmpty v1pb.QualityEmptyBehavior) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{
		Config: &v1pb.QualityRuleConfig_Aggregate{Aggregate: &v1pb.AggregateConfig{
			Column:     column,
			Function:   v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_PERCENTILE,
			Percentile: qualityPtr(percentile),
			Min:        qualityPtr(minValue),
			Max:        qualityPtr(maxValue),
		}},
		OnEmpty: onEmpty,
	}
}

// assertClickHouseGeneratedColumns runs rules over a table with MATERIALIZED and
// ALIAS columns. ClickHouse's SELECT * omits generated columns, so a bounded
// sample or referential child relation built from SELECT * fails with Code 47 as
// soon as an outer predicate or sample list reads one; the failure and passing
// evidence must also carry the generated value.
func assertClickHouseGeneratedColumns(t *testing.T, run *engineRun) {
	t.Helper()

	generatedGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "dq_generated")
	require.Equal(t, run.fixture.guid("dq_generated"), generatedGUID)

	// max_rows sampling reads the bounded derived relation, whose SELECT list must
	// name both generated columns.
	sampledMaterialized := qualityNullPercentConfig("amount_with_tax")
	sampledMaterialized.Sampling = &v1pb.QualityRuleSampling{
		Method: &v1pb.QualityRuleSampling_MaxRows{MaxRows: 10},
	}
	sampledAlias := qualityNullPercentConfig("amount_label")
	sampledAlias.Sampling = &v1pb.QualityRuleSampling{
		Method: &v1pb.QualityRuleSampling_MaxRows{MaxRows: 10},
	}
	materializedRule := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		generatedGUID, sampledMaterialized)
	aliasRule := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		generatedGUID, sampledAlias)

	// The referential rule checks the ALIAS column; its failure and passing samples
	// select every child column, both generated ones included.
	referential := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		generatedGUID, qualityReferentialIntegrityConfig("amount_label", "dq_generated_parent", false))

	executions := run.runQualityRules(t, materializedRule, aliasRule, referential)
	byRule := make(map[string]*v1pb.QualityExecution, len(executions))
	for _, execution := range executions {
		byRule[execution.GetRule()] = run.waitForQualityExecution(t, execution.GetName())
	}

	// Each sampled rule counts all three rows (the bound is larger than the table)
	// and must have read the generated columns by name.
	for _, rule := range []*v1pb.QualityRule{materializedRule, aliasRule} {
		execution := byRule[rule.GetName()]
		require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, execution.GetOutcome())
		require.Equal(t, int64(3), execution.GetTotalRows())
		require.Contains(t, execution.GetExecutedSql(), "SELECT `id`, `amount`, `amount_with_tax`, `amount_label` FROM")
		require.NotContains(t, execution.GetExecutedSql(), "SELECT *")
	}

	// The seed's third row maps to label v3, which has no parent.
	orphans := byRule[referential.GetName()]
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, orphans.GetOutcome())
	require.Equal(t, int64(3), orphans.GetTotalRows())
	require.Equal(t, int64(1), orphans.GetFailedRows())
	require.Contains(t, orphans.GetExecutedSql(), "NOT EXISTS (SELECT 1 FROM")
	require.Contains(t, orphans.GetExecutedSql(), "SELECT `id`, `amount`, `amount_with_tax`, `amount_label` FROM")
	require.Equal(t, []string{"v3"}, sampleColumnValues(orphans.GetSamples(), "amount_label"))
	require.ElementsMatch(t, []string{"v1", "v2"}, sampleColumnValues(orphans.GetPassingSamples(), "amount_label"))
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

// qualityReferentialIntegrityConfig builds a referential rule over a fixture
// child column and parent table, matching the parent's code column.
func qualityReferentialIntegrityConfig(childColumn, parentTable string, allowNull bool) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{
		Config: &v1pb.QualityRuleConfig_ReferentialIntegrity{ReferentialIntegrity: &v1pb.ReferentialIntegrityConfig{
			ChildColumn:  childColumn,
			ParentTable:  parentTable,
			ParentColumn: "code",
			AllowNull:    allowNull,
		}},
	}
}

// sampleColumnValues collects one sample column's display value across rows.
func sampleColumnValues(samples []*v1pb.FailureSample, column string) []string {
	values := make([]string, 0, len(samples))
	for _, sample := range samples {
		for _, value := range sample.GetColumns() {
			if value.GetColumn() == column {
				values = append(values, value.GetValue())
			}
		}
	}
	return values
}

// assertClickHouseRuleMatrix runs one real execution of all 20 quality rule types
// against ClickHouse. The fixture in clickhouseDqMatrixDDL holds five rows so each
// rule has one unambiguous violation, and every assertion names the verdict, the
// row counts and the compiled SQL shape the engine had to accept. The hive*
// configuration builders in hive_test.go are shared by the engine scenarios in
// this package.
//
//	row 1  gold/paid, sku abc-1, valid ID card
//	row 2  note NULL
//	row 3  status void, sku 'x', gross < net, invalid ID card
//	row 4  gold/paid, sku abc-1 (duplicate of row 1)
//	row 5  amount 150, email without '@', user_id without a parent
func assertClickHouseRuleMatrix(t *testing.T, run *engineRun) {
	t.Helper()

	database := run.fixture.database
	matrixGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "dq_matrix")
	require.Equal(t, run.fixture.guid("dq_matrix"), matrixGUID)
	temporalGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "dq_temporal")
	require.Equal(t, run.fixture.guid("dq_temporal"), temporalGUID)
	segmentsGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "dq_segments")
	require.Equal(t, run.fixture.guid("dq_segments"), segmentsGUID)
	changeGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "dq_change")
	require.Equal(t, run.fixture.guid("dq_change"), changeGUID)
	totalsGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "dq_matrix_totals")
	require.Equal(t, run.fixture.guid("dq_matrix_totals"), totalsGUID)

	// Batch 1: row and value rules on dq_matrix. The duplicate sku and the duplicate
	// (tier, status) pair are the same two rows; status 'void' fails all three
	// accepted-values sources.
	rowCount := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		matrixGUID, qualityRowCountConfig(1))
	nullPercent := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, qualityNullPercentConfig("note"))
	unique := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		v1pb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		matrixGUID, qualityUniqueConfig("sku"))
	uniqueCombination := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION,
		v1pb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		matrixGUID, clickhouseUniqueCombinationConfig("tier", "status"))
	acceptedList := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, qualityAcceptedValuesConfig("status", "paid", "open"))
	acceptedField := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveAcceptedValuesFieldConfig("status", "canonical_status"))
	acceptedQuery := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveAcceptedValuesQueryConfig("status", "SELECT code FROM "+database+".dq_matrix_codes", "code"))
	rangeRule := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveRangeConfig("amount", "0", "100"))
	regexRule := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		matrixGUID, qualityRegexConfig("email", `^[a-z0-9.]+@[a-z0-9.]+$`))
	stringLength := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveStringLengthConfig("sku", 3, 8))

	first := runClickHouseQualityBatch(t, run, rowCount, nullPercent, unique, uniqueCombination,
		acceptedList, acceptedField, acceptedQuery, rangeRule, regexRule, stringLength)

	assertClickHouseOutcome(t, "row_count", first[rowCount.GetName()], v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 5)
	require.InDelta(t, 5.0, first[rowCount.GetName()].GetObservedValue(), 0.001)
	require.Contains(t, first[rowCount.GetName()].GetExecutedSql(), "SELECT COUNT(*) AS total_rows FROM `"+database+"`.`dq_matrix`")

	nullExecution := first[nullPercent.GetName()]
	assertClickHouseOutcome(t, "null_percent", nullExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, nullExecution.GetExecutedSql(), "SUM(CASE WHEN `note` IS NULL THEN 1 ELSE 0 END) AS failed_rows")
	require.Len(t, nullExecution.GetSamples(), 1)
	require.Equal(t, []string{"id", "note"}, clickhouseSampleColumns(nullExecution.GetSamples()[0]))
	require.Equal(t, []string{"2"}, sampleColumnValues(nullExecution.GetSamples(), "id"))
	require.True(t, nullExecution.GetSamples()[0].GetColumns()[1].GetIsNull())

	uniqueExecution := first[unique.GetName()]
	assertClickHouseOutcome(t, "unique", uniqueExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, uniqueExecution.GetExecutedSql(), "GROUP BY `sku`")
	require.Contains(t, uniqueExecution.GetExecutedSql(), "cnt > 1 AND `__dq_keyed` = 1")
	require.Equal(t, []string{"abc-1"}, sampleColumnValues(uniqueExecution.GetSamples(), "sku"))

	combinationExecution := first[uniqueCombination.GetName()]
	assertClickHouseOutcome(t, "unique_combination", combinationExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, combinationExecution.GetExecutedSql(), "GROUP BY `tier`, `status`")
	require.Equal(t, []string{"gold"}, sampleColumnValues(combinationExecution.GetSamples(), "tier"))

	acceptedListExecution := first[acceptedList.GetName()]
	assertClickHouseOutcome(t, "accepted_values list", acceptedListExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, acceptedListExecution.GetExecutedSql(), "`status` IS NULL OR `status` NOT IN (?, ?)")
	require.Equal(t, []string{"id", "status"}, clickhouseSampleColumns(acceptedListExecution.GetSamples()[0]))
	require.Equal(t, []string{"void"}, sampleColumnValues(acceptedListExecution.GetSamples(), "status"))

	acceptedFieldExecution := first[acceptedField.GetName()]
	assertClickHouseOutcome(t, "accepted_values field", acceptedFieldExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, acceptedFieldExecution.GetExecutedSql(),
		"`status` IS NULL OR `status` NOT IN (SELECT `canonical_status` FROM `"+database+"`.`dq_matrix` WHERE `canonical_status` IS NOT NULL)")

	acceptedQueryExecution := first[acceptedQuery.GetName()]
	assertClickHouseOutcome(t, "accepted_values query", acceptedQueryExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, acceptedQueryExecution.GetExecutedSql(),
		"`status` IS NULL OR `status` NOT IN (SELECT dq_values.`code` FROM (SELECT code FROM "+database+".dq_matrix_codes\n) dq_values WHERE dq_values.`code` IS NOT NULL)")

	rangeExecution := first[rangeRule.GetName()]
	assertClickHouseOutcome(t, "range", rangeExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, rangeExecution.GetExecutedSql(), "`amount` <= ? OR `amount` >= ?")
	require.Equal(t, []string{"5"}, sampleColumnValues(rangeExecution.GetSamples(), "id"))

	regexExecution := first[regexRule.GetName()]
	assertClickHouseOutcome(t, "regex", regexExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, regexExecution.GetExecutedSql(), "`email` IS NULL OR NOT match(`email`, ?)")
	require.Equal(t, []string{"erin.example.com"}, sampleColumnValues(regexExecution.GetSamples(), "email"))

	lengthExecution := first[stringLength.GetName()]
	assertClickHouseOutcome(t, "string_length", lengthExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, lengthExecution.GetExecutedSql(), "lengthUTF8(`sku`) < ? OR lengthUTF8(`sku`) > ?")
	require.Equal(t, []string{"x"}, sampleColumnValues(lengthExecution.GetSamples(), "sku"))

	// Batch 2: relation, freshness, custom SQL, aggregate and CEL rules. The
	// referential rule reads a non-Nullable child key and a parent holding ids 1-4,
	// so row 5 is the only orphan; row 3 has gross < net; seen_at is seeded with the
	// server's now64(3) so freshness passes without a clock assumption.
	referential := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveReferentialConfig("user_id", "dq_matrix_parent", "id"))
	crossColumn := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveCrossColumnConfig("gross", "net", v1pb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_GTE))
	freshness := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		v1pb.QualityDimension_QUALITY_DIMENSION_TIMELINESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		temporalGUID, hiveFreshnessConfig("seen_at", 3600))
	customSQL := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveCustomSQLConfig("SELECT * FROM "+database+".dq_matrix WHERE amount > 100 -- trailing comment"))
	aggregateSum := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveAggregateConfig(v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM, nil))
	cel := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
		v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, clickhouseCELConfig("amount >= 0.0 && amount <= 100.0", []string{"amount"}, 100))

	second := runClickHouseQualityBatch(t, run, referential, crossColumn, freshness, customSQL, aggregateSum, cel)

	referentialExecution := second[referential.GetName()]
	assertClickHouseOutcome(t, "referential_integrity", referentialExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, referentialExecution.GetExecutedSql(),
		"NOT EXISTS (SELECT 1 FROM `"+database+"`.`dq_matrix_parent` p WHERE p.`id` = c.`user_id`)")
	require.Contains(t, referentialExecution.GetExecutedSql(),
		"SELECT `id`, `user_id`, `status`, `canonical_status`, `amount`, `gross`, `net`, `email`, `sku`, `note`, `id_card`, `tier` FROM `"+database+"`.`dq_matrix`")
	require.Equal(t, []string{"5"}, sampleColumnValues(referentialExecution.GetSamples(), "user_id"))

	crossColumnExecution := second[crossColumn.GetName()]
	assertClickHouseOutcome(t, "cross_column", crossColumnExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, crossColumnExecution.GetExecutedSql(), "NOT (`gross` >= `net`)")
	require.Equal(t, []string{"3"}, sampleColumnValues(crossColumnExecution.GetSamples(), "id"))

	freshnessExecution := second[freshness.GetName()]
	assertClickHouseOutcome(t, "freshness", freshnessExecution, v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 3)
	require.Equal(t, v1pb.QualityObservedKind_QUALITY_OBSERVED_KIND_SECONDS, freshnessExecution.GetObservedKind())
	require.GreaterOrEqual(t, freshnessExecution.GetObservedValue(), 0.0)
	require.Less(t, freshnessExecution.GetObservedValue(), 3600.0)
	require.Contains(t, freshnessExecution.GetExecutedSql(), "maxOrNull(`seen_at`) AS max_ts")
	require.Contains(t, freshnessExecution.GetExecutedSql(), "dateDiff('second', maxOrNull(`seen_at`), now()) AS lag_seconds")

	customSQLExecution := second[customSQL.GetName()]
	assertClickHouseOutcome(t, "custom_sql", customSQLExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 0)
	require.Contains(t, customSQLExecution.GetExecutedSql(),
		"SELECT COUNT(*) AS failed_rows FROM (SELECT * FROM "+database+".dq_matrix WHERE amount > 100 -- trailing comment\n) dq")
	require.Equal(t, []string{"5"}, sampleColumnValues(customSQLExecution.GetSamples(), "id"))

	aggregateExecution := second[aggregateSum.GetName()]
	assertClickHouseOutcome(t, "aggregate SUM", aggregateExecution, v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 5)
	require.InDelta(t, 250.0, aggregateExecution.GetObservedValue(), 0.001)
	require.Contains(t, aggregateExecution.GetExecutedSql(), "sumOrNull(`amount`) AS observed")

	// The CEL sample selects the table's sorting-key locator `id` before the
	// referenced column, so the failing row is identifiable.
	celExecution := second[cel.GetName()]
	assertClickHouseOutcome(t, "cel_expression", celExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, celExecution.GetExecutedSql(), "SELECT `id`, `amount` FROM `"+database+"`.`dq_matrix` LIMIT 100")
	celSamples := celExecution.GetSamples()
	require.Len(t, celSamples, 1)
	require.Equal(t, []string{"id", "amount"}, clickhouseSampleColumns(celSamples[0]))
	require.Equal(t, []string{"5"}, sampleColumnValues(celSamples, "id"))
	require.Equal(t, []string{"150"}, sampleColumnValues(celSamples, "amount"))
	require.ElementsMatch(t, []string{"1", "2", "3", "4"}, sampleColumnValues(celExecution.GetPassingSamples(), "id"))

	// Batch 3: metadata drift, grouped row counts, a same-database reconciliation
	// and the standard-code validator. The drift rule reads the registry and runs
	// no SQL, so its executed statement must stay empty.
	schemaDriftPass := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveSchemaDriftConfig("UInt32"))
	schemaDriftFail := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveSchemaDriftConfig("UInt64"))
	groupCheck := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, clickhouseGroupCheckConfig([]string{"tier"}, 2))
	crossTable := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveCrossTableConfig(totalsGUID))
	standardCode := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		matrixGUID, hiveStandardCodeConfig("id_card"))

	third := runClickHouseQualityBatch(t, run, schemaDriftPass, schemaDriftFail, groupCheck, crossTable, standardCode)

	schemaPassExecution := third[schemaDriftPass.GetName()]
	assertClickHouseOutcome(t, "schema_drift matching", schemaPassExecution, v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 1)
	require.Empty(t, schemaPassExecution.GetExecutedSql())

	schemaFailExecution := third[schemaDriftFail.GetName()]
	assertClickHouseOutcome(t, "schema_drift type change", schemaFailExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 1)
	require.Empty(t, schemaFailExecution.GetExecutedSql())
	require.Equal(t, []string{"type: UInt64 -> UInt32"}, sampleColumnValues(schemaFailExecution.GetSamples(), "id"))

	groupExecution := third[groupCheck.GetName()]
	assertClickHouseOutcome(t, "group_check", groupExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 3)
	require.Contains(t, groupExecution.GetExecutedSql(), "SUM(CASE WHEN cnt < ? THEN 1 ELSE 0 END) AS failed_groups")
	require.Contains(t, groupExecution.GetExecutedSql(), "GROUP BY `tier`")
	require.Equal(t, []string{"tier", "group_rows"}, clickhouseSampleColumns(groupExecution.GetSamples()[0]))
	require.Equal(t, []string{"bronze"}, sampleColumnValues(groupExecution.GetSamples(), "tier"))
	require.Equal(t, []string{"1"}, sampleColumnValues(groupExecution.GetSamples(), "group_rows"))

	crossTableExecution := third[crossTable.GetName()]
	assertClickHouseOutcome(t, "cross_table", crossTableExecution, v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 0)
	require.InDelta(t, 0.0, crossTableExecution.GetObservedValue(), 0.001)
	require.Contains(t, crossTableExecution.GetExecutedSql(),
		"SELECT (SELECT sumOrNull(`amount`) FROM `"+database+"`.`dq_matrix`) AS left_value, "+
			"(SELECT sumOrNull(`amount`) FROM `"+database+"`.`dq_matrix_totals`) AS right_value")
	require.Empty(t, crossTableExecution.GetReferenceExecutedSql(), "a same-database reference shares the target's connection")

	standardCodeExecution := third[standardCode.GetName()]
	assertClickHouseOutcome(t, "standard_code", standardCodeExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, standardCodeExecution.GetExecutedSql(), "SELECT `id`, `id_card` FROM `"+database+"`.`dq_matrix` LIMIT 100")
	standardSamples := standardCodeExecution.GetSamples()
	require.Len(t, standardSamples, 1)
	require.Equal(t, []string{"id", "id_card"}, clickhouseSampleColumns(standardSamples[0]))
	require.Equal(t, []string{"3"}, sampleColumnValues(standardSamples, "id"))
	require.Equal(t, []string{"*******"}, sampleColumnValues(standardSamples, "id_card"), "a resident ID card is redacted in the sample")

	// row_count_change: the first run records the baseline, the second compares
	// against it after one inserted row (a 50% increase over the 10% bound).
	rowCountChange := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		changeGUID, clickhouseRowCountChangeConfig(10, 10))
	firstChange := runClickHouseQualityBatch(t, run, rowCountChange)
	changeBaseline := firstChange[rowCountChange.GetName()]
	assertClickHouseOutcome(t, "row_count_change baseline", changeBaseline, v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 2)
	require.Nil(t, changeBaseline.BaselineValue, "the first run only records the baseline")
	require.Contains(t, changeBaseline.GetExecutedSql(), "SELECT COUNT(*) AS total_rows FROM `"+database+"`.`dq_change`")

	require.NoError(t, run.source.Exec(run.ctx, database, "INSERT INTO dq_change (id) VALUES (3)"))
	secondChange := runClickHouseQualityBatch(t, run, rowCountChange)
	changeJudged := secondChange[rowCountChange.GetName()]
	assertClickHouseOutcome(t, "row_count_change judged", changeJudged, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 0, 3)
	require.NotNil(t, changeJudged.BaselineValue, "the judged run records the count it compared against")
	require.Equal(t, 2.0, changeJudged.GetBaselineValue())
	require.NotNil(t, changeJudged.GetBaselineTime())

	// segment_check needs two runs: the first records the baseline, the second
	// judges after one segment's rows are removed.
	segmentRule := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_SEGMENT_CHECK,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		segmentsGUID, hiveSegmentCheckConfig([]string{"region"}))
	firstSegment := runClickHouseQualityBatch(t, run, segmentRule)
	segmentBaseline := firstSegment[segmentRule.GetName()]
	assertClickHouseOutcome(t, "segment_check baseline", segmentBaseline, v1pb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, 0, 0)
	require.Contains(t, segmentBaseline.GetExecutedSql(),
		"SELECT `region`, COUNT(*) AS segment_rows FROM `"+database+"`.`dq_segments` GROUP BY `region` ORDER BY segment_rows DESC, `region` LIMIT 501")
	baselineEvidence := segmentBaseline.GetSegmentEvidence()
	require.NotNil(t, baselineEvidence)
	require.Len(t, baselineEvidence.GetObserved(), 3)
	require.Zero(t, baselineEvidence.GetBaselineRuns())

	require.NoError(t, run.source.Exec(run.ctx, database,
		"ALTER TABLE dq_segments DELETE WHERE id = 3 SETTINGS mutations_sync = 1"))
	secondSegment := runClickHouseQualityBatch(t, run, segmentRule)
	segmentJudged := secondSegment[segmentRule.GetName()]
	assertClickHouseOutcome(t, "segment_check judged", segmentJudged, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 3)
	require.Contains(t, segmentJudged.GetExecutedSql(), "GROUP BY `region`")
	require.Contains(t, segmentJudged.GetExecutedSql(), "ORDER BY segment_rows DESC, `region`")
	judgedEvidence := segmentJudged.GetSegmentEvidence()
	require.NotNil(t, judgedEvidence)
	require.Equal(t, int32(1), judgedEvidence.GetBaselineRuns())
	require.Equal(t, int64(3), judgedEvidence.GetExpectedCount())
	require.Len(t, judgedEvidence.GetDisappeared(), 1)
	require.Equal(t, []string{"east"}, judgedEvidence.GetDisappeared()[0].GetValues())
}

// assertClickHouseTemporalRules runs range rules over the fixture's Date and
// DateTime64(3) columns. The Date range excludes the third row; the DateTime64
// range includes its exact upper bound, so the comparison keeps full precision.
func assertClickHouseTemporalRules(t *testing.T, run *engineRun) {
	t.Helper()

	temporalGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "dq_temporal")
	require.Equal(t, run.fixture.guid("dq_temporal"), temporalGUID)

	dateRange := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		temporalGUID, clickhouseInclusiveRangeConfig("event_date", "2026-01-01", "2026-01-02"))
	dateTimeRange := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		temporalGUID, clickhouseInclusiveRangeConfig("event_at", "2026-01-01 00:00:00.000", "2026-01-03 00:00:00.789"))

	byRule := runClickHouseQualityBatch(t, run, dateRange, dateTimeRange)

	dateExecution := byRule[dateRange.GetName()]
	assertClickHouseOutcome(t, "range on Date", dateExecution, v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 3)
	require.Contains(t, dateExecution.GetExecutedSql(), "`event_date` < ? OR `event_date` > ?")
	require.Equal(t, []string{"id", "event_date"}, clickhouseSampleColumns(dateExecution.GetSamples()[0]))
	require.Equal(t, []string{"3"}, sampleColumnValues(dateExecution.GetSamples(), "id"))

	dateTimeExecution := byRule[dateTimeRange.GetName()]
	assertClickHouseOutcome(t, "range on DateTime64(3)", dateTimeExecution, v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 3)
	require.Contains(t, dateTimeExecution.GetExecutedSql(), "`event_at` < ? OR `event_at` > ?")
}

// assertClickHouseQualityErrorClassification proves a real server exception is
// classified and stored on the execution. The statement is data-dependent so the
// save-time probe's LIMIT 0 still passes; the execution reads users and the server
// refuses 'alice' as UInt8 with Code 6 CANNOT_PARSE_TEXT, which maps to BAD_VALUE.
func assertClickHouseQualityErrorClassification(t *testing.T, run *engineRun) {
	t.Helper()

	database := run.fixture.database
	badValue := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		run.usersGUID, hiveCustomSQLConfig("SELECT id FROM `"+database+"`.`users` WHERE toUInt8(name) = 1"))

	executions := run.runQualityRules(t, badValue)
	require.Len(t, executions, 1)
	execution := run.waitForQualityExecution(t, executions[0].GetName())
	require.Equalf(t, v1pb.QualityStatus_QUALITY_STATUS_ERROR, execution.GetOutcome(),
		"a server conversion error is an execution error (sql=%q error=%q)", execution.GetExecutedSql(), execution.GetErrorMessage())
	require.Equal(t, "BAD_VALUE", execution.GetErrorCode())
	require.Contains(t, execution.GetErrorMessage(), "the target database refused a value the rule bound")
	require.Contains(t, strings.ToLower(execution.GetErrorMessage()), "code: 6")
	require.Contains(t, execution.GetErrorMessage(), "UInt8")
	require.Empty(t, execution.GetSamples())
}

// runClickHouseQualityBatch runs rules and waits for each execution, keyed by the
// rule name the execution names.
func runClickHouseQualityBatch(t *testing.T, run *engineRun, rules ...*v1pb.QualityRule) map[string]*v1pb.QualityExecution {
	t.Helper()
	executions := run.runQualityRules(t, rules...)
	byRule := make(map[string]*v1pb.QualityExecution, len(executions))
	for _, execution := range executions {
		byRule[execution.GetRule()] = run.waitForQualityExecution(t, execution.GetName())
	}
	return byRule
}

func assertClickHouseOutcome(t *testing.T, label string, execution *v1pb.QualityExecution, wantOutcome v1pb.QualityStatus, wantFailed, wantTotal int64) {
	t.Helper()
	require.NotNilf(t, execution, "%s planned no execution", label)
	require.Equalf(t, wantOutcome, execution.GetOutcome(),
		"%s outcome (sql=%q error=%q)", label, execution.GetExecutedSql(), execution.GetErrorMessage())
	require.Equalf(t, wantFailed, execution.GetFailedRows(), "%s failed rows", label)
	require.Equalf(t, wantTotal, execution.GetTotalRows(), "%s total rows", label)
}

func clickhouseSampleColumns(sample *v1pb.FailureSample) []string {
	names := make([]string, 0, len(sample.GetColumns()))
	for _, cell := range sample.GetColumns() {
		names = append(names, cell.GetColumn())
	}
	return names
}

func clickhouseUniqueCombinationConfig(columns ...string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_UniqueCombination{
		UniqueCombination: &v1pb.UniqueCombinationConfig{Columns: columns},
	}}
}

func clickhouseInclusiveRangeConfig(column, minValue, maxValue string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_Range{
		Range: &v1pb.RangeConfig{Column: column, Min: qualityPtr(minValue), Max: qualityPtr(maxValue), Inclusive: true},
	}}
}

func clickhouseGroupCheckConfig(columns []string, minRows int64) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_GroupCheck{
		GroupCheck: &v1pb.GroupCheckConfig{Columns: columns, MinRowsPerGroup: qualityPtr(minRows)},
	}}
}

func clickhouseRowCountChangeConfig(maxIncreasePct, maxDecreasePct float64) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{
		Config: &v1pb.QualityRuleConfig_RowCountChange{RowCountChange: &v1pb.RowCountChangeConfig{
			MaxIncreasePct: qualityPtr(maxIncreasePct),
			MaxDecreasePct: qualityPtr(maxDecreasePct),
		}},
		OnEmpty: v1pb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_PASS,
	}
}

func clickhouseCELConfig(expression string, columns []string, sampleRows int32) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_CelExpression{
		CelExpression: &v1pb.CelExpressionConfig{Expression: expression, Columns: columns, SampleRows: sampleRows},
	}}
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

// The generated-column fixture has one MATERIALIZED and one ALIAS column. SELECT *
// omits both, so only an explicit column list keeps them readable from a DQ
// derived table. The parent holds the labels of rows 1 and 2, making row 3 an
// orphan.
const clickhouseDqGeneratedDDL = `
CREATE TABLE dq_generated (
  id UInt32,
  amount Decimal(10,2),
  amount_with_tax Decimal(10,2) MATERIALIZED amount * 1.2,
  amount_label String ALIAS concat('v', toString(id))
) ENGINE = MergeTree ORDER BY id;`

const clickhouseDqGeneratedParentDDL = `
CREATE TABLE dq_generated_parent (
  code String
) ENGINE = Memory;`

const clickhouseUsersSeed = `
INSERT INTO users (id, name, age) VALUES (1, 'alice', 31), (2, 'bob', 25);`

const clickhouseDqParentSeed = `
INSERT INTO dq_parent (code) VALUES ('a'), ('b');`

const clickhouseDqChildSeed = `
INSERT INTO dq_child (id, status) VALUES (1, 'a'), (2, 'zzz'), (3, NULL);`

const clickhouseDqGeneratedSeed = `
INSERT INTO dq_generated (id, amount) VALUES (1, 10.00), (2, 20.00), (3, 30.00);`

const clickhouseDqGeneratedParentSeed = `
INSERT INTO dq_generated_parent (code) VALUES ('v1'), ('v2');`

// The rule-matrix fixture gives every quality rule type one unambiguous violation
// so the matrix can assert a verdict rather than merely a successful run. Row 3
// carries the short sku, the void status, gross < net and the invalid ID card;
// row 5 the out-of-range amount, the malformed email and the orphan user_id; rows
// 1 and 4 the duplicate sku and (tier, status) pair. MergeTree ORDER BY id records
// the sorting key that locates a failing sample.
const clickhouseDqMatrixDDL = `
CREATE TABLE dq_matrix (
  id UInt32,
  user_id UInt32,
  status String,
  canonical_status String,
  amount Decimal(10,2),
  gross Decimal(10,2),
  net Decimal(10,2),
  email String,
  sku String,
  note Nullable(String),
  id_card String,
  tier String
) ENGINE = MergeTree ORDER BY id;`

const clickhouseDqMatrixParentDDL = `
CREATE TABLE dq_matrix_parent (
  id UInt32
) ENGINE = Memory;`

const clickhouseDqMatrixCodesDDL = `
CREATE TABLE dq_matrix_codes (
  code String
) ENGINE = Memory;`

const clickhouseDqMatrixTotalsDDL = `
CREATE TABLE dq_matrix_totals (
  amount Decimal(10,2)
) ENGINE = Memory;`

// The temporal fixture separates the date-only, millisecond and fresh timestamp
// columns; seen_at is written with the server's own now64(3) so the freshness
// check needs no clock assumption.
const clickhouseDqTemporalDDL = `
CREATE TABLE dq_temporal (
  id UInt32,
  event_date Date,
  event_at DateTime64(3),
  seen_at DateTime64(3)
) ENGINE = MergeTree ORDER BY id;`

const clickhouseDqChangeDDL = `
CREATE TABLE dq_change (
  id UInt32
) ENGINE = Memory;`

// The segment fixture uses MergeTree so the scenario can delete one segment's
// rows and prove the next run reports it missing.
const clickhouseDqSegmentsDDL = `
CREATE TABLE dq_segments (
  id UInt32,
  region String
) ENGINE = MergeTree ORDER BY id;`

const clickhouseDqMatrixSeed = `
INSERT INTO dq_matrix (id, user_id, status, canonical_status, amount, gross, net, email, sku, note, id_card, tier) VALUES
  (1, 1, 'paid', 'paid', 10.00, 10.00, 9.00, 'alice@example.com', 'abc-1', 'ok', '11010519491231002X', 'gold'),
  (2, 2, 'open', 'open', 20.00, 20.00, 18.00, 'bob@example.com', 'abc-2', NULL, '11010519491231002X', 'silver'),
  (3, 3, 'void', 'open', 30.00, 30.00, 35.00, 'carol@example.com', 'x', 'dup', 'INVALID', 'bronze'),
  (4, 4, 'paid', 'paid', 40.00, 40.00, 39.00, 'dave@example.com', 'abc-1', 'ok', '11010519491231002X', 'gold'),
  (5, 5, 'paid', 'paid', 150.00, 150.00, 149.00, 'erin.example.com', 'abc-5', 'ok', '11010519491231002X', 'silver');`

const clickhouseDqMatrixParentSeed = `
INSERT INTO dq_matrix_parent (id) VALUES (1), (2), (3), (4);`

const clickhouseDqMatrixCodesSeed = `
INSERT INTO dq_matrix_codes (code) VALUES ('paid'), ('open');`

const clickhouseDqMatrixTotalsSeed = `
INSERT INTO dq_matrix_totals (amount) VALUES (250.00);`

const clickhouseDqTemporalSeed = `
INSERT INTO dq_temporal (id, event_date, event_at, seen_at) VALUES
  (1, '2026-01-01', '2026-01-01 00:00:00.123', now64(3)),
  (2, '2026-01-02', '2026-01-02 00:00:00.456', now64(3)),
  (3, '2026-01-03', '2026-01-03 00:00:00.789', now64(3));`

const clickhouseDqChangeSeed = `
INSERT INTO dq_change (id) VALUES (1), (2);`

const clickhouseDqSegmentsSeed = `
INSERT INTO dq_segments (id, region) VALUES (1, 'north'), (2, 'south'), (3, 'east');`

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
