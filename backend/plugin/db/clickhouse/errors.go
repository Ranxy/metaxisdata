package clickhouse

import (
	"errors"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// The server exception codes this driver classifies. The message text is not
// stable across releases, so a code is the only reliable discriminator.
const (
	// unknownDatabase is UNKNOWN_DATABASE: the named database does not exist.
	unknownDatabase int32 = 81
	// unknownTable is UNKNOWN_TABLE: the object is gone.
	unknownTable int32 = 60
	// cannotGetCreateTableQuery is what SHOW CREATE raises for an object that was
	// dropped after it was listed.
	cannotGetCreateTableQuery int32 = 390
	// accessDenied is ACCESS_DENIED: the account may not read the object. A
	// system table such as system.parts or system.data_skipping_indices needs an
	// explicit GRANT SELECT ON system.<table>; an account holding only the user
	// database's rows gets this code for them.
	accessDenied int32 = 497
)

// engineErrorCode returns the server exception code carried by err, or 0 when
// err did not come from the server.
func engineErrorCode(err error) int32 {
	var engineError *clickhouse.Exception
	if errors.As(err, &engineError) {
		return engineError.Code
	}
	return 0
}

// objectGone reports whether err means the object no longer exists, which a
// definition read reports as "this engine has no definition for it" rather than
// as a failure.
func objectGone(err error) bool {
	switch engineErrorCode(err) {
	case unknownTable, cannotGetCreateTableQuery:
		return true
	default:
		return false
	}
}

// permissionDenied reports whether err means the account may not read the
// object. Unlike a missing object, this is a deployment's grant to fix, so the
// sync reports it where an operator looks rather than only in the debug log.
func permissionDenied(err error) bool {
	return engineErrorCode(err) == accessDenied
}

// databaseNotExistError turns "the database is gone" into the not-found shape
// SyncDBSchema's contract requires, so a caller mirroring the target's inventory
// can tell a dropped database from a permission or connectivity failure. Every
// other error is returned unchanged.
func databaseNotExistError(databaseName string, err error) error {
	if err == nil {
		return nil
	}
	if engineErrorCode(err) == unknownDatabase {
		return common.Errorf(common.NotFound, "database %q not found", databaseName)
	}
	return err
}
