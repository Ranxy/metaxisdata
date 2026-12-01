-- The anonymous public link of a report. Only the SHA-256 digest of the token is
-- stored: the plaintext is shown to the owner once and can never be recovered, so
-- a database read cannot mint a working link. Rotating a link inserts a new row
-- and revokes the previous one; the history stays for the audit trail.
CREATE TABLE IF NOT EXISTS report_share_link (
    id BIGSERIAL PRIMARY KEY,
    report_id BIGINT NOT NULL REFERENCES report(id) ON DELETE CASCADE,
    -- SHA-256 of the token bytes, never the token itself.
    token_hash BYTEA NOT NULL,
    -- A short display/audit fingerprint; deliberately not a token prefix.
    token_fingerprint TEXT NOT NULL,
    created_by_principal_id INT4 REFERENCES principal(id),
    -- NULL means the link does not expire.
    expires_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_share_link_token ON report_share_link(token_hash);
CREATE INDEX IF NOT EXISTS idx_report_share_link_report ON report_share_link(report_id);
COMMENT ON TABLE report_share_link IS 'Anonymous public links to a report; only the token digest and a fingerprint are stored';
COMMENT ON COLUMN report_share_link.token_hash IS 'SHA-256 of the token bytes; the plaintext token is returned once at creation and never stored';
COMMENT ON COLUMN report_share_link.token_fingerprint IS 'A short display/audit fingerprint, not a token prefix';
COMMENT ON COLUMN report_share_link.expires_at IS 'NULL means the link does not expire';
