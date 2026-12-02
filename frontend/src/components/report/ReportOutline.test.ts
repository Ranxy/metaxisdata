import { mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it } from "vitest";
import type { ReportOutlineItem } from "@/lib/reportMarkdown";
import { i18n } from "@/locales";
import ReportOutline from "./ReportOutline.vue";

const ITEMS: ReportOutlineItem[] = [
  { id: "md-1-overview", level: 2, label: "§ 1 Overview" },
  { id: "md-2-details", level: 3, label: "§ 2 Details" },
  { id: "md-3-findings", level: 2, label: "§ 3 Findings" },
];

beforeEach(() => {
  i18n.global.locale.value = "en-US";
});

describe("ReportOutline", () => {
  it("renders one labelled button per heading", () => {
    const wrapper = mount(ReportOutline, {
      props: { items: ITEMS },
      global: { plugins: [i18n] },
    });

    expect(wrapper.get("nav").attributes("aria-label")).toBe("Report outline");
    const labels = wrapper.findAll("button").map((button) => button.text());
    expect(labels).toEqual(["§ 1 Overview", "§ 2 Details", "§ 3 Findings"]);
    wrapper.unmount();
  });

  it("indents a heading by its level below the shallowest one", () => {
    const wrapper = mount(ReportOutline, {
      props: { items: ITEMS },
      global: { plugins: [i18n] },
    });

    const padding = wrapper
      .findAll("button")
      .map((button) => (button.element as HTMLElement).style.paddingLeft);
    expect(padding).toEqual(["0px", "12px", "0px"]);
    wrapper.unmount();
  });

  it("asks the host to locate the heading that was clicked", async () => {
    const wrapper = mount(ReportOutline, {
      props: { items: ITEMS },
      global: { plugins: [i18n] },
    });

    await wrapper.findAll("button")[1].trigger("click");
    expect(wrapper.emitted("select")).toEqual([["md-2-details"]]);
    wrapper.unmount();
  });

  it("hides itself when the report has no headings", () => {
    const wrapper = mount(ReportOutline, {
      props: { items: [] },
      global: { plugins: [i18n] },
    });

    expect(wrapper.find("nav").exists()).toBe(false);
    wrapper.unmount();
  });
});
