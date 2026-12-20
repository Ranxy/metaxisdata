package v1

import (
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// The plan hash is part of the approval dedupe key, so it must not depend on
// the per-binary protojson seed. This golden value is the SHA-256 of the
// deterministic wire encoding of one frozen plan.
func TestQualityAgentActionPlanHashIsIndependentOfBuildSeed(t *testing.T) {
	t.Parallel()

	plan := &storepb.QualityAgentActionPlan{
		Target:                 "inst;db;;orders",
		TargetType:             int32(storepb.MetaType_TABLE),
		Case:                   "workspaces/ws/qualityAgentCases/c1",
		CaseDisplay:            "Case one",
		Check:                  "workspaces/ws/qualityRules/r1",
		CheckNumber:            7,
		CheckTitle:             "Row count",
		DraftIds:               []string{"workspaces/ws/qualitySuggestions/d1", "workspaces/ws/qualitySuggestions/d2"},
		ExpectedRuleRevision:   3,
		ExpectedTargetMetaHash: "abc",
		ExpectedPinnedFields:   []string{"a", "b"},
		ExpectedParticipation:  "REPAIR",
		ControlAction:          "PAUSE",
		Summary:                "Do it",
		Impact:                 "Impact",
		Risk:                   "Risk",
	}
	got, err := qualityAgentActionPlanHash(plan)
	require.NoError(t, err)
	require.Equal(t, "5c909897f79b4eebb44df79f4da6bcb07b5230e10bf7ea5029d845187e62a8fe", got)
}

func TestMapActionExecutionErrorUsesPartialApplyWordingForStale(t *testing.T) {
	t.Parallel()

	service := &DataQualityService{}
	outcome, err := service.mapActionExecutionError(
		connect.NewError(connect.CodeAborted, errors.New("the case changed before it could be escalated")), "control")
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE, outcome.Status)
	require.Contains(t, outcome.RoomContent, "Not applied, or applied but not confirmed after a retry")
}
