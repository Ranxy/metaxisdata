import { describe, expect, it } from "vitest";
import {
  isHiddenOpenLineageJob,
  isOpenLineageJobGuid,
  openLineageJobGuids,
} from "./lineageGraphJobs";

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

describe("isHiddenOpenLineageJob", () => {
  it("hides a non-root job with no output", () => {
    expect(
      isHiddenOpenLineageJob(
        OTHER_JOB,
        { downstreamLoaded: true, downstream: [] },
        DATASET
      )
    ).toBe(true);
  });

  it("keeps a materializing job and an unloaded one", () => {
    expect(
      isHiddenOpenLineageJob(
        JOB,
        { downstreamLoaded: true, downstream: [{}] },
        DATASET
      )
    ).toBe(false);
    expect(
      isHiddenOpenLineageJob(
        JOB,
        { downstreamLoaded: false, downstream: [] },
        DATASET
      )
    ).toBe(false);
  });

  it("keeps the root job even when it has no output", () => {
    expect(
      isHiddenOpenLineageJob(
        OTHER_JOB,
        { downstreamLoaded: true, downstream: [] },
        OTHER_JOB
      )
    ).toBe(false);
  });

  it("does not hide a dataset", () => {
    expect(
      isHiddenOpenLineageJob(
        DATASET,
        { downstreamLoaded: true, downstream: [] },
        JOB
      )
    ).toBe(false);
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
