package hive

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/plugin/db"
	dbmysql "github.com/Ranxy/metaxisdata/backend/plugin/db/mysql"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

var _ db.ObjectDefinitionReader = (*Driver)(nil)

// GetObjectDefinition returns the server's own DDL for an object. Hive's DDL
// carries the storage format, the partitioning, the location and the table
// properties that the registry metadata does not model, so it comes from the
// server instead of being reconstructed from metadata.
//
// schema is unused deliberately: Hive has one schema per database and the driver
// is opened on that database, so d.databaseName already names the container.
func (d *Driver) GetObjectDefinition(ctx context.Context, objectType storepb.MetaType, _ string, name string) (string, bool, error) {
	switch objectType {
	case storepb.MetaType_TABLE, storepb.MetaType_VIEW, storepb.MetaType_MATERIALIZED_VIEW:
	default:
		return "", false, nil
	}
	databaseName := d.databaseName
	if databaseName == "" {
		databaseName = defaultDatabase
	}
	query := fmt.Sprintf("SHOW CREATE TABLE %s.%s", dbmysql.QuoteIdentifier(databaseName), dbmysql.QuoteIdentifier(name))
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		// The object vanished after it was listed; reporting it as having no
		// definition lets the caller drop the one it stored.
		if code, _, ok := serverError(err); ok && (code == errTableNotExist || code == errDatabaseNotExist) {
			return "", false, nil
		}
		return "", false, formatQueryError(query, err)
	}
	defer rows.Close()

	// The statement comes back split across rows, one row per line of the DDL and
	// all of them in one column; joining them is what makes the definition read as
	// the HiveQL the server accepted.
	var lines []string
	for rows.Next() {
		var line sql.NullString
		if err := rows.Scan(&line); err != nil {
			return "", false, errors.Wrapf(err, "failed to scan a row of %q", query)
		}
		if line.Valid {
			lines = append(lines, line.String)
		}
	}
	if err := rows.Err(); err != nil {
		return "", false, errors.Wrapf(err, "failed to read %q", query)
	}
	definition := strings.TrimSpace(strings.Join(lines, "\n"))
	if definition == "" {
		return "", false, nil
	}
	return sanitizeCatalogString(definition), true, nil
}

// sanitizeCatalogString removes the bytes a PostgreSQL text column cannot store.
// One NUL byte would fail the write for every object of the database.
func sanitizeCatalogString(value string) string {
	if !strings.ContainsRune(value, '\x00') {
		return value
	}
	return strings.ReplaceAll(value, "\x00", "")
}
