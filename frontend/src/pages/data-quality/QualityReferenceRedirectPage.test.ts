import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { i18n } from "@/locales";
import {
  QualityReferenceKind,
  QualityReferenceSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import QualityReferenceRedirectPage from "./QualityReferenceRedirectPage.vue";

const mocks = vi.hoisted(() => ({
  params: { number: "125" } as Record<string, string>,
  replace: vi.fn(),
  resolveQualityReference: vi.fn(),
}));

vi.mock("vue-router", () => ({
  useRoute: () => ({ params: mocks.params }),
  useRouter: () => ({ replace: mocks.replace }),
  isNavigationFailure: (failure: unknown) => failure !== undefined,
}));

vi.mock("@/api/data-quality", () => ({
  resolveQualityReference: mocks.resolveQualityReference,
}));

async function mountPage() {
  const wrapper = mount(QualityReferenceRedirectPage, {
    global: { plugins: [i18n] },
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  mocks.params = { number: "125" };
  mocks.replace.mockReset();
  mocks.resolveQualityReference.mockReset();
});

describe("QualityReferenceRedirectPage", () => {
  it("replaces itself with the canonical route the number resolves to", async () => {
    mocks.resolveQualityReference.mockResolvedValue(
      create(QualityReferenceSchema, {
        number: 125n,
        kind: QualityReferenceKind.ISSUE,
        name: "workspaces/ws/qualityIssues/r1",
        route: "/data-quality/issues/workspaces/ws/qualityIssues/r1",
        display: "Null rate",
      })
    );
    await mountPage();

    expect(mocks.resolveQualityReference).toHaveBeenCalledWith(125);
    expect(mocks.replace).toHaveBeenCalledWith(
      "/data-quality/issues/workspaces/ws/qualityIssues/r1"
    );
  });

  it("explains a number that no item uses", async () => {
    mocks.resolveQualityReference.mockRejectedValue(
      new ConnectError("not found", Code.NotFound)
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("No item uses this citation number.");
    expect(mocks.replace).not.toHaveBeenCalled();
  });

  it("reports a navigation the target route refused", async () => {
    mocks.resolveQualityReference.mockResolvedValue(
      create(QualityReferenceSchema, {
        number: 87n,
        kind: QualityReferenceKind.SUGGESTION,
        name: "workspaces/ws/qualitySuggestions/s1",
        route: "/data-quality/agents/ws/agent-1/drafts",
        display: "row count draft",
      })
    );
    mocks.replace.mockResolvedValue({ type: 4 });
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("This citation could not be opened.");
  });

  it("refuses a malformed number without asking the service", async () => {
    mocks.params = { number: "abc" };
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("This citation number is not valid.");
    expect(mocks.resolveQualityReference).not.toHaveBeenCalled();
  });
});
