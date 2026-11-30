import { mount, type VueWrapper } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, nextTick, type Ref, ref } from "vue";
import { useWindowedRows, type WindowedRows } from "./useWindowedRows";

/** Mirrors the composable's fallback for a row that has never mounted. */
const DEFAULT_ROW_HEIGHT = 96;
const ROW_HEIGHT = 120;

/**
 * jsdom implements neither layout nor ResizeObserver, and the composable only
 * engages once an observer reports a real height. This stub lets a test deliver
 * that measurement — and a later row growth — without replacing the code under
 * test.
 */
class FakeResizeObserver {
  static instances: FakeResizeObserver[] = [];

  readonly targets = new Set<Element>();
  disconnected = false;
  private readonly callback: ResizeObserverCallback;

  constructor(callback: ResizeObserverCallback) {
    this.callback = callback;
    FakeResizeObserver.instances.push(this);
  }

  observe(target: Element): void {
    this.targets.add(target);
  }

  unobserve(target: Element): void {
    this.targets.delete(target);
  }

  disconnect(): void {
    this.disconnected = true;
    this.targets.clear();
  }

  /** Deliver the resize the browser would report for the observed targets. */
  trigger(): void {
    const entries = [...this.targets].map(
      (target) => ({ target }) as unknown as ResizeObserverEntry
    );
    this.callback(entries, this as unknown as ResizeObserver);
  }

  static reset(): void {
    FakeResizeObserver.instances = [];
  }
}

function observerOf(element: Element): FakeResizeObserver | undefined {
  return FakeResizeObserver.instances.find(
    (observer) => !observer.disconnected && observer.targets.has(element)
  );
}

/** The shared row-height observer is the one that does not watch the scroller. */
function rowObserverOf(scroller: Element): FakeResizeObserver | undefined {
  return FakeResizeObserver.instances.find(
    (observer) => !observer.disconnected && !observer.targets.has(scroller)
  );
}

interface ScrollerMetrics {
  scrollTop: number;
  clientHeight: number;
}

/** jsdom lays nothing out; report the pane geometry a browser would. */
function trackScroller(element: HTMLElement): ScrollerMetrics {
  const metrics: ScrollerMetrics = { scrollTop: 0, clientHeight: 0 };
  Object.defineProperty(element, "clientHeight", {
    configurable: true,
    get: () => metrics.clientHeight,
  });
  Object.defineProperty(element, "scrollTop", {
    configurable: true,
    get: () => metrics.scrollTop,
    set: (value: number) => {
      metrics.scrollTop = value;
    },
  });
  return metrics;
}

function ids(count: number): string[] {
  return Array.from({ length: count }, (_, index) => `r${index}`);
}

interface Harness {
  wrapper: VueWrapper;
  rows: Ref<string[]>;
  showScroller: Ref<boolean>;
  scrollerRef: Ref<HTMLElement | null>;
  forceFullRender: Ref<boolean> | undefined;
  api: WindowedRows;
  /** The element currently bound as the scroller. */
  scroller: () => HTMLElement;
  mountedIds: () => string[];
  placeholderIds: () => string[];
  scrollTo: (metrics: ScrollerMetrics, scrollTop: number) => void;
}

interface HarnessOptions {
  ids?: string[];
  minRows?: number;
  rowHeight?: number;
  forceFullRender?: Ref<boolean>;
}

/**
 * Mounts a minimal transcript around the composable: a scroller whose rows are
 * real inside the window and sized placeholders outside it. Mounting is needed
 * because the composable registers template refs, watchers and scope disposal.
 */
