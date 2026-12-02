<template>
  <div class="flex min-h-0 flex-col">
    <PageState
      :loading="loading"
      :error="failure?.message ?? null"
      :title="failure?.title"
    >
      <template #skeleton>
        <AppLoading :text="t('report.viewer.loading')" />
      </template>

      <template #error>
        <Button
          variant="outline"
          size="sm"
          @click="load"
        >
          {{ t("common.retry") }}
        </Button>
        <Button
          variant="outline"
          size="sm"
          :disabled="downloading"
          @click="download"
        >
          {{ t("report.download") }}
        </Button>
      </template>

      <div class="flex min-h-0 flex-1 flex-col gap-2">
        <p
          v-if="bridgeUnavailable"
          class="shrink-0 rounded-md border border-warning/30 bg-warning-subtle px-3 py-2 text-xs text-warning"
        >
          {{ t("report.viewer.bridgeUnavailable") }}
        </p>

        <div
          v-if="doc !== undefined"
          class="relative min-h-0 flex-1"
        >
          <iframe
            :ref="bindFrame"
            :srcdoc="doc"
            sandbox="allow-scripts"
            referrerpolicy="no-referrer"
            :title="title"
            class="h-full w-full rounded-lg border border-border bg-background"
            @load="onFrameLoad"
          />
          <!-- The overlay lives in the parent: the sandboxed document cannot be
               styled from outside, and the highlight is only a reading aid. -->
          <div
            v-if="highlightBox !== undefined"
            data-report-highlight
            class="pointer-events-none absolute rounded-sm bg-primary/20 ring-2 ring-primary/50 transition-opacity"
            :style="highlightBox"
            aria-hidden="true"
          />
        </div>
      </div>
    </PageState>
  </div>
</template>

<script setup lang="ts">
import { Code } from "@connectrpc/connect";
import {
  type ComponentPublicInstance,
  computed,
  onBeforeUnmount,
  ref,
  watch,
} from "vue";
import { useI18n } from "vue-i18n";
import AppLoading from "@/components/common/AppLoading.vue";
import PageState from "@/components/common/PageState.vue";
import { Button } from "@/components/ui/button";
import { useErrorMessage } from "@/composables/useErrorHandler";
import {
  isAllowedReportLink,
  openReportLink,
  type ReportHtmlRect,
  type ReportHtmlSelection,
  useReportHtmlBridge,
} from "@/composables/useReportHtmlBridge";
import { notify } from "@/lib/notify";
import { buildReportDoc, reportBridgeURL } from "@/lib/reportDoc";
import { htmlHighlightBox } from "@/lib/reportHtml";
import { downloadBlob } from "@/utils/download";
import { errorCode, isAborted } from "@/utils/error";
import { reportFileName } from "@/utils/report";

/**
 * One HTML report in a sandboxed iframe.
 *
 * The report's bytes are fetched as a ConnectRPC response (there is no content
 * route), decoded, and handed to the srcdoc builder together with a per-open
 * nonce. The sandbox carries only `allow-scripts`, so the document has an opaque
 * origin and cannot reach the page; the same-origin bridge asset is the one
 * script the app's CSP allows inside it, and the composable is what validates its
 * messages. A missing bridge only costs link interception — the report stays
 * readable, which is why that failure is an inline notice instead of a page state.
 */

const props = defineProps<{
  /** The report title, used as the iframe's accessible name. */
  title: string;
  /**
   * Whether the reader may select text for a comment. Off means the bridge
   * ignores selections and the iframe stays a plain reader.
   */
  annotate?: boolean;
  /** A box to highlight, in the report document's content coordinates. */
  highlight?: ReportHtmlRect;
  /**
   * Fetches the report's bytes. The signed-in page and the anonymous public page
   * read through different RPCs, so the viewer takes the read rather than the
   * resource name; the bytes and content type are all it needs.
   */
  loadContent: (signal?: AbortSignal) => Promise<{
    bytes: Uint8Array;
    contentType: string;
  }>;
  /** A different report under the same component instance must reload. */
  cacheKey: string;
}>();

