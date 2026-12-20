package starrocks

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
	dbmysql "github.com/Ranxy/metaxisdata/backend/plugin/db/mysql"
	"github.com/Ranxy/metaxisdata/backend/plugin/db/util"
)

const autoIncrementSymbol = "AUTO_INCREMENT"

// Neither engine names its key constraint or exposes a secondary-index catalog
// in the catalogs read here, so a base table's key model becomes one unique
// index. StarRocks PRIMARY KEY tables report PRI, and StarRocks and Doris UNIQUE
// KEY tables report UNI; all of those enforce row uniqueness. The index name and
// type name the key model rather than a physical index method:
// PRIMARY/PRIMARY KEY for PRI and UNIQUE/UNIQUE KEY for UNI. Only a PRI model sets
// Primary; a UNIQUE KEY is the enforced row key for data-quality sampling and the
// structure fingerprint without claiming to be a SQL PRIMARY KEY. Views and
// materialized views record no index.
const (
	primaryKeyIndexName = "PRIMARY"
	primaryKeyIndexType = "PRIMARY KEY"
	uniqueKeyIndexName  = "UNIQUE"
	uniqueKeyIndexType  = "UNIQUE KEY"
)

// systemDatabaseExclusion returns the quoted, comma-joined system databases to
// exclude from instance discovery, per the driver's engine. StarRocks adds its
// read-only `sys` metadatabase; Doris adds `__internal_schema`, where the
// engine keeps its own tables (the audit log among them, since Doris 2.1). Each
// name is engine-specific: excluding `sys` on Doris or `__internal_schema` on
// StarRocks would hide a user database of that name.
func (d *Driver) systemDatabaseExclusion() string {
	dbs := []string{"'information_schema'", "'_statistics_'"}
	if d.dbType == storepb.Engine_STARROCKS {
		dbs = append(dbs, "'sys'")
	}
	if d.dbType == storepb.Engine_DORIS {
		dbs = append(dbs, "'__internal_schema'")
	}
	return strings.Join(dbs, ", ")
}

// SyncInstance syncs the instance.
func (d *Driver) SyncInstance(ctx context.Context) (*db.InstanceMetadata, error) {
	version, _, err := d.getVersion(ctx)
	if err != nil {
		return nil, err
	}

	var lowerCaseTableNames int32
	lowerCaseTableNamesText, err := d.getServerVariable(ctx, "lower_case_table_names")
	if err != nil {
		slog.Debug("failed to get lower_case_table_names variable", log.WithError(err))
	} else {
		v, err := strconv.ParseInt(lowerCaseTableNamesText, 10, 32)
		if err != nil {
			slog.Debug("failed to parse lower_case_table_names variable", log.WithError(err))
		} else {
			lowerCaseTableNames = int32(v)
		}
	}

	// Query db info. Only SCHEMA_NAME is read: this catalog returns
	// NUL-terminated charset/collation values that the JSONB store rejects, and
	// neither engine has a meaningful database-level charset.
	where := fmt.Sprintf("LOWER(SCHEMA_NAME) NOT IN (%s)", d.systemDatabaseExclusion())
	query := `
		SELECT
			SCHEMA_NAME
		FROM information_schema.SCHEMATA
		WHERE ` + where
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, util.FormatErrorWithQuery(err, query)
	}
	defer rows.Close()

	var databases []*storepb.DatabaseSchemaMetadata
	for rows.Next() {
		database := &storepb.DatabaseSchemaMetadata{}
		if err := rows.Scan(&database.Name); err != nil {
			return nil, err
		}
		database.Name = sanitizeCatalogString(database.Name)
		databases = append(databases, database)
	}
	if err := rows.Err(); err != nil {
		return nil, util.FormatErrorWithQuery(err, query)
	}

	return &db.InstanceMetadata{
		Version:   sanitizeCatalogString(version),
		Databases: databases,
		Metadata: &storepb.Instance{
			MysqlLowerCaseTableNames: lowerCaseTableNames,
		},
	}, nil
}

func (d *Driver) getServerVariable(ctx context.Context, varName string) (string, error) {
	db := d.GetDB()
	query := fmt.Sprintf("SHOW VARIABLES LIKE '%s'", varName)
	var varNameFound, value string
	if err := db.QueryRowContext(ctx, query).Scan(&varNameFound, &value); err != nil {
		if err == sql.ErrNoRows {
			return "", common.FormatDBErrorEmptyRowWithQuery(query)
		}
		return "", util.FormatErrorWithQuery(err, query)
	}
	if varName != varNameFound {
		return "", errors.Errorf("expecting variable %s, but got %s", varName, varNameFound)
	}
	return value, nil
}

