package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/externalidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// ErrLastLoginMethod means disabling or deleting an external account would
// leave the user with no way to sign in.
var ErrLastLoginMethod = errors.New("this is the last way to sign in")

// ExternalChannelLink is the caller's active recognition summary for one
// channel.
type ExternalChannelLink struct {
	PrincipalID int32
	DisplayName string
}

// CreateExternalLinkCodeInput creates one provider-level link code for a
// principal.
type CreateExternalLinkCodeInput struct {
	WorkspaceID string
	PrincipalID int32
	Provider    storepb.ExternalProvider
}

// SetExternalAccountLoginInput toggles one external account's sign-in
// capability.
type SetExternalAccountLoginInput struct {
	PrincipalID int32
	ResourceID  string
	Enabled     bool
}

// SetExternalAccountRecognitionInput toggles one external account's Agent
// recognition capability.
type SetExternalAccountRecognitionInput struct {
	PrincipalID int32
	ResourceID  string
	Enabled     bool
}

// DeleteExternalAccountInput deletes one external account and every identifier
// it owns.
type DeleteExternalAccountInput struct {
	PrincipalID int32
	ResourceID  string
}

// LockExternalAccountKeyTx serializes every mutation of one external account
// stable key within the caller's transaction. OAuth login/claim/bind/connect,
// channel resolution and link-code consumption take the same lock, so they
// cannot interleave into a duplicate account or a lost alias.
func LockExternalAccountKeyTx(ctx context.Context, tx *sql.Tx, provider storepb.ExternalProvider, issuer, subject string) error {
	key := externalAccountLockKey(provider, issuer, subject)
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, key); err != nil {
		return errors.Wrap(err, "failed to lock the external account key")
	}
	return nil
}

// externalAccountLockKey is the advisory-lock key of one stable key. Every
// caller that serializes on (provider, issuer, subject) must build the same
// string; the exported lock helper is the only supported entry point.
func externalAccountLockKey(provider storepb.ExternalProvider, issuer, subject string) string {
	return "external_account:" + strconv.Itoa(int(provider)) + ":" +
		strings.TrimSpace(issuer) + ":" + strings.TrimSpace(subject)
}

// externalChannelProvider maps an account provider onto the agent channel
// provider enum. Only Feishu has agent channels today; the bool reports
// whether the provider has a channel surface at all.
func externalChannelProvider(provider storepb.ExternalProvider) (storepb.QualityAgentChannelProvider, bool) {
	switch provider {
	case storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU:
		return storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU, true
	case storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED,
		storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP:
		return storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED, false
	default:
		return storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED, false
	}
}

// GetActiveExternalAccountByKey reads the active account for one stable key.
// nil means no active account exists.
func (s *Store) GetActiveExternalAccountByKey(ctx context.Context, provider storepb.ExternalProvider, issuer, subject string) (*ExternalAccountMessage, error) {
	issuer = strings.TrimSpace(issuer)
	subject = strings.TrimSpace(subject)
	if !externalidentity.SupportedProvider(provider) || issuer == "" || subject == "" {
		return nil, nil
	}
	account, err := scanExternalAccount(s.GetDB().QueryRowContext(ctx, `
		SELECT `+externalAccountColumns+`
		FROM `+externalAccountFrom+`
		WHERE a.provider = $1 AND a.issuer = $2 AND a.subject = $3 AND a.status = 1`,
		int16(provider), issuer, subject))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the active external account")
	}
	return account, nil
}

// GetExternalAccountByResourceID reads one external account regardless of
// status. nil means no such account. An active account carries its recognized
// channels; a revoked account carries none.
func (s *Store) GetExternalAccountByResourceID(ctx context.Context, resourceID string) (*ExternalAccountMessage, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return nil, nil
	}
	account, err := scanExternalAccount(s.GetDB().QueryRowContext(ctx, `
		SELECT `+externalAccountColumns+`
		FROM `+externalAccountFrom+`
		WHERE a.resource_id = $1`, resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the external account")
	}
	if err := s.fillRecognizedChannels(ctx, account); err != nil {
		return nil, err
	}
	return account, nil
}

// ListExternalAccountsByPrincipal returns a user's active external accounts.
func (s *Store) ListExternalAccountsByPrincipal(ctx context.Context, principalID int32) ([]*ExternalAccountMessage, error) {
	if principalID <= 0 {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+externalAccountColumns+`
		FROM `+externalAccountFrom+`
		WHERE a.principal_id = $1 AND a.status = 1
		ORDER BY a.id`, principalID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the external accounts")
	}
	defer rows.Close()
	var accounts []*ExternalAccountMessage
	for rows.Next() {
		account, scanErr := scanExternalAccount(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan an external account")
		}
		accounts = append(accounts, account)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the external accounts")
	}
	for _, account := range accounts {
		if err := s.fillRecognizedChannels(ctx, account); err != nil {
			return nil, err
		}
	}
	return accounts, nil
}

