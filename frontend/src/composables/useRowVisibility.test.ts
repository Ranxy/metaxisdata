import { mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import { defineComponent, nextTick, ref } from "vue";
import { type RowVisibility, useRowVisibility } from "./useRowVisibility";

interface FakeObserverInstance {
  root: Element | Document | null;
  rootMargin: string;
  callback: IntersectionObserverCallback;
  observed: Element[];
  disconnected: number;
}

let instances: FakeObserverInstance[] = [];

class FakeIntersectionObserver {
  private readonly instance: FakeObserverInstance;
  constructor(
    callback: IntersectionObserverCallback,
    options?: IntersectionObserverInit
  ) {
    this.instance = {
      root: options?.root ?? null,
      rootMargin: options?.rootMargin ?? "",
      callback,
      observed: [],
      disconnected: 0,
    };
    instances.push(this.instance);
  }
  observe = (element: Element) => {
    this.instance.observed.push(element);
  };
  unobserve = () => undefined;
  disconnect = () => {
    this.instance.disconnected += 1;
  };
  takeRecords = () => [];
}

function mountVisibility(options: {
  root: () => HTMLElement | null;
  enabled: () => boolean;
  onVisible: (seqs: bigint[]) => void;
  rootMargin?: string;
}) {
  let visibility: RowVisibility | undefined;
  const wrapper = mount(
    defineComponent({
      setup() {
        visibility = useRowVisibility(options);
        return () => null;
      },
    })
  );
  return { wrapper, visibility: visibility as RowVisibility };
}

function report(instance: FakeObserverInstance, element: Element): void {
  instance.callback(
    [{ isIntersecting: true, target: element } as IntersectionObserverEntry],
    {} as IntersectionObserver
  );
}

describe("useRowVisibility", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("watches nothing until the pane has landed", async () => {
    instances = [];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    const enabled = ref(false);
    const root = ref<HTMLElement | null>(null);
    const onVisible = vi.fn();
    const { wrapper, visibility } = mountVisibility({
      root: () => root.value,
      enabled: () => enabled.value,
      onVisible,
    });
    const element = document.createElement("div");

    visibility.observe(element, 5n);
    await nextTick();
    expect(instances).toHaveLength(0);

    // The landing finished and the pane exists: the row mounted earlier is
    // watched now, without the caller re-registering it.
    root.value = document.createElement("div");
    enabled.value = true;
    await nextTick();

    expect(instances).toHaveLength(1);
    expect(instances[0].root).toBe(root.value);
    expect(instances[0].observed).toEqual([element]);

    report(instances[0], element);
    expect(onVisible).toHaveBeenCalledWith([5n]);
    wrapper.unmount();
  });

  it("reports each seq once and never moves backwards", async () => {
    instances = [];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    const root = ref<HTMLElement | null>(document.createElement("div"));
    const onVisible = vi.fn();
    const { wrapper, visibility } = mountVisibility({
      root: () => root.value,
      enabled: () => true,
      onVisible,
    });
    const first = document.createElement("div");
    const second = document.createElement("div");
    visibility.observe(first, 5n);
    visibility.observe(second, 8n);
    const observer = instances[0];

    report(observer, second);
    expect(onVisible).toHaveBeenLastCalledWith([8n]);

    report(observer, first);
    expect(onVisible).toHaveBeenCalledTimes(1);

    // A row scrolled away and back is not new again.
    report(observer, second);
    expect(onVisible).toHaveBeenCalledTimes(1);

    report(observer, first);
    expect(onVisible).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });

  it("reports a batch of rows that scrolled into view together", () => {
    instances = [];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    const root = ref<HTMLElement | null>(document.createElement("div"));
    const onVisible = vi.fn();
    const { wrapper, visibility } = mountVisibility({
      root: () => root.value,
      enabled: () => true,
      onVisible,
    });
    const first = document.createElement("div");
    const second = document.createElement("div");
    visibility.observe(first, 3n);
    visibility.observe(second, 7n);

    instances[0].callback(
      [
        {
          isIntersecting: true,
          target: second,
        } as unknown as IntersectionObserverEntry,
        {
          isIntersecting: true,
          target: first,
        } as unknown as IntersectionObserverEntry,
      ],
      {} as IntersectionObserver
    );

    expect(onVisible).toHaveBeenCalledTimes(1);
    expect(onVisible).toHaveBeenCalledWith([7n, 3n]);
    wrapper.unmount();
  });

  it("stops watching while the landing gate is closed", async () => {
    instances = [];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    const enabled = ref(true);
    const root = ref<HTMLElement | null>(document.createElement("div"));
    const onVisible = vi.fn();
    const { wrapper, visibility } = mountVisibility({
      root: () => root.value,
      enabled: () => enabled.value,
      onVisible,
    });
    visibility.observe(document.createElement("div"), 1n);
    const observer = instances[0];

    enabled.value = false;
    await nextTick();

    expect(observer.disconnected).toBe(1);
    expect(instances).toHaveLength(1);
    // Nothing is reported once the gate closes, even if an entry was in flight.
    visibility.observe(document.createElement("div"), 2n);
    expect(onVisible).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("ignores a row that left the viewport or the window", async () => {
    instances = [];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    const root = ref<HTMLElement | null>(document.createElement("div"));
    const onVisible = vi.fn();
    const { wrapper, visibility } = mountVisibility({
      root: () => root.value,
      enabled: () => true,
      onVisible,
    });
    const element = document.createElement("div");
    visibility.observe(element, 3n);
    const observer = instances[0];

    observer.callback(
      [
        {
          isIntersecting: false,
          target: element,
        } as unknown as IntersectionObserverEntry,
      ],
      {} as IntersectionObserver
    );
    // A windowed row that unmounted is no longer reported, even if an entry for
    // it is still delivered.
    visibility.unobserve(element);
    report(observer, element);

    expect(onVisible).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("re-establishes the observer when the pane is replaced", async () => {
    instances = [];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    const root = ref<HTMLElement | null>(document.createElement("div"));
    const onVisible = vi.fn();
    const { wrapper, visibility } = mountVisibility({
      root: () => root.value,
      enabled: () => true,
      onVisible,
    });
    const element = document.createElement("div");
    visibility.observe(element, 1n);
    const first = instances[0];

    root.value = document.createElement("div");
    await nextTick();

    expect(instances).toHaveLength(2);
    expect(first.disconnected).toBe(1);
    expect(instances[1].observed).toEqual([element]);
    wrapper.unmount();
  });

  it("uses the configured bottom margin", async () => {
    instances = [];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    const root = ref<HTMLElement | null>(document.createElement("div"));
    const { wrapper, visibility } = mountVisibility({
      root: () => root.value,
      enabled: () => true,
      onVisible: vi.fn(),
      rootMargin: "0px",
    });

    visibility.observe(document.createElement("div"), 1n);

    expect(instances[0].rootMargin).toBe("0px");
    wrapper.unmount();
  });

  it("is inert where the platform has no IntersectionObserver", async () => {
    vi.stubGlobal("IntersectionObserver", undefined);
    const root = ref<HTMLElement | null>(document.createElement("div"));
    const onVisible = vi.fn();
    const { wrapper, visibility } = mountVisibility({
      root: () => root.value,
      enabled: () => true,
      onVisible,
    });

    expect(() =>
      visibility.observe(document.createElement("div"), 1n)
    ).not.toThrow();
    visibility.unobserve(document.createElement("div"));
    expect(onVisible).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("stops observing when its component unmounts", async () => {
    instances = [];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    const root = ref<HTMLElement | null>(document.createElement("div"));
    const { wrapper, visibility } = mountVisibility({
      root: () => root.value,
      enabled: () => true,
      onVisible: vi.fn(),
    });
    visibility.observe(document.createElement("div"), 1n);

    wrapper.unmount();

    expect(instances[0].disconnected).toBe(1);
  });
});
