/**
 * The public citation notation the quality surface renders: "#125" or
 * "#125 · short title". The server writes the number into owner-facing markdown
 * as the link's stable identity and may append a short title so the link says
 * what it opens; the renderer only has to recognize the leading number. The
 * grammar keeps the service's rules: no leading zero, no sign, and a value that
 * stays a safe integer.
 */
const citationPattern = /^#([1-9]\d{0,17})(?: · [\s\S]+)?$/;

/** The kind of quality entity a citation route opens, inferred without a request. */
export type QualityReferenceSurface =
  | "issue"
  | "execution"
  | "suggestion"
  | "check";

/**
 * Returns the number a link's text cites, or null when the text is not a citation.
 * A link whose text is "#125" or "#125 · short title" is the citation the server
 * wrote; ordinary prose and other links are not.
 */
export function qualityCitationNumber(text: string): number | null {
  const match = citationPattern.exec(text.trim());
  if (match === null) {
    return null;
  }
  const value = Number(match[1]);
  return Number.isSafeInteger(value) ? value : null;
}

/**
 * Infers the entity kind from the route the server wrote. The link text carries no
 * kind, so the route is the only local clue; the hover card still resolves the
 * authority (kind, display, state) from the service.
 */
export function qualityReferenceSurface(
  href: string
): QualityReferenceSurface | null {
  if (href.startsWith("/data-quality/issues/")) {
    return "issue";
  }
  if (href.startsWith("/data-quality/executions/")) {
    return "execution";
  }
  if (href.startsWith("/data-quality/rules/")) {
    return "check";
  }
  if (href.startsWith("/data-quality/suggestions")) {
    return "suggestion";
  }
  if (href.startsWith("/data-quality/agents/") && href.includes("/drafts")) {
    return "suggestion";
  }
  return null;
}
