package feishu

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return raw
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return string(raw)
}

func syntheticMessageEvent(t *testing.T, message, sender map[string]any) []byte {
	t.Helper()
	if sender == nil {
		sender = map[string]any{
			"sender_id":   map[string]any{"open_id": "ou_owner", "union_id": "on_owner"},
			"sender_type": "user",
		}
	}
	raw, err := json.Marshal(map[string]any{
		"schema": "2.0",
		"header": map[string]any{
			"event_id":    "evt_synthetic",
			"event_type":  eventTypeMessage,
			"tenant_key":  "tenant_test",
			"app_id":      "cli_test_app",
			"create_time": "1797748646690",
		},
		"event": map[string]any{
			"sender":  sender,
			"message": message,
		},
	})
	require.NoError(t, err)
	return raw
}

func syntheticTextEvent(t *testing.T, text string, mentions []map[string]any, overrides map[string]any) []byte {
	t.Helper()
	message := map[string]any{
		"message_id":   "om_synthetic",
		"chat_id":      "oc_group",
		"chat_type":    "group",
		"message_type": "text",
		"content":      mustJSON(t, map[string]string{"text": text}),
		"create_time":  "1797748646385",
	}
	for key, value := range overrides {
		message[key] = value
	}
	if mentions != nil {
		message["mentions"] = mentions
	}
	return syntheticMessageEvent(t, message, nil)
}

func mentionFixture(key, name, mentionedType, openID string) map[string]any {
	id := map[string]any{}
	if openID != "" {
		id["open_id"] = openID
	}
	return map[string]any{
		"key":            key,
		"name":           name,
		"mentioned_type": mentionedType,
		"id":             id,
	}
}

func TestNormalizeMessageFixtures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name             string
		fixture          string
		eventID          string
		messageID        string
		chatID           string
		chatType         string
		text             string
		rawContent       string
		threadID         string
		rootID           string
		parentID         string
		mentionedBot     bool
		mentionCount     int
		createTimeMillis int64
	}{
		{
			name:             "group plain message",
			fixture:          "group_plain_message.json",
			eventID:          "evt_group_plain_message",
			messageID:        "om_group_plain",
			chatID:           "oc_group",
			chatType:         "group",
			text:             "b0 plain msg",
			rawContent:       `{"text":"b0 plain msg"}`,
			createTimeMillis: 1797748646385,
		},
		{
			name:             "group message mentioning the bot",
			fixture:          "group_at_bot_message.json",
			eventID:          "evt_group_at_bot_message",
			messageID:        "om_group_at_bot",
			chatID:           "oc_group",
			chatType:         "group",
			text:             "@quality-agent-test b0 at msg",
			rawContent:       `{"text":"@_user_1 b0 at msg"}`,
			mentionedBot:     true,
			mentionCount:     1,
			createTimeMillis: 1797748655764,
		},
		{
			name:             "thread first reply has no thread id",
			fixture:          "thread_first_reply_with_at.json",
			eventID:          "evt_thread_first_reply_with_at",
			messageID:        "om_thread_reply_1",
			chatID:           "oc_group",
			chatType:         "group",
			text:             "@quality-agent-test test thread",
			rawContent:       `{"text":"@_user_1 test thread"}`,
			rootID:           "om_bot_root",
			parentID:         "om_bot_root",
			mentionedBot:     true,
			mentionCount:     1,
			createTimeMillis: 1797748666857,
		},
		{
			name:             "thread follow-up without a mention",
			fixture:          "thread_followup_no_at.json",
			eventID:          "evt_thread_followup_no_at",
			messageID:        "om_thread_reply_2",
			chatID:           "oc_group",
			chatType:         "group",
			text:             "test 2",
			rawContent:       `{"text":"test 2"}`,
			threadID:         "omt_thread_1",
			rootID:           "om_thread_reply_1",
			parentID:         "om_thread_reply_1",
			createTimeMillis: 1797749031817,
		},
		{
			name:             "p2p message",
			fixture:          "p2p_message.json",
			eventID:          "evt_p2p_message",
			messageID:        "om_p2p_2",
			chatID:           "oc_p2p",
			chatType:         "p2p",
			text:             "test2 link test",
			rawContent:       `{"text":"test2 link test"}`,
			createTimeMillis: 1797748702540,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			raw := readFixture(t, test.fixture)
			event, err := Normalize(eventTypeMessage, raw, "ou_bot")
			require.NoError(t, err)
			require.Equal(t, EventMessage, event.Kind)
			assert.Equal(t, test.eventID, event.EventID)
			assert.Equal(t, eventTypeMessage, event.EventType)
			assert.Equal(t, "cli_test_app", event.AppID)
			assert.Equal(t, "tenant_test", event.TenantKey)
			assert.Equal(t, raw, event.Raw)
			assert.Nil(t, event.Card)
			require.NotNil(t, event.Message)

			message := event.Message
			assert.Equal(t, test.messageID, message.MessageID)
			assert.Equal(t, test.chatID, message.ChatID)
			assert.Equal(t, test.chatType, message.ChatType)
			assert.Equal(t, "text", message.MessageType)
			assert.Equal(t, test.text, message.Text)
			assert.Equal(t, test.rawContent, message.RawContent)
			assert.Equal(t, test.threadID, message.ThreadID)
			assert.Equal(t, test.rootID, message.RootID)
			assert.Equal(t, test.parentID, message.ParentID)
			assert.Equal(t, "ou_owner", message.SenderOpenID)
			assert.Equal(t, "on_owner", message.SenderUnionID)
			assert.Equal(t, "user", message.SenderType)
			assert.Len(t, message.Mentions, test.mentionCount)
			assert.Equal(t, test.mentionedBot, message.MentionedBot)
			assert.True(t, message.CreateTime.Equal(time.UnixMilli(test.createTimeMillis)),
				"create time = %v", message.CreateTime)
		})
	}
}

