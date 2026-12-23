// Package channeltest provides an in-memory channel.Adapter for domain tests.
//
// The fake records every outbound request, replays scripted events and chat
// metadata, and lets a test inject errors per operation, so bridge, outbox and
// reconcile tests can run against the same contract as a real adapter without
// importing a provider package.
package channeltest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel"
)

// DefaultProvider is the provider id of a fake created by New.
const DefaultProvider channel.Provider = "fake"

// DefaultCapabilities is the baseline every fake starts with: all feature flags
// on and no adapter-specific limits. Override with WithCapabilities.
func DefaultCapabilities() channel.Capabilities {
	return channel.Capabilities{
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
	}
}

// Fake is an in-memory channel.Adapter. Configuration is set before use;
// captures are safe for concurrent reads while Start runs.
type Fake struct {
	mu sync.Mutex

	provider     channel.Provider
	label        string
	capabilities channel.Capabilities
	bot          channel.BotIdentity

	startEvents   []*channel.Event
	startErr      error
	normalized    []*channel.Event
	normalizedRaw map[string]*channel.Event
	normalizeErr  error

	botErr error

	chats    map[string]channel.ChatInfo
	chatList []channel.ChatInfo
	chatErr  error
	listErr  error

	sends         []channel.SendRequest
	sendErr       error
	nextMessageID int

	cardUpdates []channel.CardUpdate
	cardErr     error

	hooks channel.ConnectionCallbacks
}

// New returns a fake adapter with provider "fake", the full capability baseline
// and no scripted behavior.
func New() *Fake {
	return &Fake{
		provider:     DefaultProvider,
		label:        "Fake",
		capabilities: DefaultCapabilities(),
		bot: channel.BotIdentity{
			Provider:       DefaultProvider,
			ChannelLocalID: "fake_bot",
			DisplayName:    "Fake Bot",
		},
		chats:         map[string]channel.ChatInfo{},
		normalizedRaw: map[string]*channel.Event{},
	}
}

// WithProvider overrides the provider id. An empty id is ignored.
func (f *Fake) WithProvider(provider channel.Provider) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	if provider != "" {
		f.provider = provider
		if f.bot.Provider == "" || f.bot.Provider == DefaultProvider {
			f.bot.Provider = provider
		}
	}
	return f
}

// WithLabel overrides the label Register uses.
func (f *Fake) WithLabel(label string) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	if label != "" {
		f.label = label
	}
	return f
}

// WithCapabilities replaces the capability baseline.
func (f *Fake) WithCapabilities(capabilities channel.Capabilities) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.capabilities = capabilities
	return f
}

// WithBot replaces the identity BotInfo returns. An empty Provider is filled
// from the fake's provider.
func (f *Fake) WithBot(bot channel.BotIdentity) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	if bot.Provider == "" {
		bot.Provider = f.provider
	}
	f.bot = bot
	return f
}

// ScriptEvents queues events Start delivers in order. Each event is sanitized
// and recorded so a later Normalize call with the stored raw payload returns the
// same event. An event without Raw uses its EventID as the raw payload.
func (f *Fake) ScriptEvents(events ...*channel.Event) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startEvents = append(f.startEvents, events...)
	return f
}

// ScriptNormalize queues events Normalize returns when the raw payload does not
// match a previously delivered event.
func (f *Fake) ScriptNormalize(events ...*channel.Event) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.normalized = append(f.normalized, events...)
	return f
}

// AddChat scripts one chat for ChatInfo and ListChats. Adding a chat id again
// replaces it in both places.
func (f *Fake) AddChat(info channel.ChatInfo) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addChatLocked(info)
	return f
}

// SetChats replaces every scripted chat.
func (f *Fake) SetChats(chats ...channel.ChatInfo) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chats = map[string]channel.ChatInfo{}
	f.chatList = nil
	for _, info := range chats {
		f.addChatLocked(info)
	}
	return f
}

func (f *Fake) addChatLocked(info channel.ChatInfo) {
	if info.ChatID == "" {
		return
	}
	f.chats[info.ChatID] = info
	for i := range f.chatList {
		if f.chatList[i].ChatID == info.ChatID {
			f.chatList[i] = info
			return
		}
	}
	f.chatList = append(f.chatList, info)
}

// SetStartError makes Start fail with err instead of connecting.
func (f *Fake) SetStartError(err error) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startErr = err
	return f
}

// SetNormalizeError makes Normalize fail with err.
func (f *Fake) SetNormalizeError(err error) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.normalizeErr = err
	return f
}

// SetBotError makes BotInfo fail with err.
func (f *Fake) SetBotError(err error) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.botErr = err
	return f
}

