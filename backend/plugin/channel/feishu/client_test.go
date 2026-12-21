package feishu

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	tokenPath   = "/open-apis/auth/v3/tenant_access_token/internal"
	messagePath = "/open-apis/im/v1/messages"
)

var testClock = time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := NewClient(Config{
		AppID:      "cli_test",
		AppSecret:  "secret_test",
		BaseDomain: server.URL,
		HTTPClient: server.Client(),
	})
	client.now = func() time.Time { return testClock }
	return client
}

func writeJSON(t *testing.T, w http.ResponseWriter, body any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	assert.NoError(t, json.NewEncoder(w).Encode(body))
}

func readRequestBody(t *testing.T, r *http.Request) []byte {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	assert.NoError(t, err)
	return body
}

func awaitSignal(t *testing.T, signal <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not happen", what)
	}
}

func tokenOK() map[string]any {
	return map[string]any{
		"code":                0,
		"msg":                 "ok",
		"tenant_access_token": "t-token-1",
		"expire":              7200,
	}
}

// tokenWaiters reports how many callers are waiting on the in-flight tenant
// token fetch, so tests can wait for them instead of sleeping.
func (c *Client) tokenWaiters() int {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.tokenFetch == nil {
		return 0
	}
	return c.tokenFetch.waiters
}

func TestConfigDefaults(t *testing.T) {
	t.Parallel()
	cfg := Config{
		AppID:       " cli_test ",
		AppSecret:   " secret ",
		BaseDomain:  "https://open.larksuite.com/",
		OAuthDomain: "https://accounts.larksuite.com/",
	}
	cfg.normalize()
	assert.Equal(t, "cli_test", cfg.AppID)
	assert.Equal(t, "secret", cfg.AppSecret)
	assert.Equal(t, "https://open.larksuite.com", cfg.BaseDomain)
	assert.Equal(t, "https://accounts.larksuite.com", cfg.OAuthDomain)

	defaults := Config{}
	defaults.normalize()
	assert.Equal(t, defaultBaseDomain, defaults.BaseDomain)
	assert.Equal(t, defaultOAuthDomain, defaults.OAuthDomain)

	client := NewClient(Config{})
	assert.Equal(t, defaultBaseDomain, client.baseDomain)
	assert.Equal(t, defaultOAuthDomain, client.cfg.OAuthDomain)
	assert.NotNil(t, client.httpClient)

	custom := &http.Client{}
	client = NewClient(Config{HTTPClient: custom})
	assert.Same(t, custom, client.httpClient)
}

func TestClientSendTextSendsExpectedRequestAndCachesToken(t *testing.T) {
	t.Parallel()
	var tokenCalls, messageCalls atomic.Int32
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			tokenCalls.Add(1)
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "application/json; charset=utf-8", r.Header.Get("Content-Type"))
			var body struct {
				AppID     string `json:"app_id"`
				AppSecret string `json:"app_secret"`
			}
			assert.NoError(t, json.Unmarshal(readRequestBody(t, r), &body))
			assert.Equal(t, "cli_test", body.AppID)
			assert.Equal(t, "secret_test", body.AppSecret)
			assert.Empty(t, r.Header.Get("Authorization"))
			writeJSON(t, w, tokenOK())
		case messagePath:
			messageCalls.Add(1)
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "chat_id", r.URL.Query().Get("receive_id_type"))
			assert.Equal(t, "Bearer t-token-1", r.Header.Get("Authorization"))
			assert.Equal(t, "application/json; charset=utf-8", r.Header.Get("Content-Type"))
			var body struct {
				ReceiveID string `json:"receive_id"`
				MsgType   string `json:"msg_type"`
				Content   string `json:"content"`
				UUID      string `json:"uuid"`
			}
			assert.NoError(t, json.Unmarshal(readRequestBody(t, r), &body))
			assert.Equal(t, "oc_group", body.ReceiveID)
			assert.Equal(t, "text", body.MsgType)
			assert.Equal(t, `{"text":"hello \"world\"\n"}`, body.Content)
			assert.Equal(t, "uuid-1", body.UUID)
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"data": map[string]any{"message_id": "om_sent_1"},
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	messageID, err := client.SendText(context.Background(), "oc_group", "hello \"world\"\n", "uuid-1")
	require.NoError(t, err)
	assert.Equal(t, "om_sent_1", messageID)

	_, err = client.SendText(context.Background(), "oc_group", "hello \"world\"\n", "uuid-1")
	require.NoError(t, err)
	assert.Equal(t, int32(1), tokenCalls.Load(), "the cached token must be reused")
	assert.Equal(t, int32(2), messageCalls.Load())
}