func (s *Store) fillRecognizedChannels(ctx context.Context, account *ExternalAccountMessage) error {
	channels, err := s.listRecognizedChannels(ctx, account)
	if err != nil {
		return err
	}
	account.RecognizedChannels = channels
	return nil
}

// listRecognizedChannels returns the channels whose bot can recognize an
// account: the channel must match the account's provider and one of the
// account's active channel identifiers, or the channel's frozen tenant must
// equal the account's issuer. An account with recognition off, or whose owner
// is not an active END_USER, recognizes no channel.
func (s *Store) listRecognizedChannels(ctx context.Context, account *ExternalAccountMessage) ([]ExternalAccountChannel, error) {
	if account == nil || account.Status != storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE ||
		!account.RecognitionEnabled {
		return nil, nil
	}
	channelProvider, ok := externalChannelProvider(account.Provider)
	if !ok {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT DISTINCT c.id, c.resource_id, c.display_name, c.bot_name,
		       COALESCE(ag.id, 0), COALESCE(ag.resource_id, ''), COALESCE(ag.display_name, '')
		FROM quality_agent_channel c
		LEFT JOIN quality_agent_channel_binding b ON b.channel_id = c.id AND b.status = 1
		LEFT JOIN quality_agent ag ON ag.id = b.agent_id
		WHERE c.provider = $2
		  AND EXISTS (
			  SELECT 1
			  FROM external_account ac
			  JOIN principal p ON p.id = ac.principal_id
			  WHERE ac.id = $1 AND ac.provider = $3
			    AND ac.status = 1 AND ac.recognition_enabled = TRUE
			    AND p.deleted = FALSE AND p.type = 'END_USER'
			    AND (
				  (c.tenant_key <> '' AND c.tenant_key = ac.issuer)
				  OR EXISTS (
					  SELECT 1 FROM external_identifier al
					  WHERE al.account_id = ac.id AND al.channel_id = c.id AND al.status = 1
				  )
			    )
		  )
		ORDER BY c.id`, account.ID, int16(channelProvider), int16(account.Provider))
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the recognized channels")
	}
	defer rows.Close()
	var channels []ExternalAccountChannel
	for rows.Next() {
		var channel ExternalAccountChannel
		if err := rows.Scan(&channel.ChannelID, &channel.ChannelResourceID,
			&channel.ChannelDisplayName, &channel.BotName, &channel.AgentID,
			&channel.AgentResourceID, &channel.AgentDisplayName); err != nil {
			return nil, errors.Wrap(err, "failed to scan a recognized channel")
		}
		channels = append(channels, channel)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the recognized channels")
	}
	return channels, nil
}

// ListLinkableExternalProviders returns the providers a link code can currently
// be redeemed on: at least one enabled channel of that provider is bound to an
// agent in the workspace. Agent state does not matter: a link command is
// processed on a disabled agent's enabled channel too.
func (s *Store) ListLinkableExternalProviders(ctx context.Context, workspaceID string) ([]storepb.ExternalProvider, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, common.Errorf(common.Invalid, "a workspace is required")
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT DISTINCT c.provider
		FROM quality_agent_channel c
		JOIN quality_agent_channel_binding b ON b.channel_id = c.id AND b.status = 1
		WHERE c.workspace_id = $1 AND c.status = $2
		ORDER BY c.provider`, workspaceID,
		int16(storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED))
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the linkable providers")
	}
	defer rows.Close()
	var providers []storepb.ExternalProvider
	for rows.Next() {
		var raw int16
		if err := rows.Scan(&raw); err != nil {
			return nil, errors.Wrap(err, "failed to scan a linkable provider")
		}
		provider := externalidentity.ProviderFromChannel(storepb.QualityAgentChannelProvider(raw))
		if externalidentity.SupportedProvider(provider) && !slices.Contains(providers, provider) {
			providers = append(providers, provider)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the linkable providers")
	}
	return providers, nil
}

