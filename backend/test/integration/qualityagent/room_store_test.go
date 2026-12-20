//go:build integration

package qualityagent

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The room store is exercised against the real PostgreSQL so the SQL shape (the
// transaction that bumps the room version, the per-room cursor and the relevance
// predicate) is validated, not only its Go wrapper.
func TestQualityAgentRoomStorePersistsMessagesCursorsAndThreads(t *testing.T) {
	t.Parallel()

	agent := newDraftAgent(t)
	ctx := agent.ctx

	owner, err := testEnv.Store.GetQualityAgentOwnerConversation(ctx, agent.agent.ID)
	require.NoError(t, err)
	require.NotNil(t, owner)
	require.Equal(t, storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM, owner.Kind)
	require.Equal(t, owner.ID, agent.lead.ConversationID)

	group, err := testEnv.Store.CreateQualityAgentConversation(ctx, &store.CreateQualityAgentConversationInput{
		WorkspaceID: agent.env.workspaceID,
		AgentID:     agent.agent.ID,
		Kind:        storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP,
		Title:       "it group",
	})
	require.NoError(t, err)
	sender := int32(agent.agent.PrincipalID)

	root, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, &store.CreateQualityAgentRoomMessageInput{
		WorkspaceID:       agent.env.workspaceID,
		ConversationID:    group.ID,
		SenderKind:        storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT,
		SenderPrincipalID: &sender,
		SenderName:        "agent",
		Content:           "root",
		Source:            "FEISHU",
		ExternalMessageID: "it-om-root",
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), root.RoomVersion)

	plain, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, &store.CreateQualityAgentRoomMessageInput{
		WorkspaceID:       agent.env.workspaceID,
		ConversationID:    group.ID,
		SenderKind:        storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
		SenderPrincipalID: &sender,
		SenderName:        "owner",
		Content:           "plain",
		Source:            "FEISHU",
		ExternalMessageID: "it-om-plain",
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), plain.RoomVersion)

	// A retried external message returns the first row and does not bump the room.
	duplicate, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, &store.CreateQualityAgentRoomMessageInput{
		WorkspaceID:       agent.env.workspaceID,
		ConversationID:    group.ID,
		SenderKind:        storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
		SenderPrincipalID: &sender,
		SenderName:        "owner",
		Content:           "plain",
		Source:            "FEISHU",
		ExternalMessageID: "it-om-plain",
	})
	require.NoError(t, err)
	require.Equal(t, plain.ID, duplicate.ID)
	require.Equal(t, int64(2), duplicate.RoomVersion)
	conversation, err := testEnv.Store.GetQualityAgentConversationByID(ctx, group.ID)
	require.NoError(t, err)
	require.Equal(t, int64(2), conversation.Version)

	// Thread reply: the agent subscribes when it is @mentioned (at the current
	// thread version), then a later reply is an unread thread update.
	require.NoError(t, testEnv.Store.AddQualityAgentThreadParticipant(ctx, group.ID, root.ID, agent.agent.ID))
	threadReply, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, &store.CreateQualityAgentRoomMessageInput{
		WorkspaceID:         agent.env.workspaceID,
		ConversationID:      group.ID,
		SenderKind:          storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
		SenderPrincipalID:   &sender,
		SenderName:          "owner",
		Content:             "reply",
		Source:              "FEISHU",
		ExternalMessageID:   "it-om-reply",
		ThreadRootMessageID: &root.ID,
	})
	require.NoError(t, err)
	updates, err := testEnv.Store.ListQualityAgentThreadUpdates(ctx, agent.agent.ID, false)
	require.NoError(t, err)
	require.Len(t, updates, 1)
	require.Equal(t, root.ID, updates[0].ThreadRootMessageID)
	require.Equal(t, threadReply.RoomVersion, updates[0].LatestVersion)
	_, err = testEnv.Store.UpsertQualityAgentThreadCursor(ctx, group.ID, root.ID, agent.agent.ID, threadReply.RoomVersion)
	require.NoError(t, err)
	updates, err = testEnv.Store.ListQualityAgentThreadUpdates(ctx, agent.agent.ID, false)
	require.NoError(t, err)
	require.Empty(t, updates)

	// Cursors are monotonic and the unread query respects wake policies.
	_, err = testEnv.Store.SeedQualityAgentRoomCursor(ctx, agent.agent.ID, group.ID)
	require.NoError(t, err)
	cursor, found, err := testEnv.Store.GetQualityAgentRoomCursor(ctx, agent.agent.ID, group.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, int64(3), cursor)
	lower, err := testEnv.Store.UpsertQualityAgentRoomCursor(ctx, agent.agent.ID, group.ID, 1)
	require.NoError(t, err)
	require.Equal(t, int64(3), lower)

	mentioned, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, &store.CreateQualityAgentRoomMessageInput{
		WorkspaceID:       agent.env.workspaceID,
		ConversationID:    group.ID,
		SenderKind:        storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
		SenderPrincipalID: &sender,
		SenderName:        "owner",
		Content:           "at",
		MentionedBot:      true,
		Source:            "FEISHU",
		ExternalMessageID: "it-om-at",
	})
	require.NoError(t, err)
	require.Equal(t, int64(4), mentioned.RoomVersion)

	unread, err := testEnv.Store.ListQualityAgentUnreadRooms(ctx, &store.FindQualityAgentUnreadRoomMessage{
		AgentID:    agent.agent.ID,
		WakePolicy: store.QualityAgentRoomWakePolicyAll,
		Limit:      10,
	})
	require.NoError(t, err)
	require.Len(t, unread, 1)
	require.Equal(t, group.ID, unread[0].ConversationID)
	require.Equal(t, int64(4), unread[0].CurrentVersion)
	require.Equal(t, int64(3), unread[0].ProcessedVersion)
	require.Equal(t, int32(1), unread[0].NewMessageCount)

	// A COLLAB session must point at a group room of the same agent.
	collab, err := testEnv.Store.CreateQualityAgentSession(ctx, &store.CreateQualityAgentSessionInput{
		WorkspaceID:    agent.env.workspaceID,
		AgentID:        agent.agent.ID,
		Role:           storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB,
		ConversationID: group.ID,
		Mode:           storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_MONITOR,
	})
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB, collab.Role)
	require.Equal(t, int16(3), collab.Kind)
	require.Equal(t, group.ID, collab.ConversationID)
}