func TestNormalizeGroupAtBotMentionFields(t *testing.T) {
	t.Parallel()
	raw := readFixture(t, "group_at_bot_message.json")
	event, err := Normalize(eventTypeMessage, raw, "ou_bot")
	require.NoError(t, err)
	require.NotNil(t, event.Message)
	assert.Equal(t, []Mention{{
		Key:           "@_user_1",
		OpenID:        "ou_bot",
		UnionID:       "on_bot",
		Name:          "quality-agent-test",
		MentionedType: "bot",
	}}, event.Message.Mentions)
}

func TestNormalizeMentionedBotMatchesTrimmedBotOpenID(t *testing.T) {
	t.Parallel()
	raw := readFixture(t, "group_at_bot_message.json")
	tests := []struct {
		name      string
		botOpenID string
		want      bool
	}{
		{name: "exact match", botOpenID: "ou_bot", want: true},
		{name: "surrounding whitespace", botOpenID: " ou_bot ", want: true},
		{name: "another bot", botOpenID: "ou_other_bot", want: false},
		{name: "unknown bot open id", botOpenID: "", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			event, err := Normalize(eventTypeMessage, raw, test.botOpenID)
			require.NoError(t, err)
			require.NotNil(t, event.Message)
			assert.Equal(t, test.want, event.Message.MentionedBot)
		})
	}
}

func TestNormalizeCardActionFixtures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		fixture string
		eventID string
	}{
		{name: "first click", fixture: "card_action_click_1.json", eventID: "evt_card_action_click_1"},
		{name: "second click", fixture: "card_action_click_2.json", eventID: "evt_card_action_click_2"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			raw := readFixture(t, test.fixture)
			event, err := Normalize(eventTypeCardAction, raw, "ou_bot")
			require.NoError(t, err)
			assert.Equal(t, EventCardAction, event.Kind)
			assert.Equal(t, test.eventID, event.EventID)
			assert.Equal(t, eventTypeCardAction, event.EventType)
			assert.Equal(t, "cli_test_app", event.AppID)
			assert.Equal(t, "tenant_test", event.TenantKey)
			assert.Equal(t, raw, event.Raw)
			assert.Nil(t, event.Message)
			require.NotNil(t, event.Card)
			assert.Equal(t, CardAction{
				OperatorOpenID:  "ou_owner",
				OperatorUnionID: "on_owner",
				OpenMessageID:   "om_card_1",
				OpenChatID:      "oc_group",
				ActionValue: map[string]any{
					"sent_at": float64(1797748753),
					"spike":   "approve",
				},
				Tag: "button",
			}, *event.Card)
		})
	}
}

