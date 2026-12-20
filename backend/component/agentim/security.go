package agentim

import (
	"encoding/json"
)

// SanitizeEventPayload removes the verification and card callback tokens before
// an inbound event is stored. The raw body is kept for replay and debugging, but
// these two fields are credentials and must not sit in the metadata database.
func SanitizeEventPayload(raw []byte) []byte {
	if len(raw) == 0 {
		return raw
	}
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return raw
	}
	if header, ok := envelope["header"].(map[string]any); ok {
		delete(header, "token")
	}
	if event, ok := envelope["event"].(map[string]any); ok {
		delete(event, "token")
	}
	sanitized, err := json.Marshal(envelope)
	if err != nil {
		return raw
	}
	return sanitized
}
