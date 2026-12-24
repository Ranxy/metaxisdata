//go:build integration

package migrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"io/fs"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	externalIdentityTables = []string{
		"external_account",
		"external_identifier",
		"external_link_code",
		"external_identity_conflict",
	}
	legacyIdentityTables = []string{
		"im_account",
		"im_account_alias",
		"im_link_code",
		"im_identity_conflict",
		"principal_idp_binding",
		"quality_agent_external_identity",
		"quality_agent_link_code",
	}
)

// TestExternalIdentityCoreMigration covers 0117##external_identity_core.sql: a
// fresh install carries only the clean external_* schema, and an upgrade from
// 0.1.116 drops the retired IM/IdP-binding tables and creates the new ones. The
// upgrade case winds the schema back to the previous version, seeds one row in
// each legacy table so the drop order is exercised, replays the real migration
// and then replays it again for idempotency.
func TestExternalIdentityCoreMigration(t *testing.T) {
	ctx := context.Background()
	host, port := startPostgres(t)

	t.Run("fresh install", func(t *testing.T) {
		db := newTestDatabaseIn(t, host, port)
		require.NoError(t, MigrateSchema(ctx, db))

		requireTables(t, db, externalIdentityTables...)
		requireNoTables(t, db, legacyIdentityTables...)

		// Existing principals pick up the new column defaults.
		var emailGenerated, passwordSet bool
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT email_generated, password_set FROM principal WHERE id = 1`).Scan(&emailGenerated, &passwordSet))
		require.False(t, emailGenerated)
		require.True(t, passwordSet)

		// A Feishu self-built app is now an accepted identity provider type;
		// anything outside OAUTH2/FEISHU is still rejected.
		_, err := db.ExecContext(ctx,
			`INSERT INTO idp (resource_id, name, domain, type) VALUES ('feishu-fresh', 'Feishu', '', 'FEISHU')`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx,
			`INSERT INTO idp (resource_id, name, domain, type) VALUES ('oidc-fresh', 'OIDC', '', 'OIDC')`)
		require.Error(t, err, "an unsupported identity provider type must be rejected")

		// One active account per stable key; a revoked row stops occupying it.
		_, err = db.ExecContext(ctx, `
			INSERT INTO external_account (resource_id, principal_id, provider, issuer, subject)
			VALUES ('ea-1', 1, 1, 'tenant-1', 'union-1')`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `
			INSERT INTO external_account (resource_id, principal_id, provider, issuer, subject)
			VALUES ('ea-2', 1, 1, 'tenant-1', 'union-1')`)
		require.Error(t, err, "two active accounts must not share a stable key")
		_, err = db.ExecContext(ctx, `UPDATE external_account SET status = 2 WHERE resource_id = 'ea-1'`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `
			INSERT INTO external_account (resource_id, principal_id, provider, issuer, subject)
			VALUES ('ea-2', 1, 1, 'tenant-1', 'union-1')`)
		require.NoError(t, err, "a revoked account must not occupy the stable key")

		// An identifier is scoped to exactly one of an OAuth app and a channel.
		_, err = db.ExecContext(ctx, `
			INSERT INTO external_identifier (account_id, app_id, alias, origin)
			SELECT id, 'cli_1', 'ou_1', 1 FROM external_account WHERE resource_id = 'ea-2'`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `
			INSERT INTO external_identifier (account_id, alias, origin)
			SELECT id, 'ou_2', 1 FROM external_account WHERE resource_id = 'ea-2'`)
		require.Error(t, err, "an identifier needs exactly one of app_id and channel_id")

		// One live link code per principal and provider; superseding frees the slot.
		_, err = db.ExecContext(ctx, `
			INSERT INTO external_link_code (resource_id, workspace_id, principal_id, provider, code, expires_at)
			VALUES ('lc-1', 'ws', 1, 1, 'CODE1', NOW() + interval '10 minutes')`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `
			INSERT INTO external_link_code (resource_id, workspace_id, principal_id, provider, code, expires_at)
			VALUES ('lc-2', 'ws', 1, 1, 'CODE2', NOW() + interval '10 minutes')`)
		require.Error(t, err, "two live codes must not share a principal and provider")
		_, err = db.ExecContext(ctx, `UPDATE external_link_code SET superseded_at = NOW() WHERE resource_id = 'lc-1'`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `
			INSERT INTO external_link_code (resource_id, workspace_id, principal_id, provider, code, expires_at)
			VALUES ('lc-2', 'ws', 1, 1, 'CODE2', NOW() + interval '10 minutes')`)
		require.NoError(t, err, "a superseded code must not occupy the live slot")
	})

	t.Run("upgrade from 0.1.116", func(t *testing.T) {
		db := newTestDatabaseIn(t, host, port)
		require.NoError(t, MigrateSchema(ctx, db))

		// Wind the schema back to 0.1.116: remove the 0117 objects and restore
		// the retired tables. Only the columns and constraints that make the
		// drop order matter are declared.
		for _, statement := range []string{
			"DROP TABLE IF EXISTS external_link_code",
			"DROP TABLE IF EXISTS external_identifier",
			"DROP TABLE IF EXISTS external_identity_conflict",
			"DROP TABLE IF EXISTS external_account",
			"ALTER TABLE principal DROP COLUMN IF EXISTS email_generated",
			"ALTER TABLE principal DROP COLUMN IF EXISTS password_set",
			"ALTER TABLE idp DROP CONSTRAINT IF EXISTS idp_type_check",
			"ALTER TABLE idp ADD CONSTRAINT idp_type_check CHECK (type IN ('OAUTH2'))",
			`CREATE TABLE im_account (
				id BIGSERIAL PRIMARY KEY,
				principal_id INT4 NOT NULL REFERENCES principal(id) ON DELETE CASCADE
			)`,
			`CREATE TABLE im_account_alias (
				id BIGSERIAL PRIMARY KEY,
				account_id INT8 NOT NULL REFERENCES im_account(id) ON DELETE CASCADE,
				channel_id INT8 NOT NULL REFERENCES quality_agent_channel(id) ON DELETE CASCADE
			)`,
			`CREATE TABLE im_link_code (
				id BIGSERIAL PRIMARY KEY,
				principal_id INT4 NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
				used_channel_id INT8 REFERENCES quality_agent_channel(id) ON DELETE SET NULL,
				used_account_id INT8 REFERENCES im_account(id) ON DELETE SET NULL
			)`,
			`CREATE TABLE im_identity_conflict (id BIGSERIAL PRIMARY KEY)`,
			`CREATE TABLE principal_idp_binding (
				principal_id INT4 NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
				idp_resource_id TEXT NOT NULL,
				subject TEXT NOT NULL,
				PRIMARY KEY (idp_resource_id, subject)
			)`,
			`CREATE TABLE quality_agent_external_identity (
				id BIGSERIAL PRIMARY KEY,
				channel_id INT8 NOT NULL REFERENCES quality_agent_channel(id) ON DELETE CASCADE,
				principal_id INT4 NOT NULL REFERENCES principal(id) ON DELETE CASCADE
			)`,
			`CREATE TABLE quality_agent_link_code (
				id BIGSERIAL PRIMARY KEY,
				channel_id INT8 NOT NULL REFERENCES quality_agent_channel(id) ON DELETE CASCADE,
				principal_id INT4 NOT NULL REFERENCES principal(id) ON DELETE CASCADE
			)`,
		} {
			_, err := db.ExecContext(ctx, statement)
			require.NoErrorf(t, err, "winding back 0117: %s", statement)
		}

		var channelID, accountID int64
		require.NoError(t, db.QueryRowContext(ctx, `
			INSERT INTO quality_agent_channel (resource_id, workspace_id, provider, app_id)
			VALUES ('ch-legacy', 'ws-legacy', 1, 'cli_legacy') RETURNING id`).Scan(&channelID))
		require.NoError(t, db.QueryRowContext(ctx,
			`INSERT INTO im_account (principal_id) VALUES (1) RETURNING id`).Scan(&accountID))
		for _, statement := range []struct {
			query string
			args  []any
		}{
			{`INSERT INTO im_account_alias (account_id, channel_id) VALUES ($1, $2)`, []any{accountID, channelID}},
			{`INSERT INTO im_link_code (principal_id, used_channel_id, used_account_id) VALUES (1, $1, $2)`, []any{channelID, accountID}},
			{`INSERT INTO im_identity_conflict DEFAULT VALUES`, nil},
			{`INSERT INTO principal_idp_binding (principal_id, idp_resource_id, subject) VALUES (1, 'idp-legacy', 'sub-legacy')`, nil},
			{`INSERT INTO quality_agent_external_identity (channel_id, principal_id) VALUES ($1, 1)`, []any{channelID}},
			{`INSERT INTO quality_agent_link_code (channel_id, principal_id) VALUES ($1, 1)`, []any{channelID}},
			{`INSERT INTO principal (type, name, email, password_hash) VALUES ('END_USER', 'Upgrade User', 'upgrade@example.test', 'x')`, nil},
			{`INSERT INTO setting (name, value) VALUES ('WORKSPACE_PROFILE', $1)`,
				[]any{`{"externalUrl":"https://example.test","ssoEmailIdentityIdps":["idp-1"]}`}},
		} {
			_, err := db.ExecContext(ctx, statement.query, statement.args...)
			require.NoErrorf(t, err, "seeding pre-0117 state: %s", statement.query)
		}
		_, err := db.ExecContext(ctx, `UPDATE schema_migration_history SET version = $1`, "0.1.116")
		require.NoError(t, err)

		// The real upgrade path applies the pending migration.
		require.NoError(t, MigrateSchema(ctx, db))

		requireTables(t, db, externalIdentityTables...)
		requireNoTables(t, db, legacyIdentityTables...)

		var latestRecorded string
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT version FROM schema_migration_history ORDER BY id DESC LIMIT 1`).Scan(&latestRecorded))
		require.Equal(t, embeddedLatestVersion(t).String(), latestRecorded)

		var emailGenerated, passwordSet bool
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT email_generated, password_set FROM principal WHERE email = 'upgrade@example.test'`).Scan(&emailGenerated, &passwordSet))
		require.False(t, emailGenerated)
		require.True(t, passwordSet)

		_, err = db.ExecContext(ctx,
			`INSERT INTO idp (resource_id, name, domain, type) VALUES ('feishu-upgrade', 'Feishu', '', 'FEISHU')`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx,
			`INSERT INTO idp (resource_id, name, domain, type) VALUES ('oauth2-upgrade', 'OAuth2', '', 'OAUTH2')`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx,
			`INSERT INTO idp (resource_id, name, domain, type) VALUES ('oidc-upgrade', 'OIDC', '', 'OIDC')`)
		require.Error(t, err, "an unsupported identity provider type must be rejected")

		// Only the retired SSO email key is removed; the rest of the profile stays.
		var profileValue string
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT value FROM setting WHERE name = 'WORKSPACE_PROFILE'`).Scan(&profileValue))
		var profile map[string]any
		require.NoError(t, json.Unmarshal([]byte(profileValue), &profile))
		_, stillPresent := profile["ssoEmailIdentityIdps"]
		require.False(t, stillPresent, "ssoEmailIdentityIdps must be removed from WORKSPACE_PROFILE")
		require.Equal(t, "https://example.test", profile["externalUrl"])

		// Replaying the incremental on the migrated schema is a no-op.
		files, err := getSortedVersionedFiles(migrationFS)
		require.NoError(t, err)
		var replaySQL []byte
		for _, file := range files {
			if strings.Contains(file.path, "0117##external_identity_core") {
				replaySQL, err = fs.ReadFile(migrationFS, file.path)
				require.NoError(t, err)
				break
			}
		}
		require.NotEmpty(t, replaySQL)
		_, err = db.ExecContext(ctx, string(replaySQL))
		require.NoError(t, err, "0117 must apply twice")

		requireTables(t, db, externalIdentityTables...)
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT email_generated, password_set FROM principal WHERE email = 'upgrade@example.test'`).Scan(&emailGenerated, &passwordSet))
		require.False(t, emailGenerated)
		require.True(t, passwordSet)
		var replayedProfile string
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT value FROM setting WHERE name = 'WORKSPACE_PROFILE'`).Scan(&replayedProfile))
		require.JSONEq(t, profileValue, replayedProfile)
	})
}

func requireTables(t *testing.T, db *sql.DB, tables ...string) {
	t.Helper()
	for _, table := range tables {
		require.Truef(t, tableExistsQ(t, db, table), "table %s must exist", table)
	}
}

func requireNoTables(t *testing.T, db *sql.DB, tables ...string) {
	t.Helper()
	for _, table := range tables {
		require.Falsef(t, tableExistsQ(t, db, table), "table %s must not exist", table)
	}
}
