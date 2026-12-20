import { flushPromises, mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import { defineComponent, h, type Ref, ref } from "vue";
import {
  createMemoryHistory,
  createRouter,
  type Router,
  RouterView,
} from "vue-router";
import {
  type UnsavedChangesGuard,
  useUnsavedChangesGuard,
} from "./useUnsavedChangesGuard";

let guard!: UnsavedChangesGuard;
let dirty!: Ref<boolean>;

async function mountGuard(initialDirty = true) {
  dirty = ref(initialDirty);
  const Page = defineComponent({
    setup() {
      dirty = ref(initialDirty);
      guard = useUnsavedChangesGuard(() => dirty.value);
      return () => h("div", "page");
    },
  });
  const Other = defineComponent({
    setup: () => () => h("div", "other"),
  });
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/a", component: Page },
      { path: "/b", component: Other },
    ],
  });
  await router.push("/a");
  await router.isReady();
  const wrapper = mount(RouterView, { global: { plugins: [router] } });
  await flushPromises();
  return { router, wrapper };
}

function navigate(router: Router, path: string) {
  return router.push(path);
}

describe("useUnsavedChangesGuard", () => {
  it("lets a clean form navigate away", async () => {
    const { router } = await mountGuard(false);

    await navigate(router, "/b");

    expect(router.currentRoute.value.path).toBe("/b");
    expect(guard.open.value).toBe(false);
  });

  it("pauses a route change while dirty and permits it on discard", async () => {
    const { router } = await mountGuard();

    const navigation = navigate(router, "/b");
    await flushPromises();

    expect(guard.open.value).toBe(true);
    expect(router.currentRoute.value.path).toBe("/a");

    guard.leave();
    await navigation;

    expect(guard.open.value).toBe(false);
    expect(router.currentRoute.value.path).toBe("/b");
  });

  it("cancels the route change when the user keeps editing", async () => {
    const { router } = await mountGuard();

    const navigation = navigate(router, "/b");
    await flushPromises();
    guard.stay();
    await navigation;

    expect(guard.open.value).toBe(false);
    expect(router.currentRoute.value.path).toBe("/a");
  });

  it("runs a reload action immediately when clean", async () => {
    const { router } = await mountGuard(false);
    const reload = vi.fn();

    guard.request(reload);
    guard.request();

    expect(reload).toHaveBeenCalledTimes(1);
    expect(guard.open.value).toBe(false);
    expect(router.currentRoute.value.path).toBe("/a");
  });

  it("asks before discarding a dirty draft for an in-place action", async () => {
    const { router } = await mountGuard();
    const reload = vi.fn();

    guard.request(reload);
    expect(guard.open.value).toBe(true);
    expect(reload).not.toHaveBeenCalled();

    guard.stay();
    expect(guard.open.value).toBe(false);
    expect(reload).not.toHaveBeenCalled();

    guard.request(reload);
    guard.leave();
    expect(reload).toHaveBeenCalledTimes(1);
    expect(router.currentRoute.value.path).toBe("/a");
  });

  it("can open and dismiss the prompt without a pending action", async () => {
    await mountGuard();

    guard.request();
    expect(guard.open.value).toBe(true);
    guard.stay();
    expect(guard.open.value).toBe(false);

    guard.request();
    guard.leave();
    expect(guard.open.value).toBe(false);
  });

  it("warns the browser before unload only while dirty", async () => {
    const { wrapper } = await mountGuard();

    const dirtyEvent = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(dirtyEvent);
    expect(dirtyEvent.defaultPrevented).toBe(true);

    dirty.value = false;
    const cleanEvent = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(cleanEvent);
    expect(cleanEvent.defaultPrevented).toBe(false);

    wrapper.unmount();
    const afterUnmount = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(afterUnmount);
    expect(afterUnmount.defaultPrevented).toBe(false);
  });
});
