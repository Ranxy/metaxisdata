package feishu

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel"
)

const (
	// maxTextBytes is Feishu's 30 KB message body limit; the outbox chunks text
	// below it. It is advertised through Capabilities().MaxTextBytes.
	maxTextBytes = 30 << 10
	// sendInterval keeps one bot under Feishu's 5 QPS per-chat send limit with a
	// wide margin. It is advertised through Capabilities().SendInterval.
	sendInterval = 200 * time.Millisecond

	eventTypeChatBotAdded   = "im.chat.member.bot.added_v1"
	eventTypeChatBotRemoved = "im.chat.member.bot.deleted_v1"
	eventTypeChatUpdated    = "im.chat.updated_v1"
	eventTypeChatDisbanded  = "im.chat.disbanded_v1"
)

// capabilities is the Feishu adapter baseline. The package registers the same
// value so callers can list providers without credentials.
var capabilities = channel.Capabilities{
	DirectMessage:     true,
	GroupChats:        true,
	Threads:           true,
	Mentions:          true,
	RichText:          true,
	Cards:             true,
	CardUpdate:        true,
	Files:             true,
	ChatMetadata:      true,
	ChatList:          true,
	ExternalChatFlag:  true,
	ChatDissolvedFlag: true,
	MembershipEvents:  true,
	InboundConnection: true,
	MaxUploadBytes:    MaxUploadBytes,
	MaxTextBytes:      maxTextBytes,
	SendInterval:      sendInterval,
}

func init() {
	channel.Register(channel.Registration{
		Provider:     channel.ProviderFeishu,
		Label:        "Feishu",
		Capabilities: capabilities,
	}, newAdapterFromCredentials)
}

func newAdapterFromCredentials(credentials channel.Credentials) (channel.Adapter, error) {
	return NewAdapter(Config{
		AppID:     credentials.AppID,
		AppSecret: credentials.AppSecret,
		BotOpenID: credentials.BotID,
	}), nil
}

// Adapter implements channel.Adapter for one Feishu app. It wraps the package's
// HTTP client, event normalization and long connection without changing their
// wire behavior.
type Adapter struct {
	cfg    Config
	client *Client

	mu    sync.Mutex
	hooks channel.ConnectionCallbacks
}

// NewAdapter returns a Feishu adapter for cfg. Config.OnReady and Config.OnError
// still work; SetConnectionHooks adds the runner's callbacks.
func NewAdapter(cfg Config) *Adapter {
	return &Adapter{cfg: cfg, client: NewClient(cfg)}
}

// Provider returns the Feishu provider id.
func (*Adapter) Provider() channel.Provider {
	return channel.ProviderFeishu
}

// Capabilities returns the Feishu baseline capabilities.
func (*Adapter) Capabilities() channel.Capabilities {
	return capabilities
}

// SetConnectionHooks installs the runner's connection callbacks. Call it before
// Start; it chains with Config.OnReady and Config.OnError.
func (a *Adapter) SetConnectionHooks(hooks channel.ConnectionCallbacks) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.hooks = hooks
}

// BotInfo reads the app bot's name and open id. The bot-info endpoint does not
// return the tenant, so Issuer stays empty; event headers are its trusted
// source.
func (a *Adapter) BotInfo(ctx context.Context) (channel.BotIdentity, error) {
	info, err := a.client.BotInfo(ctx)
	if err != nil {
		return channel.BotIdentity{}, adaptError(err)
	}
	if info == nil {
		return channel.BotIdentity{}, &channel.APIError{
			Provider: channel.ProviderFeishu,
			Kind:     channel.ErrorKindPermanent,
			Message:  "bot info response has no bot",
		}
	}
	return channel.BotIdentity{
		Provider:       channel.ProviderFeishu,
		ChannelLocalID: info.OpenID,
		DisplayName:    info.AppName,
	}, nil
}

// Normalize parses a raw event and returns its provider-neutral form. The
// returned Event.Raw is sanitized; the raw body in the event inbox is never
// stored with its verification tokens.
func (*Adapter) Normalize(eventType string, raw []byte, bot channel.BotIdentity) (*channel.Event, error) {
	event, err := Normalize(eventType, raw, bot.ChannelLocalID)
	if err != nil {
		return nil, err
	}
	return neutralEvent(event), nil
}

