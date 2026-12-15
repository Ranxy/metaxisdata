import { relationOrigin } from "@/lib/lineageOrigin";
import { parseOpenLineageJob } from "@/lib/openlineageRun";
import type { LineageRelation } from "@/types/proto-es/v1/lineage_service_pb";

type Transformations = LineageRelation["transformations"];

function transformationKey(transformations: Transformations): string {
  return (transformations ?? [])
    .map((item) =>
      [
        item.operation,
        item.functionName,
        item.opType,
        item.expression,
        item.condition,
      ]
        .filter(Boolean)
        .join(" ")
    )
    .join(" ");
}

function writerKey(relation: LineageRelation): string {
  const origin = relationOrigin(relation);
  if (origin === "openlineage") {
    // The run id distinguishes executions of one job, not the relation it wrote;
    // collapsing by job keeps a second build from listing the same row again.
    // The job's type and namespace keep same-named jobs separate writers, and a
    // task GUID (which has no run id) maps to the same key as its runs.
    const job = parseOpenLineageJob(relation.metaGuid);
    if (job) {
      return `openlineage:${JSON.stringify([
        job.jobType,
        job.namespace,
        job.jobName,
      ])}`;
    }
    return `openlineage:${relation.metaGuid}`;
  }
  return `${origin}:${relation.metaGuid}`;
}

function isNewerRelation(
  candidate: LineageRelation,
  current: LineageRelation
): boolean {
  const candidateTime = candidate.updatedAt;
  const currentTime = current.updatedAt;
  if (!candidateTime) {
    return false;
  }
  if (!currentTime) {
    return true;
  }
  if (candidateTime.seconds !== currentTime.seconds) {
    return candidateTime.seconds > currentTime.seconds;
  }
  return candidateTime.nanos > currentTime.nanos;
}

/**
 * Rows for a dataset's relation lists. A job's runs repeat the same dataset
 * relations, so keep one row per relation and writer, preferring the latest
 * run. Job endpoints are first-class lineage rows and stay in the list.
 */
export function visibleLineageRelations(
  relations: LineageRelation[]
): LineageRelation[] {
  const byKey = new Map<string, LineageRelation>();
  for (const relation of relations) {
    const key = [
      relation.sourceGuid,
      relation.sourceColumn,
      relation.targetGuid,
      relation.targetColumn,
      relation.relationType,
      transformationKey(relation.transformations),
      writerKey(relation),
    ].join("\u0000");
    const existing = byKey.get(key);
    if (!existing || isNewerRelation(relation, existing)) {
      byKey.set(key, relation);
    }
  }
  return [...byKey.values()];
}
