package hive

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/pkg/errors"
	"github.com/sourcegraph/conc/pool"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
	dbmysql "github.com/Ranxy/metaxisdata/backend/plugin/db/mysql"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// systemDatabases are Hive's own catalogs. `default` is a user database and is
// kept; Hive 4.0 answers no information_schema, but a deployment can expose one
// and it would still not be a user database.
var systemDatabases = map[string]bool{
	"information_schema": true,
	"sys":                true,
}

// The Table Type values DESCRIBE FORMATTED states. A base table is modelled as a
// table whichever of the two types it has: Hive 4 creates EXTERNAL_TABLE by
// default, so routing external tables to ExternalTableMetadata would put nearly
// every object of a default deployment into a type that carries only a name and
// its columns, losing the comment, owner and statistics each of them has. The
// EXTERNAL flag survives as a table parameter instead.
const (
	managedTableType     = "MANAGED_TABLE"
	externalTableType    = "EXTERNAL_TABLE"
	virtualViewType      = "VIRTUAL_VIEW"
	materializedViewType = "MATERIALIZED_VIEW"
)

// SyncInstance reads the server version and its databases. The databases carry
// only a name here: Hive has no catalog view that lists a database's comment and
// owner, so each one costs a DESCRIBE DATABASE, which SyncDBSchema pays for the
// database it syncs.
func (d *Driver) SyncInstance(ctx context.Context) (*db.InstanceMetadata, error) {
	version, err := d.getVersion(ctx)
	if err != nil {
		return nil, err
	}
	names, err := d.databaseNames(ctx)
	if err != nil {
		return nil, err
	}
	instance := &db.InstanceMetadata{
		Version:  version,
		Metadata: &storepb.Instance{},
	}
	for _, name := range names {
		instance.Databases = append(instance.Databases, &storepb.DatabaseSchemaMetadata{Name: name})
	}
	return instance, nil
}

// databaseNames lists the databases the sync mirrors. A table-less database is
// still a database, so every one of them is reported.
func (d *Driver) databaseNames(ctx context.Context) ([]string, error) {
	const query = "SHOW DATABASES"
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, formatQueryError(query, err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, errors.Wrapf(err, "failed to scan a row of %q", query)
		}
		if systemDatabases[name] {
			continue
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrapf(err, "failed to read %q", query)
	}
	return names, nil
}

// SyncDBSchema reads one database's tables, views and materialized views. It must
// report a database the target no longer has as common.NotFound, so a caller
// mirrors the target's inventory instead of retrying a dropped database; the
// existence check is the DESCRIBE DATABASE that also yields the comment and owner.
func (d *Driver) SyncDBSchema(ctx context.Context) (*storepb.DatabaseSchemaMetadata, error) {
	databaseName := d.databaseName
	if databaseName == "" {
		databaseName = defaultDatabase
	}
	description, err := d.describeDatabase(ctx, databaseName)
	if err != nil {
		return nil, err
	}
	names, err := d.tableNames(ctx, databaseName)
	if err != nil {
		return nil, err
	}
	collection, err := d.describeTables(ctx, databaseName, names)
	if err != nil {
		return nil, err
	}

	// The database is the only container: Hive has no schema level between a
	// database and its objects, and the schema-less engine shape is an empty
	// schema name (the same shape the MySQL family uses).
	schema := &storepb.SchemaMetadata{
		Tables:            collection.tables,
		Views:             collection.views,
		MaterializedViews: collection.materializedViews,
		Owner:             description.owner,
		Comment:           description.comment,
	}
	return &storepb.DatabaseSchemaMetadata{
		Name:    databaseName,
		Schemas: []*storepb.SchemaMetadata{schema},
	}, nil
}

// databaseDescription is what DESCRIBE DATABASE states about a database.
type databaseDescription struct {
	comment string
	owner   string
}

