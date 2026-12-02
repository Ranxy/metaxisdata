import { getCurrentScope, onScopeDispose, type Ref, ref, watch } from "vue";

/**
 * The parent half of the report HTML bridge.
 *
 * The child (`public/report-bridge.js`, loaded as a same-origin script inside the
 * report's sandboxed srcdoc iframe) has an opaque origin. A per-open nonce and a
 * per-activation epoch tell its messages apart from another document's and from
 * a previous activation; the parent validates source, origin, marker, nonce,
 * epoch and every payload before using a word of it, because a report document
 * is untrusted data even when the publish path already refused scripts.
 */

/** Every bridge message carries it; the value is protocol, not a secret. */
export const REPORT_BRIDGE_MARKER = 1;
/** What the child may send the parent. */
export const REPORT_BRIDGE_CHILD_MESSAGES = [
  "state",
  "selection",
  "selection-cleared",
  "located",
  "link-clicked",
  "esc",
] as const;
/** What the parent may send the child. */
export const REPORT_BRIDGE_PARENT_MESSAGES = [
  "activate",
  "locate",
  "scroll-to",
] as const;

export const REPORT_BRIDGE_MAX_QUOTE = 500;
export const REPORT_BRIDGE_MAX_HREF = 4097;
export const REPORT_BRIDGE_MAX_TEXT = 200;
export const REPORT_BRIDGE_MAX_PATH = 1024;

const MAX_REQUEST_ID = 64;
const LOCATE_TIMEOUT_MS = 3000;
/**
 * The child builds its CSS path from tag names, `:nth-of-type(...)` and ` > `,
 * so anything outside this set did not come from it and is dropped rather than
 * passed on to a selector.
 */
