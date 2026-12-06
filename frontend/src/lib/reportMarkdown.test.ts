import { describe, expect, it, vi } from "vitest";
import {
  anchorForMarkdownSelection,
  locateMarkdownAnchor,
  markdownOutline,
  prepareReportMarkdown,
  waitForLayoutSettle,
  waitForMarkdownPaint,
} from "./reportMarkdown";

describe("prepareReportMarkdown", () => {
  it("drops a leading h1 that repeats the page title", () => {
    expect(
      prepareReportMarkdown("# Weekly quality\n\nAll good.", "Weekly quality")
    ).toBe("\n\nAll good.");
  });

  it("keeps a leading h1 when it is not the title but demotes it", () => {
    expect(prepareReportMarkdown("# Other\n\ntext", "Weekly quality")).toBe(
      "## Other\n\ntext"
    );
  });

  it("demotes every later h1 while leaving h2+ alone", () => {
    expect(
      prepareReportMarkdown("## Section\n# Sub\n### Deep", "Weekly quality")
    ).toBe("## Section\n## Sub\n### Deep");
  });

  it("does not treat a heading-looking line inside a fence as a heading", () => {
    const content = "```\n# not a heading\n# Another\n```\n# Real";
    expect(prepareReportMarkdown(content, "Title")).toBe(
      "```\n# not a heading\n# Another\n```\n## Real"
    );
  });

  it("leaves text without headings unchanged", () => {
    expect(prepareReportMarkdown("plain text", "Title")).toBe("plain text");
  });
});

/** A small rendered report: two sections with a paragraph each. */
function renderReport(): HTMLElement {
  const root = document.createElement("div");
  root.innerHTML = `
    <h2>Overview</h2>
    <p>The first <strong>fact</strong> is stable.</p>
    <h2>Details</h2>
    <p>Revenue grew by <em>ten</em> percent.</p>
    <h3>Notes</h3>
    <p>Nothing else.</p>
  `;
  document.body.appendChild(root);
  return root;
}

/** Selects from one text node (matched by a snippet) to another. */
function selectAcross(
  root: HTMLElement,
  from: { text: string; offset: number },
  to: { text: string; offset: number }
): void {
  const nodes: Text[] = [];
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
    nodes.push(node as Text);
  }
  const find = (snippet: string, offset: number): [Text, number] => {
    for (const node of nodes) {
      const value = node.textContent ?? "";
      const index = value.indexOf(snippet);
      if (index >= 0) {
        return [node, index + offset];
      }
    }
    throw new Error(`text ${snippet} not found`);
  };
  const [startNode, startOffset] = find(from.text, from.offset);
  const [endNode, endOffset] = find(to.text, to.offset);
  const range = document.createRange();
  range.setStart(startNode, startOffset);
  range.setEnd(endNode, endOffset);
  const selection = window.getSelection();
  selection?.removeAllRanges();
  selection?.addRange(range);
}

