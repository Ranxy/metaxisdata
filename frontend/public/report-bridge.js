/*
 * The child half of the report bridge.
 *
 * An HTML report is rendered in a sandboxed srcdoc iframe (sandbox="allow-scripts",
 * opaque origin), so the report document cannot reach the page that opened it.
 * This script is the only script the report runs: the app serves it same-origin,
 * the inherited `script-src 'self'` allows it, and the parent injected it into
 * the report with a per-open nonce and a mode.
 *
 * Everything the parent sends is validated (marker, nonce, epoch) and nothing is
 * sent before an `activate` arrives, so a document that navigated itself away
 * cannot speak for the original. The parent treats every message as untrusted
 * data; this side only forwards geometry, selections, locate results, link
 * clicks and Escape.
 *
 * Plain IIFE on purpose: the asset is served as-is from `public/`, outside the
 * SPA's bundler graph, and is shared by the logged-in and (later) public viewers.
 */
(function () {
  "use strict";

  var REPORT_BRIDGE = 1;
  var MAX_QUOTE = 500;
  var MAX_HREF = 4097;
  var MAX_TEXT = 200;
  var MAX_PATH = 1024;
  var MAX_REQUEST_ID = 64;
  var MAX_LOCATE_NODES = 5000;
  var SELECTION_DEBOUNCE_MS = 200;

  var script = document.currentScript;
  var nonce = script && script.dataset ? script.dataset.nonce || "" : "";
  var mode =
    script && script.dataset && script.dataset.mode === "full"
      ? "full"
      : "readonly";

  // Not framed or not the injected script: there is nobody to talk to.
  if (!nonce || window.parent === window || !document.documentElement) {
    return;
  }

  var epoch = 0;
  var activated = false;
  var hadSelection = false;
  var selectionTimer = 0;
  var stateScheduled = false;

  function post(message) {
    if (!activated || window.parent === window) {
      return;
    }
    message.reportBridge = REPORT_BRIDGE;
    message.nonce = nonce;
    message.epoch = epoch;
    try {
      window.parent.postMessage(message, "*");
    } catch {
      // A parent that went away is not an error the report should surface.
    }
  }

  function normalizeText(value) {
    if (value === null || value === undefined) {
      return "";
    }
    return String(value).replace(/\s+/g, " ").trim();
  }

  function truncate(value, limit) {
    return value.length > limit ? value.slice(0, limit) : value;
  }

  function finiteNumber(value, fallback) {
    return typeof value === "number" && Number.isFinite(value)
      ? value
      : fallback;
  }

  function scrollX() {
    return window.scrollX || window.pageXOffset || 0;
  }

  function scrollY() {
    return window.scrollY || window.pageYOffset || 0;
  }

  function docWidth() {
    var root = document.documentElement;
    var body = document.body;
    return Math.max(root ? root.scrollWidth : 0, body ? body.scrollWidth : 0);
  }

  function docHeight() {
    var root = document.documentElement;
    var body = document.body;
    return Math.max(root ? root.scrollHeight : 0, body ? body.scrollHeight : 0);
  }

  function sendState() {
    post({
      type: "state",
      scrollX: scrollX(),
      scrollY: scrollY(),
      docWidth: docWidth(),
      docHeight: docHeight(),
      viewportWidth: window.innerWidth || 0,
      viewportHeight: window.innerHeight || 0,
    });
  }

  // A report is static, but a reflow can still follow a font or a resize. One
  // frame coalesces a burst of scroll/resize/mutation events into one message.
  function scheduleState() {
    if (!activated || stateScheduled) {
      return;
    }
    stateScheduled = true;
    var flush = function () {
      stateScheduled = false;
      sendState();
    };
    if (typeof window.requestAnimationFrame === "function") {
      window.requestAnimationFrame(flush);
    } else {
      window.setTimeout(flush, 16);
    }
  }

  function contentRect(element) {
    var rect = element.getBoundingClientRect();
    if (rect.width === 0 && rect.height === 0) {
      return null;
    }
    return {
      x: rect.left + scrollX(),
      y: rect.top + scrollY(),
      w: rect.width,
      h: rect.height,
    };
  }

  // One segment of the CSS path: the tag and its index among same-tag
  // siblings, which survives a reorder of the other tags around it.
  function elementSegment(element) {
    var tag = String(element.tagName || "").toLowerCase();
    if (tag === "") {
      return "";
    }
    var index = 1;
    var sibling = element.previousElementSibling;
    while (sibling) {
      if (sibling.tagName === element.tagName) {
        index += 1;
      }
      sibling = sibling.previousElementSibling;
    }
    return tag + ":nth-of-type(" + index + ")";
  }

  // The path from `body` to the element, or "" when the document is not a
  // normal element tree. Bounded like every other payload.
  function elementPath(element) {
    if (!document.body || !element) {
      return "";
    }
    if (element === document.body) {
      return "body";
    }
    var segments = [];
    var node = element;
    while (node && node !== document.body) {
      var segment = elementSegment(node);
      if (segment === "") {
        return "";
      }
      segments.unshift(segment);
      node = node.parentElement;
    }
    if (node !== document.body) {
      return "";
    }
    var path = "body";
    for (var i = 0; i < segments.length; i++) {
      path += " > " + segments[i];
    }
    return truncate(path, MAX_PATH);
  }

  // The innermost element whose normalized text holds the quote, walking up from
  // the range's common ancestor. The path to it is what disambiguates a locate
  // when the same quote appears more than once.
  function quoteContainer(range, quote) {
    var node = range.commonAncestorContainer;
    if (node && node.nodeType !== 1) {
      node = node.parentNode;
    }
    while (node) {
      var text = normalizeText(node.textContent);
      if (text !== "" && text.indexOf(quote) !== -1) {
        return node;
      }
      if (node === document.body) {
        break;
      }
      node = node.parentNode;
    }
    return null;
  }

  function reportSelection() {
    if (mode !== "full") {
      return;
    }
    var selection = window.getSelection ? window.getSelection() : null;
    var quote = selection ? normalizeText(selection.toString()) : "";
    if (
      !selection ||
      selection.rangeCount === 0 ||
      selection.isCollapsed ||
      quote === ""
    ) {
      if (hadSelection) {
        hadSelection = false;
        post({ type: "selection-cleared" });
      }
      return;
    }
    var range = selection.getRangeAt(0);
    var rect = contentRect(range);
    if (!rect) {
      return;
    }
    var needle = truncate(quote, MAX_QUOTE);
    hadSelection = true;
    post({
      type: "selection",
      quote: needle,
      path: elementPath(quoteContainer(range, needle)),
      x: rect.x,
      y: rect.y,
      w: rect.w,
      h: rect.h,
    });
  }

  function scheduleSelection() {
    if (mode !== "full") {
      return;
    }
    if (selectionTimer) {
      window.clearTimeout(selectionTimer);
    }
    selectionTimer = window.setTimeout(function () {
      selectionTimer = 0;
      reportSelection();
    }, SELECTION_DEBOUNCE_MS);
  }

  // Keeps the innermost elements that contain the quote, so a match inside a
  // paragraph points at the paragraph rather than the whole body.
  function minimalContainers(candidates) {
    var minimal = [];
    for (var i = 0; i < candidates.length; i++) {
      var nested = false;
      for (var j = 0; j < candidates.length; j++) {
        if (i !== j && candidates[i].contains(candidates[j])) {
          nested = true;
          break;
        }
      }
      if (!nested) {
        minimal.push(candidates[i]);
      }
    }
    return minimal;
  }

  function nearestToY(candidates, nearY) {
    var best = null;
    var bestScore = Infinity;
    var bestLength = Infinity;
    for (var i = 0; i < candidates.length; i++) {
      var element = candidates[i];
      var rect = element.getBoundingClientRect();
      if (rect.width === 0 && rect.height === 0) {
        continue;
      }
      // Without a target Y a locate is a text search: prefer the shortest
      // enclosing element, which is the most specific match.
      var length = normalizeText(element.textContent).length;
      var score = Number.isFinite(nearY)
        ? Math.abs(rect.top + scrollY() + rect.height / 2 - nearY)
        : length;
      if (score < bestScore || (score === bestScore && length < bestLength)) {
        best = element;
        bestScore = score;
        bestLength = length;
      }
    }
    return best;
  }

  function locateQuote(quote, nearY) {
    var needle = truncate(normalizeText(quote), MAX_QUOTE);
    if (needle === "" || !document.body) {
      return null;
    }
    var candidates = [];
    var walker = document.createTreeWalker(
      document.body,
      NodeFilter.SHOW_ELEMENT,
      null
    );
    var visited = 0;
    var node = walker.currentNode;
    while (node && visited < MAX_LOCATE_NODES) {
      visited += 1;
      if (node !== document.body) {
        var text = normalizeText(node.textContent);
        if (text !== "" && text.indexOf(needle) !== -1) {
          candidates.push(node);
        }
      }
      node = walker.nextNode();
    }
    if (candidates.length === 0) {
      return null;
    }
    return nearestToY(minimalContainers(candidates), nearY);
  }

  // A path the parent stored with the anchor short-circuits the text search, but
  // only while it still points at an element holding the quote: the same report
  // may have been rebuilt, and a report is untrusted input even for its own
  // selector, so this runs in a try/catch and the result is only ever measured.
  function locateByPath(path, quote) {
    if (typeof path !== "string" || path === "" || path.length > MAX_PATH) {
      return null;
    }
    var element;
    try {
      element = document.querySelector(path);
    } catch {
      return null;
    }
    if (!element) {
      return null;
    }
    var needle = truncate(normalizeText(quote), MAX_QUOTE);
    if (needle === "") {
      return null;
    }
    var text = normalizeText(element.textContent);
    return text.indexOf(needle) === -1 ? null : element;
  }

  function round(value) {
    return Math.round(value);
  }

  function handleLocate(data) {
    var requestId =
      typeof data.requestId === "string"
        ? truncate(data.requestId, MAX_REQUEST_ID)
        : "";
    if (requestId === "") {
      return;
    }
    var nearY = finiteNumber(data.nearY, NaN);
    var target = locateByPath(data.path, data.quote);
    if (!target) {
      target = locateQuote(data.quote, nearY);
    }
    if (!target) {
      post({ type: "located", requestId: requestId, x: -1, y: 0, w: 0, h: 0 });
      return;
    }
    var rect = contentRect(target);
    if (!rect) {
      post({ type: "located", requestId: requestId, x: -1, y: 0, w: 0, h: 0 });
      return;
    }
    post({
      type: "located",
      requestId: requestId,
      x: round(rect.x),
      y: round(rect.y),
      w: round(rect.w),
      h: round(rect.h),
    });
  }

  function handleScrollTo(data) {
    var x = finiteNumber(data.x, 0);
    var y = finiteNumber(data.y, 0);
    try {
      window.scrollTo({ left: x, top: y, behavior: "smooth" });
    } catch {
      window.scrollTo(x, y);
    }
  }

  function handleMessage(event) {
    if (event.source !== window.parent) {
      return;
    }
    var data = event.data;
    if (
      !data ||
      typeof data !== "object" ||
      data.reportBridge !== REPORT_BRIDGE ||
      data.nonce !== nonce
    ) {
      return;
    }
    if (data.type === "activate") {
      var nextEpoch = finiteNumber(data.epoch, 0);
      if (nextEpoch <= 0) {
        return;
      }
      epoch = nextEpoch;
      activated = true;
      sendState();
      return;
    }
    if (!activated || data.epoch !== epoch) {
      return;
    }
    if (data.type === "locate") {
      handleLocate(data);
    } else if (data.type === "scroll-to") {
      handleScrollTo(data);
    }
  }

  function handleClick(event) {
    var target = event.target;
    if (!target || typeof target.closest !== "function") {
      return;
    }
    // <area> is a real link too; leaving it out let an image map navigate the
    // sandboxed iframe itself instead of going through the parent allow list.
    var anchor = target.closest("a[href], area[href]");
    if (!anchor) {
      return;
    }
    var href = String(anchor.getAttribute("href") || "");
    // A same-document fragment is the report's own table of contents. The srcdoc
    // document's base URL is the parent page, so letting the browser follow
    // "#id" navigates the iframe to the app shell and replaces the report; scroll
    // the target inside the child instead, in both modes.
    if (href.charAt(0) === "#") {
      event.preventDefault();
      event.stopPropagation();
      scrollToFragment(href);
      return;
    }
    // Never let the sandbox navigate itself: the parent decides whether a link
    // may open, from a scheme allow list.
    event.preventDefault();
    event.stopPropagation();
    post({
      type: "link-clicked",
      href: truncate(href, MAX_HREF),
      text: truncate(normalizeText(anchor.textContent), MAX_TEXT),
    });
  }

  function scrollToFragment(href) {
    var id = href.slice(1);
    try {
      id = decodeURIComponent(id);
    } catch {
      return;
    }
    if (!id) {
      return;
    }
    var target = document.getElementById(id);
    if (!target && typeof document.getElementsByName === "function") {
      target = document.getElementsByName(id)[0] || null;
    }
    if (!target || typeof target.scrollIntoView !== "function") {
      return;
    }
    target.scrollIntoView({ block: "start" });
    // The parent's reading position and overlays are measured against the child's
    // viewport, so a scroll inside the report is a state change to report.
    scheduleState();
  }

  function handleKeyDown(event) {
    if (event.key === "Escape" || event.key === "Esc") {
      post({ type: "esc" });
    }
  }

  window.addEventListener("message", handleMessage, false);
  window.addEventListener("scroll", scheduleState, { passive: true });
  window.addEventListener("resize", scheduleState, false);
  window.addEventListener("load", scheduleState, false);
  document.addEventListener("DOMContentLoaded", scheduleState, false);
  document.addEventListener("click", handleClick, true);
  document.addEventListener("keydown", handleKeyDown, true);

  if (mode === "full") {
    document.addEventListener("mouseup", scheduleSelection, true);
    document.addEventListener("selectionchange", scheduleSelection, true);
  }

  if (typeof window.MutationObserver === "function") {
    new window.MutationObserver(scheduleState).observe(document.documentElement, {
      subtree: true,
      childList: true,
      characterData: true,
      attributes: true,
    });
  }
})();
