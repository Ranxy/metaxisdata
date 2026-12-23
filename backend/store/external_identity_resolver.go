package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/externalidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// errExternalIdentityRetry asks the resolver to run once more after a
// concurrent account or alias change invalidated the rows it read. It never
// escapes the resolver.
var errExternalIdentityRetry = errors.New("retry external identity resolution")

// ExternalResolveInput resolves one sender in one channel.
type ExternalResolveInput struct {
	Channel *QualityAgentChannelMessage
	Sender  externalidentity.Sender
}

// ExternalLinkConsumeInput is one direct-message link-code redemption. The
// code is bound to the provider, not to a channel.
type ExternalLinkConsumeInput struct {
	Channel *QualityAgentChannelMessage
	Sender  externalidentity.Sender
	Code    string
}

// ExternalLinkConsumeOutcome says whether this redemption created a link or
// found the sender already linked to the code's principal.
type ExternalLinkConsumeOutcome int

const (
	ExternalLinkConsumeLinked ExternalLinkConsumeOutcome = iota
	ExternalLinkConsumeAlreadyLinked
)

// ExternalLinkConsumeResult is what the bridge needs for the receipt, owner
// direct-message setup and link audit. It carries no platform identifier or
// email.
type ExternalLinkConsumeResult struct {
	Outcome            ExternalLinkConsumeOutcome
	PrincipalID        int32
	PrincipalName      string
	AccountID          int64
	AccountResourceID  string
	AccountDisplayName string
	Issuer             string
	LinkedNow          bool
}

// externalAccountFacts pairs the pure-resolver account facts with the row id
// and provider the transaction needs.
type externalAccountFacts struct {
	Account    *externalidentity.Account
	ResourceID string
}

type externalAliasMatch struct {
	AliasID int64
	Account *externalAccountFacts
}

const externalAccountFactColumns = `a.id, a.resource_id, a.principal_id, a.issuer,
	a.status, a.display_name, a.recognition_enabled, COALESCE(p.name, ''),
	COALESCE(p.deleted, FALSE), COALESCE(p.type, '')`

const externalAccountFactFrom = `external_account a LEFT JOIN principal p ON p.id = a.principal_id`

func scanExternalAccountFacts(scanner rowScanner) (*externalAccountFacts, error) {
	var (
		accountID          int64
		resourceID         string
		principalID        int32
		issuer             string
		status             int16
		displayName        string
		recognitionEnabled bool
		principalName      string
		deleted            bool
		principalType      string
	)
	if err := scanner.Scan(&accountID, &resourceID, &principalID, &issuer,
		&status, &displayName, &recognitionEnabled, &principalName, &deleted,
		&principalType); err != nil {
		return nil, err
	}
	return &externalAccountFacts{
		Account: &externalidentity.Account{
			ID:                 accountID,
			PrincipalID:        principalID,
			Issuer:             issuer,
			DisplayName:        displayName,
			AccountActive:      storepb.ExternalAccountStatus(status) == storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE,
			RecognitionEnabled: recognitionEnabled,
			PrincipalActive:    !deleted && principalType == "END_USER",
			PrincipalName:      principalName,
		},
		ResourceID: resourceID,
	}, nil
}

func getExternalAliasMatchTx(ctx context.Context, tx *sql.Tx, channelID int64, aliasKind, alias string) (*externalAliasMatch, error) {
	var (
		aliasID            int64
		accountID          int64
		resourceID         string
		principalID        int32
		issuer             string
		status             int16
		displayName        string
		recognitionEnabled bool
		principalName      string
		deleted            bool
		principalType      string
	)
	err := tx.QueryRowContext(ctx, `
		SELECT al.id,
		       a.id, a.resource_id, a.principal_id, a.issuer,
		       a.status, a.display_name, a.recognition_enabled,
		       COALESCE(p.name, ''), COALESCE(p.deleted, FALSE), COALESCE(p.type, '')
		FROM external_identifier al
		JOIN external_account a ON a.id = al.account_id
		LEFT JOIN principal p ON p.id = a.principal_id
		WHERE al.channel_id = $1 AND al.alias_kind = $2 AND al.alias = $3
		  AND al.status = 1
		ORDER BY al.id DESC
		LIMIT 1`, channelID, aliasKind, alias).Scan(
		&aliasID,
		&accountID, &resourceID, &principalID, &issuer,
		&status, &displayName, &recognitionEnabled,
		&principalName, &deleted, &principalType)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the external account alias")
	}
	return &externalAliasMatch{
		AliasID: aliasID,
		Account: &externalAccountFacts{
			Account: &externalidentity.Account{
				ID:                 accountID,
				PrincipalID:        principalID,
				Issuer:             issuer,
				DisplayName:        displayName,
				AccountActive:      storepb.ExternalAccountStatus(status) == storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE,
				RecognitionEnabled: recognitionEnabled,
				PrincipalActive:    !deleted && principalType == "END_USER",
				PrincipalName:      principalName,
			},
			ResourceID: resourceID,
		},
	}, nil
}

