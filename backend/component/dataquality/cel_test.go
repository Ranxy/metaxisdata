package dataquality

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
)

// celTestColumns is one column of every kind a CEL expression may read.
func celTestColumns() []ColumnInfo {
	return []ColumnInfo{
		{Name: "id", Type: "bigint", Kind: ColumnKindNumeric},
		{Name: "amount", Type: "decimal(10,2)", Kind: ColumnKindNumeric},
		{Name: "email", Type: "varchar(255)", Kind: ColumnKindString, Nullable: true},
		{Name: "status", Type: "varchar(32)", Kind: ColumnKindString, Nullable: true},
		{Name: "active", Type: "boolean", Kind: ColumnKindBoolean, Nullable: true},
		{Name: "created_at", Type: "timestamp", Kind: ColumnKindTemporal, Nullable: true},
	}
}

// celRuleConfig builds the config one CEL rule is saved with.
func celRuleConfig(expression string, columns []string, sampleRows int32) *storepb.QualityRuleConfig {
	return &storepb.QualityRuleConfig{
		Config: &storepb.QualityRuleConfig_CelExpression{
			CelExpression: &storepb.CelExpressionConfig{
				Expression: expression,
				Columns:    columns,
				SampleRows: sampleRows,
			},
		},
	}
}

// celTestTarget extends the compiler's golden target with a boolean column, which
// a CEL expression needs so the boolean kind has a case.
func celTestTarget(engine storepb.Engine) ResolvedTarget {
	target := compileTestTarget(engine)
	target.Columns = append(target.Columns, ColumnInfo{Name: "active", Type: "boolean", Kind: ColumnKindBoolean, Nullable: true})
	return target
}

func TestCompileCelExpressionSampleSQL(t *testing.T) {
	t.Parallel()

	config := celRuleConfig(`amount > 100.0 && status == "paid"`, []string{"amount", "status"}, 500)
	tests := []struct {
		engine  storepb.Engine
		wantSQL string
	}{
		{
			engine:  storepb.Engine_MYSQL,
			wantSQL: "SELECT `id`, `amount`, `status` FROM `shop`.`orders` LIMIT 500",
		},
		{
			engine:  storepb.Engine_POSTGRES,
			wantSQL: `SELECT "id", "amount", "status" FROM "public"."orders" LIMIT 500`,
		},
		{
			engine: storepb.Engine_MSSQL,
			wantSQL: "SELECT [id], [amount], [status] FROM [public].[orders] " +
				"ORDER BY (SELECT NULL) OFFSET 0 ROWS FETCH NEXT 500 ROWS ONLY",
		},
		{
			engine:  storepb.Engine_CLICKHOUSE,
			wantSQL: "SELECT `id`, `amount`, `status` FROM `shop`.`orders` LIMIT 500",
		},
		{
			engine:  storepb.Engine_HIVE,
			wantSQL: "SELECT `id`, `amount`, `status` FROM `shop`.`orders` LIMIT 500",
		},
	}
	for _, test := range tests {
		t.Run(test.engine.String(), func(t *testing.T) {
			t.Parallel()
			query, err := Compile(CompileInput{
				Dialect: mustDialect(t, test.engine),
				Target:  celTestTarget(test.engine),
				Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
				Config:  config,
			})
			require.NoError(t, err)
			require.Equal(t, test.wantSQL, query.SQL)
			require.Nil(t, query.Args)
			require.Equal(t, []string{"id", "amount", "status"}, query.Columns)
			require.Equal(t, QuerySample, query.Kind)
		})
	}
}

// The sample query reuses the filter, so the rule reads the same rows the filter
// describes rather than the whole table.
func TestCompileCelExpressionCarriesTheFilter(t *testing.T) {
	t.Parallel()

	query, err := Compile(CompileInput{
		Dialect: mustDialect(t, storepb.Engine_MYSQL),
		Target:  celTestTarget(storepb.Engine_MYSQL),
		Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
		Config:  celRuleConfig("amount > 100.0", []string{"amount"}, 100),
		Filter:  Filter{Clauses: []FilterClause{{Column: "status", Op: FilterEQ, Values: []string{"paid"}}}},
	})
	require.NoError(t, err)
	require.Equal(t, "SELECT `id`, `amount` FROM `shop`.`orders` WHERE `status` = ? LIMIT 100", query.SQL)
	require.Equal(t, []any{"paid"}, query.Args)
}

func TestCompileCelExpressionSampleRows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		sampleRows int32
		wantLimit  string
		wantErr    bool
	}{
		{name: "unset reads as the default", sampleRows: 0, wantLimit: "LIMIT 10000"},
		{name: "explicit", sampleRows: 42, wantLimit: "LIMIT 42"},
		{name: "at the maximum", sampleRows: maxCELSampleRows, wantLimit: "LIMIT 100000"},
		{name: "above the maximum", sampleRows: maxCELSampleRows + 1, wantErr: true},
		{name: "negative", sampleRows: -1, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			query, err := Compile(CompileInput{
				Dialect: mustDialect(t, storepb.Engine_MYSQL),
				Target:  celTestTarget(storepb.Engine_MYSQL),
				Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
				Config:  celRuleConfig("amount > 0.0", []string{"amount"}, test.sampleRows),
			})
			if test.wantErr {
				require.Error(t, err)
				require.Equal(t, common.Invalid, common.ErrorCode(err))
				return
			}
			require.NoError(t, err)
			require.Contains(t, query.SQL, test.wantLimit)
		})
	}
}

func TestCompileCelExpressionColumns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		columns []string
		wantSQL string
		wantErr bool
	}{
		{name: "one column", columns: []string{"amount"}, wantSQL: "SELECT `id`, `amount` FROM `shop`.`orders` LIMIT 10"},
		// The config may name a column twice; the statement selects it once.
		{name: "duplicates collapse", columns: []string{"amount", "amount"}, wantSQL: "SELECT `id`, `amount` FROM `shop`.`orders` LIMIT 10"},
		// The locator is selected once even when the expression references it too.
		{name: "locator referenced once", columns: []string{"id", "amount"}, wantSQL: "SELECT `id`, `amount` FROM `shop`.`orders` LIMIT 10"},
		{name: "no column", columns: nil, wantErr: true},
		{name: "unknown column", columns: []string{"missing"}, wantErr: true},
		{name: "blank column", columns: []string{"  "}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			query, err := Compile(CompileInput{
				Dialect: mustDialect(t, storepb.Engine_MYSQL),
				Target:  celTestTarget(storepb.Engine_MYSQL),
				Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
				Config:  celRuleConfig("amount > 0.0", test.columns, 10),
			})
			if test.wantErr {
				require.Error(t, err)
				require.Equal(t, common.Invalid, common.ErrorCode(err))
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.wantSQL, query.SQL)
		})
	}
}

