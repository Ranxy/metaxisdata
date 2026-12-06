<template>
  <!-- An HTML report is a full-height workbench; the markdown branch is a
       reading column capped inside the page because this route opts out of the
       shell's centered wrapper. -->
  <div
    class="flex min-h-0 flex-col gap-3"
    :class="{ 'h-full': isHtml }"
  >
    <PageHeader
      :title="report?.title || t('report.title')"
      class="shrink-0"
    >
      <template #breadcrumb>
        <RouterLink
          :to="{ name: 'Reports' }"
          class="inline-flex items-center gap-1 text-sm text-muted-foreground transition-colors hover:text-foreground"
        >
          <ArrowLeft class="h-3.5 w-3.5" />
          {{ t("report.backToReports") }}
        </RouterLink>
      </template>

      <template
        v-if="report"
        #title-extra
      >
        <Badge variant="secondary">
          {{ t(reportFormatLabelKey(reportViewer)) }}
        </Badge>
        <Badge variant="outline">
          {{ t(reportSourceLabelKey(report.source)) }}
        </Badge>
        <Badge
          v-if="report.commentCount > 0"
          variant="outline"
        >
          {{ t("report.comments.badge", { count: report.commentCount }) }}
        </Badge>
      </template>

      <template
        v-if="report"
        #meta
      >
        <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span
            v-if="ownerLabel"
            class="truncate"
            :title="ownerLabel"
          >
            {{ t("report.ownedBy", { name: ownerLabel }) }}
          </span>
          <span
            v-if="report.createTime"
            :title="formatDateTime(report.createTime, locale)"
          >
            {{ t("report.createdAt", { time: formatRelativeTime(report.createTime, locale) }) }}
          </span>
        </div>
      </template>

      <template #actions>
        <Button
          v-if="canAnnotate"
          variant="outline"
          :aria-pressed="annotate"
          @click="toggleAnnotate"
        >
          <MessageSquarePlus class="mr-2 h-4 w-4" />
          {{ annotate ? t("report.comments.hide") : t("report.comments.annotate") }}
        </Button>
        <Button
          v-if="canManageSharing"
          variant="outline"
          @click="shareOpen = true"
        >
          <Share2 class="mr-2 h-4 w-4" />
          {{ t("report.share") }}
        </Button>
        <Button
          v-if="canManageSharing"
          variant="outline"
          class="text-destructive hover:text-destructive"
          :disabled="deleting"
          @click="deleteOpen = true"
        >
          <Trash2 class="mr-2 h-4 w-4" />
          {{ t("common.delete") }}
        </Button>
        <Button
          v-if="report"
          variant="outline"
          :disabled="downloading"
          :aria-busy="downloading || undefined"
          @click="download"
        >
          <Loader2
            v-if="downloading"
            class="mr-2 h-4 w-4 animate-spin"
          />
          <Download
            v-else
            class="mr-2 h-4 w-4"
          />
          {{ downloading ? t("report.downloading") : t("report.download") }}
        </Button>
        <Button
          variant="outline"
          :disabled="isLoading"
          @click="load"
        >
          <RefreshCcw
            class="mr-2 h-4 w-4"
            :class="{ 'animate-spin': isLoading }"
          />
          {{ t("common.refresh") }}
        </Button>
      </template>
    </PageHeader>

    <PageState
      :loading="isLoading"
      :error="error"
      :title="errorTitle"
    >
      <template #error>
        <Button
          variant="outline"
          size="sm"
          @click="load"
        >
          {{ t("common.retry") }}
        </Button>
        <Button
          v-if="notFound"
          variant="outline"
          size="sm"
          as-child
        >
          <RouterLink :to="{ name: 'Reports' }">
            {{ t("report.backToReports") }}
          </RouterLink>
        </Button>
      </template>

      <template v-if="report">
        <div class="flex min-h-0 flex-1 flex-col gap-4 lg:flex-row">
          <!-- The outline belongs to reading a markdown report, not to
               annotation: a long report is navigable whether or not the
               comment rail is open. -->
          <ReportOutline
            v-if="isMarkdown"
            :items="outline"
            class="hidden w-56 shrink-0 xl:sticky xl:top-4 xl:block xl:max-h-[calc(100dvh-2rem)] xl:overflow-y-auto xl:self-start"
            @select="scrollToOutline"
          />

          <div
            class="min-w-0 flex-1"
            :class="{ 'flex min-h-0 flex-col': isHtml }"
          >
            <div
              v-if="isMarkdown"
              ref="markdownFrame"
              class="relative mx-auto w-full max-w-4xl"
            >
              <Card>
                <CardContent
                  ref="markdownContent"
                  class="pt-6"
                  @mouseup="onMarkdownSelection"
                  @keyup="onMarkdownSelection"
                >
                  <AsyncMarkdown
                    mode="chat"
                    :content="displayContent"
                    :node-virtual="false"
                    :defer-nodes-until-visible="false"
                    :batch-rendering="false"
                    :fade="false"
                    html-policy="escape"
                    final
                  />
                </CardContent>
              </Card>

              <!-- A located markdown quote is highlighted in the page, not in
                   the rendered DOM: wrapping or replacing nodes would re-render
                   the report and lose the reader's place. The overlay is
                   positioned inside the reading column, so it scrolls with the
                   text it marks instead of staying at a viewport position. -->
              <div
                v-if="markdownHighlight !== undefined"
                data-markdown-highlight
                class="pointer-events-none absolute z-10 rounded-sm bg-primary/20 ring-2 ring-primary/50"
                :style="markdownHighlightStyle"
                aria-hidden="true"
              />
            </div>

            <!-- The report's own bytes in a sandboxed iframe; the viewer fetches
                 the content itself so a failed read can offer the download in
                 place. Annotation mode only turns on the bridge's selection
                 messages. -->
            <HtmlReportViewer
              v-else-if="isHtml"
              :ref="bindHtmlViewer"
              :title="report.title"
              :cache-key="name"
              :load-content="loadHtmlContent"
              :annotate="annotate"
              :highlight="htmlHighlight"
              class="min-h-0 flex-1"
              @selection="onHtmlSelection"
              @selection-cleared="onHtmlSelectionCleared"
            />

            <!-- A viewer this build does not know (or a format with no in-app
                 reader): never guess, offer the original bytes. -->
            <div
              v-else
              class="mx-auto w-full max-w-4xl"
            >
              <EmptyState
                :icon="Download"
                :title="t('report.previewUnavailableTitle')"
                :description="t('report.previewUnavailableDescription')"
              >
                <Button
                  variant="outline"
                  size="sm"
                  :disabled="downloading"
                  @click="download"
                >
                  {{ t("report.download") }}
                </Button>
              </EmptyState>
            </div>
          </div>

          <ReportCommentsAside
            v-if="annotate && isDesktop"
            ref="commentsAside"
            v-bind="commentsAsideProps"
            v-on="commentsAsideEvents"
            class="lg:sticky lg:top-4 lg:max-h-[calc(100dvh-2rem)] lg:w-80 lg:self-start lg:border-l lg:pl-4"
          />
        </div>

        <!-- Below lg annotation mode is a reading mode, not a panel: the
             drawer can close so the report is selectable, and the floating
             action reopens the thread list. A pending selection reopens it
             with the composer. -->
        <Sheet
          :open="commentsOpen && !isDesktop"
          @update:open="onDrawerOpen"
        >
          <SheetContent
            side="bottom"
            class="flex h-[75vh] flex-col gap-0 p-0"
          >
            <SheetHeader class="sr-only">
              <SheetTitle>{{ t("report.comments.title") }}</SheetTitle>
              <SheetDescription>
                {{ t("report.comments.selectHint") }}
              </SheetDescription>
            </SheetHeader>
            <ReportCommentsAside
              v-if="annotate"
              ref="commentsAside"
              v-bind="commentsAsideProps"
              v-on="commentsAsideEvents"
              class="min-h-0 flex-1 rounded-none border-0 pr-10"
            />
          </SheetContent>
        </Sheet>

        <!-- One floating action below lg: enter annotation, or reopen the
             drawer after it closed. Annotation stays on while the drawer is
             closed, so this is a thread-list affordance, not a mode switch. -->
        <Button
          v-if="canAnnotate && !isDesktop && (!annotate || !commentsOpen)"
          size="icon"
          class="fixed right-4 bottom-4 z-30 shadow-e2"
          :aria-label="
            annotate ? t('report.comments.title') : t('report.comments.annotate')
          "
          @click="annotate ? openComments() : toggleAnnotate()"
        >
          <MessagesSquare
            v-if="annotate"
            class="h-4 w-4"
          />
          <MessageSquarePlus
            v-else
            class="h-4 w-4"
          />
        </Button>
      </template>
    </PageState>

    <ReportShareDialog
      v-if="report"
      :open="shareOpen"
      :report="report"
      @update:open="shareOpen = $event"
      @saved="onSharingSaved"
      @report-changed="onSharingChanged"
    />

    <ConfirmDeleteDialog
      v-model="deleteOpen"
      :title="t('report.deleteTitle')"
      :message="t('report.deleteMessage')"
      :item-name="report?.title"
      :loading="deleting"
      @confirm="confirmDelete"
    />
  </div>