func TestNormalizeMentionReplacement(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		text     string
		mentions []map[string]any
		want     string
	}{
		{
			name: "longer key is replaced before its prefix",
			text: "@_user_1 and @_user_10",
			mentions: []map[string]any{
				mentionFixture("@_user_1", "alice", "user", "ou_alice"),
				mentionFixture("@_user_10", "bob", "user", "ou_bob"),
			},
			want: "@alice and @bob",
		},
		{
			name: "a mention name that looks like a placeholder is not replaced again",
			text: "@_user_1 hi @_user_123",
			mentions: []map[string]any{
				mentionFixture("@_user_1", "bob", "user", "ou_bob"),
				mentionFixture("@_user_123", "_user_1", "user", "ou_alice"),
			},
			want: "@bob hi @_user_1",
		},
		{
			name: "unknown placeholder stays",
			text: "@_user_2 pings @_user_1",
			mentions: []map[string]any{
				mentionFixture("@_user_1", "alice", "user", "ou_alice"),
			},
			want: "@_user_2 pings @alice",
		},
		{
			name: "mention without a name keeps its placeholder",
			text: "@_user_1 hello",
			mentions: []map[string]any{
				mentionFixture("@_user_1", "", "user", "ou_alice"),
			},
			want: "@_user_1 hello",
		},
		{
			name: "duplicate keys use the first mention",
			text: "@_user_1 hello",
			mentions: []map[string]any{
				mentionFixture("@_user_1", "alice", "user", "ou_alice"),
				mentionFixture("@_user_1", "bob", "user", "ou_bob"),
			},
			want: "@alice hello",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			raw := syntheticTextEvent(t, test.text, test.mentions, nil)
			event, err := Normalize(eventTypeMessage, raw, "ou_bot")
			require.NoError(t, err)
			require.NotNil(t, event.Message)
			assert.Equal(t, test.want, event.Message.Text)
		})
	}
}

func TestNormalizeMentionedBotIgnoresAllAndOtherUsers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		mentions  []map[string]any
		botOpenID string
		wantBot   bool
		wantText  string
	}{
		{
			name:      "bot mention matches",
			mentions:  []map[string]any{mentionFixture("@_user_1", "quality-agent-test", "bot", "ou_bot")},
			botOpenID: "ou_bot",
			wantBot:   true,
			wantText:  "@quality-agent-test hi",
		},
		{
			name:      "all mention is not the bot",
			mentions:  []map[string]any{mentionFixture("@_all", "所有人", "all", "")},
			botOpenID: "ou_bot",
			wantBot:   false,
			wantText:  "@所有人 hi",
		},
		{
			name:      "another user mention is not the bot",
			mentions:  []map[string]any{mentionFixture("@_user_1", "Owner", "user", "ou_owner")},
			botOpenID: "ou_bot",
			wantBot:   false,
			wantText:  "@Owner hi",
		},
		{
			name:      "a bot mention without an open id does not match",
			mentions:  []map[string]any{mentionFixture("@_user_1", "other-bot", "bot", "")},
			botOpenID: "ou_bot",
			wantBot:   false,
			wantText:  "@other-bot hi",
		},
		{
			name:      "empty bot open id never matches",
			mentions:  []map[string]any{mentionFixture("@_user_1", "quality-agent-test", "bot", "ou_bot")},
			botOpenID: "",
			wantBot:   false,
			wantText:  "@quality-agent-test hi",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			key, ok := test.mentions[0]["key"].(string)
			require.True(t, ok)
			raw := syntheticTextEvent(t, key+" hi", test.mentions, nil)
			event, err := Normalize(eventTypeMessage, raw, test.botOpenID)
			require.NoError(t, err)
			require.NotNil(t, event.Message)
			assert.Equal(t, test.wantBot, event.Message.MentionedBot)
			assert.Equal(t, test.wantText, event.Message.Text)
		})
	}
}