// The save/preview probe must not read a key column the read-only account may not
// be granted, so it compiles the same sample rule without the locator columns. When
// the expression already references every locator, the probe is unchanged.
func TestProbeCompiledDropsLocatorColumns(t *testing.T) {
	t.Parallel()

	input := CompileInput{
		Dialect: mustDialect(t, storepb.Engine_MYSQL),
		Target:  celTestTarget(storepb.Engine_MYSQL),
		Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
		Config:  celRuleConfig("amount > 0.0", []string{"amount"}, 10),
	}
	compiled, err := Compile(input)
	require.NoError(t, err)

	probe := probeCompiled(input, compiled)
	require.NotNil(t, probe)
	require.NotContains(t, probe.SQL, "`id`")
	require.Contains(t, probe.SQL, "`amount`")
	require.Equal(t, compiled.Args, probe.Args)

	noLocator := input
	noLocator.Target.LocatorColumns = nil
	compiledNoLocator, err := Compile(noLocator)
	require.NoError(t, err)
	require.Nil(t, probeCompiled(noLocator, compiledNoLocator))

	// Every locator is already in the expression, so removing it changes nothing.
	referencedInput := input
	referencedInput.Config = celRuleConfig("id > 0", []string{"id"}, 10)
	compiledReferenced, err := Compile(referencedInput)
	require.NoError(t, err)
	require.Nil(t, probeCompiled(referencedInput, compiledReferenced))

	// Standard-code samples select the locator too, so their probe drops it as well.
	standardInput := input
	standardInput.Type = storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE
	standardInput.Config = standardCodeRuleConfig("name", storepb.QualityStandardCode_QUALITY_STANDARD_CODE_RESIDENT_ID_CARD, 10)
	standardCompiled, err := Compile(standardInput)
	require.NoError(t, err)
	standardProbe := probeCompiled(standardInput, standardCompiled)
	require.NotNil(t, standardProbe)
	require.NotContains(t, standardProbe.SQL, "`id`")
	require.Contains(t, standardProbe.SQL, "`name`")
}

// A CEL failure sample leads with the target's locator columns, like every other
// rule's failed-row sample, while the expression still reads only the referenced
// columns. A locator column whose name is not a CEL identifier is never declared in
// the CEL environment, so it must not make the rule uncompilable.
func TestCompileCelExpressionSampleCarriesTheLocatorColumns(t *testing.T) {
	t.Parallel()

	base := celTestTarget(storepb.Engine_MYSQL)
	compile := func(target ResolvedTarget, columns []string) CompiledQuery {
		query, err := Compile(CompileInput{
			Dialect: mustDialect(t, storepb.Engine_MYSQL),
			Target:  target,
			Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
			Config:  celRuleConfig("amount > 0.0", columns, 10),
		})
		require.NoError(t, err)
		return query
	}

	t.Run("locator leads and referenced columns follow", func(t *testing.T) {
		t.Parallel()
		target := base
		target.LocatorColumns = []string{"id", "email"}
		query := compile(target, []string{"amount", "email"})
		require.Equal(t, "SELECT `id`, `email`, `amount` FROM `shop`.`orders` LIMIT 10", query.SQL)
		require.Equal(t, []string{"id", "email", "amount"}, query.Columns)
	})

	t.Run("no locator keeps the referenced columns", func(t *testing.T) {
		t.Parallel()
		target := base
		target.KeyColumns = []string{"id"}
		target.LocatorColumns = nil
		query := compile(target, []string{"amount"})
		require.Equal(t, "SELECT `amount` FROM `shop`.`orders` LIMIT 10", query.SQL)
		require.Equal(t, []string{"amount"}, query.Columns)
	})

	t.Run("non-identifier locator column", func(t *testing.T) {
		t.Parallel()
		target := base
		target.Columns = append(append([]ColumnInfo{}, target.Columns...), ColumnInfo{Name: "order-id", Type: "bigint", Kind: ColumnKindNumeric})
		target.KeyColumns = []string{"order-id"}
		target.LocatorColumns = []string{"order-id"}
		config := celRuleConfig("amount > 0.0", []string{"amount"}, 10)
		require.NoError(t, ValidateConfig(target, storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config))
		query, err := Compile(CompileInput{
			Dialect: mustDialect(t, storepb.Engine_MYSQL),
			Target:  target,
			Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
			Config:  config,
		})
		require.NoError(t, err)
		require.Equal(t, "SELECT `order-id`, `amount` FROM `shop`.`orders` LIMIT 10", query.SQL)
		require.Equal(t, []string{"order-id", "amount"}, query.Columns)
	})
}

func TestCelColumnsRejectsTooManyColumns(t *testing.T) {
	t.Parallel()

	target := ResolvedTarget{
		Target:   Target{GUID: "inst;app;orders", MetaType: storepb.MetaType_TABLE},
		Engine:   storepb.Engine_MYSQL,
		Database: "app",
		Table:    "orders",
	}
	names := make([]string, 0, maxCELColumns+1)
	for index := 0; index <= maxCELColumns; index++ {
		name := "c" + strings.Repeat("x", index)
		names = append(names, name)
		target.Columns = append(target.Columns, ColumnInfo{Name: name, Type: "int", Kind: ColumnKindNumeric})
	}
	compile := func(columns []string) (CompiledQuery, error) {
		return Compile(CompileInput{
			Dialect: mustDialect(t, storepb.Engine_MYSQL),
			Target:  target,
			Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
			Config:  celRuleConfig("c > 0", columns, 10),
		})
	}

	_, err := compile(names)
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))

	query, err := compile(names[:maxCELColumns])
	require.NoError(t, err)
	require.Contains(t, query.SQL, names[maxCELColumns-1])
}

func TestCompileCELAcceptsTheRuleLanguage(t *testing.T) {
	t.Parallel()

	tests := []string{
		`amount > 0.0`,
		`amount > 0.0 && status == "paid"`,
		`is_null(email) || email.startsWith("a")`,
		`coalesce(amount, 0.0) > 10.0`,
		`coalesce(status, "unknown") == "unknown"`,
		`qty % 2 == 0`,
		`size(email) > 3`,
		`email.matches("^[a-z]+@")`,
		`status.to_lower() == "paid"`,
		`status.to_upper() == "PAID"`,
		`email.startsWith("a") && email.endsWith(".com")`,
		`created_at > timestamp("2026-01-01T00:00:00Z")`,
		`active`,
		`!active`,
		// The engine's type modifiers must not change the CEL type: "bigint
		// unsigned" and "int(11)" are both integers.
		`total % 2 == 0`,
		`counter % 2 == 0`,
	}
	columns := append(celTestColumns(),
		ColumnInfo{Name: "qty", Type: "int", Kind: ColumnKindNumeric},
		ColumnInfo{Name: "total", Type: "bigint unsigned", Kind: ColumnKindNumeric},
		ColumnInfo{Name: "counter", Type: "int(11)", Kind: ColumnKindNumeric},
	)
	for _, expression := range tests {
		t.Run(expression, func(t *testing.T) {
			t.Parallel()
			program, err := CompileCEL(columns, expression)
			require.NoError(t, err)
			require.NotNil(t, program)
		})
	}
}

