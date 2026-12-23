//go:build integration

package migrator

import (
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestImUserIdentityBackfill covers the data half of 0114##im_user_identity.sql.
// A fresh install cannot exercise the legacy-row grouping, so this test winds the
// migration back out, seeds the pre-upgrade identity rows and replays the real
// upgrade path. It also checks that a manual replay is idempotent.
func TestImUserIdentityBackfill(t *testing.T) {
	ctx := context.Background()
	host, port := startPostgres(t)
	db := newTestDatabaseIn(t, host, port)
	require.NoError(t, MigrateSchema(ctx, db))

	for _, statement := range []string{
		"DROP TABLE IF EXISTS im_identity_conflict CASCADE",
		"DROP TABLE IF EXISTS im_account_alias CASCADE",
		"DROP TABLE IF EXISTS im_link_code CASCADE",
		"DROP TABLE IF EXISTS im_account CASCADE",
		"ALTER TABLE quality_agent_message DROP COLUMN IF EXISTS sender_principal_id",
	} {
		_, err := db.ExecContext(ctx, statement)
		require.NoErrorf(t, err, "winding back 0114: %s", statement)
	}
	_, err := db.ExecContext(ctx, "UPDATE schema_migration_history SET version = $1", "0.1.113")
	require.NoError(t, err)

	// Three principals: two live, one soft-deleted. The deleted row still counts
	// toward a shared union_id conflict so it cannot silently merge into a live
	// user's stable account.
	_, err = db.ExecContext(ctx, `
		INSERT INTO principal (id, deleted, type, name, email, password_hash) VALUES
		 (101, FALSE, 'END_USER', 'Ada', 'im-mig-ada@example.test', 'x'),
		 (102, FALSE, 'END_USER', 'Grace', 'im-mig-grace@example.test', 'x'),
		 (103, TRUE, 'END_USER', 'Deleted', 'im-mig-deleted@example.test', 'x')`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `
		INSERT INTO quality_agent_channel
			(id, resource_id, workspace_id, provider, display_name, app_id, status) VALUES
		 (201, 'ch1', 'ws1', 1, 'Channel 1', 'cli_1', 2),
		 (202, 'ch2', 'ws1', 1, 'Channel 2', 'cli_2', 2),
		 (203, 'ch3', 'ws1', 1, 'Channel 3', 'cli_3', 2),
		 (204, 'ch4', 'ws1', 1, 'Channel 4', 'cli_4', 2),
		 (205, 'ch5', 'ws1', 1, 'Channel 5', 'cli_5', 2),
		 (206, 'ch6', 'ws1', 1, 'Channel 6', 'cli_6', 2),
		 (207, 'ch7', 'ws1', 1, 'Channel 7', 'cli_7', 2),
		 (208, 'ch8', 'ws1', 1, 'Channel 8', 'cli_8', 2),
		 (209, 'ch9', 'ws1', 1, 'Channel 9', 'cli_9', 2)`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `
		INSERT INTO quality_agent_external_identity
			(id, resource_id, channel_id, tenant_key, open_id, union_id, principal_id,
			 display_name, linked_by, linked_at, status) VALUES
		 (301, 'old1', 201, 't1', 'ou_1', 'on_2', 101, 'Ada Old', 101, '2025-01-01T00:00:00Z', 1),
		 (302, 'old2', 202, 't1', 'ou_2', 'on_2', 101, 'Ada Old', 101, '2025-02-01T00:00:00Z', 1),
		 (303, 'old3', 203, 't1', 'ou_3', 'on_1', 101, 'Ada Old', 101, '2025-03-01T00:00:00Z', 1),
		 (304, 'old4', 204, 't1', 'ou_4', 'on_1', 102, 'Grace', 102, '2025-03-02T00:00:00Z', 1),
		 (305, 'old5', 205, 't1', 'ou_5', '', 101, 'Ada Old', 101, '2025-04-01T00:00:00Z', 1),
		 (306, 'old6', 206, '', 'ou_6', 'on_6', 101, 'Ada Old', 101, '2025-05-01T00:00:00Z', 1),
		 (307, 'old7', 207, 't1', 'ou_7', 'on_7', 103, 'Deleted', 103, '2025-06-01T00:00:00Z', 1),
		 (308, 'old8', 208, 't1', 'ou_8', 'on_8', 101, 'Ada Old', 101, '2025-07-01T00:00:00Z', 1),
		 (309, 'old9', 209, 't1', 'ou_9', 'on_8', 103, 'Deleted', 103, '2025-07-02T00:00:00Z', 1),
		 (310, 'old10', 205, 't1', 'ou_10', 'on_10', 102, 'Grace', 102, '2025-08-01T00:00:00Z', 2)`)
	require.NoError(t, err)

	// The real upgrade path applies the pending migration.
	require.NoError(t, MigrateSchema(ctx, db))

	count := func(query string, args ...any) int {
		t.Helper()
		var value int
		require.NoError(t, db.QueryRowContext(ctx, query, args...).Scan(&value))
		return value
	}
	require.Equal(t, 6, count("SELECT count(*) FROM im_account"))
	require.Equal(t, 7, count("SELECT count(*) FROM im_account_alias"))
	require.Equal(t, 4, count("SELECT count(*) FROM im_identity_conflict"))
	require.Equal(t, 4, count("SELECT count(*) FROM im_identity_conflict WHERE kind = 1"))

	// The two-channel stable group is one STABLE account with two aliases.
	var stableIssuer, stableSubject string
	var stableKind int16
	var stablePrincipal int32
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT issuer, subject, subject_kind, principal_id
		FROM im_account WHERE subject = 'on_2'`).Scan(&stableIssuer, &stableSubject, &stableKind, &stablePrincipal))
	require.Equal(t, "t1", stableIssuer)
	require.Equal(t, "on_2", stableSubject)
	require.Equal(t, int16(1), stableKind)
	require.Equal(t, int32(101), stablePrincipal)
	require.Equal(t, 2, count(`
		SELECT count(*) FROM im_account_alias al
		JOIN im_account a ON a.id = al.account_id
		WHERE a.subject = 'on_2' AND al.origin = 3 AND al.status = 1`))

	// A shared union_id across principals stays fallback, one account per old row.
	require.Equal(t, 2, count(`
		SELECT count(*) FROM im_account WHERE subject IN ('ou_3', 'ou_4')`))
	require.Equal(t, 1, count(`SELECT count(*) FROM im_account WHERE subject = 'ou_3' AND issuer = 't1/app:cli_3'`))
	require.Equal(t, 1, count(`SELECT count(*) FROM im_account WHERE subject = 'ou_6' AND issuer = 'app:cli_6'`))

	// Deleted principals are skipped; the live row in a deleted conflict becomes fallback.
	require.Equal(t, 0, count(`SELECT count(*) FROM im_account WHERE principal_id = 103`))
	require.Equal(t, 1, count(`SELECT count(*) FROM im_account WHERE subject = 'ou_8' AND principal_id = 101`))

	// Channel issuers are captured from agreeing legacy rows; ambiguous/empty rows stay empty.
	require.Equal(t, "t1", stringQuery(t, db, "SELECT tenant_key FROM quality_agent_channel WHERE id = 201"))
	require.Equal(t, "t1", stringQuery(t, db, "SELECT tenant_key FROM quality_agent_channel WHERE id = 208"))
	require.Equal(t, "", stringQuery(t, db, "SELECT tenant_key FROM quality_agent_channel WHERE id = 206"))
	require.Equal(t, "", stringQuery(t, db, "SELECT tenant_key FROM quality_agent_channel WHERE id = 207"))

	// A credential rotation clears the captured issuer while alias rows remain.
	// Replaying the incremental must not re-freeze the old legacy tenant.
	_, err = db.ExecContext(ctx, "UPDATE quality_agent_channel SET tenant_key = '' WHERE id = 201")
	require.NoError(t, err)

	// Replaying the incremental must not duplicate accounts, aliases or conflicts.
	files, err := getSortedVersionedFiles(migrationFS)
	require.NoError(t, err)
	var replaySQL []byte
	for _, file := range files {
		if strings.Contains(file.path, "0114") {
			replaySQL, err = fs.ReadFile(migrationFS, file.path)
			require.NoError(t, err)
			break
		}
	}
	require.NotEmpty(t, replaySQL)
	_, err = db.ExecContext(ctx, string(replaySQL))
	require.NoError(t, err, "0114 must apply twice")
	require.Equal(t, 6, count("SELECT count(*) FROM im_account"))
	require.Equal(t, 7, count("SELECT count(*) FROM im_account_alias"))
	require.Equal(t, 4, count("SELECT count(*) FROM im_identity_conflict"))
	require.Equal(t, "", stringQuery(t, db, "SELECT tenant_key FROM quality_agent_channel WHERE id = 201"),
		"the backfill must not re-freeze an issuer after a credential change")
}

func stringQuery(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	var value string
	require.NoError(t, db.QueryRowContext(context.Background(), query).Scan(&value))
	return value
}
