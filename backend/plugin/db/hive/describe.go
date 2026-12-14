package hive

import (
	"database/sql"
	"slices"
	"strconv"
	"strings"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// The sections of a DESCRIBE FORMATTED answer, in the order the server prints
// them. A heading opens one, and an unrecognized heading ends the one before it.
const (
	columnSection = iota
	tableInfoSection
	storageSection
	viewSection
	// notNullSection is the block Hive prints after every other one, one record of
	// three labeled rows per NOT NULL constraint: the table, the constraint's
	// generated name and the column it constrains. It is the only place the answer
	// states whether a column accepts NULL.
	notNullSection
	otherSection
)

// The Table Parameters Hive maintains itself: the statistics it collects, the DDL
// timestamp and the bucketing version. They are kept out of create_options so that
// field holds what the table declares, which includes EXTERNAL — the only place
// the table type is still visible once both base types are modelled as a table.
var serverParameterKeys = map[string]bool{
	"COLUMN_STATS_ACCURATE": true,
	"bucketing_version":     true,
	"last_modified_by":      true,
	"last_modified_time":    true,
	"numFiles":              true,
	"numPartitions":         true,
	"numRows":               true,
	"rawDataSize":           true,
	"totalSize":             true,
	"transient_lastDdlTime": true,
}

// describedTable is what one DESCRIBE FORMATTED answer says about an object, plus
// the state the answer has to be read with: it arrives as rows whose meaning
// depends on the heading above them.
type describedTable struct {
	name    string
	columns []*storepb.ColumnMetadata
	// tableType is the Table Type the server states, such as MANAGED_TABLE.
	tableType string
	owner     string
	comment   string
	rowCount  int64
	dataSize  int64
	// parameters are the Table Parameters that are not statistics and have no
	// field of their own.
	parameters map[string]string
	// serde is the storage handler's library, which is where the server states the
	// file format.
	serde string
	// definition is a view's query as the server renders it, with every identifier
	// qualified; it is empty for a base table.
	definition string
	// notNullColumns are the columns the answer states a NOT NULL constraint on. The
	// block that names them comes after the columns themselves, so it is applied to
	// them by applyNullability once the whole answer has been read.
	notNullColumns map[string]bool

	section int
	// inParameters reports whether the current row belongs to the Table Parameters
	// block, which continues over rows that carry no label of their own.
	inParameters bool
	// reading names the cell a view section is still appending to, because the
	// query the server prints spans several rows.
	reading *string
}

// describeRow is one row of a DESCRIBE FORMATTED answer: three cells, any of which
// the server answers as SQL NULL on a heading or a separator row.
type describeRow struct {
	name     sql.NullString
	dataType sql.NullString
	comment  sql.NullString
}

// read consumes one row of the answer.
func (t *describedTable) read(row describeRow) {
	label := trimField(row.name.String)
	switch {
	case strings.HasPrefix(label, "# col_name"):
		return
	case strings.HasPrefix(label, "# Detailed Table Information"):
		t.section = tableInfoSection
		t.inParameters = false
	case strings.HasPrefix(label, "# Storage Information"):
		t.section = storageSection
	case strings.HasPrefix(label, "# View Information"), strings.HasPrefix(label, "# Materialized View Information"):
		t.section = viewSection
		t.reading = nil
	case strings.HasPrefix(label, "# Not Null Constraints"):
		t.section = notNullSection
		t.reading = nil
	case strings.HasPrefix(label, "#") && t.section != columnSection:
		// A heading this package does not read (# Constraints, # Materialized View
		// Source table information) ends the section before it, so its rows cannot
		// leak into the storage fields or into the query text.
		t.section = otherSection
		t.reading = nil
	default:
		// An ordinary row: it belongs to whichever section is open above it.
	}

	switch t.section {
	case columnSection:
		t.readColumn(label, row)
	case tableInfoSection:
		t.readTableInfo(label, row)
	case storageSection:
		if strings.HasPrefix(label, "SerDe Library:") {
			t.serde = trimField(row.dataType.String)
		}
	case viewSection:
		t.readView(label, row)
	case notNullSection:
		t.readNotNullConstraint(label, row)
	default:
		// A row of a section this package does not read.
		return
	}
}

// readColumn reads one row of the column block. The partition columns follow the
// data columns under their own heading, and they are columns of the table in Hive,
// so they are appended in the order the server prints them; a heading or separator
// row states no data type and is skipped.
//
// The comment is escaped the same way a table parameter is, so it is decoded the
// same way: the server prints a stored newline as `\n`, and reading the cell raw
// would store eight literal characters instead of the one the metastore holds.
func (t *describedTable) readColumn(label string, row describeRow) {
	if label == "" || !row.dataType.Valid {
		return
	}
	dataType := trimField(row.dataType.String)
	if dataType == "" {
		return
	}
	t.columns = append(t.columns, &storepb.ColumnMetadata{
		Name:     label,
		Type:     dataType,
		Comment:  unescapeDescribed(trimField(row.comment.String)),
		Position: int32(len(t.columns) + 1),
	})
}

// readNotNullConstraint reads one row of the NOT NULL constraint block. Only the
// column name is kept: the constraint's own name is generated by the server, and the
// table is the object being described.
func (t *describedTable) readNotNullConstraint(label string, row describeRow) {
	if label != "Column Name:" {
		return
	}
	column := trimField(row.dataType.String)
	if column == "" {
		return
	}
	if t.notNullColumns == nil {
		t.notNullColumns = map[string]bool{}
	}
	t.notNullColumns[column] = true
}

// applyNullability stamps what the answer states about nullability onto the columns,
// whose block it prints before the constraints that describe them. Hive has no
// column that rejects NULL except through a NOT NULL constraint, so a column the
// answer does not name there accepts NULL.
func (t *describedTable) applyNullability() {
	for _, column := range t.columns {
		column.Nullable = !t.notNullColumns[column.Name]
	}
}

// readTableInfo reads one row of the Detailed Table Information block, whose
// Table Parameters sub-block continues over unlabeled rows.
func (t *describedTable) readTableInfo(label string, row describeRow) {
	switch label {
	case "Table Parameters:":
		t.inParameters = true
		return
	case "":
		// A row with no label continues the block already open.
	default:
		t.inParameters = false
	}
	if label == "Table Type:" {
		t.tableType = trimField(row.dataType.String)
		return
	}
	if label == "Owner:" {
		t.owner = trimField(row.dataType.String)
		return
	}
	if !t.inParameters || label != "" || !row.dataType.Valid {
		return
	}
	key := unescapeDescribed(trimField(row.dataType.String))
	if key == "" {
		return
	}
	value := unescapeDescribed(trimField(row.comment.String))
	switch key {
	case "numRows":
		t.rowCount = parseStatistic(value)
	case "totalSize":
		t.dataSize = parseStatistic(value)
	case "comment":
		t.comment = value
	default:
		if t.parameters == nil {
			t.parameters = map[string]string{}
		}
		t.parameters[key] = value
	}
}

// readView reads one row of a view's information block. The expanded query wins
// when the server states both, because it qualifies every identifier and so is the
// text an analyzer resolves without guessing which database it reads from.
func (t *describedTable) readView(label string, row describeRow) {
	switch {
	case strings.HasPrefix(label, "View Original Text:"), strings.HasPrefix(label, "Original Query:"):
		t.definition = trimField(row.dataType.String)
		t.reading = &t.definition
		return
	case strings.HasPrefix(label, "Expanded Query:"):
		t.definition = trimField(row.dataType.String)
		t.reading = &t.definition
		return
	default:
		// Not a query label: the row either continues the query being read or ends
		// it. A labeled row ends it, and so does a row that states nothing.
		if t.reading == nil || label != "" {
			t.reading = nil
			return
		}
		line, ok := describeQueryRow(row)
		if !ok {
			t.reading = nil
			return
		}
		*t.reading += "\n" + line
	}
}

// tableMetadata renders a base table.
func (t *describedTable) tableMetadata() *storepb.TableMetadata {
	return &storepb.TableMetadata{
		Name:          t.name,
		Columns:       t.columns,
		Engine:        storageFormat(t.serde),
		RowCount:      t.rowCount,
		DataSize:      t.dataSize,
		CreateOptions: t.createOptions(),
		Comment:       t.comment,
		Owner:         t.owner,
	}
}

// createOptions renders the properties the table declares, in a stable order so
// two syncs of an unchanged table produce the same row.
func (t *describedTable) createOptions() string {
	keys := make([]string, 0, len(t.parameters))
	for key := range t.parameters {
		if serverParameterKeys[key] {
			continue
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return ""
	}
	slices.Sort(keys)
	options := make([]string, 0, len(keys))
	for _, key := range keys {
		options = append(options, key+"="+t.parameters[key])
	}
	return strings.Join(options, ", ")
}

// trimField removes the padding the server puts on both sides of a cell.
func trimField(field string) string {
	return strings.Trim(field, " ")
}

// describeQueryRow reads one continuation row of a view's query. The server pads
// every cell of the block to a fixed width, so the text follows that right-hand
// padding — it is in the comment cell, while the data type cell holds nothing but
// padding — and the indentation on the left is the query's own line indentation.
func describeQueryRow(row describeRow) (string, bool) {
	if trimField(row.name.String) != "" {
		return "", false
	}
	if !row.dataType.Valid && !row.comment.Valid {
		return "", false
	}
	return strings.TrimRight(row.dataType.String, " ") + strings.TrimRight(row.comment.String, " "), true
}

// unescapeDescribed undoes the backslash escaping the formatter applies to a text
// it prints — a table parameter value, a table comment and a column comment alike:
// it writes \n, \r, \t and \\ escapes, so the cell has to be decoded to read as the
// stored text.
func unescapeDescribed(value string) string {
	if !strings.Contains(value, `\`) {
		return value
	}
	var builder strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] != '\\' || i+1 == len(value) {
			_ = builder.WriteByte(value[i])
			continue
		}
		i++
		switch value[i] {
		case 'n':
			_ = builder.WriteByte('\n')
		case 'r':
			_ = builder.WriteByte('\r')
		case 't':
			_ = builder.WriteByte('\t')
		case '\\', '\'', '"':
			_ = builder.WriteByte(value[i])
		default:
			_ = builder.WriteByte('\\')
			_ = builder.WriteByte(value[i])
		}
	}
	return builder.String()
}

// parseStatistic reads a statistic Hive states as a decimal, and answers 0 for one
// it has not collected: an uncollected statistic is -1, and a value it spells
// differently is not a count.
func parseStatistic(value string) int64 {
	number, err := strconv.ParseInt(value, 10, 64)
	if err != nil || number < 0 {
		return 0
	}
	return number
}

// storageFormat names the file format a table is stored as. DESCRIBE FORMATTED
// states it only as the SerDe library, and a reader of the table wants the format
// rather than a Java class.
func storageFormat(serde string) string {
	// The class names are not consistently cased (JsonSerDe, OpenCSVSerde), so the
	// match is case-insensitive.
	lower := strings.ToLower(serde)
	switch {
	case lower == "" || lower == "null":
		return ""
	case strings.Contains(lower, "parquet"):
		return "PARQUET"
	case strings.Contains(lower, "orc"):
		return "ORC"
	case strings.Contains(lower, "avro"):
		return "AVRO"
	case strings.Contains(lower, "json"):
		return "JSON"
	case strings.Contains(lower, "csv"):
		return "CSV"
	case strings.Contains(lower, "lazysimpleserde"):
		return "TEXTFILE"
	default:
		// An unrecognized SerDe is still worth reporting, but its package path is
		// noise, so only the class itself is kept.
		if index := strings.LastIndex(serde, "."); index >= 0 {
			return serde[index+1:]
		}
		return serde
	}
}
