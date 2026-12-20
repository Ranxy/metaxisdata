/**
 * Declared enum labels, as the metadata registry records them.
 *
 * PostgreSQL keeps enum types in the schema's metadata and a column names one
 * schema-qualified (`public.product_status`). The MySQL family and ClickHouse
 * have no type-level enum, so the declared labels live inline in the column type
 * string: MySQL spells `enum('draft','published')`, while ClickHouse spells each
 * label with its own number and may wrap the type (`LowCardinality(Enum8('a' =
 * 1))`). Every surface is best effort: an unknown spelling yields no labels, and
 * the caller then offers no hint instead of guessing.
 */

/**
 * Parses the labels of an inline enum column type. Returns an empty list for
 * every other type (`set(...)`, `varchar(64)`, …). MySQL-family labels are
 * single-quoted, with a doubled quote for an embedded quote and the characters
 * the engine cannot print escaped with a backslash; ClickHouse adds the
 * constructors an enum is commonly declared behind (`Nullable`,
 * `LowCardinality`, `SimpleAggregateFunction`) and a number after each label,
 * which is skipped.
 */
export function enumValuesFromColumnType(type: string): string[] {
  const trimmed = type.trim();
  const clickHouse = clickHouseEnumBody(trimmed);
  if (clickHouse !== undefined) {
    return parseEnumLabels(clickHouse, true);
  }
  const prefix = "enum(";
  if (
    trimmed.length <= prefix.length + 1 ||
    !trimmed.slice(0, prefix.length).toLowerCase().startsWith(prefix) ||
    !trimmed.endsWith(")")
  ) {
    return [];
  }
  return parseEnumLabels(trimmed.slice(prefix.length, -1), false);
}

/**
 * The body of a ClickHouse Enum8/Enum16 type, unwrapping the constructors an
 * enum is commonly declared behind. Undefined when the type is not a ClickHouse
 * enum.
 */
function clickHouseEnumBody(columnType: string): string | undefined {
  const inner = clickHouseUnwrapType(columnType);
  for (const name of ["Enum8(", "Enum16("]) {
    if (
      inner.length > name.length + 1 &&
      inner.slice(0, name.length).toLowerCase() === name.toLowerCase() &&
      inner.endsWith(")")
    ) {
      return inner.slice(name.length, -1);
    }
  }
  return undefined;
}

/**
 * Strips the ClickHouse type constructors that add no operators of their own:
 * Nullable(T), LowCardinality(T) and SimpleAggregateFunction(<fn>, T). Mirrors
 * the backend's `clickhouseUnwrapType` so the editor reads the same spellings.
 */
function clickHouseUnwrapType(raw: string): string {
  let name = raw.trim();
  for (;;) {
    const lower = name.toLowerCase();
    if (lower.startsWith("nullable(") && name.endsWith(")")) {
      name = name.slice("nullable(".length, -1).trim();
    } else if (lower.startsWith("lowcardinality(") && name.endsWith(")")) {
      name = name.slice("lowcardinality(".length, -1).trim();
    } else if (
      lower.startsWith("simpleaggregatefunction(") &&
      name.endsWith(")")
    ) {
      const inner = clickHouseSimpleAggregateInnerType(name);
      if (inner === undefined) {
        return name;
      }
      name = inner;
    } else {
      return name;
    }
  }
}

/**
 * The second argument of SimpleAggregateFunction(<fn>, <T>): the type the column
 * holds. The split looks for the first comma outside parentheses and quotes, so
 * a parameterized function or an Enum8 label list stays whole; an unreadable
 * spelling comes back unparsed rather than guessed at.
 */
function clickHouseSimpleAggregateInnerType(name: string): string | undefined {
  const prefix = "simpleaggregatefunction(";
  let depth = 0;
  let quoted = false;
  for (let index = prefix.length; index < name.length - 1; index++) {
    const character = name[index];
    if (character === "'") {
      quoted = !quoted;
      continue;
    }
    if (quoted) {
      // An escape inside a quoted label hides the next character, which may be
      // a comma or a parenthesis.
      if (character === "\\") {
        index++;
      }
      continue;
    }
    if (character === "(") {
      depth++;
    }
    if (character === ")") {
      depth--;
    }
    if (character === "," && depth === 0) {
      if (name.slice(prefix.length, index).trim() === "") {
        return undefined;
      }
      const inner = name.slice(index + 1, -1).trim();
      return inner === "" ? undefined : inner;
    }
  }
  return undefined;
}

