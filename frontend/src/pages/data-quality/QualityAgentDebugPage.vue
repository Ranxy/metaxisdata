<template>
  <div class="flex h-full min-h-0 flex-col gap-3">
    <!-- Navigation strip only: identity, actions and run state live in the rail,
         so the transcript keeps the height it used to lose to a page header. -->
    <div class="flex shrink-0 flex-wrap items-center justify-between gap-2">
      <QualityAgentBreadcrumb
        :agent-name="agentName"
        :agent-label="agentLabel"
        variant="debug"
      />
      <QualityAgentTabs
        :agent-name="agentName"
        active="debug"
      />
    </div>

    <PageState :loading="!debugLoaded">
      <!-- The developer view is gated by the runtime debug switch and is
           administrator-only: the tab is hidden otherwise, and a direct visit
           explains which of the two is missing instead of showing a raw error. -->
      <div
        v-if="!canReadDebugView"
        class="grid min-h-[24rem] flex-1 place-items-center rounded-lg border border-dashed border-border/70 p-8"
      >
        <div class="max-w-md space-y-1 text-center">
          <p class="font-medium">
            {{
              t(
                debugOnButNotAdmin
                  ? "qualityAgent.debugAdminOnlyTitle"
                  : "qualityAgent.debugOffTitle"
              )
            }}
          </p>
          <p class="text-sm text-muted-foreground">
            {{
              t(
                debugOnButNotAdmin
                  ? "qualityAgent.debugAdminOnlyHint"
                  : "qualityAgent.debugOffHint"
              )
            }}
          </p>
          <Button
            v-if="canOpenSettings && !debugOnButNotAdmin"
            variant="outline"
            size="sm"
            class="mt-3"
            as-child
          >
            <RouterLink :to="{ name: 'GeneralSettings' }">
              {{ t("qualityAgent.debugOpenSettings") }}
            </RouterLink>
          </Button>
        </div>
      </div>

      <div
        v-else
        class="flex min-h-0 flex-1 flex-col gap-3"
      >
        <Alert class="shrink-0">
          <Info class="h-4 w-4" />
          <AlertDescription>
            {{ t("qualityAgent.debugBanner") }}
          </AlertDescription>
        </Alert>

        <PageState
          :loading="isLoading && !session"
          :error="loadError"
          :title="t('qualityAgent.debugLoadFailed')"
        >
          <template #error>
            <Button
              variant="outline"
              size="sm"
              @click="reload"
            >
              <RefreshCcw class="mr-2 h-4 w-4" />
              {{ t("common.refresh") }}
            </Button>
          </template>

          <div
            v-if="!session"
            class="grid min-h-[24rem] flex-1 place-items-center rounded-lg border border-dashed border-border/70"
          >
            <p class="text-sm text-muted-foreground">
              {{ t("qualityAgent.debugEmpty") }}
            </p>
          </div>

          <div
            v-else
            class="flex min-h-0 flex-1 flex-col gap-4 xl:flex-row"
          >
            <!-- The rail is first in the DOM so the heading precedes the
                 transcript; below xl it stacks above the pane. -->
            <aside
              class="order-1 flex shrink-0 flex-col gap-3 xl:order-2 xl:w-80 xl:self-start xl:max-h-full xl:overflow-y-auto"
            >
              <PageHeader
                :title="t('qualityAgent.debugTitle')"
                :description="agentLabel"
                variant="rail"
              >
                <template #title-extra>
                  <Badge variant="secondary">
                    {{ t("qualityAgent.roleLead") }}
                  </Badge>
                  <Badge
                    :variant="agentSessionStateVariant(session.state)"
                  >
                    {{ t(agentSessionStateKey(session.state)) }}
                  </Badge>
                  <Badge variant="outline">
                    {{ t("qualityAgent.debugSwitchOn") }}
                  </Badge>
                </template>
                <template #actions>
                  <Button
                    variant="outline"
                    size="sm"
                    :disabled="isLoading"
                    @click="reload"
                  >
                    <RefreshCcw
                      class="mr-2 h-4 w-4"
                      :class="{ 'animate-spin': isLoading }"
                    />
                    {{ t("common.refresh") }}
                  </Button>
                </template>
              </PageHeader>

              <!-- At xl the run state is a card in the rail; below it the rail
                   stacks above the transcript, so it folds into one disclosure
                   instead of eating the pane's height. -->
              <Card class="hidden xl:block">
                <CardHeader class="border-b">
                  <CardTitle class="text-base">
                    {{ t("qualityAgent.runPanelTitle") }}
                  </CardTitle>
                </CardHeader>
                <CardContent class="space-y-3 pt-4">
                  <QualityAgentRunState
                    :session="session"
                    :heartbeat="heartbeat"
                    :status-label="statusLabel"
                    :next-wake-label="nextWakeLabel"
                    :last-activity-label="lastActivityLabel"
                    :current-turn="currentTurn"
                    :poll-error="pollError"
                    :agent-model="agent?.providerModel"
                    :agent-model-known="agent !== undefined"
                  />
                </CardContent>
              </Card>
              <Collapsible class="rounded-lg border border-border/70 bg-card shadow-e1 xl:hidden">
                <CollapsibleTrigger
                  class="flex w-full items-center gap-2 px-4 py-2.5 text-left text-sm hover:bg-accent/40"
                >
                  <span
                    class="h-2 w-2 shrink-0 rounded-full"
                    :class="heartbeat.running ? 'bg-info' : 'bg-muted-foreground/40'"
                  />
                  <span class="truncate font-medium">{{ statusLabel }}</span>
                  <span
                    class="ml-auto flex shrink-0 items-center gap-3 text-xs tabular-nums text-muted-foreground"
                  >
                    <span>
                      {{ t("qualityAgent.sessionWakes") }}
                      {{ session.wakeCount }}
                    </span>
                    <ChevronDown class="h-4 w-4" />
                  </span>
                </CollapsibleTrigger>
                <CollapsibleContent>
                  <div class="border-t px-4 py-3">
                    <QualityAgentRunState
                      :session="session"
                      :heartbeat="heartbeat"
                      :status-label="statusLabel"
                      :next-wake-label="nextWakeLabel"
                      :last-activity-label="lastActivityLabel"
                      :current-turn="currentTurn"
                      :poll-error="pollError"
                      :agent-model="agent?.providerModel"
                      :agent-model-known="agent !== undefined"
                    />
                  </div>
                </CollapsibleContent>
              </Collapsible>

              <!-- The resource names are developer detail, not a phone reading
                   surface: below xl they would push the transcript out of the
                   workbench. -->
              <Card class="hidden xl:block">
                <CardHeader class="border-b">
                  <CardTitle class="text-base">
                    {{ t("qualityAgent.debugFacts") }}
                  </CardTitle>
                </CardHeader>
                <CardContent class="space-y-2 pt-4 text-xs">
                  <div>
                    <p class="text-muted-foreground">
                      {{ t("qualityAgent.debugAgent") }}
                    </p>
                    <p class="break-all font-mono">
                      {{ agentName }}
                    </p>
                  </div>
                  <div>
                    <p class="text-muted-foreground">
                      {{ t("qualityAgent.debugSession") }}
                    </p>
                    <p class="break-all font-mono">
                      {{ leadSessionName || "-" }}
                    </p>
                  </div>
                  <div>
                    <p class="text-muted-foreground">
                      {{ t("qualityAgent.debugModel") }}
                    </p>
                    <p class="break-all font-mono">
                      {{ agent?.providerModel || "-" }}
                    </p>
                  </div>
                  <div>
                    <p class="text-muted-foreground">
                      {{ t("qualityAgent.debugLastSeq") }}
                    </p>
                    <p class="font-mono tabular-nums">
                      {{ lastSeq.toString() }}
                    </p>
                  </div>
                </CardContent>
              </Card>
            </aside>

            <Card
              class="order-2 flex min-h-[24rem] min-w-0 flex-1 flex-col overflow-hidden xl:order-1"
            >
              <CardContent class="flex min-h-0 flex-1 flex-col p-0">
                <div
                  v-if="messages.length === 0"
                  class="grid flex-1 place-items-center"
                >
                  <p class="text-sm text-muted-foreground">
                    {{ t("qualityAgent.debugEmpty") }}
                  </p>
                </div>
                <div
                  v-else
                  class="relative flex min-h-0 flex-1 flex-col"
                >
                  <!-- The transcript pane: the only scroll container besides the
                       shell. It opens at the newest row and follows the wake while
                       the reader stays at the bottom; scrolling back stops the
                       follow and offers a jump. -->
                  <div
                    ref="scrollerRef"
                    class="min-h-0 flex-1 overflow-y-auto overscroll-contain px-6 pt-4 pb-6 [scrollbar-gutter:stable]"
                    tabindex="0"
                    role="region"
                    :aria-label="t('qualityAgent.transcriptTitle')"
                    @scroll="onScroll"
                  >
                    <div class="mx-auto w-full max-w-[56rem]">
                      <!-- A fixed-height marker row: "load earlier" and the
                           start-of-history note swap without moving the rows
                           below them. -->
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
                              : t("qualityAgent.loadEarlier")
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
                      <!-- The transcript stays mounted when an older page
                           fails: the error is an extra row, not a replacement. -->
                      <QualityAgentTranscript
                        :rows="rows"
                        :windowed="windowed"
                        :root="scrollerRef"
                        :opened-at-seq="0n"
                        :tracking="false"
                        :session-name="leadSessionName"
                      />
                    </div>
                  </div>
                  <div
                    class="pointer-events-none absolute inset-x-0 top-0 h-6 bg-gradient-to-b from-card to-transparent"
                    aria-hidden="true"
                  />
                  <Button
                    v-if="!pinned"
                    variant="secondary"
                    size="sm"
                    class="absolute bottom-4 left-1/2 z-10 -translate-x-1/2 rounded-full shadow-e2"
                    @click="jumpToLatest"
                  >
                    <ArrowDown class="mr-1 h-3.5 w-3.5" />
                    {{ t("qualityAgent.jumpToLatest") }}
                  </Button>
                </div>
              </CardContent>
            </Card>
          </div>
        </PageState>
      </div>
    </PageState>
  </div>
