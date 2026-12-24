package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"math/big"
	"strings"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/externalidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// OAuth account lifecycle errors the sign-in service maps onto Connect codes
// without parsing messages.
var (
	// ErrOAuthIdentityOwnerInactive means the active external account's owner
	// principal is deactivated or is not an end user. The account is never
	// transferred to another user on login.
	ErrOAuthIdentityOwnerInactive = errors.New("the external account belongs to an inactive user")
	// ErrOAuthPrincipalInactive means the signed-in caller performing an OAuth
	// connection or bind is no longer an active end user.
	ErrOAuthPrincipalInactive = errors.New("the user account is not active")
	// ErrOAuthEmailConflict means the provider email claim already belongs to an
	// active account, so it can be neither claimed nor used for a new account.
	ErrOAuthEmailConflict = errors.New("the provider email belongs to an active account")
	// ErrOAuthWorkspaceHasNoActiveUser means OAuth account creation was asked of
	// a workspace with no active end user: the first administrator is always a
	// local registration.
	ErrOAuthWorkspaceHasNoActiveUser = errors.New("the workspace has no active user to anchor an OAuth account")
	// ErrOAuthIdentityChanged means the external account rows changed while a
	// login was resolving; the caller should retry the flow.
	ErrOAuthIdentityChanged = errors.New("the external identity changed while signing in; try again")
)

// OAuth identity bounds. The generated placeholder email uses RFC 4648 base32
// (lower-case, no padding): 26 characters carry 130 bits and stay inside the
// RFC 2606 .invalid domain so no mail is ever delivered to it.
const (
	oauthPlaceholderEmailDomain = "users.metaxisdata.invalid"
	oauthPlaceholderRandomLen   = 26
	oauthPlaceholderAlphabet    = "abcdefghijklmnopqrstuvwxyz234567"
	oauthPlaceholderAttempts    = 5
	oauthAccountResourceIDLen   = 12
)

// OAuthIdentityInput is the resolved provider identity an OAuth sign-in,
// connection, account choice bind or account creation writes. Email is
// expected lower-case and valid, or empty: a provider that did not return a
// usable address leaves auto-claiming to the choice page.
type OAuthIdentityInput struct {
	Provider    storepb.ExternalProvider
	Issuer      string
	Subject     string
	AppID       string
	AliasKind   string
	Alias       string
	DisplayName string
	Email       string
	Phone       string
}

// ResolveOAuthLoginInput is the identity an OAuth sign-in resolved.
type ResolveOAuthLoginInput struct {
	Identity OAuthIdentityInput
}

// ResolveOAuthLoginResult is the outcome of the OAuth login resolution order:
// an existing account (login), a non-destructive email auto-claim, or the need
// for the account choice page when neither matched.
type ResolveOAuthLoginResult struct {
	Account        *ExternalAccountMessage
	User           *UserMessage
	AccountClaimed bool
	NeedsChoice    bool
}

// OAuthConnectInput attaches an external identity to the signed-in caller.
type OAuthConnectInput struct {
	PrincipalID int32
	Identity    OAuthIdentityInput
}

// OAuthBindInput binds a pending OAuth identity to the signed-in caller.
type OAuthBindInput struct {
	PrincipalID int32
	Identity    OAuthIdentityInput
}

// CreateAccountFromOAuthInput creates a new end user and its external account.
// Name is the principal display name chosen by the caller (already clamped);
// PasswordHash is the random hash the account starts with. The account's
// password_set stays false so the user may set a first password without
// proving a current one.
type CreateAccountFromOAuthInput struct {
	Identity     OAuthIdentityInput
	Name         string
	PasswordHash string
}

// CreateAccountFromOAuthResult is the created end user and external account.
type CreateAccountFromOAuthResult struct {
	User           *UserMessage
	Account        *ExternalAccountMessage
	EmailGenerated bool
}

// oauthAccountRow is the account row state the OAuth writers lock and update.
type oauthAccountRow struct {
	ID                 int64
	ResourceID         string
	PrincipalID        int32
	Provider           storepb.ExternalProvider
	Issuer             string
	Subject            string
	DisplayName        string
	Status             storepb.ExternalAccountStatus
	LoginEnabled       bool
	RecognitionEnabled bool
}

