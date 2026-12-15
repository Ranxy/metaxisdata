import { parseOpenLineageTask } from "@/utils/openlineageGuid";

/** Whether a GUID is an aggregated OpenLineage job (task) node. */
export function isOpenLineageJobGuid(guid: string): boolean {
  return parseOpenLineageTask(guid) !== null;
}

/** The job GUIDs in a set of drawn nodes, deduplicated. */
export function openLineageJobGuids(guids: Iterable<string>): string[] {
  return [...new Set(guids)].filter(isOpenLineageJobGuid);
}
