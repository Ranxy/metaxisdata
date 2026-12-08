<template>
  <div class="space-y-4">
    <QualityAgentHeader
      :agent-name="agentName"
      :agent-label="agent?.displayName || agentId"
      active="usage"
      :hint="t('qualityAgent.usageDescription')"
    >
      <template #status>
        <Badge
          v-if="agent"
          :variant="agentStatus.variant"
        >
          {{ t(agentStatus.labelKey) }}
        </Badge>
      </template>
      <template #meta>
        <span
          v-if="usage"
          class="hidden text-xs text-muted-foreground lg:inline"
        >
          {{
            t("qualityAgent.usageTimeZone", {
              zone: usageTimeZoneLabel(usage.timeZone),
            })
          }}
        </span>
      </template>
      <template #actions>
        <div
          class="flex shrink-0 items-center gap-0.5 rounded-lg bg-muted p-0.5"
          role="group"
          :aria-label="t('qualityAgent.usageWindowLabel')"
        >
          <button
            v-for="option in USAGE_WINDOWS"
            :key="option"
            type="button"
            class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1 focus-visible:outline-none disabled:opacity-50"
            :class="
              dayWindow === option
                ? 'bg-card text-foreground shadow-e1'
                : 'text-muted-foreground hover:text-foreground'
            "
            :aria-pressed="dayWindow === option"
            :aria-busy="isLoading"
            @click="selectWindow(option)"
          >
            {{ t("qualityAgent.usageWindowDays", { days: option }) }}
          </button>
        </div>
        <Button
          variant="outline"
          size="sm"
          :disabled="isLoading"
          @click="refresh"
        >
          <RefreshCcw
            class="mr-2 h-4 w-4"
            :class="{ 'animate-spin': isLoading }"
          />
          {{ t("common.refresh") }}
        </Button>
      </template>
    </QualityAgentHeader>

    <Alert
      v-if="agentError"
      variant="destructive"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertDescription>{{ agentError }}</AlertDescription>
    </Alert>
    <Alert
      v-else-if="agent?.state === QualityAgentState.PAUSED"
      variant="warning"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertDescription>{{ t("qualityAgent.usageAgentPaused") }}</AlertDescription>
    </Alert>
    <Alert
      v-else-if="agent?.state === QualityAgentState.DISABLED"
      variant="warning"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertDescription>{{ t("qualityAgent.usageAgentDisabled") }}</AlertDescription>
    </Alert>

    <PageState
      :loading="!initialized || (isLoading && !usage)"
      :error="usageError"
      :title="t('qualityAgent.usageLoadFailed')"
    >
      <template #error>
        <Button
          variant="outline"
          size="sm"
          @click="refresh"
        >
          {{ t("common.retry") }}
        </Button>
      </template>

      <template v-if="usage">
        <div class="space-y-4">
          <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-5">
            <StatCard
              :label="t('qualityAgent.usageTodayTotal')"
              :value="formatTokenCount(today?.totalTokens ?? 0n, locale)"
              :hint="todayDate"
              :icon="Coins"
            />
            <StatCard
              :label="t('qualityAgent.usageLeadTokens')"
              :value="formatTokenCount(today?.leadTokens ?? 0n, locale)"
              :hint="t('qualityAgent.usageSplitShare', { percent: leadShare })"
              :icon="Bot"
            />
            <StatCard
              :label="t('qualityAgent.usageSubagentTokens')"
              :value="formatTokenCount(today?.subagentTokens ?? 0n, locale)"
              :hint="t('qualityAgent.usageSplitShare', { percent: subagentShare })"
              :icon="Users"
            />
            <StatCard
              :label="t('qualityAgent.usageTodayWakes')"
              :value="formatNumber(today?.wakes ?? 0)"
              :icon="Zap"
            />
            <StatCard
              :label="t('qualityAgent.usageTodayActiveSessions')"
              :value="formatNumber(today?.activeSessions ?? 0)"
              :icon="Activity"
            />
          </div>

          <!-- One card, four columns. The live lease and this hour's budget
               answer the same question — what the runtime is doing right now —
               and as two separate cards each held one number and a line of
               prose in half a page of empty card. -->
          <Card>
            <CardHeader class="border-b">
              <div class="space-y-1">
                <CardTitle class="text-base">
                  {{ t("qualityAgent.usageRuntimeTitle") }}
                </CardTitle>
                <CardDescription>
                  {{ t("qualityAgent.usageRuntimeHint") }}
                </CardDescription>
              </div>
            </CardHeader>
            <CardContent class="grid gap-6 pt-4 lg:grid-cols-2">
              <section class="space-y-3">
                <div class="space-y-0.5">
                  <h3 class="text-sm font-medium">
                    {{ t("qualityAgent.usageRightNow") }}
                  </h3>
                  <p class="text-xs text-muted-foreground">
                    {{ t("qualityAgent.usageRightNowHint") }}
                  </p>
                </div>
                <div class="grid grid-cols-2 gap-4">
                  <div>
                    <p class="text-xs font-medium text-muted-foreground">
                      {{ t("qualityAgent.usageRunningSessions") }}
                    </p>
                    <p class="mt-1 text-[1.75rem] leading-9 font-semibold tabular-nums">
                      {{ formatNumber(live?.runningSessions ?? 0) }}
                    </p>
                    <p class="text-[11px] leading-snug text-muted-foreground">
                      {{ t("qualityAgent.usageRunningHint") }}
                    </p>
                  </div>
                  <div>
                    <p class="text-xs font-medium text-muted-foreground">
                      {{ t("qualityAgent.usageParkedSessions") }}
                    </p>
                    <p class="mt-1 text-[1.75rem] leading-9 font-semibold tabular-nums">
                      {{ formatNumber(live?.blockedSessions ?? 0) }}
                    </p>
                    <p class="text-[11px] leading-snug text-muted-foreground">
                      {{ t("qualityAgent.usageParkedHint") }}
                    </p>
                  </div>
                </div>
              </section>

              <section class="space-y-3 lg:border-l lg:pl-6">
                <div class="space-y-0.5">
                  <h3 class="text-sm font-medium">
                    {{ t("qualityAgent.usageBudgets") }}
                  </h3>
                  <p class="text-xs text-muted-foreground">
                    {{ t("qualityAgent.usageBudgetHint") }}
                  </p>
                </div>
                <!-- Label/value rows: a rolling-day budget label is too long
                     for a stat cell, and rows never overflow the card. -->
                <div
                  v-if="budget"
                  class="space-y-3"
                >
                  <div class="flex items-baseline justify-between gap-3">
                    <span class="text-sm text-muted-foreground">
                      {{ t("qualityAgent.usageSubagentTokens") }}
                    </span>
                    <span class="text-sm font-medium tabular-nums">
                      {{
                        t("qualityAgent.usageRatio", {
                          used: formatTokenCount(budget.subagentTokensLastHour, locale),
                          limit: formatTokenCount(budget.subagentTokenLimit, locale),
                        })
                      }}
                    </span>
                  </div>
                  <div class="flex items-baseline justify-between gap-3">
                    <span class="text-sm text-muted-foreground">
                      {{ t("qualityAgent.usageSubagentWakes") }}
                    </span>
                    <span class="text-sm font-medium tabular-nums">
                      {{
                        t("qualityAgent.usageRatio", {
                          used: formatNumber(budget.wakesLastHour),
                          limit: formatNumber(budget.wakesPerHour),
                        })
                      }}
                    </span>
                  </div>
                  <div class="flex items-baseline justify-between gap-3">
                    <span class="text-sm text-muted-foreground">
                      {{ t("qualityAgent.usageWrites") }}
                    </span>
                    <span class="text-sm font-medium tabular-nums">
                      {{
                        t("qualityAgent.usageRatio", {
                          used: formatNumber(budget.writesLastDay),
                          limit: formatNumber(budget.writesPerDay),
                        })
                      }}
                    </span>
                  </div>
                  <p class="text-[11px] leading-snug text-muted-foreground">
                    {{ t("qualityAgent.usageWritesHint") }}
                  </p>
                  <p class="text-[11px] leading-snug text-muted-foreground">
                    {{
                      t("qualityAgent.usageRetryAt", {
                        time: budget.retryAt ? formatTime(budget.retryAt, locale) : "-",
                      })
                    }}
                  </p>
                </div>
              </section>
            </CardContent>
          </Card>

          <Card>
            <CardHeader class="border-b">
              <div class="space-y-1">
                <CardTitle class="text-base">
                  {{ t("qualityAgent.usageTrendTitle") }}
                </CardTitle>
                <CardDescription>
                  {{ t("qualityAgent.usageTrendDescription", { days: activeDays }) }}
                </CardDescription>
              </div>
            </CardHeader>
            <CardContent class="pt-4">
              <template v-if="hasTokenData">
                <div class="mb-3 flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs text-muted-foreground">
                  <span class="inline-flex items-center gap-1.5">
                    <span
                      class="h-2 w-2 shrink-0 rounded-full bg-primary"
                      aria-hidden="true"
                    />
                    {{ t("qualityAgent.usageLeadTokens") }}
                  </span>
                  <span class="inline-flex items-center gap-1.5">
                    <span
                      class="h-2 w-2 shrink-0 rounded-full bg-info"
                      aria-hidden="true"
                    />
                    {{ t("qualityAgent.usageSubagentTokens") }}
                  </span>
                  <span class="ml-auto hidden sm:inline">
                    {{ t("qualityAgent.usageChartHoverHint") }}
                  </span>
                </div>
                <QualityAgentUsageChart
                  :days="usage.daily"
                  :today-label="t('qualityAgent.usageToday')"
                  :aria-label="t('qualityAgent.usageChartAria', { days: activeDays })"
                  :described-by="dailyTableID"
                  :locale="locale"
                />
              <div
                v-if="windowSummary"
                class="mt-4 flex flex-wrap items-center gap-x-4 gap-y-1 border-t pt-3 text-xs text-muted-foreground"
              >
                <span>
                  {{
                    t("qualityAgent.usageWindowTotal", {
                      total: formatTokenCount(windowSummary.total, locale),
                    })
                  }}
                </span>
                <span>
                  {{
                    t("qualityAgent.usageDailyAverage", {
                      average: formatTokenCount(windowSummary.average, locale),
                    })
                  }}
                </span>
                <span v-if="windowSummary.peak">
                  {{
                    t("qualityAgent.usagePeakDay", {
                      date: windowSummary.peak.date,
                      total: formatTokenCount(windowSummary.peak.totalTokens, locale),
                    })
                  }}
                </span>
              </div>
              </template>
              <EmptyState
                v-else
                :icon="ChartNoAxesColumn"
                :title="t('qualityAgent.usageEmptyTitle')"
                :description="t('qualityAgent.usageEmptyDescription')"
              />
            </CardContent>
          </Card>

          <Card v-if="hasTokenData">
            <CardHeader class="border-b">
              <div class="space-y-1">
                <CardTitle class="text-base">
                  {{ t("qualityAgent.usageDailyTitle") }}
                </CardTitle>
                <CardDescription>
                  {{ t("qualityAgent.usageDailyDescription") }}
                </CardDescription>
              </div>
            </CardHeader>
            <Table :id="dailyTableID">
              <TableHeader>
                <TableRow>
                  <TableHead>{{ t("qualityAgent.usageDate") }}</TableHead>
                  <TableHead class="text-right">
                    {{ t("qualityAgent.usageTotalTokens") }}
                  </TableHead>
                  <TableHead class="hidden text-right md:table-cell">
                    {{ t("qualityAgent.usageLeadTokens") }}
                  </TableHead>
                  <TableHead class="hidden text-right md:table-cell">
                    {{ t("qualityAgent.usageSubagentTokens") }}
                  </TableHead>
                  <TableHead class="hidden text-right lg:table-cell">
                    {{ t("qualityAgent.sessionWakes") }}
                  </TableHead>
                  <TableHead class="hidden text-right lg:table-cell">
                    {{ t("qualityAgent.usageActiveSessions") }}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow
                  v-for="day in dailyRows"
                  :key="day.date"
                >
                  <TableCell class="whitespace-nowrap">
                    <div class="flex items-center gap-2">
                      <span class="tabular-nums">{{ day.date }}</span>
                      <Badge
                        v-if="day.date === todayDate"
                        variant="outline"
                      >
                        {{ t("qualityAgent.usageToday") }}
                      </Badge>
                    </div>
                  </TableCell>
                  <TableCell class="text-right tabular-nums">
                    {{ formatTokenCount(day.totalTokens, locale) }}
                  </TableCell>
                  <TableCell class="hidden text-right tabular-nums md:table-cell">
                    {{ formatTokenCount(day.leadTokens, locale) }}
                  </TableCell>
                  <TableCell class="hidden text-right tabular-nums md:table-cell">
                    {{ formatTokenCount(day.subagentTokens, locale) }}
                  </TableCell>
                  <TableCell class="hidden text-right tabular-nums lg:table-cell">
                    {{ formatNumber(day.wakes) }}
                  </TableCell>
                  <TableCell class="hidden text-right tabular-nums lg:table-cell">
                    {{ formatNumber(day.activeSessions) }}
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </Card>

          <Card>
            <CardHeader class="border-b">
              <div class="space-y-1">
                <CardTitle class="text-base">
                  {{ t("qualityAgent.usageSessionsTitle") }}
                </CardTitle>
                <CardDescription>
                  {{ t("qualityAgent.usageSessionsDescription") }}
                </CardDescription>
              </div>
            </CardHeader>
            <Table v-if="usageSessions.length > 0">
              <TableHeader>
                <TableRow>
                  <TableHead>{{ t("qualityAgent.usageSession") }}</TableHead>
                  <TableHead class="hidden md:table-cell">
                    {{ t("qualityAgent.sessionState") }}
                  </TableHead>
                  <TableHead class="hidden md:table-cell">
                    {{ t("qualityAgent.sessionRunning") }}
                  </TableHead>
                  <TableHead class="hidden lg:table-cell">
                    {{ t("qualityAgent.sessionLastActivity") }}
                  </TableHead>
                  <TableHead class="text-right">
                    {{ t("qualityAgent.usageTokens") }}
                  </TableHead>
                  <TableHead class="hidden text-right lg:table-cell">
                    {{ t("qualityAgent.sessionWakes") }}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow
                  v-for="row in usageSessions"
                  :key="row.session"
                >
                  <TableCell class="max-w-[24rem]">
                    <div class="flex flex-wrap items-center gap-1.5">
                      <RouterLink
                        v-if="sessionRoute(row)"
                        :to="sessionRoute(row)!"
                        class="font-medium hover:underline"
                      >
                        {{ agentSessionDisplayName(row, t("qualityAgent.roleLead")) }}
                      </RouterLink>
                      <span
                        v-else
                        class="font-medium"
                      >
                        {{ agentSessionDisplayName(row, t("qualityAgent.roleLead")) }}
                      </span>
                      <Badge variant="outline">
                        {{ t(agentSessionRoleKey(row.role)) }}
                      </Badge>
                    </div>
                    <p
                      v-if="row.role !== QualityAgentSessionRole.LEAD"
                      class="truncate text-xs text-muted-foreground"
                    >
                      {{ agentSessionTargetPath(row) }}
                    </p>
                  </TableCell>
                  <TableCell class="hidden md:table-cell">
                    <Badge
                      :variant="agentSessionStateVariant(row.state)"
                      :title="row.blockedCode"
                    >
                      {{ t(agentSessionStateKey(row.state)) }}
                    </Badge>
                    <p
                      v-if="row.blockedCode"
                      class="mt-1 font-mono text-[11px] text-warning"
                    >
                      {{ row.blockedCode }}
                    </p>
                  </TableCell>
                  <TableCell class="hidden md:table-cell">
                    <div class="flex flex-wrap items-center gap-1">
                      <Badge
                        v-if="heartbeat(row).running"
                        variant="info"
                      >
                        {{ t("qualityAgent.sessionRunning") }}
                      </Badge>
                      <Badge
                        v-if="heartbeat(row).stale"
                        variant="warning"
                        :title="t('qualityAgent.sessionStaleHint')"
                      >
                        {{ t("qualityAgent.sessionStale") }}
                      </Badge>
                      <span
                        v-if="!heartbeat(row).running"
                        class="text-xs text-muted-foreground"
                      >
                        -
                      </span>
                    </div>
                  </TableCell>
                  <TableCell class="hidden text-xs text-muted-foreground lg:table-cell">
                    <span
                      v-if="row.lastActivityTime"
                      :title="formatDateTime(row.lastActivityTime, locale)"
                    >
                      {{ formatRelativeTime(row.lastActivityTime, locale) }}
                    </span>
                    <span v-else>-</span>
                  </TableCell>
                  <TableCell class="text-right tabular-nums">
                    {{ formatTokenCount(row.todayTokens, locale) }}
                  </TableCell>
                  <TableCell class="hidden text-right tabular-nums lg:table-cell">
                    {{ formatNumber(row.todayWakes) }}
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
            <EmptyState
              v-else
              compact
              :icon="Coins"
              :title="t('qualityAgent.usageSessionsEmpty')"
            />
            <div
              v-if="usage.sessionsTruncated"
              class="flex flex-wrap items-center gap-2 border-t px-4 py-3 text-xs text-muted-foreground"
            >
              <span>{{ t("qualityAgent.usageTruncatedHint") }}</span>
              <RouterLink
                :to="sessionsRoute"
                class="font-medium text-primary hover:underline"
              >
                {{ t("qualityAgent.usageTruncatedLink") }}
              </RouterLink>
            </div>
          </Card>
        </div>
      </template>
    </PageState>
  </div>
