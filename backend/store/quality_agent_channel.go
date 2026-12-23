package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// QualityAgentChannelMessage is one external chat application configured for
// quality agents. The app secret is never part of the message: a read path can
// only learn whether it is stored, and the adapter fetches it by row id.
type QualityAgentChannelMessage struct {
	ID              int64
	ResourceID      string
	WorkspaceID     string
	Provider        storepb.QualityAgentChannelProvider
	DisplayName     string
	AppID           string
	HasAppSecret    bool
	BotOpenID       string
	BotName         string
	TenantKey       string
	Status          storepb.QualityAgentChannelStatus
	LastEventAt     *time.Time
	LastError       string
	CreatedBy       *int32
	CreatedAt       time.Time
	UpdatedAt       time.Time
	AgentID         int64
	AgentResourceID string
	BoundBy         *int32
	BoundAt         *time.Time
}

const qualityAgentChannelColumns = `c.id, c.resource_id, c.workspace_id, c.provider,
	c.display_name, c.app_id, (c.app_secret_ciphertext <> '') AS has_secret,
	c.bot_open_id, c.bot_name, c.tenant_key, c.status, c.last_event_at, c.last_error,
	c.created_by, c.created_at, c.updated_at,
	COALESCE(a.id, 0), COALESCE(a.resource_id, ''), b.bound_by, b.bound_at`

const qualityAgentChannelFrom = `quality_agent_channel c
	LEFT JOIN quality_agent_channel_binding b ON b.channel_id = c.id AND b.status = 1
	LEFT JOIN quality_agent a ON a.id = b.agent_id`

func scanQualityAgentChannel(scanner rowScanner) (*QualityAgentChannelMessage, error) {
	var (
		message     QualityAgentChannelMessage
		provider    int16
		status      int16
		lastEventAt sql.NullTime
		createdBy   sql.NullInt32
		boundBy     sql.NullInt32
		boundAt     sql.NullTime
	)
	if err := scanner.Scan(
		&message.ID, &message.ResourceID, &message.WorkspaceID, &provider,
		&message.DisplayName, &message.AppID, &message.HasAppSecret,
		&message.BotOpenID, &message.BotName, &message.TenantKey, &status,
		&lastEventAt, &message.LastError, &createdBy, &message.CreatedAt,
		&message.UpdatedAt, &message.AgentID, &message.AgentResourceID,
		&boundBy, &boundAt,
	); err != nil {
		return nil, err
	}
	message.Provider = storepb.QualityAgentChannelProvider(provider)
	message.Status = storepb.QualityAgentChannelStatus(status)
	if lastEventAt.Valid {
		value := lastEventAt.Time
		message.LastEventAt = &value
	}
	if createdBy.Valid {
		value := createdBy.Int32
		message.CreatedBy = &value
	}
	if boundBy.Valid {
		value := boundBy.Int32
		message.BoundBy = &value
	}
	if boundAt.Valid {
		value := boundAt.Time
		message.BoundAt = &value
	}
	return &message, nil
}

// QualityAgentChannelSecretQuery reads the ciphertext together with the row
// identity the additional authenticated data binds it to.
const qualityAgentChannelSecretQuery = `
	SELECT resource_id, app_secret_ciphertext FROM quality_agent_channel WHERE id = $1`

// CreateQualityAgentChannelInput is the write shape of a new channel.
type CreateQualityAgentChannelInput struct {
	WorkspaceID string
	Provider    storepb.QualityAgentChannelProvider
	DisplayName string
	AppID       string
	AppSecret   string
	Status      storepb.QualityAgentChannelStatus
	CreatedBy   *int32
}