// oauthPrincipalRow is the principal row state the OAuth writers lock.
type oauthPrincipalRow struct {
	ID      int32
	Name    string
	Email   string
	Deleted bool
	Type    string
}

func (p *oauthPrincipalRow) activeEndUser() bool {
	return p != nil && !p.Deleted && p.Type == "END_USER"
}

// normalizeOAuthIdentity trims and validates the provider identity. A Feishu
// account carries an app-scoped identifier (open_id); a generic IdP account
// carries none.
func normalizeOAuthIdentity(input OAuthIdentityInput) (OAuthIdentityInput, error) {
	if !externalidentity.SupportedProvider(input.Provider) {
		return OAuthIdentityInput{}, common.Errorf(common.Invalid, "unsupported external provider %s", input.Provider.String())
	}
	input.Issuer = strings.TrimSpace(input.Issuer)
	input.Subject = strings.TrimSpace(input.Subject)
	input.AppID = strings.TrimSpace(input.AppID)
	input.AliasKind = strings.TrimSpace(input.AliasKind)
	input.Alias = strings.TrimSpace(input.Alias)
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	input.Phone = strings.TrimSpace(input.Phone)
	if input.Issuer == "" {
		return OAuthIdentityInput{}, common.Errorf(common.Invalid, "the external identity carries no issuer")
	}
	if input.Subject == "" {
		return OAuthIdentityInput{}, common.Errorf(common.Invalid, "the external identity carries no subject")
	}
	if input.Provider == storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU {
		if input.AppID == "" || input.AliasKind == "" || input.Alias == "" {
			return OAuthIdentityInput{}, common.Errorf(common.Invalid, "a Feishu identity needs an app id and an open_id alias")
		}
		return input, nil
	}
	if input.AppID != "" || input.AliasKind != "" || input.Alias != "" {
		return OAuthIdentityInput{}, common.Errorf(common.Invalid, "a generic identity provider identity carries no app-scoped identifier")
	}
	return input, nil
}

// oauthIdentifierOrigin maps a login source onto the identifier origin recorded
// for an app-scoped identifier learned through that source.
func oauthIdentifierOrigin(source storepb.ExternalLoginSource) storepb.ExternalIdentifierOrigin {
	switch source {
	case storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_LOGIN:
		return storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_OAUTH_LOGIN
	case storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_CLAIM:
		return storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_OAUTH_CLAIM
	case storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_BIND:
		return storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_OAUTH_BIND
	case storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_CONNECT:
		return storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_OAUTH_CONNECT
	case storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_UNSPECIFIED:
		return storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_UNSPECIFIED
	default:
		return storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_UNSPECIFIED
	}
}

// oauthPlaceholderProviderLabel is the provider word in a generated placeholder
// email: oauth-<provider>-<random>@users.metaxisdata.invalid.
func oauthPlaceholderProviderLabel(provider storepb.ExternalProvider) (string, error) {
	switch provider {
	case storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU:
		return "feishu", nil
	case storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP:
		return "idp", nil
	case storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED:
		return "", common.Errorf(common.Invalid, "unsupported external provider %s", provider.String())
	default:
		return "", common.Errorf(common.Invalid, "unsupported external provider %s", provider.String())
	}
}

// newOAuthPlaceholderEmail draws one generated placeholder address. It never
// touches the database; the caller checks uniqueness.
func newOAuthPlaceholderEmail(provider storepb.ExternalProvider) (string, error) {
	label, err := oauthPlaceholderProviderLabel(provider)
	if err != nil {
		return "", err
	}
	random := make([]byte, oauthPlaceholderRandomLen)
	limit := big.NewInt(int64(len(oauthPlaceholderAlphabet)))
	for i := range random {
		draw, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", errors.Wrap(err, "failed to draw a placeholder email character")
		}
		random[i] = oauthPlaceholderAlphabet[draw.Int64()]
	}
	return "oauth-" + label + "-" + string(random) + "@" + oauthPlaceholderEmailDomain, nil
}