// isSyncRollup reports whether a StarRocks information_schema.materialized_views
// row describes a synchronous rollup rather than a standalone (async)
// materialized view. Sync rollups are rollup indexes on the base table: they
// appear in that catalog with REFRESH_TYPE='ROLLUP' but have no
// information_schema.tables row, so they are excluded from the
// materialized-view set. Only the confirmed 'ROLLUP' value is excluded; async
// refresh types and any unknown/empty value are kept.
func isSyncRollup(refreshType string) bool {
	return refreshType == "ROLLUP"
}

// isMaterializedView reports whether a table row is a materialized view, based
// on its table type and membership in the materialized-view set. StarRocks
// reports materialized views with TABLE_TYPE='VIEW', Doris with 'BASE TABLE',
// and some setups with 'MATERIALIZED VIEW'; in every case, presence in
// materializedViewMap is the authoritative signal.
func isMaterializedView(tableType string, key db.TableKey, materializedViewMap map[db.TableKey]*storepb.MaterializedViewMetadata) bool {
	if _, ok := materializedViewMap[key]; !ok {
		return false
	}
	switch tableType {
	case baseTableType, viewTableType, materializedViewType:
		return true
	default:
		return false
	}
}

// getMaterializedViews returns the materialized views of the current database
// keyed by table name. Doris and StarRocks expose them through different
// catalogs, so the query and projection are engine-specific. The query is
// best-effort: an engine/version that does not support it is logged and yields
// an empty set rather than failing the sync.
func (d *Driver) getMaterializedViews(ctx context.Context) (map[db.TableKey]*storepb.MaterializedViewMetadata, error) {
	materializedViewMap := make(map[db.TableKey]*storepb.MaterializedViewMetadata)

	var query string
	switch d.dbType {
	case storepb.Engine_DORIS:
		// Doris exposes materialized views via the mv_infos() table-valued
		// function: https://doris.apache.org/docs/sql-manual/sql-functions/table-valued-functions/mv_infos
		query = `SELECT Name, QuerySql FROM mv_infos("database"=?)`
	case storepb.Engine_STARROCKS:
		// StarRocks exposes materialized views via
		// information_schema.materialized_views. REFRESH_TYPE separates async
		// materialized views from synchronous rollups, which are excluded.
		// IFNULL guards the bare-string scans: database/sql errors on a
		// NULL->string scan.
		query = `SELECT TABLE_NAME, IFNULL(REFRESH_TYPE, ''), IFNULL(MATERIALIZED_VIEW_DEFINITION, '') FROM information_schema.materialized_views WHERE TABLE_SCHEMA = ?`
	default:
		return materializedViewMap, nil
	}

	rows, err := d.db.QueryContext(ctx, query, d.databaseName)
	if err != nil {
		// The catalog may be unavailable on older engine versions; log and continue.
		slog.Debug("failed to query materialized views, might not be supported in this version", log.WithError(err))
		return materializedViewMap, nil
	}
	defer rows.Close()

	for rows.Next() {
		materializedView := &storepb.MaterializedViewMetadata{}
		if d.dbType == storepb.Engine_STARROCKS {
			var refreshType string
			if err := rows.Scan(&materializedView.Name, &refreshType, &materializedView.Definition); err != nil {
				return nil, err
			}
			if isSyncRollup(sanitizeCatalogString(refreshType)) {
				continue
			}
		} else if err := rows.Scan(&materializedView.Name, &materializedView.Definition); err != nil {
			return nil, err
		}
		materializedView.Name = sanitizeCatalogString(materializedView.Name)
		materializedView.Definition = sanitizeCatalogString(materializedView.Definition)
		key := db.TableKey{Schema: "", Table: materializedView.Name}
		materializedViewMap[key] = materializedView
	}
	if err := rows.Err(); err != nil {
		return nil, util.FormatErrorWithQuery(err, query)
	}
	return materializedViewMap, nil
}

