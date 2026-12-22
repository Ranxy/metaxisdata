package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/imidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// errImIdentityRetry asks the resolver to run once more after a concurrent
// alias/account change invalidated the rows it read. It never escapes the
// resolver.
var errImIdentityRetry = errors.New("retry IM identity resolution")

type imAccountFacts struct {
	Account    *imidentity.Account
	ResourceID string
}

type imAliasMatch struct {
	AliasID          int64
	AliasDisplayName string
	Origin           storepb.ImAccountAliasOrigin
	Account          *imAccountFacts
}

type imPrincipal struct {
	Name   string
	Active bool
}

const imAccountFactColumns = `a.id, a.resource_id, a.principal_id, a.subject_kind, a.issuer,
	a.status, a.display_name, COALESCE(p.name, ''), COALESCE(p.deleted, FALSE),
	COALESCE(p.type, '')`

func scanImAccountFacts(scanner rowScanner) (*imAccountFacts, error) {
	var (
		accountID   int64
		resourceID  string
		principalID int32
		subjectKind int16
		issuer      string
		status      int16
		displayName string
		principal   string
		deleted     bool
		principalTy string
	)
	if err := scanner.Scan(&accountID, &resourceID, &principalID, &subjectKind,
		&issuer, &status, &displayName, &principal, &deleted, &principalTy); err != nil {
		return nil, err
	}
	return &imAccountFacts{
		Account: &imidentity.Account{
			ID:              accountID,
			PrincipalID:     principalID,
			SubjectKind:     storepb.ImAccountSubjectKind(subjectKind),
			Issuer:          issuer,
			DisplayName:     displayName,
			AccountActive:   storepb.ImAccountStatus(status) == storepb.ImAccountStatus_IM_ACCOUNT_STATUS_ACTIVE,
			PrincipalActive: !deleted && principalTy == "END_USER",
			PrincipalName:   principal,
		},
		ResourceID: resourceID,
	}, nil
}

func getImAliasMatchTx(ctx context.Context, tx *sql.Tx, channelID int64, aliasKind, alias string) (*imAliasMatch, error) {
	var (
		aliasID          int64
		aliasDisplayName string
		origin           int16
		accountID        int64
		resourceID       string
		principalID      int32
		subjectKind      int16
		issuer           string
		status           int16
		displayName      string
		principal        string
		deleted          bool
		principalTy      string
	)
	err := tx.QueryRowContext(ctx, `
		SELECT al.id, al.display_name, al.origin,
		       a.id, a.resource_id, a.principal_id, a.subject_kind, a.issuer,
		       a.status, a.display_name, COALESCE(p.name, ''),
		       COALESCE(p.deleted, FALSE), COALESCE(p.type, '')
		FROM im_account_alias al
		JOIN im_account a ON a.id = al.account_id
		LEFT JOIN principal p ON p.id = a.principal_id
		WHERE al.channel_id = $1 AND al.alias_kind = $2 AND al.alias = $3
		  AND al.status = 1`, channelID, aliasKind, alias).Scan(
		&aliasID, &aliasDisplayName, &origin, &accountID, &resourceID,
		&principalID, &subjectKind, &issuer, &status, &displayName,
		&principal, &deleted, &principalTy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the IM account alias")
	}
	return &imAliasMatch{
		AliasID:          aliasID,
		AliasDisplayName: aliasDisplayName,
		Origin:           storepb.ImAccountAliasOrigin(origin),
		Account: &imAccountFacts{
			Account: &imidentity.Account{
				ID:              accountID,
				PrincipalID:     principalID,
				SubjectKind:     storepb.ImAccountSubjectKind(subjectKind),
				Issuer:          issuer,
				DisplayName:     displayName,
				AccountActive:   storepb.ImAccountStatus(status) == storepb.ImAccountStatus_IM_ACCOUNT_STATUS_ACTIVE,
				PrincipalActive: !deleted && principalTy == "END_USER",
				PrincipalName:   principal,
			},
			ResourceID: resourceID,
		},
	}, nil
}

