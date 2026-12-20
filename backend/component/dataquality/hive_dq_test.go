package dataquality

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// hiveDQTarget is the real shape a Hive target resolves to: the sync records no
// index, primary key or foreign key, so KeyColumns and LocatorColumns are empty
// even though the table has an `id` column. The shared compileTestTarget fixture
// deliberately keeps the generic keyed shape for the dialect goldens, so Hive's
// own sample SQL is pinned here instead.
func hiveDQTarget() ResolvedTarget {
	return ResolvedTarget{
		Target: Target{
			GUID:     "instances/ins1;shop;;orders",
			MetaType: storepb.MetaType_TABLE,
		},
		Engine:             storepb.Engine_HIVE,
		InstanceResourceID: "instances/ins1",
		Database:           "shop",
		Table:              "orders",
		Columns: []ColumnInfo{
			{Name: "id", Type: "int", Kind: ColumnKindNumeric},
			{Name: "email", Type: "string", Kind: ColumnKindString},
			{Name: "amount", Type: "decimal(10,2)", Kind: ColumnKindNumeric},
			{Name: "gross", Type: "decimal(10,2)", Kind: ColumnKindNumeric},
			{Name: "status", Type: "string", Kind: ColumnKindString},
		},
	}
}

// TestHiveFailureSamplesHaveNoKeyColumns pins the failed-row SQL for a Hive
// target resolved from real synced metadata: without a recorded key there is no
// `id` leading the sample, only the columns the check itself reads. A positive
// control shows that the locator is what adds the key, not a missing column.
func TestHiveFailureSamplesHaveNoKeyColumns(t *testing.T) {
	t.Parallel()

	dialect, err := DialectFor(storepb.Engine_HIVE)
	require.NoError(t, err)
	target := hiveDQTarget()
	require.Empty(t, target.KeyColumns)
	require.Empty(t, target.LocatorColumns)

	tests := []struct {
		name        string
		ruleType    storepb.QualityRuleType
		config      *storepb.QualityRuleConfig
		wantColumns []string
	}{
		{
			name:     "null percent",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
			config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
				NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullCount: int64Ptr(0)},
			}},
			wantColumns: []string{"email"},
		},
		{
			name:     "range",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
			config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Range{
				Range: &storepb.RangeConfig{Column: "amount", Min: proto.String("0"), Max: proto.String("100")},
			}},
			wantColumns: []string{"amount"},
		},
		{
			name:     "accepted values",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
			config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_AcceptedValues{
				AcceptedValues: &storepb.AcceptedValuesConfig{Column: "status", Values: []string{"paid"}},
			}},
			wantColumns: []string{"status"},
		},
		{
			name:     "string length",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
			config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_StringLength{
				StringLength: &storepb.StringLengthConfig{Column: "email", MinLen: proto.Int64(3), MaxLen: proto.Int64(64)},
			}},
			wantColumns: []string{"email"},
		},
		{
			name:     "cross column",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN,
			config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_CrossColumn{
				CrossColumn: &storepb.CrossColumnConfig{
					LeftColumn: "amount", RightColumn: "gross",
					Op: storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_GTE,
				},
			}},
			wantColumns: []string{"amount", "gross"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			query, err := CompileFailureRows(CompileInput{
				Dialect: dialect,
				Target:  target,
				Type:    test.ruleType,
				Config:  test.config,
			}, 10)
			require.NoError(t, err)
			require.Equal(t, test.wantColumns, query.Columns)
			require.NotContains(t, query.SQL, "`id`")
			require.NotContains(t, query.SQL, " id ")
			require.Contains(t, query.SQL, "LIMIT 10")
		})
	}

	t.Run("a recorded locator adds the key", func(t *testing.T) {
		t.Parallel()
		withKey := target
		withKey.LocatorColumns = []string{"id"}
		query, err := CompileFailureRows(CompileInput{
			Dialect: dialect,
			Target:  withKey,
			Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
			Config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
				NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullCount: int64Ptr(0)},
			}},
		}, 10)
		require.NoError(t, err)
		require.Equal(t, []string{"id", "email"}, query.Columns)
		require.True(t, strings.HasPrefix(query.SQL, "SELECT `id`, `email` FROM"), query.SQL)
	})
}
