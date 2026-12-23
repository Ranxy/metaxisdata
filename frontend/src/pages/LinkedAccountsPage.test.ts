import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { OAuthIntent } from "@/types/proto-es/v1/auth_service_pb";
import {
  type ExternalAccount,
  ExternalAccountChannelSchema,
  ExternalAccountSchema,
  ExternalAccountStatus,
  ExternalLoginSource,
  ExternalProvider,
  ExternalRecognitionSource,
} from "@/types/proto-es/v1/external_account_service_pb";
import {
  IdentityProviderSchema,
  IdentityProviderType,
} from "@/types/proto-es/v1/identity_provider_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import LinkedAccountsPage from "./LinkedAccountsPage.vue";

const mocks = vi.hoisted(() => ({
  listExternalAccounts: vi.fn(),
  updateExternalAccount: vi.fn(),
  deleteExternalAccount: vi.fn(),
  createLinkCode: vi.fn(),
  listIdentityProviders: vi.fn(),
  startOAuth: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}));

vi.mock("@/api/external-account", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/external-account")>()),
  listExternalAccounts: mocks.listExternalAccounts,
  updateExternalAccount: mocks.updateExternalAccount,
  deleteExternalAccount: mocks.deleteExternalAccount,
  createLinkCode: mocks.createLinkCode,
}));
vi.mock("@/api/identity-provider", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/identity-provider")>()),
  listIdentityProviders: mocks.listIdentityProviders,
}));
vi.mock("@/api/auth", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/auth")>()),
  startOAuth: mocks.startOAuth,
}));
vi.mock("@/lib/notify", () => ({
  notify: {
    success: mocks.success,
    error: mocks.error,
    warning: vi.fn(),
    info: vi.fn(),
  },
}));

function account(
  overrides: {
    name?: string;
    provider?: ExternalProvider;
    idp?: string;
    displayName?: string;
    loginEnabled?: boolean;
    recognitionEnabled?: boolean;
    recognized?: string;
  } = {}
): ExternalAccount {
  return create(ExternalAccountSchema, {
    name: overrides.name ?? "users/1/externalAccounts/acct-1",
    provider: overrides.provider ?? ExternalProvider.FEISHU,
    idp: overrides.idp ?? "",
    displayName: overrides.displayName ?? "Owner Person",
    status: ExternalAccountStatus.ACTIVE,
    loginEnabled: overrides.loginEnabled ?? true,
    recognitionEnabled: overrides.recognitionEnabled ?? true,
    loginSource: ExternalLoginSource.OAUTH_LOGIN,
    recognitionSource: ExternalRecognitionSource.OAUTH_LOGIN,
    linkedAt: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
    loginLinkedAt: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
    recognitionLinkedAt: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
    recognizedChannels: [
      create(ExternalAccountChannelSchema, {
        channel: "workspaces/ws/qualityAgentChannels/ch-1",
        channelDisplayName: "Feishu app",
        botName: "Orders bot",
        agentDisplayName: overrides.recognized ?? "Orders agent",
      }),
    ],
  });
}

function view(
  externalAccounts: ExternalAccount[],
  linkableProviders: ExternalProvider[] = [ExternalProvider.FEISHU]
) {
  return { externalAccounts, linkableProviders };
}

function providers() {
  return [
    create(IdentityProviderSchema, {
      name: "idps/feishu-login",
      title: "Feishu login",
      type: IdentityProviderType.FEISHU,
    }),
    create(IdentityProviderSchema, {
      name: "idps/acme",
      title: "Acme SSO",
      type: IdentityProviderType.OAUTH2,
    }),
  ];
}

function linkCode(expiresAt: Date) {
  return {
    code: "ABCD234567",
    linkCommand: "link ABCD234567",
    expiresAt: timestampFromDate(expiresAt),
    provider: ExternalProvider.FEISHU,
  };
}

