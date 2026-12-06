import type {
  QualityAgentUsage,
  QualityAgentUsageDay,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { formatRowCount } from "@/utils/dataQuality";
import { niceScale, type TrendChartOptions } from "@/utils/dataQualityOverview";

/**
 * The agent Usage page's pure layer: today's lead/subagent split, the window
 * total, the day-cut label and the stacked-bar geometry for the token chart.
 *
 * `utils/dataQualityOverview.ts` owns the shared chart vocabulary and the
 * `niceScale` axis, but its `buildTrendGeometry` is hardcoded to the four
 * pass/warn/fail/error keys, so the token stack gets its own geometry here. As
 * there, the geometry is pure so the component can be exercised without an SVG.
 *
 * A token count is an int64 (a bigint in proto-es). It fits a Number for
 * display — a single day's spend is far below 2^53 — so the chart converts once
 * when it computes heights; the totals stay bigint until formatted.
 */

/** The chart's default size, matching the overview chart. */
const DEFAULT_CHART: Required<TrendChartOptions> = {
  width: 720,
  height: 232,
  paddingTop: 16,
  paddingRight: 12,
  paddingBottom: 30,
  paddingLeft: 44,
  maxBarWidth: 72,
  tickCount: 5,
};

/** True when the window has something to report: a token spend or a wake. */
export function hasUsageData(usage: QualityAgentUsage): boolean {
  const today = usage.today;
  if (today && (today.totalTokens > 0n || today.wakes > 0)) {
    return true;
  }
  return usage.daily.some((day) => day.totalTokens > 0n || day.wakes > 0);
}

/** Every token the window's daily buckets reported. */
export function usageWindowTotal(usage: QualityAgentUsage): bigint {
  return usage.daily.reduce((sum, day) => sum + day.totalTokens, 0n);
}

/**
 * Today's token share per role, as 0-1 fractions. The server repeats today as
 * the last daily bucket; the totals message is preferred when present, and an
 * empty window or a zero-spend day is `{0, 0}` rather than a division by zero.
 */
export function usageTodaySplit(usage: QualityAgentUsage): {
  lead: number;
  subagent: number;
} {
  const today = usage.today ?? usage.daily[usage.daily.length - 1];
  if (!today || today.totalTokens <= 0n) {
    return { lead: 0, subagent: 0 };
  }
  const total = Number(today.totalTokens);
  return {
    lead: Number(today.leadTokens) / total,
    subagent: Number(today.subagentTokens) / total,
  };
}

/** The IANA zone the buckets are cut in; the server defaults to UTC. */
export function usageTimeZoneLabel(zone: string): string {
  const trimmed = zone.trim();
  return trimmed === "" ? "UTC" : trimmed;
}

/**
 * The date of the last daily bucket. The server guarantees that bucket is today
 * in its own zone, so the page must not recompute "today" from the browser clock.
 */
export function usageTodayDate(usage: QualityAgentUsage): string {
  return usage.daily[usage.daily.length - 1]?.date ?? "";
}

/**
 * The window's daily buckets newest first, for the page's detail table: the
 * chart reads left to right in time, but the table is scanned for the most
 * recent day, which is the row a reader looks for first.
 */
export function usageDailyDescending(
  usage: QualityAgentUsage
): QualityAgentUsageDay[] {
  return [...usage.daily].sort((a, b) => b.date.localeCompare(a.date));
}

/** A token count as a full grouped integer, never abbreviated. */
export function formatTokenCount(
  value: bigint | number,
  locale?: string
): string {
  return formatRowCount(value, locale);
}

/** One day's stack: lead tokens at the bottom, subagent tokens above. */
export interface UsageChartBar {
  date: string;
  /** The whole day's slot: the bar plus the gap on either side of it. */
  slotX: number;
  slotWidth: number;
  x: number;
  width: number;
  leadHeight: number;
  subagentHeight: number;
  total: number;
  isToday: boolean;
}

export interface UsageChartTick {
  value: number;
  y: number;
}

export interface UsageChartGeometry {
  width: number;
  height: number;
  /** The drawing area, excluding the axis gutters. */
  plotWidth: number;
  plotHeight: number;
  /** y of the baseline (the bottom of the plot area). */
  baseline: number;
  paddingTop: number;
  paddingLeft: number;
  paddingRight: number;
  maxValue: number;
  bars: UsageChartBar[];
  ticks: UsageChartTick[];
  dates: string[];
}

/**
 * The stacked-bar geometry for one window of daily buckets. The bars stack lead
 * at the bottom and subagent above it; a day with no spend still owns its slot
 * with two zero-height bars, so the axis keeps the right number of positions and
 * a gap reads as zero rather than as missing data. The last bucket is today.
 *
 * Width is the caller's measured pixel width, so the SVG can be drawn 1:1 and
 * nothing in it is stretched.
 */
export function buildUsageChartGeometry(
  days: readonly QualityAgentUsageDay[],
  options: TrendChartOptions = {}
): UsageChartGeometry {
  const chart = { ...DEFAULT_CHART, ...options };
  const plotWidth = Math.max(
    0,
    chart.width - chart.paddingLeft - chart.paddingRight
  );
  const plotHeight = Math.max(
    0,
    chart.height - chart.paddingTop - chart.paddingBottom
  );
  const baseline = chart.paddingTop + plotHeight;
  const highest = days.reduce(
    (max, day) => Math.max(max, Number(day.totalTokens)),
    0
  );
  const scale = niceScale(highest, chart.tickCount);
  const slot = days.length > 0 ? plotWidth / days.length : 0;
  const barWidth = Math.min(slot * 0.62, chart.maxBarWidth);
  const lastIndex = days.length - 1;
  const bars: UsageChartBar[] = days.map((day, index) => {
    const slotX = chart.paddingLeft + index * slot;
    return {
      date: day.date,
      slotX,
      slotWidth: slot,
      x: slotX + (slot - barWidth) / 2,
      width: barWidth,
      leadHeight: (Number(day.leadTokens) / scale.max) * plotHeight,
      subagentHeight: (Number(day.subagentTokens) / scale.max) * plotHeight,
      total: Number(day.totalTokens),
      isToday: index === lastIndex,
    };
  });
  const ticks: UsageChartTick[] = scale.ticks.map((value) => ({
    value,
    y: baseline - (value / scale.max) * plotHeight,
  }));
  return {
    width: chart.width,
    height: chart.height,
    plotWidth,
    plotHeight,
    baseline,
    paddingTop: chart.paddingTop,
    paddingLeft: chart.paddingLeft,
    paddingRight: chart.paddingRight,
    maxValue: scale.max,
    bars,
    ticks,
    dates: days.map((day) => day.date),
  };
}
