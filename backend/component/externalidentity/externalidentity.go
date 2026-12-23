// Package externalidentity holds the provider-neutral identity types and the
// pure account decision shared by the store and the channel bridge.
//
// An external account is one platform account of a product user: a stable
// (provider, issuer, subject) key plus two independent capabilities, sign-in and
// Agent recognition. App- and channel-scoped identifiers are aliases that route
// events to the account. No fallback, upgrade or merge path exists: an account
// that does not match or is not usable is ignored and a disagreement fails
// closed.
package externalidentity

import (
	"strings"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// AliasKindOpenID is the only App/channel-local alias kind implemented today.
// It matches Feishu's open_id and is deliberately a string: future providers can
// add staff_id, user_id or channel_user_id without changing the account model.
const AliasKindOpenID = "open_id"

// Sender is the provider-neutral identity facts of an inbound event, card
// action or chat metadata read. DisplayName is untrusted display text and is
// never an identity or authorization input.
type Sender struct {
	Provider    storepb.ExternalProvider
	Issuer      string
	Subject     string
	AliasKind   string
	Alias       string
	DisplayName string
	IsBot       bool
}

// Channel is the authenticated channel scope an event arrived through. Issuer
// is the issuer captured from this channel's first authenticated event.
type Channel struct {
	Provider storepb.ExternalProvider
	AppID    string
	Issuer   string
}

// Account is the account facts the decision needs. AccountActive means the
// account row is ACTIVE; RecognitionEnabled means Agent recognition is on.
// PrincipalActive means the owner exists, is not deleted and is an END_USER.
// Only an active, recognition-enabled account is usable; anything else is
// treated as absent.
type Account struct {
	ID                 int64
	PrincipalID        int32
	Issuer             string
	DisplayName        string
	AccountActive      bool
	RecognitionEnabled bool
	PrincipalActive    bool
	PrincipalName      string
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

// Status is the identity result independent of group policy. The group bridge
// maps Unlinked to GUEST or EXTERNAL using its guest switches; the other values
// are never turned into GUEST.
type Status int

const (
	// StatusUnlinked means no active, recognition-enabled account resolves this
	// sender.
	StatusUnlinked Status = iota
	// StatusLinked means an active account maps to an active END_USER.
	StatusLinked
	// StatusInactive means a matching account names a deleted or non-END_USER
	// principal. It must remain EXTERNAL in a group.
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

// Resolution is the pure resolver result. AccountID is the account to use for
// a linked result; AliasAccountID and StableAccountID are the raw matches the
// store needs to perform a reconciliation action or record a conflict.
type Resolution struct {
	Status          Status
	Action          Action
	PrincipalID     int32
	AccountID       int64
	DisplayName     string
	AliasAccountID  int64
	StableAccountID int64
	Reason          string
}

// EffectiveIssuer prefers the authenticated event's issuer and falls back to
// the issuer captured from the channel's connection. An empty result means the
// resolver cannot compare stable keys and must not resolve an alias either.
func EffectiveIssuer(channel Channel, sender Sender) string {
	if value := strings.TrimSpace(sender.Issuer); value != "" {
		return value
	}
	return strings.TrimSpace(channel.Issuer)
}

// SupportedProvider reports whether this binary can hold accounts for provider.
// The model is provider-neutral; provider support is explicit so a new enum
// value cannot be stored before its adapter exists.
func SupportedProvider(provider storepb.ExternalProvider) bool {
	switch provider {
	case storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
		storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP:
		return true
	case storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED:
		return false
	default:
		return false
	}
}

// ProviderFromChannel maps an agent channel's provider enum onto the
// user-account provider. Only Feishu has agent channels today; the identity
// layer reads only the neutral value.
func ProviderFromChannel(provider storepb.QualityAgentChannelProvider) storepb.ExternalProvider {
	switch provider {
	case storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU:
		return storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU
	case storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED:
		return storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED
	default:
		return storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED
	}
}

// Decide applies the approved resolution truth table. It is pure so every
// branch is unit-tested without a database; the store fetches the facts and
// executes the returned action in a transaction.
func Decide(facts Facts) Resolution {
	if facts.Sender.IsBot || strings.TrimSpace(facts.Sender.Alias) == "" {
		return Resolution{Status: StatusUnlinked}
	}
	if facts.Channel.Provider != storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED &&
		facts.Sender.Provider != storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED &&
		facts.Channel.Provider != facts.Sender.Provider {
		return conflict(ReasonProviderMismatch, nil, nil)
	}
	channelIssuer := strings.TrimSpace(facts.Channel.Issuer)
	senderIssuer := strings.TrimSpace(facts.Sender.Issuer)
	if channelIssuer != "" && senderIssuer != "" && channelIssuer != senderIssuer {
		// A channel belongs to one issuer. The bridge rejects a mismatching
		// event before resolution; the shared resolver enforces the same
		// invariant for every other caller, including future adapters.
		return conflict(ReasonIssuerMismatch, nil, nil)
	}
	effectiveIssuer := EffectiveIssuer(facts.Channel, facts.Sender)

	alias := facts.Alias
	if !accountUsable(alias) {
		alias = nil
	}
	stable := facts.Stable
	if !accountUsable(stable) ||
		effectiveIssuer == "" || strings.TrimSpace(stable.Issuer) != effectiveIssuer {
		stable = nil
	}

	if alias == nil {
		if stable == nil {
			return Resolution{Status: StatusUnlinked}
		}
		if !stable.PrincipalActive {
			return Resolution{
				Status:          StatusInactive,
				PrincipalID:     stable.PrincipalID,
				AccountID:       stable.ID,
				DisplayName:     displayName(stable),
				StableAccountID: stable.ID,
			}
		}
		if facts.PrincipalHasOtherAlias {
			return conflict(ReasonPrincipalAliasConflict, nil, stable)
		}
		return Resolution{
			Status:          StatusLinked,
			Action:          ActionCreateAlias,
			PrincipalID:     stable.PrincipalID,
			AccountID:       stable.ID,
			DisplayName:     displayName(stable),
			StableAccountID: stable.ID,
		}
	}

	if effectiveIssuer == "" || strings.TrimSpace(alias.Issuer) != effectiveIssuer {
		return conflict(ReasonAliasIssuerMismatch, alias, stable)
	}
	if !alias.PrincipalActive {
		// A linked-but-inactive principal must never become a guest. If the
		// stable key names a different active user, the two keys disagree and
		// the resolver fails closed instead of choosing either one.
		if stable != nil && stable.PrincipalID != alias.PrincipalID && stable.PrincipalActive {
			return conflict(ReasonAliasStableMismatch, alias, stable)
		}
		return Resolution{
			Status:         StatusInactive,
			PrincipalID:    alias.PrincipalID,
			AccountID:      alias.ID,
			DisplayName:    displayName(alias),
			AliasAccountID: alias.ID,
		}
	}
	if stable == nil {
		return linkedAlias(alias)
	}
	if stable.ID == alias.ID {
		return Resolution{
			Status:          StatusLinked,
			PrincipalID:     stable.PrincipalID,
			AccountID:       stable.ID,
			DisplayName:     displayName(stable),
			AliasAccountID:  alias.ID,
			StableAccountID: stable.ID,
		}
	}
	// Two active, recognition-enabled accounts on one channel are never merged
	// or guessed between, even when they name the same principal.
	return conflict(ReasonAliasStableMismatch, alias, stable)
}

func accountUsable(account *Account) bool {
	return account != nil && account.AccountActive && account.RecognitionEnabled
}

func linkedAlias(account *Account) Resolution {
	return Resolution{
		Status:         StatusLinked,
		PrincipalID:    account.PrincipalID,
		AccountID:      account.ID,
		DisplayName:    displayName(account),
		AliasAccountID: account.ID,
	}
}

func conflict(reason string, alias, stable *Account) Resolution {
	resolution := Resolution{Status: StatusConflict, Reason: reason}
	if alias != nil {
		resolution.AliasAccountID = alias.ID
	}
	if stable != nil {
		resolution.StableAccountID = stable.ID
	}
	return resolution
}

func displayName(account *Account) string {
	if name := strings.TrimSpace(account.PrincipalName); name != "" {
		return name
	}
	return strings.TrimSpace(account.DisplayName)
}
