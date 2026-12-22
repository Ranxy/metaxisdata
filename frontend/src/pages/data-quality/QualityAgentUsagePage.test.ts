import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  type QualityAgent,
  QualityAgentSchema,
  QualityAgentSessionRole,
  QualityAgentSessionState,
  QualityAgentState,
  type QualityAgentUsage,
  type QualityAgentUsageDay,
  QualityAgentUsageDaySchema,
  QualityAgentUsageLiveSchema,
  QualityAgentUsageSchema,
  type QualityAgentUsageSession,
  QualityAgentUsageSessionSchema,
  QualityAgentUsageTotalsSchema,
  QualityAgentWorkspaceTokenBudgetSchema,
  QualityTargetPathSchema,
  QualityTargetSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import QualityAgentUsagePage from "./QualityAgentUsagePage.vue";

const mocks = vi.hoisted(() => ({
  getQualityAgent: vi.fn(),
  getQualityAgentUsage: vi.fn(),
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
  getQualityAgentUsage: mocks.getQualityAgentUsage,
}));

const settingMocks = vi.hoisted(() => ({ getDebugConfig: vi.fn() }));

vi.mock("@/api/setting", () => ({
  getDebugConfig: settingMocks.getDebugConfig,
}));

const Dummy = { template: "<div />" };
let pinia = createPinia();
const UsageChartStub = {
  name: "QualityAgentUsageChart",
  props: ["days", "todayLabel", "ariaLabel", "describedBy", "locale"],
  template: '<div data-testid="usage-chart" />',
};

const AGENT = "workspaces/ws/qualityAgents/agent-1";
const TODAY = "2026-11-29";
const YESTERDAY = "2026-11-28";

function agentFixture(state = QualityAgentState.ACTIVE): QualityAgent {
  return create(QualityAgentSchema, {
    name: AGENT,
    displayName: "Quality agent",
    state,
  });
}

function dayFixture(
  date: string,
  totalTokens: bigint,
  leadTokens: bigint,
  subagentTokens: bigint,
  wakes: number,
  activeSessions: number
): QualityAgentUsageDay {
  return create(QualityAgentUsageDaySchema, {
    date,
    totalTokens,
    leadTokens,
    subagentTokens,
    wakes,
    activeSessions,
  });
}

function sessionFixture(): QualityAgentUsageSession {
  return create(QualityAgentUsageSessionSchema, {
    session: "workspaces/ws/qualityAgentSessions/session-1",
    target: create(QualityTargetSchema, {
      metaGuid: "inst-1;shop;public;orders",
      metaType: MetaType.TABLE,
      path: create(QualityTargetPathSchema, {
        instance: "inst-1",
        database: "shop",
        schema: "public",
        object: "orders",
      }),
    }),
    role: QualityAgentSessionRole.SUBAGENT,
    subagentName: "orders-watch",
    state: QualityAgentSessionState.ENABLED,
    running: true,
    lastActivityTime: timestampFromDate(new Date("2026-11-07T10:00:00Z")),
    todayTokens: 2000n,
    todayWakes: 5,
  });
}

function leadSessionFixture(): QualityAgentUsageSession {
  return create(QualityAgentUsageSessionSchema, {
    session: "workspaces/ws/qualityAgentSessions/lead-1",
    role: QualityAgentSessionRole.LEAD,
    state: QualityAgentSessionState.ENABLED,
    todayTokens: 1000n,
    todayWakes: 2,
  });
}

interface UsageOptions {
  leadTokens?: bigint;
  subagentTokens?: bigint;
  wakes?: number;
  activeSessions?: number;
  daily?: QualityAgentUsageDay[];
  sessions?: QualityAgentUsageSession[];
  sessionsTruncated?: boolean;
  budgetLimit?: bigint;
  budgetUsed?: bigint;
  omitBudget?: boolean;
}

function usageFixture(options: UsageOptions = {}): QualityAgentUsage {
  const leadTokens = options.leadTokens ?? 1000n;
  const subagentTokens = options.subagentTokens ?? 2000n;
  const totalTokens = leadTokens + subagentTokens;
  const wakes = options.wakes ?? 7;
  const activeSessions = options.activeSessions ?? 2;
  return create(QualityAgentUsageSchema, {
    timeZone: "Asia/Shanghai",
    days: 30,
    observedAt: timestampFromDate(new Date("2026-11-29T12:00:00Z")),
    today: create(QualityAgentUsageTotalsSchema, {
      totalTokens,
      leadTokens,
      subagentTokens,
      wakes,
      activeSessions,
    }),
    daily: options.daily ?? [
      dayFixture(YESTERDAY, 1500n, 500n, 1000n, 3, 1),
      dayFixture(
        TODAY,
        totalTokens,
        leadTokens,
        subagentTokens,
        wakes,
        activeSessions
      ),
    ],
    live: create(QualityAgentUsageLiveSchema, {
      runningSessions: 3,
      blockedSessions: 1,
      ...(options.omitBudget
        ? {}
        : {
            workspaceTokenBudget: create(
              QualityAgentWorkspaceTokenBudgetSchema,
              {
                limit: options.budgetLimit ?? 1_000_000_000n,
                used: options.budgetUsed ?? 5000n,
                periodStart: timestampFromDate(
                  new Date("2026-10-31T16:00:00Z")
                ),
                resetsAt: timestampFromDate(new Date("2026-11-30T16:00:00Z")),
              }
            ),
          }),
    }),
    sessions: options.sessions ?? [leadSessionFixture(), sessionFixture()],
    sessionsTruncated: options.sessionsTruncated ?? false,
  });
}

