package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel"
)

// newTestAdapter builds an adapter over a test HTTP server. The bot open id is
// optional; Normalize takes it from the BotIdentity argument.
func newTestAdapter(t *testing.T, handler http.HandlerFunc) *Adapter {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewAdapter(Config{
		AppID:      "cli_test",
		AppSecret:  "secret_test",
		BaseDomain: server.URL,
		HTTPClient: server.Client(),
	})
}

func tokenOnly(t *testing.T, w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != tokenPath {
		return false
	}
	writeJSON(t, w, tokenOK())
	return true
}

func TestAdapterNormalizeGroupMessageFixture(t *testing.T) {
	t.Parallel()
	adapter := NewAdapter(Config{})
	raw := readFixture(t, "group_at_bot_message.json")
	event, err := adapter.Normalize("", raw, channel.BotIdentity{ChannelLocalID: "ou_bot"})
	require.NoError(t, err)
	require.NotNil(t, event)

	assert.Equal(t, channel.EventMessage, event.Kind)
	assert.Equal(t, "evt_group_at_bot_message", event.EventID)
	assert.Equal(t, eventTypeMessage, event.EventType)
	assert.Equal(t, "cli_test_app", event.AppID)
	assert.Equal(t, "tenant_test", event.Issuer)

	require.NotNil(t, event.Message)
	message := event.Message
	assert.Equal(t, "om_group_at_bot", message.MessageID)
	assert.Equal(t, "oc_group", message.ChatID)
	assert.Equal(t, channel.ChatTypeGroup, message.ChatType)
	assert.Equal(t, "text", message.MessageType)
	assert.Equal(t, "@quality-agent-test b0 at msg", message.Text)
	assert.True(t, message.MentionedBot)
	assert.Equal(t, channel.Sender{
		Key: channel.IdentityKey{
			Provider: channel.ProviderFeishu,
			Issuer:   "tenant_test",
			Subject:  "on_owner",
		},
		ChannelLocalID: "ou_owner",
		Kind:           channel.SenderHuman,
	}, message.Sender)

	require.Len(t, message.Mentions, 1)
	mention := message.Mentions[0]
	assert.Equal(t, "@_user_1", mention.Key)
	assert.Equal(t, "quality-agent-test", mention.Name)
	assert.Equal(t, "bot", mention.MentionedType)
	assert.Equal(t, "ou_bot", mention.User.ChannelLocalID)
	assert.Equal(t, "on_bot", mention.User.Key.Subject)
	assert.Equal(t, "tenant_test", mention.User.Key.Issuer)
	assert.Equal(t, channel.SenderBot, mention.User.Kind)
}

func TestAdapterNormalizeSanitizesVerificationTokens(t *testing.T) {
	t.Parallel()
	adapter := NewAdapter(Config{})
	raw := []byte(`{
		"schema": "2.0",
		"header": {
			"event_id": "evt_1",
			"event_type": "im.message.receive_v1",
			"token": "header-secret",
			"tenant_key": "tenant_test",
			"app_id": "cli_test_app"
		},
		"event": {
			"token": "event-secret",
			"sender": {"sender_id": {"open_id": "ou_1"}, "sender_type": "user"},
			"message": {
				"message_id": "om_1",
				"chat_id": "oc_1",
				"chat_type": "p2p",
				"message_type": "text",
				"content": "{\"text\":\"hi\"}"
			}
		}
	}`)
	event, err := adapter.Normalize("", raw, channel.BotIdentity{})
	require.NoError(t, err)
	assert.NotContains(t, string(event.Raw), "header-secret")
	assert.NotContains(t, string(event.Raw), "event-secret")
	assert.Contains(t, string(event.Raw), "evt_1")
	assert.Contains(t, string(event.Raw), "ou_1")
	assert.Contains(t, string(raw), "header-secret", "Normalize must not mutate the caller's body")
	assert.Equal(t, channel.ChatTypeDirect, event.Message.ChatType)

	sanitized := adapter.SanitizeRaw(raw)
	assert.NotContains(t, string(sanitized), "header-secret")
	assert.NotContains(t, string(sanitized), "event-secret")
	assert.Equal(t, []byte("not-json"), adapter.SanitizeRaw([]byte("not-json")), "a non-JSON body is returned unchanged")
}

