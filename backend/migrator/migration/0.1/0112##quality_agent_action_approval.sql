-- Action approvals: a group member's publish request is frozen into a plan and
-- waits for the agent owner's decision. The independent executor applies the
-- frozen plan once, re-validating it and recording STALE/FAILED without
-- bypassing run/repair budgets. The table also links the request message and
-- the owner-visible decision, and its revision is the CAS token for decisions.
CREATE TABLE IF NOT EXISTS quality_agent_action_approval (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    conversation_id INT8 NOT NULL REFERENCES quality_agent_conversation(id) ON DELETE CASCADE,
    -- The request message id stays on the approval after room retention prunes the
    -- message, so it is provenance rather than a foreign key.
    request_room_message_id INT8,
    requester_principal_id INT4 REFERENCES principal(id) ON DELETE SET NULL,
    requester_name TEXT NOT NULL DEFAULT '',
    -- The owner the approval is addressed to; ownership transfer updates it.
    approver_principal_id INT4 REFERENCES principal(id) ON DELETE SET NULL,
    -- 1 RUN_CHECK, 2 REPAIR_CHECK, 3 CONTROL_CHECK, 4 ADOPT_PENDING_DRAFTS.
    action INT2 NOT NULL CHECK (action BETWEEN 1 AND 4),
    -- Stored as QualityAgentActionPlan (proto/store/store/agent_im.proto).
    plan JSONB NOT NULL DEFAULT '{}',
    plan_hash TEXT NOT NULL DEFAULT '',
    -- Dedupe identity: conversation, requester, action and frozen plan hash.
    dedupe_key TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '',
    risk TEXT NOT NULL DEFAULT '',
    -- 1 PENDING, 2 APPROVED, 3 EXECUTING, 4 EXECUTED, 5 FAILED, 6 STALE,
    -- 7 DENIED, 8 EXPIRED, 9 CANCELLED (QualityAgentActionApprovalStatus).
    status INT2 NOT NULL DEFAULT 1 CHECK (status BETWEEN 1 AND 9),
    -- Row revision for compare-and-set decisions and execution claims.
    revision INT4 NOT NULL DEFAULT 1,
    decided_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    decided_at TIMESTAMPTZ,
    execution_started_at TIMESTAMPTZ,
    executed_at TIMESTAMPTZ,
    -- Stored as QualityAgentActionExecutionResult (proto/store/store/agent_im.proto).
    execution_result JSONB NOT NULL DEFAULT '{}',
    error TEXT NOT NULL DEFAULT '',
    status_reason TEXT NOT NULL DEFAULT '',
    attempts INT2 NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_action_approval_resource
    ON quality_agent_action_approval(resource_id);
-- One active approval per frozen plan: a repeated publish call returns the
-- existing row while it is pending, approved or executing.
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_action_approval_dedupe
    ON quality_agent_action_approval(agent_id, dedupe_key)
    WHERE dedupe_key <> '' AND status IN (1, 2, 3);
CREATE INDEX IF NOT EXISTS idx_quality_agent_action_approval_agent_status
    ON quality_agent_action_approval(agent_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_agent_action_approval_conversation
    ON quality_agent_action_approval(conversation_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_agent_action_approval_expiry
    ON quality_agent_action_approval(status, expires_at)
    WHERE status = 1;
CREATE INDEX IF NOT EXISTS idx_quality_agent_action_approval_claim
    ON quality_agent_action_approval(status, updated_at)
    WHERE status IN (2, 3);
COMMENT ON TABLE quality_agent_action_approval IS 'Frozen publish plans waiting for or decided by a quality agent owner';
COMMENT ON COLUMN quality_agent_action_approval.action IS 'Stored as QualityAgentActionKind (proto/store/store/agent_im.proto); 1 RUN_CHECK, 2 REPAIR_CHECK, 3 CONTROL_CHECK, 4 ADOPT_PENDING_DRAFTS';
COMMENT ON COLUMN quality_agent_action_approval.plan IS 'Stored as QualityAgentActionPlan (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_action_approval.status IS 'Stored as QualityAgentActionApprovalStatus (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_action_approval.execution_result IS 'Stored as QualityAgentActionExecutionResult (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_action_approval.approver_principal_id IS 'The current owner the pending approval is addressed to; ownership transfer updates it';
COMMENT ON COLUMN quality_agent_action_approval.dedupe_key IS 'Conversation, requester, action and plan hash of the active request';
COMMENT ON COLUMN quality_agent_action_approval.revision IS 'Compare-and-set token for decisions and execution claims';