</template>

<script setup lang="ts">
import {
  Activity,
  AlertTriangle,
  Bot,
  ChartNoAxesColumn,
  Coins,
  RefreshCcw,
  Users,
  Zap,
} from "lucide-vue-next";
import { computed, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink, useRoute } from "vue-router";
import { getQualityAgent, getQualityAgentUsage } from "@/api/data-quality";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import StatCard from "@/components/common/StatCard.vue";
import QualityAgentHeader from "@/components/data-quality/QualityAgentHeader.vue";
import QualityAgentUsageChart from "@/components/data-quality/QualityAgentUsageChart.vue";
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
import { useAsync } from "@/composables/useAsync";
import { useDebugMode } from "@/composables/useDebugMode";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { useAuthStore } from "@/store/modules/auth";
import {
  type QualityAgent,
  QualityAgentSessionRole,
  QualityAgentState,
  type QualityAgentUsage,
  type QualityAgentUsageBudget,
  type QualityAgentUsageDay,
  type QualityAgentUsageSession,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  formatDateTime,
  formatRelativeTime,
  formatTime,
} from "@/utils/datetime";
import { formatNumber } from "@/utils/format";
import {
  qualityAgentDebugRoute,
  qualityAgentName,
  qualityAgentSessionRoute,
  qualityAgentSessionsRoute,
} from "@/utils/qualityAgent";
import { qualityAgentStatus } from "@/utils/qualityAgentActivity";
import {
  agentSessionDisplayName,
  agentSessionHeartbeat,
  agentSessionRoleKey,
  agentSessionStateKey,
  agentSessionStateVariant,
  agentSessionTargetPath,
} from "@/utils/qualityAgentSession";
import {
  formatTokenCount,
  usageDailyDescending,
  usageTimeZoneLabel,
  usageTodayDate,
  usageTodaySplit,
  usageWindowTotal,
} from "@/utils/qualityAgentUsage";