// getActiveExternalAccountFactsTx reads the active account for a stable key.
// The resolver reads facts without a row lock: a read decision is linearizable
// at the read, and the lazy-alias write re-verifies the account under the
// principal row lock (principal before account, matching capability changes
// and principal deletion) before it writes.
func getActiveExternalAccountFactsTx(ctx context.Context, tx *sql.Tx, provider storepb.ExternalProvider, issuer, subject string) (*externalAccountFacts, error) {
	facts, err := scanExternalAccountFacts(tx.QueryRowContext(ctx, `
		SELECT `+externalAccountFactColumns+`
		FROM `+externalAccountFactFrom+`
		WHERE a.provider = $1 AND a.issuer = $2 AND a.subject = $3 AND a.status = 1`,
		int16(provider), issuer, subject))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the active external account")
	}
	return facts, nil
}

func getExternalAccountFactsByIDForUpdateTx(ctx context.Context, tx *sql.Tx, accountID int64) (*externalAccountFacts, error) {
	facts, err := scanExternalAccountFacts(tx.QueryRowContext(ctx, `
		SELECT `+externalAccountFactColumns+`
		FROM `+externalAccountFactFrom+`
		WHERE a.id = $1
		FOR UPDATE OF a`, accountID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the external account")
	}
	return facts, nil
}

func hasOtherActiveExternalAliasTx(ctx context.Context, tx *sql.Tx, channelID int64, principalID int32, aliasKind, alias string) (bool, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM external_identifier al
			JOIN external_account a ON a.id = al.account_id
			WHERE al.channel_id = $1 AND al.status = 1 AND a.status = 1
			  AND a.recognition_enabled = TRUE
			  AND a.principal_id = $2
			  AND NOT (al.alias_kind = $3 AND al.alias = $4)
		)`, channelID, principalID, aliasKind, alias).Scan(&exists); err != nil {
		return false, errors.Wrap(err, "failed to check the principal's other aliases")
	}
	return exists, nil
}

func revokeExternalIdentifierTx(ctx context.Context, tx *sql.Tx, aliasID int64, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_identifier
		SET status = 2, revoked_at = $2, updated_at = $2
		WHERE id = $1 AND status = 1`, aliasID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the external identifier")
	}
	return nil
}

// ResolveExternalIdentity applies the provider-neutral truth table for one
// sender. It lazily creates an observed channel alias for a stable account and
// records a conflict row when the issuer, alias and stable key disagree. There
// is no fallback account, upgrade or merge path.
func (s *Store) ResolveExternalIdentity(ctx context.Context, input *ExternalResolveInput) (*externalidentity.Resolution, error) {
	if input == nil || input.Channel == nil || input.Channel.ID <= 0 {
		return &externalidentity.Resolution{Status: externalidentity.StatusUnlinked}, nil
	}
	const attempts = 3
	for attempt := 0; attempt < attempts; attempt++ {
		resolution, err := s.resolveExternalIdentityOnce(ctx, input)
		if err == nil {
			return resolution, nil
		}
		if !isUniqueViolation(err) && !errors.Is(err, errExternalIdentityRetry) {
			return nil, err
		}
		if attempt == attempts-1 {
			if errors.Is(err, errExternalIdentityRetry) {
				return &externalidentity.Resolution{Status: externalidentity.StatusConflict, Reason: "concurrent_change"}, nil
			}
			return nil, err
		}
	}
	return &externalidentity.Resolution{Status: externalidentity.StatusUnlinked}, nil
}