// CreateQualityAgentChannel inserts one channel and seals its app secret. A nil
// cipher refuses the write rather than storing a plaintext credential.
func (s *Store) CreateQualityAgentChannel(ctx context.Context, input *CreateQualityAgentChannelInput) (*QualityAgentChannelMessage, error) {
	if input == nil || input.WorkspaceID == "" || input.AppID == "" || input.AppSecret == "" {
		return nil, common.Errorf(common.Invalid, "a workspace, app id and app secret are required")
	}
	if input.Provider == storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED {
		input.Provider = storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU
	}
	if input.Status == storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_UNSPECIFIED {
		input.Status = storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_DISABLED
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the channel id")
	}
	encrypted, err := s.encryptQualityAgentChannelSecret(resourceID, input.AppSecret)
	if err != nil {
		return nil, err
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		INSERT INTO quality_agent_channel
			(resource_id, workspace_id, provider, display_name, app_id,
			 app_secret_ciphertext, status, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		resourceID, input.WorkspaceID, int16(input.Provider), input.DisplayName,
		input.AppID, encrypted, int16(input.Status), input.CreatedBy); err != nil {
		if isUniqueViolation(err) {
			return nil, common.Errorf(common.Conflict, "a channel with this app id already exists")
		}
		return nil, errors.Wrap(err, "failed to create the quality agent channel")
	}
	return s.GetQualityAgentChannelByResourceID(ctx, resourceID)
}

// ListQualityAgentChannels returns the workspace's channels, oldest first, with
// their active agent binding.
func (s *Store) ListQualityAgentChannels(ctx context.Context, workspaceID string) ([]*QualityAgentChannelMessage, error) {
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+qualityAgentChannelColumns+`
		FROM `+qualityAgentChannelFrom+`
		WHERE c.workspace_id = $1
		ORDER BY c.id`, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent channels")
	}
	defer rows.Close()
	var messages []*QualityAgentChannelMessage
	for rows.Next() {
		message, scanErr := scanQualityAgentChannel(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan a quality agent channel")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the quality agent channels")
	}
	return messages, nil
}

// GetQualityAgentChannelByResourceID reads one channel by its resource id; nil
// means no such channel.
func (s *Store) GetQualityAgentChannelByResourceID(ctx context.Context, resourceID string) (*QualityAgentChannelMessage, error) {
	if resourceID == "" {
		return nil, common.Errorf(common.Invalid, "a channel resource id is required")
	}
	message, err := scanQualityAgentChannel(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentChannelColumns+`
		FROM `+qualityAgentChannelFrom+`
		WHERE c.resource_id = $1`, resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the quality agent channel")
	}
	return message, nil
}

// GetQualityAgentChannelByID reads one channel by row id; nil means none.
func (s *Store) GetQualityAgentChannelByID(ctx context.Context, id int64) (*QualityAgentChannelMessage, error) {
	if id <= 0 {
		return nil, common.Errorf(common.Invalid, "a channel id is required")
	}
	message, err := scanQualityAgentChannel(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentChannelColumns+`
		FROM `+qualityAgentChannelFrom+`
		WHERE c.id = $1`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the quality agent channel")
	}
	return message, nil
}

// GetQualityAgentChannelSecret decrypts one channel's app secret. It is only
// called by the adapter and the test path, never by a read RPC.
func (s *Store) GetQualityAgentChannelSecret(ctx context.Context, channelID int64) (string, error) {
	if channelID <= 0 {
		return "", common.Errorf(common.Invalid, "a channel id is required")
	}
	var (
		resourceID string
		encrypted  string
	)
	if err := s.GetDB().QueryRowContext(ctx, qualityAgentChannelSecretQuery, channelID).Scan(&resourceID, &encrypted); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", common.Errorf(common.NotFound, "the quality agent channel no longer exists")
		}
		return "", errors.Wrap(err, "failed to read the quality agent channel secret")
	}
	if encrypted == "" {
		return "", common.Errorf(common.Invalid, "the channel has no app secret")
	}
	cipher, err := s.credentialCipher()
	if err != nil {
		return "", err
	}
	plaintext, err := cipher.DecryptWithAAD(encrypted, qualityAgentChannelSecretAAD(resourceID))
	if err != nil {
		return "", errors.Wrap(err, "failed to decrypt the quality agent channel secret")
	}
	return plaintext, nil
}

// UpdateQualityAgentChannelInput is a masked channel update. A nil field keeps
// the stored value; ClearBotIdentity wipes the discovered bot identity after a
// credential change.
type UpdateQualityAgentChannelInput struct {
	ResourceID       string
	DisplayName      *string
	AppID            *string
	AppSecret        *string
	Status           *storepb.QualityAgentChannelStatus
	ClearBotIdentity bool
}