/**
 * One agent's token accounting: today's totals and lead/subagent split, the
 * window's daily buckets, the live running/parked snapshot and the hourly budget
 * a subagent is actually held to.
 *
 * The numbers are provider-reported and therefore a lower bound, so the page
 * says so instead of presenting them as a bill. Nothing here polls: the two reads
 * are the initial load, the refresh action and a day-window change, and the
 * agent's own 3-second activity poll stays on the agent home.
 */

const USAGE_WINDOWS = [7, 30, 90] as const;
type UsageWindow = (typeof USAGE_WINDOWS)[number];

const { t, locale } = useI18n();
const route = useRoute();
const { formatError } = useErrorMessage();

const workspace = computed(() => String(route.params.workspace));
const agentId = computed(() => String(route.params.agentId));
const agentName = computed(() =>
  qualityAgentName(workspace.value, agentId.value)
);
const sessionsRoute = computed(() =>
  qualityAgentSessionsRoute(agentName.value)
);

const dayWindow = ref<UsageWindow>(30);
const initialized = ref(false);

const {
  data: agent,
  loading: agentLoading,
  error: agentFailure,
  refresh: refreshAgent,
} = useAsync<QualityAgent>(
  (signal) => getQualityAgent(agentName.value, signal),
  { immediate: false }
);