func TestAdapterNormalizeCardActionAndChatLifecycle(t *testing.T) {
	t.Parallel()
	adapter := NewAdapter(Config{})

	cardEvent, err := adapter.Normalize("", readFixture(t, "card_action_click_1.json"), channel.BotIdentity{})
	require.NoError(t, err)
	require.NotNil(t, cardEvent)
	assert.Equal(t, channel.EventCardAction, cardEvent.Kind)
	assert.Equal(t, "tenant_test", cardEvent.Issuer)
	assert.NotContains(t, string(cardEvent.Raw), "REDACTED", "the card callback token must be stripped")
	require.NotNil(t, cardEvent.Card)
	assert.Equal(t, "ou_owner", cardEvent.Card.Operator.ChannelLocalID)
	assert.Equal(t, "on_owner", cardEvent.Card.Operator.Key.Subject)
	assert.Equal(t, channel.SenderHuman, cardEvent.Card.Operator.Kind)
	assert.Equal(t, "tenant_test", cardEvent.Card.Operator.Key.Issuer)
	assert.Equal(t, "oc_group", cardEvent.Card.ChatID)
	assert.Equal(t, "om_card_1", cardEvent.Card.MessageID)
	assert.Equal(t, map[string]any{"sent_at": float64(1797748753), "spike": "approve"}, cardEvent.Card.ActionValue)

	tests := []struct {
		fixture      string
		wantKind     channel.ChatLifecycleKind
		wantAdded    int
		wantRemoved  int
		wantExternal bool
	}{
		{fixture: "chat_member_bot_added.json", wantKind: channel.ChatLifecycleBotAdded},
		{fixture: "chat_member_bot_deleted.json", wantKind: channel.ChatLifecycleBotRemoved},
		{fixture: "chat_updated.json", wantKind: channel.ChatLifecycleUpdated, wantExternal: true},
		{fixture: "chat_disbanded.json", wantKind: channel.ChatLifecycleDisbanded},
		{fixture: "chat_member_user_added.json", wantKind: channel.ChatLifecycleUserAdded, wantAdded: 2},
		{fixture: "chat_member_user_deleted.json", wantKind: channel.ChatLifecycleUserRemoved, wantRemoved: 1},
	}
	for _, test := range tests {
		t.Run(test.fixture, func(t *testing.T) {
			t.Parallel()
			event, normalizeErr := adapter.Normalize("", readFixture(t, test.fixture), channel.BotIdentity{})
			require.NoError(t, normalizeErr)
			require.NotNil(t, event)
			assert.Equal(t, channel.EventChatLifecycle, event.Kind)
			require.NotNil(t, event.Chat)
			assert.Equal(t, test.wantKind, event.Chat.Kind)
			assert.Equal(t, "oc_group", event.Chat.ChatID)
			assert.Equal(t, "tenant_test", event.Issuer)
			assert.Equal(t, "ou_owner", event.Chat.Operator.ChannelLocalID)
			assert.Equal(t, "on_owner", event.Chat.Operator.Key.Subject)
			assert.Len(t, event.Chat.AddedUsers, test.wantAdded)
			assert.Len(t, event.Chat.RemovedUsers, test.wantRemoved)
			assert.Equal(t, test.wantExternal, event.Chat.External)
			for _, user := range slices.Concat(event.Chat.AddedUsers, event.Chat.RemovedUsers) {
				assert.Equal(t, channel.ProviderFeishu, user.Key.Provider)
				assert.Equal(t, "tenant_test", user.Key.Issuer)
				assert.NotEmpty(t, user.ChannelLocalID)
				assert.Equal(t, channel.SenderHuman, user.Kind)
			}
		})
	}
}

func TestAdapterNormalizeUnknownChatEventKeepsUnknownKind(t *testing.T) {
	t.Parallel()
	adapter := NewAdapter(Config{})
	raw := []byte(`{
		"schema": "2.0",
		"header": {"event_id": "evt_unknown", "event_type": "im.chat.some_new_event_v1", "tenant_key": "tenant_test"},
		"event": {"chat_id": "oc_group"}
	}`)
	event, err := adapter.Normalize("", raw, channel.BotIdentity{})
	require.NoError(t, err)
	assert.Equal(t, channel.EventChatLifecycle, event.Kind)
	require.NotNil(t, event.Chat)
	assert.Equal(t, channel.ChatLifecycleUnknown, event.Chat.Kind)
	assert.Equal(t, "oc_group", event.Chat.ChatID)
}

