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
      @mouseleave="hoveredIndex = null"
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

      <!-- The hovered day's slot, shaded so the tooltip and the column read as
           one thing. It sits under the bars, which stay crisp on top of it. -->
      <rect
        v-if="hoveredBar"
        class="usage-hover-column"
        :x="hoveredBar.slotX"
        :y="geometry.paddingTop"
        :width="hoveredBar.slotWidth"
        :height="geometry.plotHeight"
        style="fill: hsl(var(--foreground) / 0.05)"
        aria-hidden="true"
      />

      <!-- A day that recorded no spend keeps a mark on the baseline: an empty
           slot and a missing day would otherwise look the same. -->
      <rect
        v-for="bar in zeroBars"
        :key="`zero-${bar.date}`"
        class="usage-zero-stub"
        :x="bar.x"
        :y="geometry.baseline - 2"
        :width="bar.width"
        :height="2"
        rx="1"
        style="fill: hsl(var(--muted-foreground) / 0.3)"
        aria-hidden="true"
      />

      <!-- One column per day: lead tokens at the bottom, subagent tokens above
           it. A day with no spend keeps its slot as two zero-height bars. -->
      <g
        v-for="bar in geometry.bars"
        :key="bar.date"
        class="usage-bar"
        :class="{ 'is-today': bar.isToday }"
      >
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

      <!-- The pointer's surface: one transparent column per day, on top of
           everything, so even a day that spent nothing answers a hover. -->
      <rect
        v-for="(bar, index) in geometry.bars"
        :key="`slot-${bar.date}`"
        class="usage-hover-slot"
        :x="bar.slotX"
        :y="geometry.paddingTop"
        :width="bar.slotWidth"
        :height="geometry.plotHeight"
        fill="transparent"
        pointer-events="all"
        aria-hidden="true"
        @mouseenter="hoveredIndex = index"
        @mouseleave="clearHover(index)"
      />
    </svg>

    <!-- The exact numbers behind the hovered column. Pointer-events-none: the
         reader keeps moving along the SVG, and the panel must not steal that.
         The date stays ISO, matching the daily table these values are read
         against. -->
    <div
      v-if="hoveredBar && hoveredDay"
      ref="tooltipElement"
      class="usage-tooltip pointer-events-none absolute z-10 w-52 rounded-lg border border-border/70 bg-popover px-3 py-1.5 text-xs text-popover-foreground shadow-e3"
      :style="tooltipStyle"
      aria-hidden="true"
    >
      <div class="flex items-baseline justify-between gap-2">
        <span class="font-medium tabular-nums">{{ hoveredBar.date }}</span>
        <span
          v-if="hoveredBar.isToday"
          class="text-[10px] font-medium text-primary"
        >
          {{ t("qualityAgent.usageToday") }}
        </span>
      </div>
      <dl class="mt-1 space-y-1">
        <div class="flex items-baseline justify-between gap-2">
          <dt class="text-muted-foreground">
            {{ t("qualityAgent.usageTotalTokens") }}
          </dt>
          <dd class="font-medium tabular-nums whitespace-nowrap">
            {{ formatTokenCount(hoveredDay.totalTokens, activeLocale) }}
          </dd>
        </div>
        <div class="flex items-baseline justify-between gap-2">
          <dt class="inline-flex items-center gap-1.5 text-muted-foreground">
            <span
              class="h-2 w-2 shrink-0 rounded-full bg-primary"
              aria-hidden="true"
            />
            {{ t("qualityAgent.usageLeadTokens") }}
          </dt>
          <dd class="tabular-nums whitespace-nowrap">
            {{ formatTokenCount(hoveredDay.leadTokens, activeLocale) }}
          </dd>
        </div>
        <div class="flex items-baseline justify-between gap-2">
          <dt class="inline-flex items-center gap-1.5 text-muted-foreground">
            <span
              class="h-2 w-2 shrink-0 rounded-full bg-info"
              aria-hidden="true"
            />
            {{ t("qualityAgent.usageSubagentTokens") }}
          </dt>
          <dd class="tabular-nums whitespace-nowrap">
            {{ formatTokenCount(hoveredDay.subagentTokens, activeLocale) }}
          </dd>
        </div>
        <div
          class="flex items-baseline justify-between gap-3 border-t border-border/60 pt-1 text-muted-foreground"
        >
          <span>
            {{ t("qualityAgent.sessionWakes") }}
            <span class="tabular-nums whitespace-nowrap text-foreground">{{
              formatNumber(hoveredDay.wakes)
            }}</span>
          </span>
          <span>
            {{ t("qualityAgent.usageActiveSessions") }}
            <span class="tabular-nums whitespace-nowrap text-foreground">{{
              formatNumber(hoveredDay.activeSessions)
            }}</span>
          </span>
        </div>
      </dl>
    </div>
  </div>
</template>

