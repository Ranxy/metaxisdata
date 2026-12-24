import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { OAuthAccountChoiceSchema } from "@/types/proto-es/v1/auth_service_pb";
import { ExternalProvider } from "@/types/proto-es/v1/external_account_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import OAuthAccountChoicePage from "./OAuthAccountChoicePage.vue";

const mocks = vi.hoisted(() => ({
  getOAuthAccountChoice: vi.fn(),
  createAccountFromOAuth: vi.fn(),
  cancelOAuthAccountChoice: vi.fn(),
  logout: vi.fn(),
  success: vi.fn(),
  info: vi.fn(),
}));

vi.mock("@/api/auth", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/auth")>()),
  getOAuthAccountChoice: mocks.getOAuthAccountChoice,
  createAccountFromOAuth: mocks.createAccountFromOAuth,
  cancelOAuthAccountChoice: mocks.cancelOAuthAccountChoice,
  logout: mocks.logout,
}));
vi.mock("@/lib/notify", () => ({
  notify: {
    success: mocks.success,
    info: mocks.info,
    error: vi.fn(),
    warning: vi.fn(),
  },
}));

const Dummy = { template: "<div />" };

function choice() {
  return create(OAuthAccountChoiceSchema, {
    token: "choice-token",
    provider: ExternalProvider.FEISHU,
    providerTitle: "Feishu login",
    displayName: "Ada Lovelace",
    email: "ada@example.com",
    redirect: "/reports",
  });
}

async function mountPage(path: string, authenticated = false) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: "/",
        name: "Home",
        component: Dummy,
        meta: { requiresAuth: true },
      },
      {
        path: "/login",
        name: "Login",
        component: Dummy,
        meta: { requiresAuth: false },
      },
      {
        path: "/reports",
        name: "Reports",
        component: Dummy,
        meta: { requiresAuth: true },
      },
      {
        path: "/linked-accounts",
        name: "LinkedAccounts",
        component: Dummy,
        meta: { requiresAuth: true },
      },
      {
        path: "/oauth/choose",
        name: "OAuthAccountChoice",
        component: Dummy,
        meta: { requiresAuth: false },
      },
      {
        path: "/oauth/choose/bind",
        name: "OAuthAccountBind",
        component: Dummy,
        meta: { requiresAuth: true },
      },
      {
        path: "/:pathMatch(.*)*",
        name: "NotFound",
        component: Dummy,
        meta: { requiresAuth: false },
      },
    ],
  });
  await router.push(path);
  await router.isReady();
  const pinia = createPinia();
  setActivePinia(pinia);
  if (authenticated) {
    const authStore = useAuthStore();
    authStore.user = create(UserSchema, {
      name: "users/1",
      title: "Ada Lovelace",
      email: "ada@example.com",
    });
    authStore.isAuthenticated = true;
  }
  const wrapper = mount(OAuthAccountChoicePage, {
    global: { plugins: [i18n, pinia, router] },
  });
  await flushPromises();
  return { wrapper, router };
}