// UpdateQualityAgentChannel applies one channel update. Changing the app id
// without a new secret is refused: the old secret belongs to the old app.
func (s *Store) UpdateQualityAgentChannel(ctx context.Context, input *UpdateQualityAgentChannelInput) (*QualityAgentChannelMessage, error) {
	if input == nil || input.ResourceID == "" {
		return nil, common.Errorf(common.Invalid, "a channel resource id is required")
	}
	current, err := s.GetQualityAgentChannelByResourceID(ctx, input.ResourceID)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, nil
	}
	appIDChanged := input.AppID != nil && *input.AppID != current.AppID
	if appIDChanged && (input.AppSecret == nil || *input.AppSecret == "") {
		return nil, common.Errorf(common.Invalid, "changing the app id requires a new app secret")
	}
	appID := current.AppID
	if input.AppID != nil {
		appID = *input.AppID
	}
	displayName := current.DisplayName
	if input.DisplayName != nil {
		displayName = *input.DisplayName
	}
	status := current.Status
	if input.Status != nil {
		status = *input.Status
	}
	encrypted := ""
	if input.AppSecret != nil && *input.AppSecret != "" {
		encrypted, err = s.encryptQualityAgentChannelSecret(input.ResourceID, *input.AppSecret)
		if err != nil {
			return nil, err
		}
	}
	clearBot := input.ClearBotIdentity || appIDChanged || encrypted != ""
	clearAliases := appIDChanged || encrypted != ""
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the channel update transaction")
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_channel
		SET display_name = $2,
		    app_id = $3,
		    app_secret_ciphertext = CASE WHEN $4 = '' THEN app_secret_ciphertext ELSE $4 END,
		    status = $5,
		    bot_open_id = CASE WHEN $6 THEN '' ELSE bot_open_id END,
		    bot_name = CASE WHEN $6 THEN '' ELSE bot_name END,
		    tenant_key = CASE WHEN $6 THEN '' ELSE tenant_key END,
		    last_error = CASE WHEN $6 THEN '' ELSE last_error END,
		    updated_at = NOW()
		WHERE resource_id = $1`,
		input.ResourceID, displayName, appID, encrypted, int16(status), clearBot); err != nil {
		if isUniqueViolation(err) {
			return nil, common.Errorf(common.Conflict, "a channel with this app id already exists")
		}
		return nil, errors.Wrap(err, "failed to update the quality agent channel")
	}
	// A credential change starts a new application identity. Old open_ids are
	// from the previous app (or tenant) and must not resolve until the new app
	// observes them; the user-level accounts survive for other channels.
	if clearAliases {
		now := time.Now().UTC()
		if err := revokeImAliasesForChannelTx(ctx, tx, current.ID, now); err != nil {
			return nil, err
		}
		// The old app's owner direct-message binding names an external chat and
		// tenant that the new app cannot deliver to. Revoke it (and its pending
		// owner outbound) with the old aliases so re-enabling cannot mirror into
		// a stale chat.
		if err := revokeQualityAgentOwnerP2PForChannelTx(ctx, tx, current.ID, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the channel update")
	}
	return s.GetQualityAgentChannelByResourceID(ctx, input.ResourceID)
}

// SetQualityAgentChannelBotIdentity records what a successful credential test
// discovered. BotInfo carries no tenant_key, so the issuer is deliberately not
// written here: only the first authenticated event freezes it.
func (s *Store) SetQualityAgentChannelBotIdentity(ctx context.Context, resourceID, botOpenID, botName string) error {
	if resourceID == "" {
		return common.Errorf(common.Invalid, "a channel resource id is required")
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_channel
		SET bot_open_id = $2, bot_name = $3,
		    last_error = '', updated_at = NOW()
		WHERE resource_id = $1`, resourceID, botOpenID, botName); err != nil {
		return errors.Wrap(err, "failed to record the channel bot identity")
	}
	return nil
}

// SetQualityAgentChannelError records the last channel-level failure without
// changing the credential or bot identity. It deliberately leaves updated_at
// alone: the runner restarts a connection when a channel's configuration
// changes, and clearing a recovered connection's error must not look like a
// configuration edit.
func (s *Store) SetQualityAgentChannelError(ctx context.Context, channelID int64, message string) error {
	if channelID <= 0 {
		return nil
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_channel SET last_error = $2
		WHERE id = $1`, channelID, truncateStoreText(message, 1024)); err != nil {
		return errors.Wrap(err, "failed to record the channel error")
	}
	return nil
}

// TouchQualityAgentChannelEvent advances the channel's last_event_at.
func (s *Store) TouchQualityAgentChannelEvent(ctx context.Context, channelID int64, at time.Time) error {
	if channelID <= 0 {
		return nil
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_channel
		SET last_event_at = GREATEST(COALESCE(last_event_at, $2), $2)
		WHERE id = $1`, channelID, at.UTC()); err != nil {
		return errors.Wrap(err, "failed to record the channel event time")
	}
	return nil
}

