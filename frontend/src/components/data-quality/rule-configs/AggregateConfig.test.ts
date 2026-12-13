import { flushPromises, mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import { SelectItem } from "@/components/ui/select";
import { i18n } from "@/locales";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  QualityAggregateFunction,
  QualityRuleType,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { emptyConfig, type RuleConfigForm } from "@/utils/dataQualityForm";
import AggregateConfig from "./AggregateConfig.vue";

// Radix opens a select on pointerdown and calls pointer-capture APIs that jsdom
// does not implement.
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};

function mountConfig(engine?: Engine) {
  const model: RuleConfigForm = { ...emptyConfig(), aggregateColumn: "amount" };
  const wrapper = mount(AggregateConfig, {
    props: { ruleType: QualityRuleType.AGGREGATE, modelValue: model, engine },
    global: { plugins: [i18n] },
  });
  return { wrapper, model };
}

/** The function options the select renders once it is open. */
async function functionOptions(engine?: Engine) {
  const { wrapper } = mountConfig(engine);
  await wrapper.find("#dq-config-aggregate-function").trigger("pointerdown");
  await flushPromises();
  return wrapper
    .findAllComponents(SelectItem)
    .map((item) => item.props("value"));
}

describe("AggregateConfig", () => {
  it("offers every aggregate, percentile included, where the engine has one", async () => {
    expect(await functionOptions(Engine.POSTGRES)).toContain(
      String(QualityAggregateFunction.PERCENTILE)
    );
  });

  it("leaves the percentile out on an engine whose aggregate has no such function", async () => {
    const options = await functionOptions(Engine.CLICKHOUSE);
    expect(options).not.toContain(String(QualityAggregateFunction.PERCENTILE));
    // The rest of the catalog is unaffected.
    expect(options).toContain(String(QualityAggregateFunction.SUM));
    expect(options).toContain(String(QualityAggregateFunction.STDDEV));
  });

  it("does not treat an engine that has not loaded yet as a refusal", async () => {
    expect(await functionOptions(undefined)).toContain(
      String(QualityAggregateFunction.PERCENTILE)
    );
  });
});
