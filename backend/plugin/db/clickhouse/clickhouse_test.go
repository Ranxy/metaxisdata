package clickhouse

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"database/sql/driver"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
)

// The server's own catalogs have to be excluded by name: 22 objects under
// `system` are ordinary MergeTree tables, so the engine cannot tell them from a
// user's. Every name is matched exactly, because CREATE DATABASE System and
// CREATE DATABASE Information_Schema both succeed and the user's database then
// sits beside the server's; the information schema really does appear under both
// of its spellings.
func TestSystemDatabase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want bool
	}{
		{name: "system", want: true},
		{name: "information_schema", want: true},
		{name: "INFORMATION_SCHEMA", want: true},
		{name: "SYSTEM", want: false},
		{name: "System", want: false},
		{name: "Information_Schema", want: false},
		{name: "Information_schema", want: false},
		{name: "default", want: false},
		{name: "acc", want: false},
		{name: "system_logs", want: false},
		{name: "information", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, systemDatabase(tc.name))
		})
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
		// The backslash escapes the quote, so the comma after `it\'s` is part
		// of the literal rather than a separator.
		{"concat('it\\'s, x'), id", []string{"concat('it\\'s, x')", "id"}},
		// The escaped backslash does not escape the quote that follows it.
		{"'a\\\\', b", []string{"'a\\\\'", "b"}},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, splitKeyExpressions(tc.in))
		})
	}
}

