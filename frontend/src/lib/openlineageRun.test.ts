import { describe, expect, it } from "vitest";
import {
  openlineageJobName,
  openlineageRunLabel,
  parseOpenLineageJob,
  parseOpenLineageRun,
  parseOpenLineageTask,
} from "./openlineageRun";

const runGUID =
  "openlineage:run:TASK:default:e2e_02_pg_transform.dwd_load:01a0e120-e4ed-70fd-8ec1-f223d35622d4";
const taskGUID =
  "openlineage:task:MODEL:e2e-dbt:e2e.e2e_dbt.e2e_dbt.mart_daily_sales.build.run";

describe("parseOpenLineageRun", () => {
  it("splits the scope off the job and the run id", () => {
    expect(parseOpenLineageRun(runGUID)).toEqual({
      jobName: "e2e_02_pg_transform.dwd_load",
      runID: "01a0e120-e4ed-70fd-8ec1-f223d35622d4",
    });
  });

  it("decodes a percent-encoded job name", () => {
    expect(
      parseOpenLineageRun("openlineage:run:TASK:a%20b:job%2Fname:run-id")
    ).toEqual({ jobName: "job/name", runID: "run-id" });
  });

  it("refuses anything that is not a run", () => {
    expect(parseOpenLineageRun("test-pg-1;e2e;public;orders")).toBeNull();
    expect(parseOpenLineageRun("openlineage:run:")).toBeNull();
    expect(parseOpenLineageRun("openlineage:run:job")).toBeNull();
  });
});

describe("openlineageRunLabel", () => {
  it("names the job and the run id", () => {
    expect(openlineageRunLabel(runGUID)).toBe(
      "e2e_02_pg_transform.dwd_load · 01a0e120-e4ed-70fd-8ec1-f223d35622d4"
    );
  });

  it("returns a suffix too short to name a run unchanged", () => {
    // A run GUID carries `<job type>:<namespace>:<job>:<run id>`; anything shorter
    // is not one, and guessing a job out of it would invent a run.
    expect(openlineageRunLabel("openlineage:run:job:run")).toBe(
      "openlineage:run:job:run"
    );
  });

  it("returns a GUID that is not a run unchanged", () => {
    expect(openlineageRunLabel("test-pg-1;e2e;public;orders")).toBe(
      "test-pg-1;e2e;public;orders"
    );
    expect(openlineageRunLabel("openlineage:run:")).toBe("openlineage:run:");
  });

  it("names an aggregated task by its job", () => {
    expect(openlineageRunLabel(taskGUID)).toBe(
      "e2e.e2e_dbt.e2e_dbt.mart_daily_sales.build.run"
    );
  });
});

describe("openlineageJobName", () => {
  it("drops the run id", () => {
    expect(openlineageJobName(runGUID)).toBe("e2e_02_pg_transform.dwd_load");
  });

  it("returns a GUID that is not a run unchanged", () => {
    expect(openlineageJobName("external:default:orders")).toBe(
      "external:default:orders"
    );
  });

  it("names an aggregated task by its job", () => {
    expect(openlineageJobName(taskGUID)).toBe(
      "e2e.e2e_dbt.e2e_dbt.mart_daily_sales.build.run"
    );
  });
});

describe("parseOpenLineageTask", () => {
  it("splits the job's type, namespace and name", () => {
    expect(parseOpenLineageTask(taskGUID)).toEqual({
      jobType: "MODEL",
      namespace: "e2e-dbt",
      jobName: "e2e.e2e_dbt.e2e_dbt.mart_daily_sales.build.run",
    });
  });

  it("decodes a percent-encoded job name and refuses a run GUID", () => {
    expect(
      parseOpenLineageTask("openlineage:task:TEST:a%20b:job%2Fname")
    ).toEqual({
      jobType: "TEST",
      namespace: "a b",
      jobName: "job/name",
    });
    expect(parseOpenLineageTask(runGUID)).toBeNull();
    expect(parseOpenLineageTask("openlineage:task:MODEL:ns")).toBeNull();
  });
});

describe("parseOpenLineageJob", () => {
  it("reads the same job metadata from a task and its run", () => {
    expect(parseOpenLineageJob(taskGUID)).toEqual({
      jobType: "MODEL",
      namespace: "e2e-dbt",
      jobName: "e2e.e2e_dbt.e2e_dbt.mart_daily_sales.build.run",
    });
    expect(parseOpenLineageJob(runGUID)).toEqual({
      jobType: "TASK",
      namespace: "default",
      jobName: "e2e_02_pg_transform.dwd_load",
    });
  });

  it("returns null for a dataset GUID and a run with no namespace", () => {
    expect(parseOpenLineageJob("test-pg-1;e2e;public;orders")).toBeNull();
    expect(parseOpenLineageJob("openlineage:run:job:run")).toBeNull();
  });
});
