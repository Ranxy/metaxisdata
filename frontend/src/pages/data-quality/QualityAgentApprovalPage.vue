<template>
  <div class="mx-auto flex min-h-0 w-full max-w-[1100px] flex-col gap-3">
    <QualityAgentHeader
      :agent-name="agentName"
      :agent-label="agent?.displayName || agentId"
      active="approvals"
      :title="approvalTitle"
      :hint="t('qualityAgentApprovals.detailHint')"
    >
      <template #status>
        <template v-if="approval">
          <Badge variant="secondary">
            {{ t(qualityAgentActionKindKey(approval.action)) }}
          </Badge>
          <Badge :variant="qualityAgentActionApprovalStatusVariant(approval.status)">
            {{ t(qualityAgentActionApprovalStatusKey(approval.status)) }}
          </Badge>
        </template>
      </template>
      <template #actions>
        <Button
          variant="ghost"
          size="sm"
          as-child
        >
          <RouterLink :to="approvalsRoute">
            <ArrowLeft class="mr-1 h-4 w-4" />
            {{ t("qualityAgentApprovals.backToList") }}
          </RouterLink>
        </Button>
        <Button
          variant="outline"
          size="sm"
          :disabled="loading || refreshing"
          @click="refreshAll"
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
      class="shrink-0"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertDescription class="break-words">{{ agentError }}</AlertDescription>
    </Alert>

    <Alert
      v-if="statusBanner"
      :variant="statusBanner.variant"
      class="shrink-0"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertTitle>{{ statusBanner.title }}</AlertTitle>
      <AlertDescription>{{ statusBanner.description }}</AlertDescription>
    </Alert>

    <PageState
      :loading="loading && !approval"
      :error="error"
      :title="pageTitle"
    >
      <template #error>
        <Button
          variant="outline"
          size="sm"
          @click="refreshAll"
        >
          {{ t("common.retry") }}
        </Button>
        <Button
          v-if="notFound"
          variant="outline"
          size="sm"
          as-child
        >
          <RouterLink :to="approvalsRoute">
            {{ t("qualityAgentApprovals.backToList") }}
          </RouterLink>
        </Button>
      </template>

      <div
        v-if="!approval"
        class="rounded-lg border border-dashed p-8 text-center"
      >
        <p class="font-medium">{{ t("qualityAgentApprovals.notFoundTitle") }}</p>
        <p class="mt-1 text-sm text-muted-foreground">
          {{ t("qualityAgentApprovals.notFoundDescription") }}
        </p>
      </div>

      <div
        v-else
        class="space-y-4"
      >
        <Card>
          <CardHeader class="border-b">
            <div class="flex flex-wrap items-start justify-between gap-3">
              <div class="min-w-0 space-y-1">
                <CardTitle class="text-base">
                  {{ t("qualityAgentApprovals.summaryTitle") }}
                </CardTitle>
                <CardDescription class="break-words text-sm text-foreground">
                  {{ summaryLabel }}
                </CardDescription>
              </div>
              <div
                v-if="showDecisions"
                class="flex shrink-0 flex-wrap items-center gap-2"
              >
                <Button
                  variant="outline"
                  size="sm"
                  :disabled="deciding !== '' || refreshing"
                  :aria-busy="deciding === 'deny' ? 'true' : undefined"
                  @click="decide(false)"
                >
                  <Loader2
                    v-if="deciding === 'deny'"
                    class="mr-2 h-4 w-4 animate-spin"
                  />
                  {{
                    deciding === "deny"
                      ? t("qualityAgentApprovals.denying")
                      : t("qualityAgentApprovals.deny")
                  }}
                </Button>
                <Button
                  size="sm"
                  :disabled="deciding !== '' || refreshing"
                  :aria-busy="deciding === 'approve' ? 'true' : undefined"
                  @click="decide(true)"
                >
                  <Loader2
                    v-if="deciding === 'approve'"
                    class="mr-2 h-4 w-4 animate-spin"
                  />
                  {{
                    deciding === "approve"
                      ? t("qualityAgentApprovals.approving")
                      : t("qualityAgentApprovals.approve")
                  }}
                </Button>
              </div>
            </div>
          </CardHeader>
          <CardContent class="space-y-4 pt-4">
            <Alert
              v-if="decisionError"
              variant="destructive"
            >
              <AlertTriangle class="h-4 w-4" />
              <AlertDescription class="break-words">{{ decisionError }}</AlertDescription>
            </Alert>
            <p
              v-if="
                approval.status === QualityAgentActionApprovalStatus.PENDING &&
                !showDecisions &&
                agent !== undefined &&
                agentError === ''
              "
              class="text-xs text-muted-foreground"
            >
              {{ t("qualityAgentApprovals.readOnlyHint") }}
            </p>

            <dl class="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-2">
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.actionLabel") }}
                </dt>
                <dd>{{ t(qualityAgentActionKindKey(approval.action)) }}</dd>
              </div>
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.statusLabel") }}
                </dt>
                <dd>
                  <Badge :variant="qualityAgentActionApprovalStatusVariant(approval.status)">
                    {{ t(qualityAgentActionApprovalStatusKey(approval.status)) }}
                  </Badge>
                </dd>
              </div>
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.requester") }}
                </dt>
                <dd class="break-words">{{ requesterLabel }}</dd>
              </div>
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.sourceGroup") }}
                </dt>
                <dd class="break-words">
                  <RouterLink
                    v-if="conversationRoute"
                    :to="conversationRoute"
                    class="text-primary hover:underline"
                  >
                    {{ groupLabel }}
                  </RouterLink>
                  <span v-else>{{ groupLabel }}</span>
                </dd>
              </div>
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.expiresLabel") }}
                </dt>
                <dd>{{ expiresLabel }}</dd>
              </div>
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.requestedLabel") }}
                </dt>
                <dd>{{ requestedLabel }}</dd>
              </div>
              <div
                v-if="decidedByLabel !== ''"
                class="space-y-0.5"
              >
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.decidedByLabel") }}
                </dt>
                <dd class="break-words">{{ decidedByLabel }}</dd>
              </div>
              <div
                v-if="decidedAtLabel !== ''"
                class="space-y-0.5"
              >
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.decidedAtLabel") }}
                </dt>
                <dd>{{ decidedAtLabel }}</dd>
              </div>
            </dl>

            <div
              v-if="riskLabel !== ''"
              class="space-y-1"
            >
              <h3 class="text-xs font-medium text-muted-foreground">
                {{ t("qualityAgentApprovals.riskLabel") }}
              </h3>
              <p class="text-sm break-words">{{ riskLabel }}</p>
            </div>
            <div
              v-if="impactLabel !== ''"
              class="space-y-1"
            >
              <h3 class="text-xs font-medium text-muted-foreground">
                {{ t("qualityAgentApprovals.impactLabel") }}
              </h3>
              <p class="text-sm break-words">{{ impactLabel }}</p>
            </div>
            <div
              v-if="statusReason !== ''"
              class="space-y-1"
            >
              <h3 class="text-xs font-medium text-muted-foreground">
                {{ t("qualityAgentApprovals.statusReasonLabel") }}
              </h3>
              <p class="text-sm break-words">{{ statusReason }}</p>
            </div>
            <div
              v-if="errorText !== ''"
              class="space-y-1"
            >
              <h3 class="text-xs font-medium text-destructive">
                {{ t("qualityAgentApprovals.errorLabel") }}
              </h3>
              <p class="text-sm break-words text-destructive">{{ errorText }}</p>
            </div>
          </CardContent>
        </Card>

        <Card v-if="plan">
          <CardHeader class="border-b">
            <CardTitle class="text-base">
              {{ t("qualityAgentApprovals.planTitle") }}
            </CardTitle>
            <CardDescription>
              {{ t("qualityAgentApprovals.planHint") }}
            </CardDescription>
          </CardHeader>
          <CardContent class="space-y-4 pt-4">
            <dl class="grid gap-x-4 gap-y-3 text-sm sm:grid-cols-2">
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.targetLabel") }}
                </dt>
                <dd class="flex flex-wrap items-center gap-2">
                  <span class="font-mono text-xs break-all">{{ targetDisplay }}</span>
                  <RouterLink
                    v-if="targetRoute"
                    :to="targetRoute"
                    class="text-xs text-primary hover:underline"
                  >
                    {{ t("qualityAgentApprovals.openTarget") }}
                  </RouterLink>
                </dd>
              </div>
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.checkLabel") }}
                </dt>
                <dd class="flex flex-wrap items-center gap-1.5">
                  <RouterLink
                    v-if="checkRoute"
                    :to="checkRoute"
                    class="flex min-w-0 items-center gap-1 text-primary hover:underline"
                  >
                    <QualityReferenceNumber :number="plan.checkNumber" />
                    <span class="break-words">{{ checkTitle }}</span>
                  </RouterLink>
                  <template v-else>
                    <QualityReferenceNumber :number="plan.checkNumber" />
                    <span class="break-words">{{ checkTitle }}</span>
                  </template>
                </dd>
              </div>
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.caseLabel") }}
                </dt>
                <dd class="text-xs break-all">{{ caseDisplay }}</dd>
              </div>
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.fieldLabel") }}
                </dt>
                <dd class="font-mono text-xs break-all">{{ fieldLabel }}</dd>
              </div>
            </dl>

            <div class="space-y-1">
              <h3 class="text-xs font-medium text-muted-foreground">
                {{ t("qualityAgentApprovals.resultValuesLabel") }}
              </h3>
              <p
                class="flex flex-wrap items-center gap-2 rounded-md bg-muted/50 px-3 py-2 font-mono text-xs"
              >
                <code class="break-all">{{ currentValue || "-" }}</code>
                <span aria-hidden="true">→</span>
                <code class="break-all">{{ proposedValue || "-" }}</code>
              </p>
            </div>

            <div class="space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <h3 class="text-xs font-medium text-muted-foreground">
                  {{ t("qualityAgentApprovals.draftsLabel") }}
                </h3>
                <RouterLink
                  v-if="draftsRoute"
                  :to="draftsRoute"
                  class="text-xs text-primary hover:underline"
                >
                  {{ t("qualityAgentApprovals.openDrafts") }}
                </RouterLink>
              </div>
              <ul
                v-if="plannedDrafts.length > 0"
                class="space-y-1.5"
              >
                <li
                  v-for="draft in plannedDrafts"
                  :key="draft.id"
                  class="rounded-md border px-2.5 py-2"
                >
                  <div class="flex flex-wrap items-center gap-2 text-xs">
                    <QualityReferenceNumber :number="draft.number" />
                    <RouterLink
                      :to="draftRoute(draft.id, draft.target || plan.target)"
                      class="font-medium text-primary break-all hover:underline"
                    >
                      {{ draft.title || draft.id }}
                    </RouterLink>
                    <RouterLink
                      :to="draftRoute(draft.id, draft.target || plan.target)"
                      class="font-mono text-muted-foreground break-all hover:underline"
                    >
                      {{ draft.id }}
                    </RouterLink>
                  </div>
                  <p
                    v-if="draft.summary"
                    class="mt-0.5 text-xs break-words text-muted-foreground"
                  >
                    {{ draft.summary }}
                  </p>
                </li>
              </ul>
              <ul
                v-else-if="plan.draftIds.length > 0"
                class="space-y-1"
              >
                <li
                  v-for="draftId in plan.draftIds"
                  :key="draftId"
                >
                  <RouterLink
                    :to="draftRoute(draftId, plan.target)"
                    class="font-mono text-xs text-primary break-all hover:underline"
                  >
                    {{ draftId }}
                  </RouterLink>
                </li>
              </ul>
              <p
                v-else
                class="text-sm text-muted-foreground"
              >
                {{ t("qualityAgentApprovals.noDrafts") }}
              </p>
            </div>
          </CardContent>
        </Card>

        <Card v-if="execution">
          <CardHeader class="border-b">
            <CardTitle class="text-base">
              {{ t("qualityAgentApprovals.executionTitle") }}
            </CardTitle>
            <CardDescription>
              {{ t("qualityAgentApprovals.executionHint") }}
            </CardDescription>
          </CardHeader>
          <CardContent class="space-y-4 pt-4">
            <p
              v-if="execution.summary"
              class="text-sm break-words"
            >
              {{ execution.summary }}
            </p>
            <dl class="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-2">
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.executionNumberLabel") }}
                </dt>
                <dd class="font-mono text-xs">{{ executionNumberLabel }}</dd>
              </div>
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.executionRevisionLabel") }}
                </dt>
                <dd class="font-mono text-xs">{{ executionRevisionLabel }}</dd>
              </div>
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.executionStateLabel") }}
                </dt>
                <dd>
                  <Badge variant="secondary">{{ execution.state || "-" }}</Badge>
                </dd>
              </div>
              <div class="space-y-0.5">
                <dt class="text-xs text-muted-foreground">
                  {{ t("qualityAgentApprovals.checkLabel") }}
                </dt>
                <dd class="flex flex-wrap items-center gap-1.5">
                  <QualityReferenceNumber :number="execution.checkNumber" />
                  <span class="break-words">{{ checkTitle }}</span>
                </dd>
              </div>
            </dl>

            <div
              v-if="execution.field || execution.from || execution.to"
              class="space-y-1"
            >
              <h3 class="text-xs font-medium text-muted-foreground">
                {{ t("qualityAgentApprovals.valuesLabel") }}
              </h3>
              <p
                class="flex flex-wrap items-center gap-2 rounded-md bg-muted/50 px-3 py-2 font-mono text-xs"
              >
                <span v-if="execution.field" class="break-all">{{ execution.field }}</span>
                <code class="break-all">{{ execution.from || "-" }}</code>
                <span aria-hidden="true">→</span>
                <code class="break-all">{{ execution.to || "-" }}</code>
              </p>
            </div>

            <div class="grid gap-4 sm:grid-cols-3">
              <div
                v-for="group in executionDraftGroups"
                :key="group.key"
                class="space-y-1"
              >
                <h3 class="text-xs font-medium text-muted-foreground">
                  {{ group.label }}
                </h3>
                <p
                  v-if="group.items.length === 0"
                  class="text-xs text-muted-foreground"
                >
                  -
                </p>
                <ul
                  v-else
                  class="space-y-1"
                >
                  <li
                    v-for="draftId in group.items"
                    :key="draftId"
                  >
                    <RouterLink
                      :to="draftRoute(draftId, '')"
                      class="font-mono text-xs text-primary break-all hover:underline"
                    >
                      {{ draftId }}
                    </RouterLink>
                  </li>
                </ul>
              </div>
            </div>
          </CardContent>
        </Card>
      </div>
    </PageState>
  </div>