func (s *Store) resolveExternalIdentityOnce(ctx context.Context, input *ExternalResolveInput) (*externalidentity.Resolution, error) {
	channel := input.Channel
	provider := externalidentity.ProviderFromChannel(channel.Provider)
	sender := input.Sender
	sender.Issuer = strings.TrimSpace(sender.Issuer)
	sender.Subject = strings.TrimSpace(sender.Subject)
	sender.Alias = strings.TrimSpace(sender.Alias)
	if sender.Provider == storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED {
		sender.Provider = provider
	}
	if sender.AliasKind == "" {
		sender.AliasKind = externalidentity.AliasKindOpenID
	}
	if sender.IsBot || (sender.Alias == "" && sender.Subject == "") ||
		!externalidentity.SupportedProvider(provider) {
		return &externalidentity.Resolution{Status: externalidentity.StatusUnlinked}, nil
	}
	channelFacts := externalidentity.Channel{Provider: provider, AppID: channel.AppID, Issuer: channel.TenantKey}
	effectiveIssuer := externalidentity.EffectiveIssuer(channelFacts, sender)
	subject := sender.Subject
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the external identity transaction")
	}
	defer func() { _ = tx.Rollback() }()
	if effectiveIssuer != "" && subject != "" {
		if err := LockExternalAccountKeyTx(ctx, tx, provider, effectiveIssuer, subject); err != nil {
			return nil, err
		}
	}
	var alias *externalAliasMatch
	if sender.Alias != "" {
		alias, err = getExternalAliasMatchTx(ctx, tx, channel.ID, sender.AliasKind, sender.Alias)
		if err != nil {
			return nil, err
		}
	}
	var stable *externalAccountFacts
	if effectiveIssuer != "" && subject != "" {
		stable, err = getActiveExternalAccountFactsTx(ctx, tx, provider, effectiveIssuer, subject)
		if err != nil {
			return nil, err
		}
	}
	aliasUsable := alias != nil && alias.Account.Account.AccountActive && alias.Account.Account.RecognitionEnabled
	stableUsable := stable != nil && stable.Account.AccountActive && stable.Account.RecognitionEnabled &&
		stable.Account.PrincipalActive && effectiveIssuer != "" &&
		strings.TrimSpace(stable.Account.Issuer) == effectiveIssuer
	otherAlias := false
	if sender.Alias != "" && !aliasUsable && stableUsable {
		otherAlias, err = hasOtherActiveExternalAliasTx(ctx, tx, channel.ID, stable.Account.PrincipalID, sender.AliasKind, sender.Alias)
		if err != nil {
			return nil, err
		}
	}
	facts := externalidentity.Facts{
		Channel:                channelFacts,
		Sender:                 sender,
		PrincipalHasOtherAlias: otherAlias,
	}
	if alias != nil {
		facts.Alias = alias.Account.Account
	}
	if stable != nil {
		facts.Stable = stable.Account
	}
	resolution := externalidentity.Decide(facts)
	now := time.Now().UTC()
	switch resolution.Status {
	case externalidentity.StatusConflict:
		if err := recordResolveConflictTx(ctx, tx, channel, sender, alias, stable, &resolution); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit the external identity conflict")
		}
		return &resolution, nil
	case externalidentity.StatusUnlinked, externalidentity.StatusLinked, externalidentity.StatusInactive:
		if resolution.Action == externalidentity.ActionNone {
			if err := tx.Commit(); err != nil {
				return nil, errors.Wrap(err, "failed to commit the external identity read")
			}
			return &resolution, nil
		}
	default:
	}

	// ActionCreateAlias: the stable account is the only usable match.
	if stable == nil {
		return nil, errExternalIdentityRetry
	}
	principal, err := lockExternalPrincipalTx(ctx, tx, stable.Account.PrincipalID)
	if err != nil {
		return nil, err
	}
	if principal == nil || !principal.Active {
		displayName := resolution.DisplayName
		if principal != nil && strings.TrimSpace(principal.Name) != "" {
			displayName = strings.TrimSpace(principal.Name)
		}
		return &externalidentity.Resolution{
			Status:          externalidentity.StatusInactive,
			PrincipalID:     stable.Account.PrincipalID,
			AccountID:       stable.Account.ID,
			DisplayName:     displayName,
			StableAccountID: stable.Account.ID,
		}, nil
	}
	if sender.Alias != "" {
		otherAlias, err = hasOtherActiveExternalAliasTx(ctx, tx, channel.ID, stable.Account.PrincipalID, sender.AliasKind, sender.Alias)
		if err != nil {
			return nil, err
		}
		if otherAlias {
			return recordAndReturnExternalConflictTx(ctx, tx, channel, sender, alias, stable, externalidentity.ReasonPrincipalAliasConflict)
		}
	}
	locked, err := getExternalAccountFactsByIDForUpdateTx(ctx, tx, stable.Account.ID)
	if err != nil {
		return nil, err
	}
	if locked == nil || !locked.Account.AccountActive || !locked.Account.RecognitionEnabled ||
		locked.Account.PrincipalID != stable.Account.PrincipalID ||
		strings.TrimSpace(locked.Account.Issuer) != effectiveIssuer {
		return nil, errExternalIdentityRetry
	}
	// A stable-only event has no channel alias to record; recognize the account
	// by its stable key without inventing an empty identifier row.
	if sender.Alias == "" {
		resolution.Action = externalidentity.ActionNone
		resolution.AccountID = locked.Account.ID
		resolution.PrincipalID = locked.Account.PrincipalID
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit the stable-only external identity read")
		}
		return &resolution, nil
	}
	// The alias match can only be an inactive or recognition-disabled account
	// here; it must be retired before the new observed alias takes its slot.
	if alias != nil {
		if err := revokeExternalIdentifierTx(ctx, tx, alias.AliasID, now); err != nil {
			return nil, err
		}
	}
	result, insertErr := tx.ExecContext(ctx, `
		INSERT INTO external_identifier
			(account_id, channel_id, alias_kind, alias, display_name, origin, status,
			 first_seen_at, last_seen_at)
		VALUES ($1, $2, $3, $4, $5, $6, 1, $7, $7)
		ON CONFLICT DO NOTHING`,
		locked.Account.ID, channel.ID, sender.AliasKind, sender.Alias,
		resolution.DisplayName,
		int16(storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_OBSERVED), now)
	if insertErr != nil {
		return nil, errors.Wrap(insertErr, "failed to create the observed external alias")
	}
	affected, affectedErr := result.RowsAffected()
	if affectedErr != nil {
		return nil, errors.Wrap(affectedErr, "failed to count the created external alias")
	}
	if affected == 0 {
		return nil, errExternalIdentityRetry
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the observed external alias")
	}
	resolution.AccountID = locked.Account.ID
	resolution.PrincipalID = locked.Account.PrincipalID
	return &resolution, nil
}