// newUniqueOAuthPlaceholderEmailTx draws a placeholder address that no active
// principal uses. The unique expression index on the email is the final
// authority; this loop keeps the common case from reaching it.
func newUniqueOAuthPlaceholderEmailTx(ctx context.Context, tx *sql.Tx, provider storepb.ExternalProvider) (string, error) {
	for range oauthPlaceholderAttempts {
		email, err := newOAuthPlaceholderEmail(provider)
		if err != nil {
			return "", err
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM principal WHERE LOWER(email) = $1 AND deleted = FALSE)`,
			email).Scan(&exists); err != nil {
			return "", errors.Wrap(err, "failed to check the placeholder email")
		}
		if !exists {
			return email, nil
		}
	}
	return "", errors.New("failed to allocate a unique placeholder email")
}

// oauthEmailLocalPart returns the part before @, used as a display-name
// fallback for an account that came without a provider display name.
func oauthEmailLocalPart(email string) string {
	at := strings.IndexByte(email, '@')
	if at <= 0 {
		return ""
	}
	return email[:at]
}

// lockOAuthPrincipalTx locks one principal row. The OAuth writers take the
// advisory external-account key first, then the principal row, then the
// external_account row: the same order capability changes and principal
// soft-delete use, so the paths cannot deadlock.
func lockOAuthPrincipalTx(ctx context.Context, tx *sql.Tx, principalID int32) (*oauthPrincipalRow, error) {
	var row oauthPrincipalRow
	if err := tx.QueryRowContext(ctx, `
		SELECT id, name, email, deleted, type FROM principal WHERE id = $1 FOR UPDATE`,
		principalID).Scan(&row.ID, &row.Name, &row.Email, &row.Deleted, &row.Type); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to lock the OAuth principal")
	}
	return &row, nil
}

// readOAuthPrincipalActiveTx reads whether a principal is an active end user
// without locking it. It is used to tell a conflict with another active owner
// from an inactive one without holding a second principal row lock.
func readOAuthPrincipalActiveTx(ctx context.Context, tx *sql.Tx, principalID int32) (bool, error) {
	var active bool
	if err := tx.QueryRowContext(ctx, `
		SELECT (deleted = FALSE AND type = 'END_USER') FROM principal WHERE id = $1`,
		principalID).Scan(&active); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, errors.Wrap(err, "failed to read the OAuth principal state")
	}
	return active, nil
}

func findOAuthActiveAccountByKeyTx(ctx context.Context, tx *sql.Tx, provider storepb.ExternalProvider, issuer, subject string) (*oauthAccountRow, error) {
	var (
		row         oauthAccountRow
		providerInt int16
		statusInt   int16
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT id, resource_id, principal_id, provider, issuer, subject, display_name,
		       status, login_enabled, recognition_enabled
		FROM external_account
		WHERE provider = $1 AND issuer = $2 AND subject = $3 AND status = 1`,
		int16(provider), issuer, subject).Scan(
		&row.ID, &row.ResourceID, &row.PrincipalID, &providerInt, &row.Issuer, &row.Subject,
		&row.DisplayName, &statusInt, &row.LoginEnabled, &row.RecognitionEnabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the active OAuth external account")
	}
	row.Provider = storepb.ExternalProvider(providerInt)
	row.Status = storepb.ExternalAccountStatus(statusInt)
	return &row, nil
}

func lockOAuthAccountByIDTx(ctx context.Context, tx *sql.Tx, accountID int64) (*oauthAccountRow, error) {
	var (
		row         oauthAccountRow
		providerInt int16
		statusInt   int16
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT id, resource_id, principal_id, provider, issuer, subject, display_name,
		       status, login_enabled, recognition_enabled
		FROM external_account WHERE id = $1 FOR UPDATE`, accountID).Scan(
		&row.ID, &row.ResourceID, &row.PrincipalID, &providerInt, &row.Issuer, &row.Subject,
		&row.DisplayName, &statusInt, &row.LoginEnabled, &row.RecognitionEnabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to lock the OAuth external account")
	}
	row.Provider = storepb.ExternalProvider(providerInt)
	row.Status = storepb.ExternalAccountStatus(statusInt)
	return &row, nil
}

// findOAuthActivePrincipalByEmailTx finds an active principal at email,
// regardless of type, so the caller can tell a claimable end user from an
// address that belongs to something else.
func findOAuthActivePrincipalByEmailTx(ctx context.Context, tx *sql.Tx, email string) (int32, string, bool, error) {
	var (
		principalID int32
		principalTy string
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT id, type FROM principal WHERE LOWER(email) = $1 AND deleted = FALSE`,
		email).Scan(&principalID, &principalTy); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, "", false, nil
		}
		return 0, "", false, errors.Wrap(err, "failed to find the active principal at the provider email")
	}
	return principalID, principalTy, true, nil
}

