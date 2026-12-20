import { create } from "@bufbuild/protobuf";
import {
  ApproveQualityAgentActionApprovalRequestSchema,
  DenyQualityAgentActionApprovalRequestSchema,
  GetQualityAgentActionApprovalRequestSchema,
  GetQualityAgentConversationRequestSchema,
  ListQualityAgentActionApprovalsRequestSchema,
  ListQualityAgentConversationsRequestSchema,
  ListQualityAgentRoomMessagesRequestSchema,
  type QualityAgentActionApproval,
  QualityAgentActionApprovalStatus,
  QualityAgentActionKind,
  type QualityAgentConversation,
  QualityAgentConversationKind,
  type QualityAgentRoomMessage,
  QualityAgentRoomSenderKind,
  ShareQualityAgentReportRequestSchema,
  type ShareQualityAgentReportResponse,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import { qualityAgentImClient } from "./client";
import { listAll } from "./list";

/** One page of one agent's conversations, newest activity first. */
export async function listQualityAgentConversationsPage(
  parent: string,
  options: {
    kind?: QualityAgentConversationKind;
    pageSize?: number;
    pageToken?: string;
    signal?: AbortSignal;
  } = {}
): Promise<{
  conversations: QualityAgentConversation[];
  nextPageToken: string;
}> {
  const response = await qualityAgentImClient.listQualityAgentConversations(
    create(ListQualityAgentConversationsRequestSchema, {
      parent,
      kind: options.kind ?? QualityAgentConversationKind.UNSPECIFIED,
      pageSize: options.pageSize ?? 50,
      pageToken: options.pageToken ?? "",
    }),
    { signal: options.signal }
  );
  return {
    conversations: response.qualityAgentConversations,
    nextPageToken: response.nextPageToken,
  };
}

/** Every conversation of one agent: its owner direct message and its bound groups. */
export async function listQualityAgentConversations(
  parent: string,
  options: { kind?: QualityAgentConversationKind; signal?: AbortSignal } = {}
): Promise<QualityAgentConversation[]> {
  return await listAll(async (pageToken) => {
    const page = await listQualityAgentConversationsPage(parent, {
      ...options,
      pageToken,
    });
    return { items: page.conversations, nextPageToken: page.nextPageToken };
  });
}

/** Read one conversation with its binding state and latest message. */
export async function getQualityAgentConversation(
  name: string,
  signal?: AbortSignal
): Promise<QualityAgentConversation> {
  return await qualityAgentImClient.getQualityAgentConversation(
    create(GetQualityAgentConversationRequestSchema, { name }),
    { signal }
  );
}

/** The filters and cursor one page of an agent's action approvals accepts. */
export interface QualityAgentActionApprovalListOptions {
  pageSize?: number;
  pageToken?: string;
  /** Empty lists every status; the server treats UNSPECIFIED values as no filter. */
  statuses?: QualityAgentActionApprovalStatus[];
  action?: QualityAgentActionKind;
  /** Optional conversation resource name filter. */
  conversation?: string;
  signal?: AbortSignal;
}

/** One page of one agent's action approvals, newest first. */
export async function listQualityAgentActionApprovalsPage(
  agentName: string,
  options: QualityAgentActionApprovalListOptions = {}
): Promise<{ approvals: QualityAgentActionApproval[]; nextPageToken: string }> {
  const response = await qualityAgentImClient.listQualityAgentActionApprovals(
    create(ListQualityAgentActionApprovalsRequestSchema, {
      parent: agentName,
      pageSize: options.pageSize ?? 50,
      pageToken: options.pageToken ?? "",
      statuses: options.statuses ?? [],
      action: options.action ?? QualityAgentActionKind.UNSPECIFIED,
      conversation: options.conversation ?? "",
    }),
    { signal: options.signal }
  );
  return {
    approvals: response.qualityAgentActionApprovals,
    nextPageToken: response.nextPageToken,
  };
}

/**
 * Every action approval matching the filters, walking `next_page_token`. An
 * explicit `pageToken` starts the walk at that page.
 */
export async function listQualityAgentActionApprovals(
  agentName: string,
  options: QualityAgentActionApprovalListOptions = {}
): Promise<QualityAgentActionApproval[]> {
  const { pageToken: startToken = "", ...filters } = options;
  let first = true;
  return await listAll(async (pageToken) => {
    const page = await listQualityAgentActionApprovalsPage(agentName, {
      ...filters,
      pageToken: first && startToken !== "" ? startToken : pageToken,
    });
    first = false;
    return { items: page.approvals, nextPageToken: page.nextPageToken };
  });
}

/** Read one action approval with its frozen plan and execution result. */
export async function getQualityAgentActionApproval(
  name: string,
  signal?: AbortSignal
): Promise<QualityAgentActionApproval> {
  return await qualityAgentImClient.getQualityAgentActionApproval(
    create(GetQualityAgentActionApprovalRequestSchema, { name }),
    { signal }
  );
}

/**
 * Approve one pending frozen plan. `expectedRevision` is the compare-and-set
 * revision from the read; zero accepts the current row.
 */
export async function approveQualityAgentActionApproval(
  name: string,
  expectedRevision = 0
): Promise<QualityAgentActionApproval> {
  return await qualityAgentImClient.approveQualityAgentActionApproval(
    create(ApproveQualityAgentActionApprovalRequestSchema, {
      name,
      expectedRevision,
    })
  );
}

/** Deny one pending frozen plan; nothing executes. */
export async function denyQualityAgentActionApproval(
  name: string,
  expectedRevision = 0
): Promise<QualityAgentActionApproval> {
  return await qualityAgentImClient.denyQualityAgentActionApproval(
    create(DenyQualityAgentActionApprovalRequestSchema, {
      name,
      expectedRevision,
    })
  );
}

/** Queue one report's summary and link into an active group room; no file is uploaded. */
export async function shareQualityAgentReport(
  reportName: string,
  conversationName: string
): Promise<ShareQualityAgentReportResponse> {
  return await qualityAgentImClient.shareQualityAgentReport(
    create(ShareQualityAgentReportRequestSchema, {
      report: reportName,
      conversation: conversationName,
    })
  );
}

/**
 * One page of a room's append-only history. With no watermark the newest page
 * arrives in chronological order; `beforeVersion` walks older history and
 * `afterVersion` returns only messages newer than the watermark.
 */
export async function listQualityAgentRoomMessages(
  parent: string,
  options: {
    pageSize?: number;
    pageToken?: string;
    afterVersion?: bigint;
    beforeVersion?: bigint;
    signal?: AbortSignal;
  } = {}
): Promise<{ messages: QualityAgentRoomMessage[]; nextPageToken: string }> {
  const response = await qualityAgentImClient.listQualityAgentRoomMessages(
    create(ListQualityAgentRoomMessagesRequestSchema, {
      parent,
      pageSize: options.pageSize ?? 50,
      pageToken: options.pageToken ?? "",
      afterVersion: options.afterVersion ?? 0n,
      beforeVersion: options.beforeVersion ?? 0n,
    }),
    { signal: options.signal }
  );
  return {
    messages: response.qualityAgentRoomMessages,
    nextPageToken: response.nextPageToken,
  };
}

export {
  QualityAgentActionApprovalStatus,
  QualityAgentActionKind,
  QualityAgentConversationKind,
  QualityAgentRoomSenderKind,
};
