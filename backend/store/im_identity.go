package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/imidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// ImLinkCodeTTL is how long a provider-level link code stays valid.
const ImLinkCodeTTL = 10 * time.Minute

// ImLinkCodeAlphabet omits characters that are easy to confuse when a person
// retypes the code from the product page.
const ImLinkCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// ImLinkCodeLength is the number of characters in a link code. Ten characters
// from a 32-character alphabet carry 50 bits; the DM failed-attempt limiter is
// the second layer, not the only one.
const ImLinkCodeLength = 10

// ImLinkCodeCreateLimit bounds how many codes one principal may create for one
// provider in ImLinkCodeCreateWindow.
const (
	ImLinkCodeCreateLimit  = 10
	ImLinkCodeCreateWindow = time.Hour
)

// Errors the channel bridge and ImAccountService distinguish without parsing
// messages.
var (
	ErrImLinkCodeInvalid          = errors.New("the link code is not valid")
	ErrImLinkCodeExpired          = errors.New("the link code has expired")
	ErrImLinkCodeProviderMismatch = errors.New("the link code belongs to another provider")
	ErrImLinkCodeRateLimited      = errors.New("too many link codes were requested; try again later")
	ErrImIdentityConflict         = errors.New("this IM account is already linked to another user")
	// ErrQualityAgentChannelIssuerMismatch means the channel has already frozen
	// an issuer from an earlier authenticated event and this event belongs to a
	// different tenant.
	ErrQualityAgentChannelIssuerMismatch = errors.New("the event belongs to another tenant")
)

// ImAccountMessage is one user-linked IM account.
type ImAccountMessage struct {
	ID                 int64
	ResourceID         string
	PrincipalID        int32
	Provider           storepb.ImProvider
	Issuer             string
	Subject            string
	SubjectKind        storepb.ImAccountSubjectKind
	DisplayName        string
	LinkMethod         storepb.ImAccountLinkMethod
	Status             storepb.ImAccountStatus
	LinkedBy           *int32
	LinkedAt           time.Time
	RevokedAt          *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	PrincipalName      string
	RecognizedChannels []ImAccountChannel
}

// ImAccountChannel is one agent channel whose bot recognizes an account. It is
// display metadata only; no platform identifier leaves the store.
type ImAccountChannel struct {
	ChannelID          int64
	ChannelResourceID  string
	ChannelDisplayName string
	BotName            string
	AgentID            int64
	AgentResourceID    string
	AgentDisplayName   string
}

// ImLinkCodeMessage is one created provider-level link code.
type ImLinkCodeMessage struct {
	ID              int64
	ResourceID      string
	WorkspaceID     string
	PrincipalID     int32
	Provider        storepb.ImProvider
	Code            string
	ExpiresAt       time.Time
	TargetChannelID *int64
	TargetIssuer    string
}

// CreateImLinkCodeInput creates a provider-level code for one principal. Target
// fields are only set by the deprecated channel-scoped RPC; new callers leave
// them empty.
type CreateImLinkCodeInput struct {
	WorkspaceID     string
	PrincipalID     int32
	Provider        storepb.ImProvider
	TargetChannelID *int64
	TargetIssuer    string
}

// ImLinkConsumeInput is one DM link-code redemption. The code is bound to the
// provider, not to a channel.
type ImLinkConsumeInput struct {
	Channel *QualityAgentChannelMessage
	Sender  imidentity.Sender
	Code    string
}

// ImLinkConsumeOutcome says whether this redemption created a link or found the
// sender already linked to the code's principal.
type ImLinkConsumeOutcome int

const (
	ImLinkConsumeLinked ImLinkConsumeOutcome = iota
	ImLinkConsumeAlreadyLinked
)

// ImLinkConsumeResult is what the bridge needs for the receipt, owner p2p setup
// and link audit. It carries no platform identifier or email.
type ImLinkConsumeResult struct {
	Outcome            ImLinkConsumeOutcome
	PrincipalID        int32
	PrincipalName      string
	AccountID          int64
	AccountResourceID  string
	AccountDisplayName string
	Issuer             string
	LinkedNow          bool
}

// ImResolveInput resolves one sender in one channel.
type ImResolveInput struct {
	Channel *QualityAgentChannelMessage
	Sender  imidentity.Sender
}

// ImChannelLink is the caller's active recognition summary for one channel.
type ImChannelLink struct {
	PrincipalID int32
	DisplayName string
}

