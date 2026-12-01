import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import QualityReferenceNumber from "./QualityReferenceNumber.vue";

describe("QualityReferenceNumber", () => {
  it("shows the number an owner cites", () => {
    const wrapper = mount(QualityReferenceNumber, { props: { number: 125n } });
    expect(wrapper.text()).toBe("#125");
  });

  it("renders nothing for the proto default, which is not a citation", () => {
    const wrapper = mount(QualityReferenceNumber, { props: { number: 0 } });
    expect(wrapper.text()).toBe("");
  });
});
