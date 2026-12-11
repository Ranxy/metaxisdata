import {
  QualityBaselineDirection,
  QualityRuleType,
  QualityThresholdMode,
} from "@/types/proto-es/v1/data_quality_service_pb";

/**
 * The rule types a learned baseline is refused for. The server owns this answer
 * (a save is refused with the reason); the editor mirrors it only to decide
 * whether to offer the choice at all, which costs nothing when the two drift
 * because the save still refuses.
 *
 * The four refusals: a row count change already compares two observations, schema
 * drift and segment checks observe a column list and a set rather than a scalar,
 * and a cross-table reconciliation already carries its own tolerance that a
 * learned bound would compound.
 */
const BASELINE_REFUSED: ReadonlySet<QualityRuleType> = new Set([
  QualityRuleType.ROW_COUNT_CHANGE,
  QualityRuleType.SCHEMA_DRIFT,
  QualityRuleType.CROSS_TABLE,
  QualityRuleType.SEGMENT_CHECK,
]);

/** The rule types whose bound is an interval rather than a ceiling. */
const BASELINE_TWO_SIDED: ReadonlySet<QualityRuleType> = new Set([
  QualityRuleType.ROW_COUNT,
  QualityRuleType.AGGREGATE,
]);

/** Whether a learned baseline may replace this type's bounds. */
export function supportsBaseline(ruleType: QualityRuleType): boolean {
  return !BASELINE_REFUSED.has(ruleType);
}

/**
 * Whether this type bounds its quantity on both sides. A one-sided type can only
 * get worse upward, so it has no lower bound to learn and offers no direction.
 */
export function baselineIsTwoSided(ruleType: QualityRuleType): boolean {
  return BASELINE_TWO_SIDED.has(ruleType);
}

/** The direction a two-sided type starts with; BOTH catches a volume drop. */
export function defaultBaselineDirection(
  ruleType: QualityRuleType
): QualityBaselineDirection {
  return baselineIsTwoSided(ruleType)
    ? QualityBaselineDirection.BOTH
    : QualityBaselineDirection.UPPER;
}

/** How many observations the bounds still need before they judge anything. */
export function baselineSampleGap(
  sampleSize: number,
  minSamples: number
): number {
  if (minSamples <= 0) {
    return 0;
  }
  return Math.max(0, minSamples - Math.max(0, sampleSize));
}

/**
 * The threshold mode a stored rule reads as. UNSPECIFIED is the static bounds the
 * config carries, which is what every rule saved before the mode existed means.
 */
export function thresholdModeOf(
  mode: QualityThresholdMode | undefined
): QualityThresholdMode {
  return mode === QualityThresholdMode.BASELINE
    ? QualityThresholdMode.BASELINE
    : QualityThresholdMode.STATIC;
}

/**
 * Whether the editor shows the static fail/warn inputs. A learned baseline does
 * not read them, so showing an editable number that nothing consults would be a
 * lie about what the check judges with.
 */
export function showsStaticThresholds(
  mode: QualityThresholdMode,
  ruleType: QualityRuleType
): boolean {
  return !(
    mode === QualityThresholdMode.BASELINE && supportsBaseline(ruleType)
  );
}
