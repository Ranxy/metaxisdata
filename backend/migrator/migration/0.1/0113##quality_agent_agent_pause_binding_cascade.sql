-- Agent pause suspends active group bindings; START resumes only the bindings the
-- pause suspended, leaving a binding the owner suspended manually suspended.
ALTER TABLE quality_agent_conversation_binding
    ADD COLUMN IF NOT EXISTS suspended_by_agent BOOLEAN NOT NULL DEFAULT FALSE;
COMMENT ON COLUMN quality_agent_conversation_binding.suspended_by_agent IS 'TRUE when an agent PAUSE suspended this binding; START resumes only these bindings';
