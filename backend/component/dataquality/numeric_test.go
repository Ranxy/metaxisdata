package dataquality

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// Numeric literals that the binding layer cannot reproduce exactly, or that no
// column can hold (NaN/Infinity), must fail at save time. A lossy float silently
// compares the wrong value; NaN and Infinity become illegal inline SQL on Hive.
func TestNumericValueBindingRejectsNonFiniteAndLossyLiterals(t *testing.T) {
	t.Parallel()

	column := ColumnInfo{Name: "amount", Type: "decimal(38,2)", Kind: ColumnKindNumeric, Engine: storepb.Engine_CLICKHOUSE}
	tests := []struct {
		name    string
		value   string
		wantVal any
		wantErr string
	}{
		{name: "int64 stays an exact integer", value: "9007199254740993", wantVal: int64(9007199254740993)},
		{name: "decimal keeps its shortest form", value: "0.1", wantVal: float64(0.1)},
		{name: "exact power of two float", value: "9223372036854775808", wantVal: float64(9223372036854775808)},
		{name: "exact large literal", value: "1e20", wantVal: float64(1e20)},
		{name: "exact decimal", value: "9007199254740992.0", wantVal: float64(9007199254740992)},
		{name: "not a number", value: "abc", wantErr: "not a number"},
		{name: "NaN", value: "NaN", wantErr: "not a finite number"},
		{name: "positive infinity", value: "Inf", wantErr: "not a finite number"},
		{name: "negative infinity", value: "-Inf", wantErr: "not a finite number"},
		{name: "unsigned max cannot be rounded", value: "18446744073709551615", wantErr: "needs more precision"},
		{name: "wide decimal cannot be rounded", value: "9007199254740993.0", wantErr: "needs more precision"},
		{name: "long fraction cannot be rounded", value: "0.1234567890123456789", wantErr: "needs more precision"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			value, err := compileValueArg(column, test.value)
			if test.wantErr != "" {
				require.ErrorContains(t, err, test.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.wantVal, value)
		})
	}
}

// The filter path binds the same literal through the same rules, and names the
// input it came from.
func TestNumericFilterValueRejectsNonFiniteAndLossyLiterals(t *testing.T) {
	t.Parallel()

	column := ColumnInfo{Name: "amount", Type: "decimal(38,2)", Kind: ColumnKindNumeric, Engine: storepb.Engine_HIVE}
	_, err := convertFilterValue(column, "NaN")
	require.ErrorContains(t, err, "filter value")
	require.ErrorContains(t, err, "not a finite number")

	_, err = convertFilterValue(column, "9007199254740993.0")
	require.ErrorContains(t, err, "needs more precision")

	value, err := convertFilterValue(column, "9007199254740993")
	require.NoError(t, err)
	require.Equal(t, int64(9007199254740993), value)
}

// Two adjacent integers wider than float64's exact range still compare exactly;
// converting them to float first would collapse them and accept an inverted range.
func TestRangeBoundsCompareWideIntegersExactly(t *testing.T) {
	t.Parallel()

	target := validationTarget(storepb.Engine_POSTGRES)
	dialect, err := DialectFor(storepb.Engine_POSTGRES)
	require.NoError(t, err)
	config := func(minValue, maxValue string) *storepb.QualityRuleConfig {
		return validationRangeConfig(&storepb.RangeConfig{
			Column: "amount",
			Min:    validationPtr(minValue),
			Max:    validationPtr(maxValue),
		})
	}

	inverted := config("9007199254740993", "9007199254740992")
	err = ValidateConfig(target, storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE, inverted)
	require.ErrorContains(t, err, "exceeds max")
	_, err = Compile(CompileInput{
		Dialect: dialect,
		Target:  target,
		Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		Config:  inverted,
	})
	require.ErrorContains(t, err, "exceeds max")

	ordered := config("9007199254740992", "9007199254740993")
	require.NoError(t, ValidateConfig(target, storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE, ordered))
	_, err = Compile(CompileInput{
		Dialect: dialect,
		Target:  target,
		Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		Config:  ordered,
	})
	require.NoError(t, err)

	// A non-finite bound is refused before the order check can see it.
	nanRange := config("NaN", "1")
	err = ValidateConfig(target, storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE, nanRange)
	require.ErrorContains(t, err, "not a finite number")
}
