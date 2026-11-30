import { Code, ConnectError } from "@connectrpc/connect";
import { type Ref, ref, watch } from "vue";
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
// A preview is cheap to read but the map outlives any one card; bound it so a long
// session cannot accumulate every number a reader ever hovered.
const MAX_CACHED_REFERENCES = 100;
const cache = new Map<number, CacheEntry>();
const inFlight = new Map<number, Promise<QualityReference>>();

function remember(number: number, value: QualityReference | null) {
  cache.set(number, { value, expiresAt: Date.now() + CACHE_TTL_MS });
  if (cache.size <= MAX_CACHED_REFERENCES) {
    return;
  }
  const now = Date.now();
  for (const [key, entry] of cache) {
    if (entry.expiresAt <= now) {
      cache.delete(key);
    }
  }
  while (cache.size > MAX_CACHED_REFERENCES) {
    const oldest = cache.keys().next().value;
    if (oldest === undefined) {
      break;
    }
    cache.delete(oldest);
  }
}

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
    // Two cards opening one number share one read; the promise is dropped from the
    // map whichever way it settles.
    let request = inFlight.get(value);
    if (request === undefined) {
      request = resolveQualityReference(value);
      inFlight.set(value, request);
    }
    try {
      const resolved = await request;
      remember(value, resolved);
      apply(value, resolved);
    } catch (error) {
      if (error instanceof ConnectError && error.code === Code.NotFound) {
        remember(value, null);
        apply(value, null);
        return;
      }
      if (number.value === value) {
        reference.value = null;
        state.value = "failed";
      }
    } finally {
      if (inFlight.get(value) === request) {
        inFlight.delete(value);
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
