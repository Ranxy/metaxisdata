-- Job->dataset lineage is now materialized at ingestion instead of synthesized
-- from run references when a graph is read. Each reference carries the resolved
-- dataset identity so the store can derive the task's edges transactionally.
ALTER TABLE openlineage_run_dataset
    ADD COLUMN IF NOT EXISTS dataset_guid TEXT COLLATE "C" NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS dataset_type INT2 NOT NULL DEFAULT 0;

-- A task's job edges are ready once rebuilt from its resolved references; the
-- maintenance backfill uses this to rebuild legacy tasks exactly once.
ALTER TABLE openlineage_task
    ADD COLUMN IF NOT EXISTS job_lineage_ready BOOLEAN NOT NULL DEFAULT FALSE;

-- Backfill scans references written before resolved identities were stored.
CREATE INDEX IF NOT EXISTS idx_openlineage_run_dataset_unresolved
    ON openlineage_run_dataset(namespace, name) WHERE dataset_guid = '';

-- The read-time dataset->job lookup this index served is gone: dataset graphs now
-- read the stored job edges.
DROP INDEX IF EXISTS idx_openlineage_run_dataset_name;
