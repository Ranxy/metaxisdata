// A metadata GUID is the `;`-joined resource path of an object
// (`instance;database;schema;table`); a MySQL instance has no schema level, so
// the empty string is a meaningful segment. Routes carry the same value as a
// repeated `:guid` param — one path segment per GUID segment — with `~` standing
// in for an empty segment, because a repeated slash does not survive URL
// normalization.
//
// Always push the array form. Each element keeps its own boundary through the
// URL encoding, so a name containing `/` survives and a name containing `;` is
// not mistaken for a separator; one `/`-joined string loses both.

/** The repeated `:guid` param for GUID segments: `[a, b, "", c]` -> `[a, b, ~, c]`. */
export function guidSegmentsToRouteParams(segments: string[]): string[] {
  return segments.map((segment) => (segment === "" ? "~" : segment));
}

/** The repeated `:guid` param for a `;`-joined GUID. */
export function guidToRouteParams(guid: string): string[] {
  return guidSegmentsToRouteParams(guid.split(";"));
}

/**
 * Decodes a vue-router `:guid` param back into a `;`-joined GUID.
 *
 * vue-router has already percent-decoded the param, so decoding it again
 * corrupts any name containing `%`. A lone part that still holds `/` is either a
 * legacy path push or a hand-typed URL, so it is split: with the array form every
 * GUID segment is its own part, and a single-segment GUID cannot contain `/`
 * (OpenLineage GUIDs percent-encode it server-side).
 */
export function routeParamToGuid(
  param: string | string[] | null | undefined
): string {
  const parts = Array.isArray(param) ? param : param ? [param] : [];
  if (parts.length === 0) {
    return "";
  }
  const segments =
    parts.length === 1 && parts[0].includes("/") ? parts[0].split("/") : parts;
  return segments.map((segment) => (segment === "~" ? "" : segment)).join(";");
}

/**
 * The GUID of an object's parent, or the empty string for a top-level GUID. The
 * last `;` is the separator before the object's own segment (a segment cannot
 * hold a literal `;`; it is percent-encoded), so this is the inverse of one step
 * of `guidSegmentsToRouteParams` without re-escaping any name.
 */
export function parentGuid(guid: string): string {
  const separator = guid.lastIndexOf(";");
  return separator < 0 ? "" : guid.slice(0, separator);
}

/** The prefix the server gives a manual SQL entry's mirrored object in a GUID. */
export const MANUAL_SQL_GUID_PREFIX = "__manual_sql__/";

/**
 * The manual SQL entry a mirrored GUID stands for, named as
 * `instances/{instance}/databases/{database}/manualSqls/{id}`, or null when the
 * GUID names another object. The resource name is built from the instance, the
 * database and the id, so the entry's display name never enters it.
 */
export function manualSqlResourceName(guid: string): string | null {
  const segments = guid.split(";");
  const own = segments[segments.length - 1] ?? "";
  if (!own.startsWith(MANUAL_SQL_GUID_PREFIX)) {
    return null;
  }
  const [instance, database] = segments;
  const id = own.slice(MANUAL_SQL_GUID_PREFIX.length);
  if (!instance || !database || !id) {
    return null;
  }
  return `instances/${instance}/databases/${database}/manualSqls/${id}`;
}

/**
 * Reverses `EscapeGUIDPart`: the separator first, then the escape character, so
 * a name written as `a%3Bb` comes back as `a;b` and a literal `%3B` survives.
 */
export function unescapeGuidPart(part: string): string {
  return part.split("%3B").join(";").split("%25").join("%");
}
