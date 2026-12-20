import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";

import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import QualityAgentTabs from "./QualityAgentTabs.vue";

const mocks = vi.hoisted(() => ({ getDebugConfig: vi.fn() }));

vi.mock("@/api/setting", () => ({ getDebugConfig: mocks.getDebugConfig }));

const Dummy = { template: "<div />" };
const AGENT = "workspaces/ws-1/qualityAgents/agent-1";
const SETTINGS_GET = "metaxisdata.settings.get";
const AGENTS_MANAGE = "metaxisdata.dataQuality.agents.manage";

let pinia = createPinia();

function signIn(permissions: string[]) {
  useAuthStore().user = create(UserSchema, {
    name: "users/u1",
    permissions,
  });
}

async function mountTabs(
  active:
    | "conversation"
    | "conversations"
    | "approvals"
    | "debug" = "conversation"
) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: "/data-quality/agents",
        name: "QualityAgents",
        component: Dummy,
      },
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
  await router.push("/data-quality/agents/ws-1/agent-1");
  await router.isReady();
  const wrapper = mount(QualityAgentTabs, {
    props: { agentName: AGENT, active },
    global: { plugins: [router, i18n, pinia] },
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  pinia = createPinia();
  setActivePinia(pinia);
  i18n.global.locale.value = "en-US";
  mocks.getDebugConfig.mockReset();
});

describe("QualityAgentTabs", () => {
  it("links the Conversations tab to the room list", async () => {
    signIn([]);
    const wrapper = await mountTabs("conversations");

    const conversations = wrapper
      .findAll("a")
      .find((link) => link.text() === "Conversations");
    expect(conversations).toBeDefined();
    expect(conversations?.attributes("href")).toBe(
      "/data-quality/agents/ws-1/agent-1/conversations"
    );
    expect(conversations?.attributes("aria-current")).toBe("page");
  });

  it("hides the debug tab without the settings read permission and sends no request", async () => {
    signIn([]);
    mocks.getDebugConfig.mockResolvedValue({ enabled: true });
    const wrapper = await mountTabs();

    expect(wrapper.text()).not.toContain("Debug");
    expect(mocks.getDebugConfig).not.toHaveBeenCalled();
  });

  it("links the Action approvals tab to the approvals list", async () => {
    signIn([]);
    const wrapper = await mountTabs("approvals");

    const approvals = wrapper
      .findAll("a")
      .find((link) => link.text() === "Action approvals");
    expect(approvals).toBeDefined();
    expect(approvals?.attributes("href")).toBe(
      "/data-quality/agents/ws-1/agent-1/approvals"
    );
    expect(approvals?.attributes("aria-current")).toBe("page");
  });

  it("hides the debug tab while the runtime debug switch is off", async () => {
    signIn([SETTINGS_GET, AGENTS_MANAGE]);
    mocks.getDebugConfig.mockResolvedValue({ enabled: false });
    const wrapper = await mountTabs();

    expect(wrapper.text()).not.toContain("Debug");
  });

  it("hides the debug tab from a caller who cannot manage agents", async () => {
    signIn([SETTINGS_GET]);
    mocks.getDebugConfig.mockResolvedValue({ enabled: true });
    const wrapper = await mountTabs();

    expect(wrapper.text()).not.toContain("Debug");
  });

  it("shows the debug tab to an administrator in debug mode", async () => {
    signIn([SETTINGS_GET, AGENTS_MANAGE]);
    mocks.getDebugConfig.mockResolvedValue({ enabled: true });
    const wrapper = await mountTabs("debug");

    const debug = wrapper.findAll("a").find((link) => link.text() === "Debug");
    expect(debug).toBeDefined();
    expect(debug?.attributes("href")).toBe(
      "/data-quality/agents/ws-1/agent-1/debug"
    );
    // The active view is announced, so a reader switching tabs knows where they are.
    expect(debug?.attributes("aria-current")).toBe("page");
  });
});
