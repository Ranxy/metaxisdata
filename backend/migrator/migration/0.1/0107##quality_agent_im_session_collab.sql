-- Give each quality agent its one Owner DM conversation, link the existing LEAD
-- sessions to it, and add the third session role (COLLAB) used by the group
-- collaboration lane. Existing LEAD/SUBAGENT behaviour is unchanged.

ALTER TABLE quality_agent_session
    ADD COLUMN IF NOT EXISTS conversation_id INT8 REFERENCES quality_agent_conversation(id) ON DELETE SET NULL;

-- Backfill one OWNER_DM room per agent. The workspace comes from the agent's
-- existing sessions when there is one, otherwise from the workspace setting.
INSERT INTO quality_agent_conversation (resource_id, workspace_id, agent_id, kind, title)
SELECT substr(md5('quality-agent-owner-dm:' || qa.id::text), 1, 16),
       COALESCE(
           (SELECT s.workspace_id FROM quality_agent_session s
             WHERE s.agent_id = qa.id AND s.role = 1
             ORDER BY s.id LIMIT 1),
           (SELECT value FROM setting WHERE name = 'WORKSPACE_ID'),
           ''
       ),
       qa.id,
       1,
       ''
FROM quality_agent qa
WHERE NOT EXISTS (
    SELECT 1 FROM quality_agent_conversation c
    WHERE c.agent_id = qa.id AND c.kind = 1 AND c.archived_at IS NULL
);

-- Every existing LEAD session (including archived ones) belongs to that room;
-- the partial unique index below only constrains active sessions.
UPDATE quality_agent_session s
SET conversation_id = c.id
FROM quality_agent_conversation c
WHERE s.role = 1
  AND s.conversation_id IS NULL
  AND c.agent_id = s.agent_id
  AND c.kind = 1
  AND c.archived_at IS NULL;

ALTER TABLE quality_agent_session
    DROP CONSTRAINT IF EXISTS quality_agent_session_role_check;
ALTER TABLE quality_agent_session
    ADD CONSTRAINT quality_agent_session_role_check CHECK (
        (role = 1 AND target_guid = '' AND parent_session_id IS NULL AND conversation_id IS NOT NULL)
        OR (role = 2 AND target_guid <> '' AND parent_session_id IS NOT NULL AND subagent_name <> '')
        OR (role = 3 AND target_guid = '' AND parent_session_id IS NULL AND subagent_name = '' AND conversation_id IS NOT NULL)
    );

CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_session_collab
    ON quality_agent_session(agent_id)
    WHERE archived_at IS NULL AND role = 3;
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_session_conversation
    ON quality_agent_session(conversation_id)
    WHERE archived_at IS NULL AND conversation_id IS NOT NULL;

COMMENT ON COLUMN quality_agent_session.role IS '1 LEAD, 2 SUBAGENT, 3 COLLAB group lane (QualityAgentSessionRole)';
COMMENT ON COLUMN quality_agent_session.conversation_id IS 'Room of a LEAD or COLLAB session; NULL for a SUBAGENT';
