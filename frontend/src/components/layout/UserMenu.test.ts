import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import UserMenu from "./UserMenu.vue";

// The dropdown's content is teleported out of the component and only rendered
// while the menu is open, so the assertions read the document, not the wrapper.
async function openUserMenu() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: "/connected-apps",
        name: "ConnectedApps",
        component: { template: "<div />" },
      },
      {
        path: "/linked-im-accounts",
        name: "LinkedImAccounts",
        component: { template: "<div />" },
      },
      { path: "/:pathMatch(.*)*", component: { template: "<div />" } },
    ],
  });
  await router.push("/");
  await router.isReady();
  const wrapper = mount(UserMenu, {
    attachTo: document.body,
    global: { plugins: [router, i18n] },
  });
  await wrapper.find("button").trigger("click");
  await new Promise((resolve) => setTimeout(resolve, 0));
  return { wrapper, router };
}

describe("UserMenu", () => {
  beforeEach(() => {
    localStorage.clear();
    setActivePinia(createPinia());
  });

  afterEach(() => {
    document.body.innerHTML = "";
    vi.unstubAllGlobals();
  });

  it("shows the server's version, commit and build time", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() =>
        Promise.resolve({
          ok: true,
          json: () =>
            Promise.resolve({
              version: "v1.2.3",
              git_commit: "abcdef0123456789abcdef0123456789abcdef01",
              build_time: "2025-10-09T00:00:00Z",
            }),
        })
      )
    );

    const { wrapper } = await openUserMenu();
    const menu = document.body.textContent ?? "";

    expect(menu).toContain("Version: v1.2.3");
    expect(menu).toContain("Commit: abcdef01");
    expect(menu).toContain("Build time: 2025-10-09T00:00:00Z");
    wrapper.unmount();
  });

  it("renders no build metadata when the server does not answer", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.reject(new Error("offline")))
    );

    const { wrapper } = await openUserMenu();

    expect(document.body.textContent ?? "").not.toContain("Version:");
    wrapper.unmount();
  });

  // Connected apps is an account control: every signed-in user manages their own,
  // so the entry carries no permission gate.
  it("opens the connected apps page from the avatar menu", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.reject(new Error("offline")))
    );

    const { wrapper, router } = await openUserMenu();
    expect(document.body.textContent ?? "").toContain("Connected apps");

    const item = Array.from(
      document.body.querySelectorAll('[role="menuitem"]')
    ).find((candidate) => candidate.textContent?.includes("Connected apps"));
    (item as HTMLElement | undefined)?.click();
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(router.currentRoute.value.name).toBe("ConnectedApps");
    wrapper.unmount();
  });

  // Linked IM accounts is the other account control every signed-in user owns,
  // so it sits beside Connected apps with no permission gate either.
  it("opens the linked IM accounts page from the avatar menu", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.reject(new Error("offline")))
    );

    const { wrapper, router } = await openUserMenu();
    expect(document.body.textContent ?? "").toContain("Linked IM accounts");

    const item = Array.from(
      document.body.querySelectorAll('[role="menuitem"]')
    ).find((candidate) =>
      candidate.textContent?.includes("Linked IM accounts")
    );
    (item as HTMLElement | undefined)?.click();
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(router.currentRoute.value.name).toBe("LinkedImAccounts");
    wrapper.unmount();
  });
});
