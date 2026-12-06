import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { createMemoryHistory, createRouter } from "vue-router";
import { preloadMarkdown } from "@/components/common/AsyncMarkdown";
import { notify } from "@/lib/notify";
import { i18n } from "@/locales";
import {
  type ReportAnchor,
  ReportAnchorSchema,
  ReportCommentSchema,
  ReportFormatSchema,
  ReportSchema,
  ReportShareLinkSchema,
  ReportSharingSchema,
  ReportSource,
  ReportViewer,
} from "@/types/proto-es/v1/report_service_pb";
import ReportPage from "./ReportPage.vue";

const mocks = vi.hoisted(() => ({
  getReport: vi.fn(),
  getReportContent: vi.fn(),
  listReportShareCandidates: vi.fn(),
  setReportSharing: vi.fn(),
  createReportShareLink: vi.fn(),
  revokeReportShareLink: vi.fn(),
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
  setReportSharing: mocks.setReportSharing,
  createReportShareLink: mocks.createReportShareLink,
  revokeReportShareLink: mocks.revokeReportShareLink,
  listReportComments: mocks.listReportComments,
  createReportComment: mocks.createReportComment,
  updateReportComment: mocks.updateReportComment,
  deleteReportComment: mocks.deleteReportComment,
  deleteReport: mocks.deleteReport,
  resolveReportComment: mocks.resolveReportComment,
}));

/**
 * The lazy markdown chunk's own timing is the point of one case: the stub can
 * hold its first paint until `preloadMarkdown()` is called, which is exactly what
 * a cold deep link sees.
 */
const markdownMocks = vi.hoisted(() => ({
  autoRender: true,
  release: undefined as (() => void) | undefined,
  /** How long the stub takes to paint after its chunk resolves. */
  paintDelayMs: 0,
}));

const downloadMocks = vi.hoisted(() => ({ downloadBlob: vi.fn() }));

vi.mock("@/utils/download", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils/download")>()),
  downloadBlob: downloadMocks.downloadBlob,
}));

// The lazy markdown chunk is not part of this page's contract, but the stub has
// to keep the block structure the outline and the selection tests read.
vi.mock("@/components/common/AsyncMarkdown", async () => {
  const { computed, onMounted, ref } = await import("vue");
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
        const shown = ref(markdownMocks.autoRender);
        onMounted(async () => {
          if (shown.value) {
            return;
          }
          await new Promise<void>((resolve) => {
            markdownMocks.release = resolve;
          });
          if (markdownMocks.paintDelayMs > 0) {
            await new Promise<void>((resolve) => {
              setTimeout(resolve, markdownMocks.paintDelayMs);
            });
          }
          shown.value = true;
        });
        const rendered = computed(() =>
          shown.value ? toHtml(String(props.content ?? "")) : ""
        );
        return { rendered };
      },
    },
    preloadMarkdown: () => {
      markdownMocks.release?.();
      return Promise.resolve();
    },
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

/** The mounted page's router, so a case can change the report under it. */
let pageRouter: ReturnType<typeof createRouter>;

