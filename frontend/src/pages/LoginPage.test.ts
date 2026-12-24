import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import {
  LoginResponseSchema,
  OAuthIntent,
} from "@/types/proto-es/v1/auth_service_pb";
import {
  IdentityProviderSchema,
  IdentityProviderType,
} from "@/types/proto-es/v1/identity_provider_service_pb";
import LoginPage from "./LoginPage.vue";

const mocks = vi.hoisted(() => ({
  login: vi.fn(),
  startOAuth: vi.fn(),
  getWorkspaceProfileSetting: vi.fn(),
  listIdentityProviders: vi.fn(),
}));

vi.mock("@/api/auth", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/auth")>()),
  login: mocks.login,
  startOAuth: mocks.startOAuth,
}));

// The two reads the page makes on mount. A workspace with no identity providers
// keeps the form on the password path, which is the one under test.
vi.mock("@/api/setting", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/setting")>()),
  getWorkspaceProfileSetting: mocks.getWorkspaceProfileSetting,
}));

vi.mock("@/api/identity-provider", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/identity-provider")>()),
  listIdentityProviders: mocks.listIdentityProviders,
}));

const Dummy = { template: "<div />" };

async function signIn(path: string) {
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
        path: "/share/:token",
        name: "SharedReport",
        component: Dummy,
        meta: { requiresAuth: false },
      },
    ],
  });
  await router.push(path);
  await router.isReady();

  const wrapper = mount(LoginPage, {
    global: { plugins: [createPinia(), i18n, router] },
  });
  await flushPromises();

  await wrapper
    .get('input[autocomplete="username"]')
    .setValue("ada@example.com");
  await wrapper
    .get('input[autocomplete="current-password"]')
    .setValue("secret");
  await wrapper.get("form").trigger("submit");
  await flushPromises();

  const landed = router.currentRoute.value;
  wrapper.unmount();
  return landed;
}

beforeEach(() => {
  vi.clearAllMocks();
  setActivePinia(createPinia());
  i18n.global.locale.value = "en-US";
  mocks.login.mockResolvedValue(create(LoginResponseSchema, {}));
  mocks.startOAuth.mockResolvedValue({
    authorizationUrl: "https://idp.example.com/authorize?state=abc",
  });
  mocks.getWorkspaceProfileSetting.mockResolvedValue({ disallowSignup: false });
  mocks.listIdentityProviders.mockResolvedValue([]);
});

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

async function mountLogin(path: string) {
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
    ],
  });
  await router.push(path);
  await router.isReady();
  const wrapper = mount(LoginPage, {
    global: { plugins: [createPinia(), i18n, router] },
  });
  await flushPromises();
  return { wrapper, router };
}

describe("LoginPage", () => {
  // The reported bug: a saved `/login?redirect=/share/<token>` link (the public
  // page's own sign-in carried one before this fix) landed the reader back on the
  // read-only copy, which still offered to sign them in — the sign-in looked like
  // it had done nothing.
  it("lands a redirect to a public page on the workspace default", async () => {
    const landed = await signIn("/login?redirect=/share/7fJt0Q-token");

    expect(mocks.login).toHaveBeenCalledWith("ada@example.com", "secret");
    expect(landed.name).toBe("Home");
  });

  // The rule must not swallow a destination the session was asked for.
  it("still reaches a destination that needs the session", async () => {
    const landed = await signIn("/login?redirect=/reports");

    expect(landed.name).toBe("Reports");
  });

  it("starts the server-side OAuth flow for a provider and passes the redirect", async () => {
    mocks.listIdentityProviders.mockResolvedValue([
      create(IdentityProviderSchema, {
        name: "idps/acme",
        title: "Acme SSO",
        type: IdentityProviderType.OAUTH2,
      }),
    ]);
    const assign = vi.fn();
    const restore = stubLocation(assign);
    try {
      const { wrapper } = await mountLogin("/login?redirect=/reports");

      const button = wrapper
        .findAll("button")
        .find((candidate) =>
          candidate.text().includes("Continue with Acme SSO")
        );
      expect(button).toBeDefined();
      await button?.trigger("click");
      await flushPromises();

      expect(mocks.startOAuth).toHaveBeenCalledWith(
        "idps/acme",
        OAuthIntent.OAUTH_INTENT_LOGIN,
        "/reports"
      );
      expect(assign).toHaveBeenCalledWith(
        "https://idp.example.com/authorize?state=abc"
      );
      expect(mocks.login).not.toHaveBeenCalled();
      wrapper.unmount();
    } finally {
      restore();
    }
  });

  it("starts the flow from a ?sso= link and drops the one-shot parameter", async () => {
    mocks.listIdentityProviders.mockResolvedValue([
      create(IdentityProviderSchema, {
        name: "idps/acme",
        title: "Acme SSO",
        type: IdentityProviderType.FEISHU,
      }),
    ]);
    const assign = vi.fn();
    const restore = stubLocation(assign);
    try {
      const { wrapper, router } = await mountLogin(
        "/login?sso=idps/acme&redirect=/reports"
      );

      expect(mocks.startOAuth).toHaveBeenCalledWith(
        "idps/acme",
        OAuthIntent.OAUTH_INTENT_LOGIN,
        "/reports"
      );
      expect(router.currentRoute.value.query).not.toHaveProperty("sso");
      wrapper.unmount();
    } finally {
      restore();
    }
  });
});
