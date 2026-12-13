package clickhouse

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
	"github.com/Ranxy/metaxisdata/backend/plugin/db/util"
)

// ClickHouse names the kind of a catalog object in system.tables.engine. A view
// and a materialized view are the two the registry models separately; every
// other engine (MergeTree, Log, Memory, Distributed, Dictionary, ...) is a
// table.
const (
	engineView             = "View"
	engineMaterializedView = "MaterializedView"
)

// SyncInstance syncs the instance.
func (d *Driver) SyncInstance(ctx context.Context) (*db.InstanceMetadata, error) {
	version, err := d.getVersion(ctx)
	if err != nil {
		return nil, err
	}

	const query = "SELECT name FROM system.databases ORDER BY name"
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, util.FormatErrorWithQuery(err, query)
	}
	defer rows.Close()

	var databases []*storepb.DatabaseSchemaMetadata
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		// The server's own catalogs are excluded by name: 22 objects under
		// `system` are ordinary MergeTree tables, so their engine cannot tell
		// them from a user's.
		if systemDatabase(name) {
			continue
		}
		databases = append(databases, &storepb.DatabaseSchemaMetadata{Name: sanitizeNUL(name)})
	}
	if err := rows.Err(); err != nil {
		return nil, util.FormatErrorWithQuery(err, query)
	}

	return &db.InstanceMetadata{
		Version:   sanitizeNUL(version),
		Databases: databases,
	}, nil
}

// SyncDBSchema syncs a single database. A database the target no longer has is
// reported as common.NotFound, which is what tells a caller mirroring the
// target's inventory apart from a permission or connectivity failure.
func (d *Driver) SyncDBSchema(ctx context.Context) (metadata *storepb.DatabaseSchemaMetadata, err error) {
	defer func() {
		if err != nil {
			err = databaseNotExistError(d.databaseName, err)
		}
	}()

	columns, err := d.syncColumns(ctx)
	if err != nil {
		return nil, err
	}

	// ClickHouse has no schema level, so the database is the metadata layer's
	// database and the single schema is unnamed — the same shape the MySQL family
	// produces, which is what the GUID builder, the OpenLineage resolver and the
	// data-quality target resolver already understand.
	schemaMetadata := &storepb.SchemaMetadata{Name: ""}
	if err := d.syncObjects(ctx, schemaMetadata, columns); err != nil {
		return nil, err
	}

	return &storepb.DatabaseSchemaMetadata{
		Name:    sanitizeNUL(d.databaseName),
		Schemas: []*storepb.SchemaMetadata{schemaMetadata},
	}, nil
}

// syncColumns reads every column of the database, grouped by object name.
//
// information_schema.columns is the source rather than system.columns because
// only it states nullability as a boolean: system.columns has no is_nullable, and
// deriving it from the type spelling would misread LowCardinality(Nullable(...))
// or Array(Nullable(...)). Its data_type is byte-identical to system.columns.type,
// which is the spelling the data-quality type tables match on.
func (d *Driver) syncColumns(ctx context.Context) (map[string][]*storepb.ColumnMetadata, error) {
	const query = `
		SELECT
			table_name,
			column_name,
			ordinal_position,
			column_default,
			is_nullable,
			data_type,
			column_comment,
			extra
		FROM information_schema.columns
		WHERE table_schema = ?
		ORDER BY table_name, ordinal_position`
	rows, err := d.db.QueryContext(ctx, query, d.databaseName)
	if err != nil {
		return nil, util.FormatErrorWithQuery(err, query)
	}
	defer rows.Close()

	columns := make(map[string][]*storepb.ColumnMetadata)
	for rows.Next() {
		var (
			tableName, columnName, columnType, comment, extra string
			position                                          int32
			defaultExpression                                 sql.NullString
			nullable                                          uint8
		)
		if err := rows.Scan(&tableName, &columnName, &position, &defaultExpression,
			&nullable, &columnType, &comment, &extra); err != nil {
			return nil, err
		}
		columns[tableName] = append(columns[tableName], newColumnMetadata(
			columnName, position, defaultExpression, nullable == 1, columnType, comment, extra))
	}
	if err := rows.Err(); err != nil {
		return nil, util.FormatErrorWithQuery(err, query)
	}
	return columns, nil
}

