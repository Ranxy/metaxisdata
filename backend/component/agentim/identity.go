package agentim

import (
	"context"
	"fmt"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/component/imidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// ImLinkAuditEvent is one successful account link the bridge asks the API layer
// to record. It carries no code, open id, union id or email: those are
// credentials or platform identifiers and stay out of the permanent ledger.
type ImLinkAuditEvent struct {
	ChannelID         int64
	ChannelResourceID string
	WorkspaceID       string
	PrincipalID       int32
	AccountResourceID string
	Provider          storepb.ImProvider
}

// ImLinkAuditor records a completed link. DataQualityService implements it;
// tests and a nil handler simply skip the audit row.
type ImLinkAuditor interface {
	RecordImLinkAudit(ctx context.Context, event ImLinkAuditEvent) error
}

func imSenderForMessage(channel *store.QualityAgentChannelMessage, message *ch.MessageEvent, issuer string) imidentity.Sender {
	return imSenderForOpenID(channel, message.Sender.ChannelLocalID, message.Sender.Key.Subject, issuer)
}

func imSenderForOpenID(channel *store.QualityAgentChannelMessage, openID, unionID, issuer string) imidentity.Sender {
	provider := imidentity.ProviderFromChannel(channel.Provider)
	return imidentity.Sender{
		Key: imidentity.IdentityKey{
			Provider: provider,
			Issuer:   strings.TrimSpace(issuer),
			Subject:  strings.TrimSpace(unionID),
		},
		AliasKind: imidentity.AliasKindOpenID,
		Alias:     strings.TrimSpace(openID),
	}
}

// ChannelProvider converts the stored channel provider enum to the channel
// contract's provider id. The contract owns the stable id vocabulary, derived
// from the enum name (FEISHU -> "feishu"); an unspecified provider yields ""
// so adapter opening fails loudly instead of guessing.
func ChannelProvider(provider storepb.QualityAgentChannelProvider) ch.Provider {
	if provider == storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED {
		return ""
	}
	name := strings.TrimPrefix(provider.String(), "QUALITY_AGENT_CHANNEL_PROVIDER_")
	return ch.Provider(strings.ToLower(name))
}

// providerForChannel prefers the adapter that delivered the event, falling back
// to the stored channel provider when no adapter is at hand (pure unit tests).
func providerForChannel(channel *store.QualityAgentChannelMessage, adapter ch.Adapter) ch.Provider {
	if adapter != nil {
		if provider := adapter.Provider(); provider != "" {
			return provider
		}
	}
	if channel == nil {
		return ""
	}
	return ChannelProvider(channel.Provider)
}

// providerSource is the persisted room-message source label for one provider
// (uppercased); it is derived from the adapter/provider id, never hardcoded.
func providerSource(provider ch.Provider) string {
	return strings.ToUpper(string(provider))
}

// providerMessageKey scopes an idempotency key to the provider that delivered
// the message (for example "acme:12:om_1").
func providerMessageKey(provider ch.Provider, channelID int64, messageID string) string {
	return fmt.Sprintf("%s:%d:%s", strings.ToLower(string(provider)), channelID, messageID)
}

// imProviderLabel is the user-facing provider name. The channel runtime is
// Feishu today; a second provider adds its label beside this helper rather than
// threading a product name through the identity model.
func imProviderLabel(provider storepb.ImProvider) string {
	switch provider {
	case storepb.ImProvider_IM_PROVIDER_FEISHU:
		return "Feishu"
	case storepb.ImProvider_IM_PROVIDER_DINGTALK:
		return "DingTalk"
	case storepb.ImProvider_IM_PROVIDER_WECOM:
		return "WeCom"
	case storepb.ImProvider_IM_PROVIDER_SLACK:
		return "Slack"
	case storepb.ImProvider_IM_PROVIDER_MSTEAMS:
		return "Microsoft Teams"
	case storepb.ImProvider_IM_PROVIDER_UNSPECIFIED:
		return "IM"
	default:
		return "IM"
	}
}