async function mountPage() {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/1",
    email: "ada@example.com",
    permissions: [],
  });
  const wrapper = mount(LinkedAccountsPage, {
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

function stubLocation(assign: ReturnType<typeof vi.fn>) {
  const original = Object.getOwnPropertyDescriptor(window, "location");
  Object.defineProperty(window, "location", {
    configurable: true,
    value: { origin: window.location.origin, assign },
  });
  return () => {
    if (original) {
      Object.defineProperty(window, "location", original);
    }
  };
}

beforeEach(() => {
  vi.resetAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
  mocks.listIdentityProviders.mockResolvedValue(providers());
  mocks.startOAuth.mockResolvedValue({
    authorizationUrl: "https://idp.example.com/authorize?state=connect",
  });
  mocks.updateExternalAccount.mockImplementation(
    async (account: ExternalAccount) => account
  );
  mocks.createLinkCode.mockResolvedValue(
    linkCode(new Date(Date.now() + 10 * 60 * 1000))
  );
  mocks.deleteExternalAccount.mockResolvedValue(undefined);
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("LinkedAccountsPage", () => {
  it("lists each account with its provider, capabilities and recognized bots", async () => {
    mocks.listExternalAccounts.mockResolvedValue(view([account()]));
    const wrapper = await mountPage();

    const text = wrapper.text();
    expect(text).toContain("Feishu");
    expect(text).toContain("Owner Person");
    expect(text).toContain("Orders agent");
    expect(text).toContain("Sign in");
    expect(text).toContain("Agent recognition");
    expect(text).toContain("Connect Feishu login");
    expect(text).toContain("Connect Acme SSO");
    expect(text).toContain("Link code for Feishu");
    expect(text).not.toContain("users/1/externalAccounts");
  });

  it("toggles login and recognition with their own update masks", async () => {
    mocks.listExternalAccounts.mockResolvedValue(view([account()]));
    const wrapper = await mountPage();

    const switches = wrapper.findAll('[role="switch"]');
    expect(switches).toHaveLength(2);

    await switches[0].trigger("click");
    await flushPromises();
    expect(mocks.updateExternalAccount).toHaveBeenNthCalledWith(
      1,
      expect.objectContaining({ loginEnabled: false }),
      ["login_enabled"]
    );
    expect(mocks.success).toHaveBeenCalledWith("Sign-in capability updated.");

    await wrapper.findAll('[role="switch"]')[1].trigger("click");
    await flushPromises();
    expect(mocks.updateExternalAccount).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({ recognitionEnabled: false }),
      ["recognition_enabled"]
    );
    expect(mocks.success).toHaveBeenCalledWith("Agent recognition updated.");
  });

  it("labels a generic IdP account with the configured provider title and hides recognition", async () => {
    mocks.listExternalAccounts.mockResolvedValue(
      view([
        account({
          provider: ExternalProvider.IDP,
          idp: "idps/acme",
          displayName: "Ada",
          loginEnabled: true,
          recognitionEnabled: false,
        }),
      ])
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("Acme SSO");
    expect(wrapper.text()).toContain(
      "Only Feishu accounts can be recognized by agent bots."
    );
    expect(wrapper.findAll('[role="switch"]')).toHaveLength(1);
  });

  it("deletes an account after confirmation and refreshes the list", async () => {
    mocks.listExternalAccounts
      .mockResolvedValueOnce(view([account()]))
      .mockResolvedValueOnce(view([]));
    const wrapper = await mountPage();

    await pageButton(wrapper, "Delete")?.click();
    await flushPromises();
    expect(document.body.textContent).toContain("Delete this Feishu account?");

    dialogButton("Delete")?.click();
    await flushPromises();

    expect(mocks.deleteExternalAccount).toHaveBeenCalledWith(
      "users/1/externalAccounts/acct-1"
    );
    expect(mocks.success).toHaveBeenCalledWith("Feishu account deleted.");
    expect(wrapper.text()).toContain("No linked accounts");
  });

  it("starts a connect flow for a configured identity provider", async () => {
    const assign = vi.fn();
    const restore = stubLocation(assign);
    mocks.listExternalAccounts.mockResolvedValue(view([account()]));
    try {
      const wrapper = await mountPage();

      await pageButton(wrapper, "Connect Feishu login")?.click();
      await flushPromises();

      expect(mocks.startOAuth).toHaveBeenCalledWith(
        "idps/feishu-login",
        OAuthIntent.OAUTH_INTENT_CONNECT,
        "/linked-accounts"
      );
      expect(assign).toHaveBeenCalledWith(
        "https://idp.example.com/authorize?state=connect"
      );
    } finally {
      restore();
    }
  });

  it("links a provider account through a one-time code that only enables recognition", async () => {
    mocks.listExternalAccounts
      .mockResolvedValueOnce(view([]))
      .mockResolvedValueOnce(view([]))
      .mockResolvedValueOnce(view([account()]))
      .mockResolvedValueOnce(view([account()]));
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("No linked accounts");
    await pageButton(wrapper, "Link code for Feishu")?.click();
    await flushPromises();
    expect(document.body.textContent).toContain(
      "This only enables Agent recognition, not sign-in"
    );

    dialogButton("Generate link code")?.click();
    await flushPromises();
    expect(mocks.createLinkCode).toHaveBeenCalledWith(
      "users/1",
      ExternalProvider.FEISHU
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
  });

  it("explains when no provider or agent channel is available", async () => {
    mocks.listIdentityProviders.mockResolvedValue([]);
    mocks.listExternalAccounts.mockResolvedValue(view([], []));
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      "No identity provider or agent channel is available yet. Ask an administrator to configure one first."
    );
    expect(pageButton(wrapper, "Connect Feishu login")).toBeUndefined();
    expect(pageButton(wrapper, "Link code for Feishu")).toBeUndefined();
  });
});
