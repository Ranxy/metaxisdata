import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import PublicLayout from "./PublicLayout.vue";

const Dummy = { template: "<div />" };

async function mountLayout() {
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
  await router.push("/share/7fJt0Q-token");
  await router.isReady();
  const wrapper = mount(PublicLayout, {
    global: { plugins: [createPinia(), i18n, router] },
    slots: { default: "<div>report body</div>" },
  });
  return { wrapper, router };
}

beforeEach(() => {
  setActivePinia(createPinia());
  i18n.global.locale.value = "en-US";
});

describe("PublicLayout", () => {
  // The reported bug: the sign-in button carried `redirect=<this link>`, so a
  // visitor whose browser still held a session was sent to a login form that
  // then sent them back to the page they were already on; the router dropped that
  // as a duplicate navigation and clicking appeared to do nothing.
  it("signs the reader in to the workspace instead of back to this link", async () => {
    const { wrapper, router } = await mountLayout();

    await wrapper.get('header a[href="/login"]').trigger("click");
    await flushPromises();

    expect(router.currentRoute.value.name).toBe("Login");
    expect(router.currentRoute.value.query.redirect).toBeUndefined();
    wrapper.unmount();
  });
});
