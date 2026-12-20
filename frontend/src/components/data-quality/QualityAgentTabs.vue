<template>
  <!-- A real navigation landmark: each tab is a route, so the strip is a set of
       links whose current one carries `aria-current`, not a tablist that would
       promise in-page panels it does not own. -->
  <nav
    class="inline-flex max-w-full flex-wrap items-center gap-0.5 rounded-lg bg-muted p-0.5"
    :aria-label="t('qualityAgent.tabsLabel')"
  >
    <RouterLink
      v-for="tab in tabs"
      :key="tab.value"
      :to="tab.to"
      class="rounded-md px-3 py-1 text-xs font-medium transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1 focus-visible:outline-none"
      :class="
        active === tab.value
          ? 'bg-card text-foreground shadow-e1'
          : 'text-muted-foreground hover:text-foreground'
      "
      :aria-current="active === tab.value ? 'page' : undefined"
    >
      {{ tab.label }}
    </RouterLink>
  </nav>
</template>

<script lang="ts">
/** The product views of one agent, in the order the strip renders them. */
export type QualityAgentTab =
  | "conversation"
  | "conversations"
  | "channels"
  | "sessions"
  | "usage"
  | "drafts"
  | "approvals"
  | "debug";
</script>

<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink, type RouteLocationRaw } from "vue-router";
import { useDebugMode } from "@/composables/useDebugMode";
import { useAuthStore } from "@/store/modules/auth";
import {
  qualityAgentApprovalsRoute,
  qualityAgentChannelsRoute,
  qualityAgentConversationsRoute,
  qualityAgentDebugRoute,
  qualityAgentDraftsRoute,
  qualityAgentRoute,
  qualityAgentSessionsRoute,
  qualityAgentUsageRoute,
} from "@/utils/qualityAgent";

/** The product views of one agent: the owner conversation, the room history,
 * the external channels, the fixed subagents, their token usage and the drafts
 * those subagents proposed. Every agent page
 * carries the switch, so moving between them never depends on a page-level back
 * button. The debug view joins them only for an administrator while the runtime
 * debug switch is on: it is a developer surface, not a product tab. */
const props = defineProps<{
  agentName: string;
  active: QualityAgentTab;
}>();

const { t } = useI18n();
const authStore = useAuthStore();
const { enabled: debugEnabled, refresh: refreshDebugMode } = useDebugMode();
// The tab strip is the first thing an agent page mounts, so the switch is read
// once here and the tab appears as soon as it resolves.
void refreshDebugMode();

const canReadDebugView = computed(
  () =>
    debugEnabled.value &&
    authStore.hasPermission("metaxisdata.dataQuality.agents.manage")
);

const tabs = computed(() => {
  const rows: { value: QualityAgentTab; label: string; to: RouteLocationRaw }[] = [
    {
      value: "conversation" as const,
      label: t("qualityAgent.tabConversation"),
      to: qualityAgentRoute(props.agentName),
    },
    {
      value: "conversations" as const,
      label: t("qualityAgent.tabConversations"),
      to: qualityAgentConversationsRoute(props.agentName),
    },
    {
      value: "channels" as const,
      label: t("qualityAgent.tabChannels"),
      to: qualityAgentChannelsRoute(props.agentName),
    },
    {
      value: "sessions" as const,
      label: t("qualityAgent.tabSessions"),
      to: qualityAgentSessionsRoute(props.agentName),
    },
    {
      value: "usage" as const,
      label: t("qualityAgent.tabUsage"),
      to: qualityAgentUsageRoute(props.agentName),
    },
    {
      value: "drafts" as const,
      label: t("qualityAgent.tabDrafts"),
      to: qualityAgentDraftsRoute(props.agentName),
    },
    {
      value: "approvals" as const,
      label: t("qualityAgent.tabApprovals"),
      to: qualityAgentApprovalsRoute(props.agentName),
    },
  ];
  if (canReadDebugView.value) {
    rows.push({
      value: "debug",
      label: t("qualityAgent.tabDebug"),
      to: qualityAgentDebugRoute(props.agentName),
    });
  }
  return rows;
});
</script>