// SetSendError makes Send fail with err; nil clears it.
func (f *Fake) SetSendError(err error) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sendErr = err
	return f
}

// SetUpdateCardError makes UpdateCard fail with err; nil clears it.
func (f *Fake) SetUpdateCardError(err error) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cardErr = err
	return f
}

// SetChatInfoError makes ChatInfo fail with err; nil clears it.
func (f *Fake) SetChatInfoError(err error) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatErr = err
	return f
}

// SetListChatsError makes ListChats fail with err; nil clears it.
func (f *Fake) SetListChatsError(err error) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listErr = err
	return f
}

// SetConnectionHooks installs the runner's connection callbacks. Start calls
// OnReady once it begins delivering events and OnError when the scripted start
// error fires.
func (f *Fake) SetConnectionHooks(hooks channel.ConnectionCallbacks) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hooks = hooks
}

// Provider returns the fake's provider id.
func (f *Fake) Provider() channel.Provider {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.provider
}

// Label returns the label Register uses.
func (f *Fake) Label() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.label
}

// Capabilities returns the fake's capability baseline.
func (f *Fake) Capabilities() channel.Capabilities {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.capabilities
}

// BotInfo returns the scripted bot identity.
func (f *Fake) BotInfo(context.Context) (channel.BotIdentity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.botErr != nil {
		return channel.BotIdentity{}, f.botErr
	}
	return f.bot, nil
}

// Normalize returns the scripted event matching the raw payload, then the next
// event queued by ScriptNormalize.
func (f *Fake) Normalize(eventType string, raw []byte, _ channel.BotIdentity) (*channel.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.normalizeErr != nil {
		return nil, f.normalizeErr
	}
	sanitized := bytes.Clone(raw)
	if event, ok := f.normalizedRaw[eventKey(eventType, sanitized)]; ok {
		return cloneEvent(event), nil
	}
	if len(f.normalized) > 0 {
		event := f.normalized[0]
		f.normalized = f.normalized[1:]
		return cloneEvent(event), nil
	}
	return nil, fmt.Errorf("channeltest: no scripted event for type %q", eventType)
}

// SanitizeRaw returns a copy of the raw body; the fake has no credentials to
// strip.
func (*Fake) SanitizeRaw(raw []byte) []byte {
	return bytes.Clone(raw)
}

// Start delivers the scripted events and then blocks until ctx is done, like a
// healthy long connection. It returns an error when the fake's InboundConnection
// capability is false, matching an ingress-only provider.
func (f *Fake) Start(ctx context.Context, onEvent func(context.Context, *channel.Event)) error {
	if onEvent == nil {
		return errors.New("channeltest: onEvent callback is required")
	}
	if ctx.Err() != nil {
		// A canceled Start is a clean stop, not a connection failure.
		return nil //nolint:nilerr // cancellation ends Start cleanly
	}
	f.mu.Lock()
	startErr := f.startErr
	events := f.startEvents
	f.startEvents = nil
	inbound := f.capabilities.InboundConnection
	hooks := f.hooks
	f.mu.Unlock()
	if !inbound {
		return errors.New("channeltest: the fake has no inbound connection")
	}
	if startErr != nil {
		if hooks.OnError != nil {
			hooks.OnError(startErr)
		}
		return startErr
	}
	if hooks.OnReady != nil {
		hooks.OnReady()
	}
	for _, event := range events {
		prepared := f.prepareEvent(event)
		if ctx.Err() != nil {
			// A canceled Start is a clean stop, not a connection failure.
			return nil //nolint:nilerr // cancellation ends Start cleanly
		}
		onEvent(ctx, prepared)
	}
	<-ctx.Done()
	return nil
}

func (f *Fake) prepareEvent(event *channel.Event) *channel.Event {
	if event == nil {
		return nil
	}
	prepared := cloneEvent(event)
	if len(prepared.Raw) == 0 && prepared.EventID != "" {
		prepared.Raw = []byte(prepared.EventID)
	}
	prepared.Raw = f.SanitizeRaw(prepared.Raw)
	f.mu.Lock()
	f.normalizedRaw[eventKey(prepared.EventType, prepared.Raw)] = prepared
	f.mu.Unlock()
	return prepared
}

func eventKey(eventType string, raw []byte) string {
	return eventType + "\x00" + string(raw)
}

