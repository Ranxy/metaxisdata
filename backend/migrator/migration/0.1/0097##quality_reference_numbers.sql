-- Public citation numbers for the four entities an owner cites: a check
-- (quality_rule), a problem (quality_issue), one run (quality_execution) and a
-- draft (quality_suggestion). One sequence serves all four, so a number is unique
-- across them, is never reused, and is not the resource id or the row id.
--
-- The number lives on the entity row: the read view below derives the number ->
-- kind/entity mapping, so there is no registry table to keep in sync or prune.
CREATE SEQUENCE IF NOT EXISTS quality_number_seq;

-- Add the columns nullable first: a volatile DEFAULT on ADD COLUMN rewrites the
-- table, and the backfill has to choose the order anyway.
ALTER TABLE quality_rule ADD COLUMN IF NOT EXISTS number BIGINT;
ALTER TABLE quality_issue ADD COLUMN IF NOT EXISTS number BIGINT;
ALTER TABLE quality_execution ADD COLUMN IF NOT EXISTS number BIGINT;
ALTER TABLE quality_suggestion ADD COLUMN IF NOT EXISTS number BIGINT;

-- Number the existing rows in the order they came into being. Runs and closed
-- issues/drafts are bounded by their 90-day retention, but an open issue or a
-- pending draft is not, so the backfill may touch older rows too; rules are never
-- hard-deleted. One temp table holds the shared order, so each table is updated with
-- the same rank.
CREATE TEMP TABLE quality_number_backfill ON COMMIT DROP AS
WITH merged AS (
    SELECT 'rule' AS kind, id, created_at FROM quality_rule WHERE number IS NULL
    UNION ALL
    SELECT 'issue', id, first_seen_at FROM quality_issue WHERE number IS NULL
    UNION ALL
    SELECT 'execution', id, started_at FROM quality_execution WHERE number IS NULL
    UNION ALL
    SELECT 'suggestion', id, created_at FROM quality_suggestion WHERE number IS NULL
)
SELECT kind, id, row_number() OVER (ORDER BY created_at, kind, id) AS n FROM merged;

UPDATE quality_rule t SET number = b.n
    FROM quality_number_backfill b WHERE b.kind = 'rule' AND b.id = t.id;
UPDATE quality_issue t SET number = b.n
    FROM quality_number_backfill b WHERE b.kind = 'issue' AND b.id = t.id;
UPDATE quality_execution t SET number = b.n
    FROM quality_number_backfill b WHERE b.kind = 'execution' AND b.id = t.id;
UPDATE quality_suggestion t SET number = b.n
    FROM quality_number_backfill b WHERE b.kind = 'suggestion' AND b.id = t.id;

-- Advance the sequence, never rewind it: a chain replay on top of LATEST.sql has
-- a sequence that is already ahead (or not used at all).
SELECT setval('quality_number_seq',
    GREATEST((SELECT last_value FROM quality_number_seq),
             (SELECT COALESCE(MAX(number), 0) + 1 FROM (
                 SELECT number FROM quality_rule UNION ALL
                 SELECT number FROM quality_issue UNION ALL
                 SELECT number FROM quality_execution UNION ALL
                 SELECT number FROM quality_suggestion) all_numbers)), false);

ALTER TABLE quality_rule ALTER COLUMN number SET DEFAULT nextval('quality_number_seq');
ALTER TABLE quality_rule ALTER COLUMN number SET NOT NULL;
ALTER TABLE quality_issue ALTER COLUMN number SET DEFAULT nextval('quality_number_seq');
ALTER TABLE quality_issue ALTER COLUMN number SET NOT NULL;
ALTER TABLE quality_execution ALTER COLUMN number SET DEFAULT nextval('quality_number_seq');
ALTER TABLE quality_execution ALTER COLUMN number SET NOT NULL;
ALTER TABLE quality_suggestion ALTER COLUMN number SET DEFAULT nextval('quality_number_seq');
ALTER TABLE quality_suggestion ALTER COLUMN number SET NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_rule_number ON quality_rule(number);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_issue_number ON quality_issue(number);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_execution_number ON quality_execution(number);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_suggestion_number ON quality_suggestion(number);

COMMENT ON COLUMN quality_rule.number IS 'Public citation number (#125) from quality_number_seq; unique across the numbered quality tables, never reused, not the resource or row id';
COMMENT ON COLUMN quality_issue.number IS 'Public citation number (#125) from quality_number_seq; unique across the numbered quality tables, never reused, not the resource or row id';
COMMENT ON COLUMN quality_execution.number IS 'Public citation number (#125) from quality_number_seq; unique across the numbered quality tables, never reused, not the resource or row id';
COMMENT ON COLUMN quality_suggestion.number IS 'Public citation number (#125) from quality_number_seq; unique across the numbered quality tables, never reused, not the resource or row id';

-- The one read of "what is citation number N?". A view, not a table: the number
-- stays on the entity row, so nothing to write, reconcile or prune. Every numbered
-- table must appear here; adding a kind means adding a branch and the matching
-- QualityReferenceKind value (1 ISSUE, 2 EXECUTION, 3 SUGGESTION, 4 RULE).
CREATE OR REPLACE VIEW quality_numbered_entity AS
    SELECT 1::int2 AS kind, number, id AS entity_id, resource_id,
           target_guid, target_type, first_seen_at AS created_at
      FROM quality_issue
    UNION ALL
    SELECT 2::int2, number, id, NULL::text, target_guid, target_type, started_at
      FROM quality_execution
    UNION ALL
    SELECT 3::int2, number, id, resource_id, target_guid, target_type, created_at
      FROM quality_suggestion
    UNION ALL
    SELECT 4::int2, number, id, resource_id, target_guid, target_type, created_at
      FROM quality_rule;
COMMENT ON VIEW quality_numbered_entity IS
    'Read-only mapping from a public citation number to its entity kind and row id.';