async function mountPage(path = "/reports/ws/r1") {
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
  pageRouter = router;
  await router.push(path);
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

/** A report whose workspace allows public links, and optionally already has one. */
function ownedReport(link?: { exists: boolean; fingerprint: string }) {
  const owned = report(ReportViewer.MARKDOWN, ["read", "comment", "manage"]);
  owned.sharing = create(ReportSharingSchema, {
    publicLinksEnabled: true,
    link: link === undefined ? undefined : create(ReportShareLinkSchema, link),
  });
  return owned;
}

beforeEach(() => {
  vi.clearAllMocks();
  document.body.innerHTML = "";
  i18n.global.locale.value = "en-US";
  desktopViewport = true;
  markdownMocks.autoRender = true;
  markdownMocks.release = undefined;
  markdownMocks.paintDelayMs = 0;
  installMatchMedia();
  Element.prototype.scrollIntoView = scrollIntoView;
  mocks.listReportShareCandidates.mockResolvedValue([]);
  mocks.setReportSharing.mockResolvedValue(report(ReportViewer.MARKDOWN));
  mocks.createReportShareLink.mockResolvedValue({
    token: "7fJt0Q",
    report: ownedReport({ exists: true, fingerprint: "abcdef" }),
  });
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

  it("keeps the created public link on screen instead of closing the dialog", async () => {
    mocks.getReport.mockResolvedValue(ownedReport());
    const wrapper = await mountPage();

    const share = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Share");
    await share?.trigger("click");
    await flushPromises();
    expect(document.querySelector('[role="dialog"]')).not.toBeNull();

    const create = [
      ...document.querySelectorAll<HTMLElement>('[role="dialog"] button'),
    ].find((button) => button.textContent?.trim() === "Create link");
    create?.click();
    await flushPromises();

    expect(mocks.createReportShareLink).toHaveBeenCalledWith({
      report: "workspaces/ws/reports/r1",
      expiresAt: undefined,
    });
    // The token is shown once and nowhere else: the dialog must stay open.
    expect(document.querySelector('[role="dialog"]')).not.toBeNull();
    const url = document.querySelector<HTMLInputElement>(
      '[role="dialog"] input[readonly]'
    );
    expect(url?.value).toContain("/share/7fJt0Q");
    expect(document.body.textContent).toContain("shown only once");
    wrapper.unmount();
  });
});

/** The page action whose visible label is `text`. */
function headingButton(
  wrapper: Awaited<ReturnType<typeof mountPage>>,
  text: string
) {
  return wrapper
    .findAll("button")
    .find((button) => button.text().trim() === text);
}

/** A stored comment thread the rail renders. */
function storedComment(
  reportId: string,
  commentId: string,
  body: string,
  quote = "",
  sectionId = ""
) {
  return create(ReportCommentSchema, {
    name: `workspaces/ws/reports/${reportId}/comments/${commentId}`,
    report: `workspaces/ws/reports/${reportId}`,
    author: "users/1",
    authorDisplayName: "Ada",
    messageBody: body,
    quotedText: quote,
    anchor:
      quote === ""
        ? undefined
        : create(ReportAnchorSchema, { kind: "markdown", quote, sectionId }),
    viewerPermissions: ["comment", "edit", "delete", "resolve"],
  });
}

/** jsdom lays nothing out: give a Range a box the locate can measure. */
function stubRangeRect(top: () => number): () => void {
  Object.defineProperty(Range.prototype, "getBoundingClientRect", {
    configurable: true,
    value: () => ({
      x: 0,
      y: top(),
      left: 0,
      top: top(),
      width: 40,
      height: 12,
      right: 40,
      bottom: top() + 12,
      toJSON: () => ({}),
    }),
  });
  return () => {
    delete (Range.prototype as { getBoundingClientRect?: unknown })
      .getBoundingClientRect;
  };
}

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

    // The rail is pinned beside a report taller than the viewport; otherwise the
    // composer appears above the reader's scroll position and a selection seems to
    // do nothing.
    expect(wrapper.get("aside").classes()).toContain("lg:sticky");
    expect(wrapper.get("aside").classes()).toContain("lg:self-start");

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

  it("anchors an HTML selection with its element path and locates with it", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.HTML, ["read", "comment"])
    );
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "<!doctype html><html><body><p>All good.</p></body></html>"
      ),
      contentType: "text/html",
      sha256: "abc",
    });
    mocks.createReportComment.mockImplementation(
      (request: { anchor: ReportAnchor }) =>
        Promise.resolve(
          create(ReportCommentSchema, {
            name: "workspaces/ws/reports/r1/comments/c1",
            report: "workspaces/ws/reports/r1",
            author: "users/1",
            authorDisplayName: "Ada",
            messageBody: "Looks good",
            quotedText: request.anchor.quote,
            anchor: request.anchor,
            viewerPermissions: ["comment", "edit", "delete", "resolve"],
          })
        )
    );
    const wrapper = await mountPage();

    const frame = wrapper.get("iframe").element as HTMLIFrameElement;
    const post = vi.fn();
    Object.defineProperty(frame.contentWindow as Window, "postMessage", {
      configurable: true,
      value: post,
    });
    /** Answer the sandboxed document through the real bridge envelope. */
    const fromChild = (payload: Record<string, unknown>) => {
      const activation = post.mock.calls
        .map(([message]) => message as Record<string, unknown>)
        .filter((message) => message.type === "activate")
        .pop() as Record<string, unknown>;
      window.dispatchEvent(
        new MessageEvent("message", {
          origin: "null",
          source: frame.contentWindow,
          data: {
            reportBridge: 1,
            nonce: activation.nonce,
            epoch: activation.epoch,
            ...payload,
          },
        })
      );
    };

    // Annotation mode rebuilds the document; answer its activation.
    await headingButton(wrapper, "Annotate")?.trigger("click");
    await flushPromises();
    await wrapper.get("iframe").trigger("load");
    fromChild({
      type: "state",
      scrollX: 0,
      scrollY: 0,
      docWidth: 800,
      docHeight: 2000,
      viewportWidth: 1024,
      viewportHeight: 768,
    });
    await nextTick();

    fromChild({
      type: "selection",
      quote: "All good.",
      path: "body > p:nth-of-type(1)",
      x: 100,
      y: 200,
      w: 40,
      h: 20,
    });
    await nextTick();

    await wrapper.get("textarea").setValue("Looks good");
    await headingButton(wrapper, "Send")?.trigger("click");
    await flushPromises();

    expect(mocks.createReportComment).toHaveBeenCalledWith(
      expect.objectContaining({
        report: "workspaces/ws/reports/r1",
        messageBody: "Looks good",
        anchor: expect.objectContaining({
          kind: "html",
          quote: "All good.",
          x: 120,
          y: 210,
          path: "body > p:nth-of-type(1)",
        }),
      })
    );

    // The thread's quote affordance locates the occurrence by the stored path.
    const quoteButton = wrapper
      .findAll("button")
      .find((button) => button.attributes("title") === "Go to the quoted text");
    expect(quoteButton).toBeDefined();
    await quoteButton?.trigger("click");
    await flushPromises();

    const locate = post.mock.calls
      .map(([message]) => message as Record<string, unknown>)
      .find((message) => message.type === "locate") as
      | Record<string, unknown>
      | undefined;
    expect(locate).toMatchObject({
      type: "locate",
      quote: "All good.",
      path: "body > p:nth-of-type(1)",
    });

    window.dispatchEvent(
      new MessageEvent("message", {
        origin: "null",
        source: frame.contentWindow,
        data: {
          reportBridge: 1,
          nonce: locate?.nonce,
          epoch: locate?.epoch,
          type: "located",
          requestId: locate?.requestId,
          x: 10,
          y: 20,
          w: 30,
          h: 12,
        },
      })
    );
    await flushPromises();
    expect(wrapper.find("[data-report-highlight]").exists()).toBe(true);
    wrapper.unmount();
  });

  it("shows the markdown outline without entering annotation mode", async () => {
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

    // Reading a long report is the outline's job; it does not wait for the
    // reader to open the comment rail.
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

  it("fills the outline when the lazy markdown renderer paints", async () => {
    markdownMocks.autoRender = false;
    mocks.getReport.mockResolvedValue(report(ReportViewer.MARKDOWN, ["read"]));
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "# Weekly quality\n\n## Overview\n\nAll good.\n\n### Details\n\nSome detail."
      ),
      contentType: "text/markdown",
      sha256: "abc",
    });
    const wrapper = await mountPage();

    // The renderer is a lazy chunk: the first paint has no headings yet, and the
    // outline must arrive when it does instead of waiting for another interaction.
    expect(wrapper.find("nav").exists()).toBe(false);
    await preloadMarkdown();
    await nextTick();
    await flushPromises();

    expect(
      wrapper
        .get("nav")
        .findAll("button")
        .map((button) => button.text())
    ).toEqual(["§ 1 Overview", "§ 2 Details"]);
    wrapper.unmount();
  });

  it("annotates on a narrow viewport without the drawer blocking the selection", async () => {
    desktopViewport = false;
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    const wrapper = await mountPage();

    // Closed: no rail, but a floating action enters annotation.
    expect(wrapper.find("aside").exists()).toBe(false);
    const enter = headingButton(wrapper, "Annotate");
    expect(enter).toBeDefined();
    await enter?.trigger("click");
    await flushPromises();

    const dialog = document.querySelector('[role="dialog"]');
    expect(dialog).not.toBeNull();
    // The rail fills the drawer instead of the page's own column.
    expect(dialog?.querySelector("aside")).not.toBeNull();

    const close = Array.from(dialog?.querySelectorAll("button") ?? []).find(
      (button) => button.textContent?.trim() === "Close"
    );
    close?.click();
    await flushPromises();

    // Closing the drawer keeps annotation on: the report is now selectable.
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    const exit = headingButton(wrapper, "Exit annotate");
    expect(exit).toBeDefined();
    expect(exit?.attributes("aria-pressed")).toBe("true");
    expect(
      wrapper
        .findAll("button")
        .some((button) => button.attributes("aria-label") === "Comments")
    ).toBe(true);

    selectMarkdownText(wrapper, "All good.");
    document.dispatchEvent(new Event("selectionchange"));
    await new Promise((resolve) => setTimeout(resolve, 250));
    await flushPromises();

    // The pending selection reopened the drawer with its composer.
    const reopened = document.querySelector('[role="dialog"]');
    expect(reopened).not.toBeNull();
    expect(reopened?.textContent).toContain("All good.");
    const textarea = reopened?.querySelector("textarea");
    expect(textarea).not.toBeNull();
    textarea!.value = "Looks good";
    textarea!.dispatchEvent(new Event("input"));
    await nextTick();
    Array.from(reopened?.querySelectorAll("button") ?? [])
      .find((button) => button.textContent?.trim() === "Send")
      ?.click();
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

describe("ReportPage reader stability", () => {
  it("ignores a stale load failure from the report the reader left", async () => {
    mocks.getReport.mockResolvedValue(report(ReportViewer.MARKDOWN));
    const wrapper = await mountPage();

    let rejectStale: (error: unknown) => void = () => {};
    mocks.getReport.mockImplementationOnce(
      () =>
        new Promise((_resolve, reject) => {
          rejectStale = reject;
        })
    );
    void pageRouter.push("/reports/ws/r2");
    await flushPromises();
    mocks.getReport.mockResolvedValue(report(ReportViewer.MARKDOWN));
    await pageRouter.push("/reports/ws/r1");
    await flushPromises();

    rejectStale(new ConnectError("gone", Code.NotFound));
    await flushPromises();

    // The current report loaded fine; the departed report's failure is noise.
    expect(wrapper.text()).toContain("All good.");
    expect(wrapper.text()).not.toContain("Report not found");
    wrapper.unmount();
  });

  it("does not let a slow comment page repopulate another report's rail", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    const wrapper = await mountPage();

    let resolveFirst: (page: {
      items: ReturnType<typeof storedComment>[];
      nextPageToken: string;
    }) => void = () => {};
    mocks.listReportComments.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveFirst = resolve;
        })
    );
    await headingButton(wrapper, "Annotate")?.trigger("click");
    await flushPromises();

    mocks.listReportComments.mockResolvedValue({
      items: [storedComment("r2", "c2", "report b thread")],
      nextPageToken: "",
    });
    void pageRouter.push("/reports/ws/r2");
    await flushPromises();
    await headingButton(wrapper, "Annotate")?.trigger("click");
    await flushPromises();

    resolveFirst({
      items: [storedComment("r1", "c1", "report a thread")],
      nextPageToken: "",
    });
    await flushPromises();

    expect(wrapper.text()).toContain("report b thread");
    expect(wrapper.text()).not.toContain("report a thread");
    wrapper.unmount();
  });

  it("keeps the host's resolved filter across a rail remount", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    const wrapper = await mountPage();

    await headingButton(wrapper, "Annotate")?.trigger("click");
    await flushPromises();
    await wrapper
      .findAll("aside button")
      .find((button) => button.text().trim() === "All")
      ?.trigger("click");
    await flushPromises();
    expect(
      wrapper
        .findAll("aside button")
        .find((button) => button.text().trim() === "All")
        ?.attributes("aria-pressed")
    ).toBe("true");

    await headingButton(wrapper, "Exit annotate")?.trigger("click");
    await flushPromises();
    await headingButton(wrapper, "Annotate")?.trigger("click");
    await flushPromises();

    // The remounted rail still shows the filter the host queried with.
    expect(
      wrapper
        .findAll("aside button")
        .find((button) => button.text().trim() === "All")
        ?.attributes("aria-pressed")
    ).toBe("true");
    wrapper.unmount();
  });

  it("keeps the markdown highlight on the quote while the reader scrolls", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "# Weekly quality\n\n## Overview\n\nAll good."
      ),
      contentType: "text/markdown",
      sha256: "abc",
    });
    mocks.listReportComments.mockResolvedValue({
      items: [storedComment("r1", "c1", "Nice", "All good.", "md-1-overview")],
      nextPageToken: "",
    });
    // The quote and the reading column ride the page's one scroller, so a scroll
    // shifts both their viewport positions by the same amount.
    const page = { rangeTop: 480, columnTop: 100 };
    const restoreRect = stubRangeRect(() => page.rangeTop);
    try {
      const wrapper = await mountPage();
      await headingButton(wrapper, "Annotate")?.trigger("click");
      await flushPromises();
      const quoteButton = () =>
        wrapper
          .findAll("button")
          .find(
            (button) => button.attributes("title") === "Go to the quoted text"
          );
      await quoteButton()?.trigger("click");
      await flushPromises();

      const column = wrapper.get("[data-markdown-highlight]").element
        .parentElement as HTMLElement;
      column.getBoundingClientRect = () =>
        ({
          left: 0,
          top: page.columnTop,
          width: 800,
          height: 400,
          right: 800,
          bottom: page.columnTop + 400,
          x: 0,
          y: page.columnTop,
          toJSON: () => ({}),
        }) as DOMRect;

      // The overlay is placed inside the reading column, not at a viewport
      // position, so its offset is the distance to the column.
      await quoteButton()?.trigger("click");
      await flushPromises();
      expect(
        wrapper.get("[data-markdown-highlight]").attributes("style")
      ).toContain("top: 380px");

      // Scrolling moved the quote and the column together; the overlay stays on
      // the quote instead of being left behind.
      page.rangeTop = 780;
      page.columnTop = 400;
      await quoteButton()?.trigger("click");
      await flushPromises();
      expect(
        wrapper.get("[data-markdown-highlight]").attributes("style")
      ).toContain("top: 380px");
      wrapper.unmount();
    } finally {
      restoreRect();
    }
  });

  it("re-measures the markdown highlight when the rendered document reflows", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "# Weekly quality\n\n## Overview\n\nAll good."
      ),
      contentType: "text/markdown",
      sha256: "abc",
    });
    mocks.listReportComments.mockResolvedValue({
      items: [storedComment("r1", "c1", "Nice", "All good.", "md-1-overview")],
      nextPageToken: "",
    });
    const page = { rangeTop: 480, columnTop: 100 };
    const restoreRect = stubRangeRect(() => page.rangeTop);
    const resizeCallbacks: Array<() => void> = [];
    // jsdom has no layout engine; the fake lets the case move the quote and then
    // report the resize the browser would report after the renderer settles.
    const original = globalThis.ResizeObserver;
    class FakeResizeObserver {
      constructor(callback: () => void) {
        resizeCallbacks.push(callback);
      }
      observe(): void {}
      unobserve(): void {}
      disconnect(): void {}
    }
    globalThis.ResizeObserver =
      FakeResizeObserver as unknown as typeof ResizeObserver;
    try {
      const wrapper = await mountPage();
      await headingButton(wrapper, "Annotate")?.trigger("click");
      await flushPromises();
      const quoteButton = () =>
        wrapper
          .findAll("button")
          .find(
            (button) => button.attributes("title") === "Go to the quoted text"
          );
      await quoteButton()?.trigger("click");
      await flushPromises();

      const overlay = wrapper.get("[data-markdown-highlight]");
      const column = overlay.element.parentElement as HTMLElement;
      column.getBoundingClientRect = () =>
        ({
          left: 0,
          top: page.columnTop,
          width: 800,
          height: 400,
          right: 800,
          bottom: page.columnTop + 400,
          x: 0,
          y: page.columnTop,
          toJSON: () => ({}),
        }) as DOMRect;

      // The tables above the quote grew as the renderer measured them, pushing
      // the quote 300px further down inside the column.
      page.rangeTop = 780;
      for (const callback of resizeCallbacks) {
        callback();
      }
      await nextTick();

      expect(
        wrapper.get("[data-markdown-highlight]").attributes("style")
      ).toContain("top: 680px");
      wrapper.unmount();
    } finally {
      restoreRect();
      globalThis.ResizeObserver = original;
    }
  });

  it("retries a deep link once the lazy markdown renderer paints", async () => {
    markdownMocks.autoRender = false;
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "# Weekly quality\n\n## Overview\n\nAll good."
      ),
      contentType: "text/markdown",
      sha256: "abc",
    });
    mocks.listReportComments.mockResolvedValue({
      items: [storedComment("r1", "c1", "Nice", "All good.")],
      nextPageToken: "",
    });
    const restoreRect = stubRangeRect(() => 20);
    const info = vi.spyOn(notify, "info");
    try {
      const wrapper = await mountPage("/reports/ws/r1#comment-c1");
      await new Promise((resolve) => setTimeout(resolve, 300));
      await flushPromises();

      expect(info).not.toHaveBeenCalled();
      expect(wrapper.find("[data-markdown-highlight]").exists()).toBe(true);
      wrapper.unmount();
    } finally {
      restoreRect();
      info.mockRestore();
    }
  });

  it("waits for the renderer's first paint before calling a deep-linked quote missing", async () => {
    markdownMocks.autoRender = false;
    // The real panel can commit its first paint a moment after its chunk
    // resolves; a retry one tick after the chunk therefore still meets an empty
    // document. This is what a cold first load after a deploy looks like.
    markdownMocks.paintDelayMs = 50;
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "# Weekly quality\n\n## Overview\n\nAll good."
      ),
      contentType: "text/markdown",
      sha256: "abc",
    });
    mocks.listReportComments.mockResolvedValue({
      items: [storedComment("r1", "c1", "Nice", "All good.")],
      nextPageToken: "",
    });
    const restoreRect = stubRangeRect(() => 20);
    const info = vi.spyOn(notify, "info");
    try {
      const wrapper = await mountPage("/reports/ws/r1#comment-c1");
      await new Promise((resolve) => setTimeout(resolve, 400));
      await flushPromises();

      expect(info).not.toHaveBeenCalled();
      expect(wrapper.find("[data-markdown-highlight]").exists()).toBe(true);
      wrapper.unmount();
    } finally {
      restoreRect();
      info.mockRestore();
    }
  });

  it("widens the deep-link filter once per report, not once per page", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "# Weekly quality\n\n## Overview\n\nAll good."
      ),
      contentType: "text/markdown",
      sha256: "abc",
    });
    mocks.listReportComments.mockImplementation(
      (request: { report: string; includeResolved: boolean }) => {
        const reportId = request.report.endsWith("/r2") ? "r2" : "r1";
        const commentId = reportId === "r2" ? "c2" : "c1";
        return Promise.resolve({
          items: request.includeResolved
            ? [
                storedComment(
                  reportId,
                  commentId,
                  `${reportId} resolved thread`
                ),
              ]
            : [],
          nextPageToken: "",
        });
      }
    );
    const wrapper = await mountPage("/reports/ws/r1#comment-c1");
    await flushPromises();
    expect(wrapper.text()).toContain("r1 resolved thread");

    void pageRouter.push("/reports/ws/r2#comment-c2");
    await flushPromises();
    await flushPromises();

    expect(wrapper.text()).toContain("r2 resolved thread");
    wrapper.unmount();
  });

  it("focuses a comment notification for the report already open", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "# Weekly quality\n\n## Overview\n\nAll good."
      ),
      contentType: "text/markdown",
      sha256: "abc",
    });
    mocks.listReportComments.mockResolvedValue({
      items: [storedComment("r1", "c1", "Nice", "All good.", "md-1-overview")],
      nextPageToken: "",
    });
    const restoreRect = stubRangeRect(() => 20);
    try {
      const wrapper = await mountPage();
      // A notification clicked while its report is open only changes the hash.
      await pageRouter.push("/reports/ws/r1#comment-c1");
      await flushPromises();
      await new Promise((resolve) => setTimeout(resolve, 250));
      await flushPromises();

      expect(wrapper.text()).toContain("Nice");
      expect(scrollIntoView).toHaveBeenCalled();
      expect(wrapper.find("[data-markdown-highlight]").exists()).toBe(true);
      wrapper.unmount();
    } finally {
      restoreRect();
    }
  });

  it("keeps a typed draft when the mobile drawer would close", async () => {
    desktopViewport = false;
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    const wrapper = await mountPage();
    await headingButton(wrapper, "Annotate")?.trigger("click");
    await flushPromises();

    selectMarkdownText(wrapper, "All good.");
    document.dispatchEvent(new Event("selectionchange"));
    await new Promise((resolve) => setTimeout(resolve, 250));
    await flushPromises();
    const dialog = document.querySelector('[role="dialog"]');
    const textarea = dialog?.querySelector("textarea");
    expect(textarea).not.toBeNull();
    textarea!.value = "Half-written note";
    textarea!.dispatchEvent(new Event("input"));
    await nextTick();

    const info = vi.spyOn(notify, "info");
    try {
      Array.from(dialog?.querySelectorAll("button") ?? [])
        .find((button) => button.textContent?.trim() === "Close")
        ?.click();
      await flushPromises();
      expect(document.querySelector('[role="dialog"]')).not.toBeNull();
      expect(info).toHaveBeenCalled();
    } finally {
      info.mockRestore();
      wrapper.unmount();
    }
  });

  it("keeps a failed comment edit's draft", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment", "manage"])
    );
    mocks.listReportComments.mockResolvedValue({
      items: [storedComment("r1", "c1", "A note")],
      nextPageToken: "",
    });
    const wrapper = await mountPage();
    await headingButton(wrapper, "Annotate")?.trigger("click");
    await flushPromises();

    await wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Edit")
      ?.trigger("click");
    const editor = wrapper.get("textarea");
    await editor.setValue("A better note");
    mocks.updateReportComment.mockRejectedValue(
      new ConnectError("no", Code.PermissionDenied)
    );
    await wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Save")
      ?.trigger("click");
    await flushPromises();

    const kept = wrapper.find("textarea");
    expect(kept.exists()).toBe(true);
    expect((kept.element as HTMLTextAreaElement).value).toBe("A better note");
    wrapper.unmount();
  });

  it("refreshes the header's comment count after a mutation", async () => {
    const empty = report(ReportViewer.MARKDOWN, ["read", "comment"]);
    const counted = report(ReportViewer.MARKDOWN, ["read", "comment"]);
    counted.commentCount = 1;
    mocks.getReport.mockResolvedValueOnce(empty).mockResolvedValue(counted);
    mocks.createReportComment.mockResolvedValue(
      storedComment("r1", "c1", "Looks good")
    );
    const wrapper = await mountPage();
    await headingButton(wrapper, "Annotate")?.trigger("click");
    await flushPromises();

    selectMarkdownText(wrapper, "All good.");
    await wrapper.get(".markdown").trigger("mouseup");
    await nextTick();
    await wrapper.get("textarea").setValue("Looks good");
    await headingButton(wrapper, "Send")?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain("1 comment");
    expect(wrapper.text()).not.toContain("1 comments");
    wrapper.unmount();
  });
});

