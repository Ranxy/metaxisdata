//go:build integration

package engine

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

// The fixture is HiveQL: STRING instead of VARCHAR, STORED AS PARQUET, and a
// partition column declared outside the column list. Hive 4 creates external
// tables by default, so every table below lands in the registry as a table with
// the EXTERNAL property, not as an ExternalTableMetadata.
const (
	hiveUsersDDL  = `CREATE TABLE users (id INT, name STRING, age INT) STORED AS PARQUET`
	hiveOrdersDDL = `CREATE TABLE orders (id INT, user_id INT, amount DECIMAL(10,2), note STRING) STORED AS PARQUET`
	hiveEventsDDL = `CREATE TABLE events (id INT, payload STRING) PARTITIONED BY (dt STRING) STORED AS PARQUET`
	hiveViewDDL   = `CREATE VIEW user_order_view AS SELECT o.user_id AS user_id, u.name AS user_name, o.amount AS order_amount FROM orders o JOIN users u ON o.user_id = u.id`
)

// The data-quality fixture is one self-contained set of Hive tables in the
// scenario's database, plus a second database for a cross-database reconciliation.
// Every rule in assertHiveQuality reads dq_orders except the segment check, which
// groups the map column of dq_segments so the map grouping and ORDER BY shape runs
// on a real server.
const (
	hiveDQParentDDL = `CREATE TABLE dq_parent (id INT, code STRING) STORED AS PARQUET`
	hiveDQCodesDDL  = `CREATE TABLE dq_codes (code STRING) STORED AS PARQUET`
	hiveDQOrdersDDL = `CREATE TABLE dq_orders (
  id INT,
  user_id INT,
  status STRING,
  canonical_status STRING,
  amount DECIMAL(10,2),
  gross DECIMAL(10,2),
  net DECIMAL(10,2),
  email STRING,
  sku STRING,
  note STRING,
  id_card STRING,
  props MAP<STRING,STRING>,
  created_at TIMESTAMP,
  event_date DATE
) STORED AS PARQUET`
	hiveDQSegmentsDDL = `CREATE TABLE dq_segments (id INT, props MAP<STRING,STRING>) STORED AS PARQUET`
	// Parquet and ORC reject TIMESTAMP WITH LOCAL TIME ZONE as a column type; the
	// text-file table is the shape Hive 4 writes and reads for this type.
	hiveDQLocalTimeDDL = `CREATE TABLE dq_local_time (id INT, local_ts TIMESTAMP WITH LOCAL TIME ZONE) STORED AS TEXTFILE`

	hiveDQRefTotalsDDL  = `CREATE TABLE dq_totals (amount DECIMAL(10,2)) STORED AS PARQUET`
	hiveDQRefTotalsSeed = `INSERT INTO dq_totals VALUES (250.00)`
)

// hiveDQFixtureStatements creates and seeds the data-quality tables. The rows are
// crafted so every rule has one unambiguous verdict and one failed-row sample:
//
//	row 2  note NULL, one NULL of five
//	row 3  status void (not in the accepted sets), gross < net, sku 'x', invalid ID
//	row 4  user_id 99 (no parent), amount 40
//	row 5  amount 150 (outside 0-100)
//
// The rows also give the composite-key rule two duplicated pairs: rows 1 and 4
// share (status, canonical_status) = ('paid', 'paid') and rows 2 and 5 share
// ('open', 'open'). The status column has two groups of two rows and one of one, so
// a max_rows_per_group of 1 fails two of the three groups. The timestamps are
// generated on insert so freshness passes without a clock assumption. The map
// column gives each row a distinct segment.
func hiveDQFixtureStatements() []string {
	return []string{
		hiveDQParentDDL,
		`INSERT INTO dq_parent VALUES (1, 'one')`,
		`INSERT INTO dq_parent VALUES (2, 'two')`,
		hiveDQCodesDDL,
		`INSERT INTO dq_codes VALUES ('paid')`,
		`INSERT INTO dq_codes VALUES ('open')`,
		hiveDQOrdersDDL,
		`INSERT INTO dq_orders VALUES (1, 1, 'paid', 'paid', 10.00, 10.00, 9.00, 'alice@example.com', 'abc-1', 'ok', '11010519491231002X', map('tier','gold'), current_timestamp(), current_date())`,
		`INSERT INTO dq_orders VALUES (2, 1, 'open', 'open', 20.00, 20.00, 18.00, 'bob@example.com', 'abc-2', NULL, '11010519491231002X', map('tier','silver'), current_timestamp(), current_date())`,
		`INSERT INTO dq_orders VALUES (3, 2, 'void', 'open', 30.00, 30.00, 35.00, 'carol@example.com', 'x', 'dup', 'INVALID', map('tier','bronze'), current_timestamp(), current_date())`,
		`INSERT INTO dq_orders VALUES (4, 99, 'paid', 'paid', 40.00, 40.00, 39.00, 'dave@example.com', 'abc-4', 'ok', '11010519491231002X', map('tier','platinum'), current_timestamp(), current_date())`,
		`INSERT INTO dq_orders VALUES (5, 2, 'open', 'open', 150.00, 150.00, 149.00, 'erin@example.com', 'abc-5', 'ok', '11010519491231002X', map('tier','diamond'), current_timestamp(), current_date())`,
		hiveDQLocalTimeDDL,
		`INSERT INTO dq_local_time VALUES (1, current_timestamp())`,
		hiveDQSegmentsDDL,
		`INSERT INTO dq_segments VALUES (1, map('tier','gold'))`,
		`INSERT INTO dq_segments VALUES (2, map('tier','silver'))`,
		`INSERT INTO dq_segments VALUES (3, map('tier','bronze'))`,
	}
}

