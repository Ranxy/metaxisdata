<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink } from "vue-router";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { useQualityReferenceProp } from "@/composables/useQualityReference";
import { QualityReferenceKind } from "@/types/proto-es/v1/data_quality_service_pb";
import {
  qualityExecutionStateKey,
  qualityIssueStatusKey,
  qualityRuleStateKey,
  qualitySeverityKey,
  qualityStatusKey,
} from "@/utils/dataQuality";
import {
  suggestionKindKey,
  suggestionStatusKey,
} from "@/utils/dataQualitySuggestion";
import { formatDateTime } from "@/utils/datetime";

/**
 * The preview one citation number opens. It is a read model: the service answers
 * the kind, the readable identity and a few facts, so the card never guesses from
 * the number and never fetches a whole detail page.
 */
const props = defineProps<{ number: number }>();
const { t, locale } = useI18n();
const { reference, state } = useQualityReferenceProp(props);

const kindLabel = computed(() => {
  switch (reference.value?.kind) {
    case QualityReferenceKind.ISSUE:
      return t("dataQuality.citation.issue");
    case QualityReferenceKind.EXECUTION:
      return t("dataQuality.citation.execution");
    case QualityReferenceKind.SUGGESTION:
      return t("dataQuality.citation.suggestion");
    case QualityReferenceKind.RULE:
      return t("dataQuality.citation.check");
    default:
      return "";
  }
});

interface DetailRow {
  label: string;
  value: string;
}

const durationLabel = (durationMs: number): string => {
  if (durationMs <= 0) {
    return "-";
  }
  if (durationMs < 1000) {
    return `${durationMs} ms`;
  }
  return `${(durationMs / 1000).toFixed(1)} s`;
};

const rows = computed<DetailRow[]>(() => {
  const value = reference.value;
  if (!value) {
    return [];
  }
  switch (value.detail.case) {
    case "issue": {
      const detail = value.detail.value;
      const rows: DetailRow[] = [
        {
          label: t("dataQuality.citation.status"),
          value: t(qualityIssueStatusKey(detail.status)),
        },
        {
          label: t("dataQuality.citation.severity"),
          value: t(qualitySeverityKey(detail.severity)),
        },
        {
          label: t("dataQuality.observed"),
          value: t(
            "dataQuality.citation.observations",
            Number(detail.occurrenceCount)
          ),
        },
      ];
      if (detail.lastSeenTime) {
        rows.push({
          label: t("dataQuality.lastSeen"),
          value: formatDateTime(detail.lastSeenTime, locale.value),
        });
      }
      return rows;
    }
    case "execution": {
      const detail = value.detail.value;
      const rows: DetailRow[] = [
        {
          label: t("dataQuality.citation.status"),
          value: t(qualityStatusKey(detail.outcome)),
        },
        {
          label: t("dataQuality.citation.state"),
          value: t(qualityExecutionStateKey(detail.state)),
        },
        {
          label: t("dataQuality.duration"),
          value: durationLabel(Number(detail.durationMs)),
        },
      ];
      if (detail.finishTime) {
        rows.push({
          label: t("dataQuality.finishedAt"),
          value: formatDateTime(detail.finishTime, locale.value),
        });
      }
      return rows;
    }
    case "suggestion": {
      const detail = value.detail.value;
      return [
        {
          label: t("dataQuality.citation.kind"),
          value: t(suggestionKindKey(detail.kind)),
        },
        {
          label: t("dataQuality.citation.status"),
          value: t(suggestionStatusKey(detail.status)),
        },
      ];
    }
    case "check": {
      const detail = value.detail.value;
      const rows: DetailRow[] = [
        {
          label: t("dataQuality.citation.state"),
          value: t(qualityRuleStateKey(detail.state)),
        },
        {
          label: t("dataQuality.citation.severity"),
          value: t(qualitySeverityKey(detail.severity)),
        },
      ];
      if (detail.orphanedReason) {
        rows.push({
          label: t("dataQuality.orphaned"),
          value: detail.orphanedReason,
        });
      }
      return rows;
    }
    default:
      return [];
  }
});
</script>

<template>
  <div class="space-y-2 text-xs">
    <template v-if="state === 'loading'">
      <Skeleton class="h-3 w-24" />
      <Skeleton class="h-3 w-full" />
      <Skeleton class="h-3 w-2/3" />
    </template>
    <p v-else-if="state === 'unavailable'" class="text-muted-foreground">
      {{ t("dataQuality.citation.unavailable") }}
    </p>
    <p v-else-if="state === 'failed'" class="text-destructive">
      {{ t("dataQuality.citation.failed") }}
    </p>
    <template v-else-if="reference">
      <div class="flex items-center gap-2">
        <Badge variant="outline">{{ kindLabel }}</Badge>
        <span class="font-mono font-medium">#{{ number }}</span>
      </div>
      <p class="text-sm font-medium leading-snug text-foreground">
        {{ reference.display || `#${number}` }}
      </p>
      <dl v-if="rows.length > 0" class="space-y-1">
        <div
          v-for="row in rows"
          :key="row.label"
          class="flex items-start justify-between gap-3"
        >
          <dt class="shrink-0 text-muted-foreground">{{ row.label }}</dt>
          <dd class="text-right text-foreground">{{ row.value }}</dd>
        </div>
      </dl>
      <RouterLink
        :to="reference.route"
        class="inline-block pt-1 text-primary underline-offset-4 hover:underline"
      >
        {{ t("dataQuality.citation.open") }}
      </RouterLink>
    </template>
  </div>
</template>
