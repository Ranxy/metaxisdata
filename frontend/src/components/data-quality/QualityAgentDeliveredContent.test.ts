import { create } from "@bufbuild/protobuf";
import { mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it } from "vitest";
import { defineComponent, h } from "vue";
import { i18n } from "@/locales";
import { QualityAgentFileSchema } from "@/types/proto-es/v1/data_quality_service_pb";
import {
  ReportFormatSchema,
  ReportSchema,
  ReportSource,
  ReportViewer,
} from "@/types/proto-es/v1/report_service_pb";
import QualityAgentDeliveredContent from "./QualityAgentDeliveredContent.vue";

function report() {
  return create(ReportSchema, {
    name: "workspaces/ws/reports/r1",
    title: "Weekly quality",
    format: create(ReportFormatSchema, {
      contentType: "text/markdown",
      viewer: ReportViewer.MARKDOWN,
    }),
    source: ReportSource.AGENT,
    sizeBytes: 2048n,
  });
}

function attachment() {
  return create(QualityAgentFileSchema, {
    name: "workspaces/ws/qualityAgentFiles/f1",
    displayName: "open-issues.csv",
    contentType: "text/csv",
    sizeBytes: 12800n,
  });
}

/** Mount the fragment under a host so its rendered roots have an order to read. */
function mountContent(
  reports: ReturnType<typeof report>[],
  attachments: ReturnType<typeof attachment>[]
) {
  const Host = defineComponent({
    setup() {
      return () =>
        h("div", [h(QualityAgentDeliveredContent, { reports, attachments })]);
    },
  });
  const wrapper = mount(Host, { global: { plugins: [i18n] } });
  return { wrapper, host: wrapper.get("div") };
}

beforeEach(() => {
  i18n.global.locale.value = "en-US";
});

describe("QualityAgentDeliveredContent", () => {
  it("renders the report card before the files and forwards the open event", async () => {
    const { wrapper, host } = mountContent([report()], [attachment()]);

    // The card is the primary delivery: its root comes first, and a future
    // reorder is a contract change, not a styling tweak.
    expect(
      Array.from(host.element.children).map((child) => child.tagName)
    ).toEqual(["BUTTON", "DIV"]);
    expect(host.text()).toContain("Weekly quality");
    expect(host.text()).toContain("open-issues.csv");

    await wrapper
      .get("button[aria-label='Open report Weekly quality']")
      .trigger("click");
    const open = wrapper
      .findComponent(QualityAgentDeliveredContent)
      .emitted("open");
    expect(open).toHaveLength(1);
    expect((open?.[0]?.[0] as { name: string }).name).toBe(
      "workspaces/ws/reports/r1"
    );
  });

  it("renders nothing when the row delivers neither reports nor files", () => {
    const { host } = mountContent([], []);
    expect(host.element.children).toHaveLength(0);
    expect(host.text()).toBe("");
  });
});