func TestClientCoalescesConcurrentTokenFetches(t *testing.T) {
	t.Parallel()
	const callers = 8
	var tokenCalls, messageCalls atomic.Int32
	tokenStarted := make(chan struct{})
	release := make(chan struct{})
	var startOnce, releaseOnce sync.Once
	releaseAll := func() {
		releaseOnce.Do(func() { close(release) })
	}
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			tokenCalls.Add(1)
			startOnce.Do(func() { close(tokenStarted) })
			<-release
			writeJSON(t, w, tokenOK())
		case messagePath:
			messageCalls.Add(1)
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"data": map[string]any{"message_id": "om_ok"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	t.Cleanup(releaseAll)

	start := make(chan struct{})
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			<-start
			_, err := client.SendText(context.Background(), "oc_group", "hello", "uuid")
			errs <- err
		})
	}
	close(start)
	awaitSignal(t, tokenStarted, "tenant token request")
	require.Eventually(t, func() bool { return client.tokenWaiters() == callers-1 }, 5*time.Second, time.Millisecond)
	releaseAll()
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	assert.Equal(t, int32(1), tokenCalls.Load(), "concurrent sends must share one token request")
	assert.Equal(t, int32(callers), messageCalls.Load())
}

// A leader whose own context ends must not abort the fetch other callers joined:
// they still get one shared token request and their sends succeed.
func TestClientCanceledLeaderDoesNotFailTokenWaiters(t *testing.T) {
	t.Parallel()
	var tokenCalls, messageCalls atomic.Int32
	tokenStarted := make(chan struct{})
	release := make(chan struct{})
	var startOnce, releaseOnce sync.Once
	releaseAll := func() {
		releaseOnce.Do(func() { close(release) })
	}
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			tokenCalls.Add(1)
			startOnce.Do(func() { close(tokenStarted) })
			<-release
			writeJSON(t, w, tokenOK())
		case messagePath:
			messageCalls.Add(1)
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"data": map[string]any{"message_id": "om_ok"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	t.Cleanup(releaseAll)

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	defer cancelLeader()
	leaderDone := make(chan error, 1)
	go func() {
		_, err := client.SendText(leaderCtx, "oc_group", "leader", "uuid-leader")
		leaderDone <- err
	}()
	awaitSignal(t, tokenStarted, "tenant token request")
	cancelLeader()

	followerDone := make(chan error, 1)
	go func() {
		_, err := client.SendText(context.Background(), "oc_group", "follower", "uuid-follower")
		followerDone <- err
	}()
	require.Eventually(t, func() bool { return client.tokenWaiters() == 1 }, 5*time.Second, time.Millisecond)
	releaseAll()

	require.NoError(t, <-followerDone, "the follower must still get the shared token")
	require.Error(t, <-leaderDone, "the canceled leader's own send fails")
	assert.Equal(t, int32(1), tokenCalls.Load(), "a canceled leader must not trigger a second token request")
	assert.Equal(t, int32(1), messageCalls.Load(), "only the follower's send reaches the API")
}

func TestClientRefreshesTokenBeforeExpiry(t *testing.T) {
	t.Parallel()
	var tokenCalls atomic.Int32
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			tokenCalls.Add(1)
			writeJSON(t, w, map[string]any{
				"code":                0,
				"msg":                 "ok",
				"tenant_access_token": "t-token",
				"expire":              120,
			})
		case messagePath:
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"data": map[string]any{"message_id": "om_ok"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	current := testClock
	client.now = func() time.Time { return current }

	_, err := client.SendText(context.Background(), "oc_group", "hello", "uuid-1")
	require.NoError(t, err)
	assert.Equal(t, int32(1), tokenCalls.Load())

	// A 120-second token with a 60-second safety margin stays cached until +60s.
	current = testClock.Add(59 * time.Second)
	_, err = client.SendText(context.Background(), "oc_group", "hello", "uuid-2")
	require.NoError(t, err)
	assert.Equal(t, int32(1), tokenCalls.Load())

	current = testClock.Add(61 * time.Second)
	_, err = client.SendText(context.Background(), "oc_group", "hello", "uuid-3")
	require.NoError(t, err)
	assert.Equal(t, int32(2), tokenCalls.Load())
}

func TestClientRefreshesRejectedTokenOnce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		rejectedStatus int
		rejectedBody   string
		persistent     bool
		wantMessageID  string
		wantKind       ErrorKind
	}{
		{
			name:           "invalid token code",
			rejectedStatus: http.StatusUnauthorized,
			rejectedBody:   `{"code":99991663,"msg":"tenant token invalid"}`,
			wantMessageID:  "om_retried",
		},
		{
			name:           "http 401 without a code",
			rejectedStatus: http.StatusUnauthorized,
			rejectedBody:   `{"code":0,"msg":"unauthorized"}`,
			wantMessageID:  "om_retried",
		},
		{
			name:           "persistent rejection stops after one retry",
			rejectedStatus: http.StatusUnauthorized,
			rejectedBody:   `{"code":99991663,"msg":"tenant token invalid"}`,
			persistent:     true,
			wantKind:       ErrorKindPermission,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var tokenCalls, messageCalls atomic.Int32
			var authMu sync.Mutex
			var authHeaders []string
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case tokenPath:
					number := tokenCalls.Add(1)
					token := "t-old"
					if number > 1 {
						token = "t-new"
					}
					writeJSON(t, w, map[string]any{
						"code":                0,
						"msg":                 "ok",
						"tenant_access_token": token,
						"expire":              7200,
					})
				case messagePath:
					messageCalls.Add(1)
					auth := r.Header.Get("Authorization")
					authMu.Lock()
					authHeaders = append(authHeaders, auth)
					authMu.Unlock()
					if auth == "Bearer t-old" || test.persistent {
						w.Header().Set("Content-Type", "application/json; charset=utf-8")
						w.WriteHeader(test.rejectedStatus)
						_, _ = io.WriteString(w, test.rejectedBody)
						return
					}
					writeJSON(t, w, map[string]any{
						"code": 0,
						"msg":  "ok",
						"data": map[string]any{"message_id": "om_retried"},
					})
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			})

			messageID, err := client.SendText(context.Background(), "oc_group", "hello", "uuid-1")
			if test.persistent {
				require.Error(t, err)
				assert.Empty(t, messageID)
				assert.Equal(t, test.wantKind, ClassifyError(err))
				assert.False(t, IsRetryable(err))
			} else {
				require.NoError(t, err)
				assert.Equal(t, test.wantMessageID, messageID)
			}
			assert.Equal(t, int32(2), tokenCalls.Load(), "a rejected token must be refreshed once")
			assert.Equal(t, int32(2), messageCalls.Load(), "the request must be retried exactly once")
			authMu.Lock()
			defer authMu.Unlock()
			assert.Equal(t, []string{"Bearer t-old", "Bearer t-new"}, authHeaders)
		})
	}
}

