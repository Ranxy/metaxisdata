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
  return [...usage.daily].sort((a, b) => {
    if (a.date === b.date) {
      return 0;
    }
    return a.date < b.date ? 1 : -1;
  });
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
  /** y of the stack's top (the baseline for a day that spent nothing). */
  top: number;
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
    const leadHeight = (Number(day.leadTokens) / scale.max) * plotHeight;
    const subagentHeight =
      (Number(day.subagentTokens) / scale.max) * plotHeight;
    return {
      date: day.date,
      slotX,
      slotWidth: slot,
      x: slotX + (slot - barWidth) / 2,
      width: barWidth,
      leadHeight,
      subagentHeight,
      top: baseline - leadHeight - subagentHeight,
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

/** The tooltip's width before its own size is measured; keep in step with `w-52`. */
export const USAGE_TOOLTIP_WIDTH = 208;
/** The tooltip's height before its own size is measured: four rows of `text-xs`. */
export const USAGE_TOOLTIP_FALLBACK_HEIGHT = 112;
const TOOLTIP_EDGE = 8;
const TOOLTIP_GAP = 10;
/** Clearance that keeps the panel off the value axis' gutter. */
const TOOLTIP_AXIS_CLEARANCE = 4;

export interface UsageTooltipSize {
  width: number;
  height: number;
}

/** Where the hover panel goes, in the drawing's own pixel space. */
export interface UsageTooltipPlacement {
  left: number;
  top: number;
  /** The CSS transform that anchors the panel at `left`/`top`. */
  transform: string;
}

/**
 * Places the hover panel for one bar: above the stack when it fits, otherwise
 * beside the column so the panel never covers the bar it describes, and inside
 * the plot's horizontal band so it cannot hide the value axis. A drawing too
 * narrow to hold the panel pins it to the plot's top-left corner.
 *
 * This is pure so the placement cases are unit-tested with the rest of the
 * geometry; the component only maps the result to CSS.
 */
export function usageTooltipPlacement(
  bar: UsageChartBar,
  chart: UsageChartGeometry,
  size: UsageTooltipSize = {
    width: USAGE_TOOLTIP_WIDTH,
    height: USAGE_TOOLTIP_FALLBACK_HEIGHT,
  }
): UsageTooltipPlacement {
  const width = size.width > 0 ? size.width : USAGE_TOOLTIP_WIDTH;
  const height = size.height > 0 ? size.height : USAGE_TOOLTIP_FALLBACK_HEIGHT;
  const plotLeft = chart.paddingLeft;
  const plotRight = chart.width - chart.paddingRight;
  const plotWidth = Math.max(0, plotRight - plotLeft);
  const center = bar.slotX + bar.slotWidth / 2;

  if (plotWidth < width + 2 * TOOLTIP_AXIS_CLEARANCE) {
    // Clamping into a band narrower than the panel would invert the bounds.
    return {
      left: plotLeft + TOOLTIP_AXIS_CLEARANCE,
      top: 0,
      transform: "translateX(0)",
    };
  }
  // Keep the panel over the plot: an unclamped panel covers the tick labels the
  // reader compares the bar against.
  const clampedLeft = Math.min(
    Math.max(center, plotLeft + width / 2 + TOOLTIP_AXIS_CLEARANCE),
    plotRight - width / 2 - TOOLTIP_AXIS_CLEARANCE
  );
  const besideTop = Math.min(
    Math.max(bar.top - height / 2, 0),
    Math.max(0, chart.height - height)
  );

  if (bar.top - height - TOOLTIP_GAP >= 0) {
    return {
      left: clampedLeft,
      top: bar.top - TOOLTIP_GAP,
      transform: "translate(-50%, -100%)",
    };
  }
  const roomRight = plotRight - (bar.slotX + bar.slotWidth);
  if (roomRight >= width + TOOLTIP_EDGE) {
    return {
      left: bar.slotX + bar.slotWidth + TOOLTIP_EDGE,
      top: besideTop,
      transform: "translateX(0)",
    };
  }
  const roomLeft = bar.slotX - plotLeft;
  if (roomLeft >= width + TOOLTIP_EDGE) {
    return {
      left: bar.slotX - TOOLTIP_EDGE,
      top: besideTop,
      transform: "translateX(-100%)",
    };
  }
  return { left: clampedLeft, top: 0, transform: "translate(-50%, 0)" };
}
