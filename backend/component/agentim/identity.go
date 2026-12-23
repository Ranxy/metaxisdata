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

// StoreChannelProvider is the inverse of ChannelProvider: it maps a channel
// contract provider id onto the stored enum by name, so a provider added to
// both vocabularies needs no new branch here. false means the enum has no such
// provider.
func StoreChannelProvider(provider ch.Provider) (storepb.QualityAgentChannelProvider, bool) {
	name := strings.ToUpper(strings.TrimSpace(string(provider)))
	if name == "" {
		return storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED, false
	}
	value, ok := storepb.QualityAgentChannelProvider_value["QUALITY_AGENT_CHANNEL_PROVIDER_"+name]
	if !ok {
		return storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED, false
	}
	return storepb.QualityAgentChannelProvider(value), true
}

// providerForChannel prefers the adapter that delivered the event, falling back
// to the stored channel provider when no adapter is at hand (pure unit tests).
// In production the registry opens the adapter for the channel's stored
// provider and refuses a mismatched adapter, so both values name the same
// provider; only a test that injects a fake over a real row can differ, and the
// stored provider remains authoritative for identity resolution.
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

// adapterCapabilities returns what the adapter can do. A nil adapter (pure
// unit tests) is treated as the full baseline so tests that do not exercise a
// capability keep their existing behavior; a real adapter always states its own.
func adapterCapabilities(adapter ch.Adapter) ch.Capabilities {
	if adapter == nil {
		return ch.Capabilities{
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
	return adapter.Capabilities()
}

// imProviderLabel is the user-facing provider name. A compiled-in channel
// adapter supplies its own label; providers that exist only as an identity
// vocabulary (no channel runtime yet) keep the label below.
func imProviderLabel(provider storepb.ImProvider) string {
	if provider != storepb.ImProvider_IM_PROVIDER_UNSPECIFIED {
		name := strings.TrimPrefix(provider.String(), "IM_PROVIDER_")
		if name != "" && name != provider.String() {
			if registration, ok := ch.Lookup(ch.Provider(strings.ToLower(name))); ok && registration.Label != "" {
				return registration.Label
			}
		}
	}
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