// upsertOAuthAppIdentifierTx records the OAuth application's identifier for an
// account. Feishu carries an open_id scoped to one app; a generic IdP account
// has no app-scoped identifier and this is a no-op.
func upsertOAuthAppIdentifierTx(ctx context.Context, tx *sql.Tx, accountID int64, identity OAuthIdentityInput, origin storepb.ExternalIdentifierOrigin, now time.Time) error {
	if identity.AppID == "" || identity.AliasKind == "" || identity.Alias == "" {
		return nil
	}
	var (
		existingID    int64
		existingAlias string
	)
	err := tx.QueryRowContext(ctx, `
		SELECT id, alias FROM external_identifier
		WHERE account_id = $1 AND app_id = $2 AND alias_kind = $3 AND status = 1
		FOR UPDATE`, accountID, identity.AppID, identity.AliasKind).Scan(&existingID, &existingAlias)
	if err == nil {
		if existingAlias == identity.Alias {
			if _, err := tx.ExecContext(ctx, `
				UPDATE external_identifier
				SET display_name = $2, last_seen_at = $3, updated_at = $3
				WHERE id = $1`, existingID, identity.DisplayName, now); err != nil {
				return errors.Wrap(err, "failed to refresh the OAuth app identifier")
			}
			return nil
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE external_identifier
			SET alias = $2, display_name = $3, last_seen_at = $4, updated_at = $4
			WHERE id = $1`, existingID, identity.Alias, identity.DisplayName, now); err != nil {
			if isUniqueViolation(err) {
				return ErrExternalIdentityConflict
			}
			return errors.Wrap(err, "failed to update the OAuth app identifier")
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return errors.Wrap(err, "failed to read the OAuth app identifier")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO external_identifier
			(account_id, app_id, alias_kind, alias, display_name, origin, status,
			 first_seen_at, last_seen_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, 1, $7, $7, $7, $7)`,
		accountID, identity.AppID, identity.AliasKind, identity.Alias, identity.DisplayName,
		int16(origin), now); err != nil {
		if isUniqueViolation(err) {
			return ErrExternalIdentityConflict
		}
		return errors.Wrap(err, "failed to create the OAuth app identifier")
	}
	return nil
}

// loadOAuthAccountTx reads one account row in its full message shape inside the
// caller's transaction. Recognized channels are filled separately after commit
// by loadOAuthAccount, because that read runs on its own connection.
func loadOAuthAccountTx(ctx context.Context, tx *sql.Tx, accountID int64) (*ExternalAccountMessage, error) {
	account, err := scanExternalAccount(tx.QueryRowContext(ctx, `
		SELECT `+externalAccountColumns+`
		FROM `+externalAccountFrom+`
		WHERE a.id = $1`, accountID))
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the OAuth external account")
	}
	return account, nil
}

// loadOAuthAccount reads an account after the write committed, including the
// channels whose bot currently recognizes it.
func (s *Store) loadOAuthAccount(ctx context.Context, accountID int64) (*ExternalAccountMessage, error) {
	account, err := scanExternalAccount(s.GetDB().QueryRowContext(ctx, `
		SELECT `+externalAccountColumns+`
		FROM `+externalAccountFrom+`
		WHERE a.id = $1`, accountID))
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the OAuth external account")
	}
	if err := s.fillRecognizedChannels(ctx, account); err != nil {
		return nil, err
	}
	return account, nil
}

// insertOAuthAccountSpec describes one external account an OAuth action creates.
type insertOAuthAccountSpec struct {
	PrincipalID       int32
	Identity          OAuthIdentityInput
	DisplayName       string
	LoginSource       storepb.ExternalLoginSource
	RecognitionSource storepb.ExternalRecognitionSource
	LinkedBy          int32
	Now               time.Time
}

