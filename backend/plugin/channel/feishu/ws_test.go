package feishu

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunLongConnectionValidatesInputs(t *testing.T) {
	t.Parallel()
	noop := func(context.Context, *Event) {}
	tests := []struct {
		name    string
		cfg     Config
		onEvent func(context.Context, *Event)
		want    string
	}{
		{name: "missing credentials", cfg: Config{}, onEvent: noop, want: "app id and app secret"},
		{name: "missing app secret", cfg: Config{AppID: "cli_test"}, onEvent: noop, want: "app id and app secret"},
		{name: "missing app id", cfg: Config{AppSecret: "secret"}, onEvent: noop, want: "app id and app secret"},
		{name: "blank credentials", cfg: Config{AppID: " ", AppSecret: "\t"}, onEvent: noop, want: "app id and app secret"},
		{name: "nil callback", cfg: Config{AppID: "cli_test", AppSecret: "secret"}, onEvent: nil, want: "onEvent"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := RunLongConnection(context.Background(), test.cfg, test.onEvent)
			require.Error(t, err)
			assert.Contains(t, err.Error(), test.want)
		})
	}
}

func TestRunLongConnectionCanceledContextIsACleanStop(t *testing.T) {
	t.Parallel()
	noop := func(context.Context, *Event) {}
	tests := []struct {
		name string
		cfg  Config
	}{
		{
			name: "bot open id configured",
			cfg:  Config{AppID: "cli_test", AppSecret: "secret_test", BotOpenID: "ou_bot"},
		},
		{
			name: "bot open id resolved at startup",
			cfg:  Config{AppID: "cli_test", AppSecret: "secret_test"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			require.NoError(t, RunLongConnection(ctx, test.cfg, noop))
		})
	}
}

func TestLongConnectionDispatcherDeliversFixtures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		fixture      string
		wantKind     EventKind
		wantResponse bool
		verify       func(t *testing.T, event *Event)
	}{
		{
			name:     "group plain message",
			fixture:  "group_plain_message.json",
			wantKind: EventMessage,
			verify: func(t *testing.T, event *Event) {
				require.NotNil(t, event.Message)
				assert.Equal(t, "om_group_plain", event.Message.MessageID)
				assert.Equal(t, "b0 plain msg", event.Message.Text)
			},
		},
		{
			name:     "message mentioning the bot",
			fixture:  "group_at_bot_message.json",
			wantKind: EventMessage,
			verify: func(t *testing.T, event *Event) {
				require.NotNil(t, event.Message)
				assert.Equal(t, "om_group_at_bot", event.Message.MessageID)
				assert.True(t, event.Message.MentionedBot)
			},
		},
		{
			name:     "thread follow-up",
			fixture:  "thread_followup_no_at.json",
			wantKind: EventMessage,
			verify: func(t *testing.T, event *Event) {
				require.NotNil(t, event.Message)
				assert.Equal(t, "omt_thread_1", event.Message.ThreadID)
				assert.False(t, event.Message.MentionedBot)
			},
		},
		{
			name:         "card action callback",
			fixture:      "card_action_click_1.json",
			wantKind:     EventCardAction,
			wantResponse: true,
			verify: func(t *testing.T, event *Event) {
				require.NotNil(t, event.Card)
				assert.Equal(t, "om_card_1", event.Card.OpenMessageID)
				assert.Equal(t, "approve", event.Card.ActionValue["spike"])
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			raw := readFixture(t, test.fixture)
			var events []*Event
			eventDispatcher := newLongConnectionDispatcher("ou_bot", func(_ context.Context, event *Event) {
				events = append(events, event)
			})
			response, err := eventDispatcher.Do(context.Background(), raw)
			require.NoError(t, err)
			if test.wantResponse {
				cardResponse, ok := response.(*callback.CardActionTriggerResponse)
				require.True(t, ok, "response type = %T", response)
				require.NotNil(t, cardResponse)
			} else {
				assert.Nil(t, response)
			}
			require.Len(t, events, 1)
			assert.Equal(t, test.wantKind, events[0].Kind)
			assert.Equal(t, raw, events[0].Raw)
			test.verify(t, events[0])
		})
	}
}

