import {
  type Report,
  ReportSource,
  ReportViewer,
} from "@/types/proto-es/v1/report_service_pb";

/**
 * Resource-name and route helpers for reports, plus the one answer to "may this
 * report do that" the server already computed.
 *
 * A report is a first-class resource with a stable URL
 * (`workspaces/{workspace}/reports/{report}` → `/reports/{workspace}/{id}`), so
 * every surface that links to one builds the address through these helpers. The
 * per-report actions are read from `viewer_permissions`: a report is not a
 * metadata resource and its permission family is not `Scopeable`, so an IAM
 * check would answer false for everyone.
 */

/** The route params a report page needs: its real workspace and resource id. */
export interface ReportRouteParams {
  [key: string]: string;
  workspace: string;
  reportId: string;
}

/** The per-object actions the server may put in `Report.viewer_permissions`. */
export type ReportPermission = "read" | "manage" | "manageAll" | "comment";

/** Splits `workspaces/{workspace}/reports/{id}` into route params. */
export function reportRouteParams(name: string): ReportRouteParams | undefined {
  const parts = name.split("/");
  if (parts.length < 4 || parts[0] !== "workspaces" || parts[2] !== "reports") {
    return undefined;
  }
  if (parts[1] === "" || parts[3] === "") {
    return undefined;
  }
  return { workspace: parts[1], reportId: parts[3] };
}

/** Builds the full resource name from route params. */
export function reportName(workspace: string, reportId: string): string {
  return `workspaces/${workspace}/reports/${reportId}`;
}

/** Builds the report's product URL from its workspace and resource id. */
export function reportPath(workspace: string, resourceId: string): string {
  return `/reports/${workspace}/${resourceId}`;
}

/**
 * Builds the anonymous page URL of a public link. The token is the path
 * segment, so the page URL is the credential and every caller must treat it as
 * one (no logging, no share buttons, no Referer).
 */
export function publicReportPath(token: string): string {
  return `/share/${encodeURIComponent(token)}`;
}

/**
 * Builds the report page route from the full resource name. A name that is not a
 * report falls back to the list, so a caller never pushes a broken route.
 */
export function reportRoute(
  name: string
): { name: "Report"; params: ReportRouteParams } | { name: "Reports" } {
  const params = reportRouteParams(name);
  return params === undefined
    ? { name: "Reports" }
    : { name: "Report", params };
}

/** Whether the server said this caller may perform `permission` on the report. */
export function reportViewerCan(
  report: Pick<Report, "viewerPermissions">,
  permission: ReportPermission
): boolean {
  return report.viewerPermissions.includes(permission);
}

/** The label key naming what produced a report. */
export function reportSourceLabelKey(source: ReportSource): string {
  switch (source) {
    case ReportSource.AGENT:
      return "report.source.agent";
    case ReportSource.SYSTEM:
      return "report.source.system";
    case ReportSource.USER:
      return "report.source.user";
    default:
      return "report.source.unspecified";
  }
}

/** The label key for a report's format badge. */
export function reportFormatLabelKey(viewer: ReportViewer): string {
  switch (viewer) {
    case ReportViewer.MARKDOWN:
      return "report.format.markdown";
    case ReportViewer.HTML:
      return "report.format.html";
    case ReportViewer.DOWNLOAD:
      return "report.format.download";
    default:
      return "report.format.unspecified";
  }
}

/** The filename extension each known stored content type downloads as. */
const CONTENT_TYPE_EXTENSIONS: Readonly<Record<string, string>> = {
  "text/markdown": "md",
  "text/x-markdown": "md",
  "text/html": "html",
  "text/plain": "txt",
  "text/csv": "csv",
  "application/json": "json",
  "application/pdf": "pdf",
};

/**
 * The extension a download should carry. A content type the client does not know
 * falls back to its subtype (`application/vnd.ms-excel` → `vndmsexcel`), which is
 * still an honest name, and to `txt` when there is no subtype at all.
 */
function extensionFor(contentType: string): string {
  const normalized = contentType.split(";")[0].trim().toLowerCase();
  const known = CONTENT_TYPE_EXTENSIONS[normalized];
  if (known !== undefined) {
    return known;
  }
  const subtype = normalized.split("/")[1] ?? "";
  const candidate = subtype.replace(/[^a-z0-9]+/g, "");
  return candidate === "" ? "txt" : candidate;
}

/**
 * The filename a report downloads under: its title with path separators and
 * whitespace folded to hyphens, plus the extension of its stored content type.
 * The title is the only user-visible part; an empty one falls back to `report`.
 */
export function reportFileName(title: string, contentType: string): string {
  const stem =
    title
      .trim()
      .replace(/[\s\\/:*?"<>|]+/g, "-")
      .replace(/-+/g, "-")
      .replace(/^-+|-+$/g, "") || "report";
  return `${stem}.${extensionFor(contentType)}`;
}

/** The route hash a comment deep-links to; undefined for a non-comment name. */
export function reportCommentAnchorId(commentName: string): string | undefined {
  const parts = commentName.split("/");
  if (parts.length < 2 || parts[parts.length - 2] !== "comments") {
    return undefined;
  }
  const id = parts[parts.length - 1];
  return id === "" ? undefined : `comment-${id}`;
}

/**
 * The full app path of one comment: the report page plus the comment's hash,
 * which the page scrolls to and highlights. Undefined when either name is not a
 * report/comment name, so a malformed notification renders no link.
 */
export function reportCommentHref(
  reportName: string,
  commentName: string
): string | undefined {
  const params = reportRouteParams(reportName);
  const anchor = reportCommentAnchorId(commentName);
  if (params === undefined || anchor === undefined) {
    return undefined;
  }
  return `${reportPath(params.workspace, params.reportId)}#${anchor}`;
}

/** The per-comment actions the server may put in viewer_permissions. */
export type ReportCommentPermission = "comment" | "edit" | "delete" | "resolve";

/** Whether the server said this caller may perform `permission` on the comment. */
export function reportCommentViewerCan(
  comment: { viewerPermissions: string[] },
  permission: ReportCommentPermission
): boolean {
  return comment.viewerPermissions.includes(permission);
}
