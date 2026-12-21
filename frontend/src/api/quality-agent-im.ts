import { create } from "@bufbuild/protobuf";
import {
  GetQualityAgentConversationRequestSchema,
  ListQualityAgentConversationsRequestSchema,
  ListQualityAgentRoomMessagesRequestSchema,
  type QualityAgentConversation,
  QualityAgentConversationKind,
  type QualityAgentRoomMessage,
  QualityAgentRoomSenderKind,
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

export { QualityAgentConversationKind, QualityAgentRoomSenderKind };
