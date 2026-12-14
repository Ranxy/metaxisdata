package hive

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// The fake below answers a Hive schema sync's three statements from a script, so the
// sync's decisions can be tested without a server: which failure skips one object,
// which one fails the database, and which objects reach the result.

const (
	fakeDatabase = "hive_dev"
	fakeDescribe = "DESCRIBE FORMATTED `" + fakeDatabase + "`."
)

// fakeAnswer is one statement's answer: its columns and rows, or the error the
// server answered instead.
type fakeAnswer struct {
	columns []string
	rows    [][]driver.Value
	err     error
}

// fakeHiveScript maps each statement the sync issues onto its answer.
type fakeHiveScript map[string]fakeAnswer

type fakeHiveDriver struct{ script fakeHiveScript }

func (d *fakeHiveDriver) Open(string) (driver.Conn, error) {
	return &fakeHiveConn{script: d.script}, nil
}

type fakeHiveConn struct {
	script fakeHiveScript
}

func (*fakeHiveConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare is not supported by the fake driver")
}

func (*fakeHiveConn) Close() error { return nil }

func (*fakeHiveConn) Begin() (driver.Tx, error) {
	return nil, errors.New("Hive has no client transaction")
}

func (c *fakeHiveConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	answer, ok := c.script[query]
	if !ok {
		return nil, fmt.Errorf("the fake driver has no answer for %q", query)
	}
	if answer.err != nil {
		return nil, answer.err
	}
	return &fakeHiveRows{answer: answer}, nil
}

type fakeHiveRows struct {
	answer fakeAnswer
	index  int
}

func (r *fakeHiveRows) Columns() []string { return r.answer.columns }

func (*fakeHiveRows) Close() error { return nil }

func (r *fakeHiveRows) Next(dest []driver.Value) error {
	if r.index >= len(r.answer.rows) {
		return io.EOF
	}
	copy(dest, r.answer.rows[r.index])
	r.index++
	return nil
}

var fakeHiveSequence atomic.Int64

