import { create } from "@bufbuild/protobuf";
import {
  GetReportContentRequestSchema,
  GetReportRequestSchema,
  ListReportShareCandidatesRequestSchema,
  ListReportsRequestSchema,
  type Report,
  ReportListView,
  type ReportShareCandidate,
  SetReportSharingRequestSchema,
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

/** The options a sharing write accepts. */
export interface SetReportSharingOptions {
  /** Format: workspaces/{workspace}/reports/{report}. */
  report: string;
  /** The complete member list, replacing the stored one. */
  members: string[];
  /** Share with every signed-in workspace member. */
  workspaceVisible: boolean;
  signal?: AbortSignal;
}

/**
 * Replace a report's sharing in one write: the complete canonical member list
 * (`users/{id}`, `groups/{email}`) plus workspace visibility. Members and
 * workspace visibility coexist rather than excluding each other, and the
 * response is the report with the sharing it now stores.
 */
export async function setReportSharing(
  options: SetReportSharingOptions
): Promise<Report> {
  const request = create(SetReportSharingRequestSchema, {
    report: options.report,
    members: options.members,
    workspaceVisible: options.workspaceVisible,
  });
  return await reportClient.setReportSharing(request, {
    signal: options.signal,
  });
}

/** The options the share candidate search accepts. */
export interface ReportShareCandidateOptions {
  /** Defaults to the current workspace. */
  parent?: string;
  /** A case-insensitive name search; empty returns the first page. */
  query: string;
  pageSize?: number;
  signal?: AbortSignal;
}

/**
 * The members a report can be shared with, searched by name. A user candidate
 * carries a display name only — never an email address — while a group's
 * canonical member is its email by definition.
 */
export async function listReportShareCandidates(
  options: ReportShareCandidateOptions
): Promise<ReportShareCandidate[]> {
  const request = create(ListReportShareCandidatesRequestSchema, {
    parent: options.parent ?? WORKSPACE_PARENT,
    query: options.query,
    pageSize: options.pageSize ?? 20,
  });
  const response = await reportClient.listReportShareCandidates(request, {
    signal: options.signal,
  });
  return response.candidates;
}