// externalConflictKind maps a resolver reason onto the stored conflict kind.
// A provider mismatch has no stored kind: there is no account to name.
func externalConflictKind(reason string) (storepb.ExternalIdentityConflictKind, bool) {
	switch reason {
	case externalidentity.ReasonAliasIssuerMismatch, externalidentity.ReasonIssuerMismatch:
		return storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_ALIAS_ISSUER_MISMATCH, true
	case externalidentity.ReasonAliasStableMismatch:
		return storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_ALIAS_STABLE_MISMATCH, true
	case externalidentity.ReasonPrincipalAliasConflict:
		return storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_PRINCIPAL_ALIAS_CONFLICT, true
	case externalidentity.ReasonProviderMismatch:
		return storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_UNSPECIFIED, false
	default:
		return storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_UNSPECIFIED, false
	}
}

// recordExternalIdentityConflictTx upserts one runtime conflict. The unique
// index dedupes on kind/channel/accounts/reason and counts occurrences.
func recordExternalIdentityConflictTx(
	ctx context.Context,
	tx *sql.Tx,
	channel *QualityAgentChannelMessage,
	kind storepb.ExternalIdentityConflictKind,
	principalID *int32,
	aliasKind string,
	aliasAccountID, stableAccountID int64,
	reason string,
) error {
	if channel == nil || channel.ID <= 0 {
		return nil
	}
	var principal any
	if principalID != nil {
		principal = *principalID
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO external_identity_conflict
			(kind, workspace_id, channel_id, channel_resource_id, principal_id,
			 alias_kind, alias_account_id, stable_account_id, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (kind, channel_id, alias_account_id, stable_account_id, reason)
		DO UPDATE SET
			occurrences = external_identity_conflict.occurrences + 1,
			last_seen_at = NOW()`,
		int16(kind), channel.WorkspaceID, channel.ID, channel.ResourceID, principal,
		aliasKind, aliasAccountID, stableAccountID, reason); err != nil {
		return errors.Wrap(err, "failed to record the external identity conflict")
	}
	return nil
}

func recordResolveConflictTx(
	ctx context.Context,
	tx *sql.Tx,
	channel *QualityAgentChannelMessage,
	sender externalidentity.Sender,
	alias *externalAliasMatch,
	stable *externalAccountFacts,
	resolution *externalidentity.Resolution,
) error {
	if resolution == nil {
		return nil
	}
	kind, ok := externalConflictKind(resolution.Reason)
	if !ok {
		return nil
	}
	var principalID *int32
	switch resolution.Reason {
	case externalidentity.ReasonPrincipalAliasConflict:
		if stable != nil {
			value := stable.Account.PrincipalID
			principalID = &value
		}
	case externalidentity.ReasonAliasIssuerMismatch:
		if alias != nil {
			value := alias.Account.Account.PrincipalID
			principalID = &value
		}
	case externalidentity.ReasonAliasStableMismatch,
		externalidentity.ReasonIssuerMismatch,
		externalidentity.ReasonProviderMismatch:
	default:
	}
	var aliasAccountID, stableAccountID int64
	if alias != nil {
		aliasAccountID = alias.Account.Account.ID
	}
	if stable != nil {
		stableAccountID = stable.Account.ID
	}
	if resolution.Reason == externalidentity.ReasonPrincipalAliasConflict {
		aliasAccountID = 0
	}
	return recordExternalIdentityConflictTx(ctx, tx, channel, kind, principalID,
		sender.AliasKind, aliasAccountID, stableAccountID, resolution.Reason)
}

func recordAndReturnExternalConflictTx(
	ctx context.Context,
	tx *sql.Tx,
	channel *QualityAgentChannelMessage,
	sender externalidentity.Sender,
	alias *externalAliasMatch,
	stable *externalAccountFacts,
	reason string,
) (*externalidentity.Resolution, error) {
	resolution := &externalidentity.Resolution{Status: externalidentity.StatusConflict, Reason: reason}
	if stable != nil {
		resolution.StableAccountID = stable.Account.ID
	}
	if err := recordResolveConflictTx(ctx, tx, channel, sender, alias, stable, resolution); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the external identity conflict")
	}
	return resolution, nil
}

func firstNonEmptyExternalString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// ConsumeExternalLinkCode redeems one provider-level link code on a channel. A
// used, superseded or expired code is refused before occupancy so an invalid
// code cannot report a successful-looking "already linked" receipt; an active
// link never consumes the code and a conflicting active link is refused. The
// whole mutation, including the used marker, is one transaction.
func (s *Store) ConsumeExternalLinkCode(ctx context.Context, input *ExternalLinkConsumeInput) (*ExternalLinkConsumeResult, error) {
	if input == nil || input.Channel == nil || input.Channel.ID <= 0 ||
		strings.TrimSpace(input.Code) == "" || strings.TrimSpace(input.Sender.Alias) == "" {
		return nil, ErrExternalLinkCodeInvalid
	}
	provider := externalidentity.ProviderFromChannel(input.Channel.Provider)
	if !externalidentity.SupportedProvider(provider) {
		return nil, ErrExternalLinkCodeInvalid
	}
	sender := input.Sender
	sender.Provider = provider
	sender.Issuer = strings.TrimSpace(sender.Issuer)
	sender.Subject = strings.TrimSpace(sender.Subject)
	sender.Alias = strings.TrimSpace(sender.Alias)
	if sender.AliasKind == "" {
		sender.AliasKind = externalidentity.AliasKindOpenID
	}
	if sender.IsBot {
		return nil, ErrExternalLinkCodeInvalid
	}
	channelFacts := externalidentity.Channel{Provider: provider, AppID: input.Channel.AppID, Issuer: input.Channel.TenantKey}
	effectiveIssuer := externalidentity.EffectiveIssuer(channelFacts, sender)
	if effectiveIssuer == "" || sender.Subject == "" {
		return nil, ErrExternalLinkCodeInvalid
	}
	const attempts = 3
	for attempt := 0; attempt < attempts; attempt++ {
		result, err := s.consumeExternalLinkCodeOnce(ctx, input, provider, sender, effectiveIssuer)
		if err == nil {
			return result, nil
		}
		if !isUniqueViolation(err) {
			return nil, err
		}
		if attempt == attempts-1 {
			return nil, ErrExternalIdentityConflict
		}
	}
	return nil, ErrExternalIdentityConflict
}

func (s *Store) consumeExternalLinkCodeOnce(ctx context.Context, input *ExternalLinkConsumeInput, provider storepb.ExternalProvider, sender externalidentity.Sender, effectiveIssuer string) (*ExternalLinkConsumeResult, error) {
	channel := input.Channel
	code := strings.TrimSpace(input.Code)
	now := time.Now().UTC()
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the external link code consumption transaction")
	}
	defer func() { _ = tx.Rollback() }()
	if err := LockExternalAccountKeyTx(ctx, tx, provider, effectiveIssuer, sender.Subject); err != nil {
		return nil, err
	}
	codePrincipalID, codeProvider, found, err := getExternalLinkCodePrincipalTx(ctx, tx, code)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrExternalLinkCodeInvalid
	}
	if codeProvider != provider {
		return nil, ErrExternalLinkCodeProviderMismatch
	}
	target, err := lockExternalPrincipalTx(ctx, tx, codePrincipalID)
	if err != nil {
		return nil, err
	}
	if target == nil || !target.Active {
		return nil, ErrExternalLinkCodeInvalid
	}
	// Lock the code row after the principal lock so link-code creation, which
	// locks the principal and then supersedes codes, cannot deadlock with us.
	var (
		codeID            int64
		storedPrincipalID int32
		storedProvider    int16
		expiresAt         time.Time
		usedAt            sql.NullTime
		supersededAt      sql.NullTime
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT id, principal_id, provider, expires_at, used_at, superseded_at
		FROM external_link_code WHERE code = $1 FOR UPDATE`, code).Scan(
		&codeID, &storedPrincipalID, &storedProvider, &expiresAt, &usedAt, &supersededAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrExternalLinkCodeInvalid
		}
		return nil, errors.Wrap(err, "failed to read the external link code")
	}
	if storedPrincipalID != codePrincipalID || storepb.ExternalProvider(storedProvider) != provider {
		return nil, ErrExternalLinkCodeInvalid
	}

	if usedAt.Valid || supersededAt.Valid {
		return nil, ErrExternalLinkCodeInvalid
	}
	if !expiresAt.After(now) {
		return nil, ErrExternalLinkCodeExpired
	}

	// An active link to the code's principal needs no new link; an active link
	// to someone else is a conflict and must not consume the code.
	alias, err := getExternalAliasMatchTx(ctx, tx, channel.ID, sender.AliasKind, sender.Alias)
	if err != nil {
		return nil, err
	}
	aliasActive := alias != nil && alias.Account.Account.AccountActive &&
		alias.Account.Account.RecognitionEnabled && alias.Account.Account.PrincipalActive &&
		strings.TrimSpace(alias.Account.Account.Issuer) == effectiveIssuer
	if aliasActive {
		if alias.Account.Account.PrincipalID == storedPrincipalID {
			return &ExternalLinkConsumeResult{
				Outcome:            ExternalLinkConsumeAlreadyLinked,
				PrincipalID:        storedPrincipalID,
				PrincipalName:      target.Name,
				AccountID:          alias.Account.Account.ID,
				AccountResourceID:  alias.Account.ResourceID,
				AccountDisplayName: firstNonEmptyExternalString(target.Name, alias.Account.Account.DisplayName),
				Issuer:             effectiveIssuer,
			}, nil
		}
		return nil, ErrExternalIdentityConflict
	}

	account, err := getActiveExternalAccountFactsTx(ctx, tx, provider, effectiveIssuer, sender.Subject)
	if err != nil {
		return nil, err
	}
	var (
		accountID          int64
		accountResourceID  string
		accountDisplayName string
	)
	if account != nil {
		if account.Account.PrincipalID != storedPrincipalID {
			return nil, ErrExternalIdentityConflict
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE external_account
			SET display_name = $2,
			    recognition_enabled = TRUE,
			    recognition_source = $3,
			    recognition_linked_at = $4,
			    updated_at = $4
			WHERE id = $1 AND status = 1`,
			account.Account.ID, target.Name,
			int16(storepb.ExternalRecognitionSource_EXTERNAL_RECOGNITION_SOURCE_LINK_CODE), now); err != nil {
			return nil, errors.Wrap(err, "failed to update the external account recognition")
		}
		accountID = account.Account.ID
		accountResourceID = account.ResourceID
		accountDisplayName = firstNonEmptyExternalString(target.Name, account.Account.DisplayName)
	} else {
		resourceID, resourceErr := common.RandomResourceID(12)
		if resourceErr != nil {
			return nil, errors.Wrap(resourceErr, "failed to generate the external account id")
		}
		if createErr := tx.QueryRowContext(ctx, `
			INSERT INTO external_account
				(resource_id, principal_id, provider, issuer, subject, display_name, status,
				 login_enabled, recognition_enabled, recognition_source, recognition_linked_at,
				 linked_by, linked_at)
			VALUES ($1, $2, $3, $4, $5, $6, 1, FALSE, TRUE, $7, $8, $2, $8)
			RETURNING id`,
			resourceID, storedPrincipalID, int16(provider), effectiveIssuer, sender.Subject,
			target.Name, int16(storepb.ExternalRecognitionSource_EXTERNAL_RECOGNITION_SOURCE_LINK_CODE),
			now).Scan(&accountID); createErr != nil {
			return nil, errors.Wrap(createErr, "failed to create the external account")
		}
		accountResourceID = resourceID
		accountDisplayName = target.Name
	}

	// Free both unique alias constraints before inserting the new active alias:
	// the sender's stale alias (if any) and every active channel alias of the
	// target principal. A link deliberately replaces the principal's channel
	// alias while keeping the other accounts.
	if alias != nil {
		if err := revokeExternalIdentifierTx(ctx, tx, alias.AliasID, now); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_identifier al
		SET status = 2, revoked_at = $3, updated_at = $3
		FROM external_account ac
		WHERE al.account_id = ac.id AND al.channel_id = $1 AND al.status = 1
		  AND ac.principal_id = $2`,
		channel.ID, storedPrincipalID, now); err != nil {
		return nil, errors.Wrap(err, "failed to revoke the principal's channel identifiers")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO external_identifier
			(account_id, channel_id, alias_kind, alias, display_name, origin, status,
			 first_seen_at, last_seen_at)
		VALUES ($1, $2, $3, $4, $5, $6, 1, $7, $7)`,
		accountID, channel.ID, sender.AliasKind, sender.Alias, target.Name,
		int16(storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_LINK_CODE), now); err != nil {
		return nil, errors.Wrap(err, "failed to create the link-code identifier")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_link_code
		SET used_at = $2, used_channel_id = $3, used_account_id = $4
		WHERE id = $1`, codeID, now, channel.ID, accountID); err != nil {
		return nil, errors.Wrap(err, "failed to consume the external link code")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the external link code consumption")
	}
	return &ExternalLinkConsumeResult{
		Outcome:            ExternalLinkConsumeLinked,
		PrincipalID:        storedPrincipalID,
		PrincipalName:      target.Name,
		AccountID:          accountID,
		AccountResourceID:  accountResourceID,
		AccountDisplayName: accountDisplayName,
		Issuer:             effectiveIssuer,
		LinkedNow:          true,
	}, nil
}

// getExternalLinkCodePrincipalTx reads the code's owner before row-locking it,
// so the caller can take the principal lock first.
func getExternalLinkCodePrincipalTx(ctx context.Context, tx *sql.Tx, code string) (int32, storepb.ExternalProvider, bool, error) {
	var (
		principalID int32
		provider    int16
	)
	err := tx.QueryRowContext(ctx, `
		SELECT principal_id, provider FROM external_link_code WHERE code = $1`, code).Scan(&principalID, &provider)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED, false, nil
		}
		return 0, storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED, false,
			errors.Wrap(err, "failed to read the external link code")
	}
	return principalID, storepb.ExternalProvider(provider), true, nil
}