// A column's nullability, default and generation are different facts that a
// system.columns row states in two strings, and reading either one wrong is
// silent: the column still appears, carrying the wrong flags. Each case uses a
// spelling or default_kind the server actually returns.
func TestNewColumnMetadata(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		columnType   string
		defaultKind  string
		expression   string
		wantNullable bool
		wantKind     storepb.GenerationMetadata_Type
		wantExpr     string
		wantDefault  string
	}{
		{
			name:       "a plain column is not nullable and has no default",
			columnType: "UInt64",
		},
		{
			name:         "Nullable(T) accepts NULL",
			columnType:   "Nullable(UInt8)",
			wantNullable: true,
		},
		{
			// information_schema.columns reported is_nullable=0 for this spelling
			// even though the server stores NULL in it, so the type has to be read.
			name:         "LowCardinality(Nullable(T)) accepts NULL",
			columnType:   "LowCardinality(Nullable(String))",
			wantNullable: true,
		},
		{
			// Only the elements are nullable: the server stores NULL in the column
			// as an empty array and refuses CAST(NULL AS Array(...)).
			name:       "Array(Nullable(T)) is not nullable itself",
			columnType: "Array(Nullable(String))",
		},
		{
			// The same wrapper that carries a nullable type also carries a
			// non-nullable one, so peeling it must not imply NULL.
			name:       "LowCardinality(T) is not nullable",
			columnType: "LowCardinality(String)",
		},
		{
			// A SimpleAggregateFunction column stores the aggregate's value type,
			// so it accepts NULL exactly when that type does; the server returned
			// this spelling and stored NULL in the column.
			name:         "SimpleAggregateFunction(fn, Nullable(T)) accepts NULL",
			columnType:   "SimpleAggregateFunction(anyLast, Nullable(String))",
			wantNullable: true,
		},
		{
			name:       "SimpleAggregateFunction(fn, T) is not nullable",
			columnType: "SimpleAggregateFunction(sum, UInt64)",
		},
		{
			// The value type keeps its own wrappers, so peeling stops only after
			// both of them were read.
			name:         "SimpleAggregateFunction(fn, LowCardinality(Nullable(T))) accepts NULL",
			columnType:   "SimpleAggregateFunction(anyLast, LowCardinality(Nullable(String)))",
			wantNullable: true,
		},
		{
			// The comma inside the value type is not the one before it, so a
			// second argument read by cutting at the first comma would be
			// "Decimal(10" rather than the whole type.
			name:       "SimpleAggregateFunction(fn, Decimal(10, 2)) is not nullable",
			columnType: "SimpleAggregateFunction(anyLast, Decimal(10, 2))",
		},
		{
			name:        "DEFAULT is a default, not a generation",
			columnType:  "DateTime",
			defaultKind: "DEFAULT",
			expression:  "now()",
			wantDefault: "now()",
		},
		{
			// What information_schema.columns called STORED GENERATED.
			name:        "MATERIALIZED is a stored generation",
			columnType:  "Int32",
			defaultKind: "MATERIALIZED",
			expression:  "1 + 1",
			wantKind:    storepb.GenerationMetadata_TYPE_STORED,
			wantExpr:    "1 + 1",
		},
		{
			// What information_schema.columns called VIRTUAL GENERATED.
			name:        "ALIAS is a virtual generation",
			columnType:  "Int32",
			defaultKind: "ALIAS",
			expression:  "id * 2",
			wantKind:    storepb.GenerationMetadata_TYPE_VIRTUAL,
			wantExpr:    "id * 2",
		},
		{
			// The expression is the one the server synthesizes, and the text
			// information_schema.columns also presented as the column's default.
			name:        "EPHEMERAL keeps its expression as a default",
			columnType:  "String",
			defaultKind: "EPHEMERAL",
			expression:  "defaultValueOfTypeName('String')",
			wantDefault: "defaultValueOfTypeName('String')",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			column := newColumnMetadata("c", 3, tc.columnType, tc.defaultKind, tc.expression, "the comment")
			require.Equal(t, "c", column.GetName())
			require.Equal(t, int32(3), column.GetPosition())
			require.Equal(t, tc.columnType, column.GetType())
			require.Equal(t, "the comment", column.GetComment())
			require.Equal(t, tc.wantNullable, column.GetNullable())
			require.Equal(t, tc.wantDefault, column.GetDefault())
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

// SyncDBSchema's index and partition lists are additions to the metadata: a
// minimal-privilege account (GRANT SELECT ON db.*) gets Code 497 for both system
// tables, and the driver used to fail the whole sync on the index read while
// swallowing the partition read's identical failure. Which read ran first decided
// whether the database synced at all, so both now behave the same way — except
// for the columns, which the tables cannot be described without.
func TestSyncDBSchemaKeepsTablesWhenOptionalMetadataIsDenied(t *testing.T) {
	t.Parallel()

	denied := &clickhouse.Exception{Code: accessDenied, Message: "Not enough privileges"}
	columns := catalogResult{
		columns: []string{"table", "name", "position", "type", "default_kind", "default_expression", "comment"},
		rows:    [][]driver.Value{{"t", "id", int64(1), "UInt64", "", "", ""}},
	}
	tables := catalogResult{
		columns: []string{"name", "engine", "sorting_key", "comment", "total_rows", "total_bytes", "create_table_query"},
		rows:    [][]driver.Value{{"t", "MergeTree", "id", "", nil, nil, "CREATE TABLE t ..."}},
	}
	indexes := catalogResult{
		columns: []string{"table", "name", "expr", "type"},
		rows:    [][]driver.Value{{"t", "idx_s", "s", "bloom_filter"}},
	}
	// A table without PARTITION BY reports one synthetic part whose partition_id
	// is 'all'. The case serves that row beside a real partition of the same table,
	// so one assertion pins both that the synthetic part is dropped and that a real
	// one survives.
	partitions := catalogResult{
		columns: []string{"table", "partition", "partition_id"},
		rows: [][]driver.Value{
			{"t", "tuple()", syntheticPartitionID},
			{"t", "202401", "202401"},
		},
	}

	tests := []struct {
		name           string
		columns        catalogResult
		indexes        catalogResult
		partitions     catalogResult
		wantErr        bool
		wantIndexes    []string
		wantPartitions []string
	}{
		{
			name:           "both optional reads succeed",
			columns:        columns,
			indexes:        indexes,
			partitions:     partitions,
			wantIndexes:    []string{"idx_s"},
			wantPartitions: []string{"202401"},
		},
		{
			name:           "a denied index read leaves the indexes empty",
			columns:        columns,
			indexes:        catalogResult{err: denied},
			partitions:     partitions,
			wantPartitions: []string{"202401"},
		},
		{
			name:        "a denied partition read leaves the partitions empty",
			columns:     columns,
			indexes:     indexes,
			partitions:  catalogResult{err: denied},
			wantIndexes: []string{"idx_s"},
		},
		{
			name:       "a failure that is not a denial is not fatal either",
			columns:    columns,
			indexes:    catalogResult{err: errors.New("connection reset")},
			partitions: catalogResult{err: errors.New("connection reset")},
		},
		{
			// The table list cannot be described without its columns, so this read
			// still fails the sync; the case pins that the optional handling did not
			// swallow a required one.
			name:    "a denied column read is still fatal",
			columns: catalogResult{err: denied},
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := &Driver{databaseName: "db", db: sql.OpenDB(catalogConnector{
				respond: func(query string) catalogResult {
					switch {
					case strings.Contains(query, "FROM system.columns"):
						return tc.columns
					case strings.Contains(query, "FROM system.tables"):
						return tables
					case strings.Contains(query, "FROM system.data_skipping_indices"):
						return tc.indexes
					case strings.Contains(query, "FROM system.parts"):
						return tc.partitions
					default:
						return catalogResult{err: errors.Errorf("unexpected query %q", query)}
					}
				},
			})}
			t.Cleanup(func() { _ = d.db.Close() })

			metadata, err := d.SyncDBSchema(context.Background())
			if tc.wantErr {
				require.Nil(t, metadata)
				require.Equal(t, accessDenied, engineErrorCode(err))
				return
			}
			require.NoError(t, err)
			require.Len(t, metadata.GetSchemas(), 1)
			require.Len(t, metadata.GetSchemas()[0].GetTables(), 1)
			table := metadata.GetSchemas()[0].GetTables()[0]
			require.Equal(t, "t", table.GetName())
			require.Len(t, table.GetColumns(), 1)
			require.Equal(t, "id", table.GetColumns()[0].GetName())
			require.Equal(t, tc.wantIndexes, indexNames(table.GetIndexes()))
			require.Equal(t, tc.wantPartitions, partitionNames(table.GetPartitions()))
		})
	}
}

// The optional reads never fail the sync, so their log line is the only trace of
// the loss: without it an operator sees a database whose indexes or partitions
// are empty while the sync reports success. The server's default level is Info,
// so both a denied read and any other failure have to be a warning.
func TestSyncDBSchemaWarnsWhenAnOptionalReadFails(t *testing.T) {
	t.Parallel()

	capture := &logCapture{}
	previous := slog.Default()
	slog.SetDefault(slog.New(capture))
	t.Cleanup(func() { slog.SetDefault(previous) })

	columns := catalogResult{
		columns: []string{"table", "name", "position", "type", "default_kind", "default_expression", "comment"},
		rows:    [][]driver.Value{{"t", "id", int64(1), "UInt64", "", "", ""}},
	}
	tables := catalogResult{
		columns: []string{"name", "engine", "sorting_key", "comment", "total_rows", "total_bytes", "create_table_query"},
		rows:    [][]driver.Value{{"t", "MergeTree", "id", "", nil, nil, "CREATE TABLE t ..."}},
	}

	tests := []struct {
		name       string
		indexes    catalogResult
		partitions catalogResult
		wantWarn   bool
	}{
		{
			name:       "a denied read is a warning",
			indexes:    catalogResult{err: &clickhouse.Exception{Code: accessDenied}},
			partitions: catalogResult{err: &clickhouse.Exception{Code: accessDenied}},
			wantWarn:   true,
		},
		{
			// A memory limit, a killed query or a broken proxy states a code that
			// is no denial; it still loses the list, so it is still a warning.
			name:       "a failure that is not a denial is a warning too",
			indexes:    catalogResult{err: errors.New(`[HTTP 500] response body: "Code: 241. DB::Exception: Memory limit exceeded"`)},
			partitions: catalogResult{err: errors.New("connection reset by peer")},
			wantWarn:   true,
		},
		{
			name: "a successful read logs nothing",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// The database name filters the capture: other tests in the package
			// run in parallel and log through the same global handler.
			database := t.Name()
			d := &Driver{databaseName: database, db: sql.OpenDB(catalogConnector{
				respond: func(query string) catalogResult {
					switch {
					case strings.Contains(query, "FROM system.columns"):
						return columns
					case strings.Contains(query, "FROM system.tables"):
						return tables
					case strings.Contains(query, "FROM system.data_skipping_indices"):
						return tc.indexes
					case strings.Contains(query, "FROM system.parts"):
						return tc.partitions
					default:
						return catalogResult{err: errors.Errorf("unexpected query %q", query)}
					}
				},
			})}
			t.Cleanup(func() { _ = d.db.Close() })

			metadata, err := d.SyncDBSchema(context.Background())
			require.NoError(t, err)
			require.Len(t, metadata.GetSchemas()[0].GetTables(), 1)

			warnings := capture.warningsFor(database)
			if tc.wantWarn {
				require.Positive(t, warnings,
					"a failed optional read has to reach an operator at the server's default log level")
				return
			}
			require.Zero(t, warnings, "a read that succeeded has nothing to report")
		})
	}
}

