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
  QualityAgentRoomMessageSchema,
  QualityAgentRoomSenderKind,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import QualityAgentConversationsPage from "./QualityAgentConversationsPage.vue";

enableAutoUnmount(afterEach);

const mocks = vi.hoisted(() => ({
  getQualityAgent: vi.fn(),
  listQualityAgentConversations: vi.fn(),
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
}));

vi.mock("@/api/quality-agent-im", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/quality-agent-im")>()),
  listQualityAgentConversations: mocks.listQualityAgentConversations,
}));

const Dummy = { template: "<div />" };
const AGENT = "workspaces/ws/qualityAgents/agent-1";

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

function conversationFixture(options: {
  id: string;
  kind: QualityAgentConversationKind;
  title?: string;
  status?: QualityAgentConversationBindingStatus;
  unread?: number;
  last?: { sender: string; content: string };
}) {
  return create(QualityAgentConversationSchema, {
    name: `${AGENT}/conversations/${options.id}`,
    kind: options.kind,
    title: options.title ?? "",
    agent: AGENT,
    version: 2n,
    processedVersion: 2n,
    unreadCount: options.unread ?? 0,
    binding:
      options.status === undefined
        ? undefined
        : create(QualityAgentGroupBindingSchema, {
            name: `${AGENT}/groupBindings/gb-1`,
            status: options.status,
          }),
    lastMessage: options.last
      ? create(QualityAgentRoomMessageSchema, {
          roomVersion: 2n,
          senderKind: QualityAgentRoomSenderKind.USER,
          senderName: options.last.sender,
          content: options.last.content,
        })
      : undefined,
    updateTime: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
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

async function mountPage(canRead = true) {
  const router = mountOptions();
  await router.push("/data-quality/agents/ws/agent-1/conversations");
  await router.isReady();
  mocks.getQualityAgent.mockResolvedValue(agentFixture(canRead));
  const wrapper = mount(QualityAgentConversationsPage, {
    global: { plugins: [router, i18n, createPinia()] },
  });
  await flushPromises();
  return { wrapper, router };
}

beforeEach(() => {
  setActivePinia(createPinia());
  i18n.global.locale.value = "en-US";
  for (const mock of Object.values(mocks)) {
    mock.mockReset();
  }
});

describe("QualityAgentConversationsPage", () => {
  it("lists the owner direct message and bound group chats with their status", async () => {
    mocks.listQualityAgentConversations.mockResolvedValue([
      conversationFixture({
        id: "conv-dm",
        kind: QualityAgentConversationKind.OWNER_DM,
        last: { sender: "Owner Person", content: "Hello agent" },
      }),
      conversationFixture({
        id: "conv-group",
        kind: QualityAgentConversationKind.GROUP,
        title: "Orders room",
        status: QualityAgentConversationBindingStatus.ACTIVE,
        unread: 2,
      }),
    ]);
    const { wrapper } = await mountPage();

    expect(mocks.listQualityAgentConversations).toHaveBeenCalledWith(AGENT);
    expect(wrapper.text()).toContain("Owner direct message");
    expect(wrapper.text()).toContain("Orders room");
    expect(wrapper.text()).toContain("Group chat");
    expect(wrapper.text()).toContain("Active");
    expect(wrapper.text()).toContain("Owner Person: Hello agent");
    expect(
      wrapper
        .find(
          'a[href="/data-quality/agents/ws/agent-1/conversations/conv-group"]'
        )
        .exists()
    ).toBe(true);
  });

  it("explains the owner-or-admin boundary without calling the list", async () => {
    const { wrapper } = await mountPage(false);

    expect(wrapper.text()).toContain(
      "Only the agent's owner and administrators can read conversations"
    );
    expect(mocks.listQualityAgentConversations).not.toHaveBeenCalled();
  });

  it("shows the server's refusal when the list is denied", async () => {
    mocks.listQualityAgentConversations.mockRejectedValue(
      new Error("permission denied")
    );
    const { wrapper } = await mountPage();

    expect(wrapper.text()).toContain("permission denied");
  });
});
