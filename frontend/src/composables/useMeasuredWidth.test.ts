import { mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import { defineComponent, ref } from "vue";
import { useMeasuredWidth } from "./useMeasuredWidth";

/**
 * Mounts a component that owns the composable, because it registers lifecycle
 * hooks. jsdom lays nothing out, so the container's width is a getter this
 * helper installs after mount (which is also why the first frame keeps the
 * fallback).
 */
function mountMeasured(fallbackWidth: number) {
  const container = ref<HTMLElement | null>(null);
  let measured: ReturnType<typeof useMeasuredWidth> | undefined;
  const wrapper = mount(
    defineComponent({
      setup() {
        measured = useMeasuredWidth(container, fallbackWidth);
        return {
          setContainer: (el: Element | null) => {
            container.value = el as HTMLElement | null;
          },
        };
      },
      template: '<div data-test="container" :ref="setContainer" />',
    })
  );
  const element = wrapper.get('[data-test="container"]').element as HTMLElement;
  const setWidth = (clientWidth: number) =>
    Object.defineProperty(element, "clientWidth", {
      configurable: true,
      get: () => clientWidth,
    });
  return {
    wrapper,
    measured: measured as ReturnType<typeof useMeasuredWidth>,
    setWidth,
  };
}

describe("useMeasuredWidth", () => {
  const originalResizeObserver = globalThis.ResizeObserver;

  afterEach(() => {
    globalThis.ResizeObserver = originalResizeObserver;
    vi.restoreAllMocks();
  });

  it("keeps the fallback until the container has a width, then adopts it", () => {
    const { measured, setWidth } = mountMeasured(720);
    expect(measured.width.value).toBe(720);

    setWidth(1280);
    measured.measure();
    expect(measured.width.value).toBe(1280);
  });

  it("keeps the fallback while the container reports no width", () => {
    const { measured, setWidth } = mountMeasured(640);
    setWidth(0);
    measured.measure();
    expect(measured.width.value).toBe(640);
  });

  it("re-measures through the resize observer and stops on unmount", () => {
    const observe = vi.fn();
    const disconnect = vi.fn();
    let notify: (() => void) | undefined;
    globalThis.ResizeObserver = class {
      constructor(callback: () => void) {
        notify = callback;
      }
      observe = observe;
      disconnect = disconnect;
      unobserve = vi.fn();
    } as unknown as typeof ResizeObserver;

    const { wrapper, measured, setWidth } = mountMeasured(720);
    expect(observe).toHaveBeenCalledOnce();

    setWidth(900);
    notify?.();
    expect(measured.width.value).toBe(900);

    window.dispatchEvent(new Event("resize"));
    expect(measured.width.value).toBe(900);

    wrapper.unmount();
    expect(disconnect).toHaveBeenCalledOnce();

    // The window listener is gone too: a resize after unmount must not write to
    // a state nobody owns.
    setWidth(1200);
    window.dispatchEvent(new Event("resize"));
    expect(measured.width.value).toBe(900);
  });
});