// syncDriver opens a Hive driver over the fake server, on the database the script
// describes.
func syncDriver(t *testing.T, script fakeHiveScript) *Driver {
	t.Helper()

	name := fmt.Sprintf("hive-fake-%s-%d", t.Name(), fakeHiveSequence.Add(1))
	sql.Register(name, &fakeHiveDriver{script: script})
	database, err := sql.Open(name, "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	return &Driver{db: database, databaseName: fakeDatabase}
}

// databaseAnswer is the one row DESCRIBE DATABASE states.
func databaseAnswer(comment, owner string) fakeAnswer {
	return fakeAnswer{
		columns: []string{"db_name", "comment", "location", "managedlocation", "owner_name", "owner_type", "connector_name", "remote_dbname"},
		rows:    [][]driver.Value{{fakeDatabase, comment, "file:/opt/hive/data/warehouse/hive_dev.db", nil, owner, "USER", "hive", nil}},
	}
}

// tableNamesAnswer is the single-column answer SHOW TABLES states.
func tableNamesAnswer(names ...string) fakeAnswer {
	rows := make([][]driver.Value, 0, len(names))
	for _, name := range names {
		rows = append(rows, []driver.Value{name})
	}
	return fakeAnswer{columns: []string{"tab_name"}, rows: rows}
}

// describeAnswer is one DESCRIBE FORMATTED answer, built from the same fixture rows
// the parser tests use.
func describeAnswer(rows ...describeRow) fakeAnswer {
	values := make([][]driver.Value, 0, len(rows))
	for _, row := range rows {
		values = append(values, []driver.Value{nullValue(row.name), nullValue(row.dataType), nullValue(row.comment)})
	}
	return fakeAnswer{columns: []string{"col_name", "data_type", "comment"}, rows: values}
}

// nullValue renders a cell the way the driver hands it to database/sql: a string, or
// nil for the SQL NULL the server answers.
func nullValue(value sql.NullString) driver.Value {
	if !value.Valid {
		return nil
	}
	return value.String
}

// tableScript is the script of a database holding the named objects, each with the
// answer the caller gives it.
func tableScript(names []string, answers map[string]fakeAnswer) fakeHiveScript {
	script := fakeHiveScript{
		"DESCRIBE DATABASE `" + fakeDatabase + "`": databaseAnswer("", "root"),
		"SHOW TABLES IN `" + fakeDatabase + "`":    tableNamesAnswer(names...),
	}
	for name, answer := range answers {
		script[fakeDescribe+"`"+name+"`"] = answer
	}
	return script
}

// managedTableAnswer is a complete DESCRIBE FORMATTED answer for one base table.
func managedTableAnswer(tableType string) fakeAnswer {
	return describeAnswer(
		columnRow("id", "bigint", ""),
		blockRow("# Detailed Table Information"),
		fieldRow("Owner:", "root"),
		fieldRow("Table Type:", tableType),
		blockRow("Table Parameters:"),
		parameterRow("numRows", "0"),
		blockRow("# Storage Information"),
		fieldRow("SerDe Library:", "org.apache.hadoop.hive.serde2.lazy.LazySimpleSerDe"),
	)
}

// TestSyncDBSchemaSkipsTheObjectsItCannotRead pins the degradation the sync owes a
// database: an object the account may not describe, one whose read ran out of time
// and one that was dropped between the listing and the read are each skipped, and
// every other object still reaches the snapshot. Failing the database here wrote
// nothing at all and left the scheduler retrying.
func TestSyncDBSchemaSkipsTheObjectsItCannotRead(t *testing.T) {
	t.Parallel()

	driver := syncDriver(t, tableScript(
		[]string{"orders", "secret_orders", "slow_orders", "vanished_orders"},
		map[string]fakeAnswer{
			"orders": managedTableAnswer(managedTableType),
			"secret_orders": {err: fakeServerError{
				error:     errors.New("Error while executing query: TStatus({ErrorCode:0xc000})"),
				Message:   "Permission denied: user=etl, access=DESCRIBE, table=hive_dev.secret_orders",
				ErrorCode: 40000,
			}},
			"slow_orders":     {err: context.DeadlineExceeded},
			"vanished_orders": {err: fakeServerError{error: errors.New("TStatus({ErrorCode:0xc000})"), Message: "Table not found 'vanished_orders'", ErrorCode: errTableNotExist}},
		},
	))

	metadata, err := driver.SyncDBSchema(context.Background())
	require.NoError(t, err)
	require.Len(t, metadata.GetSchemas(), 1)
	tables := metadata.GetSchemas()[0].GetTables()
	require.Len(t, tables, 1)
	require.Equal(t, "orders", tables[0].GetName())
}

// TestObjectSkipReasonTellsAPerObjectTimeoutFromTheDatabaseDeadline pins which timeout
// degrades to one skipped object and which fails the database. The sync path carries no
// per-object deadline, so a timeout on a live context belongs to the object being read,
// while the same error on an expired context is the database's budget running out:
// skipping those objects would return a truncated snapshot, and the diff against it
// deletes every object the sync did not read.
func TestObjectSkipReasonTellsAPerObjectTimeoutFromTheDatabaseDeadline(t *testing.T) {
	t.Parallel()

	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	t.Cleanup(cancel)

	cases := []struct {
		name string
		ctx  context.Context
		err  error
		skip bool
	}{
		{
			name: "an object whose own read timed out is skipped",
			ctx:  context.Background(),
			err:  context.DeadlineExceeded,
			skip: true,
		},
		{
			name: "the database's expired deadline fails the sync",
			ctx:  expired,
			err:  context.DeadlineExceeded,
			skip: false,
		},
		{
			name: "an object the server will not describe is skipped",
			ctx:  context.Background(),
			err: fakeServerError{
				error:     errors.New("Error while executing query: TStatus({ErrorCode:0xc000})"),
				Message:   "Permission denied: user=etl, access=DESCRIBE, table=hive_dev.orders",
				ErrorCode: 40000,
			},
			skip: true,
		},
		{
			name: "a transport failure fails the sync",
			ctx:  context.Background(),
			err:  errors.New("gohive connect: dial tcp 127.0.0.1:10000: connect: connection refused"),
			skip: false,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			_, skip := objectSkipReason(testCase.ctx, testCase.err)
			require.Equal(t, testCase.skip, skip)
		})
	}
}

// TestSyncDBSchemaFailsOnABrokenConnection pins the other side of the decision: a
// failure that is not about one object — here the connection itself — fails the
// database instead of writing a partial snapshot, because the diff against a partial
// snapshot deletes every object it does not list.
func TestSyncDBSchemaFailsOnABrokenConnection(t *testing.T) {
	t.Parallel()

	driver := syncDriver(t, tableScript(
		[]string{"orders", "customers"},
		map[string]fakeAnswer{
			"orders":    managedTableAnswer(managedTableType),
			"customers": {err: errors.New("gohive connect: dial tcp 127.0.0.1:10000: connect: connection refused")},
		},
	))

	metadata, err := driver.SyncDBSchema(context.Background())
	require.ErrorContains(t, err, "connection refused")
	require.Nil(t, metadata)
}

