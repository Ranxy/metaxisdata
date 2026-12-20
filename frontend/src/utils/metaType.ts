import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import type { Translate } from "./i18n";

/** Every numeric member of the enum, so an arbitrary number can be rejected. */
const META_TYPES: ReadonlySet<number> = new Set(
  Object.values(MetaType).filter(
    (value): value is number => typeof value === "number"
  )
);

/**
 * The MetaType a route query (or any untrusted number/string) names, or null
 * when it names nothing the enum defines. A repeatable query value is unwrapped,
 * because `?metaType=` may arrive as an array.
 */
export function parseMetaType(value: unknown): MetaType | null {
  const raw = Array.isArray(value) ? value[0] : value;
  if (typeof raw === "number") {
    return META_TYPES.has(raw) ? (raw as MetaType) : null;
  }
  if (typeof raw === "string" && raw.trim() !== "") {
    const parsed = Number(raw);
    return META_TYPES.has(parsed) ? (parsed as MetaType) : null;
  }
  return null;
}

/**
 * The display name of a metadata type, shared by the type tabs, the filters and
 * the badges that used to carry their own English table.
 *
 * The lookup calls below are deliberately literals rather than a key table:
 * both `scripts/check-vue-i18n.mjs` and ESLint's `no-unused-keys` follow lookup
 * calls, but neither can follow a key held in a map value.
 */
export function metaTypeLabel(
  metaType: MetaType,
  t: Translate,
  openLineageIntegration?: string
): string {
  switch (metaType) {
    case MetaType.INSTANCE:
      return t("metadataBrowser.instances");
    case MetaType.DATABASE:
      return t("metadataBrowser.databases");
    case MetaType.SCHEMA:
      return t("metadataBrowser.schemas");
    case MetaType.TABLE:
      return t("metadataBrowser.tables");
    case MetaType.COLUMN:
      return t("metadataBrowser.columns");
    case MetaType.INDEX:
      return t("metadataBrowser.indexes");
    case MetaType.FOREIGN_KEY:
      return t("metadataBrowser.foreignKeys");
    case MetaType.EXTERNAL_TABLE:
      return t("metadataBrowser.externalTables");
    case MetaType.EXTERNAL_DATASET:
      return t("metadataBrowser.externalDatasets");
    case MetaType.VIEW:
      return t("metadataBrowser.views");
    case MetaType.MATERIALIZED_VIEW:
      return t("metadataBrowser.materializedViews");
    case MetaType.FUNCTION:
      return t("metadataBrowser.functions");
    case MetaType.PROCEDURE:
      return t("metadataBrowser.procedures");
    case MetaType.SEQUENCE:
      return t("metadataBrowser.sequences");
    case MetaType.MANUAL_SQL:
      return t("metadataBrowser.manualSqls");
    case MetaType.APPLICATION_SQL:
      return t("metadataBrowser.applicationSqls");
    case MetaType.OPENLINEAGE:
      return openLineageIntegration?.trim() || t("openlineage.title");
    default:
      return t("metadataBrowser.other");
  }
}

/**
 * The singular display name for the one node a detail page shows, for the badge
 * beside its title. Only the levels the metadata browser can title this way are
 * named; anything else falls back to the category label.
 */
export function metaTypeSingularLabel(
  metaType: MetaType,
  t: Translate
): string {
  switch (metaType) {
    case MetaType.INSTANCE:
      return t("metadataBrowser.typeInstance");
    case MetaType.DATABASE:
      return t("metadataBrowser.typeDatabase");
    case MetaType.SCHEMA:
      return t("metadataBrowser.typeSchema");
    default:
      return metaTypeLabel(metaType, t);
  }
}

/**
 * Whether the object has a definition the schema dialog can render. A job or
 * run has no schema row, and a database, schema or external dataset has no DDL
 * for GetSchemaString to produce; offering the action for one of those only
 * opens a dialog that reports an invalid GUID.
 */
export function isDefinitionReadableMetaType(metaType: MetaType): boolean {
  switch (metaType) {
    case MetaType.TABLE:
    case MetaType.VIEW:
    case MetaType.MATERIALIZED_VIEW:
    case MetaType.FUNCTION:
    case MetaType.PROCEDURE:
    case MetaType.MANUAL_SQL:
    case MetaType.APPLICATION_SQL:
      return true;
    default:
      return false;
  }
}

/**
 * Whether the object has a metadata page. Distinct from a readable definition:
 * a database, schema or column has a metadata row but no DDL, while an
 * OpenLineage job/run is only an ingestion record and has neither.
 */
export function isMetadataReadableMetaType(metaType: MetaType): boolean {
  switch (metaType) {
    case MetaType.INSTANCE:
    case MetaType.DATABASE:
    case MetaType.SCHEMA:
    case MetaType.TABLE:
    case MetaType.EXTERNAL_TABLE:
    case MetaType.VIEW:
    case MetaType.MATERIALIZED_VIEW:
    case MetaType.COLUMN:
    case MetaType.INDEX:
    case MetaType.FOREIGN_KEY:
    case MetaType.PROCEDURE:
    case MetaType.FUNCTION:
    case MetaType.SEQUENCE:
    case MetaType.MANUAL_SQL:
    case MetaType.APPLICATION_SQL:
      return true;
    default:
      return false;
  }
}
