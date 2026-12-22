package channel

import "context"

// Credentials are the generic credentials of one configured channel. A provider
// adapter maps them onto its own app credentials; provider-specific settings
// stay inside the adapter.
type Credentials struct {
	AppID     string
	AppSecret string
	// BotID is the bot's channel-local identity when the channel already knows
	// it (e.g. Feishu open_id). An empty value lets the adapter resolve it
	// through BotInfo when it needs it.
	BotID string
}

// ConnectionCallbacks lets the runner observe an inbound connection. An adapter
// whose Capabilities().InboundConnection is true may implement ConnectionHooks;
// the runner type-asserts for it before Start.
type ConnectionCallbacks struct {
	// OnReady runs when the connection is established, including reconnects.
	OnReady func()
	// OnError observes a connection-level failure; Start still reports the
	// terminal error.
	OnError func(error)
}

// ConnectionHooks is the optional interface of an adapter that reports its
// inbound connection lifecycle. SetConnectionHooks must be called before Start.
type ConnectionHooks interface {
	SetConnectionHooks(hooks ConnectionCallbacks)
}

// Adapter is one provider implementation for one configured app.
//
// Normalize, Send, UpdateCard, ChatInfo, ListChats and BotInfo are safe for
// concurrent use. Start is the inbound connection: it blocks until ctx is done
// or the connection fails and must be called only when
// Capabilities().InboundConnection is true. Adapters that rely on ingress push
// events instead return an error from Start.
type Adapter interface {
	// Provider returns the adapter's provider id.
	Provider() Provider
	// Capabilities returns what this configured app can do. It may report fewer
	// features than the provider's registration baseline when the app's scopes
	// cannot provide them.
	Capabilities() Capabilities
	// BotInfo reads the app bot's identity.
	BotInfo(ctx context.Context) (BotIdentity, error)
	// Normalize parses a stored raw event body. eventType selects the
	// normalization path and may be empty when the body carries it; bot supplies
	// the bot's channel-local id for @mention detection. Event.Raw in the result
	// is sanitized.
	Normalize(eventType string, raw []byte, bot BotIdentity) (*Event, error)
	// SanitizeRaw removes verification tokens and other credentials from a raw
	// event body before it is stored or replayed.
	SanitizeRaw(raw []byte) []byte
	// Start opens the inbound connection and calls onEvent for every accepted
	// event. It blocks until ctx is done or the connection fails; the callback
	// must return quickly because the provider expects an ACK within seconds.
	Start(ctx context.Context, onEvent func(context.Context, *Event)) error
	// Send delivers one text, card or file message and returns the provider's
	// external message id.
	Send(ctx context.Context, req SendRequest) (externalMessageID string, err error)
	// UpdateCard replaces the content of a card the bot already sent.
	UpdateCard(ctx context.Context, req CardUpdate) error
	// ChatInfo reads the chat metadata needed to bind or reconcile a group.
	ChatInfo(ctx context.Context, chatID string) (*ChatInfo, error)
	// ListChats lists every chat the app bot has joined.
	ListChats(ctx context.Context) ([]ChatInfo, error)
}
