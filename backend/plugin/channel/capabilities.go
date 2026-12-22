package channel

import "time"

// Capabilities declares what a provider or a configured app can do. The domain
// branches on these flags instead of provider names; a flag that is false must
// have an explicit fallback policy rather than being assumed.
type Capabilities struct {
	// Messaging.
	DirectMessage bool // one-to-one conversations are supported
	GroupChats    bool // group chats are supported
	Threads       bool // replies can be grouped in a thread
	Mentions      bool // messages carry @mention metadata
	RichText      bool // Text is rendered as rich text (markdown) rather than plain text

	// Cards.
	Cards      bool // interactive cards can be sent
	CardUpdate bool // a sent card can be updated in place

	// Files.
	Files bool // outbound files can be uploaded and sent

	// Chat facts.
	ChatMetadata      bool // ChatInfo is available
	ChatList          bool // ListChats is available, enabling reconciliation
	ExternalChatFlag  bool // ChatInfo.External is authoritative
	ChatDissolvedFlag bool // ChatInfo.Dissolved is authoritative
	MembershipEvents  bool // chat member join/leave events are delivered

	// Transport.
	InboundConnection bool // the adapter opens a connection; false means ingress pushes events

	// Limits. Zero means the provider imposes no adapter-specific limit.
	MaxUploadBytes int64         // largest file the provider accepts
	MaxTextBytes   int           // largest text body the provider accepts
	SendInterval   time.Duration // per-chat pacing between outbound sends; 0 = product default
}
