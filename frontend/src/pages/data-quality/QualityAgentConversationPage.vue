<template>
  <div class="mx-auto flex min-h-0 w-full max-w-[1100px] flex-col gap-3">
    <QualityAgentHeader
      :agent-name="agentName"
      :agent-label="agent?.displayName || agentId"
      active="conversations"
      :title="pageTitle"
      :hint="t('qualityAgentConversations.detailHint')"
    >
      <template #status>
        <template v-if="conversation">
          <Badge variant="secondary">
            {{ t(qualityAgentConversationKindKey(conversation.kind)) }}
          </Badge>
          <Badge
            v-if="conversation.binding"
            :variant="qualityAgentGroupBindingStatusVariant(conversation.binding.status)"
          >
            {{ t(qualityAgentGroupBindingStatusKey(conversation.binding.status)) }}
          </Badge>
          <Badge variant="outline">
            {{ t("qualityAgentConversations.readOnlyBadge") }}
          </Badge>
        </template>
      </template>
      <template #actions>
        <Button
          variant="ghost"
          size="sm"
          as-child
        >
          <RouterLink :to="conversationsRoute">
            <ArrowLeft class="mr-1 h-4 w-4" />
            {{ t("qualityAgentConversations.backToList") }}
          </RouterLink>
        </Button>
        <Button
          variant="outline"
          size="sm"
          :disabled="loading || refreshing"
          @click="refresh"
        >
          <RefreshCcw
            class="mr-2 h-4 w-4"
            :class="{ 'animate-spin': refreshing }"
          />
          {{ t("common.refresh") }}
        </Button>
      </template>
    </QualityAgentHeader>

    <Alert
      v-if="error"
      variant="destructive"
      class="shrink-0"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertDescription class="break-words">{{ error }}</AlertDescription>
    </Alert>

    <PageState
      :loading="loading && !conversation"
      :error="loadError"
      :title="t('qualityAgentConversations.loadFailed')"
    >
      <template #error>
        <Button
          variant="outline"
          size="sm"
          @click="load"
        >
          {{ t("common.refresh") }}
        </Button>
      </template>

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
        v-else-if="!canRead"
        class="p-8 text-center"
      >
        <p class="font-medium">{{ t("qualityAgentConversations.noAccessTitle") }}</p>
        <p class="mt-1 text-sm text-muted-foreground">
          {{ t("qualityAgentConversations.noAccessDescription") }}
        </p>
      </Card>
      <Card
        v-else
        class="flex min-h-[24rem] flex-col overflow-hidden"
      >
        <CardHeader class="border-b">
          <CardTitle class="text-base">{{ pageTitle }}</CardTitle>
          <CardDescription
            v-if="conversation && conversation.binding?.channelDisplayName"
          >
            {{ conversation.binding.channelDisplayName }}
          </CardDescription>
        </CardHeader>
        <CardContent class="flex min-h-0 flex-1 flex-col gap-2 p-4">
          <div class="flex h-9 items-center justify-center">
            <Button
              v-if="hasEarlier"
              variant="outline"
              size="sm"
              :disabled="loadingEarlier"
              @click="loadEarlier"
            >
              <Loader2
                v-if="loadingEarlier"
                class="mr-2 h-4 w-4 animate-spin"
              />
              {{
                loadingEarlier
                  ? t("qualityAgent.loadingEarlier")
                  : t("qualityAgentConversations.loadEarlier")
              }}
            </Button>
            <p
              v-else-if="messages.length > 0"
              class="text-xs text-muted-foreground"
            >
              {{ t("qualityAgent.historyStart") }}
            </p>
          </div>
          <p
            v-if="loadEarlierError"
            class="pb-2 text-center text-xs text-destructive"
          >
            {{ loadEarlierError }}
          </p>
          <div
            v-if="messages.length === 0"
            class="grid min-h-[16rem] place-items-center text-sm text-muted-foreground"
          >
            {{ t("qualityAgentConversations.messagesEmpty") }}
          </div>
          <ol
            v-else
            class="space-y-4"
          >
            <li
              v-for="message in messages"
              :key="message.name || message.roomVersion.toString()"
              class="space-y-1"
            >
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-sm font-medium">{{ senderLabel(message) }}</span>
                <Badge
                  v-for="badge in senderBadges(message)"
                  :key="badge.key"
                  :variant="badge.variant"
                >
                  {{ badge.label }}
                </Badge>
                <span
                  v-if="message.createTime"
                  class="ml-auto text-xs text-muted-foreground"
                  :title="formatDateTime(message.createTime, locale)"
                >
                  {{ formatRelativeTime(message.createTime, locale) }}
                </span>
              </div>
              <p class="rounded-lg bg-muted/50 px-3 py-2 text-sm break-words whitespace-pre-wrap">{{ message.content }}</p>
            </li>
          </ol>
        </CardContent>
      </Card>
    </PageState>
  </div>