// TestSyncDBSchemaFailsOnAMalformedAnswer pins that an incomplete DESCRIBE FORMATTED
// is neither skipped nor guessed: every answer states a Table Type, so one without
// it means the answer cannot be trusted, and dropping the object would delete it
// from the registry.
func TestSyncDBSchemaFailsOnAMalformedAnswer(t *testing.T) {
	t.Parallel()

	driver := syncDriver(t, tableScript(
		[]string{"orders", "truncated"},
		map[string]fakeAnswer{
			"orders": managedTableAnswer(managedTableType),
			// The answer stops before the Detailed Table Information block.
			"truncated": describeAnswer(columnRow("id", "bigint", "")),
		},
	))

	metadata, err := driver.SyncDBSchema(context.Background())
	require.ErrorContains(t, err, `"hive_dev"."truncated"`)
	require.ErrorContains(t, err, "without a Table Type")
	require.Nil(t, metadata)
}

// TestSyncDBSchemaKeepsATableNamedWithATrailingDoubleUnderscore pins the removal of
// the legacy index filter. Hive 4 removed CREATE INDEX, so a name ending in `__` is
// an ordinary user table — confirmed on a live 4.0.1 server, where
// `CREATE TABLE t_trailing__ ...` is accepted and SHOW TABLES lists it — and the old
// filter deleted it from the registry without a log.
func TestSyncDBSchemaKeepsATableNamedWithATrailingDoubleUnderscore(t *testing.T) {
	t.Parallel()

	driver := syncDriver(t, tableScript(
		[]string{"orders", "t_trailing__"},
		map[string]fakeAnswer{
			"orders":       managedTableAnswer(managedTableType),
			"t_trailing__": managedTableAnswer(managedTableType),
		},
	))

	metadata, err := driver.SyncDBSchema(context.Background())
	require.NoError(t, err)
	tables := metadata.GetSchemas()[0].GetTables()
	require.Len(t, tables, 2)
	require.Equal(t, "t_trailing__", tables[1].GetName())
}

// TestSyncDBSchemaSkipsATableTypeItDoesNotModel pins that an object whose kind this
// build has no list for — a type a future server adds, or the legacy index table —
// stays out of the snapshot without failing the database around it.
func TestSyncDBSchemaSkipsATableTypeItDoesNotModel(t *testing.T) {
	t.Parallel()

	driver := syncDriver(t, tableScript(
		[]string{"orders", "future_object"},
		map[string]fakeAnswer{
			"orders":        managedTableAnswer(managedTableType),
			"future_object": managedTableAnswer("SOMETHING_NEW"),
		},
	))

	metadata, err := driver.SyncDBSchema(context.Background())
	require.NoError(t, err)
	tables := metadata.GetSchemas()[0].GetTables()
	require.Len(t, tables, 1)
	require.Equal(t, "orders", tables[0].GetName())
}

// TestSyncDBSchemaReportsAMissingDatabaseAsNotFound pins the hard contract the skip
// rule must not weaken: a database the target no longer has is NotFound, so the
// caller hides the row instead of retrying it, and it is not a per-object skip.
func TestSyncDBSchemaReportsAMissingDatabaseAsNotFound(t *testing.T) {
	t.Parallel()

	for _, query := range []string{
		"DESCRIBE DATABASE `" + fakeDatabase + "`",
		"SHOW TABLES IN `" + fakeDatabase + "`",
	} {
		script := fakeHiveScript{
			"DESCRIBE DATABASE `" + fakeDatabase + "`": databaseAnswer("", "root"),
			"SHOW TABLES IN `" + fakeDatabase + "`":    tableNamesAnswer(),
		}
		script[query] = fakeAnswer{err: fakeServerError{
			error:     errors.New("TStatus({ErrorCode:0xc000})"),
			Message:   "Database does not exist: " + fakeDatabase,
			ErrorCode: errDatabaseNotExist,
		}}

		driver := syncDriver(t, script)
		_, err := driver.SyncDBSchema(context.Background())
		require.Equal(t, common.NotFound, common.ErrorCode(err))
	}
}