// SyncDBSchema syncs a single database schema. A database the target no longer
// has is reported as common.NotFound, which is what tells a caller mirroring the
// target's inventory apart from a permission or connectivity failure.
func (d *Driver) SyncDBSchema(ctx context.Context) (metadata *storepb.DatabaseSchemaMetadata, err error) {
	defer func() {
		if err != nil {
			err = databaseNotExistError(d.databaseName, err)
		}
	}()
	schemaMetadata := &storepb.SchemaMetadata{
		Name: "",
	}

	// Neither engine exposes a secondary-index catalog, but the table's key model
	// is visible as COLUMN_KEY on its columns: PRI marks a PRIMARY KEY table and
	// UNI marks a UNIQUE KEY table, while DUP and AGG mark non-unique key models.
	// Query column info.
	columnMap := make(map[db.TableKey][]*storepb.ColumnMetadata)
	keyColumnMap := make(map[db.TableKey][]keyColumn)
	columnQuery := `
		SELECT
			TABLE_NAME,
			IFNULL(COLUMN_NAME, ''),
			IFNULL(COLUMN_KEY, ''),
			ORDINAL_POSITION,
			COLUMN_DEFAULT,
			IS_NULLABLE,
			COLUMN_TYPE,
			IFNULL(CHARACTER_SET_NAME, ''),
			IFNULL(COLLATION_NAME, ''),
			COLUMN_COMMENT,
			EXTRA
		FROM information_schema.columns
		WHERE TABLE_SCHEMA = ?
		ORDER BY TABLE_NAME, ORDINAL_POSITION`
	columnRows, err := d.db.QueryContext(ctx, columnQuery, d.databaseName)
	if err != nil {
		return nil, util.FormatErrorWithQuery(err, columnQuery)
	}
	defer columnRows.Close()
	for columnRows.Next() {
		var (
			tableName, name, columnKey, nullable, columnType, characterSet, collation, comment, extra string
			position                                                                                  int32
			defaultStr                                                                                sql.NullString
		)
		if err := columnRows.Scan(
			&tableName,
			&name,
			&columnKey,
			&position,
			&defaultStr,
			&nullable,
			&columnType,
			&characterSet,
			&collation,
			&comment,
			&extra,
		); err != nil {
			return nil, err
		}
		column, err := newColumnMetadata(name, position, defaultStr, nullable, columnType, characterSet, collation, comment, extra)
		if err != nil {
			return nil, err
		}
		key := db.TableKey{Schema: "", Table: sanitizeCatalogString(tableName)}
		columnMap[key] = append(columnMap[key], column)
		recordKeyColumn(keyColumnMap, key, column.Name, columnKey)
	}
	if err := columnRows.Err(); err != nil {
		return nil, util.FormatErrorWithQuery(err, columnQuery)
	}

	// Query view info.
	viewMap := make(map[db.TableKey]*storepb.ViewMetadata)
	viewQuery := `
		SELECT
			TABLE_NAME,
			VIEW_DEFINITION
		FROM information_schema.VIEWS
		WHERE TABLE_SCHEMA = ?`
	viewRows, err := d.db.QueryContext(ctx, viewQuery, d.databaseName)
	if err != nil {
		return nil, util.FormatErrorWithQuery(err, viewQuery)
	}
	defer viewRows.Close()
	for viewRows.Next() {
		view := &storepb.ViewMetadata{}
		if err := viewRows.Scan(
			&view.Name,
			&view.Definition,
		); err != nil {
			return nil, err
		}
		view.Name = sanitizeCatalogString(view.Name)
		view.Definition = sanitizeCatalogString(view.Definition)
		key := db.TableKey{Schema: "", Table: view.Name}
		view.Columns = columnMap[key]
		viewMap[key] = view
	}
	if err := viewRows.Err(); err != nil {
		return nil, util.FormatErrorWithQuery(err, viewQuery)
	}

	// Query materialized view info (engine-specific catalog; best-effort).
	materializedViewMap, err := d.getMaterializedViews(ctx)
	if err != nil {
		return nil, err
	}

	// Query table info.
	tableQuery := `
		SELECT
			TABLE_NAME,
			TABLE_TYPE,
			IFNULL(ENGINE, ''),
			IFNULL(TABLE_COLLATION, ''),
			IFNULL(TABLE_ROWS, 0),
			IFNULL(DATA_LENGTH, 0),
			IFNULL(INDEX_LENGTH, 0),
			IFNULL(DATA_FREE, 0),
			IFNULL(CREATE_OPTIONS, ''),
			IFNULL(TABLE_COMMENT, '')
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = ?
		ORDER BY TABLE_NAME`
	tableRows, err := d.db.QueryContext(ctx, tableQuery, d.databaseName)
	if err != nil {
		return nil, util.FormatErrorWithQuery(err, tableQuery)
	}
	defer tableRows.Close()
	for tableRows.Next() {
		var tableName, tableType, engine, collation, createOptions, comment string
		var rowCount, dataSize, indexSize, dataFree int64
		if err := tableRows.Scan(
			&tableName,
			&tableType,
			&engine,
			&collation,
			&rowCount,
			&dataSize,
			&indexSize,
			&dataFree,
			&createOptions,
			&comment,
		); err != nil {
			return nil, err
		}
		tableName = sanitizeCatalogString(tableName)
		tableType = sanitizeCatalogString(tableType)
		engine = sanitizeCatalogString(engine)
		collation = sanitizeCatalogString(collation)
		createOptions = sanitizeCatalogString(createOptions)
		comment = sanitizeCatalogString(comment)

		key := db.TableKey{Schema: "", Table: tableName}
		// StarRocks reports materialized views as TABLE_TYPE='VIEW', Doris as
		// 'BASE TABLE'; route any row whose name is in the materialized-view set
		// to MaterializedViews.
		if isMaterializedView(tableType, key, materializedViewMap) {
			materializedView := materializedViewMap[key]
			materializedView.Comment = comment
			// A materialized view is a real table here, so its output columns
			// came back with every other table's in information_schema.columns.
			materializedView.Columns = columnMap[key]
			schemaMetadata.MaterializedViews = append(schemaMetadata.MaterializedViews, materializedView)
			continue
		}
		switch tableType {
		case baseTableType:
			tableMetadata := &storepb.TableMetadata{
				Name:          tableName,
				Columns:       columnMap[key],
				Engine:        engine,
				Collation:     collation,
				RowCount:      rowCount,
				DataSize:      dataSize,
				IndexSize:     indexSize,
				DataFree:      dataFree,
				CreateOptions: createOptions,
				Comment:       comment,
			}
			if index := newKeyIndex(keyColumnMap[key]); index != nil {
				tableMetadata.Indexes = append(tableMetadata.Indexes, index)
			}
			schemaMetadata.Tables = append(schemaMetadata.Tables, tableMetadata)
		case viewTableType:
			if view, ok := viewMap[key]; ok {
				view.Comment = comment
				schemaMetadata.Views = append(schemaMetadata.Views, view)
			}
		default:
			// Includes MATERIALIZED VIEW rows absent from the materialized-view
			// set and any other unrecognized type.
			slog.Debug("skipping unhandled table type", slog.String("tableName", tableName), slog.String("tableType", tableType))
		}
	}
	if err := tableRows.Err(); err != nil {
		return nil, util.FormatErrorWithQuery(err, tableQuery)
	}

	databaseMetadata := &storepb.DatabaseSchemaMetadata{
		Name:    d.databaseName,
		Schemas: []*storepb.SchemaMetadata{schemaMetadata},
	}
	// Confirm the database still exists; it may have been dropped since the last
	// instance sync. Only the name is read because this catalog returns
	// NUL-terminated charset/collation values that the JSONB store rejects.
	databaseQuery := `
		SELECT
			SCHEMA_NAME
		FROM information_schema.SCHEMATA
		WHERE SCHEMA_NAME = ?`
	var databaseName string
	if err := d.db.QueryRowContext(ctx, databaseQuery, d.databaseName).Scan(&databaseName); err != nil {
		if err == sql.ErrNoRows {
			return nil, common.Errorf(common.NotFound, "database %q not found", d.databaseName)
		}
		return nil, err
	}

	return databaseMetadata, nil
}