// describeDatabase reads a database's comment and owner, and reports a dropped
// database as common.NotFound.
func (d *Driver) describeDatabase(ctx context.Context, databaseName string) (*databaseDescription, error) {
	query := fmt.Sprintf("DESCRIBE DATABASE %s", dbmysql.QuoteIdentifier(databaseName))
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		if code, _, ok := serverError(err); ok && code == errDatabaseNotExist {
			return nil, common.Errorf(common.NotFound, "database %q not found", databaseName)
		}
		return nil, formatQueryError(query, err)
	}
	defer rows.Close()

	// The answer is one row whose columns are named db_name, comment, location,
	// managedlocation, owner_name and so on; the two cells worth keeping are found
	// by name so that a version adding a column does not shift them.
	columns, err := rows.Columns()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to read the columns of %q", query)
	}
	values := make([]any, len(columns))
	destinations := make([]any, len(columns))
	for i := range values {
		destinations[i] = &values[i]
	}
	description := &databaseDescription{}
	if rows.Next() {
		if err := rows.Scan(destinations...); err != nil {
			return nil, errors.Wrapf(err, "failed to scan the result of %q", query)
		}
		for i, column := range columns {
			if strings.EqualFold(column, "comment") {
				description.comment = cellString(values[i])
			}
			if strings.EqualFold(column, "owner_name") {
				description.owner = cellString(values[i])
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrapf(err, "failed to read %q", query)
	}
	return description, nil
}

// tableNames lists the objects in a database. Hive lists views in the same
// answer as tables, and only DESCRIBE FORMATTED tells them apart.
//
// Every name is kept, whatever it ends with. Hive 4 removed CREATE INDEX with the
// rest of its index feature, so a name ending in `__` is a user object like any
// other — it can be created, listed and queried — and dropping it here would delete
// it from the registry on the next diff without a word.
func (d *Driver) tableNames(ctx context.Context, databaseName string) ([]string, error) {
	query := fmt.Sprintf("SHOW TABLES IN %s", dbmysql.QuoteIdentifier(databaseName))
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		if code, _, ok := serverError(err); ok && code == errDatabaseNotExist {
			return nil, common.Errorf(common.NotFound, "database %q not found", databaseName)
		}
		return nil, formatQueryError(query, err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, errors.Wrapf(err, "failed to scan a row of %q", query)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrapf(err, "failed to read %q", query)
	}
	return names, nil
}

// tableCollection is the three object lists a schema sync fills.
type tableCollection struct {
	tables            []*storepb.TableMetadata
	views             []*storepb.ViewMetadata
	materializedViews []*storepb.MaterializedViewMetadata
}

// describeTables reads every object with one DESCRIBE FORMATTED each, bounded by
// the connection pool: an object read is a round trip, so a warehouse with
// thousands of tables would not fit a sync deadline run one at a time.
//
// One object the server will not describe degrades to a skip and a warning naming
// the database, the object and the reason, so the rest of the database still
// converges: the sync account's grants are per object, and failing here would
// leave the whole database unsynchronized while the scheduler retried forever.
// Only a failure that says nothing about the object itself fails the sync — see
// objectSkipReason.
func (d *Driver) describeTables(ctx context.Context, databaseName string, names []string) (*tableCollection, error) {
	// Results are collected by index so the order does not depend on which
	// statement finishes first.
	described := make([]*describedTable, len(names))
	group := pool.New().WithContext(ctx).WithMaxGoroutines(maxOpenConnections)
	for i, name := range names {
		group.Go(func(ctx context.Context) error {
			table, err := d.describeTable(ctx, databaseName, name)
			if err == nil {
				described[i] = table
				return nil
			}
			reason, skip := objectSkipReason(ctx, err)
			if !skip {
				return err
			}
			slog.Warn("skipping an object the sync could not describe",
				"database", databaseName, "table", name, "reason", reason, log.WithError(err))
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}

	collection := &tableCollection{}
	for _, table := range described {
		if table == nil {
			continue
		}
		if err := collection.add(databaseName, table); err != nil {
			return nil, err
		}
	}
	return collection, nil
}

// objectSkipReason decides whether one unreadable object is skipped or fails the
// sync, and names the reason for the log.
//
// A skip is for a failure about that object: the server rejected the statement (a
// permission denial, a lock, an object it will not describe), or that object's own
// read ran out of time. Those are per object and environmental — the next object has
// its own grants and its own statement — and failing the database would leave a stale
// snapshot in place while the scheduler retried.
//
// A timeout only counts as that object's when the sync's own context is still live.
// The sync path has no per-object deadline, so a deadline that has already expired is
// the whole database's budget running out: every remaining object answers the same
// error, and skipping them would hand the caller a truncated snapshot — which the diff
// against it treats as a deletion of every object the sync did not read.
//
// A failure with neither a server status nor a deadline is not skipped. A transport
// failure or a malformed answer would otherwise write a partial snapshot, and the
// diff against it deletes every object that was not read; failing the sync keeps
// the stored snapshot and makes the breakage visible instead of a silent deletion.
func objectSkipReason(ctx context.Context, err error) (string, bool) {
	if code, _, ok := serverError(err); ok {
		return fmt.Sprintf("the server answered error %d", code), true
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return "the read ran out of time", true
	}
	return "", false
}

// describeTable reads one object's DESCRIBE FORMATTED answer. An object dropped
// between the listing and this read is skipped here and quietly, because it is
// genuinely gone; every other failure comes back formatted, for the caller to decide
// whether it skips the object or the database — see objectSkipReason.
func (d *Driver) describeTable(ctx context.Context, databaseName, tableName string) (*describedTable, error) {
	query := fmt.Sprintf("DESCRIBE FORMATTED %s.%s", dbmysql.QuoteIdentifier(databaseName), dbmysql.QuoteIdentifier(tableName))
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		if code, _, ok := serverError(err); ok && (code == errTableNotExist || code == errDatabaseNotExist) {
			slog.Debug("skipping an object that vanished during the sync", "database", databaseName, "table", tableName)
			return nil, nil
		}
		return nil, formatQueryError(query, err)
	}
	defer rows.Close()

	table := &describedTable{name: tableName}
	for rows.Next() {
		var row describeRow
		if err := rows.Scan(&row.name, &row.dataType, &row.comment); err != nil {
			return nil, errors.Wrapf(err, "failed to scan a row of %q", query)
		}
		table.read(row)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrapf(err, "failed to read %q", query)
	}
	table.applyNullability()
	return table, nil
}

// add routes a described object to the list its table type belongs to. It reports
// an object whose type the server did not state, and skips one whose type this
// build does not model.
func (c *tableCollection) add(databaseName string, table *describedTable) error {
	switch table.tableType {
	case managedTableType, externalTableType:
		c.tables = append(c.tables, table.tableMetadata())
	case virtualViewType:
		c.views = append(c.views, &storepb.ViewMetadata{
			Name:       table.name,
			Definition: table.definition,
			Comment:    table.comment,
			Columns:    table.columns,
		})
	case materializedViewType:
		c.materializedViews = append(c.materializedViews, &storepb.MaterializedViewMetadata{
			Name:       table.name,
			Definition: table.definition,
			Comment:    table.comment,
			Columns:    table.columns,
		})
	case "":
		// Every DESCRIBE FORMATTED answer states a Table Type, so an answer without
		// one is truncated or came from a server whose shape this driver does not
		// know. The object exists but its kind is unknown: dropping it would delete a
		// real object on the next diff, and guessing would store it as the wrong kind,
		// so the sync fails and the stored snapshot stays.
		return errors.Errorf("%q.%q was described without a Table Type; the answer is incomplete", databaseName, table.name)
	default:
		// The object exists, but this driver has no list for its kind — a type a
		// future server adds, or the legacy index table Hive no longer creates.
		// Skipping keeps the rest of the database converging; the warning is what
		// makes its absence from the diff visible instead of silent.
		slog.Warn("skipping an object whose table type this driver does not model",
			"database", databaseName, "table", table.name, "tableType", table.tableType)
	}
	return nil
}

// cellString reads one value of a statement's answer as a string. The driver
// answers strings and, for a value it could not type, bytes.
func cellString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case []byte:
		return string(typed)
	default:
		return fmt.Sprint(typed)
	}
}
