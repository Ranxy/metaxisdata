import { describe, expect, it } from "vitest";
import {
  ReportSource,
  ReportViewer,
} from "@/types/proto-es/v1/report_service_pb";
import {
  publicReportPath,
  reportCommentAnchorId,
  reportCommentHref,
  reportCommentViewerCan,
  reportFileName,
  reportFormatLabelKey,
  reportName,
  reportPath,
  reportRoute,
  reportRouteParams,
  reportSourceLabelKey,
  reportViewerCan,
} from "@/utils/report";

describe("report resource names and routes", () => {
  it("splits a report name into its route params", () => {
    expect(reportRouteParams("workspaces/ws/reports/r1")).toEqual({
      workspace: "ws",
      reportId: "r1",
    });
  });

  it("rejects a name that is not a report", () => {
    expect(reportRouteParams("workspaces/ws/qualityAgents/a1")).toBeUndefined();
    expect(reportRouteParams("instances/ws/reports/r1")).toBeUndefined();
    expect(reportRouteParams("workspaces/ws/reports")).toBeUndefined();
    expect(reportRouteParams("workspaces//reports/r1")).toBeUndefined();
    expect(reportRouteParams("workspaces/ws/reports/")).toBeUndefined();
  });

  it("builds the name, path and route on the same address", () => {
    expect(reportName("ws", "r1")).toBe("workspaces/ws/reports/r1");
    expect(reportPath("ws", "r1")).toBe("/reports/ws/r1");
    expect(reportRoute("workspaces/ws/reports/r1")).toEqual({
      name: "Report",
      params: { workspace: "ws", reportId: "r1" },
    });
  });

  it("falls back to the list for a name that is not a report", () => {
    expect(reportRoute("workspaces/ws/qualityAgents/a1")).toEqual({
      name: "Reports",
    });
  });
});

describe("reportViewerCan", () => {
  const report = { viewerPermissions: ["read", "comment"] };

  it("answers from the server's per-object permissions", () => {
    expect(reportViewerCan(report, "read")).toBe(true);
    expect(reportViewerCan(report, "comment")).toBe(true);
  });

  it("refuses actions the server did not grant", () => {
    expect(reportViewerCan(report, "manage")).toBe(false);
    expect(reportViewerCan({ viewerPermissions: [] }, "read")).toBe(false);
  });
});

describe("report labels", () => {
  it("names every report source", () => {
    expect(reportSourceLabelKey(ReportSource.AGENT)).toBe(
      "report.source.agent"
    );
    expect(reportSourceLabelKey(ReportSource.SYSTEM)).toBe(
      "report.source.system"
    );
    expect(reportSourceLabelKey(ReportSource.USER)).toBe("report.source.user");
    expect(reportSourceLabelKey(ReportSource.UNSPECIFIED)).toBe(
      "report.source.unspecified"
    );
  });

  it("falls back to the unspecified source for a value this build does not know", () => {
    expect(reportSourceLabelKey(99 as ReportSource)).toBe(
      "report.source.unspecified"
    );
  });

  it("names every viewer as a format badge", () => {
    expect(reportFormatLabelKey(ReportViewer.MARKDOWN)).toBe(
      "report.format.markdown"
    );
    expect(reportFormatLabelKey(ReportViewer.HTML)).toBe("report.format.html");
    expect(reportFormatLabelKey(ReportViewer.DOWNLOAD)).toBe(
      "report.format.download"
    );
    expect(reportFormatLabelKey(ReportViewer.UNSPECIFIED)).toBe(
      "report.format.unspecified"
    );
  });

  it("falls back to download for a viewer this build does not know", () => {
    expect(reportFormatLabelKey(99 as ReportViewer)).toBe(
      "report.format.unspecified"
    );
  });
});

describe("reportFileName", () => {
  it("uses the stored content type's extension", () => {
    expect(reportFileName("Weekly quality", "text/markdown")).toBe(
      "Weekly-quality.md"
    );
    expect(reportFileName("Weekly quality", "text/html; charset=utf-8")).toBe(
      "Weekly-quality.html"
    );
  });

  it("falls back to the subtype for a content type it does not know", () => {
    expect(reportFileName("Export", "application/vnd.ms-excel")).toBe(
      "Export.vndmsexcel"
    );
    expect(reportFileName("Export", "")).toBe("Export.txt");
  });

  it("folds path separators and whitespace so the title is one filename", () => {
    expect(reportFileName("  Q3 / revenue  report ", "text/plain")).toBe(
      "Q3-revenue-report.txt"
    );
  });

  it("falls back to a generic stem when the title carries no usable characters", () => {
    expect(reportFileName("   ", "text/plain")).toBe("report.txt");
    expect(reportFileName("///", "text/plain")).toBe("report.txt");
  });
});

describe("publicReportPath", () => {
  it("puts the token in one path segment so a share URL is copyable", () => {
    expect(publicReportPath("7fJt0Q-token")).toBe("/share/7fJt0Q-token");
  });

  it("escapes a token that would otherwise change the path", () => {
    expect(publicReportPath("a/b?c")).toBe("/share/a%2Fb%3Fc");
  });
});

describe("report comment addressing", () => {
  it("turns a comment name into its route hash", () => {
    expect(reportCommentAnchorId("workspaces/ws/reports/r1/comments/c2")).toBe(
      "comment-c2"
    );
    expect(reportCommentAnchorId("")).toBeUndefined();
  });

  it("builds a report page link with the comment anchor", () => {
    expect(
      reportCommentHref(
        "workspaces/ws/reports/r1",
        "workspaces/ws/reports/r1/comments/c2"
      )
    ).toBe("/reports/ws/r1#comment-c2");
  });

  it("refuses a name that is not a report or a comment", () => {
    expect(
      reportCommentHref("not-a-report", "workspaces/ws/reports/r1/comments/c2")
    ).toBeUndefined();
    expect(
      reportCommentHref("workspaces/ws/reports/r1", "no-comment")
    ).toBeUndefined();
  });

  it("answers per-comment actions from the server's list", () => {
    const comment = { viewerPermissions: ["comment", "edit"] };
    expect(reportCommentViewerCan(comment, "comment")).toBe(true);
    expect(reportCommentViewerCan(comment, "delete")).toBe(false);
  });
});