// ListExternalChannelLinksByPrincipal returns the channels that recognize the
// caller's active accounts. It is the account-level replacement for the old
// per-channel caller_linked field.
func (s *Store) ListExternalChannelLinksByPrincipal(ctx context.Context, principalID int32) (map[int64]*ExternalChannelLink, error) {
	result := map[int64]*ExternalChannelLink{}
	if principalID <= 0 {
		return result, nil
	}
	aliasRows, err := s.GetDB().QueryContext(ctx, `
		SELECT DISTINCT ON (al.channel_id) al.channel_id, ac.principal_id,
		       COALESCE(NULLIF(p.name, ''), ac.display_name)
		FROM external_identifier al
		JOIN external_account ac ON ac.id = al.account_id
		JOIN principal p ON p.id = ac.principal_id
		WHERE ac.principal_id = $1 AND ac.status = 1 AND ac.recognition_enabled = TRUE
		  AND al.status = 1 AND al.channel_id IS NOT NULL
		  AND p.deleted = FALSE AND p.type = 'END_USER'
		ORDER BY al.channel_id, al.id DESC`, principalID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the caller's channel links")
	}
	defer aliasRows.Close()
	for aliasRows.Next() {
		var (
			channelID   int64
			principal   int32
			displayName string
		)
		if err := aliasRows.Scan(&channelID, &principal, &displayName); err != nil {
			return nil, errors.Wrap(err, "failed to scan a channel link")
		}
		result[channelID] = &ExternalChannelLink{PrincipalID: principal, DisplayName: displayName}
	}
	if err := aliasRows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the channel links")
	}
	// Only Feishu has agent channels; a stable account is recognized on every
	// channel of its issuer even before the first event lazily creates an alias.
	stableRows, err := s.GetDB().QueryContext(ctx, `
		SELECT DISTINCT c.id, ac.principal_id,
		       COALESCE(NULLIF(p.name, ''), ac.display_name)
		FROM external_account ac
		JOIN principal p ON p.id = ac.principal_id
		JOIN quality_agent_channel c
		  ON c.provider = $3 AND c.tenant_key = ac.issuer AND c.tenant_key <> ''
		WHERE ac.principal_id = $1 AND ac.status = 1 AND ac.recognition_enabled = TRUE
		  AND ac.provider = $2
		  AND p.deleted = FALSE AND p.type = 'END_USER'`, principalID,
		int16(storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU),
		int16(storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU))
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the caller's stable channel links")
	}
	defer stableRows.Close()
	for stableRows.Next() {
		var (
			channelID   int64
			principal   int32
			displayName string
		)
		if err := stableRows.Scan(&channelID, &principal, &displayName); err != nil {
			return nil, errors.Wrap(err, "failed to scan a stable channel link")
		}
		if _, exists := result[channelID]; !exists {
			result[channelID] = &ExternalChannelLink{PrincipalID: principal, DisplayName: displayName}
		}
	}
	if err := stableRows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the stable channel links")
	}
	return result, nil
}

// externalAccountLock is the minimal account row capability changes lock.
type externalAccountLock struct {
	ID                 int64
	PrincipalID        int32
	Provider           storepb.ExternalProvider
	Issuer             string
	Status             storepb.ExternalAccountStatus
	LoginEnabled       bool
	RecognitionEnabled bool
}

// externalPrincipalLock is the principal row state capability changes and link
// code redemption need while holding the principal row lock.
type externalPrincipalLock struct {
	Name        string
	PasswordSet bool
	Active      bool
}

// lockExternalPrincipalTx locks one principal row. It is always taken before
// any external_account row so principal deletion (which holds the principal row
// and then revokes accounts) cannot deadlock with capability changes.
func lockExternalPrincipalTx(ctx context.Context, tx *sql.Tx, principalID int32) (*externalPrincipalLock, error) {
	var (
		name        string
		passwordSet bool
		deleted     bool
		principalTy string
	)
	err := tx.QueryRowContext(ctx, `
		SELECT name, password_set, deleted, type FROM principal WHERE id = $1 FOR UPDATE`,
		principalID).Scan(&name, &passwordSet, &deleted, &principalTy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the external principal")
	}
	return &externalPrincipalLock{
		Name:        name,
		PasswordSet: passwordSet,
		Active:      !deleted && principalTy == "END_USER",
	}, nil
}

func getExternalAccountLockTx(ctx context.Context, tx *sql.Tx, resourceID string) (*externalAccountLock, error) {
	var (
		account  externalAccountLock
		provider int16
		status   int16
	)
	err := tx.QueryRowContext(ctx, `
		SELECT id, principal_id, provider, issuer, status, login_enabled, recognition_enabled
		FROM external_account WHERE resource_id = $1 FOR UPDATE`,
		resourceID).Scan(&account.ID, &account.PrincipalID, &provider, &account.Issuer,
		&status, &account.LoginEnabled, &account.RecognitionEnabled)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the external account")
	}
	account.Provider = storepb.ExternalProvider(provider)
	account.Status = storepb.ExternalAccountStatus(status)
	return &account, nil
}