func TestClientDoesNotRefreshTokenOnPermissionError(t *testing.T) {
	t.Parallel()
	var tokenCalls, messageCalls atomic.Int32
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			tokenCalls.Add(1)
			writeJSON(t, w, tokenOK())
		case messagePath:
			messageCalls.Add(1)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"code":99991672,"msg":"missing scope"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	_, err := client.SendText(context.Background(), "oc_group", "hello", "uuid-1")
	require.Error(t, err)
	assert.Equal(t, ErrorKindPermission, ClassifyError(err))
	assert.Equal(t, int32(1), tokenCalls.Load())
	assert.Equal(t, int32(1), messageCalls.Load())
}

func TestClientSendCardAndReplyRequests(t *testing.T) {
	t.Parallel()
	cardJSON := `{"config":{"wide_screen_mode":true},"elements":[]}`
	var mu sync.Mutex
	requests := make(map[string][]byte)
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		case messagePath:
			mu.Lock()
			requests["send"] = readRequestBody(t, r)
			mu.Unlock()
			assert.Equal(t, "chat_id", r.URL.Query().Get("receive_id_type"))
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"data": map[string]any{"message_id": "om_card_sent"},
			})
		case "/open-apis/im/v1/messages/om_parent/reply":
			mu.Lock()
			requests["reply"] = readRequestBody(t, r)
			mu.Unlock()
			assert.Empty(t, r.URL.RawQuery)
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"data": map[string]any{"message_id": "om_reply_sent"},
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	messageID, err := client.SendCard(context.Background(), "oc_group", cardJSON, "uuid-card")
	require.NoError(t, err)
	assert.Equal(t, "om_card_sent", messageID)

	replyID, err := client.ReplyText(context.Background(), "om_parent", "thread reply", "uuid-reply", true)
	require.NoError(t, err)
	assert.Equal(t, "om_reply_sent", replyID)

	replyID, err = client.ReplyCard(context.Background(), "om_parent", cardJSON, "uuid-reply-card", false)
	require.NoError(t, err)
	assert.Equal(t, "om_reply_sent", replyID)

	mu.Lock()
	defer mu.Unlock()
	var sendBody map[string]any
	require.NoError(t, json.Unmarshal(requests["send"], &sendBody))
	assert.Equal(t, "oc_group", sendBody["receive_id"])
	assert.Equal(t, "interactive", sendBody["msg_type"])
	assert.Equal(t, cardJSON, sendBody["content"])
	assert.Equal(t, "uuid-card", sendBody["uuid"])
	assert.NotContains(t, sendBody, "reply_in_thread")

	// The last reply wins the map slot, so decode the reply body shape from the
	// final ReplyCard call and assert both text and card variants separately.
	var replyBody map[string]any
	require.NoError(t, json.Unmarshal(requests["reply"], &replyBody))
	assert.Equal(t, "interactive", replyBody["msg_type"])
	assert.Equal(t, cardJSON, replyBody["content"])
	assert.Equal(t, "uuid-reply-card", replyBody["uuid"])
	assert.Equal(t, false, replyBody["reply_in_thread"])
	assert.NotContains(t, replyBody, "receive_id")
}