// A whole-number column binds as CEL int whatever engine spelling names it, so
// integer literals, comparisons and `%` compile and the normalized sample value
// converts. The rows cover the spellings the mapping used to miss — ClickHouse
// widths and wrappers, MySQL YEAR, StarRocks/Doris LARGEINT — and the driver
// path that delivers a ClickHouse value as text.
func TestCELIntegerEngineSpellings(t *testing.T) {
	t.Parallel()

	const integerExpression = "age > 30 && age % 2 == 0"
	tests := []struct {
		name       string
		engine     storepb.Engine
		columnType string
		expression string
		passing    any
		failing    any
	}{
		// MySQL-family and Hive integer spellings. Hive names the same widths as
		// MySQL, so one row each pins the engine-neutral classification.
		{name: "mysql int", engine: storepb.Engine_MYSQL, columnType: "int", expression: integerExpression, passing: int64(42), failing: int64(31)},
		{name: "mysql integer", engine: storepb.Engine_MYSQL, columnType: "integer", expression: integerExpression, passing: int64(42), failing: int64(31)},
		{name: "mysql tinyint", engine: storepb.Engine_MYSQL, columnType: "tinyint", expression: integerExpression, passing: int64(42), failing: int64(31)},
		{name: "mysql smallint", engine: storepb.Engine_MYSQL, columnType: "smallint", expression: integerExpression, passing: int64(42), failing: int64(31)},
		{name: "mysql mediumint", engine: storepb.Engine_MYSQL, columnType: "mediumint", expression: integerExpression, passing: int64(42), failing: int64(31)},
		{name: "mysql bigint", engine: storepb.Engine_MYSQL, columnType: "bigint", expression: integerExpression, passing: int64(42), failing: int64(31)},
		{name: "mysql bigint unsigned", engine: storepb.Engine_MYSQL, columnType: "bigint unsigned", expression: integerExpression, passing: int64(42), failing: int64(31)},
		{name: "mysql int display width", engine: storepb.Engine_MYSQL, columnType: "int(11)", expression: integerExpression, passing: int64(42), failing: int64(31)},
		{name: "hive int", engine: storepb.Engine_HIVE, columnType: "int", expression: integerExpression, passing: int64(42), failing: int64(31)},
		{name: "hive bigint", engine: storepb.Engine_HIVE, columnType: "bigint", expression: integerExpression, passing: int64(42), failing: int64(31)},
		// PostgreSQL serials.
		{name: "postgres serial", engine: storepb.Engine_POSTGRES, columnType: "serial", expression: integerExpression, passing: int64(42), failing: int64(31)},
		{name: "postgres smallserial", engine: storepb.Engine_POSTGRES, columnType: "smallserial", expression: integerExpression, passing: int64(42), failing: int64(31)},
		{name: "postgres bigserial", engine: storepb.Engine_POSTGRES, columnType: "bigserial", expression: integerExpression, passing: int64(42), failing: int64(31)},
		// MySQL YEAR arrives as text or int64, never as a date.
		{name: "mysql year as text", engine: storepb.Engine_MYSQL, columnType: "year", expression: "age > 2020", passing: "2021", failing: "2020"},
		{name: "mysql year display width", engine: storepb.Engine_MYSQL, columnType: "year(4)", expression: "age > 2020", passing: "2021", failing: "2020"},
		// StarRocks and Doris LARGEINT is a signed 128-bit integer.
		{name: "starrocks largeint", engine: storepb.Engine_STARROCKS, columnType: "largeint", expression: integerExpression, passing: "42", failing: "31"},
		{name: "doris largeint", engine: storepb.Engine_DORIS, columnType: "largeint", expression: integerExpression, passing: "42", failing: "31"},
		// ClickHouse spells every integer width explicitly.
		{name: "clickhouse Int8", engine: storepb.Engine_CLICKHOUSE, columnType: "Int8", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse Int16", engine: storepb.Engine_CLICKHOUSE, columnType: "Int16", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse Int32", engine: storepb.Engine_CLICKHOUSE, columnType: "Int32", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse Int64", engine: storepb.Engine_CLICKHOUSE, columnType: "Int64", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse Int128", engine: storepb.Engine_CLICKHOUSE, columnType: "Int128", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse Int256", engine: storepb.Engine_CLICKHOUSE, columnType: "Int256", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse UInt8", engine: storepb.Engine_CLICKHOUSE, columnType: "UInt8", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse UInt16", engine: storepb.Engine_CLICKHOUSE, columnType: "UInt16", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse UInt32", engine: storepb.Engine_CLICKHOUSE, columnType: "UInt32", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse UInt64", engine: storepb.Engine_CLICKHOUSE, columnType: "UInt64", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse UInt128", engine: storepb.Engine_CLICKHOUSE, columnType: "UInt128", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse UInt256", engine: storepb.Engine_CLICKHOUSE, columnType: "UInt256", expression: integerExpression, passing: "42", failing: "31"},
		// A 64-bit value above 32 bits must not be truncated or bound as a double.
		{name: "clickhouse UInt64 above 32 bits", engine: storepb.Engine_CLICKHOUSE, columnType: "UInt64", expression: "age > 4000000000 && age % 2 == 1", passing: "4294967297", failing: "4294967296"},
		// The wrappers that carry a ClickHouse integer must reach the same base name.
		{name: "clickhouse Nullable(UInt64)", engine: storepb.Engine_CLICKHOUSE, columnType: "Nullable(UInt64)", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse Nullable(Int32)", engine: storepb.Engine_CLICKHOUSE, columnType: "Nullable(Int32)", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse SimpleAggregateFunction(sum, UInt64)", engine: storepb.Engine_CLICKHOUSE, columnType: "SimpleAggregateFunction(sum, UInt64)", expression: integerExpression, passing: "42", failing: "31"},
		{name: "clickhouse SimpleAggregateFunction(sum, Nullable(UInt64))", engine: storepb.Engine_CLICKHOUSE, columnType: "SimpleAggregateFunction(sum, Nullable(UInt64))", expression: integerExpression, passing: "42", failing: "31"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			column := ColumnInfo{Name: "age", Type: test.columnType, Kind: classifyColumnTypeForEngine(test.engine, test.columnType)}
			require.Equal(t, ColumnKindNumeric, column.Kind, "%s %s must classify as numeric", test.engine, test.columnType)
			program, err := CompileCEL([]ColumnInfo{column}, test.expression)
			require.NoError(t, err)
			violations, evaluated, err := EvalCELRows(program, []ColumnInfo{column}, [][]any{{test.passing}, {test.failing}})
			require.NoError(t, err)
			require.Equal(t, int64(2), evaluated)
			require.Equal(t, int64(1), violations)
		})
	}
}

// A wide whole-number column binds as CEL int, so the int64 bounds convert
// exactly and a value outside them is BAD_DATA rather than a wrapped or rounded
// value. The string rows are how db.ScanRows delivers a wider integer.
func TestCELIntegerRange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		columnType string
		expression string
		value      any
		wantErr    bool
	}{
		{name: "max int64 as text", columnType: "UInt64", expression: "value % 2 == 1", value: "9223372036854775807"},
		{name: "max int64 as int64", columnType: "Int64", expression: "value % 2 == 1", value: int64(math.MaxInt64)},
		{name: "max int64 as uint64", columnType: "UInt64", expression: "value % 2 == 1", value: uint64(math.MaxInt64)},
		{name: "min int64 as text", columnType: "Int128", expression: "value % 2 == 0", value: "-9223372036854775808"},
		{name: "min int64 as int64", columnType: "Int64", expression: "value % 2 == 0", value: int64(math.MinInt64)},
		{name: "min int64 as float64", columnType: "Int128", expression: "value % 2 == 0", value: float64(math.MinInt64)},
		{name: "uint64 above max int64 as text", columnType: "UInt64", expression: "value > 0", value: "18446744073709551615", wantErr: true},
		{name: "uint64 above max int64 as uint64", columnType: "UInt64", expression: "value > 0", value: uint64(math.MaxUint64), wantErr: true},
		{name: "int128 above max int64", columnType: "Int128", expression: "value > 0", value: "170141183460469231731687303715884105727", wantErr: true},
		{name: "int128 below min int64", columnType: "Int128", expression: "value < 0", value: "-170141183460469231731687303715884105728", wantErr: true},
		{name: "uint128 above max int64", columnType: "UInt128", expression: "value > 0", value: "340282366920938463463374607431768211455", wantErr: true},
		{name: "int256 above max int64", columnType: "Int256", expression: "value > 0", value: "57896044618658097711785492504343953926634992332820282019728792003956564819967", wantErr: true},
		{name: "uint256 above max int64", columnType: "UInt256", expression: "value > 0", value: "115792089237316195423570985008687907853269984665640564039457584007913129639935", wantErr: true},
		{name: "largeint above max int64", columnType: "largeint", expression: "value > 0", value: "170141183460469231731687303715884105727", wantErr: true},
		{name: "float at 2^63", columnType: "Int128", expression: "value > 0", value: 1e19, wantErr: true},
		{name: "float below -2^63", columnType: "Int128", expression: "value < 0", value: -1e19, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			columns := []ColumnInfo{{Name: "value", Type: test.columnType, Kind: ColumnKindNumeric}}
			program, err := CompileCEL(columns, test.expression)
			require.NoError(t, err)
			violations, evaluated, err := EvalCELRows(program, columns, [][]any{{test.value}})
			if test.wantErr {
				require.Error(t, err)
				require.ErrorIs(t, err, errBadData)
				require.Contains(t, err.Error(), "outside CEL's signed 64-bit integer range")
				return
			}
			require.NoError(t, err)
			require.Equal(t, int64(1), evaluated)
			require.Zero(t, violations)
		})
	}
}