// ensureExternalLastLoginRemovableTx rejects disabling or deleting the
// account when the user has no password and no other active login-enabled
// account. The caller already holds the principal row lock.
func ensureExternalLastLoginRemovableTx(ctx context.Context, tx *sql.Tx, principal *externalPrincipalLock, principalID int32, accountID int64) error {
	if principal.PasswordSet {
		return nil
	}
	var hasOther bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM external_account
			WHERE principal_id = $1 AND status = 1 AND login_enabled = TRUE AND id <> $2
		)`, principalID, accountID).Scan(&hasOther); err != nil {
		return errors.Wrap(err, "failed to check the user's other login methods")
	}
	if hasOther {
		return nil
	}
	return ErrLastLoginMethod
}

// externalAccountImpactedChannelsTx returns every channel that recognized an
// account before its recognition is dropped: channels with one of its active
// channel identifiers, plus (when recognition was on) the channels of its
// issuer. It is used to revoke stale owner direct-message bindings.
func externalAccountImpactedChannelsTx(ctx context.Context, tx *sql.Tx, account *externalAccountLock) ([]int64, error) {
	if account == nil || account.ID <= 0 {
		return nil, nil
	}
	channelProvider, ok := externalChannelProvider(account.Provider)
	if !ok {
		rows, err := tx.QueryContext(ctx, `
			SELECT DISTINCT channel_id FROM external_identifier
			WHERE account_id = $1 AND channel_id IS NOT NULL AND status = 1`, account.ID)
		if err != nil {
			return nil, errors.Wrap(err, "failed to read the external account channels")
		}
		defer rows.Close()
		return scanExternalInt64Rows(rows)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT c.id
		FROM quality_agent_channel c
		WHERE c.provider = $2
		  AND (
			  ($4 AND c.tenant_key <> '' AND c.tenant_key = $3)
			  OR EXISTS (
				  SELECT 1 FROM external_identifier al
				  WHERE al.account_id = $1 AND al.channel_id = c.id AND al.status = 1
			  )
		  )`, account.ID, int16(channelProvider), account.Issuer, account.RecognitionEnabled)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the external account channels")
	}
	defer rows.Close()
	return scanExternalInt64Rows(rows)
}

func scanExternalInt64Rows(rows *sql.Rows) ([]int64, error) {
	var values []int64
	for rows.Next() {
		var value int64
		if err := rows.Scan(&value); err != nil {
			return nil, errors.Wrap(err, "failed to scan an external channel id")
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the external channel ids")
	}
	return values, nil
}

func revokeExternalAccountIdentifiersTx(ctx context.Context, tx *sql.Tx, accountID int64, now time.Time, channelOnly bool) error {
	query := `
		UPDATE external_identifier
		SET status = 2, revoked_at = $2, updated_at = $2
		WHERE account_id = $1 AND status = 1`
	if channelOnly {
		query += ` AND channel_id IS NOT NULL`
	}
	if _, err := tx.ExecContext(ctx, query, accountID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the external account identifiers")
	}
	return nil
}

func revokeExternalAccountTx(ctx context.Context, tx *sql.Tx, accountID int64, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_account
		SET status = 2, revoked_at = $2, updated_at = $2
		WHERE id = $1 AND status = 1`, accountID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the external account")
	}
	return nil
}

// supersedeExternalLinkCodesTx retires the principal's unused live link codes,
// restricted to one provider when given. A nil provider retires every provider.
func supersedeExternalLinkCodesTx(ctx context.Context, tx *sql.Tx, principalID int32, provider *storepb.ExternalProvider, now time.Time) error {
	query := `
		UPDATE external_link_code SET superseded_at = $2
		WHERE principal_id = $1 AND used_at IS NULL AND superseded_at IS NULL`
	args := []any{principalID, now}
	if provider != nil {
		query += ` AND provider = $3`
		args = append(args, int16(*provider))
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrap(err, "failed to supersede the external link codes")
	}
	return nil
}

// SetExternalAccountLogin toggles one account's sign-in capability. Disabling
// the last login method is refused; disabling the last capability revokes the
// account and everything it recognized.
func (s *Store) SetExternalAccountLogin(ctx context.Context, input *SetExternalAccountLoginInput) (*ExternalAccountMessage, error) {
	if input == nil || input.PrincipalID <= 0 || strings.TrimSpace(input.ResourceID) == "" {
		return nil, common.Errorf(common.Invalid, "a principal and an external account are required")
	}
	resourceID := strings.TrimSpace(input.ResourceID)
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the external account update transaction")
	}
	defer func() { _ = tx.Rollback() }()
	principal, err := lockExternalPrincipalTx(ctx, tx, input.PrincipalID)
	if err != nil {
		return nil, err
	}
	if principal == nil || !principal.Active {
		return nil, nil
	}
	account, err := getExternalAccountLockTx(ctx, tx, resourceID)
	if err != nil {
		return nil, err
	}
	if account == nil || account.PrincipalID != input.PrincipalID ||
		account.Status != storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE {
		return nil, nil
	}
	now := time.Now().UTC()
	switch {
	case input.Enabled && !account.LoginEnabled:
		if _, err := tx.ExecContext(ctx, `
			UPDATE external_account
			SET login_enabled = TRUE,
			    login_linked_at = COALESCE(login_linked_at, $2),
			    updated_at = $2
			WHERE id = $1`, account.ID, now); err != nil {
			return nil, errors.Wrap(err, "failed to enable the external account login")
		}
	case !input.Enabled && account.LoginEnabled:
		if err := ensureExternalLastLoginRemovableTx(ctx, tx, principal, input.PrincipalID, account.ID); err != nil {
			return nil, err
		}
		revoke := !account.RecognitionEnabled
		var impacted []int64
		if revoke {
			impacted, err = externalAccountImpactedChannelsTx(ctx, tx, account)
			if err != nil {
				return nil, err
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE external_account SET login_enabled = FALSE, updated_at = $2 WHERE id = $1`,
			account.ID, now); err != nil {
			return nil, errors.Wrap(err, "failed to disable the external account login")
		}
		if revoke {
			if err := revokeExternalAccountIdentifiersTx(ctx, tx, account.ID, now, false); err != nil {
				return nil, err
			}
			if err := revokeExternalAccountTx(ctx, tx, account.ID, now); err != nil {
				return nil, err
			}
			if err := supersedeExternalLinkCodesTx(ctx, tx, account.PrincipalID, &account.Provider, now); err != nil {
				return nil, err
			}
			if err := revokeQualityAgentOwnerP2PForChannelsTx(ctx, tx, impacted, now); err != nil {
				return nil, err
			}
		}
	default:
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the external account update")
	}
	return s.GetExternalAccountByResourceID(ctx, resourceID)
}

