/**
 * Browser harness for `scripts/verify-report-bridge.mjs`.
 *
 * jsdom has no layout, no opaque-origin sandboxed iframe and no real text
 * selection, so the one path it cannot cover is the HTML report's bridge:
 * select a quote inside the report → an anchor; locate a quote → a highlight
 * box in the parent overlay. This module mounts the real `HtmlReportViewer`
 * under the same CSP the app serves (`e2e/report-bridge.html`) and publishes a
 * small API the DevTools-driven script calls. It is development tooling, not
 * part of the shipped bundle: nothing imports it and `index.html` is the only
 * Vite entry.
 */

import { type ComponentPublicInstance, createApp, h, nextTick, ref } from "vue";
import HtmlReportViewer from "@/components/report/HtmlReportViewer.vue";
import type {
  ReportHtmlRect,
  ReportHtmlSelection,
  ReportHtmlViewState,
} from "@/composables/useReportHtmlBridge";
import { i18n } from "@/locales";

/** The report body the harness renders; a static document like any upload. */
const FIXTURE = `<!doctype html>
<html lang="en">
  <head><meta charset="utf-8" /><title>Weekly quality</title></head>
  <body>
    <h1>Weekly quality summary</h1>
    <p>The pipeline ran on schedule.</p>
    <h2>Findings</h2>
    <p id="target">Null rate on orders.customer_id fell to two percent.</p>
    <p>Freshness on the inventory feed is still outside the agreed window.</p>
    <p><a href="#next-steps">Jump to next steps</a></p>
    <h2>Next steps</h2>
    <p id="next-steps">Retire the legacy duplicate rule and re-run the profile tomorrow.</p>
    <h2>Repeats</h2>
    <p id="duplicate-first">The same sentence appears twice in this report.</p>
    <p id="duplicate-second">The same sentence appears twice in this report.</p>
  </body>
</html>`;

/** The text the driver selects and then locates, kept beside the fixture. */
const QUOTES = {
  selection: "Null rate on orders.customer_id fell to two percent.",
  locate: "Freshness on the inventory feed is still outside the agreed window.",
  duplicate: "The same sentence appears twice in this report.",
};

/** What the driver reads through `window.__reportBridgeHarness`. */
interface ReportBridgeHarness {
  /** True once the bridge answered the parent's activation with a state message. */
  ready: () => boolean;
  /** Every selection message the viewer emitted, in order. */
  selections: () => ReportHtmlSelection[];
  /** Whether the viewer forwarded a collapsed selection. */
  cleared: () => boolean;
  /**
   * Locate a quote, optionally narrowed to the element path a selection
   * recorded, and return both the bridge answer and the drawn box.
   */
  locate: (
    quote: string,
    path?: string
  ) => Promise<{
    rect: ReportHtmlRect | null;
    box: { width: number; height: number } | null;
  }>;
  quotes: typeof QUOTES;
}

declare global {
  interface Window {
    __reportBridgeHarness?: ReportBridgeHarness;
  }
}

/** The viewer's exposed surface, as the page's own template ref sees it. */
interface HtmlViewerApi {
  state?: ReportHtmlViewState;
  locate: (
    quote: string,
    nearY?: number,
    path?: string
  ) => Promise<ReportHtmlRect | null>;
}

const selections = ref<ReportHtmlSelection[]>([]);
const cleared = ref(false);
const highlight = ref<ReportHtmlRect>();
const viewer = ref<HtmlViewerApi>();

function bindViewer(element: Element | ComponentPublicInstance | null): void {
  viewer.value =
    element === null ? undefined : (element as unknown as HtmlViewerApi);
}

/** One animation frame, so the overlay's box is laid out before it is measured. */
function nextFrame(): Promise<void> {
  return new Promise((resolve) => {
    requestAnimationFrame(() => resolve());
  });
}

async function locate(
  quote: string,
  path = ""
): Promise<{
  rect: ReportHtmlRect | null;
  box: { width: number; height: number } | null;
}> {
  const target = viewer.value;
  if (target === undefined) {
    return { rect: null, box: null };
  }
  const rect = (await target.locate(quote, undefined, path)) ?? null;
  if (rect !== null) {
    highlight.value = rect;
    await nextTick();
    await nextFrame();
  }
  const overlay = document.querySelector<HTMLElement>(
    "[data-report-highlight]"
  );
  const bounds = overlay?.getBoundingClientRect();
  return {
    rect,
    box:
      bounds === undefined
        ? null
        : { width: bounds.width, height: bounds.height },
  };
}

const app = createApp({
  name: "ReportBridgeHarness",
  setup() {
    return () =>
      h(HtmlReportViewer, {
        ref: bindViewer,
        class: "h-full",
        title: "Weekly quality summary",
        annotate: true,
        highlight: highlight.value,
        cacheKey: "report-bridge-harness",
        loadContent: () =>
          Promise.resolve({
            bytes: new TextEncoder().encode(FIXTURE),
            contentType: "text/html",
          }),
        onSelection: (selection: ReportHtmlSelection) => {
          selections.value.push(selection);
        },
        onSelectionCleared: () => {
          cleared.value = true;
        },
      });
  },
});
app.use(i18n);

const mountPoint = document.getElementById("app");
if (mountPoint !== null) {
  app.mount(mountPoint);
}

window.__reportBridgeHarness = {
  ready: () => viewer.value?.state !== undefined,
  selections: () =>
    selections.value.map((selection) => ({
      quote: selection.quote,
      path: selection.path,
      rect: {
        x: selection.rect.x,
        y: selection.rect.y,
        w: selection.rect.w,
        h: selection.rect.h,
      },
    })),
  cleared: () => cleared.value,
  locate,
  quotes: QUOTES,
};
