-- A dataset-rooted lineage graph resolves the jobs whose runs named the dataset
-- by its possible dataset names before confirming the identity; the name lookup
-- must not scan every persisted run.
CREATE INDEX IF NOT EXISTS idx_openlineage_run_dataset_name ON openlineage_run_dataset(name);
