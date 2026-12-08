import { create } from "@bufbuild/protobuf";
import type { Timestamp } from "@bufbuild/protobuf/wkt";
import type { MetaType } from "@/types/proto-es/v1/database_service_pb";
import {
  CreateReportCommentRequestSchema,
  CreateReportShareLinkRequestSchema,
  DeleteReportCommentRequestSchema,
  DeleteReportRequestSchema,
  GetReportContentRequestSchema,
  GetReportRequestSchema,
  GetSharedReportContentRequestSchema,
  GetSharedReportRequestSchema,
  ListReportCommentsRequestSchema,
  ListReportShareCandidatesRequestSchema,
  ListReportsRequestSchema,
  type Report,
  type ReportAnchor,
  type ReportComment,
  ReportListView,
  type ReportShareCandidate,
  ResolveReportCommentRequestSchema,
  RevokeReportShareLinkRequestSchema,
  SaveQualityReportRequestSchema,
  SetReportSharingRequestSchema,
  type SharedReport,
  UpdateReportCommentRequestSchema,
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
  /** Only reports created at or after this instant. */
  startTime?: Timestamp;
  /** Only reports created before this instant; omitted leaves the range open. */
  endTime?: Timestamp;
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
    startTime: options.startTime,
    endTime: options.endTime,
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

/** The options for creating (or rotating) a report's public link. */
export interface CreateReportShareLinkOptions {
  /** Format: workspaces/{workspace}/reports/{report}. */
  report: string;
  /** When the link stops working; omitted means it does not expire. */
  expiresAt?: Timestamp;
  signal?: AbortSignal;
}

/** The one-time answer of a link creation: the token and the report's new state. */
export interface CreatedReportShareLink {
  /** The plaintext token. Shown once; the server keeps only its digest. */
  token: string;
  report: Report;
}

/**
 * Create or rotate a report's anonymous public link. A second call rotates: the
 * previous link stops working immediately. The token is returned exactly once.
 */
export async function createReportShareLink(
  options: CreateReportShareLinkOptions
): Promise<CreatedReportShareLink> {
  const request = create(CreateReportShareLinkRequestSchema, {
    report: options.report,
    expiresAt: options.expiresAt,
  });
  const response = await reportClient.createReportShareLink(request, {
    signal: options.signal,
  });
  return { token: response.token, report: response.report as Report };
}

/**
 * Revoke a report's public link and return the report's new state. Revoking
 * when no link exists is a no-op, so the caller can always converge.
 */
export async function revokeReportShareLink(
  report: string,
  signal?: AbortSignal
): Promise<Report> {
  const request = create(RevokeReportShareLinkRequestSchema, { report });
  const response = await reportClient.revokeReportShareLink(request, {
    signal,
  });
  return response.report as Report;
}

/**
 * Read a public link's report without a credential. The token travels in the
 * POST body; an invalid, expired or revoked one answers NotFound.
 */
export async function getSharedReport(
  token: string,
  signal?: AbortSignal
): Promise<SharedReport> {
  const request = create(GetSharedReportRequestSchema, { token });
  return await reportClient.getSharedReport(request, { signal });
}

/** A shared link's exact bytes; there is no content hash on the anonymous path. */
export interface SharedReportContent {
  bytes: Uint8Array;
  contentType: string;
}

/** Read a public link's exact bytes. */
export async function getSharedReportContent(
  token: string,
  signal?: AbortSignal
): Promise<SharedReportContent> {
  const request = create(GetSharedReportContentRequestSchema, { token });
  const response = await reportClient.getSharedReportContent(request, {
    signal,
  });
  return { bytes: response.content, contentType: response.contentType };
}

/** One page of comment threads, roots followed by their replies. */
export interface ReportCommentListOptions {
  /** Format: workspaces/{workspace}/reports/{report}. */
  report: string;
  /** False lists only open threads. */
  includeResolved?: boolean;
  pageSize?: number;
  pageToken?: string;
  signal?: AbortSignal;
}

/** Read one report's comment threads. */
export async function listReportComments(
  options: ReportCommentListOptions
): Promise<ListPage<ReportComment>> {
  const request = create(ListReportCommentsRequestSchema, {
    parent: options.report,
    includeResolved: options.includeResolved ?? false,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
  });
  const response = await reportClient.listReportComments(request, {
    signal: options.signal,
  });
  return {
    items: response.comments,
    nextPageToken: response.nextPageToken,
  };
}

/** The options for writing one comment or reply. */
export interface CreateReportCommentOptions {
  /** Format: workspaces/{workspace}/reports/{report}. */
  report: string;
  messageBody: string;
  /** Required on a thread root; omitted on a reply. */
  anchor?: ReportAnchor;
  /** Format: workspaces/{workspace}/reports/{report}/comments/{comment}. */
  replyTo?: string;
  signal?: AbortSignal;
}

/** Write one anchored comment or reply. */
export async function createReportComment(
  options: CreateReportCommentOptions
): Promise<ReportComment> {
  const request = create(CreateReportCommentRequestSchema, {
    parent: options.report,
    messageBody: options.messageBody,
    anchor: options.anchor,
    replyTo: options.replyTo ?? "",
  });
  return await reportClient.createReportComment(request, {
    signal: options.signal,
  });
}

/** Edit one's own comment inside the edit window. */
export async function updateReportComment(
  name: string,
  messageBody: string,
  signal?: AbortSignal
): Promise<ReportComment> {
  const request = create(UpdateReportCommentRequestSchema, {
    name,
    messageBody,
  });
  return await reportClient.updateReportComment(request, { signal });
}

/** Soft-delete one comment. */
export async function deleteReportComment(
  name: string,
  signal?: AbortSignal
): Promise<void> {
  const request = create(DeleteReportCommentRequestSchema, { name });
  await reportClient.deleteReportComment(request, { signal });
}

/** Resolve or reopen one thread. */
export async function resolveReportComment(
  name: string,
  resolved: boolean,
  signal?: AbortSignal
): Promise<ReportComment> {
  const request = create(ResolveReportCommentRequestSchema, { name, resolved });
  return await reportClient.resolveReportComment(request, { signal });
}

/** Soft-delete one report. Every read answers NotFound afterwards. */
export async function deleteReport(
  name: string,
  signal?: AbortSignal
): Promise<void> {
  const request = create(DeleteReportRequestSchema, { name });
  await reportClient.deleteReport(request, { signal });
}

/** The options for saving one target's quality report as a durable report. */
export interface SaveQualityReportOptions {
  /** Format: workspaces/{workspace}. */
  parent?: string;
  targetGuid: string;
  metaType: MetaType;
  trendDays?: number;
  title?: string;
  language?: string;
  /** The size the caller previewed; a changed document is refused. */
  expectedSizeBytes?: bigint;
  signal?: AbortSignal;
}

/**
 * Save a target's quality report. It renders through the same path the download
 * uses, so the saved document is the exported one; a retried save of identical
 * bytes returns the report already written.
 */
export async function saveQualityReport(
  options: SaveQualityReportOptions
): Promise<Report> {
  const request = create(SaveQualityReportRequestSchema, {
    parent: options.parent ?? WORKSPACE_PARENT,
    targetGuid: options.targetGuid,
    metaType: options.metaType,
    trendDays: options.trendDays ?? 0,
    title: options.title ?? "",
    language: options.language ?? "",
    expectedSizeBytes: options.expectedSizeBytes ?? 0n,
  });
  return await reportClient.saveQualityReport(request, {
    signal: options.signal,
  });
}