/** How long the child may take to answer activation before the bridge is called missing. */
const BRIDGE_READY_TIMEOUT_MS = 3000;
/** How long a restored reading position waits for the rebuilt document's bridge. */
const SCROLL_RESTORE_TIMEOUT_MS = 3000;

const emit = defineEmits<{
  selection: [selection: ReportHtmlSelection];
  "selection-cleared": [];
}>();

const { t } = useI18n();
const { formatError } = useErrorMessage();
const {
  iframeRef,
  nonce,
  ready,
  state,
  activate,
  whenReady,
  reset,
  locate,
  scrollTo,
} = useReportHtmlBridge({
  // The report is a static document; a link leaves through the page's scheme
  // allow list instead of navigating the sandbox itself.
  onLinkClicked: (link) => {
    if (openReportLink(link.href)) {
      return;
    }
    // A popup-blocked link is not a refused scheme: the href is allowed, so tell
    // the reader how to reach it instead of swallowing the click.
    if (isAllowedReportLink(link.href)) {
      notify.info(t("report.linkBlocked", { url: link.href }));
    }
  },
  onSelection: (selection) => {
    if (props.annotate) {
      emit("selection", selection);
    }
  },
  onSelectionCleared: () => {
    if (props.annotate) {
      emit("selection-cleared");
    }
  },
});

/** The composable owns the frame ref; a template ref callback is the only way to hand it over. */
function bindFrame(element: Element | ComponentPublicInstance | null): void {
  iframeRef.value = element as HTMLIFrameElement | null;
}

const loading = ref(true);
const downloading = ref(false);
const failure = ref<{ title: string; message: string }>();
const bridgeUnavailable = ref(false);

const content = ref<string>();
let contentBytes: Uint8Array | undefined;
let contentType = "";
let controller: AbortController | undefined;
let bridgeTimer: ReturnType<typeof setTimeout> | undefined;
/**
 * The reading position to put back after an annotation-mode rebuild. Toggling
 * annotation rewrites the `srcdoc`, which navigates the sandboxed document back
 * to the top; the reader's place is part of what they were reading.
 */
let savedScroll: { x: number; y: number } | undefined;

const doc = computed(() =>
  content.value === undefined
    ? undefined
    : buildReportDoc(content.value, {
        nonce: nonce.value,
        mode: props.annotate ? "full" : "readonly",
        bridgeURL: reportBridgeURL(),
      })
);

/** The highlight's position inside the viewer, or undefined while unlocated. */
const highlightBox = computed(() => {
  if (props.highlight === undefined || state.value === undefined) {
    return undefined;
  }
  const box = htmlHighlightBox(props.highlight, state.value);
  return {
    left: `${box.left}px`,
    top: `${box.top}px`,
    width: `${box.width}px`,
    height: `${box.height}px`,
  };
});

/**
 * Whether the iframe's next `load` is the one a document the parent installed
 * causes. A report that navigates itself also fires `load`, and issuing a fresh
 * nonce and epoch to that document would let it speak for the report the reader
 * opened; only an expected load is activated.
 */
let expectedLoad = false;

// `doc` changes before the iframe's srcdoc is patched, so the watcher has already
// marked the coming load as the parent's by the time it fires.
watch(doc, () => {
  expectedLoad = true;
});

function clearBridgeTimer(): void {
  if (bridgeTimer !== undefined) {
    clearTimeout(bridgeTimer);
    bridgeTimer = undefined;
  }
}

function armBridgeCheck(): void {
  clearBridgeTimer();
  bridgeTimer = setTimeout(() => {
    bridgeTimer = undefined;
    bridgeUnavailable.value = !ready.value;
  }, BRIDGE_READY_TIMEOUT_MS);
}

