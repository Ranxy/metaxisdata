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

  it("shows a hovered day's exact numbers, including its wakes", async () => {
    const wrapper = mountChart({ todayLabel: "Today" });
    const slots = wrapper.findAll("rect.usage-hover-slot");
    expect(slots).toHaveLength(DAYS.length);

    await slots[1]?.trigger("mouseenter");
    const tooltip = wrapper.find(".usage-tooltip");
    expect(tooltip.exists()).toBe(true);
    expect(tooltip.text()).toContain("2026-11-28");
    expect(tooltip.text()).toContain("Total");
    expect(tooltip.text()).toContain("Wakes");
    expect(tooltip.text()).toContain("4");
    // The idle day still answers a hover: its tokens are genuinely zero.
    expect(tooltip.text()).toContain("0");

    await slots[2]?.trigger("mouseenter");
    expect(wrapper.find(".usage-tooltip").text()).toContain("2026-11-29");
    expect(wrapper.find(".usage-tooltip").text()).toContain("600");
    expect(wrapper.find(".usage-tooltip").text()).toContain("Today");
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

  it("drops the tooltip when the window's days are replaced", async () => {
    const wrapper = mountChart();
    await wrapper.findAll("rect.usage-hover-slot")[2]?.trigger("mouseenter");
    expect(wrapper.find(".usage-tooltip").exists()).toBe(true);

    await wrapper.setProps({ days: [day("2026-11-20", 10, 10)] });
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