func TestAdapterSendTextNewAndReply(t *testing.T) {
	t.Parallel()
	type sentMessage struct {
		receiveID string
		msgType   string
		content   string
		uuid      string
		inThread  bool
	}
	var mu sync.Mutex
	var sent []sentMessage
	adapter := newTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case tokenOnly(t, w, r):
		case r.Method == http.MethodPost && r.URL.Path == messagePath:
			var body struct {
				ReceiveID string `json:"receive_id"`
				MsgType   string `json:"msg_type"`
				Content   string `json:"content"`
				UUID      string `json:"uuid"`
			}
			require.NoError(t, json.Unmarshal(readRequestBody(t, r), &body))
			mu.Lock()
			sent = append(sent, sentMessage{receiveID: body.ReceiveID, msgType: body.MsgType, content: body.Content, uuid: body.UUID})
			mu.Unlock()
			writeJSON(t, w, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{"message_id": "om_new"}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/reply"):
			var body struct {
				MsgType       string `json:"msg_type"`
				Content       string `json:"content"`
				UUID          string `json:"uuid"`
				ReplyInThread bool   `json:"reply_in_thread"`
			}
			require.NoError(t, json.Unmarshal(readRequestBody(t, r), &body))
			mu.Lock()
			sent = append(sent, sentMessage{
				receiveID: strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, messagePath+"/"), "/reply"),
				msgType:   body.MsgType,
				content:   body.Content,
				uuid:      body.UUID,
				inThread:  body.ReplyInThread,
			})
			mu.Unlock()
			writeJSON(t, w, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{"message_id": "om_reply"}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	messageID, err := adapter.Send(t.Context(), channel.SendRequest{
		ChatID:         "oc_1",
		Text:           "**hello**",
		IdempotencyKey: "uuid-1",
	})
	require.NoError(t, err)
	assert.Equal(t, "om_new", messageID)

	messageID, err = adapter.Send(t.Context(), channel.SendRequest{
		ChatID:         "oc_1",
		ReplyTo:        "om_parent",
		InThread:       true,
		Text:           "reply text",
		IdempotencyKey: "uuid-2",
	})
	require.NoError(t, err)
	assert.Equal(t, "om_reply", messageID)

	require.Len(t, sent, 2)
	assert.Equal(t, "oc_1", sent[0].receiveID)
	assert.Equal(t, "post", sent[0].msgType)
	assert.Equal(t, "uuid-1", sent[0].uuid)
	assert.Equal(t, "**hello**", postMarkdown(t, sent[0].content))

	assert.Equal(t, "om_parent", sent[1].receiveID)
	assert.Equal(t, "post", sent[1].msgType)
	assert.Equal(t, "uuid-2", sent[1].uuid)
	assert.True(t, sent[1].inThread)
	assert.Equal(t, "reply text", postMarkdown(t, sent[1].content))
}