const {
  data: usage,
  loading: usageLoading,
  error: usageFailure,
  refresh: refreshUsage,
} = useAsync<QualityAgentUsage>(
  (signal) =>
    getQualityAgentUsage(agentName.value, {
      days: dayWindow.value,
      signal,
    }),
  { immediate: false }
);

const agentError = computed(() =>
  agentFailure.value === undefined ? "" : formatError(agentFailure.value)
);
const usageError = computed(() =>
  usageFailure.value === undefined
    ? ""
    : formatError(usageFailure.value, "qualityAgent.usageLoadFailed")
);
const isLoading = computed(() => usageLoading.value || agentLoading.value);

/** The echoed window length: labels follow the server's answer, not the click. */
const activeDays = computed(() => usage.value?.days || dayWindow.value);
/** The id the chart names for a screen reader; the daily table carries the numbers. */
const dailyTableID = "quality-agent-usage-daily";
/** A wake-only window (provider reported no tokens) has nothing to stack. */
const hasTokenData = computed(() => {
  const current = usage.value;
  return current !== undefined && usageWindowTotal(current) > 0n;
});

/** The detail table lists the newest day first, unlike the chart's axis. */
const dailyRows = computed(() =>
  usage.value === undefined ? [] : usageDailyDescending(usage.value)
);