// ImIdentityConflictMessage is one stored identity conflict.
type ImIdentityConflictMessage struct {
	ID                       int64
	Kind                     storepb.ImIdentityConflictKind
	WorkspaceID              string
	ChannelID                int64
	ChannelResourceID        string
	PrincipalID              *int32
	LegacyIdentityID         *int64
	LegacyIdentityResourceID string
	TenantKey                string
	UnionID                  string
	AliasKind                string
	AliasAccountID           int64
	StableAccountID          int64
	Reason                   string
	Occurrences              int32
	FirstSeenAt              time.Time
	LastSeenAt               time.Time
	CreatedAt                time.Time
}

// UnlinkImAccountInput unlinks one account. Actor/reason are audit fields kept
// by the RPC layer; the store only enforces ownership and lifecycle.
type UnlinkImAccountInput struct {
	PrincipalID       int32
	AccountResourceID string
}

const imAccountColumns = `a.id, a.resource_id, a.principal_id, a.provider, a.issuer,
	a.subject, a.subject_kind, a.display_name, a.link_method, a.status, a.linked_by,
	a.linked_at, a.revoked_at, a.created_at, a.updated_at, COALESCE(p.name, '')`

const imAccountFrom = `im_account a LEFT JOIN principal p ON p.id = a.principal_id`

func scanImAccount(scanner rowScanner) (*ImAccountMessage, error) {
	var (
		message     ImAccountMessage
		provider    int16
		subjectKind int16
		linkMethod  int16
		status      int16
		linkedBy    sql.NullInt32
		revokedAt   sql.NullTime
	)
	if err := scanner.Scan(
		&message.ID, &message.ResourceID, &message.PrincipalID, &provider,
		&message.Issuer, &message.Subject, &subjectKind, &message.DisplayName,
		&linkMethod, &status, &linkedBy, &message.LinkedAt, &revokedAt,
		&message.CreatedAt, &message.UpdatedAt, &message.PrincipalName,
	); err != nil {
		return nil, err
	}
	message.Provider = storepb.ImProvider(provider)
	message.SubjectKind = storepb.ImAccountSubjectKind(subjectKind)
	message.LinkMethod = storepb.ImAccountLinkMethod(linkMethod)
	message.Status = storepb.ImAccountStatus(status)
	if linkedBy.Valid {
		value := linkedBy.Int32
		message.LinkedBy = &value
	}
	if revokedAt.Valid {
		value := revokedAt.Time
		message.RevokedAt = &value
	}
	return &message, nil
}