// Decimal and floating-point columns bind as CEL double, so an integer literal
// still has no matching overload: these columns keep requiring a decimal literal.
func TestCompileCELDoubleColumnsNeedDecimalLiterals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		engine     storepb.Engine
		columnType string
	}{
		{engine: storepb.Engine_MYSQL, columnType: "decimal(10,2)"},
		{engine: storepb.Engine_MYSQL, columnType: "double"},
		{engine: storepb.Engine_CLICKHOUSE, columnType: "Decimal(10, 2)"},
		{engine: storepb.Engine_CLICKHOUSE, columnType: "Float64"},
	}
	for _, test := range tests {
		t.Run(test.columnType, func(t *testing.T) {
			t.Parallel()
			column := ColumnInfo{Name: "amount", Type: test.columnType, Kind: classifyColumnTypeForEngine(test.engine, test.columnType)}
			require.Equal(t, ColumnKindNumeric, column.Kind)
			_, err := CompileCEL([]ColumnInfo{column}, "amount > 30")
			require.Error(t, err)
			require.Equal(t, common.Invalid, common.ErrorCode(err))
			program, err := CompileCEL([]ColumnInfo{column}, "amount > 30.0")
			require.NoError(t, err)
			require.NotNil(t, program)
		})
	}
}

func TestCompileCELRejectsInvalidExpressions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		expression string
	}{
		{name: "empty", expression: "  "},
		{name: "too long", expression: "amount > 0.0 && " + strings.Repeat("amount > 0.0 && ", maxCELExpressionLength/14)},
		{name: "unknown variable", expression: "missing > 0"},
		{name: "non-boolean result", expression: "amount + 1"},
		{name: "unknown function", expression: "not_a_function(amount) > 0"},
		{name: "invalid regex", expression: `email.matches("[")`},
		{name: "non-constant regex", expression: `email.matches(status)`},
		{name: "syntax error", expression: "amount >"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := CompileCEL(celTestColumns(), test.expression)
			require.Error(t, err)
			require.Equal(t, common.Invalid, common.ErrorCode(err), "error: %v", err)
		})
	}
}

// A column type this build cannot map onto a CEL type is refused rather than
// bound as an arbitrary value.
func TestCompileCELRejectsAnUnmappableColumn(t *testing.T) {
	t.Parallel()

	_, err := CompileCEL([]ColumnInfo{{Name: "raw", Type: "", Kind: ColumnKindUnknown}}, "raw == 1")
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
}

// A CEL row is the normalized sample values in column order; the expression reads
// a variable per column.
func celRow(id int64, amount any, email any, status any, active any, createdAt any) []any {
	return []any{id, amount, email, status, active, createdAt}
}

// A NULL is a CEL null: is_null sees it, and a guard in front of a member call
// keeps the evaluation of a null from becoming a runtime error.
func TestEvalCELRowsTreatsNullAsCelNull(t *testing.T) {
	t.Parallel()

	createdAt := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
	program, err := CompileCEL(celTestColumns(), `is_null(email)`)
	require.NoError(t, err)
	rows := [][]any{
		celRow(1, 1.0, nil, nil, true, createdAt),
		celRow(2, 2.0, "a@b.com", "paid", true, createdAt),
		celRow(3, 3.0, nil, nil, nil, createdAt),
	}
	violations, evaluated, err := EvalCELRows(program, celTestColumns(), rows)
	require.NoError(t, err)
	require.Equal(t, int64(1), violations)
	require.Equal(t, int64(3), evaluated)

	guarded, err := CompileCEL(celTestColumns(), `is_null(email) || email.startsWith("a")`)
	require.NoError(t, err)
	violations, evaluated, err = EvalCELRows(guarded, celTestColumns(), rows)
	require.NoError(t, err)
	require.Equal(t, int64(0), violations)
	require.Equal(t, int64(3), evaluated)
}

func TestEvalCELRowsTypesAndHelpers(t *testing.T) {
	t.Parallel()

	createdAt := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
	rows := [][]any{
		celRow(2, nil, "a@b.com", "PAID", int64(1), createdAt),
		celRow(3, 5.0, "b@b.com", "paid", int64(0), "2026-10-02 00:00:00"),
	}
	tests := []struct {
		name       string
		expression string
		violations int64
	}{
		{name: "null coalesce", expression: `coalesce(amount, 0.0) > 10.0`, violations: 2},
		{name: "integer modulo", expression: `id % 2 == 0`, violations: 1},
		{name: "boolean from bit", expression: "active", violations: 1},
		{name: "lower", expression: `status.to_lower() == "paid"`, violations: 0},
		{name: "upper", expression: `status.to_upper() == "PAID"`, violations: 0},
		{name: "regex", expression: `email.matches("^[a-z]+@")`, violations: 0},
		{name: "endsWith", expression: `email.endsWith(".com")`, violations: 0},
		{name: "size", expression: `size(email) > 5`, violations: 0},
		{name: "timestamp compare", expression: `created_at > timestamp("2026-10-01T12:00:00Z")`, violations: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			program, err := CompileCEL(celTestColumns(), test.expression)
			require.NoError(t, err)
			violations, evaluated, err := EvalCELRows(program, celTestColumns(), rows)
			require.NoError(t, err)
			require.Equal(t, int64(2), evaluated)
			require.Equal(t, test.violations, violations)
		})
	}
}

// The same numeric value arrives in different Go types depending on the driver, so
// the conversion accepts the normalized alternatives instead of rejecting a valid
// row.
func TestEvalCELRowsConvertsNormalizedWidths(t *testing.T) {
	t.Parallel()

	createdAt := "2026-10-01 00:00:00"
	program, err := CompileCEL(celTestColumns(), `id % 2 == 0 && amount > 6.0 && active`)
	require.NoError(t, err)
	// id arrives as a float, amount as an integer, active as the string a loosely
	// typed driver reports.
	rows := [][]any{
		{float64(2), int64(7), "a@b.com", "paid", "true", createdAt},
	}
	violations, evaluated, err := EvalCELRows(program, celTestColumns(), rows)
	require.NoError(t, err)
	require.Equal(t, int64(0), violations)
	require.Equal(t, int64(1), evaluated)
}

