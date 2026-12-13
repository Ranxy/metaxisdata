package dataquality

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// maxEnumLabelsNamed bounds how many labels one validation error names. An enum
// can declare many labels, while the stored error text must stay readable and
// bounded.
const maxEnumLabelsNamed = 32

// enumValuesFromType returns the labels of an inline enum column type, and nil for
// every other spelling. The registry stores the engine's declared type verbatim, so the
// labels are recoverable from it without opening the target instance.
//
// Two spellings exist. The MySQL family declares a set of labels inline
// (`enum('a','b')`); ClickHouse declares each label with its own number and may wrap the
// type (`Enum8('a' = 1, 'b' = 2)`, `Nullable(Enum8(…))`, `LowCardinality(…)`). Both quote
// a label with single quotes; MySQL doubles an embedded quote, ClickHouse backslash-escapes
// it, and the shared reader accepts both.
func enumValuesFromType(columnType string) []string {
	trimmed := strings.TrimSpace(columnType)
	if body, ok := clickHouseEnumBody(trimmed); ok {
		return parseEnumLabels(body, true)
	}
	prefix, suffix := "enum(", ")"
	if len(trimmed) <= len(prefix)+len(suffix) ||
		!strings.EqualFold(trimmed[:len(prefix)], prefix) ||
		!strings.HasSuffix(trimmed, suffix) {
		return nil
	}
	return parseEnumLabels(trimmed[len(prefix):len(trimmed)-len(suffix)], false)
}

// clickHouseEnumBody returns the body of a ClickHouse enum type, unwrapping the
// constructors an enum is commonly declared behind.
func clickHouseEnumBody(columnType string) (string, bool) {
	inner := columnType
	for unwrapped := true; unwrapped; {
		unwrapped = false
		// Unwrap any stacking of these constructors: the type string comes from an
		// external catalog, so both orders are handled even though the server accepts
		// only LowCardinality(Nullable(T)) and rejects the reverse nesting.
		for _, wrapper := range []string{"Nullable(", "LowCardinality("} {
			if len(inner) > len(wrapper)+1 && strings.EqualFold(inner[:len(wrapper)], wrapper) && strings.HasSuffix(inner, ")") {
				inner = strings.TrimSpace(inner[len(wrapper) : len(inner)-1])
				unwrapped = true
			}
		}
	}
	for _, name := range []string{"Enum8(", "Enum16("} {
		if len(inner) > len(name)+1 && strings.EqualFold(inner[:len(name)], name) && strings.HasSuffix(inner, ")") {
			return inner[len(name) : len(inner)-1], true
		}
	}
	return "", false
}

// parseEnumLabels reads the comma-separated labels of an enum body. labeled is set for a
// spelling that gives each label a number after it (`'a' = 1`), which is skipped: a label's
// number never reaches a user-facing value list.
func parseEnumLabels(body string, labeled bool) []string {
	values := make([]string, 0, 4)
	for index := 0; index < len(body); {
		for index < len(body) && (body[index] == ' ' || body[index] == ',') {
			index++
		}
		if index >= len(body) {
			break
		}
		if body[index] != '\'' {
			return nil
		}
		index++
		var label strings.Builder
		closed := false
		for index < len(body) && !closed {
			switch body[index] {
			case '\'':
				if index+1 < len(body) && body[index+1] == '\'' {
					_ = label.WriteByte('\'')
					index += 2
					continue
				}
				index++
				closed = true
			case '\\':
				if index+1 >= len(body) {
					_ = label.WriteByte('\\')
					index++
					continue
				}
				switch body[index+1] {
				case '0':
					_ = label.WriteByte(0)
				case 'n':
					_ = label.WriteByte('\n')
				case 'r':
					_ = label.WriteByte('\r')
				case 'Z':
					_ = label.WriteByte(0x1a)
				case '\\', '\'', '"':
					_ = label.WriteByte(body[index+1])
				default:
					// An escape this build does not know could mean a label it
					// would read wrongly. Report the set as unknown instead.
					return nil
				}
				index += 2
			default:
				_ = label.WriteByte(body[index])
				index++
			}
		}
		if !closed {
			return nil
		}
		if labeled {
			index = skipEnumNumber(body, index)
		}
		values = append(values, label.String())
	}
	if len(values) == 0 {
		return nil
	}
	return values
}

// skipEnumNumber advances past the `= <integer>` that follows a ClickHouse enum label.
func skipEnumNumber(body string, index int) int {
	for index < len(body) && (body[index] == ' ' || body[index] == '\t') {
		index++
	}
	if index >= len(body) || body[index] != '=' {
		return index
	}
	index++
	for index < len(body) && (body[index] == ' ' || body[index] == '\t') {
		index++
	}
	if index < len(body) && (body[index] == '-' || body[index] == '+') {
		index++
	}
	for index < len(body) && body[index] >= '0' && body[index] <= '9' {
		index++
	}
	return index
}

// postgresUserDefinedType splits a PostgreSQL user-defined type spelling into the
// schema and the type name. The sync stores a user-defined type schema-qualified
// ("public.product_status"); a built-in type, an array or a parameterized type
// ("numeric(10,2)") never carries exactly one schema separator.
func postgresUserDefinedType(columnType string) (schema, name string, ok bool) {
	trimmed := strings.TrimSpace(columnType)
	if trimmed == "" || strings.HasSuffix(trimmed, "[]") {
		return "", "", false
	}
	dot := strings.LastIndexByte(trimmed, '.')
	if dot <= 0 || dot == len(trimmed)-1 {
		return "", "", false
	}
	schema, name = trimmed[:dot], trimmed[dot+1:]
	if strings.ContainsAny(schema, "() ") || strings.ContainsAny(name, "() ") {
		return "", "", false
	}
	return schema, name, true
}