<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  watch,
} from "vue";
import { useI18n } from "vue-i18n";
import type { QualityAgentUsageDay } from "@/types/proto-es/v1/data_quality_service_pb";
import {
  formatAxisCount,
  formatTrendAxisDate,
  trendDateLabels,
} from "@/utils/dataQualityOverview";
import { formatNumber } from "@/utils/format";
import {
  buildUsageChartGeometry,
  formatTokenCount,
  USAGE_TOOLTIP_FALLBACK_HEIGHT,
  USAGE_TOOLTIP_WIDTH,
  type UsageTooltipSize,
  usageTooltipPlacement,
} from "@/utils/qualityAgentUsage";

/**
 * An agent's daily token spend as a stacked bar chart, drawn inline: this app
 * has no charting library, and a 7/30/90-day lead/subagent stack is a pair of
 * rects per day. The geometry lives in `utils/qualityAgentUsage.ts` where it is
 * unit-tested; this component only maps it into SVG.
 *
 * The SVG is drawn at the container's measured width and a fixed height, and is
 * never scaled: a stretched viewBox distorts the axis glyphs as much as the
 * bars. The caller passes the chart's aria label and, if it wants one, the
 * marker for the last (today) bar. Hovering a column shows that day's exact
 * numbers in a panel (the native SVG `<title>` was too slow to appear to stand
 * in as the only readout), and the page's daily table carries the same values
 * for a screen reader.
 */

const props = defineProps<{
  days: QualityAgentUsageDay[];
  /** Marker/label for the last bar, which is today; omit for none. */
  todayLabel?: string;
  ariaLabel?: string;
  /** Id of the visible table that carries the same numbers for a screen reader. */
  describedBy?: string;
  /** Application locale for the axis and tooltip numbers; defaults to the catalog's. */
  locale?: string;
}>();

const { t, locale: i18nLocale } = useI18n();

/** Keep the drawing's numbers in the application language, like the sibling chart. */
const activeLocale = computed(() => props.locale ?? i18nLocale.value);

/** Fallback width before the container has been measured. */
const FALLBACK_WIDTH = 720;
/** How many date labels the axis may print, as on the overview chart. */
const MAX_DATE_LABELS = 3;

const container = ref<HTMLElement | null>(null);
const tooltipElement = ref<HTMLElement | null>(null);
const chartWidth = ref(FALLBACK_WIDTH);
const hoveredIndex = ref<number | null>(null);
/** The panel's own size once painted; the constants are the first-frame guess. */
const tooltipSize = ref<UsageTooltipSize>({
  width: USAGE_TOOLTIP_WIDTH,
  height: 0,
});
let observer: ResizeObserver | undefined;

const geometry = computed(() =>
  buildUsageChartGeometry(props.days, { width: chartWidth.value })
);

const chartLabel = computed(() => props.ariaLabel ?? "");

const hoveredBar = computed(() =>
  hoveredIndex.value === null
    ? undefined
    : geometry.value.bars[hoveredIndex.value]
);

const hoveredDay = computed(() =>
  hoveredIndex.value === null ? undefined : props.days[hoveredIndex.value]
);

/** Days with a recorded zero spend; they keep a baseline mark instead of a bar. */
const zeroBars = computed(() =>
  geometry.value.bars.filter((bar) => bar.total === 0 && !bar.isToday)
);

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

const tooltipStyle = computed(() => {
  const bar = hoveredBar.value;
  if (!bar) {
    return {};
  }
  const placement = usageTooltipPlacement(bar, geometry.value, {
    width: tooltipSize.value.width || USAGE_TOOLTIP_WIDTH,
    height: tooltipSize.value.height || USAGE_TOOLTIP_FALLBACK_HEIGHT,
  });
  return {
    left: `${placement.left}px`,
    top: `${placement.top}px`,
    transform: placement.transform,
  };
});

/** A slot's own leave clears the panel, so the x-axis strip cannot keep it. */
function clearHover(index: number) {
  if (hoveredIndex.value === index) {
    hoveredIndex.value = null;
  }
}

function measure() {
  const width = container.value?.clientWidth ?? 0;
  if (width > 0) {
    chartWidth.value = width;
  }
}

// A window switch replaces the bars; a stale index would point at another day.
watch(
  () => props.days,
  () => {
    hoveredIndex.value = null;
  }
);

// The panel's row count is fixed, but its line box is the browser's: measure it
// once painted so "does it fit above the bar" is answered by its real height.
watch(hoveredIndex, async () => {
  tooltipSize.value = { width: USAGE_TOOLTIP_WIDTH, height: 0 };
  if (hoveredIndex.value === null) {
    return;
  }
  await nextTick();
  const element = tooltipElement.value;
  if (element) {
    tooltipSize.value = {
      width: element.offsetWidth || USAGE_TOOLTIP_WIDTH,
      height: element.offsetHeight || 0,
    };
  }
});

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
