package v1

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// "Running" is derived from the lease, not from the durable state: a live lease wins
// over an enabled state and a stale one does not claim to be running.
func TestConvertQualityAgentSessionDerivesRunningFromTheLease(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	lease := now.Add(time.Minute)
	message := convertQualityAgentSessionToV1("ws", &store.QualityAgentSessionMessage{
		ResourceID:       "s1",
		TargetGUID:       "target",
		State:            storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED,
		AgentPrincipalID: 7,
		LeaseUntil:       &lease,
		NextWakeAt:       &lease,
		CreatedAt:        now.Add(-time.Hour),
		UpdatedAt:        now,
	}, now)
	require.True(t, message.GetRunning())
	require.Equal(t, "workspaces/ws/qualityAgentSessions/s1", message.GetName())
	require.Equal(t, "users/7", message.GetAgent())
	require.Equal(t, int64(60), message.GetLeaseExpireTime().AsTime().Unix()-now.Unix())

	stale := now.Add(-time.Minute)
	message = convertQualityAgentSessionToV1("ws", &store.QualityAgentSessionMessage{
		ResourceID: "s1",
		State:      storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED,
		LeaseUntil: &stale,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, now)
	require.False(t, message.GetRunning())
}

// A session renders the target's display path, not the escaped GUID: the session
// table stores the target identity only, so the path is rebuilt from the GUID whose
// segments are the target's instance, database, schema, object and column.
func TestConvertQualityAgentSessionRebuildsTheTargetPath(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	table := convertQualityAgentSessionToV1("ws", &store.QualityAgentSessionMessage{
		ResourceID: "s1",
		TargetGUID: common.BuildMetaGUID("inst", "sales", "public", "orders"),
		TargetType: storepb.MetaType_TABLE,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, now)
	require.Equal(t, "inst", table.GetTarget().GetPath().GetInstance())
	require.Equal(t, "sales", table.GetTarget().GetPath().GetDatabase())
	require.Equal(t, "public", table.GetTarget().GetPath().GetSchema())
	require.Equal(t, "orders", table.GetTarget().GetPath().GetObject())

	// A name containing the GUID separator comes back whole.
	escaped := convertQualityAgentSessionToV1("ws", &store.QualityAgentSessionMessage{
		ResourceID: "s1",
		TargetGUID: common.BuildMetaGUID("inst", "sales", "public", "we;ird"),
		TargetType: storepb.MetaType_TABLE,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, now)
	require.Equal(t, "we;ird", escaped.GetTarget().GetPath().GetObject())

	column := convertQualityAgentSessionToV1("ws", &store.QualityAgentSessionMessage{
		ResourceID: "s2",
		TargetGUID: common.BuildMetaGUID("inst", "sales", "public", "orders", "email"),
		TargetType: storepb.MetaType_COLUMN,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, now)
	require.Equal(t, "email", column.GetTarget().GetPath().GetColumn())

	// A database-level target has no object segment; the path stops at the database.
	database := convertQualityAgentSessionToV1("ws", &store.QualityAgentSessionMessage{
		ResourceID: "s3",
		TargetGUID: common.BuildMetaGUID("inst", "sales"),
		TargetType: storepb.MetaType_DATABASE,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, now)
	require.Equal(t, "sales", database.GetTarget().GetPath().GetDatabase())
	require.Empty(t, database.GetTarget().GetPath().GetObject())
}

// The run-state rail reads the engine's sample: used tokens, the window and compaction
// point it was measured against, and where the measurement came from.
func TestConvertQualityAgentSessionRendersTheContextUsage(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	measured := now.Add(-time.Minute)
	message := convertQualityAgentSessionToV1("ws", &store.QualityAgentSessionMessage{
		ResourceID: "s1",
		CreatedAt:  now,
		UpdatedAt:  now,
		ContextUsage: &storepb.QualityAgentSessionContextUsage{
			UsedTokens:              1200,
			ContextWindow:           64000,
			MaxOutputTokens:         8192,
			CompactionTriggerTokens: 48000,
			Model:                   "m",
			Wake:                    3,
			Turn:                    2,
			MeasuredAt:              timestamppb.New(measured),
			Estimated:               false,
		},
	}, now)
	usage := message.GetContextUsage()
	require.Equal(t, int32(1200), usage.GetUsedTokens())
	require.Equal(t, int32(64000), usage.GetContextWindow())
	require.Equal(t, int32(8192), usage.GetMaxOutputTokens())
	require.Equal(t, int32(48000), usage.GetCompactionTriggerTokens())
	require.Equal(t, "m", usage.GetModel())
	require.Equal(t, int32(3), usage.GetWake())
	require.Equal(t, int32(2), usage.GetTurn())
	require.Equal(t, measured.Unix(), usage.GetMeasuredAt().AsTime().Unix())
	require.False(t, usage.GetEstimated())
}

// An empty JSONB sample is "not measured yet", not a zero-token reading.
func TestConvertQualityAgentSessionOmitsAnEmptyContextUsage(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	message := convertQualityAgentSessionToV1("ws", &store.QualityAgentSessionMessage{
		ResourceID:   "s1",
		CreatedAt:    now,
		UpdatedAt:    now,
		ContextUsage: &storepb.QualityAgentSessionContextUsage{},
	}, now)
	require.Nil(t, message.GetContextUsage())
}

// A transcript entry renders its tool calls and keeps the tool call identity the model
// will see again on the next wake.
func TestConvertQualityAgentMessageRendersTheToolCalls(t *testing.T) {
	t.Parallel()

	created := time.Unix(10_000, 0).UTC()
	message := convertQualityAgentMessageToV1("ws", "s1", &store.QualityAgentTranscriptMessage{
		Seq:       7,
		Wake:      2,
		Turn:      1,
		Role:      storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:    storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:   "looking",
		Reasoning: "checking the plan",
		Reference: "qualityExecutions/123",
		ToolCalls: &storepb.QualityToolCallList{ToolCalls: []*storepb.QualityToolCall{
			{Id: "call_1", Name: "get_target_summary", Arguments: "{}"},
		}},
		CreatedAt: created,
	})
	require.Equal(t, "workspaces/ws/qualityAgentSessions/s1/messages/7", message.GetName())
	require.Len(t, message.GetToolCalls(), 1)
	require.Equal(t, "get_target_summary", message.GetToolCalls()[0].GetName())
	require.Equal(t, "qualityExecutions/123", message.GetReference())
	require.Equal(t, "checking the plan", message.GetReasoning())
	require.Equal(t, int64(7), message.GetSeq())
}

// The session read exposes the agent tree: a subagent carries its lead's resource name
// and its model-facing name, and the lead carries neither.
func TestConvertQualityAgentSessionExposesTheAgentTree(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	parentID := int64(9)
	subagent := convertQualityAgentSessionToV1("ws", &store.QualityAgentSessionMessage{
		ResourceID:      "s1",
		Role:            storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT,
		ParentSessionID: &parentID,
		SubagentName:    "orders",
		CreatedAt:       now,
		UpdatedAt:       now,
	}, now, map[int64]string{parentID: "lead1"})
	require.Equal(t, v1pb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT, subagent.GetRole())
	require.Equal(t, "workspaces/ws/qualityAgentSessions/lead1", subagent.GetParent())
	require.Equal(t, "orders", subagent.GetSubagentName())

	lead := convertQualityAgentSessionToV1("ws", &store.QualityAgentSessionMessage{
		ResourceID:   "lead1",
		Role:         storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD,
		SubagentName: "ignored",
		CreatedAt:    now,
		UpdatedAt:    now,
	}, now)
	require.Equal(t, v1pb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD, lead.GetRole())
	require.Empty(t, lead.GetParent())
	require.Empty(t, lead.GetSubagentName())
}

// A transcript entry exposes who wrote it and to whom: the sender's resource name,
// its display name, the intent, the audience and the ask/request it answers.
func TestConvertQualityAgentMessageExposesSenderIntentAndAudience(t *testing.T) {
	t.Parallel()

	senderID := int64(5)
	message := convertQualityAgentMessageToV1("ws", "s1", &store.QualityAgentTranscriptMessage{
		Seq:             8,
		Role:            storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:          storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
		Content:         "orders is done",
		SenderSessionID: &senderID,
		SenderName:      "orders",
		Intent:          storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT,
		Audience:        storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
		ReplyTo:         "qualityAgentRequests/r1",
		CreatedAt:       time.Unix(10_000, 0).UTC(),
	}, map[int64]string{senderID: "sub5"})
	require.Equal(t, "workspaces/ws/qualityAgentSessions/sub5", message.GetSender())
	require.Equal(t, "orders", message.GetSenderName())
	require.Equal(t, v1pb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT, message.GetIntent())
	require.Equal(t, v1pb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL, message.GetAudience())
	require.Equal(t, "qualityAgentRequests/r1", message.GetReplyTo())
}

func TestSlicesReverseKeepsChronologicalOrder(t *testing.T) {
	t.Parallel()

	first := &store.QualityAgentTranscriptMessage{Seq: 1}
	second := &store.QualityAgentTranscriptMessage{Seq: 2}
	third := &store.QualityAgentTranscriptMessage{Seq: 3}
	messages := []*store.QualityAgentTranscriptMessage{third, second, first}
	slicesReverse(messages)
	require.Equal(t, []int64{1, 2, 3}, []int64{messages[0].Seq, messages[1].Seq, messages[2].Seq})
}

// The lead session is the owner conversation, so its internal transcript is a
// developer read: administrators only, and only while the process runtime debug
// switch is on. A target work session keeps the product rule.
func TestCallerCanReadQualityAgentThreadHidesTheLeadWithoutDebugMode(t *testing.T) {
	t.Parallel()

	service := &DataQualityService{}
	allowed, err := service.callerCanReadQualityAgentThread(context.Background(), &store.QualityAgentSessionMessage{
		Role: storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD,
	})
	require.NoError(t, err)
	require.False(t, allowed)
}

func TestCallerCanReadQualityAgentThreadServesTheLeadToAnAdministratorInDebugMode(t *testing.T) {
	t.Parallel()

	var debug atomic.Bool
	debug.Store(true)
	service := &DataQualityService{iam: &fakeChecker{granted: map[permission.Permission]bool{
		permission.DataQualityAgentsManage: true,
	}}}
	service.SetRuntimeDebug(&debug)
	ctx := context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{ID: 7})
	allowed, err := service.callerCanReadQualityAgentThread(ctx, &store.QualityAgentSessionMessage{
		Role: storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD,
	})
	require.NoError(t, err)
	require.True(t, allowed)
}

// The table's CHECK admits only LEAD and SUBAGENT; a row outside both must fail
// closed rather than fall into the permissive product rule.
func TestCallerCanReadQualityAgentThreadFailsClosedForAnUnknownRole(t *testing.T) {
	t.Parallel()

	var debug atomic.Bool
	debug.Store(true)
	service := &DataQualityService{iam: &fakeChecker{granted: map[permission.Permission]bool{
		permission.DataQualityAgentsManage: true,
	}}}
	service.SetRuntimeDebug(&debug)
	ctx := context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{ID: 7})
	allowed, err := service.callerCanReadQualityAgentThread(ctx, &store.QualityAgentSessionMessage{})
	require.NoError(t, err)
	require.False(t, allowed)
}

func TestCallerCanReadQualityAgentThreadHidesTheLeadFromANonAdministrator(t *testing.T) {
	t.Parallel()

	var debug atomic.Bool
	debug.Store(true)
	service := &DataQualityService{iam: &fakeChecker{}}
	service.SetRuntimeDebug(&debug)
	ctx := context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{ID: 7})
	allowed, err := service.callerCanReadQualityAgentThread(ctx, &store.QualityAgentSessionMessage{
		Role: storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD,
	})
	require.NoError(t, err)
	require.False(t, allowed)
}
