import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import TablePager from "@/components/common/TablePager.vue";
import SuggestionDetailDrawer from "@/components/data-quality/SuggestionDetailDrawer.vue";
import { Select } from "@/components/ui/select";
import { notify } from "@/lib/notify";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  type QualityAgent,
  QualityAgentAdoptionStatusSchema,
  QualityAgentSchema,
  QualityRuleConfigSchema,
  QualitySeverity,
  QualitySuggestionKind,
  QualitySuggestionSchema,
  QualitySuggestionSource,
  QualitySuggestionStatus,
  QualityTargetSchema,
  RowCountConfigSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import QualityAgentDraftsPage from "./QualityAgentDraftsPage.vue";

const mocks = vi.hoisted(() => ({
  getQualityAgent: vi.fn(),
  listQualityAgentDrafts: vi.fn(),
  adoptQualityAgentPendingSuggestions: vi.fn(),
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
  listQualityAgentDrafts: mocks.listQualityAgentDrafts,
  adoptQualityAgentPendingSuggestions:
    mocks.adoptQualityAgentPendingSuggestions,
}));

vi.mock("@/api/instance", () => ({
  listAllInstances: vi.fn().mockResolvedValue([]),
}));

vi.mock("@/lib/notify", () => ({
  notify: {
    success: vi.fn(),
    warning: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
  },
}));

const AGENT = "workspaces/ws/qualityAgents/agent-1";
const ORDERS = "inst1;db1;public;orders";
const CUSTOMERS = "inst1;db1;public;customers";
const Dummy = { template: "<div />" };

function agentFixture(pendingDraftCount = 3): QualityAgent {
  return create(QualityAgentSchema, {
    name: AGENT,
    displayName: "Quality agent",
    owner: "users/owner",
    state: 2,
    capabilities: ["suggest"],
    adoptionStatus: create(QualityAgentAdoptionStatusSchema, {
      pendingDraftCount,
    }),
  });
}

function draft(
  name: string,
  title: string,
  target: string,
  status = QualitySuggestionStatus.PENDING,
  concern = ""
) {
  return create(QualitySuggestionSchema, {
    name,
    kind: QualitySuggestionKind.RULE_DRAFT,
    source: QualitySuggestionSource.NATURAL_LANGUAGE,
    status,
    target: create(QualityTargetSchema, {
      metaGuid: target,
      metaType: MetaType.TABLE,
    }),
    concern,
    createTime: timestampFromDate(new Date("2026-11-01T00:00:00Z")),
    payload: {
      payload: {
        case: "rule",
        value: {
          title,
          rationale: "The table has rows to check.",
          severity: QualitySeverity.WARNING,
          confidence: 0.8,
          config: create(QualityRuleConfigSchema, {
            config: {
              case: "rowCount",
              value: create(RowCountConfigSchema, { minRows: 1n }),
            },
          }),
        },
      },
    },
  });
}

function drafts() {
  return {
    items: [
      draft(
        "workspaces/ws/qualitySuggestions/draft-1",
        "Orders should have rows",
        ORDERS,
        QualitySuggestionStatus.PENDING,
        "The ETL may be between runs."
      ),
      draft(
        "workspaces/ws/qualitySuggestions/draft-3",
        "Customers need rows",
        CUSTOMERS
      ),
    ],
    nextPageToken: "",
  };
}

async function mountPage(
  target:
    | Record<string, string>
    | string = "/data-quality/agents/ws/agent-1/drafts"
) {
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
        path: "/data-quality/agents/:workspace/:agentId/usage",
        name: "QualityAgentUsage",
        component: Dummy,
      },
      {
        path: "/data-quality/targets/:targetGuid+",
        name: "DataQualityTarget",
        component: Dummy,
      },
    ],
  });
  await router.push(
    typeof target === "string"
      ? target
      : { path: "/data-quality/agents/ws/agent-1/drafts", query: target }
  );
  await router.isReady();
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/owner",
    permissions: ["metaxisdata.dataQuality.agents.get"],
  });
  const wrapper = mount(QualityAgentDraftsPage, {
    global: { plugins: [router, i18n, pinia] },
  });
  await flushPromises();
  return { wrapper, router };
}

