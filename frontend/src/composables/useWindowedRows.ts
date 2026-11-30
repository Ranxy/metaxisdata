import {
  getCurrentScope,
  onScopeDispose,
  type Ref,
  ref,
  shallowRef,
  watch,
} from "vue";

// Two viewports above and three below keep a row real well before the reader
// can scroll it into the band; the bottom margin also holds a streaming tail,
// which grows while it stays mounted.
const WINDOW_VIEWPORTS_ABOVE = 2;
const WINDOW_VIEWPORTS_BELOW = 3;
// Rows adjacent to the band stay real whatever their offset, so a pagination
// or keyboard step never lands on a placeholder.
const OVERSCAN_ROWS = 8;
// Height estimate for a row that has never mounted.
const DEFAULT_ROW_HEIGHT = 96;
// Below this many rows, mounting everything is cheaper than windowing it.
const DEFAULT_MIN_ROWS = 60;
// Nothing is degraded: every row mounts, and `end` exceeds any row index.
const FULL_RANGE = { start: 0, end: Number.MAX_SAFE_INTEGER } as const;

export interface WindowedRowsOptions {
  /** The scroll container the rows live in. */
  scrollerRef: Ref<HTMLElement | null>;
  /** Row ids in render order; read again on every recompute. */
  rowIds: () => readonly string[];
  /** While this returns true, mount every row (e.g. a jump is in flight). */
  forceFullRender?: () => boolean;
  /** Row count below which the window never engages. */
  minRows?: number;
}

export interface WindowedRows {
  /** Half-open [start, end) row window to mount for real; `end` is exclusive. */
  range: Readonly<Ref<{ start: number; end: number }>>;
  /** Whether a measured scroller made the window authoritative. */
  engaged: Readonly<Ref<boolean>>;
  /** Stable per-id template ref; keeps that row's height remembered. */
  rowRef: (id: string) => (element: Element | null) => void;
  /** Height a placeholder row should occupy, in pixels. */
  heightOf: (id: string) => number;
  /** Recompute now, after a layout change the composable cannot observe. */
  measure: () => void;
}

/**
 * Decides which transcript rows mount for real: only rows within roughly two
 * viewports above and three below the visible band, plus an overscan, render
 * their content; every other row is a placeholder sized from its remembered
 * height (or an estimate for rows never seen), so scroll geometry stays
 * continuous and a multi-thousand-row history keeps a bounded DOM.
 *
 * The window only engages after a ResizeObserver measured the scroller with a
 * non-zero height. jsdom reports zero-height boxes and never fires observers,
 * so tests and embedded renders mount everything without a mock. Below
 * `minRows` the count is small enough that windowing would only add work.
 *
 * Height memory is the other half: a mounted row reports its offsetHeight and
 * stays observed, because lazily rendered Markdown grows after mount. Unmounting
 * keeps the last height — that is what the replacing placeholder renders.
 */
