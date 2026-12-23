import { create } from "@bufbuild/protobuf";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  QualityAgentChannelSchema,
  QualityAgentChannelStatus,
} from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  QualityAgentSchema,
  QualityAgentState,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  DataQualitySettingSchema,
  WorkspaceProfileSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import AgentChannelsSettingsPage from "./AgentChannelsSettingsPage.vue";

Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
enableAutoUnmount(afterEach);

const mocks = vi.hoisted(() => ({
  bindQualityAgentChannel: vi.fn(),
  createQualityAgentChannel: vi.fn(),
  deleteQualityAgentChannel: vi.fn(),
  listQualityAgentChannels: vi.fn(),
  testQualityAgentChannel: vi.fn(),
  unbindQualityAgentChannel: vi.fn(),
  updateQualityAgentChannel: vi.fn(),
  listQualityAgents: vi.fn(),
  getWorkspaceProfileSetting: vi.fn(),
  updateDataQualitySetting: vi.fn(),
}));

vi.mock("@/api/agent-channel", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/agent-channel")>()),
  bindQualityAgentChannel: mocks.bindQualityAgentChannel,
  createQualityAgentChannel: mocks.createQualityAgentChannel,
  deleteQualityAgentChannel: mocks.deleteQualityAgentChannel,
  listQualityAgentChannels: mocks.listQualityAgentChannels,
  testQualityAgentChannel: mocks.testQualityAgentChannel,
  unbindQualityAgentChannel: mocks.unbindQualityAgentChannel,
  updateQualityAgentChannel: mocks.updateQualityAgentChannel,
}));
vi.mock("@/api/data-quality", () => ({
  listQualityAgents: mocks.listQualityAgents,
}));
vi.mock("@/api/setting", () => ({
  getWorkspaceProfileSetting: mocks.getWorkspaceProfileSetting,
  updateDataQualitySetting: mocks.updateDataQualitySetting,
}));
vi.mock("@/lib/notify", () => ({
  notify: { success: vi.fn(), error: vi.fn() },
}));

function channelFixture() {
  return create(QualityAgentChannelSchema, {
    name: "workspaces/ws/qualityAgentChannels/ch-1",
    displayName: "Feishu app",
    appId: "cli_1",
    botName: "Orders bot",
    botOpenId: "ou_bot",
    status: QualityAgentChannelStatus.ENABLED,
    agent: "workspaces/ws/qualityAgents/agent-1",
  });
}

function agentFixture() {
  return create(QualityAgentSchema, {
    name: "workspaces/ws/qualityAgents/agent-1",
    displayName: "Orders agent",
    state: QualityAgentState.ACTIVE,
  });
}

function setInput(selector: string, value: string) {
  const element = document.querySelector(selector) as HTMLInputElement;
  Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    "value"
  )?.set?.call(element, value);
  element.dispatchEvent(new Event("input", { bubbles: true }));
}

function dialogButtonByText(text: string): HTMLButtonElement | undefined {
  return [
    ...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button'),
  ].find((button) => button.textContent?.trim() === text);
}

beforeEach(() => {
  const pinia = createPinia();
  setActivePinia(pinia);
  i18n.global.locale.value = "en-US";
  useAuthStore().user = create(UserSchema, {
    name: "users/u-admin",
    permissions: ["metaxisdata.dataQuality.agents.manage"],
  });
  for (const mock of Object.values(mocks)) {
    mock.mockReset();
  }
  mocks.getWorkspaceProfileSetting.mockResolvedValue(
    create(WorkspaceProfileSettingSchema, {
      dataQuality: create(DataQualitySettingSchema, {
        qualityAgentImEnabled: false,
        imGuestReadOnly: false,
        feishuGuestReadOnly: false,
      }),
    })
  );
  mocks.updateDataQualitySetting.mockImplementation(async (setting) =>
    create(WorkspaceProfileSettingSchema, { dataQuality: setting })
  );
  mocks.listQualityAgentChannels.mockResolvedValue([channelFixture()]);
  mocks.listQualityAgents.mockResolvedValue([agentFixture()]);
});

async function mountPage() {
  const wrapper = mount(AgentChannelsSettingsPage, {
    global: { plugins: [i18n] },
  });
  await flushPromises();
  return wrapper;
}

describe("AgentChannelsSettingsPage", () => {
  it("saves the workspace IM switch", async () => {
    const wrapper = await mountPage();
    (wrapper.get("#agent-im-enabled").element as HTMLElement).click();
    await flushPromises();
    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    const updated = mocks.updateDataQualitySetting.mock.calls[0]?.[0];
    expect(updated.qualityAgentImEnabled).toBe(true);
  });

  it("creates a channel and tests its credentials", async () => {
    const wrapper = await mountPage();
    const createButton = wrapper
      .findAll("button")
      .find((button) => button.text().includes("New channel"));
    await createButton?.trigger("click");
    await flushPromises();
    setInput("#channel-display-name", "Orders app");
    setInput("#channel-app-id", "cli_orders");
    setInput("#channel-app-secret", "secret");
    await nextTick();
    mocks.createQualityAgentChannel.mockResolvedValue(channelFixture());
    dialogButtonByText("Save")?.click();
    await flushPromises();
    expect(mocks.createQualityAgentChannel).toHaveBeenCalledWith({
      displayName: "Orders app",
      appId: "cli_orders",
      appSecret: "secret",
    });

    mocks.testQualityAgentChannel.mockResolvedValue(channelFixture());
    const testButton = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Test");
    await testButton?.trigger("click");
    await flushPromises();
    expect(mocks.testQualityAgentChannel).toHaveBeenCalledWith(
      "workspaces/ws/qualityAgentChannels/ch-1"
    );
  });

  it("enables a tested channel", async () => {
    mocks.listQualityAgentChannels.mockResolvedValue([
      create(QualityAgentChannelSchema, {
        ...channelFixture(),
        status: QualityAgentChannelStatus.DISABLED,
        botOpenId: "ou_bot",
      }),
    ]);
    mocks.updateQualityAgentChannel.mockResolvedValue(channelFixture());
    const wrapper = await mountPage();
    const enable = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Enable");
    await enable?.trigger("click");
    await flushPromises();
    expect(mocks.updateQualityAgentChannel).toHaveBeenCalledTimes(1);
    expect(mocks.updateQualityAgentChannel.mock.calls[0]?.[0].paths).toEqual([
      "status",
    ]);
  });

  it("shows the server defaults and saves the retention days", async () => {
    const wrapper = await mountPage();
    expect(wrapper.text()).toContain("0 uses the server default (90 days).");
    expect(wrapper.text()).toContain("0 uses the server default (30 days).");

    await wrapper.get("#agent-room-retention").setValue("120");
    await wrapper.get("#agent-event-retention").setValue("45");
    await wrapper.get("#agent-outbound-retention").setValue("60");
    const save = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Save retention");
    await save?.trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    const updated = mocks.updateDataQualitySetting.mock.calls[0]?.[0];
    expect(updated.qualityAgentRoomRetentionDays).toBe(120);
    expect(updated.qualityAgentEventRetentionDays).toBe(45);
    expect(updated.qualityAgentOutboundRetentionDays).toBe(60);
    expect(updated.qualityAgentImEnabled).toBe(false);
  });

  it("refuses a retention value outside the accepted range", async () => {
    const wrapper = await mountPage();
    await wrapper.get("#agent-room-retention").setValue("5000");
    const save = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Save retention");
    await save?.trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain(
      "Enter a whole number of days between 0 and 3650."
    );
  });
});