func TestNormalizePostMessageText(t *testing.T) {
	t.Parallel()
	t.Run("direct form", func(t *testing.T) {
		t.Parallel()
		content := mustJSON(t, map[string]any{
			"title": "Report",
			"content": [][]map[string]any{
				{
					{"tag": "text", "text": "hello "},
					{"tag": "at", "user_id": "ou_bot"},
					{"tag": "text", "text": " see "},
					{"tag": "a", "text": "dashboard", "href": "https://example.test/dashboard"},
				},
				{
					{"tag": "img", "image_key": "img_1"},
					{"tag": "text", "text": "second line"},
				},
				{
					{"tag": "at", "user_name": "Owner"},
				},
			},
		})
		raw := syntheticMessageEvent(t, map[string]any{
			"message_id":   "om_post",
			"chat_id":      "oc_group",
			"chat_type":    "group",
			"message_type": "post",
			"content":      content,
			"mentions":     []map[string]any{mentionFixture("@_user_1", "quality-agent-test", "bot", "ou_bot")},
		}, nil)
		event, err := Normalize(eventTypeMessage, raw, "ou_bot")
		require.NoError(t, err)
		require.NotNil(t, event.Message)
		assert.Equal(t, "post", event.Message.MessageType)
		assert.Equal(t, content, event.Message.RawContent)
		assert.Equal(t, "Report\nhello @quality-agent-test see dashboard\nsecond line\n@Owner", event.Message.Text)
		assert.True(t, event.Message.MentionedBot)
	})

	t.Run("locale keyed form", func(t *testing.T) {
		t.Parallel()
		content := mustJSON(t, map[string]any{
			"zh_cn": map[string]any{
				"title": "标题",
				"content": [][]map[string]any{
					{
						{"tag": "text", "text": "你好"},
						{"tag": "a", "href": "https://example.test"},
					},
				},
			},
		})
		raw := syntheticMessageEvent(t, map[string]any{
			"message_id":   "om_post_localized",
			"chat_id":      "oc_group",
			"chat_type":    "group",
			"message_type": "post",
			"content":      content,
		}, nil)
		event, err := Normalize(eventTypeMessage, raw, "")
		require.NoError(t, err)
		require.NotNil(t, event.Message)
		assert.Equal(t, "标题\n你好https://example.test", event.Message.Text)
	})

	t.Run("title without content", func(t *testing.T) {
		t.Parallel()
		raw := syntheticMessageEvent(t, map[string]any{
			"message_id":   "om_post_title",
			"chat_id":      "oc_group",
			"chat_type":    "group",
			"message_type": "post",
			"content":      `{"title":"Only title"}`,
		}, nil)
		event, err := Normalize(eventTypeMessage, raw, "")
		require.NoError(t, err)
		require.NotNil(t, event.Message)
		assert.Equal(t, "Only title", event.Message.Text)
	})

	t.Run("malformed post content leaves text empty", func(t *testing.T) {
		t.Parallel()
		raw := syntheticMessageEvent(t, map[string]any{
			"message_id":   "om_post_bad",
			"chat_id":      "oc_group",
			"chat_type":    "group",
			"message_type": "post",
			"content":      "not-json",
		}, nil)
		event, err := Normalize(eventTypeMessage, raw, "")
		require.NoError(t, err)
		require.NotNil(t, event.Message)
		assert.Equal(t, "post", event.Message.MessageType)
		assert.Equal(t, "not-json", event.Message.RawContent)
		assert.Empty(t, event.Message.Text)
	})
}

func TestNormalizeOtherMessageTypesKeepMessageType(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		messageType string
		content     string
	}{
		{name: "image", messageType: "image", content: `{"image_key":"img_1"}`},
		{name: "file", messageType: "file", content: `{"file_key":"file_1","file_name":"report.pdf"}`},
		{name: "interactive", messageType: "interactive", content: `{"elements":[]}`},
		{name: "text with malformed content", messageType: "text", content: "not-json"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			raw := syntheticMessageEvent(t, map[string]any{
				"message_id":   "om_other",
				"chat_id":      "oc_group",
				"chat_type":    "group",
				"message_type": test.messageType,
				"content":      test.content,
			}, nil)
			event, err := Normalize(eventTypeMessage, raw, "")
			require.NoError(t, err)
			assert.Equal(t, EventMessage, event.Kind)
			require.NotNil(t, event.Message)
			assert.Equal(t, test.messageType, event.Message.MessageType)
			assert.Equal(t, test.content, event.Message.RawContent)
			assert.Empty(t, event.Message.Text)
		})
	}
}

func TestNormalizeBotSenderIsStillAMessageEvent(t *testing.T) {
	t.Parallel()
	raw := syntheticMessageEvent(t, map[string]any{
		"message_id":   "om_from_bot",
		"chat_id":      "oc_group",
		"chat_type":    "group",
		"message_type": "text",
		"content":      `{"text":"from a bot"}`,
	}, map[string]any{
		"sender_id":   map[string]any{"open_id": "ou_other_bot", "union_id": "on_other_bot"},
		"sender_type": "bot",
	})
	event, err := Normalize(eventTypeMessage, raw, "ou_bot")
	require.NoError(t, err)
	assert.Equal(t, EventMessage, event.Kind)
	require.NotNil(t, event.Message)
	assert.Equal(t, "bot", event.Message.SenderType)
	assert.Equal(t, "ou_other_bot", event.Message.SenderOpenID)
	assert.False(t, event.Message.MentionedBot)
}

