<template>
  <aside class="flex min-h-0 flex-col rounded-lg border bg-card">
    <header class="flex items-center justify-between gap-2 border-b px-3 py-2">
      <div class="min-w-0">
        <h2 class="truncate text-sm font-semibold">
          {{ t("report.comments.title") }}
        </h2>
        <p class="text-xs text-muted-foreground">
          {{
            total !== undefined && total > comments.length
              ? t("report.comments.countOf", {
                  loaded: comments.length,
                  total,
                })
              : t("report.comments.count", { count: comments.length })
          }}
        </p>
      </div>
      <div class="inline-flex items-center rounded-full border p-0.5">
        <button
          v-for="option in filterOptions"
          :key="option.value"
          type="button"
          class="rounded-full px-2 py-0.5 text-xs transition-colors"
          :class="
            filter === option.value
              ? 'bg-primary text-primary-foreground'
              : 'text-muted-foreground hover:text-foreground'
          "
          :aria-pressed="filter === option.value"
          @click="setFilter(option.value)"
        >
          {{ t(option.labelKey) }}
        </button>
      </div>
    </header>

    <div class="min-h-0 flex-1 space-y-2 overflow-y-auto p-3">
      <p
        v-if="canComment && pendingQuote === undefined && replyTo === undefined"
        class="rounded-md border border-dashed px-2 py-1.5 text-xs text-muted-foreground"
      >
        {{ t("report.comments.selectHint") }}
      </p>
      <p
        v-if="!canComment"
        class="rounded-md bg-muted/50 px-2 py-1.5 text-xs text-muted-foreground"
      >
        {{ t("report.comments.disabled") }}
      </p>

      <div
        v-if="pendingQuote !== undefined || replyTo !== undefined"
        class="rounded-lg border bg-muted/40 p-2"
      >
        <div class="flex items-start justify-between gap-2">
          <p class="min-w-0 text-xs text-muted-foreground">
            <span class="mr-1 font-medium text-foreground">
              {{
                replyTo === undefined
                  ? t("report.comments.newThread")
                  : t("report.comments.replyingTo", {
                      name: replyTo.authorDisplayName || replyTo.author,
                    })
              }}
            </span>
            <span
              v-if="replyTo === undefined"
              class="line-clamp-2 break-words"
            >"{{ pendingQuote }}"</span>
          </p>
          <button
            type="button"
            class="shrink-0 rounded p-0.5 text-muted-foreground hover:text-foreground"
            :aria-label="t('report.comments.cancelDraft')"
            @click="cancelDraft"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>
        <textarea
          v-model="body"
          rows="3"
          class="mt-2 w-full resize-none rounded-md border border-input bg-background px-2 py-1.5 text-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          :aria-label="t('report.comments.composerLabel')"
          :placeholder="t('report.comments.composerPlaceholder')"
          :disabled="busy"
          @keydown.enter.ctrl.prevent="submit"
          @keydown.enter.meta.prevent="submit"
        />
        <div class="mt-1 flex items-center justify-between gap-2">
          <p class="text-[11px] text-muted-foreground">
            {{ t("report.comments.sendHint") }}
          </p>
          <Button
            size="sm"
            :disabled="busy || body.trim() === ''"
            @click="submit"
          >
            {{ t("report.comments.send") }}
          </Button>
        </div>
      </div>

      <p
        v-if="error"
        class="rounded-md border border-destructive/30 bg-destructive/10 px-2 py-1.5 text-xs text-destructive"
      >
        {{ error }}
      </p>

      <div
        v-if="loading && comments.length === 0"
        class="flex justify-center py-6"
      >
        <AppLoading />
      </div>
      <p
        v-else-if="roots.length === 0 && !loading"
        class="py-6 text-center text-xs text-muted-foreground"
      >
        {{ t("report.comments.empty") }}
      </p>

      <div
        v-else
        class="space-y-2"
        aria-live="polite"
      >
        <div
          v-for="root in roots"
          :key="root.name"
          class="space-y-2"
        >
          <ReportCommentCard
            :comment="root"
            :busy="busy"
            @reply="startReply"
            @edit="(comment, body, done) => emit('edit', comment, body, done)"
            @delete="(comment) => emit('delete', comment)"
            @resolve="(comment, resolved) => emit('resolve', comment, resolved)"
            @locate="(comment) => emit('locate', comment)"
          />
          <div
            v-for="reply in repliesOf(root)"
            :key="reply.name"
            class="ml-4"
          >
            <ReportCommentCard
              :comment="reply"
              :root="root"
              :busy="busy"
              @reply="startReply"
              @edit="(comment, body, done) => emit('edit', comment, body, done)"
              @delete="(comment) => emit('delete', comment)"
              @resolve="(comment, resolved) => emit('resolve', comment, resolved)"
              @locate="(comment) => emit('locate', comment)"
            />
          </div>
        </div>
      </div>

      <Button
        v-if="hasMore"
        variant="outline"
        size="sm"
        class="w-full"
        :disabled="loading"
        @click="emit('loadMore')"
      >
        {{ t("report.comments.loadMore") }}
      </Button>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { X } from "lucide-vue-next";
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import AppLoading from "@/components/common/AppLoading.vue";
import ReportCommentCard from "@/components/report/ReportCommentCard.vue";
import { Button } from "@/components/ui/button";
import type { ReportComment } from "@/types/proto-es/v1/report_service_pb";

