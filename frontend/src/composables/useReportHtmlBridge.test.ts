import { mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import { defineComponent } from "vue";
import {
  isAllowedReportLink,
  openReportLink,
  type ReportHtmlBridge,
  type ReportHtmlBridgeHandlers,
  useReportHtmlBridge,
} from "./useReportHtmlBridge";

type Post = ReturnType<typeof vi.fn>;

interface MountedBridge {
  wrapper: ReturnType<typeof mount>;
  container: HTMLElement;
  bridge: ReportHtmlBridge;
  frame: HTMLIFrameElement;
  post: Post;
}

/**
 * Mounts the composable in the component that owns the iframe, because it
 * registers a window listener and a scope disposal. The iframe's own
 * `postMessage` is replaced so the test can read what the parent sends without
 * jsdom trying to deliver it to the child document.
 */
function mountBridge(handlers: ReportHtmlBridgeHandlers = {}): MountedBridge {
  let bridge!: ReportHtmlBridge;
  // jsdom only creates an iframe's contentWindow once the frame is in the
  // document, and the composable talks to that window.
  const container = document.createElement("div");
  document.body.appendChild(container);
  const wrapper = mount(
    defineComponent({
      setup() {
        bridge = useReportHtmlBridge(handlers);
        return {
          setFrame: (element: Element | null) => {
            bridge.iframeRef.value = element as HTMLIFrameElement | null;
          },
        };
      },
      template: '<iframe :ref="setFrame" data-test="frame" title="report" />',
    }),
    { attachTo: container }
  );
  const frame = wrapper.get('[data-test="frame"]').element as HTMLIFrameElement;
  const post = vi.fn();
  Object.defineProperty(frame.contentWindow as Window, "postMessage", {
    configurable: true,
    value: post,
  });
  return { wrapper, container, bridge, frame, post };
}

interface Envelope {
  reportBridge: number;
  nonce: string;
  epoch: number;
}

/** The envelope of the most recent parent-to-child message. */
function sentEnvelope(post: Post): Envelope {
  const calls = post.mock.calls;
  const message = calls[calls.length - 1][0] as Record<string, unknown>;
  return {
    reportBridge: 1,
    nonce: String(message.nonce),
    epoch: Number(message.epoch),
  };
}

function sentMessage(post: Post): Record<string, unknown> {
  const calls = post.mock.calls;
  return calls[calls.length - 1][0] as Record<string, unknown>;
}

function emit(
  frame: HTMLIFrameElement,
  data: unknown,
  options: { origin?: string; source?: Window | null } = {}
): void {
  const init: MessageEventInit = {
    data,
    origin: options.origin ?? "null",
    source:
      options.source === undefined
        ? frame.contentWindow
        : (options.source ?? null),
  };
  window.dispatchEvent(new MessageEvent("message", init));
}

function childMessage(
  envelope: Envelope,
  payload: Record<string, unknown>
): Record<string, unknown> {
  return { ...envelope, ...payload };
}

function statePayload(): Record<string, unknown> {
  return {
    type: "state",
    scrollX: 10,
    scrollY: 20,
    docWidth: 800,
    docHeight: 2000,
    viewportWidth: 1024,
    viewportHeight: 768,
  };
}

const mounted: MountedBridge[] = [];

function mountTracked(handlers: ReportHtmlBridgeHandlers = {}): MountedBridge {
  const result = mountBridge(handlers);
  mounted.push(result);
  return result;
}

afterEach(() => {
  for (const { wrapper, container } of mounted.splice(0)) {
    if (wrapper.exists()) {
      wrapper.unmount();
    }
    container.remove();
  }
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("useReportHtmlBridge", () => {
  it("activates the child with a nonce and an epoch, then accepts its state", () => {
    const { bridge, frame, post } = mountTracked();
    bridge.activate();

    expect(post).toHaveBeenCalledTimes(1);
    const activation = sentMessage(post);
    expect(activation).toMatchObject({
      reportBridge: 1,
      nonce: bridge.nonce.value,
      type: "activate",
      epoch: expect.any(Number),
    });
    expect(post.mock.calls[0][1]).toBe("*");

    emit(frame, childMessage(sentEnvelope(post), statePayload()));

    expect(bridge.ready.value).toBe(true);
    expect(bridge.state.value).toEqual({
      scrollX: 10,
      scrollY: 20,
      docWidth: 800,
      docHeight: 2000,
      viewportWidth: 1024,
      viewportHeight: 768,
    });
    bridge.activate();
    expect(sentMessage(post).epoch).not.toBe(activation.epoch);
  });

  it("ignores messages that are not from the activated report document", () => {
    const { bridge, frame, post } = mountTracked();
    bridge.activate();
    const envelope = sentEnvelope(post);

    // Nothing counts before the parent issued an epoch.
    emit(frame, childMessage({ ...envelope, epoch: 0 }, statePayload()));
    expect(bridge.ready.value).toBe(false);

    for (const message of [
      childMessage({ ...envelope, nonce: "other" }, statePayload()),
      childMessage({ ...envelope, reportBridge: 2 }, statePayload()),
      childMessage({ ...envelope, epoch: envelope.epoch + 1 }, statePayload()),
      childMessage(envelope, { ...statePayload(), type: "unknown" }),
    ]) {
      emit(frame, message);
    }
    expect(bridge.ready.value).toBe(false);

    emit(frame, childMessage(envelope, statePayload()), {
      origin: "https://evil.example",
    });
    expect(bridge.ready.value).toBe(false);

    emit(frame, childMessage(envelope, statePayload()), { source: window });
    expect(bridge.ready.value).toBe(false);

    emit(frame, childMessage(envelope, statePayload()));
    expect(bridge.ready.value).toBe(true);
  });

  it("rotates the nonce and epoch for a new document", () => {
    const { bridge, frame, post } = mountTracked();
    bridge.activate();
    const first = sentEnvelope(post);
    emit(frame, childMessage(first, statePayload()));
    expect(bridge.ready.value).toBe(true);

    bridge.reset();
    expect(bridge.nonce.value).not.toBe(first.nonce);
    expect(bridge.ready.value).toBe(false);
    expect(bridge.state.value).toBeUndefined();

    // The old document's next message is no longer trusted.
    emit(frame, childMessage(first, statePayload()));
    expect(bridge.ready.value).toBe(false);

    bridge.activate();
    const second = sentEnvelope(post);
    expect(second.nonce).toBe(bridge.nonce.value);
    emit(frame, childMessage(second, statePayload()));
    expect(bridge.ready.value).toBe(true);
  });

  it("coerces and zeroes a malformed state payload", () => {
    const { bridge, frame, post } = mountTracked();
    bridge.activate();
    emit(
      frame,
      childMessage(sentEnvelope(post), {
        type: "state",
        scrollX: "ten",
        scrollY: Number.NaN,
        docWidth: Number.POSITIVE_INFINITY,
        docHeight: 30,
        viewportWidth: null,
        viewportHeight: 40,
      })
    );
    expect(bridge.state.value).toEqual({
      scrollX: 0,
      scrollY: 0,
      docWidth: 0,
      docHeight: 30,
      viewportWidth: 0,
      viewportHeight: 40,
    });
  });

  it("reports a normalized, truncated selection and its clearing", () => {
    const onSelection = vi.fn();
    const onSelectionCleared = vi.fn();
    const { bridge, frame, post } = mountTracked({
      onSelection,
      onSelectionCleared,
    });
    bridge.activate();
    const envelope = sentEnvelope(post);

    emit(
      frame,
      childMessage(envelope, {
        type: "selection",
        quote: `  ${"a".repeat(600)} \n `,
        x: 1,
        y: 2,
        w: 3,
        h: 4,
      })
    );
    expect(onSelection).toHaveBeenCalledTimes(1);
    const selection = onSelection.mock.calls[0][0];
    expect(selection.quote).toHaveLength(500);
    expect(selection.quote).toBe("a".repeat(500));
    expect(selection.rect).toEqual({ x: 1, y: 2, w: 3, h: 4 });
    // A selection that carried no path anchors on the quote alone.
    expect(selection.path).toBe("");

    // An empty quote is not a selection the page can anchor.
    emit(frame, childMessage(envelope, { type: "selection", quote: "  " }));
    expect(onSelection).toHaveBeenCalledTimes(1);

    emit(frame, childMessage(envelope, { type: "selection-cleared" }));
    expect(onSelectionCleared).toHaveBeenCalledTimes(1);
  });

  it("keeps only a selector-shaped selection path", () => {
    const onSelection = vi.fn();
    const { bridge, frame, post } = mountTracked({ onSelection });
    bridge.activate();
    const envelope = sentEnvelope(post);
    const select = (path: unknown) =>
      emit(
        frame,
        childMessage(envelope, {
          type: "selection",
          quote: "total revenue",
          path,
          x: 1,
          y: 2,
          w: 3,
          h: 4,
        })
      );

    select("body > div:nth-of-type(2) > p:nth-of-type(1)");
    expect(onSelection.mock.calls[0][0].path).toBe(
      "body > div:nth-of-type(2) > p:nth-of-type(1)"
    );

    // Not a path the child could have generated, or longer than the protocol:
    // the page anchors on the quote alone rather than passing it to a selector.
    select('body > p[data-x="1"]; background:url(x)');
    expect(onSelection.mock.calls[1][0].path).toBe("");
    select("div".repeat(1025));
    expect(onSelection.mock.calls[2][0].path).toBe("");
    select(42);
    expect(onSelection.mock.calls[3][0].path).toBe("");
  });

  it("locates a quote and resolves null when the child misses or is silent", async () => {
    const { wrapper, bridge, frame, post } = mountTracked();
    bridge.activate();
    const envelope = sentEnvelope(post);

    const found = bridge.locate("  weekly   quality ", 100);
    const request = sentMessage(post);
    expect(request).toMatchObject({
      type: "locate",
      quote: "weekly quality",
      nearY: 100,
    });
    emit(
      frame,
      childMessage(envelope, {
        type: "located",
        requestId: request.requestId,
        x: 10,
        y: 20,
        w: 30,
        h: 40,
      })
    );
    await expect(found).resolves.toEqual({ x: 10, y: 20, w: 30, h: 40 });

    const missed = bridge.locate("missing quote");
    expect(sentMessage(post)).not.toHaveProperty("nearY");
    emit(
      frame,
      childMessage(envelope, {
        type: "located",
        requestId: sentMessage(post).requestId,
        x: -1,
        y: 0,
        w: 0,
        h: 0,
      })
    );
    await expect(missed).resolves.toBeNull();

    // A reply with no request id cannot resolve anything.
    emit(
      frame,
      childMessage(envelope, { type: "located", requestId: 7, x: 1 })
    );

    vi.useFakeTimers();
    const timedOut = bridge.locate("silent");
    await vi.advanceTimersByTimeAsync(3000);
    await expect(timedOut).resolves.toBeNull();
    vi.useRealTimers();

    const pending = bridge.locate("still pending");
    wrapper.unmount();
    await expect(pending).resolves.toBeNull();
  });

  it("forwards a locate path only when it survived validation", async () => {
    const { bridge, frame, post } = mountTracked();
    bridge.activate();
    const envelope = sentEnvelope(post);

    const found = bridge.locate(
      "total revenue",
      100,
      "body > div:nth-of-type(2) > p:nth-of-type(1)"
    );
    const request = sentMessage(post);
    expect(request).toMatchObject({
      type: "locate",
      quote: "total revenue",
      nearY: 100,
      path: "body > div:nth-of-type(2) > p:nth-of-type(1)",
    });
    emit(
      frame,
      childMessage(envelope, {
        type: "located",
        requestId: request.requestId,
        x: 10,
        y: 20,
        w: 30,
        h: 40,
      })
    );
    await expect(found).resolves.toEqual({ x: 10, y: 20, w: 30, h: 40 });

    // A path the child could never have sent is not forwarded at all, so the
    // child falls back to its text search.
    const malformed = bridge.locate(
      "total revenue",
      100,
      "body > p; background:url(x)"
    );
    expect(sentMessage(post)).not.toHaveProperty("path");
    emit(
      frame,
      childMessage(envelope, {
        type: "located",
        requestId: sentMessage(post).requestId,
        x: -1,
        y: 0,
        w: 0,
        h: 0,
      })
    );
    await expect(malformed).resolves.toBeNull();

    const absent = bridge.locate("total revenue");
    expect(sentMessage(post)).not.toHaveProperty("path");
    emit(
      frame,
      childMessage(envelope, {
        type: "located",
        requestId: sentMessage(post).requestId,
        x: -1,
        y: 0,
        w: 0,
        h: 0,
      })
    );
    await expect(absent).resolves.toBeNull();
  });

  it("resolves whenReady only once the document answers activation", async () => {
    const { bridge, frame, post } = mountTracked();
    const pending = bridge.whenReady();
    let settled = false;
    void pending.then(() => {
      settled = true;
    });
    // Activation was never issued: the child would ignore a locate anyway.
    await Promise.resolve();
    expect(settled).toBe(false);
    bridge.activate();
    const envelope = sentEnvelope(post);
    await Promise.resolve();
    expect(settled).toBe(false);
    emit(frame, childMessage(envelope, statePayload()));
    await expect(pending).resolves.toBe(true);

    // Already ready: the next call resolves without waiting for a message.
    await expect(bridge.whenReady()).resolves.toBe(true);

    vi.useFakeTimers();
    bridge.reset();
    const timedOut = bridge.whenReady(1000);
    await vi.advanceTimersByTimeAsync(1000);
    await expect(timedOut).resolves.toBe(false);
  });

  it("opens a link only through the scheme allow list", () => {
    const open = vi.spyOn(window, "open").mockImplementation(() => null);
    const { bridge, frame, post } = mountTracked();
    bridge.activate();
    const envelope = sentEnvelope(post);

    emit(
      frame,
      childMessage(envelope, {
        type: "link-clicked",
        href: "https://example.com/report",
        text: "  the source  ",
      })
    );
    expect(open).toHaveBeenCalledWith(
      "https://example.com/report",
      "_blank",
      "noopener,noreferrer"
    );

    emit(
      frame,
      childMessage(envelope, {
        type: "link-clicked",
        href: "javascript:alert(1)",
        text: "bad",
      })
    );
    expect(open).toHaveBeenCalledTimes(1);
  });

  it("leaves link handling to the viewer when it supplies a handler", () => {
    const open = vi.spyOn(window, "open").mockImplementation(() => null);
    const onLinkClicked = vi.fn();
    const { bridge, frame, post } = mountTracked({ onLinkClicked });
    bridge.activate();

    emit(
      frame,
      childMessage(sentEnvelope(post), {
        type: "link-clicked",
        href: "mailto:owner@example.com",
        text: "mail",
      })
    );
    expect(onLinkClicked).toHaveBeenCalledWith({
      href: "mailto:owner@example.com",
      text: "mail",
    });
    expect(open).not.toHaveBeenCalled();
  });

  it("reports Escape and scrolls in content coordinates", () => {
    const onEsc = vi.fn();
    const { bridge, frame, post } = mountTracked({ onEsc });
    bridge.activate();
    const envelope = sentEnvelope(post);

    emit(frame, childMessage(envelope, { type: "esc" }));
    expect(onEsc).toHaveBeenCalledTimes(1);

    bridge.scrollTo(12, Number.NaN);
    expect(sentMessage(post)).toMatchObject({
      type: "scroll-to",
      x: 12,
      y: 0,
    });
  });

  it("never throws when the iframe is gone", async () => {
    const { bridge, post } = mountTracked();
    bridge.iframeRef.value = null;

    expect(() => bridge.activate()).not.toThrow();
    expect(() => bridge.scrollTo(1, 2)).not.toThrow();
    await expect(bridge.locate("quote")).resolves.toBeNull();
    expect(post).not.toHaveBeenCalled();

    const { bridge: mountedBridge, frame } = mountTracked();
    mountedBridge.activate();
    const target = frame.contentWindow as Window;
    Object.defineProperty(target, "postMessage", {
      configurable: true,
      value: vi.fn(() => {
        throw new Error("the child document is gone");
      }),
    });
    expect(() => mountedBridge.activate()).not.toThrow();
  });
});

describe("report link scheme", () => {
  it("allows only absolute http, https and mailto URLs", () => {
    expect(isAllowedReportLink("https://example.com")).toBe(true);
    expect(isAllowedReportLink("http://example.com")).toBe(true);
    expect(isAllowedReportLink("mailto:owner@example.com")).toBe(true);
    expect(isAllowedReportLink("javascript:alert(1)")).toBe(false);
    expect(isAllowedReportLink("data:text/html,<p>x</p>")).toBe(false);
    expect(isAllowedReportLink("http://[")).toBe(false);
    // A report is a self-contained file: a relative href has no base in the app,
    // and resolving it against the page would open the SPA itself.
    expect(isAllowedReportLink("report.html")).toBe(false);
    expect(isAllowedReportLink("//example.com/x")).toBe(false);
    expect(isAllowedReportLink("")).toBe(false);
    expect(isAllowedReportLink("   ")).toBe(false);
  });

  it("refuses a disallowed href and reports a blocked popup", () => {
    const open = vi.spyOn(window, "open").mockImplementation(() => null);
    expect(openReportLink("data:text/html,x")).toBe(false);
    expect(open).not.toHaveBeenCalled();
    // An allowed link whose popup the browser refuses returns false so the page
    // can tell the reader instead of failing silently.
    expect(openReportLink("https://example.com/x")).toBe(false);
    expect(open).toHaveBeenCalledWith(
      "https://example.com/x",
      "_blank",
      "noopener,noreferrer"
    );

    open.mockImplementation(() => ({}) as Window);
    expect(openReportLink("https://example.com/x")).toBe(true);
  });
});