describe("ReportPage comment paging", () => {
  it("shows a new thread at once and keeps the pages already loaded", async () => {
    const counted = report(ReportViewer.MARKDOWN, ["read", "comment"]);
    counted.commentCount = 3;
    mocks.getReport.mockResolvedValue(counted);
    mocks.listReportComments.mockImplementation(
      (request: { pageToken: string }) =>
        Promise.resolve(
          request.pageToken === ""
            ? {
                items: [storedComment("r1", "c1", "Recent thread")],
                nextPageToken: "page-2",
              }
            : {
                items: [storedComment("r1", "c0", "An older thread")],
                nextPageToken: "",
              }
        )
    );
    mocks.createReportComment.mockResolvedValue(
      storedComment("r1", "c-new", "Fresh thread")
    );
    const wrapper = await mountPage();
    await headingButton(wrapper, "Annotate")?.trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("Recent thread");

    // Load the second page, then write a new thread: it appears immediately and
    // the mutation does not discard what the reader already paged in.
    await headingButton(wrapper, "Load more comments")?.trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("An older thread");

    selectMarkdownText(wrapper, "All good.");
    await wrapper.get(".markdown").trigger("mouseup");
    await nextTick();
    await wrapper.get("textarea").setValue("Fresh thread");
    await headingButton(wrapper, "Send")?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain("Fresh thread");
    expect(wrapper.text()).toContain("An older thread");
    wrapper.unmount();
  });

  it("pages to a deep-linked thread behind the first page", async () => {
    const counted = report(ReportViewer.MARKDOWN, ["read", "comment"]);
    counted.commentCount = 2;
    mocks.getReport.mockResolvedValue(counted);
    mocks.listReportComments.mockImplementation(
      (request: { pageToken: string }) =>
        Promise.resolve(
          request.pageToken === ""
            ? {
                items: [storedComment("r1", "c1", "Recent thread")],
                nextPageToken: "page-2",
              }
            : {
                items: [
                  storedComment(
                    "r1",
                    "c2",
                    "Older thread",
                    "All good.",
                    "md-1-overview"
                  ),
                ],
                nextPageToken: "",
              }
        )
    );
    const restoreRect = stubRangeRect(() => 20);
    const info = vi.spyOn(notify, "info");
    try {
      const wrapper = await mountPage("/reports/ws/r1#comment-c2");
      await flushPromises();
      await flushPromises();

      // The thread is not on the first page; the link walked the pages to it
      // instead of silently doing nothing.
      expect(wrapper.text()).toContain("Older thread");
      expect(scrollIntoView).toHaveBeenCalled();
      expect(info).not.toHaveBeenCalled();
      wrapper.unmount();
    } finally {
      restoreRect();
      info.mockRestore();
    }
  });

  it("does not call a deep-linked thread gone when a page read fails", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "# Weekly quality\n\n## Overview\n\nAll good."
      ),
      contentType: "text/markdown",
      sha256: "abc",
    });
    mocks.listReportComments.mockImplementation(
      (request: { pageToken: string }) =>
        request.pageToken === ""
          ? Promise.resolve({
              items: [storedComment("r1", "c1", "Recent thread")],
              nextPageToken: "page-2",
            })
          : Promise.reject(new ConnectError("unavailable", Code.Unavailable))
    );
    const info = vi.spyOn(notify, "info");
    try {
      const wrapper = await mountPage("/reports/ws/r1#comment-c9");
      await flushPromises();
      await flushPromises();

      // The walk stopped on the failed page instead of widening the filter and
      // claiming the thread no longer exists; the rail carries the read error.
      expect(mocks.listReportComments).toHaveBeenCalledTimes(2);
      expect(info).not.toHaveBeenCalled();
      expect(wrapper.text()).not.toContain("no longer available");
      wrapper.unmount();
    } finally {
      info.mockRestore();
    }
  });

  it("stops a deep-link walk that outlived the report it started on", async () => {
    mocks.getReport.mockResolvedValue(
      report(ReportViewer.MARKDOWN, ["read", "comment"])
    );
    mocks.getReportContent.mockResolvedValue({
      bytes: new TextEncoder().encode(
        "# Weekly quality\n\n## Overview\n\nAll good."
      ),
      contentType: "text/markdown",
      sha256: "abc",
    });
    let releaseSlowPage: (() => void) | undefined;
    mocks.listReportComments.mockImplementation(
      (request: { report: string; pageToken: string }) => {
        if (request.report.endsWith("/r2")) {
          return Promise.resolve({ items: [], nextPageToken: "" });
        }
        if (request.pageToken === "") {
          return Promise.resolve({
            items: [storedComment("r1", "c1", "Recent thread")],
            nextPageToken: "page-2",
          });
        }
        return new Promise((resolve) => {
          releaseSlowPage = () =>
            resolve({
              items: [storedComment("r1", "c2", "Another report's thread")],
              nextPageToken: "",
            });
        });
      }
    );
    const info = vi.spyOn(notify, "info");
    try {
      const wrapper = await mountPage("/reports/ws/r1#comment-c9");
      await flushPromises();
      // The first report's walk is waiting on a page; the reader opens another
      // report. Its answer must not land in the new report's rail or toast there.
      void pageRouter.push("/reports/ws/r2");
      await flushPromises();
      await flushPromises();
      releaseSlowPage?.();
      await flushPromises();

      expect(info).not.toHaveBeenCalled();
      expect(wrapper.text()).not.toContain("Another report's thread");
      wrapper.unmount();
    } finally {
      info.mockRestore();
    }
  });

  it("labels the rail with how much of the thread list is loaded", async () => {
    const counted = report(ReportViewer.MARKDOWN, ["read", "comment"]);
    counted.commentCount = 5;
    mocks.getReport.mockResolvedValue(counted);
    mocks.listReportComments.mockResolvedValue({
      items: [storedComment("r1", "c1", "Recent thread")],
      nextPageToken: "page-2",
    });
    const wrapper = await mountPage();
    await headingButton(wrapper, "Annotate")?.trigger("click");
    await flushPromises();

    // The report's comment_count covers every thread, and the open filter hides
    // the resolved ones, so the rail promises "of 5" only once the reader asks for
    // every thread.
    expect(wrapper.text()).not.toContain("1 of 5");
    await wrapper
      .findAll("aside button")
      .find((button) => button.text().trim() === "All")
      ?.trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("1 of 5");
    wrapper.unmount();
  });
});
