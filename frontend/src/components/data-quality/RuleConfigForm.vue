<template>
  <div class="space-y-5">
    <p
      v-for="(hint, index) in visibleOneOfHints"
      :key="index"
      class="rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground"
    >
      {{ t("dataQuality.schema.atLeastOneHint", { fields: hint }) }}
    </p>

    <!-- Where the bounds come from. A type that cannot learn one keeps only the
         fixed form, so a legacy rule or a draft never shows a dead choice. -->
    <div
      v-if="baselineSupported"
      class="space-y-3 rounded-md border border-dashed p-3"
    >
      <div class="flex flex-col gap-1.5">
        <Label>{{ t("dataQuality.editor.thresholdSource") }}</Label>
        <Select v-model="thresholdModeModel">
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem :value="String(QualityThresholdMode.STATIC)">
              {{ t("dataQuality.thresholdMode.static") }}
            </SelectItem>
            <SelectItem :value="String(QualityThresholdMode.BASELINE)">
              {{ t("dataQuality.thresholdMode.baseline") }}
            </SelectItem>
          </SelectContent>
        </Select>
        <p class="text-xs text-muted-foreground">
          {{
            baselineMode
              ? t("dataQuality.editor.baselineHint")
              : t("dataQuality.editor.staticHint")
          }}
        </p>
      </div>
      <div
        v-if="baselineMode"
        class="grid gap-4 sm:grid-cols-2"
      >
        <div class="flex flex-col gap-1.5">
          <Label>{{ t("dataQuality.editor.baselineSensitivity") }}</Label>
          <Select v-model="sensitivityModel">
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem
                v-for="option in sensitivityOptions"
                :key="option.value"
                :value="String(option.value)"
              >
                {{ t(option.key) }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div
          v-if="baselineTwoSided"
          class="flex flex-col gap-1.5"
        >
          <Label>{{ t("dataQuality.editor.baselineDirection") }}</Label>
          <Select v-model="directionModel">
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem
                v-for="option in directionOptions"
                :key="option.value"
                :value="String(option.value)"
              >
                {{ t(option.key) }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
        <FormField
          v-model="baseline.windowDays"
          :id="fieldId('windowDays')"
          type="number"
          :label="t('dataQuality.editor.baselineWindowDays')"
          :hint="t('dataQuality.editor.baselineWindowDaysHint')"
        />
        <FormField
          v-model="baseline.minSamples"
          :id="fieldId('minSamples')"
          type="number"
          :label="t('dataQuality.editor.baselineMinSamples')"
          :hint="t('dataQuality.editor.baselineMinSamplesHint')"
        />
      </div>
      <div
        v-if="baselineMode"
        class="flex flex-wrap items-center gap-2"
      >
        <Button
          variant="outline"
          size="sm"
          type="button"
          @click="resetBaseline"
        >
          {{ t("dataQuality.editor.baselineReset") }}
        </Button>
        <span
          v-if="baseline.resetAfterUnixMs > 0"
          class="text-xs text-muted-foreground"
        >
          {{
            t("dataQuality.editor.baselineResetAt", {
              time: resetAtLabel,
            })
          }}
        </span>
      </div>
    </div>

    <!-- Shared by every threshold-carrying config: the unit the fail/warn values
         are read in, and the values themselves. custom SQL has no row total, so
         it keeps the fail/warn pair but never the unit. A learned baseline reads
         neither the values nor a fixed pair, but the unit still decides what it
         learns (rows or a percentage), so that selector stays. -->
    <div
      v-if="isCountRule || ruleType === QualityRuleType.CUSTOM_SQL"
      class="grid gap-4 sm:grid-cols-3"
    >
      <div
        v-if="isCountRule"
        class="flex flex-col gap-1.5"
      >
        <Label>{{ t("dataQuality.editor.thresholdMetric") }}</Label>
        <Select v-model="thresholdMetricModel">
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem :value="String(QualityThresholdMetric.COUNT)">
              {{ t("dataQuality.thresholdMetric.count") }}
            </SelectItem>
            <SelectItem :value="String(QualityThresholdMetric.PERCENT)">
              {{ t("dataQuality.thresholdMetric.percent") }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
      <FormField
        v-if="showStaticThresholds"
        v-model="config.failThreshold"
        :id="fieldId('failThreshold')"
        :required="requiredFor('failThreshold')"
        :error="errorFor('failThreshold')"
        type="number"
        :label="t('dataQuality.editor.failThreshold')"
        :hint="
          isCountRule ? t('dataQuality.editor.thresholdHint') : undefined
        "
      />
      <FormField
        v-if="showStaticThresholds"
        v-model="config.warnThreshold"
        :id="fieldId('warnThreshold')"
        :required="requiredFor('warnThreshold')"
        :error="errorFor('warnThreshold')"
        type="number"
        :label="t('dataQuality.editor.warnThreshold')"
      />
    </div>

    <RowCountConfig
      v-if="isRowCountRule"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <NullPercentConfig
      v-else-if="ruleType === QualityRuleType.NULL_PERCENT"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <UniquenessConfig
      v-else-if="
        ruleType === QualityRuleType.UNIQUE ||
        ruleType === QualityRuleType.UNIQUE_COMBINATION
      "
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <AcceptedValuesConfig
      v-else-if="ruleType === QualityRuleType.ACCEPTED_VALUES"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <RangeConfig
      v-else-if="ruleType === QualityRuleType.RANGE"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <ScalarConfig
      v-else-if="
        ruleType === QualityRuleType.REGEX ||
        ruleType === QualityRuleType.STRING_LENGTH ||
        ruleType === QualityRuleType.REFERENTIAL_INTEGRITY
      "
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <CrossColumnConfig
      v-else-if="ruleType === QualityRuleType.CROSS_COLUMN"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <FreshnessConfig
      v-else-if="ruleType === QualityRuleType.FRESHNESS"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <CustomSQLConfig
      v-else-if="ruleType === QualityRuleType.CUSTOM_SQL"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <SchemaDriftConfig
      v-else-if="ruleType === QualityRuleType.SCHEMA_DRIFT"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <GroupCheckConfig
      v-else-if="ruleType === QualityRuleType.GROUP_CHECK"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <SegmentCheckConfig
      v-else-if="ruleType === QualityRuleType.SEGMENT_CHECK"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <AggregateConfig
      v-else-if="ruleType === QualityRuleType.AGGREGATE"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :engine="engine"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <CrossTableConfig
      v-else-if="ruleType === QualityRuleType.CROSS_TABLE"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <CelConfig
      v-else-if="ruleType === QualityRuleType.CEL_EXPRESSION"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
    <StandardCodeConfig
      v-else-if="ruleType === QualityRuleType.STANDARD_CODE"
      v-model="config"
      :rule-type="ruleType"
      :column-details="columnDetails"
      :field-errors="fieldErrors"
      :thresholds-hidden="thresholdsHidden"
    />
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import { Button } from "@/components/ui/button";
import FormField from "@/components/ui/form-field/FormField.vue";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { Engine } from "@/types/proto-es/v1/common_pb";
import {
  QualityBaselineDirection,
  QualityRuleType,
  QualityThresholdMetric,
  QualityThresholdMode,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { QualityBaselineSensitivity } from "@/types/proto-es/v1/setting_service_pb";
import {
  baselineIsTwoSided,
  defaultBaselineDirection,
  showsStaticThresholds,
  supportsBaseline,
} from "@/utils/dataQualityBaseline";
import {
  type BaselineFormState,
  isThresholdMetricType,
  type RuleConfigForm,
  type TargetColumnDetail,
} from "@/utils/dataQualityForm";
import { oneOfGroups } from "@/utils/dataQualitySchema";
import AcceptedValuesConfig from "./rule-configs/AcceptedValuesConfig.vue";
import AggregateConfig from "./rule-configs/AggregateConfig.vue";
import CelConfig from "./rule-configs/CelConfig.vue";
import CrossColumnConfig from "./rule-configs/CrossColumnConfig.vue";
import CrossTableConfig from "./rule-configs/CrossTableConfig.vue";
import CustomSQLConfig from "./rule-configs/CustomSQLConfig.vue";
import FreshnessConfig from "./rule-configs/FreshnessConfig.vue";
import GroupCheckConfig from "./rule-configs/GroupCheckConfig.vue";
import NullPercentConfig from "./rule-configs/NullPercentConfig.vue";
import RangeConfig from "./rule-configs/RangeConfig.vue";
import RowCountConfig from "./rule-configs/RowCountConfig.vue";
import {
  errorFor as fieldError,
  fieldId,
  requiredFor as fieldRequired,
} from "./rule-configs/ruleConfigField";
import ScalarConfig from "./rule-configs/ScalarConfig.vue";
import SchemaDriftConfig from "./rule-configs/SchemaDriftConfig.vue";
import SegmentCheckConfig from "./rule-configs/SegmentCheckConfig.vue";
import StandardCodeConfig from "./rule-configs/StandardCodeConfig.vue";
import UniquenessConfig from "./rule-configs/UniquenessConfig.vue";

/**
 * The config fields of one rule type: the shared threshold block, then the
 * section that owns this rule family. Each family is a component of its own
 * (`rule-configs/`), so adding a rule type touches one small file instead of a
 * thousand-line template.
 */

const props = withDefaults(
  defineProps<{
    ruleType: QualityRuleType;
    /** Used by the schema-drift snapshot's "fill from target" action. */
    columnDetails?: TargetColumnDetail[];
    /** The target's engine, for a section that describes what it does differently. */
    engine?: Engine;
    /** Inline errors keyed by config field, from the editor's pre-flight check. */
    fieldErrors?: Record<string, string>;
  }>(),
  { columnDetails: () => [], fieldErrors: () => ({}) }
);

const config = defineModel<RuleConfigForm>({ required: true });
const thresholdMetric = defineModel<QualityThresholdMetric>("thresholdMetric", {
  required: true,
});
const thresholdMode = defineModel<QualityThresholdMode>("thresholdMode", {
  required: true,
});
const baseline = defineModel<BaselineFormState>("baseline", { required: true });

const { t } = useI18n();

function requiredFor(field: string): boolean {
  return fieldRequired(props.ruleType, field);
}

function errorFor(field: string): string {
  return fieldError(props.fieldErrors, field);
}

/** One line per "at least one of" group, so the group's rule is visible. */
const oneOfHints = computed(() =>
  [...oneOfGroups(props.ruleType).values()].map((fields) =>
    fields.map((field) => t(field.labelKey)).join(" / ")
  )
);

/**
 * The groups whose fields the learned mode hides, so their "at least one of" line
 * would name inputs that are not on screen.
 */
const visibleOneOfHints = computed(() =>
  showsStaticThresholds(thresholdMode.value, props.ruleType)
    ? oneOfHints.value
    : []
);

const isCountRule = computed(() => isThresholdMetricType(props.ruleType));
const isRowCountRule = computed(
  () =>
    props.ruleType === QualityRuleType.ROW_COUNT ||
    props.ruleType === QualityRuleType.ROW_COUNT_CHANGE
);

const baselineSupported = computed(() => supportsBaseline(props.ruleType));
const baselineMode = computed(
  () =>
    baselineSupported.value &&
    thresholdMode.value === QualityThresholdMode.BASELINE
);
/** Whether the fixed fail/warn inputs are the bounds the check actually judges with. */
const showStaticThresholds = computed(() =>
  showsStaticThresholds(thresholdMode.value, props.ruleType)
);
const thresholdsHidden = computed(() => !showStaticThresholds.value);
const baselineTwoSided = computed(() => baselineIsTwoSided(props.ruleType));

/** Keeps a one-sided type on its upper bound, which the server requires. */
const sensitivityOptions = computed(() => [
  {
    value: QualityBaselineSensitivity.UNSPECIFIED,
    key: "dataQuality.baselineSensitivity.inherit",
  },
  {
    value: QualityBaselineSensitivity.LOOSE,
    key: "dataQuality.baselineSensitivity.loose",
  },
  {
    value: QualityBaselineSensitivity.STANDARD,
    key: "dataQuality.baselineSensitivity.standard",
  },
  {
    value: QualityBaselineSensitivity.STRICT,
    key: "dataQuality.baselineSensitivity.strict",
  },
]);
const directionOptions = computed(() => [
  {
    value: QualityBaselineDirection.BOTH,
    key: "dataQuality.baselineDirection.both",
  },
  {
    value: QualityBaselineDirection.UPPER,
    key: "dataQuality.baselineDirection.upper",
  },
  {
    value: QualityBaselineDirection.LOWER,
    key: "dataQuality.baselineDirection.lower",
  },
]);

const thresholdModeModel = computed({
  get: () => String(thresholdMode.value),
  set: (value: string) => {
    const mode = Number(value) as QualityThresholdMode;
    thresholdMode.value = mode;
    // A one-sided type has no lower bound to learn; carrying a stale direction
    // across a rule-type change would be refused on save.
    if (
      mode === QualityThresholdMode.BASELINE &&
      baselineTwoSided.value &&
      baseline.value.direction === QualityBaselineDirection.UNSPECIFIED
    ) {
      baseline.value.direction = defaultBaselineDirection(props.ruleType);
    }
  },
});

const sensitivityModel = computed({
  get: () => String(baseline.value.sensitivity),
  set: (value: string) => {
    baseline.value.sensitivity = Number(value) as QualityBaselineSensitivity;
  },
});

const directionModel = computed({
  // A two-sided type reads UNSPECIFIED as BOTH, so showing BOTH is showing what the
  // check will do. A one-sided type has no choice, and its select is not rendered.
  get: () =>
    String(
      baselineIsTwoSided(props.ruleType) &&
        baseline.value.direction === QualityBaselineDirection.UNSPECIFIED
        ? defaultBaselineDirection(props.ruleType)
        : baseline.value.direction
    ),
  set: (value: string) => {
    baseline.value.direction = Number(value) as QualityBaselineDirection;
  },
});

const resetAtLabel = computed(() =>
  new Date(baseline.value.resetAfterUnixMs).toLocaleString()
);

/** Drops the history the data no longer resembles; the next run starts over. */
function resetBaseline(): void {
  baseline.value.resetAfterUnixMs = Date.now();
}

const thresholdMetricModel = computed({
  get: () => String(thresholdMetric.value),
  set: (value: string) => {
    thresholdMetric.value = Number(value) as QualityThresholdMetric;
  },
});
</script>
