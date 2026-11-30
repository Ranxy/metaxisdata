<template>
  <!-- Rows carry their own spacing as padding, never as a gap or margin between
       siblings: the windowed renderer sums measured row heights to place a
       placeholder, and a gap outside the measured box would make that sum drift
       by a dozen pixels per row. -->
  <div>
    <template
      v-for="(row, index) in rows"
      :key="row.id"
    >
      <!-- A row outside the mounted window keeps only its measured height; the
           renderer's placeholders keep the scroll geometry continuous. -->
      <div
        v-if="isPlaceholder(index)"
        :style="{ height: `${windowed.heightOf(row.id)}px` }"
        aria-hidden="true"
      />

      <div
        v-else-if="row.kind === 'wake'"
        :ref="binderFor(row)"
        :class="index > 0 ? 'border-t pt-4 pb-2' : 'pb-2'"
      >
        <div class="flex flex-wrap items-center gap-2">
          <Badge variant="outline">
            {{
              row.group.wake === 0
                ? t("qualityAgent.wakeSystem")
                : t("qualityAgent.wake", { wake: row.group.wake })
            }}
          </Badge>
          <span
            v-if="row.group.startTime"
            class="text-xs text-muted-foreground"
            :title="formatDateTime(row.group.startTime, locale)"
          >
            {{ formatRelativeTime(row.group.startTime, locale) }}
          </span>
          <Badge
            v-if="row.group.origin !== QualityAgentMessageOrigin.UNSPECIFIED"
            variant="secondary"
          >
            {{ t(agentMessageOriginKey(row.group.origin)) }}
          </Badge>
        </div>
        <p
          v-if="row.group.summary"
          class="mt-2 rounded-md bg-muted/40 px-3 py-1.5 text-xs text-muted-foreground"
        >
          {{ row.group.summary }}
        </p>
      </div>

      <!-- The runner writes one note per model turn; they are bookkeeping, so a
           wake's whole log folds into one disclosure instead of a row each. -->
      <div
        v-else-if="row.kind === 'notes'"
        :ref="binderFor(row)"
        class="pb-3"
      >
        <Collapsible class="rounded-md border border-dashed">
          <CollapsibleTrigger
            class="flex w-full items-start justify-between gap-2 px-3 py-2 text-left text-xs text-muted-foreground hover:bg-accent/40"
          >
            <div class="min-w-0">
              <span class="font-medium">
                {{ t("qualityAgent.runnerNotes", { count: row.notes.length }) }}
              </span>
              <span class="block truncate">{{ notesPreview(row.notes) }}</span>
            </div>
            <ChevronDown class="mt-0.5 h-4 w-4 shrink-0" />
          </CollapsibleTrigger>
          <CollapsibleContent class="border-t px-3 py-2">
            <pre
              v-for="note in row.notes"
              :key="note.seq.toString()"
              class="max-h-64 overflow-auto whitespace-pre-wrap break-words font-mono text-[11px] text-muted-foreground"
            >{{ note.content }}</pre>
          </CollapsibleContent>
        </Collapsible>
      </div>

      <div
        v-else
        :ref="binderFor(row)"
        :data-seq="row.message.seq.toString()"
        :class="[
          'pb-3',
          isNew(row) ? 'border-l-2 border-primary/40 pl-3 -ml-3' : '',
        ]"
      >
        <!-- Where this visit began: the first message the reader had not read. -->
        <div
          v-if="dividerIndex === index"
          class="mb-3 flex items-center gap-3"
          role="separator"
        >
          <span class="h-px flex-1 bg-primary/40" />
          <span class="rounded-full bg-primary/10 px-2.5 py-0.5 text-[11px] font-medium text-primary">
            {{ t("qualityAgent.newMessagesDivider") }}
          </span>
          <span class="h-px flex-1 bg-primary/40" />
        </div>

        <!-- The system prompt is fixed boilerplate; it stays folded. -->
        <Collapsible
          v-if="row.message.role === QualityAgentMessageRole.SYSTEM"
          class="rounded-md border"
        >
          <CollapsibleTrigger
            class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs text-muted-foreground hover:bg-accent/40"
          >
            <span class="font-medium">
              {{ t(agentMessageRoleKey(row.message.role)) }}
            </span>
            <ChevronDown class="h-4 w-4" />
          </CollapsibleTrigger>
          <CollapsibleContent class="border-t px-3 py-2">
            <pre
              class="max-h-64 overflow-auto whitespace-pre-wrap break-words font-mono text-[11px]"
            >{{ row.message.content }}</pre>
          </CollapsibleContent>
        </Collapsible>

        <!-- A person's question, an event the runner injected, or the wake note. -->
        <div
          v-else-if="row.message.role === QualityAgentMessageRole.USER"
          :class="userMessageClass(row.message)"
        >
          <div class="flex flex-wrap items-center gap-2">
            <Badge
              v-if="row.message.origin !== QualityAgentMessageOrigin.UNSPECIFIED"
              :variant="row.message.origin === QualityAgentMessageOrigin.EVENT ? 'warning' : 'secondary'"
            >
              {{ t(agentMessageOriginKey(row.message.origin)) }}
            </Badge>
            <!-- An event's reference is the execution it is about; the runner
                 stores it short (`qualityExecutions/123`), so the link needs the
                 session's workspace to become a Get-able resource name. -->
            <RouterLink
              v-if="row.message.reference && executionReference(row.message)"
              :to="executionReference(row.message)!.route"
              class="text-[11px] font-medium text-primary hover:underline"
            >
              {{
                t("qualityAgent.eventExecution", {
                  id: executionReference(row.message)!.id,
                })
              }}
            </RouterLink>
            <span
              v-else-if="row.message.reference"
              class="break-all font-mono text-[11px] text-muted-foreground"
            >
              {{ row.message.reference }}
            </span>
            <span
              v-if="row.message.createTime"
              class="text-[11px] text-muted-foreground"
              :title="formatDateTime(row.message.createTime, locale)"
            >
              {{ formatRelativeTime(row.message.createTime, locale) }}
            </span>
          </div>
          <p class="mt-1.5 whitespace-pre-wrap break-words text-sm">
            {{ row.message.content }}
          </p>
        </div>

        <div
          v-else-if="row.message.role === QualityAgentMessageRole.ASSISTANT"
          class="space-y-2"
        >
          <Collapsible
            v-if="row.message.reasoning.trim()"
            class="rounded-md border bg-muted/20"
          >
            <CollapsibleTrigger
              class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs text-muted-foreground hover:bg-accent/40"
            >
              <span class="inline-flex items-center gap-1.5 font-medium">
                <Brain class="h-4 w-4" />
                {{ t("qualityAgent.thinking") }}
              </span>
              <ChevronDown class="h-4 w-4" />
            </CollapsibleTrigger>
            <CollapsibleContent class="border-t px-3 py-2">
              <p class="mb-1 text-[11px] text-muted-foreground">
                {{ t("qualityAgent.thinkingHint") }}
              </p>
              <pre
                class="max-h-64 overflow-auto whitespace-pre-wrap break-words font-mono text-[11px] text-muted-foreground"
              >{{ row.message.reasoning }}</pre>
            </CollapsibleContent>
          </Collapsible>
          <AsyncMarkdown
            v-if="row.message.content"
            mode="chat"
            :content="row.message.content"
            final
          />
          <QualityAgentFileList
            v-if="row.message.attachments.length > 0"
            :files="row.message.attachments"
          />
          <QualityAgentToolCall
            v-for="call in row.message.toolCalls"
            :key="call.id"
            :call="call"
            :result="toolResultForCall(row.group.messages, call.id)"
          />
        </div>

        <!-- A result whose call row is missing still shows; the card says so. -->
        <QualityAgentToolCall
          v-else-if="row.message.role === QualityAgentMessageRole.TOOL"
          :result="row.message"
        />

        <!-- A compaction checkpoint replaces the covered messages in the model
             context; the UI keeps the original rows visible above it. -->
        <Collapsible
          v-else-if="row.message.role === QualityAgentMessageRole.COMPACTION"
          class="rounded-md border"
        >
          <CollapsibleTrigger
            class="flex w-full items-start justify-between gap-2 bg-muted/30 px-3 py-2 text-left text-xs hover:bg-accent/40"
          >
            <div class="min-w-0">
              <span class="font-medium">
                {{ t(agentMessageRoleKey(row.message.role)) }}
              </span>
              <span class="block text-muted-foreground">
                {{ t("qualityAgent.historyCompactedHint") }}
              </span>
            </div>
            <ChevronDown class="mt-0.5 h-4 w-4 shrink-0" />
          </CollapsibleTrigger>
          <CollapsibleContent class="border-t px-3 py-2">
            <pre
              class="max-h-64 overflow-auto whitespace-pre-wrap break-words text-xs"
            >{{ row.message.content }}</pre>
          </CollapsibleContent>
        </Collapsible>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { Brain, ChevronDown } from "lucide-vue-next";
