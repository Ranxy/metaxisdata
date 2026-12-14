package hive

import (
	"context"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/plugin/db"
)

var _ db.ReadOnlyQueryer = (*Driver)(nil)

// QueryReadOnly runs one read-only statement. Hive has no client transaction, so
// the shared RunReadOnlyQuery cannot be used here: it opens a transaction and
// HiveServer2 4.0 refuses BEGIN. The read-only guarantee is therefore the
// compiler's SELECT-only statement plus the account's own grants, the same
// trade-off the StarRocks driver documents.
func (d *Driver) QueryReadOnly(ctx context.Context, query string, args []any, opts db.QueryOptions) (*db.QueryResult, error) {
	// Hive has no bind variables: it would receive the placeholders themselves. A
	// caller that bound an argument gets an error instead of a statement the server
	// rejects for a reason it cannot explain.
	if len(args) > 0 {
		return nil, errors.New("Hive does not support bound query parameters; compile the statement with its literals instead")
	}
	return db.RunReadOnlyQueryWithoutTransaction(ctx, d.db, query, opts)
}
