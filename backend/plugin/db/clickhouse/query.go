package clickhouse

import (
	"context"

	"github.com/Ranxy/metaxisdata/backend/plugin/db"
)

var _ db.ReadOnlyQueryer = (*Driver)(nil)

// QueryReadOnly implements db.ReadOnlyQueryer on the ClickHouse driver.
//
// The read-only transaction RunReadOnlyQuery opens is best-effort here, the way
// it is on the MySQL-wire engines: ClickHouse has no transactional read, and its
// Go client accepts the option without doing anything with it. The guarantees
// that do hold are the SELECT-only statement the rule compiler produces and the
// read-only account the data source is expected to hold.
//
// There is deliberately no server-side timeout hook of our own: setting
// max_execution_time inside the read-only transaction cannot bound the statement
// that follows it. A per-query setting overrides the session's, and
// clickhouse-go sends two: Options.Settings (which includes
// defaultMaxExecutionTime) on every query, and, when the context carries a
// deadline more than a second away, max_execution_time equal to the remaining
// seconds plus five (queryOptions in context.go). A `SET` in the transaction is
// therefore dead code. Measured on 26.3.77.6, a session `SET
// max_execution_time = 1` followed by the driver's per-query setting let
// `SELECT sleep(2)` run to completion, and a probe with a 15-second context
// deadline sent `max_execution_time=19`.
//
// The server-side bound is therefore the caller's context deadline plus the
// library's five-second grace when it set one, and defaultMaxExecutionTime when
// the context is unbounded; the client deadline is what reports a timeout.
// Making a hook of our own work would mean appending a SETTINGS clause to the
// caller's statement, which the read-only contract does not do.
func (d *Driver) QueryReadOnly(ctx context.Context, query string, args []any, opts db.QueryOptions) (*db.QueryResult, error) {
	return db.RunReadOnlyQuery(ctx, d.db, query, args, opts, db.ReadOnlyQueryHooks{})
}
