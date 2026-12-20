<template>
  <div class="grid gap-4 sm:grid-cols-2">
    <ColumnSelect
      :model-value="config.aggregateColumn ?? ''"
      :columns="columnDetails"
      :id="fieldId('aggregateColumn')"
      :required="requiredFor(ruleType, 'aggregateColumn')"
      :error="errorFor(fieldErrors, 'aggregateColumn')"
      :label="t('dataQuality.editor.column')"
      :hint="t('dataQuality.editor.columnHint')"
      @update:model-value="(value) => (config.aggregateColumn = String(value))"
    />
    <div class="flex flex-col gap-1.5">
      <Label for="dq-config-aggregate-function">
        {{ t("dataQuality.editor.aggregateFunction") }}
      </Label>
      <Select v-model="aggregateFunctionModel">
        <SelectTrigger id="dq-config-aggregate-function">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem
            v-for="fn in aggregateFunctions"
            :key="fn"
            :value="String(fn)"
          >
            {{ t(qualityAggregateFunctionKey(fn)) }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>
    <FormField
      v-if="aggregateFunctionModel === String(QualityAggregateFunction.PERCENTILE)"
      v-model="config.percentile"
      type="number"
      :label="t('dataQuality.editor.percentile')"
      :hint="percentileHint"
    />
    <p
      v-if="approximatePercentile"
      class="text-sm text-muted-foreground sm:col-span-2"
    >
      {{ t("dataQuality.editor.percentileApproximateHint") }}
    </p>
    <FormField
      v-if="!thresholdsHidden"
      v-model="config.aggMin"
      :id="fieldId('aggMin')"
      :required="requiredFor(ruleType, 'aggMin')"
      :error="errorFor(fieldErrors, 'aggMin')"
      type="number"
      :label="t('dataQuality.editor.minValue')"
    />
    <FormField
      v-if="!thresholdsHidden"
      v-model="config.aggMax"
      :id="fieldId('aggMax')"
      :required="requiredFor(ruleType, 'aggMax')"
      :error="errorFor(fieldErrors, 'aggMax')"
      type="number"
      :label="t('dataQuality.editor.maxValue')"
    />
    <FormField
      v-if="!thresholdsHidden"
      v-model="config.aggWarnMin"
      :id="fieldId('aggWarnMin')"
      :required="requiredFor(ruleType, 'aggWarnMin')"
      :error="errorFor(fieldErrors, 'aggWarnMin')"
      type="number"
      :label="t('dataQuality.editor.warnMin')"
    />
    <FormField
      v-if="!thresholdsHidden"
      v-model="config.aggWarnMax"
      :id="fieldId('aggWarnMax')"
      :required="requiredFor(ruleType, 'aggWarnMax')"
      :error="errorFor(fieldErrors, 'aggWarnMax')"
      type="number"
      :label="t('dataQuality.editor.warnMax')"
    />
  </div>
  <CheckboxField
    v-if="!thresholdsHidden"
    v-model="config.aggInclusive"
    :label="t('dataQuality.editor.inclusive')"
  />
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import ColumnSelect from "@/components/common/ColumnSelect.vue";
import FormField from "@/components/ui/form-field/FormField.vue";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { QualityAggregateFunction } from "@/types/proto-es/v1/data_quality_service_pb";
import { qualityAggregateFunctionKey } from "@/utils/dataQuality";
import {
  aggregateFunctionsFor,
  type RuleConfigForm,
} from "@/utils/dataQualityForm";
import CheckboxField from "../CheckboxField.vue";
import {
  errorFor,
  fieldId,
  type RuleConfigSectionProps,
  requiredFor,
} from "./ruleConfigField";

const props = withDefaults(defineProps<RuleConfigSectionProps>(), {
  columnDetails: () => [],
  fieldErrors: () => ({}),
});

const config = defineModel<RuleConfigForm>({ required: true });
const { t } = useI18n();

/** A percentile is offered only where the engine's aggregate can compute one. */
const aggregateFunctions = computed(() => aggregateFunctionsFor(props.engine));

/**
 * Whether the chosen percentile is an approximate one. Hive derives it from a
 * histogram and ClickHouse from a reservoir sample, so the observed value is a
 * value from the data rather than an interpolation between two, and the check's
 * bounds are read against that. The note states it before the rule is saved, not
 * only in the operator guide.
 */
const approximatePercentile = computed(
  () =>
    (props.engine === Engine.HIVE || props.engine === Engine.CLICKHOUSE) &&
    aggregateFunctionModel.value === String(QualityAggregateFunction.PERCENTILE)
);

/**
 * The percentile range the engine answers. Hive's approximate aggregate takes its
 * fraction strictly between 0 and 1, so its range ends at 1 and 99 with the extremes
 * left to MIN and MAX; the interpolating engines and ClickHouse's quantile answer 0
 * and 100. Stating the range before the rule is saved keeps the difference from
 * arriving as a refusal after a save that looked fine.
 */
const percentileHint = computed(() =>
  t(
    props.engine === Engine.HIVE &&
      aggregateFunctionModel.value ===
        String(QualityAggregateFunction.PERCENTILE)
      ? "dataQuality.editor.percentileHiveHint"
      : "dataQuality.editor.percentileHint"
  )
);

const aggregateFunctionModel = computed({
  get: () =>
    String(config.value.aggregateFunction ?? QualityAggregateFunction.SUM),
  set: (value: string) => {
    config.value.aggregateFunction = Number(value) as QualityAggregateFunction;
  },
});
</script>