// logCapture collects every record a test needs to assert a level on. The
// package's parallel tests share the global handler it is installed as, and the
// assertions filter by an attribute only the test's own records carry.
type logCapture struct {
	mu      sync.Mutex
	records []slog.Record
}

func (*logCapture) Enabled(context.Context, slog.Level) bool { return true }

func (c *logCapture) Handle(_ context.Context, record slog.Record) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.records = append(c.records, record.Clone())
	return nil
}

// WithAttrs and WithGroup return the same handler: the helper under test states
// its attributes on the record itself, and the assertions filter on those.
func (c *logCapture) WithAttrs([]slog.Attr) slog.Handler { return c }

func (c *logCapture) WithGroup(string) slog.Handler { return c }

// warningsFor counts the warning records whose database attribute is database.
func (c *logCapture) warningsFor(database string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	count := 0
	for _, record := range c.records {
		if record.Level != slog.LevelWarn || !hasStringAttr(record, "database", database) {
			continue
		}
		count++
	}
	return count
}

func hasStringAttr(record slog.Record, key, value string) bool {
	found := false
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == key && attr.Value.Kind() == slog.KindString && attr.Value.String() == value {
			found = true
			return false
		}
		return true
	})
	return found
}

// catalogResult is one canned answer to a catalog query the fake driver serves.
type catalogResult struct {
	columns []string
	rows    [][]driver.Value
	err     error
}

