import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { createMemoryHistory, createRouter } from "vue-router";
import { Select, SelectTrigger } from "@/components/ui/select";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  QualityAgentChannelProvider,
  QualityAgentChannelSchema,
  QualityAgentChannelStatus,
  QualityAgentConversationBindingStatus,
  QualityAgentConversationPolicy,
  QualityAgentConversationStoragePolicy,
  QualityAgentConversationWakePolicy,
  type QualityAgentGroupBinding,
  QualityAgentGroupBindingSchema,
} from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  QualityAgentSchema,
  QualityAgentState,
  QualityAgentViewerPermissionsSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  type ExternalAccount,
  ExternalAccountSchema,
  ExternalAccountStatus,
  ExternalProvider,
} from "@/types/proto-es/v1/external_account_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import QualityAgentChannelsPage from "./QualityAgentChannelsPage.vue";

Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
enableAutoUnmount(afterEach);

const mocks = vi.hoisted(() => ({
  approveQualityAgentGroupBinding: vi.fn(),
  listQualityAgentChannels: vi.fn(),
  listQualityAgentGroupBindings: vi.fn(),
  revokeQualityAgentGroupBinding: vi.fn(),
  suspendQualityAgentGroupBinding: vi.fn(),
  updateQualityAgentGroupBinding: vi.fn(),
  getQualityAgent: vi.fn(),
  transferQualityAgentOwnership: vi.fn(),
  listAllUsers: vi.fn(),
  listExternalAccounts: vi.fn(),
}));

vi.mock("@/api/agent-channel", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/agent-channel")>()),
  approveQualityAgentGroupBinding: mocks.approveQualityAgentGroupBinding,
  listQualityAgentChannels: mocks.listQualityAgentChannels,
  listQualityAgentGroupBindings: mocks.listQualityAgentGroupBindings,
  revokeQualityAgentGroupBinding: mocks.revokeQualityAgentGroupBinding,
  suspendQualityAgentGroupBinding: mocks.suspendQualityAgentGroupBinding,
  updateQualityAgentGroupBinding: mocks.updateQualityAgentGroupBinding,
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
  transferQualityAgentOwnership: mocks.transferQualityAgentOwnership,
}));

vi.mock("@/api/external-account", () => ({
  listExternalAccounts: mocks.listExternalAccounts,
}));
vi.mock("@/api/user", () => ({ listAllUsers: mocks.listAllUsers }));
vi.mock("@/lib/notify", () => ({
  notify: { success: vi.fn(), error: vi.fn(), warning: vi.fn() },
}));

const Dummy = { template: "<div />" };
const AGENT = "workspaces/ws/qualityAgents/agent-1";

function agentFixture(
  options: {
    transfer?: boolean;
    admin?: boolean;
    readConversation?: boolean;
    manageGroups?: boolean;
    approveGroups?: boolean;
  } = {}
) {
  return create(QualityAgentSchema, {
    name: AGENT,
    displayName: "Orders agent",
    owner: "users/u-owner",
    ownerDisplayName: "Owner Person",
    state: QualityAgentState.ACTIVE,
    viewerPermissions: create(QualityAgentViewerPermissionsSchema, {
      canSendOwnerDm: true,
      canReadConversation: options.readConversation ?? true,
      canManageChannels: options.admin ?? false,
      canManageAgent: options.admin ?? false,
      canTransferOwnership: options.transfer ?? true,
      canManageGroupBindings: options.manageGroups ?? false,
      canApproveGroupBindings: options.approveGroups ?? false,
    }),
  });
}