func TestNormalizeMessageCreateTimeFallsBackToHeader(t *testing.T) {
	t.Parallel()
	raw := syntheticTextEvent(t, "hello", nil, map[string]any{"create_time": ""})
	event, err := Normalize(eventTypeMessage, raw, "")
	require.NoError(t, err)
	require.NotNil(t, event.Message)
	assert.True(t, event.Message.CreateTime.Equal(time.UnixMilli(1797748646690)),
		"create time = %v", event.Message.CreateTime)
}

func TestNormalizeUnknownEvent(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
		"schema": "2.0",
		"header": {
			"event_id": "evt_unknown",
			"event_type": "im.message.reaction.created_v1",
			"tenant_key": "tenant_test",
			"app_id": "cli_test_app"
		},
		"event": {"message_id": "om_1"}
	}`)
	tests := []struct {
		name      string
		eventType string
		wantType  string
	}{
		{name: "passed event type", eventType: "im.message.reaction.created_v1", wantType: "im.message.reaction.created_v1"},
		{name: "header fallback", eventType: "", wantType: "im.message.reaction.created_v1"},
		{name: "passed type wins for the kind", eventType: "some.future.event", wantType: "im.message.reaction.created_v1"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			event, err := Normalize(test.eventType, raw, "ou_bot")
			require.NoError(t, err)
			assert.Equal(t, EventUnknown, event.Kind)
			assert.Equal(t, test.wantType, event.EventType)
			assert.Equal(t, "evt_unknown", event.EventID)
			assert.Equal(t, "cli_test_app", event.AppID)
			assert.Equal(t, "tenant_test", event.TenantKey)
			assert.Equal(t, raw, event.Raw)
			assert.Nil(t, event.Message)
			assert.Nil(t, event.Card)
		})
	}
}

func TestNormalizeChatLifecycleEvents(t *testing.T) {
	t.Parallel()
	eventTypes := []string{
		"im.chat.updated_v1",
		"im.chat.disbanded_v1",
		"im.chat.member.bot.added_v1",
		"im.chat.member.bot.deleted_v1",
		"im.chat.member.user.added_v1",
		"im.chat.member.user.deleted_v1",
		"im.chat.member.user.withdrawn_v1",
		"im.chat.access_event.bot_p2p_chat_entered_v1",
	}
	for _, eventType := range eventTypes {
		t.Run(eventType, func(t *testing.T) {
			t.Parallel()
			raw, err := json.Marshal(map[string]any{
				"schema": "2.0",
				"header": map[string]any{
					"event_id":   "evt_" + eventType,
					"event_type": eventType,
					"tenant_key": "tenant_test",
					"app_id":     "cli_test_app",
				},
				"event": map[string]any{"chat_id": "oc_group"},
			})
			require.NoError(t, err)
			event, err := Normalize(eventType, raw, "ou_bot")
			require.NoError(t, err)
			assert.Equal(t, EventChatLifecycle, event.Kind)
			assert.Equal(t, "evt_"+eventType, event.EventID)
			assert.Equal(t, eventType, event.EventType)
			assert.Equal(t, "cli_test_app", event.AppID)
			assert.Equal(t, "tenant_test", event.TenantKey)
			assert.Equal(t, raw, event.Raw)
			assert.Nil(t, event.Message)
			assert.Nil(t, event.Card)
		})
	}
}

func TestNormalizeRejectsMalformedBodies(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		eventType string
		raw       string
	}{
		{name: "empty body", eventType: eventTypeMessage, raw: ""},
		{name: "whitespace only", eventType: eventTypeMessage, raw: "  \n\t"},
		{name: "truncated object", eventType: eventTypeMessage, raw: `{"header":`},
		{name: "null root", eventType: eventTypeMessage, raw: "null"},
		{name: "array root", eventType: eventTypeMessage, raw: "[]"},
		{name: "string root", eventType: "unknown.event", raw: `"event"`},
		{name: "unknown event with malformed json", eventType: "unknown.event", raw: `{"header":`},
		{name: "message event without event body", eventType: eventTypeMessage, raw: `{"schema":"2.0","header":{"event_type":"im.message.receive_v1"}}`},
		{name: "message event with null event body", eventType: eventTypeMessage, raw: `{"schema":"2.0","header":{"event_type":"im.message.receive_v1"},"event":null}`},
		{name: "message event with non-object event body", eventType: eventTypeMessage, raw: `{"schema":"2.0","header":{"event_type":"im.message.receive_v1"},"event":"oops"}`},
		{name: "card event without event body", eventType: eventTypeCardAction, raw: `{"schema":"2.0","header":{"event_type":"card.action.trigger"}}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			event, err := Normalize(test.eventType, []byte(test.raw), "ou_bot")
			require.Error(t, err)
			assert.Nil(t, event)
		})
	}
}

