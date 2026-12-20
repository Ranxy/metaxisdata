//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	apiv1 "github.com/Ranxy/metaxisdata/backend/api/v1"
	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// A crashed executor leaves the approval EXECUTING; the lease expires and a
// later claim re-runs it. An approval nobody decides expires on the sweep.
func TestQualityAgentActionApprovalLeaseRecoveryAndExpiry(t *testing.T) {
	ctx := context.Background()
	f := newGroupFixture(t)
	agentID := f.agent.agent.ID
	workspaceID := f.agent.env.workspaceID
	policy := storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_COLLABORATE
	_, err := testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentID, f.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{Policy: &policy})
	require.NoError(t, err)
	sequence := fixtureSequence.Add(1)
	instance := fmt.Sprintf("it-approval-recovery-%d", sequence)
	database := fmt.Sprintf("db_%d", sequence)
	targetGUID := fmt.Sprintf("%s;%s;;items", instance, database)
	require.NoError(t, testEnv.Store.ReplaceQualityAgentDatabases(ctx, agentID, []string{common.FormatDatabase(instance, database)}))
	member := newIntegrationMember(t, "recovery-member", "Recovery Member")
	memberID := int32(member.ID)

	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	createDraft := func(target string) *store.QualitySuggestionMessage {
		draft, created, draftErr := testEnv.Store.QueueQualitySuggestion(ctx, &store.QualitySuggestionMessage{
			ResourceID: fmt.Sprintf("itrecoverydraft%d", fixtureSequence.Add(1)),
			Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
			Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_RECOMMENDATION,
			AgentID:    &agentID,
			TargetGUID: target,
			TargetType: storepb.MetaType_TABLE,
			Payload: &storepb.QualitySuggestionPayload{Payload: &storepb.QualitySuggestionPayload_Rule{
				Rule: &storepb.QualityRuleDraftConfig{
					Config:   &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{RowCount: &storepb.RowCountConfig{}}},
					Severity: storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
					Title:    "Recovery draft",
				},
			}},
			Signature: fmt.Sprintf("it-recovery-signature-%d", fixtureSequence.Add(1)),
			Status:    storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		})
		require.NoError(t, draftErr)
		require.True(t, created)
		return draft
	}
	request := func(target string) *store.QualityAgentActionApprovalMessage {
		message, messageErr := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, roomMessageInput(
			f.conversation.ID, workspaceID, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
			&memberID, fmt.Sprintf("om_it_recovery_req_%d", fixtureSequence.Add(1)), "Please adopt the draft.", false, nil))
		require.NoError(t, messageErr)
		result, requestErr := service.RequestQualityAgentActionApproval(ctx, dataquality.AgentActionApprovalRequest{
			AgentID:              agentID,
			ConversationID:       f.conversation.ID,
			RequestRoomMessageID: message.ID,
			Action:               storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_ADOPT_PENDING_DRAFTS,
			Target:               target,
		})
		require.NoError(t, requestErr)
		approval, getErr := testEnv.Store.GetQualityAgentActionApproval(ctx, agentID, result.ApprovalResourceID)
		require.NoError(t, getErr)
		return approval
	}

	// The first approval is frozen, approved and claimed, then its executor
	// disappears; after the lease a second claim picks it up.
	createDraft(targetGUID)
	approval := request(targetGUID)
	decided, changed, err := testEnv.Store.DecideQualityAgentActionApproval(ctx, &store.DecideQualityAgentActionApprovalInput{
		AgentID: agentID, ResourceID: approval.ResourceID, Approve: true,
		DecidedBy: int32(f.owner.ID), ExpectedRevision: approval.Revision, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.True(t, changed)
	claimed, err := testEnv.Store.ClaimQualityAgentActionApprovals(ctx, time.Now().UTC(), 20, 10*time.Minute)
	require.NoError(t, err)
	var claimedRow *store.QualityAgentActionApprovalMessage
	for _, row := range claimed {
		if row.ID == decided.ID {
			claimedRow = row
		}
	}
	require.NotNil(t, claimedRow)
	require.Equal(t, int32(1), claimedRow.Attempts)
	// Simulate a crash before completion: the row stays EXECUTING with an old lease.
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		UPDATE quality_agent_action_approval SET execution_started_at = $2 WHERE id = $1 RETURNING id`,
		claimedRow.ID, time.Now().UTC().Add(-30*time.Minute)).Scan(&claimedRow.ID))
	reclaimed, err := testEnv.Store.ClaimQualityAgentActionApprovals(ctx, time.Now().UTC(), 20, 10*time.Minute)
	require.NoError(t, err)
	var second *store.QualityAgentActionApprovalMessage
	for _, row := range reclaimed {
		if row.ID == claimedRow.ID {
			second = row
		}
	}
	require.NotNil(t, second, "a stale EXECUTING row is reclaimed")
	require.Equal(t, int32(2), second.Attempts)

	// A second approval that nobody decides expires on the sweep.
	secondDraft := createDraft(targetGUID)
	secondApproval := request(targetGUID)
	require.NotEqual(t, approval.ResourceID, secondApproval.ResourceID, "a different frozen draft set is a different plan")
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		UPDATE quality_agent_action_approval SET expires_at = $2 WHERE id = $1 RETURNING id`,
		secondApproval.ID, time.Now().UTC().Add(-time.Minute)).Scan(&secondApproval.ID))
	expired, err := testEnv.Store.ExpireQualityAgentActionApprovals(ctx, time.Now().UTC(), 100)
	require.NoError(t, err)
	found := false
	for _, row := range expired {
		if row.ID == secondApproval.ID {
			found = true
			require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXPIRED, row.Status)
			require.Equal(t, "expired", row.StatusReason)
		}
	}
	require.True(t, found, "the undecided approval expired")
	_ = secondDraft
}
