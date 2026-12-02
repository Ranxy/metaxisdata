import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { i18n } from "@/locales";
import HtmlReportViewer from "./HtmlReportViewer.vue";

const mocks = vi.hoisted(() => ({ getReportContent: vi.fn() }));
const downloadMocks = vi.hoisted(() => ({ downloadBlob: vi.fn() }));

vi.mock("@/api/report", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/report")>()),
  getReportContent: mocks.getReportContent,
}));

vi.mock("@/utils/download", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils/download")>()),
  downloadBlob: downloadMocks.downloadBlob,
}));

const NAME = "workspaces/ws/reports/r1";

function html(bytes: string) {
  return {
    bytes: new TextEncoder().encode(bytes),
    contentType: "text/html",
    sha256: "abc",
  };
}

async function mountViewer() {
  const wrapper = mount(HtmlReportViewer, {
    props: {
      title: "Weekly quality",
      cacheKey: NAME,
      loadContent: (signal?: AbortSignal) =>
        mocks.getReportContent(NAME, signal),
    },
    global: { plugins: [i18n] },
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  vi.clearAllMocks();
  document.body.innerHTML = "";
  i18n.global.locale.value = "en-US";
});

afterEach(() => {
  vi.useRealTimers();
});

describe("HtmlReportViewer", () => {
  it("renders the fetched report in a sandboxed srcdoc iframe", async () => {
    mocks.getReportContent.mockResolvedValue(
      html("<!doctype html><html><body><h1>All good.</h1></body></html>")
    );
    const wrapper = await mountViewer();

    const frame = wrapper.get("iframe");
    expect(frame.attributes("sandbox")).toBe("allow-scripts");
    expect(frame.attributes("referrerpolicy")).toBe("no-referrer");
    expect(frame.attributes("title")).toBe("Weekly quality");
    const srcdoc = frame.attributes("srcdoc") ?? "";
    expect(srcdoc).toContain("<h1>All good.</h1>");
    expect(srcdoc).toContain('data-mode="readonly"');
    expect(srcdoc).toContain("report-bridge.js");
    expect(mocks.getReportContent).toHaveBeenCalledWith(
      NAME,
      expect.any(AbortSignal)
    );
    wrapper.unmount();
  });

  it("says the session expired instead of rendering the report", async () => {
    mocks.getReportContent.mockRejectedValue(
      new ConnectError("no session", Code.Unauthenticated)
    );
    const wrapper = await mountViewer();

    expect(wrapper.text()).toContain("Your session expired");
    expect(wrapper.find("iframe").exists()).toBe(false);
    wrapper.unmount();
  });

  it("says the report is gone when the content read answers not found", async () => {
    mocks.getReportContent.mockRejectedValue(
      new ConnectError("not found", Code.NotFound)
    );
    const wrapper = await mountViewer();

    expect(wrapper.text()).toContain("Report not found");
    wrapper.unmount();
  });

  it("offers the download when the read fails for another reason", async () => {
    mocks.getReportContent
      .mockRejectedValueOnce(new ConnectError("storage", Code.Internal))
      .mockResolvedValueOnce(html("<html><body>All good.</body></html>"));
    const wrapper = await mountViewer();

    expect(wrapper.find("iframe").exists()).toBe(false);
    const download = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Download");
    await download?.trigger("click");
    await flushPromises();

    expect(downloadMocks.downloadBlob).toHaveBeenCalledTimes(1);
    const [, fileName] = downloadMocks.downloadBlob.mock.calls[0];
    expect(fileName).toBe("Weekly-quality.html");
    wrapper.unmount();
  });

  it("keeps the reader's place when annotation mode rebuilds the document", async () => {
    mocks.getReportContent.mockResolvedValue(
      html("<!doctype html><html><body><p>All good.</p></body></html>")
    );
    const wrapper = mount(HtmlReportViewer, {
      attachTo: document.body,
      props: {
        title: "Weekly quality",
        cacheKey: NAME,
        annotate: false,
        loadContent: (signal?: AbortSignal) =>
          mocks.getReportContent(NAME, signal),
      },
      global: { plugins: [i18n] },
    });
    // jsdom fires the installed document's load itself; stubbing the frame after
    // the iframe exists but before that event keeps the activation observable.
    await nextTick();
    await nextTick();
    const frame = wrapper.get("iframe").element as HTMLIFrameElement;
    const post = vi.fn();
    Object.defineProperty(frame.contentWindow as Window, "postMessage", {
      configurable: true,
      value: post,
    });
    await flushPromises();
    const lastSent = () =>
      post.mock.calls[post.mock.calls.length - 1][0] as Record<string, unknown>;
    const answerState = (scrollY: number) => {
      const activation = lastSent();
      window.dispatchEvent(
        new MessageEvent("message", {
          origin: "null",
          source: frame.contentWindow,
          data: {
            reportBridge: 1,
            nonce: activation.nonce,
            epoch: activation.epoch,
            type: "state",
            scrollX: 0,
            scrollY,
            docWidth: 800,
            docHeight: 2000,
            viewportWidth: 1024,
            viewportHeight: 768,
          },
        })
      );
    };

    answerState(420);
    await nextTick();

    // Toggling annotation rewrites the srcdoc, so the document reloads at the top.
    await wrapper.setProps({ annotate: true });
    await nextTick();
    await wrapper.get("iframe").trigger("load");
    answerState(0);
    await flushPromises();

    const restored = post.mock.calls
      .map(([message]) => message as Record<string, unknown>)
      .find((message) => message.type === "scroll-to");
    expect(restored).toMatchObject({ x: 0, y: 420 });
    // Both documents were installed by the parent, so both were activated.
    expect(
      post.mock.calls
        .map(([message]) => message as Record<string, unknown>)
        .filter((message) => message.type === "activate")
    ).toHaveLength(2);
    wrapper.unmount();
  });

  it("does not activate a document the parent did not install", async () => {
    mocks.getReportContent.mockResolvedValue(
      html("<html><body><p>All good.</p></body></html>")
    );
    const wrapper = mount(HtmlReportViewer, {
      attachTo: document.body,
      props: {
        title: "Weekly quality",
        cacheKey: NAME,
        loadContent: (signal?: AbortSignal) =>
          mocks.getReportContent(NAME, signal),
      },
      global: { plugins: [i18n] },
    });
    await nextTick();
    await nextTick();
    const frame = wrapper.get("iframe").element as HTMLIFrameElement;
    const post = vi.fn();
    Object.defineProperty(frame.contentWindow as Window, "postMessage", {
      configurable: true,
      value: post,
    });
    await flushPromises();

    // The document the parent built was activated...
    const activation = post.mock.calls[0][0] as Record<string, unknown>;
    expect(activation.type).toBe("activate");
    window.dispatchEvent(
      new MessageEvent("message", {
        origin: "null",
        source: frame.contentWindow,
        data: {
          reportBridge: 1,
          nonce: activation.nonce,
          epoch: activation.epoch,
          type: "state",
          scrollX: 0,
          scrollY: 0,
          docWidth: 800,
          docHeight: 2000,
          viewportWidth: 1024,
          viewportHeight: 768,
        },
      })
    );
    await nextTick();

    // A report that navigates itself fires a load without a new srcdoc; the
    // parent must not hand that document a nonce and epoch.
    await wrapper.get("iframe").trigger("load");
    expect(post).toHaveBeenCalledTimes(1);
    expect(wrapper.text()).toContain("The report viewer script did not load");
    wrapper.unmount();
  });

  it("keeps the report readable when the bridge never answers", async () => {
    mocks.getReportContent.mockResolvedValue(
      html("<html><body>All good.</body></html>")
    );
    const wrapper = await mountViewer();
    expect(wrapper.find("iframe").exists()).toBe(true);

    // A parent-installed rebuild activates a bridge that never answers; the
    // report stays readable and the notice is the only cost.
    vi.useFakeTimers();
    await wrapper.setProps({ annotate: true });
    await nextTick();
    await wrapper.get("iframe").trigger("load");
    await vi.advanceTimersByTimeAsync(3000);

    expect(wrapper.text()).toContain("The report viewer script did not load");
    expect(wrapper.find("iframe").exists()).toBe(true);
    wrapper.unmount();
  });
});
