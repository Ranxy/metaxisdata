package feishu

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	larkevent "github.com/larksuite/oapi-sdk-go/v3/event"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	previewAppID    = "cli_preview"
	previewIssueURL = "https://tunnel-test.metaxisdata.com/data-quality/issues/workspaces/ws/qualityIssues/issue_1"
)

const urlPreviewPayload = `{
  "schema": "2.0",
  "header": {
    "event_id": "evt_preview_1",
    "event_type": "url.preview.get",
    "app_id": "cli_preview",
    "tenant_key": "tenant_header",
    "create_time": "1766650000000",
    "token": "verification_token"
  },
  "event": {
    "operator": {"tenant_key": "tenant_operator", "open_id": "ou_viewer"},
    "host": "im_message",
    "context": {
      "url": "https://tunnel-test.metaxisdata.com/data-quality/issues/workspaces/ws/qualityIssues/issue_1",
      "preview_token": "preview_token_1",
      "open_message_id": "om_preview_1",
      "open_chat_id": "oc_preview_1"
    }
  }
}`

func urlPreviewInline(t *testing.T, response any) *callback.Inline {
	t.Helper()
	previewResponse, ok := response.(*callback.URLPreviewGetResponse)
	require.True(t, ok, "response type = %T", response)
	require.NotNil(t, previewResponse)
	require.NotNil(t, previewResponse.Inline)
	return previewResponse.Inline
}

func assertGenericPreview(t *testing.T, response any) {
	t.Helper()
	inline := urlPreviewInline(t, response)
	assert.Equal(t, "Metaxisdata", inline.Title)
	assert.Equal(t, map[string]string{"zh_cn": "Metaxisdata", "en_us": "Metaxisdata"}, inline.I18nTitle)
}

func TestURLPreviewDispatcherMapsCallbackToRequestAndInlineResponse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		payload string
		want    PreviewRequest
	}{
		{
			name:    "message preview",
			payload: urlPreviewPayload,
			want: PreviewRequest{
				AppID:             previewAppID,
				TenantKey:         "tenant_header",
				OperatorOpenID:    "ou_viewer",
				OperatorTenantKey: "tenant_operator",
				URL:               previewIssueURL,
				Host:              "im_message",
				PreviewToken:      "preview_token_1",
				OpenMessageID:     "om_preview_1",
				OpenChatID:        "oc_preview_1",
			},
		},
		{
			name:    "operator without tenant key",
			payload: `{"schema":"2.0","header":{"event_type":"url.preview.get","app_id":"cli_preview","tenant_key":"tenant_header"},"event":{"operator":{"open_id":"ou_viewer"},"host":"im_top_notice"}}`,
			want: PreviewRequest{
				AppID:          previewAppID,
				TenantKey:      "tenant_header",
				OperatorOpenID: "ou_viewer",
				Host:           "im_top_notice",
			},
		},
		{
			name:    "temporary preview without operator or context",
			payload: `{"schema":"2.0","header":{"event_type":"url.preview.get","app_id":"cli_preview"},"event":{}}`,
			want:    PreviewRequest{AppID: previewAppID},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var got PreviewRequest
			eventDispatcher := newPreviewDispatcher(previewAppID, func(_ context.Context, req PreviewRequest) PreviewResponse {
				got = req
				return PreviewResponse{
					Title:     "Issue #125",
					I18nTitle: map[string]string{"zh_cn": "问题 #125", "en_us": "Issue #125"},
				}
			})
			response, err := eventDispatcher.Do(context.Background(), []byte(test.payload))
			require.NoError(t, err)
			assert.Equal(t, test.want, got)
			inline := urlPreviewInline(t, response)
			assert.Equal(t, "Issue #125", inline.Title)
			assert.Equal(t, map[string]string{"zh_cn": "问题 #125", "en_us": "Issue #125"}, inline.I18nTitle)
			previewResponse, ok := response.(*callback.URLPreviewGetResponse)
			require.True(t, ok)
			assert.Nil(t, previewResponse.Card)
		})
	}
}

