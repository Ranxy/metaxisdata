import { describe, expect, it } from "vitest";
import { isOpenLineageJobGuid, openLineageJobGuids } from "./lineageGraphJobs";

const JOB = "openlineage:task:MODEL:prod:orders.build.run";
const OTHER_JOB = "openlineage:task:TEST:prod:orders.test";
const DATASET = "test-pg-1;e2e;public;orders";

describe("isOpenLineageJobGuid", () => {
  it("recognizes an aggregated task and not a dataset or run", () => {
    expect(isOpenLineageJobGuid(JOB)).toBe(true);
    expect(
      isOpenLineageJobGuid("openlineage:run:MODEL:prod:orders.build.run:r1")
    ).toBe(false);
    expect(isOpenLineageJobGuid(DATASET)).toBe(false);
  });
});

describe("openLineageJobGuids", () => {
  it("filters to unique job GUIDs", () => {
    expect(openLineageJobGuids([JOB, DATASET, JOB, OTHER_JOB])).toEqual([
      JOB,
      OTHER_JOB,
    ]);
  });
});