function onFrameLoad(): void {
  const expected = expectedLoad;
  expectedLoad = false;
  if (!expected) {
    // The report document navigated itself. It must not receive an activation,
    // and whatever it might send carries no epoch the parent issued.
    ready.value = false;
    state.value = undefined;
    clearBridgeTimer();
    bridgeUnavailable.value = true;
    return;
  }
  bridgeUnavailable.value = false;
  // A rebuilt document has its own bridge: the previous document's readiness and
  // geometry must not authorise a locate on the new one, or hide a failed asset.
  ready.value = false;
  state.value = undefined;
  activate();
  armBridgeCheck();
  restoreScroll();
}

/** Put the reader back where they were after an annotation-mode rebuild. */
function restoreScroll(): void {
  const saved = savedScroll;
  if (saved === undefined) {
    return;
  }
  savedScroll = undefined;
  void whenReady(SCROLL_RESTORE_TIMEOUT_MS).then((isReady) => {
    if (isReady) {
      scrollTo(saved.x, saved.y);
    }
  });
}

// The srcdoc recomputes from `annotate`, so record the position before the new
// document replaces the old one.
watch(
  () => props.annotate,
  () => {
    const current = state.value;
    if (current !== undefined) {
      savedScroll = { x: current.scrollX, y: current.scrollY };
    }
  }
);

watch(ready, (isReady) => {
  if (isReady) {
    bridgeUnavailable.value = false;
    clearBridgeTimer();
  }
});

async function load(): Promise<void> {
  controller?.abort();
  controller = new AbortController();
  const signal = controller.signal;

  loading.value = true;
  failure.value = undefined;
  bridgeUnavailable.value = false;
  clearBridgeTimer();
  content.value = undefined;
  contentBytes = undefined;
  // A new document gets a new handshake secret; the old iframe (if any) must not
  // be able to answer for the content that replaces it.
  reset();

  try {
    const response = await props.loadContent(signal);
    contentBytes = response.bytes;
    contentType = response.contentType;
    content.value = new TextDecoder().decode(response.bytes);
  } catch (error: unknown) {
    if (isAborted(error)) {
      return;
    }
    failure.value = failureFor(error);
  } finally {
    if (!signal.aborted) {
      loading.value = false;
    }
  }
}

function failureFor(error: unknown): { title: string; message: string } {
  switch (errorCode(error)) {
    case Code.Unauthenticated:
      return {
        title: t("report.viewer.sessionExpiredTitle"),
        message: t("report.viewer.sessionExpiredDescription"),
      };
    case Code.NotFound:
      return {
        title: t("report.notFoundTitle"),
        message: t("report.notFoundDescription"),
      };
    case Code.ResourceExhausted:
      return {
        title: t("report.viewer.rateLimitedTitle"),
        message: t("report.viewer.rateLimitedDescription"),
      };
    default:
      return {
        title: "",
        message: formatError(error, "report.viewer.loadFailed"),
      };
  }
}

/** Hand the original bytes to the browser; the header's download uses this too. */
async function download(): Promise<void> {
  if (downloading.value) {
    return;
  }
  downloading.value = true;
  try {
    let bytes = contentBytes;
    let type = contentType;
    if (bytes === undefined) {
      const response = await props.loadContent();
      bytes = response.bytes;
      type = response.contentType;
    }
    const blob =
      type === ""
        ? new Blob([bytes as BlobPart])
        : new Blob([bytes as BlobPart], { type });
    downloadBlob(blob, reportFileName(props.title, type));
  } catch {
    // The page header carries the toast for a failed download; this is the same
    // failure, and the report stays on screen either way.
  } finally {
    downloading.value = false;
  }
}

watch(
  () => props.cacheKey,
  () => void load()
);

onBeforeUnmount(() => {
  controller?.abort();
  clearBridgeTimer();
});

/** Where the iframe is on screen, so the page can place a floating affordance. */
function frameRect(): DOMRect | undefined {
  return iframeRef.value?.getBoundingClientRect();
}

defineExpose({ locate, scrollTo, whenReady, state, frameRect });

void load();
</script>