func TestURLPreviewDispatcherBuildsInlineTitles(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		handler   PreviewHandler
		wantTitle string
		wantI18n  map[string]string
	}{
		{
			name: "title and i18n titles pass through",
			handler: func(context.Context, PreviewRequest) PreviewResponse {
				return PreviewResponse{Title: "Issue #125", I18nTitle: map[string]string{"zh_cn": "问题 #125", "en_us": "Issue #125"}}
			},
			wantTitle: "Issue #125",
			wantI18n:  map[string]string{"zh_cn": "问题 #125", "en_us": "Issue #125"},
		},
		{
			name: "omitted title falls back to the zh_cn i18n title",
			handler: func(context.Context, PreviewRequest) PreviewResponse {
				return PreviewResponse{I18nTitle: map[string]string{"zh_cn": "问题 #125", "en_us": "Issue #125"}}
			},
			wantTitle: "问题 #125",
			wantI18n:  map[string]string{"zh_cn": "问题 #125", "en_us": "Issue #125"},
		},
		{
			name: "omitted title prefers en_us over other i18n locales",
			handler: func(context.Context, PreviewRequest) PreviewResponse {
				return PreviewResponse{I18nTitle: map[string]string{"ja_jp": "課題", "en_us": "Issue #125"}}
			},
			wantTitle: "Issue #125",
			wantI18n:  map[string]string{"ja_jp": "課題", "en_us": "Issue #125"},
		},
		{
			name: "title only omits i18n titles",
			handler: func(context.Context, PreviewRequest) PreviewResponse {
				return PreviewResponse{Title: "Issue #125"}
			},
			wantTitle: "Issue #125",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			eventDispatcher := newPreviewDispatcher(previewAppID, test.handler)
			response, err := eventDispatcher.Do(context.Background(), []byte(urlPreviewPayload))
			require.NoError(t, err)
			inline := urlPreviewInline(t, response)
			assert.Equal(t, test.wantTitle, inline.Title)
			if test.wantI18n == nil {
				assert.Empty(t, inline.I18nTitle)
			} else {
				assert.Equal(t, test.wantI18n, inline.I18nTitle)
			}
		})
	}
}

func TestURLPreviewDispatcherFallsBackToGenericInline(t *testing.T) {
	t.Parallel()
	validHandler := func(context.Context, PreviewRequest) PreviewResponse {
		return PreviewResponse{Title: "Issue #125"}
	}
	tests := []struct {
		name       string
		payload    string
		handler    PreviewHandler
		wantCalled bool
	}{
		{
			name:    "nil handler",
			payload: urlPreviewPayload,
		},
		{
			name:    "empty handler response",
			payload: urlPreviewPayload,
			handler: func(context.Context, PreviewRequest) PreviewResponse {
				return PreviewResponse{}
			},
			wantCalled: true,
		},
		{
			name:    "blank handler titles",
			payload: urlPreviewPayload,
			handler: func(context.Context, PreviewRequest) PreviewResponse {
				return PreviewResponse{Title: " ", I18nTitle: map[string]string{"zh_cn": "", "en_us": "  "}}
			},
			wantCalled: true,
		},
		{
			name:    "handler panics",
			payload: urlPreviewPayload,
			handler: func(context.Context, PreviewRequest) PreviewResponse {
				panic("preview handler failure")
			},
			wantCalled: true,
		},
		{
			name:    "app id mismatch",
			payload: strings.Replace(urlPreviewPayload, `"app_id": "cli_preview"`, `"app_id": "cli_other"`, 1),
			handler: validHandler,
		},
		{
			name:    "missing event body",
			payload: `{"schema":"2.0","header":{"event_type":"url.preview.get","app_id":"cli_preview"}}`,
			handler: validHandler,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var called atomic.Bool
			handler := test.handler
			if handler != nil {
				inner := handler
				handler = func(ctx context.Context, req PreviewRequest) PreviewResponse {
					called.Store(true)
					return inner(ctx, req)
				}
			}
			eventDispatcher := newPreviewDispatcher(previewAppID, handler)
			response, err := eventDispatcher.Do(context.Background(), []byte(test.payload))
			require.NoError(t, err)
			assertGenericPreview(t, response)
			assert.Equal(t, test.wantCalled, called.Load())
		})
	}
}

func TestURLPreviewDispatcherRejectsMissingCallbackBody(t *testing.T) {
	t.Parallel()
	handler := func(context.Context, PreviewRequest) PreviewResponse {
		return PreviewResponse{Title: "Issue #125"}
	}
	tests := []struct {
		name  string
		event *callback.URLPreviewGetEvent
	}{
		{name: "nil event", event: nil},
		{name: "zero event", event: &callback.URLPreviewGetEvent{}},
		{
			name: "event without raw body",
			event: &callback.URLPreviewGetEvent{
				EventV2Base: &larkevent.EventV2Base{Header: &larkevent.EventHeader{AppID: previewAppID}},
				Event:       &callback.URLPreviewGetRequest{Host: "im_message"},
			},
		},
		{
			name: "event with empty raw body",
			event: &callback.URLPreviewGetEvent{
				EventV2Base: &larkevent.EventV2Base{Header: &larkevent.EventHeader{AppID: previewAppID}},
				EventReq:    &larkevent.EventReq{},
				Event:       &callback.URLPreviewGetRequest{Host: "im_message"},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			response := handleURLPreviewGet(context.Background(), previewAppID, handler, previewHandlerTimeout, test.event)
			assertGenericPreview(t, response)
		})
	}
}

