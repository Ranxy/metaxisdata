/**
 * Prepares a report's markdown for the reader page.
 *
 * The page header already renders the report title as the page's single h1, so
 * a body that repeats it would give the document two h1s (bad for accessibility
 * and the UI audit). The first heading is dropped when it equals the title, and
 * any remaining h1 is demoted to h2 so the body nests under the page heading.
 * Fenced code blocks are left byte-for-byte alone: a `#` inside a fence is code,
 * not a heading.
 */

const FENCE = /^\s*(```|~~~)/;

/** Drops the leading title heading and demotes the remaining h1 headings. */
export function prepareReportMarkdown(content: string, title: string): string {
  const lines = content.split("\n");
  const normalizedTitle = title.trim().replace(/\s+/g, " ").toLowerCase();
  let inFence = false;
  let firstHeadingSeen = false;

  return lines
    .map((line) => {
      if (FENCE.test(line)) {
        inFence = !inFence;
        return line;
      }
      if (inFence) {
        return line;
      }
      const heading = /^(#{1,6})\s+(.*)$/.exec(line);
      if (heading === null) {
        return line;
      }
      const level = heading[1].length;
      const text = heading[2].trim();
      if (!firstHeadingSeen) {
        firstHeadingSeen = true;
        if (
          level === 1 &&
          text.replace(/\s+/g, " ").toLowerCase() === normalizedTitle
        ) {
          // The page header owns this heading; drop the duplicate instead of
          // leaving an empty line where it was.
          return "";
        }
      }
      if (level === 1) {
        return `## ${text}`;
      }
      return line;
    })
    .join("\n");
}

/**
 * Markdown anchoring: the rendered document is the source of truth.
 *
 * Headings get stable, source-order ids (`md-3-overview`), so a comment can name
 * the section it lives in even though the markdown renderer owns the DOM. The
 * quote is the second half of the anchor and is what a reader sees on the card;
 * locating uses both, and falls back to the heading alone when the text moved.
 */

/** One heading of the rendered report, in document order. */
export interface ReportOutlineItem {
  id: string;
  level: number;
  /** The `§ 3 Overview` label the comment card shows. */
  label: string;
}

/** The plain fields a markdown anchor carries; the proto wrapper is built by the caller. */
export interface MarkdownAnchorFields {
  sectionId: string;
  sectionLabel: string;
  quote: string;
  blockIndex: number;
  charOffset: number;
}

/** The selection's viewport rectangle, for positioning a floating affordance. */
export interface MarkdownSelectionInfo {
  anchor: MarkdownAnchorFields;
  /** The selection's viewport box; undefined in an environment without layout. */
  rect?: DOMRect;
}

const HEADING_SELECTOR = "h1, h2, h3, h4, h5, h6";
const MAX_QUOTE = 500;
/** How long a locate waits for the lazy renderer's first commit. */
const MARKDOWN_PAINT_TIMEOUT_MS = 2000;
/** How long a locate waits for the renderer's asynchronous layout to settle. */
const LAYOUT_SETTLE_TIMEOUT_MS = 600;
/** How long the rendered document must keep its size before the wait ends. */
const LAYOUT_SETTLE_STABLE_MS = 100;

function normalizeQuote(value: string): string {
  return value.replace(/\s+/g, " ").trim().slice(0, MAX_QUOTE);
}

/** A range's viewport box; undefined where the platform has no layout (jsdom). */
function rangeRect(range: Range): DOMRect | undefined {
  return typeof range.getBoundingClientRect === "function"
    ? range.getBoundingClientRect()
    : undefined;
}

function slugify(text: string): string {
  const slug = text
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, "-")
    .replace(/^-+|-+$/g, "");
  return slug === "" ? "section" : slug;
}

/**
 * Assigns the report's headings their stable ids and returns the outline. It is
 * idempotent: a re-render (the markdown panel re-renders on theme or i18n
 * changes) finds the same ids because the order is the same.
 */
export function markdownOutline(root: HTMLElement): ReportOutlineItem[] {
  const headings = Array.from(
    root.querySelectorAll<HTMLElement>(HEADING_SELECTOR)
  );
  return headings.map((heading, index) => {
    const label = `§ ${index + 1} ${heading.textContent?.trim() ?? ""}`.trim();
    if (heading.id === "") {
      heading.id = `md-${index + 1}-${slugify(heading.textContent ?? "")}`;
    }
    return {
      id: heading.id,
      level: Number(heading.tagName.slice(1)) || 1,
      label,
    };
  });
}

/**
 * Resolves once the rendered document has text to anchor against, or false after
 * `timeoutMs`. The markdown panel is a lazy chunk, and it can paint its first
 * commit after its chunk promise has already resolved; a locate that ran before
 * that paint would otherwise report the quote missing on a cold first load.
 */