// newColumnMetadata builds one column from an information_schema.columns row.
// It is a function of the row rather than inline code so the field mapping — in
// particular nullability and the generated-column flag the registry stores — is
// testable without a database.
func newColumnMetadata(name string, position int32, defaultExpression sql.NullString, nullable bool, columnType, comment, extra string) *storepb.ColumnMetadata {
	column := &storepb.ColumnMetadata{
		Name:     sanitizeNUL(name),
		Position: position,
		Nullable: nullable,
		Type:     sanitizeNUL(columnType),
		Comment:  sanitizeNUL(comment),
	}
	expression := ""
	if defaultExpression.Valid {
		expression = sanitizeNUL(defaultExpression.String)
	}
	// ClickHouse reports a computed column in `extra` and its expression in
	// column_default, where a plain default also lands. A MATERIALIZED column
	// stores its value, an ALIAS column is computed on read; neither has a
	// default of its own, so the expression belongs to the generation.
	switch {
	case strings.Contains(extra, "STORED"):
		column.Generation = &storepb.GenerationMetadata{Type: storepb.GenerationMetadata_TYPE_STORED, Expression: expression}
	case strings.Contains(extra, "VIRTUAL"):
		column.Generation = &storepb.GenerationMetadata{Type: storepb.GenerationMetadata_TYPE_VIRTUAL, Expression: expression}
	default:
		column.Default = expression
	}
	return column
}

// syncIndexes reads the data-skipping indexes of every table in the database.
//
// A MergeTree table's only index is a data-skipping index; its `ORDER BY`/`PRIMARY KEY` is
// the sorting key, which the table already carries as such. One query covers the whole
// database, so a table with several indexes costs no extra round trip.
func (d *Driver) syncIndexes(ctx context.Context) (map[string][]*storepb.IndexMetadata, error) {
	const query = `
		SELECT table, name, expr, type
		FROM system.data_skipping_indices
		WHERE database = ?
		ORDER BY table, name`
	rows, err := d.db.QueryContext(ctx, query, d.databaseName)
	if err != nil {
		return nil, util.FormatErrorWithQuery(err, query)
	}
	defer rows.Close()

	indexes := make(map[string][]*storepb.IndexMetadata)
	for rows.Next() {
		var table, name, expr, indexType string
		if err := rows.Scan(&table, &name, &expr, &indexType); err != nil {
			return nil, err
		}
		// `expr` is the index's definition, which may name a column or an arbitrary
		// expression, so it is stored the way an index's expressions are.
		indexes[table] = append(indexes[table], &storepb.IndexMetadata{
			Name:        sanitizeNUL(name),
			Expressions: []string{sanitizeNUL(expr)},
			Type:        sanitizeNUL(indexType),
		})
	}
	return indexes, rows.Err()
}

