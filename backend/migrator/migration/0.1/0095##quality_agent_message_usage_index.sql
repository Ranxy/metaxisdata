-- The agent usage read pre-aggregates one agent's transcript per session-day and can
-- then answer from an index-only scan: tokens and origin are the only heap columns it
-- reads. This replaces idx_quality_agent_message_session_activity, whose key order is
-- the same (the DESC modifier is irrelevant for range scans and MAX(created_at)).
--
-- The index is not built CONCURRENTLY because the migrator runs a whole migration file
-- in one transaction; a single-replica deployment tolerates the brief write lock at
-- startup.
DROP INDEX IF EXISTS idx_quality_agent_message_session_activity;
CREATE INDEX IF NOT EXISTS idx_quality_agent_message_session_created
    ON quality_agent_message(session_id, created_at) INCLUDE (tokens, origin);
