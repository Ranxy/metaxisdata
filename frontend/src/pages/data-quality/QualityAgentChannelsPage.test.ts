import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { createMemoryHistory, createRouter } from "vue-router";
import { Select, SelectTrigger } from "@/components/ui/select";
import { i18n } from "@/locales";
import {
  QualityAgentChannelSchema,
  QualityAgentChannelStatus,
  QualityAgentLinkCodeSchema,
} from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  QualityAgentSchema,
  QualityAgentState,
  QualityAgentViewerPermissionsSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import QualityAgentChannelsPage from "./QualityAgentChannelsPage.vue";

Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
enableAutoUnmount(afterEach);

const mocks = vi.hoisted(() => ({
  createQualityAgentLinkCode: vi.fn(),
  listQualityAgentChannels: vi.fn(),
  unlinkQualityAgentIdentity: vi.fn(),
  getQualityAgent: vi.fn(),
  transferQualityAgentOwnership: vi.fn(),
  listAllUsers: vi.fn(),
}));

vi.mock("@/api/agent-channel", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/agent-channel")>()),
  createQualityAgentLinkCode: mocks.createQualityAgentLinkCode,
  listQualityAgentChannels: mocks.listQualityAgentChannels,
  unlinkQualityAgentIdentity: mocks.unlinkQualityAgentIdentity,
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
  transferQualityAgentOwnership: mocks.transferQualityAgentOwnership,
}));

vi.mock("@/api/user", () => ({ listAllUsers: mocks.listAllUsers }));
vi.mock("@/lib/notify", () => ({
  notify: { success: vi.fn(), error: vi.fn(), warning: vi.fn() },
}));

const Dummy = { template: "<div />" };
const AGENT = "workspaces/ws/qualityAgents/agent-1";

function agentFixture(options: { transfer?: boolean; admin?: boolean } = {}) {
  return create(QualityAgentSchema, {
    name: AGENT,
    displayName: "Orders agent",
    owner: "users/u-owner",
    ownerDisplayName: "Owner Person",
    state: QualityAgentState.ACTIVE,
    viewerPermissions: create(QualityAgentViewerPermissionsSchema, {
      canSendOwnerDm: true,
      canReadConversation: true,
      canManageChannels: options.admin ?? false,
      canManageAgent: options.admin ?? false,
      canTransferOwnership: options.transfer ?? true,
    }),
  });
}

function channelFixture(linked = false) {
  return create(QualityAgentChannelSchema, {
    name: "workspaces/ws/qualityAgentChannels/ch-1",
    displayName: "Feishu app",
    appId: "cli_1",
    botName: "Orders bot",
    botOpenId: "ou_bot",
    status: QualityAgentChannelStatus.ENABLED,
    agent: AGENT,
    callerLinked: linked,
    callerDisplayName: linked ? "Owner Person" : "",
  });
}

function mountOptions() {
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
        path: "/data-quality/agents/:workspace/:agentId/debug",
        name: "QualityAgentDebug",
        component: Dummy,
      },
    ],
  });
  return router;
}

async function mountPage(
  options: {
    transfer?: boolean;
    admin?: boolean;
    channel?: boolean;
    linked?: boolean;
  } = {}
) {
  const router = mountOptions();
  await router.push("/data-quality/agents/ws/agent-1/channels");
  await router.isReady();
  mocks.getQualityAgent.mockResolvedValue(agentFixture(options));
  mocks.listQualityAgentChannels.mockResolvedValue(
    options.channel === false ? [] : [channelFixture(options.linked)]
  );
  mocks.listAllUsers.mockResolvedValue([
    create(UserSchema, {
      name: "users/u-owner",
      title: "Owner Person",
      email: "owner@example.com",
    }),
    create(UserSchema, {
      name: "users/u-new",
      title: "New Owner",
      email: "new@example.com",
    }),
  ]);
  const wrapper = mount(QualityAgentChannelsPage, {
    global: { plugins: [router, i18n, createPinia()] },
  });
  await flushPromises();
  return { wrapper, router };
}

