-- The workspace keeps one monthly token limit plus fixed runtime guards. The
-- per-agent budget fields, including the two legacy session-admission columns,
-- were removed from the API and runtime.
ALTER TABLE quality_agent
    DROP COLUMN IF EXISTS conversation_messages_per_hour,
    DROP COLUMN IF EXISTS tokens_per_hour,
    DROP COLUMN IF EXISTS wakes_per_hour,
    DROP COLUMN IF EXISTS max_concurrent_sessions,
    DROP COLUMN IF EXISTS max_new_sessions_per_hour,
    DROP COLUMN IF EXISTS max_active_sessions,
    DROP COLUMN IF EXISTS max_triage_sessions,
    DROP COLUMN IF EXISTS max_new_triage_sessions_per_hour,
    DROP COLUMN IF EXISTS repair_max_per_day,
    DROP COLUMN IF EXISTS run_max_per_rule_per_day;
