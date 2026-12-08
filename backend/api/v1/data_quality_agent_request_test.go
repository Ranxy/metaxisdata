package v1

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The unspecified status is the "needs me" list: open and forwarded requests, open and
// answered asks. A closed request or a resolved ask stays out unless the caller asks
// for it explicitly.
func TestCoordinationStatusDefaultsAreTheActiveSets(t *testing.T) {
	t.Parallel()

	requests, err := qualityAgentRequestStatuses(v1pb.QualityAgentRequestStatus_QUALITY_AGENT_REQUEST_STATUS_UNSPECIFIED)
	require.NoError(t, err)
	require.ElementsMatch(t, []store.QualityAgentRequestStatus{
		store.QualityAgentRequestStatusOpen, store.QualityAgentRequestStatusForwarded,
	}, requests)

	asks, err := qualityAgentAskStatuses(v1pb.QualityAgentAskStatus_QUALITY_AGENT_ASK_STATUS_UNSPECIFIED)
	require.NoError(t, err)
	require.ElementsMatch(t, []store.QualityAgentAskStatus{
		store.QualityAgentAskStatusOpen, store.QualityAgentAskStatusAnswered,
	}, asks)
}

// An ask read carries its lead conversation and owner answer as resource names, and a
// request read carries its origin subagent and ask link.
func TestConvertCoordinationRowsNamesTheirRelations(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	conversation := int64(4)
	origin := int64(5)
	answeredBy := int32(7)
	askID := int64(9)
	ask := convertQualityAgentAskToV1("ws", "agent1", &store.QualityAgentAskMessage{
		ResourceID:            "a1",
		AgentID:               3,
		Kind:                  store.QualityAgentAskKindApproval,
		Status:                store.QualityAgentAskStatusAnswered,
		Title:                 "Drafts need a decision",
		Question:              "Approve?",
		ConversationSessionID: &conversation,
		MessageSeq:            11,
		AnswerMessageSeq:      12,
		TargetGUID:            "inst;db;;audit",
		TargetType:            storepb.MetaType_TABLE,
		AnsweredBy:            &answeredBy,
		AnsweredAt:            &now,
		CreatedAt:             now,
		UpdatedAt:             now,
	}, map[int64]string{conversation: "lead4"}, []*store.QualityAgentRequestMessage{
		{TargetGUID: "inst;db;;orders", TargetType: storepb.MetaType_TABLE, CaseResourceID: "c1"},
		{TargetGUID: "inst;db;;orders", TargetType: storepb.MetaType_TABLE, CaseResourceID: "c1"},
		{TargetGUID: "inst;db;;users", TargetType: storepb.MetaType_TABLE, CaseResourceID: "c2"},
	}, []*v1pb.QualityAgentCheckRef{{
		Number: 3501,
		Title:  "performed_at must be recent and not in the future",
		Rule:   "workspaces/ws/qualityRules/r460",
	}})
	require.Equal(t, "workspaces/ws/qualityAgentAsks/a1", ask.GetName())
	require.Equal(t, "workspaces/ws/qualityAgents/agent1", ask.GetAgent())
	require.Equal(t, "workspaces/ws/qualityAgentSessions/lead4", ask.GetConversation())
	require.Equal(t, "users/7", ask.GetAnsweredBy())
	require.Equal(t, now.Unix(), ask.GetAnswerTime().AsTime().Unix())
	require.Equal(t, int64(11), ask.GetMessageSeq())
	require.Equal(t, int64(12), ask.GetAnswerMessageSeq())
	require.EqualValues(t, 3, ask.GetRequestCount())
	require.Len(t, ask.GetTargets(), 3, "the ask's own target is added before the requests")
	require.Equal(t, "audit", ask.GetTargets()[0].GetPath().GetObject())
	require.Equal(t, "orders", ask.GetTargets()[1].GetPath().GetObject())
	require.Len(t, ask.GetCheckRefs(), 1, "the checks the ask's requests name travel with it")
	require.EqualValues(t, 3501, ask.GetCheckRefs()[0].GetNumber())
	require.Equal(t, "workspaces/ws/qualityRules/r460", ask.GetCheckRefs()[0].GetRule())

	request := convertQualityAgentRequestToV1("ws", "agent1", &store.QualityAgentRequestMessage{
		ResourceID:      "r1",
		AgentID:         3,
		OriginSessionID: &origin,
		TargetGUID:      "inst;db;;orders",
		TargetType:      storepb.MetaType_TABLE,
		Kind:            store.QualityAgentRequestKindProposal,
		Status:          store.QualityAgentRequestStatusForwarded,
		Title:           "A change needs approval",
		Question:        "range.min = 1?",
		CaseResourceID:  "c1",
		AskID:           &askID,
		CreatedAt:       now,
		UpdatedAt:       now,
	}, map[int64]string{origin: "sub5"}, map[int64]string{askID: "a1"})
	require.Equal(t, "workspaces/ws/qualityAgentRequests/r1", request.GetName())
	require.Equal(t, "workspaces/ws/qualityAgentSessions/sub5", request.GetOriginSession())
	require.Equal(t, "workspaces/ws/qualityAgentAsks/a1", request.GetAsk())
	require.Equal(t, "workspaces/ws/qualityAgentCases/c1", request.GetCase())
	require.Equal(t, "orders", request.GetTarget().GetPath().GetObject())
	require.Equal(t, v1pb.QualityAgentRequestKind_QUALITY_AGENT_REQUEST_KIND_PROPOSAL, request.GetKind())
	require.Equal(t, v1pb.QualityAgentRequestStatus_QUALITY_AGENT_REQUEST_STATUS_FORWARDED, request.GetStatus())
	require.Equal(t, timestamppb.New(now).AsTime(), request.GetCreateTime().AsTime())
}

// An ask names the checks its requests are about. The mapping is a two-hop join the page cannot see:
// a repeated request for one work item is one check, a request with no work item names none, and a
// case that has since gone resolves to nothing. Each must land where it belongs, or a question
// silently loses or duplicates the check it is asking about.
func TestQualityAgentAskedRuleIDsFollowsTheRequestChain(t *testing.T) {
	t.Parallel()

	first, second := int64(11), int64(12)
	asks := []*store.QualityAgentAskMessage{{ID: first}, {ID: second}}
	coverage := map[int64][]*store.QualityAgentRequestMessage{
		first: {
			{CaseResourceID: "c1"},
			{CaseResourceID: "c1"},
			{CaseResourceID: "c-gone"},
			{CaseResourceID: ""},
			{CaseResourceID: "c2"},
		},
		second: {{CaseResourceID: "c2"}},
	}
	require.Equal(t, map[int64][]int64{
		first:  {460, 453},
		second: {453},
	}, qualityAgentAskedRuleIDs(asks, coverage, map[string]int64{"c1": 460, "c2": 453}))
}
