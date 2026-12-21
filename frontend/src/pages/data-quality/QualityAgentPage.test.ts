import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { Select } from "@/components/ui/select";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  type QualityAgent,
  QualityAgentActivitySchema,
  QualityAgentActivityState,
  QualityAgentAdoptionStatusSchema,
  QualityAgentAskKind,
  QualityAgentAskSchema,
  QualityAgentAskStatus,
  QualityAgentCaseSchema,
  QualityAgentCaseState,
  QualityAgentCheckRefSchema,
  QualityAgentFileSchema,
  QualityAgentMessageIntent,
  QualityAgentMessageOrigin,
  QualityAgentMessageRole,
  QualityAgentQuestionOptionSchema,
  QualityAgentQuestionSchema,
  QualityAgentReportSchema,
  QualityAgentSchema,
  QualityAgentSessionActivitySchema,
  QualityAgentSessionMessageSchema,
  QualityAgentSessionMode,
  QualityAgentSessionRole,
  QualityAgentSessionSchema,
  QualityAgentSessionState,
  QualityAgentViewerPermissionsSchema,
  QualityTargetPathSchema,
  QualityTargetSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  type QualityAgentActionApproval,
  QualityAgentActionApprovalSchema,
  QualityAgentActionApprovalStatus,
  QualityAgentActionKind,
  QualityAgentActionPlanSchema,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import {
  ReportFormatSchema,
  ReportSchema,
  ReportSource,
  ReportViewer,
} from "@/types/proto-es/v1/report_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { formatDateTime } from "@/utils/datetime";
import QualityAgentPage from "./QualityAgentPage.vue";

const mocks = vi.hoisted(() => ({
  getQualityAgent: vi.fn(),
  getQualityAgentActivity: vi.fn(),
  listQualityAgentConversationMessages: vi.fn(),
  listQualityAgentReports: vi.fn(),
  listQualityAgentAsksPage: vi.fn(),
  sendQualityAgentMessage: vi.fn(),
  listQualityAgentCases: vi.fn(),
  listQualityAgentSessionsPage: vi.fn(),
  listQualityAgentCaseActions: vi.fn(),
  listQualityAgentActionApprovals: vi.fn(),
  approveQualityAgentActionApproval: vi.fn(),
  denyQualityAgentActionApproval: vi.fn(),
}));

vi.mock("@/components/common/AsyncMarkdown", () => ({
  AsyncMarkdown: {
    props: ["content"],
    template: `<div class="markdown">{{ content }}</div>`,
  },
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
  getQualityAgentActivity: mocks.getQualityAgentActivity,
  listQualityAgentConversationMessages:
    mocks.listQualityAgentConversationMessages,
  listQualityAgentReports: mocks.listQualityAgentReports,
  listQualityAgentAsksPage: mocks.listQualityAgentAsksPage,
  sendQualityAgentMessage: mocks.sendQualityAgentMessage,
  listQualityAgentCases: mocks.listQualityAgentCases,
  listQualityAgentSessionsPage: mocks.listQualityAgentSessionsPage,
  listQualityAgentCaseActions: mocks.listQualityAgentCaseActions,
}));

vi.mock("@/api/quality-agent-im", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/quality-agent-im")>()),
  listQualityAgentActionApprovals: mocks.listQualityAgentActionApprovals,
  approveQualityAgentActionApproval: mocks.approveQualityAgentActionApproval,
  denyQualityAgentActionApproval: mocks.denyQualityAgentActionApproval,
}));

interface FakeObserver {
  rootMargin: string;
  callback: IntersectionObserverCallback;
  observed: Element[];
}

let observers: FakeObserver[] = [];

class FakeIntersectionObserver {
  readonly root = null;
  readonly thresholds = [];
  private readonly entry: FakeObserver;
  constructor(
    callback: IntersectionObserverCallback,
    options?: IntersectionObserverInit
  ) {
    this.entry = {
      rootMargin: options?.rootMargin ?? "",
      callback,
      observed: [],
    };
    observers.push(this.entry);
  }
  observe = (element: Element) => {
    this.entry.observed.push(element);
  };
  unobserve = () => undefined;
  disconnect = () => undefined;
  takeRecords = () => [];
}

/** The latest top-of-pane observer that pages older history. */
function earlierObserver(): FakeObserver | undefined {
  return [...observers]
    .reverse()
    .find((observer) => observer.rootMargin.includes("200px"));
}

let pinia = createPinia();
let activeRouter: ReturnType<typeof createRouter> | undefined;

const Dummy = { template: "<div />" };
const AGENT = "workspaces/ws/qualityAgents/agent-1";
/** The browser-local read cursor of this agent's conversation. */
const CONVERSATION_READ_KEY = `metaxisdata.qualityAgent.readSeq/${AGENT}/conversation`;

function agentFixture(
  pendingDrafts = 0,
  canApproveActionApprovals = false
): QualityAgent {
  return create(QualityAgentSchema, {
    name: AGENT,
    displayName: "Quality agent",
    owner: "users/owner",
    state: 2,
    databases: ["instances/inst/databases/db"],
    capabilities: ["suggest", "patrol"],
    adoptionStatus: create(QualityAgentAdoptionStatusSchema, {
      pendingDraftCount: pendingDrafts,
    }),
    viewerPermissions: create(QualityAgentViewerPermissionsSchema, {
      canSendOwnerDm: true,
      canReadConversation: true,
      canApproveActionApprovals,
    }),
  });
}

function actionApprovalFixture(
  overrides: {
    name?: string;
    status?: QualityAgentActionApprovalStatus;
    canDecide?: boolean;
    summary?: string;
  } = {}
): QualityAgentActionApproval {
  const status = overrides.status ?? QualityAgentActionApprovalStatus.PENDING;
  return create(QualityAgentActionApprovalSchema, {
    name:
      overrides.name ??
      "workspaces/ws/qualityAgents/agent-1/actionApprovals/ap-1",
    agent: AGENT,
    conversation: `${AGENT}/conversations/conv-1`,
    conversationTitle: "Orders room",
    requester: "users/bob",
    requesterName: "Bob",
    action: QualityAgentActionKind.REPAIR_CHECK,
    summary: overrides.summary ?? "Change the row count minimum to 10",
    risk: "The check may fail overnight.",
    status,
    canDecide:
      overrides.canDecide ??
      status === QualityAgentActionApprovalStatus.PENDING,
    revision: 3,
    expiresAt: timestampFromDate(new Date("2026-12-21T10:00:00Z")),
    plan: create(QualityAgentActionPlanSchema, {
      target: "inst;db;;orders",
      targetDisplay: "shop.orders",
      check: "workspaces/ws/qualityRules/r7",
      checkNumber: 7n,
      checkTitle: "Orders must have rows",
      field: "minRows",
      currentValue: "1",
      proposedValue: "10",
    }),
  });
}

function askFixture(
  status = QualityAgentAskStatus.OPEN,
  question = "Keep the check?"
) {
  return create(QualityAgentAskSchema, {
    name: `workspaces/ws/qualityAgentAsks/a-${status}`,
    kind: QualityAgentAskKind.QUESTION,
    status,
    title: "A decision is needed",
    question,
  });
}

