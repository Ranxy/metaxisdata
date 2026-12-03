import { describe, expect, it } from "vitest";
import { anchorForHtmlSelection, htmlHighlightBox } from "./reportHtml";

describe("anchorForHtmlSelection", () => {
  it("keeps the normalized quote, the selection center and the path", () => {
    expect(
      anchorForHtmlSelection(
        "  total   revenue  ",
        {
          x: 100,
          y: 200,
          w: 40,
          h: 20,
        },
        "body > div:nth-of-type(2) > p:nth-of-type(1)"
      )
    ).toEqual({
      quote: "total revenue",
      x: 120,
      y: 210,
      path: "body > div:nth-of-type(2) > p:nth-of-type(1)",
    });
  });

  it("anchors a selection the bridge could not place without a path", () => {
    expect(
      anchorForHtmlSelection("total revenue", { x: 0, y: 0, w: 10, h: 10 })
    ).toEqual({ quote: "total revenue", x: 5, y: 5, path: "" });
  });

  it("refuses an empty selection", () => {
    expect(
      anchorForHtmlSelection("   ", { x: 0, y: 0, w: 0, h: 0 })
    ).toBeUndefined();
  });

  it("bounds the quote and the path to what the protocol carries", () => {
    const anchor = anchorForHtmlSelection(
      "a".repeat(600),
      { x: 0, y: 0, w: 10, h: 10 },
      `body > ${"p".repeat(2000)}`
    );
    expect(anchor?.quote).toHaveLength(500);
    expect(anchor?.path).toHaveLength(1024);
  });
});

describe("htmlHighlightBox", () => {
  it("moves content coordinates into the viewer's visible box", () => {
    expect(
      htmlHighlightBox(
        { x: 120, y: 340, w: 30, h: 12 },
        {
          scrollX: 20,
          scrollY: 300,
        }
      )
    ).toEqual({ left: 100, top: 40, width: 30, height: 12 });
  });
});
