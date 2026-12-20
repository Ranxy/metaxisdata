<template>
  <!-- The trail, the heading, the runtime status and the view strip share one
       row: every view used to stack a trail row, a title row and a strip row,
       which spent roughly a third of the page's first screen on chrome. The
       order does not change with the view, so the strip never moves when a view
       is swapped. Only a view's own explanatory sentence keeps a line of its
       own. -->
  <header class="flex shrink-0 flex-col gap-2">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
      <div class="flex min-w-0 items-center gap-x-2">
        <slot name="breadcrumb">
          <QualityAgentBreadcrumb
            :agent-name="agentName"
            :agent-label="agentLabel"
            variant="home"
          />
        </slot>
        <ChevronRight
          class="h-3.5 w-3.5 shrink-0 text-muted-foreground"
          aria-hidden="true"
        />
        <h1 class="min-w-0 truncate text-2xl font-semibold tracking-tight">
          {{ title || agentLabel }}<!--
          --><span class="sr-only"> — {{ viewLabel }}</span>
        </h1>
        <slot name="status" />
        <slot name="meta" />
      </div>

      <div
        class="ml-auto flex w-full flex-wrap items-center justify-between gap-2 sm:w-auto sm:shrink-0 sm:justify-end"
      >
        <QualityAgentTabs
          :agent-name="agentName"
          :active="active"
        />
        <slot name="actions" />
      </div>
    </div>

    <!-- The view's one-line explanation stays under the row as a sentence. It
         used to sit under the strip anyway, so it costs no height that the
         heading's row did not already cost; truncating it inside the row would
         cut a sentence the reader is meant to finish. -->
    <p
      v-if="hint"
      class="min-w-0 max-w-3xl break-words text-sm text-muted-foreground"
    >
      {{ hint }}
    </p>
  </header>
</template>

<script setup lang="ts">
import { ChevronRight } from "lucide-vue-next";
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import QualityAgentBreadcrumb from "./QualityAgentBreadcrumb.vue";
import type { QualityAgentTab } from "./QualityAgentTabs.vue";
import QualityAgentTabs from "./QualityAgentTabs.vue";

const VIEW_LABEL_KEY: Record<QualityAgentTab, string> = {
  conversation: "qualityAgent.tabConversation",
  conversations: "qualityAgent.tabConversations",
  channels: "qualityAgent.tabChannels",
  sessions: "qualityAgent.tabSessions",
  usage: "qualityAgent.tabUsage",
  drafts: "qualityAgent.tabDrafts",
  approvals: "qualityAgent.tabApprovals",
  debug: "qualityAgent.tabDebug",
};

const props = withDefaults(
  defineProps<{
    agentName: string;
    agentLabel: string;
    active: QualityAgentTab;
    /** Overrides the heading, for a page below the tabs that opens one record. */
    title?: string;
    /** One line describing the active view, rendered under the row. */
    hint?: string;
  }>(),
  { title: "", hint: "" }
);

// The visible heading stays the agent's identity on every view (the agent, or
// the record a page below the tabs opens); the view's own name is announced
// after it so the page outline still says which view this is.
const { t } = useI18n();
const viewLabel = computed(() => t(VIEW_LABEL_KEY[props.active]));
</script>