// postMarkdown extracts the single md node of a Feishu rich-text post body.
func postMarkdown(t *testing.T, content string) string {
	t.Helper()
	var post struct {
		ZhCN struct {
			Content [][]struct {
				Tag  string `json:"tag"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"zh_cn"`
	}
	require.NoError(t, json.Unmarshal([]byte(content), &post))
	require.Len(t, post.ZhCN.Content, 1)
	require.Len(t, post.ZhCN.Content[0], 1)
	require.Equal(t, "md", post.ZhCN.Content[0][0].Tag)
	return post.ZhCN.Content[0][0].Text
}

func TestAdapterSendCardReplyAndUpdateCard(t *testing.T) {
	t.Parallel()
	spec := channel.CardSpec{
		Title: "Action approval needed",
		Tone:  channel.CardToneWarning,
		Lines: []string{"Summary line", "Requested by Bob."},
		Link:  &channel.CardLink{Text: "Open in metaxisdata", URL: "https://app.example/approvals/a1"},
		Buttons: []channel.CardButton{
			{Label: "Approve", Style: channel.CardButtonPrimary, Payload: map[string]any{"kind": "quality_agent_action_approval", "approval": "a1", "decision": "approve"}},
			{Label: "Deny", Style: channel.CardButtonDanger, Payload: map[string]any{"kind": "quality_agent_action_approval", "approval": "a1", "decision": "deny"}},
		},
	}
	var mu sync.Mutex
	var (
		createContent string
		createChatID  string
		replyContent  string
		replyTarget   string
		replyInThread bool
		updateContent string
		updateTarget  string
	)
	adapter := newTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case tokenOnly(t, w, r):
		case r.Method == http.MethodPost && r.URL.Path == messagePath:
			var body struct {
				ReceiveID string `json:"receive_id"`
				MsgType   string `json:"msg_type"`
				Content   string `json:"content"`
			}
			require.NoError(t, json.Unmarshal(readRequestBody(t, r), &body))
			require.Equal(t, "interactive", body.MsgType)
			mu.Lock()
			createContent = body.Content
			createChatID = body.ReceiveID
			mu.Unlock()
			writeJSON(t, w, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{"message_id": "om_card"}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/reply"):
			var body struct {
				MsgType       string `json:"msg_type"`
				Content       string `json:"content"`
				ReplyInThread bool   `json:"reply_in_thread"`
			}
			require.NoError(t, json.Unmarshal(readRequestBody(t, r), &body))
			require.Equal(t, "interactive", body.MsgType)
			mu.Lock()
			replyContent = body.Content
			replyTarget = strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, messagePath+"/"), "/reply")
			replyInThread = body.ReplyInThread
			mu.Unlock()
			writeJSON(t, w, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{"message_id": "om_card_reply"}})
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, messagePath+"/"):
			var body struct {
				Content string `json:"content"`
			}
			require.NoError(t, json.Unmarshal(readRequestBody(t, r), &body))
			mu.Lock()
			updateContent = body.Content
			updateTarget = strings.TrimPrefix(r.URL.Path, messagePath+"/")
			mu.Unlock()
			writeJSON(t, w, map[string]any{"code": 0, "msg": "ok"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	messageID, err := adapter.Send(t.Context(), channel.SendRequest{ChatID: "oc_1", Card: &spec, IdempotencyKey: "uuid-card"})
	require.NoError(t, err)
	assert.Equal(t, "om_card", messageID)
	require.NotEmpty(t, createContent)
	assert.Equal(t, "oc_1", createChatID)

	updated := spec
	updated.Title = "Action executed"
	updated.Tone = channel.CardToneSuccess
	updated.Buttons = nil
	messageID, err = adapter.Send(t.Context(), channel.SendRequest{ChatID: "oc_1", ReplyTo: "om_parent", InThread: true, Card: &updated})
	require.NoError(t, err)
	assert.Equal(t, "om_card_reply", messageID)
	require.NotEmpty(t, replyContent)
	assert.Equal(t, "om_parent", replyTarget)
	assert.True(t, replyInThread)

	require.NoError(t, adapter.UpdateCard(t.Context(), channel.CardUpdate{MessageID: "om_card", Card: updated}))
	assert.Equal(t, "om_card", updateTarget)
	require.NotEmpty(t, updateContent)

	var created struct {
		Header struct {
			Title    struct{ Content string } `json:"title"`
			Template string                   `json:"template"`
		} `json:"header"`
		Elements []map[string]any `json:"elements"`
	}
	require.NoError(t, json.Unmarshal([]byte(createContent), &created))
	assert.Equal(t, "Action approval needed", created.Header.Title.Content)
	assert.Equal(t, "orange", created.Header.Template)
	require.Len(t, created.Elements, 3)
	action := created.Elements[2]
	actions, ok := action["actions"].([]any)
	require.True(t, ok)
	require.Len(t, actions, 2)
	first, ok := actions[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "primary", first["type"])
	assert.Equal(t, map[string]any{"kind": "quality_agent_action_approval", "approval": "a1", "decision": "approve"}, first["value"])

	var updatedCard struct {
		Header struct {
			Template string `json:"template"`
		} `json:"header"`
		Elements []map[string]any `json:"elements"`
	}
	require.NoError(t, json.Unmarshal([]byte(updateContent), &updatedCard))
	assert.Equal(t, "green", updatedCard.Header.Template)
	assert.Len(t, updatedCard.Elements, 2, "a decided card has no action element")
}

func TestAdapterSendFileUploadsAndReplies(t *testing.T) {
	t.Parallel()
	content := []byte("name,score\nalice,10\n")
	var (
		mu            sync.Mutex
		uploadedName  string
		uploadedData  []byte
		uploadType    string
		fileMessages  []string
		sentUUIDs     []string
		replyTarget   string
		replyInThread bool
	)
	adapter := newTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case tokenOnly(t, w, r):
		case r.Method == http.MethodPost && r.URL.Path == filesPath:
			mu.Lock()
			uploadType = r.Header.Get("Content-Type")
			body := readRequestBody(t, r)
			mu.Unlock()
			mediaType, params, err := mime.ParseMediaType(uploadType)
			require.NoError(t, err)
			require.Equal(t, "multipart/form-data", mediaType)
			form, err := multipart.NewReader(bytes.NewReader(body), params["boundary"]).ReadForm(int64(len(body)))
			require.NoError(t, err)
			t.Cleanup(func() { _ = form.RemoveAll() })
			require.Equal(t, []string{"stream"}, form.Value["file_type"])
			require.Equal(t, []string{"report.csv"}, form.Value["file_name"])
			require.Len(t, form.File["file"], 1)
			part := form.File["file"][0]
			file, err := part.Open()
			require.NoError(t, err)
			data, err := io.ReadAll(file)
			require.NoError(t, err)
			require.NoError(t, file.Close())
			mu.Lock()
			uploadedName = part.Filename
			uploadedData = data
			mu.Unlock()
			writeJSON(t, w, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{"file_key": "file_key_1"}})
		case r.Method == http.MethodPost && r.URL.Path == messagePath:
			var body struct {
				MsgType string `json:"msg_type"`
				Content string `json:"content"`
				UUID    string `json:"uuid"`
			}
			require.NoError(t, json.Unmarshal(readRequestBody(t, r), &body))
			require.Equal(t, "file", body.MsgType)
			mu.Lock()
			fileMessages = append(fileMessages, body.Content)
			sentUUIDs = append(sentUUIDs, body.UUID)
			mu.Unlock()
			writeJSON(t, w, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{"message_id": "om_file"}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/reply"):
			var body struct {
				MsgType       string `json:"msg_type"`
				Content       string `json:"content"`
				UUID          string `json:"uuid"`
				ReplyInThread bool   `json:"reply_in_thread"`
			}
			require.NoError(t, json.Unmarshal(readRequestBody(t, r), &body))
			require.Equal(t, "file", body.MsgType)
			mu.Lock()
			replyTarget = strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, messagePath+"/"), "/reply")
			replyInThread = body.ReplyInThread
			fileMessages = append(fileMessages, body.Content)
			sentUUIDs = append(sentUUIDs, body.UUID)
			mu.Unlock()
			writeJSON(t, w, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{"message_id": "om_file_reply"}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	messageID, err := adapter.Send(t.Context(), channel.SendRequest{
		ChatID:         "oc_1",
		File:           &channel.FileUpload{Name: "report.csv", Data: content},
		IdempotencyKey: "uuid-file",
	})
	require.NoError(t, err)
	assert.Equal(t, "om_file", messageID)

	messageID, err = adapter.Send(t.Context(), channel.SendRequest{
		ChatID:         "oc_1",
		ReplyTo:        "om_parent",
		InThread:       true,
		File:           &channel.FileUpload{Name: "report.csv", Data: content},
		IdempotencyKey: "uuid-file-reply",
	})
	require.NoError(t, err)
	assert.Equal(t, "om_file_reply", messageID)

	assert.Equal(t, "report.csv", uploadedName)
	assert.Equal(t, content, uploadedData)
	require.Len(t, fileMessages, 2)
	assert.JSONEq(t, `{"file_key":"file_key_1"}`, fileMessages[0])
	assert.JSONEq(t, `{"file_key":"file_key_1"}`, fileMessages[1])
	assert.Equal(t, []string{"uuid-file", "uuid-file-reply"}, sentUUIDs)
	assert.Equal(t, "om_parent", replyTarget)
	assert.True(t, replyInThread)
}