const today = computed(() => usage.value?.today);
const todayDate = computed(() =>
  usage.value === undefined ? "" : usageTodayDate(usage.value)
);
const live = computed(() => usage.value?.live);
const budget = computed<QualityAgentUsageBudget | undefined>(
  () => usage.value?.live?.budget
);

/** The lead/subagent share of today, for the two cards' hints. */
const split = computed(() => {
  const current = usage.value;
  return current === undefined
    ? { lead: 0, subagent: 0 }
    : usageTodaySplit(current);
});
const leadShare = computed(() => Math.round(split.value.lead * 100));
// Round the lead once and give the complement to the subagent: rounding both
// independently can print "1% + 100% of today".
const subagentShare = computed(() =>
  split.value.lead > 0 || split.value.subagent > 0 ? 100 - leadShare.value : 0
);

const agentStatus = computed(() =>
  qualityAgentStatus({ state: agent.value?.state, activity: undefined })
);

interface UsageWindowSummary {
  total: bigint;
  average: number;
  peak?: QualityAgentUsageDay;
}

const windowSummary = computed<UsageWindowSummary | undefined>(() => {
  const current = usage.value;
  if (current === undefined || current.daily.length === 0) {
    return undefined;
  }
  const total = usageWindowTotal(current);
  let peak: QualityAgentUsageDay | undefined;
  for (const day of current.daily) {
    if (peak === undefined || day.totalTokens > peak.totalTokens) {
      peak = day;
    }
  }
  return {
    total,
    average: Math.round(Number(total) / activeDays.value),
    peak,
  };
});

