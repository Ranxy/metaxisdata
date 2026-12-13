package clickhouse

import (
	"context"
	"strings"

	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
	"github.com/Ranxy/metaxisdata/backend/plugin/db/util"
)

var _ db.ObjectDefinitionReader = (*Driver)(nil)

// GetObjectDefinition returns the server's own DDL for an object.
//
// The registry's metadata cannot express what ClickHouse puts around a table —
// the engine's arguments, ORDER BY / PARTITION BY / TTL, codecs, projections —
// so a definition read from the server is the only exact answer; reconstructing
// one from the metadata would lose all of it.
//
// schema is unused deliberately: ClickHouse has exactly one namespace per
// database and the driver is connected to it, so d.databaseName names the
// container. The parameter exists for engines with several schemas per database.
func (d *Driver) GetObjectDefinition(ctx context.Context, objectType storepb.MetaType, _ string, name string) (string, bool, error) {
	switch objectType {
	case storepb.MetaType_TABLE, storepb.MetaType_VIEW, storepb.MetaType_MATERIALIZED_VIEW:
		// ClickHouse answers SHOW CREATE TABLE for a view and a materialized view
		// too, so one statement covers all three object types.
	default:
		return "", false, nil
	}

	query := "SHOW CREATE TABLE " + quoteIdentifier(d.databaseName) + "." + quoteIdentifier(name)
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		if objectGone(err) {
			// The object vanished after it was listed; report it as having no
			// definition so the caller drops any stored one.
			return "", false, nil
		}
		return "", false, util.FormatErrorWithQuery(err, query)
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return "", false, err
	}
	definitionIndex := statementColumnIndex(columns)
	if definitionIndex < 0 {
		return "", false, errors.Errorf("query %q returned no statement column (columns: %v)", query, columns)
	}

	var definition string
	for rows.Next() {
		dests := make([]any, len(columns))
		for i := range dests {
			if i == definitionIndex {
				dests[i] = &definition
				continue
			}
			dests[i] = new(any)
		}
		if err := rows.Scan(dests...); err != nil {
			return "", false, err
		}
	}
	if err := rows.Err(); err != nil {
		return "", false, util.FormatErrorWithQuery(err, query)
	}
	if definition == "" {
		return "", false, nil
	}
	// The DDL lands in a PostgreSQL TEXT column, which rejects U+0000 just like
	// jsonb, so a secret or comment carrying one is dropped rather than failing
	// the write.
	return sanitizeNUL(definition), true, nil
}

// statementColumnIndex locates the column holding the DDL. ClickHouse names it
// "statement", but the column is found by name rather than by position because a
// future release that adds a column would otherwise shift it silently.
func statementColumnIndex(columns []string) int {
	for i, column := range columns {
		if strings.EqualFold(strings.TrimSpace(column), "statement") {
			return i
		}
	}
	if len(columns) == 1 {
		return 0
	}
	return -1
}
