<template>
  <div class="flex shrink-0 flex-col gap-3">
    <!-- One identity block for every view of one agent: the trail names the
         list, the title names the agent, the tab strip switches the view. A tab
         never renames the page, which is what used to move the strip sideways
         and down as the reader moved between views. -->
    <PageHeader
      :title="title || agentLabel"
      :heading-suffix="viewLabel"
    >
      <template #breadcrumb>
        <slot name="breadcrumb">
          <QualityAgentBreadcrumb
            :agent-name="agentName"
            :agent-label="agentLabel"
            variant="home"
          />
        </slot>
      </template>
      <template
        v-if="$slots.status || $slots.meta"
        #title-extra
      >
        <slot name="status" />
        <slot name="meta" />
      </template>
      <template
        v-if="$slots.actions"
        #actions
      >
        <slot name="actions" />
      </template>
    </PageHeader>

    <QualityAgentTabs
      :agent-name="agentName"
      :active="active"
    />

    <!-- The view's own one-line explanation sits under the switch, where it
         cannot push the switch around when a tab's copy is longer. -->
    <p
      v-if="hint"
      class="min-w-0 max-w-3xl break-words text-sm text-muted-foreground"
    >
      {{ hint }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import PageHeader from "@/components/layout/PageHeader.vue";
import QualityAgentBreadcrumb from "./QualityAgentBreadcrumb.vue";
import type { QualityAgentTab } from "./QualityAgentTabs.vue";
import QualityAgentTabs from "./QualityAgentTabs.vue";

const VIEW_LABEL_KEY: Record<QualityAgentTab, string> = {
  conversation: "qualityAgent.tabConversation",
  sessions: "qualityAgent.tabSessions",
  usage: "qualityAgent.tabUsage",
  drafts: "qualityAgent.tabDrafts",
  debug: "qualityAgent.tabDebug",
};

const props = withDefaults(
  defineProps<{
    agentName: string;
    agentLabel: string;
    active: QualityAgentTab;
    /** Overrides the heading, for a page below the tabs that opens one record. */
    title?: string;
    /** One line describing the active view, rendered under the tab strip. */
    hint?: string;
  }>(),
  { title: "", hint: "" }
);

// The visible heading stays the agent's name on every view; the view's own name
// is announced after it so the page outline still says which view this is.
const { t } = useI18n();
const viewLabel = computed(() => t(VIEW_LABEL_KEY[props.active]));
</script>