// SetExternalAccountRecognition toggles one account's Agent recognition
// capability. Disabling it revokes the channel-scoped identifiers it learned,
// the owner direct-message bindings it supported and the provider's unused
// link codes; enabling it restores recognition.
func (s *Store) SetExternalAccountRecognition(ctx context.Context, input *SetExternalAccountRecognitionInput) (*ExternalAccountMessage, error) {
	if input == nil || input.PrincipalID <= 0 || strings.TrimSpace(input.ResourceID) == "" {
		return nil, common.Errorf(common.Invalid, "a principal and an external account are required")
	}
	resourceID := strings.TrimSpace(input.ResourceID)
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the external account update transaction")
	}
	defer func() { _ = tx.Rollback() }()
	principal, err := lockExternalPrincipalTx(ctx, tx, input.PrincipalID)
	if err != nil {
		return nil, err
	}
	if principal == nil || !principal.Active {
		return nil, nil
	}
	account, err := getExternalAccountLockTx(ctx, tx, resourceID)
	if err != nil {
		return nil, err
	}
	if account == nil || account.PrincipalID != input.PrincipalID ||
		account.Status != storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE {
		return nil, nil
	}
	now := time.Now().UTC()
	switch {
	case input.Enabled && !account.RecognitionEnabled:
		if _, err := tx.ExecContext(ctx, `
			UPDATE external_account
			SET recognition_enabled = TRUE,
			    recognition_linked_at = COALESCE(recognition_linked_at, $2),
			    updated_at = $2
			WHERE id = $1`, account.ID, now); err != nil {
			return nil, errors.Wrap(err, "failed to enable the external account recognition")
		}
	case !input.Enabled && account.RecognitionEnabled:
		impacted, err := externalAccountImpactedChannelsTx(ctx, tx, account)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE external_account SET recognition_enabled = FALSE, updated_at = $2 WHERE id = $1`,
			account.ID, now); err != nil {
			return nil, errors.Wrap(err, "failed to disable the external account recognition")
		}
		if err := supersedeExternalLinkCodesTx(ctx, tx, account.PrincipalID, &account.Provider, now); err != nil {
			return nil, err
		}
		if err := revokeQualityAgentOwnerP2PForChannelsTx(ctx, tx, impacted, now); err != nil {
			return nil, err
		}
		if account.LoginEnabled {
			if err := revokeExternalAccountIdentifiersTx(ctx, tx, account.ID, now, true); err != nil {
				return nil, err
			}
		} else {
			if err := revokeExternalAccountIdentifiersTx(ctx, tx, account.ID, now, false); err != nil {
				return nil, err
			}
			if err := revokeExternalAccountTx(ctx, tx, account.ID, now); err != nil {
				return nil, err
			}
		}
	default:
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the external account update")
	}
	return s.GetExternalAccountByResourceID(ctx, resourceID)
}

// DeleteExternalAccount revokes one account, every identifier it owns, the
// owner direct-message bindings it supported and the provider's unused link
// codes. Deleting the last login method is refused.
func (s *Store) DeleteExternalAccount(ctx context.Context, input *DeleteExternalAccountInput) (*ExternalAccountMessage, error) {
	if input == nil || input.PrincipalID <= 0 || strings.TrimSpace(input.ResourceID) == "" {
		return nil, common.Errorf(common.Invalid, "a principal and an external account are required")
	}
	resourceID := strings.TrimSpace(input.ResourceID)
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the external account delete transaction")
	}
	defer func() { _ = tx.Rollback() }()
	principal, err := lockExternalPrincipalTx(ctx, tx, input.PrincipalID)
	if err != nil {
		return nil, err
	}
	if principal == nil || !principal.Active {
		return nil, nil
	}
	account, err := getExternalAccountLockTx(ctx, tx, resourceID)
	if err != nil {
		return nil, err
	}
	if account == nil || account.PrincipalID != input.PrincipalID ||
		account.Status != storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE {
		return nil, nil
	}
	if account.LoginEnabled {
		if err := ensureExternalLastLoginRemovableTx(ctx, tx, principal, input.PrincipalID, account.ID); err != nil {
			return nil, err
		}
	}
	impacted, err := externalAccountImpactedChannelsTx(ctx, tx, account)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if err := revokeExternalAccountIdentifiersTx(ctx, tx, account.ID, now, false); err != nil {
		return nil, err
	}
	if err := revokeExternalAccountTx(ctx, tx, account.ID, now); err != nil {
		return nil, err
	}
	if err := supersedeExternalLinkCodesTx(ctx, tx, account.PrincipalID, &account.Provider, now); err != nil {
		return nil, err
	}
	if err := revokeQualityAgentOwnerP2PForChannelsTx(ctx, tx, impacted, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the external account delete")
	}
	return s.GetExternalAccountByResourceID(ctx, resourceID)
}

// RevokeExternalIdentitiesForPrincipalTx runs inside the principal soft-delete
// transaction. It turns recognition off everywhere, revokes the channel
// identifiers and owner direct-message bindings, and supersedes unused link
// codes. Accounts with sign-in enabled stay active with their app identifiers so
// the user can sign in again after Undelete; accounts with no sign-in enabled
// are revoked with every identifier. The caller owns the transaction and holds
// the principal row lock.
func RevokeExternalIdentitiesForPrincipalTx(ctx context.Context, tx *sql.Tx, principalID int32, now time.Time) error {
	if principalID <= 0 {
		return nil
	}
	accounts, err := activeExternalAccountsForPrincipalTx(ctx, tx, principalID)
	if err != nil {
		return err
	}
	var impacted []int64
	for _, account := range accounts {
		channels, channelErr := externalAccountImpactedChannelsTx(ctx, tx, account)
		if channelErr != nil {
			return channelErr
		}
		impacted = append(impacted, channels...)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_identifier al
		SET status = 2, revoked_at = $2, updated_at = $2
		FROM external_account ac
		WHERE al.account_id = ac.id AND ac.principal_id = $1
		  AND al.channel_id IS NOT NULL AND al.status = 1`, principalID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the principal's external channel identifiers")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_identifier al
		SET status = 2, revoked_at = $2, updated_at = $2
		FROM external_account ac
		WHERE al.account_id = ac.id AND ac.principal_id = $1
		  AND ac.status = 1 AND ac.login_enabled = FALSE AND al.status = 1`, principalID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the principal's login-less external identifiers")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_account
		SET recognition_enabled = FALSE, updated_at = $2
		WHERE principal_id = $1 AND status = 1`, principalID, now); err != nil {
		return errors.Wrap(err, "failed to disable the principal's external recognition")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_account
		SET status = 2, revoked_at = $2, updated_at = $2
		WHERE principal_id = $1 AND status = 1 AND login_enabled = FALSE`, principalID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the principal's login-less external accounts")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_link_code SET superseded_at = $2
		WHERE principal_id = $1 AND used_at IS NULL AND superseded_at IS NULL`,
		principalID, now); err != nil {
		return errors.Wrap(err, "failed to supersede the principal's unused external link codes")
	}
	owned, err := imOwnedChannelsForPrincipalTx(ctx, tx, principalID, nil)
	if err != nil {
		return err
	}
	impacted = append(impacted, owned...)
	return revokeQualityAgentOwnerP2PForChannelsTx(ctx, tx, impacted, now)
}