</template>

<script setup lang="ts">
import { create, equals } from "@bufbuild/protobuf";
import { Code } from "@connectrpc/connect";
import { useMediaQuery } from "@vueuse/core";
import {
  ArrowLeft,
  Download,
  Loader2,
  MessageSquarePlus,
  MessagesSquare,
  RefreshCcw,
  Share2,
  Trash2,
} from "lucide-vue-next";
import {
  type ComponentPublicInstance,
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  watch,
} from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink, useRoute, useRouter } from "vue-router";
import {
  createReportComment,
  deleteReport,
  deleteReportComment,
  getReport,
  getReportContent,
  listReportComments,
  type ReportContent,
  resolveReportComment,
  updateReportComment,
} from "@/api/report";
import {
  AsyncMarkdown,
  preloadMarkdown,
} from "@/components/common/AsyncMarkdown";
import ConfirmDeleteDialog from "@/components/common/ConfirmDeleteDialog.vue";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import HtmlReportViewer from "@/components/report/HtmlReportViewer.vue";
import ReportCommentsAside from "@/components/report/ReportCommentsAside.vue";
import ReportOutline from "@/components/report/ReportOutline.vue";
import ReportShareDialog from "@/components/report/ReportShareDialog.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { useErrorMessage } from "@/composables/useErrorHandler";
import type {
  ReportHtmlRect,
  ReportHtmlSelection,
} from "@/composables/useReportHtmlBridge";
import { notify } from "@/lib/notify";
import { anchorForHtmlSelection } from "@/lib/reportHtml";
import {
  anchorForMarkdownSelection,
  locateMarkdownAnchor,
  markdownOutline,
  prepareReportMarkdown,
  type ReportOutlineItem,
  waitForLayoutSettle,
  waitForMarkdownPaint,
} from "@/lib/reportMarkdown";
import {
  type Report,
  type ReportAnchor,
  ReportAnchorSchema,
  type ReportComment,
  ReportViewer,
} from "@/types/proto-es/v1/report_service_pb";
import { formatDateTime, formatRelativeTime } from "@/utils/datetime";
import { downloadBlob } from "@/utils/download";
import { errorCode } from "@/utils/error";
import {
  reportFileName,
  reportFormatLabelKey,
  reportName,
  reportSourceLabelKey,
  reportViewerCan,
} from "@/utils/report";

