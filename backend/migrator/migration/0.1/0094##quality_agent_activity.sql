-- The runtime activity snapshot the agent home reads: the phase of the current wake,
-- its tool detail and model turn, and the last heartbeat. Observability only; no
-- decision, budget or compare-and-set reads it. STALE is derived by the API and has
-- no stored value.
ALTER TABLE quality_agent_session
    ADD COLUMN IF NOT EXISTS activity_state INT2 NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS activity_detail TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS activity_turn INT4 NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS activity_at TIMESTAMPTZ;
COMMENT ON COLUMN quality_agent_session.activity_state IS 'Stored as QualityAgentActivityState (proto/store/store/data_quality.proto); 1 IDLE, 2 STARTING, 3 THINKING, 4 ACTING, 5 REVIEWING';
COMMENT ON COLUMN quality_agent_session.activity_detail IS 'The tool names of the current wake''s batch; empty otherwise';
COMMENT ON COLUMN quality_agent_session.activity_turn IS 'The model turn the activity belongs to; 0 outside a model call';
COMMENT ON COLUMN quality_agent_session.activity_at IS 'The last activity heartbeat; preserved when the session goes idle so it doubles as the last active time';

-- The agent home's background digest: counting leased target sessions must not visit
-- every discovered target of the agent.
CREATE INDEX IF NOT EXISTS idx_quality_agent_session_active
    ON quality_agent_session(agent_id)
    WHERE archived_at IS NULL AND role = 2 AND lease_until IS NOT NULL;
