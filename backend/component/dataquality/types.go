package dataquality

import (
	"strings"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// ColumnKind is the coarse type class a rule needs. It is derived from the
// engine's type string rather than from a per-engine type table because the rules
// only ever need to know which literals the column accepts and how to compare
// them; the engine still decides the exact type.
type ColumnKind int

const (
	// ColumnKindUnknown is a type this build cannot classify. Rules that need a
	// kind reject it at validation time instead of guessing at runtime.
	ColumnKindUnknown ColumnKind = iota
	ColumnKindNumeric
	ColumnKindTemporal
	ColumnKindString
	ColumnKindBoolean
)

// String renders the kind for error messages.
func (k ColumnKind) String() string {
	switch k {
	case ColumnKindNumeric:
		return "numeric"
	case ColumnKindTemporal:
		return "temporal"
	case ColumnKindString:
		return "string"
	case ColumnKindBoolean:
		return "boolean"
	case ColumnKindUnknown:
		return "unknown"
	}
	return "unknown"
}

// numericTypes are the type names whose literals are numeric. The list is
// deliberately prefix-based: engines decorate types with precision and unsigned
// modifiers ("decimal(10,2) unsigned").
var numericTypes = []string{
	"int", "integer", "tinyint", "smallint", "mediumint", "bigint",
	"decimal", "numeric", "float", "double", "real", "serial",
	"smallserial", "bigserial", "number", "money", "smallmoney",
	"dec", "fixed",
	// Integer and decimal spellings of the supported engines: MySQL's YEAR,
	// StarRocks/Doris' LARGEINT and Doris' DECIMALV3 compare and aggregate as
	// numbers, so a range or aggregate rule over them is meaningful.
	"year", "largeint",
	"decimalv2", "decimalv3", "decimal32", "decimal64", "decimal128",
}

// temporalTypes are the date/time type names. A rule that parses a timestamp from
// a string uses these to know whether the column already is one.
var temporalTypes = []string{
	"date", "datetime", "datetime2", "smalldatetime", "timestamp",
	"timestamptz", "timestamp with time zone", "timestamp without time zone",
	"time", "timetz",
}

// booleanTypes are the engine boolean spellings.
var booleanTypes = []string{
	"bool", "boolean", "bit",
}

// ClassifyColumnType maps an engine type string to its kind. An unrecognized type
// is ColumnKindString: engines spell text types in too many ways to enumerate,
// and treating an unknown type as text is the conservative choice for validation
// (values still get passed as parameters, never concatenated).
func ClassifyColumnType(columnType string) ColumnKind {
	name := columnTypeBaseName(columnType)
	if name == "" {
		return ColumnKindUnknown
	}
	for _, candidate := range booleanTypes {
		if name == candidate {
			return ColumnKindBoolean
		}
	}
	for _, candidate := range numericTypes {
		if name == candidate {
			return ColumnKindNumeric
		}
	}
	for _, candidate := range temporalTypes {
		if strings.HasPrefix(name, candidate) {
			return ColumnKindTemporal
		}
	}
	return ColumnKindString
}

// classifyColumnTypeForEngine classifies a type with engine-specific knowledge.
// The engine-neutral classifier reads "bit" as a boolean because MySQL and SQL
// Server use it that way; PostgreSQL's BIT/BIT VARYING are bit strings, and a
// boolean parameter cannot be coerced to them. It also reads "timestamp" as a
// date/time, which is right for every engine except SQL Server, whose timestamp is
// an 8-byte binary counter.
func classifyColumnTypeForEngine(engine storepb.Engine, columnType string) ColumnKind {
	raw := strings.ToLower(strings.TrimSpace(columnType))
	if engine == storepb.Engine_CLICKHOUSE {
		// Nullable(T) and LowCardinality(T) carry no operators of their own: a
		// Nullable(UInt64) is numeric and a LowCardinality(Nullable(String)) is
		// text, so the wrapper is stripped before the base kind is decided.
		return clickhouseColumnKind(columnTypeBaseName(clickhouseUnwrapType(columnType)))
	}
	if engine == storepb.Engine_MSSQL {
		switch columnTypeBaseName(raw) {
		case "timestamp", "rowversion":
			// SQL Server's timestamp (rowversion) is an 8-byte binary counter, not a
			// date/time. Classifying it as a string lets the capability table deny
			// value, text and group operators, and freshness/range rules refuse the
			// column instead of comparing a varbinary with DATEDIFF or a date literal.
			return ColumnKindString
		}
	}
	if engine == storepb.Engine_POSTGRES {
		switch {
		case columnTypeBaseName(raw) == "bit":
			// PostgreSQL BIT/BIT VARYING are bit strings, not booleans: a boolean
			// parameter cannot be coerced to them.
			return ColumnKindString
		case strings.HasSuffix(raw, "[]") || strings.HasPrefix(columnTypeBaseName(raw), "_"):
			// An array is written and bound as an array literal, not as its element's
			// scalar kind; the capability table then derives what the array supports.
			return ColumnKindString
		}
	}
	return ClassifyColumnType(columnType)
}

// clickhouseUnwrapType strips the type constructors that add no operators of their
// own. ClickHouse writes nullability into the type rather than into a column flag,
// so "Nullable(UInt64)" must classify as a number. Accepting either nesting order
// is defensive rather than a server guarantee: LowCardinality(Nullable(T)) is the
// only legal order for these two constructors, the server rejects
// Nullable(LowCardinality(T)) outright ("Nested type LowCardinality(String) cannot
// be inside Nullable type"), and system.columns.type keeps the author's spelling
// verbatim.
//
// SimpleAggregateFunction(<fn>, <T>) unwraps to <T>, because a column of that type
// holds a plain value of the wrapped type and ClickHouse answers the wrapped type's
// operators on it. Measured on 26.3: min, max, =, <, GROUP BY and uniqExact all
// succeed on SimpleAggregateFunction(sum, UInt64); lengthUTF8, match, LIKE and
// min/max succeed on SimpleAggregateFunction(anyLast, String); and on
// SimpleAggregateFunction(anyLast, Enum8(...)) match succeeds while length reports
// Code: 43, exactly as on a bare Enum8. AggregateFunction(<fn>, <T>) is deliberately
// not unwrapped: it keeps an aggregate state, so min() and = report Code: 43 there.
func clickhouseUnwrapType(raw string) string {
	name := strings.TrimSpace(raw)
	for {
		lower := strings.ToLower(name)
		switch {
		case strings.HasPrefix(lower, "nullable(") && strings.HasSuffix(name, ")"):
			name = strings.TrimSpace(name[len("nullable(") : len(name)-1])
		case strings.HasPrefix(lower, "lowcardinality(") && strings.HasSuffix(name, ")"):
			name = strings.TrimSpace(name[len("lowcardinality(") : len(name)-1])
		case strings.HasPrefix(lower, "simpleaggregatefunction(") && strings.HasSuffix(name, ")"):
			inner, ok := clickhouseSimpleAggregateInnerType(name)
			if !ok {
				return name
			}
			name = inner
		default:
			return name
		}
	}
}

// clickhouseSimpleAggregateInnerType returns the second argument of
// SimpleAggregateFunction(<fn>, <T>), which is the type the column actually holds.
// It looks for the first comma outside parentheses and quotes, so a parameterized
// function name and a wrapped type that itself contains commas (an Enum8 label list)
// both stay whole. A spelling it cannot read — no comma, an empty second argument, or
// an empty function name — comes back unparsed, and the capability table then gives it
// no operators rather than guessing. The empty function name is not a spelling the
// server records: SimpleAggregateFunction(, String) is a syntax error there, so
// unwrapping it would describe a column the engine cannot hold.
func clickhouseSimpleAggregateInnerType(name string) (string, bool) {
	const prefix = "simpleaggregatefunction("
	depth := 0
	quoted := false
	for index := len(prefix); index < len(name)-1; index++ {
		character := name[index]
		if character == '\'' {
			quoted = !quoted
			continue
		}
		if quoted {
			// An escape inside a quoted label hides the next character, which may be
			// a comma or a parenthesis.
			if character == '\\' {
				index++
			}
			continue
		}
		if character == '(' {
			depth++
		}
		if character == ')' {
			depth--
		}
		if character == ',' && depth == 0 {
			if strings.TrimSpace(name[len(prefix):index]) == "" {
				return "", false
			}
			inner := strings.TrimSpace(name[index+1 : len(name)-1])
			return inner, inner != ""
		}
	}
	return "", false
}

// clickhouseColumnKind classifies a ClickHouse type by its base spelling.
// ClickHouse names every width explicitly ("UInt64", "Int256", "DateTime64"), none
// of which the engine-neutral base-name table knows, so the spelling is matched
// here rather than guessed there.
func clickhouseColumnKind(base string) ColumnKind {
	switch base {
	case "uint8", "uint16", "uint32", "uint64", "uint128", "uint256",
		"int8", "int16", "int32", "int64", "int128", "int256",
		"float32", "float64", "bfloat16",
		"decimal", "decimal32", "decimal64", "decimal128", "decimal256":
		return ColumnKindNumeric
	case "date", "date32", "datetime", "datetime64":
		return ColumnKindTemporal
	case "bool":
		return ColumnKindBoolean
	default:
		// A string, an array, a map, a tuple, a JSON document, an enum, a UUID or a
		// type this build does not know: the capability table decides what each one
		// supports, and an unknown one is given no operators there.
		return ColumnKindString
	}
}

// columnTypeBaseName reduces an engine type string to its base name: precision
// and modifier suffixes are dropped ("decimal(10,2) unsigned" → "decimal",
// "character varying" → "character"). A schema-qualified user-defined type keeps
// its schema ("public.citext"), so a caller can tell it from a built-in name.
func columnTypeBaseName(columnType string) string {
	name := strings.ToLower(strings.TrimSpace(columnType))
	if index := strings.IndexAny(name, "( "); index >= 0 {
		name = name[:index]
	}
	return name
}

// ColumnInfo is one column of the target relation: what a rule names, what type
// the engine reports, and whether NULL is allowed.
type ColumnInfo struct {
	Name string
	Type string
	Kind ColumnKind
	// Nullable reports whether the engine allows NULL in this column.
	Nullable bool
	// Engine is the target instance's engine. It lets a literal check follow an
	// engine's own accepted spelling (ClickHouse's DateTime rejects a time zone
	// suffix) when the declared type alone cannot; zero keeps the engine-neutral
	// contract for callers that build columns by hand.
	Engine storepb.Engine
	// EnumValues are the labels the target declares when the column's type is an
	// enum. It is empty when the registry cannot name them: a non-enum type, a
	// domain or composite type, an engine without enum types, or a schema whose
	// metadata was not synced. Validation then keeps its pre-existing behavior
	// instead of guessing.
	EnumValues []string
	// EnumCaseInsensitive reports that the engine compares the column's enum
	// labels case-insensitively: a MySQL-family collation that is neither binary nor
	// case-sensitive (_bin, _cs, binary). PostgreSQL and those collations compare
	// labels exactly.
	EnumCaseInsensitive bool
	// EnumErrorMember reports that the engine can hold a MySQL-family ENUM's
	// implicit empty-string member (written in non-strict mode), so "" is a value
	// the type accepts even though it is not a declared label.
	EnumErrorMember bool
}

// ResolvedTarget is a target as the registry currently describes it: enough to
// compile a query against it and to say why validation failed.
type ResolvedTarget struct {
	Target
	// Engine is the target instance's engine, which selects the dialect.
	Engine storepb.Engine
	// InstanceResourceID is the instance the target lives in; it is also the first
	// GUID segment, but carrying it here saves every caller a split.
	InstanceResourceID string
	// Database and Schema are the container names used to qualify the table.
	Database string
	Schema   string
	// Table is the object's own name, as the registry spells it.
	Table string
	// Columns are the relation's columns in registry order.
	Columns []ColumnInfo
	// KeyColumns are the enforced row-key columns in key order: a primary key or the
	// StarRocks/Doris UNIQUE KEY model. A single-column key is unique by itself, so the
	// recommendation pass can skip that column; a composite key only guarantees the
	// tuple, so its member columns are still candidates. It is empty when the engine
	// or the sync recorded no key constraint.
	KeyColumns []string
	// LocatorColumns are the columns a failure sample selects first so a sampled row
	// can be identified. They equal KeyColumns except on an engine that records a row
	// locator without a uniqueness constraint: ClickHouse keeps a MergeTree's sorting
	// key here, and a sorting key lets a value repeat, so it locates a row without
	// naming it. Only the sample compiler and executor read this field; a uniqueness
	// check must read KeyColumns instead.
	LocatorColumns []string
	// MetaHash is the registry hash of the target when it was read.
	MetaHash []byte
}

// Column returns the named column, and false when the relation has no such
// column.
func (t ResolvedTarget) Column(name string) (ColumnInfo, bool) {
	for _, column := range t.Columns {
		if column.Name == name {
			return column, true
		}
	}
	return ColumnInfo{}, false
}

// ColumnNames returns the relation's column names in registry order.
func (t ResolvedTarget) ColumnNames() []string {
	names := make([]string, 0, len(t.Columns))
	for _, column := range t.Columns {
		names = append(names, column.Name)
	}
	return names
}
