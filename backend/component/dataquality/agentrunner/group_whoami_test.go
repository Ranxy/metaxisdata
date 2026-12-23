package agentrunner

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func groupWhoamiTestStore(policy storepb.QualityAgentConversationWakePolicy, allowGuests bool) (*fakeStore, *store.QualityAgentMessage, *store.QualityAgentSessionMessage, collabTestRoom) {
	stores := newFakeStore()
	agent := &store.QualityAgentMessage{
		ID: 1, ResourceID: "agent-1", DisplayName: "Quality Agent",
		State: store.QualityAgentStateActive, OwnerPrincipalID: ptr32(7),
	}
	stores.agent = agent
	stores.users = speakerTestUsers()
	stores.agentDatabases = []string{"instances/inst-1/databases/sales"}
	stores.rules = []*store.QualityRuleMessage{
		{ID: 1, ResourceID: "r1", Number: 42, Title: "Alice check", TargetGUID: "inst-1;sales;;orders", OwnerID: ptr32(7), State: storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED},
		{ID: 2, ResourceID: "r2", Number: 43, Title: "Bob check", TargetGUID: "inst-1;sales;;customers", OwnerID: ptr32(8), State: storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED},
		{ID: 3, ResourceID: "r3", Number: 44, Title: "Outside check", TargetGUID: "inst-2;other;;t", OwnerID: ptr32(8), State: storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED},
	}
	fixture := newCollabFixture(1, "room-1", "Data team", 6)
	fixture.binding.WakePolicy = policy
	fixture.binding.AllowGuests = allowGuests
	installCollabRoom(stores, fixture)
	stores.collabState().cursors = map[int64]int64{fixture.room.ID: 0}
	return stores, agent, collabTestSession(), fixture
}

func addGroupWhoamiMessage(stores *fakeStore, room *store.QualityAgentConversationMessage, id, version int64, kind storepb.QualityAgentRoomSenderKind, name string, principalID *int32) *store.QualityAgentRoomMessage {
	message := collabTestMessage(room, id, version, kind, name, "please check my tables")
	message.SenderPrincipalID = principalID
	stores.collabState().roomMessages[room.ID] = append(stores.collabState().roomMessages[room.ID], message)
	return message
}

func groupWhoamiReference(agent *store.QualityAgentMessage, room *store.QualityAgentConversationMessage, message *store.QualityAgentRoomMessage) string {
	return collabRoomMessageName(collabRoomNameFor(collabAgentName(room.WorkspaceID, agent), room), message.ResourceID)
}

func groupWhoamiArguments(reference string) string {
	return fmt.Sprintf(`{"room_message":%q}`, reference)
}

// A linked member asking in an unread top-level message gets their current
// product name and only the checks they own inside this agent's scope; the
// current owner carries the owner mark, and no principal id or IAM data leaks.
func TestGroupWhoamiReturnsMemberScopeOnly(t *testing.T) {
	t.Parallel()

	stores, agent, session, fixture := groupWhoamiTestStore(storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL, false)
	engine := NewEngine(stores)
	bobMessage := addGroupWhoamiMessage(stores, fixture.room, 1, 1, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "old Bob", ptr32(8))
	result, err := engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, bobMessage)), nil)
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(result), &payload))
	require.Equal(t, "member", payload["relation"])
	require.Equal(t, "Bob", payload["display_name"])
	require.NotContains(t, payload, "from_agent_owner")
	require.NotContains(t, payload, "quality_scopes")
	require.NotContains(t, payload, "owned_agents")
	require.NotContains(t, payload, "can")
	checks, ok := payload["owned_checks"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, float64(1), checks["count"])
	items, ok := checks["items"].([]any)
	require.True(t, ok)
	require.Len(t, items, 1)
	item, ok := items[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "workspaces/ws/qualityRules/r2", item["name"])
	require.NotContains(t, item, "owner")
	for _, forbidden := range []string{`"email"`, `"phone"`, `"principal"`, `"groups"`, `"open_id"`, `"union_id"`, "users/8", "inst-2;other"} {
		require.NotContains(t, result, forbidden, "group whoami must not return principal/contact data or out-of-scope checks")
	}

	ownerMessage := addGroupWhoamiMessage(stores, fixture.room, 2, 2, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "old owner", ptr32(7))
	result, err = engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, ownerMessage)), nil)
	require.NoError(t, err)
	payload = map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(result), &payload))
	require.Equal(t, "member", payload["relation"])
	require.Equal(t, "Alice", payload["display_name"])
	require.Equal(t, true, payload["from_agent_owner"])
	checks, ok = payload["owned_checks"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, float64(1), checks["count"])
}