</template>

<script setup lang="ts">
/**
 * The lead agent's raw run context for developers.
 *
 * This is not the owner conversation: it renders the internal transcript the
 * engine already stores (system prompt, wake instruction, reasoning, tool calls
 * and results, runner notes, compaction) through the same workbench the Team
 * transcript uses. It opens at the newest wake and follows it, with history
 * behind an explicit "load earlier" control rather than the product transcript's
 * unread cursor: a developer watching a run wants the live tail, not a reading
 * position. The server serves it only to administrators while the runtime debug
 * switch is on; this page only mirrors that rule.
 */
import { Code } from "@connectrpc/connect";
import {
  ArrowDown,
  ChevronDown,
  Info,
  Loader2,
  RefreshCcw,
} from "lucide-vue-next";
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  watch,
} from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink, useRoute } from "vue-router";
import {
  getQualityAgent,
  getQualityAgentSession,
  listQualityAgentSessionMessages,
} from "@/api/data-quality";
import { preloadMarkdown } from "@/components/common/AsyncMarkdown";
import PageState from "@/components/common/PageState.vue";
import QualityAgentBreadcrumb from "@/components/data-quality/QualityAgentBreadcrumb.vue";
import QualityAgentRunState from "@/components/data-quality/QualityAgentRunState.vue";
import QualityAgentTabs from "@/components/data-quality/QualityAgentTabs.vue";
import QualityAgentTranscript from "@/components/data-quality/QualityAgentTranscript.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { useChatScroll } from "@/composables/useChatScroll";
import { useDebugMode } from "@/composables/useDebugMode";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { usePolling } from "@/composables/usePolling";
import { useWindowedRows } from "@/composables/useWindowedRows";
import { useAuthStore } from "@/store/modules/auth";
import {
  type QualityAgent,
  QualityAgentMessageRole,
  type QualityAgentSession,
  type QualityAgentSessionMessage,
  QualityAgentSessionState,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { formatRelativeTime } from "@/utils/datetime";
import { errorCode } from "@/utils/error";
import { qualityAgentName } from "@/utils/qualityAgent";
import {
  agentSessionHeartbeat,
  agentSessionStateKey,
  agentSessionStateVariant,
  lastTranscriptSeq,
  mergeTranscriptMessages,
} from "@/utils/qualityAgentSession";
import { buildAgentTranscriptRows } from "@/utils/qualityAgentTranscript";

const RUNNING_POLL_INTERVAL_MS = 2000;
const IDLE_POLL_INTERVAL_MS = 10_000;
/** The newest page: enough to fill the pane several times over at first paint. */
const LATEST_PAGE_SIZE = 50;
/** Older history arrives in bigger pages than the first paint. */
const EARLIER_PAGE_SIZE = 100;
const POLL_PAGE_SIZE = 200;

const { t, locale } = useI18n();
const route = useRoute();
const authStore = useAuthStore();
const { formatError } = useErrorMessage();
const {
  enabled: debugEnabled,
  loaded: debugLoaded,
  refresh: refreshDebugMode,
} = useDebugMode();
const {
  scrollerRef,
  pinned,
  onScroll,
  scrollToLatest,
  settleAtLatest,
  preserveAnchor,
} = useChatScroll();

const agent = ref<QualityAgent>();
const session = ref<QualityAgentSession>();
const messages = ref<QualityAgentSessionMessage[]>([]);
const hasEarlier = ref(false);
const isLoading = ref(false);
const loadError = ref("");
const loadEarlierError = ref("");
const loadingEarlier = ref(false);
const pollError = ref("");
/** Whether the first landing has happened; the window stays off until it does. */
const landed = ref(false);

let disposed = false;
/** Bumped by every full load; an in-flight read for an older one is dropped. */
let loadGeneration = 0;

const workspace = computed(() => String(route.params.workspace));
const agentId = computed(() => String(route.params.agentId));
const agentName = computed(() =>
  qualityAgentName(workspace.value, agentId.value)
);
const agentLabel = computed(() => agent.value?.displayName || agentId.value);
const leadSessionName = computed(() => agent.value?.conversation ?? "");

/**
 * The developer view is an administrator surface: the switch decides whether the
 * process serves it at all, and the manage permission matches the server's own
 * check, so a custom role holding only one of the two does not see a tab that
 * would answer NotFound.
 */
const canReadDebugView = computed(
  () =>
    debugEnabled.value &&
    authStore.hasPermission("metaxisdata.dataQuality.agents.manage")
);
const canOpenSettings = computed(() =>
  authStore.hasPermission("metaxisdata.settings.update")
);
/**
 * The switch can be on for a caller the server still refuses (a custom role
 * holding `settings.get` without `agents.manage`). Saying "debug mode is off"
 * there would send them to a switch that is already on, so the page names the
 * actual reason.
 */
const debugOnButNotAdmin = computed(
  () => debugEnabled.value && !canReadDebugView.value
);

const rows = computed(() => buildAgentTranscriptRows(messages.value));
const lastSeq = computed(() => lastTranscriptSeq(messages.value));
const heartbeat = computed(() =>
  session.value
    ? agentSessionHeartbeat(session.value)
    : { running: false, stale: false }
);

const windowed = useWindowedRows({
  scrollerRef,
  rowIds: () => rows.value.map((row) => row.id),
  // The first landing needs every row mounted so the pane can reach the bottom
  // and seed the renderer's height memory; afterwards the window takes over.
  forceFullRender: () => !landed.value,
});

/**
 * The reader's place in this transcript is not remembered: a debug view opens at
 * the newest wake and follows it, which is what a developer watching a run wants.
 */

const statusLabel = computed(() => {
  if (!session.value) {
    return "";
  }
  if (session.value.state === QualityAgentSessionState.ARCHIVED) {
    return t("qualityAgent.statusArchived");
  }
  if (session.value.state === QualityAgentSessionState.BLOCKED) {
    return t("qualityAgent.statusBlocked");
  }
  if (heartbeat.value.running) {
    return t("qualityAgent.statusRunning");
  }
  return t("qualityAgent.statusIdle");
});

const nextWakeLabel = computed(() =>
  session.value?.nextWakeTime
    ? formatRelativeTime(session.value.nextWakeTime, locale.value)
    : "-"
);

const lastActivityLabel = computed(() =>
  session.value?.lastActivityTime
    ? formatRelativeTime(session.value.lastActivityTime, locale.value)
    : "-"
);

/** The newest "model turn N started" note, while a wake is in flight. */
const currentTurn = computed((): number | undefined => {
  if (!heartbeat.value.running) {
    return undefined;
  }
  for (let index = messages.value.length - 1; index >= 0; index -= 1) {
    const message = messages.value[index];
    if (message.role !== QualityAgentMessageRole.ENGINE) {
      continue;
    }
    const match = /^model turn (\d+) started/.exec(message.content.trim());
    if (match) {
      return Number(match[1]);
    }
  }
  return undefined;
});

async function loadAgent() {
  agent.value = await getQualityAgent(agentName.value);
}

async function loadSession(signal?: AbortSignal) {
  const name = leadSessionName.value;
  if (name === "") {
    session.value = undefined;
    return;
  }
  const next = await getQualityAgentSession(name, signal);
  if (!signal?.aborted) {
    session.value = next;
  }
}

async function loadMessages(signal?: AbortSignal, generation?: number) {
  const name = leadSessionName.value;
  if (name === "") {
    messages.value = [];
    hasEarlier.value = false;
    return;
  }
  const page = await listQualityAgentSessionMessages(name, {
    pageSize: LATEST_PAGE_SIZE,
    signal,
  });
  if (signal?.aborted) {
    return;
  }
  // A page read for an agent the reader already left must not overwrite it.
  if (generation !== undefined && generation !== loadGeneration) {
    return;
  }
  messages.value = page.messages;
  hasEarlier.value = page.nextPageToken !== "";
}

async function land() {
  await nextTick();
  if (disposed) {
    return;
  }
  await settleAtLatest();
  landed.value = true;
}

/**
 * A NotFound on a lead read means the developer read was closed (the runtime
 * switch was turned off, possibly on another replica), not that the session is
 * gone. Re-read the switch and let the caller fall back to the closed state.
 */
async function debugViewClosed(err: unknown): Promise<boolean> {
  if (errorCode(err) !== Code.NotFound) {
    return false;
  }
  await refreshDebugMode();
  return !canReadDebugView.value;
}

async function load() {
  if (disposed) {
    return;
  }
  const generation = ++loadGeneration;
  isLoading.value = true;
  loadError.value = "";
  loadEarlierError.value = "";
  try {
    // Warm the Markdown chunk before the first page of messages is applied, so
    // the transcript paints once at its final height.
    await preloadMarkdown();
    await loadAgent();
    if (generation !== loadGeneration || disposed) {
      return;
    }
    if (leadSessionName.value === "") {
      // GetQualityAgent ensures the lead conversation; an empty name is a server
      // that predates it. There is nothing to show but the empty state.
      return;
    }
    await Promise.all([loadSession(), loadMessages(undefined, generation)]);
  } catch (err) {
    if (generation === loadGeneration) {
      if (await debugViewClosed(err)) {
        session.value = undefined;
        messages.value = [];
        loadError.value = "";
      } else {
        loadError.value = formatError(err);
      }
    }
    return;
  } finally {
    if (generation === loadGeneration) {
      isLoading.value = false;
    }
  }
  await land();
}

async function reload() {
  landed.value = false;
  await load();
  syncPolling();
}

async function loadEarlier() {
  if (!hasEarlier.value || loadingEarlier.value) {
    return;
  }
  const oldest = messages.value[0]?.seq ?? 0n;
  if (oldest === 0n) {
    hasEarlier.value = false;
    return;
  }
  loadingEarlier.value = true;
  loadEarlierError.value = "";
  const requestedSession = leadSessionName.value;
  try {
    const older = await listQualityAgentSessionMessages(requestedSession, {
      pageSize: EARLIER_PAGE_SIZE,
      beforeSeq: oldest,
    });
    // The reader may have opened another agent while the page was in flight.
    if (requestedSession !== leadSessionName.value || disposed) {
      return;
    }
    if (older.messages.length === 0) {
      hasEarlier.value = false;
      return;
    }
    hasEarlier.value = older.messages.length >= EARLIER_PAGE_SIZE;
    // Inserting above the viewport must not move what the reader is reading.
    await preserveAnchor(() => {
      messages.value = mergeTranscriptMessages(older.messages, messages.value);
    });
    await nextTick();
    windowed.measure();
  } catch (err) {
    loadEarlierError.value = formatError(err);
  } finally {
    loadingEarlier.value = false;
  }
}

/** Append everything newer than the watermark, including a burst larger than one page. */
async function poll(signal: AbortSignal) {
  pollError.value = "";
  await loadSession(signal);
  let after = lastSeq.value;
  let appended = false;
  for (;;) {
    const page = await listQualityAgentSessionMessages(leadSessionName.value, {
      afterSeq: after,
      pageSize: POLL_PAGE_SIZE,
      signal,
    });
    if (signal.aborted || page.messages.length === 0) {
      break;
    }
    messages.value = mergeTranscriptMessages(messages.value, page.messages);
    after = lastTranscriptSeq(page.messages);
    appended = true;
    if (page.messages.length < POLL_PAGE_SIZE) {
      break;
    }
  }
  if (appended && pinned.value) {
    await nextTick();
    await settleAtLatest();
  }
}

/**
 * The switch is process state, so it can be turned off while the page is open.
 * A NotFound then means "the developer read was closed", not "the session is
 * gone": re-read the switch, stop polling and show the closed state again.
 */
async function handlePollError(err: unknown) {
  if (await debugViewClosed(err)) {
    fastPolling.stop();
    idlePolling.stop();
    session.value = undefined;
    messages.value = [];
    return;
  }
  pollError.value = formatError(err);
}

const fastPolling = usePolling(poll, {
  intervalMs: RUNNING_POLL_INTERVAL_MS,
  shouldContinue: () => heartbeat.value.running,
  continueOnError: true,
  onError: (err) => void handlePollError(err),
});

const idlePolling = usePolling(poll, {
  intervalMs: IDLE_POLL_INTERVAL_MS,
  shouldContinue: () =>
    session.value !== undefined &&
    session.value.state !== QualityAgentSessionState.ARCHIVED,
  continueOnError: true,
  onError: (err) => void handlePollError(err),
});

function syncPolling() {
  if (disposed || !session.value || !canReadDebugView.value) {
    return;
  }
  if (heartbeat.value.running) {
    idlePolling.stop();
    fastPolling.start();
    return;
  }
  fastPolling.stop();
  if (session.value.state === QualityAgentSessionState.ARCHIVED) {
    idlePolling.stop();
    return;
  }
  idlePolling.start();
}

watch(
  () => session.value?.running,
  () => syncPolling()
);

// The route carries the agent, so a link from one agent's debug view to
// another's reuses this component; reset everything before loading the next one.
watch(agentName, async () => {
  fastPolling.stop();
  idlePolling.stop();
  agent.value = undefined;
  session.value = undefined;
  messages.value = [];
  hasEarlier.value = false;
  pollError.value = "";
  loadError.value = "";
  loadEarlierError.value = "";
  landed.value = false;
  pinned.value = true;
  await refreshDebugMode();
  if (!canReadDebugView.value) {
    return;
  }
  await reload();
});

async function jumpToLatest() {
  await scrollToLatest({ smooth: true });
}

onMounted(async () => {
  await refreshDebugMode();
  if (!canReadDebugView.value) {
    return;
  }
  await load();
  syncPolling();
});

onBeforeUnmount(() => {
  disposed = true;
  fastPolling.stop();
  idlePolling.stop();
});
</script>