// CreateImLinkCode creates one provider-level link code and retires the
// principal's previous live code for that provider.
func (s *Store) CreateImLinkCode(ctx context.Context, input *CreateImLinkCodeInput) (*ImLinkCodeMessage, error) {
	if input == nil || strings.TrimSpace(input.WorkspaceID) == "" || input.PrincipalID <= 0 {
		return nil, common.Errorf(common.Invalid, "a workspace and a principal are required")
	}
	if !imidentity.SupportedProvider(input.Provider) {
		return nil, common.Errorf(common.Invalid, "unsupported IM provider")
	}
	workspaceID := strings.TrimSpace(input.WorkspaceID)
	now := time.Now().UTC()
	code, err := newImLinkCode()
	if err != nil {
		return nil, err
	}
	resourceID, err := common.RandomResourceID(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the IM link code id")
	}
	expiresAt := now.Add(ImLinkCodeTTL)
	var targetChannel any
	if input.TargetChannelID != nil {
		if *input.TargetChannelID <= 0 {
			return nil, common.Errorf(common.Invalid, "the target channel is invalid")
		}
		targetChannel = *input.TargetChannelID
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the IM link code transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var (
		principalType string
		deleted       bool
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT type, deleted FROM principal WHERE id = $1 FOR UPDATE`,
		input.PrincipalID).Scan(&principalType, &deleted); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the user does not exist")
		}
		return nil, errors.Wrap(err, "failed to read the link code principal")
	}
	if deleted || principalType != "END_USER" {
		return nil, common.Errorf(common.Invalid, "the user account is not active")
	}
	var recent int64
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM im_link_code
		WHERE principal_id = $1 AND provider = $2 AND created_at > $3`,
		input.PrincipalID, int16(input.Provider), now.Add(-ImLinkCodeCreateWindow)).Scan(&recent); err != nil {
		return nil, errors.Wrap(err, "failed to count the recent IM link codes")
	}
	if recent >= ImLinkCodeCreateLimit {
		return nil, ErrImLinkCodeRateLimited
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_link_code
		SET superseded_at = $3
		WHERE principal_id = $1 AND provider = $2
		  AND used_at IS NULL AND superseded_at IS NULL`,
		input.PrincipalID, int16(input.Provider), now); err != nil {
		return nil, errors.Wrap(err, "failed to retire the previous IM link code")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO im_link_code
			(resource_id, workspace_id, principal_id, provider, code, expires_at,
			 target_channel_id, target_issuer)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		resourceID, workspaceID, input.PrincipalID, int16(input.Provider), code,
		expiresAt, targetChannel, strings.TrimSpace(input.TargetIssuer)); err != nil {
		if isUniqueViolation(err) {
			return nil, common.Errorf(common.Conflict, "could not allocate a link code; retry")
		}
		return nil, errors.Wrap(err, "failed to create the IM link code")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the IM link code")
	}
	return &ImLinkCodeMessage{
		ResourceID:      resourceID,
		WorkspaceID:     workspaceID,
		PrincipalID:     input.PrincipalID,
		Provider:        input.Provider,
		Code:            code,
		ExpiresAt:       expiresAt,
		TargetChannelID: input.TargetChannelID,
		TargetIssuer:    strings.TrimSpace(input.TargetIssuer),
	}, nil
}

// newImLinkCode returns a random code from the unambiguous alphabet. The
// alphabet has 32 characters, so a byte modulo 32 is uniform.
func newImLinkCode() (string, error) {
	raw := make([]byte, ImLinkCodeLength)
	if _, err := rand.Read(raw); err != nil {
		return "", errors.Wrap(err, "failed to generate the IM link code")
	}
	for index := range raw {
		raw[index] = ImLinkCodeAlphabet[int(raw[index])%len(ImLinkCodeAlphabet)]
	}
	return string(raw), nil
}

// DeleteExpiredImLinkCodes prunes link codes past their retention window. A
// live, unexpired code is never deleted. Used and superseded codes are ordinary
// one-time credentials with no ongoing authority, so keeping them forever only
// leaves plaintext secrets in the database.
func (s *Store) DeleteExpiredImLinkCodes(ctx context.Context, before time.Time) (int64, error) {
	result, err := s.GetDB().ExecContext(ctx, `
		DELETE FROM im_link_code
		WHERE created_at < $1
		  AND (used_at IS NOT NULL OR superseded_at IS NOT NULL OR expires_at < NOW())`, before)
	if err != nil {
		return 0, errors.Wrap(err, "failed to prune expired IM link codes")
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, errors.Wrap(err, "failed to count pruned IM link codes")
	}
	return deleted, nil
}

// ListImAccountsByPrincipal returns a user's active IM accounts and the agent
// channels that recognize them.
func (s *Store) ListImAccountsByPrincipal(ctx context.Context, principalID int32) ([]*ImAccountMessage, error) {
	if principalID <= 0 {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+imAccountColumns+`
		FROM `+imAccountFrom+`
		WHERE a.principal_id = $1 AND a.status = 1
		ORDER BY a.id`, principalID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the IM accounts")
	}
	defer rows.Close()
	var accounts []*ImAccountMessage
	for rows.Next() {
		account, scanErr := scanImAccount(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan an IM account")
		}
		accounts = append(accounts, account)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the IM accounts")
	}
	for _, account := range accounts {
		channels, channelErr := s.listImAccountChannels(ctx, account.ID)
		if channelErr != nil {
			return nil, channelErr
		}
		account.RecognizedChannels = channels
	}
	return accounts, nil
}

func (s *Store) listImAccountChannels(ctx context.Context, accountID int64) ([]ImAccountChannel, error) {
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT DISTINCT c.id, c.resource_id, c.display_name, c.bot_name,
		       COALESCE(a.id, 0), COALESCE(a.resource_id, ''), COALESCE(a.display_name, '')
		FROM quality_agent_channel c
		LEFT JOIN quality_agent_channel_binding b ON b.channel_id = c.id AND b.status = 1
		LEFT JOIN quality_agent a ON a.id = b.agent_id
		WHERE EXISTS (
			SELECT 1 FROM im_account_alias al
			WHERE al.channel_id = c.id AND al.account_id = $1 AND al.status = 1
		)
		OR EXISTS (
			-- D1: a STABLE account is recognized on every channel of its issuer
			-- even before the first event lazily creates an alias there.
			SELECT 1 FROM im_account ia
			WHERE ia.id = $1 AND ia.status = 1
			  AND ia.subject_kind = 1
			  AND c.tenant_key <> ''
			  AND ia.provider = c.provider
			  AND ia.issuer = c.tenant_key
		)
		ORDER BY c.id`, accountID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the recognized channels")
	}
	defer rows.Close()
	var channels []ImAccountChannel
	for rows.Next() {
		var channel ImAccountChannel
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

// GetImAccountByResourceID reads one IM account regardless of status. nil means
// no such account.
func (s *Store) GetImAccountByResourceID(ctx context.Context, resourceID string) (*ImAccountMessage, error) {
	if resourceID == "" {
		return nil, nil
	}
	account, err := scanImAccount(s.GetDB().QueryRowContext(ctx, `
		SELECT `+imAccountColumns+`
		FROM `+imAccountFrom+`
		WHERE a.resource_id = $1`, resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the IM account")
	}
	return account, nil
}

// ListLinkableImProviders returns the providers a link code can currently be
// redeemed on: at least one enabled channel of that provider is bound to an
// agent. Agent state does not matter: a link command is processed on a disabled
// agent's enabled channel too.
func (s *Store) ListLinkableImProviders(ctx context.Context, workspaceID string) ([]storepb.ImProvider, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return nil, common.Errorf(common.Invalid, "a workspace is required")
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT DISTINCT c.provider
		FROM quality_agent_channel c
		JOIN quality_agent_channel_binding b ON b.channel_id = c.id AND b.status = 1
		WHERE c.workspace_id = $1 AND c.status = 2
		ORDER BY c.provider`, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the linkable providers")
	}
	defer rows.Close()
	var providers []storepb.ImProvider
	for rows.Next() {
		var raw int16
		if err := rows.Scan(&raw); err != nil {
			return nil, errors.Wrap(err, "failed to scan a linkable provider")
		}
		provider := imidentity.ProviderFromChannel(storepb.QualityAgentChannelProvider(raw))
		if imidentity.SupportedProvider(provider) {
			providers = append(providers, provider)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the linkable providers")
	}
	return providers, nil
}

// ListImChannelLinksByPrincipal returns the caller's recognized channels. It is
// the account-level replacement for the old per-channel caller_linked field.
func (s *Store) ListImChannelLinksByPrincipal(ctx context.Context, principalID int32) (map[int64]*ImChannelLink, error) {
	result := map[int64]*ImChannelLink{}
	if principalID <= 0 {
		return result, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT DISTINCT ON (al.channel_id) al.channel_id, ac.principal_id,
		       COALESCE(NULLIF(p.name, ''), ac.display_name)
		FROM im_account_alias al
		JOIN im_account ac ON ac.id = al.account_id
		JOIN principal p ON p.id = ac.principal_id
		WHERE ac.principal_id = $1 AND ac.status = 1 AND al.status = 1
		  AND p.deleted = FALSE AND p.type = 'END_USER'
		ORDER BY al.channel_id, al.id DESC`, principalID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the caller's channel links")
	}
	defer rows.Close()
	for rows.Next() {
		var (
			channelID   int64
			principal   int32
			displayName string
		)
		if err := rows.Scan(&channelID, &principal, &displayName); err != nil {
			return nil, errors.Wrap(err, "failed to scan a channel link")
		}
		result[channelID] = &ImChannelLink{PrincipalID: principal, DisplayName: displayName}
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the channel links")
	}
	if err := rows.Close(); err != nil {
		return nil, errors.Wrap(err, "failed to close the channel links cursor")
	}
	stableRows, err := s.GetDB().QueryContext(ctx, `
		SELECT DISTINCT c.id, ac.principal_id,
		       COALESCE(NULLIF(p.name, ''), ac.display_name)
		FROM im_account ac
		JOIN principal p ON p.id = ac.principal_id
		JOIN quality_agent_channel c
		  ON c.provider = ac.provider AND c.tenant_key = ac.issuer AND c.tenant_key <> ''
		WHERE ac.principal_id = $1 AND ac.status = 1 AND ac.subject_kind = 1
		  AND p.deleted = FALSE AND p.type = 'END_USER'`, principalID)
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
			result[channelID] = &ImChannelLink{PrincipalID: principal, DisplayName: displayName}
		}
	}
	if err := stableRows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the stable channel links")
	}
	return result, nil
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

// ListImIdentityConflicts returns one page of stored conflicts, newest first.
func (s *Store) ListImIdentityConflicts(ctx context.Context, workspaceID string, limit, offset int) ([]*ImIdentityConflictMessage, error) {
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
		       principal_id, legacy_identity_id, legacy_identity_resource_id,
		       tenant_key, union_id, alias_kind, alias_account_id, stable_account_id,
		       reason, occurrences, first_seen_at, last_seen_at, created_at
		FROM im_identity_conflict
		WHERE workspace_id = $1
		ORDER BY first_seen_at DESC, id DESC
		LIMIT $2 OFFSET $3`, workspaceID, limit, offset)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the identity conflicts")
	}
	defer rows.Close()
	var conflicts []*ImIdentityConflictMessage
	for rows.Next() {
		var (
			message        ImIdentityConflictMessage
			kind           int16
			principalID    sql.NullInt32
			legacyID       sql.NullInt64
			legacyResource string
		)
		if err := rows.Scan(&message.ID, &kind, &message.WorkspaceID,
			&message.ChannelID, &message.ChannelResourceID, &principalID,
			&legacyID, &legacyResource, &message.TenantKey, &message.UnionID,
			&message.AliasKind, &message.AliasAccountID, &message.StableAccountID,
			&message.Reason, &message.Occurrences, &message.FirstSeenAt,
			&message.LastSeenAt, &message.CreatedAt); err != nil {
			return nil, errors.Wrap(err, "failed to scan an identity conflict")
		}
		message.Kind = storepb.ImIdentityConflictKind(kind)
		message.LegacyIdentityResourceID = legacyResource
		if principalID.Valid {
			value := principalID.Int32
			message.PrincipalID = &value
		}
		if legacyID.Valid {
			value := legacyID.Int64
			message.LegacyIdentityID = &value
		}
		conflicts = append(conflicts, &message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the identity conflicts")
	}
	return conflicts, nil
}

// UnlinkImAccount revokes one account and every alias it owns. Owner p2p
// bindings are revoked only on channels the revoked aliases covered; other
// accounts of the same user keep working. nil means no such account for that
// user (the two cases are intentionally indistinguishable).
func (s *Store) UnlinkImAccount(ctx context.Context, input *UnlinkImAccountInput) (*ImAccountMessage, error) {
	if input == nil || input.PrincipalID <= 0 || strings.TrimSpace(input.AccountResourceID) == "" {
		return nil, common.Errorf(common.Invalid, "a principal and an IM account are required")
	}
	resourceID := strings.TrimSpace(input.AccountResourceID)
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the IM account unlink transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var (
		accountID   int64
		principalID int32
		provider    int16
		status      int16
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT id, principal_id, provider, status
		FROM im_account WHERE resource_id = $1 FOR UPDATE`,
		resourceID).Scan(&accountID, &principalID, &provider, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the IM account")
	}
	if principalID != input.PrincipalID {
		return nil, nil
	}
	if storepb.ImAccountStatus(status) == storepb.ImAccountStatus_IM_ACCOUNT_STATUS_REVOKED {
		return s.GetImAccountByResourceID(ctx, resourceID)
	}
	now := time.Now().UTC()
	var channelIDs []int64
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(array_agg(DISTINCT channel_id), '{}'::int8[])
		FROM im_account_alias
		WHERE account_id = $1 AND status = 1`, accountID).Scan(pq.Array(&channelIDs)); err != nil {
		return nil, errors.Wrap(err, "failed to read the account channels")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_account_alias
		SET status = 2, revoked_at = $2, updated_at = $2
		WHERE account_id = $1 AND status = 1`, accountID, now); err != nil {
		return nil, errors.Wrap(err, "failed to revoke the IM account aliases")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_account
		SET status = 2, revoked_at = $2, updated_at = $2
		WHERE id = $1 AND status = 1`, accountID, now); err != nil {
		return nil, errors.Wrap(err, "failed to revoke the IM account")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_link_code SET superseded_at = $3
		WHERE principal_id = $1 AND provider = $2
		  AND used_at IS NULL AND superseded_at IS NULL`,
		input.PrincipalID, provider, now); err != nil {
		return nil, errors.Wrap(err, "failed to revoke the unused IM link codes")
	}
	if len(channelIDs) > 0 {
		ownerChannels, ownerErr := imOwnedChannelsForPrincipalTx(ctx, tx, input.PrincipalID, channelIDs)
		if ownerErr != nil {
			return nil, ownerErr
		}
		if err := revokeQualityAgentOwnerP2PForChannelsTx(ctx, tx, ownerChannels, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the IM account unlink")
	}
	return s.GetImAccountByResourceID(ctx, resourceID)
}

