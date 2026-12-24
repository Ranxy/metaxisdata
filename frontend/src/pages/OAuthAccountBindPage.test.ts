import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { OAuthAccountChoiceSchema } from "@/types/proto-es/v1/auth_service_pb";
import {
  ExternalAccountSchema,
  ExternalProvider,
} from "@/types/proto-es/v1/external_account_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import OAuthAccountBindPage from "./OAuthAccountBindPage.vue";

const mocks = vi.hoisted(() => ({
  getOAuthAccountChoice: vi.fn(),
  bindOAuthAccountToExisting: vi.fn(),
  cancelOAuthAccountChoice: vi.fn(),
  logout: vi.fn(),
  success: vi.fn(),
}));

vi.mock("@/api/auth", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/auth")>()),
  getOAuthAccountChoice: mocks.getOAuthAccountChoice,
  bindOAuthAccountToExisting: mocks.bindOAuthAccountToExisting,
  cancelOAuthAccountChoice: mocks.cancelOAuthAccountChoice,
  logout: mocks.logout,
}));
vi.mock("@/lib/notify", () => ({
  notify: {
    success: mocks.success,
    info: vi.fn(),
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

async function mountPage(path = "/oauth/choose/bind?token=choice-token") {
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
  const authStore = useAuthStore();
  authStore.user = create(UserSchema, {
    name: "users/1",
    title: "Grace Hopper",
    email: "grace@example.com",
  });
  authStore.isAuthenticated = true;
  const wrapper = mount(OAuthAccountBindPage, {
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
  mocks.bindOAuthAccountToExisting.mockResolvedValue({
    externalAccount: create(ExternalAccountSchema, {
      name: "users/1/externalAccounts/acct-1",
      provider: ExternalProvider.FEISHU,
      displayName: "Ada Lovelace",
    }),
    redirect: "/reports",
  });
  mocks.cancelOAuthAccountChoice.mockResolvedValue(undefined);
  mocks.logout.mockResolvedValue(undefined);
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("OAuthAccountBindPage", () => {
  it("shows the current and pending accounts and binds on confirmation", async () => {
    const { wrapper, router } = await mountPage();

    expect(mocks.getOAuthAccountChoice).toHaveBeenCalledWith("choice-token");
    const text = wrapper.text();
    expect(text).toContain("Grace Hopper");
    expect(text).toContain("grace@example.com");
    expect(text).toContain("Feishu login");
    expect(text).toContain("Ada Lovelace");
    expect(text).toContain("ada@example.com");

    await buttonText(wrapper, "Bind to this account")?.trigger("click");
    await flushPromises();

    expect(mocks.bindOAuthAccountToExisting).toHaveBeenCalledWith(
      "choice-token"
    );
    expect(mocks.success).toHaveBeenCalledWith(
      "Ada Lovelace is now bound to your account."
    );
    expect(router.currentRoute.value.name).toBe("Reports");
  });

  it("keeps the page open with an inline error when the bind is refused", async () => {
    mocks.bindOAuthAccountToExisting.mockRejectedValue(new Error("conflict"));
    const { wrapper, router } = await mountPage();

    await buttonText(wrapper, "Bind to this account")?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain("Failed to bind the account.");
    expect(router.currentRoute.value.name).toBe("OAuthAccountBind");
  });

  it("signs out and returns to the bind page after signing in with another account", async () => {
    const { wrapper, router } = await mountPage();

    await buttonText(wrapper, "Use another account")?.trigger("click");
    await flushPromises();

    expect(mocks.logout).toHaveBeenCalled();
    expect(useAuthStore().isAuthenticated).toBe(false);
    expect(router.currentRoute.value.name).toBe("Login");
    expect(router.currentRoute.value.query.redirect).toBe(
      "/oauth/choose/bind?token=choice-token"
    );
  });

  it("cancels the pending choice and returns to linked accounts", async () => {
    const { wrapper, router } = await mountPage();

    await buttonText(wrapper, "Cancel")?.trigger("click");
    await flushPromises();

    expect(mocks.cancelOAuthAccountChoice).toHaveBeenCalledWith("choice-token");
    expect(router.currentRoute.value.name).toBe("LinkedAccounts");
  });

  it("reports an unusable link and offers retry and a way back", async () => {
    mocks.getOAuthAccountChoice.mockRejectedValue(new Error("expired"));
    const { wrapper, router } = await mountPage();

    expect(wrapper.text()).toContain("This link cannot be used");
    expect(wrapper.text()).toContain(
      "Failed to load the pending account choice."
    );

    await buttonText(wrapper, "Back to linked accounts")?.trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.name).toBe("LinkedAccounts");
  });

  it("falls back to linked accounts when the bind returns no redirect", async () => {
    mocks.bindOAuthAccountToExisting.mockResolvedValue({
      externalAccount: create(ExternalAccountSchema, {
        name: "users/1/externalAccounts/acct-1",
        provider: ExternalProvider.FEISHU,
        displayName: "Ada Lovelace",
      }),
      redirect: "",
    });
    const { wrapper, router } = await mountPage();

    await buttonText(wrapper, "Bind to this account")?.trigger("click");
    await flushPromises();

    expect(router.currentRoute.value.name).toBe("LinkedAccounts");
  });
});
