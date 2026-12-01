import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import {
  type QualityReference,
  QualityReferenceKind,
  QualityReferenceSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  clearQualityReferenceCache,
  useQualityReference,
} from "./useQualityReference";

const mocks = vi.hoisted(() => ({ resolveQualityReference: vi.fn() }));

vi.mock("@/api/data-quality", () => ({
  resolveQualityReference: mocks.resolveQualityReference,
}));

function reference(number: number): QualityReference {
  return create(QualityReferenceSchema, {
    number: BigInt(number),
    kind: QualityReferenceKind.ISSUE,
    name: "workspaces/ws/qualityIssues/r1",
    route: "/data-quality/issues/workspaces/ws/qualityIssues/r1",
    display: "Null rate",
  });
}

function mount(number: number) {
  const target = ref(number);
  const scope = effectScope();
  const result = scope.run(() => useQualityReference(target));
  if (!result) {
    throw new Error("the composable did not run");
  }
  return { target, ...result, dispose: () => scope.stop() };
}

beforeEach(() => {
  mocks.resolveQualityReference.mockReset();
  clearQualityReferenceCache();
});

describe("useQualityReference", () => {
  it("resolves the number into the entity the card shows", async () => {
    mocks.resolveQualityReference.mockResolvedValue(reference(125));
    const harness = mount(125);
    await flushPromises();
    await nextTick();

    expect(mocks.resolveQualityReference).toHaveBeenCalledWith(125);
    expect(harness.state.value).toBe("ready");
    expect(harness.reference.value?.display).toBe("Null rate");
    harness.dispose();
  });

  it("reuses a settled answer instead of reading it again", async () => {
    mocks.resolveQualityReference.mockResolvedValue(reference(125));
    const first = mount(125);
    await flushPromises();
    first.dispose();

    const second = mount(125);
    await flushPromises();
    expect(mocks.resolveQualityReference).toHaveBeenCalledTimes(1);
    expect(second.reference.value?.number).toBe(125n);
    second.dispose();
  });

  it("treats NotFound as an unavailable citation and caches that too", async () => {
    mocks.resolveQualityReference.mockRejectedValue(
      new ConnectError("not found", Code.NotFound)
    );
    const harness = mount(125);
    await flushPromises();

    expect(harness.state.value).toBe("unavailable");
    expect(harness.reference.value).toBeNull();

    const second = mount(125);
    await flushPromises();
    expect(mocks.resolveQualityReference).toHaveBeenCalledTimes(1);
    second.dispose();
    harness.dispose();
  });

  it("separates a failed read from a citation that does not exist", async () => {
    mocks.resolveQualityReference.mockRejectedValue(
      new ConnectError("unavailable", Code.Unavailable)
    );
    const harness = mount(125);
    await flushPromises();

    expect(harness.state.value).toBe("failed");
    harness.dispose();
  });

  it("shares one read between two cards showing the same number", async () => {
    let resolveRequest!: (value: QualityReference) => void;
    mocks.resolveQualityReference.mockImplementationOnce(
      () =>
        new Promise<QualityReference>((resolve) => (resolveRequest = resolve))
    );
    const first = mount(125);
    const second = mount(125);
    await nextTick();
    expect(mocks.resolveQualityReference).toHaveBeenCalledTimes(1);

    resolveRequest(reference(125));
    await flushPromises();
    expect(first.reference.value?.number).toBe(125n);
    expect(second.reference.value?.number).toBe(125n);
    first.dispose();
    second.dispose();
  });

  it("bounds the cache instead of growing with every hover", async () => {
    for (let number = 1; number <= 101; number += 1) {
      mocks.resolveQualityReference.mockResolvedValueOnce(reference(number));
      const harness = mount(number);
      await flushPromises();
      harness.dispose();
    }
    expect(mocks.resolveQualityReference).toHaveBeenCalledTimes(101);

    // The oldest entry was evicted, so the first number is read again.
    mocks.resolveQualityReference.mockResolvedValueOnce(reference(1));
    const again = mount(1);
    await flushPromises();
    expect(mocks.resolveQualityReference).toHaveBeenCalledTimes(102);
    again.dispose();
  });

  it("stays idle without a number", async () => {
    const harness = mount(0);
    await flushPromises();
    expect(harness.state.value).toBe("idle");
    expect(mocks.resolveQualityReference).not.toHaveBeenCalled();
    harness.dispose();
  });

  it("ignores a read that settles after the card moved to another number", async () => {
    let resolveFirst!: (value: QualityReference) => void;
    mocks.resolveQualityReference.mockImplementationOnce(
      () => new Promise<QualityReference>((resolve) => (resolveFirst = resolve))
    );
    const harness = mount(125);
    await nextTick();

    mocks.resolveQualityReference.mockResolvedValueOnce(reference(7));
    harness.target.value = 7;
    await nextTick();
    await flushPromises();

    resolveFirst(reference(125));
    await flushPromises();
    expect(harness.reference.value?.number).toBe(7n);
    harness.dispose();
  });
});
