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
// other engine (MergeTree, Log, Memory, Distributed, ...) is a table. A
// dictionary is neither — it is a lookup the server defines with CREATE
// DICTIONARY — and the registry has no metadata model for one, so the sync
// skips it instead of filing it as a table.
const (
	engineView             = "View"
	engineMaterializedView = "MaterializedView"
	engineDictionary       = "Dictionary"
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
// system.columns is the source, not information_schema.columns. The information
// schema needs an explicit grant the rest of the sync does not: an account
// holding only `GRANT SELECT ON db.*` reads system.columns and system.tables but
// fails information_schema.columns with Code 497 ACCESS_DENIED, which used to
// fail the whole database's sync under a minimal-privilege deployment.
func (d *Driver) syncColumns(ctx context.Context) (map[string][]*storepb.ColumnMetadata, error) {
	const query = `
		SELECT
			table,
			name,
			position,
			type,
			default_kind,
			default_expression,
			comment
		FROM system.columns
		WHERE database = ?
		ORDER BY table, position`
	rows, err := d.db.QueryContext(ctx, query, d.databaseName)
	if err != nil {
		return nil, util.FormatErrorWithQuery(err, query)
	}
	defer rows.Close()

	columns := make(map[string][]*storepb.ColumnMetadata)
	for rows.Next() {
		var (
			tableName, columnName, columnType string
			defaultKind, defaultExpression    string
			comment                           string
			position                          int32
		)
		if err := rows.Scan(&tableName, &columnName, &position, &columnType,
			&defaultKind, &defaultExpression, &comment); err != nil {
			return nil, util.FormatErrorWithQuery(err, query)
		}
		columns[tableName] = append(columns[tableName], newColumnMetadata(
			columnName, position, columnType, defaultKind, defaultExpression, comment))
	}
	if err := rows.Err(); err != nil {
		return nil, util.FormatErrorWithQuery(err, query)
	}
	return columns, nil
}

// newColumnMetadata builds one column from a system.columns row. It is a function
// of the row rather than inline code so the field mapping — in particular
// nullability and the generated-column flag the registry stores — is testable
// without a database.
//
// default_kind states why the column computes itself: DEFAULT, MATERIALIZED,
// ALIAS or EPHEMERAL. Only MATERIALIZED and ALIAS are generations in the
// registry's model; a DEFAULT (and an EPHEMERAL, whose expression the server
// synthesizes the same way information_schema.columns presented it) is a plain
// default, which is the behavior this mapping has always had.
func newColumnMetadata(name string, position int32, columnType, defaultKind, defaultExpression, comment string) *storepb.ColumnMetadata {
	column := &storepb.ColumnMetadata{
		Name:     sanitizeNUL(name),
		Position: position,
		Nullable: columnNullable(columnType),
		Type:     sanitizeNUL(columnType),
		Comment:  sanitizeNUL(comment),
	}
	expression := sanitizeNUL(defaultExpression)
	// A MATERIALIZED column stores its value, an ALIAS column is computed on
	// read; neither has a default of its own, so the expression belongs to the
	// generation.
	switch defaultKind {
	case "MATERIALIZED":
		column.Generation = &storepb.GenerationMetadata{Type: storepb.GenerationMetadata_TYPE_STORED, Expression: expression}
	case "ALIAS":
		column.Generation = &storepb.GenerationMetadata{Type: storepb.GenerationMetadata_TYPE_VIRTUAL, Expression: expression}
	default:
		column.Default = expression
	}
	return column
}

// columnNullable reports whether a column whose system.columns.type is
// columnType accepts NULL.
//
// system.columns has no is_nullable, so the type spelling is the only source.
// Only the outermost wrappers may be peeled, and only three of them can make the
// column nullable:
//   - Nullable(T) accepts NULL;
//   - LowCardinality(Nullable(T)) accepts NULL, and the server returns that
//     spelling verbatim rather than an equivalent one. The reverse spelling is
//     not a type: Nullable(LowCardinality(String)) is refused with Code 43
//     "Nested type LowCardinality(String) cannot be inside Nullable type";
//   - SimpleAggregateFunction(<function>, Nullable(T)) stores T's value in the
//     column, so the column accepts NULL exactly when T does. The server returns
//     the spelling verbatim (`SimpleAggregateFunction(anyLast, Nullable(String))`)
//     and an INSERT of NULL into it succeeds. Its first argument is the function
//     name, so the value type is the second top-level argument — splitting on the
//     first comma would cut a value type such as Decimal(10, 2) in half;
//   - Array(Nullable(T)) does not, even though its inner type is nullable:
//     only the elements accept NULL, and the server rejects
//     CAST(NULL AS Array(...)) with Code 70 "Cannot convert NULL to a
//     non-nullable type". That is why the check reads the wrappers from the
//     outside instead of searching the whole spelling for "Nullable(".
//
// information_schema.columns reported is_nullable=0 for
// LowCardinality(Nullable(String)), so its answer was wrong exactly where the
// spelling has to be read instead.
func columnNullable(columnType string) bool {
	for {
		typeName, rest, ok := strings.Cut(columnType, "(")
		if !ok || !strings.HasSuffix(rest, ")") {
			return false
		}
		argument := strings.TrimSpace(strings.TrimSuffix(rest, ")"))
		switch typeName {
		case "Nullable":
			return true
		case "LowCardinality":
			columnType = argument
		case "SimpleAggregateFunction":
			arguments := splitKeyExpressions(argument)
			if len(arguments) != 2 {
				return false
			}
			columnType = arguments[1]
		default:
			return false
		}
	}
}

// syncIndexes reads the data-skipping indexes of every table in the database.
//
// A MergeTree table's only index is a data-skipping index; its `ORDER BY`/`PRIMARY KEY` is
// the sorting key, which the table already carries as such. One query covers the whole
// database, so a table with several indexes costs no extra round trip.
//
// system.data_skipping_indices needs an explicit grant: an account holding only
// `GRANT SELECT ON db.*` reads it with Code 497 ACCESS_DENIED, the same answer
// system.parts gives. The list only annotates a table, so a refused read leaves
// it empty and is reported rather than returned — losing the indexes must not
// cost the tables.
func (d *Driver) syncIndexes(ctx context.Context) map[string][]*storepb.IndexMetadata {
	const query = `
		SELECT table, name, expr, type
		FROM system.data_skipping_indices
		WHERE database = ?
		ORDER BY table, name`
	rows, err := d.db.QueryContext(ctx, query, d.databaseName)
	if err != nil {
		logOptionalMetadataFailure(indexesMetadata, d.databaseName, util.FormatErrorWithQuery(err, query))
		return nil
	}
	defer rows.Close()

	indexes := make(map[string][]*storepb.IndexMetadata)
	for rows.Next() {
		var table, name, expr, indexType string
		if err := rows.Scan(&table, &name, &expr, &indexType); err != nil {
			logOptionalMetadataFailure(indexesMetadata, d.databaseName, util.FormatErrorWithQuery(err, query))
			return indexes
		}
		// `expr` is the index's definition, which may name a column or an arbitrary
		// expression, so it is stored the way an index's expressions are.
		indexes[table] = append(indexes[table], &storepb.IndexMetadata{
			Name:        sanitizeNUL(name),
			Expressions: []string{sanitizeNUL(expr)},
			Type:        sanitizeNUL(indexType),
		})
	}
	if err := rows.Err(); err != nil {
		logOptionalMetadataFailure(indexesMetadata, d.databaseName, util.FormatErrorWithQuery(err, query))
	}
	return indexes
}

// syncPartitions reads the partitions that currently hold rows.
//
// A partition exists only once something has been written to it, so a table that is empty
// or was just created legitimately reports none. Reading system.parts needs a system-table
// grant a hardened deployment may withhold, so a refused read leaves the partitions empty
// rather than failing the sync: the partition list is an addition to the metadata, and
// losing it must not cost the tables themselves.
//
// An unpartitioned table is not partition-less in system.parts: every table without
// PARTITION BY reports one synthetic part whose partition is `tuple()` and whose
// partition_id is `all`. A partition id is the partition key's own value and the
// server refuses a constant partition key (Code 44 "Partition key cannot contain
// constants"), so `all` never names a real partition and is skipped instead of being
// reported as one.
func (d *Driver) syncPartitions(ctx context.Context) map[string][]*storepb.TablePartitionMetadata {
	const query = `
		SELECT table, partition, partition_id
		FROM system.parts
		WHERE database = ? AND active
		GROUP BY table, partition, partition_id
		ORDER BY table, partition`
	rows, err := d.db.QueryContext(ctx, query, d.databaseName)
	if err != nil {
		logOptionalMetadataFailure(partitionsMetadata, d.databaseName, util.FormatErrorWithQuery(err, query))
		return nil
	}
	defer rows.Close()

	partitions := make(map[string][]*storepb.TablePartitionMetadata)
	for rows.Next() {
		var table, partition, partitionID string
		if err := rows.Scan(&table, &partition, &partitionID); err != nil {
			logOptionalMetadataFailure(partitionsMetadata, d.databaseName, util.FormatErrorWithQuery(err, query))
			return partitions
		}
		if partitionID == syntheticPartitionID {
			continue
		}
		partitions[table] = append(partitions[table], &storepb.TablePartitionMetadata{
			Name: sanitizeNUL(partition),
		})
	}
	if err := rows.Err(); err != nil {
		logOptionalMetadataFailure(partitionsMetadata, d.databaseName, util.FormatErrorWithQuery(err, query))
	}
	return partitions
}

// The two pieces of catalog metadata the sync treats as additions: losing either
// one leaves a complete table list, so neither read may fail the sync.
const (
	indexesMetadata    = "the data-skipping indexes"
	partitionsMetadata = "the table partitions"
	// syntheticPartitionID is the partition_id system.parts gives the single part
	// of a table without PARTITION BY.
	syntheticPartitionID = "all"
)

// logOptionalMetadataFailure reports a failed read of optional catalog metadata.
//
// Every failure is a warning, not a debug line. Neither read changes the sync's
// outcome — the caller keeps going with an empty list — so this line is the
// only trace of the loss, and the server's default log level is Info: a debug
// line here means an account that cannot read system.parts or
// system.data_skipping_indices silently publishes a database with no partitions
// and no indexes while the sync reports success.
//
// An account without the system-table grant produces one pair of warnings per
// database per scan. That is accepted rather than deduplicated: the volume is
// bounded by the database count, the state is a deployment's to fix, and
// suppressing repeats would also hide the first failure after a recovery.
// A missing grant names the fix because it is the common cause; any other
// failure (a killed query, a memory limit, a broken proxy) still names what was
// lost.
func logOptionalMetadataFailure(kind, database string, err error) {
	attrs := []any{slog.String("database", database), log.WithError(err)}
	if permissionDenied(err) {
		slog.Warn("failed to read "+kind+"; the account needs SELECT on the system table, so they will be empty", attrs...)
		return
	}
	slog.Warn("failed to read "+kind+"; they will be empty", attrs...)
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
	indexes := d.syncIndexes(ctx)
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
		case engineDictionary:
			// Filing a dictionary under Tables would publish an object whose
			// DDL is CREATE DICTIONARY as a table: the metadata browser would
			// list it beside the tables, and the data-quality target resolver
			// would offer it as one. It is skipped instead, and the debug line
			// records why, because an object missing without a trace cannot be
			// told from one the sync lost.
			slog.Debug("skipping a dictionary: the registry has no metadata model for one",
				slog.String("database", d.databaseName), slog.String("object", name))
			continue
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
