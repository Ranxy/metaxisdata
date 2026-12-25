import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { Select, SelectTrigger } from "@/components/ui/select";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  FeishuIdentityProviderConfigSchema,
  IdentityProviderConfigSchema,
  IdentityProviderSchema,
  IdentityProviderType,
  OAuth2IdentityProviderConfigSchema,
} from "@/types/proto-es/v1/identity_provider_service_pb";
import {
  FieldMappingSchema,
  OAuth2AuthStyle,
} from "@/types/proto-es/v1/identity_types_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import IdentityProviderSettingsPage from "./IdentityProviderSettingsPage.vue";

Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};

const mocks = vi.hoisted(() => ({
  listIdentityProviders: vi.fn(),
  createIdentityProvider: vi.fn(),
  updateIdentityProvider: vi.fn(),
  deleteIdentityProvider: vi.fn(),
  startIdentityProviderTest: vi.fn(),
  getWorkspaceProfileSetting: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}));

vi.mock("@/api/identity-provider", () => ({
  listIdentityProviders: mocks.listIdentityProviders,
  createIdentityProvider: mocks.createIdentityProvider,
  updateIdentityProvider: mocks.updateIdentityProvider,
  deleteIdentityProvider: mocks.deleteIdentityProvider,
  startIdentityProviderTest: mocks.startIdentityProviderTest,
  identityProviderId: (name: string) =>
    name.startsWith("idps/") ? name.slice("idps/".length) : name,
}));
vi.mock("@/api/setting", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/setting")>()),
  getWorkspaceProfileSetting: mocks.getWorkspaceProfileSetting,
}));
vi.mock("@/lib/notify", () => ({
  notify: {
    success: mocks.success,
    error: mocks.error,
    warning: vi.fn(),
    info: vi.fn(),
  },
}));

const PERMISSIONS = [
  "metaxisdata.identityProviders.list",
  "metaxisdata.identityProviders.get",
  "metaxisdata.identityProviders.create",
  "metaxisdata.identityProviders.update",
  "metaxisdata.identityProviders.delete",
];

function oauth2Provider() {
  return create(IdentityProviderSchema, {
    name: "idps/acme-sso",
    title: "Acme SSO",
    domain: "example.com",
    type: IdentityProviderType.OAUTH2,
    config: create(IdentityProviderConfigSchema, {
      config: {
        case: "oauth2Config",
        value: create(OAuth2IdentityProviderConfigSchema, {
          authUrl: "https://idp.example.com/oauth2/authorize",
          tokenUrl: "https://idp.example.com/oauth2/token",
          userInfoUrl: "https://idp.example.com/oauth2/userinfo",
          clientId: "client-1",
          scopes: ["openid", "email"],
          fieldMapping: create(FieldMappingSchema, {
            identifier: "email",
            displayName: "name",
            subject: "sub",
          }),
          authStyle: OAuth2AuthStyle.IN_PARAMS,
        }),
      },
    }),
  });
}

function feishuProvider(linkPreviewEnabled = false) {
  return create(IdentityProviderSchema, {
    name: "idps/feishu-login",
    title: "Feishu login",
    type: IdentityProviderType.FEISHU,
    config: create(IdentityProviderConfigSchema, {
      config: {
        case: "feishuConfig",
        value: create(FeishuIdentityProviderConfigSchema, {
          appId: "cli_123",
          oauthDomain: "https://accounts.feishu.cn",
          scopes: ["contact:user.email:readonly"],
          linkPreviewEnabled,
        }),
      },
    }),
  });
}

function dialog(): HTMLElement | null {
  return document.body.querySelector<HTMLElement>('[role="dialog"]');
}

function dialogButton(text: string): HTMLButtonElement | undefined {
  return [
    ...(dialog()?.querySelectorAll<HTMLButtonElement>("button") ?? []),
  ].find((button) => button.textContent?.trim() === text);
}

function setInput(selector: string, value: string) {
  const element = document.querySelector(selector) as HTMLInputElement;
  Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    "value"
  )?.set?.call(element, value);
  element.dispatchEvent(new Event("input", { bubbles: true }));
}

async function selectType(
  wrapper: ReturnType<typeof mount>,
  value: "OAUTH2" | "FEISHU"
) {
  const select = wrapper
    .findAllComponents(Select)
    .find((candidate) =>
      candidate
        .findAllComponents(SelectTrigger)
        .some((trigger) => trigger.attributes("id") === "idp-type")
    );
  select?.vm.$emit("update:modelValue", value);
  await flushPromises();
}

async function mountPage() {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/1",
    permissions: PERMISSIONS,
  });
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div />" } }],
  });
  await router.push("/settings/identity-providers");
  await router.isReady();
  const wrapper = mount(IdentityProviderSettingsPage, {
    global: { plugins: [i18n, pinia, router] },
  });
  await flushPromises();
  return wrapper;
}

