package hive

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// The fixtures below are the rows Hive 4.0.1 answers for a DESCRIBE FORMATTED,
// captured from a live server over gohive — the same path the driver reads — and
// transcribed cell by cell, SQL NULLs and padding included.
//
// The shape is not uniform, which is what makes a fixture worth pinning: the column
// block states no padding and always states a comment string, while the
// table-information, parameter and storage blocks pad both cells to a fixed width;
// a heading states only its first cell; and a view's query continuation line puts
// its text in the comment cell while the data type cell holds nothing but padding.

// fieldWidth is the width the server's formatter pads a cell to.
const fieldWidth = 20

func cell(value string) sql.NullString {
	return sql.NullString{String: value, Valid: true}
}

// absent is a cell the server answers as SQL NULL.
var absent = sql.NullString{}

// padded renders a cell the way the formatter does.
func padded(value string) string {
	if len(value) >= fieldWidth {
		return value
	}
	return value + strings.Repeat(" ", fieldWidth-len(value))
}

// columnRow is one row of the column block: neither cell is padded, and the comment
// is a stated string that is empty when the column has none.
func columnRow(name, dataType, comment string) describeRow {
	return describeRow{name: cell(name), dataType: cell(dataType), comment: cell(comment)}
}

// fieldRow is one row of the Detailed Table Information or Storage Information
// block, whose label and value are both padded.
func fieldRow(label, value string) describeRow {
	return describeRow{name: cell(padded(label)), dataType: cell(padded(value)), comment: absent}
}

// blockRow opens a block: the label in the first cell and NULL in the rest.
func blockRow(label string) describeRow {
	return describeRow{name: cell(label), dataType: absent, comment: absent}
}

// separatorRow is the blank row the server prints after a block: an empty string in
// the first cell and NULL in the other two.
func separatorRow() describeRow {
	return describeRow{name: cell(""), dataType: absent, comment: absent}
}

// columnHeadingRow is the heading of the partition block, and the only heading that
// states all three cells.
func columnHeadingRow() describeRow {
	return describeRow{name: cell("# col_name"), dataType: cell("data_type"), comment: cell("comment")}
}

// parameterRow is one row of a parameter block: the key is the second cell and the
// value the third, because the formatter leaves the first empty.
func parameterRow(key, value string) describeRow {
	return describeRow{name: cell(""), dataType: cell(padded(key)), comment: cell(padded(value))}
}

// queryLabelRow opens a view's query: the label in the first cell and the first line
// of the query in the second.
func queryLabelRow(label, firstLine string) describeRow {
	return describeRow{name: cell(padded(label)), dataType: cell(padded(firstLine)), comment: absent}
}

// queryRow is one continuation line of a view's query: the first two cells are
// padding and the line itself is in the third.
func queryRow(line string) describeRow {
	return describeRow{name: cell(""), dataType: cell(padded("")), comment: cell(padded(line))}
}

func readTable(t *testing.T, rows []describeRow) *describedTable {
	t.Helper()
	table := &describedTable{name: "t_part"}
	for _, describedRow := range rows {
		table.read(describedRow)
	}
	// The driver applies what the constraint block says once the whole answer has
	// been read, because that block comes after the columns it is about.
	table.applyNullability()
	return table
}

