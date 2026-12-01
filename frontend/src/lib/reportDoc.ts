/**
 * Builds the `srcdoc` of an HTML report: the report's own bytes with the bridge
 * script appended before the document closes, so the sandboxed iframe can talk
 * to the page that opened it.
 *
 * The report is untrusted text. The bridge is the one script the iframe may run
 * (the app's inherited CSP allows only the same-origin external asset), and the
 * injection point must be a real document body close — an HTML comment or a
 * script/style literal that happens to contain `</body>` is not one.
 */

/** The nonce ends up in an HTML attribute and is compared as an opaque token. */
const NONCE_PATTERN = /^[A-Za-z0-9_-]{1,64}$/;

/** Whether the iframe may select and annotate; readonly only intercepts links. */
export type ReportDocMode = "full" | "readonly";

export interface ReportDocOptions {
  nonce: string;
  mode: ReportDocMode;
  /** The same-origin absolute URL of the SPA's `report-bridge.js`. */
  bridgeURL: string;
}

const INJECTION_TOKEN =
  /<!--|-->|<script(?=[\s>/])|<\/script(?=[\s>/])|<style(?=[\s>/])|<\/style(?=[\s>/])|<\/body\s*>|<\/html\s*>/gi;

interface InjectionPoints {
  /** Offsets of every safe `</body>`, in document order. */
  body: number[];
  /** Offsets of every safe `</html>`, in document order. */
  html: number[];
}

/**
 * Scans once, ignoring tags that only appear inside a comment or inside a
 * script/style element's raw text. HTML parsing ends a script at the first
 * `</script>` regardless of JS strings, so this matches what the browser does.
 */
function scanInjectionPoints(content: string): InjectionPoints {
  const points: InjectionPoints = { body: [], html: [] };
  let state: "text" | "comment" | "script" | "style" = "text";

  for (const match of content.matchAll(INJECTION_TOKEN)) {
    const token = match[0].toLowerCase();
    const offset = match.index ?? 0;

    if (state === "comment") {
      if (token === "-->") {
        state = "text";
      }
      continue;
    }
    if (state === "script") {
      if (token.startsWith("</script")) {
        state = "text";
      }
      continue;
    }
    if (state === "style") {
      if (token.startsWith("</style")) {
        state = "text";
      }
      continue;
    }

    if (token === "<!--") {
      state = "comment";
    } else if (token.startsWith("<script")) {
      state = "script";
    } else if (token.startsWith("<style")) {
      state = "style";
    } else if (token.startsWith("</body")) {
      points.body.push(offset);
    } else if (token.startsWith("</html")) {
      points.html.push(offset);
    }
  }

  return points;
}

/** Escapes a value for a double-quoted HTML attribute. */
function escapeAttribute(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/"/g, "&quot;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
}

/**
 * The same-origin absolute URL of the bridge asset the SPA serves. Resolved
 * against the current document so a build deployed under a path prefix keeps
 * working, and absolute because a srcdoc document's base URL is the parent page.
 */
export function reportBridgeURL(base = import.meta.env.BASE_URL): string {
  return new URL("report-bridge.js", new URL(base, window.location.href)).href;
}

/**
 * Returns `content` with the bridge script inserted before the last safe
 * `</body>`, else before the last safe `</html>`, else appended. Everything
 * else in the document is left byte-for-byte untouched.
 */
export function buildReportDoc(
  content: string,
  options: ReportDocOptions
): string {
  if (!NONCE_PATTERN.test(options.nonce)) {
    throw new Error(
      "report doc nonce must match [A-Za-z0-9_-]{1,64}: " + options.nonce
    );
  }

  const script =
    `<script src="${escapeAttribute(options.bridgeURL)}"` +
    ` data-nonce="${options.nonce}" data-mode="${options.mode}"></script>`;

  const points = scanInjectionPoints(content);
  const offset =
    points.body.length > 0
      ? points.body[points.body.length - 1]
      : points.html.length > 0
        ? points.html[points.html.length - 1]
        : content.length;

  return content.slice(0, offset) + script + content.slice(offset);
}
