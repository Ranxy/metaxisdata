import { parseOpenLineageTask } from "@/utils/openlineageGuid";

/** The part of a job node's loaded lineage the visibility rule needs. */
export interface JobNodeLineageState {
  downstreamLoaded: boolean;
  downstream: readonly unknown[];
}

/** Whether a GUID is an aggregated OpenLineage job (task) node. */
export function isOpenLineageJobGuid(guid: string): boolean {
  return parseOpenLineageTask(guid) !== null;
}

/**
 * A job with no output dataset cannot produce data, so it is a check/read-only
 * job rather than a transformation. Such a job would otherwise appear as a sink
 * at the edge of the data lineage graph. The root job is kept so opening its own
 * graph still shows what it reads.
 */
export function isHiddenOpenLineageJob(
  guid: string,
  data: JobNodeLineageState | undefined,
  rootGuid: string
): boolean {
  if (!isOpenLineageJobGuid(guid) || guid === rootGuid) {
    return false;
  }
  return !!data && data.downstreamLoaded && data.downstream.length === 0;
}

/** The job GUIDs in a set of drawn nodes, deduplicated. */
export function openLineageJobGuids(guids: Iterable<string>): string[] {
  return [...new Set(guids)].filter(isOpenLineageJobGuid);
}
