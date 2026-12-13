package clickhouse

import (
	"context"
	"database/sql"
	"testing"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
)

// The server's own catalogs have to be excluded by name: 22 objects under
// `system` are ordinary MergeTree tables, so the engine cannot tell them from a
// user's, and a login may see information_schema spelled either way.
func TestSystemDatabase(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"system", "SYSTEM", "information_schema", "INFORMATION_SCHEMA"} {
		assert.True(t, systemDatabase(name), "%s is the server's", name)
	}
	for _, name := range []string{"default", "acc", "system_logs", "information"} {
		assert.False(t, systemDatabase(name), "%s is a user database", name)
	}
}

// A sorting key is a list of expressions, so a plain comma split would cut a
// function call in half and store two keys the server never had.
func TestSplitKeyExpressions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"id", []string{"id"}},
		{"id, uid", []string{"id", "uid"}},
		{"toDate(ts), id", []string{"toDate(ts)", "id"}},
		{"tuple(a, b), c", []string{"tuple(a, b)", "c"}},
		{"cityHash64(a, b), toStartOfDay(ts)", []string{"cityHash64(a, b)", "toStartOfDay(ts)"}},
		{"arrayJoin([1, 2])", []string{"arrayJoin([1, 2])"}},
		{"concat('a,b', c)", []string{"concat('a,b', c)"}},
		{"`odd,name`", []string{"`odd,name`"}},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, splitKeyExpressions(tc.in))
		})
	}
}

// A column's default and its generation are different facts, and ClickHouse
// reports both through column_default: only `extra` says which one it is. Reading
// it wrong would show a MATERIALIZED column as a column with a default.
func TestNewColumnMetadata(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		defaultVal sql.NullString
		nullable   bool
		extra      string
		wantKind   storepb.GenerationMetadata_Type
		wantExpr   string
		wantDeft   string
	}{
		{name: "plain", extra: ""},
		{name: "default", defaultVal: sql.NullString{String: "'x'", Valid: true}, extra: "DEFAULT_GENERATED", wantDeft: "'x'"},
		{name: "default function", defaultVal: sql.NullString{String: "now()", Valid: true}, extra: "DEFAULT_GENERATED", wantDeft: "now()"},
		{name: "materialized", defaultVal: sql.NullString{String: "1", Valid: true}, extra: "STORED GENERATED", wantKind: storepb.GenerationMetadata_TYPE_STORED, wantExpr: "1"},
		{name: "alias", defaultVal: sql.NullString{String: "id * 2", Valid: true}, extra: "VIRTUAL GENERATED", wantKind: storepb.GenerationMetadata_TYPE_VIRTUAL, wantExpr: "id * 2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			column := newColumnMetadata("c", 3, tc.defaultVal, tc.nullable, "Nullable(String)", "", tc.extra)
			require.Equal(t, "c", column.GetName())
			require.Equal(t, int32(3), column.GetPosition())
			require.Equal(t, "Nullable(String)", column.GetType())
			require.Equal(t, tc.wantDeft, column.GetDefault())
			if tc.wantKind == storepb.GenerationMetadata_TYPE_UNSPECIFIED {
				require.Nil(t, column.GetGeneration())
				return
			}
			require.NotNil(t, column.GetGeneration())
			require.Equal(t, tc.wantKind, column.GetGeneration().GetType())
			require.Equal(t, tc.wantExpr, column.GetGeneration().GetExpression())
		})
	}
}

// A ClickHouse setting has a declared type and rejects a string spelling for a
// numeric setting, so the parameter's value is converted where it can be.
func TestSettingValue(t *testing.T) {
	t.Parallel()

	require.Equal(t, int64(300), settingValue("300"))
	require.Equal(t, int64(-1), settingValue(" -1 "))
	require.Equal(t, 0.5, settingValue("0.5"))
	require.Equal(t, true, settingValue("true"))
	require.Equal(t, false, settingValue("false"))
	require.Equal(t, "system", settingValue("system"))
}

// SyncDBSchema's contract asks a missing database to be reported as not-found, so
// a caller mirroring the target's inventory can tell a dropped database from a
// permission or connectivity failure.
func TestDatabaseNotExistError(t *testing.T) {
	t.Parallel()

	require.NoError(t, databaseNotExistError("db", nil))

	dropped := databaseNotExistError("db", &clickhouse.Exception{Code: unknownDatabase, Message: "Database db does not exist"})
	require.Equal(t, common.NotFound, common.ErrorCode(dropped))

	// Any other failure keeps its own identity: a permission error must not read
	// as "the database was dropped".
	denied := errors.New("access denied")
	require.Equal(t, denied, databaseNotExistError("db", denied))

	// Wrapped exceptions are still recognized.
	wrapped := databaseNotExistError("db", errors.Wrap(&clickhouse.Exception{Code: unknownDatabase}, "query failed"))
	require.Equal(t, common.NotFound, common.ErrorCode(wrapped))
}

// An object dropped between the listing and the definition read has no definition
// rather than a failure, so the caller drops the stale one instead of recording an
// error that would read as "this engine cannot produce DDL".
func TestObjectGone(t *testing.T) {
	t.Parallel()

	require.True(t, objectGone(&clickhouse.Exception{Code: unknownTable}))
	require.True(t, objectGone(&clickhouse.Exception{Code: cannotGetCreateTableQuery}))
	require.False(t, objectGone(&clickhouse.Exception{Code: unknownDatabase}))
	require.False(t, objectGone(errors.New("connection refused")))
}

// databaseName prefers the connection context (a sync opens one driver per
// database) and falls back to the data source for instance-level work.
func TestDatabaseName(t *testing.T) {
	t.Parallel()

	ds := &storepb.DataSource{Database: "from_source"}
	perDatabase := db.ConnectionConfig{DataSource: ds, ConnectionContext: db.ConnectionContext{DatabaseName: "from_database"}}
	require.Equal(t, "from_database", databaseName(perDatabase))
	instanceLevel := db.ConnectionConfig{DataSource: ds}
	require.Equal(t, "from_source", databaseName(instanceLevel))
}

// TestBuildOptionsProtocol pins which transport each `protocol` value selects.
//
// The client picks HTTPS over HTTP by the presence of a TLS config, not by the
// protocol value, so `https` is only HTTPS if this driver gives it one: a nil config
// dials the plaintext transport, sending the credentials in the clear while the
// operator believed the connection was encrypted.
func TestBuildOptionsProtocol(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		params     map[string]string
		wantProto  clickhouse.Protocol
		wantTLS    bool
		wantErrMsg string
	}{
		{name: "the default is the native protocol", wantProto: clickhouse.Native},
		{
			name:      "http selects the HTTP transport without TLS",
			params:    map[string]string{"protocol": "http"},
			wantProto: clickhouse.HTTP,
		},
		{
			name:      "https selects the HTTP transport with TLS",
			params:    map[string]string{"protocol": "https"},
			wantProto: clickhouse.HTTP,
			wantTLS:   true,
		},
		{
			name:       "an unknown protocol is refused",
			params:     map[string]string{"protocol": "grpc"},
			wantErrMsg: "unknown",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, _, err := buildOptions(context.Background(), db.ConnectionConfig{
				DataSource: &storepb.DataSource{
					Host: "127.0.0.1", Port: "9000", Username: "default",
					ExtraConnectionParameters: tc.params,
				},
			})
			if tc.wantErrMsg != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErrMsg)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantProto, opts.Protocol)
			require.Equal(t, tc.wantTLS, opts.TLS != nil)
		})
	}
}