</template>

<script setup lang="ts">
import { AlertTriangle, ArrowLeft, Loader2, RefreshCcw } from "lucide-vue-next";
import { computed, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink, useRoute } from "vue-router";
import { getQualityAgent } from "@/api/data-quality";
import {
  getQualityAgentConversation,
  listQualityAgentRoomMessages,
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
import { useErrorMessage } from "@/composables/useErrorHandler";
import type { QualityAgent } from "@/types/proto-es/v1/data_quality_service_pb";
import type {
  QualityAgentConversation,
  QualityAgentRoomMessage,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import type { QualityBadgeVariant } from "@/utils/dataQuality";
import { formatDateTime, formatRelativeTime } from "@/utils/datetime";
import {
  qualityAgentConversationKindKey,
  qualityAgentConversationName,
  qualityAgentConversationsRoute,
  qualityAgentGroupBindingStatusKey,
  qualityAgentGroupBindingStatusVariant,
  qualityAgentName,
  qualityAgentRoomSenderKindKey,
} from "@/utils/qualityAgent";

const LATEST_PAGE_SIZE = 50;
/** Older history arrives in bigger pages so walking back takes few gestures. */
const EARLIER_PAGE_SIZE = 100;
/** The polling watermark page: a burst larger than this pages on. */
const POLL_PAGE_SIZE = 200;

const { t, locale } = useI18n();
const route = useRoute();
const { formatError } = useErrorMessage();

const workspace = computed(() => String(route.params.workspace));
const agentId = computed(() => String(route.params.agentId));
const conversationId = computed(() => String(route.params.conversationId));
const agentName = computed(() =>
  qualityAgentName(workspace.value, agentId.value)
);
const conversationName = computed(() =>
  qualityAgentConversationName(
    workspace.value,
    agentId.value,
    conversationId.value
  )
);
const conversationsRoute = computed(() =>
  qualityAgentConversationsRoute(agentName.value)
);

const loading = ref(true);
const refreshing = ref(false);
const loadingEarlier = ref(false);
const loadError = ref("");
const error = ref("");
const loadEarlierError = ref("");
const agent = ref<QualityAgent>();
const conversation = ref<QualityAgentConversation>();
const messages = ref<QualityAgentRoomMessage[]>([]);
const hasEarlier = ref(false);

const canRead = computed(
  () => agent.value?.viewerPermissions?.canReadConversation ?? false
);

const pageTitle = computed(() => {
  const current = conversation.value;
  if (!current) {
    return t("qualityAgentConversations.detailTitle");
  }
  if (current.kind === QualityAgentConversationKind.OWNER_DM) {
    return t("qualityAgentConversations.ownerDirectMessage");
  }
  return current.title || t("qualityAgentConversations.untitledGroup");
});

interface SenderBadge {
  key: string;
  label: string;
  variant: QualityBadgeVariant;
}

function senderKindVariant(
  kind: QualityAgentRoomSenderKind
): QualityBadgeVariant {
  switch (kind) {
    case QualityAgentRoomSenderKind.AGENT:
      return "info";
    case QualityAgentRoomSenderKind.SYSTEM:
      return "secondary";
    case QualityAgentRoomSenderKind.GUEST:
      return "warning";
    case QualityAgentRoomSenderKind.EXTERNAL:
      return "neutral";
    default:
      return "outline";
  }
}

/** Badges that name the author beyond a product member: the agent, system, guest or external. */
function senderBadges(message: QualityAgentRoomMessage): SenderBadge[] {
  const badges: SenderBadge[] = [];
  if (
    message.senderKind !== QualityAgentRoomSenderKind.USER &&
    message.senderKind !== QualityAgentRoomSenderKind.UNSPECIFIED
  ) {
    badges.push({
      key: "kind",
      label: t(qualityAgentRoomSenderKindKey(message.senderKind)),
      variant: senderKindVariant(message.senderKind),
    });
  }
  if (message.mentionedBot) {
    badges.push({
      key: "mention",
      label: t("qualityAgentConversations.mentionedBadge"),
      variant: "info",
    });
  }
  return badges;
}

function senderLabel(message: QualityAgentRoomMessage): string {
  if (message.senderName.trim() !== "") {
    return message.senderName;
  }
  switch (message.senderKind) {
    case QualityAgentRoomSenderKind.AGENT:
      return (
        agent.value?.displayName || t("qualityAgentConversations.senderAgent")
      );
    case QualityAgentRoomSenderKind.USER:
      return message.sender || t("qualityAgentConversations.senderUser");
    case QualityAgentRoomSenderKind.SYSTEM:
      return t("qualityAgentConversations.senderSystem");
    default:
      return t(qualityAgentRoomSenderKindKey(message.senderKind));
  }
}

function latestVersion(): bigint {
  const last = messages.value[messages.value.length - 1];
  return last ? last.roomVersion : 0n;
}

function appendMessages(incoming: QualityAgentRoomMessage[]) {
  if (incoming.length === 0) {
    return;
  }
  const seen = new Set(messages.value.map((message) => message.roomVersion));
  messages.value = [
    ...messages.value,
    ...incoming.filter((message) => !seen.has(message.roomVersion)),
  ];
}

async function load() {
  loading.value = true;
  loadError.value = "";
  error.value = "";
  loadEarlierError.value = "";
  try {
    const nextAgent = await getQualityAgent(agentName.value);
    agent.value = nextAgent;
    if (!nextAgent.viewerPermissions?.canReadConversation) {
      conversation.value = undefined;
      messages.value = [];
      hasEarlier.value = false;
      return;
    }
    const [nextConversation, page] = await Promise.all([
      getQualityAgentConversation(conversationName.value),
      listQualityAgentRoomMessages(conversationName.value, {
        pageSize: LATEST_PAGE_SIZE,
      }),
    ]);
    conversation.value = nextConversation;
    messages.value = page.messages;
    hasEarlier.value = page.nextPageToken !== "";
  } catch (err) {
    loadError.value = formatError(err);
  } finally {
    loading.value = false;
  }
}

/**
 * Refresh asks only for messages newer than the loaded watermark, so history
 * the reader walked back to stays in place; an empty room loads its first page.
 */
async function refresh() {
  if (refreshing.value || loading.value) {
    return;
  }
  refreshing.value = true;
  error.value = "";
  try {
    conversation.value = await getQualityAgentConversation(
      conversationName.value
    );
    if (messages.value.length === 0) {
      const page = await listQualityAgentRoomMessages(conversationName.value, {
        pageSize: LATEST_PAGE_SIZE,
      });
      messages.value = page.messages;
      hasEarlier.value = page.nextPageToken !== "";
      return;
    }
    let after = latestVersion();
    for (;;) {
      const page = await listQualityAgentRoomMessages(conversationName.value, {
        afterVersion: after,
        pageSize: POLL_PAGE_SIZE,
      });
      appendMessages(page.messages);
      if (page.messages.length < POLL_PAGE_SIZE) {
        break;
      }
      const newest = page.messages[page.messages.length - 1]?.roomVersion ?? 0n;
      if (newest <= after) {
        break;
      }
      after = newest;
    }
  } catch (err) {
    error.value = formatError(err);
  } finally {
    refreshing.value = false;
  }
}

async function loadEarlier() {
  if (!hasEarlier.value || loadingEarlier.value) {
    return;
  }
  const oldest = messages.value[0]?.roomVersion ?? 0n;
  if (oldest === 0n) {
    hasEarlier.value = false;
    return;
  }
  loadingEarlier.value = true;
  loadEarlierError.value = "";
  const requested = conversationName.value;
  try {
    const page = await listQualityAgentRoomMessages(requested, {
      beforeVersion: oldest,
      pageSize: EARLIER_PAGE_SIZE,
    });
    // The reader may have opened another room while the page was in flight.
    if (requested !== conversationName.value) {
      return;
    }
    if (page.messages.length === 0) {
      hasEarlier.value = false;
      return;
    }
    const seen = new Set(messages.value.map((message) => message.roomVersion));
    const older = page.messages.filter(
      (message) => !seen.has(message.roomVersion)
    );
    messages.value = [...older, ...messages.value];
    hasEarlier.value = page.messages.length >= EARLIER_PAGE_SIZE;
  } catch (err) {
    loadEarlierError.value = formatError(err);
  } finally {
    loadingEarlier.value = false;
  }
}

watch([workspace, agentId, conversationId], () => {
  agent.value = undefined;
  conversation.value = undefined;
  messages.value = [];
  hasEarlier.value = false;
  error.value = "";
  loadEarlierError.value = "";
  void load();
});

onMounted(() => {
  void load();
});
</script>