// syncPartitions reads the partitions that currently hold rows.
//
// A partition exists only once something has been written to it, so a table that is empty
// or was just created legitimately reports none. Reading system.parts needs a system-table
// grant a hardened deployment may withhold, so a refused read leaves the partitions empty
// rather than failing the sync: the partition list is an addition to the metadata, and
// losing it must not cost the tables themselves.
func (d *Driver) syncPartitions(ctx context.Context) map[string][]*storepb.TablePartitionMetadata {
	const query = `
		SELECT table, partition
		FROM system.parts
		WHERE database = ? AND active
		GROUP BY table, partition
		ORDER BY table, partition`
	rows, err := d.db.QueryContext(ctx, query, d.databaseName)
	if err != nil {
		slog.Debug("failed to read the table partitions",
			slog.String("database", d.databaseName), log.WithError(err))
		return nil
	}
	defer rows.Close()

	partitions := make(map[string][]*storepb.TablePartitionMetadata)
	for rows.Next() {
		var table, partition string
		if err := rows.Scan(&table, &partition); err != nil {
			slog.Debug("failed to read a table partition",
				slog.String("database", d.databaseName), log.WithError(err))
			return partitions
		}
		partitions[table] = append(partitions[table], &storepb.TablePartitionMetadata{
			Name: sanitizeNUL(partition),
		})
	}
	if err := rows.Err(); err != nil {
		slog.Debug("stopped reading the table partitions",
			slog.String("database", d.databaseName), log.WithError(err))
	}
	return partitions
}

// syncObjects reads every object of the database and files it under the field its
// engine belongs to.
func (d *Driver) syncObjects(ctx context.Context, schemaMetadata *storepb.SchemaMetadata, columns map[string][]*storepb.ColumnMetadata) error {
	// A materialized view without an explicit TO target stores its rows in a
	// sibling table named .inner_id.<uuid>. That table is an implementation
	// detail of the view, not a user object, and listing it would both surface a
	// table nobody created and double-count the view's data.
	const query = `
		SELECT
			name,
			engine,
			sorting_key,
			comment,
			total_rows,
			total_bytes,
			create_table_query
		FROM system.tables
		WHERE database = ? AND is_temporary = 0 AND NOT startsWith(name, '.inner_id.')
		ORDER BY name`
	indexes, err := d.syncIndexes(ctx)
	if err != nil {
		return err
	}
	partitions := d.syncPartitions(ctx)

	rows, err := d.db.QueryContext(ctx, query, d.databaseName)
	if err != nil {
		return util.FormatErrorWithQuery(err, query)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			name, engine, sortingKey, comment, createTableQuery string
			totalRows, totalBytes                               sql.NullInt64
		)
		if err := rows.Scan(&name, &engine, &sortingKey, &comment,
			&totalRows, &totalBytes, &createTableQuery); err != nil {
			return err
		}
		name = sanitizeNUL(name)
		objectColumns := columns[name]
		// create_table_query is the server's own DDL, so a view carries its body
		// and a materialized view carries its TO target and body. Keeping it is
		// what lets the lineage analyzer read a definition without a second
		// catalog round trip, and what makes the stored DDL exact.
		switch engine {
		case engineView:
			schemaMetadata.Views = append(schemaMetadata.Views, &storepb.ViewMetadata{
				Name:       name,
				Definition: sanitizeNUL(createTableQuery),
				Comment:    sanitizeNUL(comment),
				Columns:    objectColumns,
			})
		case engineMaterializedView:
			schemaMetadata.MaterializedViews = append(schemaMetadata.MaterializedViews, &storepb.MaterializedViewMetadata{
				Name:       name,
				Definition: sanitizeNUL(createTableQuery),
				Comment:    sanitizeNUL(comment),
				Columns:    objectColumns,
			})
		default:
			table := &storepb.TableMetadata{
				Name:        name,
				Engine:      sanitizeNUL(engine),
				SortingKeys: splitKeyExpressions(sanitizeNUL(sortingKey)),
				Indexes:     indexes[name],
				Partitions:  partitions[name],
				Comment:     sanitizeNUL(comment),
				Columns:     objectColumns,
			}
			// A view and a materialized view have no statistics, and a
			// Distributed table's are NULL because its rows live in the local
			// tables, so an absent estimate stays absent instead of reading as 0.
			if totalRows.Valid {
				table.RowCount = totalRows.Int64
			}
			if totalBytes.Valid {
				table.DataSize = totalBytes.Int64
			}
			schemaMetadata.Tables = append(schemaMetadata.Tables, table)
		}
	}
	return rows.Err()
}
