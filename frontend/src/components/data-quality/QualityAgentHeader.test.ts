import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";

import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import QualityAgentHeader from "./QualityAgentHeader.vue";

const mocks = vi.hoisted(() => ({ getDebugConfig: vi.fn() }));

vi.mock("@/api/setting", () => ({ getDebugConfig: mocks.getDebugConfig }));

const Dummy = { template: "<div />" };
const AGENT = "workspaces/ws-1/qualityAgents/agent-1";
let pinia = createPinia();

/**
 * The header's contract is about position, not copy: the trail, the heading and
 * the view strip always render in that order, so the strip cannot move when a
 * view is swapped. The assertions below therefore compare DOM order rather than
 * matching localized strings.
 */
async function mountHeader(
  active: "conversation" | "sessions" | "usage" | "drafts" | "debug" = "usage",
  props: { hint?: string; title?: string } = {}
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
  it("renders the trail, the agent heading and the view strip in one fixed order", async () => {
    const wrapper = await mountHeader("usage", { hint: "Token usage." });

    // The heading reads as the agent, with the view announced after it so the
    // page outline still says which view this is.
    const headingText = wrapper.get("h1");
    expect(headingText.text()).toContain("rece");
    expect(headingText.get(".sr-only").text()).toContain("Usage");

    const [trail, strip] = wrapper.findAll("nav").map((nav) => nav.element);
    const heading = wrapper.get("h1").element;
    const hint = wrapper.get("p").element;
    expect(trail).toBeDefined();
    expect(strip).toBeDefined();
    expect(follows(heading, trail as Element)).toBe(true);
    expect(follows(strip as Element, heading)).toBe(true);
    expect(follows(hint, strip as Element)).toBe(true);

    // The active view is announced on the strip, not in the heading.
    const current = wrapper.get('a[aria-current="page"]');
    expect(current.attributes("href")).toBe(
      "/data-quality/agents/ws-1/agent-1/usage"
    );
    wrapper.unmount();
  });

  it("keeps the agent as the heading while a view opens one record", async () => {
    const wrapper = await mountHeader("sessions", {
      hint: "stock-alert · public.stock_alert",
      title: "stock-alert",
    });

    // `title` is the override for that page; without it the agent stays the
    // heading, which is what keeps the strip under an agent-level identity.
    expect(wrapper.get("h1").text()).toContain("stock-alert");
    expect(wrapper.get("p").text()).toContain("stock-alert");
    wrapper.unmount();

    const fallback = await mountHeader("sessions");
    expect(fallback.get("h1").text()).toContain("rece");
    expect(fallback.get("h1").get(".sr-only").text()).toContain("Team");
    fallback.unmount();
  });
});