// activeExternalAccountsForPrincipalTx locks every active account of one
// principal. The caller owns the principal row lock, so principal deletion and
// capability changes serialize with it.
func activeExternalAccountsForPrincipalTx(ctx context.Context, tx *sql.Tx, principalID int32) ([]*externalAccountLock, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, principal_id, provider, issuer, status, login_enabled, recognition_enabled
		FROM external_account
		WHERE principal_id = $1 AND status = 1
		ORDER BY id FOR UPDATE`, principalID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the principal's external accounts")
	}
	defer rows.Close()
	var accounts []*externalAccountLock
	for rows.Next() {
		var (
			account  externalAccountLock
			provider int16
			status   int16
		)
		if scanErr := rows.Scan(&account.ID, &account.PrincipalID, &provider,
			&account.Issuer, &status, &account.LoginEnabled, &account.RecognitionEnabled); scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan a principal external account")
		}
		account.Provider = storepb.ExternalProvider(provider)
		account.Status = storepb.ExternalAccountStatus(status)
		accounts = append(accounts, &account)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the principal's external accounts")
	}
	return accounts, nil
}

// revokeExternalChannelIdentifiersTx revokes every active channel-scoped
// identifier of one channel while keeping the user-level accounts. A channel
// credential change calls it.
func revokeExternalChannelIdentifiersTx(ctx context.Context, tx *sql.Tx, channelID int64, now time.Time) error {
	if channelID <= 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_identifier
		SET status = 2, revoked_at = $2, updated_at = $2
		WHERE channel_id = $1 AND status = 1`, channelID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the channel's external identifiers")
	}
	return nil
}