func TestAdapterSendRejectsInvalidFileBeforeTouchingTheNetwork(t *testing.T) {
	t.Parallel()
	adapter := newTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("an invalid file must not reach the network: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	})
	for _, file := range []*channel.FileUpload{
		{Name: "  ", Data: []byte("x")},
		{Name: "a.txt"},
	} {
		_, err := adapter.Send(t.Context(), channel.SendRequest{ChatID: "oc_1", File: file})
		require.Error(t, err)
		assert.Equal(t, channel.ErrorKindInvalid, channel.ErrorKindOf(err))
		assert.False(t, channel.IsRetryable(err))
	}
}

func TestAdapterChatInfoAndListChats(t *testing.T) {
	t.Parallel()
	adapter := newTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		case "/open-apis/im/v1/chats/oc_group":
			assert.Equal(t, http.MethodGet, r.Method)
			assert.Equal(t, "open_id", r.URL.Query().Get("user_id_type"))
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"data": map[string]any{
					"name":        "test group",
					"chat_mode":   "group",
					"chat_type":   "private",
					"owner_id":    "ou_owner",
					"external":    false,
					"user_count":  "3",
					"bot_count":   "1",
					"chat_status": "normal",
				},
			})
		case "/open-apis/im/v1/chats/oc_dissolved":
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"data": map[string]any{
					"name":        "gone group",
					"chat_mode":   "topic",
					"chat_type":   "public",
					"owner_id":    "ou_owner",
					"external":    true,
					"chat_status": "dissolved",
				},
			})
		case "/open-apis/im/v1/chats":
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"data": map[string]any{
					"items": []map[string]any{
						{"chat_id": "oc_group", "name": "test group", "chat_mode": "group", "chat_type": "private", "owner_id": "ou_owner", "user_count": "3", "bot_count": "1", "chat_status": "normal"},
						{"chat_id": "oc_ext", "name": "external group", "chat_mode": "topic", "chat_type": "public", "owner_id": "ou_owner_2", "external": true, "user_count": 12, "bot_count": 2, "chat_status": "normal"},
					},
					"has_more": false,
				},
			})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	owner := channel.Sender{
		Key:            channel.IdentityKey{Provider: channel.ProviderFeishu},
		ChannelLocalID: "ou_owner",
		Kind:           channel.SenderHuman,
	}
	info, err := adapter.ChatInfo(t.Context(), "oc_group")
	require.NoError(t, err)
	assert.Equal(t, &channel.ChatInfo{
		ChatID:    "oc_group",
		Name:      "test group",
		Mode:      "group",
		Type:      "private",
		Owner:     owner,
		UserCount: 3,
		BotCount:  1,
	}, info)

	dissolved, err := adapter.ChatInfo(t.Context(), "oc_dissolved")
	require.NoError(t, err)
	assert.True(t, dissolved.External)
	assert.True(t, dissolved.Dissolved)
	assert.Equal(t, "topic", dissolved.Mode)

	chats, err := adapter.ListChats(t.Context())
	require.NoError(t, err)
	require.Len(t, chats, 2)
	assert.Equal(t, "oc_group", chats[0].ChatID)
	assert.False(t, chats[0].External)
	assert.Equal(t, "oc_ext", chats[1].ChatID)
	assert.True(t, chats[1].External)
	assert.Equal(t, "ou_owner_2", chats[1].Owner.ChannelLocalID)
	assert.Equal(t, 12, chats[1].UserCount)
	assert.Equal(t, 2, chats[1].BotCount)
}