func TestNormalizeAcceptsMinimalUnknownObject(t *testing.T) {
	t.Parallel()
	raw := []byte(`{}`)
	event, err := Normalize("", raw, "")
	require.NoError(t, err)
	assert.Equal(t, EventUnknown, event.Kind)
	assert.Empty(t, event.EventType)
	assert.Equal(t, raw, event.Raw)
}

func TestNormalizeChatLifecycleFixtures(t *testing.T) {
	t.Parallel()
	externalTrue := true
	tests := []struct {
		name      string
		fixture   string
		eventID   string
		eventType string
		want      ChatLifecycle
	}{
		{
			name:      "bot added",
			fixture:   "chat_member_bot_added.json",
			eventID:   "evt_chat_member_bot_added",
			eventType: "im.chat.member.bot.added_v1",
			want: ChatLifecycle{
				EventType:       "im.chat.member.bot.added_v1",
				ChatID:          "oc_group",
				OperatorOpenID:  "ou_owner",
				OperatorUnionID: "on_owner",
			},
		},
		{
			name:      "bot deleted",
			fixture:   "chat_member_bot_deleted.json",
			eventID:   "evt_chat_member_bot_deleted",
			eventType: "im.chat.member.bot.deleted_v1",
			want: ChatLifecycle{
				EventType:       "im.chat.member.bot.deleted_v1",
				ChatID:          "oc_group",
				OperatorOpenID:  "ou_owner",
				OperatorUnionID: "on_owner",
			},
		},
		{
			name:      "user added",
			fixture:   "chat_member_user_added.json",
			eventID:   "evt_chat_member_user_added",
			eventType: "im.chat.member.user.added_v1",
			want: ChatLifecycle{
				EventType:        "im.chat.member.user.added_v1",
				ChatID:           "oc_group",
				OperatorOpenID:   "ou_owner",
				OperatorUnionID:  "on_owner",
				AddedUserOpenIDs: []string{"ou_member_1", "ou_member_2"},
			},
		},
		{
			name:      "user deleted",
			fixture:   "chat_member_user_deleted.json",
			eventID:   "evt_chat_member_user_deleted",
			eventType: "im.chat.member.user.deleted_v1",
			want: ChatLifecycle{
				EventType:          "im.chat.member.user.deleted_v1",
				ChatID:             "oc_group",
				OperatorOpenID:     "ou_owner",
				OperatorUnionID:    "on_owner",
				RemovedUserOpenIDs: []string{"ou_member_1"},
			},
		},
		{
			name:      "chat updated",
			fixture:   "chat_updated.json",
			eventID:   "evt_chat_updated",
			eventType: "im.chat.updated_v1",
			want: ChatLifecycle{
				EventType:       "im.chat.updated_v1",
				ChatID:          "oc_group",
				OperatorOpenID:  "ou_owner",
				OperatorUnionID: "on_owner",
				Name:            "renamed group",
				ChatMode:        "group",
				ChatType:        "private",
				External:        &externalTrue,
			},
		},
		{
			name:      "chat disbanded",
			fixture:   "chat_disbanded.json",
			eventID:   "evt_chat_disbanded",
			eventType: "im.chat.disbanded_v1",
			want: ChatLifecycle{
				EventType:       "im.chat.disbanded_v1",
				ChatID:          "oc_group",
				OperatorOpenID:  "ou_owner",
				OperatorUnionID: "on_owner",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			raw := readFixture(t, test.fixture)
			event, err := Normalize(test.eventType, raw, "ou_bot")
			require.NoError(t, err)
			assert.Equal(t, EventChatLifecycle, event.Kind)
			assert.Equal(t, test.eventID, event.EventID)
			assert.Equal(t, test.eventType, event.EventType)
			assert.Equal(t, "cli_test_app", event.AppID)
			assert.Equal(t, "tenant_test", event.TenantKey)
			assert.Equal(t, raw, event.Raw)
			assert.Nil(t, event.Message)
			assert.Nil(t, event.Card)
			require.NotNil(t, event.Chat)
			assert.Equal(t, test.want, *event.Chat)
		})
	}
}

