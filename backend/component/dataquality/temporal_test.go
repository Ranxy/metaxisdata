package dataquality

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// The rule that motivated this: a range bound of "now - 1 day" saved and was
// adopted automatically, then failed every run with SQLSTATE 22007, and the agent
// that owned it could not tell why. A bound that can never bind must be a save-time
// error naming the supported shapes.
func TestValidateRangeBoundRejectsAnExpression(t *testing.T) {
	t.Parallel()

	timestamp := ColumnInfo{Name: "performed_at", Type: "timestamptz", Kind: ColumnKindTemporal}
	err := validateRangeBound(timestamp, "min", "now - 1 day")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not a date or timestamp")
	assert.Contains(t, err.Error(), "freshness")
	assert.Contains(t, err.Error(), "${today-7d}")

	for _, value := range []string{
		"2026-01-31",
		"2026-01-31 18:30:00",
		"2026-01-31T18:30:00Z",
		"2026-01-31T18:30:00.123456789+08:00",
	} {
		assert.NoError(t, validateRangeBound(timestamp, "min", value), value)
	}
}

// A time column and a date column both map to ColumnKindTemporal; only the
// declared type tells them apart, and a time-of-day bound is not a date.
func TestValidateRangeBoundUsesTheDeclaredTemporalShape(t *testing.T) {
	t.Parallel()

	timeOfDay := ColumnInfo{Name: "shift_start", Type: "time", Kind: ColumnKindTemporal}
	assert.NoError(t, validateRangeBound(timeOfDay, "min", "18:30:00"))
	assert.NoError(t, validateRangeBound(timeOfDay, "min", "18:30"))
	assert.Error(t, validateRangeBound(timeOfDay, "min", "2026-01-31"))

	date := ColumnInfo{Name: "performed_on", Type: "date", Kind: ColumnKindTemporal}
	assert.NoError(t, validateRangeBound(date, "min", "2026-01-31"))
	assert.Error(t, validateRangeBound(date, "min", "18:30:00"))
}

// A filter value is bound the same way a bound is, so a free-text expression there
// fails just as late. A time variable is resolved before a filter is compiled and
// stays untouched here.
func TestConvertFilterValueChecksATemporalLiteral(t *testing.T) {
	t.Parallel()

	timestamp := ColumnInfo{Name: "performed_at", Type: "timestamptz", Kind: ColumnKindTemporal}
	_, err := convertFilterValue(timestamp, "now - 1 day")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "filter value")

	value, err := convertFilterValue(timestamp, "2026-01-31 00:00:00")
	require.NoError(t, err)
	assert.Equal(t, "2026-01-31 00:00:00", value)

	value, err = convertFilterValue(timestamp, "${today-7d}")
	require.NoError(t, err)
	assert.Equal(t, "${today-7d}", value)
}