export function waitForMarkdownPaint(
  root: HTMLElement,
  timeoutMs = MARKDOWN_PAINT_TIMEOUT_MS
): Promise<boolean> {
  const painted = (): boolean => (root.textContent ?? "").trim() !== "";
  if (painted()) {
    return Promise.resolve(true);
  }
  return new Promise((resolve) => {
    const observer = new MutationObserver(() => {
      if (!painted()) {
        return;
      }
      observer.disconnect();
      clearTimeout(timer);
      resolve(true);
    });
    const timer = setTimeout(() => {
      observer.disconnect();
      resolve(false);
    }, timeoutMs);
    observer.observe(root, { childList: true, subtree: true });
  });
}

/**
 * Resolves once `element` stops resizing, or after `timeoutMs`. The lazy
 * renderer measures its tables asynchronously, so the document keeps growing for
 * a moment after its first paint; scrolling to a range before that settles
 * leaves the quote below the viewport once the growth lands.
 */
export function waitForLayoutSettle(
  element: HTMLElement,
  timeoutMs = LAYOUT_SETTLE_TIMEOUT_MS,
  stableMs = LAYOUT_SETTLE_STABLE_MS
): Promise<void> {
  if (typeof ResizeObserver === "undefined") {
    // Without a layout engine there is nothing to wait for.
    return Promise.resolve();
  }
  return new Promise((resolve) => {
    let stableTimer: ReturnType<typeof setTimeout> | undefined;
    const finish = (): void => {
      observer.disconnect();
      clearTimeout(capTimer);
      if (stableTimer !== undefined) {
        clearTimeout(stableTimer);
      }
      resolve();
    };
    const observer = new ResizeObserver(() => {
      if (stableTimer !== undefined) {
        clearTimeout(stableTimer);
      }
      stableTimer = setTimeout(finish, stableMs);
    });
    const capTimer = setTimeout(finish, timeoutMs);
    observer.observe(element);
  });
}

/** The heading whose section contains `node`. */
function headingBefore(root: HTMLElement, node: Node): HTMLElement | undefined {
  const headings = Array.from(
    root.querySelectorAll<HTMLElement>(HEADING_SELECTOR)
  );
  let current: HTMLElement | undefined;
  for (const heading of headings) {
    if (heading.contains(node)) {
      return heading;
    }
    if (
      (heading.compareDocumentPosition(node) &
        Node.DOCUMENT_POSITION_FOLLOWING) !==
      0
    ) {
      current = heading;
      continue;
    }
    break;
  }
  return current;
}

/**
 * Turns the current selection inside the rendered markdown into a markdown
 * anchor, or undefined when there is nothing selected. The caller reads the
 * selection so a component can debounce it itself.
 */
export function anchorForMarkdownSelection(
  root: HTMLElement,
  selection: Selection | null = typeof window === "undefined"
    ? null
    : window.getSelection()
): MarkdownSelectionInfo | undefined {
  if (!selection || selection.rangeCount === 0 || selection.isCollapsed) {
    return undefined;
  }
  const range = selection.getRangeAt(0);
  if (!root.contains(range.commonAncestorContainer)) {
    return undefined;
  }
  const outline = markdownOutline(root);
  const heading = headingBefore(root, range.startContainer);
  const section =
    heading === undefined
      ? undefined
      : outline.find((item) => item.id === heading.id);
  // Which occurrence of the quote inside the section (or, for text before the
  // first heading, inside the document) this selection is. The locate uses it to
  // pick the right one when the same words repeat; without it the first match
  // won and an annotation on the second occurrence pointed at the first.
  const nodes =
    heading === undefined
      ? documentTextNodes(root)
      : sectionTextNodes(heading, root);
  const haystack = buildHaystack(nodes);
  const start = normalizedIndexAt(
    haystack,
    range.startContainer,
    range.startOffset
  );
  const end = normalizedEndIndexAt(
    haystack,
    range.endContainer,
    range.endOffset
  );
  // The stored quote is a slice of the locate's own haystack, so the two strings
  // cannot disagree about inline boundaries, whitespace or block breaks. (Reading
  // `selection.toString()` instead made a quote that crossed `<strong>` with no
  // adjacent space unfindable, because the haystack normalizes that boundary
  // while the selection string does not.)
  const selected =
    start === undefined || end === undefined
      ? normalizeQuote(selection.toString())
      : haystack.text.slice(start, Math.max(start, end) + 1);
  const leadingSpace = selected.length - selected.trimStart().length;
  const quote = selected.trim().slice(0, MAX_QUOTE);
  if (quote === "") {
    return undefined;
  }
  const charOffset =
    start === undefined || end === undefined ? 0 : start + leadingSpace;
  return {
    anchor: {
      sectionId: section?.id ?? "",
      sectionLabel: section?.label ?? "",
      quote,
      blockIndex: 0,
      charOffset,
    },
    rect: rangeRect(range),
  };
}