// catalogConnector serves SyncDBSchema's catalog queries from canned answers, so
// the optional-metadata handling is testable without a server.
type catalogConnector struct {
	respond func(query string) catalogResult
}

func (c catalogConnector) Connect(context.Context) (driver.Conn, error) {
	return &catalogConn{respond: c.respond}, nil
}

func (catalogConnector) Driver() driver.Driver {
	return catalogDriver{}
}

type catalogDriver struct{}

func (catalogDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("the fake driver is opened through sql.OpenDB")
}

type catalogConn struct {
	respond func(query string) catalogResult
}

func (*catalogConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("the fake connection answers queries only")
}

func (*catalogConn) Close() error {
	return nil
}

func (*catalogConn) Begin() (driver.Tx, error) {
	return nil, errors.New("the fake connection has no transactions")
}

func (c *catalogConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	result := c.respond(query)
	if result.err != nil {
		return nil, result.err
	}
	return &catalogRows{columns: result.columns, rows: result.rows}, nil
}

// catalogRows hands the canned values to database/sql one row at a time.
type catalogRows struct {
	columns []string
	rows    [][]driver.Value
	next    int
}

func (r *catalogRows) Columns() []string {
	return r.columns
}

func (*catalogRows) Close() error {
	return nil
}

func (r *catalogRows) Next(dest []driver.Value) error {
	if r.next >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.next])
	r.next++
	return nil
}

func indexNames(indexes []*storepb.IndexMetadata) []string {
	var names []string
	for _, index := range indexes {
		names = append(names, index.GetName())
	}
	return names
}

func partitionNames(partitions []*storepb.TablePartitionMetadata) []string {
	var names []string
	for _, partition := range partitions {
		names = append(names, partition.GetName())
	}
	return names
}

// A dictionary is neither a table nor a view, and the registry models neither
// its DDL nor its layout, so the sync leaves it out of the table list instead of
// publishing an object the server defines with CREATE DICTIONARY as a table.
// system.tables reports it as engine='Dictionary', which is what the skip keys
// on; the ordinary table of the same database still arrives.
func TestSyncDBSchemaSkipsADictionary(t *testing.T) {
	t.Parallel()

	columns := catalogResult{
		columns: []string{"table", "name", "position", "type", "default_kind", "default_expression", "comment"},
		rows: [][]driver.Value{
			{"d1", "id", int64(1), "UInt64", "", "", ""},
			{"orders", "id", int64(1), "UInt64", "", "", ""},
		},
	}
	tables := catalogResult{
		columns: []string{"name", "engine", "sorting_key", "comment", "total_rows", "total_bytes", "create_table_query"},
		rows: [][]driver.Value{
			{"d1", "Dictionary", "", "", nil, nil, "CREATE DICTIONARY d1 ..."},
			{"orders", "MergeTree", "id", "", int64(2), int64(100), "CREATE TABLE orders ..."},
		},
	}
	d := &Driver{databaseName: "db", db: sql.OpenDB(catalogConnector{
		respond: func(query string) catalogResult {
			switch {
			case strings.Contains(query, "FROM system.columns"):
				return columns
			case strings.Contains(query, "FROM system.tables"):
				return tables
			case strings.Contains(query, "FROM system.data_skipping_indices"):
				return catalogResult{columns: []string{"table", "name", "expr", "type"}}
			case strings.Contains(query, "FROM system.parts"):
				return catalogResult{columns: []string{"table", "partition", "partition_id"}}
			default:
				return catalogResult{err: errors.Errorf("unexpected query %q", query)}
			}
		},
	})}
	t.Cleanup(func() { _ = d.db.Close() })

	metadata, err := d.SyncDBSchema(context.Background())
	require.NoError(t, err)
	require.Len(t, metadata.GetSchemas(), 1)
	schema := metadata.GetSchemas()[0]
	require.Empty(t, schema.GetViews())
	require.Empty(t, schema.GetMaterializedViews())
	require.Len(t, schema.GetTables(), 1)
	require.Equal(t, "orders", schema.GetTables()[0].GetName())
}

