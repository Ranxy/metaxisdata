<template>
  <nav
    v-if="items.length > 0"
    :aria-label="t('report.outline.label')"
    class="rounded-lg border bg-card p-2"
  >
    <p
      class="px-1 pb-1.5 text-[11px] font-medium tracking-wide text-muted-foreground uppercase"
    >
      {{ t("report.outline.label") }}
    </p>
    <ul class="space-y-0.5">
      <li
        v-for="item in items"
        :key="item.id"
      >
        <button
          type="button"
          class="block w-full truncate rounded px-1 py-1 text-left text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40 focus-visible:outline-none"
          :style="{ paddingLeft: `${indentOf(item.level)}px` }"
          :title="item.label"
          @click="emit('select', item.id)"
        >
          {{ item.label }}
        </button>
      </li>
    </ul>
  </nav>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import type { ReportOutlineItem } from "@/lib/reportMarkdown";

/**
 * The table of contents of a rendered markdown report. The headings and their
 * stable ids come from `markdownOutline`; this component only lays them out.
 * Indentation is relative to the shallowest heading in the list, so a body that
 * starts at h3 is not indented as if it were missing its h2 parents.
 */
const props = defineProps<{
  items: ReportOutlineItem[];
}>();

const emit = defineEmits<{
  select: [id: string];
}>();

const { t } = useI18n();

const baseLevel = computed(() =>
  props.items.reduce(
    (min, item) => (item.level < min ? item.level : min),
    Number.POSITIVE_INFINITY
  )
);

function indentOf(level: number): number {
  return Math.max(0, (level - baseLevel.value) * 12);
}
</script>
