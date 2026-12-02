-- Anchored comments on a report. A comment is one thread root or one reply; the
-- anchor is typed (format-specific kind plus a selector JSONB) and the row also
-- snapshots the report content hash so a future versioned report can say which
-- revision a comment was written against.
CREATE TABLE IF NOT EXISTS report_comment (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: workspaces/{workspace}/reports/{report}/comments/{id}.
    resource_id TEXT COLLATE "C" NOT NULL,
    report_id BIGINT NOT NULL REFERENCES report(id) ON DELETE CASCADE,
    -- NULL for a thread root; replies point at their root (v1 allows two levels).
    parent_id BIGINT REFERENCES report_comment(id) ON DELETE CASCADE,
    author_principal_id INT4 NOT NULL REFERENCES principal(id),
    body TEXT NOT NULL,
    -- The format-specific anchor kind ("markdown", "html"); empty on a reply,
    -- which inherits its thread's anchor instead of carrying its own.
    anchor_kind TEXT NOT NULL DEFAULT '',
    -- protojson of metaxisdata.store.ReportAnchor: the format-specific coordinates.
    anchor_selector JSONB NOT NULL DEFAULT '{}',
    -- The normalized selected text, bounded by the API.
    quoted_text TEXT NOT NULL DEFAULT '',
    -- SHA-256 of the report content the comment targets; content is immutable in
    -- v1, so this matches the report row.
    content_sha256 BYTEA NOT NULL,
    resolved_at TIMESTAMPTZ,
    resolved_by_principal_id INT4 REFERENCES principal(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_comment_resource ON report_comment(resource_id);
CREATE INDEX IF NOT EXISTS idx_report_comment_report_created ON report_comment(report_id, created_at);
CREATE INDEX IF NOT EXISTS idx_report_comment_parent ON report_comment(parent_id) WHERE parent_id IS NOT NULL;
COMMENT ON TABLE report_comment IS 'Anchored comments and replies on a report; the body is never copied to the audit ledger';
COMMENT ON COLUMN report_comment.anchor_selector IS 'protojson of metaxisdata.store.ReportAnchor';
COMMENT ON COLUMN report_comment.quoted_text IS 'The normalized selected text the comment points at';
COMMENT ON COLUMN report_comment.content_sha256 IS 'SHA-256 of the report content the comment was written against';
