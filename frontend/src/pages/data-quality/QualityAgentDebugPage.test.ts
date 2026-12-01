import { create } from "@bufbuild/protobuf";
import type { VueWrapper } from "@vue/test-utils";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";

import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  type QualityAgent,
  QualityAgentMessageOrigin,
  QualityAgentMessageRole,
  QualityAgentSchema,
  type QualityAgentSession,
  QualityAgentSessionMessageSchema,
  QualityAgentSessionRole,
  QualityAgentSessionSchema,
  QualityAgentSessionState,
  QualityToolCallSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import QualityAgentDebugPage from "./QualityAgentDebugPage.vue";

const mocks = vi.hoisted(() => ({
  getQualityAgent: vi.fn(),
  getQualityAgentSession: vi.fn(),
  listQualityAgentSessionMessages: vi.fn(),
  getDebugConfig: vi.fn(),
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
  getQualityAgentSession: mocks.getQualityAgentSession,
  listQualityAgentSessionMessages: mocks.listQualityAgentSessionMessages,
}));

vi.mock("@/api/setting", () => ({ getDebugConfig: mocks.getDebugConfig }));

vi.mock("@/components/common/AsyncMarkdown", () => ({
  AsyncMarkdown: {
    props: ["content"],
    template: '<div class="markdown">{{ content }}</div>',
  },
  preloadMarkdown: () => Promise.resolve(),
}));

const Dummy = { template: "<div />" };
const AGENT = "workspaces/ws/qualityAgents/agent-1";
const LEAD = "workspaces/ws/qualityAgentSessions/lead-1";
const SETTINGS_GET = "metaxisdata.settings.get";
const SETTINGS_UPDATE = "metaxisdata.settings.update";
const AGENTS_MANAGE = "metaxisdata.dataQuality.agents.manage";

let pinia = createPinia();
let mounted: VueWrapper[] = [];

function signIn(permissions: string[]) {
  useAuthStore().user = create(UserSchema, {
    name: "users/u1",
    permissions,
  });
}

function agentFixture(): QualityAgent {
  return create(QualityAgentSchema, {
    name: AGENT,
    displayName: "Quality agent",
    providerModel: "test-model",
    conversation: LEAD,
  });
}

function sessionFixture(): QualityAgentSession {
  return create(QualityAgentSessionSchema, {
    name: LEAD,
    role: QualityAgentSessionRole.LEAD,
    state: QualityAgentSessionState.ENABLED,
    wakeCount: 2,
  });
}

function transcriptFixture() {
  return [
    create(QualityAgentSessionMessageSchema, {
      seq: 1n,
      wake: 0,
      role: QualityAgentMessageRole.SYSTEM,
      origin: QualityAgentMessageOrigin.RUNNER,
      content: "You are the quality agent.",
    }),
    create(QualityAgentSessionMessageSchema, {
      seq: 2n,
      wake: 1,
      role: QualityAgentMessageRole.USER,
      origin: QualityAgentMessageOrigin.WAKE,
      content: "wake instruction one",
    }),
    create(QualityAgentSessionMessageSchema, {
      seq: 3n,
      wake: 1,
      turn: 1,
      role: QualityAgentMessageRole.ENGINE,
      origin: QualityAgentMessageOrigin.RUNNER,
      content: "model turn 1 started",
    }),
    create(QualityAgentSessionMessageSchema, {
      seq: 4n,
      wake: 1,
      turn: 1,
      role: QualityAgentMessageRole.ASSISTANT,
      origin: QualityAgentMessageOrigin.MODEL,
      content: "I will inspect the orders.",
      reasoning: "The orders check failed; read the issue ledger first.",
      toolCalls: [
        create(QualityToolCallSchema, {
          id: "call-1",
          name: "list_issues",
          arguments: '{"target":"orders"}',
        }),
      ],
      tokens: 120,
    }),
    create(QualityAgentSessionMessageSchema, {
      seq: 5n,
      wake: 1,
      turn: 1,
      role: QualityAgentMessageRole.TOOL,
      origin: QualityAgentMessageOrigin.MODEL,
      toolCallId: "call-1",
      toolName: "list_issues",
      content: '{"issues":[]}',
    }),
  ];
}