function groupBindingFixture(
  status: QualityAgentConversationBindingStatus,
  options: {
    id?: string;
    chatTitle?: string;
    policy?: QualityAgentConversationPolicy;
    wakePolicy?: QualityAgentConversationWakePolicy;
    storagePolicy?: QualityAgentConversationStoragePolicy;
    allowGuests?: boolean;
  } = {}
): QualityAgentGroupBinding {
  return create(QualityAgentGroupBindingSchema, {
    name: `${AGENT}/groupBindings/${options.id ?? "gb-1"}`,
    agent: AGENT,
    channel: "workspaces/ws/qualityAgentChannels/ch-1",
    channelDisplayName: "Feishu app",
    chatId: "oc_room",
    chatTitle: options.chatTitle ?? "Orders room",
    status,
    policy: options.policy ?? QualityAgentConversationPolicy.READ_ONLY,
    wakePolicy: options.wakePolicy ?? QualityAgentConversationWakePolicy.ALL,
    storagePolicy:
      options.storagePolicy ?? QualityAgentConversationStoragePolicy.FULL_ROOM,
    allowGuests: options.allowGuests ?? false,
  });
}

function channelFixture() {
  return create(QualityAgentChannelSchema, {
    name: "workspaces/ws/qualityAgentChannels/ch-1",
    provider: QualityAgentChannelProvider.FEISHU,
    displayName: "Feishu app",
    appId: "cli_1",
    botName: "Orders bot",
    botOpenId: "ou_bot",
    status: QualityAgentChannelStatus.ENABLED,
    agent: AGENT,
  });
}