/**
 * One report's reading page. The metadata read decides the format and what the
 * caller may do; a markdown report is fetched as bytes and rendered by the same
 * markdown panel every other prose surface uses, and an HTML report renders in
 * the sandboxed iframe viewer. A viewer this build does not know falls back to
 * the original download.
 *
 * Annotation mode adds a selection→comment path and a comment rail. The anchor
 * comes from the rendered document (markdown headings and their DOM text) or from
 * the bridge's selection message (HTML); the page only assembles the proto and
 * lets the server validate it.
 */

/** What the HTML viewer exposes to the page in annotation mode. */
interface HtmlViewerApi {
  /** Resolves once the sandboxed document's bridge answered activation. */
  whenReady: (timeoutMs?: number) => Promise<boolean>;
  locate: (
    quote: string,
    nearY?: number,
    path?: string
  ) => Promise<ReportHtmlRect | null>;
  scrollTo: (x: number, y: number) => void;
}

/** A rectangle in the reading column's own coordinates. */
interface MarkdownHighlightBox {
  left: number;
  top: number;
  width: number;
  height: number;
}

const { t, locale } = useI18n();
const route = useRoute();
const router = useRouter();
const { formatError } = useErrorMessage();

const report = ref<Report>();
const content = ref("");
const isLoading = ref(true);
const downloading = ref(false);
const shareOpen = ref(false);
const deleteOpen = ref(false);
const deleting = ref(false);
const error = ref("");
const errorTitle = ref("");
const notFound = ref(false);

/** Selection/comment mode. On a wide screen it also opens the rail. */
const annotate = ref(false);
/**
 * Below lg, whether the comment drawer is on screen. It is deliberately separate
 * from {@link annotate}: the modal drawer covers the report, so the reader has to
 * be able to dismiss it and keep selection enabled.
 */
const commentsOpen = ref(false);
const comments = ref<ReportComment[]>([]);
const commentsLoading = ref(false);
const commentsError = ref("");
const commentsNextToken = ref("");
const includeResolved = ref(false);
const pendingAnchor = ref<ReportAnchor>();
const pendingQuote = ref<string>();
const commentBusy = ref(false);
/** The located markdown quote's box in the reading column's own coordinates. */
const markdownHighlight = ref<MarkdownHighlightBox>();
const htmlHighlight = ref<ReportHtmlRect>();
/** The located quote, kept while the highlight shows so a reflow can re-measure it. */
let markdownHighlightRange: Range | undefined;
let markdownHighlightObserver: ResizeObserver | undefined;

const markdownContent = ref<ComponentPublicInstance | HTMLElement | null>(null);
const markdownFrame = ref<HTMLElement | null>(null);
const commentsAside = ref<InstanceType<typeof ReportCommentsAside>>();
const htmlViewer = ref<HtmlViewerApi>();

/** The load that issued the current request; a stale response must not win. */
let loadTicket = 0;

/** The comment request that issued the current page; a stale page must not win. */
let commentsTicket = 0;
/** The report whose first comment page is already loaded, for the lazy load. */
let commentsReport = "";

/** Selection changes arrive in a burst while a touch drag grows a range. */
const SELECTION_DEBOUNCE_MS = 150;
/**
 * How many comment pages a deep link may page through before giving up. The
 * list is newest-first, so an old thread named by a notification link lives
 * behind the pages the reader has loaded; the bound keeps a stale link from
 * walking the whole report.
 */
const DEEP_LINK_MAX_PAGES = 10;
let selectionTimer: ReturnType<typeof setTimeout> | undefined;

/** The bytes already fetched for the preview, reused by a download. */
let contentBytes: Uint8Array | undefined;
let highlightTimer: ReturnType<typeof setTimeout> | undefined;

const name = computed(() =>
  reportName(
    String(route.params.workspace ?? ""),
    String(route.params.reportId ?? "")
  )
);

const reportViewer = computed(
  () => report.value?.format?.viewer ?? ReportViewer.UNSPECIFIED
);

const isMarkdown = computed(() => reportViewer.value === ReportViewer.MARKDOWN);

const isHtml = computed(() => reportViewer.value === ReportViewer.HTML);

/** The page header owns the single h1; see lib/reportMarkdown.ts. */
const displayContent = computed(() =>
  report.value === undefined
    ? content.value
    : prepareReportMarkdown(content.value, report.value.title)
);

const ownerLabel = computed(
  () => report.value?.ownerDisplayName || report.value?.owner || ""
);

/** Only the owner and administrators may change who can read the report. */
const canManageSharing = computed(() => {
  const current = report.value;
  return (
    current !== undefined &&
    (reportViewerCan(current, "manage") ||
      reportViewerCan(current, "manageAll"))
  );
});

/** Only a format whose reader can produce an anchor offers annotation mode. */
const canAnnotate = computed(
  () => (report.value?.format?.anchorKinds ?? []).length > 0
);

/** The composer is offered only when the server says commenting is open. */
const canComment = computed(
  () => report.value !== undefined && reportViewerCan(report.value, "comment")
);

/** The report's total comment count, for the rail's loaded-of-total label. */
const commentTotal = computed(
  () => report.value?.commentCount ?? comments.value.length
);

