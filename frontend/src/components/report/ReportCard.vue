<template>
  <!-- A deleted report keeps its card as a tombstone so the conversation does not
       silently lose an answer; every read of the report itself is gone. -->
  <div
    v-if="report.deleted"
    class="flex w-full items-center gap-3 rounded-lg border border-dashed bg-muted/30 px-3 py-2.5 opacity-80"
  >
    <span
      class="grid h-9 w-9 shrink-0 place-items-center rounded-md bg-muted text-muted-foreground"
      aria-hidden="true"
    >
      <FileX class="h-4 w-4" />
    </span>
    <span class="min-w-0 flex-1">
      <span class="block truncate text-sm font-medium line-through">{{ title }}</span>
      <span class="mt-0.5 block text-xs text-muted-foreground">
        {{ t("report.deletedBadge") }}
      </span>
    </span>
  </div>
  <button
    v-else
    type="button"
    class="group flex w-full items-center gap-3 rounded-lg border bg-card px-3 py-2.5 text-left transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:outline-none"
    :aria-label="t('report.openCard', { title })"
    @click="emit('open', report)"
  >
    <span
      class="grid h-9 w-9 shrink-0 place-items-center rounded-md bg-muted text-muted-foreground"
      aria-hidden="true"
    >
      <component
        :is="viewerIcon"
        class="h-4 w-4"
      />
    </span>
    <span class="min-w-0 flex-1">
      <span
        class="block truncate text-sm font-medium"
        :title="title"
      >
        {{ title }}
      </span>
      <span
        v-if="report.summary"
        class="block truncate text-xs text-muted-foreground"
      >
        {{ report.summary }}
      </span>
      <span class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-muted-foreground">
        <Badge variant="secondary">
          {{ t(reportFormatLabelKey(reportViewer)) }}
        </Badge>
        <Badge
          v-if="report.sharedWithYou"
          variant="outline"
        >
          {{ t("report.sharedBadge") }}
        </Badge>
        <span class="tabular-nums">{{ formatBytes(report.sizeBytes) }}</span>
        <span>{{ t(reportSourceLabelKey(report.source)) }}</span>
        <span
          v-if="showOwner && owner"
          class="truncate"
          :title="owner"
        >
          {{ owner }}
        </span>
        <span
          v-if="report.createTime"
          :title="formatDateTime(report.createTime, locale)"
        >
          {{ formatRelativeTime(report.createTime, locale) }}
        </span>
      </span>
    </span>
    <ChevronRight
      class="h-4 w-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5"
      aria-hidden="true"
    />
  </button>
</template>

<script setup lang="ts">
import {
  ChevronRight,
  Download,
  FileCode2,
  FileText,
  FileX,
} from "lucide-vue-next";
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import { Badge } from "@/components/ui/badge";
import {
  type Report,
  ReportViewer,
} from "@/types/proto-es/v1/report_service_pb";
import { formatDateTime, formatRelativeTime } from "@/utils/datetime";
import { formatBytes } from "@/utils/format";
import { reportFormatLabelKey, reportSourceLabelKey } from "@/utils/report";

/**
 * One report as a compact, clickable card: the conversation attachment and the
 * global list both render this. It owns no request and no navigation — the host
 * decides where `open` goes — so the transcript can reuse it without a router,
 * and so a list row and a chat card can never drift apart.
 */
const props = withDefaults(
  defineProps<{
    report: Report;
    /** Show who owns the report; the list does, a conversation usually does not. */
    showOwner?: boolean;
  }>(),
  { showOwner: false }
);

const emit = defineEmits<{ open: [report: Report] }>();

const { t, locale } = useI18n();

const title = computed(() => props.report.title || props.report.name);

const owner = computed(
  () => props.report.ownerDisplayName || props.report.owner
);

const viewerIcon = computed(() => {
  switch (props.report.format?.viewer) {
    case ReportViewer.MARKDOWN:
      return FileText;
    case ReportViewer.HTML:
      return FileCode2;
    default:
      return Download;
  }
});

const reportViewer = computed(
  () => props.report.format?.viewer ?? ReportViewer.UNSPECIFIED
);
</script>