// TestReadExternalPartitionedTable pins the shape Hive 4 answers for the table type
// it creates by default, transcribed from
// `DESCRIBE FORMATTED fix_driver_probe.t_part`: the partition column is a column of
// the table and comes after the data columns under a three-cell heading, the comment
// is a table parameter rather than a field of its own, and the storage format is
// stated only as a SerDe class.
func TestReadExternalPartitionedTable(t *testing.T) {
	t.Parallel()

	table := readTable(t, []describeRow{
		columnRow("order_id", "bigint", "the order identifier"),
		columnRow("customer_id", "int", ""),
		columnRow("amount", "decimal(18,2)", `alpha\nbeta`),
		columnRow("tags", "array<string>", ""),
		columnRow("attrs", "map<string,string>", ""),
		columnRow("addr", "struct<city:string,zip:string>", ""),
		columnRow("created_at", "timestamp", ""),
		separatorRow(),
		blockRow("# Partition Information"),
		columnHeadingRow(),
		columnRow("dt", "string", ""),
		separatorRow(),
		blockRow("# Detailed Table Information"),
		fieldRow("Database:", "fix_driver_probe"),
		fieldRow("OwnerType:", "USER"),
		fieldRow("Owner:", "root"),
		fieldRow("CreateTime:", "Sun Dec 13 18:35:15 CST 2026"),
		fieldRow("LastAccessTime:", "UNKNOWN"),
		fieldRow("Retention:", "0"),
		fieldRow("Location:", "file:/opt/hive/data/warehouse/fix_driver_probe.db/t_part"),
		fieldRow("Table Type:", "EXTERNAL_TABLE"),
		blockRow("Table Parameters:"),
		parameterRow("COLUMN_STATS_ACCURATE", `{\"BASIC_STATS\":\"true\"}`),
		parameterRow("EXTERNAL", "TRUE"),
		parameterRow("bucketing_version", "2"),
		parameterRow("comment", "orders fact"),
		parameterRow("custom.prop", "v1"),
		parameterRow("numFiles", "0"),
		parameterRow("numPartitions", "0"),
		parameterRow("numRows", "0"),
		parameterRow("rawDataSize", "0"),
		parameterRow("totalSize", "0"),
		parameterRow("transient_lastDdlTime", "1797158115"),
		separatorRow(),
		blockRow("# Storage Information"),
		fieldRow("SerDe Library:", "org.apache.hadoop.hive.ql.io.parquet.serde.ParquetHiveSerDe"),
		fieldRow("InputFormat:", "org.apache.hadoop.hive.ql.io.parquet.MapredParquetInputFormat"),
		fieldRow("OutputFormat:", "org.apache.hadoop.hive.ql.io.parquet.MapredParquetOutputFormat"),
		fieldRow("Compressed:", "No"),
		fieldRow("Num Buckets:", "-1"),
		fieldRow("Bucket Columns:", "[]"),
		fieldRow("Sort Columns:", "[]"),
		blockRow("Storage Desc Params:"),
		parameterRow("serialization.format", "1"),
	})

	require.Equal(t, externalTableType, table.tableType)
	require.Equal(t, "root", table.owner)
	require.Equal(t, "orders fact", table.comment)
	require.Zero(t, table.rowCount)
	require.Zero(t, table.dataSize)
	require.Equal(t, "PARQUET", storageFormat(table.serde))

	// The three-cell heading of the partition block is not a column, and the
	// partition column is the last column rather than a separate list.
	names := make([]string, 0, len(table.columns))
	for _, column := range table.columns {
		names = append(names, column.Name)
	}
	require.Equal(t, []string{"order_id", "customer_id", "amount", "tags", "attrs", "addr", "created_at", "dt"}, names)
	require.Equal(t, "decimal(18,2)", table.columns[2].Type)
	require.Equal(t, "struct<city:string,zip:string>", table.columns[5].Type)
	require.Equal(t, int32(8), table.columns[7].Position)
	// A column with no comment states an empty string, not a missing cell.
	require.Equal(t, "", table.columns[1].Comment)
	// The answer states no NOT NULL constraint for this table, so its columns accept
	// NULL; the field's zero value would claim the opposite.
	require.True(t, table.columns[0].Nullable)
	require.True(t, table.columns[7].Nullable)

	// EXTERNAL survives in create_options because it is the only remaining evidence
	// of the table type, while the statistics and the DDL timestamp do not.
	require.Equal(t, "EXTERNAL=TRUE, custom.prop=v1", table.createOptions())
}

