import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { Select } from "@/components/ui/select";
import { notify } from "@/lib/notify";
import { i18n } from "@/locales";
import {
  type QualityAgent,
  QualityAgentSchema,
  QualityAgentState,
  QualityAgentViewerPermissionsSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  type QualityAgentActionApproval,
  QualityAgentActionApprovalSchema,
  QualityAgentActionApprovalStatus,
  QualityAgentActionKind,
  QualityAgentActionPlanSchema,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import QualityAgentApprovalsPage from "./QualityAgentApprovalsPage.vue";

enableAutoUnmount(afterEach);

const mocks = vi.hoisted(() => ({
  getQualityAgent: vi.fn(),
  listQualityAgentActionApprovalsPage: vi.fn(),
  approveQualityAgentActionApproval: vi.fn(),
  denyQualityAgentActionApproval: vi.fn(),
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
}));

vi.mock("@/api/quality-agent-im", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/quality-agent-im")>()),
  listQualityAgentActionApprovalsPage:
    mocks.listQualityAgentActionApprovalsPage,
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

function approvalFixture(
  overrides: {
    id?: string;
    status?: QualityAgentActionApprovalStatus;
    canDecide?: boolean;
    summary?: string;
  } = {}
): QualityAgentActionApproval {
  const status = overrides.status ?? QualityAgentActionApprovalStatus.PENDING;
  return create(QualityAgentActionApprovalSchema, {
    name: `${AGENT}/actionApprovals/${overrides.id ?? "ap-1"}`,
    agent: AGENT,
    conversation: `${AGENT}/conversations/conv-1`,
    conversationTitle: "Orders room",
    requester: "users/bob",
    requesterName: "Bob",
    action: QualityAgentActionKind.REPAIR_CHECK,
    summary: overrides.summary ?? "Change the row count minimum to 10",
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
    ],
  });
}

async function mountPage(canApprove = true) {
  const router = routes();
  await router.push("/data-quality/agents/ws/agent-1/approvals");
  await router.isReady();
  const pinia = createPinia();
  setActivePinia(pinia);
  mocks.getQualityAgent.mockResolvedValue(agentFixture(canApprove));
  const wrapper = mount(QualityAgentApprovalsPage, {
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

function selectWithValue(
  wrapper: Awaited<ReturnType<typeof mountPage>>["wrapper"],
  value: string
) {
  return wrapper
    .findAllComponents(Select)
    .find((select) => select.props("modelValue") === value);
}

beforeEach(() => {
  i18n.global.locale.value = "en-US";
  for (const mock of Object.values(mocks)) {
    mock.mockReset();
  }
  vi.mocked(notify.success).mockReset();
  mocks.listQualityAgentActionApprovalsPage.mockResolvedValue({
    approvals: [approvalFixture()],
    nextPageToken: "",
  });
});

describe("QualityAgentApprovalsPage", () => {
  it("lists pending action approvals with the default filter and links to the detail", async () => {
    const { wrapper } = await mountPage();

    expect(mocks.listQualityAgentActionApprovalsPage).toHaveBeenCalledWith(
      AGENT,
      {
        pageSize: 20,
        pageToken: "",
        statuses: [QualityAgentActionApprovalStatus.PENDING],
        action: QualityAgentActionKind.UNSPECIFIED,
      }
    );
    expect(wrapper.text()).toContain("Action approvals");
    expect(wrapper.text()).toContain("Repair check");
    expect(wrapper.text()).toContain("Pending decision");
    expect(wrapper.text()).toContain("Change the row count minimum to 10");
    expect(wrapper.text()).toContain("Bob");
    expect(wrapper.text()).toContain("Orders room");
    expect(wrapper.text()).toContain("Expires");
    expect(
      wrapper
        .find('a[href="/data-quality/agents/ws/agent-1/approvals/ap-1"]')
        .exists()
    ).toBe(true);
  });

  it("reloads for history, all statuses and an action filter", async () => {
    mocks.listQualityAgentActionApprovalsPage.mockResolvedValue({
      approvals: [],
      nextPageToken: "",
    });
    const { wrapper } = await mountPage();

    selectWithValue(wrapper, "pending")?.vm.$emit(
      "update:modelValue",
      "history"
    );
    await flushPromises();
    expect(mocks.listQualityAgentActionApprovalsPage).toHaveBeenLastCalledWith(
      AGENT,
      {
        pageSize: 20,
        pageToken: "",
        statuses: [
          QualityAgentActionApprovalStatus.APPROVED,
          QualityAgentActionApprovalStatus.EXECUTING,
          QualityAgentActionApprovalStatus.EXECUTED,
          QualityAgentActionApprovalStatus.FAILED,
          QualityAgentActionApprovalStatus.STALE,
          QualityAgentActionApprovalStatus.DENIED,
          QualityAgentActionApprovalStatus.EXPIRED,
          QualityAgentActionApprovalStatus.CANCELLED,
        ],
        action: QualityAgentActionKind.UNSPECIFIED,
      }
    );

    selectWithValue(wrapper, "-")?.vm.$emit(
      "update:modelValue",
      String(QualityAgentActionKind.REPAIR_CHECK)
    );
    await flushPromises();
    expect(mocks.listQualityAgentActionApprovalsPage).toHaveBeenLastCalledWith(
      AGENT,
      {
        pageSize: 20,
        pageToken: "",
        statuses: [
          QualityAgentActionApprovalStatus.APPROVED,
          QualityAgentActionApprovalStatus.EXECUTING,
          QualityAgentActionApprovalStatus.EXECUTED,
          QualityAgentActionApprovalStatus.FAILED,
          QualityAgentActionApprovalStatus.STALE,
          QualityAgentActionApprovalStatus.DENIED,
          QualityAgentActionApprovalStatus.EXPIRED,
          QualityAgentActionApprovalStatus.CANCELLED,
        ],
        action: QualityAgentActionKind.REPAIR_CHECK,
      }
    );

    selectWithValue(wrapper, "history")?.vm.$emit("update:modelValue", "all");
    await flushPromises();
    expect(mocks.listQualityAgentActionApprovalsPage).toHaveBeenLastCalledWith(
      AGENT,
      {
        pageSize: 20,
        pageToken: "",
        statuses: [],
        action: QualityAgentActionKind.REPAIR_CHECK,
      }
    );
    expect(wrapper.text()).toContain("No matching action approval");
  });

  it("appends the next page with the same filters", async () => {
    const second = approvalFixture({ id: "ap-2", summary: "Second plan" });
    mocks.listQualityAgentActionApprovalsPage
      .mockResolvedValueOnce({
        approvals: [approvalFixture()],
        nextPageToken: "page-2",
      })
      .mockResolvedValueOnce({ approvals: [second], nextPageToken: "" });
    const { wrapper } = await mountPage();

    await buttonByText(wrapper, "Load more")?.trigger("click");
    await flushPromises();

    expect(
      mocks.listQualityAgentActionApprovalsPage.mock.calls[1]?.[1]
    ).toMatchObject({
      pageSize: 20,
      pageToken: "page-2",
      statuses: [QualityAgentActionApprovalStatus.PENDING],
      action: QualityAgentActionKind.UNSPECIFIED,
    });
    expect(wrapper.text()).toContain("Second plan");
    expect(buttonByText(wrapper, "Load more")).toBeUndefined();
  });

  it("approves with the read revision, shows busy state and refreshes", async () => {
    const pending = approvalFixture();
    mocks.listQualityAgentActionApprovalsPage.mockResolvedValue({
      approvals: [pending],
      nextPageToken: "",
    });
    const updated = approvalFixture({
      status: QualityAgentActionApprovalStatus.APPROVED,
      canDecide: false,
    });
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
      pending.name,
      pending.revision
    );
    const approving = wrapper
      .findAll("button")
      .find((button) => button.text().includes("Approving"));
    expect(approving).toBeDefined();
    expect(approving?.attributes("disabled")).toBeDefined();

    mocks.listQualityAgentActionApprovalsPage.mockResolvedValue({
      approvals: [],
      nextPageToken: "",
    });
    resolveApproval(updated);
    await flushPromises();

    expect(notify.success).toHaveBeenCalledWith(
      "Action approved. The executor will run the frozen plan once."
    );
    expect(mocks.listQualityAgentActionApprovalsPage).toHaveBeenCalledTimes(2);
    expect(wrapper.text()).not.toContain(pending.summary);
    expect(wrapper.text()).toContain("No pending action approvals");
  });

  it("denies with the read revision and notifies", async () => {
    const pending = approvalFixture();
    mocks.listQualityAgentActionApprovalsPage.mockResolvedValue({
      approvals: [pending],
      nextPageToken: "",
    });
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
      pending.name,
      pending.revision
    );
    expect(notify.success).toHaveBeenCalledWith(
      "Action denied. Nothing was executed."
    );
  });

  it("hides the decision buttons when the viewer or the row cannot decide", async () => {
    const pageDenied = await mountPage(false);
    expect(buttonByText(pageDenied.wrapper, "Approve")).toBeUndefined();
    expect(buttonByText(pageDenied.wrapper, "Deny")).toBeUndefined();
    expect(pageDenied.wrapper.text()).toContain(
      "Only the agent's current owner"
    );

    mocks.listQualityAgentActionApprovalsPage.mockResolvedValue({
      approvals: [approvalFixture({ canDecide: false })],
      nextPageToken: "",
    });
    const rowDenied = await mountPage(true);
    expect(buttonByText(rowDenied.wrapper, "Approve")).toBeUndefined();
    expect(buttonByText(rowDenied.wrapper, "Deny")).toBeUndefined();
  });

  it("shows a conflict inline and re-fetches the list and the agent", async () => {
    mocks.listQualityAgentActionApprovalsPage.mockResolvedValue({
      approvals: [approvalFixture()],
      nextPageToken: "",
    });
    mocks.approveQualityAgentActionApproval.mockRejectedValue(
      new ConnectError("the action approval changed", Code.Aborted)
    );
    const { wrapper } = await mountPage();
    expect(mocks.getQualityAgent).toHaveBeenCalledTimes(1);

    await buttonByText(wrapper, "Approve")?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(
      "This action approval changed before your decision was saved."
    );
    expect(mocks.listQualityAgentActionApprovalsPage).toHaveBeenCalledTimes(2);
    expect(mocks.getQualityAgent).toHaveBeenCalledTimes(2);
  });

  it("shows a generic decision failure inline without losing the list", async () => {
    mocks.listQualityAgentActionApprovalsPage.mockResolvedValue({
      approvals: [approvalFixture()],
      nextPageToken: "",
    });
    mocks.approveQualityAgentActionApproval.mockRejectedValue(
      new Error("network")
    );
    const { wrapper } = await mountPage();

    await buttonByText(wrapper, "Approve")?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(
      "The action approval could not be updated."
    );
    expect(wrapper.text()).toContain("Change the row count minimum to 10");
    expect(mocks.listQualityAgentActionApprovalsPage).toHaveBeenCalledTimes(1);
  });
});
