import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { h } from "vue";
import { createMemoryHistory, createRouter } from "vue-router";

import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import QualityAgentBreadcrumb from "./QualityAgentBreadcrumb.vue";
import QualityAgentHeader from "./QualityAgentHeader.vue";

const mocks = vi.hoisted(() => ({ getDebugConfig: vi.fn() }));

vi.mock("@/api/setting", () => ({ getDebugConfig: mocks.getDebugConfig }));

const Dummy = { template: "<div />" };
/** What the header's callers may fill in; one of them passes its own trail. */
type HeaderSlots = NonNullable<Parameters<typeof mount>[1]>["slots"];
const AGENT = "workspaces/ws-1/qualityAgents/agent-1";
let pinia = createPinia();

/**
 * The header's contract is about position, not copy: the trail, the heading and
 * the view strip share one row, so the strip cannot move when a view is
 * swapped, and only a view's own explanation may take a line below it. The
 * assertions below compare DOM position rather than matching localized strings.
 */
async function mountHeader(
  active:
    | "conversation"
    | "conversations"
    | "channels"
    | "sessions"
    | "usage"
    | "drafts"
    | "approvals"
    | "debug" = "usage",
  props: { hint?: string; title?: string } = {},
  slots: HeaderSlots = {}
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
  const wrapper = mount(QualityAgentHeader, {
    props: { agentName: AGENT, agentLabel: "rece", active, ...props },
    slots,
    global: { plugins: [router, i18n, pinia] },
  });
  await flushPromises();
  return wrapper;
}

/** True when `later` is rendered after `earlier` in document order. */
function follows(later: Element, earlier: Element): boolean {
  return (
    (earlier.compareDocumentPosition(later) &
      Node.DOCUMENT_POSITION_FOLLOWING) !==
    0
  );
}

beforeEach(() => {
  pinia = createPinia();
  setActivePinia(pinia);
  i18n.global.locale.value = "en-US";
  mocks.getDebugConfig.mockReset();
  mocks.getDebugConfig.mockResolvedValue({ enabled: false });
  useAuthStore().user = create(UserSchema, {
    name: "users/u1",
    permissions: [],
  });
});

describe("QualityAgentHeader", () => {
  it("announces the Action approvals view on the strip", async () => {
    const wrapper = await mountHeader("approvals");
    expect(wrapper.get("h1").get(".sr-only").text()).toContain(
      "Action approvals"
    );
    expect(wrapper.get('a[aria-current="page"]').attributes("href")).toBe(
      "/data-quality/agents/ws-1/agent-1/approvals"
    );
    wrapper.unmount();
  });

  it("keeps the trail, the agent heading and the view strip on one row", async () => {
    const wrapper = await mountHeader("usage", { hint: "Token usage." });

    // The heading reads as the agent, with the view announced after it so the
    // page outline still says which view this is.
    const heading = wrapper.get("h1");
    expect(heading.text()).toContain("rece");
    expect(heading.get(".sr-only").text()).toContain("Usage");

    const [trail, strip] = wrapper.findAll("nav").map((nav) => nav.element);
    expect(trail).toBeDefined();
    expect(strip).toBeDefined();

    // One row, not the trail row plus the title row plus the strip row it used
    // to take: a layout that gives the trail or the strip its own line fails
    // every assertion below.
    const row = wrapper.get("header > div").element;
    expect(row.contains(trail as Element)).toBe(true);
    expect(row.contains(strip as Element)).toBe(true);
    expect(follows(heading.element, trail as Element)).toBe(true);
    expect(follows(strip as Element, heading.element)).toBe(true);

    // The view's explanation is a sentence under the row, not a third row of
    // chrome above the content.
    const hint = wrapper.get("header > p");
    expect(follows(hint.element, row)).toBe(true);

    // The active view is announced on the strip, not in the heading.
    const current = wrapper.get('a[aria-current="page"]');
    expect(current.attributes("href")).toBe(
      "/data-quality/agents/ws-1/agent-1/usage"
    );
    wrapper.unmount();
  });

  it("names only the levels above the heading, so the agent is not said twice", async () => {
    const wrapper = await mountHeader("usage");
    const trail = wrapper.findAll("nav")[0];
    expect(trail?.text()).toBe("Quality agents");
    expect(trail?.text()).not.toContain("rece");
    wrapper.unmount();
  });

  it("heads a page that opens one record with the record, under the agent's trail", async () => {
    const wrapper = await mountHeader(
      "sessions",
      { hint: "public.stock_alert · read only", title: "stock-alert" },
      {
        breadcrumb: h(QualityAgentBreadcrumb, {
          agentName: AGENT,
          agentLabel: "rece",
          variant: "session",
        }),
      }
    );

    // `title` is the override for that page; without it the agent stays the
    // heading, which is what keeps the strip under an agent-level identity.
    expect(wrapper.get("h1").text()).toContain("stock-alert");
    expect(wrapper.get("header > p").text()).toContain("public.stock_alert");

    // The trail now ends at the team the record belongs to: the record itself
    // is the heading, so repeating it as a crumb would say it twice.
    const trail = wrapper.findAll("nav")[0];
    expect(trail?.text()).toContain("rece");
    expect(trail?.text()).toContain("Team");
    expect(trail?.text()).not.toContain("stock-alert");
    wrapper.unmount();

    const fallback = await mountHeader("sessions");
    expect(fallback.get("h1").text()).toContain("rece");
    expect(fallback.get("h1").get(".sr-only").text()).toContain("Team");
    fallback.unmount();
  });
});
