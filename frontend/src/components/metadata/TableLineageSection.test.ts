import { create } from "@bufbuild/protobuf";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import {
  type LineageRelation,
  LineageRelationSchema,
  type OpenLineageSourceInfo,
  OpenLineageSourceInfoSchema,
  RelationType,
} from "@/types/proto-es/v1/lineage_service_pb";
import TableLineageSection from "./TableLineageSection.vue";

const mocks = vi.hoisted(() => ({
  getLineage: vi.fn(),
  listAllInstances: vi.fn(),
}));

vi.mock("@/api/lineage", () => ({ getLineage: mocks.getLineage }));

// The scope labels come from the shared instance cache; the section renders without it,
// so an empty list is enough and keeps the test off the network.
vi.mock("@/api/instance", () => ({ listAllInstances: mocks.listAllInstances }));

const STATEMENT_GUID =
  "test-pg-1;metaxisdata;public;__application_sql__/mWjmPAyBvd7O1wSy";
const TABLE_GUID = "test-pg-1;metaxisdata;public;explain_sql_cache";
const UPSTREAM_GUID = "test-pg-1;metaxisdata;public;upstream_orders";
const JOB_GUID = "openlineage:task:MODEL:test:orders.build.run";
const RUN_1 = "openlineage:run:MODEL:test:orders.build.run:run-1";
const RUN_2 = "openlineage:run:MODEL:test:orders.build.run:run-2";
const FILE_SOURCE_GUID = "hive-dev-1;e2e_ods;;__file__";

// The edge a constant INSERT produces: written by the reported statement, reaching the
// table it writes.
function statementWritesTable(): LineageRelation {
  return create(LineageRelationSchema, {
    id: 5134n,
    metaGuid: STATEMENT_GUID,
    metaType: MetaType.APPLICATION_SQL,
    sourceGuid: STATEMENT_GUID,
    sourceType: MetaType.APPLICATION_SQL,
    targetGuid: TABLE_GUID,
    targetType: MetaType.TABLE,
    relationType: RelationType.DIRECT,
  });
}

// The edge a LOAD DATA produces: the statement reads a file, and the table is the
// target. The file is the marker the model uses, not an object with a metadata row.
function fileLoadsTable(): LineageRelation {
  return create(LineageRelationSchema, {
    id: 9001n,
    metaGuid: FILE_SOURCE_GUID,
    metaType: MetaType.UNSPECIFIED,
    sourceGuid: FILE_SOURCE_GUID,
    sourceType: MetaType.UNSPECIFIED,
    targetGuid: TABLE_GUID,
    targetType: MetaType.TABLE,
    relationType: RelationType.DIRECT,
  });
}

function runReadsTable(runGuid: string, id: bigint): LineageRelation {
  return create(LineageRelationSchema, {
    id,
    metaGuid: runGuid,
    metaType: MetaType.OPENLINEAGE,
    sourceGuid: UPSTREAM_GUID,
    sourceColumn: "channel",
    sourceType: MetaType.TABLE,
    targetGuid: TABLE_GUID,
    targetColumn: "channel",
    targetType: MetaType.TABLE,
    relationType: RelationType.DIRECT,
  });
}

function jobWritesTable(): LineageRelation {
  return create(LineageRelationSchema, {
    id: 77n,
    metaGuid: JOB_GUID,
    metaType: MetaType.OPENLINEAGE,
    sourceGuid: JOB_GUID,
    sourceType: MetaType.OPENLINEAGE,
    targetGuid: TABLE_GUID,
    targetType: MetaType.TABLE,
    relationType: RelationType.DIRECT,
  });
}

async function mountSection(
  guid: string,
  relations: LineageRelation[],
  sourceRelations: LineageRelation[] = [],
  expectedRows = 1,
  openlineageSources: OpenLineageSourceInfo[] = []
) {
  mocks.getLineage.mockResolvedValue({
    relationsSource: sourceRelations,
    relationsTarget: relations,
    externalDatasets: [],
    openlineageSources,
  });

  const router = createRouter({
    history: createMemoryHistory(),
    // The same two named routes the section links to, with the repeated `:guid` param
    // the app uses.
    routes: [
      { path: "/metadata/:guid+", name: "MetadataDetail", component: {} },
      { path: "/lineage/:guid+", name: "LineageGraph", component: {} },
      {
        path: "/openlineage/jobs/:guid(.+)",
        name: "OpenLineageTaskDetail",
        component: {},
      },
      {
        path: "/openlineage/events/:guid(.+)",
        name: "OpenLineageRunDetail",
        component: {},
      },
      { path: "/:pathMatch(.*)*", component: {} },
    ],
  });
  await router.push("/");
  await router.isReady();

  const pinia = createPinia();
  setActivePinia(pinia);

  const wrapper = mount(TableLineageSection, {
    props: { guid, metaType: MetaType.APPLICATION_SQL, title: "Lineage" },
    global: { plugins: [router, i18n, pinia] },
  });
  // One tick for the watcher's request, one for the render it triggers.
  await vi.waitFor(() =>
    expect(wrapper.findAll("tbody tr")).toHaveLength(expectedRows)
  );
  return wrapper;
}