const markdownHighlightStyle = computed(() => {
  const rect = markdownHighlight.value;
  if (rect === undefined) {
    return {};
  }
  return {
    left: `${rect.left}px`,
    top: `${rect.top}px`,
    width: `${rect.width}px`,
    height: `${rect.height}px`,
  };
});

const markdownRoot = computed((): HTMLElement | undefined => {
  const element = markdownContent.value;
  if (element instanceof HTMLElement) {
    return element;
  }
  return (element?.$el as HTMLElement | undefined) ?? undefined;
});

/** Below lg the comment rail is a bottom drawer instead of a side panel. */
const isDesktop = useMediaQuery("(min-width: 1024px)");

const outline = ref<ReportOutlineItem[]>([]);

/**
 * The outline is derived from the rendered document, not the markdown source,
 * so it waits one tick for the panel to paint. The markdown renderer is a lazy
 * chunk, so the headings can still arrive after that first paint: observing the
 * column is what makes the outline appear without the reader doing something
 * that forces a recompute.
 */
let outlineObserver: MutationObserver | undefined;

function observeOutline(root: HTMLElement | undefined): void {
  outlineObserver?.disconnect();
  outlineObserver = undefined;
  if (root === undefined) {
    return;
  }
  outlineObserver = new MutationObserver(() => void refreshOutline());
  outlineObserver.observe(root, { childList: true, subtree: true });
}

async function refreshOutline(): Promise<void> {
  await nextTick();
  const root = isMarkdown.value ? markdownRoot.value : undefined;
  outline.value = root === undefined ? [] : markdownOutline(root);
  observeOutline(root);
}

watch([displayContent, report], () => void refreshOutline(), {
  flush: "post",
});

/** Clicking a heading scrolls the rendered heading into view. */
function scrollToOutline(id: string): void {
  const root = markdownRoot.value;
  if (root === undefined) {
    return;
  }
  locateMarkdownAnchor(root, { sectionId: id });
}

/**
 * The drawer's open state. Closing it only hides the thread list: on a phone the
 * reader must be able to select report text, and a modal drawer blocks that.
 */
function onDrawerOpen(open: boolean): void {
  if (!open && commentsAside.value?.hasDraft() === true) {
    // Closing the sheet unmounts the rail, and the composer with it; keep the
    // drawer up instead of silently discarding what the reader typed. The draft
    // can be cancelled explicitly, after which closing works.
    notify.info(t("report.comments.draftKept"));
    return;
  }
  commentsOpen.value = open;
}

/** Reopen the thread list without leaving annotation mode. */
function openComments(): void {
  commentsOpen.value = true;
}

/** The desktop panel and the narrow drawer bind the same state and handlers. */
const commentsAsideProps = computed(() => ({
  comments: comments.value,
  loading: commentsLoading.value,
  error: commentsError.value,
  hasMore: commentsNextToken.value !== "",
  canComment: canComment.value,
  pendingQuote: pendingQuote.value,
  busy: commentBusy.value,
  showResolved: includeResolved.value,
  // The report's count covers every thread; under the open filter the rail holds
  // only open ones, so "loaded of total" would promise threads this filter hides.
  total: includeResolved.value ? commentTotal.value : undefined,
}));

const commentsAsideEvents = {
  create: createComment,
  reply: replyComment,
  edit: editComment,
  delete: deleteComment,
  resolve: resolveComment,
  locate: locateComment,
  loadMore: loadMoreComments,
  filterChange: onFilterChange,
  cancelPending: clearPendingSelection,
};

/** The viewer exposes its bridge API through a template ref callback. */
function bindHtmlViewer(
  element: Element | ComponentPublicInstance | null
): void {
  htmlViewer.value =
    element === null ? undefined : (element as unknown as HtmlViewerApi);
}

/** The viewer fetches its own bytes through the signed-in content read. */
function loadHtmlContent(signal?: AbortSignal) {
  return getReportContent(name.value, signal);
}

async function load() {
  const ticket = ++loadTicket;
  isLoading.value = true;
  error.value = "";
  errorTitle.value = "";
  notFound.value = false;
  shareOpen.value = false;
  report.value = undefined;
  content.value = "";
  contentBytes = undefined;
  resetAnnotationState();

  const deepLink = route.hash.startsWith("#comment-");
  try {
    const loaded = await getReport(name.value);
    if (ticket !== loadTicket) {
      return;
    }
    // The server derives this permission from the object decision; a caller
    // without it cannot read the bytes either.
    if (!reportViewerCan(loaded, "read")) {
      errorTitle.value = t("report.permissionDeniedTitle");
      error.value = t("report.permissionDeniedDescription");
      return;
    }
    report.value = loaded;
    if (loaded.format?.viewer === ReportViewer.MARKDOWN) {
      const response = await getReportContent(name.value);
      if (ticket !== loadTicket) {
        return;
      }
      contentBytes = response.bytes;
      content.value = new TextDecoder().decode(response.bytes);
    }
    // A notification deep-link opens the rail; the threads load once the reader
    // is on screen, because locating needs the rendered document.
    if (deepLink) {
      annotate.value = true;
      if (!isDesktop.value) {
        commentsOpen.value = true;
      }
    }
  } catch (e: unknown) {
    // A stale read may fail after the current report already loaded; its failure
    // must not replace what is on screen.
    if (ticket !== loadTicket) {
      return;
    }
    const code = errorCode(e);
    if (code === Code.NotFound) {
      notFound.value = true;
      errorTitle.value = t("report.notFoundTitle");
      error.value = t("report.notFoundDescription");
    } else if (code === Code.PermissionDenied) {
      errorTitle.value = t("report.permissionDeniedTitle");
      error.value = t("report.permissionDeniedDescription");
    } else {
      error.value = formatError(e, "report.loadError");
    }
  } finally {
    if (ticket === loadTicket) {
      isLoading.value = false;
      if (deepLink && report.value !== undefined) {
        void loadComments();
      }
    }
  }
}

