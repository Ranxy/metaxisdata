package dataquality

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// metadataColumns is the resolver's path from registry metadata to ColumnInfo. The
// engine-specific classification and enum collation decision must happen there:
// SQL Server's timestamp/rowversion spelling arrives as a binary string, and a
// MySQL enum's collation decides its case sensitivity.
func TestMetadataColumnsClassifyEngineTypesAndEnumCollation(t *testing.T) {
	t.Parallel()

	table := func(columns ...*storepb.ColumnMetadata) *storepb.StoredMetadata {
		return &storepb.StoredMetadata{Type: &storepb.StoredMetadata_TableMetadata{
			TableMetadata: &storepb.TableMetadata{Columns: columns},
		}}
	}

	mssqlColumns, err := metadataColumns(table(
		&storepb.ColumnMetadata{Name: "id", Type: "int"},
		&storepb.ColumnMetadata{Name: "version", Type: "timestamp"},
		&storepb.ColumnMetadata{Name: "row_version", Type: "rowversion"},
		&storepb.ColumnMetadata{Name: "created_at", Type: "datetime2"},
	), storepb.MetaType_TABLE, storepb.Engine_MSSQL)
	require.NoError(t, err)
	require.Equal(t, []ColumnInfo{
		{Name: "id", Type: "int", Kind: ColumnKindNumeric, Engine: storepb.Engine_MSSQL},
		{Name: "version", Type: "timestamp", Kind: ColumnKindString, Engine: storepb.Engine_MSSQL},
		{Name: "row_version", Type: "rowversion", Kind: ColumnKindString, Engine: storepb.Engine_MSSQL},
		{Name: "created_at", Type: "datetime2", Kind: ColumnKindTemporal, Engine: storepb.Engine_MSSQL},
	}, mssqlColumns)

	clickhouseColumns, err := metadataColumns(table(
		&storepb.ColumnMetadata{Name: "created_at", Type: "DateTime64(3, 'UTC')"},
	), storepb.MetaType_TABLE, storepb.Engine_CLICKHOUSE)
	require.NoError(t, err)
	require.Equal(t, []ColumnInfo{
		{Name: "created_at", Type: "DateTime64(3, 'UTC')", Kind: ColumnKindTemporal, Engine: storepb.Engine_CLICKHOUSE},
	}, clickhouseColumns)

	mysqlColumns, err := metadataColumns(table(
		&storepb.ColumnMetadata{Name: "cs", Type: "enum('draft','active')", Collation: "utf8mb4_0900_as_cs"},
		&storepb.ColumnMetadata{Name: "ci", Type: "enum('draft','active')", Collation: "utf8mb4_0900_ai_ci"},
		&storepb.ColumnMetadata{Name: "bin", Type: "enum('draft','active')", Collation: "binary"},
		&storepb.ColumnMetadata{Name: "name", Type: "varchar(10)", Collation: "utf8mb4_0900_as_cs"},
	), storepb.MetaType_TABLE, storepb.Engine_MYSQL)
	require.NoError(t, err)
	require.False(t, mysqlColumns[0].EnumCaseInsensitive)
	require.True(t, mysqlColumns[0].EnumErrorMember)
	require.True(t, mysqlColumns[1].EnumCaseInsensitive)
	require.True(t, mysqlColumns[1].EnumErrorMember)
	require.False(t, mysqlColumns[2].EnumCaseInsensitive)
	require.True(t, mysqlColumns[2].EnumErrorMember)
	require.False(t, mysqlColumns[3].EnumCaseInsensitive, "a non-enum column carries no enum semantics")
	require.False(t, mysqlColumns[3].EnumErrorMember)
}