func TestClientReplyTextRequestShape(t *testing.T) {
	t.Parallel()
	var replyBody map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		case "/open-apis/im/v1/messages/om_parent/reply":
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "Bearer t-token-1", r.Header.Get("Authorization"))
			assert.NoError(t, json.Unmarshal(readRequestBody(t, r), &replyBody))
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"data": map[string]any{"message_id": "om_reply_sent"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	replyID, err := client.ReplyText(context.Background(), "om_parent", "thread reply", "uuid-reply", true)
	require.NoError(t, err)
	assert.Equal(t, "om_reply_sent", replyID)
	assert.Equal(t, "text", replyBody["msg_type"])
	assert.Equal(t, `{"text":"thread reply"}`, replyBody["content"])
	assert.Equal(t, "uuid-reply", replyBody["uuid"])
	assert.Equal(t, true, replyBody["reply_in_thread"])
}

func TestClientSendPostAndReplyPostRequestShape(t *testing.T) {
	t.Parallel()
	markdown := "## 质量状态\n\n| 项 | 值 |\n| --- | --- |\n| 问题 | [#7439](/data-quality/issues/ws/qualityIssues/id) |\n"
	var mu sync.Mutex
	bodies := make(map[string]map[string]any)
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		case messagePath:
			var body map[string]any
			require.NoError(t, json.Unmarshal(readRequestBody(t, r), &body))
			mu.Lock()
			bodies["send"] = body
			mu.Unlock()
			writeJSON(t, w, map[string]any{
				"code": 0, "msg": "ok", "data": map[string]any{"message_id": "om_post_sent"},
			})
		case "/open-apis/im/v1/messages/om_parent/reply":
			var body map[string]any
			require.NoError(t, json.Unmarshal(readRequestBody(t, r), &body))
			mu.Lock()
			bodies["reply"] = body
			mu.Unlock()
			writeJSON(t, w, map[string]any{
				"code": 0, "msg": "ok", "data": map[string]any{"message_id": "om_post_reply"},
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	messageID, err := client.SendPost(context.Background(), "oc_group", markdown, "uuid-post")
	require.NoError(t, err)
	require.Equal(t, "om_post_sent", messageID)
	replyID, err := client.ReplyPost(context.Background(), "om_parent", markdown, "uuid-reply-post", true)
	require.NoError(t, err)
	require.Equal(t, "om_post_reply", replyID)

	mu.Lock()
	defer mu.Unlock()
	for name, want := range map[string]map[string]any{
		"send":  {"msg_type": "post", "uuid": "uuid-post"},
		"reply": {"msg_type": "post", "uuid": "uuid-reply-post", "reply_in_thread": true},
	} {
		body := bodies[name]
		for key, value := range want {
			assert.Equal(t, value, body[key], "%s %s", name, key)
		}
		content, ok := body["content"].(string)
		require.True(t, ok, "%s content is a JSON string", name)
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
		assert.Equal(t, "md", post.ZhCN.Content[0][0].Tag)
		assert.Equal(t, markdown, post.ZhCN.Content[0][0].Text)
	}
}

func TestClientUpdateCardUsesPatchAndContent(t *testing.T) {
	t.Parallel()
	cardJSON := `{"config":{"wide_screen_mode":true},"elements":[]}`
	var (
		method string
		body   []byte
	)
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		case "/open-apis/im/v1/messages/om_card_1":
			method = r.Method
			body = readRequestBody(t, r)
			writeJSON(t, w, map[string]any{"code": 0, "msg": "ok"})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	require.NoError(t, client.UpdateCard(context.Background(), "om_card_1", cardJSON))
	require.Equal(t, http.MethodPatch, method)
	var request map[string]any
	require.NoError(t, json.Unmarshal(body, &request))
	require.Equal(t, cardJSON, request["content"])
	require.Error(t, client.UpdateCard(context.Background(), "", cardJSON), "a card update needs a message id")
}

func TestClientBotInfo(t *testing.T) {
	t.Parallel()
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		case "/open-apis/bot/v3/info":
			assert.Equal(t, http.MethodGet, r.Method)
			assert.Equal(t, "Bearer t-token-1", r.Header.Get("Authorization"))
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
	info, err := client.BotInfo(context.Background())
	require.NoError(t, err)
	assert.Equal(t, &BotInfo{AppName: "quality-agent", OpenID: "ou_bot", ActivateStatus: 2}, info)
}

func TestClientBotInfoWithoutBotObject(t *testing.T) {
	t.Parallel()
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		default:
			writeJSON(t, w, map[string]any{"code": 0, "msg": "ok"})
		}
	})
	info, err := client.BotInfo(context.Background())
	require.Error(t, err)
	assert.Nil(t, info)
	assert.Equal(t, ErrorKindUnknown, ClassifyError(err))
	assert.False(t, IsRetryable(err))
}