// Send records the request and returns fake_message_N, or the scripted error.
func (f *Fake) Send(_ context.Context, request channel.SendRequest) (string, error) {
	if err := request.Validate(); err != nil {
		return "", err
	}
	if request.File != nil {
		if err := f.validateFile(request.File); err != nil {
			return "", err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.nextMessageID++
	messageID := fmt.Sprintf("fake_message_%d", f.nextMessageID)
	f.sends = append(f.sends, cloneSendRequest(request))
	return messageID, nil
}

func (f *Fake) validateFile(file *channel.FileUpload) error {
	provider := f.Provider()
	if strings.TrimSpace(file.Name) == "" {
		return &channel.APIError{Provider: provider, Kind: channel.ErrorKindInvalid, Message: "upload file name is required"}
	}
	if len(file.Data) == 0 {
		return &channel.APIError{Provider: provider, Kind: channel.ErrorKindInvalid, Message: "upload file is empty"}
	}
	f.mu.Lock()
	limit := f.capabilities.MaxUploadBytes
	f.mu.Unlock()
	if limit > 0 && int64(len(file.Data)) > limit {
		return &channel.APIError{
			Provider: provider,
			Kind:     channel.ErrorKindInvalid,
			Message:  fmt.Sprintf("upload file is %d bytes, over the %d-byte limit", len(file.Data), limit),
		}
	}
	return nil
}

// UpdateCard records the update or returns the scripted error.
func (f *Fake) UpdateCard(_ context.Context, request channel.CardUpdate) error {
	if err := request.Validate(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cardErr != nil {
		return f.cardErr
	}
	f.cardUpdates = append(f.cardUpdates, channel.CardUpdate{
		MessageID: request.MessageID,
		Card:      cloneCardSpec(request.Card),
	})
	return nil
}

// ChatInfo returns the scripted chat or the scripted error. A chat that was
// never scripted is an error rather than a silent nil.
func (f *Fake) ChatInfo(_ context.Context, chatID string) (*channel.ChatInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.chatErr != nil {
		return nil, f.chatErr
	}
	info, ok := f.chats[chatID]
	if !ok {
		return nil, fmt.Errorf("channeltest: chat %q is not scripted", chatID)
	}
	return &info, nil
}

// ListChats returns the scripted chats in the order they were added.
func (f *Fake) ListChats(context.Context) ([]channel.ChatInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	chats := make([]channel.ChatInfo, len(f.chatList))
	copy(chats, f.chatList)
	return chats, nil
}

// Sends returns a copy of every recorded send request.
func (f *Fake) Sends() []channel.SendRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	sends := make([]channel.SendRequest, len(f.sends))
	for i, request := range f.sends {
		sends[i] = cloneSendRequest(request)
	}
	return sends
}

// CardUpdates returns a copy of every recorded card update.
func (f *Fake) CardUpdates() []channel.CardUpdate {
	f.mu.Lock()
	defer f.mu.Unlock()
	updates := make([]channel.CardUpdate, len(f.cardUpdates))
	for i, update := range f.cardUpdates {
		updates[i] = channel.CardUpdate{MessageID: update.MessageID, Card: cloneCardSpec(update.Card)}
	}
	return updates
}

// Register registers the fake under its provider id so channel.Open returns it.
// Like channel.Register, it panics when the provider is empty or already
// registered.
func Register(f *Fake) {
	channel.Register(channel.Registration{
		Provider:     f.Provider(),
		Label:        f.Label(),
		Capabilities: f.Capabilities(),
	}, func(channel.Credentials) (channel.Adapter, error) {
		return f, nil
	})
}

func cloneEvent(event *channel.Event) *channel.Event {
	if event == nil {
		return nil
	}
	cloned := *event
	cloned.Raw = bytes.Clone(event.Raw)
	return &cloned
}

func cloneSendRequest(request channel.SendRequest) channel.SendRequest {
	cloned := request
	if request.Card != nil {
		card := cloneCardSpec(*request.Card)
		cloned.Card = &card
	}
	if request.File != nil {
		file := *request.File
		file.Data = bytes.Clone(request.File.Data)
		cloned.File = &file
	}
	return cloned
}

func cloneCardSpec(spec channel.CardSpec) channel.CardSpec {
	cloned := spec
	cloned.Lines = append([]string(nil), spec.Lines...)
	if spec.Link != nil {
		link := *spec.Link
		cloned.Link = &link
	}
	if len(spec.Buttons) > 0 {
		cloned.Buttons = make([]channel.CardButton, len(spec.Buttons))
		for i, button := range spec.Buttons {
			cloned.Buttons[i] = button
			cloned.Buttons[i].Payload = clonePayload(button.Payload)
		}
	}
	return cloned
}

func clonePayload(payload map[string]any) map[string]any {
	if payload == nil {
		return nil
	}
	cloned := make(map[string]any, len(payload))
	for key, value := range payload {
		cloned[key] = value
	}
	return cloned
}

var (
	_ channel.Adapter         = (*Fake)(nil)
	_ channel.ConnectionHooks = (*Fake)(nil)
)