func TestAdapterChatErrorsClassifyForBindingDecisions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name            string
		status          int
		body            map[string]any
		header          map[string]string
		wantKind        channel.ErrorKind
		wantRetryable   bool
		wantRetryAfter  time.Duration
		wantReason      channel.ErrorKind
		wantUnavailable bool
		wantContains    string
	}{
		{
			name:            "dissolved chat",
			status:          http.StatusBadRequest,
			body:            map[string]any{"code": 232009, "msg": "chat dissolved"},
			wantKind:        channel.ErrorKindChatDissolved,
			wantReason:      channel.ErrorKindChatDissolved,
			wantUnavailable: true,
			wantContains:    "feishu: code=232009 msg=chat dissolved (http 400)",
		},
		{
			name:            "invalid chat id is removed",
			status:          http.StatusBadRequest,
			body:            map[string]any{"code": 230001, "msg": "invalid container id"},
			wantKind:        channel.ErrorKindInvalid,
			wantReason:      channel.ErrorKindChatRemoved,
			wantUnavailable: true,
			wantContains:    "invalid container id",
		},
		{
			name:            "unknown API code is permanent and removed",
			status:          http.StatusBadRequest,
			body:            map[string]any{"code": 999999, "msg": "unknown rejection"},
			wantKind:        channel.ErrorKindPermanent,
			wantReason:      channel.ErrorKindChatRemoved,
			wantUnavailable: true,
		},
		{
			name:         "permission error is retried so a bad scope never revokes",
			status:       http.StatusForbidden,
			body:         map[string]any{"code": 230002, "msg": "bot not in the chat"},
			wantKind:     channel.ErrorKindPermission,
			wantReason:   channel.ErrorKindUnknown,
			wantContains: "bot not in the chat",
		},
		{
			name:           "rate limit keeps retry-after",
			status:         http.StatusTooManyRequests,
			body:           map[string]any{"code": 99991400, "msg": "rate limited"},
			header:         map[string]string{"Retry-After": "30"},
			wantKind:       channel.ErrorKindRateLimited,
			wantRetryable:  true,
			wantRetryAfter: 30 * time.Second,
			wantReason:     channel.ErrorKindUnknown,
			wantContains:   "rate limited",
		},
		{
			name:          "server error is transient",
			status:        http.StatusInternalServerError,
			body:          map[string]any{"code": 0, "msg": "internal error"},
			wantKind:      channel.ErrorKindTransient,
			wantRetryable: true,
			wantReason:    channel.ErrorKindUnknown,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			adapter := newTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				if tokenOnly(t, w, r) {
					return
				}
				for key, value := range test.header {
					w.Header().Set(key, value)
				}
				w.WriteHeader(test.status)
				writeJSON(t, w, test.body)
			})

			_, err := adapter.ChatInfo(t.Context(), "oc_group")
			require.Error(t, err)
			assert.Equal(t, test.wantKind, channel.ErrorKindOf(err))
			assert.Equal(t, test.wantRetryable, channel.IsRetryable(err))
			assert.Equal(t, test.wantRetryAfter, channel.RetryAfter(err))
			reason, unavailable := channel.ChatUnavailable(err)
			assert.Equal(t, test.wantReason, reason)
			assert.Equal(t, test.wantUnavailable, unavailable)
			if test.wantContains != "" {
				assert.Contains(t, err.Error(), test.wantContains)
			}
		})
	}
}

func TestAdapterSendErrorsKeepProviderDiagnostics(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		status         int
		body           map[string]any
		header         map[string]string
		wantKind       channel.ErrorKind
		wantRetryable  bool
		wantRetryAfter time.Duration
		wantError      string
	}{
		{
			name:      "dlp refusal",
			status:    http.StatusBadRequest,
			body:      map[string]any{"code": 230028, "msg": "sensitive content"},
			wantKind:  channel.ErrorKindDLP,
			wantError: "feishu: code=230028 msg=sensitive content (http 400)",
		},
		{
			name:      "thread unsupported",
			status:    http.StatusBadRequest,
			body:      map[string]any{"code": 230071, "msg": "thread unsupported"},
			wantKind:  channel.ErrorKindThreadUnsupported,
			wantError: "feishu: code=230071 msg=thread unsupported (http 400)",
		},
		{
			name:           "rate limited with retry-after",
			status:         http.StatusTooManyRequests,
			body:           map[string]any{"code": 99991400, "msg": "rate limited"},
			header:         map[string]string{"Retry-After": "7"},
			wantKind:       channel.ErrorKindRateLimited,
			wantRetryable:  true,
			wantRetryAfter: 7 * time.Second,
			wantError:      "feishu: code=99991400 msg=rate limited (http 429)",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			adapter := newTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				if tokenOnly(t, w, r) {
					return
				}
				for key, value := range test.header {
					w.Header().Set(key, value)
				}
				w.WriteHeader(test.status)
				writeJSON(t, w, test.body)
			})

			_, err := adapter.Send(t.Context(), channel.SendRequest{ChatID: "oc_1", Text: "hello"})
			require.Error(t, err)
			assert.Equal(t, test.wantKind, channel.ErrorKindOf(err))
			assert.Equal(t, test.wantRetryable, channel.IsRetryable(err))
			assert.Equal(t, test.wantRetryAfter, channel.RetryAfter(err))
			assert.Equal(t, test.wantError, err.Error())
		})
	}
}

