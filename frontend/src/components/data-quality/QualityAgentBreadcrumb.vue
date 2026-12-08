<template>
  <!-- The levels above the current page, and nothing else: the page itself is
       the <h1> immediately after this trail, so naming it again here would say
       the agent twice in one row. It reads as a trail, not a banner: the header
       keeps it on the heading's line. -->
  <nav
    class="flex min-w-0 items-center gap-1 text-sm text-muted-foreground"
    :aria-label="t('qualityAgent.breadcrumbLabel')"
  >
    <RouterLink
      :to="{ name: 'QualityAgents' }"
      class="shrink-0 transition-colors hover:text-foreground"
    >
      {{ t("qualityAgent.breadcrumbAgents") }}
    </RouterLink>
    <template v-if="variant === 'session'">
      <ChevronRight class="h-3.5 w-3.5 shrink-0" />
      <RouterLink
        :to="agentRoute"
        class="min-w-0 truncate transition-colors hover:text-foreground"
        :title="agentLabel"
      >
        {{ agentLabel }}
      </RouterLink>
      <ChevronRight class="h-3.5 w-3.5 shrink-0" />
      <RouterLink
        :to="sessionsRoute"
        class="shrink-0 transition-colors hover:text-foreground"
      >
        {{ t("qualityAgent.tabSessions") }}
      </RouterLink>
    </template>
  </nav>
</template>

<script setup lang="ts">
import { ChevronRight } from "lucide-vue-next";
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink } from "vue-router";
import {
  qualityAgentRoute,
  qualityAgentSessionsRoute,
} from "@/utils/qualityAgent";

/**
 * The agent-level trail above the current page. The agent home, the work-session
 * list, a session detail and the developer debug view all sit under the same
 * agent, so the trail names those levels instead of leaving the reader to infer
 * them from the page body. The current level is the page heading the header
 * renders next to the trail, never a crumb of its own.
 */
const props = defineProps<{
  agentName: string;
  agentLabel: string;
  /** `session` adds the agent and its team between the list and the heading. */
  variant: "home" | "session";
}>();

const { t } = useI18n();
const agentRoute = computed(() => qualityAgentRoute(props.agentName));
const sessionsRoute = computed(() =>
  qualityAgentSessionsRoute(props.agentName)
);
</script>
