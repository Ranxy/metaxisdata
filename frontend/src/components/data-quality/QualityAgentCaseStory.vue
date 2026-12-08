<template>
  <div class="space-y-4">
    <header class="space-y-1">
      <div class="flex flex-wrap items-center gap-2">
        <QualityReferenceNumber :number="checkNumber" />
        <Badge :variant="stateVariant">
          {{ t(qualityAgentCaseStateKey(openCase.state)) }}
        </Badge>
        <span
          v-if="openCase.class"
          class="text-xs uppercase text-muted-foreground"
        >
          {{ openCase.class }}
        </span>
        <span
          class="ml-auto text-xs text-muted-foreground"
          :title="formatDateTime(openCase.updateTime, locale)"
        >
          {{ formatRelativeTime(openCase.updateTime, locale) }}
        </span>
      </div>
      <p class="font-medium">
        {{ checkTitle }}
      </p>
      <p class="text-xs text-muted-foreground">
        {{ targetPath }}
      </p>
    </header>

    <section class="space-y-1">
      <h4 class="text-xs font-medium text-muted-foreground">
        {{ t("qualityAgent.caseDiagnosis") }}
      </h4>
      <p class="whitespace-pre-wrap text-sm">
        {{ openCase.summary || "-" }}
      </p>
      <p
        v-if="openCase.field"
        class="text-xs text-muted-foreground"
      >
        {{ t("qualityAgent.caseField", { field: openCase.field }) }}
      </p>
    </section>

    <section class="space-y-1">
      <h4 class="text-xs font-medium text-muted-foreground">
        {{ t("qualityAgent.caseOutcome") }}
      </h4>
      <p class="whitespace-pre-wrap text-sm">
        {{ openCase.resolution || t("qualityAgent.caseOutcomeOpen") }}
      </p>
    </section>

    <section class="space-y-1">
      <h4 class="text-xs font-medium text-muted-foreground">
        {{ t("qualityAgent.caseTimeline") }}
      </h4>
      <QualityAgentCaseActivity
        :agent-name="agentName"
        :case-name="openCase.name"
        :empty="t('qualityAgent.activity.empty')"
      />
    </section>

    <div
      v-if="checkRoute || executionRoute"
      class="flex flex-wrap items-center gap-3 border-t pt-3 text-xs"
    >
      <RouterLink
        v-if="checkRoute"
        :to="checkRoute"
        class="font-medium text-primary hover:underline"
      >
        {{ t("qualityAgent.caseOpenCheck") }}
      </RouterLink>
      <RouterLink
        v-if="executionRoute"
        :to="executionRoute"
        class="font-medium text-primary hover:underline"
      >
        {{ t("qualityAgent.caseOpenExecution") }}
      </RouterLink>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink } from "vue-router";
import { Badge } from "@/components/ui/badge";
import type { QualityAgentCase } from "@/types/proto-es/v1/data_quality_service_pb";
import { formatTargetPath, targetScopeLabel } from "@/utils/dataQuality";
import { formatDateTime, formatRelativeTime } from "@/utils/datetime";
import {
  qualityAgentCaseStateKey,
  qualityAgentCaseStateVariant,
} from "@/utils/qualityAgent";
import QualityAgentCaseActivity from "./QualityAgentCaseActivity.vue";
import QualityReferenceNumber from "./QualityReferenceNumber.vue";

const props = defineProps<{
  agentName: string;
  openCase: QualityAgentCase;
}>();

const { t, locale } = useI18n();

/** The citation number is zero when the check has since been deleted; the chip hides itself. */
const checkNumber = computed(() =>
  Number(props.openCase.checkRef?.number ?? 0)
);
const checkTitle = computed(
  () => props.openCase.checkRef?.title || t("qualityAgent.caseDetailTitle")
);
const targetPath = computed(
  () =>
    `${targetScopeLabel(props.openCase.target?.path)} · ${formatTargetPath(props.openCase.target?.path)}`
);
const stateVariant = computed(() =>
  qualityAgentCaseStateVariant(props.openCase.state)
);

/** A check is opened in its target's workspace, which is what the reference route resolves to. */
const checkRoute = computed(() => {
  const rule = props.openCase.checkRef?.rule;
  if (!rule) {
    return undefined;
  }
  return {
    name: "DataQualityRuleRedirect",
    params: { ruleId: rule.split("/") },
  };
});

const executionRoute = computed(() => {
  const name = props.openCase.execution;
  if (!name) {
    return undefined;
  }
  return {
    name: "DataQualityExecutionDetail",
    params: { executionId: name.split("/") },
  };
});
</script>