func TestNormalizeChatLifecycleTolerantShapes(t *testing.T) {
	t.Parallel()
	externalTrue := true
	externalFalse := false
	tests := []struct {
		name      string
		eventType string
		event     map[string]any
		want      ChatLifecycle
	}{
		{
			name:      "operator object and chat_name",
			eventType: "im.chat.updated_v1",
			event: map[string]any{
				"chat_id":   "oc_group",
				"operator":  map[string]any{"open_id": "ou_operator", "union_id": "on_operator"},
				"chat_name": "team room",
				"chat_mode": "topic",
				"chat_type": "public",
			},
			want: ChatLifecycle{
				EventType:       "im.chat.updated_v1",
				ChatID:          "oc_group",
				OperatorOpenID:  "ou_operator",
				OperatorUnionID: "on_operator",
				Name:            "team room",
				ChatMode:        "topic",
				ChatType:        "public",
			},
		},
		{
			name:      "operator_id as a bare open id",
			eventType: "im.chat.disbanded_v1",
			event:     map[string]any{"chat_id": "oc_group", "operator_id": "ou_operator"},
			want: ChatLifecycle{
				EventType:      "im.chat.disbanded_v1",
				ChatID:         "oc_group",
				OperatorOpenID: "ou_operator",
			},
		},
		{
			name:      "after_change provides name and external",
			eventType: "im.chat.updated_v1",
			event: map[string]any{
				"chat_id": "oc_group",
				"before_change": map[string]any{
					"name":     "old name",
					"external": false,
				},
				"after_change": map[string]any{
					"name":     "new name",
					"external": true,
				},
			},
			want: ChatLifecycle{
				EventType: "im.chat.updated_v1",
				ChatID:    "oc_group",
				Name:      "new name",
				External:  &externalTrue,
			},
		},
		{
			name:      "before_change is the fallback for external",
			eventType: "im.chat.updated_v1",
			event: map[string]any{
				"chat_id": "oc_group",
				"before_change": map[string]any{
					"name":     "unchanged name",
					"external": false,
				},
			},
			want: ChatLifecycle{
				EventType: "im.chat.updated_v1",
				ChatID:    "oc_group",
				Name:      "unchanged name",
				External:  &externalFalse,
			},
		},
		{
			name:      "top-level fields win over change objects",
			eventType: "im.chat.updated_v1",
			event: map[string]any{
				"chat_id":      "oc_group",
				"name":         "top name",
				"chat_name":    "other name",
				"chat_mode":    "group",
				"chat_type":    "private",
				"external":     true,
				"after_change": map[string]any{"name": "new name", "external": false},
			},
			want: ChatLifecycle{
				EventType: "im.chat.updated_v1",
				ChatID:    "oc_group",
				Name:      "top name",
				ChatMode:  "group",
				ChatType:  "private",
				External:  &externalTrue,
			},
		},
		{
			name:      "non-boolean external is ignored",
			eventType: "im.chat.updated_v1",
			event: map[string]any{
				"chat_id":  "oc_group",
				"external": "true",
			},
			want: ChatLifecycle{EventType: "im.chat.updated_v1", ChatID: "oc_group"},
		},
		{
			name:      "non-boolean top-level external falls back to after_change",
			eventType: "im.chat.updated_v1",
			event: map[string]any{
				"chat_id":      "oc_group",
				"external":     "yes",
				"after_change": map[string]any{"external": true},
			},
			want: ChatLifecycle{
				EventType: "im.chat.updated_v1",
				ChatID:    "oc_group",
				External:  &externalTrue,
			},
		},
		{
			name:      "user added accepts every users entry shape",
			eventType: "im.chat.member.user.added_v1",
			event: map[string]any{
				"chat_id": "oc_group",
				"users": []any{
					map[string]any{"user_id": map[string]any{"open_id": "ou_nested"}},
					map[string]any{"open_id": "ou_direct"},
					map[string]any{"user_id": "ou_string"},
					map[string]any{"name": "no id"},
					"ou_bare",
					42,
					map[string]any{"user_id": map[string]any{"union_id": "on_only"}},
				},
			},
			want: ChatLifecycle{
				EventType:        "im.chat.member.user.added_v1",
				ChatID:           "oc_group",
				AddedUserOpenIDs: []string{"ou_nested", "ou_direct", "ou_string", "ou_bare"},
			},
		},
		{
			name:      "user deleted merges users and id lists without duplicates",
			eventType: "im.chat.member.user.deleted_v1",
			event: map[string]any{
				"chat_id": "oc_group",
				"users": []any{
					map[string]any{"user_id": map[string]any{"open_id": "ou_a"}},
					map[string]any{"open_id": "ou_b"},
				},
				"user_id_list": []any{"ou_c", "ou_a", 7},
				"open_id_list": []any{"ou_d", "ou_c"},
			},
			want: ChatLifecycle{
				EventType:          "im.chat.member.user.deleted_v1",
				ChatID:             "oc_group",
				RemovedUserOpenIDs: []string{"ou_a", "ou_b", "ou_c", "ou_d"},
			},
		},
		{
			name:      "user withdrawn reads the top-level open id list",
			eventType: "im.chat.member.user.withdrawn_v1",
			event: map[string]any{
				"chat_id":      "oc_group",
				"open_id_list": []string{"ou_withdrawn"},
			},
			want: ChatLifecycle{
				EventType:          "im.chat.member.user.withdrawn_v1",
				ChatID:             "oc_group",
				RemovedUserOpenIDs: []string{"ou_withdrawn"},
			},
		},
		{
			name:      "bot membership events do not claim user changes",
			eventType: "im.chat.member.bot.added_v1",
			event: map[string]any{
				"chat_id": "oc_group",
				"users":   []any{map[string]any{"open_id": "ou_member"}},
			},
			want: ChatLifecycle{
				EventType: "im.chat.member.bot.added_v1",
				ChatID:    "oc_group",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			raw, err := json.Marshal(map[string]any{
				"schema": "2.0",
				"header": map[string]any{
					"event_id":   "evt_" + test.eventType,
					"event_type": test.eventType,
					"tenant_key": "tenant_test",
					"app_id":     "cli_test_app",
				},
				"event": test.event,
			})
			require.NoError(t, err)
			event, err := Normalize(test.eventType, raw, "ou_bot")
			require.NoError(t, err)
			assert.Equal(t, EventChatLifecycle, event.Kind)
			require.NotNil(t, event.Chat)
			assert.Equal(t, test.want, *event.Chat)
		})
	}
}