async function openCreate(wrapper: ReturnType<typeof mount>) {
  await wrapper
    .findAll("button")
    .find((button) => button.text() === "Create identity provider")
    ?.trigger("click");
  await flushPromises();
}

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
  mocks.listIdentityProviders.mockResolvedValue([]);
  mocks.getWorkspaceProfileSetting.mockResolvedValue({
    externalUrl: "https://metaxis.example.com",
  });
  mocks.startIdentityProviderTest.mockResolvedValue({
    authorizationUrl: "https://idp.example.com/authorize?state=test",
  });
  mocks.updateIdentityProvider.mockImplementation(
    async (value: unknown) => value
  );
  mocks.createIdentityProvider.mockImplementation(
    async (_id: string, value: unknown) => value
  );
});

afterEach(() => {
  document.body.innerHTML = "";
  vi.restoreAllMocks();
});

describe("IdentityProviderSettingsPage", () => {
  it("renders every missing OAuth2 field inline, focuses the first one, and does not toast", async () => {
    const wrapper = await mountPage();
    await openCreate(wrapper);

    dialogButton("Save")?.click();
    await flushPromises();

    const shown = dialog();
    expect(shown).not.toBeNull();
    expect(
      [...(shown?.querySelectorAll("p.text-destructive") ?? [])].map((p) =>
        p.textContent?.trim()
      )
    ).toEqual([
      "Enter a title.",
      "The ID must start with a lower-case letter and contain only lower-case letters, digits and hyphens.",
      "Enter the client ID.",
      "Enter the client secret.",
      "Enter the authorization URL.",
      "Enter the token URL.",
      "Enter the user info URL.",
    ]);
    const title = document.querySelector("#idp-title");
    expect(title?.getAttribute("aria-invalid")).toBe("true");
    expect(document.activeElement).toBe(title);
    expect(mocks.error).not.toHaveBeenCalled();
    expect(mocks.createIdentityProvider).not.toHaveBeenCalled();
  });

  it("clears a field error as soon as the operator fixes that field", async () => {
    const wrapper = await mountPage();
    await openCreate(wrapper);
    dialogButton("Save")?.click();
    await flushPromises();

    setInput("#idp-title", "Acme SSO");
    await flushPromises();

    const title = document.querySelector("#idp-title");
    expect(title?.getAttribute("aria-invalid")).toBeNull();
    expect(dialog()?.textContent).not.toContain("Enter a title.");
    expect(dialog()?.textContent).toContain("Enter the client ID.");
  });

  it("keeps the client secret optional in edit mode and saves with an empty secret", async () => {
    mocks.listIdentityProviders.mockResolvedValue([oauth2Provider()]);
    const wrapper = await mountPage();

    await wrapper.find('button[aria-label="Edit Acme SSO"]').trigger("click");
    await flushPromises();

    const secretLabel = dialog()?.querySelector(
      'label[for="idp-client-secret"]'
    );
    expect(secretLabel?.textContent).not.toContain("*");
    expect(
      document
        .querySelector("#idp-client-secret")
        ?.getAttribute("aria-required")
    ).toBeNull();
    expect(
      document.querySelector("#idp-client-secret")?.getAttribute("placeholder")
    ).toBe("Leave empty to keep the stored secret");

    dialogButton("Save")?.click();
    await flushPromises();

    expect(mocks.updateIdentityProvider).toHaveBeenCalledTimes(1);
    expect(dialog()).toBeNull();
    expect(mocks.success).toHaveBeenCalledWith(
      i18n.global.t("identityProviderSettings.saved")
    );
  });

  it("creates a Feishu provider with its own config and validation", async () => {
    const wrapper = await mountPage();
    await openCreate(wrapper);
    await selectType(wrapper, "FEISHU");

    dialogButton("Save")?.click();
    await flushPromises();

    expect(
      [...(dialog()?.querySelectorAll("p.text-destructive") ?? [])].map((p) =>
        p.textContent?.trim()
      )
    ).toEqual([
      "Enter a title.",
      "The ID must start with a lower-case letter and contain only lower-case letters, digits and hyphens.",
      "Enter the App ID.",
      "Enter the app secret.",
    ]);
    expect(document.activeElement).toBe(document.querySelector("#idp-title"));

    setInput("#idp-title", "Feishu Login");
    setInput("#idp-app-id", "cli_123");
    setInput("#idp-app-secret", "app-secret");
    setInput("#idp-feishu-scopes", "contact:user.email:readonly");
    await flushPromises();

    expect(dialog()?.textContent).toContain(
      "https://metaxis.example.com/oauth/callback"
    );

    dialogButton("Save")?.click();
    await flushPromises();

    expect(mocks.createIdentityProvider).toHaveBeenCalledTimes(1);
    const [id, provider] = mocks.createIdentityProvider.mock.calls[0] as [
      string,
      {
        type: IdentityProviderType;
        config?: { config?: { case?: string; value?: unknown } };
      },
    ];
    expect(id).toBe("feishu-login");
    expect(provider.type).toBe(IdentityProviderType.FEISHU);
    expect(provider.config?.config?.case).toBe("feishuConfig");
    expect(provider.config?.config?.value).toMatchObject({
      appId: "cli_123",
      appSecret: "app-secret",
      scopes: ["contact:user.email:readonly"],
    });
  });

  it("loads a Feishu provider's config into the form and keeps the stored secret", async () => {
    mocks.listIdentityProviders.mockResolvedValue([feishuProvider()]);
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("Feishu login");
    expect(wrapper.text()).toContain("Feishu");

    await wrapper
      .find('button[aria-label="Edit Feishu login"]')
      .trigger("click");
    await flushPromises();

    expect(
      (document.querySelector("#idp-app-id") as HTMLInputElement).value
    ).toBe("cli_123");
    const secret = document.querySelector(
      "#idp-app-secret"
    ) as HTMLInputElement;
    expect(secret.value).toBe("");
    expect(secret.getAttribute("placeholder")).toBe(
      "Leave empty to keep the stored secret"
    );
    expect(document.querySelector("#idp-type")?.hasAttribute("disabled")).toBe(
      true
    );

    dialogButton("Save")?.click();
    await flushPromises();

    expect(mocks.updateIdentityProvider).toHaveBeenCalledTimes(1);
    const [provider] = mocks.updateIdentityProvider.mock.calls[0] as [
      { type: IdentityProviderType; config?: { config?: { case?: string } } },
    ];
    expect(provider.type).toBe(IdentityProviderType.FEISHU);
    expect(provider.config?.config?.case).toBe("feishuConfig");
  });

  it("keeps an enabled Feishu provider's Link previews setting when editing it", async () => {
    mocks.listIdentityProviders.mockResolvedValue([feishuProvider(true)]);
    const wrapper = await mountPage();

    await wrapper
      .find('button[aria-label="Edit Feishu login"]')
      .trigger("click");
    await flushPromises();

    setInput("#idp-title", "Feishu login renamed");
    await flushPromises();
    dialogButton("Save")?.click();
    await flushPromises();

    expect(mocks.updateIdentityProvider).toHaveBeenCalledTimes(1);
    const [provider] = mocks.updateIdentityProvider.mock.calls[0] as [
      {
        title: string;
        config?: { config?: { case?: string; value?: unknown } };
      },
    ];
    expect(provider.title).toBe("Feishu login renamed");
    expect(provider.config?.config?.case).toBe("feishuConfig");
    expect(provider.config?.config?.value).toMatchObject({
      appId: "cli_123",
      oauthDomain: "https://accounts.feishu.cn",
      scopes: ["contact:user.email:readonly"],
      linkPreviewEnabled: true,
    });
  });

  it("points to the Feishu link previews page from the header and the Feishu form", async () => {
    mocks.listIdentityProviders.mockResolvedValue([feishuProvider()]);
    const wrapper = await mountPage();

    expect(
      wrapper
        .findAll('a[href="/settings/feishu-link-preview"]')
        .map((link) => link.text().trim())
    ).toEqual(["Link previews"]);

    await wrapper
      .find('button[aria-label="Edit Feishu login"]')
      .trigger("click");
    await flushPromises();

    const formLinks = [
      ...(dialog()?.querySelectorAll<HTMLAnchorElement>(
        'a[href="/settings/feishu-link-preview"]'
      ) ?? []),
    ];
    expect(formLinks.map((link) => link.textContent?.trim())).toEqual([
      "Open Feishu link previews",
    ]);
    expect(document.querySelector("#idp-link-preview")).toBeNull();
    expect(dialog()?.textContent).toContain(
      "Link previews are enabled on the Feishu link previews page"
    );
  });

  it("starts a provider test through the server and leaves for the provider", async () => {
    const assign = vi.fn();
    const original = Object.getOwnPropertyDescriptor(window, "location");
    Object.defineProperty(window, "location", {
      configurable: true,
      value: { origin: window.location.origin, assign },
    });
    mocks.listIdentityProviders.mockResolvedValue([oauth2Provider()]);
    try {
      const wrapper = await mountPage();

      await wrapper
        .find('button[aria-label="Test connection for Acme SSO"]')
        .trigger("click");
      await flushPromises();

      expect(mocks.startIdentityProviderTest).toHaveBeenCalledWith(
        "idps/acme-sso"
      );
      expect(assign).toHaveBeenCalledWith(
        "https://idp.example.com/authorize?state=test"
      );
    } finally {
      if (original) {
        Object.defineProperty(window, "location", original);
      }
    }
  });
});
