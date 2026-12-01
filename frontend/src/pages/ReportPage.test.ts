import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import {
  ReportFormatSchema,
  ReportSchema,
  ReportSource,
  ReportViewer,
} from "@/types/proto-es/v1/report_service_pb";
import ReportPage from "./ReportPage.vue";

const mocks = vi.hoisted(() => ({
  getReport: vi.fn(),
  getReportContent: vi.fn(),
  listReportShareCandidates: vi.fn(),
}));

vi.mock("@/api/report", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/report")>()),
  getReport: mocks.getReport,
  getReportContent: mocks.getReportContent,
  listReportShareCandidates: mocks.listReportShareCandidates,
}));

const downloadMocks = vi.hoisted(() => ({ downloadBlob: vi.fn() }));

vi.mock("@/utils/download", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils/download")>()),
  downloadBlob: downloadMocks.downloadBlob,
}));

// The lazy markdown chunk is not part of this page's contract; the panel itself
// is covered by its own bundle-shape test.
vi.mock("@/components/common/AsyncMarkdown", () => ({
  AsyncMarkdown: {
    props: ["content"],
    template: '<div class="markdown">{{ content }}</div>',
  },
  preloadMarkdown: () => Promise.resolve(),
}));

const Dummy = { template: "<div />" };
const START = new Date("2026-11-07T10:00:00Z");

function report(viewer: ReportViewer, viewerPermissions: string[] = ["read"]) {
  return create(ReportSchema, {
    name: "workspaces/ws/reports/r1",
    title: "Weekly quality",
    format: create(ReportFormatSchema, {
      contentType: viewer === ReportViewer.HTML ? "text/html" : "text/markdown",
      viewer,
    }),
    sizeBytes: 2048n,
    sha256: "abc",
    source: ReportSource.SYSTEM,
    ownerDisplayName: "Ada",
    viewerPermissions,
    createTime: timestampFromDate(START),
  });
}

async function mountPage() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", name: "Home", component: Dummy },
      { path: "/reports", name: "Reports", component: Dummy },
      {
        path: "/reports/:workspace/:reportId",
        name: "Report",
        component: Dummy,
      },
    ],
  });
  await router.push("/reports/ws/r1");
  await router.isReady();
  const wrapper = mount(ReportPage, {
    global: { plugins: [router, i18n] },
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  vi.clearAllMocks();
  document.body.innerHTML = "";
  i18n.global.locale.value = "en-US";
  mocks.listReportShareCandidates.mockResolvedValue([]);
  mocks.getReportContent.mockResolvedValue({
    bytes: new TextEncoder().encode("# Weekly quality\n\nAll good."),
    contentType: "text/markdown",
    sha256: "abc",
  });
});

describe("ReportPage", () => {
  it("renders a markdown report and its header metadata", async () => {
    mocks.getReport.mockResolvedValue(report(ReportViewer.MARKDOWN));
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("Weekly quality");
    expect(wrapper.text()).toContain("System");
    expect(wrapper.text()).toContain("Owner: Ada");
    expect(wrapper.find(".markdown").text()).toContain("All good.");
    wrapper.unmount();
  });

  it("renders an HTML report in a sandboxed srcdoc iframe", async () => {
    mocks.getReport.mockResolvedValue(report(ReportViewer.HTML));
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "<!doctype html><html><body><h1>All good.</h1></body></html>"
      ),
      contentType: "text/html",
      sha256: "abc",
    });
    const wrapper = await mountPage();

    const frame = wrapper.get("iframe");
    expect(frame.attributes("sandbox")).toBe("allow-scripts");
    expect(frame.attributes("referrerpolicy")).toBe("no-referrer");
    expect(frame.attributes("title")).toBe("Weekly quality");
    const srcdoc = frame.attributes("srcdoc") ?? "";
    expect(srcdoc).toContain("<h1>All good.</h1>");
    expect(srcdoc).toContain('data-mode="readonly"');
    expect(srcdoc).toContain("report-bridge.js");
    expect(mocks.getReportContent).toHaveBeenCalledWith(
      "workspaces/ws/reports/r1",
      expect.any(AbortSignal)
    );

    const download = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Download");
    await download?.trigger("click");
    await flushPromises();

    expect(downloadMocks.downloadBlob).toHaveBeenCalledTimes(1);
    const [blob, fileName] = downloadMocks.downloadBlob.mock.calls[0];
    expect(blob).toBeInstanceOf(Blob);
    expect(fileName).toBe("Weekly-quality.html");
    wrapper.unmount();
  });

  it("offers the download for a viewer this build cannot render", async () => {
    mocks.getReport.mockResolvedValue(report(ReportViewer.DOWNLOAD));
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("Preview is not available yet");
    expect(wrapper.find("iframe").exists()).toBe(false);
    expect(mocks.getReportContent).not.toHaveBeenCalled();

    const download = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Download");
    await download?.trigger("click");
    await flushPromises();

    expect(mocks.getReportContent).toHaveBeenCalledWith(
      "workspaces/ws/reports/r1"
    );
    expect(downloadMocks.downloadBlob).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });

  it("says the report does not exist instead of rendering a broken page", async () => {
    mocks.getReport.mockRejectedValue(
      new ConnectError("not found", Code.NotFound)
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("Report not found");
    expect(wrapper.text()).toContain(
      "The report was deleted or never existed."
    );
    wrapper.unmount();
  });

  it("offers sharing to the owner and hides it from a shared reader", async () => {
    mocks.getReport.mockResolvedValue(report(ReportViewer.MARKDOWN));
    const reader = await mountPage();
    expect(
      reader
        .findAll("button")
        .some((button) => button.text().trim() === "Share")
    ).toBe(false);
    reader.unmount();

    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment", "manage"])
    );
    const owner = await mountPage();
    const share = owner
      .findAll("button")
      .find((button) => button.text().trim() === "Share");
    expect(share).toBeDefined();

    await share?.trigger("click");
    await flushPromises();

    expect(document.body.textContent).toContain("Share report");
    expect(mocks.listReportShareCandidates).toHaveBeenCalled();
    owner.unmount();
  });
});