// A missing grant is a deployment's to fix, so it is reported where an operator
// looks; a failure of any other kind is not. Both are server codes, and the code
// is the only stable discriminator.
func TestPermissionDenied(t *testing.T) {
	t.Parallel()

	require.True(t, permissionDenied(&clickhouse.Exception{Code: accessDenied}))
	require.True(t, permissionDenied(errors.Wrap(&clickhouse.Exception{Code: accessDenied}, "query failed")))
	require.False(t, permissionDenied(&clickhouse.Exception{Code: unknownTable}))
	require.False(t, permissionDenied(errors.New("connection refused")))
}

// The server's answer is a code, and which transport carried it must not decide
// whether the driver sees one. The native transport returns a typed exception;
// the HTTP transport returns a plain error whose message is
// `[HTTP <status>] response body: "<body>"` (executeRequest in conn_http.go),
// so the code has to be read out of the body. Without that, an HTTP data source
// loses every classification: a dropped database or object reads as an ordinary
// failure and the mirror keeps a phantom row instead of recording the deletion.
func TestEngineErrorCode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want int32
	}{
		{
			name: "the native transport carries a typed exception",
			err:  &clickhouse.Exception{Code: unknownDatabase, Message: "Database db does not exist"},
			want: unknownDatabase,
		},
		{
			name: "a wrapped typed exception is still read",
			err:  errors.Wrap(&clickhouse.Exception{Code: cannotGetCreateTableQuery}, "SHOW CREATE failed"),
			want: cannotGetCreateTableQuery,
		},
		{
			// What the HTTP transport returns for a 404, body and trailing
			// newline included.
			name: "an HTTP 404 body states the code",
			err: errors.New(`failed to query server hello: sendQuery: [HTTP 404] response body: "Code: 81. ` +
				`DB::Exception: Database db does not exist. (UNKNOWN_DATABASE) (version 26.3.77.6 (official build))` + "\n" + `"`),
			want: unknownDatabase,
		},
		{
			name: "an HTTP 500 body states the code",
			err: errors.New(`failed to execute query "SHOW CREATE TABLE ` + "`db`.`gone`" + `": ` +
				`sendQuery: [HTTP 500] response body: "Code: 390. DB::Exception: Table db.gone doesn't exist. ` +
				`(CANNOT_GET_CREATE_TABLE_QUERY) (version 26.3.77.6 (official build))` + "\n" + `"`),
			want: cannotGetCreateTableQuery,
		},
		{
			name: "an error that states no code reads as none",
			err:  errors.New("connection reset by peer"),
			want: 0,
		},
		{
			// The body has to open with the frame: one that quotes a query
			// carrying the word Code does not state a code.
			name: "a code-shaped number inside quoted text is not a code",
			err:  errors.New(`[HTTP 500] response body: "DB::Exception: Syntax error at position 8 near 'Code: 81' (SYNTAX_ERROR)"`),
			want: 0,
		},
		{
			// The driver quotes the executed query into its own errors
			// (util.FormatErrorWithQuery), so a query text carrying `Code: 81.`
			// must not be read as the server's answer: it would turn a transport
			// failure into "the database was dropped".
			name: "a code-shaped number in the driver's own error text is not a code",
			err:  errors.New(`failed to execute query "SELECT 'Code: 81.'": connection reset by peer`),
			want: 0,
		},
		{
			// Same for an object name: SHOW CREATE interpolates the identifier
			// into the query text.
			name: "a code-shaped number in an object name is not a code",
			err:  errors.New("failed to execute query \"SHOW CREATE TABLE `db`.`Code: 390. x`\": connection refused"),
			want: 0,
		},
		{
			// The body's opening frame is the answer even when its own exception
			// message quotes another code later on.
			name: "the body's opening frame wins over a code quoted inside it",
			err: errors.New(`[HTTP 500] response body: "Code: 62. DB::Exception: Syntax error near 'Code: 81.' ` +
				`(SYNTAX_ERROR)"`),
			want: 62,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, engineErrorCode(tc.err))
		})
	}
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

	// A query text that carries `Code: 81.` is not a statement of the code: the
	// driver quotes the query into its own error, and only the HTTP body frame
	// states a server code. Reading it would delete a database's mirror on a
	// transport failure.
	reset := databaseNotExistError("db", errors.New(
		`failed to execute query "SELECT 'Code: 81.'": connection reset by peer`))
	require.NotEqual(t, common.NotFound, common.ErrorCode(reset))

	// Wrapped exceptions are still recognized.
	wrapped := databaseNotExistError("db", errors.Wrap(&clickhouse.Exception{Code: unknownDatabase}, "query failed"))
	require.Equal(t, common.NotFound, common.ErrorCode(wrapped))

	// The HTTP transport states the code in the body instead of a typed
	// exception, and the database is just as gone: the mirror has to record the
	// deletion there too.
	overHTTP := databaseNotExistError("db", errors.New(
		`failed to execute query "SELECT ...": [HTTP 404] response body: "Code: 81. `+
			`DB::Exception: Database db does not exist. (UNKNOWN_DATABASE)"`))
	require.Equal(t, common.NotFound, common.ErrorCode(overHTTP))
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

	// SHOW CREATE answers over HTTP with status 500 and the code in the body, so
	// the object is gone there too and the caller must drop its stored DDL
	// rather than record a failed read.
	require.True(t, objectGone(errors.New(
		`[HTTP 500] response body: "Code: 390. DB::Exception: Table db.gone doesn't exist. (CANNOT_GET_CREATE_TABLE_QUERY)"`)))

	// A failed read whose query text names an object containing `Code: 390.` is
	// not a gone object: only the HTTP body frame states the server's code.
	require.False(t, objectGone(errors.New(
		"failed to execute query \"SHOW CREATE TABLE `db`.`Code: 390. x`\": connection refused")))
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

