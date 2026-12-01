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