function resetAnnotationState(): void {
  annotate.value = false;
  commentsOpen.value = false;
  commentsLoading.value = false;
  commentsTicket += 1;
  commentsReport = "";
  comments.value = [];
  commentsError.value = "";
  commentsNextToken.value = "";
  includeResolved.value = false;
  deepLinkRun += 1;
  deepLinkRetried = false;
  focusedHash = "";
  clearPendingSelection();
  htmlHighlight.value = undefined;
  clearMarkdownHighlight();
  clearHighlightTimer();
}

function toggleAnnotate(): void {
  annotate.value = !annotate.value;
  if (!annotate.value) {
    commentsOpen.value = false;
    return;
  }
  if (!isDesktop.value) {
    // Entering annotation opens the thread list once; it can be dismissed again
    // without leaving the mode.
    commentsOpen.value = true;
  }
  ensureCommentsLoaded();
}

/** Load the first comment page once per report, however the mode was entered. */
function ensureCommentsLoaded(): void {
  if (!annotate.value || commentsReport === name.value) {
    return;
  }
  void loadComments();
}

async function loadComments(reset = true): Promise<void> {
  const ticket = ++commentsTicket;
  const requestedReport = name.value;
  const requestedResolved = includeResolved.value;
  commentsLoading.value = true;
  commentsError.value = "";
  if (reset) {
    commentsNextToken.value = "";
    comments.value = [];
  }
  try {
    const page = await listReportComments({
      report: requestedReport,
      includeResolved: requestedResolved,
      pageToken: reset ? "" : commentsNextToken.value,
    });
    // A slower earlier page must not repopulate the rail for another report or
    // the other filter.
    if (
      ticket !== commentsTicket ||
      requestedReport !== name.value ||
      requestedResolved !== includeResolved.value
    ) {
      return;
    }
    if (reset) {
      comments.value = page.items;
    } else {
      // A thread added locally, or an offset shifted by another person's new
      // thread, can make a later page repeat a row; the rail keys rows by name.
      const loaded = new Set(comments.value.map((comment) => comment.name));
      comments.value = [
        ...comments.value,
        ...page.items.filter((comment) => !loaded.has(comment.name)),
      ];
    }
    commentsNextToken.value = page.nextPageToken;
    commentsReport = requestedReport;
    if (reset) {
      void focusDeepLink();
    }
  } catch (e: unknown) {
    if (ticket !== commentsTicket || requestedReport !== name.value) {
      return;
    }
    commentsError.value = formatError(e, "report.comments.loadFailed");
  } finally {
    if (ticket === commentsTicket) {
      commentsLoading.value = false;
    }
  }
}

function loadMoreComments(): void {
  if (commentsNextToken.value === "" || commentsLoading.value) {
    return;
  }
  void loadComments(false);
}

function onFilterChange(resolved: boolean): void {
  // A walk in flight was walking the previous filter; it must not keep paging or
  // widen the filter behind the reader's back.
  deepLinkRun += 1;
  includeResolved.value = resolved;
  void loadComments();
}

/** Set once the deep link's thread was known to be resolved. */
let deepLinkRetried = false;
/** The hash already focused, so a filter reload does not scroll the reader back. */
let focusedHash = "";
/**
 * The reader generation a deep-link walk belongs to. Loading a report and changing
 * the thread filter advance it, so a walk that started against the previous reader
 * state stops instead of widening the filter, paging another report, or reporting a
 * thread the new state never held.
 */
let deepLinkRun = 0;
/** The run whose walk is in flight. A newer run is never blocked by it. */
let deepLinkFocusRun = 0;

function commentFromResourceID(commentID: string): ReportComment | undefined {
  return comments.value.find((comment) =>
    comment.name.endsWith(`/${commentID}`)
  );
}

/**
 * Loads one more page for a deep link. True means the page token advanced, so
 * the walk can continue; a failed or exhausted load stops it.
 */
async function loadDeepLinkPage(): Promise<boolean> {
  const token = commentsNextToken.value;
  if (token === "") {
    return false;
  }
  await loadComments(false);
  return commentsNextToken.value !== token;
}

/**
 * Scroll to the comment a deep link names and locate its anchor.
 *
 * The rail is newest-first and paged, so the named thread may be behind pages
 * that are not loaded; the link walks forward a bounded number of pages, first
 * with the open filter and then once with resolved threads included. A reply has
 * no anchor of its own, so its position comes from the thread root it belongs to.
 */
