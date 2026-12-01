import { describe, expect, it } from "vitest";
import { prepareReportMarkdown } from "./reportMarkdown";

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
