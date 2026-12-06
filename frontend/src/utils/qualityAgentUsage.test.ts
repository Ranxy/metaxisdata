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
  USAGE_TOOLTIP_WIDTH,
  usageDailyDescending,
  usageTimeZoneLabel,
  usageTodayDate,
  usageTodaySplit,
  usageTooltipPlacement,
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
    // Equal dates are not expected, but the comparator stays total and stable.
    expect(
      usageDailyDescending(
        usage([day("2026-11-27", 1, 0), day("2026-11-27", 2, 0)])
      ).map((bucket) => bucket.date)
    ).toEqual(["2026-11-27", "2026-11-27"]);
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
    expect(bar.top).toBeCloseTo(
      geometry.baseline - bar.leadHeight - bar.subagentHeight
    );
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

describe("usage tooltip placement", () => {
  const threeDays = [
    day("2026-11-27", 100, 200),
    day("2026-11-28", 0, 0),
    day("2026-11-29", 500, 100),
  ];
  const chartOf = (days: QualityAgentUsageDay[], width?: number) =>
    buildUsageChartGeometry(days, width === undefined ? {} : { width });
  /** The panel's default first-frame size, before the browser measures it. */
  const size = { width: 208, height: 112 };

  it("sits above a bar whose top leaves room for the whole panel", () => {
    const chart = chartOf(threeDays);
    const idle = chart.bars[1];
    const placement = usageTooltipPlacement(idle, chart, size);
    expect(placement.left).toBeCloseTo(idle.slotX + idle.slotWidth / 2);
    expect(placement.top).toBeCloseTo(chart.baseline - 10);
    expect(placement.transform).toBe("translate(-50%, -100%)");
  });

  it("moves beside a tall bar rather than covering it", () => {
    const chart = chartOf(threeDays);
    const tall = chart.bars[2];
    // The tallest bar leaves no room on its right, but plenty on its left.
    const placement = usageTooltipPlacement(tall, chart, size);
    expect(placement.left).toBeCloseTo(tall.slotX - 8);
    expect(placement.top).toBe(0);
    expect(placement.transform).toBe("translateX(-100%)");
  });

  it("opens to the right of a bar near the left edge", () => {
    const chart = chartOf(threeDays);
    const first = chart.bars[0];
    const placement = usageTooltipPlacement(first, chart, size);
    expect(placement.left).toBeCloseTo(first.slotX + first.slotWidth + 8);
    expect(placement.left).toBeGreaterThan(chart.paddingLeft);
    expect(placement.transform).toBe("translateX(0)");
  });

  it("clamps an above-bar panel inside the plot instead of over the axis", () => {
    const days = Array.from({ length: 30 }, (_, index) =>
      day(`2026-11-${String(index + 1).padStart(2, "0")}`, 0, 0)
    );
    const chart = chartOf(days);
    const first = usageTooltipPlacement(chart.bars[0], chart, size);
    expect(first.left).toBeCloseTo(chart.paddingLeft + size.width / 2 + 4);
    expect(first.left - size.width / 2).toBeGreaterThanOrEqual(
      chart.paddingLeft
    );
    const last = usageTooltipPlacement(chart.bars[29], chart, size);
    const plotRight = chart.width - chart.paddingRight;
    expect(last.left + size.width / 2).toBeLessThanOrEqual(plotRight);
  });

  it("pins the panel inside a drawing too narrow to hold it", () => {
    const chart = chartOf(threeDays, 200);
    const placement = usageTooltipPlacement(chart.bars[0], chart, size);
    // The horizontal clamp would invert its bounds at this width; the panel is
    // pinned to the plot's top-left corner instead of leaving the card.
    expect(placement.left).toBe(chart.paddingLeft + 4);
    expect(placement.top).toBe(0);
    expect(placement.transform).toBe("translateX(0)");
  });

  it("pins the panel over the plot when neither side has room", () => {
    // A single tall bar owns the whole plot: no room above it and no column to
    // move beside, but the drawing itself is wide enough for the panel.
    const chart = chartOf([day("2026-11-29", 500, 100)], 300);
    const placement = usageTooltipPlacement(chart.bars[0], chart, size);
    expect(placement.top).toBe(0);
    expect(placement.transform).toBe("translate(-50%, 0)");
    expect(placement.left).toBeCloseTo(chart.paddingLeft + chart.plotWidth / 2);
  });

  it("falls back to the default size when the measured one is empty", () => {
    const chart = chartOf(threeDays);
    const idle = chart.bars[1];
    expect(usageTooltipPlacement(idle, chart, { width: 0, height: 0 })).toEqual(
      usageTooltipPlacement(idle, chart, size)
    );
    // The helper is usable without an explicit size at all.
    expect(usageTooltipPlacement(idle, chart)).toEqual(
      usageTooltipPlacement(idle, chart, size)
    );
  });

  it("honours the measured panel size once the browser reports it", () => {
    const chart = chartOf(threeDays);
    const first = chart.bars[0];
    // A 200px-tall panel no longer fits above the 93px bar, so it flips beside it.
    const placement = usageTooltipPlacement(first, chart, {
      width: USAGE_TOOLTIP_WIDTH,
      height: 200,
    });
    expect(placement.left).toBeCloseTo(first.slotX + first.slotWidth + 8);
    expect(placement.top).toBeCloseTo(Math.max(first.top - 100, 0));
    expect(placement.transform).toBe("translateX(0)");
  });
});
