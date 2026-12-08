<template>
  <div class="space-y-4">
    <PageHeader
      :title="t('report.title')"
      :description="t('report.description')"
    >
      <template #actions>
        <Button
          variant="outline"
          :disabled="isLoading"
          @click="refreshAll"
        >
          <RefreshCcw
            class="mr-2 h-4 w-4"
            :class="{ 'animate-spin': isLoading }"
          />
          {{ t("common.refresh") }}
        </Button>
      </template>
    </PageHeader>

    <Card>
      <div class="flex flex-wrap items-center gap-3 border-b p-4">
        <!-- A filter, not navigation: switching it re-queries the same page. -->
        <div
          class="inline-flex items-center gap-0.5 rounded-lg bg-muted p-0.5"
          role="group"
          :aria-label="t('report.title')"
        >
          <button
            v-for="tab in tabs"
            :key="tab.value"
            type="button"
            class="rounded-md px-3 py-1 text-xs font-medium transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1 focus-visible:outline-none"
            :class="
              activeTab === tab.value
                ? 'bg-card text-foreground shadow-e1'
                : 'text-muted-foreground hover:text-foreground'
            "
            :aria-pressed="activeTab === tab.value"
            @click="activeTab = tab.value"
          >
            {{ t(tab.labelKey) }}
          </button>
        </div>

        <div
          v-if="activeTab === 'agent' && agents.length > 0"
          class="flex items-center gap-2 [&>select]:hidden"
        >
          <Label
            for="report-agent-filter"
            class="text-sm font-medium leading-none"
          >
            {{ t("report.agentLabel") }}
          </Label>
          <Select v-model="selectedAgent">
            <SelectTrigger
              id="report-agent-filter"
              class="w-full sm:w-56"
            >
              <SelectValue :placeholder="t('report.selectAgent')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem
                v-for="agent in agents"
                :key="agent.name"
                :value="agent.name"
              >
                {{ agent.displayName || agent.name }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div class="ml-auto">
          <DateRangePicker
            v-model="dateRange"
            :label="t('report.filterCreated')"
            :hint="t('report.filterCreatedHint')"
          />
        </div>
      </div>

      <PageState
        :loading="isLoading"
        :error="error"
      >
        <template #error>
          <Button
            variant="outline"
            size="sm"
            @click="refreshAll"
          >
            {{ t("common.retry") }}
          </Button>
        </template>

        <EmptyState
          v-if="emptyState"
          :icon="FileText"
          :title="emptyState.title"
          :description="emptyState.description"
        />

        <div
          v-else
          class="space-y-2 p-4"
        >
          <ReportCard
            v-for="report in reports"
            :key="report.name"
            :report="report"
            show-owner
            @open="openReport"
          />
          <TablePager
            v-model:page-size="pageSize"
            :has-previous="hasPrevious"
            :has-next="hasNext"
            :disabled="isLoading"
            @previous="goPreviousPage"
            @next="goNextPage"
          />
        </div>
      </PageState>
    </Card>
  </div>
</template>

<script setup lang="ts">
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { FileText, RefreshCcw } from "lucide-vue-next";
import type { DateRange } from "radix-vue";
import { computed, onMounted, ref, shallowRef, watch } from "vue";
import { useI18n } from "vue-i18n";
import { useRouter } from "vue-router";
import { listQualityAgents } from "@/api/data-quality";
import { listReports } from "@/api/report";
import DateRangePicker from "@/components/common/DateRangePicker.vue";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import TablePager from "@/components/common/TablePager.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import ReportCard from "@/components/report/ReportCard.vue";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useErrorHandler } from "@/composables/useErrorHandler";
import { usePagedFetch } from "@/composables/usePagedFetch";
import type { QualityAgent } from "@/types/proto-es/v1/data_quality_service_pb";
import {
  type Report,
  ReportListView,
} from "@/types/proto-es/v1/report_service_pb";
import {
  dateRangeBound,
  dateRangeEndExclusive,
  emptyDateRange,
} from "@/utils/dateRange";
import { reportRoute } from "@/utils/report";

/**
 * The report directory: the durable documents agents publish, listed by owner or
 * filtered to one agent and to the window they were published in. A row opens the
 * report's own page; nothing is rendered inline here, because a report is evidence
 * a reader returns to, not a preview in a list.
 */

type ReportTab = "owned" | "shared" | "agent";

const { t } = useI18n();
const router = useRouter();
const { handleError } = useErrorHandler();

const tabs: Array<{ value: ReportTab; labelKey: string }> = [
  { value: "owned", labelKey: "report.owned" },
  { value: "shared", labelKey: "report.sharedWithMe" },
  { value: "agent", labelKey: "report.byAgent" },
];
const activeTab = ref<ReportTab>("owned");
const agents = ref<QualityAgent[]>([]);
const selectedAgent = ref("");
const dateRange = shallowRef<DateRange>(emptyDateRange());
const pageSize = ref(50);
const error = ref("");

const {
  items: reports,
  isLoading,
  hasNext,
  hasPrevious,
  reset: resetPage,
  refresh: refreshPage,
  goNext: goNextPage,
  goPrevious: goPreviousPage,
} = usePagedFetch<Report>({
  fetchPage: async (pageToken, signal) => {
    error.value = "";
    // The agent view is defined by its agent; asking the server without one
    // would answer the whole workspace instead.
    if (activeTab.value === "agent" && selectedAgent.value === "") {
      return { items: [], nextPageToken: "" };
    }
    return await listReports({
      view:
        activeTab.value === "owned"
          ? ReportListView.OWNED
          : activeTab.value === "shared"
            ? ReportListView.SHARED
            : ReportListView.AGENT,
      agent: activeTab.value === "agent" ? selectedAgent.value : "",
      ...createTimeWindow(),
      pageSize: pageSize.value,
      pageToken,
      signal,
    });
  },
  onError: (e) => {
    error.value = handleError(e, "report.loadError");
  },
});

/**
 * The applied range as the request's create_time window. An unset side stays
 * open, and the end is the next day's local midnight because the server compares
 * `created_at < end`.
 */
function createTimeWindow() {
  const start = dateRangeBound(dateRange.value.start, "start");
  const end = dateRangeEndExclusive(dateRange.value.end);
  return {
    startTime: start ? timestampFromDate(new Date(start)) : undefined,
    endTime: end ? timestampFromDate(new Date(end)) : undefined,
  };
}

// Filtering happens on the server, so an empty list needs to say whether nothing
// exists or nothing matched the window.
const hasDateRange = computed(
  () =>
    dateRangeBound(dateRange.value.start, "start") !== "" ||
    dateRangeBound(dateRange.value.end, "end") !== ""
);

const emptyState = computed(() => {
  if (reports.value.length > 0) {
    return undefined;
  }
  if (activeTab.value === "agent" && selectedAgent.value === "") {
    return agents.value.length === 0
      ? {
          title: t("report.noAgentsTitle"),
          description: t("report.noAgentsDescription"),
        }
      : {
          title: t("report.emptyAgentTitle"),
          description: t("report.emptyAgentDescription"),
        };
  }
  if (hasDateRange.value) {
    return {
      title: t("report.emptyRangeTitle"),
      description: t("report.emptyRangeDescription"),
    };
  }
  if (activeTab.value === "owned") {
    return {
      title: t("report.emptyOwnedTitle"),
      description: t("report.emptyOwnedDescription"),
    };
  }
  if (activeTab.value === "shared") {
    return {
      title: t("report.emptySharedTitle"),
      description: t("report.emptySharedDescription"),
    };
  }
  // The remaining case is the agent view that did select its agent, so the empty
  // list is that agent's own.
  return {
    title: t("report.emptyAgentTitle"),
    description: t("report.emptyAgentDescription"),
  };
});

async function loadAgents() {
  try {
    agents.value = await listQualityAgents();
  } catch (e: unknown) {
    agents.value = [];
    handleError(e, "report.loadError");
  }
}

// The first agent is a sensible default when the filter is opened: an empty
// picker is a dead end, and the reader came here to narrow by agent.
watch([activeTab, selectedAgent], () => {
  if (
    activeTab.value === "agent" &&
    selectedAgent.value === "" &&
    agents.value.length > 0
  ) {
    selectedAgent.value = agents.value[0].name;
    return;
  }
  void resetPage();
});

watch(dateRange, () => void resetPage());
watch(pageSize, () => void resetPage());

function refreshAll() {
  void loadAgents();
  void refreshPage();
}

function openReport(report: Report) {
  void router.push(reportRoute(report.name));
}

onMounted(async () => {
  await loadAgents();
  await resetPage();
});
</script>
