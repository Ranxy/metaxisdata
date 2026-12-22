package channel

import (
	"strings"
)

// FileUpload is one file's display name and bytes. The adapter uploads the bytes
// with its provider's upload API before sending the file message; callers never
// see a provider file key.
type FileUpload struct {
	Name string
	Data []byte
}

// SendRequest is one outbound message. It carries exactly one body: Text (a
// markdown string the adapter renders in its native rich-text format), Card, or
// File. ReplyTo targets an existing message and InThread asks for a threaded
// reply; InThread is ignored when ReplyTo is empty. IdempotencyKey is the
// provider-side deduplication token; the caller owns its determinism.
type SendRequest struct {
	ChatID         string
	ReplyTo        string
	InThread       bool
	IdempotencyKey string
	Text           string
	Card           *CardSpec
	File           *FileUpload
}

// Validate checks the request's required fields and that exactly one body is
// set. A rejection is classified ErrorKindInvalid so callers treat it as
// terminal.
func (r SendRequest) Validate() error {
	if strings.TrimSpace(r.ChatID) == "" {
		return &APIError{Kind: ErrorKindInvalid, Message: "a send request needs a chat id"}
	}
	bodies := 0
	if r.Text != "" {
		bodies++
	}
	if r.Card != nil {
		bodies++
	}
	if r.File != nil {
		bodies++
	}
	switch {
	case bodies == 0:
		return &APIError{Kind: ErrorKindInvalid, Message: "a send request needs a text, card or file body"}
	case bodies > 1:
		return &APIError{Kind: ErrorKindInvalid, Message: "a send request carries more than one body"}
	default:
		return nil
	}
}

// CardUpdate replaces the content of a card the bot already sent.
type CardUpdate struct {
	MessageID string
	Card      CardSpec
}

// Validate checks that the update names the card message it replaces. A
// rejection is classified ErrorKindInvalid so callers treat it as terminal.
func (r CardUpdate) Validate() error {
	if strings.TrimSpace(r.MessageID) == "" {
		return &APIError{Kind: ErrorKindInvalid, Message: "a card update needs a message id"}
	}
	return nil
}
