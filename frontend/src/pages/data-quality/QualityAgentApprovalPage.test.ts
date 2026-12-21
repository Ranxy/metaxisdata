import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { notify } from "@/lib/notify";
import { i18n } from "@/locales";
import {
  type QualityAgent,
  QualityAgentSchema,
  QualityAgentState,
  QualityAgentViewerPermissionsSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import {
  type QualityAgentActionApproval,
  QualityAgentActionApprovalSchema,
  QualityAgentActionApprovalStatus,
  type QualityAgentActionExecutionResult,
  QualityAgentActionExecutionResultSchema,
  QualityAgentActionKind,
  QualityAgentActionPlanSchema,
  QualityAgentPlannedDraftSchema,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import { formatDateTime } from "@/utils/datetime";
import QualityAgentApprovalPage from "./QualityAgentApprovalPage.vue";

enableAutoUnmount(afterEach);

const mocks = vi.hoisted(() => ({
  getQualityAgent: vi.fn(),
  getQualityAgentActionApproval: vi.fn(),
  approveQualityAgentActionApproval: vi.fn(),
  denyQualityAgentActionApproval: vi.fn(),
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
}));

vi.mock("@/api/quality-agent-im", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/quality-agent-im")>()),
  getQualityAgentActionApproval: mocks.getQualityAgentActionApproval,
  approveQualityAgentActionApproval: mocks.approveQualityAgentActionApproval,
  denyQualityAgentActionApproval: mocks.denyQualityAgentActionApproval,
}));

vi.mock("@/lib/notify", () => ({
  notify: {
    success: vi.fn(),
    error: vi.fn(),
    warning: vi.fn(),
    info: vi.fn(),
  },
}));

const Dummy = { template: "<div />" };
const AGENT = "workspaces/ws/qualityAgents/agent-1";
const APPROVAL = `${AGENT}/actionApprovals/ap-1`;
const DRAFT_1 = "workspaces/ws/qualitySuggestions/s-1";
const DRAFT_2 = "workspaces/ws/qualitySuggestions/s-2";
const DRAFT_3 = "workspaces/ws/qualitySuggestions/s-3";
const EXPIRES = new Date("2026-12-21T10:00:00Z");

function agentFixture(canApprove = true): QualityAgent {
  return create(QualityAgentSchema, {
    name: AGENT,
    displayName: "Orders agent",
    state: QualityAgentState.ACTIVE,
    viewerPermissions: create(QualityAgentViewerPermissionsSchema, {
      canReadConversation: true,
      canApproveActionApprovals: canApprove,
    }),
  });
}

function planFixture() {
  return create(QualityAgentActionPlanSchema, {
    target: "inst;db;;orders",
    targetType: MetaType.TABLE,
    targetDisplay: "shop.orders",
    case: "workspaces/ws/qualityAgentCases/c-7",
    caseDisplay: "Check #7",
    check: "workspaces/ws/qualityRules/r7",
    checkNumber: 7n,
    checkTitle: "Orders must have rows",
    field: "minRows",
    currentValue: "1",
    proposedValue: "10",
    draftIds: [DRAFT_1, DRAFT_2],
    drafts: [
      create(QualityAgentPlannedDraftSchema, {
        id: DRAFT_1,
        title: "Orders must have rows",
        number: 12n,
        target: "inst;db;;orders",
        targetType: MetaType.TABLE,
        summary: "At least ten rows are expected.",
      }),
      create(QualityAgentPlannedDraftSchema, {
        id: DRAFT_2,
        title: "Orders must be fresh",
        number: 13n,
        target: "inst;db;;orders",
        targetType: MetaType.TABLE,
        summary: "The newest order must be recent.",
      }),
    ],
    summary: "Change the row count minimum to 10",
    impact: "The check fails when the orders table has fewer than ten rows.",
    risk: "A stricter minimum may flag the low-traffic overnight window.",
  });
}

function executionFixture(): QualityAgentActionExecutionResult {
  return create(QualityAgentActionExecutionResultSchema, {
    summary: "Adopted 1 of 3 drafts.",
    check: "workspaces/ws/qualityRules/r7",
    checkNumber: 7n,
    executionNumber: 42n,
    revision: 4,
    state: "EXECUTED",
    field: "minRows",
    from: "1",
    to: "10",
    adoptedDrafts: [DRAFT_1],
    skippedDrafts: [DRAFT_2],
    failedDrafts: [DRAFT_3],
  });
}

