package v1

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// Repeats and blank entries must not inflate a gate call: every extra target costs a
// permission check, a registry read and a place in the answer.
func TestQualityGateTargetGUIDsTrimsAndDeduplicates(t *testing.T) {
	t.Parallel()

	guids := qualityGateTargetGUIDs([]string{
		" instance_1;shop;public;orders ", "", "instance_1;shop;public;orders",
		" instance_1;shop;public;customers ", "  ",
	})

	require.Equal(t, []string{
		"instance_1;shop;public;orders",
		"instance_1;shop;public;customers",
	}, guids, "the caller's order is kept and nothing is repeated")
	require.Empty(t, qualityGateTargetGUIDs(nil))
}

func TestConvertQualityGateVerdict(t *testing.T) {
	t.Parallel()

	cases := map[dataquality.GateVerdict]v1pb.QualityGateVerdict{
		dataquality.GateVerdictPassed:    v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_PASSED,
		dataquality.GateVerdictBlocked:   v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED,
		dataquality.GateVerdictUndecided: v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED,
	}
	for verdict, want := range cases {
		require.Equal(t, want, convertQualityGateVerdict(verdict))
	}
}

// The evidence is what an operator reads in a failing pipeline log, so the execution
// fields have to survive the conversion instead of collapsing to zero values.
func TestConvertQualityGateCheckCarriesTheEvidence(t *testing.T) {
	t.Parallel()

	finishedAt := time.Date(2026, time.December, 11, 2, 0, 0, 0, time.UTC)
	rule := &store.QualityRuleMessage{
		ResourceID:  "7",
		Title:       "orders must not be empty",
		TargetGUID:  "instance_1;shop;public;orders",
		TargetType:  storepb.MetaType_TABLE,
		Severity:    storepb.QualitySeverity_QUALITY_SEVERITY_CRITICAL,
		Enforcement: storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK,
	}

	converted := convertQualityGateCheck("default", dataquality.GateCheck{
		Rule:      rule,
		Execution: &store.QualityExecutionMessage{Status: storepb.QualityStatus_QUALITY_STATUS_FAIL, FinishedAt: finishedAt},
		Outcome:   dataquality.GateCheckFail,
		Stale:     true,
	})
	require.Equal(t, "workspaces/default/qualityRules/7", converted.GetRule())
	require.Equal(t, "orders must not be empty", converted.GetTitle())
	require.Equal(t, v1pb.MetaType_TABLE, converted.GetMetaType())
	require.Equal(t, v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL, converted.GetSeverity())
	require.Equal(t, v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_FAIL, converted.GetOutcome())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, converted.GetStatus())
	require.True(t, converted.GetStale())
	require.True(t, converted.GetFinishTime().AsTime().Equal(finishedAt))

	// A check that never completed a run reports no status and no time, rather than
	// a zero timestamp a caller would have to special-case.
	timeless := convertQualityGateCheck("default", dataquality.GateCheck{
		Rule:    rule,
		Outcome: dataquality.GateCheckUndecided,
		Paused:  true,
	})
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_UNSPECIFIED, timeless.GetStatus())
	require.Nil(t, timeless.GetFinishTime())
	require.True(t, timeless.GetPaused())
	require.Equal(t, v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED, timeless.GetOutcome())
}

// An execution written before FinishedAt existed still has to report when it ran.
func TestConvertQualityGateCheckFallsBackToTheStartTime(t *testing.T) {
	t.Parallel()

	startedAt := time.Date(2026, time.December, 10, 2, 0, 0, 0, time.UTC)
	converted := convertQualityGateCheck("default", dataquality.GateCheck{
		Rule:      &store.QualityRuleMessage{ResourceID: "7"},
		Execution: &store.QualityExecutionMessage{Status: storepb.QualityStatus_QUALITY_STATUS_PASS, StartedAt: startedAt},
		Outcome:   dataquality.GateCheckPass,
	})

	require.NotNil(t, converted.GetFinishTime())
	require.True(t, converted.GetFinishTime().AsTime().Equal(startedAt))
	require.True(t, converted.GetFinishTime().AsTime().Equal(timestamppb.New(startedAt).AsTime()))
}