func getImAccountByIDTx(ctx context.Context, tx *sql.Tx, accountID int64) (*imAccountFacts, error) {
	facts, err := scanImAccountFacts(tx.QueryRowContext(ctx, `
		SELECT `+imAccountFactColumns+`
		FROM im_account a LEFT JOIN principal p ON p.id = a.principal_id
		WHERE a.id = $1 FOR UPDATE OF a`, accountID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the IM account")
	}
	return facts, nil
}

func getActiveImAccountByKeyTx(ctx context.Context, tx *sql.Tx, provider storepb.ImProvider, issuer string, kind storepb.ImAccountSubjectKind, subject string) (*imAccountFacts, error) {
	facts, err := scanImAccountFacts(tx.QueryRowContext(ctx, `
		SELECT `+imAccountFactColumns+`
		FROM im_account a LEFT JOIN principal p ON p.id = a.principal_id
		WHERE a.provider = $1 AND a.issuer = $2 AND a.subject_kind = $3
		  AND a.subject = $4 AND a.status = 1
		FOR UPDATE OF a`, int16(provider), issuer, int16(kind), subject))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the active IM account")
	}
	return facts, nil
}

func getImPrincipalForUpdateTx(ctx context.Context, tx *sql.Tx, principalID int32) (*imPrincipal, error) {
	var (
		name    string
		deleted bool
		kind    string
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT name, deleted, type FROM principal WHERE id = $1 FOR UPDATE`,
		principalID).Scan(&name, &deleted, &kind); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the IM principal")
	}
	return &imPrincipal{Name: name, Active: !deleted && kind == "END_USER"}, nil
}

func hasOtherActiveImAliasTx(ctx context.Context, tx *sql.Tx, channelID int64, principalID int32, aliasKind, alias string) (bool, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM im_account_alias al
			JOIN im_account a ON a.id = al.account_id
			WHERE al.channel_id = $1 AND al.status = 1 AND a.status = 1
			  AND a.principal_id = $2
			  AND NOT (al.alias_kind = $3 AND al.alias = $4)
		)`, channelID, principalID, aliasKind, alias).Scan(&exists); err != nil {
		return false, errors.Wrap(err, "failed to check the principal's other aliases")
	}
	return exists, nil
}

func revokeImAliasTx(ctx context.Context, tx *sql.Tx, aliasID int64, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_account_alias
		SET status = 2, revoked_at = $2, updated_at = $2
		WHERE id = $1 AND status = 1`, aliasID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the IM alias")
	}
	return nil
}

func revokeOtherImAliasesForPrincipalTx(ctx context.Context, tx *sql.Tx, channelID int64, principalID int32, keepAliasID int64, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_account_alias al
		SET status = 2, revoked_at = $3, updated_at = $3
		FROM im_account a
		WHERE al.account_id = a.id AND al.channel_id = $1 AND al.status = 1
		  AND a.principal_id = $2 AND a.status = 1 AND al.id <> $4`,
		channelID, principalID, now, keepAliasID); err != nil {
		return errors.Wrap(err, "failed to revoke the principal's other IM aliases")
	}
	return nil
}