func TestAdapterBotInfo(t *testing.T) {
	t.Parallel()
	adapter := newTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		case "/open-apis/bot/v3/info":
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"bot": map[string]any{
					"app_name":        "quality-agent",
					"open_id":         "ou_bot",
					"activate_status": 2,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	bot, err := adapter.BotInfo(t.Context())
	require.NoError(t, err)
	assert.Equal(t, channel.BotIdentity{
		Provider:       channel.ProviderFeishu,
		ChannelLocalID: "ou_bot",
		DisplayName:    "quality-agent",
	}, bot)

	failing := newTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if tokenOnly(t, w, r) {
			return
		}
		w.WriteHeader(http.StatusForbidden)
		writeJSON(t, w, map[string]any{"code": 99991672, "msg": "missing scope"})
	})
	_, err = failing.BotInfo(t.Context())
	require.Error(t, err)
	assert.Equal(t, channel.ErrorKindPermission, channel.ErrorKindOf(err))
	assert.Contains(t, err.Error(), "missing scope")
}

func TestAdapterStartValidatesInputsAndStopsCleanly(t *testing.T) {
	t.Parallel()
	require.Error(t, NewAdapter(Config{}).Start(context.Background(), nil))

	tests := []struct {
		name string
		cfg  Config
	}{
		{name: "bot open id configured", cfg: Config{AppID: "cli_test", AppSecret: "secret_test", BotOpenID: "ou_bot"}},
		{name: "bot open id resolved at startup", cfg: Config{AppID: "cli_test", AppSecret: "secret_test"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			require.NoError(t, NewAdapter(test.cfg).Start(ctx, func(context.Context, *channel.Event) {}))
		})
	}
}

func TestAdapterConnectionHooksChainWithConfigCallbacks(t *testing.T) {
	t.Parallel()
	plain := NewAdapter(Config{})
	ready, failed := plain.connectionHooks()
	assert.Nil(t, ready)
	assert.Nil(t, failed)

	var (
		mu            sync.Mutex
		configReady   int
		configFailed  int
		hookReady     int
		hookFailed    int
		observedError error
	)
	adapter := NewAdapter(Config{
		OnReady: func() {
			mu.Lock()
			configReady++
			mu.Unlock()
		},
		OnError: func(error) {
			mu.Lock()
			configFailed++
			mu.Unlock()
		},
	})
	adapter.SetConnectionHooks(channel.ConnectionCallbacks{
		OnReady: func() {
			mu.Lock()
			hookReady++
			mu.Unlock()
		},
		OnError: func(err error) {
			mu.Lock()
			hookFailed++
			observedError = err
			mu.Unlock()
		},
	})
	ready, failed = adapter.connectionHooks()
	require.NotNil(t, ready)
	require.NotNil(t, failed)
	ready()
	boom := errors.New("connection closed")
	failed(boom)

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, 1, configReady)
	assert.Equal(t, 1, hookReady)
	assert.Equal(t, 1, configFailed)
	assert.Equal(t, 1, hookFailed)
	assert.Equal(t, boom, observedError)
}

