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

// Subscriptions configured for the long connection match the B0 scope set.
var longConnectionEventTypes = []string{
	eventTypeMessage,
	"im.chat.updated_v1",
	"im.chat.disbanded_v1",
	"im.chat.member.bot.added_v1",
	"im.chat.member.bot.deleted_v1",
	"im.chat.member.user.added_v1",
	"im.chat.member.user.deleted_v1",
	"im.chat.member.user.withdrawn_v1",
}

const botIdentityTimeout = 15 * time.Second

// RunLongConnection connects with larkws and calls onEvent for every subscribed
// event and card callback, synchronously inside the SDK callback. onEvent must
// return quickly — it only persists raw events — because Feishu expects the ACK
// within three seconds; the callback context is passed through unchanged. The
// call blocks until ctx is cancelled or Start returns. Bodies that fail to
// normalize are dropped, never failing the ACK.
//
// cfg.BotOpenID is optional. When empty, the bot identity is resolved once with
// BotInfo before connecting because MentionedBot depends on it.
func RunLongConnection(ctx context.Context, cfg Config, onEvent func(context.Context, *Event)) error {
	if onEvent == nil {
		return errors.New("feishu: onEvent callback is required")
	}
	cfg.normalize()
	if cfg.AppID == "" || cfg.AppSecret == "" {
		return errors.New("feishu: app id and app secret are required")
	}
	botOpenID, err := resolveBotOpenID(ctx, cfg)
	if err != nil {
		if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return nil
		}
		return err
	}
	options := []larkws.ClientOption{
		larkws.WithEventHandler(newLongConnectionDispatcher(botOpenID, onEvent)),
		larkws.WithDomain(cfg.BaseDomain),
		larkws.WithAutoReconnect(true),
		larkws.WithLogLevel(larkcore.LogLevelWarn),
	}
	if cfg.OnReady != nil {
		options = append(options, larkws.WithOnReady(cfg.OnReady))
	}
	if cfg.OnError != nil {
		options = append(options, larkws.WithOnError(cfg.OnError))
	}
	wsClient := larkws.NewClient(cfg.AppID, cfg.AppSecret, options...)
	if err := wsClient.Start(ctx); err != nil {
		if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return nil
		}
		return fmt.Errorf("feishu: long connection stopped: %w", err)
	}
	return nil
}

func resolveBotOpenID(ctx context.Context, cfg Config) (string, error) {
	if cfg.BotOpenID != "" {
		return cfg.BotOpenID, nil
	}
	fetchCtx, cancel := context.WithTimeout(ctx, botIdentityTimeout)
	defer cancel()
	info, err := NewClient(cfg).BotInfo(fetchCtx)
	if err != nil {
		return "", fmt.Errorf("feishu: resolve bot open id: %w", err)
	}
	if strings.TrimSpace(info.OpenID) == "" {
		return "", errors.New("feishu: bot info did not return an open id")
	}
	return strings.TrimSpace(info.OpenID), nil
}

func newLongConnectionDispatcher(botOpenID string, onEvent func(context.Context, *Event)) *dispatcher.EventDispatcher {
	eventDispatcher := dispatcher.NewEventDispatcher("", "")
	eventDispatcher.InitConfig(larkevent.WithLogLevel(larkcore.LogLevelWarn))
	for _, eventType := range longConnectionEventTypes {
		eventDispatcher.OnCustomizedEvent(eventType, func(ctx context.Context, req *larkevent.EventReq) error {
			dispatchEvent(ctx, eventType, eventBody(req), botOpenID, onEvent)
			return nil
		})
	}
	eventDispatcher.OnP2CardActionTrigger(func(ctx context.Context, ev *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
		var req *larkevent.EventReq
		if ev != nil {
			req = ev.EventReq
		}
		dispatchEvent(ctx, eventTypeCardAction, eventBody(req), botOpenID, onEvent)
		return &callback.CardActionTriggerResponse{}, nil
	})
	return eventDispatcher
}

func dispatchEvent(ctx context.Context, eventType string, raw []byte, botOpenID string, onEvent func(context.Context, *Event)) {
	if len(raw) == 0 || onEvent == nil {
		return
	}
	event, err := Normalize(eventType, raw, botOpenID)
	if err != nil {
		return
	}
	onEvent(ctx, event)
}

func eventBody(req *larkevent.EventReq) []byte {
	if req == nil {
		return nil
	}
	return req.Body
}