// BindQualityAgentChannel binds a channel to an agent in V1's one-to-one shape.
// Binding the same pair twice is a no-op; a different active pairing is a
// conflict, never an implicit unbind.
func (s *Store) BindQualityAgentChannel(ctx context.Context, channelID, agentID int64, boundBy *int32) error {
	if channelID <= 0 || agentID <= 0 {
		return common.Errorf(common.Invalid, "a channel and an agent are required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin the channel bind transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var existingAgent sql.NullInt64
	if err := tx.QueryRowContext(ctx, `
		SELECT agent_id FROM quality_agent_channel_binding
		WHERE channel_id = $1 AND status = 1 FOR UPDATE`, channelID).Scan(&existingAgent); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return errors.Wrap(err, "failed to read the channel binding")
	}
	if existingAgent.Valid {
		if existingAgent.Int64 == agentID {
			if err := tx.Commit(); err != nil {
				return errors.Wrap(err, "failed to commit the channel bind")
			}
			return nil
		}
		return common.Errorf(common.Conflict, "the channel is already bound to another agent")
	}
	var boundChannel sql.NullInt64
	if err := tx.QueryRowContext(ctx, `
		SELECT channel_id FROM quality_agent_channel_binding
		WHERE agent_id = $1 AND status = 1 FOR UPDATE`, agentID).Scan(&boundChannel); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return errors.Wrap(err, "failed to read the agent binding")
	}
	if boundChannel.Valid {
		return common.Errorf(common.Conflict, "the agent is already bound to another channel")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO quality_agent_channel_binding (channel_id, agent_id, status, bound_by)
		VALUES ($1, $2, 1, $3)`, channelID, agentID, boundBy); err != nil {
		if isUniqueViolation(err) {
			return common.Errorf(common.Conflict, "the channel or agent is already bound")
		}
		return errors.Wrap(err, "failed to bind the channel")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_channel SET updated_at = NOW() WHERE id = $1`, channelID); err != nil {
		return errors.Wrap(err, "failed to touch the bound channel")
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "failed to commit the channel bind")
	}
	return nil
}

// UnbindQualityAgentChannel revokes the channel's active agent binding, every
// live conversation binding and every pending outbound message in one
// transaction. Identities stay linked; the next bind reuses them.
func (s *Store) UnbindQualityAgentChannel(ctx context.Context, channelID int64) error {
	if channelID <= 0 {
		return common.Errorf(common.Invalid, "a channel id is required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin the channel unbind transaction")
	}
	defer func() { _ = tx.Rollback() }()
	// Lock the channel row before its bindings, matching DeleteQualityAgentChannel
	// so a concurrent unbind and delete cannot deadlock on opposite lock order.
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_channel SET updated_at = NOW() WHERE id = $1`, channelID); err != nil {
		return errors.Wrap(err, "failed to lock the unbound channel")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_channel_binding
		SET status = 2, revoked_at = NOW(), updated_at = NOW()
		WHERE channel_id = $1 AND status = 1`, channelID); err != nil {
		return errors.Wrap(err, "failed to revoke the channel binding")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding
		SET status = 4, revoked_at = NOW(), updated_at = NOW()
		WHERE channel_id = $1 AND status IN (1, 2, 3)`, channelID); err != nil {
		return errors.Wrap(err, "failed to revoke the channel's conversation bindings")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_outbound_message
		SET state = 5, last_error = 'channel unbound', updated_at = NOW()
		WHERE channel_id = $1 AND state IN (1, 2)`, channelID); err != nil {
		return errors.Wrap(err, "failed to cancel the channel's outbound messages")
	}
	if err := cancelQualityAgentActionApprovalsForChannelTx(ctx, tx, channelID, "channel unbound", time.Now().UTC()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation
		SET archived_at = COALESCE(archived_at, NOW()), updated_at = NOW()
		WHERE kind = 2
			AND id IN (SELECT conversation_id FROM quality_agent_conversation_binding WHERE channel_id = $1)`, channelID); err != nil {
		return errors.Wrap(err, "failed to archive the unbound channel's group rooms")
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM quality_agent_thread_participant
		WHERE conversation_id IN (SELECT conversation_id FROM quality_agent_conversation_binding WHERE channel_id = $1)`, channelID); err != nil {
		return errors.Wrap(err, "failed to drop the unbound channel's thread subscriptions")
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "failed to commit the channel unbind")
	}
	return nil
}

