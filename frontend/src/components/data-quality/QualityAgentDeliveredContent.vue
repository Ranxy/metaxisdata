<template>
  <!-- The durable reports and the files an owner-visible row delivers, in that
       order. Both conversation renderers mount this one component so a new
       delivery kind cannot reach one surface and miss the other. -->
  <ReportCard
    v-for="report in reports"
    :key="report.name"
    :report="report"
    @open="emit('open', $event)"
  />
  <QualityAgentFileList
    v-if="attachments.length > 0"
    :files="attachments"
  />
</template>

<script setup lang="ts">
import QualityAgentFileList from "@/components/data-quality/QualityAgentFileList.vue";
import ReportCard from "@/components/report/ReportCard.vue";
import type { QualityAgentFile } from "@/types/proto-es/v1/data_quality_service_pb";
import type { Report } from "@/types/proto-es/v1/report_service_pb";

/**
 * What an owner-visible assistant row delivers besides its text: the durable
 * reports it published and the files it attached. The cards open a report page;
 * the host decides where that goes.
 *
 * Multi-root on purpose: the host's spacing utilities apply to the rendered
 * cards exactly as they did inline, so a host must not pass `class` or `style`.
 */
defineProps<{
  reports: Report[];
  attachments: QualityAgentFile[];
}>();

const emit = defineEmits<{ open: [report: Report] }>();
</script>
