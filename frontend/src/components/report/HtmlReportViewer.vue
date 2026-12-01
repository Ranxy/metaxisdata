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

        <iframe
          v-if="doc !== undefined"
          :ref="bindFrame"
          :srcdoc="doc"
          sandbox="allow-scripts"
          referrerpolicy="no-referrer"
          :title="title"
          class="min-h-0 w-full flex-1 rounded-lg border border-border bg-background"
          @load="onFrameLoad"
        />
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
  openReportLink,
  useReportHtmlBridge,
} from "@/composables/useReportHtmlBridge";
import { buildReportDoc, reportBridgeURL } from "@/lib/reportDoc";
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

const { t } = useI18n();
const { formatError } = useErrorMessage();
const { iframeRef, nonce, ready, activate, reset } = useReportHtmlBridge({
  // The report is a static document; a link leaves through the page's scheme
  // allow list instead of navigating the sandbox itself.
  onLinkClicked: (link) => {
    openReportLink(link.href);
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

const doc = computed(() =>
  content.value === undefined
    ? undefined
    : buildReportDoc(content.value, {
        nonce: nonce.value,
        // Phase B renders every report read-only; annotation mode arrives with
        // the comment surface, and the composable already understands `full`.
        mode: "readonly",
        bridgeURL: reportBridgeURL(),
      })
);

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
  bridgeUnavailable.value = false;
  activate();
  armBridgeCheck();
}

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

void load();
</script>