func TestClientChatInfo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data string
		want ChatInfo
	}{
		{
			name: "string counts",
			data: `{"name":"test group","chat_mode":"group","chat_type":"private","owner_id":"ou_owner","external":false,"user_count":"3","bot_count":"1","chat_status":"normal"}`,
			want: ChatInfo{
				ChatID:     "oc_group",
				Name:       "test group",
				ChatMode:   "group",
				ChatType:   "private",
				OwnerID:    "ou_owner",
				External:   false,
				UserCount:  3,
				BotCount:   1,
				ChatStatus: "normal",
			},
		},
		{
			name: "numeric counts and external chat",
			data: `{"name":"external group","chat_mode":"topic","chat_type":"public","owner_id":"ou_owner","external":true,"user_count":12,"bot_count":2,"chat_status":"normal"}`,
			want: ChatInfo{
				ChatID:     "oc_ext",
				Name:       "external group",
				ChatMode:   "topic",
				ChatType:   "public",
				OwnerID:    "ou_owner",
				External:   true,
				UserCount:  12,
				BotCount:   2,
				ChatStatus: "normal",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case tokenPath:
					writeJSON(t, w, tokenOK())
				case "/open-apis/im/v1/chats/oc_group", "/open-apis/im/v1/chats/oc_ext":
					assert.Equal(t, http.MethodGet, r.Method)
					assert.Equal(t, "open_id", r.URL.Query().Get("user_id_type"))
					assert.Equal(t, "Bearer t-token-1", r.Header.Get("Authorization"))
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":`+test.data+`}`)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			})
			info, err := client.ChatInfo(context.Background(), test.want.ChatID)
			require.NoError(t, err)
			assert.Equal(t, &test.want, info)
		})
	}
}

func TestClientChatInfoErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		status   int
		body     string
		wantKind ErrorKind
	}{
		{
			name:     "missing data",
			status:   http.StatusOK,
			body:     `{"code":0,"msg":"ok"}`,
			wantKind: ErrorKindUnknown,
		},
		{
			name:     "invalid chat id",
			status:   http.StatusBadRequest,
			body:     `{"code":99992356,"msg":"invalid chat id"}`,
			wantKind: ErrorKindInvalid,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tokenPath {
					writeJSON(t, w, tokenOK())
					return
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			info, err := client.ChatInfo(context.Background(), "oc_group")
			require.Error(t, err)
			assert.Nil(t, info)
			assert.Equal(t, test.wantKind, ClassifyError(err))
		})
	}
}

