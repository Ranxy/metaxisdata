package v1

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestParseQualityAgentImConversationName(t *testing.T) {
	t.Parallel()

	workspace, agentID, conversationID, err := parseQualityAgentImConversationName(
		"workspaces/ws-1/qualityAgents/a-1/conversations/conv-1")
	require.NoError(t, err)
	require.Equal(t, "ws-1", workspace)
	require.Equal(t, "a-1", agentID)
	require.Equal(t, "conv-1", conversationID)

	for _, name := range []string{
		"workspaces/ws-1/qualityAgents/a-1",
		"workspaces/ws-1/qualityAgents/a-1/conversations",
		"workspaces/ws-1/qualityAgents/a-1/conversations/conv-1/roomMessages/m-1",
	} {
		_, _, _, err := parseQualityAgentImConversationName(name)
		require.Error(t, err, name)
	}
}

func TestQualityAgentRoomMessageQueryPlan(t *testing.T) {
	t.Parallel()

	t.Run("no watermark reads the newest page and probes one extra row", func(t *testing.T) {
		t.Parallel()
		find, offset, err := qualityAgentRoomMessageQuery(11, 0, "", 0, 0)
		require.NoError(t, err)
		require.Equal(t, int64(11), find.ConversationID)
		require.Equal(t, 51, find.Limit)
		require.Equal(t, 0, find.Offset)
		require.True(t, find.NewestFirst)
		require.Zero(t, find.AfterVersion)
		require.Zero(t, find.BeforeVersion)
		require.Equal(t, 50, offset.limit)
		require.Equal(t, 0, offset.offset)
	})
	t.Run("a page token is an offset and keeps its limit", func(t *testing.T) {
		t.Parallel()
		token, err := marshalPageToken(&storepb.PageToken{Limit: 20, Offset: 40})
		require.NoError(t, err)
		find, offset, err := qualityAgentRoomMessageQuery(11, 0, token, 0, 0)
		require.NoError(t, err)
		require.Equal(t, 21, find.Limit)
		require.Equal(t, 40, find.Offset)
		require.True(t, find.NewestFirst)
		require.Equal(t, 20, offset.limit)
		require.Equal(t, 40, offset.offset)
	})
	t.Run("page size caps at 200", func(t *testing.T) {
		t.Parallel()
		find, offset, err := qualityAgentRoomMessageQuery(11, 1000, "", 0, 0)
		require.NoError(t, err)
		require.Equal(t, 201, find.Limit)
		require.Equal(t, 200, offset.limit)
	})
	t.Run("after version reads ascending", func(t *testing.T) {
		t.Parallel()
		find, _, err := qualityAgentRoomMessageQuery(11, 10, "", 7, 0)
		require.NoError(t, err)
		require.Equal(t, int64(7), find.AfterVersion)
		require.Equal(t, 10, find.Limit)
		require.Zero(t, find.Offset)
		require.False(t, find.NewestFirst)
	})
	t.Run("before version reads the newest page older than the watermark", func(t *testing.T) {
		t.Parallel()
		find, _, err := qualityAgentRoomMessageQuery(11, 10, "", 0, 7)
		require.NoError(t, err)
		require.Equal(t, int64(7), find.BeforeVersion)
		require.Equal(t, 10, find.Limit)
		require.True(t, find.NewestFirst)
	})
	t.Run("invalid page token", func(t *testing.T) {
		t.Parallel()
		_, _, err := qualityAgentRoomMessageQuery(11, 10, "not-a-token", 0, 0)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
	t.Run("at most one cursor", func(t *testing.T) {
		t.Parallel()
		token, err := marshalPageToken(&storepb.PageToken{Limit: 10, Offset: 10})
		require.NoError(t, err)
		for _, testCase := range []struct {
			name      string
			pageToken string
			after     int64
			before    int64
		}{
			{"after and before", "", 5, 7},
			{"after and token", token, 5, 0},
			{"before and token", token, 0, 7},
		} {
			_, _, err := qualityAgentRoomMessageQuery(11, 10, testCase.pageToken, testCase.after, testCase.before)
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), testCase.name)
		}
	})
	t.Run("watermarks cannot be negative", func(t *testing.T) {
		t.Parallel()
		_, _, err := qualityAgentRoomMessageQuery(11, 10, "", -1, 0)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		_, _, err = qualityAgentRoomMessageQuery(11, 10, "", 0, -1)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
}

func TestConvertQualityAgentConversationToV1(t *testing.T) {
	t.Parallel()

	now := time.Unix(1000, 0).UTC()
	conversation := &store.QualityAgentConversationMessage{
		ID:          6,
		ResourceID:  "conv-1",
		WorkspaceID: "ws-1",
		AgentID:     3,
		Kind:        storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP,
		Title:       "Data team",
		Version:     9,
		CreatedAt:   now,
		UpdatedAt:   now.Add(time.Minute),
	}
	binding := &v1pb.QualityAgentGroupBinding{Name: "workspaces/ws-1/qualityAgents/a-1/groupBindings/gb-1"}
	last := &v1pb.QualityAgentRoomMessage{Name: "workspaces/ws-1/qualityAgents/a-1/conversations/conv-1/roomMessages/m-1"}

	view := convertQualityAgentConversationToV1("ws-1", "a-1", conversation, binding, 7, 3, last)
	require.Equal(t, "workspaces/ws-1/qualityAgents/a-1/conversations/conv-1", view.GetName())
	require.Equal(t, v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP, view.GetKind())
	require.Equal(t, "Data team", view.GetTitle())
	require.Equal(t, int64(9), view.GetVersion())
	require.Equal(t, "workspaces/ws-1/qualityAgents/a-1", view.GetAgent())
	require.Equal(t, binding, view.GetBinding())
	require.Equal(t, int64(7), view.GetProcessedVersion())
	require.Equal(t, int32(3), view.GetUnreadCount())
	require.Equal(t, last, view.GetLastMessage())
	require.Equal(t, timestamppb.New(now), view.GetCreateTime())
	require.Equal(t, timestamppb.New(now.Add(time.Minute)), view.GetUpdateTime())

	// The owner direct message has no external title and never carries unread work,
	// even if a caller passes a stale count or a stored title.
	ownerDM := &store.QualityAgentConversationMessage{
		ID:          7,
		ResourceID:  "conv-2",
		WorkspaceID: "ws-1",
		AgentID:     3,
		Kind:        storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM,
		Title:       "ignored",
		Version:     2,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	view = convertQualityAgentConversationToV1("ws-1", "a-1", ownerDM, nil, 2, 5, nil)
	require.Equal(t, v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM, view.GetKind())
	require.Empty(t, view.GetTitle())
	require.Zero(t, view.GetUnreadCount())
	require.Nil(t, view.GetBinding())
	require.Nil(t, view.GetLastMessage())
	require.Nil(t, convertQualityAgentConversationToV1("ws-1", "a-1", nil, nil, 0, 0, nil))
}

func TestConvertQualityAgentRoomMessageToV1(t *testing.T) {
	t.Parallel()

	now := time.Unix(2000, 0).UTC()
	principal := int32(7)
	message := &store.QualityAgentRoomMessage{
		ID:                1,
		ResourceID:        "m-1",
		ConversationID:    6,
		WorkspaceID:       "ws-1",
		RoomVersion:       4,
		SenderKind:        storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
		SenderPrincipalID: &principal,
		SenderName:        "Ada",
		Content:           "hello @bot",
		MentionedBot:      true,
		Source:            "FEISHU",
		CreatedAt:         now,
	}
	threadRoot := "workspaces/ws-1/qualityAgents/a-1/conversations/conv-1/roomMessages/m-0"
	view := convertQualityAgentRoomMessageToV1("ws-1", "a-1", "conv-1", message, threadRoot)
	require.Equal(t, "workspaces/ws-1/qualityAgents/a-1/conversations/conv-1/roomMessages/m-1", view.GetName())
	require.Equal(t, int64(4), view.GetRoomVersion())
	require.Equal(t, v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, view.GetSenderKind())
	require.Equal(t, "users/7", view.GetSender())
	require.Equal(t, "Ada", view.GetSenderName())
	require.Equal(t, "hello @bot", view.GetContent())
	require.True(t, view.GetMentionedBot())
	require.Equal(t, "FEISHU", view.GetSource())
	require.Equal(t, threadRoot, view.GetThreadRoot())
	require.Equal(t, timestamppb.New(now), view.GetCreateTime())

	// A guest has no product principal; the platform display name is all the client
	// gets to attribute the message to.
	guest := &store.QualityAgentRoomMessage{
		ResourceID:       "m-2",
		RoomVersion:      5,
		SenderKind:       storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST,
		SenderExternalID: "ou_guest",
		SenderName:       "Guest",
		Content:          "hi",
		Source:           "FEISHU",
		CreatedAt:        now,
	}
	view = convertQualityAgentRoomMessageToV1("ws-1", "a-1", "conv-1", guest, "")
	require.Equal(t, v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST, view.GetSenderKind())
	require.Empty(t, view.GetSender())
	require.Equal(t, "Guest", view.GetSenderName())
	require.Empty(t, view.GetThreadRoot())
	require.Nil(t, convertQualityAgentRoomMessageToV1("ws-1", "a-1", "conv-1", nil, ""))
}

func TestQualityAgentConversationKindMapping(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		store storepb.QualityAgentConversationKind
		want  v1pb.QualityAgentConversationKind
	}{
		{storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM, v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM},
		{storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP, v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP},
		{storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_UNSPECIFIED, v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_UNSPECIFIED},
		{storepb.QualityAgentConversationKind(99), v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_UNSPECIFIED},
	} {
		require.Equal(t, testCase.want, qualityAgentConversationKindToV1(testCase.store))
	}
	for _, kind := range []storepb.QualityAgentConversationKind{
		storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_UNSPECIFIED,
		storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM,
		storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP,
	} {
		require.True(t, validQualityAgentConversationKind(kind))
	}
	require.False(t, validQualityAgentConversationKind(storepb.QualityAgentConversationKind(99)))
}

func TestQualityAgentRoomSenderKindMapping(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		store storepb.QualityAgentRoomSenderKind
		want  v1pb.QualityAgentRoomSenderKind
	}{
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT, v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_SYSTEM, v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_SYSTEM},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST, v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL, v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_UNSPECIFIED, v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_UNSPECIFIED},
		{storepb.QualityAgentRoomSenderKind(99), v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_UNSPECIFIED},
	} {
		require.Equal(t, testCase.want, qualityAgentRoomSenderKindToV1(testCase.store))
	}
}

// The room view is gated by agents.get, a workspace baseline permission, so the
// handler must enforce owner-or-admin itself; a non-owner member who can call the
// RPC still must not read another member's rooms.
func TestQualityAgentImServiceReadAccess(t *testing.T) {
	t.Parallel()

	member := &fakeChecker{}
	admin := &fakeChecker{granted: map[permission.Permission]bool{permission.DataQualityAgentsManage: true}}
	ctxFor := func(id int) context.Context {
		return context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{ID: id})
	}
	owner := int32(7)
	owned := &store.QualityAgentMessage{ID: 1, OwnerPrincipalID: &owner}
	ownerless := &store.QualityAgentMessage{ID: 2}
	service := NewQualityAgentImService(nil, member)

	require.NoError(t, service.requireAgentOwnerOrAdmin(ctxFor(7), owned))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(service.requireAgentOwnerOrAdmin(ctxFor(8), owned)))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(service.requireAgentOwnerOrAdmin(ctxFor(7), ownerless)))
	require.NoError(t, NewQualityAgentImService(nil, admin).requireAgentOwnerOrAdmin(ctxFor(8), owned))
	require.NoError(t, NewQualityAgentImService(nil, admin).requireAgentOwnerOrAdmin(ctxFor(8), ownerless))
}
