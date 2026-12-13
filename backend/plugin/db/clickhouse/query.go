package clickhouse

import (
	"context"
	"database/sql"
	"fmt"
	"time"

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
func (d *Driver) QueryReadOnly(ctx context.Context, query string, args []any, opts db.QueryOptions) (*db.QueryResult, error) {
	return db.RunReadOnlyQuery(ctx, d.db, query, args, opts, readOnlyQueryHooks(opts.Timeout))
}

// serverSideTimeoutGrace is how much later than the client deadline the
// server-side statement cap is armed, for the reason the MySQL driver states:
// arming both timers at the same instant makes the timeout report a race, and the
// contract promises a deadline error rather than a truncated result. The client
// deadline is the authority; the cap only bounds work the server keeps doing
// after the client stops waiting.
const serverSideTimeoutGrace = time.Second

// readOnlyQueryHooks bounds a statement server-side with ClickHouse's
// max_execution_time setting.
//
// A failure to set it is ignored on purpose: a login without the SET privilege
// still runs its query, with the client deadline as the only guard, instead of
// losing a result it was allowed to have.
func readOnlyQueryHooks(timeout time.Duration) db.ReadOnlyQueryHooks {
	if timeout <= 0 {
		return db.ReadOnlyQueryHooks{}
	}
	seconds := (timeout + serverSideTimeoutGrace).Seconds()
	return db.ReadOnlyQueryHooks{
		Prepare: func(ctx context.Context, tx *sql.Tx) error {
			_, _ = tx.ExecContext(ctx, fmt.Sprintf("SET max_execution_time = %g", seconds))
			return nil
		},
		Cleanup: func(ctx context.Context, tx *sql.Tx) {
			// The setting is session-scoped, so leaving it set would cap later
			// queries that reuse this pooled connection.
			_, _ = tx.ExecContext(ctx, "SET max_execution_time = 0")
		},
	}
}