/** Where a markdown anchor resolved. */
export interface MarkdownLocateResult {
  /** The section heading, when the anchor named one that still exists. */
  heading?: HTMLElement;
  /**
   * The quote's DOM range; the caller measures it once the scroll settles, so a
   * smooth `scrollIntoView` cannot leave the highlight behind. Undefined when
   * the text could not be found.
   */
  range?: Range;
}

/**
 * The text nodes of a section. The heading's own text is included: a selection
 * can land inside the heading line itself, and the locate must still find it.
 * A text node owned by a *later* heading ends the section.
 */
function sectionTextNodes(heading: HTMLElement, root: HTMLElement): Text[] {
  const nodes: Text[] = [];
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  let inSection = false;
  for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
    const owner = (node as Text).parentElement?.closest(HEADING_SELECTOR);
    if (owner !== null && owner !== undefined) {
      if (owner === heading) {
        nodes.push(node as Text);
        inSection = true;
        continue;
      }
      if (inSection) {
        break;
      }
      continue;
    }
    if (inSection) {
      nodes.push(node as Text);
    }
  }
  return nodes;
}

/** Every text node of the rendered report, in document order. */
function documentTextNodes(root: HTMLElement): Text[] {
  const nodes: Text[] = [];
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
    nodes.push(node as Text);
  }
  return nodes;
}

/**
 * One normalized haystack over a list of text nodes, with a position for every
 * character, so a quote that crosses inline elements or block boundaries is still
 * locatable and a stored character offset maps back to a DOM point.
 */
interface TextHaystack {
  text: string;
  positions: Array<{ node: Text; offset: number }>;
}

/** Block-level elements: a browser's selected text breaks between them, never
 * inside them. Anything else (span, strong, em, code, a, …) is inline flow. */
const BLOCK_ELEMENTS = new Set([
  "address",
  "article",
  "aside",
  "blockquote",
  "dd",
  "details",
  "div",
  "dl",
  "dt",
  "fieldset",
  "figcaption",
  "figure",
  "footer",
  "form",
  "h1",
  "h2",
  "h3",
  "h4",
  "h5",
  "h6",
  "header",
  "hr",
  "li",
  "main",
  "nav",
  "ol",
  "p",
  "pre",
  "section",
  "summary",
  "table",
  "tbody",
  "td",
  "tfoot",
  "th",
  "thead",
  "tr",
  "ul",
]);

/** The nearest block-level ancestor a text node flows in, undefined at the root. */
function closestBlock(node: Text): Element | undefined {
  let element = node.parentElement;
  while (element !== null) {
    if (BLOCK_ELEMENTS.has(element.tagName.toLowerCase())) {
      return element;
    }
    element = element.parentElement;
  }
  return undefined;
}

function buildHaystack(nodes: Text[]): TextHaystack {
  let text = "";
  const positions: Array<{ node: Text; offset: number }> = [];
  let previousBlock: Element | undefined;
  for (const node of nodes) {
    const value = node.textContent ?? "";
    const block = closestBlock(node);
    // A separator only at block boundaries. Inserting one after *every* text node
    // made `**important**:` ("important:") normalize to "important :", which the
    // stored quote (selected text) never contains.
    if (
      text !== "" &&
      !text.endsWith(" ") &&
      value !== "" &&
      (previousBlock === undefined || block !== previousBlock)
    ) {
      text += " ";
      positions.push({ node, offset: 0 });
    }
    for (let index = 0; index < value.length; index += 1) {
      if (/\s/.test(value[index])) {
        if (text !== "" && !text.endsWith(" ")) {
          text += " ";
          positions.push({ node, offset: index });
        }
        continue;
      }
      text += value[index];
      positions.push({ node, offset: index });
    }
    if (value !== "") {
      previousBlock = block;
    }
  }
  return { text, positions };
}

/** The haystack index a selection's start maps to, if the node is in it. */
function normalizedIndexAt(
  haystack: TextHaystack,
  container: Node,
  offset: number
): number | undefined {
  if (container.nodeType === Node.TEXT_NODE) {
    const node = container as Text;
    let fallback: number | undefined;
    for (let index = 0; index < haystack.positions.length; index += 1) {
      const position = haystack.positions[index];
      if (position.node !== node) {
        continue;
      }
      fallback = index;
      if (position.offset >= offset) {
        return index;
      }
    }
    return fallback;
  }
  // A selection can start on an element boundary; the first text node inside it
  // is the closest DOM point the haystack knows.
  const walker = document.createTreeWalker(container, NodeFilter.SHOW_TEXT);
  const first = walker.nextNode();
  if (first === null) {
    return undefined;
  }
  for (let index = 0; index < haystack.positions.length; index += 1) {
    if (haystack.positions[index].node === first) {
      return index;
    }
  }
  return undefined;
}