// SanitizeRaw removes Feishu's verification tokens from a raw event body.
func (*Adapter) SanitizeRaw(raw []byte) []byte {
	return SanitizeEventPayload(raw)
}

// Start runs the Feishu long connection and delivers each normalized event to
// onEvent. It blocks until ctx is done or the connection fails.
func (a *Adapter) Start(ctx context.Context, onEvent func(context.Context, *channel.Event)) error {
	if onEvent == nil {
		return errors.New("feishu: onEvent callback is required")
	}
	cfg := a.cfg
	cfg.OnReady, cfg.OnError = a.connectionHooks()
	return RunLongConnection(ctx, cfg, func(eventCtx context.Context, event *Event) {
		if event == nil {
			return
		}
		onEvent(eventCtx, neutralEvent(event))
	})
}

// Send delivers one text, card or file message through the Feishu OpenAPI.
func (a *Adapter) Send(ctx context.Context, request channel.SendRequest) (string, error) {
	if err := request.Validate(); err != nil {
		return "", err
	}
	switch {
	case request.File != nil:
		return a.sendFile(ctx, request)
	case request.Card != nil:
		return a.sendCard(ctx, request)
	default:
		return a.sendText(ctx, request)
	}
}

func (a *Adapter) sendText(ctx context.Context, request channel.SendRequest) (string, error) {
	if request.ReplyTo != "" {
		messageID, err := a.client.ReplyPost(ctx, request.ReplyTo, request.Text, request.IdempotencyKey, request.InThread)
		return messageID, adaptError(err)
	}
	messageID, err := a.client.SendPost(ctx, request.ChatID, request.Text, request.IdempotencyKey)
	return messageID, adaptError(err)
}

func (a *Adapter) sendCard(ctx context.Context, request channel.SendRequest) (string, error) {
	cardJSON, err := RenderCard(*request.Card)
	if err != nil {
		return "", err
	}
	if request.ReplyTo != "" {
		messageID, sendErr := a.client.ReplyCard(ctx, request.ReplyTo, cardJSON, request.IdempotencyKey, request.InThread)
		return messageID, adaptError(sendErr)
	}
	messageID, sendErr := a.client.SendCard(ctx, request.ChatID, cardJSON, request.IdempotencyKey)
	return messageID, adaptError(sendErr)
}

func (a *Adapter) sendFile(ctx context.Context, request channel.SendRequest) (string, error) {
	fileKey, err := a.client.UploadFile(ctx, request.File.Name, request.File.Data)
	if err != nil {
		return "", adaptError(err)
	}
	if request.ReplyTo != "" {
		messageID, sendErr := a.client.ReplyFile(ctx, request.ReplyTo, fileKey, request.IdempotencyKey, request.InThread)
		return messageID, adaptError(sendErr)
	}
	messageID, sendErr := a.client.SendFile(ctx, request.ChatID, fileKey, request.IdempotencyKey)
	return messageID, adaptError(sendErr)
}

// UpdateCard renders the card spec and replaces the target card's content.
func (a *Adapter) UpdateCard(ctx context.Context, request channel.CardUpdate) error {
	if err := request.Validate(); err != nil {
		return err
	}
	cardJSON, err := RenderCard(request.Card)
	if err != nil {
		return err
	}
	return adaptError(a.client.UpdateCard(ctx, request.MessageID, cardJSON))
}

// ChatInfo returns the provider-neutral chat metadata needed to bind a group.
func (a *Adapter) ChatInfo(ctx context.Context, chatID string) (*channel.ChatInfo, error) {
	info, err := a.client.ChatInfo(ctx, chatID)
	if err != nil {
		return nil, adaptError(err)
	}
	if info == nil {
		return nil, nil
	}
	neutral := neutralChatInfo(*info)
	return &neutral, nil
}

// ListChats returns every chat the app bot has joined.
func (a *Adapter) ListChats(ctx context.Context) ([]channel.ChatInfo, error) {
	infos, err := a.client.ListChats(ctx)
	if err != nil {
		return nil, adaptError(err)
	}
	result := make([]channel.ChatInfo, 0, len(infos))
	for _, info := range infos {
		result = append(result, neutralChatInfo(info))
	}
	return result, nil
}

