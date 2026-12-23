import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  CompleteOAuthResponseSchema,
  type OAuthAccountChoice,
  OAuthAccountChoiceSchema,
  OAuthConnectOutcomeSchema,
  OAuthLoginOutcomeSchema,
  OAuthTestOutcomeSchema,
} from "@/types/proto-es/v1/auth_service_pb";
import {
  ExternalAccountSchema,
  ExternalProvider,
} from "@/types/proto-es/v1/external_account_service_pb";
import { IdentityProviderUserInfoSchema } from "@/types/proto-es/v1/identity_types_pb";
import { type User, UserSchema } from "@/types/proto-es/v1/user_service_pb";
import LoginCallbackPage from "./LoginCallbackPage.vue";

const mocks = vi.hoisted(() => ({
  completeOAuth: vi.fn(),
  success: vi.fn(),
  info: vi.fn(),
}));

vi.mock("@/api/auth", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/auth")>()),
  completeOAuth: mocks.completeOAuth,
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

async function mountCallback(
  path: string,
  options: { authenticated?: boolean } = {}
) {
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
        path: "/settings/identity-providers",
        name: "IdentityProviderSettings",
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
  if (options.authenticated) {
    const authStore = useAuthStore();
    authStore.user = create(UserSchema, { name: "users/1", title: "Admin" });
    authStore.isAuthenticated = true;
  }
  const wrapper = mount(LoginCallbackPage, {
    global: { plugins: [i18n, pinia, router] },
  });
  await flushPromises();
  return { wrapper, router };
}

function loginOutcome(value: {
  user?: User;
  accountClaimed?: boolean;
  redirect?: string;
  accountChoice?: OAuthAccountChoice;
}) {
  return create(CompleteOAuthResponseSchema, {
    outcome: {
      case: "login",
      value: create(OAuthLoginOutcomeSchema, value),
    },
  });
}

function connectOutcome(redirect: string) {
  return create(CompleteOAuthResponseSchema, {
    outcome: {
      case: "connect",
      value: create(OAuthConnectOutcomeSchema, {
        externalAccount: create(ExternalAccountSchema, {
          name: "users/1/externalAccounts/acct-1",
          provider: ExternalProvider.FEISHU,
          displayName: "Ada",
        }),
        redirect,
      }),
    },
  });
}

function testOutcome() {
  return create(CompleteOAuthResponseSchema, {
    outcome: {
      case: "test",
      value: create(OAuthTestOutcomeSchema, {
        userInfo: create(IdentityProviderUserInfoSchema, {
          identifier: "ada@example.com",
          subject: "sub-1",
          displayName: "Ada",
          groups: ["engineering"],
          hasGroups: true,
        }),
      }),
    },
  });
}

function stubLocationReplace(replace: ReturnType<typeof vi.fn>) {
  const original = Object.getOwnPropertyDescriptor(window, "location");
  Object.defineProperty(window, "location", {
    configurable: true,
    value: { origin: window.location.origin, replace },
  });
  return () => {
    if (original) {
      Object.defineProperty(window, "location", original);
    }
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("LoginCallbackPage", () => {
  it("signs in from a login outcome and lands on the redirect", async () => {
    mocks.completeOAuth.mockResolvedValue(
      loginOutcome({
        user: create(UserSchema, { name: "users/1", title: "Ada" }),
        redirect: "/reports",
      })
    );
    const { router } = await mountCallback(
      "/oauth/callback?code=code-1&state=state-1"
    );

    expect(mocks.completeOAuth).toHaveBeenCalledWith("code-1", "state-1");
    expect(router.currentRoute.value.name).toBe("Reports");
    const authStore = useAuthStore();
    expect(authStore.isAuthenticated).toBe(true);
    expect(authStore.user?.name).toBe("users/1");
    expect(mocks.success).not.toHaveBeenCalled();
  });

  it("tells the visitor when the login claimed an existing account by email", async () => {
    mocks.completeOAuth.mockResolvedValue(
      loginOutcome({
        user: create(UserSchema, { name: "users/1", title: "Ada" }),
        accountClaimed: true,
        redirect: "/",
      })
    );
    const { router } = await mountCallback(
      "/oauth/callback?code=code-1&state=state-1"
    );

    expect(mocks.success).toHaveBeenCalledWith(
      "This account was matched to your existing account by email."
    );
    expect(router.currentRoute.value.name).toBe("Home");
  });

  it("sends an unmatched identity to the account choice page without a session", async () => {
    mocks.completeOAuth.mockResolvedValue(
      loginOutcome({
        accountChoice: create(OAuthAccountChoiceSchema, {
          token: "choice-token",
          provider: ExternalProvider.FEISHU,
          providerTitle: "Feishu",
          displayName: "Ada",
        }),
      })
    );
    const { router } = await mountCallback(
      "/oauth/callback?code=code-1&state=state-1"
    );

    expect(router.currentRoute.value.name).toBe("OAuthAccountChoice");
    expect(router.currentRoute.value.query.token).toBe("choice-token");
    expect(useAuthStore().isAuthenticated).toBe(false);
  });

  it("lands a connect outcome on the linked accounts page", async () => {
    mocks.completeOAuth.mockResolvedValue(connectOutcome("/linked-accounts"));
    const { router } = await mountCallback(
      "/oauth/callback?code=code-1&state=state-1"
    );

    expect(router.currentRoute.value.name).toBe("LinkedAccounts");
    expect(mocks.success).toHaveBeenCalledWith("The account is connected.");
  });

  it("shows a provider test identity without changing the session", async () => {
    mocks.completeOAuth.mockResolvedValue(testOutcome());
    const { wrapper, router } = await mountCallback(
      "/oauth/callback?code=code-1&state=state-1"
    );

    const text = wrapper.text();
    expect(text).toContain("Identity provider test succeeded");
    expect(text).toContain("ada@example.com");
    expect(text).toContain("sub-1");
    expect(text).toContain("Ada");
    expect(text).toContain("engineering");
    expect(useAuthStore().isAuthenticated).toBe(false);

    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Back to identity providers")
      ?.trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.name).toBe("IdentityProviderSettings");
  });

  it("reports a missing code or state and offers a way back to sign in", async () => {
    const { wrapper, router } = await mountCallback("/oauth/callback");

    expect(mocks.completeOAuth).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain(
      "This sign-in link is invalid or has already been used. Start again from the sign-in page."
    );

    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Back to sign in")
      ?.trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.name).toBe("Login");
  });

  it("reports the provider's own error query instead of exchanging a code", async () => {
    const { wrapper } = await mountCallback(
      "/oauth/callback?error=access_denied&error_description=User%20denied"
    );

    expect(mocks.completeOAuth).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain(
      "The identity provider reported: User denied"
    );
  });

  it("shows a failed exchange and offers only the sign-in return to a visitor without a session", async () => {
    mocks.completeOAuth.mockRejectedValue(new Error("boom"));
    const { wrapper, router } = await mountCallback(
      "/oauth/callback?code=code-1&state=state-1"
    );

    expect(wrapper.text()).toContain("Sign-in failed");
    // A non-Connect failure falls back to the operation's own sentence.
    expect(wrapper.text()).toContain(
      "The identity provider flow could not be completed."
    );
    // The callback is public, so an anonymous visitor sees only the sign-in
    // return; there is no settings link to offer.
    expect(
      wrapper
        .findAll("button")
        .some((button) => button.text() === "Back to identity providers")
    ).toBe(false);

    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Back to sign in")
      ?.trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.name).toBe("Login");
  });

  it("offers a signed-in administrator a way back to identity providers after a failed test", async () => {
    mocks.completeOAuth.mockRejectedValue(new Error("boom"));
    const { wrapper, router } = await mountCallback(
      "/oauth/callback?code=code-1&state=state-1",
      { authenticated: true }
    );

    expect(wrapper.text()).toContain("Sign-in failed");
    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Back to identity providers")
      ?.trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.name).toBe("IdentityProviderSettings");
  });

  it("loads a server redirect (MCP authorize) with a full navigation", async () => {
    mocks.completeOAuth.mockResolvedValue(
      loginOutcome({
        user: create(UserSchema, { name: "users/1", title: "Ada" }),
        redirect: "/oauth/authorize?client_id=x",
      })
    );
    const replace = vi.fn();
    const restore = stubLocationReplace(replace);
    try {
      await mountCallback("/oauth/callback?code=code-1&state=state-1");
      expect(replace).toHaveBeenCalledWith("/oauth/authorize?client_id=x");
    } finally {
      restore();
    }
  });
});