// sanitizeCatalogString removes the NUL bytes StarRocks and Doris put in some
// catalog values. A BITMAP or HLL column's default is the raw serialized empty
// value, a single 0x00 byte rather than text, and the metadata columns are
// PostgreSQL jsonb, which cannot represent U+0000. The byte carries no catalog
// meaning, so it is dropped at the driver boundary instead of being displayed or
// stored.
//
// Two names that differ only by NUL bytes would collapse into one after stripping.
// Such a name cannot be addressed by SQL, and the syncer drops the duplicate GUID
// with a warning instead of writing the object twice.
func sanitizeCatalogString(s string) string {
	if !strings.ContainsRune(s, 0) {
		return s
	}
	return strings.ReplaceAll(s, "\x00", "")
}

// keyModel is the table key model an information_schema.columns.COLUMN_KEY value
// marks. Both engines give every key column the table's single model.
type keyModel int

const (
	keyModelNone keyModel = iota
	keyModelPrimary
	keyModelUnique
)

// keyModelForColumnKey maps COLUMN_KEY to the key model it marks. StarRocks
// reports PRI for PRIMARY KEY tables and UNI for UNIQUE KEY tables; Doris reports
// UNI for UNIQUE KEY tables. DUPLICATE and AGGREGATE tables report DUP and AGG,
// and a non-key column an empty value: none of those enforces uniqueness, so
// none may become an index.
func keyModelForColumnKey(columnKey string) keyModel {
	switch strings.ToUpper(strings.TrimSpace(columnKey)) {
	case "PRI":
		return keyModelPrimary
	case "UNI":
		return keyModelUnique
	default:
		return keyModelNone
	}
}