describe("TableLineageSection", () => {
  beforeEach(() => {
    mocks.getLineage.mockReset();
    mocks.listAllInstances.mockReset();
    mocks.listAllInstances.mockResolvedValue([]);
  });

  // A relation's meta GUID is the object whose definition the analyzer read, so on that
  // object's own page the writer is the page itself. It used to print the statement's
  // generated identifier there, which is not a name.
  it("says the writer is this object instead of printing its own identifier", async () => {
    const wrapper = await mountSection(STATEMENT_GUID, [
      statementWritesTable(),
    ]);
    const row = wrapper.find("tbody tr").text();

    expect(row).toContain("This object");
    expect(row).not.toContain("__application_sql__");
  });

  it("still names a writer that is a different object", async () => {
    const wrapper = await mountSection(TABLE_GUID, [statementWritesTable()]);
    const row = wrapper.find("tbody tr").text();

    expect(row).not.toContain("This object");
  });

  // The metadata browser routes by type: a link without `?metaType=` is read as a list
  // route, so the table's link carries the target's type.
  it("links the related object with the meta type it resolved", async () => {
    const wrapper = await mountSection(STATEMENT_GUID, [
      statementWritesTable(),
    ]);
    const link = wrapper.find("tbody tr a");

    expect(link.attributes("href")).toContain("explain_sql_cache");
    expect(link.attributes("href")).toContain(`metaType=${MetaType.TABLE}`);
  });

  // No metadata row describes a file source, so a link to its page would land on
  // "not found" — the row names it as text instead.
  it("names a file source without linking it", async () => {
    const wrapper = await mountSection(TABLE_GUID, [fileLoadsTable()]);
    const row = wrapper.find("tbody tr");

    expect(row.text()).toContain(i18n.global.t("lineageGraph.fileSourceName"));
    expect(row.text()).not.toContain("__file__");
    // The row still links to the graph; what it must not link is the object itself.
    expect(
      row
        .findAll("a")
        .some((link) =>
          link.text().includes(i18n.global.t("lineageGraph.fileSourceName"))
        )
    ).toBe(false);
  });

  // Two runs of one job repeat the same relation, while the job's stored edges
  // are relations of their own and link to the job detail.
  it("collapses repeated runs and keeps the job relation", async () => {
    const wrapper = await mountSection(
      TABLE_GUID,
      [],
      [
        runReadsTable(RUN_1, 101n),
        runReadsTable(RUN_2, 102n),
        jobWritesTable(),
        statementWritesTable(),
      ],
      3
    );

    const rows = wrapper.findAll("tbody tr").map((row) => row.text());
    expect(rows).toHaveLength(3);
    expect(rows.filter((row) => row.includes("upstream_orders"))).toHaveLength(
      1
    );
    const jobRow = wrapper
      .findAll("tbody tr")
      .find((row) =>
        row.find("a").attributes("href")?.includes("/openlineage/jobs/")
      );
    expect(jobRow?.text()).toContain("orders.build.run");
  });

  it("names an OpenLineage writer by its integration, falling back to the protocol", async () => {
    const hint = i18n.global.t("lineageGraph.originOpenlineageHint");
    const named = await mountSection(TABLE_GUID, [], [jobWritesTable()], 1, [
      create(OpenLineageSourceInfoSchema, {
        guid: JOB_GUID,
        integration: "AIRFLOW",
      }),
    ]);
    expect(named.find(`[title="${hint}"]`).text()).toBe("AIRFLOW");

    const fallback = await mountSection(TABLE_GUID, [], [jobWritesTable()]);
    expect(fallback.find(`[title="${hint}"]`).text()).toBe(
      i18n.global.t("lineageGraph.originOpenlineage")
    );
  });
});