async function focusDeepLink(): Promise<void> {
  const hash = route.hash;
  const id = hash.replace(/^#/, "");
  if (!id.startsWith("comment-") || focusedHash === hash) {
    return;
  }
  const run = deepLinkRun;
  if (deepLinkFocusRun === run) {
    return;
  }
  deepLinkFocusRun = run;
  // Every await below may hand control to a load, a filter change or a navigation;
  // the walk stops as soon as the reader state it started against is gone.
  const stale = (): boolean => run !== deepLinkRun;
  focusedHash = hash;
  const commentID = id.slice("comment-".length);
  try {
    let target = commentFromResourceID(commentID);
    let pages = 0;
    while (target === undefined && pages < DEEP_LINK_MAX_PAGES) {
      pages += 1;
      if (!(await loadDeepLinkPage())) {
        break;
      }
      if (stale()) {
        return;
      }
      target = commentFromResourceID(commentID);
    }
    if (commentsError.value !== "") {
      return;
    }
    if (target === undefined && !includeResolved.value && !deepLinkRetried) {
      // A resolved thread is hidden by the open filter; the link was explicit, so
      // widen the filter once and walk the pages again.
      deepLinkRetried = true;
      includeResolved.value = true;
      pages = 0;
      await loadComments();
      if (stale()) {
        return;
      }
      target = commentFromResourceID(commentID);
      while (target === undefined && pages < DEEP_LINK_MAX_PAGES) {
        pages += 1;
        if (!(await loadDeepLinkPage())) {
          break;
        }
        if (stale()) {
          return;
        }
        target = commentFromResourceID(commentID);
      }
    }
    if (stale()) {
      return;
    }
    // A page that failed to load is not an exhausted list: the rail already shows
    // the error, and "the thread is gone" would be a second, wrong explanation.
    if (target === undefined) {
      if (commentsError.value === "") {
        notify.info(t("report.comments.deepLinkMissing"));
      }
      return;
    }
    await nextTick();
    if (stale()) {
      return;
    }
    document
      .getElementById(id)
      ?.scrollIntoView({ block: "center", behavior: "smooth" });
    const anchorTarget =
      target.parent === ""
        ? target
        : (comments.value.find((comment) => comment.name === target.parent) ??
          target);
    void locateComment(anchorTarget);
  } finally {
    if (deepLinkFocusRun === run) {
      deepLinkFocusRun = 0;
    }
  }
}

function setPendingAnchor(anchor: ReportAnchor, quote: string): void {
  // The same selection again is a no-op, but the same words selected elsewhere are
  // a different anchor: comparing the quote alone kept the composer on the first
  // occurrence.
  if (
    pendingAnchor.value !== undefined &&
    equals(ReportAnchorSchema, pendingAnchor.value, anchor)
  ) {
    return;
  }
  pendingAnchor.value = anchor;
  pendingQuote.value = quote;
  if (!isDesktop.value) {
    // A selection made with the drawer closed opens it with the composer: the
    // reader never has to find the thread-list action mid-selection.
    commentsOpen.value = true;
  }
}

function clearPendingSelection(): void {
  pendingAnchor.value = undefined;
  pendingQuote.value = undefined;
}

/**
 * Touch text selection reports through `selectionchange`, not `mouseup`; the
 * event arrives in bursts while the drag grows, so the read is debounced.
 */
function onSelectionChange(): void {
  if (selectionTimer !== undefined) {
    clearTimeout(selectionTimer);
  }
  selectionTimer = setTimeout(() => {
    selectionTimer = undefined;
    onMarkdownSelection();
  }, SELECTION_DEBOUNCE_MS);
}

watch(
  [annotate, isMarkdown],
  () => {
    if (typeof document === "undefined") {
      return;
    }
    if (annotate.value && isMarkdown.value) {
      document.addEventListener("selectionchange", onSelectionChange);
      return;
    }
    document.removeEventListener("selectionchange", onSelectionChange);
  },
  { immediate: true }
);

/** Reads the markdown selection and turns it into a pending anchored comment. */
function onMarkdownSelection(): void {
  if (!annotate.value || !canComment.value) {
    return;
  }
  const root = markdownRoot.value;
  if (root === undefined) {
    return;
  }
  const info = anchorForMarkdownSelection(root);
  if (info === undefined) {
    return;
  }
  const anchor = create(ReportAnchorSchema, {
    kind: "markdown",
    quote: info.anchor.quote,
    sectionId: info.anchor.sectionId,
    sectionLabel: info.anchor.sectionLabel,
    blockIndex: info.anchor.blockIndex,
    charOffset: info.anchor.charOffset,
  });
  setPendingAnchor(anchor, info.anchor.quote);
}

/** Reads the HTML bridge's selection and turns it into a pending comment. */
function onHtmlSelection(selection: ReportHtmlSelection): void {
  if (!annotate.value || !canComment.value) {
    return;
  }
  const fields = anchorForHtmlSelection(
    selection.quote,
    selection.rect,
    selection.path
  );
  if (fields === undefined) {
    return;
  }
  const anchor = create(ReportAnchorSchema, {
    kind: "html",
    quote: fields.quote,
    x: fields.x,
    y: fields.y,
    path: fields.path,
  });
  setPendingAnchor(anchor, fields.quote);
}

function onHtmlSelectionCleared(): void {
  // The selection collapsing is not a cancel: the reader may have clicked the
  // composer. The pending anchor is cleared only by the composer's cancel.
}

async function createComment(body: string): Promise<void> {
  const anchor = pendingAnchor.value;
  if (anchor === undefined || commentBusy.value) {
    return;
  }
  commentBusy.value = true;
  commentsError.value = "";
  const requestedReport = name.value;
  try {
    const created = await createReportComment({
      report: name.value,
      messageBody: body,
      anchor,
    });
    if (requestedReport !== name.value) {
      return;
    }
    clearPendingSelection();
    commentsAside.value?.resetComposer();
    // Show the new thread at once instead of re-reading page one: the rail is
    // newest-first, so it belongs at the top, and the pages the reader already
    // loaded must not be discarded by a mutation.
    comments.value = [created, ...comments.value];
    void refreshReportMeta();
    notify.success(t("report.comments.created"));
  } catch (e: unknown) {
    commentsError.value = formatError(e, "report.comments.createFailed");
  } finally {
    commentBusy.value = false;
  }
}

async function replyComment(body: string, replyTo: string): Promise<void> {
  if (commentBusy.value) {
    return;
  }
  commentBusy.value = true;
  commentsError.value = "";
  const requestedReport = name.value;
  try {
    const created = await createReportComment({
      report: name.value,
      messageBody: body,
      replyTo,
    });
    if (requestedReport !== name.value) {
      return;
    }
    commentsAside.value?.resetComposer();
    comments.value = [...comments.value, created];
    void refreshReportMeta();
    notify.success(t("report.comments.created"));
  } catch (e: unknown) {
    commentsError.value = formatError(e, "report.comments.createFailed");
  } finally {
    commentBusy.value = false;
  }
}

async function editComment(
  comment: ReportComment,
  body: string,
  done: (saved: boolean) => void
): Promise<void> {
  if (commentBusy.value) {
    return;
  }
  commentBusy.value = true;
  try {
    const updated = await updateReportComment(comment.name, body);
    comments.value = comments.value.map((candidate) =>
      candidate.name === updated.name ? updated : candidate
    );
    done(true);
    notify.success(t("report.comments.updated"));
  } catch (e: unknown) {
    done(false);
    commentsError.value = formatError(e, "report.comments.updateFailed");
  } finally {
    commentBusy.value = false;
  }
}

async function deleteComment(comment: ReportComment): Promise<void> {
  if (commentBusy.value) {
    return;
  }
  commentBusy.value = true;
  const requestedReport = name.value;
  try {
    await deleteReportComment(comment.name);
    if (requestedReport !== name.value) {
      return;
    }
    comments.value = comments.value.filter(
      (candidate) =>
        candidate.name !== comment.name && candidate.parent !== comment.name
    );
    void refreshReportMeta();
    notify.success(t("report.comments.deleted"));
  } catch (e: unknown) {
    commentsError.value = formatError(e, "report.comments.deleteFailed");
  } finally {
    commentBusy.value = false;
  }
}

async function resolveComment(
  comment: ReportComment,
  resolved: boolean
): Promise<void> {
  if (commentBusy.value) {
    return;
  }
  commentBusy.value = true;
  const requestedReport = name.value;
  try {
    const updated = await resolveReportComment(comment.name, resolved);
    if (requestedReport !== name.value) {
      return;
    }
    comments.value = comments.value.map((candidate) =>
      candidate.name === updated.name ? updated : candidate
    );
    void refreshReportMeta();
  } catch (e: unknown) {
    commentsError.value = formatError(e, "report.comments.resolveFailed");
  } finally {
    commentBusy.value = false;
  }
}

/**
 * The located quote's box in the reading column's own coordinates. Measuring
 * against the column, not the viewport, is what keeps the overlay on the text
 * while the reader scrolls: the quote and the column move together. The scroll
 * that located the quote can still be animating; its offset cancels out either
 * way.
 */
function markdownHighlightBox(range: Range): MarkdownHighlightBox | undefined {
  const frame = markdownFrame.value;
  if (frame === null || typeof range.getBoundingClientRect !== "function") {
    return undefined;
  }
  const rect = range.getBoundingClientRect();
  if (rect.width === 0 && rect.height === 0) {
    // The range's nodes were replaced by a re-render: there is nothing left to
    // mark, and a zero-size box would sit in the column's top-left corner.
    return undefined;
  }
  const base = frame.getBoundingClientRect();
  // An absolutely positioned child is placed from the column's padding box,
  // which starts inside its border; `clientLeft`/`clientTop` are that border.
  return {
    left: rect.left - base.left - frame.clientLeft,
    top: rect.top - base.top - frame.clientTop,
    width: rect.width,
    height: rect.height,
  };
}

/** Locate a comment's anchor and highlight it in the reader. */
async function locateComment(comment: ReportComment): Promise<void> {
  const anchor = comment.anchor;
  if (anchor === undefined || anchor.quote === "") {
    return;
  }
  if (isMarkdown.value) {
    const root = markdownRoot.value;
    if (root === undefined) {
      return;
    }
    const target = {
      sectionId: anchor.sectionId,
      quote: anchor.quote,
      charOffset: anchor.charOffset,
    };
    let located = locateMarkdownAnchor(root, target);
    if (located.range === undefined) {
      // The renderer is a lazy chunk: a deep link can locate before its first
      // paint. Waiting for the chunk and for that first paint is what keeps a
      // cold-open notification from reporting the quote missing.
      await preloadMarkdown();
      await nextTick();
      await waitForMarkdownPaint(root);
      // The renderer measures its tables asynchronously, so the document keeps
      // growing for a moment after the paint; locating before it settles would
      // scroll to where the quote used to be.
      await waitForLayoutSettle(root);
      located = locateMarkdownAnchor(root, target);
    }
    if (located.range === undefined) {
      notify.info(t("report.comments.anchorMissing"));
      return;
    }
    showMarkdownHighlight(located.range);
    return;
  }
  if (isHtml.value) {
    const viewer = htmlViewer.value;
    if (viewer === undefined) {
      return;
    }
    // The viewer fetches its own bytes and handshakes with the iframe; locating
    // before that resolves is always a miss, and a bridge that never activated is
    // a viewer problem the page already reports rather than a missing quote.
    if (!(await viewer.whenReady())) {
      return;
    }
    const located = await viewer.locate(
      anchor.quote,
      anchor.y > 0 ? anchor.y : undefined,
      anchor.path
    );
    if (located === null) {
      notify.info(t("report.comments.anchorMissing"));
      return;
    }
    viewer.scrollTo(located.x, Math.max(0, located.y - 80));
    htmlHighlight.value = located;
    clearHighlightTimer();
    highlightTimer = setTimeout(() => {
      htmlHighlight.value = undefined;
    }, 4000);
  }
}

/** Stops re-measuring the shown highlight; the highlight itself is untouched. */
function stopTrackingMarkdownHighlight(): void {
  markdownHighlightObserver?.disconnect();
  markdownHighlightObserver = undefined;
  markdownHighlightRange = undefined;
}

function clearMarkdownHighlight(): void {
  stopTrackingMarkdownHighlight();
  markdownHighlight.value = undefined;
}

/** Shows the located quote's highlight and keeps it on the text while it shows. */
function showMarkdownHighlight(range: Range): void {
  stopTrackingMarkdownHighlight();
  markdownHighlight.value = markdownHighlightBox(range);
  if (markdownHighlight.value === undefined) {
    return;
  }
  markdownHighlightRange = range;
  // The rendered document settles after its first paint (the renderer measures
  // its tables asynchronously), so a later reflow would move the quote out from
  // under an absolutely positioned box; re-measure whenever the column resizes.
  const frame = markdownFrame.value;
  if (frame !== null && typeof ResizeObserver !== "undefined") {
    markdownHighlightObserver = new ResizeObserver(() => {
      const current = markdownHighlightRange;
      if (current === undefined) {
        return;
      }
      const box = markdownHighlightBox(current);
      if (box === undefined) {
        clearMarkdownHighlight();
        return;
      }
      markdownHighlight.value = box;
    });
    markdownHighlightObserver.observe(frame);
  }
  clearHighlightTimer();
  highlightTimer = setTimeout(() => {
    clearMarkdownHighlight();
  }, 4000);
}

function clearHighlightTimer(): void {
  if (highlightTimer !== undefined) {
    clearTimeout(highlightTimer);
    highlightTimer = undefined;
  }
}

/**
 * Replaces the page's report metadata after a comment mutation so the header's
 * count is not stale until a reload. A background refresh never turns into a page
 * error: the comment write already succeeded.
 */
async function refreshReportMeta(): Promise<void> {
  try {
    const loaded = await getReport(name.value);
    if (loaded.name === name.value) {
      report.value = loaded;
    }
  } catch {
    // The badge stays at its last known value; the mutation itself is what the
    // reader cares about.
  }
}

/** Soft-delete the report and leave its page; the card in the chat becomes a tombstone. */
async function confirmDelete(): Promise<void> {
  if (report.value === undefined || deleting.value) {
    return;
  }
  deleting.value = true;
  try {
    await deleteReport(report.value.name);
    notify.success(t("report.deleted"));
    deleteOpen.value = false;
    await router.push({ name: "Reports" });
  } catch (e: unknown) {
    notify.error(formatError(e, "report.deleteFailed"));
  } finally {
    deleting.value = false;
  }
}

/** Download the stored bytes under the report's title and format extension. */
async function download() {
  if (!report.value || downloading.value) {
    return;
  }
  downloading.value = true;
  try {
    let fetched: ReportContent;
    if (contentBytes !== undefined) {
      fetched = {
        bytes: contentBytes,
        contentType: report.value.format?.contentType ?? "",
        sha256: report.value.sha256,
      };
    } else {
      fetched = await getReportContent(name.value);
      contentBytes = fetched.bytes;
    }
    const contentType =
      fetched.contentType || report.value.format?.contentType || "";
    // A byte view is typed over `ArrayBufferLike`, which BlobPart excludes, but
    // Blob copies any view at run time.
    const part = fetched.bytes as BlobPart;
    const blob =
      contentType === ""
        ? new Blob([part])
        : new Blob([part], { type: contentType });
    downloadBlob(blob, reportFileName(report.value.title, contentType));
  } catch {
    notify.error(t("report.downloadFailed"));
  } finally {
    downloading.value = false;
  }
}

// Two reports share a route name, so the router reuses this instance when the id
// changes; reloading on the name keeps the page from showing the previous report.
watch(name, () => void load());

// A notification clicked while its report is already open only changes the hash;
// the reader expects the thread to be focused just like a fresh deep link.
watch(
  () => route.hash,
  (hash) => {
    if (!hash.startsWith("#comment-")) {
      return;
    }
    annotate.value = true;
    if (!isDesktop.value) {
      commentsOpen.value = true;
    }
    ensureCommentsLoaded();
    void focusDeepLink();
  }
);

/** The member-list write answers with the report's new state; replace the stale one. */
function onSharingSaved(saved: Report) {
  if (saved.name !== name.value) {
    // The reader navigated while the dialog's save was in flight; the new page's
    // own load owns its report. Replacing it here would leave the old report's
    // title and permissions at the new URL.
    return;
  }
  report.value = saved;
  shareOpen.value = false;
  notify.success(t("report.sharing.saved"));
}

/**
 * A public-link write also answers with the report's new state. The dialog stays
 * open: that is where the one-time URL is, and closing it would lose the token.
 */
function onSharingChanged(changed: Report) {
  if (changed.name !== name.value) {
    return;
  }
  report.value = changed;
}

onMounted(() => void load());

onBeforeUnmount(() => {
  clearHighlightTimer();
  stopTrackingMarkdownHighlight();
  outlineObserver?.disconnect();
  outlineObserver = undefined;
  if (typeof document !== "undefined") {
    document.removeEventListener("selectionchange", onSelectionChange);
  }
  if (selectionTimer !== undefined) {
    clearTimeout(selectionTimer);
    selectionTimer = undefined;
  }
});
</script>
