import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import {
  ReportFormatSchema,
  ReportViewer,
  SharedReportSchema,
} from "@/types/proto-es/v1/report_service_pb";
import PublicReportPage from "./PublicReportPage.vue";

const mocks = vi.hoisted(() => ({
  getSharedReport: vi.fn(),
  getSharedReportContent: vi.fn(),
}));

vi.mock("@/api/report", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/report")>()),
  getSharedReport: mocks.getSharedReport,
  getSharedReportContent: mocks.getSharedReportContent,
}));

// The lazy markdown chunk is not this page's contract.
vi.mock("@/components/common/AsyncMarkdown", () => ({
  AsyncMarkdown: {
    props: ["content"],
    template: '<div class="markdown">{{ content }}</div>',
  },
  preloadMarkdown: () => Promise.resolve(),
}));

const Dummy = { template: "<div />" };

function sharedReport(viewer: ReportViewer, commentsEnabled = true) {
  return create(SharedReportSchema, {
    title: "Weekly quality",
    format: create(ReportFormatSchema, {
      contentType: viewer === ReportViewer.HTML ? "text/html" : "text/markdown",
      viewer,
    }),
    sizeBytes: 2048n,
    ownerDisplayName: "Ada",
    commentsEnabled,
    createTime: timestampFromDate(new Date("2026-11-07T10:00:00Z")),
  });
}

async function mountPage(path = "/share/7fJt0Q-token") {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", name: "Home", component: Dummy },
      { path: "/login", name: "Login", component: Dummy },
      { path: "/reports", name: "Reports", component: Dummy },
      { path: "/share/:token", name: "SharedReport", component: Dummy },
    ],
  });
  await router.push(path);
  await router.isReady();
  const wrapper = mount(PublicReportPage, {
    global: { plugins: [i18n, router] },
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  vi.clearAllMocks();
  i18n.global.locale.value = "en-US";
});

describe("PublicReportPage", () => {
  it("renders a markdown link's report with a sign-in affordance and no comments", async () => {
    mocks.getSharedReport.mockResolvedValue(
      sharedReport(ReportViewer.MARKDOWN)
    );
    mocks.getSharedReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode("# Weekly quality\n\nAll good."),
      contentType: "text/markdown",
    });
    const wrapper = await mountPage();

    expect(wrapper.get("h1").text()).toBe("Weekly quality");
    expect(wrapper.text()).toContain("All good.");
    expect(wrapper.text()).toContain("Sign in to read it in your workspace");
    // The anonymous projection carries no report name: the workspace's reports
    // list is the destination, not this same read-only page.
    expect(wrapper.find('a[href="/reports"]').exists()).toBe(true);
    expect(mocks.getSharedReport).toHaveBeenCalledWith("7fJt0Q-token");
    expect(mocks.getSharedReportContent).toHaveBeenCalledWith("7fJt0Q-token");
    wrapper.unmount();
  });

  it("shows only the read-only notice when the report does not accept comments", async () => {
    mocks.getSharedReport.mockResolvedValue(
      sharedReport(ReportViewer.MARKDOWN, false)
    );
    mocks.getSharedReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode("# Weekly quality\n\nAll good."),
      contentType: "text/markdown",
    });
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      "This is a read-only copy shared by link."
    );
    // The sign-in offer promises commenting, so it is not made.
    expect(wrapper.text()).not.toContain(
      "Sign in to read it in your workspace"
    );
    expect(wrapper.find('a[href="/reports"]').exists()).toBe(false);
    wrapper.unmount();
  });

  it("hands an HTML report to the sandboxed viewer instead of rendering it", async () => {
    mocks.getSharedReport.mockResolvedValue(sharedReport(ReportViewer.HTML));
    mocks.getSharedReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode("<html><body>All good.</body></html>"),
      contentType: "text/html",
    });
    const wrapper = await mountPage();

    const frame = wrapper.get("iframe");
    expect(frame.attributes("sandbox")).toBe("allow-scripts");
    expect(frame.attributes("srcdoc")).toContain("All good.");
    // The public read is the anonymous content RPC, not the signed-in one.
    expect(mocks.getSharedReportContent).toHaveBeenCalledWith(
      "7fJt0Q-token",
      expect.any(AbortSignal)
    );
    wrapper.unmount();
  });

  it("says the link is unavailable instead of leaking whether it existed", async () => {
    mocks.getSharedReport.mockRejectedValue(
      new ConnectError("not found", Code.NotFound)
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("This link is not available");
    expect(wrapper.text()).not.toContain("Weekly quality");
    expect(wrapper.get("h1").text()).toBe("This link is not available");
    wrapper.unmount();
  });
});
