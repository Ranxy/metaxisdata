import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  type ImAccount,
  ImAccountChannelSchema,
  ImAccountLinkMethod,
  ImAccountSchema,
  ImAccountStatus,
  type ImLinkCode,
  ImLinkCodeSchema,
  ImProvider,
} from "@/types/proto-es/v1/im_account_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import LinkedImAccountsPage from "./LinkedImAccountsPage.vue";

const mocks = vi.hoisted(() => ({
  listImAccounts: vi.fn(),
  createImLinkCode: vi.fn(),
  unlinkImAccount: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}));

vi.mock("@/api/im-account", () => ({
  listImAccounts: mocks.listImAccounts,
  createImLinkCode: mocks.createImLinkCode,
  unlinkImAccount: mocks.unlinkImAccount,
}));

vi.mock("@/lib/notify", () => ({
  notify: {
    success: mocks.success,
    error: mocks.error,
    warning: vi.fn(),
    info: vi.fn(),
  },
}));

enableAutoUnmount(afterEach);

function account(
  overrides: {
    name?: string;
    provider?: ImProvider;
    displayName?: string;
    linkMethod?: ImAccountLinkMethod;
    recognized?: string;
  } = {}
): ImAccount {
  return create(ImAccountSchema, {
    name: overrides.name ?? "users/1/imAccounts/acct-1",
    provider: overrides.provider ?? ImProvider.FEISHU,
    displayName: overrides.displayName ?? "Owner Person",
    linkMethod: overrides.linkMethod ?? ImAccountLinkMethod.DM_CODE,
    status: ImAccountStatus.ACTIVE,
    linkedAt: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
    recognizedChannels: [
      create(ImAccountChannelSchema, {
        channel: "workspaces/ws/qualityAgentChannels/ch-1",
        channelDisplayName: "Feishu app",
        botName: "Orders bot",
        agentDisplayName: overrides.recognized ?? "Orders agent",
      }),
    ],
  });
}

function response(
  imAccounts: ImAccount[],
  availableProviders: ImProvider[] = [ImProvider.FEISHU]
) {
  return { imAccounts, availableProviders };
}

function linkCode(expiresAt: Date): ImLinkCode {
  return create(ImLinkCodeSchema, {
    code: "ABCD234567",
    linkCommand: "link ABCD234567",
    expiresAt: timestampFromDate(expiresAt),
    provider: ImProvider.FEISHU,
  });
}

async function mountPage() {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/1",
    email: "ada@example.com",
    permissions: [],
  });
  const wrapper = mount(LinkedImAccountsPage, {
    attachTo: document.body,
    global: { plugins: [i18n, pinia] },
  });
  await flushPromises();
  return wrapper;
}

function pageButton(
  wrapper: ReturnType<typeof mount>,
  text: string
): HTMLButtonElement | undefined {
  return wrapper
    .findAll("button")
    .find((button) => button.text().trim() === text)?.element as
    | HTMLButtonElement
    | undefined;
}

function dialogButton(text: string): HTMLButtonElement | undefined {
  const dialogs = document.querySelectorAll('[role="dialog"]');
  const dialog = dialogs[dialogs.length - 1];
  return Array.from(dialog?.querySelectorAll("button") ?? []).find(
    (button) => button.textContent?.trim() === text
  ) as HTMLButtonElement | undefined;
}

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
  mocks.createImLinkCode.mockResolvedValue(
    linkCode(new Date(Date.now() + 10 * 60 * 1000))
  );
});

describe("LinkedImAccountsPage", () => {
  it("links a provider account through a one-time code and refreshes the list", async () => {
    mocks.listImAccounts
      .mockResolvedValueOnce(response([]))
      .mockResolvedValueOnce(response([]))
      .mockResolvedValueOnce(response([account()]))
      .mockResolvedValueOnce(response([account()]));
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("No linked IM accounts");
    pageButton(wrapper, "Link Feishu")?.click();
    await flushPromises();
    dialogButton("Generate link code")?.click();
    await flushPromises();

    expect(mocks.createImLinkCode).toHaveBeenCalledWith(
      "users/1",
      ImProvider.FEISHU
    );
    expect(document.body.textContent).toContain("link ABCD234567");

    dialogButton("Check link status")?.click();
    await flushPromises();
    expect(document.body.textContent).toContain(
      "Not linked yet. Send the command to the bot in a direct message and check again."
    );

    dialogButton("Check link status")?.click();
    await flushPromises();
    expect(mocks.success).toHaveBeenCalledWith(
      "Feishu account linked as Owner Person."
    );
    expect(wrapper.text()).toContain("Owner Person");
    expect(wrapper.text()).toContain("Orders agent");
  });

  it("explains when no agent channel can redeem a link code", async () => {
    mocks.listImAccounts.mockResolvedValue(response([], []));
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      "No agent channel is available for linking yet. Ask an administrator to enable a channel and bind it to an agent."
    );
    expect(pageButton(wrapper, "Link Feishu")).toBeUndefined();
  });

  it("lists every linked account with its provider and recognized bots but no raw identifiers", async () => {
    mocks.listImAccounts.mockResolvedValue(
      response(
        [
          account({
            name: "users/1/imAccounts/acct-1",
            displayName: "Owner Person",
            recognized: "Orders agent",
          }),
          account({
            name: "users/1/imAccounts/acct-2",
            provider: ImProvider.SLACK,
            displayName: "Ada",
            linkMethod: ImAccountLinkMethod.MIGRATED,
            recognized: "Catalog agent",
          }),
        ],
        []
      )
    );
    const wrapper = await mountPage();

    const text = wrapper.text();
    expect(text).toContain("Feishu");
    expect(text).toContain("Slack");
    expect(text).toContain("Owner Person");
    expect(text).toContain("Ada");
    expect(text).toContain("Orders agent");
    expect(text).toContain("Catalog agent");
    expect(text).toContain("Migrated");
    expect(text).toContain("Link code");
    expect(text).not.toContain("users/1");
    expect(text).not.toContain("imAccounts/");
    expect(text).not.toContain("ou_");
  });

  it("unlinks an account after confirmation", async () => {
    mocks.listImAccounts
      .mockResolvedValueOnce(response([account()]))
      .mockResolvedValueOnce(response([]));
    mocks.unlinkImAccount.mockResolvedValue(undefined);
    const wrapper = await mountPage();

    pageButton(wrapper, "Unlink")?.click();
    await flushPromises();
    expect(document.body.textContent).toContain("Unlink this Feishu account?");

    dialogButton("Unlink")?.click();
    await flushPromises();

    expect(mocks.unlinkImAccount).toHaveBeenCalledWith(
      "users/1/imAccounts/acct-1",
      ""
    );
    expect(mocks.success).toHaveBeenCalledWith("Feishu account unlinked.");
    expect(wrapper.text()).toContain("No linked IM accounts");
  });

  it("offers a fresh code after the current code expires", async () => {
    mocks.listImAccounts.mockResolvedValue(response([]));
    mocks.createImLinkCode.mockResolvedValue(
      linkCode(new Date(Date.now() - 60 * 1000))
    );
    const wrapper = await mountPage();

    pageButton(wrapper, "Link Feishu")?.click();
    await flushPromises();
    dialogButton("Generate link code")?.click();
    await flushPromises();
    dialogButton("Check link status")?.click();
    await flushPromises();

    expect(document.body.textContent).toContain(
      "This code has expired. Generate a new one."
    );
    expect(dialogButton("Generate link code")).toBeDefined();
  });
});
