import { afterEach, describe, expect, it, vi } from "vitest";
import { downloadBlob, fileTimestamp } from "./download";

describe("download", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("stamps a filename-safe local time", () => {
    expect(fileTimestamp(new Date(2026, 8, 26, 12, 8, 30))).toBe(
      "20260926-120830"
    );
  });

  it("downloads an assembled blob under its name", () => {
    const createObjectURL = vi.fn(() => "blob:report");
    const revokeObjectURL = vi.fn();
    vi.stubGlobal("URL", { createObjectURL, revokeObjectURL });
    const clicked: HTMLAnchorElement[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (
      this: HTMLAnchorElement
    ) {
      clicked.push(this);
    });
    const blob = new Blob(["<html></html>"], { type: "text/html" });

    downloadBlob(blob, "quality-report.html");

    expect(createObjectURL).toHaveBeenCalledWith(blob);
    expect(clicked[0]?.download).toBe("quality-report.html");
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:report");
    expect(document.body.querySelector("a")).toBeNull();
  });
});
