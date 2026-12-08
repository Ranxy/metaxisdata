import { CalendarDate, getLocalTimeZone, today } from "@internationalized/date";
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, it } from "vitest";
import { i18n } from "@/locales";
import DateRangePicker from "./DateRangePicker.vue";

/**
 * The picker is the one range control every filtered list reuses. It renders the
 * applied range on its trigger — the chip is the only sign the list is narrowed —
 * names what it filters, and applies a picked range only on Apply.
 */
describe("DateRangePicker", () => {
  // The popover renders in a portal outside the wrapper; a leftover one would
  // make a later assertion match text the current case never rendered.
  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("shows the applied range on its trigger, named by the filter", () => {
    const wrapper = mount(DateRangePicker, {
      props: {
        modelValue: {
          start: calendarDate(2026, 11, 1),
          end: calendarDate(2026, 11, 7),
        },
        label: "Created",
      },
      global: { plugins: [i18n] },
    });

    expect(wrapper.text()).toContain("11/01/2026 - 11/07/2026");
    expect(wrapper.find("button").attributes("aria-label")).toBe(
      "Created: 11/01/2026 - 11/07/2026"
    );
    wrapper.unmount();
  });

  it("names the filter and its hint, and falls back to the placeholder", async () => {
    const wrapper = mount(DateRangePicker, {
      attachTo: document.body,
      props: {
        modelValue: { start: undefined, end: undefined },
        label: "Created",
        hint: "Pick the day the report was published",
      },
      global: { plugins: [i18n] },
    });

    expect(wrapper.text()).toContain("Select date range");
    expect(wrapper.find("button").attributes("aria-label")).toBe(
      "Created: Select date range"
    );

    await openPopover(wrapper);

    expect(document.body.textContent).toContain("Created");
    expect(document.body.textContent).toContain(
      "Pick the day the report was published"
    );
    wrapper.unmount();
  });

  it("emits the cleared range only when Apply is pressed", async () => {
    const wrapper = mount(DateRangePicker, {
      attachTo: document.body,
      props: {
        modelValue: {
          start: calendarDate(2026, 11, 1),
          end: calendarDate(2026, 11, 7),
        },
        label: "Created",
      },
      global: { plugins: [i18n] },
    });

    await openPopover(wrapper);
    await mustButton("Clear range").click();
    await flushPromises();
    expect(wrapper.emitted("update:modelValue")).toBeUndefined();

    await mustButton("Apply range").click();
    await flushPromises();

    expect(wrapper.emitted("update:modelValue")).toEqual([
      [{ start: undefined, end: undefined }],
    ]);
    expect(wrapper.emitted("apply")).toHaveLength(1);
    wrapper.unmount();
  });

  // The user path the pages rely on: two days picked in the calendar reach the
  // list as that window. It also pins that the calendar still writes into the
  // picker's draft, which the Clear/Apply case alone would not catch.
  it("applies the days picked in the calendar", async () => {
    const wrapper = mount(DateRangePicker, {
      attachTo: document.body,
      props: {
        modelValue: { start: undefined, end: undefined },
        label: "Created",
      },
      global: { plugins: [i18n] },
    });

    await openPopover(wrapper);
    const month = today(getLocalTimeZone());
    await mustCalendarDay("3").click();
    await flushPromises();
    await mustCalendarDay("5").click();
    await flushPromises();

    await mustButton("Apply range").click();
    await flushPromises();

    const [[range]] = wrapper.emitted("update:modelValue") as [
      [{ start: { toString(): string }; end: { toString(): string } }],
    ];
    expect(range.start.toString()).toBe(`${month.year}-${pad(month.month)}-03`);
    expect(range.end.toString()).toBe(`${month.year}-${pad(month.month)}-05`);
    wrapper.unmount();
  });
});

function calendarDate(year: number, month: number, day: number) {
  return new CalendarDate(year, month, day);
}

async function openPopover(wrapper: ReturnType<typeof mount>) {
  await wrapper.find("button").trigger("click");
  await flushPromises();
}

function pad(value: number): string {
  return String(value).padStart(2, "0");
}

/** The portal holds the popover's buttons, so the wrapper cannot find them. */
function buttonByText(text: string) {
  return Array.from(document.querySelectorAll("button")).find(
    (button) => button.textContent?.trim() === text
  );
}

function mustButton(text: string): HTMLElement {
  const button = buttonByText(text);
  expect(button, `the popover has a "${text}" button`).toBeDefined();
  return button as HTMLElement;
}

/** One in-month day cell of the calendar, matched by the number it shows. */
function mustCalendarDay(day: string): HTMLElement {
  const cell = Array.from(
    document.querySelectorAll<HTMLElement>(
      "[data-radix-vue-calendar-cell-trigger]:not([data-disabled]):not([data-outside-view])"
    )
  ).find((trigger) => trigger.textContent?.trim() === day);
  expect(cell, `the calendar shows day ${day}`).toBeDefined();
  return cell as HTMLElement;
}
