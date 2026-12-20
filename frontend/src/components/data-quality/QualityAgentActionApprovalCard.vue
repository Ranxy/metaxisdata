<template>
  <div class="rounded-lg border bg-card px-3 py-3 text-sm">
    <div class="flex flex-wrap items-center gap-2">
      <Badge variant="secondary">
        {{ t(qualityAgentActionKindKey(approval.action)) }}
      </Badge>
      <Badge :variant="qualityAgentActionApprovalStatusVariant(approval.status)">
        {{ t(qualityAgentActionApprovalStatusKey(approval.status)) }}
      </Badge>
      <span
        v-if="approval.expiresAt"
        class="ml-auto text-xs text-muted-foreground"
      >
        {{
          t("qualityAgentApprovals.expiresAt", {
            time: formatDateTime(approval.expiresAt, locale),
          })
        }}
      </span>
    </div>

    <p class="mt-2 font-medium break-words">
      {{ summary }}
    </p>
    <p
      v-if="targetLabel || checkLabel"
      class="mt-1 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground"
    >
      <span
        v-if="targetLabel"
        class="min-w-0 truncate font-mono"
        :title="targetLabel"
      >
        {{ targetLabel }}
      </span>
      <span v-if="targetLabel && checkLabel">·</span>
      <span
        v-if="checkLabel"
        class="flex min-w-0 items-center gap-1"
        :title="checkLabel"
      >
        <QualityReferenceNumber :number="approval.plan?.checkNumber ?? 0" />
        <span class="truncate">{{ checkLabel }}</span>
      </span>
    </p>

    <dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-2 gap-y-1 text-xs">
      <dt class="text-muted-foreground">
        {{ t("qualityAgentApprovals.requester") }}
      </dt>
      <dd class="min-w-0 truncate">
        {{ requesterLabel }}
      </dd>
      <dt class="text-muted-foreground">
        {{ t("qualityAgentApprovals.sourceGroup") }}
      </dt>
      <dd class="min-w-0 truncate">
        {{ groupTitle }}
      </dd>
    </dl>

    <p
      v-if="approval.error"
      class="mt-2 text-xs break-words text-destructive"
    >
      {{ approval.error }}
    </p>

    <div class="mt-3 flex flex-wrap items-center justify-end gap-2 border-t pt-3">
      <Button
        variant="ghost"
        size="sm"
        as-child
      >
        <RouterLink :to="detailRoute">
          {{ t("qualityAgentApprovals.viewDetails") }}
        </RouterLink>
      </Button>
      <template v-if="showDecisions">
        <Button
          variant="outline"
          size="sm"
          :disabled="busy"
          :aria-busy="busy && pendingDecision === 'deny' ? 'true' : undefined"
          @click="emit('deny', approval)"
        >
          <Loader2
            v-if="busy && pendingDecision === 'deny'"
            class="mr-2 h-4 w-4 animate-spin"
          />
          {{
            busy && pendingDecision === "deny"
              ? t("qualityAgentApprovals.denying")
              : t("qualityAgentApprovals.deny")
          }}
        </Button>
        <Button
          size="sm"
          :disabled="busy"
          :aria-busy="busy && pendingDecision === 'approve' ? 'true' : undefined"
          @click="emit('approve', approval)"
        >
          <Loader2
            v-if="busy && pendingDecision === 'approve'"
            class="mr-2 h-4 w-4 animate-spin"
          />
          {{
            busy && pendingDecision === "approve"
              ? t("qualityAgentApprovals.approving")
              : t("qualityAgentApprovals.approve")
          }}
        </Button>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Loader2 } from "lucide-vue-next";
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink } from "vue-router";
import QualityReferenceNumber from "@/components/data-quality/QualityReferenceNumber.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  type QualityAgentActionApproval,
  QualityAgentActionApprovalStatus,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import { formatDateTime } from "@/utils/datetime";
import {
  qualityAgentActionApprovalStatusKey,
  qualityAgentActionApprovalStatusVariant,
  qualityAgentActionKindKey,
  qualityAgentApprovalRoute,
} from "@/utils/qualityAgent";

/**
 * One frozen action plan as the owner meets it on the agent home and the
 * approvals list. It is deliberately separate from QualityAgentAskCard: an
 * action approval is a group member's request to run a frozen plan, not the
 * older approval-kind ask about adopting pending drafts.
 */
const props = withDefaults(
  defineProps<{
    approval: QualityAgentActionApproval;
    /** The server's page-level permission; the row's own canDecide still applies. */
    canApprove?: boolean;
    busy?: boolean;
    /** Which decision is in flight, so that button reads as busy. */
    pendingDecision?: "" | "approve" | "deny";
  }>(),
  { canApprove: false, busy: false, pendingDecision: "" }
);

const emit = defineEmits<{
  approve: [approval: QualityAgentActionApproval];
  deny: [approval: QualityAgentActionApproval];
}>();

const { t, locale } = useI18n();

const showDecisions = computed(
  () =>
    props.canApprove &&
    props.approval.canDecide &&
    props.approval.status === QualityAgentActionApprovalStatus.PENDING
);

const summary = computed(
  () =>
    props.approval.summary.trim() || props.approval.plan?.summary.trim() || "-"
);
const requesterLabel = computed(
  () => props.approval.requesterName || props.approval.requester || "-"
);
const groupTitle = computed(
  () =>
    props.approval.conversationTitle.trim() ||
    t("qualityAgentApprovals.untitledGroup")
);
const targetLabel = computed(
  () =>
    props.approval.plan?.targetDisplay.trim() ||
    props.approval.plan?.target.trim() ||
    ""
);
const checkLabel = computed(
  () =>
    props.approval.plan?.checkTitle.trim() || props.approval.plan?.check || ""
);
const detailRoute = computed(() =>
  qualityAgentApprovalRoute(props.approval.agent, props.approval.name)
);
</script>
