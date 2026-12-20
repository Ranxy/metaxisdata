package starrocks

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
)

// SyncInstance's system-database exclusion is engine-aware: StarRocks's
// read-only `sys` metadatabase and Doris's engine-owned `__internal_schema`
// (audit log and other internal tables) must be excluded so they are not
// imported as user databases. Each name is engine-specific, so neither engine
// drops the other's: Doris has no `sys`, StarRocks has no `__internal_schema`,
// and excluding either there would hide a user database of that name.
func TestSystemDatabaseExclusion(t *testing.T) {
	t.Parallel()

	sr := (&Driver{dbType: storepb.Engine_STARROCKS}).systemDatabaseExclusion()
	require.Contains(t, sr, "'sys'", "StarRocks sync must exclude the sys metadatabase")
	require.Contains(t, sr, "'information_schema'")
	require.Contains(t, sr, "'_statistics_'")
	require.NotContains(t, sr, "'__internal_schema'", "StarRocks must not exclude Doris's internal schema")

	doris := (&Driver{dbType: storepb.Engine_DORIS}).systemDatabaseExclusion()
	require.NotContains(t, doris, "'sys'", "Doris must not exclude sys (StarRocks-only)")
	require.Contains(t, doris, "'information_schema'")
	require.Contains(t, doris, "'_statistics_'")
	require.Contains(t, doris, "'__internal_schema'", "Doris sync must exclude the __internal_schema metadatabase")
}

// StarRocks reports materialized views in information_schema.tables with
// TABLE_TYPE='VIEW' and omits them from information_schema.views, while Doris
// reports them as 'BASE TABLE'. Membership in the materialized-view set is the
// authoritative signal.
func TestIsMaterializedView(t *testing.T) {
	t.Parallel()

	mvMap := map[db.TableKey]*storepb.MaterializedViewMetadata{
		{Schema: "", Table: "mv_async"}: {Name: "mv_async"},
	}
	mvKey := db.TableKey{Schema: "", Table: "mv_async"}

	// StarRocks reports the MV as VIEW; Doris as BASE TABLE; both map to an MV.
	require.True(t, isMaterializedView(viewTableType, mvKey, mvMap))
	require.True(t, isMaterializedView(baseTableType, mvKey, mvMap))
	require.True(t, isMaterializedView(materializedViewType, mvKey, mvMap))

	// A name absent from the MV set is never a materialized view.
	require.False(t, isMaterializedView(viewTableType, db.TableKey{Table: "v_regular"}, mvMap))
	require.False(t, isMaterializedView(baseTableType, db.TableKey{Table: "sales"}, mvMap))
}

// StarRocks synchronous rollups are listed in
// information_schema.materialized_views with REFRESH_TYPE='ROLLUP' but, unlike
// async materialized views, have no information_schema.tables row (they are
// rollup indexes on the base table). Only confirmed rollups are excluded; async
// refresh types are kept so a future refresh type is not silently dropped. The
// query coalesces SQL NULL to the empty string via IFNULL (database/sql cannot
// scan NULL into a string), so a NULL refresh type reaches this check as the
// empty string, which must also be kept.
func TestIsSyncRollup(t *testing.T) {
	t.Parallel()

	require.True(t, isSyncRollup("ROLLUP"))
	require.False(t, isSyncRollup("ASYNC"))
	require.False(t, isSyncRollup("MANUAL"))
	require.False(t, isSyncRollup(""))
}

// Doris and StarRocks report a BITMAP or HLL column's default as the raw
// serialized empty value, a single 0x00 byte. Metadata is stored in a PostgreSQL
// jsonb column, which rejects U+0000 with SQLSTATE 22P05 and takes the whole
// database's sync batch down, so the driver must drop the byte instead.
func TestSetColumnMetadataDefaultStripsNUL(t *testing.T) {
	t.Parallel()

	bitmap := &storepb.ColumnMetadata{Type: "bitmap"}
	setColumnMetadataDefault(bitmap, sql.NullString{String: "\x00", Valid: true}, false, "")
	require.Equal(t, "", bitmap.Default)

	// An ordinary default is preserved exactly.
	literal := &storepb.ColumnMetadata{Type: "varchar(10)"}
	setColumnMetadataDefault(literal, sql.NullString{String: "hello", Valid: true}, true, "")
	require.Equal(t, "hello", literal.Default)
}