// schemaEnumLabels reads the enum types one schema declares from the registry. A
// schema whose row is missing, was never synced, or cannot be read yields no
// labels: enum validation is best effort and must not turn a metadata read into a
// rule failure.
func schemaEnumLabels(ctx context.Context, s *store.Store, instance, database, schema string) map[string][]string {
	guid := common.BuildMetaGUID(instance, database, schema)
	objectType := storepb.MetaType_SCHEMA
	resource, err := s.GetMetaRegistry(ctx, &store.FindMetaRegistryResourceMessage{
		GUID:       &guid,
		ObjectType: &objectType,
	})
	if err != nil {
		slog.Debug("failed to read the schema's enum types",
			slog.String("guid", guid), slog.Any("error", err))
		return nil
	}
	if resource == nil || resource.Metadata == nil {
		return nil
	}
	enums := resource.Metadata.GetSchemaMetadata().GetEnumTypes()
	if len(enums) == 0 {
		return nil
	}
	labels := make(map[string][]string, len(enums))
	for _, enum := range enums {
		if enum == nil || len(enum.GetValues()) == 0 {
			continue
		}
		labels[enum.GetName()] = enum.GetValues()
	}
	return labels
}

// enrichColumnEnumValues attaches the labels the target declares to its enum
// columns. PostgreSQL keeps enum types in the schema's registry metadata and the
// column names the type schema-qualified; the MySQL family keeps the labels
// inline in the column type. Any other engine has no enum type.
func enrichColumnEnumValues(ctx context.Context, s *store.Store, target *ResolvedTarget) {
	if target == nil || len(target.Columns) == 0 {
		return
	}
	switch {
	case target.Engine == storepb.Engine_POSTGRES:
		if s == nil {
			return
		}
		applyEnumLabels(target, func(schema string) map[string][]string {
			return schemaEnumLabels(ctx, s, target.InstanceResourceID, target.Database, schema)
		})
	case isMySQLWireEngine(target.Engine):
		for index := range target.Columns {
			column := &target.Columns[index]
			if len(column.EnumValues) > 0 {
				continue
			}
			column.EnumValues = enumValuesFromType(column.Type)
		}
	default:
		// Every other engine has no enum type, so there is nothing to resolve.
	}
}

// applyEnumLabels attaches the labels a lookup function reports to the target's
// PostgreSQL enum columns. It is the pure half of the enrichment, so the
// column-to-schema mapping can be tested without a store.
func applyEnumLabels(target *ResolvedTarget, lookup func(schema string) map[string][]string) {
	if target == nil || target.Engine != storepb.Engine_POSTGRES || len(target.Columns) == 0 {
		return
	}
	labelsBySchema := make(map[string]map[string][]string, 1)
	for index := range target.Columns {
		column := &target.Columns[index]
		if len(column.EnumValues) > 0 {
			continue
		}
		schema, name, ok := postgresUserDefinedType(column.Type)
		if !ok {
			continue
		}
		labels, cached := labelsBySchema[schema]
		if !cached {
			labels = lookup(schema)
			labelsBySchema[schema] = labels
		}
		if values := labels[name]; len(values) > 0 {
			// Copy: the slice belongs to the store's cached registry message, and
			// a future consumer must not be able to sort or cut it in place.
			column.EnumValues = append([]string(nil), values...)
		}
	}
}

// enumValueError rejects a value the target's enum type cannot hold. It returns
// nil when the column is not an enum or the registry did not name its labels, so
// a best-effort lookup can never reject a value it knows nothing about.
//
// The comparison follows the engine: PostgreSQL matches a label exactly, while a
// MySQL-family ENUM compares through its column collation, which is
// case-insensitive unless it is binary, and can hold the implicit empty-string
// error member. The label list is bounded and the type spelling is deliberately
// not echoed: a MySQL ENUM type can be thousands of bytes, and the stored error
// text and the draft-rejection reason both have small caps.
func enumValueError(column ColumnInfo, value string) error {
	if len(column.EnumValues) == 0 {
		return nil
	}
	if column.EnumErrorMember && value == "" {
		return nil
	}
	for _, label := range column.EnumValues {
		if label == value || (column.EnumCaseInsensitive && strings.EqualFold(label, value)) {
			return nil
		}
	}
	return invalidConfig("value %q is not a declared label of column %q; valid labels: %s",
		value, column.Name, enumLabelList(column.EnumValues))
}

// enumLabelList renders the labels one error message may name, quoted so a label
// with spaces or punctuation stays distinguishable.
func enumLabelList(values []string) string {
	named := values
	if len(named) > maxEnumLabelsNamed {
		named = named[:maxEnumLabelsNamed]
	}
	quoted := make([]string, 0, len(named))
	for _, value := range named {
		quoted = append(quoted, fmt.Sprintf("%q", value))
	}
	list := strings.Join(quoted, ", ")
	if len(values) > len(named) {
		list += fmt.Sprintf(", ... (%d more)", len(values)-len(named))
	}
	return list
}
