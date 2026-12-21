import { create } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  QualityAgentConversationKind,
  QualityAgentConversationSchema,
  QualityAgentRoomMessageSchema,
  QualityAgentRoomSenderKind,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";

const mocks = vi.hoisted(() => ({
  getQualityAgentConversation: vi.fn(),
  listQualityAgentConversations: vi.fn(),
  listQualityAgentRoomMessages: vi.fn(),
}));

vi.mock("./client", () => ({
  qualityAgentImClient: {
    getQualityAgentConversation: mocks.getQualityAgentConversation,
    listQualityAgentConversations: mocks.listQualityAgentConversations,
    listQualityAgentRoomMessages: mocks.listQualityAgentRoomMessages,
  },
}));

import {
  getQualityAgentConversation,
  listQualityAgentConversations,
  listQualityAgentRoomMessages,
} from "./quality-agent-im";

const AGENT = "workspaces/ws/qualityAgents/agent-1";
const CONVERSATION = `${AGENT}/conversations/conv-1`;

function conversation(id: string) {
  return create(QualityAgentConversationSchema, {
    name: `${AGENT}/conversations/${id}`,
    kind: QualityAgentConversationKind.GROUP,
    title: id,
  });
}

function message(version: bigint) {
  return create(QualityAgentRoomMessageSchema, {
    name: `${CONVERSATION}/roomMessages/m-${version}`,
    roomVersion: version,
    senderKind: QualityAgentRoomSenderKind.USER,
    content: `message ${version}`,
  });
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("listQualityAgentConversations", () => {
  it("walks every page and returns the concatenated rooms", async () => {
    mocks.listQualityAgentConversations
      .mockResolvedValueOnce({
        qualityAgentConversations: [conversation("conv-1")],
        nextPageToken: "page-2",
      })
      .mockResolvedValueOnce({
        qualityAgentConversations: [conversation("conv-2")],
        nextPageToken: "",
      });

    const rooms = await listQualityAgentConversations(AGENT);

    expect(rooms.map((room) => room.name)).toEqual([
      `${AGENT}/conversations/conv-1`,
      `${AGENT}/conversations/conv-2`,
    ]);
    expect(
      mocks.listQualityAgentConversations.mock.calls[0]?.[0]
    ).toMatchObject({
      parent: AGENT,
      kind: QualityAgentConversationKind.UNSPECIFIED,
      pageSize: 50,
    });
    expect(
      mocks.listQualityAgentConversations.mock.calls[1]?.[0]
    ).toMatchObject({ parent: AGENT, pageToken: "page-2" });
  });
});

describe("listQualityAgentRoomMessages", () => {
  it("sends one watermark and returns the chronological page", async () => {
    const rows = [message(1n), message(2n)];
    mocks.listQualityAgentRoomMessages.mockResolvedValue({
      qualityAgentRoomMessages: rows,
      nextPageToken: "older",
    });

    await expect(
      listQualityAgentRoomMessages(CONVERSATION, {
        beforeVersion: 7n,
        pageSize: 100,
      })
    ).resolves.toEqual({ messages: rows, nextPageToken: "older" });
    expect(mocks.listQualityAgentRoomMessages.mock.calls[0]?.[0]).toMatchObject(
      {
        parent: CONVERSATION,
        beforeVersion: 7n,
        afterVersion: 0n,
        pageToken: "",
        pageSize: 100,
      }
    );

    mocks.listQualityAgentRoomMessages.mockResolvedValue({
      qualityAgentRoomMessages: [message(8n)],
      nextPageToken: "",
    });
    await listQualityAgentRoomMessages(CONVERSATION, {
      afterVersion: 7n,
      pageSize: 200,
    });
    expect(mocks.listQualityAgentRoomMessages.mock.calls[1]?.[0]).toMatchObject(
      { parent: CONVERSATION, afterVersion: 7n, beforeVersion: 0n }
    );
  });
});

describe("getQualityAgentConversation", () => {
  it("reads one room by its full resource name", async () => {
    const room = conversation("conv-1");
    mocks.getQualityAgentConversation.mockResolvedValue(room);

    await expect(getQualityAgentConversation(CONVERSATION)).resolves.toBe(room);
    expect(mocks.getQualityAgentConversation.mock.calls[0]?.[0].name).toBe(
      CONVERSATION
    );
  });
});