// enforcedKeyColumns reports the key the engine enforces unique, so it must keep the
// key order, use the registry's own spelling, understand the way each engine prints an
// index key, and refuse a key that is not a plain column.
func TestEnforcedKeyColumns(t *testing.T) {
	t.Parallel()

	columns := []ColumnInfo{
		{Name: "id"},
		{Name: "ID"},
		{Name: "TeamID"},
		{Name: "agent_id"},
		{Name: "email"},
	}
	table := func(indexes ...*storepb.IndexMetadata) *storepb.StoredMetadata {
		return &storepb.StoredMetadata{Type: &storepb.StoredMetadata_TableMetadata{
			TableMetadata: &storepb.TableMetadata{Indexes: indexes},
		}}
	}
	primary := func(expressions ...string) *storepb.IndexMetadata {
		return &storepb.IndexMetadata{Name: "pkey", Primary: true, Expressions: expressions}
	}

	require.Equal(t,
		[]string{"id", "agent_id"},
		enforcedKeyColumns(table(primary("id", "agent_id")), storepb.MetaType_TABLE, columns))

	// PostgreSQL prints a mixed-case or reserved word the way it must be written,
	// so the key arrives quoted; SQL Server may bracket it.
	require.Equal(t,
		[]string{"TeamID"},
		enforcedKeyColumns(table(primary(`"TeamID"`)), storepb.MetaType_TABLE, columns))
	require.Equal(t,
		[]string{"ID"},
		enforcedKeyColumns(table(primary("[ID]")), storepb.MetaType_TABLE, columns))
	require.Equal(t,
		[]string{"agent_id"},
		enforcedKeyColumns(table(primary("agent_id DESC")), storepb.MetaType_TABLE, columns))

	// A generic unique secondary index is not the enforced row key.
	require.Nil(t, enforcedKeyColumns(table(&storepb.IndexMetadata{
		Name:        "email_key",
		Unique:      true,
		Expressions: []string{"email"},
	}), storepb.MetaType_TABLE, columns))

	// StarRocks/Doris UNIQUE KEY tables record the enforced row key without a SQL
	// primary key; the key model is still the sample locator.
	require.Equal(t,
		[]string{"email"},
		enforcedKeyColumns(table(&storepb.IndexMetadata{
			Name:        "UNIQUE",
			Type:        store.UniqueKeyIndexType,
			Unique:      true,
			Expressions: []string{"email"},
		}), storepb.MetaType_TABLE, columns))

	// A functional key, or a key carrying a collation clause, names no single
	// column to select: the sample falls back to the checked columns.
	require.Nil(t, enforcedKeyColumns(table(primary("lower(email)")), storepb.MetaType_TABLE, columns))
	require.Nil(t, enforcedKeyColumns(table(primary(`email COLLATE "C"`)), storepb.MetaType_TABLE, columns))

	// Relations the sync records no index for have no key to add.
	require.Nil(t, enforcedKeyColumns(&storepb.StoredMetadata{}, storepb.MetaType_TABLE, columns))
	require.Nil(t, enforcedKeyColumns(&storepb.StoredMetadata{
		Type: &storepb.StoredMetadata_ExternalTableMetadata{
			ExternalTableMetadata: &storepb.ExternalTableMetadata{},
		},
	}, storepb.MetaType_EXTERNAL_TABLE, columns))
}

// A ClickHouse table declares no key constraint, so its sorting key locates a sampled
// row without making a value unique. It must reach LocatorColumns and never KeyColumns:
// the recommendation pass skips a single-column enforced key, not a sorting key.
func TestTargetKeyColumnsSeparateTheSortingKeyFromTheUniqueKey(t *testing.T) {
	t.Parallel()

	columns := []ColumnInfo{{Name: "id"}, {Name: "ts"}, {Name: "amount"}}
	metadata := &storepb.StoredMetadata{Type: &storepb.StoredMetadata_TableMetadata{TableMetadata: &storepb.TableMetadata{
		Name:        "parted",
		SortingKeys: []string{"id", "toYYYYMM(ts)"},
	}}}

	// A functional sorting key names no column, so it is skipped rather than guessed at.
	keyColumns, locatorColumns := targetKeyColumns(metadata, storepb.MetaType_TABLE, columns)
	require.Nil(t, keyColumns)
	require.Equal(t, []string{"id"}, locatorColumns)

	// A recorded primary index is the enforced key, and it locates the sample too.
	metadata.GetTableMetadata().Indexes = []*storepb.IndexMetadata{{
		Name:        "pk",
		Expressions: []string{"amount"},
		Primary:     true,
	}}
	keyColumns, locatorColumns = targetKeyColumns(metadata, storepb.MetaType_TABLE, columns)
	require.Equal(t, []string{"amount"}, keyColumns)
	require.Equal(t, []string{"amount"}, locatorColumns)

	// A relation with neither a key nor a sorting key carries neither list.
	keyColumns, locatorColumns = targetKeyColumns(&storepb.StoredMetadata{}, storepb.MetaType_TABLE, columns)
	require.Nil(t, keyColumns)
	require.Nil(t, locatorColumns)
}
