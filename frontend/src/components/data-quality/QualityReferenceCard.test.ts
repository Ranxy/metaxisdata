import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { clearQualityReferenceCache } from "@/composables/useQualityReference";
import { i18n } from "@/locales";
import {
  QualityExecutionReferenceSchema,
  QualityExecutionState,
  QualityIssueReferenceSchema,
  QualityIssueStatus,
  type QualityReference,
  QualityReferenceKind,
  QualityReferenceSchema,
  QualitySeverity,
  QualityStatus,
} from "@/types/proto-es/v1/data_quality_service_pb";
import QualityReferenceCard from "./QualityReferenceCard.vue";

const mocks = vi.hoisted(() => ({ resolveQualityReference: vi.fn() }));

vi.mock("@/api/data-quality", () => ({
  resolveQualityReference: mocks.resolveQualityReference,
}));

function issueReference(number: number): QualityReference {
  return create(QualityReferenceSchema, {
    number: BigInt(number),
    kind: QualityReferenceKind.ISSUE,
    name: `workspaces/ws/qualityIssues/r${number}`,
    route: `/data-quality/issues/workspaces/ws/qualityIssues/r${number}`,
    display: "Null rate — prod/shop/public/orders",
    detail: {
      case: "issue",
      value: create(QualityIssueReferenceSchema, {
        status: QualityIssueStatus.OPEN,
        severity: QualitySeverity.ERROR,
        occurrenceCount: 3,
      }),
    },
  });
}

function executionReference(number: number): QualityReference {
  return create(QualityReferenceSchema, {
    number: BigInt(number),
    kind: QualityReferenceKind.EXECUTION,
    name: `workspaces/ws/qualityExecutions/${number}`,
    route: `/data-quality/executions/workspaces/ws/qualityExecutions/${number}`,
    display: "Null rate — prod/shop/public/orders",
    detail: {
      case: "execution",
      value: create(QualityExecutionReferenceSchema, {
        outcome: QualityStatus.FAIL,
        state: QualityExecutionState.COMPLETED,
        durationMs: 1200,
      }),
    },
  });
}

async function mountCard() {
  const wrapper = mount(QualityReferenceCard, {
    props: { number: 125 },
    global: {
      plugins: [i18n],
      stubs: {
        RouterLink: {
          props: ["to"],
          template: `<a :href="to"><slot /></a>`,
        },
      },
    },
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  mocks.resolveQualityReference.mockReset();
  clearQualityReferenceCache();
});

describe("QualityReferenceCard", () => {
  it("names the kind, the number and the state of an issue", async () => {
    mocks.resolveQualityReference.mockResolvedValue(issueReference(125));
    const wrapper = await mountCard();
    const text = wrapper.text();

    expect(text).toContain("Issue");
    expect(text).toContain("#125");
    expect(text).toContain("Null rate — prod/shop/public/orders");
    expect(text).toContain("Open");
    expect(text).toContain("Error");
    expect(text).toContain("3 runs observed it");
    expect(wrapper.find("a").attributes("href")).toBe(
      "/data-quality/issues/workspaces/ws/qualityIssues/r125"
    );
  });

  it("reports a run by its verdict and lifecycle", async () => {
    mocks.resolveQualityReference.mockResolvedValue(executionReference(4339));
    const wrapper = await mountCard();
    const text = wrapper.text();

    expect(wrapper.findComponent(QualityReferenceCard).props("number")).toBe(
      125
    );
    expect(text).toContain("Fail");
    expect(text).toContain("Completed");
    expect(text).toContain("1.2 s");
  });

  it("degrades an unknown number instead of showing a dead preview", async () => {
    mocks.resolveQualityReference.mockRejectedValue(
      new ConnectError("not found", Code.NotFound)
    );
    const wrapper = await mountCard();
    expect(wrapper.text()).toContain("No item uses this citation number.");
    expect(wrapper.find("a").exists()).toBe(false);
  });
});
