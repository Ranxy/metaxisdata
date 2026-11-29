//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	apiv1 "github.com/Ranxy/metaxisdata/backend/api/v1"
	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/common/resource"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// denyingAuthorizer refuses every target permission. A service path that skips the
// scope check would withdraw a draft the real authorizer would not let it touch.
type denyingAuthorizer struct{}

func (denyingAuthorizer) Check(context.Context, *store.UserMessage, permission.Permission, resource.Ref) (bool, error) {
	return false, nil
}

func (denyingAuthorizer) Scopes(context.Context, *store.UserMessage, permission.Permission) (resource.ScopeSet, error) {
	return resource.ScopeSet{}, nil
}

// The service is where ownership, resource-name normalization and the approval-ask
// drain meet; the store test proves the CAS, but not that the caller runs it and closes
// the card afterwards.
func TestWithdrawAgentDraftClosesTheApprovalAsk(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	sequence := fixtureSequence.Add(1)
	first := queueDraft(t, f, fmt.Sprintf("itsvc%d-a", sequence), "id")
	second := queueDraft(t, f, fmt.Sprintf("itsvc%d-b", sequence), "email")
	ask := seedProposalAsk(t, f)
	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)

	// The workspace-qualified name the UI uses is accepted, not only the
	// qualitySuggestions/<id> the drafting tool returns.
	result, err := service.WithdrawAgentDraft(f.ctx, int32(f.agent.PrincipalID),
		"workspaces/"+f.env.workspaceID+"/qualitySuggestions/"+first.ResourceID,
		"the primary key already makes this unique")
	require.NoError(t, err)
	require.Equal(t, "WITHDRAWN", result.State)
	require.Equal(t, "the primary key already makes this unique", result.Reason)
	stored, err := testEnv.Store.GetQualitySuggestion(f.ctx, &store.FindQualitySuggestionMessage{
		ResourceID: &first.ResourceID,
	})
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_WITHDRAWN, stored.Status)
	require.Nil(t, stored.DecidedBy)

	// One draft remains, so the approval card stays open.
	stillOpen, err := testEnv.Store.GetQualityAgentAskByResourceID(f.ctx, ask.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusOpen, stillOpen.Status)

	// Retrying the same withdrawal is an idempotent success: a model may retry after a
	// transport error and must not be told the draft is undecided or refused.
	again, err := service.WithdrawAgentDraft(f.ctx, int32(f.agent.PrincipalID),
		first.ResourceID, "the primary key already makes this unique")
	require.NoError(t, err)
	require.Equal(t, "WITHDRAWN", again.State)
	require.Equal(t, "the primary key already makes this unique", again.Reason)

	// The last withdrawal drains the target's approval ask.
	_, err = service.WithdrawAgentDraft(f.ctx, int32(f.agent.PrincipalID),
		second.ResourceID, "the ETL empties this table nightly")
	require.NoError(t, err)
	drained, err := testEnv.Store.GetQualityAgentAskByResourceID(f.ctx, ask.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusResolved, drained.Status)
	open, err := testEnv.Store.ListQualityAgentAsks(f.ctx, f.agent.ID,
		[]store.QualityAgentAskStatus{store.QualityAgentAskStatusOpen}, 10)
	require.NoError(t, err)
	require.Empty(t, open, "the owner's to-do list no longer carries the target")

	// A decided draft is a failed precondition, and a withdrawn one the agent may not
	// reach was never its proposal to begin with.
	third := queueDraft(t, f, fmt.Sprintf("itsvc%d-c", sequence), "created_at")
	_, err = testEnv.Store.DecideQualitySuggestion(f.ctx, third.ResourceID,
		storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED, 1, "noise", time.Now().UTC())
	require.NoError(t, err)
	_, err = service.WithdrawAgentDraft(f.ctx, int32(f.agent.PrincipalID), third.ResourceID, "too late")
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

// The delegation check is part of the withdrawal, not an accident of the store query:
// a denial must leave the draft pending so the person still sees it.
func TestWithdrawAgentDraftRequiresTheTargetDelegation(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	draft := queueDraft(t, f, fmt.Sprintf("itscope%d", fixtureSequence.Add(1)), "id")
	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	service.SetAuthorizer(denyingAuthorizer{})

	_, err := service.WithdrawAgentDraft(f.ctx, int32(f.agent.PrincipalID), draft.ResourceID,
		"the target is emptied by the ETL")
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	stored, err := testEnv.Store.GetQualitySuggestion(f.ctx, &store.FindQualitySuggestionMessage{
		ResourceID: &draft.ResourceID,
	})
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, stored.Status)
}