/**
 * The haystack index of the last selected character, i.e. the position just
 * before the range's end point. A selection can end on an element boundary
 * (drag to the end of a `<strong>`); that maps to the last character before the
 * boundary's child.
 */
function normalizedEndIndexAt(
  haystack: TextHaystack,
  container: Node,
  offset: number
): number | undefined {
  if (container.nodeType === Node.TEXT_NODE) {
    const node = container as Text;
    let index: number | undefined;
    for (let i = 0; i < haystack.positions.length; i += 1) {
      const position = haystack.positions[i];
      if (position.node !== node) {
        continue;
      }
      if (position.offset >= offset) {
        break;
      }
      index = i;
    }
    return index;
  }
  const boundary =
    offset < container.childNodes.length ? container.childNodes[offset] : null;
  let index: number | undefined;
  for (let i = 0; i < haystack.positions.length; i += 1) {
    const node = haystack.positions[i].node;
    if (!container.contains(node)) {
      if (index !== undefined) {
        break;
      }
      continue;
    }
    if (boundary !== null && (node === boundary || boundary.contains(node))) {
      break;
    }
    index = i;
  }
  return index;
}

/**
 * Finds `quote` across a list of text nodes. With a charOffset (the position the
 * selection recorded) it picks the occurrence nearest that position, so a quote
 * repeated inside one section highlights where the reader selected.
 */
function quoteRangeIn(
  nodes: Text[],
  quote: string,
  charOffset?: number
): Range | undefined {
  const needle = normalizeQuote(quote);
  if (needle === "") {
    return undefined;
  }
  const haystack = buildHaystack(nodes);
  const starts: number[] = [];
  let from = 0;
  for (;;) {
    const found = haystack.text.indexOf(needle, from);
    if (found < 0) {
      break;
    }
    starts.push(found);
    from = found + 1;
  }
  if (starts.length === 0) {
    return undefined;
  }
  let start = starts[0];
  if (charOffset !== undefined && charOffset > 0) {
    let nearest = Number.POSITIVE_INFINITY;
    for (const candidate of starts) {
      const distance = Math.abs(candidate - charOffset);
      if (distance < nearest) {
        nearest = distance;
        start = candidate;
      }
    }
  }
  const first = haystack.positions[start];
  const last =
    haystack.positions[
      Math.min(start + needle.length - 1, haystack.positions.length - 1)
    ];
  if (first === undefined || last === undefined) {
    return undefined;
  }
  const range = document.createRange();
  range.setStart(first.node, Math.min(first.offset, first.node.length));
  range.setEnd(last.node, Math.min(last.offset + 1, last.node.length));
  return range;
}

/**
 * Locates one markdown anchor: scroll the section heading into view and, when
 * the quote can still be found, return its range. A heading that could not be
 * matched is not the end of the search — a comment on the document's lead
 * paragraph has no section, and a heading id can outlive a re-render — so the
 * whole document is the fallback haystack. A missing quote is not an error
 * (the content is immutable, but a client's rendered DOM can differ); the caller
 * decides whether a heading alone is a useful destination.
 */
export function locateMarkdownAnchor(
  root: HTMLElement,
  anchor: { sectionId?: string; quote?: string; charOffset?: number }
): MarkdownLocateResult {
  const outline = markdownOutline(root);
  const headings = Array.from(
    root.querySelectorAll<HTMLElement>(HEADING_SELECTOR)
  );
  const heading =
    anchor.sectionId === undefined || anchor.sectionId === ""
      ? undefined
      : headings.find(
          (candidate, index) =>
            candidate.id === anchor.sectionId ||
            outline[index]?.id === anchor.sectionId
        );
  if (anchor.quote === undefined || anchor.quote === "") {
    if (typeof heading?.scrollIntoView === "function") {
      heading.scrollIntoView({ block: "start", behavior: "smooth" });
    }
    return { heading };
  }
  const range =
    (heading === undefined
      ? undefined
      : quoteRangeIn(
          sectionTextNodes(heading, root),
          anchor.quote,
          anchor.charOffset
        )) ??
    quoteRangeIn(documentTextNodes(root), anchor.quote, anchor.charOffset);
  // Scroll to the quote itself, not only its heading: in a section longer than a
  // viewport the heading is already gone from view, so the fixed overlay would be
  // drawn off-screen and expire before the reader could see it. The heading is
  // still the destination when the quote has moved.
  const destination =
    range === undefined ? heading : range.startContainer.parentElement;
  if (typeof destination?.scrollIntoView === "function") {
    destination.scrollIntoView({
      block: range === undefined ? "start" : "center",
      behavior: "smooth",
    });
  }
  return { heading, range };
}
