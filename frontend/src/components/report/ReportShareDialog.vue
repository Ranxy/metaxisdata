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
import { AlertTriangle, Loader2, X } from "lucide-vue-next";
import { computed, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { listReportShareCandidates, setReportSharing } from "@/api/report";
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
import { Switch } from "@/components/ui/switch";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { useDebounced } from "@/composables/useTimers";
import type {
  Report,
  ReportShare,
  ReportShareCandidate,
} from "@/types/proto-es/v1/report_service_pb";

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
  saved: [report: Report];
}>();

const { t } = useI18n();
const { formatError } = useErrorMessage();

const selected = ref<ShareMember[]>([]);
const workspaceVisible = ref(false);
const query = ref("");
const candidates = ref<ReportShareCandidate[]>([]);
const searching = ref(false);
const searchError = ref("");
const saving = ref(false);
const error = ref("");

/** Discards a search the dialog has moved past, so a slow answer cannot win. */
let searchSeq = 0;

const visibleCandidates = computed(() => {
  const chosen = new Set(selected.value.map((member) => member.member));
  return candidates.value.filter((candidate) => !chosen.has(candidate.member));
});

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

function memberTypeLabel(memberType: string): string {
  return t(
    memberType === "GROUP"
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
    void search("");
  },
  { immediate: true }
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