async function mountRows(initial: HarnessOptions = {}): Promise<Harness> {
  const rows = ref<string[]>(initial.ids ?? []);
  const showScroller = ref(true);
  const scrollerRef = ref<HTMLElement | null>(null);
  const force = initial.forceFullRender;
  const rowHeight = initial.rowHeight ?? ROW_HEIGHT;
  let api!: WindowedRows;

  const wrapper = mount(
    defineComponent({
      setup() {
        api = useWindowedRows({
          scrollerRef,
          rowIds: () => rows.value,
          forceFullRender: force === undefined ? undefined : () => force.value,
          minRows: initial.minRows,
        });
        const isMountedRow = (index: number) =>
          index >= api.range.value.start && index < api.range.value.end;
        return {
          rows,
          showScroller,
          rowHeight,
          range: api.range,
          rowRef: api.rowRef,
          heightOf: api.heightOf,
          isMountedRow,
          setScroller: (element: Element | null) => {
            scrollerRef.value = (element as HTMLElement | null) ?? null;
          },
        };
      },
      template: `
        <div>
          <div v-if="showScroller" data-test="scroller" :ref="setScroller">
            <div v-for="(id, index) in rows" :key="id">
              <div
                v-if="isMountedRow(index)"
                :ref="rowRef(id)"
                :data-id="id"
                :data-height="rowHeight"
                data-test="row"
              >
                {{ id }}
              </div>
              <div
                v-else
                :data-id="id"
                :style="{ height: heightOf(id) + 'px' }"
                data-test="placeholder"
              />
            </div>
          </div>
        </div>
      `,
    })
  );
  await nextTick();

  const scroller = () => {
    const element = wrapper.get('[data-test="scroller"]')
      .element as HTMLElement;
    return element;
  };
  return {
    wrapper,
    rows,
    showScroller,
    scrollerRef,
    forceFullRender: force,
    api,
    scroller,
    mountedIds: () =>
      wrapper
        .findAll('[data-test="row"]')
        .map((row) => row.attributes("data-id") ?? ""),
    placeholderIds: () =>
      wrapper
        .findAll('[data-test="placeholder"]')
        .map((row) => row.attributes("data-id") ?? ""),
    scrollTo: (metrics, scrollTop) => {
      metrics.scrollTop = scrollTop;
      scroller().dispatchEvent(new Event("scroll"));
    },
  };
}

/** Report a measured pane, which is the only thing that may engage the window. */
function engage(
  harness: Harness,
  { clientHeight = 400, scrollTop = 0 } = {}
): ScrollerMetrics {
  const element = harness.scroller();
  const metrics = trackScroller(element);
  metrics.clientHeight = clientHeight;
  metrics.scrollTop = scrollTop;
  const observer = observerOf(element);
  expect(observer).toBeDefined();
  observer?.trigger();
  return metrics;
}

let offsetHeightDescriptor: PropertyDescriptor | undefined;

beforeEach(() => {
  offsetHeightDescriptor = Object.getOwnPropertyDescriptor(
    HTMLElement.prototype,
    "offsetHeight"
  );
  // jsdom reports every box as 0 tall. Rows carry their intended height as a
  // data attribute so the composable can remember and placeholder it.
  Object.defineProperty(HTMLElement.prototype, "offsetHeight", {
    configurable: true,
    get(this: HTMLElement) {
      return Number(this.dataset.height ?? 0);
    },
  });
});