// Every setting the operator states has to reach the server as the text they
// wrote, and a statement whose context carries no deadline needs the default
// server-side cap when they state none. clickhouse-go serializes a setting with
// fmt.Sprint on both transports, so passing the operator's text through
// unconverted is what the server reads; a regression that dropped the copy or
// the default would otherwise be silent.
func TestBuildOptionsSettings(t *testing.T) {
	t.Parallel()

	settingsFor := func(params map[string]string) clickhouse.Settings {
		t.Helper()
		opts, _, err := buildOptions(context.Background(), db.ConnectionConfig{
			DataSource: &storepb.DataSource{
				Host: "127.0.0.1", Port: "9000", Username: "default",
				ExtraConnectionParameters: params,
			},
		})
		require.NoError(t, err)
		return opts.Settings
	}

	settings := settingsFor(map[string]string{"max_threads": "2"})
	require.Equal(t, "2", settings["max_threads"], "the operator's text is sent verbatim")
	require.Equal(t, defaultMaxExecutionTime, settings["max_execution_time"],
		"a statement whose context carries no deadline still needs the default server-side cap")
	_, isSetting := settings[protocolParam]
	require.False(t, isSetting, "protocol selects the transport; it is not a server setting")

	// An explicit cap wins over the default.
	settings = settingsFor(map[string]string{"max_execution_time": "5"})
	require.Equal(t, "5", settings["max_execution_time"])
}

// clickhouse-go's native dial takes its Options.DialContext branch before it
// looks at Options.TLS (see `dial` in conn.go), so a data source that combines
// use_ssl with an SSH tunnel would send the password and every query in clear
// text from the bastion to the server. The driver has to encrypt the tunnel
// connection itself: the first byte the server receives is a TLS ClientHello
// (0x16), not a native ClickHouse packet.
func TestNativeTLSWrapsTheTunnelConnection(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	bastion := startTestBastion(t)
	probe := startTLSProbe(t)
	_, port, err := net.SplitHostPort(probe.addr)
	require.NoError(t, err)

	opts, sshClient, err := buildOptions(ctx, db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Host:                 "localhost",
			Port:                 port,
			Username:             "default",
			UseSsl:               true,
			VerifyTlsCertificate: true,
			SslCa:                probe.certPEM,
			SshHost:              bastion.host,
			SshPort:              bastion.port,
			SshHostKey:           ssh.FingerprintSHA256(bastion.hostKey),
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sshClient.Close() })

	// The library ignores Options.TLS for a DialContext connection, so leaving it
	// set would describe encryption that does not happen.
	require.Nil(t, opts.TLS, "the library does not apply Options.TLS to the tunnel branch")
	require.NotNil(t, opts.DialContext)

	conn, err := opts.DialContext(ctx, opts.Addr[0])
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	// A native client's first packet starts with 0x00; through the returned
	// connection it has to arrive inside the TLS record stream.
	_, err = conn.Write([]byte{0x00})
	require.NoError(t, err)

	result := <-probe.result
	require.NoError(t, result.err)
	require.Equal(t, byte(0x16), result.firstByte, "the server has to receive a TLS ClientHello")
	require.Equal(t, "localhost", result.sni, "the handshake has to be addressed to the data source's host, not the bastion")
}