// CreateExternalLinkCode creates one provider-level link code and retires the
// principal's previous live code for that provider. The provider must have an
// enabled channel bound to an agent in the workspace, i.e. a bot can redeem it.
func (s *Store) CreateExternalLinkCode(ctx context.Context, input *CreateExternalLinkCodeInput) (*ExternalLinkCodeMessage, error) {
	if input == nil || strings.TrimSpace(input.WorkspaceID) == "" || input.PrincipalID <= 0 {
		return nil, common.Errorf(common.Invalid, "a workspace and a principal are required")
	}
	if !externalidentity.SupportedProvider(input.Provider) ||
		input.Provider != storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU {
		return nil, common.Errorf(common.Invalid, "this provider does not support link codes")
	}
	workspaceID := strings.TrimSpace(input.WorkspaceID)
	const attempts = 3
	for attempt := 0; attempt < attempts; attempt++ {
		message, err := s.createExternalLinkCodeOnce(ctx, workspaceID, input.PrincipalID, input.Provider)
		if err == nil {
			return message, nil
		}
		if !isUniqueViolation(err) {
			return nil, err
		}
		if attempt == attempts-1 {
			return nil, common.Errorf(common.Conflict, "could not allocate a link code; retry")
		}
	}
	return nil, common.Errorf(common.Conflict, "could not allocate a link code; retry")
}

func (s *Store) createExternalLinkCodeOnce(ctx context.Context, workspaceID string, principalID int32, provider storepb.ExternalProvider) (*ExternalLinkCodeMessage, error) {
	channelProvider, ok := externalChannelProvider(provider)
	if !ok {
		return nil, common.Errorf(common.Invalid, "this provider does not support link codes")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the external link code transaction")
	}
	defer func() { _ = tx.Rollback() }()
	principal, err := lockExternalPrincipalTx(ctx, tx, principalID)
	if err != nil {
		return nil, err
	}
	if principal == nil {
		return nil, common.Errorf(common.NotFound, "the user does not exist")
	}
	if !principal.Active {
		return nil, common.Errorf(common.Invalid, "the user account is not active")
	}
	var linkable bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM quality_agent_channel c
			JOIN quality_agent_channel_binding b ON b.channel_id = c.id AND b.status = 1
			WHERE c.workspace_id = $1 AND c.status = $2 AND c.provider = $3
		)`, workspaceID,
		int16(storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED),
		int16(channelProvider)).Scan(&linkable); err != nil {
		return nil, errors.Wrap(err, "failed to check the linkable provider")
	}
	if !linkable {
		return nil, common.Errorf(common.Invalid, "no enabled agent channel can redeem a link code for this provider")
	}
	now := time.Now().UTC()
	if err := supersedeExternalLinkCodesTx(ctx, tx, principalID, &provider, now); err != nil {
		return nil, err
	}
	code, err := newExternalLinkCode()
	if err != nil {
		return nil, err
	}
	resourceID, err := common.RandomResourceID(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the external link code id")
	}
	expiresAt := now.Add(ExternalLinkCodeTTL)
	var id int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO external_link_code
			(resource_id, workspace_id, principal_id, provider, code, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id`,
		resourceID, workspaceID, principalID, int16(provider), code, expiresAt, now).Scan(&id); err != nil {
		return nil, errors.Wrap(err, "failed to create the external link code")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the external link code")
	}
	return &ExternalLinkCodeMessage{
		ID:          id,
		ResourceID:  resourceID,
		WorkspaceID: workspaceID,
		PrincipalID: principalID,
		Provider:    provider,
		Code:        code,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
	}, nil
}

// newExternalLinkCode returns a random code from the unambiguous alphabet. The
// alphabet has 32 characters, so a byte modulo 32 is uniform.
func newExternalLinkCode() (string, error) {
	raw := make([]byte, ExternalLinkCodeLength)
	if _, err := rand.Read(raw); err != nil {
		return "", errors.Wrap(err, "failed to generate the external link code")
	}
	for index := range raw {
		raw[index] = ExternalLinkCodeAlphabet[int(raw[index])%len(ExternalLinkCodeAlphabet)]
	}
	return string(raw), nil
}

// DeleteExpiredExternalLinkCodes prunes link codes past their retention window.
// A live, unexpired code is never deleted. Used and superseded codes are
// ordinary one-time credentials with no ongoing authority, so keeping them
// forever only leaves plaintext secrets in the database.
func (s *Store) DeleteExpiredExternalLinkCodes(ctx context.Context, before time.Time) (int64, error) {
	result, err := s.GetDB().ExecContext(ctx, `
		DELETE FROM external_link_code
		WHERE created_at < $1
		  AND (used_at IS NOT NULL OR superseded_at IS NOT NULL OR expires_at < NOW())`, before)
	if err != nil {
		return 0, errors.Wrap(err, "failed to prune expired external link codes")
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, errors.Wrap(err, "failed to count pruned external link codes")
	}
	return deleted, nil
}

