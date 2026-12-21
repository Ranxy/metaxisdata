package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// TransferQualityAgentOwnership moves one agent to a new owner in a single
// transaction: the owner pointer, the agent's reports, the owner DM's p2p
// bindings and its pending outbound messages. The conversation and its history
// stay with the agent, so the new owner inherits it; the old owner's Feishu
// direct-message binding is revoked and the new owner links again.
func (s *Store) TransferQualityAgentOwnership(ctx context.Context, agentID int64, newOwnerID int32) (*QualityAgentMessage, error) {
	if agentID <= 0 || newOwnerID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent and a new owner are required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the ownership transfer transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var currentOwner sql.NullInt32
	if err := tx.QueryRowContext(ctx, `
		SELECT owner_principal_id FROM quality_agent WHERE id = $1 FOR UPDATE`, agentID).Scan(&currentOwner); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the quality agent does not exist")
		}
		return nil, errors.Wrap(err, "failed to lock the quality agent")
	}
	if currentOwner.Valid && currentOwner.Int32 == newOwnerID {
		// Idempotent handover: nothing moves, and the current owner's p2p binding
		// must not be revoked by a retry.
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit the ownership transfer")
		}
		return s.GetQualityAgentByID(ctx, agentID)
	}
	updated, err := scanQualityAgent(tx.QueryRowContext(ctx, `
		UPDATE quality_agent
		SET owner_principal_id = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING `+qualityAgentColumns, agentID, newOwnerID))
	if err != nil {
		return nil, errors.Wrap(err, "failed to update the quality agent owner")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE report
		SET owner_principal_id = $2
		WHERE agent_id = $1
			AND source IN ($3, $4)
			AND owner_principal_id IS DISTINCT FROM $2`,
		agentID, newOwnerID, ReportSourceAgent, ReportSourceSystem); err != nil {
		return nil, errors.Wrap(err, "failed to move the agent's reports to its new owner")
	}
	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding b
		SET status = 4, revoked_at = $2, updated_at = $2
		FROM quality_agent_conversation c
		WHERE b.conversation_id = c.id
			AND c.agent_id = $1
			AND c.kind = 1
			AND b.external_chat_type = 1
			AND b.status IN (1, 2, 3)`, agentID, now); err != nil {
		return nil, errors.Wrap(err, "failed to revoke the former owner's direct-message binding")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_outbound_message o
		SET state = 5, last_error = 'agent ownership transferred', updated_at = $2
		WHERE o.state IN (1, 2)
			AND o.conversation_id IN (
				SELECT id FROM quality_agent_conversation WHERE agent_id = $1 AND kind = 1
	)`, agentID, now); err != nil {
		return nil, errors.Wrap(err, "failed to cancel the former owner's pending messages")
	}
	// Pending action approvals remain addressable by the new owner: the approval
	// row carries the owner it is addressed to, and a decision re-checks the
	// current owner under lock as well.
	if err := updateQualityAgentActionApprovalApproverTx(ctx, tx, agentID, newOwnerID, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the ownership transfer")
	}
	s.bumpAuthorizationGeneration()
	return updated, nil
}