// The HTTP transport is not affected by the native dial's defect: dialHttp hands
// Options.TLS to http.Transport.TLSClientConfig and also overrides DialContext,
// so the library keeps ownership of TLS there and the driver must not wrap the
// tunnel a second time.
//
// Looking at the options cannot show that a second layer is absent, so the guard
// drives one real HTTPS request through the tunnel and reads the first byte the
// server decrypts: the request's method, not the ClientHello of another
// handshake.
func TestHTTPTLSStaysWithTheLibraryWhenTunnelled(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	bastion := startTestBastion(t)
	probe := startTLSListenerProbe(t)
	_, port, err := net.SplitHostPort(probe.addr)
	require.NoError(t, err)

	opts, sshClient, err := buildOptions(ctx, db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Host:                      "127.0.0.1",
			Port:                      port,
			Username:                  "default",
			UseSsl:                    true,
			SshHost:                   bastion.host,
			SshPort:                   bastion.port,
			SshHostKey:                ssh.FingerprintSHA256(bastion.hostKey),
			ExtraConnectionParameters: map[string]string{"protocol": "https"},
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sshClient.Close() })

	require.Equal(t, clickhouse.HTTP, opts.Protocol)
	require.NotNil(t, opts.TLS, "the HTTP transport applies the TLS config itself")
	require.NotNil(t, opts.DialContext, "the connection still goes through the tunnel")

	// The probe never answers, so the request fails; the byte it saw is what the
	// assertion is about.
	database := clickhouse.OpenDB(opts)
	t.Cleanup(func() { _ = database.Close() })
	_ = database.PingContext(ctx)

	result := <-probe.result
	require.NoError(t, result.err)
	require.True(t, result.firstByte == 'P' || result.firstByte == 'G',
		"the decrypted stream has to start with the HTTP request's method, not a second TLS ClientHello; got %#x",
		result.firstByte)
}

// A TLS handshake that does not complete must release the tunnel connection: the
// SSH channel is a bastion session held against the instance's limit.
func TestTunnelDialClosesTheTunnelWhenTheHandshakeFails(t *testing.T) {
	t.Parallel()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		_ = conn.Close()
	}()

	rawConn, err := net.Dial("tcp", listener.Addr().String())
	require.NoError(t, err)
	raw := &trackedConn{Conn: rawConn}
	dial := func(context.Context, string, string) (net.Conn, error) {
		return raw, nil
	}

	conn, err := tunnelDial(dial, listener.Addr().String(), &tls.Config{InsecureSkipVerify: true})(context.Background(), listener.Addr().String())
	require.Error(t, err)
	require.Nil(t, conn)
	require.True(t, raw.closed.Load(), "the failed handshake has to close the tunnel connection")
}

// testBastion is an in-process SSH server that forwards direct-tcpip channels to
// the address the driver asks for, which is what a bastion does for the drivers.
type testBastion struct {
	host    string
	port    string
	hostKey ssh.PublicKey
	wg      sync.WaitGroup
	mu      sync.Mutex
	clients []*ssh.ServerConn
}

func startTestBastion(t *testing.T) *testBastion {
	t.Helper()

	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(privateKey)
	require.NoError(t, err)

	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	host, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)

	bastion := &testBastion{host: host, port: port, hostKey: signer.PublicKey()}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			bastion.wg.Add(1)
			go bastion.serve(conn, config)
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		bastion.mu.Lock()
		for _, client := range bastion.clients {
			_ = client.Close()
		}
		bastion.mu.Unlock()
		done := make(chan struct{})
		go func() {
			bastion.wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})
	return bastion
}

func (b *testBastion) serve(conn net.Conn, config *ssh.ServerConfig) {
	defer b.wg.Done()
	serverConn, chans, reqs, err := ssh.NewServerConn(conn, config)
	if err != nil {
		_ = conn.Close()
		return
	}
	b.mu.Lock()
	b.clients = append(b.clients, serverConn)
	b.mu.Unlock()
	defer func() { _ = serverConn.Close() }()

	go ssh.DiscardRequests(reqs)
	for newChannel := range chans {
		go forwardTestChannel(newChannel)
	}
}

