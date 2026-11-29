<template>
  <div
    ref="container"
    class="relative"
  >
    <p
      v-if="days.length === 0"
      class="text-sm text-muted-foreground"
    >
      —
    </p>

    <svg
      v-else
      :viewBox="`0 0 ${geometry.width} ${geometry.height}`"
      :height="geometry.height"
      class="block w-full"
      role="img"
      :aria-label="chartLabel"
      :aria-describedby="describedBy"
    >
      <title>{{ chartLabel }}</title>

      <!-- Horizontal grid and the token labels in the gutter. The zero row is
           the baseline, drawn once below the bars. -->
      <g
        v-for="tick in geometry.ticks"
        :key="`tick-${tick.value}`"
      >
        <line
          v-if="tick.value !== 0"
          :x1="geometry.paddingLeft"
          :x2="geometry.width - geometry.paddingRight"
          :y1="tick.y"
          :y2="tick.y"
          stroke-width="1"
          style="stroke: hsl(var(--border)); stroke-opacity: 0.7; stroke-dasharray: 3 4"
        />
        <text
          class="usage-tick text-[11px]"
          :x="geometry.paddingLeft - 10"
          :y="tick.y + 4"
          style="fill: hsl(var(--muted-foreground)); font-variant-numeric: tabular-nums"
          text-anchor="end"
        >
          {{ formatAxisCount(tick.value, activeLocale) }}
        </text>
      </g>

      <!-- One column per day: lead tokens at the bottom, subagent tokens above
           it. A day with no spend keeps its slot as two zero-height bars. -->
      <g
        v-for="(bar, index) in geometry.bars"
        :key="bar.date"
        class="usage-bar"
        :class="{ 'is-today': bar.isToday }"
      >
        <title>{{ barTitle(bar, index) }}</title>
        <template v-if="bar.isToday && todayLabel">
          <line
            :x1="bar.x + bar.width / 2"
            :x2="bar.x + bar.width / 2"
            :y1="geometry.paddingTop"
            :y2="geometry.baseline"
            stroke-width="1"
            style="stroke: hsl(var(--primary) / 0.35); stroke-dasharray: 3 3"
            aria-hidden="true"
          />
          <circle
            :cx="bar.x + bar.width / 2"
            :cy="geometry.baseline"
            r="2.5"
            style="fill: hsl(var(--primary))"
            aria-hidden="true"
          />
          <text
            class="usage-today-label text-[10px]"
            :x="geometry.width - geometry.paddingRight"
            :y="geometry.paddingTop - 5"
            style="fill: hsl(var(--primary)); font-weight: 500"
            text-anchor="end"
          >
            {{ todayLabel }}
          </text>
        </template>
        <rect
          class="usage-bar-lead"
          :x="bar.x"
          :y="geometry.baseline - bar.leadHeight"
          :width="bar.width"
          :height="bar.leadHeight"
          style="fill: hsl(var(--primary))"
        />
        <rect
          class="usage-bar-subagent"
          :x="bar.x"
          :y="geometry.baseline - bar.leadHeight - bar.subagentHeight"
          :width="bar.width"
          :height="bar.subagentHeight"
          style="fill: hsl(var(--info))"
        />
      </g>

      <!-- Baseline and the date labels under it. -->
      <line
        :x1="geometry.paddingLeft"
        :x2="geometry.width - geometry.paddingRight"
        :y1="geometry.baseline"
        :y2="geometry.baseline"
        stroke-width="1"
        style="stroke: hsl(var(--border))"
      />
      <text
        v-for="label in dateLabels"
        :key="label.date"
        class="usage-date-label text-[11px]"
        :x="label.x"
        :y="geometry.height - 10"
        style="fill: hsl(var(--muted-foreground))"
        text-anchor="middle"
      >
        {{ formatTrendAxisDate(label.date, activeLocale) }}
      </text>
    </svg>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import type { QualityAgentUsageDay } from "@/types/proto-es/v1/data_quality_service_pb";
import {
  formatAxisCount,
  formatTrendAxisDate,
  trendDateLabels,
} from "@/utils/dataQualityOverview";
import {
  buildUsageChartGeometry,
  formatTokenCount,
  type UsageChartBar,
} from "@/utils/qualityAgentUsage";

/**
 * An agent's daily token spend as a stacked bar chart, drawn inline: this app
 * has no charting library, and a 7/30/90-day lead/subagent stack is a pair of
 * rects per day. The geometry lives in `utils/qualityAgentUsage.ts` where it is
 * unit-tested; this component only maps it into SVG.
 *
 * The SVG is drawn at the container's measured width and a fixed height, and is
 * never scaled: a stretched viewBox distorts the axis glyphs as much as the
 * bars. It carries no copy of its own — the caller passes the chart's aria label
 * and, if it wants one, the marker for the last (today) bar — so the component
 * needs no locale catalogs. Hovering a bar shows its exact numbers through the
 * native `<title>`, and the page's daily table carries the same values for a
 * screen reader.
 */

const props = defineProps<{
  days: QualityAgentUsageDay[];
  /** Marker/label for the last bar, which is today; omit for none. */
  todayLabel?: string;
  ariaLabel?: string;
  /** Id of the visible table that carries the same numbers for a screen reader. */
  describedBy?: string;
  /** Application locale for the axis and tooltip numbers; defaults to en-US. */
  locale?: string;
}>();

/** Keep the drawing's numbers in the application language, like the sibling chart. */
const activeLocale = computed(() => props.locale ?? "en-US");

/** Fallback width before the container has been measured. */
const FALLBACK_WIDTH = 720;
/** How many date labels the axis may print, as on the overview chart. */
const MAX_DATE_LABELS = 3;

const container = ref<HTMLElement | null>(null);
const chartWidth = ref(FALLBACK_WIDTH);
let observer: ResizeObserver | undefined;

const geometry = computed(() =>
  buildUsageChartGeometry(props.days, { width: chartWidth.value })
);

const chartLabel = computed(() => props.ariaLabel ?? "");

const dateLabels = computed(() => {
  const chart = geometry.value;
  return trendDateLabels(chart.dates, MAX_DATE_LABELS).map((date) => {
    const index = chart.dates.indexOf(date);
    const bar = chart.bars[index];
    return {
      date,
      x: (bar?.x ?? 0) + (bar?.width ?? 0) / 2,
    };
  });
});

/** The day's numbers only: the tooltip has no translated words to carry. */
function barTitle(bar: UsageChartBar, index: number): string {
  const day = props.days[index];
  return `${bar.date} · ${formatTokenCount(
    bar.total,
    activeLocale.value
  )} (${formatTokenCount(day.leadTokens, activeLocale.value)} / ${formatTokenCount(
    day.subagentTokens,
    activeLocale.value
  )})`;
}

function measure() {
  const width = container.value?.clientWidth ?? 0;
  if (width > 0) {
    chartWidth.value = width;
  }
}

onMounted(() => {
  measure();
  if (container.value && typeof ResizeObserver !== "undefined") {
    observer = new ResizeObserver(measure);
    observer.observe(container.value);
  }
  window.addEventListener("resize", measure);
});

onBeforeUnmount(() => {
  observer?.disconnect();
  window.removeEventListener("resize", measure);
});
</script>
