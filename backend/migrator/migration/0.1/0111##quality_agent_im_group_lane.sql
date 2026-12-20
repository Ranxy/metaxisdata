-- Group-lane support: one COLLAB session per agent handles every bound group,
-- so it has no single conversation to point at. The session keeps its own
-- transcript and reads rooms through the per-room cursor and thread
-- subscriptions instead. Also adds the retention cleanup indexes.
ALTER TABLE quality_agent_session
    DROP CONSTRAINT IF EXISTS quality_agent_session_role_check;
UPDATE quality_agent_session SET conversation_id = NULL WHERE role = 3;
ALTER TABLE quality_agent_session
    ADD CONSTRAINT quality_agent_session_role_check CHECK (
        (role = 1 AND target_guid = '' AND parent_session_id IS NULL AND conversation_id IS NOT NULL)
        OR (role = 2 AND target_guid <> '' AND parent_session_id IS NOT NULL AND subagent_name <> '')
        OR (role = 3 AND target_guid = '' AND parent_session_id IS NULL AND subagent_name = '' AND conversation_id IS NULL)
    );

DROP INDEX IF EXISTS idx_quality_agent_session_conversation;
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_session_lead_conversation
    ON quality_agent_session(conversation_id)
    WHERE archived_at IS NULL AND role = 1 AND conversation_id IS NOT NULL;

COMMENT ON COLUMN quality_agent_session.conversation_id IS 'Owner DM room of a LEAD session; NULL for a SUBAGENT or the agent-wide COLLAB session';

-- Retention sweeps delete terminal inbox/outbox rows by age; a partial index keeps
-- the sweep off the pending queue's hot path.
CREATE INDEX IF NOT EXISTS idx_quality_agent_channel_event_processed
    ON quality_agent_channel_event(status, processed_at)
    WHERE processed_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_quality_agent_outbound_message_terminal
    ON quality_agent_outbound_message(state, updated_at)
    WHERE state IN (3, 4, 5);
