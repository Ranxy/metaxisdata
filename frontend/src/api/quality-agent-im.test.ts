import { create } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  QualityAgentActionApprovalSchema,
  QualityAgentActionApprovalStatus,
  QualityAgentActionKind,
  QualityAgentConversationKind,
  QualityAgentConversationSchema,
  QualityAgentRoomMessageSchema,
  QualityAgentRoomSenderKind,
  ShareQualityAgentReportResponseSchema,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";

const mocks = vi.hoisted(() => ({
  approveQualityAgentActionApproval: vi.fn(),
  denyQualityAgentActionApproval: vi.fn(),
  getQualityAgentActionApproval: vi.fn(),
  getQualityAgentConversation: vi.fn(),
  listQualityAgentActionApprovals: vi.fn(),
  listQualityAgentConversations: vi.fn(),
  listQualityAgentRoomMessages: vi.fn(),
  shareQualityAgentReport: vi.fn(),
}));

vi.mock("./client", () => ({
  qualityAgentImClient: {
    approveQualityAgentActionApproval: mocks.approveQualityAgentActionApproval,
    denyQualityAgentActionApproval: mocks.denyQualityAgentActionApproval,
    getQualityAgentActionApproval: mocks.getQualityAgentActionApproval,
    getQualityAgentConversation: mocks.getQualityAgentConversation,
    listQualityAgentActionApprovals: mocks.listQualityAgentActionApprovals,
    listQualityAgentConversations: mocks.listQualityAgentConversations,
    listQualityAgentRoomMessages: mocks.listQualityAgentRoomMessages,
    shareQualityAgentReport: mocks.shareQualityAgentReport,
  },
}));

import {
  approveQualityAgentActionApproval,
  denyQualityAgentActionApproval,
  getQualityAgentActionApproval,
  getQualityAgentConversation,
  listQualityAgentActionApprovals,
  listQualityAgentActionApprovalsPage,
  listQualityAgentConversations,
  listQualityAgentRoomMessages,
  shareQualityAgentReport,
} from "./quality-agent-im";

const AGENT = "workspaces/ws/qualityAgents/agent-1";
const CONVERSATION = `${AGENT}/conversations/conv-1`;
const APPROVAL = `${AGENT}/actionApprovals/ap-1`;
const REPORT = "workspaces/ws/reports/r1";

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

