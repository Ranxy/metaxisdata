import { ref } from "vue";
import { listOpenLineageFilterOptions } from "@/api/openlineage";
import { useErrorHandler } from "@/composables/useErrorHandler";
import type { ListOpenLineageFilterOptionsResponse } from "@/types/proto-es/v1/openlineage_service_pb";

/**
 * The filter menus read their values from the server: one page of rows cannot
 * describe every namespace or event type, and the summary cards read the same
 * answer. It is fetched once and shared; a failure is an enhancement failure,
 * not a table failure, so nothing is cached and the next open retries.
 */
export function useOpenLineageFacets() {
  const { handleError } = useErrorHandler();
  const facets = ref<ListOpenLineageFilterOptionsResponse | null>(null);

  async function loadFacets(): Promise<ListOpenLineageFilterOptionsResponse | null> {
    if (!facets.value) {
      try {
        facets.value = await listOpenLineageFilterOptions();
      } catch (error) {
        handleError(error);
      }
    }
    return facets.value;
  }

  return { facets, loadFacets };
}
