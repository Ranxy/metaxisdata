/**
 * HTML anchoring: the bridge hands the parent a normalized quote and the
 * selection's rectangle in the report document's content coordinates. The anchor
 * keeps the quote (what a reader sees and what locating matches), the selection's
 * center (the tie-breaker when the quote appears more than once) and, when the
 * bridge sent one, the CSS path to the element the selection was made in -- the
 * path is what picks the right occurrence of a repeated quote.
 */

/** The plain fields an HTML anchor carries; the proto wrapper is built by the caller. */
export interface HtmlAnchorFields {
  quote: string;
  /** The selection center in the report document's content coordinates. */
  x: number;
  y: number;
  /** The containing element's CSS path; "" when the bridge had none. */
  path: string;
}

/** A rectangle in the report document's content coordinates. */
export interface HtmlContentRect {
  x: number;
  y: number;
  w: number;
  h: number;
}

const MAX_QUOTE = 500;
const MAX_PATH = 1024;

/** Builds the anchor for one HTML selection; undefined when nothing was selected. */
export function anchorForHtmlSelection(
  quote: string,
  rect: HtmlContentRect,
  path = ""
): HtmlAnchorFields | undefined {
  const normalized = quote.replace(/\s+/g, " ").trim().slice(0, MAX_QUOTE);
  if (normalized === "") {
    return undefined;
  }
  return {
    quote: normalized,
    x: Math.round(rect.x + rect.w / 2),
    y: Math.round(rect.y + rect.h / 2),
    path: path.slice(0, MAX_PATH),
  };
}

/**
 * Where a highlight box for one located rectangle sits inside the viewer, in the
 * wrapper's own coordinates. The child reports content coordinates and its
 * current scroll offset; the iframe's border box is where the content starts.
 */
export function htmlHighlightBox(
  rect: { x: number; y: number; w: number; h: number },
  scroll: { scrollX: number; scrollY: number }
): { left: number; top: number; width: number; height: number } {
  return {
    left: rect.x - scroll.scrollX,
    top: rect.y - scroll.scrollY,
    width: rect.w,
    height: rect.h,
  };
}
