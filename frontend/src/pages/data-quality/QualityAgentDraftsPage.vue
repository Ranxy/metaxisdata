<template>
  <div class="space-y-4">
    <PageHeader
      :title="t('qualityAgent.draftsTitle')"
      :description="t('qualityAgent.draftsHint')"
    >
      <template #breadcrumb>
        <QualityAgentBreadcrumb
          :agent-name="agentName"
          :agent-label="agent?.displayName || agentId"
          variant="drafts"
        />
      </template>
      <template #actions>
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
        <Button
          v-if="canApprove"
          size="sm"
          variant="secondary"
          :disabled="busy || pendingDraftCount === 0"
          @click="approve()"
        >
          {{
            appliedTarget
              ? t("qualityAgent.draftApproveTarget")
              : t("qualityAgent.adoptPending")
          }}
        </Button>
      </template>
    </PageHeader>

    <QualityAgentTabs
      :agent-name="agentName"
      active="drafts"
    />

    <Alert
      v-if="agentError"
      variant="destructive"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertDescription>{{ agentError }}</AlertDescription>
    </Alert>

    <Card>
      <div class="flex flex-wrap items-end gap-3 border-b p-4">
        <div class="flex min-w-32 flex-col gap-1.5 sm:w-44">
          <Label
            for="quality-agent-draft-status"
            class="text-sm font-medium leading-none"
          >
            {{ t("qualityAgent.draftsFilterStatus") }}
          </Label>
          <Select v-model="status">
            <SelectTrigger
              id="quality-agent-draft-status"
              class="w-full"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="-">
                {{ t("dataQuality.suggestions.allStatuses") }}
              </SelectItem>
              <SelectItem
                v-for="option in statusOptions"
                :key="option.value"
                :value="option.value"
              >
                {{ t(option.key) }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <!-- The target filter only arrives from an approval ask or a shared link;
             it is a scope, not a form field, so it is shown as a removable chip. -->
        <button
          v-if="appliedTarget"
          type="button"
          class="inline-flex items-center gap-1 self-end rounded-full border px-2.5 py-1 text-xs transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          :title="t('common.removeFilter')"
          @click="clearTarget"
        >
          {{ t("qualityAgent.draftsTargetFilter", { target: targetFilterLabel }) }}
          <X class="h-3 w-3" />
        </button>
      </div>

      <PageState
        :loading="!initialized || (isLoading && drafts.length === 0)"
        :error="error"
      >
        <template #error>
          <Button
            variant="outline"
            size="sm"
            @click="resetPage"
          >
            {{ t("common.refresh") }}
          </Button>
        </template>

        <EmptyState
          v-if="drafts.length === 0"
          :icon="Sparkles"
          :title="emptyTitle"
          :description="emptyDescription"
        >
          <Button
            v-if="appliedStatus === PENDING && !appliedTarget"
            variant="outline"
            size="sm"
            @click="showAllStatuses"
          >
            {{ t("dataQuality.suggestions.viewAllStatuses") }}
          </Button>
          <Button
            v-else
            variant="outline"
            size="sm"
            @click="clearFilters"
          >
            {{ t("common.filter.clear") }}
          </Button>
        </EmptyState>

        <Table
          v-else
          class="[&_th]:whitespace-nowrap"
        >
            <TableHeader>
              <TableRow>
                <TableHead>{{ t("qualityAgent.draftsColumnDraft") }}</TableHead>
                <TableHead class="hidden md:table-cell">
                  {{ t("qualityAgent.draftsColumnConfidence") }}
                </TableHead>
                <TableHead>{{ t("qualityAgent.draftsColumnStatus") }}</TableHead>
                <TableHead class="hidden whitespace-nowrap xl:table-cell">
                  {{ t("qualityAgent.draftsColumnAge") }}
                </TableHead>
                <TableHead class="w-40 text-right">
                  <span class="sr-only">{{ t("common.actions") }}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <template
                v-for="group in groupedDrafts"
                :key="group.targetGuid || 'ungrouped'"
              >
                <TableRow class="bg-muted/40 hover:bg-muted/40">
                  <TableCell :colspan="5">
                    <div class="flex flex-wrap items-center gap-2">
                      <Badge variant="outline">
                        {{ metaTypeSingularLabel(groupMetaType(group), t) }}
                      </Badge>
                      <span class="min-w-0 truncate font-mono text-xs font-medium">
                        {{ group.targetLabel }}
                      </span>
                      <span class="text-xs text-muted-foreground">
                        {{ t("qualityAgent.draftsGroupCount", { count: group.suggestions.length }) }}
                      </span>
                      <div class="ml-auto flex flex-wrap items-center gap-1">
                        <Button
                          v-if="canSuggest"
                          variant="ghost"
                          size="sm"
                          class="h-7 px-2 text-xs"
                          @click="openTarget(group.suggestions[0])"
                        >
                          {{ t("qualityAgent.openTarget") }}
                        </Button>
                        <Button
                          v-if="canApprove && groupPendingCount(group) > 0"
                          variant="outline"
                          size="sm"
                          class="h-7 px-2 text-xs"
                          :disabled="busy"
                          :title="t('qualityAgent.draftApproveGroupHint')"
                          @click="approve(group.targetGuid)"
                        >
                          {{ t("qualityAgent.draftApproveGroup") }}
                        </Button>
                      </div>
                    </div>
                  </TableCell>
                </TableRow>
                <TableRow
                  v-for="draft in group.suggestions"
                  :key="draft.name"
                >
                  <TableCell class="min-w-56">
                    <div class="flex items-start gap-2">
                      <Badge
                        v-if="ruleDraftTypeKey(draft)"
                        variant="secondary"
                        class="mt-0.5 shrink-0"
                      >
                        {{ t(ruleDraftTypeKey(draft) ?? "") }}
                      </Badge>
                      <div class="min-w-0 space-y-1">
                        <div class="flex flex-wrap items-center gap-1.5">
                          <QualityReferenceNumber :number="draft.number" />
                          <button
                            type="button"
                            class="line-clamp-1 text-left text-sm font-medium wrap-anywhere hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                            :title="suggestionRowText(draft)"
                            @click="inspect(draft)"
                          >
                            {{ suggestionRowText(draft) }}
                          </button>
                          <Badge
                            v-if="draftSeverity(draft)"
                            :variant="qualitySeverityVariant(draftSeverity(draft) ?? QualitySeverity.UNSPECIFIED)"
                          >
                            {{ t(qualitySeverityKey(draftSeverity(draft) ?? QualitySeverity.UNSPECIFIED)) }}
                          </Badge>
                        </div>
                        <p
                          v-if="suggestionRationale(draft)"
                          class="line-clamp-2 text-xs wrap-anywhere text-muted-foreground"
                          :title="suggestionRationale(draft)"
                        >
                          {{ suggestionRationale(draft) }}
                        </p>
                        <!-- The agent's own objection is why this draft waited for a
                             person; it belongs beside the draft, not only in the queue. -->
                        <p
                          v-if="draft.concern"
                          class="line-clamp-2 text-xs wrap-anywhere text-warning"
                          :title="draft.concern"
                        >
                          {{ t("dataQuality.suggestions.agentConcern", { concern: draft.concern }) }}
                        </p>
                      </div>
                    </div>
                    <!-- Below md the confidence, status and age collapse in here. -->
                    <div class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground md:hidden">
                      <span>{{ t("dataQuality.suggestions.confidence") }} {{ formatConfidence(confidenceOf(draft)) }}</span>
                      <span aria-hidden="true">·</span>
                      <Badge :variant="suggestionStatusVariant(draft.status)">
                        {{ t(suggestionStatusKey(draft.status)) }}
                      </Badge>
                      <span aria-hidden="true">·</span>
                      <span :title="formatDateTime(draft.createTime, locale)">
                        {{ formatRelativeTime(draft.createTime, locale) }}
                      </span>
                    </div>
                  </TableCell>
                  <TableCell class="hidden align-top md:table-cell">
                    <div class="flex items-center gap-2">
                      <div
                        class="h-1.5 w-16 overflow-hidden rounded-full bg-muted"
                        aria-hidden="true"
                      >
                        <div
                          class="h-full rounded-full bg-primary/70"
                          :style="{ width: `${confidencePercent(draft)}%` }"
                        />
                      </div>
                      <span class="w-12 text-right text-xs tabular-nums text-muted-foreground">
                        {{ formatConfidence(confidenceOf(draft)) }}
                      </span>
                    </div>
                  </TableCell>
                  <TableCell class="align-top">
                    <div class="space-y-1">
                      <Badge
                        :variant="suggestionStatusVariant(draft.status)"
                        :title="draft.decisionNote"
                      >
                        {{ t(suggestionStatusKey(draft.status)) }}
                      </Badge>
                      <!-- A pending proposal refreshed in place keeps its row; the
                           extra line says so without a column the other rows leave empty. -->
                      <div
                        v-if="draft.status === QualitySuggestionStatus.PENDING && draft.refreshTime"
                        class="text-xs whitespace-nowrap text-muted-foreground"
                        :title="formatDateTime(draft.refreshTime, locale)"
                      >
                        {{
                          t("dataQuality.suggestions.refreshedAt", {
                            time: formatRelativeTime(draft.refreshTime, locale),
                          })
                        }}
                      </div>
                      <div
                        v-else-if="draft.status !== QualitySuggestionStatus.PENDING && draft.decideTime"
                        class="text-xs whitespace-nowrap text-muted-foreground"
                        :title="formatDateTime(draft.decideTime, locale)"
                      >
                        {{ formatRelativeTime(draft.decideTime, locale) }}
                      </div>
                    </div>
                  </TableCell>
                  <TableCell class="hidden whitespace-nowrap align-top text-muted-foreground xl:table-cell">
                    <span :title="formatDateTime(draft.createTime, locale)">
                      {{ formatRelativeTime(draft.createTime, locale) }}
                    </span>
                  </TableCell>
                  <TableCell class="text-right align-top">
                    <div class="flex items-center justify-end gap-1">
                      <Button
                        v-if="canApprove && isPendingDraft(draft)"
                        variant="outline"
                        size="sm"
                        class="h-8"
                        :disabled="busy"
                        :title="t('qualityAgent.draftApproveOneHint')"
                        @click="approveDraft(draft)"
                      >
                        {{ t("qualityAgent.draftApproveOne") }}
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon"
                        class="h-8 w-8"
                        :title="t('qualityAgent.draftDetailTitle')"
                        :aria-label="t('qualityAgent.draftDetailTitle')"
                        @click="inspect(draft)"
                      >
                        <Eye class="h-4 w-4 text-muted-foreground" />
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              </template>
            </TableBody>
        </Table>

        <!-- The pager stays mounted when an approval drains the page, so page two
             can walk back instead of dead-ending on the empty state. -->
        <div
          v-if="drafts.length > 0 || hasPrevious"
          class="px-6 pb-6"
        >
          <TablePager
            v-model:page-size="pageSize"
            :page-sizes="DRAFT_PAGE_SIZES"
            :has-previous="hasPrevious"
            :has-next="hasNext"
            :disabled="isLoading || busy"
            @previous="goPrevious"
            @next="goNext"
          />
        </div>
      </PageState>
    </Card>

    <SuggestionDetailDrawer
      v-model:open="drawerOpen"
      :suggestion="selected"
      :title="t('qualityAgent.draftDetailTitle')"
      :target-label="selected ? draftTargetLabel(selected) : ''"
      :can-decide="false"
      :can-create-rule="false"
      :deciding="false"
      :error="''"
    />
  </div>
</template>

<script setup lang="ts">
import { AlertTriangle, Eye, RefreshCcw, Sparkles, X } from "lucide-vue-next";
import { computed, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { type LocationQuery, useRoute, useRouter } from "vue-router";
import {
  adoptQualityAgentPendingSuggestions,
  getQualityAgent,
  listQualityAgentDrafts,
} from "@/api/data-quality";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import TablePager from "@/components/common/TablePager.vue";
import QualityAgentBreadcrumb from "@/components/data-quality/QualityAgentBreadcrumb.vue";
import QualityAgentTabs from "@/components/data-quality/QualityAgentTabs.vue";
import QualityReferenceNumber from "@/components/data-quality/QualityReferenceNumber.vue";
import SuggestionDetailDrawer from "@/components/data-quality/SuggestionDetailDrawer.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { usePagedFetch } from "@/composables/usePagedFetch";
import { useUrlFilters } from "@/composables/useUrlFilters";
import { notify } from "@/lib/notify";
import { useAuthStore } from "@/store/modules/auth";
import { useInstanceStore } from "@/store/modules/instance";
import {
  type QualityAgent,
  QualitySeverity,
  type QualitySuggestion,
  QualitySuggestionStatus,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  qualitySeverityKey,
  qualitySeverityVariant,
} from "@/utils/dataQuality";
import {
  suggestionConfidence as confidenceOf,
  suggestionConfidencePercent as confidencePercent,
  suggestionSeverity as draftSeverity,
  formatConfidence,
  suggestionGroupMetaType as groupMetaType,
  groupSuggestionsByTarget,
  isPendingDraft,
  suggestionRuleDraftTypeKey as ruleDraftTypeKey,
  type SuggestionTargetGroup,
  suggestionRationale,
  suggestionRowText,
  suggestionStatusKey,
  suggestionStatusVariant,
  suggestionTargetLabel,
} from "@/utils/dataQualitySuggestion";
import { formatDateTime, formatRelativeTime } from "@/utils/datetime";
import { guidToRouteParams } from "@/utils/guid";
import { metaTypeSingularLabel } from "@/utils/metaType";
import { qualityAgentName } from "@/utils/qualityAgent";
import {
  enumFromFilter,
  type QueryValue,
  queryString,
} from "@/utils/queryFilters";

/**
 * The agent's draft queue: every check draft its target subagents proposed,
 * grouped by target so one wake's output is read as a block.
 *
 * It is a read surface of the review queue plus the agent's own approval: a
 * draft is created or edited in its target's workspace, and the approval is the
 * same audited action the agent page offered. The history statuses are the same
 * queue decided, so an owner without the suggest permission still learns how a
 * draft ended.
 */

const { t, locale } = useI18n();
const route = useRoute();
const router = useRouter();
const { formatError } = useErrorMessage();
const authStore = useAuthStore();
const instanceStore = useInstanceStore();

const workspace = computed(() => String(route.params.workspace));
const agentId = computed(() => String(route.params.agentId));
const agentName = computed(() =>
  qualityAgentName(workspace.value, agentId.value)
);

const agent = ref<QualityAgent>();
const agentError = ref("");
const error = ref("");
const initialized = ref(false);
const busy = ref(false);
/**
 * A draft reference travels as `?draft=<resource name>`: the agent's answer links one
 * concrete draft, and the queue opens that draft's drawer instead of asking the
 * reader to find it. Focusing reads every status, because a referenced draft may
 * already be decided, and asks for the largest page the queue allows so an older
 * draft is on the loaded page.
 */
const FOCUS_PAGE_SIZE = 200;
/** The page sizes the footer offers here; the largest is the deep-link window. */
const DRAFT_PAGE_SIZES = [20, 50, 100, FOCUS_PAGE_SIZE];
const focusDraftName = ref(queryString(route.query.draft).trim());
const pageSize = ref(focusDraftName.value !== "" ? FOCUS_PAGE_SIZE : 50);
const drawerOpen = ref(false);
const selected = ref<QualitySuggestion>();

const canManage = computed(() =>
  authStore.hasPermission("metaxisdata.dataQuality.agents.manage")
);
const canChat = computed(
  () =>
    agent.value !== undefined &&
    agent.value.owner !== "" &&
    agent.value.owner === authStore.user?.name
);
/** The owner or an administrator may approve, exactly as on the agent home. */
const canApprove = computed(() => canChat.value || canManage.value);
/**
 * Reviewing a draft in its target workspace needs the same suggest permission
 * the workspace asks for; without it the row's detail and the approval are the
 * whole path, so the link is not offered.
 */
const canSuggest = computed(() =>
  authStore.canAccess("metaxisdata.dataQuality.suggest")
);

const pendingDraftCount = computed(
  () => agent.value?.adoptionStatus?.pendingDraftCount ?? 0
);

const PENDING = String(QualitySuggestionStatus.PENDING);
const statusOptions = [
  {
    value: PENDING,
    key: "dataQuality.suggestionStatus.pending",
  },
  {
    value: String(QualitySuggestionStatus.ACCEPTED),
    key: "dataQuality.suggestionStatus.accepted",
  },
  {
    value: String(QualitySuggestionStatus.REJECTED),
    key: "dataQuality.suggestionStatus.rejected",
  },
  {
    value: String(QualitySuggestionStatus.SUPERSEDED),
    key: "dataQuality.suggestionStatus.superseded",
  },
  {
    value: String(QualitySuggestionStatus.WITHDRAWN),
    key: "dataQuality.suggestionStatus.withdrawn",
  },
];

/** Every member each filter accepts, UNSPECIFIED included as "any". */
const STATUS_FILTER_VALUES: QualitySuggestionStatus[] = [
  QualitySuggestionStatus.UNSPECIFIED,
  QualitySuggestionStatus.PENDING,
  QualitySuggestionStatus.ACCEPTED,
  QualitySuggestionStatus.REJECTED,
  QualitySuggestionStatus.SUPERSEDED,
  QualitySuggestionStatus.WITHDRAWN,
];

/** The query parameter each filter travels under. */
const FILTER_QUERY_KEYS = ["status", "target"] as const;

/** The filters as one value, so a URL and the applied set share a shape. */
interface DraftFilters {
  status: string;
  target: string;
}

/**
 * The status travels differently from the target: absent means the default
 * pending queue, and `0` (the API's UNSPECIFIED) means every status, which the
 * controls show as "-" and which must be written because it is not the default.
 */
function statusFromQuery(value: QueryValue | QueryValue[]): string {
  const raw = queryString(value).trim();
  if (!raw) {
    return PENDING;
  }
  const parsed = Number(raw);
  if (parsed === QualitySuggestionStatus.UNSPECIFIED) {
    return "-";
  }
  return STATUS_FILTER_VALUES.includes(parsed) ? String(parsed) : PENDING;
}

/** The filters a URL carries: reload, shared link and back/forward. */
function parseFilters(query: LocationQuery): DraftFilters {
  return {
    status: statusFromQuery(query.status),
    target: queryString(query.target).trim(),
  };
}

/** Only non-default values are written, so the URL stays readable. */
function serializeFilters(filters: DraftFilters): Record<string, string> {
  const owned: Record<string, string> = {};
  if (filters.status !== PENDING) {
    owned.status = filters.status === "-" ? "0" : filters.status;
  }
  if (filters.target !== "") {
    owned.target = filters.target;
  }
  return owned;
}

const urlFilters = useUrlFilters<DraftFilters>({
  keys: FILTER_QUERY_KEYS,
  parse: parseFilters,
  serialize: serializeFilters,
});

// Read the URL before the first request: an ask's `?target=` and a shared link
// query what they carry instead of flashing the whole queue first.
const initialFilters = urlFilters.read();
// A deep link widens to every status so a decided draft can open, but an explicit
// `status` in the same URL is the reader's choice and wins.
const explicitStatus = queryString(route.query.status).trim() !== "";
const initialStatus =
  focusDraftName.value !== "" && !explicitStatus ? "-" : initialFilters.status;
const status = ref(initialStatus);
const appliedStatus = ref(initialStatus);
const appliedTarget = ref(initialFilters.target);

const {
  items: drafts,
  isLoading,
  hasNext,
  hasPrevious,
  reset: resetPage,
  refresh: refreshPage,
  goNext,
  goPrevious,
} = usePagedFetch<QualitySuggestion>({
  fetchPage: async (pageToken, signal) => {
    error.value = "";
    return await listQualityAgentDrafts(agentName.value, {
      status: enumFromFilter(appliedStatus.value, STATUS_FILTER_VALUES),
      targetGuid: appliedTarget.value,
      pageSize: pageSize.value,
      pageToken,
      signal,
    });
  },
  onError: (err) => {
    error.value = formatError(err, "qualityAgent.draftsLoadFailed");
  },
});

/** The instance display titles the group labels prefer over raw ids. */
const instanceTitles = computed<Record<string, string>>(() => {
  const titles: Record<string, string> = {};
  for (const instance of instanceStore.instances) {
    const id = instance.name.split("/").pop() ?? "";
    if (id) {
      titles[id] = instance.title || id;
    }
  }
  return titles;
});

const groupedDrafts = computed(() =>
  groupSuggestionsByTarget(drafts.value, instanceTitles.value)
);

const hasFilters = computed(
  () => appliedStatus.value !== PENDING || appliedTarget.value !== ""
);

const emptyTitle = computed(() =>
  hasFilters.value
    ? t("qualityAgent.draftsEmptyFilteredTitle")
    : t("qualityAgent.draftsEmptyTitle")
);

const emptyDescription = computed(() =>
  hasFilters.value
    ? t("qualityAgent.draftsEmptyFiltered")
    : t("qualityAgent.draftsEmptyDescription")
);

const targetFilterLabel = computed(() =>
  suggestionTargetLabel(appliedTarget.value, instanceTitle(appliedTarget.value))
);

watch(pageSize, () => void resetPage());

// The select applies immediately: a draft queue is read by narrowing, and an
// Apply button only added a second way to say the same thing.
watch(status, (next) => {
  // Clearing the form and the applied set together is one change, not two
  // requests: the watcher adopts only a status the applied set does not hold yet.
  if (next === appliedStatus.value) {
    return;
  }
  appliedStatus.value = next;
  urlFilters.write({
    status: appliedStatus.value,
    target: appliedTarget.value,
  });
  void resetPage();
});

urlFilters.watchExternal((next) => {
  if (
    urlFilters.isCurrent({
      status: appliedStatus.value,
      target: appliedTarget.value,
    })
  ) {
    return;
  }
  status.value = next.status;
  appliedStatus.value = next.status;
  appliedTarget.value = next.target;
  void resetPage();
});

function instanceTitle(guid: string): string {
  const instance = guid.split(";")[0] ?? "";
  return instance ? instanceStore.titleOf(`instances/${instance}`) : "";
}

function draftTargetLabel(draft: QualitySuggestion): string {
  const guid = draft.target?.metaGuid ?? "";
  return suggestionTargetLabel(guid, instanceTitle(guid));
}

function groupPendingCount(group: SuggestionTargetGroup): number {
  return group.suggestions.filter(isPendingDraft).length;
}

function inspect(draft: QualitySuggestion) {
  selected.value = draft;
  drawerOpen.value = true;
}

/** The draft a link named, once it is on the loaded page; the drawer opens once. */
const focusedDraft = ref(false);
const focusSettled = ref(false);

/**
 * Settle the deep link in the URL once: the widened status is written so a reload
 * keeps reading it, and the draft parameter is dropped once it has been acted on
 * (a stale link keeps it, so a reload can still find the draft).
 */
function settleFocusQuery(consumed: boolean) {
  const query = { ...route.query };
  if (appliedStatus.value === "-") {
    query.status = "0";
  } else if (appliedStatus.value === PENDING) {
    delete query.status;
  } else {
    query.status = appliedStatus.value;
  }
  if (appliedTarget.value === "") {
    delete query.target;
  } else {
    query.target = appliedTarget.value;
  }
  if (consumed) {
    delete query.draft;
  }
  void router.replace({ query });
}

watch(
  [drafts, initialized],
  ([list, ready]) => {
    // `initialized` flips after the first successful load; before that the empty
    // list is not an answer to "is the draft here?".
    if (!ready || focusSettled.value || focusDraftName.value === "") {
      return;
    }
    focusSettled.value = true;
    const draft = list.find(
      (candidate) => candidate.name === focusDraftName.value
    );
    if (draft === undefined) {
      settleFocusQuery(false);
      return;
    }
    focusedDraft.value = true;
    inspect(draft);
    settleFocusQuery(true);
  },
  { immediate: true }
);

// A second deep link can land on the already-mounted page (history navigation or a
// future in-page surface): adopt it instead of keeping the first draft focused.
watch(
  () => queryString(route.query.draft).trim(),
  (next) => {
    focusDraftName.value = next;
    if (next === "") {
      return;
    }
    focusedDraft.value = false;
    focusSettled.value = false;
    if (pageSize.value < FOCUS_PAGE_SIZE) {
      pageSize.value = FOCUS_PAGE_SIZE;
    } else if (appliedStatus.value !== "-") {
      status.value = "-";
    } else {
      void resetPage();
    }
  }
);

function openTarget(draft: QualitySuggestion | undefined) {
  const target = draft?.target;
  if (!target?.metaGuid) {
    return;
  }
  void router.push({
    name: "DataQualityTarget",
    params: { targetGuid: guidToRouteParams(target.metaGuid) },
    query: { metaType: String(target.metaType) },
  });
}

function clearTarget() {
  appliedTarget.value = "";
  urlFilters.write({ status: appliedStatus.value, target: "" });
  void resetPage();
}

function clearFilters() {
  status.value = PENDING;
  appliedStatus.value = PENDING;
  appliedTarget.value = "";
  urlFilters.write({ status: PENDING, target: "" });
  void resetPage();
}

/** The pending-empty action: show the decided history on the same page. */
function showAllStatuses() {
  status.value = "-";
  appliedStatus.value = "-";
  appliedTarget.value = "";
  urlFilters.write({ status: "-", target: "" });
  void resetPage();
}

async function loadAgent() {
  agentError.value = "";
  try {
    agent.value = await getQualityAgent(agentName.value);
  } catch (err) {
    agentError.value = formatError(err);
  }
}

async function refresh() {
  error.value = "";
  agentError.value = "";
  await Promise.all([loadAgent(), refreshPage()]);
  initialized.value = true;
}

/**
 * Approve pending drafts as the viewer's decision. One call serves the agent-wide
 * action, a target group and a single row: the server narrows by the target GUID,
 * by the named drafts, or by both.
 */
async function runApproval(targetGuid: string, drafts: string[] = []) {
  if (!agent.value || busy.value) {
    return;
  }
  busy.value = true;
  try {
    const result =
      drafts.length > 0
        ? await adoptQualityAgentPendingSuggestions(
            agentName.value,
            targetGuid,
            drafts
          )
        : await adoptQualityAgentPendingSuggestions(
            agentName.value,
            targetGuid
          );
    await Promise.all([loadAgent(), refreshPage()]);
    const message = t("qualityAgent.adoptPendingSuccess", {
      adopted: result.adopted,
      skipped: result.skipped,
      failed: result.failed,
      remaining: result.remainingPending,
    });
    if (result.adopted === 0 && result.skipped === 0 && result.failed === 0) {
      // A target filter can outlive the drafts it named; a success toast reporting
      // "approved 0" would read as if something happened.
      notify.info(t("qualityAgent.draftApproveNothing"));
    } else if (result.failed > 0) {
      notify.warning(message);
    } else {
      notify.success(message);
    }
  } catch (err) {
    notify.error(formatError(err));
  } finally {
    busy.value = false;
  }
}

function approve(targetGuid = appliedTarget.value) {
  return runApproval(targetGuid);
}

/** Approve exactly the row's draft; its siblings on the target stay pending. */
function approveDraft(draft: QualitySuggestion) {
  return runApproval("", [draft.name]);
}

onMounted(async () => {
  void instanceStore.ensureLoaded().catch(() => {});
  await refresh();
});
</script>