// TestReadNotNullConstraintsSetColumnNullability pins where nullability comes from.
// Hive prints it after the columns, as one three-row record per NOT NULL constraint
// (Table, Constraint Name, Column Name), transcribed from
// `DESCRIBE FORMATTED probe_p3.t_nn`. Every column was stored as NOT NULL because
// the field's zero value says so and nothing read this block, which made the browser
// state the opposite of what the table declares.
func TestReadNotNullConstraintsSetColumnNullability(t *testing.T) {
	t.Parallel()

	table := readTable(t, []describeRow{
		columnRow("id", "int", ""),
		columnRow("s", "string", ""),
		separatorRow(),
		blockRow("# Detailed Table Information"),
		fieldRow("Table Type:", "EXTERNAL_TABLE"),
		blockRow("# Storage Information"),
		fieldRow("SerDe Library:", "org.apache.hadoop.hive.ql.io.parquet.serde.ParquetHiveSerDe"),
		blockRow("# Constraints"),
		separatorRow(),
		blockRow("# Not Null Constraints"),
		fieldRow("Table:", "probe_p3.t_nn"),
		fieldRow("Constraint Name:", "nn_209193230_1797161099835_0"),
		fieldRow("Column Name:", "id"),
		separatorRow(),
	})

	require.Len(t, table.columns, 2, "a constraint row must not become a column")
	require.False(t, table.columns[0].Nullable)
	require.True(t, table.columns[1].Nullable)
}

// TestReadViewKeepsTheExpandedQuery pins the view shape, transcribed from
// `DESCRIBE FORMATTED fix_driver_probe.v_multiline`: the query is printed one
// continuation row per line of the original text, its text sits in the comment cell
// (the data type cell is padding only), and the expanded query is the one kept
// because it qualifies every identifier.
func TestReadViewKeepsTheExpandedQuery(t *testing.T) {
	t.Parallel()

	table := readTable(t, []describeRow{
		columnRow("order_id", "bigint", ""),
		columnRow("amount", "decimal(18,2)", ""),
		separatorRow(),
		blockRow("# Detailed Table Information"),
		fieldRow("Database:", "fix_driver_probe"),
		fieldRow("OwnerType:", "USER"),
		fieldRow("Owner:", "root"),
		fieldRow("CreateTime:", "Sun Dec 13 18:31:40 CST 2026"),
		fieldRow("LastAccessTime:", "UNKNOWN"),
		fieldRow("Retention:", "0"),
		fieldRow("Table Type:", "VIRTUAL_VIEW"),
		blockRow("Table Parameters:"),
		parameterRow("bucketing_version", "2"),
		parameterRow("transient_lastDdlTime", "1797157900"),
		separatorRow(),
		blockRow("# Storage Information"),
		fieldRow("SerDe Library:", "null"),
		fieldRow("InputFormat:", "org.apache.hadoop.mapred.TextInputFormat"),
		fieldRow("OutputFormat:", "org.apache.hadoop.hive.ql.io.HiveIgnoreKeyTextOutputFormat"),
		fieldRow("Compressed:", "No"),
		fieldRow("Num Buckets:", "-1"),
		fieldRow("Bucket Columns:", "[]"),
		fieldRow("Sort Columns:", "[]"),
		separatorRow(),
		blockRow("# View Information"),
		queryLabelRow("Original Query:", "SELECT order_id,"),
		queryRow("       amount"),
		queryRow("FROM t_part"),
		queryRow("WHERE amount > 0"),
		queryLabelRow("Expanded Query:", "SELECT `t_part`.`order_id`,"),
		queryRow("       `t_part`.`amount`"),
		queryRow("FROM `fix_driver_probe`.`t_part`"),
		queryRow("WHERE `t_part`.`amount` > 0"),
	})

	require.Equal(t, virtualViewType, table.tableType)
	require.Empty(t, table.comment)
	require.Equal(t,
		"SELECT `t_part`.`order_id`,\n       `t_part`.`amount`\nFROM `fix_driver_probe`.`t_part`\nWHERE `t_part`.`amount` > 0",
		table.definition,
	)
}

// TestReadColumnCommentIsUnescaped pins the two comment paths agreeing. The
// metastore holds `alpha<newline>beta` for this column; the server prints it escaped
// as `alpha\nbeta`, and reading the cell raw stored the eight characters a user sees
// instead of the newline the metastore holds, while the table comment beside it was
// already decoded.
func TestReadColumnCommentIsUnescaped(t *testing.T) {
	t.Parallel()

	table := readTable(t, []describeRow{
		columnRow("amount", "decimal(18,2)", `alpha\nbeta`),
		blockRow("# Detailed Table Information"),
		fieldRow("Table Type:", "EXTERNAL_TABLE"),
		blockRow("Table Parameters:"),
		parameterRow("comment", `first\nsecond`),
	})

	require.Equal(t, "alpha\nbeta", table.columns[0].Comment)
	require.Equal(t, "first\nsecond", table.comment)
}