function buttonText(wrapper: ReturnType<typeof mount>, text: string) {
  return wrapper
    .findAll("button")
    .find((button) => button.text().trim() === text);
}

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
  mocks.getOAuthAccountChoice.mockResolvedValue(choice());
  mocks.createAccountFromOAuth.mockResolvedValue({
    user: create(UserSchema, { name: "users/9", title: "Ada Lovelace" }),
    redirect: "/reports",
    emailGenerated: false,
  });
  mocks.cancelOAuthAccountChoice.mockResolvedValue(undefined);
  mocks.logout.mockResolvedValue(undefined);
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("OAuthAccountChoicePage", () => {
  it("shows the pending identity and sends an anonymous visitor to sign in before binding", async () => {
    const { wrapper, router } = await mountPage(
      "/oauth/choose?token=choice-token"
    );

    expect(mocks.getOAuthAccountChoice).toHaveBeenCalledWith("choice-token");
    const text = wrapper.text();
    expect(text).toContain("Feishu login");
    expect(text).toContain("Ada Lovelace");
    expect(text).toContain("ada@example.com");
    expect(buttonText(wrapper, "Create a new account")).toBeDefined();

    await buttonText(wrapper, "Bind to an existing account")?.trigger("click");
    await flushPromises();

    expect(router.currentRoute.value.name).toBe("Login");
    expect(router.currentRoute.value.query.redirect).toBe(
      "/oauth/choose/bind?token=choice-token"
    );
  });

  it("creates a new account and lands on the redirect", async () => {
    const { wrapper, router } = await mountPage(
      "/oauth/choose?token=choice-token"
    );

    await buttonText(wrapper, "Create a new account")?.trigger("click");
    await flushPromises();

    expect(mocks.createAccountFromOAuth).toHaveBeenCalledWith("choice-token");
    expect(router.currentRoute.value.name).toBe("Reports");
    expect(useAuthStore().isAuthenticated).toBe(true);
    expect(useAuthStore().user?.name).toBe("users/9");
    expect(mocks.info).not.toHaveBeenCalled();
  });

  it("tells the visitor when a placeholder email was generated", async () => {
    mocks.createAccountFromOAuth.mockResolvedValue({
      user: create(UserSchema, {
        name: "users/9",
        email: "oauth-feishu-abc@users.metaxisdata.invalid",
        emailGenerated: true,
      }),
      redirect: "/",
      emailGenerated: true,
    });
    const { wrapper } = await mountPage("/oauth/choose?token=choice-token");

    await buttonText(wrapper, "Create a new account")?.trigger("click");
    await flushPromises();

    expect(mocks.info).toHaveBeenCalledWith(
      "A placeholder email address was generated for the new account. Replace it in your profile when convenient."
    );
  });

  it("offers only binding to the current account when already signed in", async () => {
    const { wrapper, router } = await mountPage(
      "/oauth/choose?token=choice-token",
      true
    );

    expect(wrapper.text()).toContain("Signed in as Ada Lovelace");
    expect(buttonText(wrapper, "Create a new account")).toBeUndefined();
    expect(buttonText(wrapper, "Bind to an existing account")).toBeUndefined();

    await buttonText(wrapper, "Bind to this account")?.trigger("click");
    await flushPromises();

    expect(router.currentRoute.value.name).toBe("OAuthAccountBind");
    expect(router.currentRoute.value.query.token).toBe("choice-token");
  });

  it("reports an unusable link and offers retry and a way back", async () => {
    mocks.getOAuthAccountChoice.mockRejectedValue(new Error("expired"));
    const { wrapper, router } = await mountPage(
      "/oauth/choose?token=choice-token"
    );

    expect(wrapper.text()).toContain("This link cannot be used");
    expect(wrapper.text()).toContain(
      "Failed to load the pending account choice."
    );
    expect(buttonText(wrapper, "Try again")).toBeDefined();

    await buttonText(wrapper, "Back to sign in")?.trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.name).toBe("Login");
  });

  it("reports a missing token without retrying", async () => {
    const { wrapper } = await mountPage("/oauth/choose");

    expect(mocks.getOAuthAccountChoice).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain(
      "This account choice link is incomplete. Start the sign-in again."
    );
    expect(buttonText(wrapper, "Try again")).toBeUndefined();
  });

  it("cancels the pending choice and returns to sign-in", async () => {
    const { wrapper, router } = await mountPage(
      "/oauth/choose?token=choice-token"
    );

    await buttonText(wrapper, "Cancel")?.trigger("click");
    await flushPromises();

    expect(mocks.cancelOAuthAccountChoice).toHaveBeenCalledWith("choice-token");
    expect(router.currentRoute.value.name).toBe("Login");
  });

  it("shows an inline error when creating the account is refused", async () => {
    mocks.createAccountFromOAuth.mockRejectedValue(new Error("no admin"));
    const { wrapper, router } = await mountPage(
      "/oauth/choose?token=choice-token"
    );

    await buttonText(wrapper, "Create a new account")?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain("Failed to create the account.");
    expect(router.currentRoute.value.name).toBe("OAuthAccountChoice");
    expect(useAuthStore().isAuthenticated).toBe(false);
  });
});
