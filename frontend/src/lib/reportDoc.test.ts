import { describe, expect, it } from "vitest";
import {
  buildReportDoc,
  type ReportDocOptions,
  reportBridgeURL,
} from "./reportDoc";

const OPTIONS: ReportDocOptions = {
  nonce: "nonce_123",
  mode: "readonly",
  bridgeURL: "https://app.example/report-bridge.js",
};

const BRIDGE = `<script src="https://app.example/report-bridge.js" data-nonce="nonce_123" data-mode="readonly"></script>`;

function build(
  content: string,
  options: Partial<ReportDocOptions> = {}
): string {
  return buildReportDoc(content, { ...OPTIONS, ...options });
}

/** The report content with the injected script taken back out. */
function withoutBridge(doc: string, script = BRIDGE): string {
  expect(doc).toContain(script);
  return doc.replace(script, "");
}

describe("buildReportDoc", () => {
  it("inserts the bridge before the document body close and changes nothing else", () => {
    const content =
      "<!doctype html><html><head><title>Q</title></head><body><h1>All good.</h1></body></html>";
    const doc = build(content);

    expect(doc).toBe(
      "<!doctype html><html><head><title>Q</title></head><body><h1>All good.</h1>" +
        BRIDGE +
        "</body></html>"
    );
    expect(withoutBridge(doc)).toBe(content);
  });

  it("appends to a fragment with no body or html close", () => {
    const content = "<h1>Fragment</h1><p>No document wrapper.</p>";
    expect(build(content)).toBe(content + BRIDGE);
  });

  it("recognizes an uppercase body close", () => {
    const content = "<HTML><BODY><P>Upper</P></BODY></HTML>";
    expect(build(content)).toBe(
      "<HTML><BODY><P>Upper</P>" + BRIDGE + "</BODY></HTML>"
    );
  });

  it("falls back to before the html close when there is no body", () => {
    const content = "<html><head></head><p>Bare</p></html>";
    expect(build(content)).toBe(
      "<html><head></head><p>Bare</p>" + BRIDGE + "</html>"
    );
  });

  it("ignores a body close inside an HTML comment", () => {
    const content = "<body><p>Real</p><!-- </body> --></body></html>";
    expect(build(content)).toBe(
      "<body><p>Real</p><!-- </body> -->" + BRIDGE + "</body></html>"
    );
  });

  it("ignores a body close inside script and style raw text", () => {
    const content =
      '<body><script>var end = "</body>";</script><style>/* </body> */</style></body></html>';
    expect(build(content)).toBe(
      '<body><script>var end = "</body>";</script><style>/* </body> */</style>' +
        BRIDGE +
        "</body></html>"
    );
  });

  it("ignores a body close inside a textarea or title", () => {
    const textarea = "<body><textarea></body></textarea></body>";
    expect(build(textarea)).toBe(
      "<body><textarea></body></textarea>" + BRIDGE + "</body>"
    );
    const title =
      "<html><head><title></body></title></head><body>x</body></html>";
    expect(build(title)).toBe(
      "<html><head><title></body></title></head><body>x" +
        BRIDGE +
        "</body></html>"
    );
  });

  it("ignores a body close inside the other raw-text elements", () => {
    for (const element of ["xmp", "noembed", "noframes", "noscript"]) {
      const content = `<body><${element}></body></${element}></body></html>`;
      expect(build(content)).toBe(
        `<body><${element}></body></${element}>` + BRIDGE + "</body></html>"
      );
    }
  });

  it("treats everything after plaintext as text", () => {
    const content = "<body><plaintext></body></html>";
    // The element never closes, so the browser never sees those closes: append.
    expect(build(content)).toBe(content + BRIDGE);
  });

  it("ignores a body close inside an inert template", () => {
    const content = "<body><template><p></body></p></template></body></html>";
    expect(build(content)).toBe(
      "<body><template><p></body></p></template>" + BRIDGE + "</body></html>"
    );
  });

  it("tracks nested templates and resumes after the outermost close", () => {
    const content =
      "<template><template></body></template></body></template><body>x</body>";
    expect(build(content)).toBe(
      "<template><template></body></template></body></template><body>x" +
        BRIDGE +
        "</body>"
    );
  });

  it("ignores a body close inside a quoted attribute value", () => {
    const content = '<body><div title="</body>">x</div></body></html>';
    expect(build(content)).toBe(
      '<body><div title="</body>">x</div>' + BRIDGE + "</body></html>"
    );
  });

  it("injects before the last body close when the document has several", () => {
    const content = "<body>one</body><div><body>two</body></div>";
    expect(build(content)).toBe(
      "<body>one</body><div><body>two" + BRIDGE + "</body></div>"
    );
  });

  it("uses the last html close when the only body close is in a comment", () => {
    const content = "<p>x</p><!-- </body> --></html>";
    expect(build(content)).toBe(
      "<p>x</p><!-- </body> -->" + BRIDGE + "</html>"
    );
  });

  it("treats stray closing tokens in text as ordinary text", () => {
    const content =
      "<p>--&gt; and </script> are not real here.</p></body></html>";
    expect(build(content)).toBe(
      "<p>--&gt; and </script> are not real here.</p>" +
        BRIDGE +
        "</body></html>"
    );
  });

  it("escapes the bridge URL into the attribute", () => {
    const content = "<body>x</body>";
    const doc = build(content, { bridgeURL: 'https://app.example/a"b<c>.js' });
    expect(doc).toContain(
      'src="https://app.example/a&quot;b&lt;c&gt;.js" data-nonce="nonce_123"'
    );
  });

  it("carries the requested mode", () => {
    expect(build("<body>x</body>", { mode: "full" })).toContain(
      'data-mode="full"'
    );
  });

  it("rejects a nonce that is not an opaque token", () => {
    for (const nonce of ["", "has space", 'quote"', "a".repeat(65)]) {
      expect(() => build("<body>x</body>", { nonce })).toThrow(/nonce/);
    }
    expect(build("<body>x</body>", { nonce: "A-z_09" })).toContain(
      'data-nonce="A-z_09"'
    );
  });
});

describe("reportBridgeURL", () => {
  it("resolves the asset against the page origin", () => {
    expect(reportBridgeURL("/")).toBe(
      `${window.location.origin}/report-bridge.js`
    );
  });

  it("keeps a deployment path prefix", () => {
    expect(reportBridgeURL("/app/")).toBe(
      `${window.location.origin}/app/report-bridge.js`
    );
  });
});
