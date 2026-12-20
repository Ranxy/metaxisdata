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
    // Hive's is approximate but still a percentile the server compiles, so the
    // editor has to offer it — the note above the field, not a missing option,
    // is what states the difference.
    for (const engine of [
      Engine.POSTGRES,
      Engine.MSSQL,
      Engine.HIVE,
      Engine.CLICKHOUSE,
    ]) {
      expect(await functionOptions(engine), String(engine)).toContain(
        String(QualityAggregateFunction.PERCENTILE)
      );
    }
  });

  it("leaves the percentile out on an engine whose aggregate has no such function", async () => {
    const options = await functionOptions(Engine.MYSQL);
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

/** A form whose aggregate reads a percentile, which the notes below are about. */
function mountPercentileConfig(
  engine: Engine | undefined,
  function_ = QualityAggregateFunction.PERCENTILE
) {
  const model: RuleConfigForm = {
    ...emptyConfig(),
    aggregateColumn: "amount",
    aggregateFunction: function_,
    percentile: "99",
  };
  return mount(AggregateConfig, {
    props: { ruleType: QualityRuleType.AGGREGATE, modelValue: model, engine },
    global: { plugins: [i18n] },
  });
}

// Hive's only percentile aggregate is approximate, so the editor says so where the
// percentile is entered instead of leaving it to the operator guide.
describe("AggregateConfig percentile note", () => {
  const note = i18n.global.t("dataQuality.editor.percentileApproximateHint");

  it("states that a Hive or ClickHouse percentile is approximate", () => {
    expect(mountPercentileConfig(Engine.HIVE).text()).toContain(note);
    expect(mountPercentileConfig(Engine.CLICKHOUSE).text()).toContain(note);
  });

  it("omits the note on an engine with an interpolating percentile", () => {
    expect(mountPercentileConfig(Engine.POSTGRES).text()).not.toContain(note);
  });

  it("omits the note when the percentile is not the chosen aggregate", () => {
    expect(
      mountPercentileConfig(Engine.HIVE, QualityAggregateFunction.SUM).text()
    ).not.toContain(note);
  });

  it("omits the note until the engine is known", () => {
    expect(mountPercentileConfig(undefined).text()).not.toContain(note);
  });
});

// The percentile range is the engine's own: Hive's approximate aggregate requires its
// fraction strictly between 0 and 1, so 0 and 100 have to be asked for as Minimum and
// Maximum while the interpolating engines answer them directly.
describe("AggregateConfig percentile range hint", () => {
  const hiveHint = i18n.global.t("dataQuality.editor.percentileHiveHint");
  const openRangeHint = i18n.global.t("dataQuality.editor.percentileHint");

  it("states Hive's closed-off endpoints where the percentile is entered", () => {
    const text = mountPercentileConfig(Engine.HIVE).text();
    expect(text).toContain(hiveHint);
    expect(text).not.toContain(openRangeHint);
  });

  it("keeps the open range on an engine that interpolates", () => {
    const text = mountPercentileConfig(Engine.POSTGRES).text();
    expect(text).toContain(openRangeHint);
    expect(text).not.toContain(hiveHint);
  });

  it("keeps the open range on ClickHouse, which answers 0 and 100", () => {
    const text = mountPercentileConfig(Engine.CLICKHOUSE).text();
    expect(text).toContain(openRangeHint);
    expect(text).not.toContain(hiveHint);
  });
});