/**
 * The comment rail of one report: the thread list, its filter and the composer.
 *
 * v1 only writes anchored comments, so the composer appears once a selection (or
 * a reply target) exists; there is no whole-document comment box. The host owns
 * the API calls and the anchor, and calls the exposed reset after a successful
 * write, so a failed send keeps the draft.
 */

export type ReportCommentFilter = "open" | "all";

const props = defineProps<{
  comments: ReportComment[];
  loading?: boolean;
  error?: string;
  hasMore?: boolean;
  /** The report's total comment count, when it is larger than the loaded page. */
  total?: number;
  canComment?: boolean;
  /** The pending selection's quote, when one is waiting for a composer. */
  pendingQuote?: string;
  busy?: boolean;
  /**
   * Whether closed threads are shown. The host owns it so a remounted rail (the
   * drawer closing, a desktop↔mobile resize) cannot disagree with the filter the
   * host queried with.
   */
  showResolved?: boolean;
}>();

const emit = defineEmits<{
  create: [body: string];
  reply: [body: string, replyTo: string];
  edit: [comment: ReportComment, body: string, done: (saved: boolean) => void];
  delete: [comment: ReportComment];
  resolve: [comment: ReportComment, resolved: boolean];
  locate: [comment: ReportComment];
  loadMore: [];
  filterChange: [includeResolved: boolean];
  cancelPending: [];
}>();

const { t } = useI18n();

const filter = computed<ReportCommentFilter>(() =>
  props.showResolved === true ? "all" : "open"
);
const body = ref("");
const replyTo = ref<ReportComment>();

const filterOptions: Array<{
  value: ReportCommentFilter;
  labelKey: string;
}> = [
  { value: "open", labelKey: "report.comments.filterOpen" },
  { value: "all", labelKey: "report.comments.filterAll" },
];

const roots = computed(() =>
  props.comments.filter((comment) => comment.parent === "")
);

function repliesOf(root: ReportComment): ReportComment[] {
  return props.comments.filter((comment) => comment.parent === root.name);
}

function setFilter(value: ReportCommentFilter): void {
  if (filter.value === value) {
    return;
  }
  emit("filterChange", value === "all");
}

function startReply(comment: ReportComment): void {
  replyTo.value = comment;
}

function cancelDraft(): void {
  body.value = "";
  replyTo.value = undefined;
  emit("cancelPending");
}

function submit(): void {
  const text = body.value.trim();
  if (text === "") {
    return;
  }
  if (replyTo.value !== undefined) {
    emit("reply", text, replyTo.value.name);
    return;
  }
  emit("create", text);
}

/** Called by the host after a successful write. */
function resetComposer(): void {
  body.value = "";
  replyTo.value = undefined;
}

/**
 * Whether the composer holds something the reader would lose if the rail
 * unmounted: typed prose or an open reply target. The host keeps the mobile
 * drawer open rather than dropping it.
 */
function hasDraft(): boolean {
  return body.value.trim() !== "" || replyTo.value !== undefined;
}

defineExpose({ resetComposer, hasDraft });
</script>