function buttonByText(wrapper: VueWrapper, text: string) {
  return wrapper
    .findAll("button")
    .find((button) => button.text().includes(text));
}

describe("QualityAgentDraftsPage", () => {
  beforeEach(() => {
    i18n.global.locale.value = "en-US";
    for (const mock of Object.values(mocks)) {
      mock.mockReset();
    }
    mocks.getQualityAgent.mockResolvedValue(agentFixture());
    mocks.listQualityAgentDrafts.mockResolvedValue(drafts());
    mocks.adoptQualityAgentPendingSuggestions.mockResolvedValue({
      adopted: 2,
      skipped: 0,
      failed: 0,
      remainingPending: 1,
    });
  });

  it("lists the agent's drafts grouped by the target that proposed them", async () => {
    const { wrapper } = await mountPage();
    expect(mocks.listQualityAgentDrafts).toHaveBeenCalledWith(AGENT, {
      status: QualitySuggestionStatus.PENDING,
      targetGuid: "",
      pageSize: 50,
      pageToken: "",
      signal: expect.any(AbortSignal),
    });
    expect(wrapper.text()).toContain("Orders should have rows");
    expect(wrapper.text()).toContain("Customers need rows");
    // The agent's own objection is shown beside the draft it is about.
    expect(wrapper.text()).toContain(
      "Flagged by the agent: The ETL may be between runs."
    );
    // A target is the subagent: its drafts sit under its own header.
    expect(wrapper.text()).toContain("inst1 · db1 · public · orders");
    expect(wrapper.text()).toContain("inst1 · db1 · public · customers");
    wrapper.unmount();
  });

  it("opens the draft a reference named and consumes the link parameter", async () => {
    const { wrapper, router } = await mountPage({
      draft: "workspaces/ws/qualitySuggestions/draft-3",
    });
    // Focusing reads every status, so a referenced draft that was already decided is
    // still on the page, and asks for the largest page so an older draft is loaded.
    // The widened status is written back, so a reload keeps reading it.
    expect(mocks.listQualityAgentDrafts).toHaveBeenCalledWith(AGENT, {
      status: QualitySuggestionStatus.UNSPECIFIED,
      targetGuid: "",
      pageSize: 200,
      pageToken: "",
      signal: expect.any(AbortSignal),
    });
    const drawer = wrapper.findComponent(SuggestionDetailDrawer);
    expect(drawer.props("open")).toBe(true);
    expect(drawer.props("suggestion")?.name).toBe(
      "workspaces/ws/qualitySuggestions/draft-3"
    );
    // The pager can show the focused page size, and the deep link is one-shot.
    expect(wrapper.findComponent(TablePager).props("pageSizes")).toContain(200);
    expect(wrapper.findComponent(TablePager).props("pageSize")).toBe(200);
    expect(router.currentRoute.value.query.draft).toBeUndefined();
    expect(router.currentRoute.value.query.status).toBe("0");
    wrapper.unmount();
  });

  it("opens a decided draft a reference named", async () => {
    mocks.listQualityAgentDrafts.mockResolvedValue({
      items: [
        draft(
          "workspaces/ws/qualitySuggestions/draft-3",
          "Customers need rows",
          CUSTOMERS,
          QualitySuggestionStatus.REJECTED
        ),
      ],
      nextPageToken: "",
    });
    const { wrapper } = await mountPage({
      draft: "workspaces/ws/qualitySuggestions/draft-3",
    });
    const drawer = wrapper.findComponent(SuggestionDetailDrawer);
    expect(drawer.props("open")).toBe(true);
    expect(drawer.props("suggestion")?.status).toBe(
      QualitySuggestionStatus.REJECTED
    );
    wrapper.unmount();
  });

  it("honours an explicit status in the same link", async () => {
    const { wrapper, router } = await mountPage({
      draft: "workspaces/ws/qualitySuggestions/draft-3",
      status: String(QualitySuggestionStatus.REJECTED),
    });
    // The reader's filter wins over the focus widening: the queue queries the
    // explicit status, keeps it in the URL, and opens the draft only when it is in
    // that filtered page.
    expect(mocks.listQualityAgentDrafts).toHaveBeenCalledWith(AGENT, {
      status: QualitySuggestionStatus.REJECTED,
      targetGuid: "",
      pageSize: 200,
      pageToken: "",
      signal: expect.any(AbortSignal),
    });
    expect(router.currentRoute.value.query.status).toBe(
      String(QualitySuggestionStatus.REJECTED)
    );
    expect(wrapper.findComponent(SuggestionDetailDrawer).props("open")).toBe(
      true
    );
    wrapper.unmount();
  });

  it("does not open a draft the explicit status filtered out", async () => {
    mocks.listQualityAgentDrafts.mockResolvedValue({
      items: [
        draft(
          "workspaces/ws/qualitySuggestions/draft-1",
          "Orders should have rows",
          ORDERS,
          QualitySuggestionStatus.REJECTED
        ),
      ],
      nextPageToken: "",
    });
    const { wrapper } = await mountPage({
      draft: "workspaces/ws/qualitySuggestions/draft-3",
      status: String(QualitySuggestionStatus.REJECTED),
    });
    expect(wrapper.findComponent(SuggestionDetailDrawer).props("open")).toBe(
      false
    );
    // The link parameter is kept, so a reload with the right queue can still find it.
    expect(wrapper.text()).toContain("Orders should have rows");
    wrapper.unmount();
  });

  it("renders the queue when the linked draft is not in it", async () => {
    const { wrapper } = await mountPage({
      draft: "workspaces/ws/qualitySuggestions/missing",
    });
    expect(wrapper.findComponent(SuggestionDetailDrawer).props("open")).toBe(
      false
    );
    expect(wrapper.text()).toContain("Orders should have rows");
    wrapper.unmount();
  });

  it("renders decided history without offering approval on it", async () => {
    mocks.listQualityAgentDrafts.mockResolvedValue({
      items: [
        draft(
          "workspaces/ws/qualitySuggestions/draft-2",
          "Orders must stay fresh",
          ORDERS,
          QualitySuggestionStatus.REJECTED
        ),
      ],
      nextPageToken: "",
    });
    const { wrapper } = await mountPage({
      status: String(QualitySuggestionStatus.REJECTED),
    });
    expect(wrapper.text()).toContain("Orders must stay fresh");
    expect(
      wrapper.findAll("button").filter((button) => button.text() === "Approve")
    ).toHaveLength(0);
    wrapper.unmount();
  });

  it("reports an approval that had nothing to approve as information", async () => {
    mocks.adoptQualityAgentPendingSuggestions.mockResolvedValue({
      adopted: 0,
      skipped: 0,
      failed: 0,
      remainingPending: 0,
    });
    const { wrapper } = await mountPage();
    await buttonByText(wrapper, "Approve all pending drafts")?.trigger("click");
    await flushPromises();
    expect(notify.info).toHaveBeenCalledWith(
      "Nothing left to approve; the queue is already empty."
    );
    expect(notify.success).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("re-reads the queue when the status filter changes", async () => {
    const { wrapper } = await mountPage();
    await wrapper
      .findComponent(Select)
      .vm.$emit("update:modelValue", String(QualitySuggestionStatus.REJECTED));
    await flushPromises();
    expect(mocks.listQualityAgentDrafts).toHaveBeenLastCalledWith(
      AGENT,
      expect.objectContaining({ status: QualitySuggestionStatus.REJECTED })
    );
    wrapper.unmount();
  });

  it("narrows to one target from a link and widens when the chip is removed", async () => {
    const { wrapper, router } = await mountPage({ target: ORDERS });
    expect(mocks.listQualityAgentDrafts).toHaveBeenCalledWith(
      AGENT,
      expect.objectContaining({ targetGuid: ORDERS })
    );
    expect(wrapper.text()).toContain("Target: inst1 · db1 · public · orders");

    const chip = wrapper
      .findAll("button")
      .find((button) => button.text().includes("Target:"));
    await chip?.trigger("click");
    await flushPromises();
    expect(mocks.listQualityAgentDrafts).toHaveBeenLastCalledWith(
      AGENT,
      expect.objectContaining({ targetGuid: "" })
    );
    expect(router.currentRoute.value.query.target).toBeUndefined();
    wrapper.unmount();
  });

  it("approves all pending drafts, or one target's drafts", async () => {
    const { wrapper } = await mountPage();

    await buttonByText(wrapper, "Approve all pending drafts")?.trigger("click");
    await flushPromises();
    expect(mocks.adoptQualityAgentPendingSuggestions).toHaveBeenCalledWith(
      AGENT,
      ""
    );

    const targetButtons = wrapper
      .findAll("button")
      .filter((button) => button.text().includes("Approve target"));
    expect(targetButtons.length).toBe(2);
    await targetButtons[0]?.trigger("click");
    await flushPromises();
    expect(mocks.adoptQualityAgentPendingSuggestions).toHaveBeenLastCalledWith(
      AGENT,
      ORDERS
    );
    wrapper.unmount();
  });

  it("approves exactly the draft of one row", async () => {
    const { wrapper } = await mountPage();
    const rowApprovals = wrapper
      .findAll("button")
      .filter((button) => button.text() === "Approve");
    expect(rowApprovals).toHaveLength(2);
    await rowApprovals[0]?.trigger("click");
    await flushPromises();
    expect(mocks.adoptQualityAgentPendingSuggestions).toHaveBeenCalledWith(
      AGENT,
      "",
      ["workspaces/ws/qualitySuggestions/draft-1"]
    );
    wrapper.unmount();
  });

  it("names the next step when no draft waits", async () => {
    mocks.listQualityAgentDrafts.mockResolvedValue({
      items: [],
      nextPageToken: "",
    });
    const { wrapper } = await mountPage();
    expect(wrapper.text()).toContain("No draft waiting");
    const showAll = buttonByText(wrapper, "Show all statuses");
    expect(showAll).toBeDefined();
    await showAll?.trigger("click");
    await flushPromises();
    expect(mocks.listQualityAgentDrafts).toHaveBeenLastCalledWith(
      AGENT,
      expect.objectContaining({
        status: QualitySuggestionStatus.UNSPECIFIED,
        targetGuid: "",
      })
    );
    wrapper.unmount();
  });

  it("carries the target and status filters together", async () => {
    await mountPage({
      target: ORDERS,
      status: String(QualitySuggestionStatus.REJECTED),
    });
    expect(mocks.listQualityAgentDrafts).toHaveBeenCalledWith(
      AGENT,
      expect.objectContaining({
        status: QualitySuggestionStatus.REJECTED,
        targetGuid: ORDERS,
      })
    );
  });

  it("offers the target action only where a pending draft remains", async () => {
    mocks.listQualityAgentDrafts.mockResolvedValue({
      items: [
        draft(
          "workspaces/ws/qualitySuggestions/draft-1",
          "Orders should have rows",
          ORDERS
        ),
        draft(
          "workspaces/ws/qualitySuggestions/draft-2",
          "Customers were rejected",
          CUSTOMERS,
          QualitySuggestionStatus.REJECTED
        ),
      ],
      nextPageToken: "",
    });
    const { wrapper } = await mountPage();
    expect(
      wrapper
        .findAll("button")
        .filter((button) => button.text().includes("Approve target"))
    ).toHaveLength(1);
    wrapper.unmount();
  });

  it("does not offer approval to a member who is neither owner nor administrator", async () => {
    const { wrapper } = await mountPage();
    useAuthStore().user = create(UserSchema, {
      name: "users/someone-else",
      permissions: ["metaxisdata.dataQuality.agents.get"],
    });
    await flushPromises();
    expect(buttonByText(wrapper, "Approve all pending drafts")).toBeUndefined();
    expect(
      wrapper
        .findAll("button")
        .filter((button) => button.text().includes("Approve target"))
    ).toHaveLength(0);
    expect(
      wrapper.findAll("button").filter((button) => button.text() === "Approve")
    ).toHaveLength(0);
    wrapper.unmount();
  });
});