const PATH_PATTERN = /^[A-Za-z0-9 >:#.()[\]_*+~="'-]*$/;
const LINK_PROTOCOLS: ReadonlySet<string> = new Set([
  "http:",
  "https:",
  "mailto:",
]);

export interface ReportHtmlViewState {
  scrollX: number;
  scrollY: number;
  docWidth: number;
  docHeight: number;
  viewportWidth: number;
  viewportHeight: number;
}

/** A rectangle in the report document's own coordinates. */
export interface ReportHtmlRect {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface ReportHtmlSelection {
  quote: string;
  rect: ReportHtmlRect;
  /**
   * A CSS path from `body` to the element holding the quote, bounded by
   * {@link REPORT_BRIDGE_MAX_PATH}; "" when the child found none.
   */
  path: string;
}

export interface ReportHtmlLink {
  href: string;
  text: string;
}

/** What the viewer reacts to; every handler is optional. */
export interface ReportHtmlBridgeHandlers {
  onState?: (state: ReportHtmlViewState) => void;
  onSelection?: (selection: ReportHtmlSelection) => void;
  onSelectionCleared?: () => void;
  onLinkClicked?: (link: ReportHtmlLink) => void;
  onEsc?: () => void;
}

export interface ReportHtmlBridge {
  /** Bound to the report iframe through `ref="iframeRef"`. */
  iframeRef: Ref<HTMLIFrameElement | null>;
  /** The per-open secret to put into the srcdoc; rotate with {@link reset}. */
  nonce: Ref<string>;
  /** Whether the child answered the last activation with a state message. */
  ready: Ref<boolean>;
  /** The last reported geometry, for annotation overlays in later phases. */
  state: Ref<ReportHtmlViewState | undefined>;
  /** Called from the iframe's `load` event: issue an epoch and activate. */
  activate: () => void;
  /**
   * Resolves true once the current document answered activation, else false
   * after `timeoutMs`. A caller that needs the bridge (a deep link) must wait for
   * this instead of posting before activation, when the child ignores everything.
   */
  whenReady: (timeoutMs?: number) => Promise<boolean>;
  /** Rotate the nonce and epoch for a new document; drops pending locates. */
  reset: () => void;
  /**
   * Locate a quote in the report; resolves null when missing or timed out. An
   * optional `path` narrows the search to the element the selection was made in,
   * which is what picks the right occurrence of a repeated quote.
   */
  locate: (
    quote: string,
    nearY?: number,
    path?: string
  ) => Promise<ReportHtmlRect | null>;
  /** Scroll the report document to content coordinates. */
  scrollTo: (x: number, y: number) => void;
}

/** A per-open token matching the srcdoc builder's `[A-Za-z0-9_-]{1,64}`. */
function randomToken(): string {
  const bytes = new Uint8Array(16);
  window.crypto.getRandomValues(bytes);
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join(
    ""
  );
}

let epochCounter = 0;

function nextEpoch(): number {
  epochCounter += 1;
  return epochCounter;
}

function normalizeText(value: unknown): string {
  if (value === null || value === undefined) {
    return "";
  }
  return String(value).replace(/\s+/g, " ").trim();
}

function finiteNumber(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

/** A bridge path, or "" when it is missing, oversized or not selector-shaped. */
function normalizePath(value: unknown): string {
  if (typeof value !== "string" || value === "") {
    return "";
  }
  if (value.length > REPORT_BRIDGE_MAX_PATH || !PATH_PATTERN.test(value)) {
    return "";
  }
  return value;
}

/** Whether the page may open `href` itself instead of the report navigating. */
export function isAllowedReportLink(href: string): boolean {
  const trimmed = href.trim();
  // A fragment is the report's own in-document navigation; the child handles it
  // without asking the parent, and opening it in a tab would be a duplicate.
  // An empty href is not a destination either.
  if (trimmed === "" || trimmed.startsWith("#")) {
    return false;
  }
  try {
    // Absolute only: a report is a self-contained file, so a relative href has no
    // base in the app and resolving it here would open the SPA's own page (or a
    // 404) in a new tab.
    return LINK_PROTOCOLS.has(new URL(trimmed).protocol);
  } catch {
    return false;
  }
}

/**
 * Opens an external report link in a new tab. Returns false for a scheme the
 * allow list refuses (`javascript:`, `data:`, a protocol-relative oddity), which
 * the caller can turn into a quiet no-op.
 */
export function openReportLink(href: string): boolean {
  if (!isAllowedReportLink(href)) {
    return false;
  }
  // The call happens in a message handler, not inside the click's own task, so a
  // browser with a strict popup blocker can refuse it; the caller tells the reader
  // instead of leaving the click silent.
  return window.open(href, "_blank", "noopener,noreferrer") !== null;
}

interface PendingLocate {
  resolve: (rect: ReportHtmlRect | null) => void;
  timer: ReturnType<typeof setTimeout>;
}

export function useReportHtmlBridge(
  handlers: ReportHtmlBridgeHandlers = {}
): ReportHtmlBridge {
  const iframeRef = ref<HTMLIFrameElement | null>(null);
  const nonce = ref(randomToken());
  const ready = ref(false);
  const state = ref<ReportHtmlViewState>();

  let epoch = 0;
  let requestSequence = 0;
  const pendingLocates = new Map<string, PendingLocate>();

  function frameWindow(): Window | null {
    const frame = iframeRef.value;
    if (!frame) {
      return null;
    }
    return frame.contentWindow ?? null;
  }

  function send(payload: Record<string, unknown>): boolean {
    const target = frameWindow();
    if (!target) {
      return false;
    }
    try {
      target.postMessage(
        {
          reportBridge: REPORT_BRIDGE_MARKER,
          nonce: nonce.value,
          epoch,
          ...payload,
        },
        "*"
      );
      return true;
    } catch {
      return false;
    }
  }

  function drainPendingLocates(): void {
    for (const pending of pendingLocates.values()) {
      clearTimeout(pending.timer);
      pending.resolve(null);
    }
    pendingLocates.clear();
  }

  function handleState(data: Record<string, unknown>): void {
    const next: ReportHtmlViewState = {
      scrollX: finiteNumber(data.scrollX),
      scrollY: finiteNumber(data.scrollY),
      docWidth: finiteNumber(data.docWidth),
      docHeight: finiteNumber(data.docHeight),
      viewportWidth: finiteNumber(data.viewportWidth),
      viewportHeight: finiteNumber(data.viewportHeight),
    };
    ready.value = true;
    state.value = next;
    handlers.onState?.(next);
  }

  function handleSelection(data: Record<string, unknown>): void {
    const quote = normalizeText(data.quote).slice(0, REPORT_BRIDGE_MAX_QUOTE);
    if (quote === "") {
      return;
    }
    handlers.onSelection?.({
      quote,
      rect: {
        x: finiteNumber(data.x),
        y: finiteNumber(data.y),
        w: finiteNumber(data.w),
        h: finiteNumber(data.h),
      },
      path: normalizePath(data.path),
    });
  }

  function handleLocated(data: Record<string, unknown>): void {
    const requestId =
      typeof data.requestId === "string"
        ? data.requestId.slice(0, MAX_REQUEST_ID)
        : "";
    const pending = pendingLocates.get(requestId);
    if (!pending) {
      return;
    }
    pendingLocates.delete(requestId);
    clearTimeout(pending.timer);
    const x = finiteNumber(data.x);
    pending.resolve(
      x < 0
        ? null
        : {
            x,
            y: finiteNumber(data.y),
            w: finiteNumber(data.w),
            h: finiteNumber(data.h),
          }
    );
  }

  function handleLinkClicked(data: Record<string, unknown>): void {
    const href = String(data.href ?? "").slice(0, REPORT_BRIDGE_MAX_HREF);
    if (!isAllowedReportLink(href)) {
      return;
    }
    const link: ReportHtmlLink = {
      href,
      text: normalizeText(data.text).slice(0, REPORT_BRIDGE_MAX_TEXT),
    };
    if (handlers.onLinkClicked) {
      handlers.onLinkClicked(link);
      return;
    }
    openReportLink(href);
  }

  function handleMessage(event: MessageEvent): void {
    if (event.source !== frameWindow()) {
      return;
    }
    // A sandboxed srcdoc iframe without allow-same-origin has the opaque origin
    // "null"; anything else did not come from the report we opened.
    if (event.origin !== "null") {
      return;
    }
    const data = event.data as Record<string, unknown> | null;
    if (
      !data ||
      typeof data !== "object" ||
      data.reportBridge !== REPORT_BRIDGE_MARKER ||
      data.nonce !== nonce.value ||
      // Epoch 0 is "not activated": nothing from the child counts before the
      // parent issued one, so a fresh document cannot talk first.
      epoch === 0 ||
      data.epoch !== epoch
    ) {
      return;
    }

    switch (data.type) {
      case "state":
        handleState(data);
        break;
      case "selection":
        handleSelection(data);
        break;
      case "selection-cleared":
        handlers.onSelectionCleared?.();
        break;
      case "located":
        handleLocated(data);
        break;
      case "link-clicked":
        handleLinkClicked(data);
        break;
      case "esc":
        handlers.onEsc?.();
        break;
      default:
        break;
    }
  }

  function activate(): void {
    if (!frameWindow()) {
      return;
    }
    epoch = nextEpoch();
    send({ type: "activate" });
  }

  function reset(): void {
    nonce.value = randomToken();
    epoch = 0;
    ready.value = false;
    state.value = undefined;
    drainPendingLocates();
  }

  function whenReady(timeoutMs = 5000): Promise<boolean> {
    if (ready.value) {
      return Promise.resolve(true);
    }
    return new Promise((resolve) => {
      const stop = watch(ready, (isReady) => {
        if (!isReady) {
          return;
        }
        stop();
        clearTimeout(timer);
        resolve(true);
      });
      const timer = setTimeout(() => {
        stop();
        resolve(false);
      }, timeoutMs);
    });
  }

  function locate(
    quote: string,
    nearY = Number.NaN,
    path = ""
  ): Promise<ReportHtmlRect | null> {
    const needle = normalizeText(quote).slice(0, REPORT_BRIDGE_MAX_QUOTE);
    const targetPath = normalizePath(path);
    if (needle === "" || !frameWindow()) {
      return Promise.resolve(null);
    }
    requestSequence += 1;
    const requestId = `locate-${requestSequence}`;
    return new Promise((resolve) => {
      const timer = setTimeout(() => {
        pendingLocates.delete(requestId);
        resolve(null);
      }, LOCATE_TIMEOUT_MS);
      pendingLocates.set(requestId, { resolve, timer });
      const sent = send({
        type: "locate",
        requestId,
        quote: needle,
        ...(Number.isFinite(nearY) ? { nearY } : {}),
        ...(targetPath === "" ? {} : { path: targetPath }),
      });
      if (!sent) {
        pendingLocates.delete(requestId);
        clearTimeout(timer);
        resolve(null);
      }
    });
  }

  function scrollTo(x: number, y: number): void {
    send({
      type: "scroll-to",
      x: Number.isFinite(x) ? x : 0,
      y: Number.isFinite(y) ? y : 0,
    });
  }

  window.addEventListener("message", handleMessage);

  if (getCurrentScope()) {
    onScopeDispose(() => {
      window.removeEventListener("message", handleMessage);
      drainPendingLocates();
    });
  }

  return {
    iframeRef,
    nonce,
    ready,
    state,
    activate,
    whenReady,
    reset,
    locate,
    scrollTo,
  };
}
