import { Code, ConnectError } from "@connectrpc/connect";
import { type Ref, ref, toRef, watch } from "vue";
import { resolveQualityReference } from "@/api/data-quality";
import type { QualityReference } from "@/types/proto-es/v1/data_quality_service_pb";

/** Where one citation preview stands. */
export type QualityReferenceState =
  | "idle"
  | "loading"
  | "ready"
  | "unavailable"
  | "failed";

interface CacheEntry {
  // null means the service answered NotFound: unknown, or not readable by this
  // caller. That answer is cached too, so hovering the same dead number twice does
  // not ask twice.
  value: QualityReference | null;
  expiresAt: number;
}

const CACHE_TTL_MS = 60_000;
const cache = new Map<number, CacheEntry>();

/** Test hook: drop every cached preview. */
export function clearQualityReferenceCache(): void {
  cache.clear();
}

/**
 * Resolves one citation number into the entity a hover card shows. The number is
 * the only input: the service answers the kind, the route and the compact facts,
 * so the renderer never has to guess or fetch a full detail page.
 *
 * A settled answer is cached briefly. The card is a preview, not a source of
 * truth, so a minute of staleness is cheaper than re-reading the row on every
 * hover.
 */
export function useQualityReference(number: Ref<number>) {
  const reference = ref<QualityReference | null>(null);
  const state = ref<QualityReferenceState>("idle");

  const apply = (value: number, resolved: QualityReference | null) => {
    if (number.value !== value) {
      // The card moved on while the request was in flight; the newer read owns the
      // state.
      return;
    }
    reference.value = resolved;
    state.value = resolved === null ? "unavailable" : "ready";
  };

  const load = async (value: number) => {
    const cached = cache.get(value);
    if (cached !== undefined && cached.expiresAt > Date.now()) {
      apply(value, cached.value);
      return;
    }
    state.value = "loading";
    try {
      const resolved = await resolveQualityReference(value);
      cache.set(value, {
        value: resolved,
        expiresAt: Date.now() + CACHE_TTL_MS,
      });
      apply(value, resolved);
    } catch (error) {
      if (error instanceof ConnectError && error.code === Code.NotFound) {
        cache.set(value, { value: null, expiresAt: Date.now() + CACHE_TTL_MS });
        apply(value, null);
        return;
      }
      if (number.value === value) {
        reference.value = null;
        state.value = "failed";
      }
    }
  };

  watch(
    number,
    (value) => {
      reference.value = null;
      state.value = value > 0 ? "loading" : "idle";
      if (value > 0) {
        void load(value);
      }
    },
    { immediate: true }
  );

  return { reference, state };
}

/** Convenience for a component whose number is a prop. */
export function useQualityReferenceProp(props: { number: number }) {
  return useQualityReference(toRef(props, "number"));
}