func TestSanitizeCatalogString(t *testing.T) {
	t.Parallel()

	require.Equal(t, "", sanitizeCatalogString("\x00"))
	require.Equal(t, "BASE TABLE", sanitizeCatalogString("BASE TABLE\x00"))
	require.Equal(t, "ab", sanitizeCatalogString("a\x00b"))
	require.Equal(t, "plain", sanitizeCatalogString("plain"))
}

// The catalog's nullability must reach the stored metadata: the structure
// fingerprint, schema-drift rules and the metadata browser all read it from
// there, and this engine has no other source for it.
func TestNewColumnMetadataRecordsNullability(t *testing.T) {
	t.Parallel()

	nullable, err := newColumnMetadata("email", 2, sql.NullString{}, "YES", "varchar(128)", "utf8mb4", "utf8mb4_bin", "contact", "")
	require.NoError(t, err)
	require.True(t, nullable.GetNullable())
	require.Equal(t, int32(2), nullable.GetPosition())
	require.Equal(t, "varchar(128)", nullable.GetType())
	require.Equal(t, "contact", nullable.GetComment())

	notNull, err := newColumnMetadata("id", 1, sql.NullString{}, "NO", "bigint", "", "", "", "")
	require.NoError(t, err)
	require.False(t, notNull.GetNullable())

	// A value the catalog does not define is an error, not a silent false.
	_, err = newColumnMetadata("bad", 3, sql.NullString{}, "MAYBE", "text", "", "", "", "")
	require.Error(t, err)
}

// StarRocks reports a PRIMARY KEY table's key columns as PRI and a UNIQUE KEY
// table's as UNI; Doris reports UNI for its UNIQUE KEY tables. DUPLICATE and
// AGGREGATE tables report DUP and AGG, and a non-key column an empty value: only
// PRI and UNI mark a key model that enforces uniqueness, so the others must never
// become an index (that would make uniqueness checks look redundant and let
// failure samples skip key columns).
func TestKeyModelForColumnKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		columnKey string
		want      keyModel
	}{
		{name: "StarRocks PRIMARY KEY table", columnKey: "PRI", want: keyModelPrimary},
		{name: "StarRocks or Doris UNIQUE KEY table", columnKey: "UNI", want: keyModelUnique},
		{name: "primary key with case and whitespace", columnKey: " pri ", want: keyModelPrimary},
		{name: "unique key with case and whitespace", columnKey: " uni ", want: keyModelUnique},
		{name: "DUPLICATE KEY table is not unique", columnKey: "DUP", want: keyModelNone},
		{name: "AGGREGATE KEY table is not unique", columnKey: "AGG", want: keyModelNone},
		{name: "non-key column", columnKey: "", want: keyModelNone},
		{name: "non-unique index", columnKey: "MUL", want: keyModelNone},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, keyModelForColumnKey(tc.columnKey))
		})
	}
}

// Columns are read in ORDINAL_POSITION order, which is a key's declared order
// because both engines require key columns to be the leading columns. Collecting
// them must keep that order and carry the COLUMN_KEY model, and must not pick up a
// duplicate, aggregate, non-unique-index or non-key column.
func TestRecordKeyColumnKeepsKeyOrderAndModelAndSkipsNonKeyColumns(t *testing.T) {
	t.Parallel()

	events := db.TableKey{Table: "events"}
	accounts := db.TableKey{Table: "accounts"}
	logs := db.TableKey{Table: "logs"}
	plain := db.TableKey{Table: "notes"}
	keyColumns := make(map[db.TableKey][]keyColumn)

	recordKeyColumn(keyColumns, events, "id", "PRI")
	recordKeyColumn(keyColumns, events, "event_date", "PRI")
	recordKeyColumn(keyColumns, accounts, "tenant_id", "UNI")
	recordKeyColumn(keyColumns, accounts, "name", "UNI")
	recordKeyColumn(keyColumns, logs, "id", "DUP")
	recordKeyColumn(keyColumns, logs, "message", "AGG")
	recordKeyColumn(keyColumns, logs, "extra", "MUL")
	recordKeyColumn(keyColumns, plain, "body", "")

	require.Equal(t, []keyColumn{
		{name: "id", model: keyModelPrimary},
		{name: "event_date", model: keyModelPrimary},
	}, keyColumns[events])
	require.Equal(t, []keyColumn{
		{name: "tenant_id", model: keyModelUnique},
		{name: "name", model: keyModelUnique},
	}, keyColumns[accounts])
	require.Empty(t, keyColumns[logs], "DUP, AGG and MUL columns must never form a key index")
	require.Empty(t, keyColumns[plain], "a table with no key columns has no key index")
}

