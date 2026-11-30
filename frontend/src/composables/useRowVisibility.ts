import { getCurrentScope, onScopeDispose, watch } from "vue";

export interface RowVisibilityOptions {
  /** The scroll container whose intersection counts as seen. */
  root: () => HTMLElement | null;
  /** Whether a visible row counts as read; false until the pane has landed. */
  enabled: () => boolean;
  /** Called with the seqs that just became visible; each seq is reported once. */
  onVisible: (seqs: bigint[]) => void;
  /**
   * How much of the container's bottom edge is excluded from "seen". Defaults to
   * `0px 0px -20% 0px`: a row counts as read once it is well inside the pane, not
   * when a sliver of it appears at the bottom edge.
   */
  rootMargin?: string;
}

export interface RowVisibility {
  /** Report that `element` shows the message with `seq`. */
  observe: (element: Element, seq: bigint) => void;
  /** Stop watching one element, because it was unmounted or re-bound. */
  unobserve: (element: Element) => void;
}

const DEFAULT_ROOT_MARGIN = "0px 0px -20% 0px";

/**
 * "Which messages has the reader actually seen": one IntersectionObserver over
 * the rows the pane has mounted, reporting each seq at most once and only
 * forward.
 *
 * A windowed transcript mounts and unmounts rows as the reader scrolls, so the
 * observer's element set is fed by the row binder and only the mounted rows are
 * watched. The high-water mark is per instance: a page mounts one per transcript,
 * and a different transcript or session starts a fresh reading.
 */
export function useRowVisibility(options: RowVisibilityOptions): RowVisibility {
  const rootMargin = options.rootMargin ?? DEFAULT_ROOT_MARGIN;
  /** The seq a mounted row reports; the observer's entry lookup. */
  const seqsByElement = new Map<Element, bigint>();
  /** The newest seq already reported: a row scrolled back into view is not new. */
  let reportedSeq = 0n;
  let observer: IntersectionObserver | undefined;

  function createObserver(): IntersectionObserver | undefined {
    if (typeof IntersectionObserver === "undefined") {
      return undefined;
    }
    return new IntersectionObserver(onIntersect, {
      root: options.root(),
      rootMargin,
    });
  }

  function onIntersect(entries: IntersectionObserverEntry[]): void {
    const seqs = new Set<bigint>();
    for (const entry of entries) {
      if (!entry.isIntersecting) {
        continue;
      }
      const seq = seqsByElement.get(entry.target);
      if (seq === undefined || seq <= reportedSeq) {
        continue;
      }
      seqs.add(seq);
    }
    if (seqs.size === 0) {
      return;
    }
    const reported = [...seqs];
    reportedSeq = reported.reduce((left, right) =>
      left > right ? left : right
    );
    options.onVisible(reported);
  }

  function observe(element: Element, seq: bigint): void {
    seqsByElement.set(element, seq);
    if (!options.enabled()) {
      return;
    }
    observer ??= createObserver();
    observer?.observe(element);
  }

  function unobserve(element: Element): void {
    seqsByElement.delete(element);
    observer?.unobserve(element);
  }

  /**
   * The pane's root and the landing gate both decide whether an observation is
   * meaningful, so a change to either re-establishes the observer for every row
   * that is currently mounted.
   */
  function rebuild(): void {
    observer?.disconnect();
    observer = undefined;
    if (!options.enabled()) {
      return;
    }
    observer = createObserver();
    for (const element of seqsByElement.keys()) {
      observer?.observe(element);
    }
  }

  watch(() => [options.root(), options.enabled()] as const, rebuild);

  if (getCurrentScope()) {
    onScopeDispose(() => {
      observer?.disconnect();
      observer = undefined;
    });
  }

  return { observe, unobserve };
}