// insertOAuthAccountTx creates one active external account and its app
// identifier inside the caller's transaction. Feishu accounts start with
// recognition enabled; a generic IdP account has no recognition surface.
func insertOAuthAccountTx(ctx context.Context, tx *sql.Tx, spec insertOAuthAccountSpec) (*ExternalAccountMessage, error) {
	recognitionEnabled := spec.Identity.Provider == storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU
	var (
		recognitionSource any
		recognitionAt     any
	)
	if recognitionEnabled {
		recognitionSource = int16(spec.RecognitionSource)
		recognitionAt = spec.Now
	}
	displayName := firstOAuthDisplayName(spec.DisplayName, spec.Identity.DisplayName)

	resourceID, err := common.RandomResourceID(oauthAccountResourceIDLen)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the external account id")
	}
	var accountID int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO external_account
			(resource_id, principal_id, provider, issuer, subject, display_name, status,
			 login_enabled, login_source, login_linked_at,
			 recognition_enabled, recognition_source, recognition_linked_at,
			 linked_by, linked_at)
		VALUES ($1, $2, $3, $4, $5, $6, 1,
		        TRUE, $7, $8,
		        $9, $10, $11,
		        $12, $8)
		RETURNING id`,
		resourceID, spec.PrincipalID, int16(spec.Identity.Provider), spec.Identity.Issuer,
		spec.Identity.Subject, displayName, int16(spec.LoginSource), spec.Now,
		recognitionEnabled, recognitionSource, recognitionAt, spec.LinkedBy).Scan(&accountID); err != nil {
		// The callers already held the advisory lock and checked for an active
		// account at this stable key, so a unique violation here is a concurrent
		// creation for the same identity; fail closed.
		if isUniqueViolation(err) {
			return nil, ErrExternalIdentityConflict
		}
		return nil, errors.Wrap(err, "failed to create the external account")
	}
	if err := upsertOAuthAppIdentifierTx(ctx, tx, accountID, spec.Identity, oauthIdentifierOrigin(spec.LoginSource), spec.Now); err != nil {
		return nil, err
	}
	return loadOAuthAccountTx(ctx, tx, accountID)
}

func firstOAuthDisplayName(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// updateOAuthAccountLoginTx enables the sign-in capability with the link source
// recorded. The caller only calls it when the capability is currently off, so
// an account already sign-in enabled keeps the source that established it.
func updateOAuthAccountLoginTx(ctx context.Context, tx *sql.Tx, accountID int64, source storepb.ExternalLoginSource, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_account
		SET login_enabled = TRUE,
		    login_source = $2,
		    login_linked_at = COALESCE(login_linked_at, $3),
		    updated_at = $3
		WHERE id = $1`, accountID, int16(source), now); err != nil {
		return errors.Wrap(err, "failed to enable the external account login")
	}
	return nil
}

