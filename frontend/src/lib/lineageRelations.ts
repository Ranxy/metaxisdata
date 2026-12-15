import { relationOrigin } from "@/lib/lineageOrigin";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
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
    // The prefix keeps the job's namespace and type, so same-named jobs are
    // still separate writers.
    const runSeparator = relation.metaGuid.lastIndexOf(":");
    const jobPrefix =
      runSeparator > 0
        ? relation.metaGuid.slice(0, runSeparator)
        : relation.metaGuid;
    return `openlineage:${jobPrefix}`;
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
 * Rows for a dataset's relation lists. Job endpoints are graph context, and a
 * job's runs repeat the same dataset relations: drop the endpoints and keep one
 * row per relation and writer, preferring the latest run. The caller passes the
 * related side's type so an upstream list filters on `sourceType` and a
 * downstream list on `targetType`.
 */
export function visibleDatasetRelations(
  relations: LineageRelation[],
  relatedType: (relation: LineageRelation) => MetaType
): LineageRelation[] {
  const byKey = new Map<string, LineageRelation>();
  for (const relation of relations) {
    if (relatedType(relation) === MetaType.OPENLINEAGE) {
      continue;
    }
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
