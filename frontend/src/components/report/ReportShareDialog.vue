<template>
  <Dialog
    :open="open"
    @update:open="onOpenChange"
  >
    <DialogContent class="sm:max-w-lg">
      <DialogHeader>
        <DialogTitle>{{ t("report.sharing.title") }}</DialogTitle>
        <DialogDescription>
          {{ t("report.sharing.description") }}
        </DialogDescription>
      </DialogHeader>

      <div class="space-y-4">
        <Alert
          v-if="error"
          variant="destructive"
        >
          <AlertTriangle class="h-4 w-4" />
          <AlertTitle>{{ t("report.sharing.saveFailed") }}</AlertTitle>
          <AlertDescription class="break-words">
            {{ error }}
          </AlertDescription>
        </Alert>

        <!-- The owner and administrators always keep access, so an empty list is
             the private default rather than an error. -->
        <div class="space-y-2">
          <Label>{{ t("report.sharing.peopleLabel") }}</Label>
          <p
            v-if="selected.length === 0"
            class="text-sm text-muted-foreground"
          >
            {{ t("report.sharing.noMembers") }}
          </p>
          <div
            v-else
            class="flex flex-wrap gap-1.5"
          >
            <div
              v-for="member in selected"
              :key="member.member"
              class="inline-flex max-w-full items-center gap-1.5 rounded-full border bg-muted/40 py-0.5 pl-2.5 pr-1 text-xs"
            >
              <span
                class="truncate"
                :title="memberLabel(member)"
              >
                {{ memberLabel(member) }}
              </span>
              <Badge variant="neutral">
                {{ memberTypeLabel(member.memberType) }}
              </Badge>
              <button
                type="button"
                class="rounded-full p-0.5 text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50"
                :aria-label="
                  t('report.sharing.removeMember', { name: memberLabel(member) })
                "
                :title="
                  t('report.sharing.removeMember', { name: memberLabel(member) })
                "
                :disabled="saving"
                @click="removeMember(member)"
              >
                <X class="h-3 w-3" />
              </button>
            </div>
          </div>
        </div>

        <!-- The directory read is server-side and deliberately email-free: a
             user arrives with a display name only. -->
        <div class="space-y-2">
          <Label for="report-share-search">
            {{ t("report.sharing.searchLabel") }}
          </Label>
          <Input
            id="report-share-search"
            v-model="query"
            type="search"
            autocomplete="off"
            :placeholder="t('report.sharing.searchPlaceholder')"
            :disabled="saving"
            @update:model-value="onSearch"
          />
          <p class="text-xs text-muted-foreground">
            {{ t("report.sharing.searchHint") }}
          </p>

          <p
            v-if="searchError"
            class="text-sm text-destructive"
          >
            {{ searchError }}
          </p>
          <div
            v-else
            class="max-h-48 overflow-y-auto rounded-md border"
          >
            <p
              v-if="visibleCandidates.length === 0"
              class="p-4 text-center text-sm text-muted-foreground"
            >
              {{
                searching
                  ? t("report.sharing.searching")
                  : t("report.sharing.noCandidates")
              }}
            </p>
            <button
              v-for="candidate in visibleCandidates"
              :key="candidate.member"
              type="button"
              class="flex w-full items-center gap-2 border-b px-3 py-2 text-left text-sm last:border-b-0 hover:bg-accent/40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50"
              :disabled="saving"
              @click="addMember(candidate)"
            >
              <span class="min-w-0 flex-1 truncate">
                {{ memberLabel(candidate) }}
              </span>
              <Badge variant="neutral">
                {{ memberTypeLabel(candidate.memberType) }}
              </Badge>
            </button>
          </div>
        </div>

        <!-- Workspace visibility coexists with the member list; it is not the
             other half of a radio choice. -->
        <div class="flex items-start justify-between gap-4 rounded-md border p-3">
          <div class="space-y-1">
            <Label
              for="report-share-workspace-visible"
              class="cursor-pointer"
            >
              {{ t("report.sharing.workspaceVisible") }}
            </Label>
            <p class="text-xs text-muted-foreground">
              {{ t("report.sharing.workspaceVisibleHint") }}
            </p>
          </div>
          <Switch
            id="report-share-workspace-visible"
            v-model:checked="workspaceVisible"
            :aria-label="t('report.sharing.workspaceVisible')"
            :disabled="saving"
          />
        </div>
        <!-- An agent-published report can also be posted, summary and link
             only, to one of its active group chats. This is separate from
             member sharing and never uploads a file. -->
        <div
          v-if="groupShareAllowed"
          class="space-y-3 rounded-md border p-3"
        >
          <div class="space-y-1">
            <Label>{{ t("report.sharing.groupShare.title") }}</Label>
            <p class="text-xs text-muted-foreground">
              {{ t("report.sharing.groupShare.description") }}
            </p>
          </div>

          <p
            v-if="groupConversationsLoading"
            class="text-sm text-muted-foreground"
          >
            {{ t("common.loading") }}
          </p>
          <p
            v-else-if="groupConversationsError"
            class="text-sm break-words text-destructive"
          >
            {{ groupConversationsError }}
          </p>
          <p
            v-else-if="activeGroupConversations.length === 0"
            class="text-sm text-muted-foreground"
          >
            {{ t("report.sharing.groupShare.noGroups") }}
          </p>
          <template v-else>
            <div class="flex flex-wrap items-end gap-2">
              <div class="min-w-0 flex-1 space-y-1">
                <Label for="report-share-group">
                  {{ t("report.sharing.groupShare.groupLabel") }}
                </Label>
                <Select
                  :model-value="selectedGroup"
                  :disabled="groupShareBusy"
                  @update:model-value="onGroupSelected"
                >
                  <SelectTrigger
                    id="report-share-group"
                    class="w-full"
                  >
                    <SelectValue
                      :placeholder="t('report.sharing.groupShare.groupPlaceholder')"
                    />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem
                      v-for="group in activeGroupConversations"
                      :key="group.name"
                      :value="group.name"
                    >
                      {{ conversationLabel(group) }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <Button
                size="sm"
                :disabled="selectedGroup === '' || groupShareBusy"
                :aria-busy="groupShareBusy || undefined"
                @click="shareToGroup"
              >
                <Loader2
                  v-if="groupShareBusy"
                  class="mr-2 h-4 w-4 animate-spin"
                />
                {{
                  groupShareBusy
                    ? t("report.sharing.groupShare.sharing")
                    : t("report.sharing.groupShare.share")
                }}
              </Button>
            </div>
            <p
              v-if="groupShareError"
              class="text-sm break-words text-destructive"
            >
              {{ groupShareError }}
            </p>
            <Alert
              v-if="groupShareResult"
              variant="success"
            >
              <Check class="h-4 w-4" />
              <AlertTitle>
                {{ t("report.sharing.groupShare.sharedTitle") }}
              </AlertTitle>
              <AlertDescription class="space-y-1 break-words">
                <p>
                  {{
                    t("report.sharing.groupShare.sharedDescription", {
                      group: groupShareTargetLabel,
                    })
                  }}
                </p>
                <p v-if="groupShareLink">
                  <a
                    :href="groupShareLink"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="break-all text-primary underline"
                  >
                    {{ groupShareResult.link }}
                  </a>
                </p>
                <p
                  v-else-if="groupShareResult.link"
                  class="break-all"
                >
                  {{ groupShareResult.link }}
                </p>
              </AlertDescription>
            </Alert>
          </template>
        </div>
        <!-- The public link is a separate capability from the member list: it
             is anonymous, so it has its own switch and its own create/rotate/
             revoke calls. Saving the member list never touches it. -->
        <div class="space-y-3 rounded-md border p-3">
          <div class="space-y-1">
            <Label>{{ t("report.sharing.publicLink.title") }}</Label>
            <p class="text-xs text-muted-foreground">
              {{
                publicLinksEnabled
                  ? t("report.sharing.publicLink.description")
                  : t("report.sharing.publicLink.disabled")
              }}
            </p>
          </div>

          <template v-if="publicLinksEnabled">
            <!-- The token is shown once. After the dialog closes it cannot be
                 recovered; the owner sees only the fingerprint. -->
            <div
              v-if="createdURL"
              class="space-y-2"
            >
              <div class="flex gap-2">
                <Input
                  :model-value="createdURL"
                  readonly
                  :aria-label="t('report.sharing.publicLink.title')"
                  @focus="selectCreatedURL"
                />
                <Button
                  variant="outline"
                  @click="copyCreatedURL"
                >
                  {{ t("report.sharing.publicLink.copy") }}
                </Button>
              </div>
              <p class="text-xs text-muted-foreground">
                {{ t("report.sharing.publicLink.shownOnce") }}
              </p>
            </div>

            <div
              v-else-if="liveLink"
              class="space-y-2"
            >
              <p class="text-sm">
                {{
                  t("report.sharing.publicLink.active", {
                    fingerprint: liveLink.fingerprint,
                  })
                }}
              </p>
              <p
                v-if="liveLink.expiresAt"
                class="text-xs text-muted-foreground"
              >
                {{
                  t("report.sharing.publicLink.expiresAt", {
                    time: formatDateTime(liveLink.expiresAt, locale),
                  })
                }}
              </p>
              <div class="flex flex-wrap gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  :disabled="linkBusy"
                  @click="confirmingRotate = true"
                >
                  {{ t("report.sharing.publicLink.rotate") }}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  :disabled="linkBusy"
                  :aria-busy="linkBusy || undefined"
                  @click="revokeLink"
                >
                  <Loader2
                    v-if="linkBusy"
                    class="mr-2 h-4 w-4 animate-spin"
                  />
                  {{ t("report.sharing.publicLink.revoke") }}
                </Button>
              </div>
            </div>

            <div
              v-else
              class="space-y-2"
            >
              <p
                v-if="previousLink !== undefined"
                class="text-xs text-muted-foreground"
              >
                {{
                  t("report.sharing.publicLink.inactive", {
                    fingerprint: previousLink.fingerprint,
                  })
                }}
              </p>
              <div class="flex flex-wrap items-end gap-2">
                <div class="space-y-1">
                  <Label for="report-share-link-expiry">
                    {{ t("report.sharing.publicLink.expiryLabel") }}
                  </Label>
                  <Select v-model="expiry">
                    <SelectTrigger
                      id="report-share-link-expiry"
                      class="w-40"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="option in expiryOptions"
                        :key="option.value"
                        :value="option.value"
                      >
                        {{ t(option.labelKey, { days: option.days ?? "" }) }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <Button
                  size="sm"
                  :disabled="linkBusy"
                  :aria-busy="linkBusy || undefined"
                  @click="createLink"
                >
                  <Loader2
                    v-if="linkBusy"
                    class="mr-2 h-4 w-4 animate-spin"
                  />
                  {{ t("report.sharing.publicLink.create") }}
                </Button>
              </div>
            </div>

            <!-- Rotating invalidates the current link immediately, so it asks
                 for a second click rather than turning one into the other. -->
            <Alert v-if="confirmingRotate">
              <AlertTriangle class="h-4 w-4" />
              <AlertTitle>{{ t("report.sharing.publicLink.rotateTitle") }}</AlertTitle>
              <AlertDescription class="space-y-2">
                <p>{{ t("report.sharing.publicLink.rotateDescription") }}</p>
                <div class="flex gap-2">
                  <Button
                    variant="outline"
                    size="sm"
                    :disabled="linkBusy"
                    @click="confirmingRotate = false"
                  >
                    {{ t("common.cancel") }}
                  </Button>
                  <Button
                    variant="destructive"
                    size="sm"
                    :disabled="linkBusy"
                    @click="createLink"
                  >
                    {{ t("report.sharing.publicLink.rotateConfirm") }}
                  </Button>
                </div>
              </AlertDescription>
            </Alert>

            <p
              v-if="linkError"
              class="text-sm text-destructive"
            >
              {{ linkError }}
            </p>
          </template>
        </div>
      </div>

      <DialogFooter>
        <Button
          variant="outline"
          :disabled="saving"
          @click="close"
        >
          {{ t("common.cancel") }}
        </Button>
        <Button
          :disabled="saving"
          :aria-busy="saving || undefined"
          @click="save"
        >
          <Loader2
            v-if="saving"
            class="mr-2 h-4 w-4 animate-spin"
          />
          {{ saving ? t("report.sharing.saving") : t("common.save") }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code } from "@connectrpc/connect";
import { AlertTriangle, Check, Loader2, X } from "lucide-vue-next";
import { computed, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { getQualityAgent } from "@/api/data-quality";
import {
  listQualityAgentConversations,
  shareQualityAgentReport,
} from "@/api/quality-agent-im";
import {
  createReportShareLink,
  listReportShareCandidates,
  revokeReportShareLink,
  setReportSharing,
} from "@/api/report";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { useDebounced } from "@/composables/useTimers";
import { notify } from "@/lib/notify";
import { QualityAgentConversationBindingStatus } from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  type QualityAgentConversation,
  QualityAgentConversationKind,
  type ShareQualityAgentReportResponse,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import {
  type Report,
  type ReportShare,
  type ReportShareCandidate,
  ReportShareMemberType,
} from "@/types/proto-es/v1/report_service_pb";
import { formatDateTime } from "@/utils/datetime";
import { errorCode } from "@/utils/error";
import { qualityAgentCanApproveActionApprovals } from "@/utils/qualityAgent";
import { publicReportPath } from "@/utils/report";
import { safeExternalUrl } from "@/utils/safeUrl";

/**
 * The owner's sharing editor for one report.
 *
 * The component renders and submits; the host owns whether it is open and
 * receives the report the server answered with, so the page can replace its
 * stale copy without a second read. Saving is one replace: the complete member
 * list plus workspace visibility, never an incremental add or remove.
 */

const SEARCH_DEBOUNCE_MS = 250;
const SEARCH_PAGE_SIZE = 20;

/** The fields a chip needs, shared by a stored share and a search candidate. */
type ShareMember = Pick<ReportShare, "member" | "memberType" | "displayName">;

const props = defineProps<{
  open: boolean;
  report: Report;
}>();

const emit = defineEmits<{
  "update:open": [value: boolean];
  /** The member list was saved and the dialog may close. */
  saved: [report: Report];
  /**
   * The report's sharing state changed in place (a public link was created,
   * rotated or revoked). The dialog stays open: the one-time link URL is only
   * visible here, and closing would lose it for good.
   */
  "report-changed": [report: Report];
}>();

const { t, locale } = useI18n();
const { formatError } = useErrorMessage();

const selected = ref<ShareMember[]>([]);
const workspaceVisible = ref(false);
const expiry = ref("never");
const createdURL = ref("");
const linkBusy = ref(false);
const linkError = ref("");
const confirmingRotate = ref(false);
const query = ref("");
const candidates = ref<ReportShareCandidate[]>([]);
const searching = ref(false);
const searchError = ref("");
const saving = ref(false);
const error = ref("");
const groupConversations = ref<QualityAgentConversation[]>([]);
const groupConversationsLoading = ref(false);
const groupConversationsError = ref("");
const groupShareAllowed = ref(false);
const selectedGroup = ref("");
const groupShareBusy = ref(false);
const groupShareError = ref("");
const groupShareResult = ref<ShareQualityAgentReportResponse>();

/** Discards a search the dialog has moved past, so a slow answer cannot win. */
let searchSeq = 0;
/** Discards a group-chat read the dialog has closed or moved past. */
let groupShareSeq = 0;

const visibleCandidates = computed(() => {
  const chosen = new Set(selected.value.map((member) => member.member));
  return candidates.value.filter((candidate) => !chosen.has(candidate.member));
});

const activeGroupConversations = computed(() =>
  groupConversations.value.filter(
    (conversation) =>
      conversation.kind === QualityAgentConversationKind.GROUP &&
      conversation.binding?.status ===
        QualityAgentConversationBindingStatus.ACTIVE
  )
);

const selectedGroupConversation = computed(() =>
  activeGroupConversations.value.find(
    (conversation) => conversation.name === selectedGroup.value
  )
);

const groupShareLink = computed(() =>
  safeExternalUrl(groupShareResult.value?.link)
);

const groupShareTargetLabel = computed(() => {
  const selectedConversation = selectedGroupConversation.value;
  if (selectedConversation !== undefined) {
    return conversationLabel(selectedConversation);
  }
  const conversation = groupShareResult.value?.conversation ?? "";
  const matched = activeGroupConversations.value.find(
    (candidate) => candidate.name === conversation
  );
  return matched === undefined
    ? conversation || "-"
    : conversationLabel(matched);
});

/** The group's title, or a stable fallback when the room has none. */
function conversationLabel(conversation: QualityAgentConversation): string {
  return (
    conversation.title.trim() || t("report.sharing.groupShare.untitledGroup")
  );
}

async function loadGroupConversations() {
  const seq = ++groupShareSeq;
  groupConversations.value = [];
  groupConversationsError.value = "";
  groupShareAllowed.value = false;
  if (props.report.agent === "") {
    groupConversationsLoading.value = false;
    return;
  }
  groupConversationsLoading.value = true;
  let permissionGranted = false;
  try {
    // Sharing into the agent's group is an owner permission on the agent, not a
    // report-management permission: an administrator or a former owner may open
    // this dialog but cannot share the agent's report.
    const agent = await getQualityAgent(props.report.agent);
    if (
      seq !== groupShareSeq ||
      !qualityAgentCanApproveActionApprovals(agent)
    ) {
      return;
    }
    groupShareAllowed.value = true;
    permissionGranted = true;
    const rows = await listQualityAgentConversations(props.report.agent);
    if (seq === groupShareSeq) {
      groupConversations.value = rows;
    }
  } catch (e: unknown) {
    if (seq !== groupShareSeq) {
      return;
    }
    if (permissionGranted) {
      groupConversationsError.value = formatError(
        e,
        "report.sharing.groupShare.loadFailed"
      );
      return;
    }
    const code = errorCode(e);
    if (code === Code.NotFound || code === Code.PermissionDenied) {
      return;
    }
    groupShareAllowed.value = true;
    groupConversationsError.value = formatError(
      e,
      "report.sharing.groupShare.loadFailed"
    );
  } finally {
    if (seq === groupShareSeq) {
      groupConversationsLoading.value = false;
    }
  }
}

function onGroupSelected(value: unknown) {
  if (typeof value !== "string") {
    return;
  }
  selectedGroup.value = value;
  groupShareError.value = "";
  groupShareResult.value = undefined;
}

async function shareToGroup() {
  const target = selectedGroupConversation.value;
  if (groupShareBusy.value || target === undefined) {
    return;
  }
  const seq = groupShareSeq;
  groupShareBusy.value = true;
  groupShareError.value = "";
  groupShareResult.value = undefined;
  try {
    const result = await shareQualityAgentReport(
      props.report.name,
      target.name
    );
    if (seq !== groupShareSeq) {
      return;
    }
    groupShareResult.value = result;
    notify.success(
      t("report.sharing.groupShare.shared", {
        group: conversationLabel(target),
      })
    );
  } catch (e: unknown) {
    if (seq !== groupShareSeq) {
      return;
    }
    groupShareError.value = formatError(e, "report.sharing.groupShare.failed");
  } finally {
    if (seq === groupShareSeq) {
      groupShareBusy.value = false;
    }
  }
}

const runSearch = useDebounced(
  (term: string) => void search(term),
  SEARCH_DEBOUNCE_MS
);

async function search(term: string) {
  const seq = ++searchSeq;
  searching.value = true;
  searchError.value = "";
  try {
    const result = await listReportShareCandidates({
      query: term,
      pageSize: SEARCH_PAGE_SIZE,
    });
    if (seq === searchSeq) {
      candidates.value = result;
    }
  } catch (e: unknown) {
    if (seq === searchSeq) {
      candidates.value = [];
      searchError.value = formatError(e, "report.sharing.candidatesFailed");
    }
  } finally {
    if (seq === searchSeq) {
      searching.value = false;
    }
  }
}

function onSearch(value: string | number) {
  runSearch(String(value));
}

/** A share row can outlive the account it names; the canonical member is the
 * last honest label then. */
function memberLabel(member: ShareMember): string {
  return member.displayName || member.member;
}

function memberTypeLabel(memberType: ReportShareMemberType): string {
  return t(
    memberType === ReportShareMemberType.GROUP
      ? "report.sharing.memberType.group"
      : "report.sharing.memberType.user"
  );
}

function addMember(candidate: ReportShareCandidate) {
  if (selected.value.some((member) => member.member === candidate.member)) {
    return;
  }
  selected.value.push({
    member: candidate.member,
    memberType: candidate.memberType,
    displayName: candidate.displayName,
  });
}

function removeMember(member: ShareMember) {
  selected.value = selected.value.filter(
    (chosen) => chosen.member !== member.member
  );
}

/** The newest link, when the server returned sharing state at all. */
const linkState = computed(() => props.report.sharing?.link);

/** Whether the workspace switch allows a public link at all. */
const publicLinksEnabled = computed(
  () => props.report.sharing?.publicLinksEnabled ?? false
);

/** A link that currently opens the report. */
const liveLink = computed(() =>
  linkState.value?.exists === true ? linkState.value : undefined
);

/** A revoked or expired link the owner can still identify. */
const previousLink = computed(() =>
  linkState.value !== undefined && linkState.value.exists !== true
    ? linkState.value
    : undefined
);

const expiryOptions = [
  { value: "never", labelKey: "report.sharing.publicLink.expiryNever" },
  { value: "7", labelKey: "report.sharing.publicLink.expiryDays", days: 7 },
  { value: "30", labelKey: "report.sharing.publicLink.expiryDays", days: 30 },
  { value: "90", labelKey: "report.sharing.publicLink.expiryDays", days: 90 },
];

/** An owner-chosen lifetime in days; "never" creates a link without expiry. */
function expiryTimestamp() {
  const days = expiry.value === "never" ? 0 : Number(expiry.value);
  if (days <= 0) {
    return undefined;
  }
  return timestampFromDate(new Date(Date.now() + days * 24 * 60 * 60 * 1000));
}

async function createLink() {
  if (linkBusy.value) {
    return;
  }
  linkBusy.value = true;
  linkError.value = "";
  try {
    const created = await createReportShareLink({
      report: props.report.name,
      expiresAt: expiryTimestamp(),
    });
    createdURL.value =
      typeof window === "undefined"
        ? created.token
        : `${window.location.origin}${publicReportPath(created.token)}`;
    confirmingRotate.value = false;
    emit("report-changed", created.report);
  } catch (e: unknown) {
    linkError.value = formatError(e, "report.sharing.publicLink.createFailed");
  } finally {
    linkBusy.value = false;
  }
}

async function revokeLink() {
  if (linkBusy.value) {
    return;
  }
  linkBusy.value = true;
  linkError.value = "";
  try {
    const updated = await revokeReportShareLink(props.report.name);
    createdURL.value = "";
    emit("report-changed", updated);
    notify.success(t("report.sharing.publicLink.revoked"));
  } catch (e: unknown) {
    linkError.value = formatError(e, "report.sharing.publicLink.revokeFailed");
  } finally {
    linkBusy.value = false;
  }
}

async function copyCreatedURL() {
  try {
    await navigator.clipboard.writeText(createdURL.value);
    notify.success(t("report.sharing.publicLink.copied"));
  } catch {
    notify.error(t("report.sharing.publicLink.copyFailed"));
  }
}

/** Select the whole URL so a failed clipboard write is still copyable by hand. */
function selectCreatedURL(event: FocusEvent) {
  (event.target as HTMLInputElement | null)?.select();
}

function close() {
  emit("update:open", false);
}

function onOpenChange(value: boolean) {
  if (value) {
    return;
  }
  close();
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) {
      // A search typed just before closing must not land on the next open's
      // empty query and replace its candidates.
      runSearch.cancel();
      // A group-chat read from this open may not repopulate the next open.
      groupShareSeq += 1;
      groupConversationsLoading.value = false;
      return;
    }
    // Every open starts from the stored sharing and a clean search, never from
    // what the previous open searched or selected.
    selected.value = (props.report.sharing?.shares ?? []).map((share) => ({
      member: share.member,
      memberType: share.memberType,
      displayName: share.displayName,
    }));
    workspaceVisible.value = props.report.sharing?.workspaceVisible ?? false;
    query.value = "";
    candidates.value = [];
    searchError.value = "";
    error.value = "";
    saving.value = false;
    expiry.value = "never";
    createdURL.value = "";
    linkBusy.value = false;
    linkError.value = "";
    confirmingRotate.value = false;
    selectedGroup.value = "";
    groupConversations.value = [];
    groupConversationsError.value = "";
    groupConversationsLoading.value = false;
    groupShareBusy.value = false;
    groupShareError.value = "";
    groupShareResult.value = undefined;
    void search("");
    void loadGroupConversations();
  },
  { immediate: true }
);

watch(
  () => props.report.agent,
  () => {
    if (!props.open) {
      return;
    }
    selectedGroup.value = "";
    groupShareError.value = "";
    groupShareResult.value = undefined;
    void loadGroupConversations();
  }
);

async function save() {
  if (saving.value) {
    return;
  }
  saving.value = true;
  error.value = "";
  try {
    const saved = await setReportSharing({
      report: props.report.name,
      members: selected.value.map((member) => member.member),
      workspaceVisible: workspaceVisible.value,
    });
    emit("saved", saved);
    emit("update:open", false);
  } catch (e: unknown) {
    error.value = formatError(e, "report.sharing.saveFailed");
  } finally {
    saving.value = false;
  }
}
</script>
