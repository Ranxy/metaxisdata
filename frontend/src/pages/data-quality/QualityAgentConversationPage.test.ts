import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import {
  QualityAgentConversationBindingStatus,
  QualityAgentGroupBindingSchema,
} from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  QualityAgentSchema,
  QualityAgentState,
  QualityAgentViewerPermissionsSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  QualityAgentConversationKind,
  QualityAgentConversationSchema,
  type QualityAgentRoomMessage,
  QualityAgentRoomMessageSchema,
  QualityAgentRoomSenderKind,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import QualityAgentConversationPage from "./QualityAgentConversationPage.vue";

enableAutoUnmount(afterEach);

const mocks = vi.hoisted(() => ({
  getQualityAgent: vi.fn(),
  getQualityAgentConversation: vi.fn(),
  listQualityAgentRoomMessages: vi.fn(),
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
}));

vi.mock("@/api/quality-agent-im", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/quality-agent-im")>()),
  getQualityAgentConversation: mocks.getQualityAgentConversation,
  listQualityAgentRoomMessages: mocks.listQualityAgentRoomMessages,
}));

const Dummy = { template: "<div />" };
const AGENT = "workspaces/ws/qualityAgents/agent-1";
const CONVERSATION = `${AGENT}/conversations/conv-1`;

function agentFixture(canRead = true) {
  return create(QualityAgentSchema, {
    name: AGENT,
    displayName: "Orders agent",
    owner: "users/u-owner",
    state: QualityAgentState.ACTIVE,
    viewerPermissions: create(QualityAgentViewerPermissionsSchema, {
      canReadConversation: canRead,
      canManageGroupBindings: canRead,
      canApproveGroupBindings: canRead,
    }),
  });
}

function conversationFixture() {
  return create(QualityAgentConversationSchema, {
    name: CONVERSATION,
    kind: QualityAgentConversationKind.GROUP,
    title: "Orders room",
    agent: AGENT,
    version: 5n,
    processedVersion: 5n,
    binding: create(QualityAgentGroupBindingSchema, {
      name: `${AGENT}/groupBindings/gb-1`,
      status: QualityAgentConversationBindingStatus.ACTIVE,
      channelDisplayName: "Feishu app",
    }),
    updateTime: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
  });
}

function messageFixture(
  version: bigint,
  kind: QualityAgentRoomSenderKind,
  options: {
    name?: string;
    sender?: string;
    content?: string;
    mentionedBot?: boolean;
  } = {}
) {
  return create(QualityAgentRoomMessageSchema, {
    name: `${CONVERSATION}/roomMessages/m-${version}`,
    roomVersion: version,
    senderKind: kind,
    senderName: options.name ?? "",
    sender: options.sender ?? "",
    content: options.content ?? "",
    mentionedBot: options.mentionedBot ?? false,
    createTime: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
  });
}

function mountOptions() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/data-quality/agents", name: "QualityAgents", component: Dummy },
      {
        path: "/data-quality/agents/:workspace/:agentId",
        name: "QualityAgent",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/conversations",
        name: "QualityAgentConversations",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/conversations/:conversationId",
        name: "QualityAgentConversation",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/channels",
        name: "QualityAgentChannels",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/subagents",
        name: "QualityAgentSessions",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/usage",
        name: "QualityAgentUsage",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/drafts",
        name: "QualityAgentDrafts",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/approvals",
        name: "QualityAgentApprovals",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/debug",
        name: "QualityAgentDebug",
        component: Dummy,
      },
    ],
  });
}

async function mountPage(
  options: {
    canRead?: boolean;
    messages?: QualityAgentRoomMessage[];
    nextPageToken?: string;
    conversationError?: Error;
  } = {}
) {
  const router = mountOptions();
  await router.push("/data-quality/agents/ws/agent-1/conversations/conv-1");
  await router.isReady();
  mocks.getQualityAgent.mockResolvedValue(
    agentFixture(options.canRead ?? true)
  );
  if (options.conversationError) {
    mocks.getQualityAgentConversation.mockRejectedValue(
      options.conversationError
    );
  } else {
    mocks.getQualityAgentConversation.mockResolvedValue(conversationFixture());
  }
  mocks.listQualityAgentRoomMessages.mockResolvedValue({
    messages: options.messages ?? [],
    nextPageToken: options.nextPageToken ?? "",
  });
  const wrapper = mount(QualityAgentConversationPage, {
    global: { plugins: [router, i18n, createPinia()] },
  });
  await flushPromises();
  return { wrapper, router };
}

function buttonByText(wrapper: ReturnType<typeof mount>, text: string) {
  return wrapper
    .findAll("button")
    .find((button) => button.text().trim() === text);
}

beforeEach(() => {
  setActivePinia(createPinia());
  i18n.global.locale.value = "en-US";
  for (const mock of Object.values(mocks)) {
    mock.mockReset();
  }
});