// A row value the column's type cannot represent is BAD_DATA: skipping it would
// turn a broken sample into a pass.
func TestEvalCELRowsRejectsMismatchedValues(t *testing.T) {
	t.Parallel()

	createdAt := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		row  []any
	}{
		{name: "short row", row: []any{int64(1)}},
		{name: "double column holds text", row: celRow(1, "not-a-number", "a@b.com", "paid", true, createdAt)},
		{name: "int column holds text", row: []any{"not-an-integer", 1.0, "a@b.com", "paid", true, createdAt}},
		{name: "integer column is fractional", row: []any{1.5, 1.0, "a@b.com", "paid", true, createdAt}},
		{name: "string column holds a number", row: celRow(1, 1.0, int64(7), "paid", true, createdAt)},
		{name: "boolean column holds a number", row: celRow(1, 1.0, "a@b.com", "paid", int64(7), createdAt)},
		{name: "timestamp column holds text", row: celRow(1, 1.0, "a@b.com", "paid", true, "not-a-time")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			program, err := CompileCEL(celTestColumns(), "amount > 0.0")
			require.NoError(t, err)
			_, _, err = EvalCELRows(program, celTestColumns(), [][]any{test.row})
			require.Error(t, err)
			require.ErrorIs(t, err, errBadData)
		})
	}
}

// A runtime evaluation error (here: a member call on null) is BAD_DATA, never a
// skipped row.
func TestEvalCELRowsRejectsRuntimeErrors(t *testing.T) {
	t.Parallel()

	createdAt := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
	program, err := CompileCEL(celTestColumns(), `email.startsWith("a")`)
	require.NoError(t, err)
	_, _, err = EvalCELRows(program, celTestColumns(), [][]any{
		celRow(1, 1.0, nil, "paid", true, createdAt),
	})
	require.Error(t, err)
	require.ErrorIs(t, err, errBadData)
}

// CEL is supported on every dialect because the predicate runs in Go, but only on
// relation types whose column types the registry can vouch for.
func TestCELSupport(t *testing.T) {
	t.Parallel()

	for _, engine := range []storepb.Engine{
		storepb.Engine_MYSQL,
		storepb.Engine_POSTGRES,
		storepb.Engine_MSSQL,
		storepb.Engine_STARROCKS,
		storepb.Engine_CLICKHOUSE,
		storepb.Engine_HIVE,
	} {
		ok, reason := Supported(engine, storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION)
		require.True(t, ok, "%s: %s", engine, reason)
		require.Empty(t, reason)
	}
	require.True(t, RuleTypeForTarget(storepb.MetaType_TABLE, storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION))
	require.True(t, RuleTypeForTarget(storepb.MetaType_EXTERNAL_TABLE, storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION))
	require.False(t, RuleTypeForTarget(storepb.MetaType_VIEW, storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION))
	require.False(t, RuleTypeForTarget(storepb.MetaType_MATERIALIZED_VIEW, storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION))
	require.False(t, IsMetadataRule(storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION))
}

// runCelExecution runs one CEL rule through the executor with the sample rows
// the fake queryer returns.
func runCelExecution(t *testing.T, config *storepb.QualityRuleConfig, result *db.QueryResult, opts ExecOptions) (*Execution, *execFakeQueryer, error) {
	t.Helper()
	return runCelExecutionOn(t, compileTestTarget(storepb.Engine_MYSQL), config, result, opts)
}

// runCelExecutionOn runs one CEL rule against a specific target, for cases whose
// locator columns differ from the golden target's primary key.
func runCelExecutionOn(t *testing.T, target ResolvedTarget, config *storepb.QualityRuleConfig, result *db.QueryResult, opts ExecOptions) (*Execution, *execFakeQueryer, error) {
	t.Helper()
	queryer := &execFakeQueryer{results: []*db.QueryResult{result}}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		&Resolution{Target: target},
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config),
		opts)
	return execution, queryer, err
}

func TestExecuteCELRuleCountsTheSampleRows(t *testing.T) {
	t.Parallel()

	config := celRuleConfig("amount > 100.0", []string{"amount"}, 100)
	execution, queryer, err := runCelExecution(t, config, &db.QueryResult{
		Columns: []string{"id", "amount"},
		Rows:    [][]any{{int64(1), float64(50)}, {int64(2), float64(150)}, {int64(3), float64(200)}},
	}, ExecOptions{StoreSamples: true, SampleLimit: 20})
	require.NoError(t, err)

	observation := execution.Observation
	require.Equal(t, int64(1), observation.FailedRows)
	require.Equal(t, int64(3), observation.TotalRows)
	require.InDelta(t, 1, observation.Observed, 1e-9)
	require.Equal(t, storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT, observation.ObservedKind)
	// Fewer rows than the cap means the whole filtered table was read.
	require.False(t, observation.Sampled)
	require.Equal(t, int64(3), observation.SampleRows)
	require.False(t, observation.Truncated)

	require.Len(t, queryer.queries, 1, "a CEL rule needs no second sample query")
	require.Equal(t, 100, queryer.options[0].MaxRows, "the cap must equal sample_rows")
	require.Contains(t, queryer.queries[0], "LIMIT 100")
	require.Contains(t, queryer.queries[0], "SELECT `id`, `amount`")
	require.Equal(t, queryer.queries[0], execution.ExecutedSQL)

	require.NotNil(t, execution.Evidence)
	require.Len(t, execution.Evidence.GetSamples(), 1)
	sample := execution.Evidence.GetSamples()[0]
	require.Len(t, sample.GetColumns(), 2)
	require.Equal(t, "id", sample.GetColumns()[0].GetColumn())
	require.Equal(t, "1", sample.GetColumns()[0].GetValue())
	require.Equal(t, "amount", sample.GetColumns()[1].GetColumn())
	require.Equal(t, "50", sample.GetColumns()[1].GetValue())

	// The passing rows keep the whole row too, locator included, so both populations
	// identify their row.
	require.Len(t, execution.Evidence.GetPassingSamples(), 2)
	passing := execution.Evidence.GetPassingSamples()[0]
	require.Len(t, passing.GetColumns(), 2)
	require.Equal(t, "id", passing.GetColumns()[0].GetColumn())
	require.Equal(t, "2", passing.GetColumns()[0].GetValue())
	require.Equal(t, "amount", passing.GetColumns()[1].GetColumn())
	require.Equal(t, "150", passing.GetColumns()[1].GetValue())
}

func TestExecuteCELRuleMarksACappedSample(t *testing.T) {
	t.Parallel()

	config := celRuleConfig("amount > 100.0", []string{"amount"}, 2)
	execution, _, err := runCelExecution(t, config, &db.QueryResult{
		Columns: []string{"id", "amount"},
		Rows:    [][]any{{int64(1), float64(50)}, {int64(2), float64(150)}},
	}, ExecOptions{})
	require.NoError(t, err)
	// Reading exactly the cap means the query may have more rows: this is a sample.
	require.True(t, execution.Observation.Sampled)
	require.True(t, execution.Sampled)
	require.Equal(t, int64(2), execution.Observation.SampleRows)
}

func TestExecuteCELRuleCarriesTruncation(t *testing.T) {
	t.Parallel()

	config := celRuleConfig("amount > 0.0", []string{"amount"}, 2)
	execution, _, err := runCelExecution(t, config, &db.QueryResult{
		Columns:   []string{"id", "amount"},
		Rows:      [][]any{{int64(1), float64(1)}},
		Truncated: true,
	}, ExecOptions{})
	require.NoError(t, err)
	require.True(t, execution.Observation.Truncated)
	require.True(t, execution.Truncated)
	// A byte-truncated read did not see every filtered row; it is a sample even
	// though fewer rows than sample_rows were returned.
	require.True(t, execution.Sampled)
	require.True(t, execution.Observation.Sampled)
}

