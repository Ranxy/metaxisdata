package linkpreview

import (
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const maxStatusErrorRunes = 500

// ConnectionStatus is the process-local state of one preview long connection.
type ConnectionStatus struct {
	Connected bool
	Error     string
	At        time.Time
}

// PreviewStatus is the last url.preview.get callback handled by this process.
type PreviewStatus struct {
	At      time.Time
	Outcome string
	Kind    string
}

// StatusBoard keeps the runtime state the link-preview settings page shows
// while an operator sets up their Feishu app: whether the preview connection is
// up and what the last callback did. It is deliberately process-local; a
// restart clears it and a second replica has its own answer.
type StatusBoard struct {
	mu          sync.RWMutex
	connections map[string]ConnectionStatus
	previews    map[string]PreviewStatus
}

// NewStatusBoard builds an empty runtime status board.
func NewStatusBoard() *StatusBoard {
	return &StatusBoard{
		connections: map[string]ConnectionStatus{},
		previews:    map[string]PreviewStatus{},
	}
}

// SetConnection records a connection transition for one identity provider.
func (b *StatusBoard) SetConnection(idpResourceID string, connected bool, errText string, at time.Time) {
	if b == nil || idpResourceID == "" {
		return
	}
	errText = strings.TrimSpace(errText)
	if utf8.RuneCountInString(errText) > maxStatusErrorRunes {
		runes := []rune(errText)
		errText = string(runes[:maxStatusErrorRunes]) + "…"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.connections[idpResourceID] = ConnectionStatus{Connected: connected, Error: errText, At: at}
}

// Disconnect marks the connection as not established while keeping the last
// error, so a failed connection that then exits still reports why.
func (b *StatusBoard) Disconnect(idpResourceID string, at time.Time) {
	if b == nil || idpResourceID == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	status := b.connections[idpResourceID]
	status.Connected = false
	status.At = at
	b.connections[idpResourceID] = status
}

// Connection returns the current connection state for one identity provider.
func (b *StatusBoard) Connection(idpResourceID string) ConnectionStatus {
	if b == nil || idpResourceID == "" {
		return ConnectionStatus{}
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.connections[idpResourceID]
}

// RecordPreview keeps the last callback outcome per Feishu app. The app id is
// the callback's scope, so one provider's callback cannot overwrite another's.
func (b *StatusBoard) RecordPreview(appID, outcome, kind string, at time.Time) {
	if b == nil || appID == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.previews[appID] = PreviewStatus{At: at, Outcome: outcome, Kind: kind}
}

// LastPreview returns the last callback handled for one Feishu app.
func (b *StatusBoard) LastPreview(appID string) PreviewStatus {
	if b == nil || appID == "" {
		return PreviewStatus{}
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.previews[appID]
}
