import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  list: vi.fn(),
  handleError: vi.fn(),
}));

vi.mock("@/api/openlineage", () => ({
  listOpenLineageFilterOptions: mocks.list,
}));
vi.mock("@/composables/useErrorHandler", () => ({
  useErrorHandler: () => ({ handleError: mocks.handleError }),
}));

import { useOpenLineageFacets } from "./useOpenLineageFacets";

describe("useOpenLineageFacets", () => {
  beforeEach(() => {
    mocks.list.mockReset();
    mocks.handleError.mockReset();
  });

  it("fetches the facets once and shares the answer", async () => {
    const response = { jobNamespaces: [] };
    mocks.list.mockResolvedValue(response);

    const { facets, loadFacets } = useOpenLineageFacets();
    expect(await loadFacets()).toEqual(response);
    expect(await loadFacets()).toEqual(response);
    expect(facets.value).toEqual(response);
    expect(mocks.list).toHaveBeenCalledTimes(1);
  });

  it("toasts a fetch failure and retries on the next open", async () => {
    mocks.list
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce({ jobNamespaces: [] });

    const { facets, loadFacets } = useOpenLineageFacets();
    expect(await loadFacets()).toBeNull();
    expect(mocks.handleError).toHaveBeenCalledTimes(1);

    const retried = await loadFacets();
    expect(retried).not.toBeNull();
    expect(facets.value).toEqual(retried);
    expect(mocks.list).toHaveBeenCalledTimes(2);
  });
});