function emptyUsageFixture(): QualityAgentUsage {
  return usageFixture({
    leadTokens: 0n,
    subagentTokens: 0n,
    wakes: 0,
    activeSessions: 0,
    daily: [dayFixture(TODAY, 0n, 0n, 0n, 0, 0)],
    sessions: [],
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
  await router.push("/data-quality/agents/ws/agent-1/usage");
  await router.isReady();
  const wrapper = mount(QualityAgentUsagePage, {
    global: {
      plugins: [router, i18n, pinia],
      stubs: { QualityAgentUsageChart: UsageChartStub },
    },
  });
  await flushPromises();
  return wrapper;
}

function findButton(
  wrapper: Awaited<ReturnType<typeof mountPage>>,
  text: string
) {
  const button = wrapper
    .findAll("button")
    .find((entry) => entry.text().includes(text));
  if (button === undefined) {
    throw new Error(`button ${text} not found`);
  }
  return button;
}

describe("QualityAgentUsagePage", () => {
  beforeEach(() => {
    pinia = createPinia();
    setActivePinia(pinia);
    i18n.global.locale.value = "en-US";
    mocks.getQualityAgent.mockReset();
    mocks.getQualityAgentUsage.mockReset();
    mocks.getQualityAgent.mockResolvedValue(agentFixture());
    mocks.getQualityAgentUsage.mockResolvedValue(usageFixture());
    settingMocks.getDebugConfig.mockReset();
    settingMocks.getDebugConfig.mockResolvedValue({ enabled: false });
  });

  it("renders today's cards, the daily table, the chart and the session split", async () => {
    const wrapper = await mountPage();

    expect(mocks.getQualityAgentUsage).toHaveBeenCalledWith(
      AGENT,
      expect.objectContaining({ days: 30 })
    );
    expect(wrapper.text()).toContain("Today's tokens");
    expect(wrapper.text()).toContain("3,000");
    expect(wrapper.text()).toContain("Asia/Shanghai");
    // The description already says the totals are provider-reported; the header
    // meta repeats it no longer.
    expect(wrapper.text()).toContain(
      "Totals are provider-reported, so they are a lower bound rather than a bill."
    );
    expect(wrapper.text()).not.toContain(
      "Provider-reported; a lower bound, not a bill."
    );
    expect(wrapper.text()).toContain("Hover a column for that day's numbers.");
    expect(wrapper.text()).toContain("Daily breakdown");
    expect(wrapper.text()).toContain(YESTERDAY);
    expect(wrapper.text()).toContain("Window total: 4,500 tokens");
    const chart = wrapper.findComponent(UsageChartStub);
    expect(chart.exists()).toBe(true);
    expect(chart.props("describedBy")).toBe("quality-agent-usage-daily");
    expect(chart.props("ariaLabel")).toContain("30");
    expect(chart.props("locale")).toBe("en-US");

    const tables = wrapper.findAll("table");
    const sessionTable = tables[tables.length - 1];
    const sessionRows =
      sessionTable === undefined ? [] : sessionTable.findAll("tbody tr");
    expect(sessionRows).toHaveLength(2);
    expect(sessionRows[0]?.text()).toContain("Lead");
    // The caller cannot see the debug view here, so the lead row is plain text:
    // the link it used to carry pointed at a session the server refuses.
    expect(
      sessionRows[0]?.findAll("a").find((link) => link.text() === "Lead")
    ).toBeUndefined();
    expect(sessionRows[1]?.text()).toContain("orders-watch");
    expect(sessionRows[1]?.text()).toContain("public.orders");
    wrapper.unmount();
  });

  it("lists the daily breakdown newest first", async () => {
    const wrapper = await mountPage();

    const dailyTable = wrapper.findAll("table")[0];
    const rows = dailyTable?.findAll("tbody tr") ?? [];
    expect(rows).toHaveLength(2);
    expect(rows[0]?.text()).toContain(TODAY);
    expect(rows[1]?.text()).toContain(YESTERDAY);
    wrapper.unmount();
  });

  it("links the lead row to the debug view for an administrator in debug mode", async () => {
    useAuthStore().user = create(UserSchema, {
      name: "users/admin",
      permissions: [
        "metaxisdata.settings.get",
        "metaxisdata.dataQuality.agents.manage",
      ],
    });
    settingMocks.getDebugConfig.mockResolvedValue({ enabled: true });
    const wrapper = await mountPage();
    await flushPromises();

    const leadLink = wrapper
      .findAll("a")
      .find((link) => link.text() === "Lead");
    expect(leadLink?.attributes("href")).toBe(
      "/data-quality/agents/ws/agent-1/debug"
    );
    wrapper.unmount();
  });

  it("explains an empty window without drawing empty chart axes", async () => {
    mocks.getQualityAgentUsage.mockResolvedValue(emptyUsageFixture());
    const wrapper = await mountPage();

    // The empty state is scoped to the chart and the tables; the zero cards, the
    // live snapshot and the workspace limit stay readable.
    expect(wrapper.text()).toContain("No token usage yet");
    expect(wrapper.text()).toContain("workspace runtime is on");
    expect(wrapper.text()).toContain("Today's tokens");
    expect(wrapper.text()).toContain("Workspace monthly token limit");
    expect(wrapper.find('[data-testid="usage-chart"]').exists()).toBe(false);
    expect(wrapper.findAll("table")).toHaveLength(0);
    wrapper.unmount();
  });

  it("shows the failure and retries the read", async () => {
    mocks.getQualityAgentUsage
      .mockRejectedValueOnce(new ConnectError("boom", Code.Internal))
      .mockResolvedValue(usageFixture());
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("The server hit an internal error.");
    await findButton(wrapper, "Retry").trigger("click");
    await flushPromises();

    expect(mocks.getQualityAgentUsage).toHaveBeenCalledTimes(2);
    expect(wrapper.text()).toContain("Today's tokens");
    wrapper.unmount();
  });

  it("refetches both reads from the refresh action", async () => {
    const wrapper = await mountPage();
    expect(mocks.getQualityAgent).toHaveBeenCalledTimes(1);
    expect(mocks.getQualityAgentUsage).toHaveBeenCalledTimes(1);

    await findButton(wrapper, "Refresh").trigger("click");
    await flushPromises();

    expect(mocks.getQualityAgent).toHaveBeenCalledTimes(2);
    expect(mocks.getQualityAgentUsage).toHaveBeenCalledTimes(2);
    wrapper.unmount();
  });

  it("refetches with the narrower window when the day selector changes", async () => {
    const wrapper = await mountPage();

    await findButton(wrapper, "7 days").trigger("click");
    await flushPromises();

    expect(mocks.getQualityAgentUsage).toHaveBeenLastCalledWith(
      AGENT,
      expect.objectContaining({ days: 7 })
    );
    wrapper.unmount();
  });

  it("points a truncated session list at the Team page", async () => {
    mocks.getQualityAgentUsage.mockResolvedValue(
      usageFixture({ sessionsTruncated: true })
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      "Only today's 200 most expensive sessions are shown."
    );
    const link = wrapper
      .findAll("a")
      .find((anchor) => anchor.text().includes("See Team for the full roster"));
    expect(link?.attributes("href")).toBe(
      "/data-quality/agents/ws/agent-1/subagents"
    );
    wrapper.unmount();
  });

  it("keeps the agent as the page title and marks the Usage tab current", async () => {
    const wrapper = await mountPage();

    // The view is named by the strip alone: keeping the heading on the agent is
    // what lets the strip sit at the same place on every view.
    expect(wrapper.find("h1").text()).toContain("Quality agent");
    expect(wrapper.find("h1 .sr-only").text()).toContain("Usage");

    const tab = wrapper
      .findAll("a")
      .find((anchor) => anchor.text() === "Usage");
    expect(tab?.attributes("href")).toBe(
      "/data-quality/agents/ws/agent-1/usage"
    );
    expect(tab?.attributes("aria-current")).toBe("page");

    const breadcrumb = wrapper.find("nav").text();
    expect(breadcrumb).toContain("Quality agent");
    expect(breadcrumb).not.toContain("Usage");
    wrapper.unmount();
  });

  it("keeps a paused agent's usage readable with a notice", async () => {
    mocks.getQualityAgent.mockResolvedValue(
      agentFixture(QualityAgentState.PAUSED)
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("This agent is paused");
    expect(wrapper.text()).toContain("3,000");
    // The header carries the agent's phase, not a second lifecycle word: the
    // paused notice below says what the state means.
    expect(wrapper.find("header").text()).not.toContain("Paused");
    wrapper.unmount();
  });

  it("keeps a disabled agent's usage readable with a notice", async () => {
    mocks.getQualityAgent.mockResolvedValue(
      agentFixture(QualityAgentState.DISABLED)
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("This agent is disabled");
    expect(wrapper.text()).toContain("3,000");
    wrapper.unmount();
  });

  it("reports a permission failure with the server's own wording", async () => {
    mocks.getQualityAgentUsage.mockRejectedValue(
      new ConnectError("no access", Code.PermissionDenied)
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("no access");
    wrapper.unmount();
  });

  it("shows the workspace monthly token limit and its reset window", async () => {
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("Workspace monthly token limit");
    expect(wrapper.text()).toContain("5,000 / 1,000,000,000");
    expect(wrapper.text()).toContain(
      i18n.global.t("qualityAgent.usageWorkspaceWindow", {
        start: "11/01/2026, 00:00",
        resets: "12/01/2026, 00:00",
      })
    );
    const progress = wrapper.find('[role="progressbar"]');
    expect(progress.exists()).toBe(true);
    expect(progress.attributes("aria-valuenow")).toBe("5000");
    expect(progress.attributes("aria-valuemax")).toBe("1000000000");
    expect(progress.attributes("aria-valuetext")).toBe("5,000 / 1,000,000,000");
    // The removed hourly ceilings keep no place on the page.
    expect(wrapper.text()).not.toContain("Subagent wakes");
    expect(wrapper.text()).not.toContain("Writes to checks");
    wrapper.unmount();
  });

  it("clamps the progress bar and aria value while showing the real overspend", async () => {
    mocks.getQualityAgentUsage.mockResolvedValue(
      usageFixture({ budgetLimit: 1_000n, budgetUsed: 5_000n })
    );
    const wrapper = await mountPage();

    // The text names what was actually spent against the limit.
    expect(wrapper.text()).toContain("5,000 / 1,000");
    const progress = wrapper.find('[role="progressbar"]');
    expect(progress.attributes("aria-valuenow")).toBe("1000");
    expect(progress.attributes("aria-valuemax")).toBe("1000");
    expect(progress.attributes("aria-valuetext")).toBe("5,000 / 1,000");
    // The bar fills exactly to the limit and turns destructive.
    const bar = progress.find("div");
    expect((bar.element as HTMLElement).style.width).toBe("100%");
    expect(bar.classes()).toContain("bg-destructive");
    wrapper.unmount();
  });

  it("never reports a non-positive workspace limit as spent", async () => {
    for (const limit of [0n, -1n]) {
      mocks.getQualityAgentUsage.mockResolvedValue(
        usageFixture({ budgetLimit: limit, budgetUsed: 500n })
      );
      const wrapper = await mountPage();

      // A limit of zero or below cannot be exhausted and the bar stays empty.
      const progress = wrapper.find('[role="progressbar"]');
      expect(progress.attributes("aria-valuenow")).toBe("0");
      expect(progress.attributes("aria-valuemax")).toBe("0");
      const bar = progress.find("div");
      expect((bar.element as HTMLElement).style.width).toBe("0%");
      expect(bar.classes()).not.toContain("bg-destructive");
      wrapper.unmount();
    }
  });

  it("keeps the section readable when the workspace limit is absent", async () => {
    mocks.getQualityAgentUsage.mockResolvedValue(
      usageFixture({ omitBudget: true })
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      i18n.global.t("qualityAgent.usageWorkspaceBudget")
    );
    expect(wrapper.text()).toContain(
      i18n.global.t("qualityAgent.usageWorkspaceBudgetHint")
    );
    expect(wrapper.find('[role="progressbar"]').exists()).toBe(false);
    wrapper.unmount();
  });

  it("marks the server's last bucket as today, not the browser's date", async () => {
    // The page must trust the echoed sequence; an old last bucket still marks today.
    const stale = usageFixture({
      daily: [dayFixture("2026-11-01", 3000n, 1000n, 2000n, 7, 2)],
    });
    mocks.getQualityAgentUsage.mockResolvedValue(stale);
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("2026-11-01");
    expect(wrapper.text()).toContain("Today");
    wrapper.unmount();
  });

  it("renders int64 token counts without losing precision", async () => {
    const large = 9_007_199_254_740_993n;
    mocks.getQualityAgentUsage.mockResolvedValue(
      usageFixture({
        leadTokens: large,
        subagentTokens: 0n,
        budgetLimit: large,
        budgetUsed: 1n,
      })
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("9,007,199,254,740,993");
    expect(wrapper.text()).toContain("1 / 9,007,199,254,740,993");
    wrapper.unmount();
  });
});
