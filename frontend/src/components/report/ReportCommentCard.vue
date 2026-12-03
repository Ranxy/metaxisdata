<template>
  <div
    :id="anchorId"
    class="scroll-mt-24 rounded-lg border bg-card p-3 text-sm"
    :class="{ 'bg-muted/40': isReply }"
  >
    <div class="flex items-start justify-between gap-2">
      <div class="min-w-0">
        <p class="truncate font-medium">
          {{ authorLabel }}
        </p>
        <p class="text-xs text-muted-foreground">
          <span v-if="comment.createTime">
            {{ formatRelativeTime(comment.createTime, locale) }}
          </span>
          <span
            v-if="comment.edited"
            class="ml-1"
          >· {{ t("report.comments.edited") }}</span>
        </p>
      </div>
      <Badge
        v-if="comment.resolved && !isReply"
        variant="secondary"
        class="shrink-0"
      >
        {{ t("report.comments.resolved") }}
      </Badge>
    </div>

    <button
      v-if="showQuote"
      type="button"
      class="mt-2 block w-full rounded-md border-l-2 border-primary/50 bg-muted/60 px-2 py-1 text-left text-xs text-muted-foreground transition-colors hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      :title="t('report.comments.locate')"
      @click="emit('locate', comment)"
    >
      <span class="line-clamp-2 break-words">{{ quotedText }}</span>
    </button>

    <template v-if="editing">
      <textarea
        v-model="draft"
        rows="3"
        class="mt-2 w-full resize-none rounded-md border border-input bg-background px-3 py-2 text-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        :aria-label="t('report.comments.editLabel')"
        @keydown.esc.prevent="cancelEdit"
      />
      <div class="mt-2 flex justify-end gap-2">
        <Button
          variant="ghost"
          size="sm"
          :disabled="busy"
          @click="cancelEdit"
        >
          {{ t("common.cancel") }}
        </Button>
        <Button
          size="sm"
          :disabled="busy || draft.trim() === ''"
          @click="saveEdit"
        >
          {{ t("common.save") }}
        </Button>
      </div>
    </template>
    <p
      v-else
      class="mt-2 whitespace-pre-wrap break-words"
    >
      {{ comment.messageBody }}
    </p>

    <div class="mt-2 flex flex-wrap items-center gap-1">
      <Button
        v-for="action in actions"
        :key="action.key"
        variant="ghost"
        size="sm"
        class="h-7 px-2 text-xs text-muted-foreground hover:text-foreground"
        :disabled="busy"
        @click="action.run"
      >
        {{ t(action.labelKey) }}
      </Button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { ReportComment } from "@/types/proto-es/v1/report_service_pb";
import { formatRelativeTime } from "@/utils/datetime";
import { reportCommentAnchorId, reportCommentViewerCan } from "@/utils/report";

/**
 * One comment card. The actions are read from the server's per-comment
 * viewer_permissions, so the client never infers authorship or ownership. A
 * reply hides the thread-level actions (resolve) and the anchor chip, which
 * belongs to its root.
 */

const props = defineProps<{
  comment: ReportComment;
  /** The thread root, for a reply; undefined for a root. */
  root?: ReportComment;
  busy?: boolean;
}>();

const emit = defineEmits<{
  reply: [comment: ReportComment];
  edit: [comment: ReportComment, body: string, done: (saved: boolean) => void];
  delete: [comment: ReportComment];
  resolve: [comment: ReportComment, resolved: boolean];
  locate: [comment: ReportComment];
}>();

const { t, locale } = useI18n();

const editing = ref(false);
const draft = ref("");

const isReply = computed(() => props.comment.parent !== "");

const authorLabel = computed(
  () => props.comment.authorDisplayName || props.comment.author
);

/** The anchor lives on the root, so a reply shows its root's quote. */
const quoteSource = computed(() =>
  isReply.value ? props.root : props.comment
);

const quotedText = computed(
  () => quoteSource.value?.quotedText || quoteSource.value?.anchor?.quote || ""
);

const showQuote = computed(() => !isReply.value && quotedText.value !== "");

const anchorId = computed(() => reportCommentAnchorId(props.comment.name));

interface CardAction {
  key: string;
  labelKey: string;
  run: () => void;
}

const actions = computed<CardAction[]>(() => {
  const list: CardAction[] = [];
  if (reportCommentViewerCan(props.comment, "comment") && !isReply.value) {
    list.push({
      key: "reply",
      labelKey: "report.comments.reply",
      run: () => emit("reply", props.comment),
    });
  }
  if (reportCommentViewerCan(props.comment, "edit")) {
    list.push({
      key: "edit",
      labelKey: "report.comments.edit",
      run: () => {
        draft.value = props.comment.messageBody;
        editing.value = true;
      },
    });
  }
  if (reportCommentViewerCan(props.comment, "resolve") && !isReply.value) {
    list.push({
      key: "resolve",
      labelKey: props.comment.resolved
        ? "report.comments.reopen"
        : "report.comments.resolve",
      run: () => emit("resolve", props.comment, !props.comment.resolved),
    });
  }
  if (reportCommentViewerCan(props.comment, "delete")) {
    list.push({
      key: "delete",
      labelKey: "report.comments.delete",
      run: () => emit("delete", props.comment),
    });
  }
  return list;
});

function cancelEdit(): void {
  editing.value = false;
  draft.value = "";
}

function saveEdit(): void {
  const body = draft.value.trim();
  if (body === "") {
    return;
  }
  // Stay in edit mode until the host confirms the write: a failed save must not
  // throw the reader's draft away.
  emit("edit", props.comment, body, (saved) => {
    if (saved) {
      editing.value = false;
      draft.value = "";
    }
  });
}
</script>