func TestURLPreviewDispatcherStopsAtDeadline(t *testing.T) {
	t.Parallel()
	started := time.Now()
	var (
		deadline    time.Time
		hasDeadline bool
	)
	eventDispatcher := newPreviewDispatcher(previewAppID, func(ctx context.Context, _ PreviewRequest) PreviewResponse {
		deadline, hasDeadline = ctx.Deadline()
		return PreviewResponse{Title: "Issue #125"}
	})
	_, err := eventDispatcher.Do(context.Background(), []byte(urlPreviewPayload))
	require.NoError(t, err)
	require.True(t, hasDeadline, "the handler context must carry a deadline")
	budget := deadline.Sub(started)
	assert.Greater(t, budget, previewHandlerTimeout-250*time.Millisecond)
	assert.LessOrEqual(t, budget, previewHandlerTimeout+250*time.Millisecond)
}

func TestURLPreviewDispatcherSkipsHandlerWhenContextAlreadyDone(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var called atomic.Bool
	eventDispatcher := newPreviewDispatcher(previewAppID, func(context.Context, PreviewRequest) PreviewResponse {
		called.Store(true)
		return PreviewResponse{Title: "Issue #125"}
	})
	response, err := eventDispatcher.Do(ctx, []byte(urlPreviewPayload))
	require.NoError(t, err)
	assertGenericPreview(t, response)
	assert.False(t, called.Load())
}

func TestURLPreviewDispatcherReturnsGenericWhenHandlerOverrunsDeadline(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	eventDispatcher := newPreviewDispatcherWithTimeout(previewAppID, func(context.Context, PreviewRequest) PreviewResponse {
		<-release
		return PreviewResponse{Title: "too late"}
	}, 20*time.Millisecond)
	response, err := eventDispatcher.Do(context.Background(), []byte(urlPreviewPayload))
	require.NoError(t, err)
	assertGenericPreview(t, response)
}

func TestURLPreviewDispatcherAcknowledgesCardActions(t *testing.T) {
	t.Parallel()
	var called atomic.Bool
	eventDispatcher := newPreviewDispatcher(previewAppID, func(context.Context, PreviewRequest) PreviewResponse {
		called.Store(true)
		return PreviewResponse{Title: "Issue #125"}
	})
	response, err := eventDispatcher.Do(context.Background(), []byte(`{
		"schema": "2.0",
		"header": {"event_type": "card.action.trigger", "app_id": "cli_preview"},
		"event": {"operator": {"open_id": "ou_viewer"}, "action": {"value": {"spike": "approve"}}}
	}`))
	require.NoError(t, err)
	cardResponse, ok := response.(*callback.CardActionTriggerResponse)
	require.True(t, ok, "response type = %T", response)
	require.NotNil(t, cardResponse)
	assert.Nil(t, cardResponse.Toast)
	assert.Nil(t, cardResponse.Card)
	assert.False(t, called.Load())
}

func TestRunPreviewConnectionValidatesInputs(t *testing.T) {
	t.Parallel()
	handler := func(context.Context, PreviewRequest) PreviewResponse { return PreviewResponse{} }
	tests := []struct {
		name string
		cfg  Config
	}{
		{name: "missing credentials", cfg: Config{}},
		{name: "missing app secret", cfg: Config{AppID: "cli_preview"}},
		{name: "missing app id", cfg: Config{AppSecret: "secret"}},
		{name: "blank credentials", cfg: Config{AppID: " ", AppSecret: "\t"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := RunPreviewConnection(context.Background(), test.cfg, handler)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "app id and app secret")
		})
	}
}

func TestRunPreviewConnectionAllowsNilHandler(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.NoError(t, RunPreviewConnection(ctx, Config{
		AppID:      "cli_preview",
		AppSecret:  "secret_test",
		BaseDomain: "http://127.0.0.1:1",
	}, nil))
}

func TestRunPreviewConnectionStopsCleanlyOnContextCancel(t *testing.T) {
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
		done <- RunPreviewConnection(ctx, Config{
			AppID:      "cli_preview",
			AppSecret:  "secret_test",
			BaseDomain: server.URL,
		}, func(context.Context, PreviewRequest) PreviewResponse {
			return PreviewResponse{Title: "Issue #125"}
		})
	}()

	select {
	case <-endpointCalled:
	case err := <-done:
		t.Fatalf("preview connection stopped before the websocket handshake: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("preview connection did not reach the websocket endpoint")
	}
	cancel()
	select {
	case err := <-done:
		require.NoError(t, err, "context cancellation is a clean stop")
	case <-time.After(5 * time.Second):
		t.Fatal("preview connection did not stop after cancellation")
	}
	release()
	assert.Equal(t, int32(0), botInfoCalls.Load(), "preview connection must not resolve the bot identity")
}