// UnlinkImAccountForChannel unlinks the account that recognizes a principal on
// one channel. It is the deprecated per-channel RPC's compatibility bridge: the
// revoke itself is account-level, so every channel alias of that account is
// removed. false means the principal had no active alias on the channel.
func (s *Store) UnlinkImAccountForChannel(ctx context.Context, channelID int64, principalID int32) (bool, error) {
	if channelID <= 0 || principalID <= 0 {
		return false, common.Errorf(common.Invalid, "a channel and a principal are required")
	}
	var resourceID string
	err := s.GetDB().QueryRowContext(ctx, `
		SELECT a.resource_id
		FROM im_account_alias al
		JOIN im_account a ON a.id = al.account_id
		WHERE al.channel_id = $1 AND al.status = 1
		  AND a.status = 1 AND a.principal_id = $2
		ORDER BY al.id DESC LIMIT 1`, channelID, principalID).Scan(&resourceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, errors.Wrap(err, "failed to read the channel IM account")
	}
	account, err := s.UnlinkImAccount(ctx, &UnlinkImAccountInput{
		PrincipalID:       principalID,
		AccountResourceID: resourceID,
	})
	if err != nil {
		return false, err
	}
	return account != nil, nil
}

// RevokeImAccountsForPrincipalTx revokes every active account, alias and unused
// link code of a principal and cancels the owner p2p binding/outbound for every
// agent the principal owns. The caller owns the transaction; UpdateUser calls it
// in the same transaction as the soft delete, so Undelete cannot revive a link.
func RevokeImAccountsForPrincipalTx(ctx context.Context, tx *sql.Tx, principalID int32, now time.Time) error {
	if principalID <= 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_account_alias al
		SET status = 2, revoked_at = $2, updated_at = $2
		FROM im_account ac
		WHERE al.account_id = ac.id AND ac.principal_id = $1 AND al.status = 1`,
		principalID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the principal's IM aliases")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_account
		SET status = 2, revoked_at = $2, updated_at = $2
		WHERE principal_id = $1 AND status = 1`, principalID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the principal's IM accounts")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_link_code SET superseded_at = $2
		WHERE principal_id = $1 AND used_at IS NULL AND superseded_at IS NULL`,
		principalID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the principal's unused IM link codes")
	}
	channels, err := imOwnedChannelsForPrincipalTx(ctx, tx, principalID, nil)
	if err != nil {
		return err
	}
	return revokeQualityAgentOwnerP2PForChannelsTx(ctx, tx, channels, now)
}

// revokeImAliasesForChannelTx revokes every active alias of one channel while
// keeping the user-level accounts. Channel credential changes call it.
func revokeImAliasesForChannelTx(ctx context.Context, tx *sql.Tx, channelID int64, now time.Time) error {
	if channelID <= 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE im_account_alias
		SET status = 2, revoked_at = $2, updated_at = $2
		WHERE channel_id = $1 AND status = 1`, channelID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the channel's IM aliases")
	}
	return nil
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
	for _, channelID := range channelIDs {
		if err := revokeQualityAgentOwnerP2PForChannelTx(ctx, tx, channelID, now); err != nil {
			return err
		}
	}
	return nil
}

// recordImIdentityConflictTx upserts one runtime conflict. Migration conflicts
// are written by the one-time backfill with a non-empty legacy resource id; the
// runtime rows dedupe on kind/channel/accounts/reason and count occurrences.
func recordImIdentityConflictTx(
	ctx context.Context,
	tx *sql.Tx,
	channel *QualityAgentChannelMessage,
	kind storepb.ImIdentityConflictKind,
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
		INSERT INTO im_identity_conflict
			(kind, workspace_id, channel_id, channel_resource_id, principal_id,
			 alias_kind, alias_account_id, stable_account_id, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (kind, channel_id, alias_account_id, stable_account_id, reason)
			WHERE legacy_identity_resource_id = ''
		DO UPDATE SET
			occurrences = im_identity_conflict.occurrences + 1,
			last_seen_at = NOW()`,
		int16(kind), channel.WorkspaceID, channel.ID, channel.ResourceID, principal,
		aliasKind, aliasAccountID, stableAccountID, reason); err != nil {
		return errors.Wrap(err, "failed to record the IM identity conflict")
	}
	return nil
}