func TestRenderCardMatchesTheApprovalCardLayout(t *testing.T) {
	t.Parallel()
	spec := channel.CardSpec{
		Title: "Action approval needed",
		Tone:  channel.CardToneWarning,
		Lines: []string{"Summary line", "Requested by Bob."},
		Link:  &channel.CardLink{Text: "Open in metaxisdata", URL: "https://app.example/approvals/a1"},
		Buttons: []channel.CardButton{
			{Label: "Approve", Style: channel.CardButtonPrimary, Payload: map[string]any{"kind": "quality_agent_action_approval", "approval": "a1", "decision": "approve"}},
			{Label: "Deny", Style: channel.CardButtonDanger, Payload: map[string]any{"kind": "quality_agent_action_approval", "approval": "a1", "decision": "deny"}},
		},
	}
	rendered, err := RenderCard(spec)
	require.NoError(t, err)
	expected := map[string]any{
		"config": map[string]any{"wide_screen_mode": true, "update_multi": true},
		"header": map[string]any{
			"title":    map[string]any{"tag": "plain_text", "content": "Action approval needed"},
			"template": "orange",
		},
		"elements": []any{
			map[string]any{"tag": "div", "text": map[string]any{"tag": "plain_text", "content": "Summary line\nRequested by Bob."}},
			map[string]any{"tag": "markdown", "content": "[Open in metaxisdata](https://app.example/approvals/a1)"},
			map[string]any{"tag": "action", "actions": []any{
				map[string]any{
					"tag":   "button",
					"type":  "primary",
					"text":  map[string]any{"tag": "plain_text", "content": "Approve"},
					"value": map[string]any{"kind": "quality_agent_action_approval", "approval": "a1", "decision": "approve"},
				},
				map[string]any{
					"tag":   "button",
					"type":  "danger",
					"text":  map[string]any{"tag": "plain_text", "content": "Deny"},
					"value": map[string]any{"kind": "quality_agent_action_approval", "approval": "a1", "decision": "deny"},
				},
			}},
		},
	}
	assert.JSONEq(t, mustJSON(t, expected), rendered)
}

func TestRenderCardToneAndStyleMappingAndEdgeCases(t *testing.T) {
	t.Parallel()
	tones := []struct {
		tone     channel.CardTone
		template string
	}{
		{tone: channel.CardToneNeutral, template: "grey"},
		{tone: channel.CardToneInfo, template: "blue"},
		{tone: channel.CardToneSuccess, template: "green"},
		{tone: channel.CardToneWarning, template: "orange"},
		{tone: channel.CardToneDanger, template: "red"},
	}
	for _, test := range tones {
		rendered, err := RenderCard(channel.CardSpec{Title: "Title", Tone: test.tone})
		require.NoError(t, err)
		var card struct {
			Header struct {
				Template string `json:"template"`
				Title    struct {
					Content string `json:"content"`
				} `json:"title"`
			} `json:"header"`
			Elements []map[string]any `json:"elements"`
		}
		require.NoError(t, json.Unmarshal([]byte(rendered), &card))
		assert.Equal(t, test.template, card.Header.Template)
		assert.Equal(t, "Title", card.Header.Title.Content)
		require.Len(t, card.Elements, 1, "a card without links or buttons has only the body")
	}

	styles := []struct {
		style      channel.CardButtonStyle
		buttonType string
	}{
		{style: channel.CardButtonDefault, buttonType: "default"},
		{style: channel.CardButtonPrimary, buttonType: "primary"},
		{style: channel.CardButtonDanger, buttonType: "danger"},
	}
	for _, test := range styles {
		rendered, err := RenderCard(channel.CardSpec{
			Title:   "Title",
			Buttons: []channel.CardButton{{Label: "Go", Style: test.style, Payload: map[string]any{"kind": "x"}}},
		})
		require.NoError(t, err)
		var card struct {
			Elements []map[string]any `json:"elements"`
		}
		require.NoError(t, json.Unmarshal([]byte(rendered), &card))
		require.Len(t, card.Elements, 2)
		actions, ok := card.Elements[1]["actions"].([]any)
		require.True(t, ok)
		require.Len(t, actions, 1)
		button, ok := actions[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, test.buttonType, button["type"])
		assert.Equal(t, map[string]any{"kind": "x"}, button["value"])
	}

	rendered, err := RenderCard(channel.CardSpec{
		Title: "Title",
		Link:  &channel.CardLink{Text: "  ", URL: "https://app.example/x"},
		Buttons: []channel.CardButton{
			{Label: "No payload", Style: channel.CardButtonDefault},
		},
		Lines: nil,
	})
	require.NoError(t, err)
	var card struct {
		Elements []map[string]any `json:"elements"`
	}
	require.NoError(t, json.Unmarshal([]byte(rendered), &card))
	require.Len(t, card.Elements, 3)
	assert.Equal(t, "", card.Elements[0]["text"].(map[string]any)["content"])
	assert.Equal(t, "[https://app.example/x](https://app.example/x)", card.Elements[1]["content"], "an empty link label falls back to the URL")
	actions, ok := card.Elements[2]["actions"].([]any)
	require.True(t, ok)
	button, ok := actions[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, map[string]any{}, button["value"], "a nil payload renders as an empty object")

	rendered, err = RenderCard(channel.CardSpec{Title: "Title", Link: &channel.CardLink{URL: "  "}})
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(rendered), &card))
	assert.Len(t, card.Elements, 1, "a link without a URL is skipped")

	_, err = RenderCard(channel.CardSpec{
		Title:   "Title",
		Buttons: []channel.CardButton{{Label: "Bad", Payload: map[string]any{"bad": make(chan int)}}},
	})
	require.Error(t, err)
	assert.Equal(t, channel.ErrorKindInvalid, channel.ErrorKindOf(err))
}