/** Selects the text node that holds `text` from `start` for `length` characters. */
function selectText(root: HTMLElement, text: string): void {
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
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

describe("markdownOutline", () => {
  it("assigns stable heading ids in document order and labels them", () => {
    const root = renderReport();
    const outline = markdownOutline(root);
    expect(outline).toEqual([
      { id: "md-1-overview", level: 2, label: "§ 1 Overview" },
      { id: "md-2-details", level: 2, label: "§ 2 Details" },
      { id: "md-3-notes", level: 3, label: "§ 3 Notes" },
    ]);
    expect(markdownOutline(root)).toEqual(outline);
    root.remove();
  });
});

describe("anchorForMarkdownSelection", () => {
  it("names the section that contains the selected text", () => {
    const root = renderReport();
    selectText(root, "ten");
    const info = anchorForMarkdownSelection(root);
    expect(info?.anchor).toEqual({
      sectionId: "md-2-details",
      sectionLabel: "§ 2 Details",
      quote: "ten",
      blockIndex: 0,
      // The section's normalized text is "Details Revenue grew by ten percent.";
      // the offset lets a locate pick this occurrence when the quote repeats.
      charOffset: "Details Revenue grew by ten percent.".indexOf("ten"),
    });
    root.remove();
  });

  it("carries a selection that crosses inline markup", () => {
    const root = renderReport();
    selectText(root, "fact");
    expect(anchorForMarkdownSelection(root)?.anchor.quote).toBe("fact");
    root.remove();
  });

  it("gives a heading with no words a stable fallback id", () => {
    const root = document.createElement("div");
    root.innerHTML = "<h2>!!!</h2><p>text</p>";
    document.body.appendChild(root);
    expect(markdownOutline(root)[0].id).toBe("md-1-section");
    root.remove();
  });

  it("returns nothing when there is no usable selection", () => {
    const root = renderReport();
    window.getSelection()?.removeAllRanges();
    expect(anchorForMarkdownSelection(root)).toBeUndefined();

    const range = document.createRange();
    range.setStart(root, 0);
    range.collapse(true);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    expect(anchorForMarkdownSelection(root)).toBeUndefined();
    root.remove();
  });

  it("bounds a long quote to what the server stores", () => {
    const root = document.createElement("div");
    const long = "x".repeat(600);
    root.innerHTML = `<h2>Long</h2><p>${long}</p>`;
    document.body.appendChild(root);
    selectText(root, "x".repeat(50));
    const info = anchorForMarkdownSelection(root);
    expect(info?.anchor.quote.length).toBeLessThanOrEqual(500);
    root.remove();
  });

  it("ignores a selection outside the report", () => {
    const root = renderReport();
    const outside = document.createElement("p");
    outside.textContent = "elsewhere";
    document.body.appendChild(outside);
    selectText(outside, "elsewhere");
    expect(anchorForMarkdownSelection(root)).toBeUndefined();
    outside.remove();
    root.remove();
  });

  it("ignores a selection that is only whitespace", () => {
    const root = renderReport();
    selectText(root, " ");
    expect(anchorForMarkdownSelection(root)).toBeUndefined();
    root.remove();
  });

  it("anchors a selection that starts at the end of a text node", () => {
    const root = renderReport();
    const paragraph = root.querySelector("p") as HTMLElement;
    const nodes: Text[] = [];
    const walker = document.createTreeWalker(paragraph, NodeFilter.SHOW_TEXT);
    for (
      let node = walker.nextNode();
      node !== null;
      node = walker.nextNode()
    ) {
      nodes.push(node as Text);
    }
    const range = document.createRange();
    range.setStart(nodes[0], (nodes[0].textContent ?? "").length);
    range.setEnd(nodes[1], 4);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    const info = anchorForMarkdownSelection(root);
    expect(info?.anchor.quote).toContain("fact");
    expect(info?.anchor.charOffset).toBeGreaterThanOrEqual(0);
    root.remove();
  });

  it("anchors a selection that starts on an element boundary", () => {
    const root = renderReport();
    const paragraph = root.querySelector("p") as HTMLElement;
    const range = document.createRange();
    range.setStart(paragraph, 0);
    range.setEnd(paragraph, paragraph.childNodes.length);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    const info = anchorForMarkdownSelection(root);
    expect(info?.anchor.quote).toContain("The first");
    root.remove();
  });

  it("anchors a selection that starts on an element without text", () => {
    const root = document.createElement("div");
    root.innerHTML = "<h2>Overview</h2><p>alpha beta</p><hr><p>gamma delta</p>";
    document.body.appendChild(root);
    const paragraphs = root.querySelectorAll("p");
    const range = document.createRange();
    range.setStart(root.querySelector("hr") as HTMLElement, 0);
    range.setEnd(paragraphs[1].firstChild as Text, 5);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    const info = anchorForMarkdownSelection(root);
    expect(info).toBeDefined();
    expect(info?.anchor.quote).toContain("gamma");
    expect(info?.anchor.charOffset).toBe(0);
    root.remove();
  });
});

describe("locateMarkdownAnchor", () => {
  it("finds the quote inside the anchored section", () => {
    // jsdom lays nothing out, so a Range has no box until the test gives it one.
    const rect = {
      x: 10,
      y: 20,
      width: 40,
      height: 12,
      top: 20,
      left: 10,
      right: 50,
      bottom: 32,
      toJSON: () => ({}),
    } as DOMRect;
    Object.defineProperty(Range.prototype, "getBoundingClientRect", {
      value: () => rect,
      configurable: true,
    });
    const root = renderReport();
    selectText(root, "ten");
    const info = anchorForMarkdownSelection(root);
    expect(info).toBeDefined();
    const located = locateMarkdownAnchor(root, {
      sectionId: info?.anchor.sectionId,
      quote: info?.anchor.quote,
    });
    expect(located.heading?.textContent).toBe("Details");
    expect(located.range).toBeDefined();
    expect(located.range?.getBoundingClientRect()).toEqual(rect);
    delete (Range.prototype as { getBoundingClientRect?: unknown })
      .getBoundingClientRect;
    root.remove();
  });

  it("finds a quote that crosses inline markup", () => {
    const root = renderReport();
    const first = root.querySelector("p") as HTMLElement;
    const textNodes: Text[] = [];
    const walker = document.createTreeWalker(first, NodeFilter.SHOW_TEXT);
    for (
      let node = walker.nextNode();
      node !== null;
      node = walker.nextNode()
    ) {
      textNodes.push(node as Text);
    }
    const range = document.createRange();
    range.setStart(textNodes[0], 4);
    range.setEnd(textNodes[1], 4);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    const info = anchorForMarkdownSelection(root);
    expect(info?.anchor.quote).toBe("first fact");
    const located = locateMarkdownAnchor(root, {
      sectionId: info?.anchor.sectionId,
      quote: info?.anchor.quote,
    });
    expect(located.heading?.textContent).toBe("Overview");
    expect(located.range).toBeDefined();
    root.remove();
  });

  it("locates a quote that crosses inline punctuation with no whitespace", () => {
    // `**important**` renders as separate inline nodes with no space before the
    // colon; the stored quote must still be findable in the locate haystack.
    const root = document.createElement("div");
    root.innerHTML =
      "<h2>Summary</h2><p><span>This is </span><strong>important</strong><span>: read it carefully.</span></p>";
    document.body.appendChild(root);
    selectAcross(
      root,
      { text: "important", offset: 0 },
      { text: ": read", offset: 1 }
    );
    const info = anchorForMarkdownSelection(root);
    expect(info?.anchor.quote).toBe("important:");
    const located = locateMarkdownAnchor(root, {
      ...info?.anchor,
    });
    expect(located.range).toBeDefined();
    root.remove();
  });

  it("locates a CJK quote that crosses inline emphasis", () => {
    const root = document.createElement("div");
    root.innerHTML = "<h2>摘要</h2><p>第二段<strong>重要</strong>事项。</p>";
    document.body.appendChild(root);
    selectAcross(
      root,
      { text: "重要", offset: 0 },
      { text: "事项。", offset: 3 }
    );
    const info = anchorForMarkdownSelection(root);
    expect(info?.anchor.quote).toBe("重要事项。");
    const located = locateMarkdownAnchor(root, {
      ...info?.anchor,
    });
    expect(located.range).toBeDefined();
    root.remove();
  });

  it("locates a quote that spans two blocks", () => {
    const root = document.createElement("div");
    root.innerHTML = "<h2>Two</h2><p>First line.</p><p>Second line.</p>";
    document.body.appendChild(root);
    selectAcross(
      root,
      { text: "First line.", offset: 0 },
      { text: "Second line.", offset: 12 }
    );
    const info = anchorForMarkdownSelection(root);
    expect(info?.anchor.quote).toBe("First line. Second line.");
    const located = locateMarkdownAnchor(root, {
      ...info?.anchor,
    });
    expect(located.range).toBeDefined();
    root.remove();
  });

  it("scrolls the located quote into view, not only its section heading", () => {
    const root = document.createElement("div");
    root.innerHTML =
      "<h2>Long</h2><p>lead</p><p>more</p><p>the target sentence</p>";
    document.body.appendChild(root);
    const scrolled: Element[] = [];
    const original = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function (this: Element): void {
      scrolled.push(this);
    };
    try {
      selectText(root, "the target sentence");
      const info = anchorForMarkdownSelection(root);
      const located = locateMarkdownAnchor(root, { ...info?.anchor });
      expect(located.range).toBeDefined();
      expect(scrolled).toHaveLength(1);
      expect(scrolled[0].tagName).toBe("P");
      expect(scrolled[0].textContent).toContain("the target sentence");
    } finally {
      Element.prototype.scrollIntoView = original;
    }
    root.remove();
  });

  it("does nothing without a section or a quote", () => {
    const root = renderReport();
    expect(locateMarkdownAnchor(root, {})).toEqual({});
    expect(
      locateMarkdownAnchor(root, { sectionId: "md-404" }).heading
    ).toBeUndefined();
    expect(
      locateMarkdownAnchor(root, { sectionId: "" }).heading
    ).toBeUndefined();
    root.remove();
  });

  it("falls back to the heading when the quote is gone", () => {
    const root = renderReport();
    const located = locateMarkdownAnchor(root, {
      sectionId: "md-2-details",
      quote: "text that is not there",
    });
    expect(located.heading?.textContent).toBe("Details");
    expect(located.range).toBeUndefined();
    root.remove();
  });

  it("keeps which occurrence of a repeated quote was selected", () => {
    const root = document.createElement("div");
    root.innerHTML = `<h2>Repeats</h2><p>alpha beta alpha beta</p>`;
    document.body.appendChild(root);
    const paragraph = root.querySelector("p") as HTMLElement;
    const text = paragraph.firstChild as Text;
    const secondStart = (text.textContent ?? "").lastIndexOf("alpha");
    const range = document.createRange();
    range.setStart(text, secondStart);
    range.setEnd(text, secondStart + "alpha".length);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);

    const info = anchorForMarkdownSelection(root);
    expect(info?.anchor.quote).toBe("alpha");
    expect(info?.anchor.charOffset).toBeGreaterThan(0);

    // Without the offset the first occurrence wins; with it, the selected one.
    const first = locateMarkdownAnchor(root, {
      sectionId: info?.anchor.sectionId,
      quote: "alpha",
    });
    expect(first.range?.startOffset).toBe(0);
    const located = locateMarkdownAnchor(root, {
      sectionId: info?.anchor.sectionId,
      quote: "alpha",
      charOffset: info?.anchor.charOffset,
    });
    expect(located.range?.startOffset).toBe(secondStart);
    root.remove();
  });

  it("finds a quote selected before the first heading", () => {
    const root = document.createElement("div");
    root.innerHTML = `<p>Intro paragraph.</p><h2>Overview</h2><p>Body.</p>`;
    document.body.appendChild(root);
    selectText(root, "Intro");
    const info = anchorForMarkdownSelection(root);
    expect(info?.anchor.sectionId).toBe("");
    const located = locateMarkdownAnchor(root, {
      sectionId: info?.anchor.sectionId,
      quote: info?.anchor.quote,
    });
    expect(located.heading).toBeUndefined();
    expect(located.range?.toString()).toBe("Intro");
    root.remove();
  });

  it("finds a quote selected inside a heading", () => {
    const root = renderReport();
    selectText(root, "Details");
    const info = anchorForMarkdownSelection(root);
    expect(info?.anchor.sectionId).toBe("md-2-details");
    const located = locateMarkdownAnchor(root, {
      sectionId: info?.anchor.sectionId,
      quote: info?.anchor.quote,
    });
    expect(located.heading?.textContent).toBe("Details");
    expect(located.range?.toString()).toBe("Details");
    root.remove();
  });

  it("finds a quote whose heading id no longer exists", () => {
    const root = renderReport();
    const located = locateMarkdownAnchor(root, {
      sectionId: "md-gone",
      quote: "ten percent",
    });
    expect(located.heading).toBeUndefined();
    expect(located.range?.toString()).toBe("ten percent");
    root.remove();
  });

  it("does nothing for a quote that normalizes to nothing", () => {
    const root = renderReport();
    const located = locateMarkdownAnchor(root, { quote: "   " });
    expect(located.range).toBeUndefined();
    root.remove();
  });
});

