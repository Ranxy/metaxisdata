import { mount } from "@vue/test-utils";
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
      { path: "/", name: "Home", component: Dummy },
      { path: "/login", name: "Login", component: Dummy },
      { path: "/reports", name: "Reports", component: Dummy },
      { path: "/share/:token", name: "SharedReport", component: Dummy },
    ],
  });
  await router.push("/share/7fJt0Q-token");
  await router.isReady();
  return mount(PublicLayout, {
    global: { plugins: [createPinia(), i18n, router] },
    slots: { default: "<div>report body</div>" },
  });
}

beforeEach(() => {
  setActivePinia(createPinia());
  i18n.global.locale.value = "en-US";
});

describe("PublicLayout", () => {
  // The reported bug: the sign-in button used to carry `redirect=<this link>`,
  // so a visitor whose browser still held a session asked to be sent to a login
  // form that then sent them back to the page they were already on. The router
  // dropped that as a duplicate navigation, and clicking did nothing.
  it("offers the workspace sign-in instead of the link the reader is already on", async () => {
    const wrapper = await mountLayout();

    expect(wrapper.find('header a[href="/login"]').exists()).toBe(true);
    expect(wrapper.find('header a[href*="redirect"]').exists()).toBe(false);
    wrapper.unmount();
  });
});