/**
 * Parses the comma-separated labels of an enum body. `labeled` is set for the
 * ClickHouse spelling, which gives each label a number after it (`'a' = 1`); the
 * number is skipped.
 */
function parseEnumLabels(body: string, labeled: boolean): string[] {
  const values: string[] = [];
  let index = 0;
  while (index < body.length) {
    while (
      index < body.length &&
      (body[index] === " " || body[index] === ",")
    ) {
      index++;
    }
    if (index >= body.length) {
      break;
    }
    if (body[index] !== "'") {
      return [];
    }
    index++;
    let label = "";
    let closed = false;
    while (index < body.length && !closed) {
      const char = body[index];
      if (char === "'") {
        if (body[index + 1] === "'") {
          label += "'";
          index += 2;
          continue;
        }
        index++;
        closed = true;
        continue;
      }
      if (char === "\\") {
        const escaped = body[index + 1];
        if (escaped === undefined) {
          label += "\\";
          index++;
          continue;
        }
        switch (escaped) {
          case "0":
            label += "\0";
            break;
          case "n":
            label += "\n";
            break;
          case "r":
            label += "\r";
            break;
          case "Z":
            label += "\u001a";
            break;
          case "\\":
          case "'":
          case '"':
            label += escaped;
            break;
          default:
            // An escape this build does not know could mean a label it would
            // read wrongly; report the set as unknown instead.
            return [];
        }
        index += 2;
        continue;
      }
      label += char;
      index++;
    }
    if (!closed) {
      return [];
    }
    if (labeled) {
      index = skipEnumNumber(body, index);
    }
    values.push(label);
  }
  return values;
}

/** Advances past the `= <integer>` that follows a ClickHouse enum label. */
function skipEnumNumber(body: string, index: number): number {
  while (index < body.length && (body[index] === " " || body[index] === "\t")) {
    index++;
  }
  if (index >= body.length || body[index] !== "=") {
    return index;
  }
  index++;
  while (index < body.length && (body[index] === " " || body[index] === "\t")) {
    index++;
  }
  if (index < body.length && (body[index] === "-" || body[index] === "+")) {
    index++;
  }
  while (index < body.length && body[index] >= "0" && body[index] <= "9") {
    index++;
  }
  return index;
}

/**
 * Labels of a schema-qualified PostgreSQL enum reference, looked up in the enum
 * types of the schema the caller loaded (`public.product_status` →
 * `product_status` in schema `public`). Empty when the spelling is not a
 * schema-qualified type, the type belongs to another schema (its labels were not
 * loaded, and a same-named type elsewhere is not it), or the schema does not
 * declare that enum.
 */
export function enumValuesFromSchemaType(
  type: string,
  enumTypes: Record<string, string[]>,
  schema: string
): string[] {
  if (qualifiedTypeSchema(type) !== schema) {
    return [];
  }
  const name = type.trim().slice(type.trim().lastIndexOf(".") + 1);
  return enumTypes[name] ?? [];
}

/**
 * The schema a schema-qualified type belongs to, or the empty string for a
 * built-in, array, parameterized or unqualified spelling. The backend resolves
 * labels in this schema, so the caller only offers them when it read that one.
 */
export function qualifiedTypeSchema(type: string): string {
  const trimmed = type.trim();
  if (trimmed === "" || trimmed.endsWith("[]")) {
    return "";
  }
  if (trimmed.includes("(") || trimmed.includes(")") || trimmed.includes(" ")) {
    return "";
  }
  const dot = trimmed.lastIndexOf(".");
  if (dot <= 0 || dot === trimmed.length - 1) {
    return "";
  }
  return trimmed.slice(0, dot);
}