// updateOAuthAccountRecognitionTx enables the recognition capability with the
// link source recorded. Only Feishu accounts have a recognition surface.
func updateOAuthAccountRecognitionTx(ctx context.Context, tx *sql.Tx, accountID int64, source storepb.ExternalRecognitionSource, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE external_account
		SET recognition_enabled = TRUE,
		    recognition_source = $2,
		    recognition_linked_at = COALESCE(recognition_linked_at, $3),
		    updated_at = $3
		WHERE id = $1`, accountID, int16(source), now); err != nil {
		return errors.Wrap(err, "failed to enable the external account recognition")
	}
	return nil
}

// ResolveOAuthLogin resolves an OAuth sign-in in the fixed order the product
// promises:
//
//  1. an active external account at (provider, issuer, subject) signs in
//     (enabling sign-in if it was off, never touching recognition);
//  2. otherwise a valid provider email matching an active end user claims that
//     account non-destructively: no password change, no session invalidation,
//     no email or name overwrite;
//  3. otherwise the caller must show the account choice page.
//
// An email that belongs to an active non-end-user fails loudly instead of
// creating a duplicate account.
func (s *Store) ResolveOAuthLogin(ctx context.Context, input *ResolveOAuthLoginInput) (*ResolveOAuthLoginResult, error) {
	if input == nil {
		return nil, common.Errorf(common.Invalid, "the OAuth login input is empty")
	}
	identity, err := normalizeOAuthIdentity(input.Identity)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if err := LockExternalAccountKeyTx(ctx, tx, identity.Provider, identity.Issuer, identity.Subject); err != nil {
		return nil, err
	}

	existing, err := findOAuthActiveAccountByKeyTx(ctx, tx, identity.Provider, identity.Issuer, identity.Subject)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		owner, err := lockOAuthPrincipalTx(ctx, tx, existing.PrincipalID)
		if err != nil {
			return nil, err
		}
		if !owner.activeEndUser() {
			return nil, ErrOAuthIdentityOwnerInactive
		}
		locked, err := lockOAuthAccountByIDTx(ctx, tx, existing.ID)
		if err != nil {
			return nil, err
		}
		if locked == nil || locked.Status != storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE {
			// The account was revoked between the read and the row lock. Fail
			// closed so the caller retries instead of guessing at claim or choice
			// while holding a principal lock it no longer needs.
			return nil, ErrOAuthIdentityChanged
		}
		if !locked.LoginEnabled {
			if err := updateOAuthAccountLoginTx(ctx, tx, locked.ID, storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_LOGIN, now); err != nil {
				return nil, err
			}
		}
		// A sign-in always refreshes the OAuth app identifier; recognition is
		// deliberately left exactly as the user configured it.
		if err := upsertOAuthAppIdentifierTx(ctx, tx, locked.ID, identity, storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_OAUTH_LOGIN, now); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		account, err := s.loadOAuthAccount(ctx, locked.ID)
		if err != nil {
			return nil, err
		}
		user, err := s.GetUserByID(ctx, int(locked.PrincipalID))
		if err != nil {
			return nil, errors.Wrap(err, "failed to read the signed-in user")
		}
		return &ResolveOAuthLoginResult{Account: account, User: user}, nil
	}

	if identity.Email != "" {
		targetID, targetType, found, err := findOAuthActivePrincipalByEmailTx(ctx, tx, identity.Email)
		if err != nil {
			return nil, err
		}
		if found {
			if targetType != "END_USER" {
				return nil, ErrOAuthEmailConflict
			}
			owner, err := lockOAuthPrincipalTx(ctx, tx, targetID)
			if err != nil {
				return nil, err
			}
			if !owner.activeEndUser() {
				return nil, ErrOAuthEmailConflict
			}
			// The email matched before the lock; an administrator may have changed
			// it in between. With the row locked the value is stable, so a mismatch
			// means there is no claimable account after all: let the choice page
			// take over instead of claiming the wrong person.
			if !strings.EqualFold(owner.Email, identity.Email) {
				return &ResolveOAuthLoginResult{NeedsChoice: true}, nil
			}
			// Re-check under the locks: the advisory key already serializes OAuth
			// writers, and a capability change cannot create an account, but a
			// concurrent flow that finished before our lock would have been seen
			// by the first read. A duplicate active key now would violate the unique
			// index; fail closed with a retry instead.
			raced, err := findOAuthActiveAccountByKeyTx(ctx, tx, identity.Provider, identity.Issuer, identity.Subject)
			if err != nil {
				return nil, err
			}
			if raced != nil {
				return nil, ErrOAuthIdentityChanged
			}
			account, err := insertOAuthAccountTx(ctx, tx, insertOAuthAccountSpec{
				PrincipalID:       targetID,
				Identity:          identity,
				DisplayName:       firstOAuthDisplayName(identity.DisplayName, owner.Name),
				LoginSource:       storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_CLAIM,
				RecognitionSource: storepb.ExternalRecognitionSource_EXTERNAL_RECOGNITION_SOURCE_OAUTH_CLAIM,
				LinkedBy:          targetID,
				Now:               now,
			})
			if err != nil {
				return nil, err
			}
			if err := tx.Commit(); err != nil {
				return nil, err
			}
			message, err := s.loadOAuthAccount(ctx, account.ID)
			if err != nil {
				return nil, err
			}
			user, err := s.GetUserByID(ctx, int(targetID))
			if err != nil {
				return nil, errors.Wrap(err, "failed to read the claimed user")
			}
			return &ResolveOAuthLoginResult{Account: message, User: user, AccountClaimed: true}, nil
		}
	}

	return &ResolveOAuthLoginResult{NeedsChoice: true}, nil
}

// ConnectOAuthIdentity attaches an external identity to the signed-in caller
// and enables sign-in (and, for Feishu, recognition) on it. It never claims by
// email and never transfers an account another user owns.
func (s *Store) ConnectOAuthIdentity(ctx context.Context, input *OAuthConnectInput) (*ExternalAccountMessage, error) {
	if input == nil {
		return nil, common.Errorf(common.Invalid, "the OAuth connect input is empty")
	}
	return s.attachOAuthIdentity(ctx, input.PrincipalID, input.Identity,
		storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_CONNECT,
		storepb.ExternalRecognitionSource_EXTERNAL_RECOGNITION_SOURCE_OAUTH_CONNECT,
		true)
}

// BindOAuthIdentity binds a pending OAuth identity to the signed-in caller. An
// existing account the caller already owns only gains sign-in if it was off;
// recognition is not turned on by a bind of an existing account (the account
// may have been recognition-disabled on purpose), while a newly created one
// starts with Feishu recognition enabled.
func (s *Store) BindOAuthIdentity(ctx context.Context, input *OAuthBindInput) (*ExternalAccountMessage, error) {
	if input == nil {
		return nil, common.Errorf(common.Invalid, "the OAuth bind input is empty")
	}
	return s.attachOAuthIdentity(ctx, input.PrincipalID, input.Identity,
		storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_BIND,
		storepb.ExternalRecognitionSource_EXTERNAL_RECOGNITION_SOURCE_OAUTH_BIND,
		false)
}

// attachOAuthIdentity is the shared connect/bind writer. enableRecognitionOnExisting
// turns Feishu recognition on for an account the caller already owns; only the
// connect intent promises that.
func (s *Store) attachOAuthIdentity(ctx context.Context, principalID int32, rawIdentity OAuthIdentityInput, loginSource storepb.ExternalLoginSource, recognitionSource storepb.ExternalRecognitionSource, enableRecognitionOnExisting bool) (*ExternalAccountMessage, error) {
	identity, err := normalizeOAuthIdentity(rawIdentity)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if err := LockExternalAccountKeyTx(ctx, tx, identity.Provider, identity.Issuer, identity.Subject); err != nil {
		return nil, err
	}
	caller, err := lockOAuthPrincipalTx(ctx, tx, principalID)
	if err != nil {
		return nil, err
	}
	if !caller.activeEndUser() {
		return nil, ErrOAuthPrincipalInactive
	}

	existing, err := findOAuthActiveAccountByKeyTx(ctx, tx, identity.Provider, identity.Issuer, identity.Subject)
	if err != nil {
		return nil, err
	}
	var accountID int64
	if existing != nil {
		locked, err := lockOAuthAccountByIDTx(ctx, tx, existing.ID)
		if err != nil {
			return nil, err
		}
		if locked != nil && locked.Status == storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE {
			if locked.PrincipalID != principalID {
				ownerActive, err := readOAuthPrincipalActiveTx(ctx, tx, locked.PrincipalID)
				if err != nil {
					return nil, err
				}
				if !ownerActive {
					return nil, ErrOAuthIdentityOwnerInactive
				}
				return nil, ErrExternalIdentityConflict
			}
			if !locked.LoginEnabled {
				if err := updateOAuthAccountLoginTx(ctx, tx, locked.ID, loginSource, now); err != nil {
					return nil, err
				}
			}
			if enableRecognitionOnExisting && identity.Provider == storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU && !locked.RecognitionEnabled {
				if err := updateOAuthAccountRecognitionTx(ctx, tx, locked.ID, recognitionSource, now); err != nil {
					return nil, err
				}
			}
			if err := upsertOAuthAppIdentifierTx(ctx, tx, locked.ID, identity, oauthIdentifierOrigin(loginSource), now); err != nil {
				return nil, err
			}
			accountID = locked.ID
		}
	}
	if accountID == 0 {
		account, err := insertOAuthAccountTx(ctx, tx, insertOAuthAccountSpec{
			PrincipalID:       principalID,
			Identity:          identity,
			DisplayName:       firstOAuthDisplayName(identity.DisplayName, caller.Name),
			LoginSource:       loginSource,
			RecognitionSource: recognitionSource,
			LinkedBy:          principalID,
			Now:               now,
		})
		if err != nil {
			return nil, err
		}
		accountID = account.ID
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.loadOAuthAccount(ctx, accountID)
}

// CreateAccountFromOAuth creates a new end user for the pending OAuth identity
// and its external account in one transaction. It refuses when an active
// account already exists at the stable key or when the workspace has no active
// end user (the first administrator is always a local registration), and it
// never elects the new user as workspace admin.
//
// The email is the provider email when it is present and still unique among
// active accounts; otherwise a generated .invalid placeholder is used and
// email_generated is reported. The password hash is a random placeholder and
// password_set stays false. Signup, domain and password policies are not
// applied here: OAuth is its own signup path.
func (s *Store) CreateAccountFromOAuth(ctx context.Context, input *CreateAccountFromOAuthInput) (*CreateAccountFromOAuthResult, error) {
	if input == nil {
		return nil, common.Errorf(common.Invalid, "the OAuth account creation input is empty")
	}
	identity, err := normalizeOAuthIdentity(input.Identity)
	if err != nil {
		return nil, err
	}
	if input.PasswordHash == "" {
		return nil, common.Errorf(common.Invalid, "the OAuth account creation needs a placeholder password hash")
	}
	now := time.Now().UTC()

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if err := LockExternalAccountKeyTx(ctx, tx, identity.Provider, identity.Issuer, identity.Subject); err != nil {
		return nil, err
	}
	existing, err := findOAuthActiveAccountByKeyTx(ctx, tx, identity.Provider, identity.Issuer, identity.Subject)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, ErrExternalIdentityConflict
	}

	var activeEndUsers int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM principal WHERE type = 'END_USER' AND deleted = FALSE`).Scan(&activeEndUsers); err != nil {
		return nil, errors.Wrap(err, "failed to count the active end users")
	}
	if activeEndUsers == 0 {
		return nil, ErrOAuthWorkspaceHasNoActiveUser
	}

	email := identity.Email
	emailGenerated := false
	if email == "" || !strings.Contains(email, "@") {
		placeholder, err := newUniqueOAuthPlaceholderEmailTx(ctx, tx, identity.Provider)
		if err != nil {
			return nil, err
		}
		email = placeholder
		emailGenerated = true
	} else {
		_, _, found, err := findOAuthActivePrincipalByEmailTx(ctx, tx, email)
		if err != nil {
			return nil, err
		}
		if found {
			return nil, ErrOAuthEmailConflict
		}
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = identity.DisplayName
	}
	if name == "" {
		name = oauthEmailLocalPart(email)
	}
	if name == "" {
		name = "user"
	}
	profileBytes, err := protojson.Marshal(&storepb.UserProfile{})
	if err != nil {
		return nil, err
	}
	var (
		userID    int
		createdAt time.Time
	)
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO principal (email, name, type, password_hash, phone, profile, email_generated, password_set)
		VALUES ($1, $2, $3, $4, $5, $6, $7, FALSE)
		RETURNING id, created_at`,
		email, name, storepb.PrincipalType_END_USER.String(), input.PasswordHash,
		identity.Phone, profileBytes, emailGenerated).Scan(&userID, &createdAt); err != nil {
		if isUniqueViolation(err) {
			return nil, common.Errorf(common.Conflict, "email already exists")
		}
		return nil, errors.Wrap(err, "failed to create the OAuth user")
	}

	user := &UserMessage{
		ID:             userID,
		Email:          email,
		Name:           name,
		Type:           storepb.PrincipalType_END_USER,
		PasswordHash:   input.PasswordHash,
		Phone:          identity.Phone,
		CreatedAt:      createdAt,
		Profile:        &storepb.UserProfile{},
		EmailGenerated: emailGenerated,
		PasswordSet:    false,
	}

	account, err := insertOAuthAccountTx(ctx, tx, insertOAuthAccountSpec{
		PrincipalID:       int32(userID),
		Identity:          identity,
		DisplayName:       firstOAuthDisplayName(identity.DisplayName, name),
		LoginSource:       storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_LOGIN,
		RecognitionSource: storepb.ExternalRecognitionSource_EXTERNAL_RECOGNITION_SOURCE_OAUTH_LOGIN,
		LinkedBy:          int32(userID),
		Now:               now,
	})
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	s.userIDCache.Add(user.ID, user)
	s.userEmailCache.Add(user.Email, user)

	message, err := s.loadOAuthAccount(ctx, account.ID)
	if err != nil {
		return nil, err
	}
	return &CreateAccountFromOAuthResult{
		User:           user,
		Account:        message,
		EmailGenerated: emailGenerated,
	}, nil
}
