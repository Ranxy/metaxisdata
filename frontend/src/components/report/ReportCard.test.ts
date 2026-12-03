import { create } from "@bufbuild/protobuf";
import { mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it } from "vitest";
import { i18n } from "@/locales";
import {
  ReportFormatSchema,
  ReportSchema,
  ReportSource,
  ReportViewer,
} from "@/types/proto-es/v1/report_service_pb";
import ReportCard from "./ReportCard.vue";

function report(deleted: boolean) {
  return create(ReportSchema, {
    name: "workspaces/ws/reports/r1",
    title: "Weekly quality",
    format: create(ReportFormatSchema, {
      contentType: "text/markdown",
      viewer: ReportViewer.MARKDOWN,
    }),
    source: ReportSource.AGENT,
    sizeBytes: 2048n,
    deleted,
  });
}

beforeEach(() => {
  i18n.global.locale.value = "en-US";
});

describe("ReportCard", () => {
  it("opens a live report", async () => {
    const wrapper = mount(ReportCard, {
      props: { report: report(false) },
      global: { plugins: [i18n] },
    });
    expect(wrapper.find("button").exists()).toBe(true);
    await wrapper.get("button").trigger("click");
    expect(wrapper.emitted("open")).toHaveLength(1);
  });

  it("renders a deleted report as a non-clickable tombstone", () => {
    const wrapper = mount(ReportCard, {
      props: { report: report(true) },
      global: { plugins: [i18n] },
    });
    expect(wrapper.find("button").exists()).toBe(false);
    expect(wrapper.text()).toContain("This report was deleted.");
    expect(wrapper.text()).toContain("Weekly quality");
    expect(wrapper.emitted("open")).toBeUndefined();
  });
});