function approvalFixture(
  overrides: {
    status?: QualityAgentActionApprovalStatus;
    canDecide?: boolean;
    statusReason?: string;
    error?: string;
    executionResult?: QualityAgentActionExecutionResult;
  } = {}
): QualityAgentActionApproval {
  const status = overrides.status ?? QualityAgentActionApprovalStatus.PENDING;
  return create(QualityAgentActionApprovalSchema, {
    name: APPROVAL,
    agent: AGENT,
    conversation: `${AGENT}/conversations/conv-1`,
    conversationTitle: "Orders room",
    requester: "users/bob",
    requesterName: "Bob",
    action: QualityAgentActionKind.REPAIR_CHECK,
    plan: planFixture(),
    summary: "Change the row count minimum to 10",
    risk: "A stricter minimum may flag the low-traffic overnight window.",
    status,
    canDecide:
      overrides.canDecide ??
      status === QualityAgentActionApprovalStatus.PENDING,
    revision: 3,
    expiresAt: timestampFromDate(EXPIRES),
    createTime: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
    statusReason: overrides.statusReason ?? "",
    error: overrides.error ?? "",
    executionResult: overrides.executionResult,
  });
}

function routes() {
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
        path: "/data-quality/agents/:workspace/:agentId/approvals/:approvalId",
        name: "QualityAgentApproval",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/debug",
        name: "QualityAgentDebug",
        component: Dummy,
      },
      {
        path: "/data-quality/targets/:targetGuid+",
        name: "DataQualityTarget",
        component: Dummy,
      },
      {
        path: "/data-quality/rules/:ruleId+",
        name: "DataQualityRuleRedirect",
        component: Dummy,
      },
    ],
  });
}

async function mountPage(
  options: { approval?: QualityAgentActionApproval; canApprove?: boolean } = {}
) {
  const router = routes();
  await router.push("/data-quality/agents/ws/agent-1/approvals/ap-1");
  await router.isReady();
  const pinia = createPinia();
  setActivePinia(pinia);
  mocks.getQualityAgent.mockResolvedValue(agentFixture(options.canApprove));
  mocks.getQualityAgentActionApproval.mockResolvedValue(
    options.approval ?? approvalFixture()
  );
  const wrapper = mount(QualityAgentApprovalPage, {
    global: { plugins: [router, i18n, pinia] },
  });
  await flushPromises();
  return { wrapper, router };
}

function buttonByText(
  wrapper: Awaited<ReturnType<typeof mountPage>>["wrapper"],
  text: string
) {
  return wrapper
    .findAll("button")
    .find((button) => button.text().trim() === text);
}

function linkByText(
  wrapper: Awaited<ReturnType<typeof mountPage>>["wrapper"],
  text: string
) {
  return wrapper.findAll("a").find((link) => link.text().trim() === text);
}

beforeEach(() => {
  i18n.global.locale.value = "en-US";
  for (const mock of Object.values(mocks)) {
    mock.mockReset();
  }
  vi.mocked(notify.success).mockReset();
});

