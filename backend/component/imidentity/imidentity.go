// Package imidentity holds the provider-neutral identity types and the pure
// account/alias resolution decision shared by the store and the channel bridge.
//
// An IM account is a product-level link between one product user and one
// platform account within an issuer (for Feishu, a tenant/developer scope).
// Channel-local identifiers are aliases. Only the account is authority; an
// alias is a routing observation, and the resolver keeps the two keys in
// agreement or fails closed.
package imidentity

import (
	"strings"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// AliasKindOpenID is the only channel-local alias kind implemented today. It
// matches Feishu's open_id and is deliberately a string: future providers can
// add staff_id, user_id or channel_user_id without changing the account model.
const AliasKindOpenID = "open_id"

// IdentityKey identifies a platform account within one provider installation.
// Subject may be empty when the event only carries a channel-local alias (a
// direct message with no union_id, or a chat owner read from chat metadata).
type IdentityKey struct {
	Provider storepb.ImProvider
	Issuer   string
	Subject  string
}

// Sender is the provider-neutral identity facts of an inbound event, card
// action or chat metadata read. DisplayName is untrusted display text and is
// never an identity or authorization input.
type Sender struct {
	Key         IdentityKey
	AliasKind   string
	Alias       string
	DisplayName string
	IsBot       bool
}

// Channel is the authenticated channel scope an event arrived through. Issuer
// is the issuer captured from this channel's first authenticated event.
type Channel struct {
	Provider storepb.ImProvider
	AppID    string
	Issuer   string
}

// Status is the identity result independent of group policy. The group bridge
// maps Unlinked to GUEST or EXTERNAL using its guest switches; the other values
// are never turned into GUEST.
type Status int

const (
	// StatusUnlinked means no active account or alias resolves this sender.
	StatusUnlinked Status = iota
	// StatusLinked means an active account maps to an active END_USER.
	StatusLinked
	// StatusInactive means a linked account or alias names a deleted or
	// non-END_USER principal. It must remain EXTERNAL in a group.
	StatusInactive
	// StatusConflict means the issuer, alias and stable key disagree. The
	// resolver fails closed and records the conflict for an administrator.
	StatusConflict
)

func (s Status) String() string {
	switch s {
	case StatusUnlinked:
		return "unlinked"
	case StatusLinked:
		return "linked"
	case StatusInactive:
		return "inactive"
	case StatusConflict:
		return "conflict"
	default:
		return "unknown"
	}
}

// Action is the write the store must perform after Decide. Reads with no
// reconciliation need no write.
type Action int

const (
	ActionNone Action = iota
	// ActionCreateAlias lazily creates an OBSERVED alias for a stable account
	// seen in a new channel of the same issuer.
	ActionCreateAlias
	// ActionUpgradeFallback upgrades a fallback account to STABLE when a later
	// event supplies a subject and no stable account exists.
	ActionUpgradeFallback
	// ActionMergeFallback moves the alias to an existing stable account of the
	// same principal and retires the fallback account if it has no aliases left.
	ActionMergeFallback
)

// Conflict reasons are stable machine-readable identifiers recorded with a
// conflict and returned by the resolver.
const (
	ReasonAliasIssuerMismatch    = "alias_issuer_mismatch"
	ReasonAliasStableMismatch    = "alias_stable_mismatch"
	ReasonPrincipalAliasConflict = "principal_alias_conflict"
	// ReasonIssuerMismatch means the event's issuer disagrees with the issuer
	// already frozen on the authenticated channel. The channel is authoritative;
	// a caller-supplied issuer never overrides it.
	ReasonIssuerMismatch = "issuer_mismatch"
	// ReasonProviderMismatch means the sender's provider disagrees with the
	// channel's provider.
	ReasonProviderMismatch = "provider_mismatch"
)

// Account is the account facts the decision needs. Active means the account
// row is ACTIVE; PrincipalActive means the principal exists, is not deleted and
// is an END_USER. Store queries may return an inactive alias account so the
// caller can repair it; Decide treats it as absent.
type Account struct {
	ID              int64
	PrincipalID     int32
	SubjectKind     storepb.ImAccountSubjectKind
	Issuer          string
	DisplayName     string
	AccountActive   bool
	PrincipalActive bool
	PrincipalName   string
}

// Facts is the complete input to the resolver truth table.
type Facts struct {
	Channel Channel
	Sender  Sender
	Alias   *Account
	Stable  *Account
	// PrincipalHasOtherAlias reports whether the stable account's principal
	// already has another active alias in this channel. It only affects lazy
	// alias creation.
	PrincipalHasOtherAlias bool
}

// Resolution is the pure resolver result. AccountID is the account to use for
// a linked result; AliasAccountID and StableAccountID are the raw matches the
// store needs to perform a reconciliation action.
type Resolution struct {
	Status             Status
	Action             Action
	PrincipalID        int32
	AccountID          int64
	AccountSubjectKind storepb.ImAccountSubjectKind
	DisplayName        string
	AliasAccountID     int64
	StableAccountID    int64
	Reason             string
}

// EffectiveIssuer prefers the authenticated event's issuer and falls back to
// the issuer captured from the channel's connection. An empty result means the
// resolver cannot compare stable keys and may only use channel-scoped fallback
// accounts.
func EffectiveIssuer(channel Channel, sender Sender) string {
	if value := strings.TrimSpace(sender.Key.Issuer); value != "" {
		return value
	}
	return strings.TrimSpace(channel.Issuer)
}

// FallbackIssuer composes the app-scoped issuer of an OPEN_ID_FALLBACK
// account. An empty app id cannot scope a fallback and yields an empty issuer.
func FallbackIssuer(issuer, appID string) string {
	tenant := strings.TrimSpace(issuer)
	app := strings.TrimSpace(appID)
	switch {
	case app == "":
		return ""
	case tenant == "":
		return "app:" + app
	default:
		return tenant + "/app:" + app
	}
}

// AccountIssuerValid reports whether an account's issuer belongs to the event's
// trust partition. A STABLE account must match the event issuer exactly. A
// fallback account is scoped to the channel's application: it may be the
// expected tenant+app issuer or the tenant-less app issuer written by legacy
// migration rows whose old links never captured a tenant. That legacy form is
// only reachable through a channel alias, never through a stable key.
func AccountIssuerValid(accountIssuer string, kind storepb.ImAccountSubjectKind, channel Channel, effectiveIssuer string) bool {
	accountIssuer = strings.TrimSpace(accountIssuer)
	switch kind {
	case storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE:
		return effectiveIssuer != "" && accountIssuer == effectiveIssuer
	case storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_OPEN_ID_FALLBACK:
		if strings.TrimSpace(channel.AppID) == "" {
			return false
		}
		if expected := FallbackIssuer(effectiveIssuer, channel.AppID); expected != "" && accountIssuer == expected {
			return true
		}
		return effectiveIssuer != "" && accountIssuer == FallbackIssuer("", channel.AppID)
	case storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_UNSPECIFIED:
		return false
	default:
		return false
	}
}

// AccountKey chooses the account key a link should create. A subject is only
// used when an issuer is present: without a trusted issuer the account must
// stay app-scoped and resolve only through channel aliases.
func AccountKey(effectiveIssuer, appID, subject, alias string) (issuer string, kind storepb.ImAccountSubjectKind, key string) {
	subject = strings.TrimSpace(subject)
	if effectiveIssuer != "" && subject != "" {
		return effectiveIssuer, storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE, subject
	}
	return FallbackIssuer(effectiveIssuer, appID), storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_OPEN_ID_FALLBACK, strings.TrimSpace(alias)
}

// SupportedProvider reports whether this binary can bind accounts for provider.
// The identity model is provider-neutral; provider support is explicit so a new
// enum value cannot be linked before its adapter exists.
func SupportedProvider(provider storepb.ImProvider) bool {
	switch provider {
	case storepb.ImProvider_IM_PROVIDER_FEISHU:
		return true
	case storepb.ImProvider_IM_PROVIDER_UNSPECIFIED,
		storepb.ImProvider_IM_PROVIDER_DINGTALK,
		storepb.ImProvider_IM_PROVIDER_WECOM,
		storepb.ImProvider_IM_PROVIDER_SLACK,
		storepb.ImProvider_IM_PROVIDER_MSTEAMS:
		return false
	default:
		return false
	}
}

// ProviderFromChannel maps an agent channel's provider enum onto the
// user-account provider. Channel configuration stays Feishu-shaped in P1a; the
// identity layer reads only the neutral value.
func ProviderFromChannel(provider storepb.QualityAgentChannelProvider) storepb.ImProvider {
	switch provider {
	case storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU:
		return storepb.ImProvider_IM_PROVIDER_FEISHU
	case storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED:
		return storepb.ImProvider_IM_PROVIDER_UNSPECIFIED
	default:
		return storepb.ImProvider_IM_PROVIDER_UNSPECIFIED
	}
}

// Decide applies the approved resolution truth table. It is pure so every
// branch is unit-tested without a database; the store fetches the facts and
// executes the returned action in a transaction.
func Decide(facts Facts) Resolution {
	if facts.Sender.IsBot || strings.TrimSpace(facts.Sender.Alias) == "" {
		return Resolution{Status: StatusUnlinked}
	}
	if facts.Channel.Provider != storepb.ImProvider_IM_PROVIDER_UNSPECIFIED &&
		facts.Sender.Key.Provider != storepb.ImProvider_IM_PROVIDER_UNSPECIFIED &&
		facts.Channel.Provider != facts.Sender.Key.Provider {
		return conflict(ReasonProviderMismatch)
	}
	channelIssuer := strings.TrimSpace(facts.Channel.Issuer)
	senderIssuer := strings.TrimSpace(facts.Sender.Key.Issuer)
	if channelIssuer != "" && senderIssuer != "" && channelIssuer != senderIssuer {
		// A channel belongs to one issuer. Bridge.Process already rejects a
		// mismatching event before resolution; the shared resolver enforces the
		// same invariant for every other caller, including future adapters.
		return conflict(ReasonIssuerMismatch)
	}
	effectiveIssuer := EffectiveIssuer(facts.Channel, facts.Sender)

	alias := facts.Alias
	aliasUsable := alias != nil && alias.AccountActive

	stable := facts.Stable
	stableUsable := stable != nil && stable.AccountActive &&
		stable.SubjectKind == storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE &&
		AccountIssuerValid(stable.Issuer, stable.SubjectKind, facts.Channel, effectiveIssuer)
	if !stableUsable {
		stable = nil
	}

	if !aliasUsable {
		if stable == nil {
			return Resolution{Status: StatusUnlinked}
		}
		if !stable.PrincipalActive {
			return Resolution{
				Status:             StatusInactive,
				PrincipalID:        stable.PrincipalID,
				AccountID:          stable.ID,
				AccountSubjectKind: stable.SubjectKind,
				DisplayName:        displayName(stable),
			}
		}
		if facts.PrincipalHasOtherAlias {
			return conflict(ReasonPrincipalAliasConflict)
		}
		return Resolution{
			Status:             StatusLinked,
			Action:             ActionCreateAlias,
			PrincipalID:        stable.PrincipalID,
			AccountID:          stable.ID,
			AccountSubjectKind: stable.SubjectKind,
			DisplayName:        displayName(stable),
			StableAccountID:    stable.ID,
		}
	}

	if !AccountIssuerValid(alias.Issuer, alias.SubjectKind, facts.Channel, effectiveIssuer) {
		return conflict(ReasonAliasIssuerMismatch)
	}
	if !alias.PrincipalActive {
		// A linked-but-inactive principal must never become a guest. If the
		// stable key names a different active user, the two keys disagree and
		// the resolver fails closed instead of choosing either one.
		if stable != nil && stable.PrincipalID != alias.PrincipalID && stable.PrincipalActive {
			return conflict(ReasonAliasStableMismatch)
		}
		return Resolution{
			Status:             StatusInactive,
			PrincipalID:        alias.PrincipalID,
			AccountID:          alias.ID,
			AccountSubjectKind: alias.SubjectKind,
			DisplayName:        displayName(alias),
			AliasAccountID:     alias.ID,
		}
	}

	if stable == nil {
		if alias.SubjectKind == storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_OPEN_ID_FALLBACK &&
			strings.TrimSpace(facts.Sender.Key.Subject) != "" && effectiveIssuer != "" {
			return Resolution{
				Status:             StatusLinked,
				Action:             ActionUpgradeFallback,
				PrincipalID:        alias.PrincipalID,
				AccountID:          alias.ID,
				AccountSubjectKind: storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE,
				DisplayName:        displayName(alias),
				AliasAccountID:     alias.ID,
			}
		}
		return linked(alias)
	}

	if stable.ID == alias.ID {
		return linked(stable)
	}
	if stable.PrincipalID != alias.PrincipalID {
		return conflict(ReasonAliasStableMismatch)
	}
	if alias.SubjectKind == storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_OPEN_ID_FALLBACK {
		return Resolution{
			Status:             StatusLinked,
			Action:             ActionMergeFallback,
			PrincipalID:        stable.PrincipalID,
			AccountID:          stable.ID,
			AccountSubjectKind: stable.SubjectKind,
			DisplayName:        displayName(stable),
			AliasAccountID:     alias.ID,
			StableAccountID:    stable.ID,
		}
	}
	return conflict(ReasonAliasStableMismatch)
}

func linked(account *Account) Resolution {
	return Resolution{
		Status:             StatusLinked,
		PrincipalID:        account.PrincipalID,
		AccountID:          account.ID,
		AccountSubjectKind: account.SubjectKind,
		DisplayName:        displayName(account),
		AliasAccountID:     account.ID,
	}
}

func conflict(reason string) Resolution {
	return Resolution{Status: StatusConflict, Reason: reason}
}

func displayName(account *Account) string {
	if name := strings.TrimSpace(account.PrincipalName); name != "" {
		return name
	}
	return strings.TrimSpace(account.DisplayName)
}