// mergeImFallbackAliasTx attaches one fallback alias to a stable account of the
// same principal. Other active aliases of the principal on this channel are
// retired so the one-channel-one-principal alias invariant holds; the fallback
// account is retired when it has no aliases left.
func mergeImFallbackAliasTx(ctx context.Context, tx *sql.Tx, channelID int64, principalID int32, aliasID int64, fallbackAccountID, stableAccountID int64, now time.Time) error {
	if err := revokeOtherImAliasesForPrincipalTx(ctx, tx, channelID, principalID, aliasID, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_account_alias
		SET account_id = $2, updated_at = $3, last_seen_at = $3
		WHERE id = $1 AND status = 1`, aliasID, stableAccountID, now); err != nil {
		return errors.Wrap(err, "failed to move the alias to the stable account")
	}
	if fallbackAccountID != stableAccountID {
		if _, err := tx.ExecContext(ctx, `
			UPDATE im_account
			SET status = 2, revoked_at = $2, updated_at = $2
			WHERE id = $1 AND status = 1
			  AND NOT EXISTS (
				  SELECT 1 FROM im_account_alias WHERE account_id = $1 AND status = 1
			  )`, fallbackAccountID, now); err != nil {
			return errors.Wrap(err, "failed to retire the merged fallback account")
		}
	}
	return nil
}

// ResolveImIdentity applies the approved truth table for one sender, executing
// lazy alias creation, fallback upgrade and fallback merge in one transaction.
func (s *Store) ResolveImIdentity(ctx context.Context, input *ImResolveInput) (*imidentity.Resolution, error) {
	if input == nil || input.Channel == nil || input.Channel.ID <= 0 {
		return &imidentity.Resolution{Status: imidentity.StatusUnlinked}, nil
	}
	const attempts = 3
	for attempt := 0; attempt < attempts; attempt++ {
		resolution, err := s.resolveImIdentityOnce(ctx, input)
		if err == nil {
			return resolution, nil
		}
		if !isUniqueViolation(err) && !errors.Is(err, errImIdentityRetry) {
			return nil, err
		}
		if attempt == attempts-1 {
			if errors.Is(err, errImIdentityRetry) {
				return &imidentity.Resolution{Status: imidentity.StatusConflict, Reason: "concurrent_change"}, nil
			}
			return nil, err
		}
	}
	return &imidentity.Resolution{Status: imidentity.StatusUnlinked}, nil
}

func (s *Store) resolveImIdentityOnce(ctx context.Context, input *ImResolveInput) (*imidentity.Resolution, error) {
	channel := input.Channel
	provider := imidentity.ProviderFromChannel(channel.Provider)
	sender := input.Sender
	if sender.Key.Provider == storepb.ImProvider_IM_PROVIDER_UNSPECIFIED {
		sender.Key.Provider = provider
	}
	if sender.AliasKind == "" {
		sender.AliasKind = imidentity.AliasKindOpenID
	}
	if sender.IsBot || strings.TrimSpace(sender.Alias) == "" || !imidentity.SupportedProvider(provider) {
		return &imidentity.Resolution{Status: imidentity.StatusUnlinked}, nil
	}
	channelFacts := imidentity.Channel{
		Provider: provider,
		AppID:    channel.AppID,
		Issuer:   channel.TenantKey,
	}
	effectiveIssuer := imidentity.EffectiveIssuer(channelFacts, sender)
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the IM identity transaction")
	}
	defer func() { _ = tx.Rollback() }()
	alias, err := getImAliasMatchTx(ctx, tx, channel.ID, sender.AliasKind, sender.Alias)
	if err != nil {
		return nil, err
	}
	var stable *imAccountFacts
	if effectiveIssuer != "" && strings.TrimSpace(sender.Key.Subject) != "" {
		stable, err = getActiveImAccountByKeyTx(ctx, tx, provider, effectiveIssuer,
			storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE, strings.TrimSpace(sender.Key.Subject))
		if err != nil {
			return nil, err
		}
	}
	otherAlias := false
	aliasUsable := alias != nil && alias.Account.Account.AccountActive
	if !aliasUsable && stable != nil && stable.Account.PrincipalActive {
		otherAlias, err = hasOtherActiveImAliasTx(ctx, tx, channel.ID, stable.Account.PrincipalID, sender.AliasKind, sender.Alias)
		if err != nil {
			return nil, err
		}
	}
	facts := imidentity.Facts{
		Channel:                channelFacts,
		Sender:                 sender,
		Stable:                 nil,
		PrincipalHasOtherAlias: otherAlias,
	}
	if alias != nil {
		facts.Alias = alias.Account.Account
	}
	if stable != nil {
		facts.Stable = stable.Account
	}
	resolution := imidentity.Decide(facts)
	now := time.Now().UTC()
	switch resolution.Status {
	case imidentity.StatusConflict:
		if err := recordResolveConflictTx(ctx, tx, channel, sender, alias, stable, resolution); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit the IM identity conflict")
		}
		return &resolution, nil
	case imidentity.StatusUnlinked, imidentity.StatusLinked, imidentity.StatusInactive:
		if resolution.Action == imidentity.ActionNone {
			if err := tx.Commit(); err != nil {
				return nil, errors.Wrap(err, "failed to commit the IM identity read")
			}
			return &resolution, nil
		}
	default:
	}

	principalID := resolution.PrincipalID
	principal, err := getImPrincipalForUpdateTx(ctx, tx, principalID)
	if err != nil {
		return nil, err
	}
	if principal == nil {
		return &imidentity.Resolution{
			Status:             imidentity.StatusInactive,
			PrincipalID:        principalID,
			AccountID:          resolution.AccountID,
			AccountSubjectKind: resolution.AccountSubjectKind,
			DisplayName:        resolution.DisplayName,
		}, nil
	}
	if !principal.Active {
		return &imidentity.Resolution{
			Status:             imidentity.StatusInactive,
			PrincipalID:        principalID,
			AccountID:          resolution.AccountID,
			AccountSubjectKind: resolution.AccountSubjectKind,
			DisplayName:        firstNonEmptyImString(principal.Name, resolution.DisplayName),
		}, nil
	}

	switch resolution.Action {
	case imidentity.ActionCreateAlias:
		if stable == nil {
			return nil, errImIdentityRetry
		}
		exists, otherErr := hasOtherActiveImAliasTx(ctx, tx, channel.ID, stable.Account.PrincipalID, sender.AliasKind, sender.Alias)
		if otherErr != nil {
			return nil, otherErr
		}
		if exists {
			return recordAndReturnConflictTx(ctx, tx, channel, sender, alias, stable,
				imidentity.ReasonPrincipalAliasConflict)
		}
		if alias != nil && !alias.Account.Account.AccountActive {
			if err := revokeImAliasTx(ctx, tx, alias.AliasID, now); err != nil {
				return nil, err
			}
		}
		locked, lockErr := getImAccountByIDTx(ctx, tx, stable.Account.ID)
		if lockErr != nil {
			return nil, lockErr
		}
		if locked == nil || !locked.Account.AccountActive {
			return nil, errImIdentityRetry
		}
		result, insertErr := tx.ExecContext(ctx, `
			INSERT INTO im_account_alias
				(account_id, channel_id, alias_kind, alias, display_name, origin, status,
				 first_seen_at, last_seen_at)
			VALUES ($1, $2, $3, $4, $5, 2, 1, $6, $6)
			ON CONFLICT DO NOTHING`,
			locked.Account.ID, channel.ID, sender.AliasKind, sender.Alias,
			resolution.DisplayName, now)
		if insertErr != nil {
			return nil, errors.Wrap(insertErr, "failed to create the observed IM alias")
		}
		affected, affectedErr := result.RowsAffected()
		if affectedErr != nil {
			return nil, errors.Wrap(affectedErr, "failed to count the created IM alias")
		}
		if affected == 0 {
			return nil, errImIdentityRetry
		}
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit the observed IM alias")
		}
		return &resolution, nil
	case imidentity.ActionUpgradeFallback:
		if alias == nil || stable != nil {
			return nil, errImIdentityRetry
		}
		aliasAccount, lockErr := getImAccountByIDTx(ctx, tx, alias.Account.Account.ID)
		if lockErr != nil {
			return nil, lockErr
		}
		if aliasAccount == nil || !aliasAccount.Account.AccountActive || aliasAccount.Account.PrincipalID != principalID {
			return nil, errImIdentityRetry
		}
		existingStable, stableErr := getActiveImAccountByKeyTx(ctx, tx, provider, effectiveIssuer,
			storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE, strings.TrimSpace(sender.Key.Subject))
		if stableErr != nil {
			return nil, stableErr
		}
		if existingStable != nil {
			if existingStable.Account.PrincipalID != principalID {
				return recordAndReturnConflictTx(ctx, tx, channel, sender, alias, existingStable,
					imidentity.ReasonAliasStableMismatch)
			}
			if err := mergeImFallbackAliasTx(ctx, tx, channel.ID, principalID, alias.AliasID,
				alias.Account.Account.ID, existingStable.Account.ID, now); err != nil {
				return nil, err
			}
			if err := tx.Commit(); err != nil {
				return nil, errors.Wrap(err, "failed to commit the IM fallback merge")
			}
			return linkedImResolution(existingStable, imidentity.ActionMergeFallback), nil
		}
		if _, updateErr := tx.ExecContext(ctx, `
			UPDATE im_account
			SET issuer = $2, subject = $3, subject_kind = $4, updated_at = $5
			WHERE id = $1 AND status = 1`,
			alias.Account.Account.ID, effectiveIssuer, strings.TrimSpace(sender.Key.Subject),
			int16(storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE), now); updateErr != nil {
			return nil, errors.Wrap(updateErr, "failed to upgrade the IM fallback account")
		}
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit the IM fallback upgrade")
		}
		resolution.AccountSubjectKind = storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE
		return &resolution, nil
	case imidentity.ActionMergeFallback:
		if alias == nil || stable == nil {
			return nil, errImIdentityRetry
		}
		fallbackAccount, lockErr := getImAccountByIDTx(ctx, tx, alias.Account.Account.ID)
		if lockErr != nil {
			return nil, lockErr
		}
		if fallbackAccount == nil || !fallbackAccount.Account.AccountActive ||
			fallbackAccount.Account.PrincipalID != principalID {
			return nil, errImIdentityRetry
		}
		stableAccount, lockErr := getImAccountByIDTx(ctx, tx, stable.Account.ID)
		if lockErr != nil {
			return nil, lockErr
		}
		if stableAccount == nil || !stableAccount.Account.AccountActive ||
			stableAccount.Account.PrincipalID != principalID {
			return nil, errImIdentityRetry
		}
		if err := mergeImFallbackAliasTx(ctx, tx, channel.ID, principalID, alias.AliasID,
			fallbackAccount.Account.ID, stableAccount.Account.ID, now); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit the IM fallback merge")
		}
		return linkedImResolution(stableAccount, imidentity.ActionMergeFallback), nil
	case imidentity.ActionNone:
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit the IM identity read")
		}
		return &resolution, nil
	default:
	}
	return &resolution, nil
}

func recordResolveConflictTx(
	ctx context.Context,
	tx *sql.Tx,
	channel *QualityAgentChannelMessage,
	sender imidentity.Sender,
	alias *imAliasMatch,
	stable *imAccountFacts,
	resolution imidentity.Resolution,
) error {
	var (
		kind          = storepb.ImIdentityConflictKind_IM_IDENTITY_CONFLICT_KIND_ALIAS_STABLE_MISMATCH
		principalID   *int32
		aliasAccount  int64
		stableAccount int64
	)
	if alias != nil {
		aliasAccount = alias.Account.Account.ID
	}
	if stable != nil {
		stableAccount = stable.Account.ID
	}
	if resolution.Reason == imidentity.ReasonPrincipalAliasConflict {
		kind = storepb.ImIdentityConflictKind_IM_IDENTITY_CONFLICT_KIND_PRINCIPAL_ALIAS_CONFLICT
		aliasAccount = 0
		if stable != nil {
			value := stable.Account.PrincipalID
			principalID = &value
		}
	}
	return recordImIdentityConflictTx(ctx, tx, channel, kind, principalID,
		sender.AliasKind, aliasAccount, stableAccount, resolution.Reason)
}

func recordAndReturnConflictTx(
	ctx context.Context,
	tx *sql.Tx,
	channel *QualityAgentChannelMessage,
	sender imidentity.Sender,
	alias *imAliasMatch,
	stable *imAccountFacts,
	reason string,
) (*imidentity.Resolution, error) {
	resolution := &imidentity.Resolution{Status: imidentity.StatusConflict, Reason: reason}
	if err := recordResolveConflictTx(ctx, tx, channel, sender, alias, stable, *resolution); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the IM identity conflict")
	}
	return resolution, nil
}

func linkedImResolution(account *imAccountFacts, action imidentity.Action) *imidentity.Resolution {
	return &imidentity.Resolution{
		Status:             imidentity.StatusLinked,
		Action:             action,
		PrincipalID:        account.Account.PrincipalID,
		AccountID:          account.Account.ID,
		AccountSubjectKind: account.Account.SubjectKind,
		DisplayName:        firstNonEmptyImString(account.Account.PrincipalName, account.Account.DisplayName),
		StableAccountID:    account.Account.ID,
	}
}

func firstNonEmptyImString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// ConsumeImLinkCode redeems one provider-level link code on a channel. Occupancy
// is checked before the code is marked used: an already-linked sender never
// burns a code, and a conflicting active link never consumes it. The whole
// mutation, including the used marker, is one transaction.
func (s *Store) ConsumeImLinkCode(ctx context.Context, input *ImLinkConsumeInput) (*ImLinkConsumeResult, error) {
	if input == nil || input.Channel == nil || input.Channel.ID <= 0 ||
		strings.TrimSpace(input.Code) == "" || strings.TrimSpace(input.Sender.Alias) == "" {
		return nil, ErrImLinkCodeInvalid
	}
	if !imidentity.SupportedProvider(imidentity.ProviderFromChannel(input.Channel.Provider)) {
		return nil, ErrImLinkCodeInvalid
	}
	const attempts = 3
	for attempt := 0; attempt < attempts; attempt++ {
		result, err := s.consumeImLinkCodeOnce(ctx, input)
		if err == nil {
			return result, nil
		}
		if !isUniqueViolation(err) {
			return nil, err
		}
		if attempt == attempts-1 {
			return nil, ErrImIdentityConflict
		}
	}
	return nil, ErrImIdentityConflict
}

func (s *Store) consumeImLinkCodeOnce(ctx context.Context, input *ImLinkConsumeInput) (*ImLinkConsumeResult, error) {
	channel := input.Channel
	provider := imidentity.ProviderFromChannel(channel.Provider)
	sender := input.Sender
	sender.Key.Provider = provider
	if sender.AliasKind == "" {
		sender.AliasKind = imidentity.AliasKindOpenID
	}
	if sender.IsBot || !imidentity.SupportedProvider(provider) {
		return nil, ErrImLinkCodeInvalid
	}
	channelFacts := imidentity.Channel{Provider: provider, AppID: channel.AppID, Issuer: channel.TenantKey}
	effectiveIssuer := imidentity.EffectiveIssuer(channelFacts, sender)
	now := time.Now().UTC()
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the IM link code consumption transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var (
		codeID          int64
		principalID     int32
		codeProvider    int16
		expiresAt       time.Time
		usedAt          sql.NullTime
		supersededAt    sql.NullTime
		targetChannelID sql.NullInt64
		targetIssuer    string
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT id, principal_id, provider, expires_at, used_at, superseded_at,
		       target_channel_id, target_issuer
		FROM im_link_code WHERE code = $1 FOR UPDATE`,
		strings.TrimSpace(input.Code)).Scan(&codeID, &principalID, &codeProvider,
		&expiresAt, &usedAt, &supersededAt, &targetChannelID, &targetIssuer); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrImLinkCodeInvalid
		}
		return nil, errors.Wrap(err, "failed to read the IM link code")
	}
	if storepb.ImProvider(codeProvider) != provider {
		return nil, ErrImLinkCodeProviderMismatch
	}
	target, err := getImPrincipalForUpdateTx(ctx, tx, principalID)
	if err != nil {
		return nil, err
	}
	if target == nil || !target.Active {
		return nil, ErrImLinkCodeInvalid
	}

	// Occupancy comes before code expiry/used validation. An active link to the
	// code's principal needs no new link; an active link to someone else is a
	// conflict and must not consume the code.
	alias, err := getImAliasMatchTx(ctx, tx, channel.ID, sender.AliasKind, sender.Alias)
	if err != nil {
		return nil, err
	}
	aliasActive := alias != nil && alias.Account.Account.AccountActive &&
		alias.Account.Account.PrincipalActive &&
		imidentity.AccountIssuerValid(alias.Account.Account.Issuer, alias.Account.Account.SubjectKind, channelFacts, effectiveIssuer)
	if aliasActive {
		if alias.Account.Account.PrincipalID == principalID {
			return &ImLinkConsumeResult{
				Outcome:            ImLinkConsumeAlreadyLinked,
				PrincipalID:        principalID,
				PrincipalName:      target.Name,
				AccountID:          alias.Account.Account.ID,
				AccountResourceID:  alias.Account.ResourceID,
				AccountDisplayName: firstNonEmptyImString(target.Name, alias.Account.Account.DisplayName),
				Issuer:             effectiveIssuer,
			}, nil
		}
		return nil, ErrImIdentityConflict
	}
	if usedAt.Valid || supersededAt.Valid {
		return nil, ErrImLinkCodeInvalid
	}
	if !expiresAt.After(now) {
		return nil, ErrImLinkCodeExpired
	}
	if targetChannelID.Valid && targetChannelID.Int64 != channel.ID {
		return nil, ErrImLinkCodeInvalid
	}
	if targetIssuer = strings.TrimSpace(targetIssuer); targetIssuer != "" && targetIssuer != effectiveIssuer {
		return nil, ErrImLinkCodeInvalid
	}

	issuer, subjectKind, subject := imidentity.AccountKey(effectiveIssuer, channel.AppID,
		sender.Key.Subject, sender.Alias)
	if issuer == "" {
		return nil, ErrImLinkCodeInvalid
	}
	if subjectKind == storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_OPEN_ID_FALLBACK &&
		strings.TrimSpace(channel.AppID) == "" {
		return nil, ErrImLinkCodeInvalid
	}
	account, err := getActiveImAccountByKeyTx(ctx, tx, provider, issuer, subjectKind, subject)
	if err != nil {
		return nil, err
	}
	if account != nil && account.Account.PrincipalID != principalID {
		other, otherErr := getImPrincipalForUpdateTx(ctx, tx, account.Account.PrincipalID)
		if otherErr != nil {
			return nil, otherErr
		}
		if other != nil && other.Active {
			return nil, ErrImIdentityConflict
		}
		if _, revokeErr := tx.ExecContext(ctx, `
			UPDATE im_account_alias
			SET status = 2, revoked_at = $2, updated_at = $2
			WHERE account_id = $1 AND status = 1`, account.Account.ID, now); revokeErr != nil {
			return nil, errors.Wrap(revokeErr, "failed to revoke the inactive account aliases")
		}
		if _, revokeErr := tx.ExecContext(ctx, `
			UPDATE im_account
			SET status = 2, revoked_at = $2, updated_at = $2
			WHERE id = $1 AND status = 1`, account.Account.ID, now); revokeErr != nil {
			return nil, errors.Wrap(revokeErr, "failed to revoke the inactive account")
		}
		account = nil
	}
	if account != nil {
		if _, updateErr := tx.ExecContext(ctx, `
			UPDATE im_account
			SET display_name = $2, link_method = $3, updated_at = $4
			WHERE id = $1 AND status = 1`,
			account.Account.ID, target.Name,
			int16(storepb.ImAccountLinkMethod_IM_ACCOUNT_LINK_METHOD_DM_CODE), now); updateErr != nil {
			return nil, errors.Wrap(updateErr, "failed to refresh the IM account")
		}
	} else {
		resourceID, resourceErr := common.RandomResourceID(12)
		if resourceErr != nil {
			return nil, errors.Wrap(resourceErr, "failed to generate the IM account id")
		}
		var accountID int64
		if createErr := tx.QueryRowContext(ctx, `
			INSERT INTO im_account
				(resource_id, principal_id, provider, issuer, subject, subject_kind,
				 display_name, link_method, status, linked_by, linked_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 1, $2, $9)
			RETURNING id`,
			resourceID, principalID, int16(provider), issuer, subject, int16(subjectKind),
			target.Name, int16(storepb.ImAccountLinkMethod_IM_ACCOUNT_LINK_METHOD_DM_CODE),
			now).Scan(&accountID); createErr != nil {
			return nil, errors.Wrap(createErr, "failed to create the IM account")
		}
		account = &imAccountFacts{
			Account: &imidentity.Account{
				ID:              accountID,
				PrincipalID:     principalID,
				SubjectKind:     subjectKind,
				Issuer:          issuer,
				DisplayName:     target.Name,
				AccountActive:   true,
				PrincipalActive: true,
				PrincipalName:   target.Name,
			},
			ResourceID: resourceID,
		}
	}
	// Free both unique alias constraints before inserting the new active alias:
	// the sender's stale alias (if any) and every active alias of the target
	// principal on this channel. A link deliberately replaces the principal's
	// channel alias while keeping the other accounts.
	if alias != nil {
		if err := revokeImAliasTx(ctx, tx, alias.AliasID, now); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_account_alias al
		SET status = 2, revoked_at = $3, updated_at = $3
		FROM im_account a
		WHERE al.account_id = a.id AND al.channel_id = $1 AND al.status = 1
		  AND a.principal_id = $2`,
		channel.ID, principalID, now); err != nil {
		return nil, errors.Wrap(err, "failed to revoke the principal's active IM aliases")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO im_account_alias
			(account_id, channel_id, alias_kind, alias, display_name, origin, status,
			 first_seen_at, last_seen_at)
		VALUES ($1, $2, $3, $4, $5, 1, 1, $6, $6)`,
		account.Account.ID, channel.ID, sender.AliasKind, sender.Alias,
		target.Name, now); err != nil {
		return nil, errors.Wrap(err, "failed to create the IM alias")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_link_code
		SET used_at = $2, used_channel_id = $3, used_account_id = $4
		WHERE id = $1`, codeID, now, channel.ID, account.Account.ID); err != nil {
		return nil, errors.Wrap(err, "failed to consume the IM link code")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the IM link code consumption")
	}
	return &ImLinkConsumeResult{
		Outcome:            ImLinkConsumeLinked,
		PrincipalID:        principalID,
		PrincipalName:      target.Name,
		AccountID:          account.Account.ID,
		AccountResourceID:  account.ResourceID,
		AccountDisplayName: firstNonEmptyImString(target.Name, account.Account.DisplayName),
		Issuer:             issuer,
		LinkedNow:          true,
	}, nil
}
