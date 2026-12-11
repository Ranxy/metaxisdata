-- A rule can now say what its failures are allowed to do. Severity stays how
-- loudly a failure is announced; enforcement is whether it can stop anything, and
-- it is behavior rather than definition, so it is not part of quality_rule_revision
-- and changing it does not bump the revision.
--
-- 1 WARN_ONLY is the default for every existing row, so nothing starts blocking a
-- pipeline on upgrade.
ALTER TABLE quality_rule
    ADD COLUMN IF NOT EXISTS enforcement INT2 NOT NULL DEFAULT 1;
COMMENT ON COLUMN quality_rule.enforcement IS 'What a failing result may do: 1 WARN_ONLY, 2 BLOCK. Read by the quality gate only';
