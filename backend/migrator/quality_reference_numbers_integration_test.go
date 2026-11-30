//go:build integration

package migrator

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestQualityReferenceNumbersBackfillTheRetainedRows covers the data half of
// 0097##quality_reference_numbers.sql: an existing deployment may hold rules,
// issues, executions and drafts when the migration runs, and every one of them
// must come out with a number that is unique across the four tables and ordered
// by when the row came into being. The schema comparison test cannot see this,
// because it migrates an empty database.
func TestQualityReferenceNumbersBackfillTheRetainedRows(t *testing.T) {
	ctx := context.Background()
	host, port := startPostgres(t)
	db := newTestDatabaseIn(t, host, port)

	// Build the current install, then wind the citation-number migration back out of
	// it: everything 0097 adds is dropped and its ledger row is removed, which is
	// exactly the schema an existing deployment carries when it upgrades. The rest of
	// the schema is unchanged between 0096 and the head, so this is the real pre-0097
	// shape rather than an approximation.
	require.NoError(t, MigrateSchema(ctx, db))
	for _, statement := range []string{
		"DROP VIEW IF EXISTS quality_numbered_entity",
		"ALTER TABLE quality_rule DROP COLUMN IF EXISTS number",
		"ALTER TABLE quality_issue DROP COLUMN IF EXISTS number",
		"ALTER TABLE quality_execution DROP COLUMN IF EXISTS number",
		"ALTER TABLE quality_suggestion DROP COLUMN IF EXISTS number",
		"DROP SEQUENCE IF EXISTS quality_number_seq",
	} {
		_, err := db.ExecContext(ctx, statement)
		require.NoErrorf(t, err, "winding back the citation-number migration: %s", statement)
	}
	// A fresh install records only the version it installed; move that recorded
	// version back to 0096 so the next MigrateSchema run sees 0097 as pending, like
	// an upgrade does.
	_, err := db.ExecContext(ctx, "UPDATE schema_migration_history SET version = $1", "0.1.96")
	require.NoError(t, err)

	// One row of each numbered entity, with creation times that deliberately do
	// not follow the table order, so the backfill's cross-kind ordering is
	// observable.
	ruleAt := time.Date(2026, time.January, 4, 0, 0, 0, 0, time.UTC)
	issueAt := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	executionAt := time.Date(2026, time.January, 2, 0, 0, 0, 0, time.UTC)
	suggestionAt := time.Date(2026, time.January, 3, 0, 0, 0, 0, time.UTC)

	var ruleID, runID int64
	require.NoError(t, db.QueryRowContext(ctx, `
		INSERT INTO quality_rule (resource_id, title, dimension, rule_type, target_guid, target_type, severity, created_at)
		VALUES ('ruleBackfill1', 'Null rate', 1, 1, 'inst;db;public;orders', 1, 1, $1)
		RETURNING id`, ruleAt).Scan(&ruleID))
	require.NoError(t, db.QueryRowContext(ctx, `
		INSERT INTO quality_run (resource_id, target_guid, target_type, trigger, status)
		VALUES ('runBackfill1', 'inst;db;public;orders', 1, 1, 3)
		RETURNING id`).Scan(&runID))

	var issueID, executionID, suggestionID int64
	require.NoError(t, db.QueryRowContext(ctx, `
		INSERT INTO quality_issue (resource_id, rule_id, target_guid, target_type, status, severity, first_seen_at, last_seen_at)
		VALUES ('issueBackfill1', $1, 'inst;db;public;orders', 1, 1, 1, $2, $2)
		RETURNING id`, ruleID, issueAt).Scan(&issueID))
	require.NoError(t, db.QueryRowContext(ctx, `
		INSERT INTO quality_execution (run_id, rule_id, rule_revision, rule_engine_version, target_guid, target_type, started_at)
		VALUES ($1, $2, 1, '', 'inst;db;public;orders', 1, $3)
		RETURNING id`, runID, ruleID, executionAt).Scan(&executionID))
	require.NoError(t, db.QueryRowContext(ctx, `
		INSERT INTO quality_suggestion (resource_id, kind, source, target_guid, target_type, created_at)
		VALUES ('draftBackfill1', 1, 1, 'inst;db;public;orders', 1, $1)
		RETURNING id`, suggestionAt).Scan(&suggestionID))

	// The real upgrade path applies the pending migration.
	require.NoError(t, MigrateSchema(ctx, db))

	numberOf := func(table, column string, id int64) int64 {
		t.Helper()
		var number sql.NullInt64
		require.NoError(t, db.QueryRowContext(ctx,
			fmt.Sprintf("SELECT number FROM %s WHERE %s = $1", table, column), id).Scan(&number))
		require.True(t, number.Valid, "%s %d must be numbered", table, id)
		return number.Int64
	}
	issueNumber := numberOf("quality_issue", "id", issueID)
	executionNumber := numberOf("quality_execution", "id", executionID)
	suggestionNumber := numberOf("quality_suggestion", "id", suggestionID)
	ruleNumber := numberOf("quality_rule", "id", ruleID)

	// Cross-kind creation order: issue (Jan 1) < execution (Jan 2) < suggestion
	// (Jan 3) < rule (Jan 4). A fresh sequence starts at 1, so the exact numbers are
	// the order.
	require.Equal(t, []int64{1, 2, 3, 4}, []int64{issueNumber, executionNumber, suggestionNumber, ruleNumber})

	// The view must resolve each number to the right kind and entity.
	for _, want := range []struct {
		number   int64
		kind     int16
		entityID int64
	}{
		{issueNumber, 1, issueID},
		{executionNumber, 2, executionID},
		{suggestionNumber, 3, suggestionID},
		{ruleNumber, 4, ruleID},
	} {
		var kind int16
		var entityID int64
		require.NoError(t, db.QueryRowContext(ctx,
			"SELECT kind, entity_id FROM quality_numbered_entity WHERE number = $1", want.number).Scan(&kind, &entityID))
		require.Equal(t, want.kind, kind)
		require.Equal(t, want.entityID, entityID)
	}

	// A row created after the migration continues the sequence above every
	// backfilled number, and its default writes the number with no application
	// help.
	var newRuleNumber int64
	require.NoError(t, db.QueryRowContext(ctx, `
		INSERT INTO quality_rule (resource_id, title, dimension, rule_type, target_guid, target_type, severity)
		VALUES ('ruleBackfill2', 'Null rate', 1, 1, 'inst;db;public;orders', 1, 1)
		RETURNING number`).Scan(&newRuleNumber))
	require.Greater(t, newRuleNumber, ruleNumber)

	// The four tables share one sequence: no number appears twice.
	var duplicates int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM (
			SELECT number FROM quality_numbered_entity GROUP BY number HAVING COUNT(*) > 1
		) duplicated`).Scan(&duplicates))
	require.Zero(t, duplicates)

	// Every numbered column is final: NOT NULL with the sequence as its default, so a
	// row created without an explicit number is numbered by the database.
	for _, table := range []string{"quality_rule", "quality_issue", "quality_execution", "quality_suggestion"} {
		var nullable string
		var columnDefault sql.NullString
		require.NoError(t, db.QueryRowContext(ctx, `
			SELECT is_nullable, column_default
			FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = $1 AND column_name = 'number'`,
			table).Scan(&nullable, &columnDefault))
		require.Equal(t, "NO", nullable, "%s.number must be NOT NULL", table)
		require.True(t, columnDefault.Valid && strings.Contains(columnDefault.String, "quality_number_seq"),
			"%s.number must default to the shared sequence", table)
	}

	// The incremental is replay-safe on an already numbered database: running it a
	// second time must not renumber a row or hand out a number below the existing
	// maximum.
	files, err := getSortedVersionedFiles(migrationFS)
	require.NoError(t, err)
	var replaySQL []byte
	for _, file := range files {
		if strings.Contains(file.path, "0097") {
			replaySQL, err = fs.ReadFile(migrationFS, file.path)
			require.NoError(t, err)
			break
		}
	}
	require.NotEmpty(t, replaySQL)
	require.NoError(t, func() error {
		_, execErr := db.ExecContext(ctx, string(replaySQL))
		return execErr
	}(), "the incremental must apply twice")
	require.Equal(t, issueNumber, numberOf("quality_issue", "id", issueID))
	require.Equal(t, executionNumber, numberOf("quality_execution", "id", executionID))
	require.Equal(t, suggestionNumber, numberOf("quality_suggestion", "id", suggestionID))
	require.Equal(t, ruleNumber, numberOf("quality_rule", "id", ruleID))
}
