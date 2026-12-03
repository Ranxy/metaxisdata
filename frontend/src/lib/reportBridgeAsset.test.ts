import { describe, expect, it } from "vitest";
import {
  REPORT_BRIDGE_CHILD_MESSAGES,
  REPORT_BRIDGE_MARKER,
  REPORT_BRIDGE_MAX_HREF,
  REPORT_BRIDGE_MAX_PATH,
  REPORT_BRIDGE_MAX_QUOTE,
  REPORT_BRIDGE_MAX_TEXT,
  REPORT_BRIDGE_PARENT_MESSAGES,
} from "@/composables/useReportHtmlBridge";
import bridgeSource from "../../public/report-bridge.js?raw";

/**
 * Protocol-drift guard for the one asset neither TypeScript nor the bundler
 * checks: `public/report-bridge.js` is served as-is, so a parent-side rename or a
 * child-side typo would otherwise show up only as a bridge that silently says
 * nothing. The parent's message lists are the source; this test reads the child
 * source and requires it to speak exactly those types, and to keep the guards
 * that make its messages trustworthy.
 */
describe("report bridge asset", () => {
  it("sends and accepts every message type the parent knows", () => {
    for (const type of [
      ...REPORT_BRIDGE_PARENT_MESSAGES,
      ...REPORT_BRIDGE_CHILD_MESSAGES,
    ]) {
      expect(bridgeSource).toContain(`"${type}"`);
    }
  });

  it("carries the marker, nonce, epoch and mode contract", () => {
    expect(bridgeSource).toContain("data.reportBridge");
    expect(bridgeSource).toContain("data.nonce !== nonce");
    expect(bridgeSource).toContain("data.epoch !== epoch");
    expect(bridgeSource).toContain('data.type === "activate"');
    expect(bridgeSource).toContain("document.currentScript");
    expect(bridgeSource).toContain("dataset.nonce");
    expect(bridgeSource).toContain("dataset.mode");
    expect(bridgeSource).toContain('"full"');
    expect(bridgeSource).toContain('"readonly"');
    expect(bridgeSource).toContain("window.parent === window");
    expect(bridgeSource).toContain("window.parent.postMessage");
  });

  it("bounds every payload it forwards", () => {
    expect(bridgeSource).toContain(`MAX_QUOTE = ${REPORT_BRIDGE_MAX_QUOTE}`);
    expect(bridgeSource).toContain(`MAX_HREF = ${REPORT_BRIDGE_MAX_HREF}`);
    expect(bridgeSource).toContain(`MAX_TEXT = ${REPORT_BRIDGE_MAX_TEXT}`);
    expect(bridgeSource).toContain(`MAX_PATH = ${REPORT_BRIDGE_MAX_PATH}`);
    expect(bridgeSource).toContain("MAX_LOCATE_NODES = 5000");
    expect(bridgeSource).toContain("truncate(");
    expect(bridgeSource).toContain("normalizeText(");
  });

  it("intercepts links and Escape in both modes", () => {
    expect(bridgeSource).toContain('target.closest("a[href], area[href]")');
    expect(bridgeSource).toContain("event.preventDefault()");
    expect(bridgeSource).toContain("event.stopPropagation()");
    expect(bridgeSource).toContain('event.key === "Escape"');
  });

  it("scrolls a same-document fragment inside the report", () => {
    // A srcdoc document resolves "#id" against the parent page's URL, so a link the
    // browser follows replaces the report with the app shell; the child scrolls the
    // target itself instead.
    expect(bridgeSource).toContain('href.charAt(0) === "#"');
    expect(bridgeSource).toContain("scrollToFragment(href)");
    expect(bridgeSource).toContain("document.getElementById(id)");
    expect(bridgeSource).toContain("decodeURIComponent(");
    expect(bridgeSource).toContain('scrollIntoView({ block: "start" })');
  });

  it("locates with a bounded element walk and content coordinates", () => {
    expect(bridgeSource).toContain("document.createTreeWalker");
    expect(bridgeSource).toContain("NodeFilter.SHOW_ELEMENT");
    expect(bridgeSource).toContain("minimalContainers(");
    expect(bridgeSource).toContain("getBoundingClientRect()");
    expect(bridgeSource).toContain("scrollX()");
    expect(bridgeSource).toContain("scrollY()");
  });

  it("records and reuses a selection's element path without trusting it", () => {
    // The selection carries the path from body to the selected element...
    expect(bridgeSource).toContain('" > "');
    expect(bridgeSource).toContain(":nth-of-type(");
    expect(bridgeSource).toContain("path: elementPath(");
    // ...and a locate resolves it only inside the sandbox, never throwing on a
    // selector the parent supplied.
    expect(bridgeSource).toContain("document.querySelector(path)");
    expect(bridgeSource).toContain("locateByPath(data.path, data.quote)");
    expect(bridgeSource).toContain("locateByPath(path, quote)");
  });

  it("streams geometry after activation only", () => {
    expect(bridgeSource).toContain("requestAnimationFrame");
    expect(bridgeSource).toContain("MutationObserver");
    expect(bridgeSource).toContain(
      "if (!activated || window.parent === window)"
    );
  });

  it("parses as a standalone script with no bundler imports", () => {
    expect(() => new Function(bridgeSource)).not.toThrow();
    expect(bridgeSource).toContain("(function () {");
    expect(bridgeSource).not.toMatch(/^\s*(import|export)\s/m);
    expect(REPORT_BRIDGE_MARKER).toBe(1);
  });
});
