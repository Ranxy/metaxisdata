package feishu

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkevent "github.com/larksuite/oapi-sdk-go/v3/event"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"
)

const (
	// previewHandlerTimeout leaves headroom under Feishu's three-second callback
	// budget for serializing the inline response and acknowledging the websocket
	// frame.
	previewHandlerTimeout = 2500 * time.Millisecond
	previewFallbackTitle  = "Metaxisdata"
)

// PreviewRequest is one link-preview lookup, mapped from a url.preview.get
// callback. The callback carries no union_id.
type PreviewRequest struct {
	AppID             string
	TenantKey         string // callback header tenant_key, trusted from the websocket
	OperatorOpenID    string
	OperatorTenantKey string
	URL               string
	Host              string
	PreviewToken      string
	OpenMessageID     string
	OpenChatID        string
}

// PreviewResponse is the inline title content a PreviewHandler wants Feishu to
// show. I18nTitle holds per-locale titles; Title is the fallback for clients
// that do not match a locale.
type PreviewResponse struct {
	Title     string
	I18nTitle map[string]string
}

// PreviewHandler resolves one link-preview callback. It must honor ctx; an empty
// response, a panic, or a missed deadline degrades to the generic title.
type PreviewHandler func(context.Context, PreviewRequest) PreviewResponse

// RunPreviewConnection receives link-preview callbacks over a long connection
// and answers each one synchronously with handler. Unlike RunLongConnection it
// neither resolves the bot identity nor subscribes to business events: the app
// only needs url.preview.get. Callbacks are not retried, so every callback is
// answered with an inline fallback rather than an SDK error, which keeps the
// websocket ACK at 200. handler may be nil, in which case every callback gets
// the generic title.
//
// cfg.BotOpenID is ignored. OnReady, OnError, BaseDomain and the credentials
// behave as they do for RunLongConnection.
func RunPreviewConnection(ctx context.Context, cfg Config, handler PreviewHandler) error {
	cfg.normalize()
	if cfg.AppID == "" || cfg.AppSecret == "" {
		return errors.New("feishu: app id and app secret are required")
	}
	options := []larkws.ClientOption{
		larkws.WithEventHandler(newPreviewDispatcher(cfg.AppID, handler)),
		larkws.WithDomain(cfg.BaseDomain),
		larkws.WithAutoReconnect(true),
		larkws.WithLogLevel(larkcore.LogLevelWarn),
	}
	if cfg.OnReady != nil {
		// The SDK fires OnReady only for the first connection and OnReconnected
		// after an automatic reconnect. Status must clear a previous error when
		// the long connection comes back without the runner reopening it.
		options = append(options,
			larkws.WithOnReady(cfg.OnReady),
			larkws.WithOnReconnected(cfg.OnReady),
		)
	}
	if cfg.OnError != nil {
		options = append(options, larkws.WithOnError(cfg.OnError))
	}
	wsClient := larkws.NewClient(cfg.AppID, cfg.AppSecret, options...)
	if err := wsClient.Start(ctx); err != nil {
		if ctx != nil && ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return nil
		}
		return fmt.Errorf("feishu: preview connection stopped: %w", err)
	}
	return nil
}

// newPreviewDispatcher registers only the link-preview callbacks. Card actions
// get an empty response so an app that still subscribes card.action.trigger
// does not receive a failed ACK from this connection.
func newPreviewDispatcher(appID string, handler PreviewHandler) *dispatcher.EventDispatcher {
	return newPreviewDispatcherWithTimeout(appID, handler, previewHandlerTimeout)
}

func newPreviewDispatcherWithTimeout(appID string, handler PreviewHandler, timeout time.Duration) *dispatcher.EventDispatcher {
	eventDispatcher := dispatcher.NewEventDispatcher("", "")
	eventDispatcher.InitConfig(larkevent.WithLogLevel(larkcore.LogLevelWarn))
	eventDispatcher.OnP2CardURLPreviewGet(func(ctx context.Context, ev *callback.URLPreviewGetEvent) (*callback.URLPreviewGetResponse, error) {
		return handleURLPreviewGet(ctx, appID, handler, timeout, ev), nil
	})
	eventDispatcher.OnP2CardActionTrigger(func(context.Context, *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
		return &callback.CardActionTriggerResponse{}, nil
	})
	return eventDispatcher
}