afterEach(() => {
  if (offsetHeightDescriptor) {
    Object.defineProperty(
      HTMLElement.prototype,
      "offsetHeight",
      offsetHeightDescriptor
    );
  }
  FakeResizeObserver.reset();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("useWindowedRows", () => {
  it("mounts every row when the platform has no ResizeObserver", async () => {
    vi.stubGlobal("ResizeObserver", undefined);
    const harness = await mountRows({ ids: ids(300) });

    expect(harness.api.engaged.value).toBe(false);
    expect(harness.api.range.value).toEqual({
      start: 0,
      end: Number.MAX_SAFE_INTEGER,
    });
    expect(harness.mountedIds()).toHaveLength(300);
    expect(harness.api.heightOf("r0")).toBe(ROW_HEIGHT);
    expect(harness.api.heightOf("never-mounted")).toBe(DEFAULT_ROW_HEIGHT);
    // The per-id ref is stable, or every render would detach and re-measure.
    expect(harness.api.rowRef("r0")).toBe(harness.api.rowRef("r0"));
    harness.wrapper.unmount();
  });

  it("renders fully while there are no rows", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const harness = await mountRows();

    expect(harness.api.engaged.value).toBe(false);
    expect(harness.api.range.value).toEqual({
      start: 0,
      end: Number.MAX_SAFE_INTEGER,
    });

    harness.rows.value = ids(3);
    await nextTick();
    expect(harness.mountedIds()).toEqual(["r0", "r1", "r2"]);
    harness.wrapper.unmount();
  });

  it("engages only after a measured scroller and windows around the top", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const harness = await mountRows({ ids: ids(300) });
    const element = harness.scroller();
    const metrics = trackScroller(element);
    const observer = observerOf(element);

    metrics.clientHeight = 0;
    observer?.trigger();
    await nextTick();
    expect(harness.api.engaged.value).toBe(false);
    expect(harness.api.range.value).toEqual({
      start: 0,
      end: Number.MAX_SAFE_INTEGER,
    });

    metrics.clientHeight = 400;
    observer?.trigger();
    await nextTick();
    expect(harness.api.engaged.value).toBe(true);
    expect(harness.api.range.value).toEqual({ start: 0, end: 22 });
    expect(harness.mountedIds()).toEqual(ids(300).slice(0, 22));
    expect(harness.placeholderIds()).toContain("r299");
    harness.wrapper.unmount();
  });

  it("keeps every row real below minRows and engages once the list grows", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const harness = await mountRows({
      ids: ids(10),
      minRows: 60,
      rowHeight: DEFAULT_ROW_HEIGHT,
    });
    engage(harness);
    await nextTick();
    expect(harness.api.engaged.value).toBe(false);
    expect(harness.mountedIds()).toHaveLength(10);

    harness.rows.value = ids(100);
    await nextTick();
    expect(harness.api.engaged.value).toBe(true);
    expect(harness.api.range.value).toEqual({ start: 0, end: 25 });
    expect(harness.mountedIds()).toEqual(ids(100).slice(0, 25));
    harness.wrapper.unmount();
  });

  it("moves the window synchronously on scroll and leaves an unchanged one alone", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const harness = await mountRows({ ids: ids(300) });
    const metrics = engage(harness);
    await nextTick();
    expect(harness.api.range.value).toEqual({ start: 0, end: 22 });

    const before = harness.api.range.value;
    harness.scrollTo(metrics, 10);
    expect(harness.api.range.value).toBe(before);

    harness.scrollTo(metrics, 5000);
    // The new window is published before the event returns, so a placeholder is
    // never painted where the reader already is.
    expect(harness.api.range.value).toEqual({ start: 26, end: 63 });
    await nextTick();
    expect(harness.mountedIds()).toEqual(ids(300).slice(26, 63));
    expect(harness.placeholderIds()).toContain("r0");

    // A collapsed pane has no band to build; the last window must not flap back
    // to a full render.
    metrics.clientHeight = 0;
    harness.scrollTo(metrics, 6000);
    expect(harness.api.range.value).toEqual({ start: 26, end: 63 });
    harness.wrapper.unmount();
  });

  it("keeps the tail mounted when the reader scrolls past the last row", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const harness = await mountRows({ ids: ids(300) });
    const metrics = engage(harness);
    await nextTick();

    harness.scrollTo(metrics, 1_000_000);
    expect(harness.api.range.value).toEqual({ start: 291, end: 300 });
    await nextTick();
    expect(harness.mountedIds()).toEqual(ids(300).slice(291));
    harness.wrapper.unmount();
  });

  it("forgets remembered rows when the list empties", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const previous = Array.from({ length: 80 }, (_, index) => `old${index}`);
    const harness = await mountRows({ ids: previous, minRows: 10 });
    engage(harness);
    await nextTick();
    expect(harness.api.heightOf("old0")).toBe(ROW_HEIGHT);

    // A session or conversation switch empties the list before the next one
    // arrives; ids are only unique inside one list, so the old heights must go.
    harness.rows.value = [];
    await nextTick();
    harness.rows.value = ids(80);
    await nextTick();

    expect(harness.api.heightOf("old0")).toBe(DEFAULT_ROW_HEIGHT);
    harness.wrapper.unmount();
  });

  it("remembers a measured height after the row unmounts", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const harness = await mountRows({ ids: ids(200), rowHeight: 150 });
    engage(harness, { scrollTop: 5000 });
    await nextTick();

    expect(harness.mountedIds()).not.toContain("r0");
    expect(harness.placeholderIds()).toContain("r0");
    expect(harness.api.heightOf("r0")).toBe(150);
    const placeholder = harness.wrapper.get(
      '[data-test="placeholder"][data-id="r0"]'
    );
    expect((placeholder.element as HTMLElement).style.height).toBe("150px");
    harness.wrapper.unmount();
  });

  it("keeps a mounted row's height current when its content grows", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const harness = await mountRows({ ids: ids(300) });
    engage(harness);
    await nextTick();

    const growing = harness.wrapper.get('[data-test="row"][data-id="r0"]');
    (growing.element as HTMLElement).dataset.height = "200";
    rowObserverOf(harness.scroller())?.trigger();
    expect(harness.api.heightOf("r0")).toBe(200);
    expect(harness.api.heightOf("r1")).toBe(ROW_HEIGHT);
    harness.wrapper.unmount();
  });

  it("suspends the window while forceFullRender is on", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const force = ref(false);
    const harness = await mountRows({ ids: ids(300), forceFullRender: force });
    engage(harness);
    await nextTick();
    expect(harness.api.range.value).toEqual({ start: 0, end: 22 });

    force.value = true;
    await nextTick();
    expect(harness.api.engaged.value).toBe(true);
    expect(harness.api.range.value).toEqual({
      start: 0,
      end: Number.MAX_SAFE_INTEGER,
    });
    expect(harness.mountedIds()).toHaveLength(300);

    force.value = false;
    await nextTick();
    expect(harness.api.range.value).toEqual({ start: 0, end: 22 });
    harness.wrapper.unmount();
  });

  it("recomputes on measure() after a layout change it cannot observe", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const harness = await mountRows({ ids: ids(300) });
    const metrics = engage(harness);
    await nextTick();
    expect(harness.api.range.value).toEqual({ start: 0, end: 22 });

    metrics.clientHeight = 1000;
    harness.api.measure();
    expect(harness.api.range.value).toEqual({ start: 0, end: 42 });
    await nextTick();
    expect(harness.mountedIds()).toHaveLength(42);
    harness.wrapper.unmount();
  });

  it("falls back to a full render when the scroller ref is cleared", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const harness = await mountRows({ ids: ids(300) });
    engage(harness);
    await nextTick();
    expect(harness.api.engaged.value).toBe(true);

    // Cleared directly, before the element watcher's post-flush callback runs.
    harness.scrollerRef.value = null;
    harness.api.measure();
    expect(harness.api.engaged.value).toBe(false);
    expect(harness.api.range.value).toEqual({
      start: 0,
      end: Number.MAX_SAFE_INTEGER,
    });
    await nextTick();
    expect(harness.mountedIds()).toHaveLength(300);
    harness.wrapper.unmount();
  });

  it("re-observes a replacement scroller", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const harness = await mountRows({
      ids: ids(100),
      rowHeight: DEFAULT_ROW_HEIGHT,
    });
    const first = harness.scroller();
    const firstMetrics = trackScroller(first);
    firstMetrics.clientHeight = 400;
    observerOf(first)?.trigger();
    await nextTick();
    expect(harness.api.engaged.value).toBe(true);

    harness.showScroller.value = false;
    await nextTick();
    expect(harness.api.engaged.value).toBe(false);
    expect(harness.api.range.value).toEqual({
      start: 0,
      end: Number.MAX_SAFE_INTEGER,
    });
    expect(observerOf(first)).toBeUndefined();

    harness.showScroller.value = true;
    await nextTick();
    const second = harness.scroller();
    const secondMetrics = trackScroller(second);
    secondMetrics.clientHeight = 500;
    observerOf(second)?.trigger();
    await nextTick();
    expect(harness.api.engaged.value).toBe(true);
    expect(harness.api.range.value).toEqual({ start: 0, end: 29 });
    harness.wrapper.unmount();
  });

  it("removes its listeners and observers on unmount", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const harness = await mountRows({ ids: ids(100) });
    const element = harness.scroller();
    const metrics = trackScroller(element);
    metrics.clientHeight = 400;
    const scrollerObserver = observerOf(element);
    scrollerObserver?.trigger();
    await nextTick();

    const scrollerRemove = vi.spyOn(element, "removeEventListener");
    const windowRemove = vi.spyOn(window, "removeEventListener");
    harness.wrapper.unmount();

    expect(scrollerRemove).toHaveBeenCalledWith("scroll", expect.any(Function));
    expect(windowRemove).toHaveBeenCalledWith("resize", expect.any(Function));
    expect(scrollerObserver?.disconnected).toBe(true);
    expect(
      FakeResizeObserver.instances.some((observer) => !observer.disconnected)
    ).toBe(false);
  });
});
