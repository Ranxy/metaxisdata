-- Report list and reclaimer indexes. Every list view pages the live set newest
-- first and every reclaimer scans the live set by age; the retention-free report
-- table had only the workspace-visible partial index, so those reads sorted or
-- scanned the whole table as reports accumulated.
CREATE INDEX IF NOT EXISTS idx_report_workspace_live
    ON report(workspace_id, created_at DESC, id DESC)
    WHERE ready_at IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_report_source_live
    ON report(source, created_at)
    WHERE ready_at IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_report_pending
    ON report(created_at)
    WHERE ready_at IS NULL;
