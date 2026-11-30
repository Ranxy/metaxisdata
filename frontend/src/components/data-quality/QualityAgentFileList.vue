<template>
  <div class="flex flex-col gap-1">
    <QualityAgentFileCard
      v-for="file in files"
      :key="file.name"
      :file="file"
    />
  </div>
</template>

<script setup lang="ts">
import QualityAgentFileCard from "@/components/data-quality/QualityAgentFileCard.vue";
import type { QualityAgentFile } from "@/types/proto-es/v1/data_quality_service_pb";

/**
 * The files one owner-visible message carries, stacked under its body. A message
 * with no attachment renders nothing, so callers mount this with a `v-if`.
 */
defineProps<{ files: QualityAgentFile[] }>();
</script>