function chooseTransferOwner(wrapper: ReturnType<typeof mount>, value: string) {
  const select = wrapper
    .findAllComponents(Select)
    .find((candidate) =>
      candidate
        .findAllComponents(SelectTrigger)
        .some((trigger) => trigger.attributes("id") === "qa-transfer-owner")
    );
  select?.vm.$emit("update:modelValue", value);
}

function buttonByText(text: string): HTMLButtonElement | undefined {
  return [...document.querySelectorAll<HTMLButtonElement>("button")].find(
    (button) => button.textContent?.trim() === text
  );
}

function dialogButtonByText(text: string): HTMLButtonElement | undefined {
  return [
    ...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button'),
  ].find((button) => button.textContent?.trim() === text);
}

beforeEach(() => {
  setActivePinia(createPinia());
  i18n.global.locale.value = "en-US";
  for (const mock of Object.values(mocks)) {
    mock.mockReset();
  }
});

describe("QualityAgentChannelsPage", () => {
  it("shows the unbound state instead of a connection control", async () => {
    const { wrapper } = await mountPage({ channel: false });
    expect(wrapper.text()).toContain(
      "No Feishu app is bound to this agent yet."
    );
    expect(
      wrapper
        .findAll("button")
        .some((button) => button.text().includes("Connect Feishu"))
    ).toBe(false);
  });

  it("links a Feishu account with a one-time code and unlinks it", async () => {
    const { wrapper } = await mountPage({ linked: false });
    const connect = wrapper
      .findAll("button")
      .find((button) => button.text().includes("Connect Feishu"));
    expect(connect).toBeDefined();
    await connect?.trigger("click");
    await flushPromises();
    mocks.createQualityAgentLinkCode.mockResolvedValue(
      create(QualityAgentLinkCodeSchema, {
        channel: "workspaces/ws/qualityAgentChannels/ch-1",
        code: "ABCD2345",
        linkCommand: "link ABCD2345",
        expiresAt: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
      })
    );
    buttonByText("Generate link code")?.click();
    await flushPromises();
    expect(mocks.createQualityAgentLinkCode).toHaveBeenCalledWith(
      "workspaces/ws/qualityAgentChannels/ch-1"
    );
    expect(document.body.textContent).toContain("link ABCD2345");

    mocks.listQualityAgentChannels.mockResolvedValue([channelFixture(true)]);
    buttonByText("Check link status")?.click();
    await flushPromises();
    expect(wrapper.text()).toContain("Linked");
    mocks.unlinkQualityAgentIdentity.mockResolvedValue(undefined);
    mocks.listQualityAgentChannels.mockResolvedValue([channelFixture(false)]);
    const unlink = wrapper
      .findAll("button")
      .find((button) => button.text() === "Unlink");
    await unlink?.trigger("click");
    await flushPromises();
    dialogButtonByText("Unlink")?.click();
    await flushPromises();
    expect(mocks.unlinkQualityAgentIdentity).toHaveBeenCalledWith(
      "workspaces/ws/qualityAgentChannels/ch-1"
    );
  });

  it("transfers ownership and leaves the page when the caller is not an administrator", async () => {
    const { wrapper, router } = await mountPage({ transfer: true });
    chooseTransferOwner(wrapper, "users/u-new");
    await nextTick();
    const transfer = wrapper
      .findAll("button")
      .find((button) => button.text().includes("Transfer ownership"));
    await transfer?.trigger("click");
    await flushPromises();
    mocks.transferQualityAgentOwnership.mockResolvedValue(agentFixture());
    buttonByText("Transfer")?.click();
    await flushPromises();
    expect(mocks.transferQualityAgentOwnership).toHaveBeenCalledWith(
      AGENT,
      "users/u-new"
    );
    expect(router.currentRoute.value.name).toBe("QualityAgents");
  });
});
