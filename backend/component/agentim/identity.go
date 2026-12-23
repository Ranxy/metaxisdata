package agentim

import (
	"context"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/component/imidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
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

func imSenderForMessage(channel *store.QualityAgentChannelMessage, message *feishu.MessageEvent, issuer string) imidentity.Sender {
	return imSenderForOpenID(channel, message.SenderOpenID, message.SenderUnionID, issuer)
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
