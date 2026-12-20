<template>
  <div class="mx-auto flex min-h-0 w-full max-w-[1100px] flex-col gap-3">
    <QualityAgentHeader
      :agent-name="agentName"
      :agent-label="agent?.displayName || agentId"
      active="approvals"
      :hint="t('qualityAgentApprovals.description')"
    >
      <template #actions>
        <Button
          variant="outline"
          size="sm"
          :disabled="initializing || refreshing"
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
      v-if="agentError"
      variant="destructive"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertDescription class="break-words">{{ agentError }}</AlertDescription>
    </Alert>

    <PageState :loading="initializing">
      <div
        v-if="!agent"
        class="rounded-lg border border-dashed p-8 text-center"
      >
        <p class="font-medium">{{ t("qualityAgent.missingTitle") }}</p>
        <p class="mt-1 text-sm text-muted-foreground">
          {{ t("qualityAgent.missingDescription") }}
        </p>
      </div>
      <Card v-else>
        <div class="flex flex-wrap items-end gap-3 border-b p-4">
          <div class="flex min-w-32 flex-col gap-1.5 sm:w-44">
            <Label
              for="quality-agent-approval-status"
              class="text-sm font-medium leading-none"
            >
              {{ t("qualityAgentApprovals.filterStatus") }}
            </Label>
            <Select
              :model-value="statusFilter"
              :disabled="pendingDecision !== undefined"
              @update:model-value="setStatusFilter"
            >
              <SelectTrigger
                id="quality-agent-approval-status"
                class="w-full"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="option in statusOptions"
                  :key="option.value"
                  :value="option.value"
                >
                  {{ option.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="flex min-w-32 flex-col gap-1.5 sm:w-52">
            <Label
              for="quality-agent-approval-action"
              class="text-sm font-medium leading-none"
            >
              {{ t("qualityAgentApprovals.filterAction") }}
            </Label>
            <Select
              :model-value="actionFilter"
              :disabled="pendingDecision !== undefined"
              @update:model-value="setActionFilter"
            >
              <SelectTrigger
                id="quality-agent-approval-action"
                class="w-full"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="option in actionOptions"
                  :key="option.value"
                  :value="option.value"
                >
                  {{ option.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        <CardContent class="space-y-3 pt-4">
          <p
            v-if="!canApproveActionApprovals"
            class="text-xs text-muted-foreground"
          >
            {{ t("qualityAgentApprovals.readOnlyHint") }}
          </p>
          <Alert
            v-if="decisionError"
            variant="destructive"
          >
            <AlertTriangle class="h-4 w-4" />
            <AlertDescription class="break-words">{{ decisionError }}</AlertDescription>
          </Alert>
          <Alert
            v-if="listError"
            variant="destructive"
          >
            <AlertTriangle class="h-4 w-4" />
            <AlertDescription class="break-words">{{ listError }}</AlertDescription>
          </Alert>

          <p
            v-if="approvalsLoading && approvals.length === 0"
            class="text-sm text-muted-foreground"
          >
            {{ t("common.loading") }}
          </p>
          <EmptyState
            v-else-if="!listError && approvals.length === 0"
            :title="emptyTitle"
            :description="emptyDescription"
          >
            <Button
              v-if="hasFilters"
              variant="outline"
              size="sm"
              @click="clearFilters"
            >
              {{ t("common.filter.clear") }}
            </Button>
            <Button
              v-else
              variant="outline"
              size="sm"
              @click="showAllStatuses"
            >
              {{ t("qualityAgentApprovals.viewHistory") }}
            </Button>
          </EmptyState>
          <div
            v-else-if="approvals.length > 0"
            class="space-y-3"
          >
            <QualityAgentActionApprovalCard
              v-for="approval in approvals"
              :key="approval.name"
              :approval="approval"
              :can-approve="canApproveActionApprovals"
              :busy="pendingDecision !== undefined"
              :pending-decision="
                pendingDecision?.name === approval.name
                  ? pendingDecision.decision
                  : ''
              "
              @approve="approveApproval"
              @deny="denyApproval"
            />
            <div
              v-if="nextPageToken !== ''"
              class="flex justify-center pt-2"
            >
              <Button
                variant="outline"
                size="sm"
                :disabled="loadingMore"
                @click="loadMore"
              >
                {{
                  loadingMore ? t("common.loading") : t("common.loadMore")
                }}
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
    </PageState>
  </div>
</template>

<script setup lang="ts">
import { Code } from "@connectrpc/connect";
import { AlertTriangle, RefreshCcw } from "lucide-vue-next";
import { computed, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { useRoute } from "vue-router";
import { getQualityAgent } from "@/api/data-quality";
import {
  approveQualityAgentActionApproval,
  denyQualityAgentActionApproval,
  listQualityAgentActionApprovalsPage,
  QualityAgentActionApprovalStatus,
  QualityAgentActionKind,
} from "@/api/quality-agent-im";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import QualityAgentActionApprovalCard from "@/components/data-quality/QualityAgentActionApprovalCard.vue";
import QualityAgentHeader from "@/components/data-quality/QualityAgentHeader.vue";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { notify } from "@/lib/notify";
import type { QualityAgent } from "@/types/proto-es/v1/data_quality_service_pb";
import type { QualityAgentActionApproval } from "@/types/proto-es/v1/quality_agent_im_service_pb";
import { errorCode } from "@/utils/error";
import {
  qualityAgentActionKindKey,
  qualityAgentCanApproveActionApprovals,
  qualityAgentName,
} from "@/utils/qualityAgent";
import { enumFromFilter } from "@/utils/queryFilters";

type StatusFilter = "pending" | "history" | "all";

const PAGE_SIZE = 20;
const STATUS_FILTERS: Record<StatusFilter, QualityAgentActionApprovalStatus[]> =
  {
    pending: [QualityAgentActionApprovalStatus.PENDING],
    history: [
      QualityAgentActionApprovalStatus.APPROVED,
      QualityAgentActionApprovalStatus.EXECUTING,
      QualityAgentActionApprovalStatus.EXECUTED,
      QualityAgentActionApprovalStatus.FAILED,
      QualityAgentActionApprovalStatus.STALE,
      QualityAgentActionApprovalStatus.DENIED,
      QualityAgentActionApprovalStatus.EXPIRED,
      QualityAgentActionApprovalStatus.CANCELLED,
    ],
    all: [],
  };
const ACTION_FILTER_VALUES: QualityAgentActionKind[] = [
  QualityAgentActionKind.UNSPECIFIED,
  QualityAgentActionKind.RUN_CHECK,
  QualityAgentActionKind.REPAIR_CHECK,
  QualityAgentActionKind.CONTROL_CHECK,
  QualityAgentActionKind.ADOPT_PENDING_DRAFTS,
];

const { t } = useI18n();
const { formatError } = useErrorMessage();
const route = useRoute();

const agent = ref<QualityAgent>();
const approvals = ref<QualityAgentActionApproval[]>([]);
const nextPageToken = ref("");
const initializing = ref(true);
const refreshing = ref(false);
const approvalsLoading = ref(false);
const loadingMore = ref(false);
const agentError = ref("");
const listError = ref("");
const decisionError = ref("");
const pendingDecision = ref<{
  name: string;
  decision: "approve" | "deny";
}>();

const workspace = computed(() => String(route.params.workspace));
const agentId = computed(() => String(route.params.agentId));
const agentName = computed(() =>
  qualityAgentName(workspace.value, agentId.value)
);
const canApproveActionApprovals = computed(() =>
  qualityAgentCanApproveActionApprovals(agent.value)
);

const statusFilter = ref<StatusFilter>("pending");
const actionFilter = ref("-");
const selectedAction = computed(() =>
  enumFromFilter(actionFilter.value, ACTION_FILTER_VALUES)
);

const statusOptions = computed(() => [
  { value: "pending", label: t("qualityAgentApprovals.statusPending") },
  { value: "history", label: t("qualityAgentApprovals.statusHistory") },
  { value: "all", label: t("qualityAgentApprovals.statusAll") },
]);
const actionOptions = computed(() => [
  { value: "-", label: t("qualityAgentApprovals.actionAll") },
  ...ACTION_FILTER_VALUES.filter(
    (kind) => kind !== QualityAgentActionKind.UNSPECIFIED
  ).map((kind) => ({
    value: String(kind),
    label: t(qualityAgentActionKindKey(kind)),
  })),
]);

const hasFilters = computed(
  () => statusFilter.value !== "pending" || actionFilter.value !== "-"
);
const emptyTitle = computed(() =>
  hasFilters.value
    ? t("qualityAgentApprovals.emptyFilteredTitle")
    : t("qualityAgentApprovals.emptyTitle")
);
const emptyDescription = computed(() =>
  hasFilters.value
    ? t("qualityAgentApprovals.emptyFilteredDescription")
    : t("qualityAgentApprovals.emptyDescription")
);

function isStatusFilter(value: string): value is StatusFilter {
  return value === "pending" || value === "history" || value === "all";
}

function setStatusFilter(value: unknown) {
  if (typeof value !== "string" || !isStatusFilter(value)) {
    return;
  }
  statusFilter.value = value;
}

function setActionFilter(value: unknown) {
  if (
    typeof value !== "string" ||
    !actionOptions.value.some((option) => option.value === value)
  ) {
    return;
  }
  actionFilter.value = value;
}

let approvalsRequest = 0;

async function loadApprovals(reset = true) {
  const request = ++approvalsRequest;
  const pageToken = reset ? "" : nextPageToken.value;
  if (reset) {
    approvalsLoading.value = true;
    nextPageToken.value = "";
  } else {
    loadingMore.value = true;
  }
  try {
    const page = await listQualityAgentActionApprovalsPage(agentName.value, {
      pageSize: PAGE_SIZE,
      pageToken,
      statuses: STATUS_FILTERS[statusFilter.value],
      action: selectedAction.value,
    });
    if (request !== approvalsRequest) {
      return;
    }
    listError.value = "";
    if (reset) {
      approvals.value = page.approvals;
    } else {
      const known = new Set(approvals.value.map((approval) => approval.name));
      approvals.value = [
        ...approvals.value,
        ...page.approvals.filter((approval) => !known.has(approval.name)),
      ];
    }
    nextPageToken.value = page.nextPageToken;
  } catch (err) {
    if (request !== approvalsRequest) {
      return;
    }
    if (reset) {
      approvals.value = [];
      nextPageToken.value = "";
    }
    listError.value = formatError(err, "qualityAgentApprovals.loadFailed");
  } finally {
    if (request === approvalsRequest) {
      approvalsLoading.value = false;
      loadingMore.value = false;
    }
  }
}

function loadMore() {
  if (nextPageToken.value === "" || loadingMore.value) {
    return;
  }
  void loadApprovals(false);
}

async function loadAgent() {
  agentError.value = "";
  try {
    agent.value = await getQualityAgent(agentName.value);
  } catch (err) {
    agentError.value = formatError(err, "qualityAgentApprovals.loadFailed");
  }
}

async function initialize() {
  initializing.value = true;
  agentError.value = "";
  listError.value = "";
  decisionError.value = "";
  await Promise.all([loadAgent(), loadApprovals(true)]);
  initializing.value = false;
}

async function refresh() {
  if (refreshing.value) {
    return;
  }
  refreshing.value = true;
  decisionError.value = "";
  await Promise.all([loadAgent(), loadApprovals(true)]);
  refreshing.value = false;
}

function clearFilters() {
  actionFilter.value = "-";
  statusFilter.value = "pending";
}

function showAllStatuses() {
  statusFilter.value = "all";
}

async function decide(
  approval: QualityAgentActionApproval,
  decision: "approve" | "deny"
) {
  if (pendingDecision.value !== undefined) {
    return;
  }
  decisionError.value = "";
  pendingDecision.value = { name: approval.name, decision };
  try {
    const updated =
      decision === "approve"
        ? await approveQualityAgentActionApproval(
            approval.name,
            approval.revision
          )
        : await denyQualityAgentActionApproval(
            approval.name,
            approval.revision
          );
    const expected =
      decision === "approve"
        ? QualityAgentActionApprovalStatus.APPROVED
        : QualityAgentActionApprovalStatus.DENIED;
    if (updated.status !== expected) {
      decisionError.value = t("qualityAgentApprovals.noLongerPending");
      await Promise.all([loadApprovals(true), loadAgent()]);
      return;
    }
    notify.success(
      t(
        decision === "approve"
          ? "qualityAgentApprovals.approved"
          : "qualityAgentApprovals.denied"
      )
    );
    await Promise.all([loadApprovals(true), loadAgent()]);
  } catch (err) {
    if (errorCode(err) === Code.Aborted) {
      await Promise.all([loadApprovals(true), loadAgent()]);
      if (listError.value === "") {
        decisionError.value = t("qualityAgentApprovals.conflict");
      }
    } else {
      decisionError.value = formatError(
        err,
        "qualityAgentApprovals.decideFailed"
      );
    }
  } finally {
    pendingDecision.value = undefined;
  }
}

function approveApproval(approval: QualityAgentActionApproval) {
  return decide(approval, "approve");
}

function denyApproval(approval: QualityAgentActionApproval) {
  return decide(approval, "deny");
}

watch([statusFilter, actionFilter], () => {
  decisionError.value = "";
  approvals.value = [];
  nextPageToken.value = "";
  void loadApprovals(true);
});

watch([workspace, agentId], () => {
  agent.value = undefined;
  approvals.value = [];
  nextPageToken.value = "";
  agentError.value = "";
  listError.value = "";
  decisionError.value = "";
  pendingDecision.value = undefined;
  void initialize();
});

onMounted(() => void initialize());
</script>
