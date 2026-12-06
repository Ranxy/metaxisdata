import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import {
  type QualityAgentUsageDay,
  QualityAgentUsageDaySchema,
  QualityAgentUsageSchema,
  type QualityAgentUsageTotals,
  QualityAgentUsageTotalsSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  buildUsageChartGeometry,
  formatTokenCount,
  hasUsageData,
  usageDailyDescending,
  usageTimeZoneLabel,
  usageTodayDate,
  usageTodaySplit,
  usageWindowTotal,
} from "./qualityAgentUsage";

/** One daily bucket with the split the server reports: total = lead + subagent. */
function day(
  date: string,
  lead: bigint | number,
  subagent: bigint | number,
  wakes = 0
): QualityAgentUsageDay {
  const leadTokens = BigInt(lead);
  const subagentTokens = BigInt(subagent);
  return create(QualityAgentUsageDaySchema, {
    date,
    leadTokens,
    subagentTokens,
    totalTokens: leadTokens + subagentTokens,
    wakes,
  });
}

function totals(
  lead: bigint | number,
  subagent: bigint | number
): QualityAgentUsageTotals {
  const leadTokens = BigInt(lead);
  const subagentTokens = BigInt(subagent);
  return create(QualityAgentUsageTotalsSchema, {
    leadTokens,
    subagentTokens,
    totalTokens: leadTokens + subagentTokens,
  });
}

function usage(
  daily: QualityAgentUsageDay[],
  options: { timeZone?: string; today?: QualityAgentUsageTotals } = {}
) {
  return create(QualityAgentUsageSchema, {
    timeZone: options.timeZone ?? "UTC",
    days: daily.length,
    daily,
    today: options.today,
  });
}

describe("token formatting", () => {
  it("prints a token count as a full grouped integer, not an abbreviation", () => {
    // A bigint is what proto-es decodes an int64 into.
    expect(formatTokenCount(1_234_567n, "en-US")).toBe("1,234,567");
    expect(formatTokenCount(1_234_567, "en-US")).toBe("1,234,567");
    expect(formatTokenCount(0n, "en-US")).toBe("0");
    expect(formatTokenCount(12_345n, "zh-CN")).toBe("12,345");
    // An int64 above 2^53 must not lose its last digits on the way to the page.
    expect(formatTokenCount(9_007_199_254_740_993n, "en-US")).toBe(
      "9,007,199,254,740,993"
    );
  });
});

describe("window summary", () => {
  it("sees data only when a day spent tokens or woke", () => {
    expect(hasUsageData(usage([]))).toBe(false);
    // Filled, but nothing happened: an idle zero bucket is not data.
    expect(hasUsageData(usage([day("2026-11-27", 0, 0)]))).toBe(false);
    expect(hasUsageData(usage([day("2026-11-27", 0, 0, 2)]))).toBe(true);
    expect(hasUsageData(usage([day("2026-11-27", 1, 0)]))).toBe(true);
    // The server repeats today in the totals; a spend there is data even when the
    // daily array came back empty or partial.
    expect(hasUsageData(usage([], { today: totals(10, 0) }))).toBe(true);
  });

  it("sums the daily buckets as bigint", () => {
    const window = usage([
      day("2026-11-27", 100, 200),
      day("2026-11-28", 0, 0),
      day("2026-11-29", 1000, 500),
    ]);
    expect(usageWindowTotal(window)).toBe(1800n);
    expect(usageWindowTotal(usage([]))).toBe(0n);
  });

  it("splits today's tokens by role, preferring the totals block", () => {
    const withToday = usage([day("2026-11-29", 1, 1)], {
      today: totals(900, 300),
    });
    expect(usageTodaySplit(withToday)).toEqual({ lead: 0.75, subagent: 0.25 });

    // The server may omit the derived totals; the last daily bucket repeats it.
    const fromLastDay = usage([
      day("2026-11-28", 10, 10),
      day("2026-11-29", 50, 50),
    ]);
    expect(usageTodaySplit(fromLastDay)).toEqual({ lead: 0.5, subagent: 0.5 });
  });

  it("returns a zero split when today spent nothing", () => {
    expect(usageTodaySplit(usage([day("2026-11-29", 0, 0)]))).toEqual({
      lead: 0,
      subagent: 0,
    });
    expect(
      usageTodaySplit(usage([day("2026-11-29", 0, 0)], { today: totals(0, 0) }))
    ).toEqual({ lead: 0, subagent: 0 });
    expect(usageTodaySplit(usage([]))).toEqual({ lead: 0, subagent: 0 });
  });

  it("labels the day-cut zone, defaulting an empty one to UTC", () => {
    expect(usageTimeZoneLabel(" Asia/Shanghai ")).toBe("Asia/Shanghai");
    expect(usageTimeZoneLabel("")).toBe("UTC");
    expect(usageTimeZoneLabel("   ")).toBe("UTC");
  });

  it("lists the daily buckets newest first without reordering the source", () => {
    const daily = [
      day("2026-11-27", 1, 1),
      day("2026-11-28", 0, 0),
      day("2026-11-29", 1, 1),
    ];
    const window = usage(daily);
    expect(usageDailyDescending(window).map((bucket) => bucket.date)).toEqual([
      "2026-11-29",
      "2026-11-28",
      "2026-11-27",
    ]);
    // The chart still reads the server's array left-to-right.
    expect(window.daily.map((bucket) => bucket.date)).toEqual([
      "2026-11-27",
      "2026-11-28",
      "2026-11-29",
    ]);
    expect(usageDailyDescending(usage([]))).toEqual([]);
  });

  it("reads today's date from the last bucket, which the server guarantees", () => {
    const window = usage([
      day("2026-11-27", 1, 1),
      day("2026-11-28", 1, 1),
      day("2026-11-29", 1, 1),
    ]);
    expect(usageTodayDate(window)).toBe("2026-11-29");
    expect(usageTodayDate(usage([]))).toBe("");
  });
});

