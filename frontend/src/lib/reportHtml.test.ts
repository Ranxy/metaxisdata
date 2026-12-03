import { describe, expect, it } from "vitest";
import { anchorForHtmlSelection, htmlHighlightBox } from "./reportHtml";

describe("anchorForHtmlSelection", () => {
  it("keeps the normalized quote and the selection center", () => {
    expect(
      anchorForHtmlSelection("  total   revenue  ", {
        x: 100,
        y: 200,
        w: 40,
        h: 20,
      })
    ).toEqual({ quote: "total revenue", x: 120, y: 210 });
  });

  it("refuses an empty selection", () => {
    expect(
      anchorForHtmlSelection("   ", { x: 0, y: 0, w: 0, h: 0 })
    ).toBeUndefined();
  });

  it("bounds the quote to what the server stores", () => {
    const anchor = anchorForHtmlSelection("a".repeat(600), {
      x: 0,
      y: 0,
      w: 10,
      h: 10,
    });
    expect(anchor?.quote).toHaveLength(500);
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
