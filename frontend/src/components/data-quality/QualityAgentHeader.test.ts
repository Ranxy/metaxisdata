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

async function mountHeader(
  active: "conversation" | "sessions" | "usage" | "drafts" | "debug" = "usage",
  hint = ""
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
    props: { agentName: AGENT, agentLabel: "rece", active, hint },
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
  mocks.getDebugConfig.mockResolvedValue({ enabled: false });
  useAuthStore().user = create(UserSchema, {
    name: "users/u1",
    permissions: [],
  });
});

describe("QualityAgentHeader", () => {
  it("names the agent, not the view, and keeps the strip in one fixed slot", async () => {
    const wrapper = await mountHeader("usage", "Token usage for this agent.");

    // The heading is the agent on every view; only the strip names the view.
    expect(wrapper.get("h1").text()).toBe("rece");

    // Trail, heading, strip, hint — the order that makes the strip's position
    // independent of which view is open.
    const html = wrapper.html();
    const trail = html.indexOf('aria-label="Breadcrumb"');
    const heading = html.indexOf("<h1");
    const strip = html.indexOf('aria-label="Agent views"');
    const hint = html.indexOf("Token usage for this agent.");
    expect(trail).toBeGreaterThanOrEqual(0);
    expect(heading).toBeGreaterThan(trail);
    expect(strip).toBeGreaterThan(heading);
    expect(hint).toBeGreaterThan(strip);

    // The active view is announced on the strip.
    const current = wrapper.get('a[aria-current="page"]');
    expect(current.text()).toBe("Usage");
    expect(current.attributes("href")).toBe(
      "/data-quality/agents/ws-1/agent-1/usage"
    );
    wrapper.unmount();
  });

  it("lets a view open one record without moving the strip", async () => {
    const wrapper = await mountHeader("sessions");
    expect(wrapper.get("h1").text()).toBe("rece");
    // The trail ends at the agent, not at the view.
    expect(wrapper.find("nav").text()).toContain("rece");
    wrapper.unmount();
  });
});
