/** The prefixes of the two persisted OpenLineage identity GUIDs. */
const RUN_PREFIX = "openlineage:run:";
const TASK_PREFIX = "openlineage:task:";

/** The job and run a persisted OpenLineage run GUID names. */
export interface OpenLineageRunRef {
  jobName: string;
  runID: string;
}

/** The job metadata both a run GUID and an aggregated task GUID carry. */
export interface OpenLineageJobRef {
  jobType: string;
  namespace: string;
  jobName: string;
}

function decodeSegments(raw: string): string[] {
  return raw.split(":").map((segment) => decodeURIComponent(segment));
}

/**
 * Parses a persisted run GUID (`openlineage:run:<scope>:<job>:<runID>`) into the
 * job and the run id, both percent-decoded. A GUID that does not name a run
 * returns null rather than a guess.
 */
export function parseOpenLineageRun(guid: string): OpenLineageRunRef | null {
  if (!guid.startsWith(RUN_PREFIX)) {
    return null;
  }
  const segments = decodeSegments(guid.substring(RUN_PREFIX.length));
  if (segments.length < 3) {
    return null;
  }
  return {
    jobName: segments[segments.length - 2],
    runID: segments[segments.length - 1],
  };
}

/**
 * Parses an aggregated job GUID (`openlineage:task:<job type>:<namespace>:<job>`)
 * into the job's decoded parts. The job edges the lineage graph reads are keyed
 * by this GUID.
 */
export function parseOpenLineageTask(guid: string): OpenLineageJobRef | null {
  if (!guid.startsWith(TASK_PREFIX)) {
    return null;
  }
  const segments = decodeSegments(guid.substring(TASK_PREFIX.length));
  if (segments.length < 3) {
    return null;
  }
  return {
    jobType: segments[0],
    namespace: segments[1],
    jobName: segments[segments.length - 1],
  };
}

/**
 * The job metadata of either persisted OpenLineage identity. A run carries the
 * run id after the job path; a task does not. Anything else returns null.
 */
export function parseOpenLineageJob(guid: string): OpenLineageJobRef | null {
  if (guid.startsWith(TASK_PREFIX)) {
    return parseOpenLineageTask(guid);
  }
  if (!guid.startsWith(RUN_PREFIX)) {
    return null;
  }
  const segments = decodeSegments(guid.substring(RUN_PREFIX.length));
  if (segments.length < 4) {
    return null;
  }
  return {
    jobType: segments[0],
    namespace: segments[1],
    jobName: segments[segments.length - 2],
  };
}

/**
 * The job and run a persisted run names — `dwd_load · 01a0e120…` — so a relation
 * can say which run wrote it without showing a raw GUID. A job's aggregated
 * task GUID has no run, so its job name is the whole label. Anything else is
 * returned unchanged rather than mangled.
 */
export function openlineageRunLabel(guid: string): string {
  const run = parseOpenLineageRun(guid);
  if (run) {
    return `${run.jobName} · ${run.runID}`;
  }
  return parseOpenLineageTask(guid)?.jobName ?? guid;
}

/**
 * Just the job of a persisted run or task, which is what a table cell has room
 * for; the run id belongs in a tooltip. Anything else is returned unchanged.
 */
export function openlineageJobName(guid: string): string {
  return (
    parseOpenLineageRun(guid)?.jobName ??
    parseOpenLineageTask(guid)?.jobName ??
    guid
  );
}