describe("QualityAgentConversationPage", () => {
  it("shows the room history read-only with labeled authors and no input", async () => {
    const messages = [
      messageFixture(1n, QualityAgentRoomSenderKind.USER, {
        name: "Owner Person",
        content: "Hello agent",
        mentionedBot: true,
      }),
      messageFixture(2n, QualityAgentRoomSenderKind.GUEST, {
        content: "Can I read?",
      }),
      messageFixture(3n, QualityAgentRoomSenderKind.EXTERNAL, {
        content: "Hi there",
      }),
      messageFixture(4n, QualityAgentRoomSenderKind.SYSTEM, {
        content: "Room created",
      }),
      messageFixture(5n, QualityAgentRoomSenderKind.AGENT, {
        content: "The orders table is healthy.",
      }),
    ];
    const { wrapper } = await mountPage({
      messages,
      nextPageToken: "older",
    });

    expect(mocks.listQualityAgentRoomMessages).toHaveBeenCalledWith(
      CONVERSATION,
      { pageSize: 50 }
    );
    const text = wrapper.text();
    expect(text).toContain("Orders room");
    expect(text).toContain("Group chat");
    expect(text).toContain("Active");
    expect(text).toContain("Read-only");
    expect(text).toContain("Owner Person");
    expect(text).toContain("Guest");
    expect(text).toContain("External");
    expect(text).toContain("System");
    expect(text).toContain("Orders agent");
    expect(text).toContain("Mentioned the agent");
    expect(text).toContain("The orders table is healthy.");
    // A read-only room history: no composer and no other input.
    expect(wrapper.find("textarea").exists()).toBe(false);
    expect(wrapper.find("input").exists()).toBe(false);
    expect(buttonByText(wrapper, "Load earlier")).toBeDefined();
  });

  it("loads older history with the before_version cursor", async () => {
    const { wrapper } = await mountPage({
      messages: [
        messageFixture(2n, QualityAgentRoomSenderKind.USER, {
          name: "Owner Person",
          content: "Second message",
        }),
        messageFixture(3n, QualityAgentRoomSenderKind.AGENT, {
          content: "Third message",
        }),
      ],
      nextPageToken: "older",
    });
    mocks.listQualityAgentRoomMessages.mockResolvedValue({
      messages: [
        messageFixture(1n, QualityAgentRoomSenderKind.USER, {
          name: "Owner Person",
          content: "First message",
        }),
      ],
      nextPageToken: "",
    });

    await buttonByText(wrapper, "Load earlier")?.trigger("click");
    await flushPromises();

    expect(mocks.listQualityAgentRoomMessages).toHaveBeenLastCalledWith(
      CONVERSATION,
      { beforeVersion: 2n, pageSize: 100 }
    );
    const text = wrapper.text();
    expect(text.indexOf("First message")).toBeGreaterThanOrEqual(0);
    expect(text.indexOf("First message")).toBeLessThan(
      text.indexOf("Second message")
    );
    expect(text).toContain("Start of the transcript");
    expect(buttonByText(wrapper, "Load earlier")).toBeUndefined();
  });

  it("appends only messages newer than the loaded watermark on refresh", async () => {
    const { wrapper } = await mountPage({
      messages: [
        messageFixture(1n, QualityAgentRoomSenderKind.USER, {
          name: "Owner Person",
          content: "Hello",
        }),
        messageFixture(2n, QualityAgentRoomSenderKind.AGENT, {
          content: "First answer",
        }),
      ],
    });
    mocks.listQualityAgentRoomMessages.mockResolvedValue({
      messages: [
        messageFixture(3n, QualityAgentRoomSenderKind.AGENT, {
          content: "Second answer",
        }),
      ],
      nextPageToken: "",
    });

    await buttonByText(wrapper, "Refresh")?.trigger("click");
    await flushPromises();

    expect(mocks.getQualityAgentConversation).toHaveBeenCalledTimes(2);
    expect(mocks.listQualityAgentRoomMessages).toHaveBeenLastCalledWith(
      CONVERSATION,
      { afterVersion: 2n, pageSize: 200 }
    );
    const text = wrapper.text();
    expect(text).toContain("First answer");
    expect(text).toContain("Second answer");
  });

  it("does not read the room for a caller the agent says cannot read", async () => {
    const { wrapper } = await mountPage({ canRead: false });

    expect(mocks.getQualityAgentConversation).not.toHaveBeenCalled();
    expect(mocks.listQualityAgentRoomMessages).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain(
      "Only the agent's owner and administrators can read conversations"
    );
  });

  it("shows the server's refusal when the room read is denied", async () => {
    const { wrapper } = await mountPage({
      conversationError: new Error("permission denied"),
    });

    expect(wrapper.text()).toContain("Loading the conversation failed.");
    expect(wrapper.text()).toContain("permission denied");
  });
});
