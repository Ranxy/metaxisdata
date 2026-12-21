package store

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func TestScanQualityAgentRoomMessageDecodesMentions(t *testing.T) {
	t.Parallel()

	principalID := int32(7)
	threadRoot := int64(11)
	now := time.Unix(1000, 0).UTC()
	values := []any{
		int64(3), "room-res", int64(9), "ws", int64(4),
		int16(storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER),
		sql.NullInt32{Int32: principalID, Valid: true}, "ou_user", "Alice", "hello",
		[]byte(`{"mentions":[{"key":"@_user_1","openId":"ou_bot","name":"agent","mentionedType":"bot"}]}`),
		true, "FEISHU", "om_1", "omt_1", "om_root", "om_parent",
		sql.NullInt64{Int64: threadRoot, Valid: true}, now,
	}
	message, err := scanQualityAgentRoomMessage(&fakeScanner{values: values})
	require.NoError(t, err)
	require.Equal(t, int64(3), message.ID)
	require.Equal(t, int64(9), message.ConversationID)
	require.Equal(t, int64(4), message.RoomVersion)
	require.Equal(t, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, message.SenderKind)
	require.NotNil(t, message.SenderPrincipalID)
	require.Equal(t, principalID, *message.SenderPrincipalID)
	require.True(t, message.MentionedBot)
	require.Equal(t, "FEISHU", message.Source)
	require.NotNil(t, message.ThreadRootMessageID)
	require.Equal(t, threadRoot, *message.ThreadRootMessageID)
	require.Len(t, message.Mentions.GetMentions(), 1)
	require.Equal(t, "ou_bot", message.Mentions.GetMentions()[0].GetOpenId())
	require.Equal(t, "bot", message.Mentions.GetMentions()[0].GetMentionedType())
}

func TestScanQualityAgentRoomMessageAcceptsEmptyMentions(t *testing.T) {
	t.Parallel()

	values := []any{
		int64(3), "room-res", int64(9), "ws", int64(1),
		int16(storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST),
		sql.NullInt32{}, "ou_guest", "Guest", "hello", []byte("{}"),
		false, "FEISHU", "om_2", "", "", "", sql.NullInt64{}, time.Unix(1000, 0).UTC(),
	}
	message, err := scanQualityAgentRoomMessage(&fakeScanner{values: values})
	require.NoError(t, err)
	require.Nil(t, message.SenderPrincipalID)
	require.Empty(t, message.Mentions.GetMentions())
	require.Nil(t, message.ThreadRootMessageID)
}

func TestBuildQualityAgentUnreadRoomQueryRespectsWakePolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		find        *FindQualityAgentUnreadRoomMessage
		wantContain []string
		wantNot     []string
		wantArgs    []any
	}{
		{
			name: "all wakes on top-level human messages, mentions and subscribed threads",
			find: &FindQualityAgentUnreadRoomMessage{AgentID: 1, WakePolicy: QualityAgentRoomWakePolicyAll, Limit: 5},
			wantContain: []string{
				"m.sender_kind = 1", "p.deleted = FALSE", "m.mentioned_bot = TRUE",
				"quality_agent_thread_participant", "(m.thread_root_message_id IS NULL OR",
			},
			wantArgs: []any{int64(1), 5},
		},
		{
			name: "owner_all adds the owner top-level predicate",
			find: &FindQualityAgentUnreadRoomMessage{AgentID: 1, WakePolicy: QualityAgentRoomWakePolicyOwnerAll, OwnerPrincipalID: 42, Limit: 5},
			wantContain: []string{
				"(m.thread_root_message_id IS NULL AND m.sender_principal_id = $2)",
			},
			wantArgs: []any{int64(1), int32(42), 5},
		},
		{
			name:        "mention_only has no top-level predicate",
			find:        &FindQualityAgentUnreadRoomMessage{AgentID: 1, WakePolicy: QualityAgentRoomWakePolicyMentionOnly, Limit: 5},
			wantContain: []string{"m.mentioned_bot = TRUE", "quality_agent_thread_participant"},
			wantNot:     []string{"(m.thread_root_message_id IS NULL OR"},
			wantArgs:    []any{int64(1), 5},
		},
		{
			name:        "guests are eligible only when included",
			find:        &FindQualityAgentUnreadRoomMessage{AgentID: 1, WakePolicy: QualityAgentRoomWakePolicyAll, IncludeGuests: true, Limit: 5},
			wantContain: []string{"m.sender_kind = 4"},
			wantArgs:    []any{int64(1), 5},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			query, args := buildQualityAgentUnreadRoomQuery(test.find)
			for _, fragment := range test.wantContain {
				require.Contains(t, query, fragment)
			}
			for _, fragment := range test.wantNot {
				require.NotContains(t, query, fragment)
			}
			require.Equal(t, test.wantArgs, args)
		})
	}
}

// Every entry point rejects incomplete input before touching the database; these
// are the contracts that keep an adapter bug (empty chat, missing agent, missing
// sender) from turning into a query with an empty key or a cross-agent write.
func TestQualityAgentRoomStoreRejectsIncompleteInput(t *testing.T) {
	t.Parallel()

	stores := &Store{}
	ctx := context.Background()

	_, err := stores.CreateQualityAgentConversation(ctx, nil)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.CreateQualityAgentConversation(ctx, &CreateQualityAgentConversationInput{WorkspaceID: "ws", AgentID: 1})
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.GetQualityAgentConversationByID(ctx, 0)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.GetQualityAgentOwnerConversation(ctx, 0)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.EnsureOwnerConversation(ctx, "", 1)
	require.Equal(t, common.Invalid, common.ErrorCode(err))

	_, err = stores.CreateQualityAgentRoomMessageBumpVersion(ctx, nil)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.CreateQualityAgentRoomMessageBumpVersion(ctx, &CreateQualityAgentRoomMessageInput{WorkspaceID: "ws", ConversationID: 1})
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.ListQualityAgentRoomMessages(ctx, nil)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.UpsertQualityAgentRoomCursor(ctx, 0, 1, 1)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, _, err = stores.GetQualityAgentRoomCursor(ctx, 0, 1)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.SeedQualityAgentRoomCursor(ctx, 0, 1)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	require.Equal(t, common.Invalid, common.ErrorCode(stores.AddQualityAgentThreadParticipant(ctx, 0, 1, 1)))
	_, err = stores.UpsertQualityAgentThreadCursor(ctx, 1, 1, 0, 1)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.ListQualityAgentThreadUpdates(ctx, 0, false)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.ListQualityAgentUnreadRooms(ctx, nil)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.HasQualityAgentUnreadRooms(ctx, &FindQualityAgentUnreadRoomMessage{})
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	_, err = stores.ListQualityAgentConversations(ctx, nil)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
}

// The unread query must use the durable room cursor, never an in-memory watermark,
// and count only messages after the cursor so pagination/ack cannot double count.
func TestBuildQualityAgentUnreadRoomQueryUsesDurableCursor(t *testing.T) {
	t.Parallel()

	query, _ := buildQualityAgentUnreadRoomQuery(&FindQualityAgentUnreadRoomMessage{AgentID: 1, WakePolicy: QualityAgentRoomWakePolicyAll})
	for _, fragment := range []string{
		"LEFT JOIN quality_agent_room_cursor rc",
		"COALESCE(rc.processed_version, c.version)",
		"m.room_version > COALESCE(rc.processed_version, c.version)",
		"c.agent_id = $1",
		"c.archived_at IS NULL",
	} {
		require.Contains(t, query, fragment)
	}
}