// TestHiveConformanceRealServerIntegration drives the metadata and lineage path for
// Hive against a real HiveServer2. It does not call runEngineConformance: that
// harness asserts the shared users/orders/user_order_view fixture, and this one
// keeps its own DDL so a Hive-specific shape (partitioned external tables) is
// exercised alongside it.
func TestHiveConformanceRealServerIntegration(t *testing.T) {
	source := integrationenv.StartEngineSource(t, storepb.Engine_HIVE)

	ctx := context.Background()
	instanceID := engineInstanceID(t, storepb.Engine_HIVE)
	database := engineDatabaseName(t)

	// External-service mode shares one long-lived server, so a run killed before its
	// cleanup can leave this derived database behind; dropping it first keeps a
	// rerun independent of the previous process.
	_ = source.DropDatabase(ctx, database)
	require.NoError(t, source.CreateDatabase(ctx, database))
	t.Cleanup(func() {
		_ = source.DropDatabase(context.Background(), database)
	})
	statements := []string{hiveUsersDDL, hiveOrdersDDL, hiveEventsDDL, hiveViewDDL}
	statements = append(statements, hiveDQFixtureStatements()...)
	require.NoError(t, source.ExecStatements(ctx, database, statements...))

	// The second Hive database holds the reference side of the cross-database
	// reconciliation. It lives in the same instance, so the reference shares the
	// target's read-only session and the check compiles to one statement.
	refDatabase := database + "_ref"
	_ = source.DropDatabase(ctx, refDatabase)
	require.NoError(t, source.CreateDatabase(ctx, refDatabase))
	t.Cleanup(func() {
		_ = source.DropDatabase(context.Background(), refDatabase)
	})
	require.NoError(t, source.ExecStatements(ctx, refDatabase, hiveDQRefTotalsDDL, hiveDQRefTotalsSeed))

	instance, err := metadataEnv.CreateEngineInstance(
		ctx,
		instanceID,
		v1pb.Engine_HIVE,
		integrationenv.EngineDataSource(instanceID, source, v1pb.DataSourceType_ADMIN),
		integrationenv.EngineDataSource(instanceID, source, v1pb.DataSourceType_READ_ONLY),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = metadataEnv.DeleteInstance(context.Background(), instance.GetName())
	})
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("engine integration server logs:\n%s", metadataEnv.ServerLogs())
		}
	})

	metadataEnv.EnsureDatabaseVisible(ctx, t, instance.GetName(), database)
	metadataEnv.SyncDatabase(ctx, t, common.FormatDatabase(instanceID, database))
	metadataEnv.EnsureDatabaseVisible(ctx, t, instance.GetName(), refDatabase)
	metadataEnv.SyncDatabase(ctx, t, common.FormatDatabase(instanceID, refDatabase))

	guidPrefix := instanceID + ";" + database
	usersGUID := waitForMetaGUID(ctx, t, guidPrefix, storepb.MetaType_TABLE, "users")
	ordersGUID := waitForMetaGUID(ctx, t, guidPrefix, storepb.MetaType_TABLE, "orders")
	eventsGUID := waitForMetaGUID(ctx, t, guidPrefix, storepb.MetaType_TABLE, "events")
	viewGUID := waitForMetaGUID(ctx, t, guidPrefix, storepb.MetaType_VIEW, "user_order_view")
	dqOrdersGUID := waitForMetaGUID(ctx, t, guidPrefix, storepb.MetaType_TABLE, "dq_orders")
	dqSegmentsGUID := waitForMetaGUID(ctx, t, guidPrefix, storepb.MetaType_TABLE, "dq_segments")
	dqLocalTimeGUID := waitForMetaGUID(ctx, t, guidPrefix, storepb.MetaType_TABLE, "dq_local_time")
	refTotalsGUID := waitForMetaGUID(ctx, t, instanceID+";"+refDatabase, storepb.MetaType_TABLE, "dq_totals")
	run := &engineRun{
		ctx:        ctx,
		env:        metadataEnv,
		source:     source,
		fixture:    engineFixture{Engine: storepb.Engine_HIVE, instanceID: instanceID, database: database},
		usersGUID:  usersGUID,
		ordersGUID: ordersGUID,
		viewGUID:   viewGUID,
	}

	// Hive has no schema level, so an object is addressed with an empty third
	// segment, exactly as on the MySQL family. A three-segment GUID here would mean
	// the sync built a schema level Hive does not have.
	require.Equal(t, guidPrefix+";;users", usersGUID)
	require.Equal(t, guidPrefix+";;orders", ordersGUID)
	require.Equal(t, guidPrefix+";;events", eventsGUID)
	require.Equal(t, guidPrefix+";;user_order_view", viewGUID)

	t.Run("column metadata keeps the Hive type names", func(t *testing.T) {
		users := metadataEnv.GetMetadata(ctx, t, usersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
		require.Equal(t, []string{"id", "name", "age"}, columnNames(users.GetColumns()))
		require.Equal(t, "int", strings.ToLower(users.GetColumns()[0].GetType()))
		require.Equal(t, "string", strings.ToLower(users.GetColumns()[1].GetType()))

		orders := metadataEnv.GetMetadata(ctx, t, ordersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
		amount := columnByName(orders.GetColumns(), "amount")
		require.NotNil(t, amount)
		require.Equal(t, "decimal(10,2)", strings.ToLower(amount.GetType()))
	})

	t.Run("a partition column is a column of the table", func(t *testing.T) {
		events := metadataEnv.GetMetadata(ctx, t, eventsGUID, v1pb.MetaType_TABLE).GetTableMetadata()
		require.Equal(t, []string{"id", "payload", "dt"}, columnNames(events.GetColumns()))
		require.Equal(t, "string", strings.ToLower(events.GetColumns()[2].GetType()))
	})

	t.Run("a Hive 4 table records the external property and its storage format", func(t *testing.T) {
		users := metadataEnv.GetMetadata(ctx, t, usersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
		// Hive 4 creates external tables by default, and Hive has no managed/external
		// object split in this product, so the flag has to survive in the options.
		require.Contains(t, users.GetCreateOptions(), "EXTERNAL=TRUE")
		require.Equal(t, "PARQUET", users.GetEngine())
		require.Equal(t, []string{"user_id", "user_name", "order_amount"}, columnNames(
			metadataEnv.GetMetadata(ctx, t, viewGUID, v1pb.MetaType_VIEW).GetViewMetadata().GetColumns(),
		))
	})

	t.Run("the object definition is the server's own DDL", func(t *testing.T) {
		// SHOW CREATE TABLE answers the statement split across rows; a definition that
		// was not joined back would not read as HiveQL.
		ddl := metadataEnv.GetSchemaString(ctx, t, usersGUID, v1pb.MetaType_TABLE)
		require.Contains(t, ddl, "CREATE EXTERNAL TABLE")
		require.Contains(t, ddl, "users")
		require.Contains(t, ddl, "STORED AS")
		// The newlines between the DDL's lines survive the join.
		require.Contains(t, ddl, "\n")

		viewDDL := metadataEnv.GetSchemaString(ctx, t, viewGUID, v1pb.MetaType_VIEW)
		require.Contains(t, viewDDL, "VIEW")
		require.Contains(t, viewDDL, "user_order_view")
	})

	t.Run("the view's definition is the qualified query the server states", func(t *testing.T) {
		view := metadataEnv.GetMetadata(ctx, t, viewGUID, v1pb.MetaType_VIEW).GetViewMetadata()
		// The expanded query qualifies every identifier with the database the view was
		// read from, which is what a lineage analyzer resolves without guessing.
		require.Contains(t, view.GetDefinition(), database)
		require.Contains(t, strings.ToLower(view.GetDefinition()), "select")
	})

	t.Run("the view's columns are analyzed into column-level lineage", func(t *testing.T) {
		version := waitForLineageVersion(ctx, t, viewGUID)
		require.Nil(t, version.ErrorMessage, "unexpected lineage analysis error: %v", version.ErrorMessage)

		relations := metadataEnv.WaitForContextLineage(ctx, t, viewGUID, v1pb.MetaType_VIEW, func(relations []*v1pb.LineageRelation) bool {
			return hasAPILineageEdge(relations, ordersGUID, "user_id", viewGUID, "user_id") &&
				hasAPILineageEdge(relations, usersGUID, "name", viewGUID, "user_name") &&
				hasAPILineageEdge(relations, ordersGUID, "amount", viewGUID, "order_amount")
		})
		require.NotEmpty(t, relations)

		metaType := storepb.MetaType_VIEW
		lineages, err := metadataEnv.Store.ListColumnLineage(ctx, &store.FindColumnLineageMessage{
			MetaGUID: &viewGUID,
			MetaType: &metaType,
		})
		require.NoError(t, err)
		require.NotEmpty(t, lineages, "the view must carry edges once an analyzer exists")
	})

	t.Run("data quality rules execute against the engine", func(t *testing.T) {
		assertHiveQuality(t, run, dqOrdersGUID, dqSegmentsGUID, dqLocalTimeGUID, refTotalsGUID, refDatabase)
	})
}

// columnByName finds a column by name, reporting nil when the table does not have
// it.
func columnByName(columns []*v1pb.ColumnMetadata, name string) *v1pb.ColumnMetadata {
	for _, column := range columns {
		if column.GetName() == name {
			return column
		}
	}
	return nil
}

// assertHiveQuality drives every data-quality rule type against real Hive, covering
// all 20 types in the rule catalog plus the save-time refusals the engine's SQL
// shape requires. The fixture values and expected verdicts live beside each rule so
// a failure names the count that moved, not just the rule type.
func assertHiveQuality(t *testing.T, run *engineRun, ordersGUID, segmentsGUID, localTimeGUID, refTotalsGUID, refDatabase string) {
	t.Helper()

	database := run.fixture.database

	// The first batch exercises the row, value, uniqueness, expression and grouped
	// rules on dq_orders.
	rowCount := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		ordersGUID, qualityRowCountConfig(1))
	rowCountChange := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		ordersGUID, hiveRowCountChangeConfig(20, 20))
	nullPercent := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, qualityNullPercentConfig("note"))
	unique := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		v1pb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS,
		v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		ordersGUID, qualityUniqueConfig("id"))
	uniqueCombination := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION,
		v1pb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS,
		v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		ordersGUID, hiveUniqueCombinationConfig([]string{"status", "canonical_status"}))
	acceptedFixed := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, qualityAcceptedValuesConfig("status", "paid", "open"))
	acceptedField := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveAcceptedValuesFieldConfig("status", "canonical_status"))
	acceptedQuery := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveAcceptedValuesQueryConfig("status", "SELECT code FROM "+database+".dq_codes", "code"))
	rangeRule := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveRangeConfig("amount", "0", "100"))
	regexRule := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		ordersGUID, qualityRegexConfig("email", "^(?=.*@)[a-z0-9.]+@[a-z0-9.]+$"))
	stringLength := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveStringLengthConfig("sku", 3, 8))
	celExpression := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
		v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		ordersGUID, hiveCELExpressionConfig(`id > 0 && amount <= 100.0`, []string{"id", "amount"}))
	groupCheck := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		ordersGUID, hiveGroupCheckConfig([]string{"status"}, 1))

	first := runHiveQualityBatch(t, run,
		rowCount, rowCountChange, nullPercent, unique, uniqueCombination,
		acceptedFixed, acceptedField, acceptedQuery, rangeRule, regexRule,
		stringLength, celExpression, groupCheck)

	assertHiveOutcome(t, "row_count", first[rowCount.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 5)
	require.InDelta(t, 5.0, first[rowCount.GetName()].GetObservedValue(), 0.001)
	assertHiveOutcome(t, "row_count_change baseline", first[rowCountChange.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, 0, 5)
	require.Zero(t, first[rowCountChange.GetName()].GetObservedValue(),
		"an unevaluated run records no measured value")
	require.Nil(t, first[rowCountChange.GetName()].BaselineValue,
		"the first run has no baseline to compare against")
	require.Contains(t, first[rowCountChange.GetName()].GetExecutedSql(), "SELECT COUNT(*) AS total_rows FROM")
	require.Empty(t, first[rowCountChange.GetName()].GetSamples(), "a row count change has no violating row")
	assertHiveOutcome(t, "null_percent", first[nullPercent.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	assertHiveOutcome(t, "unique", first[unique.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 5)
	assertHiveOutcome(t, "unique_combination", first[uniqueCombination.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 2, 5)
	require.InDelta(t, 2.0, first[uniqueCombination.GetName()].GetObservedValue(), 0.001)
	require.Contains(t, first[uniqueCombination.GetName()].GetExecutedSql(),
		"GROUP BY `status`, `canonical_status`")
	require.Contains(t, first[uniqueCombination.GetName()].GetExecutedSql(), "`__dq_keyed`")
	uniqueCombinationSamples := first[uniqueCombination.GetName()].GetSamples()
	require.Len(t, uniqueCombinationSamples, 2, "each duplicated composite key is one sample")
	duplicateKeys := make([]string, 0, len(uniqueCombinationSamples))
	for _, sample := range uniqueCombinationSamples {
		require.Equal(t, []string{"status", "canonical_status"}, hiveFailureSampleColumns(sample))
		duplicateKeys = append(duplicateKeys,
			sample.GetColumns()[0].GetValue()+"/"+sample.GetColumns()[1].GetValue())
	}
	require.ElementsMatch(t, []string{"open/open", "paid/paid"}, duplicateKeys)
	assertHiveOutcome(t, "accepted_values list", first[acceptedFixed.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	assertHiveOutcome(t, "accepted_values field", first[acceptedField.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	assertHiveOutcome(t, "accepted_values query", first[acceptedQuery.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	assertHiveOutcome(t, "range", first[rangeRule.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	assertHiveOutcome(t, "regex", first[regexRule.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 5)
	assertHiveOutcome(t, "string_length", first[stringLength.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.Contains(t, first[regexRule.GetName()].GetExecutedSql(), "NOT RLIKE")
	require.Contains(t, first[acceptedField.GetName()].GetExecutedSql(), "LEFT JOIN (SELECT DISTINCT v.`canonical_status`")
	require.Contains(t, first[acceptedQuery.GetName()].GetExecutedSql(), "SELECT DISTINCT v.`code`")
	assertHiveOutcome(t, "cel_expression", first[celExpression.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	require.InDelta(t, 1.0, first[celExpression.GetName()].GetObservedValue(), 0.001)
	require.False(t, first[celExpression.GetName()].GetSampled(),
		"five rows fit inside the 10000-row sample cap")
	require.Contains(t, first[celExpression.GetName()].GetExecutedSql(), "SELECT `id`, `amount` FROM")
	require.Contains(t, first[celExpression.GetName()].GetExecutedSql(), "LIMIT 10000")
	celSamples := first[celExpression.GetName()].GetSamples()
	require.Len(t, celSamples, 1, "only row 5 violates the expression")
	require.Equal(t, []string{"id", "amount"}, hiveFailureSampleColumns(celSamples[0]))
	require.Equal(t, "5", celSamples[0].GetColumns()[0].GetValue())
	celAmount, err := strconv.ParseFloat(celSamples[0].GetColumns()[1].GetValue(), 64)
	require.NoError(t, err, "parse the sampled amount")
	require.InDelta(t, 150.0, celAmount, 0.001)
	require.Len(t, first[celExpression.GetName()].GetPassingSamples(), 4,
		"the four rows that satisfy the expression are the comparison")
	assertHiveOutcome(t, "group_check", first[groupCheck.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 2, 3)
	require.InDelta(t, 2.0, first[groupCheck.GetName()].GetObservedValue(), 0.001)
	require.Contains(t, first[groupCheck.GetName()].GetExecutedSql(), "GROUP BY `status`")
	require.Contains(t, first[groupCheck.GetName()].GetExecutedSql(), "cnt > 1")
	groupSamples := first[groupCheck.GetName()].GetSamples()
	require.Len(t, groupSamples, 2, "the two oversized groups are the evidence")
	groupKeys := make([]string, 0, len(groupSamples))
	for _, sample := range groupSamples {
		require.Equal(t, []string{"status", "group_rows"}, hiveFailureSampleColumns(sample))
		groupKeys = append(groupKeys,
			sample.GetColumns()[0].GetValue()+"/"+sample.GetColumns()[1].GetValue())
	}
	require.ElementsMatch(t, []string{"open/2", "paid/2"}, groupKeys)

	// The failed-row sample for a Hive target must not lead with an `id`: the Hive
	// sync records no primary key or index, so the real target carries no locator.
	nullSamples := first[nullPercent.GetName()].GetSamples()
	require.Len(t, nullSamples, 1)
	require.Equal(t, []string{"note"}, hiveFailureSampleColumns(nullSamples[0]))
	require.NotContains(t, hiveFailureSampleColumns(nullSamples[0]), "id")
	require.Len(t, nullSamples[0].GetColumns(), 1)
	require.NotNil(t, nullSamples[0].GetColumns()[0].IsNull)
	require.True(t, nullSamples[0].GetColumns()[0].GetIsNull())
	rangeSamples := first[rangeRule.GetName()].GetSamples()
	require.Len(t, rangeSamples, 1)
	require.Equal(t, []string{"amount"}, hiveFailureSampleColumns(rangeSamples[0]))

	// The second batch covers the relation rules, freshness, custom SQL,
	// aggregates and a standard code.
	referential := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveReferentialConfig("user_id", "dq_parent", "id"))
	crossColumn := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveCrossColumnConfig("gross", "net",
			v1pb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_GTE))
	freshnessTimestamp := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		v1pb.QualityDimension_QUALITY_DIMENSION_TIMELINESS,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveFreshnessConfig("created_at", 3600))
	freshnessDate := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		v1pb.QualityDimension_QUALITY_DIMENSION_TIMELINESS,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveFreshnessConfig("event_date", 86400))
	freshnessLocal := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		v1pb.QualityDimension_QUALITY_DIMENSION_TIMELINESS,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		localTimeGUID, hiveFreshnessConfig("local_ts", 3600))
	localTimeRange := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		localTimeGUID, hiveRangeConfig("local_ts", "1970-01-01 00:00:00", "9999-12-31 23:59:59"))
	customSQL := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveCustomSQLConfig("SELECT * FROM "+database+".dq_orders WHERE amount > 100 -- trailing comment"))
	aggregateSum := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveAggregateConfig(
			v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM, nil))
	aggregateStddev := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveAggregateConfig(
			v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_STDDEV, nil))
	aggregatePercentile := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveAggregateConfig(
			v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_PERCENTILE, qualityPtr(50.0)))
	standardCode := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveStandardCodeConfig("id_card"))

	second := runHiveQualityBatch(t, run,
		referential, crossColumn, freshnessTimestamp, freshnessDate, freshnessLocal, localTimeRange, customSQL,
		aggregateSum, aggregateStddev, aggregatePercentile, standardCode)

	assertHiveOutcome(t, "referential_integrity", second[referential.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	assertHiveOutcome(t, "cross_column", second[crossColumn.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	assertHiveOutcome(t, "freshness timestamp", second[freshnessTimestamp.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 5)
	require.Equal(t, v1pb.QualityObservedKind_QUALITY_OBSERVED_KIND_SECONDS,
		second[freshnessTimestamp.GetName()].GetObservedKind())
	assertHiveOutcome(t, "freshness date", second[freshnessDate.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 5)
	require.Equal(t, v1pb.QualityObservedKind_QUALITY_OBSERVED_KIND_SECONDS,
		second[freshnessDate.GetName()].GetObservedKind())
	assertHiveOutcome(t, "freshness timestamp with local time zone", second[freshnessLocal.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 1)
	require.Equal(t, v1pb.QualityObservedKind_QUALITY_OBSERVED_KIND_SECONDS,
		second[freshnessLocal.GetName()].GetObservedKind())
	assertHiveOutcome(t, "range timestamp with local time zone", second[localTimeRange.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 1)
	require.Contains(t, second[localTimeRange.GetName()].GetExecutedSql(),
		"`local_ts` <= '1970-01-01 00:00:00' OR `local_ts` >= '9999-12-31 23:59:59'")
	assertHiveOutcome(t, "custom SQL trailing comment", second[customSQL.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 0)
	require.Contains(t, second[customSQL.GetName()].GetExecutedSql(), "-- trailing comment")
	assertHiveOutcome(t, "aggregate SUM", second[aggregateSum.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 5)
	require.InDelta(t, 250.0, second[aggregateSum.GetName()].GetObservedValue(), 0.001)
	assertHiveOutcome(t, "aggregate STDDEV", second[aggregateStddev.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 5)
	require.Greater(t, second[aggregateStddev.GetName()].GetObservedValue(), 0.0)
	assertHiveOutcome(t, "aggregate PERCENTILE", second[aggregatePercentile.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 5)
	require.Contains(t, second[aggregatePercentile.GetName()].GetExecutedSql(), "percentile_approx(")
	assertHiveOutcome(t, "standard_code", second[standardCode.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 5)
	standardSamples := second[standardCode.GetName()].GetSamples()
	require.Len(t, standardSamples, 1)
	require.Equal(t, []string{"id_card"}, hiveFailureSampleColumns(standardSamples[0]))
	require.Contains(t, second[referential.GetName()].GetExecutedSql(), "LEFT JOIN")

	// The third batch covers the metadata-only drift path and a cross-database
	// reconciliation over the same instance's shared read-only session.
	schemaDriftPass := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveSchemaDriftConfig("int"))
	schemaDriftFail := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveSchemaDriftConfig("bigint"))
	crossTable := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveCrossTableConfig(refTotalsGUID))

	third := runHiveQualityBatch(t, run, schemaDriftPass, schemaDriftFail, crossTable)

	assertHiveOutcome(t, "schema drift matching", third[schemaDriftPass.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_PASS, 0, 1)
	require.Empty(t, third[schemaDriftPass.GetName()].GetExecutedSql(),
		"schema drift reads the registry, not the target database")
	assertHiveOutcome(t, "schema drift type change", third[schemaDriftFail.GetName()],
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 1, 1)

	crossExecution := third[crossTable.GetName()]
	require.NotNil(t, crossExecution)
	require.Equalf(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, crossExecution.GetOutcome(),
		"cross-table outcome (sql=%q error=%q)", crossExecution.GetExecutedSql(), crossExecution.GetErrorMessage())
	require.InDelta(t, 0.0, crossExecution.GetObservedValue(), 0.001)
	require.Contains(t, crossExecution.GetExecutedSql(), database)
	require.Contains(t, crossExecution.GetExecutedSql(), refDatabase)
	require.Contains(t, crossExecution.GetExecutedSql(), "SELECT (SELECT SUM(`amount`)")
	require.Empty(t, crossExecution.GetReferenceExecutedSql(),
		"Hive shares one session for a same-instance reference in another database")

	// The row-count-change check compares against the count its baseline run
	// recorded. Growing the table past the allowed increase turns the next run into
	// a failure against that measured baseline.
	require.NoError(t, run.source.ExecStatements(run.ctx, database,
		`INSERT INTO dq_orders VALUES (6, 3, 'paid', 'paid', 5.00, 5.00, 4.00, 'frank@example.com', 'abc-6', 'ok', '11010519491231002X', map('tier','gold'), current_timestamp(), current_date())`,
		`INSERT INTO dq_orders VALUES (7, 3, 'open', 'open', 5.00, 5.00, 4.00, 'grace@example.com', 'abc-7', 'ok', '11010519491231002X', map('tier','gold'), current_timestamp(), current_date())`,
	))
	rowCountChangeRuns := run.runQualityRules(t, rowCountChange)
	require.Len(t, rowCountChangeRuns, 1)
	rowCountChangeSecond := run.waitForQualityExecution(t, rowCountChangeRuns[0].GetName())
	assertHiveOutcome(t, "row_count_change after two inserts", rowCountChangeSecond,
		v1pb.QualityStatus_QUALITY_STATUS_FAIL, 0, 7)
	require.NotNil(t, rowCountChangeSecond.BaselineValue,
		"the second run records the baseline it compared against")
	require.InDelta(t, 5.0, rowCountChangeSecond.GetBaselineValue(), 0.001)
	require.NotNil(t, rowCountChangeSecond.GetBaselineTime())
	require.InDelta(t, 7.0, rowCountChangeSecond.GetObservedValue(), 0.001)
	require.Contains(t, rowCountChangeSecond.GetExecutedSql(), "SELECT COUNT(*) AS total_rows FROM")

	// The segment check needs two runs: the first records the baseline, then the
	// Hive table loses one map segment and the second run reports it disappeared.
	segmentRule := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_SEGMENT_CHECK,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		segmentsGUID, hiveSegmentCheckConfig([]string{"props"}))
	firstSegmentRuns := run.runQualityRules(t, segmentRule)
	require.Len(t, firstSegmentRuns, 1)
	segmentFirst := run.waitForQualityExecution(t, firstSegmentRuns[0].GetName())
	require.Equalf(t, v1pb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, segmentFirst.GetOutcome(),
		"first segment run records the baseline (sql=%q error=%q)", segmentFirst.GetExecutedSql(), segmentFirst.GetErrorMessage())
	firstEvidence := segmentFirst.GetSegmentEvidence()
	require.NotNil(t, firstEvidence)
	require.Len(t, firstEvidence.GetObserved(), 3)
	require.Zero(t, firstEvidence.GetBaselineRuns())
	require.Contains(t, segmentFirst.GetExecutedSql(), "GROUP BY `props`")
	require.Contains(t, segmentFirst.GetExecutedSql(), "ORDER BY segment_rows DESC, `props`")

	require.NoError(t, run.source.Exec(run.ctx, database,
		"INSERT OVERWRITE TABLE dq_segments SELECT id, props FROM dq_segments WHERE id <= 2"))

	secondSegmentRuns := run.runQualityRules(t, segmentRule)
	require.Len(t, secondSegmentRuns, 1)
	segmentSecond := run.waitForQualityExecution(t, secondSegmentRuns[0].GetName())
	require.Equalf(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, segmentSecond.GetOutcome(),
		"second segment run sees the missing map segment (sql=%q error=%q)", segmentSecond.GetExecutedSql(), segmentSecond.GetErrorMessage())
	require.Equal(t, int64(1), segmentSecond.GetFailedRows())
	require.Equal(t, int64(3), segmentSecond.GetTotalRows())
	secondEvidence := segmentSecond.GetSegmentEvidence()
	require.NotNil(t, secondEvidence)
	require.Equal(t, int32(1), secondEvidence.GetBaselineRuns())
	require.Equal(t, int64(3), secondEvidence.GetExpectedCount())
	require.Len(t, secondEvidence.GetDisappeared(), 1)

	// The save-time refusals prove the engine-specific gates reach the real server.
	assertHiveRuleRejected(t, run, "hive regex rejects Go/Python named group",
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, qualityRegexConfig("email", `(?P<x>a)`), "named groups")
	assertHiveRuleRejected(t, run, "hive custom SQL rejects a leading comment before a parenthesis",
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		ordersGUID, hiveCustomSQLConfig("-- note\n(SELECT 1)"), "must not start with a parenthesis on Hive")
	for _, test := range []struct {
		label      string
		percentile float64
	}{{"0", 0}, {"100", 100}} {
		assertHiveRuleRejected(t, run,
			"hive aggregate rejects percentile "+test.label,
			v1pb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
			v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY,
			v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
			ordersGUID, hiveAggregateConfig(
				v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_PERCENTILE,
				qualityPtr(test.percentile)),
			"strictly between 0 and 100")
	}
	for _, value := range []string{"NaN", "Inf"} {
		assertHiveRuleRejected(t, run, "hive range rejects non-finite "+value,
			v1pb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
			v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
			v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
			ordersGUID, hiveRangeConfig("amount", value, "100"), "not a finite number")
	}
	samplingConfig := qualityNullPercentConfig("note")
	samplingConfig.Sampling = &v1pb.QualityRuleSampling{Method: &v1pb.QualityRuleSampling_Percent{Percent: 10}}
	assertHiveRuleRejected(t, run, "hive rejects percentage sampling",
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		ordersGUID, samplingConfig, "cannot sample by percentage")
}

// runHiveQualityBatch runs the rules and waits for each execution, keyed by the
// rule name the execution names.
func runHiveQualityBatch(t *testing.T, run *engineRun, rules ...*v1pb.QualityRule) map[string]*v1pb.QualityExecution {
	t.Helper()
	executions := run.runQualityRules(t, rules...)
	byRule := make(map[string]*v1pb.QualityExecution, len(executions))
	for _, execution := range executions {
		byRule[execution.GetRule()] = run.waitForQualityExecution(t, execution.GetName())
	}
	return byRule
}

func assertHiveOutcome(t *testing.T, label string, execution *v1pb.QualityExecution, wantOutcome v1pb.QualityStatus, wantFailed, wantTotal int64) {
	t.Helper()
	if execution == nil {
		t.Fatalf("%s planned no execution", label)
	}
	require.Equalf(t, wantOutcome, execution.GetOutcome(),
		"%s outcome (sql=%q error=%q)", label, execution.GetExecutedSql(), execution.GetErrorMessage())
	require.Equalf(t, wantFailed, execution.GetFailedRows(), "%s failed rows", label)
	require.Equalf(t, wantTotal, execution.GetTotalRows(), "%s total rows", label)
}

func assertHiveRuleRejected(t *testing.T, run *engineRun, title string, ruleType v1pb.QualityRuleType, dimension v1pb.QualityDimension, severity v1pb.QualitySeverity, guid string, config *v1pb.QualityRuleConfig, wantMessage string) {
	t.Helper()
	_, err := run.qualityClient().CreateQualityRule(run.ctx, engineAuthorizedRequest(run.env.AdminToken(), &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:       title,
			Description: "rejected by the engine conformance scenario",
			Dimension:   dimension,
			RuleType:    ruleType,
			Target:      &v1pb.QualityTarget{MetaGuid: guid, MetaType: v1pb.MetaType_TABLE},
			Config:      config,
			Severity:    severity,
		},
	}))
	require.Errorf(t, err, "%s must be refused at save time", title)
	require.Equalf(t, connect.CodeInvalidArgument, connect.CodeOf(err), "%s refusal code: %v", title, err)
	require.Containsf(t, err.Error(), wantMessage, "%s refusal message", title)
}

func hiveFailureSampleColumns(sample *v1pb.FailureSample) []string {
	names := make([]string, 0, len(sample.GetColumns()))
	for _, cell := range sample.GetColumns() {
		names = append(names, cell.GetColumn())
	}
	return names
}

func hiveAcceptedValuesFieldConfig(column, field string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_AcceptedValues{
		AcceptedValues: &v1pb.AcceptedValuesConfig{Column: column, Field: field},
	}}
}

func hiveAcceptedValuesQueryConfig(column, sql, valueColumn string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_AcceptedValues{
		AcceptedValues: &v1pb.AcceptedValuesConfig{
			Column: column,
			Query:  &v1pb.AcceptedValuesQuery{Sql: sql, ValueColumn: valueColumn},
		},
	}}
}

func hiveRangeConfig(column, minValue, maxValue string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_Range{
		Range: &v1pb.RangeConfig{Column: column, Min: qualityPtr(minValue), Max: qualityPtr(maxValue)},
	}}
}

func hiveStringLengthConfig(column string, minLen, maxLen int64) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_StringLength{
		StringLength: &v1pb.StringLengthConfig{Column: column, MinLen: qualityPtr(minLen), MaxLen: qualityPtr(maxLen)},
	}}
}

func hiveReferentialConfig(child, parent, parentColumn string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_ReferentialIntegrity{
		ReferentialIntegrity: &v1pb.ReferentialIntegrityConfig{
			ChildColumn: child, ParentTable: parent, ParentColumn: parentColumn,
		},
	}}
}

func hiveCrossColumnConfig(left, right string, op v1pb.QualityComparisonOperator) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_CrossColumn{
		CrossColumn: &v1pb.CrossColumnConfig{LeftColumn: left, RightColumn: right, Op: op},
	}}
}

func hiveFreshnessConfig(column string, maxLag int32) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_Freshness{
		Freshness: &v1pb.FreshnessConfig{TimestampColumn: column, MaxLagSeconds: maxLag},
	}}
}

func hiveCustomSQLConfig(sql string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_CustomSql{
		CustomSql: &v1pb.CustomSQLConfig{Sql: sql},
	}}
}

func hiveAggregateConfig(function v1pb.QualityAggregateFunction, percentile *float64) *v1pb.QualityRuleConfig {
	aggregate := &v1pb.AggregateConfig{
		Column: "amount", Function: function,
		Min: qualityPtr(0.0), Max: qualityPtr(1000.0),
	}
	if percentile != nil {
		aggregate.Percentile = percentile
	}
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_Aggregate{Aggregate: aggregate}}
}

func hiveStandardCodeConfig(column string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_StandardCode{
		StandardCode: &v1pb.StandardCodeConfig{
			Column:   column,
			Standard: v1pb.QualityStandardCode_QUALITY_STANDARD_CODE_RESIDENT_ID_CARD,
		},
	}}
}

func hiveSchemaDriftConfig(expectedType string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_SchemaDrift{
		SchemaDrift: &v1pb.SchemaDriftConfig{
			ExpectedColumns:   []*v1pb.SchemaDriftColumn{{Name: "id", Type: expectedType}},
			CheckTypes:        qualityPtr(true),
			AllowExtraColumns: true,
		},
	}}
}

func hiveSegmentCheckConfig(columns []string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_SegmentCheck{
		SegmentCheck: &v1pb.SegmentCheckConfig{
			Columns: columns, BaselineRuns: 3, MinOccurrences: 1,
		},
	}}
}

func hiveCrossTableConfig(referenceGUID string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_CrossTable{
		CrossTable: &v1pb.CrossTableConfig{
			Reference: &v1pb.CrossTableReference{
				MetaGuid: referenceGUID, MetaType: v1pb.MetaType_TABLE,
			},
			LeftFunction:  v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
			LeftColumn:    "amount",
			RightFunction: v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
			RightColumn:   "amount",
			Tolerance:     qualityPtr(0.0),
			FailThreshold: qualityPtr(0.0),
		},
	}}
}

func hiveRowCountChangeConfig(maxIncreasePct, maxDecreasePct float64) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_RowCountChange{
		RowCountChange: &v1pb.RowCountChangeConfig{
			MaxIncreasePct: qualityPtr(maxIncreasePct),
			MaxDecreasePct: qualityPtr(maxDecreasePct),
		},
	}}
}

func hiveUniqueCombinationConfig(columns []string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_UniqueCombination{
		UniqueCombination: &v1pb.UniqueCombinationConfig{Columns: columns},
	}}
}

func hiveCELExpressionConfig(expression string, columns []string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_CelExpression{
		CelExpression: &v1pb.CelExpressionConfig{Expression: expression, Columns: columns},
	}}
}

func hiveGroupCheckConfig(columns []string, maxRowsPerGroup int64) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_GroupCheck{
		GroupCheck: &v1pb.GroupCheckConfig{
			Columns:         columns,
			MaxRowsPerGroup: qualityPtr(maxRowsPerGroup),
		},
	}}
}
