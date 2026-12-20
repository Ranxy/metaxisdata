package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// suspendQualityAgentGroupBindingsTx pauses every active group binding for one
// agent. The bindings keep their policy and room history; START resumes only the
// bindings this pause suspended, leaving an owner's manual suspension alone.
func suspendQualityAgentGroupBindingsTx(ctx context.Context, tx *sql.Tx, agentID int64, now time.Time) error {
	now = now.UTC()
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding b
		SET status = $2, suspended_by_agent = TRUE, updated_at = $3
		FROM quality_agent_conversation c
		WHERE b.conversation_id = c.id
			AND c.agent_id = $1
			AND b.external_chat_type = 2
			AND b.status = $4`,
		agentID,
		int16(storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED),
		now,
		int16(storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE)); err != nil {
		return errors.Wrap(err, "failed to suspend the agent's group bindings")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_outbound_message o
		SET state = $2, last_error = 'agent paused', updated_at = $3
		WHERE o.state IN (1, 2)
			AND o.conversation_id IN (
				SELECT id FROM quality_agent_conversation WHERE agent_id = $1 AND kind = 2
			)`, agentID, int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_CANCELLED), now); err != nil {
		return errors.Wrap(err, "failed to cancel the paused agent's group deliveries")
	}
	return nil
}

// resumeQualityAgentGroupBindingsTx resumes exactly the bindings an agent pause
// suspended, once the agent is active again and the channel is enabled.
func resumeQualityAgentGroupBindingsTx(ctx context.Context, tx *sql.Tx, agentID int64, now time.Time) error {
	now = now.UTC()
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding b
		SET status = $2, suspended_by_agent = FALSE, expires_at = NULL, revoked_at = NULL, updated_at = $3
		FROM quality_agent_conversation c
		WHERE b.conversation_id = c.id
			AND c.agent_id = $1
			AND b.external_chat_type = 2
			AND b.status = $4
			AND b.suspended_by_agent = TRUE
			AND EXISTS (
				SELECT 1 FROM quality_agent_channel ch
				WHERE ch.id = b.channel_id AND ch.status = $5
			)`,
		agentID,
		int16(storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE),
		now,
		int16(storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED),
		int16(storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED)); err != nil {
		return errors.Wrap(err, "failed to resume the agent's group bindings")
	}
	return nil
}

// revokeQualityAgentConversationsOnDisableTx ends every live conversation
// binding for an agent, archives its group rooms, drops their thread
// subscriptions and cancels pending deliveries and action approvals. Group
// history stays in the archived rooms for the retention window.
func revokeQualityAgentConversationsOnDisableTx(ctx context.Context, tx *sql.Tx, agentID int64, now time.Time) error {
	now = now.UTC()
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding b
		SET status = $2, revoked_at = $3, expires_at = NULL, suspended_by_agent = FALSE, updated_at = $3
		FROM quality_agent_conversation c
		WHERE b.conversation_id = c.id
			AND c.agent_id = $1
			AND b.status IN (1, 2, 3)`,
		agentID,
		int16(storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED),
		now); err != nil {
		return errors.Wrap(err, "failed to revoke the disabled agent's conversation bindings")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation
		SET archived_at = COALESCE(archived_at, $2), updated_at = $2
		WHERE agent_id = $1 AND kind = 2`, agentID, now); err != nil {
		return errors.Wrap(err, "failed to archive the disabled agent's group rooms")
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM quality_agent_thread_participant p
		USING quality_agent_conversation c
		WHERE p.conversation_id = c.id AND c.agent_id = $1`, agentID); err != nil {
		return errors.Wrap(err, "failed to drop the disabled agent's thread subscriptions")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_outbound_message o
		SET state = $2, last_error = 'agent disabled', updated_at = $3
		WHERE o.state IN (1, 2)
			AND o.conversation_id IN (
				SELECT id FROM quality_agent_conversation WHERE agent_id = $1
			)`, agentID, int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_CANCELLED), now); err != nil {
		return errors.Wrap(err, "failed to cancel the disabled agent's pending deliveries")
	}
	if err := cancelQualityAgentActionApprovalsForAgentTx(ctx, tx, agentID, "agent disabled", now); err != nil {
		return err
	}
	return nil
}
