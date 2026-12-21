<template>
  <div class="mx-auto flex min-h-0 w-full max-w-[1100px] flex-col gap-3">
    <QualityAgentHeader
      :agent-name="agentName"
      :agent-label="agent?.displayName || agentId"
      active="conversations"
      :hint="t('qualityAgentConversations.description')"
    >
      <template #actions>
        <Button
          variant="outline"
          size="sm"
          :disabled="loading"
          @click="load"
        >
          <RefreshCcw
            class="mr-2 h-4 w-4"
            :class="{ 'animate-spin': loading }"
          />
          {{ t("common.refresh") }}
        </Button>
      </template>
    </QualityAgentHeader>

    <Alert
      v-if="error"
      variant="destructive"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertDescription class="break-words">{{ error }}</AlertDescription>
    </Alert>

    <PageState :loading="loading">
      <div
        v-if="!agent"
        class="rounded-lg border border-dashed p-8 text-center"
      >
        <p class="font-medium">{{ t("qualityAgent.missingTitle") }}</p>
        <p class="mt-1 text-sm text-muted-foreground">
          {{ t("qualityAgent.missingDescription") }}
        </p>
      </div>
      <Card
        v-else
        class="overflow-hidden"
      >
        <CardHeader>
          <CardTitle>{{ t("qualityAgentConversations.listTitle") }}</CardTitle>
          <CardDescription>{{ t("qualityAgentConversations.listHint") }}</CardDescription>
        </CardHeader>
        <CardContent>
          <div
            v-if="!canRead"
            class="rounded-lg border border-dashed p-8 text-center"
          >
            <p class="font-medium">{{ t("qualityAgentConversations.noAccessTitle") }}</p>
            <p class="mt-1 text-sm text-muted-foreground">
              {{ t("qualityAgentConversations.noAccessDescription") }}
            </p>
          </div>
          <div
            v-else-if="conversations.length === 0"
            class="rounded-lg border border-dashed p-8 text-center"
          >
            <p class="font-medium">{{ t("qualityAgentConversations.emptyTitle") }}</p>
            <p class="mt-1 text-sm text-muted-foreground">
              {{ t("qualityAgentConversations.emptyDescription") }}
            </p>
          </div>
          <Table v-else>
            <TableHeader>
              <TableRow>
                <TableHead>{{ t("qualityAgentConversations.columnConversation") }}</TableHead>
                <TableHead class="hidden md:table-cell">{{ t("qualityAgentConversations.columnKind") }}</TableHead>
                <TableHead>{{ t("qualityAgentConversations.columnStatus") }}</TableHead>
                <TableHead class="hidden text-right lg:table-cell">{{ t("qualityAgentConversations.columnUnread") }}</TableHead>
                <TableHead class="hidden xl:table-cell">{{ t("qualityAgentConversations.columnUpdated") }}</TableHead>
                <TableHead class="text-right">{{ t("common.actions") }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow
                v-for="conversation in conversations"
                :key="conversation.name"
              >
                <TableCell class="max-w-[26rem] min-w-0">
                  <RouterLink
                    :to="conversationRoute(conversation)"
                    class="block truncate font-medium hover:underline"
                  >
                    {{ conversationTitle(conversation) }}
                  </RouterLink>
                  <p
                    v-if="conversation.lastMessage"
                    class="truncate text-xs text-muted-foreground"
                  >
                    {{ lastMessagePreview(conversation.lastMessage) }}
                  </p>
                </TableCell>
                <TableCell class="hidden md:table-cell">
                  <Badge :variant="conversation.kind === QualityAgentConversationKind.GROUP ? 'info' : 'secondary'">
                    {{ t(qualityAgentConversationKindKey(conversation.kind)) }}
                  </Badge>
                </TableCell>
                <TableCell>
                  <Badge
                    v-if="conversation.binding"
                    :variant="qualityAgentGroupBindingStatusVariant(conversation.binding.status)"
                  >
                    {{ t(qualityAgentGroupBindingStatusKey(conversation.binding.status)) }}
                  </Badge>
                  <span
                    v-else
                    class="text-muted-foreground"
                  >—</span>
                </TableCell>
                <TableCell class="hidden text-right tabular-nums lg:table-cell">
                  {{ conversation.unreadCount }}
                </TableCell>
                <TableCell class="hidden text-xs whitespace-nowrap text-muted-foreground xl:table-cell">
                  <span
                    v-if="conversation.updateTime"
                    :title="formatDateTime(conversation.updateTime, locale)"
                  >
                    {{ formatRelativeTime(conversation.updateTime, locale) }}
                  </span>
                  <span v-else>-</span>
                </TableCell>
                <TableCell class="text-right">
                  <Button
                    variant="ghost"
                    size="sm"
                    as-child
                  >
                    <RouterLink
                      :to="conversationRoute(conversation)"
                      :aria-label="t('qualityAgentConversations.openConversationNamed', { name: conversationTitle(conversation) })"
                    >
                      {{ t("qualityAgentConversations.openConversation") }}
                    </RouterLink>
                  </Button>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </PageState>
  </div>
</template>

<script setup lang="ts">
import { AlertTriangle, RefreshCcw } from "lucide-vue-next";
import { computed, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink, useRoute } from "vue-router";
import { getQualityAgent } from "@/api/data-quality";
import {
  listQualityAgentConversations,
  QualityAgentConversationKind,
  QualityAgentRoomSenderKind,
} from "@/api/quality-agent-im";
import PageState from "@/components/common/PageState.vue";
import QualityAgentHeader from "@/components/data-quality/QualityAgentHeader.vue";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useErrorMessage } from "@/composables/useErrorHandler";
import type { QualityAgent } from "@/types/proto-es/v1/data_quality_service_pb";
import type {
  QualityAgentConversation,
  QualityAgentRoomMessage,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import { formatDateTime, formatRelativeTime } from "@/utils/datetime";
import {
  qualityAgentConversationKindKey,
  qualityAgentConversationRoute,
  qualityAgentGroupBindingStatusKey,
  qualityAgentGroupBindingStatusVariant,
  qualityAgentName,
  qualityAgentRoomSenderKindKey,
} from "@/utils/qualityAgent";

const { t, locale } = useI18n();
const route = useRoute();
const { formatError } = useErrorMessage();

const workspace = computed(() => String(route.params.workspace));
const agentId = computed(() => String(route.params.agentId));
const agentName = computed(() =>
  qualityAgentName(workspace.value, agentId.value)
);

const loading = ref(true);
const error = ref("");
const agent = ref<QualityAgent>();
const conversations = ref<QualityAgentConversation[]>([]);

const canRead = computed(
  () => agent.value?.viewerPermissions?.canReadConversation ?? false
);

function conversationTitle(conversation: QualityAgentConversation): string {
  if (conversation.kind === QualityAgentConversationKind.OWNER_DM) {
    return t("qualityAgentConversations.ownerDirectMessage");
  }
  return conversation.title || t("qualityAgentConversations.untitledGroup");
}

function conversationRoute(conversation: QualityAgentConversation) {
  return qualityAgentConversationRoute(agentName.value, conversation.name);
}

function lastMessagePreview(message: QualityAgentRoomMessage): string {
  const sender =
    message.senderName ||
    (message.senderKind === QualityAgentRoomSenderKind.SYSTEM
      ? t("qualityAgentConversations.senderSystem")
      : t(qualityAgentRoomSenderKindKey(message.senderKind)));
  const content = message.content.replace(/\s+/g, " ").trim();
  return content === "" ? sender : `${sender}: ${content}`;
}

async function load() {
  loading.value = true;
  error.value = "";
  try {
    const nextAgent = await getQualityAgent(agentName.value);
    agent.value = nextAgent;
    if (nextAgent.viewerPermissions?.canReadConversation) {
      conversations.value = await listQualityAgentConversations(nextAgent.name);
    } else {
      conversations.value = [];
    }
  } catch (err) {
    error.value = formatError(err);
  } finally {
    loading.value = false;
  }
}

watch([workspace, agentId], () => {
  agent.value = undefined;
  conversations.value = [];
  void load();
});

onMounted(() => {
  void load();
});
</script>
