-- One durable file an agent uploaded out of its sandbox workspace. The row is the
-- metadata and lifecycle record; the bytes live behind the filestore interface
-- (file_blob for the PostgreSQL backend) and are addressed by blob_store + blob_key.
-- A row is downloadable only after ready_at is set, and only while an
-- owner-visible message attaches it.
CREATE TABLE IF NOT EXISTS quality_agent_file (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: workspaces/{workspace}/qualityAgentFiles/{resource_id}.
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    -- The lead session that uploaded it; an upload can be attached only inside it.
    session_id INT8 NOT NULL REFERENCES quality_agent_session(id) ON DELETE CASCADE,
    -- The name a person sees. Sanitized at upload: basename only, no control
    -- characters or path separators, at most 120 runes.
    display_name TEXT NOT NULL,
    content_type TEXT NOT NULL DEFAULT '',
    size_bytes INT8 NOT NULL DEFAULT 0,
    -- SHA-256 of the stored bytes; part of the upload idempotency key.
    sha256 BYTEA NOT NULL DEFAULT '',
    -- Which filestore backend holds the bytes: 'pg' (file_blob) today; an S3
    -- backend adds a second name without reshaping this table.
    blob_store TEXT COLLATE "C" NOT NULL DEFAULT 'pg',
    blob_key TEXT COLLATE "C" NOT NULL,
    -- The upload tool's retry key; see D10. Empty for a row written by a future
    -- non-tool path.
    idempotency_key TEXT NOT NULL DEFAULT '',
    -- NULL until the bytes are durably stored. A PENDING row is never downloadable
    -- and is reclaimed by the maintenance pass.
    ready_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_file_resource
    ON quality_agent_file(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_file_blob
    ON quality_agent_file(blob_store, blob_key);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_file_idempotent
    ON quality_agent_file(session_id, idempotency_key) WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS idx_quality_agent_file_agent_created
    ON quality_agent_file(agent_id, created_at);
-- The FK cascade on agent/session delete probes this column; without the index a
-- session deletion scans every file row.
CREATE INDEX IF NOT EXISTS idx_quality_agent_file_session
    ON quality_agent_file(session_id);
-- The reclaimer reads both windows by age: PENDING rows and unreferenced READY rows.
CREATE INDEX IF NOT EXISTS idx_quality_agent_file_created
    ON quality_agent_file(created_at);
COMMENT ON TABLE quality_agent_file IS 'One uploaded file of a quality agent conversation; metadata and lifecycle, bytes behind filestore';
COMMENT ON COLUMN quality_agent_file.blob_store IS 'Filestore backend name; pg in this release';
COMMENT ON COLUMN quality_agent_file.ready_at IS 'NULL while the blob is not durably stored; a PENDING row is not downloadable';

-- The bytes of one stored file, keyed by an opaque string. This is the PostgreSQL
-- backend of filestore.Store; a deployment using another backend writes no rows.
CREATE TABLE IF NOT EXISTS file_blob (
    key TEXT COLLATE "C" PRIMARY KEY,
    data BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
COMMENT ON TABLE file_blob IS 'File bytes for the PostgreSQL filestore backend; addressed by quality_agent_file.blob_key';

-- The files one transcript message carries. A join table rather than a JSONB list
-- so "is this file referenced?" is an index lookup for the reclaimer and a file
-- cannot be deleted while a message shows it.
CREATE TABLE IF NOT EXISTS quality_agent_message_attachment (
    message_id INT8 NOT NULL REFERENCES quality_agent_message(id) ON DELETE CASCADE,
    file_id INT8 NOT NULL REFERENCES quality_agent_file(id) ON DELETE CASCADE,
    -- Rendering order as the model supplied it.
    ordinal INT4 NOT NULL,
    PRIMARY KEY (message_id, ordinal),
    UNIQUE (message_id, file_id)
);
CREATE INDEX IF NOT EXISTS idx_quality_agent_message_attachment_file
    ON quality_agent_message_attachment(file_id);
COMMENT ON TABLE quality_agent_message_attachment IS 'Files a transcript message delivers; only ASSISTANT/OWNER rows carry rows here';