// TestReadStopsAtAnUnknownHeading pins that a block this package does not read
// cannot leak a cell into a field it does read. Hive prints further blocks after
// storage, and a SerDe-looking row inside one of them must not overwrite the
// storage format.
func TestReadStopsAtAnUnknownHeading(t *testing.T) {
	t.Parallel()

	table := readTable(t, []describeRow{
		columnRow("id", "int", ""),
		blockRow("# Detailed Table Information"),
		fieldRow("Table Type:", "MANAGED_TABLE"),
		blockRow("# Storage Information"),
		fieldRow("SerDe Library:", "org.apache.hadoop.hive.ql.io.orc.OrcSerde"),
		blockRow("# Constraints"),
		fieldRow("SerDe Library:", "not-a-serde"),
	})

	require.Equal(t, "ORC", storageFormat(table.serde))
}

// TestReadIgnoresAColumnWithoutAType pins that the heading and separator rows of
// the column block, which state no data type, do not become columns.
func TestReadIgnoresAColumnWithoutAType(t *testing.T) {
	t.Parallel()

	table := readTable(t, []describeRow{
		columnHeadingRow(),
		columnRow("id", "int", ""),
		separatorRow(),
		columnRow("orphan", "", ""),
	})

	require.Len(t, table.columns, 1)
	require.Equal(t, "id", table.columns[0].Name)
}

// TestReadViewEndsAtTheNextLabel pins that a query stops at the next labeled row,
// so a field that follows the view block cannot be appended to its text.
func TestReadViewEndsAtTheNextLabel(t *testing.T) {
	t.Parallel()

	table := readTable(t, []describeRow{
		blockRow("# View Information"),
		queryLabelRow("Original Query:", "SELECT 1"),
		fieldRow("Some Other Field:", "ignored"),
		queryRow("must not be appended"),
	})

	require.Equal(t, "SELECT 1", table.definition)
}

// TestTableMetadataMapsTheDescribedFields pins the stored shape, not the parse:
// what a reader of the registry sees for a table.
func TestTableMetadataMapsTheDescribedFields(t *testing.T) {
	t.Parallel()

	table := readTable(t, []describeRow{
		columnRow("id", "int", ""),
		blockRow("# Detailed Table Information"),
		fieldRow("Owner:", "hive"),
		fieldRow("Table Type:", "MANAGED_TABLE"),
		blockRow("Table Parameters:"),
		parameterRow("numRows", "1200"),
		parameterRow("totalSize", "4096"),
		parameterRow("comment", "a managed table"),
		blockRow("# Storage Information"),
		fieldRow("SerDe Library:", "org.apache.hadoop.hive.serde2.lazy.LazySimpleSerDe"),
	})

	metadata := table.tableMetadata()
	require.Equal(t, "t_part", metadata.GetName())
	require.Equal(t, "hive", metadata.GetOwner())
	require.Equal(t, "a managed table", metadata.GetComment())
	require.Equal(t, int64(1200), metadata.GetRowCount())
	require.Equal(t, int64(4096), metadata.GetDataSize())
	require.Equal(t, "TEXTFILE", metadata.GetEngine())
	// A managed table declares nothing, so it has no create options.
	require.Empty(t, metadata.GetCreateOptions())
	require.Len(t, metadata.GetColumns(), 1)
}

// TestStorageFormatNamesTheFileFormat pins the mapping the table page relies on.
func TestStorageFormatNamesTheFileFormat(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name  string
		serde string
		want  string
	}{
		{"parquet", "org.apache.hadoop.hive.ql.io.parquet.serde.ParquetHiveSerDe", "PARQUET"},
		{"orc", "org.apache.hadoop.hive.ql.io.orc.OrcSerde", "ORC"},
		{"avro", "org.apache.hadoop.hive.serde2.avro.AvroSerDe", "AVRO"},
		{"json", "org.apache.hive.hcatalog.data.JsonSerDe", "JSON"},
		{"csv", "org.apache.hadoop.hive.serde2.OpenCSVSerde", "CSV"},
		{"text", "org.apache.hadoop.hive.serde2.lazy.LazySimpleSerDe", "TEXTFILE"},
		// A view states its SerDe as the four letters of SQL NULL, not as a class.
		{"view", "null", ""},
		{"empty", "", ""},
		// An unknown SerDe keeps its class, without the package path.
		{"unknown", "com.example.CustomSerDe", "CustomSerDe"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, testCase.want, storageFormat(testCase.serde))
		})
	}
}