// ClickHouse's Date, DateTime and DateTime64 do not share one literal grammar:
// Date rejects a time component, DateTime rejects a fraction, DateTime64 accepts
// one, and all three reject a time zone suffix because the column's time zone is
// part of its type. A save-time check must not accept a literal the column will
// refuse at run time.
func TestClickHouseTemporalLiteralsFollowTheDeclaredType(t *testing.T) {
	t.Parallel()

	column := func(name, columnType string) ColumnInfo {
		return ColumnInfo{
			Name:   name,
			Type:   columnType,
			Kind:   ColumnKindTemporal,
			Engine: storepb.Engine_CLICKHOUSE,
		}
	}
	tests := []struct {
		name    string
		column  ColumnInfo
		value   string
		wantErr string
	}{
		{name: "date accepts a date", column: column("d", "Date"), value: "2026-01-31"},
		{name: "nullable date accepts a date", column: column("d", "Nullable(Date32)"), value: "2026-01-31"},
		{name: "low cardinality date accepts a date", column: column("d", "LowCardinality(Date)"), value: "2026-01-31"},
		{name: "date refuses a timestamp", column: column("d", "Date"), value: "2026-01-31 00:00:00", wantErr: "not a date"},
		{name: "date refuses a timezone suffix", column: column("d", "Date"), value: "2026-01-31Z", wantErr: "UTC offset"},
		{name: "datetime accepts a date", column: column("ts", "DateTime"), value: "2026-01-31"},
		{name: "datetime accepts a space-separated time", column: column("ts", "DateTime"), value: "2026-01-31 18:30:00"},
		{name: "datetime accepts a T-separated time", column: column("ts", "DateTime"), value: "2026-01-31T18:30:00"},
		{name: "datetime refuses a fraction", column: column("ts", "DateTime"), value: "2026-01-31 00:00:00.123", wantErr: "not a date or timestamp"},
		{name: "datetime refuses a timezone suffix", column: column("ts", "DateTime"), value: "2026-01-31T00:00:00Z", wantErr: "UTC offset"},
		{name: "datetime with a timezone refuses a suffix", column: column("ts", "DateTime('UTC')"), value: "2026-01-31T00:00:00+08:00", wantErr: "UTC offset"},
		{name: "datetime64 accepts a fraction", column: column("ts", "DateTime64(3)"), value: "2026-01-31 00:00:00.123"},
		{name: "datetime64 accepts a longer fraction", column: column("ts", "DateTime64(3, 'UTC')"), value: "2026-01-31T00:00:00.123456"},
		{name: "nullable datetime64 accepts a fraction", column: column("ts", "Nullable(DateTime64(6))"), value: "2026-01-31 00:00:00.123456"},
		{name: "datetime64 refuses a timezone suffix", column: column("ts", "DateTime64(3)"), value: "2026-01-31T00:00:00.123Z", wantErr: "UTC offset"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			parsed := parseTemporalLiteral(test.column, test.value)
			if test.wantErr == "" {
				require.True(t, parsed, "literal %q should be accepted", test.value)
				return
			}
			require.False(t, parsed, "literal %q should be refused", test.value)
			err := temporalLiteralError("range min", test.column, test.value)
			require.ErrorContains(t, err, test.wantErr)
		})
	}
}

// A ClickHouse literal is rejected by the same filter path that binds it, so a
// filter value with a time zone suffix cannot be saved either.
func TestClickHouseFilterValueRejectsATimeZoneSuffix(t *testing.T) {
	t.Parallel()

	column := ColumnInfo{Name: "created_at", Type: "DateTime64(3)", Kind: ColumnKindTemporal, Engine: storepb.Engine_CLICKHOUSE}
	_, err := convertFilterValue(column, "2026-01-31T00:00:00Z")
	require.ErrorContains(t, err, "filter value")
	require.ErrorContains(t, err, "UTC offset")

	value, err := convertFilterValue(column, "2026-01-31T00:00:00.123")
	require.NoError(t, err)
	require.Equal(t, "2026-01-31T00:00:00.123", value)
}

// SQL Server stores datetime, datetime2, date and smalldatetime as server-local
// wall time while datetimeoffset is absolute; the freshness clock must match the
// column's kind or the lag is off by the server's UTC offset.
func TestMSSQLFreshnessUsesTheColumnsClock(t *testing.T) {
	t.Parallel()

	dialect, err := DialectFor(storepb.Engine_MSSQL)
	require.NoError(t, err)
	for _, test := range []struct {
		columnType string
		want       string
	}{
		{columnType: "datetime", want: "GETDATE()"},
		{columnType: "datetime2", want: "GETDATE()"},
		{columnType: "date", want: "GETDATE()"},
		{columnType: "smalldatetime", want: "GETDATE()"},
		{columnType: "datetimeoffset", want: "SYSUTCDATETIME()"},
	} {
		t.Run(test.columnType, func(t *testing.T) {
			t.Parallel()
			lag, err := compileFreshnessLagExpr(dialect, test.columnType, "MAX([created_at])")
			require.NoError(t, err)
			require.Equal(t, "DATEDIFF(SECOND, MAX([created_at]), "+test.want+")", lag)
		})
	}
}