// keyColumn is one column of a table's key and the key model its COLUMN_KEY
// marked.
type keyColumn struct {
	name  string
	model keyModel
}

// recordKeyColumn appends a key column to the table's key columns. The columns
// arrive in ORDINAL_POSITION order and both engines require key columns to be the
// leading columns in the key's declared order, so appending preserves it.
func recordKeyColumn(keyColumns map[db.TableKey][]keyColumn, key db.TableKey, columnName, columnKey string) {
	model := keyModelForColumnKey(columnKey)
	if model == keyModelNone {
		return
	}
	keyColumns[key] = append(keyColumns[key], keyColumn{name: columnName, model: model})
}

// newKeyIndex builds the table's key-model index from its key columns in key
// order. The leading key column names the model, since a table has one key model.
// Primary is set only for the PRIMARY KEY model; a UNIQUE KEY stays Unique and is
// still treated as the enforced row key by sampling and the fingerprint. A table
// whose key columns are empty gets no index rather than an empty one.
func newKeyIndex(keyColumns []keyColumn) *storepb.IndexMetadata {
	if len(keyColumns) == 0 {
		return nil
	}
	var (
		name      string
		indexType string
	)
	switch keyColumns[0].model {
	case keyModelPrimary:
		name, indexType = primaryKeyIndexName, primaryKeyIndexType
	case keyModelUnique:
		name, indexType = uniqueKeyIndexName, uniqueKeyIndexType
	case keyModelNone:
		return nil
	default:
		return nil
	}
	expressions := make([]string, len(keyColumns))
	for i, column := range keyColumns {
		expressions[i] = column.name
	}
	return &storepb.IndexMetadata{
		Name:        name,
		Type:        indexType,
		Primary:     keyColumns[0].model == keyModelPrimary,
		Unique:      true,
		Expressions: expressions,
	}
}

// newColumnMetadata builds one column from an information_schema.columns row. It
// is a function of the row rather than inline code so the field mapping — in
// particular the nullability the structure fingerprint and schema-drift rules
// read from the stored metadata — is testable without a database.
func newColumnMetadata(name string, position int32, defaultStr sql.NullString, nullable, columnType, characterSet, collation, comment, extra string) (*storepb.ColumnMetadata, error) {
	column := &storepb.ColumnMetadata{
		Name:         sanitizeCatalogString(name),
		Position:     position,
		Type:         sanitizeCatalogString(columnType),
		CharacterSet: sanitizeCatalogString(characterSet),
		Collation:    sanitizeCatalogString(collation),
		Comment:      sanitizeCatalogString(comment),
	}
	isNullBool, err := util.ConvertYesNo(nullable)
	if err != nil {
		return nil, err
	}
	column.Nullable = isNullBool
	setColumnMetadataDefault(column, defaultStr, isNullBool, extra)
	return column, nil
}

// setColumnMetadataDefault derives the stored default for a StarRocks/Doris
// column. Unlike MySQL there is no ON UPDATE support, so only the default value
// is handled; the catalog returns it unquoted.
func setColumnMetadataDefault(column *storepb.ColumnMetadata, defaultStr sql.NullString, isNullBool bool, extra string) {
	if defaultStr.Valid {
		rawDefault := sanitizeCatalogString(defaultStr.String)
		// UnquoteMySQLString turns an escaped \0 back into a NUL byte.
		unquotedDefault := sanitizeCatalogString(dbmysql.UnquoteMySQLString(rawDefault))
		switch {
		case dbmysql.IsCurrentTimestampLike(unquotedDefault):
			// CURRENT_TIMESTAMP, CURRENT_DATE, etc. are function names, not
			// expressions.
			column.Default = unquotedDefault
		case strings.Contains(extra, "DEFAULT_GENERATED"):
			// Expression defaults like DEFAULT (uuid()).
			unescapedDefault := dbmysql.UnescapeExpressionDefault(unquotedDefault)
			column.Default = fmt.Sprintf("(%s)", unescapedDefault)
		default:
			// Static defaults like DEFAULT 'hello' or DEFAULT 42. Preserve
			// quotes for dump compatibility.
			column.Default = rawDefault
		}
	} else if strings.Contains(strings.ToUpper(extra), autoIncrementSymbol) {
		// Use the upper case to be consistent with the dump output.
		column.Default = autoIncrementSymbol
	} else if isNullBool {
		// This is NULL if the column has an explicit default of NULL, or if the
		// column definition includes no DEFAULT clause.
		// https://dev.mysql.com/doc/refman/8.0/en/information-schema-columns-table.html
		column.Default = "NULL"
	}
}
