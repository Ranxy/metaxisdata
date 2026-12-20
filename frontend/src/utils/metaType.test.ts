import { describe, expect, it } from "vitest";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import {
  isDefinitionReadableMetaType,
  isMetadataReadableMetaType,
  metaTypeLabel,
  metaTypeSingularLabel,
  parseMetaType,
} from "./metaType";

/** Stands in for vue-i18n, which the util only needs as a lookup. */
const t = (key: string) => key;

describe("metaTypeLabel", () => {
  it("names every type the app can display", () => {
    expect(metaTypeLabel(MetaType.INSTANCE, t)).toBe(
      "metadataBrowser.instances"
    );
    expect(metaTypeLabel(MetaType.DATABASE, t)).toBe(
      "metadataBrowser.databases"
    );
    expect(metaTypeLabel(MetaType.SCHEMA, t)).toBe("metadataBrowser.schemas");
    expect(metaTypeLabel(MetaType.TABLE, t)).toBe("metadataBrowser.tables");
    expect(metaTypeLabel(MetaType.COLUMN, t)).toBe("metadataBrowser.columns");
    expect(metaTypeLabel(MetaType.VIEW, t)).toBe("metadataBrowser.views");
    expect(metaTypeLabel(MetaType.MATERIALIZED_VIEW, t)).toBe(
      "metadataBrowser.materializedViews"
    );
    expect(metaTypeLabel(MetaType.MANUAL_SQL, t)).toBe(
      "metadataBrowser.manualSqls"
    );
    expect(metaTypeLabel(MetaType.APPLICATION_SQL, t)).toBe(
      "metadataBrowser.applicationSqls"
    );
  });

  it("names the object kinds that only appear as list rows", () => {
    expect(metaTypeLabel(MetaType.INDEX, t)).toBe("metadataBrowser.indexes");
    expect(metaTypeLabel(MetaType.FOREIGN_KEY, t)).toBe(
      "metadataBrowser.foreignKeys"
    );
    expect(metaTypeLabel(MetaType.FUNCTION, t)).toBe(
      "metadataBrowser.functions"
    );
    expect(metaTypeLabel(MetaType.PROCEDURE, t)).toBe(
      "metadataBrowser.procedures"
    );
    expect(metaTypeLabel(MetaType.SEQUENCE, t)).toBe(
      "metadataBrowser.sequences"
    );
    expect(metaTypeLabel(MetaType.OPENLINEAGE, t)).toBe("openlineage.title");
  });

  it("keeps an ingested dataset distinct from a declared external table", () => {
    expect(metaTypeLabel(MetaType.EXTERNAL_TABLE, t)).toBe(
      "metadataBrowser.externalTables"
    );
    expect(metaTypeLabel(MetaType.EXTERNAL_DATASET, t)).toBe(
      "metadataBrowser.externalDatasets"
    );
  });

  it("names an OpenLineage node by its integration when it is known", () => {
    expect(metaTypeLabel(MetaType.OPENLINEAGE, t, "AIRFLOW")).toBe("AIRFLOW");
    expect(metaTypeLabel(MetaType.OPENLINEAGE, t, "  ")).toBe(
      "openlineage.title"
    );
    expect(metaTypeLabel(MetaType.TABLE, t, "AIRFLOW")).toBe(
      "metadataBrowser.tables"
    );
  });

  it("falls back to a label instead of an enum name", () => {
    expect(metaTypeLabel(MetaType.UNSPECIFIED, t)).toBe(
      "metadataBrowser.other"
    );
  });
});

describe("metaTypeSingularLabel", () => {
  it("names the one node a detail page can title", () => {
    expect(metaTypeSingularLabel(MetaType.INSTANCE, t)).toBe(
      "metadataBrowser.typeInstance"
    );
    expect(metaTypeSingularLabel(MetaType.DATABASE, t)).toBe(
      "metadataBrowser.typeDatabase"
    );
    expect(metaTypeSingularLabel(MetaType.SCHEMA, t)).toBe(
      "metadataBrowser.typeSchema"
    );
  });

  it("falls back to the category label for anything else", () => {
    expect(metaTypeSingularLabel(MetaType.TABLE, t)).toBe(
      "metadataBrowser.tables"
    );
  });
});

describe("parseMetaType", () => {
  it("accepts the numbers and strings a route can carry", () => {
    expect(parseMetaType(4)).toBe(MetaType.TABLE);
    expect(parseMetaType("4")).toBe(MetaType.TABLE);
    expect(parseMetaType(["5", "4"])).toBe(MetaType.VIEW);
    expect(parseMetaType("0")).toBe(MetaType.UNSPECIFIED);
  });

  it("rejects what the enum does not define", () => {
    // 15 is the gap between SCHEMA (3) and EXTERNAL_TABLE (16); a cast used to
    // let it through as a type the app then rendered and re-sent.
    expect(parseMetaType(15)).toBeNull();
    expect(parseMetaType("999")).toBeNull();
    expect(parseMetaType("TABLE")).toBeNull();
    expect(parseMetaType("")).toBeNull();
    expect(parseMetaType(" ")).toBeNull();
    expect(parseMetaType(undefined)).toBeNull();
    expect(parseMetaType(null)).toBeNull();
    expect(parseMetaType([])).toBeNull();
    expect(parseMetaType(["999"])).toBeNull();
    expect(parseMetaType("4.5")).toBeNull();
    expect(parseMetaType(true)).toBeNull();
  });
});

describe("isDefinitionReadableMetaType", () => {
  it("accepts the object kinds GetSchemaString can render", () => {
    for (const metaType of [
      MetaType.TABLE,
      MetaType.VIEW,
      MetaType.MATERIALIZED_VIEW,
      MetaType.FUNCTION,
      MetaType.PROCEDURE,
      MetaType.MANUAL_SQL,
      MetaType.APPLICATION_SQL,
    ]) {
      expect(isDefinitionReadableMetaType(metaType)).toBe(true);
    }
  });

  it("refuses kinds with no definition, including OpenLineage jobs and datasets", () => {
    for (const metaType of [
      MetaType.OPENLINEAGE,
      MetaType.EXTERNAL_DATASET,
      MetaType.EXTERNAL_TABLE,
      MetaType.INSTANCE,
      MetaType.DATABASE,
      MetaType.SCHEMA,
      MetaType.COLUMN,
      MetaType.SEQUENCE,
    ]) {
      expect(isDefinitionReadableMetaType(metaType)).toBe(false);
    }
  });
});

describe("isMetadataReadableMetaType", () => {
  it("accepts the object kinds that have a metadata page", () => {
    for (const metaType of [
      MetaType.INSTANCE,
      MetaType.DATABASE,
      MetaType.SCHEMA,
      MetaType.TABLE,
      MetaType.VIEW,
      MetaType.MATERIALIZED_VIEW,
      MetaType.COLUMN,
      MetaType.MANUAL_SQL,
      MetaType.APPLICATION_SQL,
    ]) {
      expect(isMetadataReadableMetaType(metaType)).toBe(true);
    }
  });

  it("refuses ingestion-only and external records", () => {
    for (const metaType of [
      MetaType.OPENLINEAGE,
      MetaType.EXTERNAL_DATASET,
      MetaType.UNSPECIFIED,
    ]) {
      expect(isMetadataReadableMetaType(metaType)).toBe(false);
    }
  });
});