// handleURLPreviewGet always returns a response, never an error: callbacks are
// not retried and an SDK error would turn the websocket ACK into a 500.
func handleURLPreviewGet(ctx context.Context, appID string, handler PreviewHandler, timeout time.Duration, ev *callback.URLPreviewGetEvent) *callback.URLPreviewGetResponse {
	req, ok := previewRequestFromEvent(appID, ev)
	if !ok || handler == nil {
		return genericPreviewResponse()
	}
	handlerCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if handlerCtx.Err() != nil {
		return genericPreviewResponse()
	}
	response, completed := callPreviewHandler(handlerCtx, handler, req)
	if !completed {
		return genericPreviewResponse()
	}
	return inlinePreviewResponse(response)
}

// previewRequestFromEvent maps the callback to a request, rejecting a missing
// event body and a header app id that does not match the connected app.
func previewRequestFromEvent(appID string, ev *callback.URLPreviewGetEvent) (PreviewRequest, bool) {
	if appID == "" || ev == nil || ev.Event == nil || ev.EventReq == nil || len(ev.Body) == 0 {
		return PreviewRequest{}, false
	}
	if ev.EventV2Base == nil || ev.EventV2Base.Header == nil || strings.TrimSpace(ev.EventV2Base.Header.AppID) != appID {
		return PreviewRequest{}, false
	}
	req := PreviewRequest{
		AppID:     appID,
		TenantKey: ev.EventV2Base.Header.TenantKey,
		Host:      ev.Event.Host,
	}
	if operator := ev.Event.Operator; operator != nil {
		req.OperatorOpenID = operator.OpenID
		if operator.TenantKey != nil {
			req.OperatorTenantKey = *operator.TenantKey
		}
	}
	if previewContext := ev.Event.Context; previewContext != nil {
		req.URL = previewContext.URL
		req.PreviewToken = previewContext.PreviewToken
		req.OpenMessageID = previewContext.OpenMessageID
		req.OpenChatID = previewContext.OpenChatID
	}
	return req, true
}

// callPreviewHandler runs handler off the callback goroutine so a missed
// deadline still yields a response. A panicking handler is recovered and reported
// as not completed. The result channel is buffered so a late handler never
// blocks after the callback has answered.
func callPreviewHandler(ctx context.Context, handler PreviewHandler, req PreviewRequest) (PreviewResponse, bool) {
	type outcome struct {
		response  PreviewResponse
		completed bool
	}
	result := make(chan outcome, 1)
	go func() {
		completed := false
		defer func() {
			if recover() != nil || !completed {
				result <- outcome{}
			}
		}()
		response := handler(ctx, req)
		completed = true
		result <- outcome{response: response, completed: true}
	}()
	select {
	case got := <-result:
		return got.response, got.completed
	case <-ctx.Done():
		return PreviewResponse{}, false
	}
}

// inlinePreviewResponse renders a handler result as inline content. Feishu
// prefers i18n_title when the viewer's locale matches; Title is the fallback,
// taken from the handler or, when it is omitted, from the supplied i18n titles.
func inlinePreviewResponse(response PreviewResponse) *callback.URLPreviewGetResponse {
	i18n := make(map[string]string, len(response.I18nTitle))
	for locale, title := range response.I18nTitle {
		if trimmed := strings.TrimSpace(title); trimmed != "" {
			i18n[locale] = trimmed
		}
	}
	title := strings.TrimSpace(response.Title)
	if title == "" {
		title = previewTitleFallback(i18n)
	}
	if title == "" {
		return genericPreviewResponse()
	}
	inline := &callback.Inline{Title: title}
	if len(i18n) > 0 {
		inline.I18nTitle = i18n
	}
	return &callback.URLPreviewGetResponse{Inline: inline}
}

func previewTitleFallback(i18n map[string]string) string {
	for _, locale := range []string{"zh_cn", "en_us"} {
		if title := i18n[locale]; title != "" {
			return title
		}
	}
	fallbackLocale := ""
	for locale := range i18n {
		if fallbackLocale == "" || locale < fallbackLocale {
			fallbackLocale = locale
		}
	}
	return i18n[fallbackLocale]
}

func genericPreviewResponse() *callback.URLPreviewGetResponse {
	return &callback.URLPreviewGetResponse{Inline: &callback.Inline{
		Title:     previewFallbackTitle,
		I18nTitle: map[string]string{"zh_cn": previewFallbackTitle, "en_us": previewFallbackTitle},
	}}
}