function linkedAccountFixture(
  displayName = "Owner Person",
  id = "acct-1",
  provider = ExternalProvider.FEISHU
): ExternalAccount {
  return create(ExternalAccountSchema, {
    name: `users/u-owner/externalAccounts/${id}`,
    provider,
    displayName,
    status: ExternalAccountStatus.ACTIVE,
    loginEnabled: true,
    recognitionEnabled: true,
    linkedAt: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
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
      {
        path: "/linked-accounts",
        name: "LinkedAccounts",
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
    accounts?: ExternalAccount[];
    readConversation?: boolean;
    manageGroups?: boolean;
    approveGroups?: boolean;
    groupBindings?: QualityAgentGroupBinding[];
  } = {}
) {
  const router = mountOptions();
  await router.push("/data-quality/agents/ws/agent-1/channels");
  await router.isReady();
  mocks.getQualityAgent.mockResolvedValue(agentFixture(options));
  mocks.listQualityAgentChannels.mockResolvedValue(
    options.channel === false ? [] : [channelFixture()]
  );
  mocks.listExternalAccounts.mockResolvedValue({
    externalAccounts:
      options.accounts ?? (options.linked ? [linkedAccountFixture()] : []),
    linkableProviders: [ExternalProvider.FEISHU],
  });
  mocks.listQualityAgentGroupBindings.mockResolvedValue(
    options.groupBindings ?? []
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
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/u-owner",
    title: "Owner Person",
    email: "owner@example.com",
  });
  const wrapper = mount(QualityAgentChannelsPage, {
    global: { plugins: [router, i18n, pinia] },
  });
  await flushPromises();
  return { wrapper, router };
}

function groupSelect(wrapper: ReturnType<typeof mount>, id: string) {
  return wrapper
    .findAllComponents(Select)
    .find((candidate) =>
      candidate
        .findAllComponents(SelectTrigger)
        .some((trigger) => trigger.attributes("id") === id)
    );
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
      "No external app is bound to this agent yet."
    );
    expect(
      wrapper
        .findAll("button")
        .some((button) => button.text().includes("Connect Feishu"))
    ).toBe(false);
  });

  it("shows the caller's recognized external account provider-wide and opens the personal page", async () => {
    const { wrapper } = await mountPage({ linked: true });

    expect(mocks.listExternalAccounts).toHaveBeenCalledWith("users/u-owner");
    expect(wrapper.text()).toContain("Linked as Owner Person");
    expect(wrapper.text()).not.toContain("Not linked");
    expect(wrapper.text()).toContain("Owner Person");
    expect(wrapper.text()).toContain("Feishu");
    const manage = wrapper.find('a[href="/linked-accounts"]');
    expect(manage.exists()).toBe(true);
    expect(manage.text()).toContain("Open Linked accounts");
    expect(
      wrapper
        .findAll("button")
        .some((button) => button.text().includes("Connect Feishu"))
    ).toBe(false);
  });

  it("shows the unlinked state and routes to the personal page", async () => {
    const { wrapper } = await mountPage({ linked: false });

    expect(wrapper.text()).toContain("Not linked");
    expect(wrapper.text()).toContain(
      "Connect Feishu or create a link code so the bot recognizes you."
    );
    expect(wrapper.find('a[href="/linked-accounts"]').exists()).toBe(true);
  });

  it("collapses multiple linked accounts on the same provider", async () => {
    const { wrapper } = await mountPage({
      accounts: [
        linkedAccountFixture("Owner Person", "acct-1"),
        linkedAccountFixture("Owner Person Alt", "acct-2"),
      ],
    });

    expect(wrapper.text()).toContain("Owner Person");
    expect(wrapper.text()).toContain("+1 more");
  });

  it("ignores a linked account for another provider", async () => {
    const { wrapper } = await mountPage({
      accounts: [
        linkedAccountFixture(
          "Slack Person",
          "acct-slack",
          ExternalProvider.IDP
        ),
      ],
    });

    expect(wrapper.text()).toContain("Not linked");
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

  it("lists every group chat state and approves a pending binding", async () => {
    const pending = groupBindingFixture(
      QualityAgentConversationBindingStatus.PENDING,
      { id: "gb-pending", chatTitle: "Pending room" }
    );
    const { wrapper } = await mountPage({
      manageGroups: true,
      approveGroups: true,
      groupBindings: [
        pending,
        groupBindingFixture(QualityAgentConversationBindingStatus.ACTIVE, {
          id: "gb-active",
          chatTitle: "Active room",
        }),
        groupBindingFixture(QualityAgentConversationBindingStatus.SUSPENDED, {
          id: "gb-suspended",
          chatTitle: "Suspended room",
        }),
        groupBindingFixture(QualityAgentConversationBindingStatus.REVOKED, {
          id: "gb-revoked",
          chatTitle: "Revoked room",
        }),
      ],
    });

    expect(mocks.listQualityAgentGroupBindings).toHaveBeenCalledWith(AGENT, {
      includeInactive: true,
    });
    const text = wrapper.text();
    expect(text).toContain("Pending room");
    expect(text).toContain("Pending approval");
    expect(text).toContain("Active room");
    expect(text).toContain("Suspended room");
    expect(text).toContain("Revoked room");
    expect(text).toContain("Read-only");
    expect(text).toContain("Access policy");
    expect(text).toContain("Wake policy");
    expect(text).toContain("Storage policy");
    expect(text).toContain("Allow guests");
    // Only the three live bindings offer Revoke; the revoked row stays history.
    expect(
      wrapper
        .findAll("button")
        .filter((button) => button.text().trim() === "Revoke")
    ).toHaveLength(3);

    mocks.approveQualityAgentGroupBinding.mockResolvedValue(
      groupBindingFixture(QualityAgentConversationBindingStatus.ACTIVE, {
        id: "gb-pending",
        chatTitle: "Pending room",
      })
    );
    const approve = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Approve");
    await approve?.trigger("click");
    await flushPromises();
    expect(mocks.approveQualityAgentGroupBinding).toHaveBeenCalledWith(
      pending.name
    );
    expect(wrapper.text()).not.toContain("Pending approval");
  });

  it("saves access policy, wake policy, storage policy and guest access through the update mask", async () => {
    const active = groupBindingFixture(
      QualityAgentConversationBindingStatus.ACTIVE
    );
    const { wrapper } = await mountPage({
      manageGroups: true,
      approveGroups: true,
      groupBindings: [active],
    });
    mocks.updateQualityAgentGroupBinding.mockImplementation(
      async ({ groupBinding }) => groupBinding
    );

    groupSelect(wrapper, "qa-group-policy-0")?.vm.$emit(
      "update:modelValue",
      String(QualityAgentConversationPolicy.COLLABORATE)
    );
    await flushPromises();
    expect(mocks.updateQualityAgentGroupBinding).toHaveBeenLastCalledWith({
      groupBinding: expect.objectContaining({
        policy: QualityAgentConversationPolicy.COLLABORATE,
      }),
      paths: ["policy"],
    });

    groupSelect(wrapper, "qa-group-wake-0")?.vm.$emit(
      "update:modelValue",
      String(QualityAgentConversationWakePolicy.OWNER_ALL)
    );
    await flushPromises();
    expect(mocks.updateQualityAgentGroupBinding).toHaveBeenLastCalledWith({
      groupBinding: expect.objectContaining({
        wakePolicy: QualityAgentConversationWakePolicy.OWNER_ALL,
      }),
      paths: ["wake_policy"],
    });

    groupSelect(wrapper, "qa-group-storage-0")?.vm.$emit(
      "update:modelValue",
      String(QualityAgentConversationStoragePolicy.RELEVANT_ONLY)
    );
    await flushPromises();
    expect(mocks.updateQualityAgentGroupBinding).toHaveBeenLastCalledWith({
      groupBinding: expect.objectContaining({
        storagePolicy: QualityAgentConversationStoragePolicy.RELEVANT_ONLY,
      }),
      paths: ["storage_policy"],
    });

    (wrapper.get("#qa-group-guests-0").element as HTMLElement).click();
    await flushPromises();
    expect(mocks.updateQualityAgentGroupBinding).toHaveBeenLastCalledWith({
      groupBinding: expect.objectContaining({ allowGuests: true }),
      paths: ["allow_guests"],
    });
  });

  it("suspends an active group chat and revokes it after confirmation", async () => {
    const active = groupBindingFixture(
      QualityAgentConversationBindingStatus.ACTIVE
    );
    const { wrapper } = await mountPage({
      manageGroups: true,
      approveGroups: true,
      groupBindings: [active],
    });
    mocks.suspendQualityAgentGroupBinding.mockResolvedValue(
      groupBindingFixture(QualityAgentConversationBindingStatus.SUSPENDED)
    );
    const suspend = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Suspend");
    await suspend?.trigger("click");
    await flushPromises();
    expect(mocks.suspendQualityAgentGroupBinding).toHaveBeenCalledWith(
      active.name
    );
    expect(wrapper.text()).toContain("Suspended");

    // A suspended binding offers Resume, which reuses the approve RPC.
    mocks.approveQualityAgentGroupBinding.mockResolvedValue(
      groupBindingFixture(QualityAgentConversationBindingStatus.ACTIVE)
    );
    const resume = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Resume");
    await resume?.trigger("click");
    await flushPromises();
    expect(mocks.approveQualityAgentGroupBinding).toHaveBeenCalledWith(
      active.name
    );
    expect(wrapper.text()).not.toContain("Suspended");

    const revoke = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === "Revoke");
    await revoke?.trigger("click");
    await flushPromises();
    expect(dialogButtonByText("Revoke")).toBeDefined();
    mocks.revokeQualityAgentGroupBinding.mockResolvedValue(
      groupBindingFixture(QualityAgentConversationBindingStatus.REVOKED)
    );
    dialogButtonByText("Revoke")?.click();
    await flushPromises();
    expect(mocks.revokeQualityAgentGroupBinding).toHaveBeenCalledWith(
      active.name
    );
    expect(wrapper.text()).toContain("Revoked");
  });

  it("hides group actions when the caller may not manage or approve bindings", async () => {
    const { wrapper } = await mountPage({
      groupBindings: [
        groupBindingFixture(QualityAgentConversationBindingStatus.PENDING),
        groupBindingFixture(QualityAgentConversationBindingStatus.ACTIVE),
      ],
    });

    for (const label of ["Approve", "Resume", "Suspend", "Revoke"]) {
      expect(
        wrapper
          .findAll("button")
          .some((button) => button.text().trim() === label)
      ).toBe(false);
    }
  });

  it("explains the owner-or-admin boundary without reading group bindings", async () => {
    const { wrapper } = await mountPage({ readConversation: false });

    expect(mocks.listQualityAgentGroupBindings).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain(
      "Only the agent's owner and administrators can see group chats"
    );
  });
});
