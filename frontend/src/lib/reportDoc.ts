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

interface InjectionPoints {
  /** Offsets of every safe `</body>`, in document order. */
  body: number[];
  /** Offsets of every safe `</html>`, in document order. */
  html: number[];
}

/**
 * Elements whose content the HTML parser does not tokenize as markup, so a
 * `</body>` inside one is literal text. `plaintext` is special: it has no close
 * tag and swallows the rest of the document, so nothing after it is a safe
 * injection point either.
 */
const RAW_TEXT_ELEMENTS = new Set([
  "script",
  "style",
  "textarea",
  "title",
  "xmp",
  "noembed",
  "noframes",
  "noscript",
  "plaintext",
]);

function isAsciiLetter(character: string): boolean {
  const code = character.charCodeAt(0);
  return (code >= 0x41 && code <= 0x5a) || (code >= 0x61 && code <= 0x7a);
}

function isTagNameCharacter(character: string): boolean {
  const code = character.charCodeAt(0);
  return (
    isAsciiLetter(character) ||
    (code >= 0x30 && code <= 0x39) ||
    character === "-" ||
    character === ":" ||
    character === "_"
  );
}

/**
 * Finds the end of a tag starting at `index` (just after the tag name), taking
 * quoted attribute values into account so a `>` inside an attribute does not end
 * the tag early. Returns the index after the closing `>`.
 */
function skipTag(content: string, index: number): number {
  let quote = "";
  for (let cursor = index; cursor < content.length; cursor += 1) {
    const character = content[cursor];
    if (quote !== "") {
      if (character === quote) {
        quote = "";
      }
      continue;
    }
    if (character === '"' || character === "'") {
      quote = character;
    } else if (character === ">") {
      return cursor + 1;
    }
  }
  return content.length;
}

/**
 * Scans the document once and records the offsets of safe `</body>` and
 * `</html>` end tags. It tracks comments, quoted attribute values, raw-text
 * elements (see {@link RAW_TEXT_ELEMENTS}) and the inert content of
 * `<template>`, because a tag-looking string in any of those is not a document
 * close. A malformed document simply yields no safe point and the bridge is
 * appended at the end.
 */
function scanInjectionPoints(content: string): InjectionPoints {
  const points: InjectionPoints = { body: [], html: [] };
  const lower = content.toLowerCase();
  let state: "text" | "comment" | "rawtext" = "text";
  let rawTextElement = "";
  // Template content is inert: it is parsed into a document fragment, never
  // instantiated, so its tags are not the outer document's. Track the nesting
  // depth and ignore everything inside.
  let templateDepth = 0;
  let index = 0;

  while (index < content.length) {
    if (state === "text") {
      if (content.startsWith("<!--", index)) {
        state = "comment";
        index += 4;
        continue;
      }
      if (content[index] !== "<") {
        index += 1;
        continue;
      }
      let cursor = index + 1;
      let closing = false;
      if (lower[cursor] === "/") {
        closing = true;
        cursor += 1;
      }
      const nameStart = cursor;
      while (cursor < content.length && isTagNameCharacter(content[cursor])) {
        cursor += 1;
      }
      const name = lower.slice(nameStart, cursor);
      if (name === "") {
        index += 1;
        continue;
      }
      if (name === "template") {
        if (closing) {
          if (templateDepth > 0) {
            templateDepth -= 1;
          }
        } else {
          templateDepth += 1;
        }
      } else if (closing) {
        if (templateDepth === 0) {
          if (name === "body") {
            points.body.push(index);
          } else if (name === "html") {
            points.html.push(index);
          }
        }
      } else if (RAW_TEXT_ELEMENTS.has(name)) {
        state = "rawtext";
        rawTextElement = name;
        index = cursor;
        continue;
      }
      index = skipTag(content, cursor);
      continue;
    }

    if (state === "comment") {
      const close = content.indexOf("-->", index);
      if (close < 0) {
        break;
      }
      state = "text";
      index = close + 3;
      continue;
    }

    // `plaintext` never closes: the rest of the document is its text.
    if (rawTextElement === "plaintext") {
      break;
    }
    // Raw text: the browser ends it at the first matching close tag, regardless
    // of JS strings or quoted text inside.
    const close = lower.indexOf(`</${rawTextElement}`, index);
    if (close < 0) {
      break;
    }
    state = "text";
    index = skipTag(content, close + rawTextElement.length + 2);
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