func (a *Adapter) connectionHooks() (func(), func(error)) {
	a.mu.Lock()
	hooks := a.hooks
	a.mu.Unlock()
	base := a.cfg
	var onReady func()
	if base.OnReady != nil || hooks.OnReady != nil {
		onReady = func() {
			if base.OnReady != nil {
				base.OnReady()
			}
			if hooks.OnReady != nil {
				hooks.OnReady()
			}
		}
	}
	var onError func(error)
	if base.OnError != nil || hooks.OnError != nil {
		onError = func(err error) {
			if base.OnError != nil {
				base.OnError(err)
			}
			if hooks.OnError != nil {
				hooks.OnError(err)
			}
		}
	}
	return onReady, onError
}

// adaptError converts a Feishu API rejection into the neutral APIError while
// keeping the provider's diagnostic fields and error text. Transport failures
// stay as they are so ErrorKindOf can classify them.
func adaptError(err error) error {
	if err == nil {
		return nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr != nil {
		return &channel.APIError{
			Provider:   channel.ProviderFeishu,
			Kind:       neutralErrorKind(apiErr),
			Code:       apiErrorCode(apiErr),
			Message:    apiErr.Msg,
			HTTPStatus: apiErr.HTTPStatus,
			RetryAfter: apiErr.RetryAfter,
		}
	}
	return err
}

// neutralErrorKind maps Feishu's classification onto the contract's. The only
// divergence is code 232009: it is a dissolved chat, not a generic invalid
// request, so the domain can revoke the binding without knowing the code.
func neutralErrorKind(apiErr *APIError) channel.ErrorKind {
	if apiErr != nil && apiErr.Code == 232009 {
		return channel.ErrorKindChatDissolved
	}
	var kind ErrorKind
	if apiErr != nil {
		kind = classifyAPIError(apiErr)
	}
	switch kind {
	case ErrorKindUnknown:
		return channel.ErrorKindUnknown
	case ErrorKindRateLimited:
		return channel.ErrorKindRateLimited
	case ErrorKindTransient:
		return channel.ErrorKindTransient
	case ErrorKindDLP:
		return channel.ErrorKindDLP
	case ErrorKindPermission:
		return channel.ErrorKindPermission
	case ErrorKindThreadUnsupported:
		return channel.ErrorKindThreadUnsupported
	case ErrorKindInvalid:
		return channel.ErrorKindInvalid
	case ErrorKindPermanent:
		return channel.ErrorKindPermanent
	default:
		return channel.ErrorKindUnknown
	}
}

func apiErrorCode(apiErr *APIError) string {
	if apiErr == nil || apiErr.Code == 0 {
		return ""
	}
	return strconv.Itoa(apiErr.Code)
}

func neutralEvent(event *Event) *channel.Event {
	if event == nil {
		return nil
	}
	issuer := strings.TrimSpace(event.TenantKey)
	neutral := &channel.Event{
		EventID:   event.EventID,
		EventType: event.EventType,
		AppID:     event.AppID,
		Issuer:    issuer,
		Kind:      neutralEventKind(event.Kind),
		Raw:       SanitizeEventPayload(event.Raw),
	}
	switch event.Kind {
	case EventMessage:
		neutral.Message = neutralMessage(event.Message, issuer)
	case EventChatLifecycle:
		neutral.Chat = neutralChatLifecycle(event.Chat, issuer)
	case EventCardAction:
		neutral.Card = neutralCardAction(event.Card, issuer)
	case EventUnknown:
	default:
	}
	return neutral
}

func neutralEventKind(kind EventKind) channel.EventKind {
	switch kind {
	case EventUnknown:
		return channel.EventUnknown
	case EventMessage:
		return channel.EventMessage
	case EventChatLifecycle:
		return channel.EventChatLifecycle
	case EventCardAction:
		return channel.EventCardAction
	default:
		return channel.EventUnknown
	}
}

func neutralMessage(event *MessageEvent, issuer string) *channel.MessageEvent {
	if event == nil {
		return nil
	}
	mentions := make([]channel.Mention, 0, len(event.Mentions))
	for _, mention := range event.Mentions {
		mentions = append(mentions, channel.Mention{
			Key:           mention.Key,
			User:          neutralSender(mention.OpenID, mention.UnionID, mention.MentionedType, issuer),
			Name:          mention.Name,
			MentionedType: mention.MentionedType,
		})
	}
	return &channel.MessageEvent{
		MessageID:    event.MessageID,
		ChatID:       event.ChatID,
		ChatType:     neutralChatType(event.ChatType),
		MessageType:  event.MessageType,
		Text:         event.Text,
		RawContent:   event.RawContent,
		ThreadID:     event.ThreadID,
		RootID:       event.RootID,
		ParentID:     event.ParentID,
		Sender:       neutralSender(event.SenderOpenID, event.SenderUnionID, event.SenderType, issuer),
		Mentions:     mentions,
		MentionedBot: event.MentionedBot,
		CreateTime:   event.CreateTime,
	}
}

func neutralCardAction(action *CardAction, issuer string) *channel.CardAction {
	if action == nil {
		return nil
	}
	return &channel.CardAction{
		Operator:    neutralSender(action.OperatorOpenID, action.OperatorUnionID, "user", issuer),
		ChatID:      action.OpenChatID,
		MessageID:   action.OpenMessageID,
		ActionValue: action.ActionValue,
	}
}

func neutralChatLifecycle(chat *ChatLifecycle, issuer string) *channel.ChatLifecycle {
	if chat == nil {
		return nil
	}
	return &channel.ChatLifecycle{
		Kind:         neutralChatLifecycleKind(chat.EventType),
		ChatID:       chat.ChatID,
		Operator:     neutralSender(chat.OperatorOpenID, chat.OperatorUnionID, "user", issuer),
		Name:         chat.Name,
		Mode:         chat.ChatMode,
		Type:         chat.ChatType,
		External:     chat.External != nil && *chat.External,
		AddedUsers:   neutralUsers(chat.AddedUserOpenIDs, issuer),
		RemovedUsers: neutralUsers(chat.RemovedUserOpenIDs, issuer),
	}
}

func neutralChatLifecycleKind(eventType string) channel.ChatLifecycleKind {
	switch eventType {
	case eventTypeChatBotAdded:
		return channel.ChatLifecycleBotAdded
	case eventTypeChatBotRemoved:
		return channel.ChatLifecycleBotRemoved
	case eventTypeChatUpdated:
		return channel.ChatLifecycleUpdated
	case eventTypeChatDisbanded:
		return channel.ChatLifecycleDisbanded
	case eventTypeChatMemberUserAdded:
		return channel.ChatLifecycleUserAdded
	case eventTypeChatMemberUserDeleted:
		return channel.ChatLifecycleUserRemoved
	case eventTypeChatMemberUserWithdrawn:
		return channel.ChatLifecycleUserWithdrawn
	default:
		return channel.ChatLifecycleUnknown
	}
}

func neutralUsers(openIDs []string, issuer string) []channel.Sender {
	if len(openIDs) == 0 {
		return nil
	}
	users := make([]channel.Sender, 0, len(openIDs))
	for _, openID := range openIDs {
		users = append(users, neutralSender(openID, "", "user", issuer))
	}
	return users
}

func neutralChatInfo(info ChatInfo) channel.ChatInfo {
	return channel.ChatInfo{
		ChatID:    info.ChatID,
		Name:      info.Name,
		Mode:      info.ChatMode,
		Type:      info.ChatType,
		Owner:     neutralSender(info.OwnerID, "", "user", ""),
		External:  info.External,
		Dissolved: strings.EqualFold(strings.TrimSpace(info.ChatStatus), "dissolved"),
		UserCount: info.UserCount,
		BotCount:  info.BotCount,
	}
}

func neutralSender(openID, unionID, senderType, issuer string) channel.Sender {
	return channel.Sender{
		Key: channel.IdentityKey{
			Provider: channel.ProviderFeishu,
			Issuer:   issuer,
			Subject:  strings.TrimSpace(unionID),
		},
		ChannelLocalID: strings.TrimSpace(openID),
		Kind:           neutralSenderKind(senderType),
	}
}

func neutralSenderKind(senderType string) channel.SenderKind {
	switch strings.ToLower(strings.TrimSpace(senderType)) {
	case "user":
		return channel.SenderHuman
	case "bot":
		return channel.SenderBot
	default:
		return ""
	}
}

func neutralChatType(chatType string) channel.ChatType {
	switch strings.ToLower(strings.TrimSpace(chatType)) {
	case "p2p":
		return channel.ChatTypeDirect
	case "group":
		return channel.ChatTypeGroup
	default:
		return ""
	}
}

var _ channel.Adapter = (*Adapter)(nil)

var _ channel.ConnectionHooks = (*Adapter)(nil)