</template>

<script setup lang="ts">
import { Code } from "@connectrpc/connect";
import { AlertTriangle, ArrowLeft, Loader2, RefreshCcw } from "lucide-vue-next";
import { computed, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink, useRoute } from "vue-router";
import { getQualityAgent } from "@/api/data-quality";
import {
  approveQualityAgentActionApproval,
  denyQualityAgentActionApproval,
  getQualityAgentActionApproval,
  QualityAgentActionApprovalStatus,
} from "@/api/quality-agent-im";
import PageState from "@/components/common/PageState.vue";
import QualityAgentHeader from "@/components/data-quality/QualityAgentHeader.vue";
import QualityReferenceNumber from "@/components/data-quality/QualityReferenceNumber.vue";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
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
import { usePolling } from "@/composables/usePolling";
import { notify } from "@/lib/notify";
import type { QualityAgent } from "@/types/proto-es/v1/data_quality_service_pb";
import type {
  QualityAgentActionApprovalStatus as ApprovalStatus,
  QualityAgentActionApproval,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import { formatDateTime } from "@/utils/datetime";
import { errorCode } from "@/utils/error";
import { guidToRouteParams } from "@/utils/guid";
import {
  qualityAgentActionApprovalStatusKey,
  qualityAgentActionApprovalStatusVariant,
  qualityAgentActionKindKey,
  qualityAgentApprovalName,
  qualityAgentApprovalsRoute,
  qualityAgentCanApproveActionApprovals,
  qualityAgentConversationRoute,
  qualityAgentDraftsRoute,
  qualityAgentName,
} from "@/utils/qualityAgent";

const { t, locale } = useI18n();
const { formatError } = useErrorMessage();
const route = useRoute();

const workspace = computed(() => String(route.params.workspace));
const agentId = computed(() => String(route.params.agentId));
const approvalId = computed(() => String(route.params.approvalId));
const agentName = computed(() =>
  qualityAgentName(workspace.value, agentId.value)
);
const approvalName = computed(() =>
  qualityAgentApprovalName(workspace.value, agentId.value, approvalId.value)
);
const approvalsRoute = computed(() =>
  qualityAgentApprovalsRoute(agentName.value)
);

const agent = ref<QualityAgent>();
const approval = ref<QualityAgentActionApproval>();
const loading = ref(true);
const refreshing = ref(false);
const error = ref("");
const notFound = ref(false);
const agentError = ref("");
const deciding = ref<"" | "approve" | "deny">("");
const decisionError = ref("");

const canApproveActionApprovals = computed(() =>
  qualityAgentCanApproveActionApprovals(agent.value)
);
const showDecisions = computed(
  () =>
    approval.value !== undefined &&
    approval.value.status === QualityAgentActionApprovalStatus.PENDING &&
    approval.value.canDecide &&
    canApproveActionApprovals.value
);
const approvalTitle = computed(() =>
  approval.value === undefined ? "" : t("qualityAgentApprovals.detailTitle")
);
const pageTitle = computed(() =>
  notFound.value
    ? t("qualityAgentApprovals.notFoundTitle")
    : t("qualityAgentApprovals.loadFailed")
);

const plan = computed(() => approval.value?.plan);
const execution = computed(() => approval.value?.executionResult);

const requesterLabel = computed(
  () => approval.value?.requesterName.trim() || approval.value?.requester || "-"
);
const groupLabel = computed(
  () =>
    approval.value?.conversationTitle.trim() ||
    t("qualityAgentApprovals.untitledGroup")
);
const summaryLabel = computed(
  () => approval.value?.summary.trim() || plan.value?.summary.trim() || "-"
);
const riskLabel = computed(
  () => approval.value?.risk.trim() || plan.value?.risk.trim() || ""
);
const impactLabel = computed(() => plan.value?.impact.trim() || "");
const statusReason = computed(() => approval.value?.statusReason.trim() || "");
const errorText = computed(() => approval.value?.error.trim() || "");
const expiresLabel = computed(() =>
  approval.value?.expiresAt
    ? formatDateTime(approval.value.expiresAt, locale.value)
    : "-"
);
const requestedLabel = computed(() =>
  approval.value?.createTime
    ? formatDateTime(approval.value.createTime, locale.value)
    : "-"
);
const decidedByLabel = computed(
  () => approval.value?.decidedByName.trim() || approval.value?.decidedBy || ""
);
const decidedAtLabel = computed(() =>
  approval.value?.decidedAt
    ? formatDateTime(approval.value.decidedAt, locale.value)
    : ""
);
const targetDisplay = computed(
  () => plan.value?.targetDisplay.trim() || plan.value?.target || "-"
);
const caseDisplay = computed(
  () => plan.value?.caseDisplay.trim() || plan.value?.case || "-"
);
const checkTitle = computed(
  () => plan.value?.checkTitle.trim() || plan.value?.check || "-"
);
const fieldLabel = computed(() => plan.value?.field || "-");
const currentValue = computed(() => plan.value?.currentValue ?? "");
const proposedValue = computed(() => plan.value?.proposedValue ?? "");
const plannedDrafts = computed(() => plan.value?.drafts ?? []);

const targetRoute = computed(() => {
  const current = plan.value;
  if (current === undefined || current.target === "") {
    return undefined;
  }
  return {
    name: "DataQualityTarget",
    params: { targetGuid: guidToRouteParams(current.target) },
    query: { metaType: String(current.targetType) },
  };
});

/** A check opens in its target workspace through the citation redirect. */
const checkRoute = computed(() => {
  const check = plan.value?.check;
  if (!check) {
    return undefined;
  }
  return {
    name: "DataQualityRuleRedirect",
    params: { ruleId: check.split("/") },
  };
});

const conversationRoute = computed(() => {
  const current = approval.value;
  if (current === undefined || current.conversation === "") {
    return undefined;
  }
  const target = qualityAgentConversationRoute(
    current.agent || agentName.value,
    current.conversation
  );
  return target.name === "QualityAgentConversation" ? target : undefined;
});

/** Pending approvals open the pending drafts; a decided plan shows all statuses. */
const draftsRoute = computed(() => {
  const current = approval.value;
  if (current === undefined) {
    return undefined;
  }
  const target = current.plan?.target ?? "";
  const status =
    current.status === QualityAgentActionApprovalStatus.PENDING ? "" : "0";
  const targetRouteValue = qualityAgentDraftsRoute(
    agentName.value,
    target,
    status
  );
  return targetRouteValue.name === "QualityAgentDrafts"
    ? targetRouteValue
    : undefined;
});

/** Open one draft in the drafts page, widening its status history on deep link. */
function draftRoute(draftName: string, target: string) {
  const targetRouteValue = qualityAgentDraftsRoute(agentName.value, target);
  if (targetRouteValue.name !== "QualityAgentDrafts") {
    return targetRouteValue;
  }
  return {
    ...targetRouteValue,
    query: { ...targetRouteValue.query, draft: draftName },
  };
}

const statusBanner = computed<
  | { title: string; description: string; variant: "warning" | "destructive" }
  | undefined
>(() => {
  const current = approval.value;
  if (current === undefined) {
    return undefined;
  }
  switch (current.status) {
    case QualityAgentActionApprovalStatus.STALE:
      return {
        title: t("qualityAgentApprovals.bannerStaleTitle"),
        description: t("qualityAgentApprovals.bannerStaleDescription"),
        variant: "destructive",
      };
    case QualityAgentActionApprovalStatus.FAILED:
      return {
        title: t("qualityAgentApprovals.bannerFailedTitle"),
        description: t("qualityAgentApprovals.bannerFailedDescription"),
        variant: "destructive",
      };
    case QualityAgentActionApprovalStatus.EXPIRED:
      return {
        title: t("qualityAgentApprovals.bannerExpiredTitle"),
        description: t("qualityAgentApprovals.bannerExpiredDescription"),
        variant: "warning",
      };
    case QualityAgentActionApprovalStatus.DENIED:
      return {
        title: t("qualityAgentApprovals.bannerDeniedTitle"),
        description: t("qualityAgentApprovals.bannerDeniedDescription"),
        variant: "warning",
      };
    case QualityAgentActionApprovalStatus.CANCELLED:
      return {
        title: t("qualityAgentApprovals.bannerCancelledTitle"),
        description: t("qualityAgentApprovals.bannerCancelledDescription"),
        variant: "warning",
      };
    default:
      return undefined;
  }
});

const executionNumberLabel = computed(() => {
  const number = execution.value?.executionNumber ?? 0n;
  return number > 0n
    ? t("qualityAgentApprovals.executionNumber", { number: Number(number) })
    : "-";
});
const executionRevisionLabel = computed(() => {
  const revision = execution.value?.revision ?? 0;
  return revision > 0
    ? t("qualityAgentApprovals.executionRevision", { revision })
    : "-";
});
const executionDraftGroups = computed(() => {
  const result = execution.value;
  if (result === undefined) {
    return [];
  }
  return [
    {
      key: "adopted",
      label: t("qualityAgentApprovals.executionAdopted"),
      items: result.adoptedDrafts,
    },
    {
      key: "skipped",
      label: t("qualityAgentApprovals.executionSkipped"),
      items: result.skippedDrafts,
    },
    {
      key: "failed",
      label: t("qualityAgentApprovals.executionFailed"),
      items: result.failedDrafts,
    },
  ];
});

const ACTIVE_STATUSES: ReadonlySet<ApprovalStatus> = new Set([
  QualityAgentActionApprovalStatus.PENDING,
  QualityAgentActionApprovalStatus.APPROVED,
  QualityAgentActionApprovalStatus.EXECUTING,
]);

let loadTicket = 0;

async function loadAgent() {
  agentError.value = "";
  try {
    agent.value = await getQualityAgent(agentName.value);
  } catch (err) {
    agentError.value = formatError(err, "qualityAgentApprovals.loadFailed");
  }
}

async function loadApproval(polling = false) {
  const ticket = ++loadTicket;
  if (!polling) {
    loading.value = true;
  }
  try {
    const next = await getQualityAgentActionApproval(approvalName.value);
    if (ticket !== loadTicket) {
      return;
    }
    approval.value = next;
    error.value = "";
    notFound.value = false;
  } catch (err) {
    if (ticket !== loadTicket) {
      return;
    }
    if (errorCode(err) === Code.NotFound) {
      approval.value = undefined;
      notFound.value = true;
      error.value = t("qualityAgentApprovals.notFoundDescription");
      return;
    }
    if (polling) {
      return;
    }
    error.value = formatError(err, "qualityAgentApprovals.loadFailed");
  } finally {
    if (ticket === loadTicket && !polling) {
      loading.value = false;
    }
  }
}

async function initialize() {
  loading.value = true;
  error.value = "";
  notFound.value = false;
  agentError.value = "";
  decisionError.value = "";
  deciding.value = "";
  await Promise.all([loadAgent(), loadApproval()]);
}

async function refreshAll() {
  if (refreshing.value) {
    return;
  }
  refreshing.value = true;
  decisionError.value = "";
  try {
    await Promise.all([loadAgent(), loadApproval()]);
  } finally {
    refreshing.value = false;
  }
}

const statusPolling = usePolling(
  async () => {
    await loadApproval(true);
  },
  {
    intervalMs: 10000,
    shouldContinue: () =>
      approval.value !== undefined &&
      ACTIVE_STATUSES.has(approval.value.status),
    continueOnError: true,
  }
);

watch(
  () => approval.value?.status,
  (status) => {
    if (status !== undefined && ACTIVE_STATUSES.has(status)) {
      statusPolling.start();
    } else {
      statusPolling.stop();
    }
  },
  { immediate: true }
);

async function decide(approve: boolean) {
  const current = approval.value;
  if (
    current === undefined ||
    deciding.value !== "" ||
    current.status !== QualityAgentActionApprovalStatus.PENDING ||
    !current.canDecide ||
    !canApproveActionApprovals.value
  ) {
    return;
  }
  decisionError.value = "";
  deciding.value = approve ? "approve" : "deny";
  try {
    const updated = approve
      ? await approveQualityAgentActionApproval(current.name, current.revision)
      : await denyQualityAgentActionApproval(current.name, current.revision);
    // Invalidate any poll that started before this decision so its older
    // PENDING row cannot replace the state we just received.
    loadTicket += 1;
    const expected = approve
      ? QualityAgentActionApprovalStatus.APPROVED
      : QualityAgentActionApprovalStatus.DENIED;
    if (updated.status !== expected) {
      // Another actor changed or expired the row before the decision; show the
      // returned state and re-read so every control reflects the server's answer.
      approval.value = updated;
      decisionError.value = t("qualityAgentApprovals.noLongerPending");
      await Promise.all([loadApproval(true), loadAgent()]);
      return;
    }
    approval.value = updated;
    notify.success(
      t(
        approve
          ? "qualityAgentApprovals.approved"
          : "qualityAgentApprovals.denied"
      )
    );
    void loadAgent();
  } catch (err) {
    if (errorCode(err) === Code.Aborted) {
      await Promise.all([loadApproval(false), loadAgent()]);
      if (error.value === "") {
        decisionError.value = t("qualityAgentApprovals.conflict");
      }
    } else {
      decisionError.value = formatError(
        err,
        "qualityAgentApprovals.decideFailed"
      );
    }
  } finally {
    deciding.value = "";
  }
}

watch([workspace, agentId, approvalId], () => {
  approval.value = undefined;
  agent.value = undefined;
  error.value = "";
  notFound.value = false;
  decisionError.value = "";
  deciding.value = "";
  void initialize();
});

onMounted(() => void initialize());
</script>