// The agent draft list is the review queue narrowed to one proposing agent: it must
// not leak another agent's drafts, a person's suggestion or a label proposal, and the
// status/target filters and paging must return exactly what the page asked for.
func TestListQualityAgentDraftsIsScopedToTheAgent(t *testing.T) {
	t.Parallel()

	owner := newDraftAgent(t)
	other := newDraftAgent(t)
	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	draftName := func(draft *store.QualitySuggestionMessage) string {
		return common.FormatWorkspace(owner.env.workspaceID) + "/qualitySuggestions/" + draft.ResourceID
	}
	ownerName := common.FormatWorkspace(owner.env.workspaceID) + "/qualityAgents/" + owner.agent.ResourceID
	list := func(request *v1pb.ListQualityAgentDraftsRequest) []string {
		t.Helper()
		response, err := service.ListQualityAgentDrafts(owner.ctx, connect.NewRequest(request))
		require.NoError(t, err)
		names := make([]string, 0, len(response.Msg.GetQualitySuggestions()))
		for _, draft := range response.Msg.GetQualitySuggestions() {
			names = append(names, draft.GetName())
		}
		return names
	}

	first := queueDraft(t, owner, fmt.Sprintf("itlist%d-a", fixtureSequence.Add(1)), "id")
	second := queueDraft(t, owner, fmt.Sprintf("itlist%d-b", fixtureSequence.Add(1)), "email")
	outside := queueDraftOn(t, owner, fmt.Sprintf("itlist%d-outside", fixtureSequence.Add(1)),
		"created_at", "another-instance;another_db;;users")
	foreign := queueDraft(t, other, fmt.Sprintf("itlist%d-c", fixtureSequence.Add(1)), "created_at")

	// A person's proposal and a label proposal are not the agent's check drafts: the
	// first has no agent, the second is another kind.
	human, _, err := testEnv.Store.QueueQualitySuggestion(owner.ctx, &store.QualitySuggestionMessage{
		ResourceID: fmt.Sprintf("itlist%d-human", fixtureSequence.Add(1)),
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
		TargetGUID: owner.targetGUID,
		TargetType: storepb.MetaType_TABLE,
		Signature:  "itlist-human-signature",
		Payload: &storepb.QualitySuggestionPayload{Payload: &storepb.QualitySuggestionPayload_Rule{
			Rule: &storepb.QualityRuleDraftConfig{
				Title: "human proposal",
				Config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{
					RowCount: &storepb.RowCountConfig{},
				}},
			},
		}},
		Status: storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
	})
	require.NoError(t, err)
	label, _, err := testEnv.Store.QueueQualitySuggestion(owner.ctx, &store.QualitySuggestionMessage{
		ResourceID: fmt.Sprintf("itlist%d-label", fixtureSequence.Add(1)),
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_LABEL,
		Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
		AgentID:    &owner.agent.ID,
		TargetGUID: owner.targetGUID,
		TargetType: storepb.MetaType_TABLE,
		Signature:  "label|id",
		Payload: &storepb.QualitySuggestionPayload{Payload: &storepb.QualitySuggestionPayload_Label{
			Label: &storepb.SemanticLabelSuggestion{
				Column:     "id",
				Label:      storepb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_ID,
				Confidence: 0.9,
			},
		}},
		Status: storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
	})
	require.NoError(t, err)

	// Newest first, and the target that left the agent's database scope is still the
	// agent's draft: the page lists it so the owner can see why an approval skips it.
	require.Equal(t,
		[]string{draftName(outside), draftName(second), draftName(first)},
		list(&v1pb.ListQualityAgentDraftsRequest{Parent: ownerName}),
		"the agent's own check drafts, newest first")
	require.NotContains(t, list(&v1pb.ListQualityAgentDraftsRequest{Parent: ownerName}),
		draftName(foreign), "another agent's draft is not this agent's")

	// The status filter is the same stored state the review queue reads, so a decided
	// draft moves out of the pending page and into the history one.
	_, err = testEnv.Store.DecideQualitySuggestion(owner.ctx, second.ResourceID,
		storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED, 1, "noise", time.Now().UTC())
	require.NoError(t, err)
	require.ElementsMatch(t,
		[]string{draftName(first), draftName(outside)},
		list(&v1pb.ListQualityAgentDraftsRequest{
			Parent: ownerName,
			Status: v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		}))
	require.ElementsMatch(t,
		[]string{draftName(second)},
		list(&v1pb.ListQualityAgentDraftsRequest{
			Parent: ownerName,
			Status: v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED,
		}))

	// The target filter narrows to one subagent's drafts; a target the agent never
	// proposed for is an empty page, not an error.
	require.ElementsMatch(t,
		[]string{draftName(first), draftName(second)},
		list(&v1pb.ListQualityAgentDraftsRequest{Parent: ownerName, TargetGuid: owner.targetGUID}))
	require.Empty(t, list(&v1pb.ListQualityAgentDraftsRequest{Parent: ownerName, TargetGuid: other.targetGUID}))

	// The probe row behind next_page_token must page the list without losing a row.
	firstPage, err := service.ListQualityAgentDrafts(owner.ctx, connect.NewRequest(&v1pb.ListQualityAgentDraftsRequest{
		Parent: ownerName, PageSize: 2,
	}))
	require.NoError(t, err)
	require.Len(t, firstPage.Msg.GetQualitySuggestions(), 2)
	require.NotEmpty(t, firstPage.Msg.GetNextPageToken())
	secondPage, err := service.ListQualityAgentDrafts(owner.ctx, connect.NewRequest(&v1pb.ListQualityAgentDraftsRequest{
		Parent: ownerName, PageSize: 2, PageToken: firstPage.Msg.GetNextPageToken(),
	}))
	require.NoError(t, err)
	require.Len(t, secondPage.Msg.GetQualitySuggestions(), 1)
	require.Empty(t, secondPage.Msg.GetNextPageToken())
	var paged []string
	for _, draft := range firstPage.Msg.GetQualitySuggestions() {
		paged = append(paged, draft.GetName())
	}
	for _, draft := range secondPage.Msg.GetQualitySuggestions() {
		paged = append(paged, draft.GetName())
	}
	require.ElementsMatch(t, []string{draftName(outside), draftName(second), draftName(first)}, paged)

	// A person's proposal and a label proposal stay out of every page.
	all := list(&v1pb.ListQualityAgentDraftsRequest{
		Parent: ownerName,
		Status: v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_UNSPECIFIED,
	})
	require.NotContains(t, all, draftName(human))
	require.NotContains(t, all, draftName(label))

	_, err = service.ListQualityAgentDrafts(owner.ctx, connect.NewRequest(&v1pb.ListQualityAgentDraftsRequest{
		Parent: ownerName, Status: v1pb.QualitySuggestionStatus(99),
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// A named approval is scoped to the agent the request names: naming another agent's
// draft is a bad request refused before anything is written, not a quiet skip.
func TestNamedAgentDraftApprovalRefusesAnotherAgentsDraft(t *testing.T) {
	t.Parallel()

	owner := newDraftAgent(t)
	other := newDraftAgent(t)
	own := queueDraft(t, owner, fmt.Sprintf("itnamed%d-own", fixtureSequence.Add(1)), "id")
	foreign := queueDraft(t, other, fmt.Sprintf("itnamed%d", fixtureSequence.Add(1)), "id")
	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	agentName := common.FormatWorkspace(owner.env.workspaceID) + "/qualityAgents/" + owner.agent.ResourceID
	// The request mixes an own pending draft with another agent's: validation must
	// happen before any write, or the own draft would be adopted before the refusal.
	_, err := service.AdoptQualityAgentPendingSuggestions(owner.ctx,
		connect.NewRequest(&v1pb.AdoptQualityAgentPendingSuggestionsRequest{
			Name: agentName,
			Drafts: []string{
				common.FormatWorkspace(owner.env.workspaceID) + "/qualitySuggestions/" + own.ResourceID,
				common.FormatWorkspace(other.env.workspaceID) + "/qualitySuggestions/" + foreign.ResourceID,
			},
		}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	for _, id := range []string{own.ResourceID, foreign.ResourceID} {
		stored, err := testEnv.Store.GetQualitySuggestion(owner.ctx,
			&store.FindQualitySuggestionMessage{ResourceID: &id})
		require.NoError(t, err)
		require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, stored.Status,
			"the refused request writes nothing")
	}
}