// The key-model index must be a unique index whose name and type record the key
// model and whose expressions are the key columns in order. Only a PRIMARY KEY model
// sets Primary; a UNIQUE KEY model is the enforced row key without claiming to be a
// SQL primary key. A table with no key columns gets no index.
func TestNewKeyIndex(t *testing.T) {
	t.Parallel()

	require.Nil(t, newKeyIndex(nil))
	require.Nil(t, newKeyIndex([]keyColumn{}))
	require.Nil(t, newKeyIndex([]keyColumn{{name: "id", model: keyModelNone}}))

	primary := newKeyIndex([]keyColumn{{name: "id", model: keyModelPrimary}})
	require.NotNil(t, primary)
	require.Equal(t, "PRIMARY", primary.GetName())
	require.Equal(t, "PRIMARY KEY", primary.GetType())
	require.True(t, primary.GetPrimary())
	require.True(t, primary.GetUnique())
	require.Equal(t, []string{"id"}, primary.GetExpressions())

	primaryComposite := newKeyIndex([]keyColumn{
		{name: "id", model: keyModelPrimary},
		{name: "event_date", model: keyModelPrimary},
	})
	require.Equal(t, "PRIMARY", primaryComposite.GetName())
	require.Equal(t, "PRIMARY KEY", primaryComposite.GetType())
	require.Equal(t, []string{"id", "event_date"}, primaryComposite.GetExpressions())

	unique := newKeyIndex([]keyColumn{{name: "tenant_id", model: keyModelUnique}})
	require.NotNil(t, unique)
	require.Equal(t, "UNIQUE", unique.GetName())
	require.Equal(t, "UNIQUE KEY", unique.GetType())
	require.False(t, unique.GetPrimary())
	require.True(t, unique.GetUnique())
	require.Equal(t, []string{"tenant_id"}, unique.GetExpressions())

	uniqueComposite := newKeyIndex([]keyColumn{
		{name: "tenant_id", model: keyModelUnique},
		{name: "name", model: keyModelUnique},
	})
	require.Equal(t, "UNIQUE", uniqueComposite.GetName())
	require.Equal(t, "UNIQUE KEY", uniqueComposite.GetType())
	require.False(t, uniqueComposite.GetPrimary())
	require.Equal(t, []string{"tenant_id", "name"}, uniqueComposite.GetExpressions())

	// A table whose columns carried only DUP, AGG, MUL or an empty COLUMN_KEY
	// records no key columns and therefore gets no index.
	nonUnique := make(map[db.TableKey][]keyColumn)
	logs := db.TableKey{Table: "logs"}
	recordKeyColumn(nonUnique, logs, "id", "DUP")
	recordKeyColumn(nonUnique, logs, "message", "AGG")
	recordKeyColumn(nonUnique, logs, "extra", "MUL")
	recordKeyColumn(nonUnique, logs, "body", "")
	require.Nil(t, newKeyIndex(nonUnique[logs]))

	// The index owns its expression list; the caller passes the sync loop's
	// per-table accumulator.
	keyColumns := []keyColumn{{name: "id", model: keyModelPrimary}}
	index := newKeyIndex(keyColumns)
	keyColumns[0].name = "changed"
	require.Equal(t, []string{"id"}, index.GetExpressions())
}
