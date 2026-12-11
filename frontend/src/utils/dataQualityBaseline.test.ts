import { describe, expect, it } from "vitest";
import {
  QualityBaselineDirection,
  QualityRuleType,
  QualityThresholdMode,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  baselineIsTwoSided,
  baselineSampleGap,
  defaultBaselineDirection,
  showsStaticThresholds,
  supportsBaseline,
  thresholdModeOf,
} from "./dataQualityBaseline";

describe("supportsBaseline", () => {
  it("refuses the types with no scalar observation", () => {
    for (const ruleType of [
      QualityRuleType.ROW_COUNT_CHANGE,
      QualityRuleType.SCHEMA_DRIFT,
      QualityRuleType.CROSS_TABLE,
      QualityRuleType.SEGMENT_CHECK,
    ]) {
      expect(supportsBaseline(ruleType), QualityRuleType[ruleType]).toBe(false);
    }
  });

  it("allows the types whose verdict bounds a number", () => {
    for (const ruleType of [
      QualityRuleType.ROW_COUNT,
      QualityRuleType.NULL_PERCENT,
      QualityRuleType.UNIQUE,
      QualityRuleType.FRESHNESS,
      QualityRuleType.AGGREGATE,
      QualityRuleType.CUSTOM_SQL,
    ]) {
      expect(supportsBaseline(ruleType), QualityRuleType[ruleType]).toBe(true);
    }
  });
});

describe("baselineIsTwoSided", () => {
  it("bounds volume and an aggregate from both sides", () => {
    expect(baselineIsTwoSided(QualityRuleType.ROW_COUNT)).toBe(true);
    expect(baselineIsTwoSided(QualityRuleType.AGGREGATE)).toBe(true);
  });

  it("treats a violation count as one-sided", () => {
    expect(baselineIsTwoSided(QualityRuleType.NULL_PERCENT)).toBe(false);
    expect(baselineIsTwoSided(QualityRuleType.UNIQUE)).toBe(false);
    expect(baselineIsTwoSided(QualityRuleType.FRESHNESS)).toBe(false);
  });
});

describe("defaultBaselineDirection", () => {
  it("starts a two-sided type on both sides", () => {
    expect(defaultBaselineDirection(QualityRuleType.ROW_COUNT)).toBe(
      QualityBaselineDirection.BOTH
    );
  });

  it("starts a one-sided type on the upper bound", () => {
    expect(defaultBaselineDirection(QualityRuleType.UNIQUE)).toBe(
      QualityBaselineDirection.UPPER
    );
  });
});

describe("baselineSampleGap", () => {
  it("counts the observations still missing", () => {
    expect(baselineSampleGap(2, 7)).toBe(5);
  });

  it("is zero once enough observations exist", () => {
    expect(baselineSampleGap(7, 7)).toBe(0);
    expect(baselineSampleGap(20, 7)).toBe(0);
  });

  it("clamps a negative sample count and an unset minimum", () => {
    expect(baselineSampleGap(-3, 7)).toBe(7);
    expect(baselineSampleGap(0, 0)).toBe(0);
    expect(baselineSampleGap(3, -1)).toBe(0);
  });
});

describe("thresholdModeOf", () => {
  it("reads an absent mode as the static bounds the rule carries", () => {
    expect(thresholdModeOf(undefined)).toBe(QualityThresholdMode.STATIC);
    expect(thresholdModeOf(QualityThresholdMode.UNSPECIFIED)).toBe(
      QualityThresholdMode.STATIC
    );
    expect(thresholdModeOf(QualityThresholdMode.STATIC)).toBe(
      QualityThresholdMode.STATIC
    );
  });

  it("keeps an explicit baseline", () => {
    expect(thresholdModeOf(QualityThresholdMode.BASELINE)).toBe(
      QualityThresholdMode.BASELINE
    );
  });
});

describe("showsStaticThresholds", () => {
  it("hides the bounds a learned baseline would ignore", () => {
    expect(
      showsStaticThresholds(
        QualityThresholdMode.BASELINE,
        QualityRuleType.UNIQUE
      )
    ).toBe(false);
  });

  it("keeps the bounds for a static rule", () => {
    expect(
      showsStaticThresholds(QualityThresholdMode.STATIC, QualityRuleType.UNIQUE)
    ).toBe(true);
  });

  it("keeps the bounds for a type that cannot learn one, even in baseline mode", () => {
    expect(
      showsStaticThresholds(
        QualityThresholdMode.BASELINE,
        QualityRuleType.ROW_COUNT_CHANGE
      )
    ).toBe(true);
  });
});
