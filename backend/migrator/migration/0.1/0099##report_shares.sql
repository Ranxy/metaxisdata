-- The members a report is shared with. The member strings are canonical
-- (users/{id} or groups/{email}) and match the IAM grant convention, so group
-- expansion uses the same membership source as authorization.
CREATE TABLE IF NOT EXISTS report_share (
    id BIGSERIAL PRIMARY KEY,
    report_id BIGINT NOT NULL REFERENCES report(id) ON DELETE CASCADE,
    member TEXT NOT NULL,
    -- USER or GROUP, derived at write time from the member prefix.
    member_type TEXT NOT NULL,
    created_by_principal_id INT4 REFERENCES principal(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (report_id, member)
);
CREATE INDEX IF NOT EXISTS idx_report_share_member ON report_share(member);
COMMENT ON TABLE report_share IS 'Users and groups a report is shared with; workspace visibility is report.workspace_visible';
COMMENT ON COLUMN report_share.member IS 'Canonical member string users/{id} or groups/{email}';
