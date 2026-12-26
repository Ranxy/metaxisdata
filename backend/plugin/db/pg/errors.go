package pg

import (
	"errors"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/common"

	"github.com/jackc/pgx/v5/pgconn"
)

// invalidCatalogName is PostgreSQL's SQLSTATE for "database does not exist".
const invalidCatalogName = "3D000"

// databaseNotExistError maps the engine's own "this database does not exist"
// error onto common.NotFound. Opening a driver is lazy, so a dropped database
// fails on the first query with a connect error carrying this SQLSTATE rather
// than the caller's own catalog check; a caller that mirrors the target needs
// to tell that apart from a permission or connectivity failure, which is not
// evidence that the database is gone.
func databaseNotExistError(databaseName string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == invalidCatalogName {
		return common.Errorf(common.NotFound, "database %q not found", databaseName)
	}
	return err
}

// isSchemaObservationRaceError reports an error a catalog read hits because an
// object changed while it was read. PostgreSQL resolves names and opens objects
// in the live catalog from its definition helpers and regclass casts even inside
// a repeatable-read transaction, so an object dropped or renamed after the
// snapshot surfaces here instead of in the values the snapshot rows return.
// SyncDBSchema reads the catalog again from a fresh snapshot for these errors.
func isSchemaObservationRaceError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errSchemaObservationRaced) {
		return true
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	switch pgErr.Code {
	case "42P01", "42704", "42883":
		// A name lookup no longer finds the relation, type or function the
		// snapshot listed.
		return true
	case "XX000":
		// Deparse helpers open the object by OID in the live catalog; a dropped
		// object fails there with "could not open relation with OID" or "cache
		// lookup failed for ...".
		return strings.Contains(pgErr.Message, "could not open relation") ||
			strings.Contains(pgErr.Message, "cache lookup failed") ||
			strings.Contains(pgErr.Message, "tuple concurrently updated")
	}
	return false
}