export function useWindowedRows(options: WindowedRowsOptions): WindowedRows {
  const minRows = options.minRows ?? DEFAULT_MIN_ROWS;
  const range = shallowRef<{ start: number; end: number }>(FULL_RANGE);
  const engaged = ref(false);

  /** Last measured height per row id; outlives the element it was taken from. */
  const heights = new Map<string, number>();
  /** Mounted element per row id, so an unmount can stop observing it. */
  const elementsById = new Map<string, Element>();
  /** Reverse lookup for the shared height observer's entries. */
  const idsByElement = new WeakMap<Element, string>();
  /** One stable template ref per id; a new closure per render re-measures rows. */
  const rowRefs = new Map<string, (element: Element | null) => void>();

  // Engagement gate: only the scroller's ResizeObserver may set this, and only
  // while a scroller is bound (unbinding clears it).
  let measured = false;
  let boundScroller: HTMLElement | null = null;
  let scrollerObserver: ResizeObserver | undefined;
  let heightObserver: ResizeObserver | undefined;

  function publish(next: { start: number; end: number }): void {
    const current = range.value;
    // Scrolling a pixel at a time must not allocate and re-render the list, so
    // an unchanged window keeps the same object.
    if (current.start === next.start && current.end === next.end) {
      return;
    }
    range.value = next;
  }

  function windowedRange(
    ids: readonly string[],
    scroller: HTMLElement
  ): { start: number; end: number } {
    const viewport = scroller.clientHeight;
    const bandTop = scroller.scrollTop - WINDOW_VIEWPORTS_ABOVE * viewport;
    const bandBottom =
      scroller.scrollTop + viewport + WINDOW_VIEWPORTS_BELOW * viewport;

    let offset = 0;
    let start = 0;
    let end = ids.length;
    let startFound = false;
    for (let index = 0; index < ids.length; index += 1) {
      const height = heights.get(ids[index]) ?? DEFAULT_ROW_HEIGHT;
      if (!startFound && offset + height >= bandTop) {
        start = index;
        startFound = true;
      }
      if (offset >= bandBottom) {
        end = index;
        break;
      }
      offset += height;
    }
    // Scrolled past the last row's bottom: keep the tail mounted.
    if (!startFound) {
      start = Math.max(0, ids.length - 1);
    }
    return {
      start: Math.max(0, start - OVERSCAN_ROWS),
      end: Math.min(ids.length, end + OVERSCAN_ROWS),
    };
  }

  /**
   * Forget every remembered row. Row ids are only unique within one list (the
   * session transcript uses `message:<seq>`), so a list that emptied — a session
   * switch, a conversation reload — must not hand the next list the previous
   * one's heights or stale ref closures.
   */
  function forgetRows(): void {
    disposeHeightObserver();
    heights.clear();
    rowRefs.clear();
  }

  function recompute(): void {
    const ids = options.rowIds();
    if (ids.length === 0) {
      forgetRows();
      engaged.value = false;
      publish(FULL_RANGE);
      return;
    }
    const engagedNow = measured && ids.length >= minRows;
    if (engaged.value !== engagedNow) {
      engaged.value = engagedNow;
    }
    if (!engagedNow || options.forceFullRender?.() === true) {
      publish(FULL_RANGE);
      return;
    }
    const scroller = options.scrollerRef.value;
    if (scroller === null) {
      // `measured` means a scroller is bound; a null ref here means its removal
      // has not reached the watcher yet. Drop the gate rather than window
      // against an element that is gone.
      measured = false;
      engaged.value = false;
      publish(FULL_RANGE);
      return;
    }
    const viewport = scroller.clientHeight;
    // A collapsed or unmeasured pane has no band to build; keep the last
    // window instead of flapping every row back to real content.
    if (viewport <= 0) {
      return;
    }
    publish(windowedRange(ids, scroller));
  }

  function disposeHeightObserver(): void {
    heightObserver?.disconnect();
    heightObserver = undefined;
    elementsById.clear();
  }

  function observeHeight(id: string, element: Element): void {
    elementsById.set(id, element);
    idsByElement.set(element, id);
    heights.set(id, (element as HTMLElement).offsetHeight);
    if (typeof ResizeObserver === "undefined") {
      return;
    }
    heightObserver ??= new ResizeObserver((entries) => {
      for (const entry of entries) {
        const entryId = idsByElement.get(entry.target);
        if (entryId !== undefined) {
          heights.set(entryId, (entry.target as HTMLElement).offsetHeight);
        }
      }
      recompute();
    });
    heightObserver.observe(element);
  }

  function forgetHeight(id: string): void {
    const element = elementsById.get(id);
    if (element === undefined) {
      return;
    }
    elementsById.delete(id);
    // The remembered height stays: the placeholder replacing this row needs it.
    heightObserver?.unobserve(element);
  }

  function rowRef(id: string): (element: Element | null) => void {
    const cached = rowRefs.get(id);
    if (cached) {
      return cached;
    }
    const stableRef = (element: Element | null) => {
      if (element === null) {
        forgetHeight(id);
        return;
      }
      observeHeight(id, element);
    };
    rowRefs.set(id, stableRef);
    return stableRef;
  }

  function heightOf(id: string): number {
    return heights.get(id) ?? DEFAULT_ROW_HEIGHT;
  }

  function unbindScroller(): void {
    scrollerObserver?.disconnect();
    scrollerObserver = undefined;
    boundScroller?.removeEventListener("scroll", recompute);
    boundScroller = null;
    window.removeEventListener("resize", recompute);
    measured = false;
    disposeHeightObserver();
  }

  function bindScroller(scroller: HTMLElement): void {
    boundScroller = scroller;
    // Scroll is synchronous: a placeholder must not be painted where the
    // reader already is. Resize matters because the band is in viewports.
    scroller.addEventListener("scroll", recompute, { passive: true });
    window.addEventListener("resize", recompute);
    if (typeof ResizeObserver === "undefined") {
      return;
    }
    scrollerObserver = new ResizeObserver(() => {
      if (scroller.clientHeight > 0) {
        measured = true;
        recompute();
      }
    });
    scrollerObserver.observe(scroller);
  }

  // Template refs are set during the patch, so the scroller is only known after
  // render; a synchronous watcher would run while its subtree is still mounting.
  watch(
    options.scrollerRef,
    (scroller) => {
      unbindScroller();
      if (scroller) {
        bindScroller(scroller);
      }
      recompute();
    },
    { immediate: true, flush: "post" }
  );

  // Pagination replaces the head or tail of the id list without a scroll or a
  // resize; either edge moving invalidates the offsets the window was built on.
  // A force-full swing has to reach the range on its own, or a jump lands while
  // the rows it is scrolling to are still placeholders.
  watch(
    () => {
      const ids = options.rowIds();
      return [
        ids.length,
        ids.length === 0 ? "" : ids[0],
        ids.length === 0 ? "" : ids[ids.length - 1],
        options.forceFullRender?.() === true,
      ];
    },
    () => recompute()
  );

  if (getCurrentScope()) {
    onScopeDispose(unbindScroller);
  }

  return { range, engaged, rowRef, heightOf, measure: recompute };
}
