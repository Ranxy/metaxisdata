import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { i18n } from "@/locales";
import {
  type QualityAgentFile,
  QualityAgentFileSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import QualityAgentFileList from "./QualityAgentFileList.vue";

const mocks = vi.hoisted(() => ({
  downloadQualityAgentFile: vi.fn(),
  downloadBlob: vi.fn(),
  notifyError: vi.fn(),
}));

vi.mock("@/api/data-quality", () => ({
  downloadQualityAgentFile: mocks.downloadQualityAgentFile,
}));

vi.mock("@/utils/download", () => ({
  downloadBlob: mocks.downloadBlob,
}));

vi.mock("@/lib/notify", () => ({
  notify: {
    error: mocks.notifyError,
    success: vi.fn(),
    warning: vi.fn(),
    info: vi.fn(),
  },
}));

function file(overrides: Partial<QualityAgentFile> = {}): QualityAgentFile {
  return create(QualityAgentFileSchema, {
    name: "workspaces/ws/qualityAgentFiles/f1",
    displayName: "results.csv",
    contentType: "text/csv",
    sizeBytes: 12_800n,
    ...overrides,
  });
}

function mountList(files: QualityAgentFile[]) {
  return mount(QualityAgentFileList, {
    props: { files },
    global: { plugins: [i18n] },
  });
}

describe("QualityAgentFileList", () => {
  beforeEach(() => {
    i18n.global.locale.value = "en-US";
    mocks.downloadQualityAgentFile.mockReset();
    mocks.downloadBlob.mockReset();
    mocks.notifyError.mockReset();
  });

  it("stacks every attachment of one message", () => {
    const wrapper = mountList([
      file(),
      file({
        name: "workspaces/ws/qualityAgentFiles/f2",
        displayName: "appendix.md",
        contentType: "text/markdown",
        sizeBytes: 2048n,
      }),
    ]);

    expect(wrapper.text()).toContain("results.csv");
    expect(wrapper.text()).toContain("12.5 KB · text/csv");
    expect(wrapper.text()).toContain("appendix.md");
    expect(wrapper.text()).toContain("2.0 KB · text/markdown");
    expect(wrapper.findAll("button")).toHaveLength(2);
  });

  it("downloads the file under its display name with the message's type", async () => {
    mocks.downloadQualityAgentFile.mockResolvedValue(new Blob(["a,b\n"]));
    const wrapper = mountList([file()]);

    await wrapper.find("button").trigger("click");
    await flushPromises();

    expect(mocks.downloadQualityAgentFile).toHaveBeenCalledWith(
      "workspaces/ws/qualityAgentFiles/f1",
      expect.any(AbortSignal)
    );
    expect(mocks.downloadBlob).toHaveBeenCalledTimes(1);
    const [blob, fileName] = mocks.downloadBlob.mock.calls[0];
    expect(fileName).toBe("results.csv");
    expect((blob as Blob).type).toBe("text/csv");
    expect(await (blob as Blob).text()).toBe("a,b\n");
  });

  it("gives the download button its accessible name", () => {
    const wrapper = mountList([file()]);

    expect(wrapper.find("button").attributes("aria-label")).toBe(
      "Download results.csv"
    );
  });

  it("reports a failed download and stays clickable", async () => {
    mocks.downloadQualityAgentFile.mockRejectedValue(new Error("gone"));
    const wrapper = mountList([file()]);

    await wrapper.find("button").trigger("click");
    await flushPromises();

    expect(mocks.notifyError).toHaveBeenCalledWith(
      i18n.global.t("qualityAgent.fileDownloadFailed")
    );
    expect(mocks.downloadBlob).not.toHaveBeenCalled();
    expect(wrapper.find("button").attributes("disabled")).toBeUndefined();
  });

  it("discards a partial document when the download fails mid-stream", async () => {
    let fail!: (error: unknown) => void;
    mocks.downloadQualityAgentFile.mockReturnValue(
      new Promise<Blob>((_resolve, reject) => {
        fail = reject;
      })
    );
    const wrapper = mountList([file()]);

    await wrapper.find("button").trigger("click");
    // The transfer has started; bytes may already have arrived.
    expect(wrapper.find("button").attributes("aria-busy")).toBe("true");

    fail(new Error("The stream ended before the file was complete."));
    await flushPromises();

    expect(mocks.notifyError).toHaveBeenCalledWith(
      i18n.global.t("qualityAgent.fileDownloadFailed")
    );
    expect(mocks.downloadBlob).not.toHaveBeenCalled();
  });

  it("aborts an in-flight download when the card unmounts", async () => {
    let signal: AbortSignal | undefined;
    mocks.downloadQualityAgentFile.mockImplementation(
      (_name: string, aborted?: AbortSignal) => {
        signal = aborted;
        return new Promise<Blob>((_resolve, reject) => {
          aborted?.addEventListener("abort", () =>
            reject(new DOMException("The download was aborted.", "AbortError"))
          );
        });
      }
    );
    const wrapper = mountList([file()]);

    await wrapper.find("button").trigger("click");
    expect(signal?.aborted).toBe(false);

    wrapper.unmount();
    await flushPromises();

    expect(signal?.aborted).toBe(true);
    expect(mocks.notifyError).not.toHaveBeenCalled();
    expect(mocks.downloadBlob).not.toHaveBeenCalled();
  });

  it("shows a spinner and disables the button while downloading", async () => {
    let resolve!: (blob: Blob) => void;
    mocks.downloadQualityAgentFile.mockReturnValue(
      new Promise<Blob>((fn) => {
        resolve = fn;
      })
    );
    const wrapper = mountList([file()]);

    await wrapper.find("button").trigger("click");

    const button = wrapper.find("button");
    expect(button.attributes("disabled")).toBeDefined();
    expect(button.attributes("aria-busy")).toBe("true");
    expect(button.find(".animate-spin").exists()).toBe(true);
    expect(button.attributes("aria-label")).toBe("Downloading…");

    resolve(new Blob(["bytes"]));
    await flushPromises();

    expect(wrapper.find("button").attributes("disabled")).toBeUndefined();
    expect(wrapper.find("button").attributes("aria-busy")).toBeUndefined();
    expect(mocks.downloadBlob).toHaveBeenCalledTimes(1);
  });

  it("cuts a long name in the middle and keeps its extension", () => {
    const displayName =
      "quarterly-quality-report-for-every-supervised-table-final.csv";
    const wrapper = mountList([file({ displayName })]);

    const name = wrapper.find("p").text();
    expect(name).toContain("…");
    expect(name.endsWith(".csv")).toBe(true);
    expect(name.length).toBeLessThan(displayName.length);
    // The full value stays reachable for a reader who hovers the row.
    expect(wrapper.find("p").attributes("title")).toBe(displayName);
  });

  it("cuts an emoji-bearing name by code point, never between surrogates", () => {
    // The emoji sits exactly where the head cut falls in UTF-16 units, so a
    // slice-based cut would keep only its high surrogate.
    const displayName = `report-${"x".repeat(12)}😀${"y".repeat(30)}.csv`;
    const wrapper = mountList([file({ displayName })]);

    const name = wrapper.find("p").text();
    expect(name).toContain("…");
    expect(name).toContain("😀");
    expect(name.endsWith(".csv")).toBe(true);
    // A lone surrogate renders as a replacement glyph.
    expect(name).not.toMatch(
      /[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/
    );
  });
});
