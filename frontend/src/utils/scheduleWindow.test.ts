import { create } from "@bufbuild/protobuf";
import {
  TimestampSchema,
  timestampDate,
  timestampFromDate,
} from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";
import {
  fromLocalDateTimeInput,
  HHMM_RE,
  toLocalDateTimeInput,
} from "./scheduleWindow";

describe("HHMM_RE", () => {
  it("accepts a zero-padded 24-hour clock time", () => {
    expect(HHMM_RE.test("00:00")).toBe(true);
    expect(HHMM_RE.test("09:05")).toBe(true);
    expect(HHMM_RE.test("23:59")).toBe(true);
  });

  it("rejects the values a time input would not produce", () => {
    for (const value of ["", "9:00", "24:00", "12:60", "12:00:00", "12-00"]) {
      expect(HHMM_RE.test(value), value).toBe(false);
    }
  });
});

describe("toLocalDateTimeInput", () => {
  it("formats a Timestamp as the local datetime-local value", () => {
    // Built from local parts, so the expectation holds in every timezone.
    const date = new Date(2026, 10, 1, 1, 5);
    const value = toLocalDateTimeInput(timestampFromDate(date));
    expect(value).toBe("2026-11-01T01:05");
  });

  it("renders an absent or unrepresentable timestamp as empty", () => {
    expect(toLocalDateTimeInput(undefined)).toBe("");
    const broken = create(TimestampSchema, {
      seconds: BigInt("9007199254740991"),
    });
    expect(toLocalDateTimeInput(broken)).toBe("");
  });
});

describe("fromLocalDateTimeInput", () => {
  it("reads a datetime-local value as local time", () => {
    const value = fromLocalDateTimeInput("2026-11-01T01:05");
    expect(value).toBeDefined();
    const date = timestampDate(value as NonNullable<typeof value>);
    expect([
      date.getFullYear(),
      date.getMonth(),
      date.getDate(),
      date.getHours(),
      date.getMinutes(),
    ]).toEqual([2026, 10, 1, 1, 5]);
  });

  it("round-trips through the input format", () => {
    const input = "2026-11-01T01:05";
    expect(toLocalDateTimeInput(fromLocalDateTimeInput(input))).toBe(input);
  });

  it("returns undefined for an empty or unparsable value", () => {
    expect(fromLocalDateTimeInput("")).toBeUndefined();
    expect(fromLocalDateTimeInput("not-a-date")).toBeUndefined();
  });
});