/**
 * The most expensive sessions, lead first. The API already returns the lead
 * first; the client re-pins it so the row order does not depend on the server's
 * sort for the one row that is not a subagent.
 */
/** The lead row links to the developer view only while that view is available. */
const authStore = useAuthStore();
const { enabled: debugEnabled, refresh: refreshDebugMode } = useDebugMode();
void refreshDebugMode();
const canOpenDebugView = computed(
  () =>
    debugEnabled.value &&
    authStore.hasPermission("metaxisdata.dataQuality.agents.manage")
);

const usageSessions = computed<QualityAgentUsageSession[]>(() => {
  const rows = usage.value?.sessions ?? [];
  const lead: QualityAgentUsageSession[] = [];
  const rest: QualityAgentUsageSession[] = [];
  for (const row of rows) {
    if (row.role === QualityAgentSessionRole.LEAD) {
      lead.push(row);
    } else {
      rest.push(row);
    }
  }
  return [...lead, ...rest];
});

function heartbeat(row: QualityAgentUsageSession) {
  return agentSessionHeartbeat(row);
}

/**
 * The lead row opens the developer debug view, and only while that view exists:
 * the lead has no product session page (the owner conversation is the product
 * read), so an unavailable debug view leaves the name as plain text instead of a
 * dead link to a session the server refuses.
 */
function sessionRoute(row: QualityAgentUsageSession) {
  if (row.role === QualityAgentSessionRole.LEAD) {
    return canOpenDebugView.value
      ? qualityAgentDebugRoute(agentName.value)
      : undefined;
  }
  return qualityAgentSessionRoute(agentName.value, row.session);
}

async function refresh() {
  await Promise.all([refreshAgent(), refreshUsage()]);
}

function selectWindow(days: UsageWindow) {
  // A second click while the previous read is in flight would race it; ignore it and
  // keep the button focusable, unlike a disabled control that drops focus to the body.
  if (dayWindow.value === days || isLoading.value) {
    return;
  }
  dayWindow.value = days;
  void refreshUsage();
}

onMounted(async () => {
  await refresh();
  initialized.value = true;
});

watch(agentName, async () => {
  initialized.value = false;
  await refresh();
  initialized.value = true;
});
</script>
