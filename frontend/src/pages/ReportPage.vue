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
          v-if="canManageSharing"
          variant="outline"
          @click="shareOpen = true"
        >
          <Share2 class="mr-2 h-4 w-4" />
          {{ t("report.share") }}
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
        <div
          v-if="isMarkdown"
          class="mx-auto w-full max-w-4xl"
        >
          <Card>
            <CardContent class="pt-6">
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
        </div>

        <!-- The report's own bytes in a sandboxed iframe; the viewer fetches the
             content itself so a failed read can offer the download in place. -->
        <HtmlReportViewer
          v-else-if="isHtml"
          :title="report.title"
          :cache-key="name"
          :load-content="loadHtmlContent"
          class="min-h-0 flex-1"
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
      </template>
    </PageState>

    <ReportShareDialog
      v-if="report"
      :open="shareOpen"
      :report="report"
      @update:open="shareOpen = $event"
      @saved="onSharingSaved"
    />
  </div>
</template>

<script setup lang="ts">
import { Code } from "@connectrpc/connect";
import {
  ArrowLeft,
  Download,
  Loader2,
  RefreshCcw,
  Share2,
} from "lucide-vue-next";
import { computed, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink, useRoute } from "vue-router";
import { getReport, getReportContent, type ReportContent } from "@/api/report";
import { AsyncMarkdown } from "@/components/common/AsyncMarkdown";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import HtmlReportViewer from "@/components/report/HtmlReportViewer.vue";
import ReportShareDialog from "@/components/report/ReportShareDialog.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { notify } from "@/lib/notify";
import { prepareReportMarkdown } from "@/lib/reportMarkdown";
import {
  type Report,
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
 */

const { t, locale } = useI18n();
const route = useRoute();
const { formatError } = useErrorMessage();

const report = ref<Report>();
const content = ref("");
const isLoading = ref(true);
const downloading = ref(false);
const shareOpen = ref(false);
const error = ref("");
const errorTitle = ref("");
const notFound = ref(false);

/** The load that issued the current request; a stale response must not win. */
let loadTicket = 0;

/** The bytes already fetched for the preview, reused by a download. */
let contentBytes: Uint8Array | undefined;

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
  } catch (e: unknown) {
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
    }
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

/** The sharing write answers with the report's new state; replace the stale one. */
function onSharingSaved(saved: Report) {
  report.value = saved;
  shareOpen.value = false;
  notify.success(t("report.sharing.saved"));
}

onMounted(() => void load());
</script>