func TestNormalizeChatLifecycleWithoutChatIDDoesNotFail(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		event map[string]any
	}{
		{name: "empty event object", event: map[string]any{}},
		{
			name: "operator and name only",
			event: map[string]any{
				"operator_id": map[string]any{"open_id": "ou_owner"},
				"name":        "nameless chat",
			},
		},
		{name: "empty chat id", event: map[string]any{"chat_id": ""}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			raw, err := json.Marshal(map[string]any{
				"schema": "2.0",
				"header": map[string]any{
					"event_id":   "evt_chat_updated",
					"event_type": "im.chat.updated_v1",
					"tenant_key": "tenant_test",
					"app_id":     "cli_test_app",
				},
				"event": test.event,
			})
			require.NoError(t, err)
			event, err := Normalize("im.chat.updated_v1", raw, "ou_bot")
			require.NoError(t, err)
			assert.Equal(t, EventChatLifecycle, event.Kind)
			require.NotNil(t, event.Chat)
			assert.Empty(t, event.Chat.ChatID)
			assert.Equal(t, raw, event.Raw)
		})
	}
}

func TestNormalizeChatLifecycleRejectsMalformedBodies(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		eventType string
		raw       string
	}{
		{name: "malformed json", eventType: "im.chat.updated_v1", raw: `{"header":`},
		{name: "non-object root", eventType: "im.chat.updated_v1", raw: `["im.chat.updated_v1"]`},
		{name: "missing event body", eventType: "im.chat.updated_v1", raw: `{"schema":"2.0","header":{"event_type":"im.chat.updated_v1"}}`},
		{name: "null event body", eventType: "im.chat.updated_v1", raw: `{"schema":"2.0","header":{"event_type":"im.chat.updated_v1"},"event":null}`},
		{name: "non-object event body", eventType: "im.chat.updated_v1", raw: `{"schema":"2.0","header":{"event_type":"im.chat.updated_v1"},"event":"oops"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			event, err := Normalize(test.eventType, []byte(test.raw), "ou_bot")
			require.Error(t, err)
			assert.Nil(t, event)
		})
	}
}