function sessionFixture() {
  return create(QualityAgentSessionSchema, {
    name: "workspaces/ws/qualityAgentSessions/s1",
    role: QualityAgentSessionRole.SUBAGENT,
    subagentName: "orders",
    state: QualityAgentSessionState.ENABLED,
    mode: QualityAgentSessionMode.MONITOR,
    target: create(QualityTargetSchema, { metaGuid: "inst;db;;orders" }),
  });
}

/** A durable report as an owner conversation row delivers it. */
function deliveredReportFixture() {
  return create(ReportSchema, {
    name: "workspaces/ws/reports/r1",
    title: "Weekly quality report",
    format: create(ReportFormatSchema, {
      contentType: "text/markdown",
      viewer: ReportViewer.MARKDOWN,
    }),
    sizeBytes: 4096n,
    source: ReportSource.AGENT,
    createTime: timestampFromDate(new Date("2026-12-01T00:00:00Z")),
  });
}

/** One escalated work item, as the board read returns it. */
function caseFixture() {
  return create(QualityAgentCaseSchema, {
    name: "workspaces/ws/qualityAgentCases/c35",
    target: create(QualityTargetSchema, {
      metaGuid: "inst;db;;orders",
      path: create(QualityTargetPathSchema, {
        instance: "inst",
        database: "db",
        schema: "public",
        object: "orders",
      }),
    }),
    checkRef: create(QualityAgentCheckRefSchema, {
      number: 3501n,
      title: "performed_at must be recent and not in the future",
      rule: "workspaces/ws/qualityRules/r460",
    }),
    class: "CONFIG_UNSUPPORTED",
    state: QualityAgentCaseState.ESCALATED,
    attempts: 0,
    maxAttempts: 2,
    summary:
      'check "performed_at must be recent and not in the future" (#3501): the check asks for something the target cannot do',
    resolution:
      "the agent paused the check because it cannot run; a person decides whether to resume, archive or replace it",
    createTime: timestampFromDate(new Date("2026-11-26T10:26:00Z")),
    updateTime: timestampFromDate(new Date("2026-11-26T12:01:00Z")),
  });
}

async function mountPage() {
  const router = createRouter({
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
        path: "/data-quality/agents/:workspace/:agentId/subagents/:sessionId",
        name: "QualityAgentSession",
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
        path: "/data-quality/agents/:workspace/:agentId/approvals/:approvalId",
        name: "QualityAgentApproval",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/usage",
        name: "QualityAgentUsage",
        component: Dummy,
      },
      {
        path: "/data-quality/rules/:ruleId+",
        name: "DataQualityRuleRedirect",
        component: Dummy,
      },
      {
        path: "/data-quality/executions/:executionId+",
        name: "DataQualityExecutionDetail",
        component: Dummy,
      },
      { path: "/reports", name: "Reports", component: Dummy },
      {
        path: "/reports/:workspace/:reportId",
        name: "Report",
        component: Dummy,
      },
    ],
  });
  await router.push("/data-quality/agents/ws/agent-1");
  await router.isReady();
  activeRouter = router;
  const wrapper = mount(QualityAgentPage, {
    // The pane must be in the document: the landing loop only positions an
    // element that is still connected, exactly as the browser's does.
    attachTo: document.body,
    global: { plugins: [router, i18n, pinia] },
  });
  await flushPromises();
  return wrapper;
}

/** The owner's conversation rows, as the front-office read returns them. */
function conversationFixture() {
  return [
    create(QualityAgentSessionMessageSchema, {
      name: "workspaces/ws/qualityAgentSessions/conv/messages/1",
      seq: 1n,
      role: QualityAgentMessageRole.USER,
      origin: QualityAgentMessageOrigin.ASK,
      content: "How are the orders?",
    }),
    create(QualityAgentSessionMessageSchema, {
      name: "workspaces/ws/qualityAgentSessions/conv/messages/2",
      seq: 2n,
      role: QualityAgentMessageRole.ASSISTANT,
      content: "All good this morning.",
    }),
    create(QualityAgentSessionMessageSchema, {
      name: "workspaces/ws/qualityAgentSessions/conv/messages/3",
      seq: 3n,
      role: QualityAgentMessageRole.ASSISTANT,
      content: "One check still warns.",
    }),
  ];
}

interface ConversationLayout {
  scrollTop: number;
  scrollHeight: number;
  clientHeight: number;
}

/**
 * jsdom lays nothing out, so the conversation pane's geometry is supplied here:
 * the anchor reply sits 900px down the content and moves with the scroll, which
 * is what the landing loop probes while it settles.
 */
function stubConversationLayout(
  wrapper: Awaited<ReturnType<typeof mountPage>>,
  anchorSeq: bigint
): ConversationLayout {
  const layout: ConversationLayout = {
    scrollTop: 0,
    scrollHeight: 2000,
    clientHeight: 400,
  };
  const pane = wrapper.get('[role="region"]').element as HTMLElement;
  Object.defineProperty(pane, "scrollHeight", {
    configurable: true,
    get: () => layout.scrollHeight,
  });
  Object.defineProperty(pane, "clientHeight", {
    configurable: true,
    get: () => layout.clientHeight,
  });
  Object.defineProperty(pane, "scrollTop", {
    configurable: true,
    get: () => layout.scrollTop,
    set: (value: number) => {
      layout.scrollTop = value;
    },
  });
  pane.getBoundingClientRect = () => ({ top: 0, bottom: 0 }) as DOMRect;
  const anchor = wrapper.find(`[data-conv-seq="${anchorSeq}"]`)
    .element as HTMLElement;
  anchor.getBoundingClientRect = () =>
    ({ top: 900 - layout.scrollTop, bottom: 0 }) as DOMRect;
  return layout;
}

