import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  FieldMappingSchema,
  IdentityProviderConfigSchema,
  IdentityProviderSchema,
  IdentityProviderType,
  OAuth2AuthStyle,
  OAuth2IdentityProviderConfigSchema,
} from "@/types/proto-es/v1/identity_provider_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import IdentityProviderSettingsPage from "./IdentityProviderSettingsPage.vue";

const mocks = vi.hoisted(() => ({
  listIdentityProviders: vi.fn(),
  listIdentityProviderBindings: vi.fn(),
  createIdentityProvider: vi.fn(),
  updateIdentityProvider: vi.fn(),
  deleteIdentityProvider: vi.fn(),
  deleteIdentityProviderBinding: vi.fn(),
  startSSOLogin: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}));

vi.mock("@/api/identity-provider", () => ({
  listIdentityProviders: mocks.listIdentityProviders,
  listIdentityProviderBindings: mocks.listIdentityProviderBindings,
  createIdentityProvider: mocks.createIdentityProvider,
  updateIdentityProvider: mocks.updateIdentityProvider,
  deleteIdentityProvider: mocks.deleteIdentityProvider,
  deleteIdentityProviderBinding: mocks.deleteIdentityProviderBinding,
  identityProviderId: (name: string) =>
    name.startsWith("idps/") ? name.slice("idps/".length) : name,
}));
vi.mock("@/composables/useSSOLogin", () => ({
  useSSOLogin: () => ({
    isStarting: false,
    start: mocks.startSSOLogin,
  }),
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

function provider() {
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

async function mountPage() {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/1",
    permissions: PERMISSIONS,
  });
  const wrapper = mount(IdentityProviderSettingsPage, {
    global: { plugins: [i18n, pinia] },
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
  mocks.listIdentityProviders.mockResolvedValue([]);
  mocks.listIdentityProviderBindings.mockResolvedValue([]);
  mocks.updateIdentityProvider.mockImplementation(
    async (value: unknown) => value
  );
  mocks.createIdentityProvider.mockImplementation(
    async (_id: string, value: unknown) => value
  );
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("IdentityProviderSettingsPage", () => {
  it("renders every missing field inline, focuses the first one, and does not toast", async () => {
    const wrapper = await mountPage();
    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Create identity provider")
      ?.trigger("click");
    await flushPromises();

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
    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Create identity provider")
      ?.trigger("click");
    await flushPromises();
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
    mocks.listIdentityProviders.mockResolvedValue([provider()]);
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
});