async function mountPage() {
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
        path: "/data-quality/agents/:workspace/:agentId/subagents",
        name: "QualityAgentSessions",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/subagents/:sessionId",
        name: "QualityAgentSession",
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
        path: "/data-quality/agents/:workspace/:agentId/debug",
        name: "QualityAgentDebug",
        component: Dummy,
      },
      {
        path: "/settings/general",
        name: "GeneralSettings",
        component: Dummy,
      },
    ],
  });
  await router.push("/data-quality/agents/ws/agent-1/debug");
  await router.isReady();
  const wrapper = mount(QualityAgentDebugPage, {
    attachTo: document.body,
    global: { plugins: [router, i18n, pinia] },
  });
  mounted.push(wrapper);
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  pinia = createPinia();
  setActivePinia(pinia);
  i18n.global.locale.value = "en-US";
  vi.clearAllMocks();
  // The newest page is the only one with content; the older-history and poll
  // reads answer empty so the page settles.
  mocks.listQualityAgentSessionMessages.mockImplementation(
    (
      _name: string,
      options: { afterSeq?: bigint; beforeSeq?: bigint } = {}
    ) => {
      const paged =
        (options.afterSeq ?? 0n) > 0n || (options.beforeSeq ?? 0n) > 0n;
      return Promise.resolve(
        paged
          ? { messages: [], nextPageToken: "" }
          : { messages: transcriptFixture(), nextPageToken: "" }
      );
    }
  );
});

afterEach(() => {
  for (const wrapper of mounted) {
    wrapper.unmount();
  }
  mounted = [];
});

describe("QualityAgentDebugPage", () => {
  it("explains the closed switch instead of loading the transcript", async () => {
    signIn([SETTINGS_GET, SETTINGS_UPDATE, AGENTS_MANAGE]);
    mocks.getDebugConfig.mockResolvedValue({ enabled: false });
    const wrapper = await mountPage();

    await vi.waitFor(() =>
      expect(wrapper.text()).toContain("Debug mode is off")
    );
    expect(wrapper.text()).toContain("Open settings");
    expect(mocks.getQualityAgent).not.toHaveBeenCalled();
  });

  it("hides the view from a caller who cannot manage agents", async () => {
    signIn([SETTINGS_GET]);
    mocks.getDebugConfig.mockResolvedValue({ enabled: true });
    const wrapper = await mountPage();

    await vi.waitFor(() =>
      expect(wrapper.text()).toContain("Debug mode is off")
    );
    expect(mocks.getQualityAgent).not.toHaveBeenCalled();
  });

  it("renders the lead session's raw run context in debug mode", async () => {
    signIn([SETTINGS_GET, SETTINGS_UPDATE, AGENTS_MANAGE]);
    mocks.getDebugConfig.mockResolvedValue({ enabled: true });
    mocks.getQualityAgent.mockResolvedValue(agentFixture());
    mocks.getQualityAgentSession.mockResolvedValue(sessionFixture());
    const wrapper = await mountPage();

    await vi.waitFor(() => expect(wrapper.text()).toContain("Wake 1"));
    expect(mocks.getQualityAgent).toHaveBeenCalledWith(AGENT);
    expect(mocks.getQualityAgentSession).toHaveBeenCalledWith(LEAD, undefined);

    const text = wrapper.text();
    // The wake header, the folded system prompt and the folded reasoning are the
    // transcript's own rows, not the owner-facing projection.
    expect(text).toContain("System");
    expect(text).toContain("wake instruction one");
    expect(text).toContain("Thinking");
    expect(text).toContain("I will inspect the orders.");
    expect(text).toContain("list_issues");
    // The rail names the run and the switch rather than the product copy.
    expect(text).toContain("Lead agent debug view");
    expect(text).toContain("Lead session");
    expect(text).toContain("test-model");
  });
});