func TestClientMapsErrorResponses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		status         int
		headers        map[string]string
		body           string
		wantCode       int
		wantKind       ErrorKind
		wantRetry      bool
		wantRetryAfter time.Duration
	}{
		{
			name:           "http 429 with retry-after",
			status:         http.StatusTooManyRequests,
			headers:        map[string]string{"Retry-After": "7"},
			body:           `{"code":99991400,"msg":"rate limited"}`,
			wantCode:       99991400,
			wantKind:       ErrorKindRateLimited,
			wantRetry:      true,
			wantRetryAfter: 7 * time.Second,
		},
		{
			name:      "legacy rate limit on http 400",
			status:    http.StatusBadRequest,
			body:      `{"code":99991400,"msg":"rate limited"}`,
			wantCode:  99991400,
			wantKind:  ErrorKindRateLimited,
			wantRetry: true,
		},
		{
			name:           "rate limit reset header",
			status:         http.StatusTooManyRequests,
			headers:        map[string]string{"x-ogw-ratelimit-reset": "3"},
			body:           `{"code":99991400,"msg":"rate limited"}`,
			wantCode:       99991400,
			wantKind:       ErrorKindRateLimited,
			wantRetry:      true,
			wantRetryAfter: 3 * time.Second,
		},
		{
			name:           "longer of both retry headers",
			status:         http.StatusTooManyRequests,
			headers:        map[string]string{"Retry-After": "2", "x-ogw-ratelimit-reset": "5"},
			body:           `{"code":99991400,"msg":"rate limited"}`,
			wantCode:       99991400,
			wantKind:       ErrorKindRateLimited,
			wantRetry:      true,
			wantRetryAfter: 5 * time.Second,
		},
		{
			name:      "http 500",
			status:    http.StatusInternalServerError,
			body:      `{"code":1,"msg":"internal error"}`,
			wantCode:  1,
			wantKind:  ErrorKindTransient,
			wantRetry: true,
		},
		{
			name:      "http 502 non-json",
			status:    http.StatusBadGateway,
			body:      `<html>bad gateway</html>`,
			wantCode:  0,
			wantKind:  ErrorKindTransient,
			wantRetry: true,
		},
		{
			name:     "dlp",
			status:   http.StatusBadRequest,
			body:     `{"code":230028,"msg":"content blocked"}`,
			wantCode: 230028,
			wantKind: ErrorKindDLP,
		},
		{
			name:     "permission",
			status:   http.StatusBadRequest,
			body:     `{"code":230018,"msg":"group settings forbid"}`,
			wantCode: 230018,
			wantKind: ErrorKindPermission,
		},
		{
			name:     "thread unsupported",
			status:   http.StatusBadRequest,
			body:     `{"code":230071,"msg":"reply in thread unsupported"}`,
			wantCode: 230071,
			wantKind: ErrorKindThreadUnsupported,
		},
		{
			name:     "invalid message id",
			status:   http.StatusBadRequest,
			body:     `{"code":99992354,"msg":"invalid message id"}`,
			wantCode: 99992354,
			wantKind: ErrorKindInvalid,
		},
		{
			name:     "cross tenant dm",
			status:   http.StatusBadRequest,
			body:     `{"code":230038,"msg":"cross tenant dm forbidden"}`,
			wantCode: 230038,
			wantKind: ErrorKindInvalid,
		},
		{
			name:     "unknown code",
			status:   http.StatusBadRequest,
			body:     `{"code":424242,"msg":"mystery"}`,
			wantCode: 424242,
			wantKind: ErrorKindPermanent,
		},
		{
			name:     "http 403 without code",
			status:   http.StatusForbidden,
			body:     `forbidden`,
			wantCode: 0,
			wantKind: ErrorKindPermission,
		},
		{
			name:     "http 404 without code",
			status:   http.StatusNotFound,
			body:     `not found`,
			wantCode: 0,
			wantKind: ErrorKindPermanent,
		},
		{
			name:     "http 400 without code",
			status:   http.StatusBadRequest,
			body:     `bad request`,
			wantCode: 0,
			wantKind: ErrorKindInvalid,
		},
		{
			name:     "http 200 with non-zero code",
			status:   http.StatusOK,
			body:     `{"code":230071,"msg":"reply in thread unsupported"}`,
			wantCode: 230071,
			wantKind: ErrorKindThreadUnsupported,
		},
		{
			name:     "http 200 non-json",
			status:   http.StatusOK,
			body:     `not json`,
			wantCode: 0,
			wantKind: ErrorKindUnknown,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var messageCalls atomic.Int32
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tokenPath {
					writeJSON(t, w, tokenOK())
					return
				}
				messageCalls.Add(1)
				for key, value := range test.headers {
					w.Header().Set(key, value)
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			messageID, err := client.SendText(context.Background(), "oc_group", "hello", "uuid-1")
			require.Error(t, err)
			assert.Empty(t, messageID)
			var apiErr *APIError
			require.ErrorAs(t, err, &apiErr)
			assert.Equal(t, test.status, apiErr.HTTPStatus)
			assert.Equal(t, test.wantCode, apiErr.Code)
			assert.NotEmpty(t, apiErr.Msg)
			assert.Equal(t, test.wantKind, ClassifyError(err))
			assert.Equal(t, test.wantRetry, IsRetryable(err))
			assert.Equal(t, test.wantRetryAfter, RetryAfter(err))
			assert.Equal(t, int32(1), messageCalls.Load(), "non-auth failures must not be retried")
		})
	}
}

func TestClientTokenEndpointErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		status    int
		body      string
		wantKind  ErrorKind
		retryable bool
	}{
		{
			name:      "invalid credentials",
			status:    http.StatusBadRequest,
			body:      `{"code":10003,"msg":"invalid app secret"}`,
			wantKind:  ErrorKindPermanent,
			retryable: false,
		},
		{
			name:      "core api failure",
			status:    http.StatusInternalServerError,
			body:      `{"code":1,"msg":"internal error"}`,
			wantKind:  ErrorKindTransient,
			retryable: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var messageCalls atomic.Int32
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tokenPath {
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(test.status)
					_, _ = io.WriteString(w, test.body)
					return
				}
				messageCalls.Add(1)
				w.WriteHeader(http.StatusOK)
			})
			_, err := client.SendText(context.Background(), "oc_group", "hello", "uuid-1")
			require.Error(t, err)
			assert.Equal(t, test.wantKind, ClassifyError(err))
			assert.Equal(t, test.retryable, IsRetryable(err))
			assert.Equal(t, int32(0), messageCalls.Load(), "no message request may be sent without a token")
		})
	}
}

func TestClientRequiresCredentialsForToken(t *testing.T) {
	t.Parallel()
	client := NewClient(Config{BaseDomain: "http://127.0.0.1:1"})
	_, err := client.SendText(context.Background(), "oc_group", "hello", "uuid-1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "app id and app secret")
	assert.False(t, IsRetryable(err))
}

func TestClientRejectsResponseWithoutMessageID(t *testing.T) {
	t.Parallel()
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		default:
			writeJSON(t, w, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{}})
		}
	})
	messageID, err := client.SendText(context.Background(), "oc_group", "hello", "uuid-1")
	require.Error(t, err)
	assert.Empty(t, messageID)
	assert.True(t, strings.Contains(err.Error(), "message_id"))
}

func TestClientListChatsPaginates(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var queries []url.Values
	var auths []string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		case "/open-apis/im/v1/chats":
			assert.Equal(t, http.MethodGet, r.Method)
			mu.Lock()
			queries = append(queries, r.URL.Query())
			auths = append(auths, r.Header.Get("Authorization"))
			mu.Unlock()
			switch r.URL.Query().Get("page_token") {
			case "":
				writeJSON(t, w, map[string]any{
					"code": 0,
					"msg":  "ok",
					"data": map[string]any{
						"items": []map[string]any{
							{
								"chat_id":     "oc_group",
								"name":        "test group",
								"chat_mode":   "group",
								"chat_type":   "private",
								"owner_id":    "ou_owner",
								"external":    false,
								"user_count":  "3",
								"bot_count":   "1",
								"chat_status": "normal",
							},
						},
						"has_more":   true,
						"page_token": "page-token-2",
					},
				})
			case "page-token-2":
				writeJSON(t, w, map[string]any{
					"code": 0,
					"msg":  "ok",
					"data": map[string]any{
						"items": []map[string]any{
							{
								"chat_id":     "oc_ext",
								"name":        "external group",
								"chat_mode":   "topic",
								"chat_type":   "public",
								"owner_id":    "ou_owner",
								"external":    true,
								"user_count":  12,
								"bot_count":   2,
								"chat_status": "normal",
							},
						},
						"has_more": false,
					},
				})
			default:
				t.Errorf("unexpected page token %q", r.URL.Query().Get("page_token"))
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	chats, err := client.ListChats(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []ChatInfo{
		{
			ChatID:     "oc_group",
			Name:       "test group",
			ChatMode:   "group",
			ChatType:   "private",
			OwnerID:    "ou_owner",
			External:   false,
			UserCount:  3,
			BotCount:   1,
			ChatStatus: "normal",
		},
		{
			ChatID:     "oc_ext",
			Name:       "external group",
			ChatMode:   "topic",
			ChatType:   "public",
			OwnerID:    "ou_owner",
			External:   true,
			UserCount:  12,
			BotCount:   2,
			ChatStatus: "normal",
		},
	}, chats)

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, queries, 2)
	assert.Equal(t, "100", queries[0].Get("page_size"))
	assert.Equal(t, "open_id", queries[0].Get("user_id_type"))
	assert.Empty(t, queries[0].Get("page_token"))
	assert.Equal(t, "100", queries[1].Get("page_size"))
	assert.Equal(t, "open_id", queries[1].Get("user_id_type"))
	assert.Equal(t, "page-token-2", queries[1].Get("page_token"))
	assert.Equal(t, []string{"Bearer t-token-1", "Bearer t-token-1"}, auths)
}

