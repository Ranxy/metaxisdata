// Package feishu is the Feishu channel adapter for quality-agent IM: it
// normalizes inbound events and card callbacks, sends outbound messages through
// the OpenAPI client, and runs the long connection that receives events.
package feishu

import (
	"net/http"
	"strings"
)

const (
	defaultBaseDomain  = "https://open.feishu.cn"
	defaultOAuthDomain = "https://accounts.feishu.cn"
)

// Config configures one Feishu app.
type Config struct {
	AppID       string
	AppSecret   string
	BaseDomain  string // default https://open.feishu.cn
	OAuthDomain string // default https://accounts.feishu.cn

	// BotOpenID is the bot's open_id. Normalize callers pass it to detect
	// @mentions; RunLongConnection resolves it with BotInfo when empty.
	BotOpenID string
	// HTTPClient overrides the client used for OpenAPI requests. A nil value
	// uses a client with a 20-second timeout.
	HTTPClient *http.Client
	// OnReady and OnError optionally observe the long connection lifecycle.
	OnReady func()
	OnError func(error)
}

func (cfg *Config) normalize() {
	cfg.AppID = strings.TrimSpace(cfg.AppID)
	cfg.AppSecret = strings.TrimSpace(cfg.AppSecret)
	cfg.BaseDomain = strings.TrimRight(strings.TrimSpace(cfg.BaseDomain), "/")
	if cfg.BaseDomain == "" {
		cfg.BaseDomain = defaultBaseDomain
	}
	cfg.OAuthDomain = strings.TrimRight(strings.TrimSpace(cfg.OAuthDomain), "/")
	if cfg.OAuthDomain == "" {
		cfg.OAuthDomain = defaultOAuthDomain
	}
	cfg.BotOpenID = strings.TrimSpace(cfg.BotOpenID)
}
