import { describe, expect, it } from "vitest";
import {
  qualityCitationNumber,
  qualityReferenceSurface,
} from "./dataQualityReference";

describe("qualityCitationNumber", () => {
  it("reads the citation the server wrote as the link text", () => {
    expect(qualityCitationNumber("#125")).toBe(125);
    expect(qualityCitationNumber(" #7 ")).toBe(7);
    expect(qualityCitationNumber("#125 · Null rate")).toBe(125);
    expect(qualityCitationNumber("#9541 · stock_alert.created_at…")).toBe(9541);
  });

  it("refuses text that is not one citation token", () => {
    expect(qualityCitationNumber("#0")).toBeNull();
    expect(qualityCitationNumber("#012")).toBeNull();
    expect(qualityCitationNumber("#125abc")).toBeNull();
    expect(qualityCitationNumber("issue #125")).toBeNull();
    expect(qualityCitationNumber("#")).toBeNull();
    expect(qualityCitationNumber("125")).toBeNull();
    expect(qualityCitationNumber("#125 ·")).toBeNull();
    expect(qualityCitationNumber("#99999999999999999999")).toBeNull();
  });
});

describe("qualityReferenceSurface", () => {
  it("reads the kind the route names", () => {
    expect(
      qualityReferenceSurface(
        "/data-quality/issues/workspaces/ws/qualityIssues/r1"
      )
    ).toBe("issue");
    expect(
      qualityReferenceSurface(
        "/data-quality/executions/workspaces/ws/qualityExecutions/6451"
      )
    ).toBe("execution");
    expect(
      qualityReferenceSurface(
        "/data-quality/rules/workspaces/ws/qualityRules/r460"
      )
    ).toBe("check");
    expect(qualityReferenceSurface("/data-quality/suggestions")).toBe(
      "suggestion"
    );
    expect(
      qualityReferenceSurface(
        "/data-quality/agents/ws/agent-1/drafts?draft=workspaces/ws/qualitySuggestions/s1"
      )
    ).toBe("suggestion");
  });

  it("does not claim a route that opens no citation", () => {
    expect(qualityReferenceSurface("/data-quality")).toBeNull();
    expect(qualityReferenceSurface("/data-quality/targets/x")).toBeNull();
    expect(qualityReferenceSurface("/explain-sql")).toBeNull();
    expect(qualityReferenceSurface("https://example.com")).toBeNull();
    expect(
      qualityReferenceSurface("/data-quality/agents/ws/agent-1/subagents")
    ).toBeNull();
  });
});