func TestClientListChatsStopsWhenHasMoreIsFalse(t *testing.T) {
	t.Parallel()
	var listCalls atomic.Int32
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		case "/open-apis/im/v1/chats":
			listCalls.Add(1)
			assert.Empty(t, r.URL.Query().Get("page_token"))
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"data": map[string]any{
					"items": []map[string]any{
						{
							"chat_id":     "oc_group",
							"name":        "test group",
							"chat_mode":   "group",
							"chat_type":   "private",
							"owner_id":    "ou_owner",
							"external":    false,
							"user_count":  3,
							"bot_count":   1,
							"chat_status": "normal",
						},
					},
					"has_more":   false,
					"page_token": "ignored-token",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	chats, err := client.ListChats(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []ChatInfo{{
		ChatID:     "oc_group",
		Name:       "test group",
		ChatMode:   "group",
		ChatType:   "private",
		OwnerID:    "ou_owner",
		External:   false,
		UserCount:  3,
		BotCount:   1,
		ChatStatus: "normal",
	}}, chats)
	assert.Equal(t, int32(1), listCalls.Load(), "has_more=false must not follow the returned page_token")
}

func TestClientListChatsErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		status   int
		body     string
		wantKind ErrorKind
	}{
		{
			name:     "missing data",
			status:   http.StatusOK,
			body:     `{"code":0,"msg":"ok"}`,
			wantKind: ErrorKindUnknown,
		},
		{
			name:     "has_more without page token",
			status:   http.StatusOK,
			body:     `{"code":0,"msg":"ok","data":{"items":[],"has_more":true,"page_token":""}}`,
			wantKind: ErrorKindUnknown,
		},
		{
			name:     "has_more with whitespace page token",
			status:   http.StatusOK,
			body:     `{"code":0,"msg":"ok","data":{"items":[],"has_more":true,"page_token":"   "}}`,
			wantKind: ErrorKindUnknown,
		},
		{
			name:     "missing permission",
			status:   http.StatusBadRequest,
			body:     `{"code":99991672,"msg":"missing app scope"}`,
			wantKind: ErrorKindPermission,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var listCalls atomic.Int32
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tokenPath {
					writeJSON(t, w, tokenOK())
					return
				}
				listCalls.Add(1)
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			chats, err := client.ListChats(context.Background())
			require.Error(t, err)
			assert.Nil(t, chats)
			assert.Equal(t, test.wantKind, ClassifyError(err))
			assert.Equal(t, int32(1), listCalls.Load(), "a terminal error must stop pagination")
		})
	}
}

func TestClientListChatsStopsAfterMaxPages(t *testing.T) {
	t.Parallel()
	var listCalls atomic.Int32
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == tokenPath {
			writeJSON(t, w, tokenOK())
			return
		}
		assert.Equal(t, "/open-apis/im/v1/chats", r.URL.Path)
		listCalls.Add(1)
		writeJSON(t, w, map[string]any{
			"code": 0,
			"msg":  "ok",
			"data": map[string]any{
				"items":      []map[string]any{{"chat_id": "oc_group"}},
				"has_more":   true,
				"page_token": "next-page",
			},
		})
	})

	chats, err := client.ListChats(context.Background())
	require.Error(t, err)
	assert.Nil(t, chats)
	assert.Equal(t, int32(maxChatsPages), listCalls.Load(), "pagination must stop after the page bound")
}