// TestParseStatistic pins that an uncollected statistic, which Hive spells -1, is
// reported as zero rather than as a negative count.
func TestParseStatistic(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		value string
		want  int64
	}{
		{"1200", 1200},
		{"0", 0},
		{"-1", 0},
		{"", 0},
		{"unknown", 0},
	} {
		t.Run(testCase.value, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, testCase.want, parseStatistic(testCase.value))
		})
	}
}

// TestUnescapeDescribed pins the escape decoding the formatter applies to a text
// cell, which a comment needs to read as the metastore holds it.
func TestUnescapeDescribed(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name  string
		value string
		want  string
	}{
		{"plain", "orders fact", "orders fact"},
		{"newline", `first\nsecond`, "first\nsecond"},
		{"tab", `a\tb`, "a\tb"},
		{"backslash", `a\\b`, `a\b`},
		{"quote", `a\"b`, `a"b`},
		// An unknown escape is data, not an escape.
		{"unknown", `a\qb`, `a\qb`},
		{"trailing", `a\`, `a\`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, testCase.want, unescapeDescribed(testCase.value))
		})
	}
}

// TestCreateOptionsSkipsServerParameters pins that the field carries the table's
// own properties only, in a stable order.
func TestCreateOptionsSkipsServerParameters(t *testing.T) {
	t.Parallel()

	table := &describedTable{parameters: map[string]string{
		"transient_lastDdlTime": "1",
		"numFiles":              "3",
		"bucketing_version":     "2",
		"zebra":                 "last",
		"alpha":                 "first",
	}}
	require.Equal(t, "alpha=first, zebra=last", table.createOptions())

	empty := &describedTable{parameters: map[string]string{"numRows": "1"}}
	require.Empty(t, empty.createOptions())
}

// TestDescribeTableRoutesTheObjectTypes pins which object list each table type
// lands in, and that a type an unknown server adds is skipped rather than guessed
// into a list.
func TestDescribeTableRoutesTheObjectTypes(t *testing.T) {
	t.Parallel()

	collection := &tableCollection{}
	columns := []*storepb.ColumnMetadata{{Name: "user_id"}}
	for _, tableType := range []string{managedTableType, externalTableType, virtualViewType, materializedViewType, "SOMETHING_NEW"} {
		require.NoError(t, collection.add("hive_dev", &describedTable{name: tableType, tableType: tableType, definition: "SELECT 1", columns: columns}))
	}

	// Both base table types are tables: Hive 4 creates external tables by default,
	// and ExternalTableMetadata cannot carry a comment, an owner or a statistic.
	require.Len(t, collection.tables, 2)
	require.Len(t, collection.views, 1)
	require.Len(t, collection.materializedViews, 1)
	// A view's own columns are what column-level lineage and the detail page read;
	// they are listed by the same block a table's columns come from.
	require.Len(t, collection.views[0].GetColumns(), 1)
	require.Len(t, collection.materializedViews[0].GetColumns(), 1)
}

// TestAddRejectsAnObjectWithoutATableType pins that a missing Table Type fails the
// sync instead of dropping the object. Every DESCRIBE FORMATTED states the type, so
// an answer without one is incomplete — a truncated stream, or a server whose shape
// this driver does not know — and dropping the object would delete it from the
// registry on the next diff, silently and for good.
func TestAddRejectsAnObjectWithoutATableType(t *testing.T) {
	t.Parallel()

	collection := &tableCollection{}
	err := collection.add("hive_dev", &describedTable{name: "orders"})
	require.ErrorContains(t, err, `"hive_dev"."orders"`)
	require.ErrorContains(t, err, "without a Table Type")
	require.Empty(t, collection.tables)
	require.Empty(t, collection.views)
	require.Empty(t, collection.materializedViews)
}
