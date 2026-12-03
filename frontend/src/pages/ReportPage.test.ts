import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import {
  ReportCommentSchema,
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
  listReportComments: vi.fn(),
  createReportComment: vi.fn(),
  updateReportComment: vi.fn(),
  deleteReportComment: vi.fn(),
  deleteReport: vi.fn(),
  resolveReportComment: vi.fn(),
}));

vi.mock("@/api/report", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/report")>()),
  getReport: mocks.getReport,
  getReportContent: mocks.getReportContent,
  listReportShareCandidates: mocks.listReportShareCandidates,
  listReportComments: mocks.listReportComments,
  createReportComment: mocks.createReportComment,
  updateReportComment: mocks.updateReportComment,
  deleteReportComment: mocks.deleteReportComment,
  deleteReport: mocks.deleteReport,
  resolveReportComment: mocks.resolveReportComment,
}));

const downloadMocks = vi.hoisted(() => ({ downloadBlob: vi.fn() }));

vi.mock("@/utils/download", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils/download")>()),
  downloadBlob: downloadMocks.downloadBlob,
}));

// The lazy markdown chunk is not part of this page's contract, but the stub has
// to keep the block structure the outline and the selection tests read.
vi.mock("@/components/common/AsyncMarkdown", async () => {
  const { computed } = await import("vue");
  const escape = (value: string) =>
    value.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  const toHtml = (content: string) =>
    content
      .split("\n")
      .map((line) => {
        const heading = /^(#{2,6})\s+(.*)$/.exec(line);
        if (heading !== null) {
          const level = heading[1].length;
          return `<h${level}>${escape(heading[2])}</h${level}>`;
        }
        return line.trim() === "" ? "" : `<p>${escape(line)}</p>`;
      })
      .join("");
  return {
    AsyncMarkdown: {
      props: ["content"],
      template: '<div class="markdown" v-html="rendered" />',
      setup(props: { content?: string }) {
        const rendered = computed(() => toHtml(String(props.content ?? "")));
        return { rendered };
      },
    },
    preloadMarkdown: () => Promise.resolve(),
  };
});

const Dummy = { template: "<div />" };
const START = new Date("2026-11-07T10:00:00Z");

/**
 * The page chooses the desktop rail or the narrow drawer from this query.
 * jsdom's shared stub always reports a non-match, so this file installs its own
 * controllable one to exercise both branches.
 */
let desktopViewport = true;
const scrollIntoView = vi.fn();

function installMatchMedia(): void {
  window.matchMedia = (query: string): MediaQueryList =>
    ({
      matches: desktopViewport,
      media: query,
      onchange: null,
      addListener: () => {},
      removeListener: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      dispatchEvent: () => false,
    }) as unknown as MediaQueryList;
}

function report(viewer: ReportViewer, viewerPermissions: string[] = ["read"]) {
  return create(ReportSchema, {
    name: "workspaces/ws/reports/r1",
    title: "Weekly quality",
    format: create(ReportFormatSchema, {
      contentType: viewer === ReportViewer.HTML ? "text/html" : "text/markdown",
      viewer,
      anchorKinds:
        viewer === ReportViewer.HTML
          ? ["html"]
          : viewer === ReportViewer.MARKDOWN
            ? ["markdown"]
            : [],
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
    // A selection needs the page in the document; jsdom will not put a range
    // over a detached tree into the window's selection.
    attachTo: document.body,
    global: { plugins: [router, i18n] },
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  vi.clearAllMocks();
  document.body.innerHTML = "";
  i18n.global.locale.value = "en-US";
  desktopViewport = true;
  installMatchMedia();
  Element.prototype.scrollIntoView = scrollIntoView;
  mocks.listReportShareCandidates.mockResolvedValue([]);
  mocks.listReportComments.mockResolvedValue({
    items: [],
    nextPageToken: "",
  });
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

/** Selects `text` inside the rendered markdown, as a reader's drag would. */
function selectMarkdownText(
  wrapper: Awaited<ReturnType<typeof mountPage>>,
  text: string
): void {
  const element = wrapper.get(".markdown").element;
  const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
    const value = node.textContent ?? "";
    const index = value.indexOf(text);
    if (index < 0) {
      continue;
    }
    const range = document.createRange();
    range.setStart(node, index);
    range.setEnd(node, index + text.length);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    return;
  }
  throw new Error(`text ${text} not found`);
}

describe("ReportPage annotations", () => {
  it("turns a markdown selection into an anchored comment", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment", "manage"])
    );
    mocks.createReportComment.mockResolvedValue(
      create(ReportCommentSchema, {
        name: "workspaces/ws/reports/r1/comments/c1",
        report: "workspaces/ws/reports/r1",
        author: "users/1",
        authorDisplayName: "Ada",
        messageBody: "Looks good",
        quotedText: "All good.",
        viewerPermissions: ["comment", "edit", "delete", "resolve"],
      })
    );
    const wrapper = await mountPage();

    const annotate = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Annotate");
    expect(annotate).toBeDefined();
    await annotate?.trigger("click");
    await flushPromises();
    expect(mocks.listReportComments).toHaveBeenCalled();

    selectMarkdownText(wrapper, "All good.");
    await wrapper.get(".markdown").trigger("mouseup");
    await nextTick();

    const composer = wrapper.get("textarea");
    expect(wrapper.find("textarea").exists()).toBe(true);
    expect(wrapper.text()).toContain("All good.");
    await composer.setValue("Looks good");
    const send = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Send");
    await send?.trigger("click");
    await flushPromises();

    expect(mocks.createReportComment).toHaveBeenCalledWith(
      expect.objectContaining({
        report: "workspaces/ws/reports/r1",
        messageBody: "Looks good",
        anchor: expect.objectContaining({
          kind: "markdown",
          quote: "All good.",
        }),
      })
    );
    wrapper.unmount();
  });

  it("shows the markdown outline in annotation mode and scrolls to a heading", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "# Weekly quality\n\n## Overview\n\nAll good.\n\n### Details\n\nSome detail."
      ),
      contentType: "text/markdown",
      sha256: "abc",
    });
    const wrapper = await mountPage();

    const annotate = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Annotate");
    await annotate?.trigger("click");
    await flushPromises();
    await nextTick();

    const outline = wrapper.get("nav");
    expect(outline.attributes("aria-label")).toBe("Report outline");
    expect(outline.findAll("button").map((button) => button.text())).toEqual([
      "§ 1 Overview",
      "§ 2 Details",
    ]);

    await outline.findAll("button")[1].trigger("click");
    expect(scrollIntoView).toHaveBeenCalled();
    wrapper.unmount();
  });

  it("opens annotation as a bottom drawer on a narrow viewport", async () => {
    desktopViewport = false;
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    const wrapper = await mountPage();

    // Closed: no side rail, but a floating action reopens annotation.
    expect(wrapper.find("aside").exists()).toBe(false);
    const reopen = wrapper
      .findAll("button")
      .find((button) => button.attributes("aria-label") === "Annotate");
    expect(reopen).toBeDefined();

    await reopen?.trigger("click");
    await flushPromises();

    const dialog = document.querySelector('[role="dialog"]');
    expect(dialog).not.toBeNull();
    // The rail fills the drawer instead of the page's own column.
    expect(dialog?.querySelector("aside")).not.toBeNull();
    expect(wrapper.find("aside").exists()).toBe(false);

    const close = Array.from(dialog?.querySelectorAll("button") ?? []).find(
      (button) => button.textContent?.trim() === "Close"
    );
    close?.click();
    await flushPromises();

    // Closing the drawer also leaves annotation mode.
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(
      wrapper
        .findAll("button")
        .some((button) => button.attributes("aria-label") === "Annotate")
    ).toBe(true);
    wrapper.unmount();
  });
});

describe("ReportPage deletion", () => {
  it("asks for confirmation and deletes a report the owner may manage", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment", "manage"])
    );
    mocks.deleteReport.mockResolvedValue(undefined);
    const wrapper = await mountPage();

    const remove = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Delete");
    expect(remove).toBeDefined();
    await remove?.trigger("click");
    await flushPromises();

    // The confirmation names the report and only then calls the server.
    expect(document.body.textContent).toContain("Delete report?");
    const confirm = [
      ...document.body.querySelectorAll<HTMLElement>("[role='dialog'] button"),
    ].find((button) => button.textContent?.trim() === "Delete");
    expect(confirm).toBeDefined();
    confirm?.click();
    await flushPromises();

    expect(mocks.deleteReport).toHaveBeenCalledWith("workspaces/ws/reports/r1");
    wrapper.unmount();
  });
});
