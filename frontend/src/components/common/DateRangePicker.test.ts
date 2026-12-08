import { CalendarDate } from "@internationalized/date";
import { flushPromises, mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import { i18n } from "@/locales";
import DateRangePicker from "./DateRangePicker.vue";

/**
 * The picker is the one range control every filtered list reuses. It renders the
 * applied range on its trigger — the chip is the only sign the list is narrowed —
 * and names what it filters inside the popover.
 */
describe("DateRangePicker", () => {
  it("shows the applied range on its trigger", () => {
    const wrapper = mount(DateRangePicker, {
      props: {
        modelValue: {
          start: new CalendarDate(2026, 11, 1),
          end: new CalendarDate(2026, 11, 7),
        },
        label: "Created",
      },
      global: { plugins: [i18n] },
    });

    expect(wrapper.text()).toContain("11/01/2026 - 11/07/2026");
    wrapper.unmount();
  });

  it("falls back to the placeholder, and names the filter and its hint when opened", async () => {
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

    await wrapper.find("button").trigger("click");
    await flushPromises();

    expect(document.body.textContent).toContain("Created");
    expect(document.body.textContent).toContain(
      "Pick the day the report was published"
    );
    wrapper.unmount();
  });
  it("emits the cleared range only when Apply is pressed", async () => {
    const applied = {
      start: new CalendarDate(2026, 11, 1),
      end: new CalendarDate(2026, 11, 7),
    };
    const wrapper = mount(DateRangePicker, {
      attachTo: document.body,
      props: { modelValue: applied, label: "Created" },
      global: { plugins: [i18n] },
    });

    await wrapper.find("button").trigger("click");
    await flushPromises();
    await buttonByText("Clear range")?.click();
    await flushPromises();
    expect(wrapper.emitted("update:modelValue")).toBeUndefined();

    await buttonByText("Apply range")?.click();
    await flushPromises();

    expect(wrapper.emitted("update:modelValue")).toEqual([
      [{ start: undefined, end: undefined }],
    ]);
    expect(wrapper.emitted("apply")).toHaveLength(1);
    wrapper.unmount();
  });
});

/** The popover renders in a portal, so its buttons are outside the wrapper. */
function buttonByText(text: string) {
  return Array.from(document.querySelectorAll("button")).find(
    (button) => button.textContent?.trim() === text
  );
}