func forwardTestChannel(newChannel ssh.NewChannel) {
	if newChannel.ChannelType() != "direct-tcpip" {
		_ = newChannel.Reject(ssh.UnknownChannelType, "only direct-tcpip is supported")
		return
	}
	var payload struct {
		DestAddr   string
		DestPort   uint32
		OriginAddr string
		OriginPort uint32
	}
	if err := ssh.Unmarshal(newChannel.ExtraData(), &payload); err != nil {
		_ = newChannel.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	target, err := net.Dial("tcp", net.JoinHostPort(payload.DestAddr, strconv.Itoa(int(payload.DestPort))))
	if err != nil {
		_ = newChannel.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	channel, channelReqs, err := newChannel.Accept()
	if err != nil {
		_ = target.Close()
		return
	}
	go ssh.DiscardRequests(channelReqs)
	go func() {
		defer channel.Close()
		defer target.Close()
		_, _ = io.Copy(target, channel)
	}()
	go func() {
		defer channel.Close()
		defer target.Close()
		_, _ = io.Copy(channel, target)
	}()
}

// tlsProbe is a one-shot TLS server. It reports the first byte the client sent,
// which is 0x16 for a TLS ClientHello, and the handshake's SNI.
type tlsProbe struct {
	addr    string
	certPEM string
	result  chan tlsProbeResult
}

type tlsProbeResult struct {
	firstByte byte
	sni       string
	err       error
}

func startTLSProbe(t *testing.T) *tlsProbe {
	t.Helper()

	cert, certPEM := testTLSCertificate(t)
	listener, err := net.Listen("tcp", "localhost:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	probe := &tlsProbe{
		addr:    listener.Addr().String(),
		certPEM: certPEM,
		result:  make(chan tlsProbeResult, 1),
	}
	var sni string
	config := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			sni = hello.ServerName
			return nil, nil
		},
	}
	go func() {
		raw, err := listener.Accept()
		if err != nil {
			probe.result <- tlsProbeResult{err: err}
			return
		}
		defer func() { _ = raw.Close() }()
		_ = raw.SetReadDeadline(time.Now().Add(10 * time.Second))

		var first [1]byte
		if _, err := io.ReadFull(raw, first[:]); err != nil {
			probe.result <- tlsProbeResult{err: err}
			return
		}
		// A first byte other than 0x16 is not a TLS handshake, so there is
		// nothing to complete; report what arrived instead of waiting out the
		// handshake deadline.
		if first[0] != 0x16 {
			probe.result <- tlsProbeResult{firstByte: first[0]}
			return
		}
		conn := tls.Server(&prefixConn{Conn: raw, prefix: first[:]}, config)
		if err := conn.HandshakeContext(context.Background()); err != nil {
			probe.result <- tlsProbeResult{firstByte: first[0], sni: sni, err: err}
			return
		}
		// One application byte proves the native protocol travels inside the TLS
		// record stream.
		var app [1]byte
		_ = raw.SetReadDeadline(time.Now().Add(10 * time.Second))
		if _, err := io.ReadFull(conn, app[:]); err != nil {
			probe.result <- tlsProbeResult{firstByte: first[0], sni: sni, err: err}
			return
		}
		probe.result <- tlsProbeResult{firstByte: first[0], sni: sni}
	}()
	return probe
}

// tlsListenerProbe is a one-shot TLS server that reports the first byte of the
// application stream the client wrote after the handshake. The listener decrypts
// for the test, so a connection encrypted twice shows up as 0x16 (the second
// handshake's ClientHello) instead of the application's first byte.
type tlsListenerProbe struct {
	addr   string
	result chan tlsProbeResult
}

func startTLSListenerProbe(t *testing.T) *tlsListenerProbe {
	t.Helper()

	cert, _ := testTLSCertificate(t)
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	listener := tls.NewListener(raw, &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	})
	t.Cleanup(func() { _ = listener.Close() })

	probe := &tlsListenerProbe{addr: listener.Addr().String(), result: make(chan tlsProbeResult, 1)}
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			probe.result <- tlsProbeResult{err: err}
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		var app [1]byte
		if _, err := io.ReadFull(conn, app[:]); err != nil {
			probe.result <- tlsProbeResult{err: err}
			return
		}
		probe.result <- tlsProbeResult{firstByte: app[0]}
	}()
	return probe
}

// prefixConn replays the byte read to detect the ClientHello before the TLS
// server consumes the stream.
type prefixConn struct {
	net.Conn
	prefix []byte
}

func (c *prefixConn) Read(p []byte) (int, error) {
	if len(c.prefix) > 0 {
		n := copy(p, c.prefix)
		c.prefix = c.prefix[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}

func testTLSCertificate(t *testing.T) (tls.Certificate, string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	return cert, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

type trackedConn struct {
	net.Conn
	closed atomic.Bool
}

func (c *trackedConn) Close() error {
	c.closed.Store(true)
	return c.Conn.Close()
}
