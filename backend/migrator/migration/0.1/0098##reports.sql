-- Durable reports an agent publishes to its owner. The row is metadata only; the
-- bytes live behind filestore exactly like quality_agent_file, so a later object
-- storage backend moves them without changing this table.
CREATE TABLE IF NOT EXISTS report (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: workspaces/{workspace}/reports/{resource_id}.
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    -- The owner the report was published for. A principal is soft-deleted, so the
    -- row is never cascaded; an ownerless report is manageable by an administrator.
    owner_principal_id INT4 REFERENCES principal(id),
    -- The writer: the agent's service account, or the system for a rendered report.
    created_by_principal_id INT4 REFERENCES principal(id),
    -- The agent that published it; NULL for a system/user report.
    agent_id INT4 REFERENCES quality_agent(id) ON DELETE SET NULL,
    -- The owner conversation it was published from; NULL for a system report.
    session_id INT8 REFERENCES quality_agent_session(id) ON DELETE SET NULL,
    -- AGENT | SYSTEM | USER, validated by the store.
    source TEXT NOT NULL,
    title TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    content_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL,
    -- SHA-256 of the stored bytes (hex-encoded text is the API projection).
    sha256 BYTEA NOT NULL,
    blob_store TEXT NOT NULL,
    blob_key TEXT NOT NULL,
    period_start TIMESTAMPTZ,
    period_end TIMESTAMPTZ,
    -- TRUE makes the report visible to every signed-in workspace member.
    workspace_visible BOOLEAN NOT NULL DEFAULT FALSE,
    -- FALSE closes new annotations but keeps the existing conversation.
    comments_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    -- NULL while the bytes are not durably stored; a PENDING report is unreadable.
    ready_at TIMESTAMPTZ,
    -- Set for an agent publish so a retried wake converges on the same report.
    idempotency_key TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_resource ON report(resource_id);
-- One physical blob belongs to one report; the key space is shared with
-- quality_agent_file, so a report must not reuse a file's key.
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_blob ON report(blob_store, blob_key);
-- An agent publish is idempotent per session: wake is a per-session counter, so
-- the session is part of the key.
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_session_idempotency
    ON report(session_id, idempotency_key) WHERE idempotency_key <> '';
-- A SYSTEM/USER report has no session; its idempotency key is workspace-scoped.
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_workspace_idempotency
    ON report(workspace_id, idempotency_key)
    WHERE source <> 'AGENT' AND idempotency_key <> '';
CREATE INDEX IF NOT EXISTS idx_report_owner_created ON report(owner_principal_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_report_agent_created ON report(agent_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_report_workspace_visible
    ON report(workspace_id, created_at DESC) WHERE workspace_visible AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_report_deleted ON report(deleted_at) WHERE deleted_at IS NOT NULL;
COMMENT ON TABLE report IS 'One durable report an agent published; bytes live behind filestore';
COMMENT ON COLUMN report.sha256 IS 'SHA-256 of the stored bytes';
COMMENT ON COLUMN report.ready_at IS 'NULL while the blob is not durably stored; a PENDING report is unreadable';
COMMENT ON COLUMN report.idempotency_key IS 'Per-session key for an agent publish; workspace-scoped for SYSTEM/USER';

-- The reports one transcript message delivers. A join table rather than JSONB so
-- the message read is one query and a report deletion is a cascade.
CREATE TABLE IF NOT EXISTS quality_agent_message_report (
    message_id BIGINT NOT NULL REFERENCES quality_agent_message(id) ON DELETE CASCADE,
    report_id BIGINT NOT NULL REFERENCES report(id) ON DELETE CASCADE,
    -- Rendering order as the model supplied it.
    ordinal INT2 NOT NULL,
    PRIMARY KEY (message_id, ordinal),
    UNIQUE (message_id, report_id)
);
CREATE INDEX IF NOT EXISTS idx_quality_agent_message_report_report
    ON quality_agent_message_report(report_id);
COMMENT ON TABLE quality_agent_message_report IS 'Reports a transcript message delivers; only owner-visible assistant rows carry rows here';

-- The patrol report row points at its durable artifact; legacy rows keep only
-- body_markdown and the frontend renders the old dialog for them.
ALTER TABLE quality_agent_report
    ADD COLUMN IF NOT EXISTS report_id BIGINT REFERENCES report(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_quality_agent_report_report ON quality_agent_report(report_id);
COMMENT ON COLUMN quality_agent_report.report_id IS 'Durable report artifact; NULL for a legacy row that only carries body_markdown';