func TestGroupWhoamiWakePolicyAndCursor(t *testing.T) {
	t.Parallel()

	t.Run("read top-level message is refused", func(t *testing.T) {
		t.Parallel()
		stores, agent, session, fixture := groupWhoamiTestStore(storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL, false)
		stores.collabState().cursors[fixture.room.ID] = 5
		engine := NewEngine(stores)
		message := addGroupWhoamiMessage(stores, fixture.room, 1, 3, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Bob", ptr32(8))
		_, err := engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, message)), nil)
		require.ErrorContains(t, err, "request message that triggered")
	})

	t.Run("owner_all admits only the owner", func(t *testing.T) {
		t.Parallel()
		stores, agent, session, fixture := groupWhoamiTestStore(storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_OWNER_ALL, false)
		engine := NewEngine(stores)
		member := addGroupWhoamiMessage(stores, fixture.room, 1, 1, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Bob", ptr32(8))
		_, err := engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, member)), nil)
		require.ErrorContains(t, err, "request message that triggered")
		owner := addGroupWhoamiMessage(stores, fixture.room, 2, 2, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Alice", ptr32(7))
		result, err := engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, owner)), nil)
		require.NoError(t, err)
		require.Contains(t, result, `"relation":"member"`)
	})

	t.Run("mention_only admits a mention but no plain message", func(t *testing.T) {
		t.Parallel()
		stores, agent, session, fixture := groupWhoamiTestStore(storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY, false)
		engine := NewEngine(stores)
		plain := addGroupWhoamiMessage(stores, fixture.room, 1, 1, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Bob", ptr32(8))
		_, err := engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, plain)), nil)
		require.ErrorContains(t, err, "request message that triggered")
		mention := addGroupWhoamiMessage(stores, fixture.room, 2, 2, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Bob", ptr32(8))
		mention.MentionedBot = true
		result, err := engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, mention)), nil)
		require.NoError(t, err)
		require.Contains(t, result, `"display_name":"Bob"`)
	})
}

func TestGroupWhoamiThreadAndEligibility(t *testing.T) {
	t.Parallel()

	t.Run("subscribed unread thread reply is accepted until processed", func(t *testing.T) {
		t.Parallel()
		stores, agent, session, fixture := groupWhoamiTestStore(storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY, false)
		engine := NewEngine(stores)
		root := addGroupWhoamiMessage(stores, fixture.room, 10, 10, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Alice", ptr32(7))
		reply := addGroupWhoamiMessage(stores, fixture.room, 11, 11, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Bob", ptr32(8))
		reply.ThreadRootMessageID = &root.ID
		key := collabThreadKey(fixture.room.ID, root.ID, session.AgentID)
		stores.collabState().participants = map[string]int64{key: 10}
		result, err := engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, reply)), nil)
		require.NoError(t, err)
		require.Contains(t, result, `"display_name":"Bob"`)

		stores.collabState().participants[key] = 11
		_, err = engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, reply)), nil)
		require.ErrorContains(t, err, "request message that triggered")
	})

	t.Run("ineligible senders are refused even on a mention", func(t *testing.T) {
		t.Parallel()
		stores, agent, session, fixture := groupWhoamiTestStore(storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL, false)
		engine := NewEngine(stores)
		external := addGroupWhoamiMessage(stores, fixture.room, 1, 1, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL, "Stranger", nil)
		external.MentionedBot = true
		_, err := engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, external)), nil)
		require.ErrorContains(t, err, "active linked member or an allowed guest")

		inactive := addGroupWhoamiMessage(stores, fixture.room, 2, 2, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Gone", ptr32(9))
		inactive.MentionedBot = true
		_, err = engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, inactive)), nil)
		require.ErrorContains(t, err, "active linked member or an allowed guest")
	})
}

func TestGroupWhoamiGuestsAndValidation(t *testing.T) {
	t.Parallel()

	t.Run("an allowed guest has no product identity", func(t *testing.T) {
		t.Parallel()
		stores, agent, session, fixture := groupWhoamiTestStore(storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL, true)
		engine := collabTestEngine(stores, &dataquality.Settings{FeishuGuestReadOnly: true})
		guest := addGroupWhoamiMessage(stores, fixture.room, 1, 1, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST, "", nil)
		guest.MentionedBot = true
		result, err := engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, guest)), nil)
		require.NoError(t, err)
		require.Contains(t, result, `"relation":"guest"`)
		require.NotContains(t, result, "display_name")
		require.NotContains(t, result, "owned_checks")
		require.NotContains(t, result, "users/")

		engine.SetSettingsLoader(func(context.Context) (dataquality.Settings, error) {
			return dataquality.Settings{FeishuGuestReadOnly: false}, nil
		})
		_, err = engine.whoami(context.Background(), session, agent, groupWhoamiArguments(groupWhoamiReference(agent, fixture.room, guest)), nil)
		require.ErrorContains(t, err, "active linked member or an allowed guest")
	})

	t.Run("arbitrary or user-shaped arguments are refused", func(t *testing.T) {
		t.Parallel()
		stores, agent, session, fixture := groupWhoamiTestStore(storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL, false)
		engine := NewEngine(stores)
		message := addGroupWhoamiMessage(stores, fixture.room, 1, 1, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, "Bob", ptr32(8))
		reference := groupWhoamiReference(agent, fixture.room, message)

		for _, testCase := range []struct {
			name string
			args string
			want string
		}{
			{name: "bare id", args: `{"room_message":"room-1-m1"}`, want: "full roomMessage resource name"},
			{name: "other agent", args: groupWhoamiArguments("workspaces/ws/qualityAgents/agent-2/conversations/room-1/roomMessages/room-1-m1"), want: "full roomMessage resource name"},
			{name: "user-shaped extra field", args: fmt.Sprintf(`{"room_message":%q,"user":"users/7"}`, reference), want: "invalid whoami arguments"},
			{name: "empty", args: `{}`, want: "needs room_message"},
			{name: "unknown room", args: groupWhoamiArguments("workspaces/ws/qualityAgents/agent-1/conversations/room-999/roomMessages/room-999-m1"), want: "not a bound group room"},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				_, err := engine.whoami(context.Background(), session, agent, testCase.args, nil)
				require.ErrorContains(t, err, testCase.want)
			})
		}
	})
}
