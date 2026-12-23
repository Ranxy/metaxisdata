//go:build integration

package qualityagent

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The owner send path validates input and resolves an idempotent replay before it
// checks the workspace token limit: a retried message that was already accepted must
// still return its stored row after the limit is spent, and an invalid new message
// must still be an InvalidArgument rather than a budget refusal.
func TestOwnerMessageReplaysBeforeTheMonthlyTokenLimit(t *testing.T) {
	f := newHTTPAgentFixture(t)
	ctx := f.ctx
	lead, err := testEnv.Store.EnsureQualityAgentConversation(ctx, f.workspaceID, f.agent.ID)
	require.NoError(t, err)

	ask, err := testEnv.Store.CreateQualityAgentAsk(ctx, &store.QualityAgentAskMessage{
		WorkspaceID:           f.workspaceID,
		AgentID:               f.agent.ID,
		ConversationSessionID: &lead.ID,
		Kind:                  store.QualityAgentAskKindQuestion,
		MessageSeq:            1,
		Title:                 "Which threshold?",
		Question:              "Which threshold should the check use?",
	})
	require.NoError(t, err)
	askReply, err := testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      lead.ID,
		WorkspaceID:    f.workspaceID,
		Wake:           lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "use 30",
		ReplyTo:        dataquality.AskName(ask),
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "ask:replay-ask-1",
	})
	require.NoError(t, err)
	plainReply, err := testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      lead.ID,
		WorkspaceID:    f.workspaceID,
		Wake:           lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "hello again",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "ask:replay-plain-1",
	})
	require.NoError(t, err)

	// Exhaust the workspace limit and keep the runner off: this test is about the
	// owner send path, not about a model wake.
	current, err := f.settings.GetWorkspaceProfileSetting(ctx,
		withToken(f.adminToken, &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	original := &v1pb.DataQualitySetting{}
	if cloned, ok := proto.Clone(current.Msg.GetDataQuality()).(*v1pb.DataQualitySetting); ok {
		original = cloned
	}
	t.Cleanup(func() {
		_, _ = f.settings.UpdateWorkspaceProfileSetting(context.Background(),
			withToken(testEnv.AdminToken(), &v1pb.UpdateWorkspaceProfileSettingRequest{
				Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: original},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
			}))
	})
	limited := &v1pb.DataQualitySetting{}
	if cloned, ok := proto.Clone(original).(*v1pb.DataQualitySetting); ok {
		limited = cloned
	}
	limited.AgentRunnerEnabled = false
	limited.AgentMonthlyTokenLimit = 1
	_, err = f.settings.UpdateWorkspaceProfileSetting(ctx, withToken(f.adminToken,
		&v1pb.UpdateWorkspaceProfileSettingRequest{
			Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: limited},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
		}))
	require.NoError(t, err)
	_, err = testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:   lead.ID,
		WorkspaceID: f.workspaceID,
		Wake:        lead.WakeCount + 1,
		Role:        storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:      storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:     "prior spend",
		Tokens:      50,
		Audience:    storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
	})
	require.NoError(t, err)

	// Invalid input wins over the spent limit.
	_, err = f.dataQuality.SendQualityAgentMessage(ctx, withToken(f.ownerToken, &v1pb.SendQualityAgentMessageRequest{
		Name:      f.agentName,
		RequestId: "invalid-while-spent",
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "validation must run before the budget check")

	// A fresh message is refused while the limit is spent.
	_, err = f.dataQuality.SendQualityAgentMessage(ctx, withToken(f.ownerToken, &v1pb.SendQualityAgentMessageRequest{
		Name:        f.agentName,
		RequestId:   "fresh-while-spent",
		MessageBody: "hello",
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.ErrorContains(t, err, dataquality.ErrWorkspaceTokenBudgetExhausted.Error())

	// An accepted plain message retried with the same request id replays.
	replayed, err := f.dataQuality.SendQualityAgentMessage(ctx, withToken(f.ownerToken, &v1pb.SendQualityAgentMessageRequest{
		Name:        f.agentName,
		RequestId:   "replay-plain-1",
		MessageBody: "hello again",
	}))
	require.NoError(t, err)
	require.Equal(t, plainReply.Seq, replayed.Msg.GetSeq())
	require.Equal(t, "hello again", replayed.Msg.GetContent())

	// An answered ask retried with the same request id replays instead of being
	// refused by the spent limit.
	replayedAsk, err := f.dataQuality.SendQualityAgentMessage(ctx, withToken(f.ownerToken, &v1pb.SendQualityAgentMessageRequest{
		Name:        f.agentName,
		RequestId:   "replay-ask-1",
		MessageBody: "use 30",
		ReplyTo:     ask.ResourceID,
	}))
	require.NoError(t, err)
	require.Equal(t, askReply.Seq, replayedAsk.Msg.GetSeq())
	require.Equal(t, "use 30", replayedAsk.Msg.GetContent())
}