func TestLongConnectionDispatcherDropsUnnormalizableEvents(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "message field is not an object",
			raw:  `{"schema":"2.0","header":{"event_type":"im.message.receive_v1"},"event":{"message":"oops"}}`,
		},
		{
			name: "missing event payload",
			raw:  `{"schema":"2.0","header":{"event_type":"im.message.receive_v1"}}`,
		},
		{
			name: "null event payload",
			raw:  `{"schema":"2.0","header":{"event_type":"im.message.receive_v1"},"event":null}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var delivered atomic.Int32
			eventDispatcher := newLongConnectionDispatcher("ou_bot", func(context.Context, *Event) {
				delivered.Add(1)
			})
			response, err := eventDispatcher.Do(context.Background(), []byte(test.raw))
			require.NoError(t, err)
			assert.Nil(t, response)
			assert.Equal(t, int32(0), delivered.Load(), "malformed events must be dropped without failing the ACK")
		})
	}
}

func TestResolveBotOpenID(t *testing.T) {
	t.Parallel()
	t.Run("configured open id skips the api", func(t *testing.T) {
		t.Parallel()
		cfg := Config{
			AppID:      "cli_test",
			AppSecret:  "secret_test",
			BaseDomain: "http://127.0.0.1:1",
			BotOpenID:  " ou_bot ",
			HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Error("bot info must not be requested when BotOpenID is configured")
				return nil, errors.New("unexpected request")
			})},
		}
		cfg.normalize()
		botOpenID, err := resolveBotOpenID(context.Background(), cfg)
		require.NoError(t, err)
		assert.Equal(t, "ou_bot", botOpenID)
	})

	t.Run("fetches bot info when unset", func(t *testing.T) {
		t.Parallel()
		var botInfoCalls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case tokenPath:
				writeJSON(t, w, tokenOK())
			case "/open-apis/bot/v3/info":
				botInfoCalls.Add(1)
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
		}))
		t.Cleanup(server.Close)
		cfg := Config{
			AppID:      "cli_test",
			AppSecret:  "secret_test",
			BaseDomain: server.URL,
			HTTPClient: server.Client(),
		}
		cfg.normalize()
		botOpenID, err := resolveBotOpenID(context.Background(), cfg)
		require.NoError(t, err)
		assert.Equal(t, "ou_bot", botOpenID)
		assert.Equal(t, int32(1), botInfoCalls.Load())
	})

	t.Run("bot info failure is returned", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case tokenPath:
				writeJSON(t, w, tokenOK())
			default:
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"code":1,"msg":"internal error"}`))
			}
		}))
		t.Cleanup(server.Close)
		cfg := Config{
			AppID:      "cli_test",
			AppSecret:  "secret_test",
			BaseDomain: server.URL,
			HTTPClient: server.Client(),
		}
		cfg.normalize()
		botOpenID, err := resolveBotOpenID(context.Background(), cfg)
		require.Error(t, err)
		assert.Empty(t, botOpenID)
		assert.Contains(t, err.Error(), "resolve bot open id")
		assert.Equal(t, ErrorKindTransient, ClassifyError(err))
		assert.True(t, IsRetryable(err))
	})

	t.Run("bot info without an open id", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case tokenPath:
				writeJSON(t, w, tokenOK())
			default:
				writeJSON(t, w, map[string]any{
					"code": 0,
					"msg":  "ok",
					"bot":  map[string]any{"app_name": "quality-agent"},
				})
			}
		}))
		t.Cleanup(server.Close)
		cfg := Config{
			AppID:      "cli_test",
			AppSecret:  "secret_test",
			BaseDomain: server.URL,
			HTTPClient: server.Client(),
		}
		cfg.normalize()
		botOpenID, err := resolveBotOpenID(context.Background(), cfg)
		require.Error(t, err)
		assert.Empty(t, botOpenID)
		assert.Contains(t, err.Error(), "did not return an open id")
	})
}

func TestRunLongConnectionStopsCleanlyOnContextCancel(t *testing.T) {
	t.Parallel()
	var botInfoCalls atomic.Int32
	endpointCalled := make(chan struct{})
	releaseEndpoint := make(chan struct{})
	var endpointOnce, releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() { close(releaseEndpoint) })
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			writeJSON(t, w, tokenOK())
		case "/open-apis/bot/v3/info":
			botInfoCalls.Add(1)
			writeJSON(t, w, map[string]any{
				"code": 0,
				"msg":  "ok",
				"bot":  map[string]any{"app_name": "quality-agent", "open_id": "ou_bot", "activate_status": 2},
			})
		case "/callback/ws/endpoint":
			endpointOnce.Do(func() { close(endpointCalled) })
			select {
			case <-r.Context().Done():
			case <-releaseEndpoint:
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(release)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunLongConnection(ctx, Config{
			AppID:      "cli_test",
			AppSecret:  "secret_test",
			BaseDomain: server.URL,
			HTTPClient: server.Client(),
		}, func(context.Context, *Event) {})
	}()

	select {
	case <-endpointCalled:
	case err := <-done:
		t.Fatalf("long connection stopped before the websocket handshake: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("long connection did not reach the websocket endpoint")
	}
	cancel()
	select {
	case err := <-done:
		require.NoError(t, err, "context cancellation is a clean stop")
	case <-time.After(5 * time.Second):
		t.Fatal("long connection did not stop after cancellation")
	}
	release()
	assert.Equal(t, int32(1), botInfoCalls.Load())
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}