describe("waitForMarkdownPaint", () => {
  it("resolves at once when the rendered document already has text", async () => {
    const root = document.createElement("div");
    root.textContent = "All good.";

    await expect(waitForMarkdownPaint(root)).resolves.toBe(true);
  });

  it("resolves when the lazy renderer paints after the wait starts", async () => {
    const root = document.createElement("div");
    const painted = waitForMarkdownPaint(root);
    const paragraph = document.createElement("p");
    paragraph.textContent = "All good.";
    root.append(paragraph);

    await expect(painted).resolves.toBe(true);
  });

  it("gives up when nothing paints before the timeout", async () => {
    vi.useFakeTimers();
    try {
      const root = document.createElement("div");
      const painted = waitForMarkdownPaint(root, 50);
      vi.advanceTimersByTime(60);

      await expect(painted).resolves.toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("waitForLayoutSettle", () => {
  it("resolves at once where the platform has no resize observer", async () => {
    const element = document.createElement("div");

    await expect(waitForLayoutSettle(element)).resolves.toBeUndefined();
  });

  it("resolves once the rendered document stops resizing", async () => {
    vi.useFakeTimers();
    const callbacks: Array<() => void> = [];
    const original = globalThis.ResizeObserver;
    class FakeResizeObserver {
      constructor(callback: () => void) {
        callbacks.push(callback);
      }
      observe(): void {}
      unobserve(): void {}
      disconnect(): void {}
    }
    globalThis.ResizeObserver =
      FakeResizeObserver as unknown as typeof ResizeObserver;
    try {
      const element = document.createElement("div");
      let settled = false;
      const pending = waitForLayoutSettle(element, 500, 50).then(() => {
        settled = true;
      });
      const notify = (): void => callbacks[0]?.();
      notify();
      await vi.advanceTimersByTimeAsync(30);
      expect(settled).toBe(false);
      notify();
      await vi.advanceTimersByTimeAsync(40);
      expect(settled).toBe(false);
      await vi.advanceTimersByTimeAsync(20);
      expect(settled).toBe(true);
      await pending;
    } finally {
      globalThis.ResizeObserver = original;
      vi.useRealTimers();
    }
  });

  it("gives up when the document keeps resizing", async () => {
    vi.useFakeTimers();
    const callbacks: Array<() => void> = [];
    const original = globalThis.ResizeObserver;
    class FakeResizeObserver {
      constructor(callback: () => void) {
        callbacks.push(callback);
      }
      observe(): void {}
      unobserve(): void {}
      disconnect(): void {}
    }
    globalThis.ResizeObserver =
      FakeResizeObserver as unknown as typeof ResizeObserver;
    try {
      const element = document.createElement("div");
      let settled = false;
      const pending = waitForLayoutSettle(element, 100, 50).then(() => {
        settled = true;
      });
      callbacks[0]?.();
      for (let index = 0; index < 5; index += 1) {
        await vi.advanceTimersByTimeAsync(20);
        callbacks[0]?.();
      }
      expect(settled).toBe(true);
      await pending;
    } finally {
      globalThis.ResizeObserver = original;
      vi.useRealTimers();
    }
  });
});