import {
  type ComponentPublicInstance,
  computed,
  onBeforeUnmount,
  watch,
} from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink } from "vue-router";
import { AsyncMarkdown } from "@/components/common/AsyncMarkdown";
import QualityAgentFileList from "@/components/data-quality/QualityAgentFileList.vue";
import QualityAgentToolCall from "@/components/data-quality/QualityAgentToolCall.vue";
import { Badge } from "@/components/ui/badge";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import type { WindowedRows } from "@/composables/useWindowedRows";
import {
  QualityAgentMessageOrigin,
  QualityAgentMessageRole,
  type QualityAgentSessionMessage,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { formatDateTime, formatRelativeTime } from "@/utils/datetime";
import {
  type AgentEventExecutionReference,
  agentEventExecutionReference,
  agentMessageOriginKey,
  agentMessageRoleKey,
  toolResultForCall,
  truncateText,
} from "@/utils/qualityAgentSession";
import type {
  AgentTranscriptMessageRow,
  AgentTranscriptRow,
} from "@/utils/qualityAgentTranscript";

/**
 * A target work session's transcript as flat, windowed rows.
 *
 * The page owns the scroll pane and passes in its windowed renderer; this
 * component only decides what a mounted row looks like. Rows outside the window
 * are height-only placeholders, so a multi-thousand-message history keeps a
 * bounded DOM. A wake's runner notes fold into one disclosure, and the message
 * the reader had not read yet is marked once per visit — that is where the
 * "new messages" line sits and which rows stay tinted until they catch up.
 *
 * Every payload is rendered as text in a `<pre>` — never as HTML — and pairing a
 * tool call with its result tolerates a missing result.
 */

const props = defineProps<{
  rows: AgentTranscriptRow[];
  /** The page's windowed row renderer; a row outside its range is a placeholder. */
  windowed: WindowedRows;
  /** The transcript's scroll container, the visibility observer's root. */
  root?: HTMLElement | null;
  /** The watermark captured when the session opened; zero draws no line. */
  openedAtSeq?: bigint;
  /** Whether a visible row counts as read. Off until the pane has landed. */
  tracking?: boolean;
  /** The session's resource name; an event reference resolves against it. */
  sessionName?: string;
}>();

const emit = defineEmits<{ visible: [seqs: bigint[]] }>();

const { t, locale } = useI18n();

const dividerIndex = computed(() => {
  const watermark = props.openedAtSeq ?? 0n;
  if (watermark <= 0n) {
    return -1;
  }
  return props.rows.findIndex(
    (row) => row.kind === "message" && row.message.seq > watermark
  );
});

function isPlaceholder(index: number): boolean {
  const { start, end } = props.windowed.range.value;
  return index < start || index >= end;
}

/** A message that arrived since the reader's previous visit. */
function isNew(row: AgentTranscriptMessageRow): boolean {
  const watermark = props.openedAtSeq ?? 0n;
  return watermark > 0n && row.message.seq > watermark;
}

function notesPreview(notes: QualityAgentSessionMessage[]): string {
  const text = notes[notes.length - 1]?.content.trim() ?? "";
  return truncateText(text, 120);
}

/** The execution page an event's short reference opens, when it is one. */
function executionReference(
  message: QualityAgentSessionMessage
): AgentEventExecutionReference | null {
  return agentEventExecutionReference(
    message.reference,
    props.sessionName ?? ""
  );
}

/** A user row's surface: an event is a warning, a question is an accent. */
function userMessageClass(message: QualityAgentSessionMessage): string {
  const base = "rounded-md border px-3 py-2";
  switch (message.origin) {
    case QualityAgentMessageOrigin.EVENT:
      return `${base} border-warning/40 bg-warning-subtle/30`;
    case QualityAgentMessageOrigin.ASK:
      return `${base} border-primary/30 bg-primary-subtle/30`;
    default:
      return `${base} border-transparent bg-muted/40`;
  }
}

// ---- row binding and read tracking ----

/**
 * A row's element, which the page's renderer measures and the visibility
 * observer watches. The binders are cached per row id: a fresh function on
 * every render would make Vue detach and reattach every row (and lose the
 * measured height) on each polled append.
 */
/** Vue hands a template ref either a DOM element or a component instance. */
type RowRef = (element: Element | ComponentPublicInstance | null) => void;
const binders = new Map<string, RowRef>();
/** Mounted message rows and their seq, in bind order. */
const messageElements = new Map<Element, bigint>();
/** The newest seq already reported visible; visibility only moves forward. */
let reportedSeq = 0n;
let observer: IntersectionObserver | undefined;

function binderFor(row: AgentTranscriptRow): RowRef {
  const cached = binders.get(row.id);
  if (cached) {
    return cached;
  }
  const register = props.windowed.rowRef(row.id);
  const seq = row.kind === "message" ? row.message.seq : undefined;
  let bound: Element | null = null;
  const binder: RowRef = (target) => {
    // Row roots are plain elements; a component instance would carry its own
    // root element and is not a row wrapper.
    const element = target instanceof Element ? target : null;
    if (bound === element) {
      return;
    }
    if (bound) {
      observer?.unobserve(bound);
      messageElements.delete(bound);
    }
    bound = element;
    register(element);
    if (!element || seq === undefined) {
      return;
    }
    messageElements.set(element, seq);
    if (props.tracking) {
      observe(element);
    }
  };
  binders.set(row.id, binder);
  return binder;
}

function createObserver(): IntersectionObserver | undefined {
  if (typeof IntersectionObserver === "undefined") {
    return undefined;
  }
  return new IntersectionObserver(onIntersect, {
    root: props.root ?? null,
    // A message counts as read only once it is well inside the pane, not when
    // a sliver of it appears at the bottom edge.
    rootMargin: "0px 0px -20% 0px",
  });
}

function observe(element: Element): void {
  observer ??= createObserver();
  observer?.observe(element);
}

function onIntersect(entries: IntersectionObserverEntry[]): void {
  const seqs = new Set<bigint>();
  for (const entry of entries) {
    if (!entry.isIntersecting) {
      continue;
    }
    const seq = messageElements.get(entry.target);
    if (seq === undefined || seq <= reportedSeq) {
      continue;
    }
    seqs.add(seq);
  }
  if (seqs.size === 0) {
    return;
  }
  const reported = [...seqs];
  reportedSeq = reported.reduce((left, right) => (left > right ? left : right));
  emit("visible", reported);
}

// The pane's root and the landing gate both decide whether an observation is
// meaningful, so a change to either re-establishes them for the bound rows.
watch(
  () => [props.root, props.tracking] as const,
  () => {
    observer?.disconnect();
    observer = undefined;
    if (!props.tracking) {
      return;
    }
    observer = createObserver();
    for (const element of messageElements.keys()) {
      observer?.observe(element);
    }
  }
);

onBeforeUnmount(() => {
  observer?.disconnect();
  observer = undefined;
});
</script>