// An empty sample follows on_empty: it was never judged, so it is not a pass by
// default.
func TestExecuteCELRuleWithNoRowsFollowsOnEmpty(t *testing.T) {
	t.Parallel()

	config := celRuleConfig("amount > 0.0", []string{"amount"}, 100)
	execution, _, err := runCelExecution(t, config, &db.QueryResult{Columns: []string{"id", "amount"}}, ExecOptions{})
	require.NoError(t, err)
	require.Zero(t, execution.Observation.TotalRows)
	require.Zero(t, execution.Observation.FailedRows)

	state := Evaluate(execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config), execution.Observation, time.Now())
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, state.Status)

	config.OnEmpty = storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_PASS
	state = Evaluate(execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config), execution.Observation, time.Now())
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_PASS, state.Status)
}

// A CEL rule measures violations over the rows it evaluated, so a percentage
// threshold divides by that count.
func TestExecuteCELRuleSupportsPercentThresholds(t *testing.T) {
	t.Parallel()

	config := celRuleConfig("amount > 100.0", []string{"amount"}, 100)
	config.ThresholdMetric = storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_PERCENT
	config.GetCelExpression().FailThreshold = protoFloat(10)
	execution, _, err := runCelExecution(t, config, &db.QueryResult{
		Columns: []string{"id", "amount"},
		Rows:    [][]any{{int64(1), float64(50)}, {int64(2), float64(150)}, {int64(3), float64(50)}, {int64(4), float64(50)}},
	}, ExecOptions{})
	require.NoError(t, err)

	state := Evaluate(execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config), execution.Observation, time.Now())
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_FAIL, state.Status)
	require.InDelta(t, 10, state.Thresholds.GetFailValue(), 1e-9)
	require.Equal(t, storepb.QualityComparison_QUALITY_COMPARISON_GREATER_THAN, state.Thresholds.GetComparison())
}

func TestExecuteCELRuleLimitsTheFailureSample(t *testing.T) {
	t.Parallel()

	config := celRuleConfig("amount > 1000.0", []string{"amount"}, 10)
	execution, _, err := runCelExecution(t, config, &db.QueryResult{
		Columns: []string{"id", "amount"},
		Rows:    [][]any{{int64(1), float64(150)}, {int64(2), float64(200)}, {int64(3), float64(300)}},
	}, ExecOptions{StoreSamples: true, SampleLimit: 2})
	require.NoError(t, err)
	require.NotNil(t, execution.Evidence)
	require.Len(t, execution.Evidence.GetSamples(), 2)
	require.Equal(t, "1", execution.Evidence.GetSamples()[0].GetColumns()[0].GetValue())
	require.Equal(t, "2", execution.Evidence.GetSamples()[1].GetColumns()[0].GetValue())
}

func TestExecuteCELRuleSkipsSamplesWhenNotRequested(t *testing.T) {
	t.Parallel()

	config := celRuleConfig("amount > 100.0", []string{"amount"}, 10)
	execution, _, err := runCelExecution(t, config, &db.QueryResult{
		Columns: []string{"id", "amount"},
		Rows:    [][]any{{int64(1), float64(50)}},
	}, ExecOptions{})
	require.NoError(t, err)
	require.Nil(t, execution.Evidence)
}

func TestExecuteCELRuleRejectsAMismatchedSampleShape(t *testing.T) {
	t.Parallel()

	config := celRuleConfig("amount > 100.0", []string{"amount"}, 10)
	_, _, err := runCelExecution(t, config, &db.QueryResult{
		Columns: []string{"status"},
		Rows:    [][]any{{"paid"}},
	}, ExecOptions{})
	require.Error(t, err)
	require.ErrorIs(t, err, errBadData)

	_, _, err = runCelExecution(t, config, &db.QueryResult{
		Columns: []string{"amount", "status"},
		Rows:    [][]any{{float64(1), "paid"}},
	}, ExecOptions{})
	require.Error(t, err)
	require.ErrorIs(t, err, errBadData)

	// A value that cannot be converted to the expression's type is a bad-data
	// answer at execution time, not a crash.
	_, _, err = runCelExecution(t, config, &db.QueryResult{
		Columns: []string{"id", "amount"},
		Rows:    [][]any{{int64(1), "not-a-number"}},
	}, ExecOptions{})
	require.Error(t, err)
	require.ErrorIs(t, err, errBadData)

	// A row that does not carry the selected columns' values is a bad-data answer
	// too, rather than a panic or an index read into another row.
	_, _, err = runCelExecution(t, config, &db.QueryResult{
		Columns: []string{"id", "amount"},
		Rows:    [][]any{{int64(1)}},
	}, ExecOptions{})
	require.Error(t, err)
	require.ErrorIs(t, err, errBadData)
}

func protoFloat(value float64) *float64 {
	return &value
}

// The save-time pipeline accepts every legal CEL rule and refuses the parameter
// combinations that would fail (or mean nothing) at execution.
func TestValidateCELExpressionConfig(t *testing.T) {
	t.Parallel()

	target := validationTarget(storepb.Engine_MYSQL)
	percent := func(fail, warn *float64) *storepb.QualityRuleConfig {
		config := celRuleConfig("amount > 0.0", []string{"amount"}, 100)
		config.ThresholdMetric = storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_PERCENT
		config.GetCelExpression().FailThreshold = fail
		config.GetCelExpression().WarnThreshold = warn
		return config
	}
	withExpression := func(expression string) *storepb.QualityRuleConfig {
		return celRuleConfig(expression, []string{"amount"}, 100)
	}
	withColumns := func(columns ...string) *storepb.QualityRuleConfig {
		return celRuleConfig("amount > 0.0", columns, 100)
	}
	withSampleRows := func(rows int32) *storepb.QualityRuleConfig {
		return celRuleConfig("amount > 0.0", []string{"amount"}, rows)
	}

	cases := []validationCase{
		{name: "valid count rule", config: celRuleConfig("amount > 0.0", []string{"amount"}, 100)},
		{name: "valid boolean column", config: celRuleConfig("active", []string{"active"}, 0)},
		{name: "valid string column", config: celRuleConfig(`name.startsWith("a")`, []string{"name"}, 10)},
		{name: "valid percent rule", config: percent(validationPtr(5.0), validationPtr(1.0))},
		{name: "sample rows unset", config: withSampleRows(0)},
		{name: "sample rows at the maximum", config: withSampleRows(maxCELSampleRows)},

		{name: "empty expression", config: withExpression("  "), wantErr: true},
		{
			name:    "expression too long",
			config:  withExpression("amount > 0.0 && " + strings.Repeat("amount > 0.0 && ", maxCELExpressionLength/17)),
			wantErr: true,
		},
		{name: "no columns", config: celRuleConfig("amount > 0.0", nil, 100), wantErr: true},
		{name: "unknown column", config: withColumns("missing"), wantErr: true},
		{name: "undeclared variable", config: celRuleConfig("id > 0", []string{"amount"}, 100), wantErr: true},
		{name: "non-boolean expression", config: withExpression("amount + 1.0"), wantErr: true},
		{name: "unknown function", config: withExpression("not_a_function(amount) > 0.0"), wantErr: true},
		{name: "invalid regex", config: withExpression(`name.matches("[")`), wantErr: true},
		{name: "non-constant regex", config: celRuleConfig(`name.matches(name)`, []string{"name"}, 100), wantErr: true},
		{name: "negative sample rows", config: withSampleRows(-1), wantErr: true},
		{name: "sample rows above the maximum", config: withSampleRows(maxCELSampleRows + 1), wantErr: true},
		{name: "negative fail threshold", config: percent(validationPtr(-1.0), nil), wantErr: true},
		{name: "percent above 100", config: percent(validationPtr(101.0), nil), wantErr: true},
		{name: "warn above fail", config: percent(validationPtr(2.0), validationPtr(5.0)), wantErr: true},
		{name: "invalid filter", config: func() *storepb.QualityRuleConfig {
			config := celRuleConfig("amount > 0.0", []string{"amount"}, 100)
			config.Filter = &storepb.QualityFilter{Clauses: []*storepb.QualityFilterClause{
				{Column: "missing", Op: storepb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_EQ, Values: []string{"x"}},
			}}
			return config
		}(), wantErr: true},
	}
	runValidationCases(t, storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, target, cases)
}

