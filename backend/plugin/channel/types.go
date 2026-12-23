// Package channel defines the provider-neutral contract between the quality
// agents' IM runtime and one chat provider adapter.
//
// The package is pure: it imports neither backend/store nor
// backend/component/agentim. Provider implementations live in subpackages
// (backend/plugin/channel/feishu) and register themselves at compile time;
// domain tests use backend/plugin/channel/channeltest.
package channel

import "time"

// Provider identifies one chat provider integration. It is the registry key and
// a stable value in storage.
type Provider string

// ProviderFeishu is the Feishu (Lark) provider id. The contract owns the stable
// id vocabulary so callers can refer to a compiled-in provider without
// importing its adapter package; the adapter owns the label and capabilities.
const ProviderFeishu Provider = "feishu"

// IdentityKey identifies a platform account within one provider installation.
// Issuer is an opaque, adapter-defined trust partition (a tenant or workspace,
// or tenant+app when the provider scopes accounts per app); the adapter
// guarantees that the same account yields the same key across the apps it can
// correlate. Subject is the platform-stable account key and may be empty when
// the event only carries a channel-local identifier; it is never taken from
// message content.
type IdentityKey struct {
	Provider Provider
	Issuer   string
	Subject  string
}

// SenderKind says whether an inbound sender is a human or a bot.
type SenderKind string

const (
	// SenderHuman is a person's account.
	SenderHuman SenderKind = "human"
	// SenderBot is another bot's account.
	SenderBot SenderKind = "bot"
)

// Sender is the identity facts of an inbound event, card operator or chat
// metadata read. DisplayName is untrusted display text: it is never identity,
// matching or authorization input.
type Sender struct {
	Key            IdentityKey
	ChannelLocalID string // this app's addressing handle, e.g. Feishu open_id
	DisplayName    string
	Kind           SenderKind
}

// ChatType distinguishes a one-to-one conversation from a group chat. An empty
// value means the provider did not classify the chat and is not handled.
type ChatType string

const (
	// ChatTypeDirect is a one-to-one conversation between the bot and a person.
	ChatTypeDirect ChatType = "direct"
	// ChatTypeGroup is a group chat.
	ChatTypeGroup ChatType = "group"
)

// Mention is one @mention attached to a message. User carries the mentioned
// account; providers that only know a local identifier still set ChannelLocalID.
type Mention struct {
	Key           string // provider placeholder key, e.g. "@_user_1"
	User          Sender
	Name          string
	MentionedType string // provider mention type, e.g. "user" or "bot"
}

// MessageEvent is the normalized form of a message in a direct or group chat.
type MessageEvent struct {
	MessageID    string
	ChatID       string
	ChatType     ChatType
	MessageType  string // provider message type, e.g. "text" or "post"
	Text         string // human-readable text, mentions rendered as @name
	RawContent   string // provider content payload; kept for diagnostics, never stored
	ThreadID     string
	RootID       string
	ParentID     string
	Sender       Sender
	Mentions     []Mention
	MentionedBot bool
	CreateTime   time.Time
}

// EventKind is the normalized event class the product handles.
type EventKind string

const (
	// EventUnknown is a provider event the product does not handle.
	EventUnknown EventKind = "unknown"
	// EventMessage is a message from a human or another bot.
	EventMessage EventKind = "message"
	// EventChatLifecycle is a chat or membership change.
	EventChatLifecycle EventKind = "chat_lifecycle"
	// EventCardAction is a card button callback.
	EventCardAction EventKind = "card_action"
)

// Event is a normalized inbound event or card callback. EventType is the
// provider's raw event type for diagnostics; Kind selects the body. Raw holds
// the sanitized event body: the adapter removes verification tokens and any
// other credentials before the body is stored.
type Event struct {
	EventID   string
	EventType string
	AppID     string
	Issuer    string // trusted, adapter-derived trust partition, e.g. tenant key
	Kind      EventKind
	Message   *MessageEvent
	Chat      *ChatLifecycle
	Card      *CardAction
	Raw       []byte
}

// ChatLifecycleKind classifies a chat or membership event without leaking
// provider event-type strings into the domain.
type ChatLifecycleKind string

const (
	// ChatLifecycleUnknown is an unhandled provider chat event.
	ChatLifecycleUnknown ChatLifecycleKind = "unknown"
	// ChatLifecycleBotAdded means the bot joined the chat.
	ChatLifecycleBotAdded ChatLifecycleKind = "bot_added"
	// ChatLifecycleBotRemoved means the bot left or was removed from the chat.
	ChatLifecycleBotRemoved ChatLifecycleKind = "bot_removed"
	// ChatLifecycleUpdated means the chat settings or name changed.
	ChatLifecycleUpdated ChatLifecycleKind = "updated"
	// ChatLifecycleDisbanded means the chat was dissolved.
	ChatLifecycleDisbanded ChatLifecycleKind = "disbanded"
	// ChatLifecycleUserAdded means one or more members joined.
	ChatLifecycleUserAdded ChatLifecycleKind = "user_added"
	// ChatLifecycleUserRemoved means one or more members left.
	ChatLifecycleUserRemoved ChatLifecycleKind = "user_removed"
	// ChatLifecycleUserWithdrawn means one or more members were removed.
	ChatLifecycleUserWithdrawn ChatLifecycleKind = "user_withdrawn"
)

// ChatLifecycle is the normalized form of a chat or membership event. A
// provider includes only the fields relevant to the specific event, so every
// field other than Kind is optional; a lifecycle event without a chat id yields
// an empty ChatID rather than a normalization error.
type ChatLifecycle struct {
	Kind         ChatLifecycleKind
	ChatID       string
	Operator     Sender
	Name         string
	Mode         string
	Type         string
	External     bool
	AddedUsers   []Sender
	RemovedUsers []Sender
}

// ChatInfo is the chat metadata the runtime reads to bind and reconcile groups.
type ChatInfo struct {
	ChatID    string
	Name      string
	Mode      string // provider chat mode, e.g. "group" or "topic"
	Type      string // provider chat type, e.g. "private" or "public"
	Owner     Sender // may carry only ChannelLocalID
	External  bool   // the chat spans trust boundaries; bindings are refused
	Dissolved bool   // the chat no longer exists in a usable form
	UserCount int
	BotCount  int
}

// CardAction is a normalized card button callback. ActionValue is the opaque
// button payload the adapter rendered and must return verbatim; it is never a
// source of operator identity or business parameters.
type CardAction struct {
	Operator    Sender
	ChatID      string
	MessageID   string
	ActionValue map[string]any
}

// BotIdentity is the app bot's identity facts. Issuer and Subject may be empty
// when the provider does not expose them through the bot-info call; an
// authenticated event header remains the trusted issuer source.
type BotIdentity struct {
	Provider       Provider
	Issuer         string
	Subject        string
	ChannelLocalID string // e.g. Feishu open_id, used to detect @mentions of the bot
	DisplayName    string
}
