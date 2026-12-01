import { create } from "@bufbuild/protobuf";
import {
  GetReportContentRequestSchema,
  GetReportRequestSchema,
  ListReportsRequestSchema,
  type Report,
  ReportListView,
} from "@/types/proto-es/v1/report_service_pb";
import { reportClient } from "./client";
import type { ListPage } from "./list";

const WORKSPACE_PARENT = "workspaces/-";

/** Read one report's metadata (title, format, owner, permissions). */
export async function getReport(
  name: string,
  signal?: AbortSignal
): Promise<Report> {
  const request = create(GetReportRequestSchema, { name });
  return await reportClient.getReport(request, { signal });
}

/** The filters a report list accepts. */
export interface ReportListOptions {
  /** Defaults to the current workspace. */
  parent?: string;
  /** UNSPECIFIED is OWNED for a member and ALL for an administrator. */
  view?: ReportListView;
  /** Required for `REPORT_LIST_VIEW_AGENT`. */
  agent?: string;
  pageSize?: number;
  pageToken?: string;
  /** A case-insensitive title search. */
  search?: string;
  signal?: AbortSignal;
}

/** One page of reports; the caller follows `nextPageToken` for more. */
export async function listReports(
  options: ReportListOptions = {}
): Promise<ListPage<Report>> {
  const request = create(ListReportsRequestSchema, {
    parent: options.parent ?? WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
    view: options.view ?? ReportListView.UNSPECIFIED,
    agent: options.agent ?? "",
    search: options.search ?? "",
  });
  const response = await reportClient.listReports(request, {
    signal: options.signal,
  });
  return { items: response.reports, nextPageToken: response.nextPageToken };
}

/** One report's exact bytes and the content type they were stored under. */
export interface ReportContent {
  bytes: Uint8Array;
  contentType: string;
  sha256: string;
}

/** Read one report's exact bytes. The response is bounded by the format's cap. */
export async function getReportContent(
  name: string,
  signal?: AbortSignal
): Promise<ReportContent> {
  const request = create(GetReportContentRequestSchema, { name });
  const response = await reportClient.getReportContent(request, { signal });
  return {
    bytes: response.content,
    contentType: response.contentType,
    sha256: response.sha256,
  };
}
