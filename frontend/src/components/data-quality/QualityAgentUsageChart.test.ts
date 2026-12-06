import { create } from "@bufbuild/protobuf";
import { mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it } from "vitest";
import { i18n } from "@/locales";
import {
  type QualityAgentUsageDay,
  QualityAgentUsageDaySchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { trendDateLabels } from "@/utils/dataQualityOverview";
import { buildUsageChartGeometry } from "@/utils/qualityAgentUsage";
import QualityAgentUsageChart from "./QualityAgentUsageChart.vue";

/** One daily bucket with the split the server reports: total = lead + subagent. */
function day(
  date: string,
  lead = 0,
  subagent = 0,
  wakes = 0
): QualityAgentUsageDay {
  return create(QualityAgentUsageDaySchema, {
    date,
    leadTokens: BigInt(lead),
    subagentTokens: BigInt(subagent),
    totalTokens: BigInt(lead + subagent),
    wakes,
  });
}

const DAYS = [
  day("2026-11-27", 100, 200),
  day("2026-11-28", 0, 0, 4),
  day("2026-11-29", 500, 100),
];

/** The component draws at its fallback width until a container is measured. */
const FALLBACK_WIDTH = 720;

function mountChart(props: Record<string, unknown> = {}) {
  return mount(QualityAgentUsageChart, {
    props: { days: DAYS, ...props },
    global: { plugins: [i18n] },
  });
}

describe("QualityAgentUsageChart", () => {
  beforeEach(() => {
    i18n.global.locale.value = "en-US";
  });

  it("draws one bar per day at the computed geometry", () => {
    const wrapper = mountChart();
    const geometry = buildUsageChartGeometry(DAYS, { width: FALLBACK_WIDTH });
    const bars = wrapper.findAll("g.usage-bar");
    expect(bars).toHaveLength(DAYS.length);

    for (const [index, bar] of geometry.bars.entries()) {
      const rects = bars[index].findAll("rect");
      // Lead and subagent are two segments of the same day's stack.
      expect(rects).toHaveLength(2);
      const lead = rects[0];
      expect(Number(lead.attributes("x"))).toBeCloseTo(bar.x);
      expect(Number(lead.attributes("y"))).toBeCloseTo(
        geometry.baseline - bar.leadHeight
      );
      expect(Number(lead.attributes("height"))).toBeCloseTo(bar.leadHeight);
      const subagent = rects[1];
      expect(Number(subagent.attributes("width"))).toBeCloseTo(bar.width);
      expect(Number(subagent.attributes("y"))).toBeCloseTo(
        geometry.baseline - bar.leadHeight - bar.subagentHeight
      );
    }
  });

  it("stacks the subagent segment directly on the lead segment", () => {
    const wrapper = mountChart();
    const rects = wrapper.findAll("g.usage-bar")[0].findAll("rect");
    const lead = rects[0];
    const subagent = rects[1];
    const leadTop = Number(lead.attributes("y"));
    const subagentBottom =
      Number(subagent.attributes("y")) + Number(subagent.attributes("height"));
    expect(subagentBottom).toBeCloseTo(leadTop);
  });

  it("keeps a day that spent nothing in the axis", () => {
    const wrapper = mountChart();
    const idle = wrapper.findAll("g.usage-bar")[1];
    expect(idle.findAll("rect")).toHaveLength(2);
    expect(Number(idle.find("rect").attributes("height"))).toBe(0);
  });

  it("marks the last bar as today only when a label is given", () => {
    const plain = mountChart();
    expect(plain.findAll("g.usage-bar.is-today")).toHaveLength(1);
    expect(plain.find(".usage-today-label").exists()).toBe(false);

    const labelled = mountChart({ todayLabel: "Today" });
    const today = labelled.find("g.usage-bar.is-today");
    expect(today.exists()).toBe(true);
    expect(today.find(".usage-today-label").text()).toBe("Today");
    // The marker also draws a rule through the today slot.
    expect(today.find("line").exists()).toBe(true);
  });

  it("renders the caller's aria label on the drawing", () => {
    const wrapper = mountChart({ ariaLabel: "Token usage · last 30 days" });
    const svg = wrapper.find("svg");
    expect(svg.attributes("role")).toBe("img");
    expect(svg.attributes("aria-label")).toBe("Token usage · last 30 days");
    expect(svg.find("title").text()).toBe("Token usage · last 30 days");
  });

  it("labels the axis with grid ticks and short dates", () => {
    const wrapper = mountChart();
    const geometry = buildUsageChartGeometry(DAYS, { width: FALLBACK_WIDTH });
    expect(wrapper.findAll("text.usage-tick")).toHaveLength(
      geometry.ticks.length
    );
    const labels = wrapper.findAll("text.usage-date-label");
    expect(labels).toHaveLength(trendDateLabels(geometry.dates, 3).length);
    expect(labels.map((label) => label.text())).toEqual([
      "11/27",
      "11/28",
      "11/29",
    ]);
  });

  /** The row for one number in the hover panel, matched by its label. */
  function tooltipRow(wrapper: ReturnType<typeof mountChart>, label: string) {
    return wrapper
      .find(".usage-tooltip")
      .findAll("dl > div")
      .find((row) => row.find("dt").text() === label);
  }

  function tooltipStyle(wrapper: ReturnType<typeof mountChart>) {
    return (wrapper.find(".usage-tooltip").element as HTMLElement).style;
  }

  it("shows a hovered day's exact numbers against their labels", async () => {
    const wrapper = mountChart({ todayLabel: "Today" });
    const slots = wrapper.findAll("rect.usage-hover-slot");
    expect(slots).toHaveLength(DAYS.length);

    await slots[1]?.trigger("mouseenter");
    expect(wrapper.find(".usage-tooltip").text()).toContain("2026-11-28");
    // The idle day still answers a hover: every token row is genuinely zero.
    expect(tooltipRow(wrapper, "Total")?.find("dd").text()).toBe("0");
    expect(tooltipRow(wrapper, "Lead tokens")?.find("dd").text()).toBe("0");
    expect(tooltipRow(wrapper, "Subagent tokens")?.find("dd").text()).toBe("0");
    expect(wrapper.find(".usage-tooltip").text()).toMatch(/Wakes\s+4/);
    expect(wrapper.find(".usage-tooltip").text()).toMatch(
      /Active sessions\s+0/
    );

    await slots[2]?.trigger("mouseenter");
    const tooltip = wrapper.find(".usage-tooltip");
    expect(tooltip.text()).toContain("2026-11-29");
    expect(tooltip.text()).toContain("Today");
    // Row-level, so swapping the lead and subagent rows cannot pass.
    expect(tooltipRow(wrapper, "Total")?.find("dd").text()).toBe("600");
    expect(tooltipRow(wrapper, "Lead tokens")?.find("dd").text()).toBe("500");
    expect(tooltipRow(wrapper, "Subagent tokens")?.find("dd").text()).toBe(
      "100"
    );
    // Wakes and active sessions share the footer row; their values must stay paired.
    expect(tooltip.text()).toMatch(/Wakes\s+0/);
    expect(tooltip.text()).toMatch(/Active sessions\s+0/);
    // The hovered slot is shaded behind the bars.
    const highlight = wrapper.find("rect.usage-hover-column");
    expect(highlight.exists()).toBe(true);
    expect(Number(highlight.attributes("x"))).toBeCloseTo(
      buildUsageChartGeometry(DAYS, { width: FALLBACK_WIDTH }).bars[2].slotX
    );

    await wrapper.find("svg").trigger("mouseleave");
    expect(wrapper.find(".usage-tooltip").exists()).toBe(false);
    expect(wrapper.find("rect.usage-hover-column").exists()).toBe(false);
  });

  it("clears the panel when the pointer leaves a column for the date axis", async () => {
    const wrapper = mountChart();
    const slot = wrapper.findAll("rect.usage-hover-slot")[1];
    await slot?.trigger("mouseenter");
    expect(wrapper.find(".usage-tooltip").exists()).toBe(true);
    // The SVG's own mouseleave only fires outside the drawing; a reader moving
    // down onto the axis strip leaves the slot, not the SVG.
    await slot?.trigger("mouseleave");
    expect(wrapper.find(".usage-tooltip").exists()).toBe(false);
  });

  it("keeps the pointer surface after the bars so painted segments cannot swallow it", () => {
    const wrapper = mountChart();
    const all = wrapper.findAll("rect");
    const indexesWithClass = (name: string, prefix = false) =>
      all
        .map((rect, index) =>
          rect
            .classes()
            .some((className) =>
              prefix ? className.startsWith(name) : className === name
            )
            ? index
            : -1
        )
        .filter((index) => index >= 0);
    const barIndexes = indexesWithClass("usage-bar-", true);
    const slotIndexes = indexesWithClass("usage-hover-slot");
    expect(barIndexes).toHaveLength(DAYS.length * 2);
    expect(slotIndexes).toHaveLength(DAYS.length);
    expect(Math.max(...barIndexes)).toBeLessThan(Math.min(...slotIndexes));
  });

  it("places the panel above a short bar", async () => {
    const wrapper = mountChart();
    const geometry = buildUsageChartGeometry(DAYS, { width: FALLBACK_WIDTH });
    // The idle day's stack top is the baseline, so the panel fits above it.
    await wrapper.findAll("rect.usage-hover-slot")[1]?.trigger("mouseenter");
    const style = tooltipStyle(wrapper);
    expect(Number.parseFloat(style.left)).toBeCloseTo(
      geometry.bars[1].slotX + geometry.bars[1].slotWidth / 2
    );
    expect(Number.parseFloat(style.top)).toBeCloseTo(geometry.baseline - 10);
    expect(style.transform).toBe("translate(-50%, -100%)");
  });

  it("places the panel beside a bar it cannot sit above", async () => {
    const wrapper = mountChart();
    const geometry = buildUsageChartGeometry(DAYS, { width: FALLBACK_WIDTH });
    // The tallest bar has no room above it; the panel must not cover it.
    await wrapper.findAll("rect.usage-hover-slot")[2]?.trigger("mouseenter");
    const style = tooltipStyle(wrapper);
    expect(Number.parseFloat(style.left)).toBeCloseTo(
      geometry.bars[2].slotX - 8
    );
    expect(style.transform).toBe("translateX(-100%)");
    expect(Number.parseFloat(style.top)).toBe(0);
  });

  it("draws a baseline mark for a day that recorded a zero spend", () => {
    const wrapper = mountChart();
    const stubs = wrapper.findAll("rect.usage-zero-stub");
    expect(stubs).toHaveLength(1);
    const geometry = buildUsageChartGeometry(DAYS, { width: FALLBACK_WIDTH });
    expect(Number(stubs[0].attributes("y"))).toBeCloseTo(geometry.baseline - 2);
    expect(Number(stubs[0].attributes("width"))).toBeCloseTo(
      geometry.bars[1].width
    );
  });

  it("drops the tooltip when the window's days are replaced", async () => {
    const wrapper = mountChart();
    await wrapper.findAll("rect.usage-hover-slot")[2]?.trigger("mouseenter");
    expect(wrapper.find(".usage-tooltip").exists()).toBe(true);

    // Same length and a still-valid index 2: without the watcher the panel would
    // silently describe the new window's third day.
    await wrapper.setProps({
      days: [
        day("2026-11-20", 10, 10),
        day("2026-11-21", 20, 20),
        day("2026-11-22", 30, 30),
      ],
    });
    expect(wrapper.find(".usage-tooltip").exists()).toBe(false);
  });

  it("shows an empty state rather than an empty axis", () => {
    const wrapper = mountChart({ days: [] });
    expect(wrapper.find("svg").exists()).toBe(false);
    expect(wrapper.find("p").text()).toBe("—");
  });

  it("keeps the axis labels compact so a large daily spend cannot clip the gutter", () => {
    const wrapper = mountChart({
      days: [day("2026-11-29", 120_000_000, 80_000_000)],
    });
    const ticks = wrapper.findAll("text.usage-tick").map((tick) => tick.text());
    expect(ticks).toContain("200M");
    // A full grouped integer would overflow the 44px gutter at 11px.
    expect(ticks.every((label) => !label.includes(","))).toBe(true);
  });

  it("points a screen reader at the table that carries the same numbers", () => {
    const wrapper = mountChart({ describedBy: "usage-daily-table" });
    expect(wrapper.find("svg").attributes("aria-describedby")).toBe(
      "usage-daily-table"
    );
  });
});
