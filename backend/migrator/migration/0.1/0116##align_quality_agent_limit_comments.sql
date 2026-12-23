-- Align schema metadata with the workspace monthly token limit: the per-agent
-- write budgets and triage admission budget are gone, so the case-action budget
-- index and the old comments no longer describe the runtime.
DROP INDEX IF EXISTS idx_quality_agent_case_action_budget;
COMMENT ON TABLE quality_agent_case_action IS 'Append-only ledger of the writes an agent made to checks: the audit supplement';
COMMENT ON COLUMN quality_agent_case_action.outcome IS '1 APPLIED; a refused write is a metric, not a ledger row';
COMMENT ON COLUMN quality_agent_session.manual_resume_at IS 'Set when a person resumed the session; the next wake bypasses the subagent wake guard once and clears it; the workspace token limit is never bypassed';