function approval(status = QualityAgentActionApprovalStatus.PENDING) {
  return create(QualityAgentActionApprovalSchema, {
    name: APPROVAL,
    agent: AGENT,
    conversation: CONVERSATION,
    conversationTitle: "Orders room",
    action: QualityAgentActionKind.REPAIR_CHECK,
    summary: "Repair check #7",
    requesterName: "Bob",
    status,
    revision: 3,
    canDecide: status === QualityAgentActionApprovalStatus.PENDING,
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

describe("listQualityAgentActionApprovalsPage", () => {
  it("maps the filters into one page request", async () => {
    const row = approval();
    mocks.listQualityAgentActionApprovals.mockResolvedValue({
      qualityAgentActionApprovals: [row],
      nextPageToken: "page-2",
    });

    await expect(
      listQualityAgentActionApprovalsPage(AGENT, {
        pageSize: 20,
        pageToken: "page-1",
        statuses: [QualityAgentActionApprovalStatus.PENDING],
        action: QualityAgentActionKind.REPAIR_CHECK,
        conversation: CONVERSATION,
      })
    ).resolves.toEqual({ approvals: [row], nextPageToken: "page-2" });
    expect(
      mocks.listQualityAgentActionApprovals.mock.calls[0]?.[0]
    ).toMatchObject({
      parent: AGENT,
      pageSize: 20,
      pageToken: "page-1",
      statuses: [QualityAgentActionApprovalStatus.PENDING],
      action: QualityAgentActionKind.REPAIR_CHECK,
      conversation: CONVERSATION,
    });
  });

  it("defaults to no status, action or conversation filter", async () => {
    mocks.listQualityAgentActionApprovals.mockResolvedValue({
      qualityAgentActionApprovals: [],
      nextPageToken: "",
    });

    await listQualityAgentActionApprovalsPage(AGENT);

    expect(
      mocks.listQualityAgentActionApprovals.mock.calls[0]?.[0]
    ).toMatchObject({
      parent: AGENT,
      pageSize: 50,
      pageToken: "",
      statuses: [],
      action: QualityAgentActionKind.UNSPECIFIED,
      conversation: "",
    });
  });
});

describe("listQualityAgentActionApprovals", () => {
  it("walks every page and honors an explicit starting token", async () => {
    const first = approval();
    const second = create(QualityAgentActionApprovalSchema, {
      name: `${AGENT}/actionApprovals/ap-2`,
      agent: AGENT,
    });
    mocks.listQualityAgentActionApprovals
      .mockResolvedValueOnce({
        qualityAgentActionApprovals: [first],
        nextPageToken: "page-2",
      })
      .mockResolvedValueOnce({
        qualityAgentActionApprovals: [second],
        nextPageToken: "",
      });

    const approvals = await listQualityAgentActionApprovals(AGENT, {
      pageSize: 20,
      statuses: [QualityAgentActionApprovalStatus.PENDING],
    });

    expect(approvals.map((row) => row.name)).toEqual([
      `${AGENT}/actionApprovals/ap-1`,
      `${AGENT}/actionApprovals/ap-2`,
    ]);
    expect(
      mocks.listQualityAgentActionApprovals.mock.calls[0]?.[0]
    ).toMatchObject({
      parent: AGENT,
      pageSize: 20,
      pageToken: "",
      statuses: [QualityAgentActionApprovalStatus.PENDING],
    });
    expect(
      mocks.listQualityAgentActionApprovals.mock.calls[1]?.[0]
    ).toMatchObject({ parent: AGENT, pageToken: "page-2" });

    mocks.listQualityAgentActionApprovals.mockReset().mockResolvedValue({
      qualityAgentActionApprovals: [second],
      nextPageToken: "",
    });
    await listQualityAgentActionApprovals(AGENT, { pageToken: "resume" });
    expect(
      mocks.listQualityAgentActionApprovals.mock.calls[0]?.[0]
    ).toMatchObject({ parent: AGENT, pageToken: "resume" });
  });
});

describe("getQualityAgentActionApproval", () => {
  it("reads one approval by its full resource name", async () => {
    const row = approval();
    mocks.getQualityAgentActionApproval.mockResolvedValue(row);

    await expect(getQualityAgentActionApproval(APPROVAL)).resolves.toBe(row);
    expect(mocks.getQualityAgentActionApproval.mock.calls[0]?.[0].name).toBe(
      APPROVAL
    );
  });
});

describe("approveQualityAgentActionApproval", () => {
  it("sends the expected revision and returns the decided approval", async () => {
    const decided = approval(QualityAgentActionApprovalStatus.APPROVED);
    mocks.approveQualityAgentActionApproval.mockResolvedValue(decided);

    await expect(approveQualityAgentActionApproval(APPROVAL, 3)).resolves.toBe(
      decided
    );
    expect(
      mocks.approveQualityAgentActionApproval.mock.calls[0]?.[0]
    ).toMatchObject({ name: APPROVAL, expectedRevision: 3 });

    await approveQualityAgentActionApproval(APPROVAL);
    expect(
      mocks.approveQualityAgentActionApproval.mock.calls[1]?.[0]
    ).toMatchObject({ name: APPROVAL, expectedRevision: 0 });
  });
});

describe("denyQualityAgentActionApproval", () => {
  it("sends the expected revision and returns the denied approval", async () => {
    const denied = approval(QualityAgentActionApprovalStatus.DENIED);
    mocks.denyQualityAgentActionApproval.mockResolvedValue(denied);

    await expect(denyQualityAgentActionApproval(APPROVAL, 4)).resolves.toBe(
      denied
    );
    expect(
      mocks.denyQualityAgentActionApproval.mock.calls[0]?.[0]
    ).toMatchObject({ name: APPROVAL, expectedRevision: 4 });

    await denyQualityAgentActionApproval(APPROVAL);
    expect(
      mocks.denyQualityAgentActionApproval.mock.calls[1]?.[0]
    ).toMatchObject({ name: APPROVAL, expectedRevision: 0 });
  });
});

describe("shareQualityAgentReport", () => {
  it("posts the report to the conversation and returns the queued message", async () => {
    const response = create(ShareQualityAgentReportResponseSchema, {
      report: REPORT,
      conversation: CONVERSATION,
      roomMessage: `${CONVERSATION}/roomMessages/m-1`,
      link: "https://metaxis.example.com/reports/ws/r1",
    });
    mocks.shareQualityAgentReport.mockResolvedValue(response);

    await expect(shareQualityAgentReport(REPORT, CONVERSATION)).resolves.toBe(
      response
    );
    expect(mocks.shareQualityAgentReport.mock.calls[0]?.[0]).toMatchObject({
      report: REPORT,
      conversation: CONVERSATION,
    });
  });
});