describe("QualityAgentPage", () => {
  beforeEach(() => {
    pinia = createPinia();
    setActivePinia(pinia);
    useAuthStore().user = create(UserSchema, { name: "users/owner" });
    i18n.global.locale.value = "en-US";
    localStorage.clear();
    observers = [];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    for (const mock of Object.values(mocks)) {
      mock.mockReset();
    }
    mocks.getQualityAgent.mockResolvedValue(agentFixture());
    mocks.getQualityAgentActivity.mockResolvedValue(
      create(QualityAgentActivitySchema, { runnerEnabled: true })
    );
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: [],
    });
    mocks.listQualityAgentReports.mockResolvedValue([]);
    mocks.listQualityAgentAsksPage.mockResolvedValue({
      asks: [askFixture()],
      nextPageToken: "",
    });
    mocks.listQualityAgentCases.mockResolvedValue({
      cases: [],
      nextPageToken: "",
    });
    mocks.sendQualityAgentMessage.mockResolvedValue({});
    mocks.listQualityAgentSessionsPage.mockResolvedValue({
      sessions: [sessionFixture()],
      nextPageToken: "",
    });
    mocks.listQualityAgentCaseActions.mockResolvedValue({
      actions: [],
      nextPageToken: "",
    });
    mocks.listQualityAgentActionApprovals.mockResolvedValue([]);
  });

  it("shows the lead's phase, its turn and the reply line while it thinks", async () => {
    mocks.getQualityAgentActivity.mockResolvedValue(
      create(QualityAgentActivitySchema, {
        runnerEnabled: true,
        runningSubagents: 2,
        activity: create(QualityAgentSessionActivitySchema, {
          state: QualityAgentActivityState.THINKING,
          turn: 2,
        }),
      })
    );

    const wrapper = await mountPage();
    expect(wrapper.text()).toContain("Thinking");
    expect(wrapper.text()).toContain("turn 2");
    expect(wrapper.text()).toContain("2 targets working in the background");
    expect(wrapper.text()).toContain("Replying…");
    wrapper.unmount();
  });

  it("shows an idle lead with the wake-on-message copy, not a reply line", async () => {
    const wrapper = await mountPage();
    expect(mocks.getQualityAgentActivity).toHaveBeenCalled();
    expect(wrapper.text()).toContain("Idle");
    expect(wrapper.text()).toContain("Wakes on a new message");
    expect(wrapper.text()).not.toContain("Replying…");
    wrapper.unmount();
  });

  it("names the workspace switch when the runtime is off", async () => {
    mocks.getQualityAgentActivity.mockResolvedValue(
      create(QualityAgentActivitySchema, { runnerEnabled: false })
    );
    const wrapper = await mountPage();
    expect(wrapper.text()).toContain("Runtime off");
    expect(wrapper.text()).toContain("no wake can start");
    wrapper.unmount();
  });

  it("keeps open questions out of the answered history until it is opened", async () => {
    mocks.listQualityAgentAsksPage.mockResolvedValue({
      asks: [
        askFixture(QualityAgentAskStatus.OPEN, "Keep the check?"),
        askFixture(
          QualityAgentAskStatus.ANSWERED,
          "The sparse batch is expected?"
        ),
      ],
      nextPageToken: "",
    });

    const wrapper = await mountPage();
    expect(mocks.listQualityAgentAsksPage).toHaveBeenCalledWith(AGENT, {
      status: QualityAgentAskStatus.OPEN,
      pageSize: 50,
    });
    expect(mocks.listQualityAgentAsksPage).toHaveBeenCalledWith(AGENT, {
      statuses: [
        QualityAgentAskStatus.ANSWERED,
        QualityAgentAskStatus.RESOLVED,
        QualityAgentAskStatus.DISMISSED,
        QualityAgentAskStatus.CANCELLED,
      ],
      pageSize: 20,
    });
    expect(wrapper.text()).toContain("Keep the check?");
    expect(wrapper.text()).not.toContain("The sparse batch is expected?");

    const answered = wrapper
      .findAll("button")
      .find((candidate) => candidate.text().includes("Answered"));
    expect(answered).toBeDefined();
    await answered?.trigger("click");
    expect(wrapper.text()).toContain("The sparse batch is expected?");
    wrapper.unmount();
  });

  it("answers the ask whose option was clicked", async () => {
    const ask = create(QualityAgentAskSchema, {
      name: "workspaces/ws/qualityAgentAsks/a-open",
      kind: QualityAgentAskKind.QUESTION,
      status: QualityAgentAskStatus.OPEN,
      title: "A decision is needed",
      question: "Keep the check?",
      questions: [
        create(QualityAgentQuestionSchema, {
          id: "q1",
          question: "Keep the check?",
          options: [
            create(QualityAgentQuestionOptionSchema, { label: "Keep it" }),
            create(QualityAgentQuestionOptionSchema, { label: "Pause it" }),
          ],
        }),
      ],
    });
    mocks.listQualityAgentAsksPage.mockResolvedValue({
      asks: [ask],
      nextPageToken: "",
    });
    const wrapper = await mountPage();
    const keep = wrapper
      .findAll("button")
      .find((candidate) => candidate.text().includes("Keep it"));
    await keep?.trigger("click");
    const send = wrapper
      .findAll("button")
      .find((candidate) => candidate.text() === "Send answer");
    await send?.trigger("click");
    await flushPromises();

    expect(mocks.sendQualityAgentMessage).toHaveBeenCalledTimes(1);
    const [, body, options] = mocks.sendQualityAgentMessage.mock.calls[0];
    expect(body).toBe("");
    expect(options.replyTo).toBe(ask.name);
    expect(options.answers[0].id).toBe("q1");
    expect(options.answers[0].selected).toEqual(["Keep it"]);
    wrapper.unmount();
  });

  it("marks the agent's question message and jumps to its ask", async () => {
    const ask = create(QualityAgentAskSchema, {
      name: "workspaces/ws/qualityAgentAsks/a-open",
      kind: QualityAgentAskKind.QUESTION,
      status: QualityAgentAskStatus.OPEN,
      title: "A decision is needed",
      question: "Keep the check?",
      messageSeq: 7n,
      questions: [
        create(QualityAgentQuestionSchema, {
          id: "q1",
          question: "Keep the check?",
        }),
      ],
    });
    mocks.listQualityAgentAsksPage.mockResolvedValue({
      asks: [ask],
      nextPageToken: "",
    });
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: [
        create(QualityAgentSessionMessageSchema, {
          name: "workspaces/ws/qualityAgentSessions/s1/messages/7",
          seq: 7n,
          role: QualityAgentMessageRole.ASSISTANT,
          intent: QualityAgentMessageIntent.QUESTION,
          content: "Keep the check?",
        }),
        create(QualityAgentSessionMessageSchema, {
          name: "workspaces/ws/qualityAgentSessions/s1/messages/8",
          seq: 8n,
          role: QualityAgentMessageRole.ASSISTANT,
          intent: QualityAgentMessageIntent.QUESTION,
          content: "A question the ask list does not know.",
        }),
      ],
    });
    const scrollIntoView = vi.fn();
    Object.defineProperty(window.HTMLElement.prototype, "scrollIntoView", {
      configurable: true,
      value: scrollIntoView,
    });

    const wrapper = await mountPage();
    const messages = wrapper
      .findAll("div.bg-muted")
      .filter((candidate) => candidate.text().includes("Keep the check?"));
    const questionMessage = messages.find((candidate) =>
      candidate.text().includes("Answer in Needs you")
    );
    expect(questionMessage?.text()).toContain("Question");
    const jumps = wrapper
      .findAll("button")
      .filter((candidate) => candidate.text() === "Answer in Needs you");
    expect(jumps).toHaveLength(1);
    await jumps[0]?.trigger("click");
    expect(scrollIntoView).toHaveBeenCalled();
    wrapper.unmount();
  });

  it("answers a single-question ask from the composer when replying", async () => {
    const ask = create(QualityAgentAskSchema, {
      name: "workspaces/ws/qualityAgentAsks/a-open",
      kind: QualityAgentAskKind.QUESTION,
      status: QualityAgentAskStatus.OPEN,
      title: "A decision is needed",
      question: "Keep the check?",
      questions: [
        create(QualityAgentQuestionSchema, {
          id: "q1",
          question: "Keep the check?",
        }),
      ],
    });
    mocks.listQualityAgentAsksPage.mockResolvedValue({
      asks: [ask],
      nextPageToken: "",
    });
    const wrapper = await mountPage();
    const select = wrapper.findComponent(Select);
    expect(select.exists()).toBe(true);
    await select.vm.$emit("update:modelValue", ask.name);
    await wrapper.find("textarea").setValue("Keep it for now");
    const send = wrapper
      .findAll("button")
      .find((candidate) => candidate.text() === "Send");
    await send?.trigger("click");
    await flushPromises();

    expect(mocks.sendQualityAgentMessage).toHaveBeenCalledTimes(1);
    const [, body, options] = mocks.sendQualityAgentMessage.mock.calls[0];
    expect(body).toBe("");
    expect(options.replyTo).toBe(ask.name);
    expect(options.answers[0].id).toBe("q1");
    expect(options.answers[0].custom).toBe("Keep it for now");
    wrapper.unmount();
  });

  it("does not offer a batch ask in the composer selector", async () => {
    const ask = create(QualityAgentAskSchema, {
      name: "workspaces/ws/qualityAgentAsks/a-batch",
      kind: QualityAgentAskKind.QUESTION,
      status: QualityAgentAskStatus.OPEN,
      title: "Two decisions",
      question: "First? Second?",
      questions: [
        create(QualityAgentQuestionSchema, { id: "first", question: "First?" }),
        create(QualityAgentQuestionSchema, {
          id: "second",
          question: "Second?",
        }),
      ],
    });
    mocks.listQualityAgentAsksPage.mockResolvedValue({
      asks: [ask],
      nextPageToken: "",
    });
    const wrapper = await mountPage();
    expect(wrapper.findComponent(Select).exists()).toBe(false);
    wrapper.unmount();
  });

  it("renders a dismissal as a decision, not ordinary chat", async () => {
    const envelope = JSON.stringify({
      kind: "dismiss_ask",
      ask: "workspaces/ws/qualityAgentAsks/a-dismissed",
      questions: [{ id: "q1", question: "Which mail rule should apply?" }],
    });
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: [
        create(QualityAgentSessionMessageSchema, {
          name: "workspaces/ws/qualityAgentSessions/s1/messages/10",
          seq: 10n,
          role: QualityAgentMessageRole.USER,
          intent: QualityAgentMessageIntent.DISMISS,
          content: envelope,
          replyTo: "workspaces/ws/qualityAgentAsks/a-dismissed",
        }),
      ],
    });

    const wrapper = await mountPage();
    expect(wrapper.text()).toContain("Ask dismissed");
    expect(wrapper.text()).toContain("Which mail rule should apply?");
    expect(wrapper.text()).not.toContain(envelope);
    wrapper.unmount();
  });

  it("links the pending draft count to the agent's drafts page", async () => {
    mocks.getQualityAgent.mockResolvedValue(agentFixture(2));
    const wrapper = await mountPage();
    const link = wrapper
      .findAll("a")
      .find((candidate) =>
        candidate.text().includes("Review 2 pending drafts")
      );
    expect(link).toBeDefined();
    expect(link?.attributes("href")).toBe(
      "/data-quality/agents/ws/agent-1/drafts"
    );
    wrapper.unmount();
  });

  it("opens the all-status history when no draft is pending", async () => {
    const wrapper = await mountPage();
    const link = wrapper
      .findAll("a")
      .find((candidate) => candidate.text().includes("View draft history"));
    expect(link).toBeDefined();
    expect(link?.attributes("href")).toBe(
      "/data-quality/agents/ws/agent-1/drafts?status=0"
    );
    wrapper.unmount();
  });

  it("offers to review the drafts an approval ask is about", async () => {
    const ask = create(QualityAgentAskSchema, {
      name: "workspaces/ws/qualityAgentAsks/a-approval",
      kind: QualityAgentAskKind.APPROVAL,
      status: QualityAgentAskStatus.OPEN,
      title: "Drafts need a decision",
      question: "Approve the pending drafts?",
      targets: [create(QualityTargetSchema, { metaGuid: "inst;db;;orders" })],
    });
    mocks.listQualityAgentAsksPage.mockResolvedValue({
      asks: [ask],
      nextPageToken: "",
    });
    const wrapper = await mountPage();
    const review = wrapper
      .findAll("button")
      .find((button) => button.text() === "Review drafts");
    expect(review).toBeDefined();
    wrapper.unmount();
  });

  it("switches the rail between team, reports and work items", async () => {
    const wrapper = await mountPage();
    const tabs = wrapper.findAll('[role="tab"]');
    expect(tabs.map((tab) => tab.text())).toEqual([
      "Team 1",
      "Reports",
      "Work items",
    ]);
    expect(wrapper.text()).toContain("Keep the check?");

    await tabs[0].trigger("click");
    expect(wrapper.text()).toContain("orders");

    await tabs[1].trigger("click");
    expect(wrapper.text()).toContain("No reports yet.");

    await tabs[2].trigger("click");
    expect(wrapper.text()).toContain("No unfinished work item");
    wrapper.unmount();
  });

  it("boards a work item by its check number and opens its story", async () => {
    mocks.listQualityAgentCases.mockResolvedValue({
      cases: [caseFixture()],
      nextPageToken: "",
    });

    const wrapper = await mountPage();
    await wrapper.findAll('[role="tab"]')[2].trigger("click");

    expect(wrapper.text()).toContain("#3501");
    expect(wrapper.text()).toContain("Escalated");
    expect(wrapper.text()).toContain("CONFIG_UNSUPPORTED");

    const details = wrapper
      .findAll("button")
      .find((button) => button.text() === "Details");
    await details?.trigger("click");
    await flushPromises();

    // The story dialog is teleported, so its own element holds the evidence: the
    // diagnosis, the outcome and the actions already taken.
    const dialog = document.querySelector('[role="dialog"]')?.textContent ?? "";
    expect(dialog).toContain("performed_at must be recent");
    expect(dialog).toContain(
      "the agent paused the check because it cannot run"
    );
    expect(dialog).toContain("Open the check");
    wrapper.unmount();
  });

  it("asks for the state the work-item filter names", async () => {
    const wrapper = await mountPage();
    await wrapper.findAll('[role="tab"]')[2].trigger("click");

    expect(mocks.listQualityAgentCases).toHaveBeenLastCalledWith(
      "workspaces/ws/qualityAgents/agent-1",
      [
        QualityAgentCaseState.OPEN,
        QualityAgentCaseState.DIAGNOSED,
        QualityAgentCaseState.ACTED,
        QualityAgentCaseState.AWAITING_VERIFICATION,
      ],
      { pageToken: "" }
    );

    const select = wrapper
      .findAllComponents(Select)
      .find((candidate) => candidate.props("modelValue") === "unclosed");
    await select?.vm.$emit("update:modelValue", "escalated");
    await flushPromises();

    expect(mocks.listQualityAgentCases).toHaveBeenLastCalledWith(
      "workspaces/ws/qualityAgents/agent-1",
      [QualityAgentCaseState.ESCALATED],
      { pageToken: "" }
    );
    wrapper.unmount();
  });

  it("says the filter is empty rather than claiming the agent is idle", async () => {
    const wrapper = await mountPage();
    await wrapper.findAll('[role="tab"]')[2].trigger("click");

    const select = wrapper
      .findAllComponents(Select)
      .find((candidate) => candidate.props("modelValue") === "unclosed");
    await select?.vm.$emit("update:modelValue", "escalated");
    await flushPromises();

    expect(wrapper.text()).toContain("No work item in this state.");
    expect(wrapper.text()).not.toContain("No unfinished work item");
    wrapper.unmount();
  });

  it("moves the rail selection with the arrow keys, Home and End", async () => {
    const wrapper = await mountPage();
    const tabs = () => wrapper.findAll('[role="tab"]');

    // A roving tabindex gives the strip a single Tab stop.
    expect(tabs().map((tab) => tab.attributes("tabindex"))).toEqual([
      "0",
      "-1",
      "-1",
    ]);

    // The strip is drawn as a 2x2 grid, so both axes move along the same order.
    await tabs()[0].trigger("keydown", { key: "ArrowRight" });
    expect(tabs()[1].attributes("aria-selected")).toBe("true");
    expect(wrapper.text()).toContain("No reports yet.");

    await tabs()[1].trigger("keydown", { key: "ArrowDown" });
    expect(tabs()[2].attributes("aria-selected")).toBe("true");

    // #402 retired the activity ledger, so the rail ends at the work items.
    await tabs()[0].trigger("keydown", { key: "End" });
    expect(tabs()[2].attributes("aria-selected")).toBe("true");

    await tabs()[2].trigger("keydown", { key: "Home" });
    expect(tabs()[0].attributes("aria-selected")).toBe("true");

    // The panel is the one the selected tab points at.
    expect(tabs()[0].attributes("aria-controls")).toBe(
      wrapper.get('[role="tabpanel"]').attributes("id")
    );
    expect(tabs()[1].attributes("aria-controls")).toBeUndefined();
    expect(tabs()[2].attributes("aria-controls")).toBeUndefined();
    wrapper.unmount();
  });

  it("opens a durable report's page from the reports rail", async () => {
    mocks.listQualityAgentReports.mockResolvedValue([
      create(QualityAgentReportSchema, {
        name: "workspaces/ws/qualityAgents/agent-1/reports/r0",
        report: "workspaces/ws/reports/r1",
      }),
    ]);
    const wrapper = await mountPage();
    await wrapper.findAll('[role="tab"]')[1].trigger("click");
    const view = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "View");
    await view?.trigger("click");
    await flushPromises();

    const route = activeRouter?.currentRoute.value;
    expect(route?.name).toBe("Report");
    expect(route?.params).toMatchObject({ workspace: "ws", reportId: "r1" });
    wrapper.unmount();
  });

  it("keeps the inline dialog for a legacy report without an artifact", async () => {
    mocks.listQualityAgentReports.mockResolvedValue([
      create(QualityAgentReportSchema, {
        name: "workspaces/ws/qualityAgents/agent-1/reports/r0",
        bodyMarkdown: "# Legacy patrol report",
      }),
    ]);
    const wrapper = await mountPage();
    await wrapper.findAll('[role="tab"]')[1].trigger("click");
    const view = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "View");
    await view?.trigger("click");
    await flushPromises();

    // The dialog teleports out of the page subtree, so the assertion reads the
    // document the user actually sees.
    expect(document.body.textContent).toContain("Legacy patrol report");
    expect(activeRouter?.currentRoute.value.name).toBe("QualityAgent");
    wrapper.unmount();
  });

  it("shows a message whose only content is a delivered file", async () => {
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: [
        create(QualityAgentSessionMessageSchema, {
          name: "workspaces/ws/qualityAgentSessions/s1/messages/3",
          seq: 3n,
          role: QualityAgentMessageRole.ASSISTANT,
          content: "",
          attachments: [
            create(QualityAgentFileSchema, {
              name: "workspaces/ws/qualityAgentFiles/f1",
              displayName: "results.csv",
              contentType: "text/csv",
              sizeBytes: 12_800n,
            }),
          ],
        }),
      ],
    });

    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("results.csv");
    expect(wrapper.text()).toContain("12.5 KB · text/csv");
    // An attachment-only body must not mount the lazily loaded markdown view.
    const conversation = wrapper.find(
      `[aria-label="${i18n.global.t("qualityAgent.conversationTitle")}"]`
    );
    expect(conversation.findAll(".markdown")).toHaveLength(0);
    wrapper.unmount();
  });

  it("shows a published report with no body and opens its preview page", async () => {
    const report = deliveredReportFixture();
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: [
        create(QualityAgentSessionMessageSchema, {
          name: "workspaces/ws/qualityAgentSessions/s1/messages/5",
          seq: 5n,
          role: QualityAgentMessageRole.ASSISTANT,
          intent: QualityAgentMessageIntent.REPORT,
          content: "",
          reports: [report],
        }),
      ],
    });

    const wrapper = await mountPage();

    // The report body lives in the artifact, not the message: a report-only row
    // with no attachments must stay visible, and the card is the way into it.
    expect(wrapper.text()).toContain("Weekly quality report");
    expect(wrapper.text()).toContain("4.0 KB");
    const card = wrapper.find(
      "button[aria-label='Open report Weekly quality report']"
    );
    expect(card.exists()).toBe(true);
    await card.trigger("click");
    await flushPromises();

    const route = activeRouter?.currentRoute.value;
    expect(route?.name).toBe("Report");
    expect(route?.params).toMatchObject({ workspace: "ws", reportId: "r1" });
    wrapper.unmount();
  });

  it("shows the report card and the data files it delivers together", async () => {
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: [
        create(QualityAgentSessionMessageSchema, {
          name: "workspaces/ws/qualityAgentSessions/s1/messages/6",
          seq: 6n,
          role: QualityAgentMessageRole.ASSISTANT,
          intent: QualityAgentMessageIntent.REPORT,
          content: "",
          reports: [deliveredReportFixture()],
          attachments: [
            create(QualityAgentFileSchema, {
              name: "workspaces/ws/qualityAgentFiles/f1",
              displayName: "open-issues.csv",
              contentType: "text/csv",
              sizeBytes: 12_800n,
            }),
          ],
        }),
      ],
    });

    const wrapper = await mountPage();

    // The real publish shape: the card delivers the report and the files stay a
    // separate download list, so neither may hide the other.
    expect(wrapper.text()).toContain("Weekly quality report");
    expect(wrapper.text()).toContain("open-issues.csv");
    expect(
      wrapper
        .find("button[aria-label='Open report Weekly quality report']")
        .exists()
    ).toBe(true);
    expect(
      wrapper.find("button[aria-label='Download open-issues.csv']").exists()
    ).toBe(true);
    wrapper.unmount();
  });

  it("stays empty for an assistant message with no body and no files", async () => {
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: [
        create(QualityAgentSessionMessageSchema, {
          name: "workspaces/ws/qualityAgentSessions/s1/messages/4",
          seq: 4n,
          role: QualityAgentMessageRole.ASSISTANT,
          content: "",
        }),
      ],
    });

    const wrapper = await mountPage();

    const conversation = wrapper.find(
      `[aria-label="${i18n.global.t("qualityAgent.conversationTitle")}"]`
    );
    expect(conversation.findAll(".markdown")).toHaveLength(0);
    // The empty turn is not a message, so the conversation is empty.
    expect(wrapper.text()).toContain(
      i18n.global.t("qualityAgent.conversationEmpty")
    );
    wrapper.unmount();
  });

  it("shows when each conversation message was sent", async () => {
    const sentAt = new Date("2026-11-07T10:00:00Z");
    // Pin "now" five minutes after the send so the visible stamp is deterministic;
    // the rendering reads Date.now once, then the spy is lifted for later cases.
    const now = vi
      .spyOn(Date, "now")
      .mockReturnValue(sentAt.getTime() + 5 * 60 * 1000);
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: [
        create(QualityAgentSessionMessageSchema, {
          name: "workspaces/ws/qualityAgentSessions/s1/messages/1",
          seq: 1n,
          role: QualityAgentMessageRole.USER,
          content: "How are the orders?",
          createTime: timestampFromDate(sentAt),
        }),
        create(QualityAgentSessionMessageSchema, {
          name: "workspaces/ws/qualityAgentSessions/s1/messages/2",
          seq: 2n,
          role: QualityAgentMessageRole.ASSISTANT,
          content: "All good this morning.",
          createTime: timestampFromDate(sentAt),
        }),
      ],
    });

    const wrapper = await mountPage();
    now.mockRestore();

    const conversation = wrapper.find(
      `[aria-label="${i18n.global.t("qualityAgent.conversationTitle")}"]`
    );
    // Both sides of the chat carry their send time; the hover title is the exact
    // stamp, so the visible relative time never has to be arithmetic.
    const stamps = conversation.findAll('[title*="2026"]');
    expect(stamps).toHaveLength(2);
    for (const stamp of stamps) {
      expect(stamp.text()).toContain("5 minutes ago");
      expect(stamp.attributes("title")).toBe(
        formatDateTime(timestampFromDate(sentAt), "en-US")
      );
    }
    wrapper.unmount();
  });

  it("keeps the attachments a polling round returns", async () => {
    const intervals: Array<{ callback: () => unknown; delay: number }> = [];
    const setIntervalSpy = vi.spyOn(window, "setInterval").mockImplementation(((
      callback: () => unknown,
      delay?: number
    ) => {
      intervals.push({ callback, delay: Number(delay) });
      return intervals.length;
    }) as typeof window.setInterval);
    const clearIntervalSpy = vi
      .spyOn(window, "clearInterval")
      .mockImplementation(() => {});
    mocks.sendQualityAgentMessage.mockResolvedValue(
      create(QualityAgentSessionMessageSchema, {
        name: "workspaces/ws/qualityAgentSessions/s1/messages/20",
        seq: 20n,
        role: QualityAgentMessageRole.USER,
        content: "Check the orders export",
      })
    );
    const wrapper = await mountPage();

    await wrapper.find("textarea").setValue("Check the orders export");
    const send = wrapper
      .findAll("button")
      .find((button) => button.text() === "Send");
    await send?.trigger("click");
    await flushPromises();

    const poll = intervals.find((interval) => interval.delay === 2000);
    expect(poll).toBeDefined();
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: [
        create(QualityAgentSessionMessageSchema, {
          name: "workspaces/ws/qualityAgentSessions/s1/messages/21",
          seq: 21n,
          role: QualityAgentMessageRole.ASSISTANT,
          content: "",
          attachments: [
            create(QualityAgentFileSchema, {
              name: "workspaces/ws/qualityAgentFiles/f2",
              displayName: "report.md",
              contentType: "text/markdown",
              sizeBytes: 3_072n,
            }),
          ],
        }),
      ],
    });

    await poll?.callback();
    await flushPromises();

    expect(wrapper.text()).toContain("report.md");
    expect(wrapper.text()).toContain("3.0 KB · text/markdown");
    wrapper.unmount();
    setIntervalSpy.mockRestore();
    clearIntervalSpy.mockRestore();
  });

  it("walks older conversation history by seq anchor", async () => {
    const older = create(QualityAgentSessionMessageSchema, {
      name: "workspaces/ws/qualityAgentSessions/conv/messages/3",
      seq: 3n,
      role: QualityAgentMessageRole.USER,
      origin: QualityAgentMessageOrigin.ASK,
      content: "an earlier question",
    });
    const newestPage = [10n, 11n, 12n].map((seq) =>
      create(QualityAgentSessionMessageSchema, {
        name: `workspaces/ws/qualityAgentSessions/conv/messages/${seq}`,
        seq,
        role: QualityAgentMessageRole.ASSISTANT,
        content: `reply ${seq}`,
      })
    );
    mocks.listQualityAgentConversationMessages
      .mockResolvedValueOnce({
        qualityAgentConversationMessages: newestPage,
        nextPageToken: "offset:1",
      })
      .mockResolvedValueOnce({
        qualityAgentConversationMessages: [older],
        nextPageToken: "",
      });
    const wrapper = await mountPage();

    const loadEarlier = wrapper
      .findAll("button")
      .find((button) => button.text().includes("Load earlier"));
    expect(loadEarlier).toBeDefined();
    await loadEarlier?.trigger("click");
    await flushPromises();

    expect(mocks.listQualityAgentConversationMessages).toHaveBeenLastCalledWith(
      AGENT,
      expect.objectContaining({ beforeSeq: 10n, pageSize: 100 })
    );
    expect(wrapper.text()).toContain("an earlier question");
    wrapper.unmount();
  });

  it("loads older history when the owner reaches the top of the pane", async () => {
    const older = create(QualityAgentSessionMessageSchema, {
      name: "workspaces/ws/qualityAgentSessions/conv/messages/3",
      seq: 3n,
      role: QualityAgentMessageRole.USER,
      origin: QualityAgentMessageOrigin.ASK,
      content: "a much earlier question",
    });
    const newestPage = [10n, 11n, 12n].map((seq) =>
      create(QualityAgentSessionMessageSchema, {
        name: `workspaces/ws/qualityAgentSessions/conv/messages/${seq}`,
        seq,
        role: QualityAgentMessageRole.ASSISTANT,
        content: `reply ${seq}`,
      })
    );
    mocks.listQualityAgentConversationMessages
      .mockResolvedValueOnce({
        qualityAgentConversationMessages: newestPage,
        nextPageToken: "offset:1",
      })
      .mockResolvedValueOnce({
        qualityAgentConversationMessages: [older],
        nextPageToken: "",
      });
    vi.useFakeTimers();
    const pending = mountPage();
    await vi.advanceTimersByTimeAsync(0);
    const wrapper = await pending;
    const layout = stubConversationLayout(wrapper, 11n);
    await vi.advanceTimersByTimeAsync(400);
    await flushPromises();

    // The owner scrolls to the top: the pane stops following the newest reply.
    layout.scrollTop = 0;
    await wrapper.get('[role="region"]').trigger("scroll");
    await flushPromises();
    const observer = earlierObserver();
    expect(observer).toBeDefined();
    observer?.callback(
      [{ isIntersecting: true } as IntersectionObserverEntry],
      {} as IntersectionObserver
    );
    await flushPromises();

    expect(mocks.listQualityAgentConversationMessages).toHaveBeenLastCalledWith(
      AGENT,
      expect.objectContaining({ beforeSeq: 10n, pageSize: 100 })
    );
    expect(wrapper.text()).toContain("a much earlier question");
    vi.useRealTimers();
    wrapper.unmount();
  });

  it("resumes at the first reply the owner had not read", async () => {
    localStorage.setItem(CONVERSATION_READ_KEY, "1");
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: conversationFixture(),
      nextPageToken: "",
    });
    vi.useFakeTimers();
    const pending = mountPage();
    await vi.advanceTimersByTimeAsync(0);
    const wrapper = await pending;
    const layout = stubConversationLayout(wrapper, 2n);
    await vi.advanceTimersByTimeAsync(400);
    await flushPromises();

    expect(wrapper.text()).toContain("New messages");
    // The line belongs to the first unread reply, not to the row before it.
    expect(wrapper.find('[data-conv-seq="2"]').text()).toContain(
      "New messages"
    );
    // 900px down the content, with the 12px gap the pane keeps above it.
    expect(layout.scrollTop).toBe(888);
    // The owner is inside the unread block, not at the newest reply.
    expect(wrapper.text()).toContain("2 new messages");
    vi.useRealTimers();
    wrapper.unmount();
  });

  it("marks a reply that arrives while the owner is scrolled away", async () => {
    // Install the fake clock first: it replaces the timer functions, so a spy
    // taken before it would never see the page's interval.
    vi.useFakeTimers();
    const intervals: Array<{ callback: () => unknown; delay: number }> = [];
    const setIntervalSpy = vi.spyOn(window, "setInterval").mockImplementation(((
      callback: () => unknown,
      delay?: number
    ) => {
      intervals.push({ callback, delay: Number(delay) });
      return intervals.length;
    }) as typeof window.setInterval);
    const clearIntervalSpy = vi
      .spyOn(window, "clearInterval")
      .mockImplementation(() => {});
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: conversationFixture(),
      nextPageToken: "",
    });
    mocks.sendQualityAgentMessage.mockResolvedValue(
      create(QualityAgentSessionMessageSchema, {
        name: "workspaces/ws/qualityAgentSessions/conv/messages/20",
        seq: 20n,
        role: QualityAgentMessageRole.USER,
        origin: QualityAgentMessageOrigin.ASK,
        content: "Check the orders export",
      })
    );
    const pending = mountPage();
    await vi.advanceTimersByTimeAsync(0);
    const wrapper = await pending;
    const layout = stubConversationLayout(wrapper, 2n);
    // The first landing catches the owner up, so nothing is marked new yet.
    await vi.advanceTimersByTimeAsync(400);
    await flushPromises();
    expect(wrapper.text()).not.toContain("New messages");

    await wrapper.find("textarea").setValue("Check the orders export");
    const sendButton = wrapper
      .findAll("button")
      .find((button) => button.text() === "Send");
    await sendButton?.trigger("click");
    await flushPromises();
    const poll = intervals.find((interval) => interval.delay === 2000);
    expect(poll).toBeDefined();

    // The owner scrolls back to read history while the agent works.
    layout.scrollTop = 100;
    await wrapper.get('[role="region"]').trigger("scroll");

    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: [
        create(QualityAgentSessionMessageSchema, {
          name: "workspaces/ws/qualityAgentSessions/conv/messages/21",
          seq: 21n,
          role: QualityAgentMessageRole.ASSISTANT,
          content: "The export check now warns.",
        }),
      ],
      nextPageToken: "",
    });
    await poll?.callback();
    await flushPromises();

    expect(wrapper.text()).toContain("New messages");
    expect(wrapper.find('[data-conv-seq="21"]').classes()).toContain(
      "border-l-2"
    );
    vi.useRealTimers();
    wrapper.unmount();
    setIntervalSpy.mockRestore();
    clearIntervalSpy.mockRestore();
  });

  it("draws no new-messages line on a first visit and remembers the reading", async () => {
    mocks.listQualityAgentConversationMessages.mockResolvedValue({
      qualityAgentConversationMessages: conversationFixture(),
      nextPageToken: "",
    });
    vi.useFakeTimers();
    const pending = mountPage();
    await vi.advanceTimersByTimeAsync(0);
    const wrapper = await pending;
    await vi.advanceTimersByTimeAsync(400);
    await flushPromises();

    expect(wrapper.text()).not.toContain("New messages");
    // Landing on the newest reply is the read gesture; the next visit resumes
    // from the stored cursor.
    expect(localStorage.getItem(CONVERSATION_READ_KEY)).toBe("3");
    vi.useRealTimers();
    wrapper.unmount();
  });

  it("loads pending action approvals into Needs you above asks and counts them", async () => {
    mocks.getQualityAgent.mockResolvedValue(agentFixture(0, true));
    mocks.listQualityAgentActionApprovals.mockResolvedValue([
      actionApprovalFixture(),
    ]);
    const wrapper = await mountPage();

    expect(mocks.listQualityAgentActionApprovals).toHaveBeenCalledWith(AGENT, {
      statuses: [QualityAgentActionApprovalStatus.PENDING],
      pageSize: 50,
    });
    expect(wrapper.text()).toContain("Action approvals");
    expect(wrapper.text()).toContain("Change the row count minimum to 10");
    expect(wrapper.text()).toContain("Bob");
    expect(wrapper.text()).toContain("Orders room");
    expect(wrapper.text()).toContain("2 items waiting for you");
    expect(wrapper.text().indexOf("Action approvals")).toBeLessThan(
      wrapper.text().indexOf("Keep the check?")
    );
    const viewAll = wrapper
      .findAll("a")
      .find((link) => link.text().includes("View all action approvals"));
    expect(viewAll?.attributes("href")).toBe(
      "/data-quality/agents/ws/agent-1/approvals"
    );
    wrapper.unmount();
  });

  it("shows an approval load failure instead of claiming nothing is waiting", async () => {
    mocks.getQualityAgent.mockResolvedValue(agentFixture(0, true));
    mocks.listQualityAgentActionApprovals.mockRejectedValue(new Error("boom"));
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("Loading the action approvals failed.");
    expect(wrapper.text()).not.toContain("No open question.");
    wrapper.unmount();
  });

  it("keeps the old draft-approval ask on its own card beside action approvals", async () => {
    const ask = create(QualityAgentAskSchema, {
      name: "workspaces/ws/qualityAgentAsks/a-approval",
      kind: QualityAgentAskKind.APPROVAL,
      status: QualityAgentAskStatus.OPEN,
      title: "Drafts need a decision",
      question: "Approve the pending drafts?",
      targets: [create(QualityTargetSchema, { metaGuid: "inst;db;;orders" })],
    });
    mocks.getQualityAgent.mockResolvedValue(agentFixture(0, true));
    mocks.listQualityAgentAsksPage.mockResolvedValue({
      asks: [ask],
      nextPageToken: "",
    });
    mocks.listQualityAgentActionApprovals.mockResolvedValue([
      actionApprovalFixture(),
    ]);
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("Action approvals");
    expect(wrapper.text()).toContain("Pending drafts");
    expect(wrapper.text()).toContain("Approve all pending drafts");
    expect(wrapper.text()).toContain("Review drafts");
    expect(
      wrapper
        .findAll("button")
        .filter((button) => button.text().trim() === "Approve")
    ).toHaveLength(1);
    expect(
      wrapper
        .findAll("button")
        .filter((button) => button.text().trim() === "Deny")
    ).toHaveLength(1);
    wrapper.unmount();
  });

  it("approves an action approval with its revision and refreshes approvals, asks and agent", async () => {
    const approval = actionApprovalFixture();
    mocks.getQualityAgent.mockResolvedValue(agentFixture(0, true));
    mocks.listQualityAgentActionApprovals.mockResolvedValue([approval]);
    let resolveApproval: (value: QualityAgentActionApproval) => void = () => {};
    mocks.approveQualityAgentActionApproval.mockImplementation(
      () =>
        new Promise<QualityAgentActionApproval>((resolve) => {
          resolveApproval = resolve;
        })
    );
    const wrapper = await mountPage();
    expect(mocks.getQualityAgent).toHaveBeenCalledTimes(1);
    expect(mocks.listQualityAgentActionApprovals).toHaveBeenCalledTimes(1);
    expect(mocks.listQualityAgentAsksPage).toHaveBeenCalledTimes(2);

    await wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Approve")
      ?.trigger("click");
    expect(mocks.approveQualityAgentActionApproval).toHaveBeenCalledWith(
      approval.name,
      3
    );
    expect(
      wrapper
        .findAll("button")
        .find((button) => button.text().includes("Approving"))
        ?.attributes("disabled")
    ).toBeDefined();

    resolveApproval(
      actionApprovalFixture({
        status: QualityAgentActionApprovalStatus.APPROVED,
        canDecide: false,
      })
    );
    await flushPromises();

    expect(mocks.listQualityAgentActionApprovals).toHaveBeenCalledTimes(2);
    expect(mocks.listQualityAgentAsksPage).toHaveBeenCalledTimes(4);
    expect(mocks.getQualityAgent).toHaveBeenCalledTimes(2);
    wrapper.unmount();
  });

  it("denies an action approval with its revision and refreshes", async () => {
    const approval = actionApprovalFixture();
    mocks.getQualityAgent.mockResolvedValue(agentFixture(0, true));
    mocks.listQualityAgentActionApprovals.mockResolvedValue([approval]);
    mocks.denyQualityAgentActionApproval.mockResolvedValue(
      actionApprovalFixture({
        status: QualityAgentActionApprovalStatus.DENIED,
        canDecide: false,
      })
    );
    const wrapper = await mountPage();

    await wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Deny")
      ?.trigger("click");
    await flushPromises();

    expect(mocks.denyQualityAgentActionApproval).toHaveBeenCalledWith(
      approval.name,
      3
    );
    expect(mocks.listQualityAgentActionApprovals).toHaveBeenCalledTimes(2);
    expect(mocks.listQualityAgentAsksPage).toHaveBeenCalledTimes(4);
    expect(mocks.getQualityAgent).toHaveBeenCalledTimes(2);
    wrapper.unmount();
  });

  it("trusts the server's action-approval permissions and keeps the old ask path intact", async () => {
    const ask = create(QualityAgentAskSchema, {
      name: "workspaces/ws/qualityAgentAsks/a-approval",
      kind: QualityAgentAskKind.APPROVAL,
      status: QualityAgentAskStatus.OPEN,
      title: "Drafts need a decision",
      question: "Approve the pending drafts?",
      targets: [create(QualityTargetSchema, { metaGuid: "inst;db;;orders" })],
    });
    mocks.getQualityAgent.mockResolvedValue(agentFixture(0, false));
    mocks.listQualityAgentAsksPage.mockResolvedValue({
      asks: [ask],
      nextPageToken: "",
    });
    mocks.listQualityAgentActionApprovals.mockResolvedValue([
      actionApprovalFixture({ canDecide: true }),
    ]);
    const wrapper = await mountPage();
    expect(wrapper.text()).toContain("Review drafts");
    expect(
      wrapper
        .findAll("button")
        .some((button) => button.text().trim() === "Approve")
    ).toBe(false);
    expect(
      wrapper
        .findAll("button")
        .some((button) => button.text().trim() === "Deny")
    ).toBe(false);
    wrapper.unmount();

    mocks.getQualityAgent.mockResolvedValue(agentFixture(0, true));
    mocks.listQualityAgentAsksPage.mockResolvedValue({
      asks: [],
      nextPageToken: "",
    });
    mocks.listQualityAgentActionApprovals.mockResolvedValue([
      actionApprovalFixture({ canDecide: false }),
    ]);
    const rowDenied = await mountPage();
    expect(
      rowDenied
        .findAll("button")
        .some((button) => button.text().trim() === "Approve")
    ).toBe(false);
    expect(
      rowDenied
        .findAll("button")
        .some((button) => button.text().trim() === "Deny")
    ).toBe(false);
    rowDenied.unmount();
  });

  it("shows a decision failure inline and re-fetches on conflict", async () => {
    const approval = actionApprovalFixture();
    mocks.getQualityAgent.mockResolvedValue(agentFixture(0, true));
    mocks.listQualityAgentActionApprovals.mockResolvedValue([approval]);
    mocks.approveQualityAgentActionApproval.mockRejectedValue(
      new ConnectError("the action approval changed", Code.Aborted)
    );
    const wrapper = await mountPage();

    await wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Approve")
      ?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(
      "This action approval changed before your decision was saved."
    );
    expect(mocks.listQualityAgentActionApprovals).toHaveBeenCalledTimes(2);
    expect(mocks.listQualityAgentAsksPage).toHaveBeenCalledTimes(4);
    expect(mocks.getQualityAgent).toHaveBeenCalledTimes(2);
    wrapper.unmount();
  });

  it("shows a generic decision failure inline without refreshing", async () => {
    mocks.getQualityAgent.mockResolvedValue(agentFixture(0, true));
    mocks.listQualityAgentActionApprovals.mockResolvedValue([
      actionApprovalFixture(),
    ]);
    mocks.approveQualityAgentActionApproval.mockRejectedValue(
      new Error("boom")
    );
    const wrapper = await mountPage();

    await wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Approve")
      ?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(
      "The action approval could not be updated."
    );
    expect(mocks.getQualityAgent).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });

  it("polls action approvals alongside asks on the 15 second timer", async () => {
    const intervals: Array<{ callback: () => unknown; delay: number }> = [];
    const setIntervalSpy = vi.spyOn(window, "setInterval").mockImplementation(((
      callback: () => unknown,
      delay?: number
    ) => {
      intervals.push({ callback, delay: Number(delay) });
      return intervals.length;
    }) as typeof window.setInterval);
    const clearIntervalSpy = vi
      .spyOn(window, "clearInterval")
      .mockImplementation(() => {});
    try {
      const wrapper = await mountPage();
      const poll = intervals.find((interval) => interval.delay === 15000);
      expect(poll).toBeDefined();
      mocks.listQualityAgentAsksPage.mockClear();
      mocks.listQualityAgentActionApprovals.mockClear();

      await poll?.callback();
      await flushPromises();

      expect(mocks.listQualityAgentAsksPage).toHaveBeenCalledTimes(2);
      expect(mocks.listQualityAgentActionApprovals).toHaveBeenCalledTimes(1);
      wrapper.unmount();
    } finally {
      setIntervalSpy.mockRestore();
      clearIntervalSpy.mockRestore();
    }
  });
});