// ListExternalIdentityConflicts returns one page of stored conflicts, newest
// first.
func (s *Store) ListExternalIdentityConflicts(ctx context.Context, workspaceID string, limit, offset int) ([]*ExternalIdentityConflictMessage, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return nil, common.Errorf(common.Invalid, "a workspace is required")
	}
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT id, kind, workspace_id, channel_id, channel_resource_id,
		       principal_id, alias_kind, alias_account_id, stable_account_id,
		       reason, occurrences, first_seen_at, last_seen_at, created_at
		FROM external_identity_conflict
		WHERE workspace_id = $1
		ORDER BY first_seen_at DESC, id DESC
		LIMIT $2 OFFSET $3`, workspaceID, limit, offset)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the identity conflicts")
	}
	defer rows.Close()
	var conflicts []*ExternalIdentityConflictMessage
	for rows.Next() {
		var (
			message     ExternalIdentityConflictMessage
			kind        int16
			principalID sql.NullInt32
		)
		if err := rows.Scan(&message.ID, &kind, &message.WorkspaceID,
			&message.ChannelID, &message.ChannelResourceID, &principalID,
			&message.AliasKind, &message.AliasAccountID, &message.StableAccountID,
			&message.Reason, &message.Occurrences, &message.FirstSeenAt,
			&message.LastSeenAt, &message.CreatedAt); err != nil {
			return nil, errors.Wrap(err, "failed to scan an identity conflict")
		}
		message.Kind = storepb.ExternalIdentityConflictKind(kind)
		if principalID.Valid {
			value := principalID.Int32
			message.PrincipalID = &value
		}
		conflicts = append(conflicts, &message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the identity conflicts")
	}
	return conflicts, nil
}

// EnsureQualityAgentChannelIssuer freezes the first authenticated issuer on a
// channel. An empty incoming issuer leaves the stored value untouched; a
// different non-empty issuer is rejected. It deliberately does not touch
// updated_at: the runner restarts a connection when the channel's configuration
// changes, and capturing the issuer is not a configuration edit.
func (s *Store) EnsureQualityAgentChannelIssuer(ctx context.Context, channelID int64, issuer string) (string, error) {
	if channelID <= 0 {
		return "", common.Errorf(common.Invalid, "a channel is required")
	}
	incoming := strings.TrimSpace(issuer)
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return "", errors.Wrap(err, "failed to begin the channel issuer transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var stored string
	if err := tx.QueryRowContext(ctx, `
		SELECT tenant_key FROM quality_agent_channel WHERE id = $1 FOR UPDATE`,
		channelID).Scan(&stored); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", common.Errorf(common.NotFound, "the channel does not exist")
		}
		return "", errors.Wrap(err, "failed to read the channel issuer")
	}
	existing := strings.TrimSpace(stored)
	if incoming == "" {
		return existing, nil
	}
	if existing == incoming {
		return existing, nil
	}
	if existing != "" {
		return existing, ErrQualityAgentChannelIssuerMismatch
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_channel SET tenant_key = $2 WHERE id = $1`,
		channelID, incoming); err != nil {
		return "", errors.Wrap(err, "failed to capture the channel issuer")
	}
	if err := tx.Commit(); err != nil {
		return "", errors.Wrap(err, "failed to commit the channel issuer")
	}
	return incoming, nil
}

// imOwnedChannelsForPrincipalTx returns the active channels bound to agents the
// principal owns, optionally restricted to a channel set. An empty set means
// every channel.
func imOwnedChannelsForPrincipalTx(ctx context.Context, tx *sql.Tx, principalID int32, channelIDs []int64) ([]int64, error) {
	query := `
		SELECT DISTINCT b.channel_id
		FROM quality_agent_channel_binding b
		JOIN quality_agent a ON a.id = b.agent_id
		WHERE b.status = 1 AND a.owner_principal_id = $1`
	args := []any{principalID}
	if channelIDs != nil {
		query += ` AND b.channel_id = ANY($2)`
		args = append(args, pq.Array(channelIDs))
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the owned agent channels")
	}
	defer rows.Close()
	var channels []int64
	for rows.Next() {
		var channelID int64
		if err := rows.Scan(&channelID); err != nil {
			return nil, errors.Wrap(err, "failed to scan an owned agent channel")
		}
		channels = append(channels, channelID)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the owned agent channels")
	}
	return channels, nil
}

func revokeQualityAgentOwnerP2PForChannelsTx(ctx context.Context, tx *sql.Tx, channelIDs []int64, now time.Time) error {
	for _, channelID := range dedupeExternalInt64(channelIDs) {
		if err := revokeQualityAgentOwnerP2PForChannelTx(ctx, tx, channelID, now); err != nil {
			return err
		}
	}
	return nil
}

func dedupeExternalInt64(values []int64) []int64 {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(values))
	result := make([]int64, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