describe("usage chart geometry", () => {
  it("has no bars and no dates for an empty window", () => {
    const geometry = buildUsageChartGeometry([]);
    expect(geometry.bars).toEqual([]);
    expect(geometry.dates).toEqual([]);
    expect(geometry.width).toBe(720);
    expect(geometry.plotWidth).toBe(664);
    expect(geometry.plotHeight).toBe(186);
    expect(geometry.baseline).toBe(202);
    // An all-zero window still gets a readable 0..1 axis instead of collapsing.
    expect(geometry.maxValue).toBe(1);
    expect(geometry.ticks.map((tick) => tick.value)).toEqual([0, 1]);
  });

  it("gives one day one slot, stacked lead below subagent and marked today", () => {
    const geometry = buildUsageChartGeometry([day("2026-11-29", 100, 100)]);
    expect(geometry.bars).toHaveLength(1);
    const bar = geometry.bars[0];
    expect(bar.date).toBe("2026-11-29");
    expect(bar.total).toBe(200);
    expect(bar.isToday).toBe(true);
    expect(bar.width).toBe(72);
    expect(bar.x).toBeCloseTo(44 + (664 - 72) / 2);
    // 200 tokens round to a 0..200 axis, so each role is exactly half the plot.
    expect(geometry.maxValue).toBe(200);
    expect(bar.leadHeight).toBeCloseTo(93);
    expect(bar.subagentHeight).toBeCloseTo(93);
    // Stacked, they fill the plot: the bar's top reaches the axis' top tick.
    expect(bar.leadHeight + bar.subagentHeight).toBeCloseTo(
      geometry.plotHeight
    );
    expect(geometry.ticks.map((tick) => tick.value)).toEqual([
      0, 50, 100, 150, 200,
    ]);
    expect(geometry.ticks[geometry.ticks.length - 1].y).toBeCloseTo(
      geometry.paddingTop
    );
  });

  it("keeps an idle day's slot with zero-height bars", () => {
    const geometry = buildUsageChartGeometry([
      day("2026-11-27", 0, 0),
      day("2026-11-28", 300, 100),
      day("2026-11-29", 100, 100),
    ]);
    expect(geometry.bars).toHaveLength(3);
    const [first, second, third] = geometry.bars;
    expect(first.leadHeight).toBe(0);
    expect(first.subagentHeight).toBe(0);
    expect(first.total).toBe(0);
    expect(first.isToday).toBe(false);
    expect(second.isToday).toBe(false);
    expect(third.isToday).toBe(true);
    // The scale comes from the busiest day (400), not from the empty one.
    expect(geometry.maxValue).toBe(400);
    expect(second.leadHeight).toBeCloseTo((300 / 400) * 186);
  });

  it("shrinks every bar when the window has thirty days", () => {
    const days = Array.from({ length: 30 }, (_, index) =>
      day(`2026-11-${String(index + 1).padStart(2, "0")}`, 100, 100)
    );
    const geometry = buildUsageChartGeometry(days);
    expect(geometry.bars).toHaveLength(30);
    expect(geometry.dates).toHaveLength(30);
    const slot = 664 / 30;
    expect(geometry.bars[0].slotWidth).toBeCloseTo(slot);
    expect(geometry.bars[0].width).toBeCloseTo(slot * 0.62);
    expect(geometry.bars[0].width).toBeLessThan(72);
    expect(geometry.bars[29].slotX).toBeCloseTo(44 + 29 * slot);
    expect(geometry.bars[29].isToday).toBe(true);
    expect(geometry.bars.filter((bar) => bar.isToday)).toHaveLength(1);
  });

  it("lets the caller size the drawing and the axis", () => {
    const geometry = buildUsageChartGeometry([day("2026-11-29", 300, 100)], {
      width: 400,
      height: 200,
      paddingTop: 20,
      paddingRight: 10,
      paddingBottom: 20,
      paddingLeft: 40,
      maxBarWidth: 20,
      tickCount: 3,
    });
    expect(geometry.width).toBe(400);
    expect(geometry.plotWidth).toBe(350);
    expect(geometry.plotHeight).toBe(160);
    expect(geometry.baseline).toBe(180);
    expect(geometry.bars[0].width).toBe(20);
    expect(geometry.maxValue).toBe(400);
    expect(geometry.ticks.map((tick) => tick.value)).toEqual([0, 200, 400]);
  });
});