// A column whose name is not a CEL identifier is refused by validation rather than
// by a parser error the user cannot act on.
func TestValidateCELExpressionRejectsANonIdentifierColumn(t *testing.T) {
	t.Parallel()

	target := validationTarget(storepb.Engine_MYSQL)
	target.Columns = append(target.Columns, ColumnInfo{Name: "order-id", Type: "int", Kind: ColumnKindNumeric})
	config := celRuleConfig("order-id > 0", []string{"order-id"}, 100)
	err := ValidateConfig(target, storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config)
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
}

// A money column is refused at save: CEL reads the value as a plain number, while
// money arrives as decorated currency text and would turn every row into BAD_DATA
// after the rule was saved.
func TestValidateCELExpressionRejectsMoneyColumns(t *testing.T) {
	t.Parallel()

	target := validationTarget(storepb.Engine_POSTGRES)
	target.Columns = append(target.Columns, ColumnInfo{Name: "balance", Type: "money", Kind: ColumnKindNumeric})
	config := celRuleConfig("balance > 0.0", []string{"balance"}, 100)
	err := ValidateConfig(target, storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config)
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	require.Contains(t, err.Error(), "money")
}

// The save path accepts the engine integer spellings the classifier already
// marks numeric — ClickHouse's wrapped integers, MySQL YEAR and StarRocks
// LARGEINT — which the CEL binding used to treat as double.
func TestCELValidateAcceptsEngineIntegerSpellings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		engine     storepb.Engine
		columnType string
		expression string
	}{
		{name: "clickhouse nullable uint64", engine: storepb.Engine_CLICKHOUSE, columnType: "Nullable(UInt64)", expression: "age > 30 && age % 2 == 0"},
		{name: "clickhouse int128", engine: storepb.Engine_CLICKHOUSE, columnType: "Int128", expression: "age > 30"},
		{name: "mysql year", engine: storepb.Engine_MYSQL, columnType: "year", expression: "age > 2020"},
		{name: "starrocks largeint", engine: storepb.Engine_STARROCKS, columnType: "largeint", expression: "age > 30"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			target := ResolvedTarget{
				Target:             Target{GUID: "inst1;app;orders", MetaType: storepb.MetaType_TABLE},
				Engine:             test.engine,
				InstanceResourceID: "inst1",
				Database:           "app",
				Table:              "orders",
				Columns: []ColumnInfo{{
					Name: "age",
					Type: test.columnType,
					Kind: classifyColumnTypeForEngine(test.engine, test.columnType),
				}},
			}
			config := celRuleConfig(test.expression, []string{"age"}, 100)
			require.NoError(t, ValidateConfig(target, storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config))
		})
	}
}

// A stored money rule still evaluates: the sample value arrives as the decorated
// string the driver renders, which celParseNumber accepts when unambiguous.
func TestExecuteCELRuleReadsMoneyValues(t *testing.T) {
	t.Parallel()

	config := celRuleConfig("amount > 100.0", []string{"amount"}, 10)
	execution, _, err := runCelExecution(t, config, &db.QueryResult{
		Columns: []string{"id", "amount"},
		Rows:    [][]any{{int64(1), "$1,234.50"}, {int64(2), "$0.50"}},
	}, ExecOptions{})
	require.NoError(t, err)
	// 1234.50 satisfies the predicate; 0.50 does not and is a violation.
	require.Equal(t, int64(1), execution.Observation.FailedRows)
	require.Equal(t, int64(2), execution.Observation.TotalRows)
}

// The CEL sample carries the target's key columns so a stored failure sample
// identifies the offending row, but the expression must still read only the columns
// it references: reading a key column in place of a referenced one would judge the
// wrong value, and converting a locator column CEL cannot represent would fail the
// rule.
func TestExecuteCELRuleEvaluatesOnlyTheReferencedColumns(t *testing.T) {
	t.Parallel()

	t.Run("key column would change the verdict if read", func(t *testing.T) {
		t.Parallel()
		config := celRuleConfig("amount > 100.0", []string{"amount"}, 10)
		execution, queryer, err := runCelExecution(t, config, &db.QueryResult{
			Columns: []string{"id", "amount"},
			Rows:    [][]any{{int64(200), float64(50)}, {int64(300), float64(25)}},
		}, ExecOptions{StoreSamples: true, SampleLimit: 5})
		require.NoError(t, err)
		require.Contains(t, queryer.queries[0], "SELECT `id`, `amount`")
		require.Equal(t, int64(2), execution.Observation.FailedRows)
		require.Equal(t, int64(2), execution.Observation.TotalRows)
		sample := execution.Evidence.GetSamples()[0]
		require.Equal(t, "200", sample.GetColumns()[0].GetValue())
		require.Equal(t, "50", sample.GetColumns()[1].GetValue())
	})

	t.Run("non-identifier locator column is selected but not evaluated", func(t *testing.T) {
		t.Parallel()
		target := compileTestTarget(storepb.Engine_MYSQL)
		target.Columns = append(target.Columns, ColumnInfo{Name: "order-id", Type: "bigint", Kind: ColumnKindNumeric})
		target.KeyColumns = []string{"order-id"}
		target.LocatorColumns = []string{"order-id"}
		config := celRuleConfig("amount > 100.0", []string{"amount"}, 10)
		execution, queryer, err := runCelExecutionOn(t, target, config, &db.QueryResult{
			Columns: []string{"order-id", "amount"},
			Rows:    [][]any{{int64(7), float64(50)}, {int64(8), float64(150)}},
		}, ExecOptions{StoreSamples: true, SampleLimit: 5})
		require.NoError(t, err)
		require.Contains(t, queryer.queries[0], "SELECT `order-id`, `amount`")
		require.Equal(t, int64(1), execution.Observation.FailedRows)
		require.Equal(t, int64(2), execution.Observation.TotalRows)
		sample := execution.Evidence.GetSamples()[0]
		require.Equal(t, "order-id", sample.GetColumns()[0].GetColumn())
		require.Equal(t, "7", sample.GetColumns()[0].GetValue())
		require.Equal(t, "amount", sample.GetColumns()[1].GetColumn())
		require.Equal(t, "50", sample.GetColumns()[1].GetValue())
	})

	t.Run("locator column CEL cannot map is selected but not evaluated", func(t *testing.T) {
		t.Parallel()
		target := compileTestTarget(storepb.Engine_MYSQL)
		target.Columns = append(target.Columns, ColumnInfo{Name: "payload", Type: "jsonb", Kind: ColumnKindUnknown})
		target.LocatorColumns = []string{"payload"}
		config := celRuleConfig("amount > 100.0", []string{"amount"}, 10)
		execution, _, err := runCelExecutionOn(t, target, config, &db.QueryResult{
			Columns: []string{"payload", "amount"},
			Rows:    [][]any{{`{"k":1}`, float64(50)}},
		}, ExecOptions{StoreSamples: true, SampleLimit: 5})
		require.NoError(t, err)
		require.Equal(t, int64(1), execution.Observation.FailedRows)
		sample := execution.Evidence.GetSamples()[0]
		require.Equal(t, "payload", sample.GetColumns()[0].GetColumn())
		require.Equal(t, `{"k":1}`, sample.GetColumns()[0].GetValue())
	})

	t.Run("multiple locator columns map the referenced column after them", func(t *testing.T) {
		t.Parallel()
		target := compileTestTarget(storepb.Engine_MYSQL)
		target.KeyColumns = []string{"id", "status"}
		target.LocatorColumns = []string{"id", "status"}
		config := celRuleConfig("amount > 100.0", []string{"amount"}, 10)
		execution, queryer, err := runCelExecutionOn(t, target, config, &db.QueryResult{
			Columns: []string{"id", "status", "amount"},
			Rows:    [][]any{{int64(1), "paid", float64(50)}, {int64(2), "open", float64(150)}},
		}, ExecOptions{StoreSamples: true, SampleLimit: 5})
		require.NoError(t, err)
		require.Contains(t, queryer.queries[0], "SELECT `id`, `status`, `amount`")
		require.Equal(t, int64(1), execution.Observation.FailedRows)
		require.Equal(t, int64(2), execution.Observation.TotalRows)
		sample := execution.Evidence.GetSamples()[0]
		require.Equal(t, []string{"id", "status", "amount"}, []string{
			sample.GetColumns()[0].GetColumn(), sample.GetColumns()[1].GetColumn(), sample.GetColumns()[2].GetColumn(),
		})
		require.Equal(t, "1", sample.GetColumns()[0].GetValue())
		require.Equal(t, "paid", sample.GetColumns()[1].GetValue())
		require.Equal(t, "50", sample.GetColumns()[2].GetValue())
	})

	t.Run("personal locator column is redacted", func(t *testing.T) {
		t.Parallel()
		target := compileTestTarget(storepb.Engine_MYSQL)
		target.LocatorColumns = []string{"email"}
		config := celRuleConfig("amount > 100.0", []string{"amount"}, 10)
		execution, _, err := runCelExecutionOn(t, target, config, &db.QueryResult{
			Columns: []string{"email", "amount"},
			Rows:    [][]any{{"alice@example.com", float64(50)}, {"bob@example.com", float64(150)}},
		}, ExecOptions{StoreSamples: true, SampleLimit: 5, MaskColumns: []string{"email"}})
		require.NoError(t, err)
		cell := execution.Evidence.GetSamples()[0].GetColumns()[0]
		require.Equal(t, "email", cell.GetColumn())
		require.Equal(t, MaskPersonalValue("alice@example.com"), cell.GetValue())
		require.True(t, cell.GetMasked())
		passing := execution.Evidence.GetPassingSamples()[0].GetColumns()[0]
		require.Equal(t, MaskPersonalValue("bob@example.com"), passing.GetValue())
		require.True(t, passing.GetMasked())
	})
}