describe("QualityAgentApprovalPage", () => {
  it("renders the frozen plan, its links and the requester without an input", async () => {
    const { wrapper } = await mountPage();

    expect(mocks.getQualityAgentActionApproval).toHaveBeenCalledWith(APPROVAL);
    expect(mocks.getQualityAgent).toHaveBeenCalledWith(AGENT);
    expect(wrapper.text()).toContain("Change the row count minimum to 10");
    expect(wrapper.text()).toContain("Repair check");
    expect(wrapper.text()).toContain("Pending decision");
    expect(wrapper.text()).toContain("Bob");
    expect(wrapper.text()).toContain("shop.orders");
    expect(wrapper.text()).toContain("#7");
    expect(wrapper.text()).toContain("Orders must have rows");
    expect(wrapper.text()).toContain("minRows");
    expect(wrapper.text()).toContain("1");
    expect(wrapper.text()).toContain("10");
    expect(wrapper.text()).toContain("Check #7");
    expect(wrapper.text()).toContain(
      "The check fails when the orders table has fewer than ten rows."
    );
    expect(wrapper.text()).toContain(
      "A stricter minimum may flag the low-traffic overnight window."
    );
    expect(wrapper.text()).toContain(formatDateTime(EXPIRES, "en-US"));

    const group = wrapper
      .findAll("a")
      .find((link) => link.text().trim() === "Orders room");
    expect(group?.attributes("href")).toBe(
      "/data-quality/agents/ws/agent-1/conversations/conv-1"
    );
    const target = linkByText(wrapper, "Open target");
    expect(target?.attributes("href")).toContain(
      "/data-quality/targets/inst/db/~/orders"
    );
    const check = wrapper
      .findAll("a")
      .find((link) => link.text().includes("Orders must have rows"));
    expect(check?.attributes("href")).toBe(
      "/data-quality/rules/workspaces/ws/qualityRules/r7"
    );
    const draft = wrapper
      .findAll("a")
      .find((link) => link.text().trim() === "Orders must have rows");
    expect(draft?.attributes("href")).toContain(
      "/data-quality/agents/ws/agent-1/drafts"
    );
    expect(draft?.attributes("href")).toContain(
      "draft=workspaces/ws/qualitySuggestions/s-1"
    );
    const draftIdLink = wrapper
      .findAll("a")
      .find((link) => link.text().trim() === DRAFT_1);
    expect(draftIdLink?.attributes("href")).toContain(
      "draft=workspaces/ws/qualitySuggestions/s-1"
    );
    expect(linkByText(wrapper, "Open drafts")?.attributes("href")).toContain(
      "/data-quality/agents/ws/agent-1/drafts"
    );

    expect(wrapper.find("textarea").exists()).toBe(false);
    expect(wrapper.find("input").exists()).toBe(false);
  });

  it("approves with the read revision, shows busy state and updates to approved", async () => {
    let resolveApproval: (value: QualityAgentActionApproval) => void = () => {};
    mocks.approveQualityAgentActionApproval.mockImplementation(
      () =>
        new Promise<QualityAgentActionApproval>((resolve) => {
          resolveApproval = resolve;
        })
    );
    const { wrapper } = await mountPage();

    await buttonByText(wrapper, "Approve")?.trigger("click");
    expect(mocks.approveQualityAgentActionApproval).toHaveBeenCalledWith(
      APPROVAL,
      3
    );
    const approving = wrapper
      .findAll("button")
      .find((button) => button.text().includes("Approving"));
    expect(approving).toBeDefined();
    expect(approving?.attributes("disabled")).toBeDefined();

    resolveApproval(
      approvalFixture({
        status: QualityAgentActionApprovalStatus.APPROVED,
        canDecide: false,
      })
    );
    await flushPromises();

    expect(notify.success).toHaveBeenCalledWith(
      "Action approved. The executor will run the frozen plan once."
    );
    expect(wrapper.text()).toContain("Approved");
    expect(buttonByText(wrapper, "Approve")).toBeUndefined();
    expect(mocks.getQualityAgent).toHaveBeenCalledTimes(2);
  });

  it("denies with the read revision and notifies", async () => {
    mocks.denyQualityAgentActionApproval.mockResolvedValue(
      approvalFixture({
        status: QualityAgentActionApprovalStatus.DENIED,
        canDecide: false,
      })
    );
    const { wrapper } = await mountPage();

    await buttonByText(wrapper, "Deny")?.trigger("click");
    await flushPromises();

    expect(mocks.denyQualityAgentActionApproval).toHaveBeenCalledWith(
      APPROVAL,
      3
    );
    expect(notify.success).toHaveBeenCalledWith(
      "Action denied. Nothing was executed."
    );
    expect(wrapper.text()).toContain("Denied");
    expect(buttonByText(wrapper, "Deny")).toBeUndefined();
  });

  it("re-reads after a deny conflict and shows the server's new state", async () => {
    const pending = approvalFixture();
    const expired = approvalFixture({
      status: QualityAgentActionApprovalStatus.EXPIRED,
      canDecide: false,
    });
    mocks.getQualityAgentActionApproval
      .mockResolvedValueOnce(pending)
      .mockResolvedValueOnce(expired);
    mocks.denyQualityAgentActionApproval.mockRejectedValue(
      new ConnectError("the action approval changed", Code.Aborted)
    );
    const { wrapper } = await mountPage({ approval: pending });

    await buttonByText(wrapper, "Deny")?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(
      "This action approval changed before your decision was saved."
    );
    expect(mocks.getQualityAgentActionApproval).toHaveBeenCalledTimes(2);
    expect(wrapper.text()).toContain("Action approval expired");
    expect(buttonByText(wrapper, "Deny")).toBeUndefined();
  });

  it("explains a 200 answer that is no longer pending", async () => {
    const pending = approvalFixture();
    const expired = approvalFixture({
      status: QualityAgentActionApprovalStatus.EXPIRED,
      canDecide: false,
    });
    mocks.getQualityAgentActionApproval
      .mockResolvedValueOnce(pending)
      .mockResolvedValueOnce(expired);
    mocks.approveQualityAgentActionApproval.mockResolvedValue(expired);
    const { wrapper } = await mountPage({ approval: pending });

    await buttonByText(wrapper, "Approve")?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(
      "This action approval is no longer pending; the latest state is shown."
    );
    expect(wrapper.text()).toContain("Action approval expired");
    expect(mocks.getQualityAgentActionApproval).toHaveBeenCalledTimes(2);
  });

  it("shows a failed reload after a conflict instead of claiming the state is current", async () => {
    const pending = approvalFixture();
    mocks.getQualityAgentActionApproval
      .mockResolvedValueOnce(pending)
      .mockRejectedValueOnce(new Error("boom"));
    mocks.approveQualityAgentActionApproval.mockRejectedValue(
      new ConnectError("the action approval changed", Code.Aborted)
    );
    const { wrapper } = await mountPage({ approval: pending });

    await buttonByText(wrapper, "Approve")?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain("Loading the action approvals failed.");
    expect(wrapper.text()).not.toContain(
      "This action approval changed before your decision was saved."
    );
  });

  it("hides the decisions when the row or the viewer cannot decide", async () => {
    const rowDenied = await mountPage({
      approval: approvalFixture({ canDecide: false }),
    });
    expect(buttonByText(rowDenied.wrapper, "Approve")).toBeUndefined();
    expect(buttonByText(rowDenied.wrapper, "Deny")).toBeUndefined();
    expect(rowDenied.wrapper.text()).toContain(
      "Only the agent's current owner"
    );

    const viewerDenied = await mountPage({
      approval: approvalFixture({ canDecide: true }),
      canApprove: false,
    });
    expect(buttonByText(viewerDenied.wrapper, "Approve")).toBeUndefined();
    expect(buttonByText(viewerDenied.wrapper, "Deny")).toBeUndefined();
  });

  it("banners every terminal state and stops offering decisions", async () => {
    const cases: Array<[QualityAgentActionApprovalStatus, string]> = [
      [QualityAgentActionApprovalStatus.STALE, "Frozen plan is stale"],
      [QualityAgentActionApprovalStatus.EXPIRED, "Action approval expired"],
      [QualityAgentActionApprovalStatus.DENIED, "Action approval denied"],
      [QualityAgentActionApprovalStatus.CANCELLED, "Action approval cancelled"],
      [QualityAgentActionApprovalStatus.FAILED, "Action execution failed"],
    ];
    for (const [status, title] of cases) {
      const { wrapper } = await mountPage({
        approval: approvalFixture({ status }),
      });
      expect(wrapper.text(), `status ${status}`).toContain(title);
      expect(
        buttonByText(wrapper, "Approve"),
        `status ${status}`
      ).toBeUndefined();
      expect(buttonByText(wrapper, "Deny"), `status ${status}`).toBeUndefined();
      wrapper.unmount();
    }
  });

  it("shows the status reason, error and execution result of a failed plan", async () => {
    const { wrapper } = await mountPage({
      approval: approvalFixture({
        status: QualityAgentActionApprovalStatus.FAILED,
        statusReason: "some drafts could not be adopted",
        error: "draft adoption failed",
        executionResult: executionFixture(),
      }),
    });

    expect(wrapper.text()).toContain("Action execution failed");
    expect(wrapper.text()).toContain("some drafts could not be adopted");
    expect(wrapper.text()).toContain("draft adoption failed");
    expect(wrapper.text()).toContain("Execution #42");
    expect(wrapper.text()).toContain("Revision 4");
    expect(wrapper.text()).toContain("Adopted 1 of 3 drafts.");
    expect(wrapper.text()).toContain("Adopted drafts");
    expect(wrapper.text()).toContain("Skipped drafts");
    expect(wrapper.text()).toContain("Failed drafts");
    expect(wrapper.text()).toContain(DRAFT_1);
    expect(wrapper.text()).toContain(DRAFT_2);
    expect(wrapper.text()).toContain(DRAFT_3);
  });

  it("re-reads the approval after a conflict and shows the server's new state", async () => {
    const pending = approvalFixture();
    const expired = approvalFixture({
      status: QualityAgentActionApprovalStatus.EXPIRED,
      canDecide: false,
    });
    mocks.getQualityAgentActionApproval
      .mockResolvedValueOnce(pending)
      .mockResolvedValueOnce(expired);
    mocks.approveQualityAgentActionApproval.mockRejectedValue(
      new ConnectError("the action approval changed", Code.Aborted)
    );
    const { wrapper } = await mountPage({ approval: pending });

    await buttonByText(wrapper, "Approve")?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(
      "This action approval changed before your decision was saved."
    );
    expect(mocks.getQualityAgentActionApproval).toHaveBeenCalledTimes(2);
    expect(wrapper.text()).toContain("Action approval expired");
    expect(buttonByText(wrapper, "Approve")).toBeUndefined();
  });

  it("shows a not-found state with a way back to the list", async () => {
    mocks.getQualityAgentActionApproval.mockRejectedValueOnce(
      new ConnectError("missing", Code.NotFound)
    );
    const { wrapper } = await mountPage();

    expect(wrapper.text()).toContain("Action approval not found");
    expect(wrapper.text()).toContain(
      "The action approval may have expired, been removed, or belong to another agent."
    );
    expect(linkByText(wrapper, "Action approvals")?.attributes("href")).toBe(
      "/data-quality/agents/ws/agent-1/approvals"
    );
  });

  it("shows a generic load error and refreshes on demand", async () => {
    mocks.getQualityAgentActionApproval.mockRejectedValueOnce(
      new Error("boom")
    );
    const { wrapper } = await mountPage();
    expect(wrapper.text()).toContain("Loading the action approvals failed.");

    await buttonByText(wrapper, "Retry")?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain("Change the row count minimum to 10");
    expect(mocks.getQualityAgentActionApproval).toHaveBeenCalledTimes(2);

    await buttonByText(wrapper, "Refresh")?.trigger("click");
    await flushPromises();
    expect(mocks.getQualityAgentActionApproval).toHaveBeenCalledTimes(3);
  });

  it("polls an active approval until it settles", async () => {
    vi.useFakeTimers();
    try {
      const pending = approvalFixture();
      const executed = approvalFixture({
        status: QualityAgentActionApprovalStatus.EXECUTED,
        canDecide: false,
        executionResult: executionFixture(),
      });
      mocks.getQualityAgentActionApproval
        .mockResolvedValueOnce(pending)
        .mockResolvedValueOnce(executed);
      const router = routes();
      await router.push("/data-quality/agents/ws/agent-1/approvals/ap-1");
      await router.isReady();
      const pinia = createPinia();
      setActivePinia(pinia);
      mocks.getQualityAgent.mockResolvedValue(agentFixture());
      const wrapper = mount(QualityAgentApprovalPage, {
        global: { plugins: [router, i18n, pinia] },
      });
      await flushPromises();
      expect(wrapper.text()).toContain("Pending decision");

      await vi.advanceTimersByTimeAsync(10000);
      await flushPromises();

      expect(mocks.getQualityAgentActionApproval).toHaveBeenCalledTimes(2);
      expect(wrapper.text()).toContain("Executed");
      expect(wrapper.text()).toContain("Execution #42");
      wrapper.unmount();
    } finally {
      vi.useRealTimers();
    }
  });
});