// DeleteQualityAgentChannel removes a channel and everything keyed to it. The
// conversation rows themselves are kept for audit.
func (s *Store) DeleteQualityAgentChannel(ctx context.Context, resourceID string) error {
	if resourceID == "" {
		return common.Errorf(common.Invalid, "a channel resource id is required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin the channel deletion transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var channelID int64
	if err := tx.QueryRowContext(ctx, `
		SELECT id FROM quality_agent_channel WHERE resource_id = $1 FOR UPDATE`, resourceID).Scan(&channelID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return common.Errorf(common.NotFound, "the quality agent channel does not exist")
		}
		return errors.Wrap(err, "failed to lock the quality agent channel")
	}
	// Lock the channel's bindings before the cancel sweep: a concurrent request
	// holds the binding FOR SHARE while it inserts an approval, so this order
	// either waits for that request or makes it observe the revoked binding,
	// rather than inserting an approval after the sweep has passed.
	if err := func() error {
		bindingRows, queryErr := tx.QueryContext(ctx, `
			SELECT id FROM quality_agent_conversation_binding WHERE channel_id = $1 ORDER BY id FOR UPDATE`, channelID)
		if queryErr != nil {
			return errors.Wrap(queryErr, "failed to lock the deleted channel's bindings")
		}
		defer func() { _ = bindingRows.Close() }()
		for bindingRows.Next() {
			var bindingID int64
			if scanErr := bindingRows.Scan(&bindingID); scanErr != nil {
				return errors.Wrap(scanErr, "failed to read the deleted channel's bindings")
			}
		}
		return errors.Wrap(bindingRows.Err(), "failed to iterate the deleted channel's bindings")
	}(); err != nil {
		return err
	}
	if err := cancelQualityAgentActionApprovalsForChannelTx(ctx, tx, channelID, "channel deleted", time.Now().UTC()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation
		SET archived_at = COALESCE(archived_at, NOW()), updated_at = NOW()
		WHERE kind = 2
			AND id IN (SELECT conversation_id FROM quality_agent_conversation_binding WHERE channel_id = $1)`, channelID); err != nil {
		return errors.Wrap(err, "failed to archive the deleted channel's group rooms")
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM quality_agent_thread_participant
		WHERE conversation_id IN (SELECT conversation_id FROM quality_agent_conversation_binding WHERE channel_id = $1)`, channelID); err != nil {
		return errors.Wrap(err, "failed to drop the deleted channel's thread subscriptions")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_outbound_message
		SET state = 5, last_error = 'channel deleted', updated_at = NOW()
		WHERE channel_id = $1 AND state IN (1, 2)`, channelID); err != nil {
		return errors.Wrap(err, "failed to cancel the deleted channel's outbound messages")
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM quality_agent_channel WHERE id = $1`, channelID)
	if err != nil {
		return errors.Wrap(err, "failed to delete the quality agent channel")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "failed to count the deleted channel")
	}
	if affected == 0 {
		return common.Errorf(common.NotFound, "the quality agent channel does not exist")
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "failed to commit the channel deletion")
	}
	return nil
}

// encryption helpers -------------------------------------------------------

func qualityAgentChannelSecretAAD(resourceID string) string {
	return "qualityAgentChannel/" + resourceID + "/appSecret"
}

func (s *Store) encryptQualityAgentChannelSecret(resourceID, secret string) (string, error) {
	if secret == "" {
		return "", common.Errorf(common.Invalid, "an app secret is required")
	}
	cipher, err := s.credentialCipher()
	if err != nil {
		return "", err
	}
	encrypted, err := cipher.EncryptWithAAD(secret, qualityAgentChannelSecretAAD(resourceID))
	if err != nil {
		return "", errors.Wrap(err, "failed to encrypt the quality agent channel secret")
	}
	return encrypted, nil
}

// truncateStoreText bounds an externally supplied error before it is stored.
func truncateStoreText(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	return value[:limit]
}
