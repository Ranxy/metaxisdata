package agentim

import (
	"context"
)

// OwnerChannelMessage is one owner direct message that arrived through an
// external channel. It has already been deduplicated by its room row; the
// handler applies the same validation, workspace token limit, ask-answer path and
// wake as the product's SendQualityAgentMessage.
type OwnerChannelMessage struct {
	AgentID           int64
	PrincipalID       int32
	Content           string
	ReplyToAsk        string
	RoomMessageID     int64
	ExternalMessageID string
	SenderExternalID  string
	IdempotencyKey    string
}

// OwnerChannelResult identifies what the handler wrote.
type OwnerChannelResult struct {
	AgentResourceID        string
	ConversationResourceID string
	Seq                    int64
	AnsweredAsk            bool
}

// OwnerChannelHandler is the product side of the owner DM bridge. The API
// service implements it; the bridge never writes the owner lane itself.
type OwnerChannelHandler interface {
	ReceiveOwnerChannelMessage(ctx context.Context, message OwnerChannelMessage) (*OwnerChannelResult, error)
}