// A stale locator column or a read-only grant that omits it must not cost the
// verdict: the query retries without the locator columns, the way a failed-row
// sample does, and only the evidence loses its key columns.
func TestExecuteCELRuleRetriesWithoutLocatorColumns(t *testing.T) {
	t.Parallel()

	t.Run("locator failure retries without keys", func(t *testing.T) {
		t.Parallel()
		config := celRuleConfig("amount > 100.0", []string{"amount"}, 10)
		queryer := &execFakeQueryer{
			errs: []error{errors.New("permission denied for column id")},
			results: []*db.QueryResult{
				nil,
				{
					Columns: []string{"amount"},
					Rows:    [][]any{{float64(50)}, {float64(150)}},
				},
			},
		}
		execution, err := NewExecutor().Execute(context.Background(), queryer,
			execTestResolution(storepb.Engine_MYSQL),
			execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config),
			ExecOptions{StoreSamples: true, SampleLimit: 5})
		require.NoError(t, err)
		require.Len(t, queryer.queries, 2, "the verdict survives a failed locator read")
		require.Contains(t, queryer.queries[0], "SELECT `id`, `amount`")
		require.NotContains(t, queryer.queries[1], "`id`")
		require.Equal(t, queryer.queries[1], execution.ExecutedSQL)
		require.Equal(t, int64(1), execution.Observation.FailedRows)
		require.Equal(t, int64(2), execution.Observation.TotalRows)
		require.Len(t, execution.Evidence.GetSamples(), 1)
		require.Len(t, execution.Evidence.GetSamples()[0].GetColumns(), 1)
		require.Equal(t, "amount", execution.Evidence.GetSamples()[0].GetColumns()[0].GetColumn())
	})

	t.Run("timeout does not spend the query twice", func(t *testing.T) {
		t.Parallel()
		config := celRuleConfig("amount > 100.0", []string{"amount"}, 10)
		queryer := &execFakeQueryer{
			errs: []error{errors.New("query timed out")},
		}
		_, err := NewExecutor().Execute(context.Background(), queryer,
			execTestResolution(storepb.Engine_MYSQL),
			execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config),
			ExecOptions{})
		require.Error(t, err)
		require.Len(t, queryer.queries, 1, "a timeout must not retry")
	})

	t.Run("evaluation failure does not retry", func(t *testing.T) {
		t.Parallel()
		config := celRuleConfig("amount > 100.0", []string{"amount"}, 10)
		queryer := &execFakeQueryer{results: []*db.QueryResult{{
			Columns: []string{"id", "amount"},
			Rows:    [][]any{{int64(1), "not-a-number"}},
		}}}
		_, err := NewExecutor().Execute(context.Background(), queryer,
			execTestResolution(storepb.Engine_MYSQL),
			execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config),
			ExecOptions{})
		require.Error(t, err)
		require.Len(t, queryer.queries, 1, "a deterministic evaluation error must not query again")
	})

	t.Run("all locators referenced means the fallback SQL is unchanged", func(t *testing.T) {
		t.Parallel()
		config := celRuleConfig("id > 0", []string{"id"}, 10)
		queryer := &execFakeQueryer{errs: []error{errors.New("permission denied for column id")}}
		_, err := NewExecutor().Execute(context.Background(), queryer,
			execTestResolution(storepb.Engine_MYSQL),
			execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, config),
			ExecOptions{})
		require.Error(t, err)
		require.Len(t, queryer.queries, 1, "an identical fallback statement must not run twice")
		require.Contains(t, queryer.queries[0], "SELECT `id`")
	})
}

// celParseNumber accepts a decorated money rendering only when it is unambiguous;
// an ambiguous separator layout is BAD_DATA rather than a silent locale guess.
func TestCelParseNumberStrict(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		value   string
		want    float64
		wantErr bool
	}{
		{name: "plain decimal", value: "12.5", want: 12.5},
		{name: "scientific", value: "1.5e2", want: 150},
		{name: "currency prefix with grouping", value: "$1,234.50", want: 1234.5},
		{name: "negative currency prefix", value: "-$1.23", want: -1.23},
		{name: "currency after sign", value: "$-1.23", want: -1.23},
		{name: "parenthesized negative", value: "($12.30)", want: -12.3},
		{name: "grouped thousands", value: "1,234", want: 1234},
		{name: "comma decimal with dot grouping", value: "1.234,50", want: 1234.5},
		{name: "trailing currency symbol", value: "1.23€", want: 1.23},
		{name: "ambiguous lone comma", value: "1,5", wantErr: true},
		{name: "ambiguous internal space", value: "1 234,50", wantErr: true},
		{name: "not a number", value: "not-a-number", wantErr: true},
		{name: "nan", value: "NaN", wantErr: true},
		{name: "infinity", value: "Inf", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := celParseNumber(test.value)
			if test.wantErr {
				require.Error(t, err, test.value)
				return
			}
			require.NoError(t, err, test.value)
			require.InDelta(t, test.want, got, 1e-9, test.value)
		})
	}
}
