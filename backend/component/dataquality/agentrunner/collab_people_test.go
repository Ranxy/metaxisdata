package agentrunner

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The group lane shows a verified member's current product name, marks the
// current owner, and never promotes an inactive account back to USER or owner.
// The mark is recomputed per read, so an ownership transfer moves it at once.
func TestCollabSpeakerViewCurrentNameAndOwnerMark(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	agent := &store.QualityAgentMessage{ID: 1, ResourceID: "agent-1", State: store.QualityAgentStateActive, OwnerPrincipalID: ptr32(7)}
	stores.agent = agent
	stores.users = speakerTestUsers()
	room := &store.QualityAgentConversationMessage{ID: 1, ResourceID: "room-1", WorkspaceID: "ws", AgentID: 1, Title: "Team", Version: 10}
	roomName := collabRoomNameFor(collabAgentName("ws", agent), room)

	ownerMessage := collabTestMessage(room, 1, 1, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "old snapshot", "owner asks")
	ownerMessage.SenderPrincipalID = ptr32(7)
	memberMessage := collabTestMessage(room, 2, 2, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Bob", "member asks")
	memberMessage.SenderPrincipalID = ptr32(8)
	goneMessage := collabTestMessage(room, 3, 3, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Gone", "former member asks")
	goneMessage.SenderPrincipalID = ptr32(9)
	guestMessage := collabTestMessage(room, 4, 4, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST, "Guest", "guest asks")
	legacyMessage := collabTestMessage(room, 5, 5, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Legacy", "no principal")
	messages := []*store.QualityAgentRoomMessage{ownerMessage, memberMessage, goneMessage, guestMessage, legacyMessage}

	engine := NewEngine(stores)
	rows, err := engine.collabMessageRows(context.Background(), agent, roomName, messages)
	require.NoError(t, err)
	require.Len(t, rows, len(messages))
	require.Equal(t, "user", rows[0]["sender_kind"])
	require.Equal(t, "Alice", rows[0]["sender_name"], "an active member shows the current product name, not the stored snapshot")
	require.Equal(t, true, rows[0]["from_agent_owner"])
	require.Equal(t, "user", rows[1]["sender_kind"])
	require.Equal(t, "Bob", rows[1]["sender_name"])
	require.NotContains(t, rows[1], "from_agent_owner")
	require.Equal(t, "external", rows[2]["sender_kind"], "an inactive linked account is no longer USER")
	require.Equal(t, "Gone", rows[2]["sender_name"], "the historical label is kept")
	require.NotContains(t, rows[2], "from_agent_owner")
	require.Equal(t, "guest", rows[3]["sender_kind"])
	require.Equal(t, "Guest", rows[3]["sender_name"])
	require.Equal(t, "user", rows[4]["sender_kind"], "a row without a recorded principal keeps its stored view")
	require.Equal(t, "Legacy", rows[4]["sender_name"])

	speakers, err := engine.resolveCollabSpeakers(context.Background(), agent, messages)
	require.NoError(t, err)
	line := collabMessageLine(roomName, ownerMessage, nil, speakers)
	require.Contains(t, line, `[user] "Alice"`)
	require.Contains(t, line, " [agent owner]")
	require.NotContains(t, collabMessageLine(roomName, memberMessage, nil, speakers), "[agent owner]")
	require.Contains(t, collabMessageLine(roomName, goneMessage, nil, speakers), `[external] "Gone"`)

	batch := &collabBatch{
		AgentName: collabAgentName("ws", agent),
		Speakers:  speakers,
		Rooms: []collabRoomBatch{{
			Room: room, ProcessedVersion: 0, UnreadCount: 1, LatestVersion: 1,
			Messages: []*store.QualityAgentRoomMessage{ownerMessage},
		}},
	}
	require.Contains(t, batch.render(1), `[user] "Alice"`)
	require.Contains(t, batch.render(1), "[agent owner]")

	// Ownership transfer: the mark follows the current owner on the next read.
	agent.OwnerPrincipalID = ptr32(8)
	rows, err = engine.collabMessageRows(context.Background(), agent, roomName, messages)
	require.NoError(t, err)
	require.NotContains(t, rows[0], "from_agent_owner")
	require.Equal(t, "Alice", rows[0]["sender_name"])
	require.Equal(t, true, rows[1]["from_agent_owner"])

	// A deleted owner is not the owner; the member message keeps its label but
	// loses USER and the owner mark.
	agent.OwnerPrincipalID = ptr32(7)
	stores.users[7].MemberDeleted = true
	speakers, err = engine.resolveCollabSpeakers(context.Background(), agent, messages)
	require.NoError(t, err)
	ownerLine := collabMessageLine(roomName, ownerMessage, nil, speakers)
	require.Contains(t, ownerLine, `[external] "old snapshot"`)
	require.NotContains(t, ownerLine, "[agent owner]")
}
