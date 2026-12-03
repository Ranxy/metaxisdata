<template>
  <div class="mx-auto flex w-full max-w-4xl flex-col gap-4 px-4 py-6 sm:px-6">
    <header class="space-y-2">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="min-w-0 space-y-2">
          <p class="text-xs font-medium uppercase tracking-wide text-muted-foreground">
            {{ t("publicReport.eyebrow") }}
          </p>
          <h1 class="text-balance text-2xl font-semibold tracking-tight">
            {{ pageTitle }}
          </h1>
        </div>
        <Button
          v-if="report"
          variant="outline"
          size="sm"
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
      </div>

      <div
        v-if="report"
        class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground"
      >
        <Badge variant="secondary">
          {{ t(reportFormatLabelKey(report.format?.viewer ?? ReportViewer.UNSPECIFIED)) }}
        </Badge>
        <span
          v-if="report.ownerDisplayName"
          class="truncate"
          :title="report.ownerDisplayName"
        >
          {{ t("report.ownedBy", { name: report.ownerDisplayName }) }}
        </span>
        <span
          v-if="report.createTime"
          :title="formatDateTime(report.createTime, locale)"
        >
          {{ t("report.createdAt", { time: formatRelativeTime(report.createTime, locale) }) }}
        </span>
      </div>
    </header>

    <!-- The link is read-only by design: annotations need a workspace member
         identity, and a public page never shows the workspace's discussion.
         The sign-in offer promises commenting, so it is only shown while the
         report accepts comments. -->
    <p
      v-if="report"
      class="rounded-md border border-border/70 bg-muted/40 px-3 py-2 text-xs text-muted-foreground"
    >
      {{ t("publicReport.readOnlyNotice") }}
      <RouterLink
        v-if="report.commentsEnabled"
        :to="signInTarget"
        class="font-medium text-primary underline-offset-4 hover:underline"
      >
        {{ t("publicReport.signInToComment") }}
      </RouterLink>
    </p>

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
      </template>

      <template v-if="report">
        <div
          v-if="isMarkdown"
          class="rounded-lg border bg-card shadow-e1"
        >
          <div class="p-4 sm:p-6">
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
          </div>
        </div>

        <HtmlReportViewer
          v-else-if="isHtml"
          :title="report.title"
          :cache-key="token"
          :load-content="loadSharedContent"
          class="h-[75vh] min-h-[480px]"
        />

        <EmptyState
          v-else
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
      </template>
    </PageState>
  </div>
</template>

<script setup lang="ts">
import { Code } from "@connectrpc/connect";
import { Download, Loader2 } from "lucide-vue-next";
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink, useRoute } from "vue-router";
import {
  getSharedReport,
  getSharedReportContent,
  type SharedReportContent,
} from "@/api/report";
import { AsyncMarkdown } from "@/components/common/AsyncMarkdown";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import HtmlReportViewer from "@/components/report/HtmlReportViewer.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { BRAND_NAME } from "@/lib/brand";
import { notify } from "@/lib/notify";
import { prepareReportMarkdown } from "@/lib/reportMarkdown";
import {
  ReportViewer,
  type SharedReport,
} from "@/types/proto-es/v1/report_service_pb";
import { formatDateTime, formatRelativeTime } from "@/utils/datetime";
import { downloadBlob } from "@/utils/download";
import { errorCode } from "@/utils/error";
import { reportFileName, reportFormatLabelKey } from "@/utils/report";

/**
 * The anonymous report page behind `/share/:token`.
 *
 * The token is the whole authorization, so this page talks only to the two
 * anonymous reads and never asks for the session. Everything the page renders
 * comes from the SharedReport whitelist, and the download reuses the same bytes
 * the viewer already fetched. Annotations and the sharing graph are absent by
 * design; the sign-in affordance is how a reader becomes a workspace member.
 */

const { t, locale } = useI18n();
const route = useRoute();
const { formatError } = useErrorMessage();

const report = ref<SharedReport>();
const content = ref("");
const isLoading = ref(true);
const downloading = ref(false);
const error = ref("");
const errorTitle = ref("");

const token = computed(() => String(route.params.token ?? ""));

/** The markdown bytes already fetched, so a download re-encodes nothing. */
let contentBytes: Uint8Array | undefined;

/** Restored on unmount so the app's own title is not lost. */
const previousTitle = typeof document === "undefined" ? "" : document.title;

/** The page keeps one h1 even while loading or after the link is refused. */
const pageTitle = computed(() => {
  if (report.value) {
    return report.value.title || t("publicReport.untitled");
  }
  if (!isLoading.value && errorTitle.value !== "") {
    return errorTitle.value;
  }
  return t("publicReport.eyebrow");
});

const isMarkdown = computed(
  () => report.value?.format?.viewer === ReportViewer.MARKDOWN
);

const isHtml = computed(
  () => report.value?.format?.viewer === ReportViewer.HTML
);

const displayContent = computed(() =>
  report.value === undefined
    ? content.value
    : prepareReportMarkdown(content.value, report.value.title)
);

/**
 * The anonymous projection deliberately carries no report name, so there is no
 * workspace URL to open. The reports list is the honest destination: signing in
 * from the public page used to redirect back to this same read-only page, which
 * cannot comment either.
 */
const signInTarget = { name: "Reports" };

async function load() {
  isLoading.value = true;
  error.value = "";
  errorTitle.value = "";
  report.value = undefined;
  content.value = "";
  contentBytes = undefined;

  try {
    const loaded = await getSharedReport(token.value);
    report.value = loaded;
    if (typeof document !== "undefined") {
      document.title = loaded.title || BRAND_NAME;
    }
    if (loaded.format?.viewer === ReportViewer.MARKDOWN) {
      const response = await getSharedReportContent(token.value);
      contentBytes = response.bytes;
      content.value = new TextDecoder().decode(response.bytes);
    }
  } catch (e: unknown) {
    if (errorCode(e) === Code.NotFound) {
      errorTitle.value = t("publicReport.unavailableTitle");
      error.value = t("publicReport.unavailableDescription");
    } else if (errorCode(e) === Code.ResourceExhausted) {
      errorTitle.value = t("report.viewer.rateLimitedTitle");
      error.value = t("report.viewer.rateLimitedDescription");
    } else {
      error.value = formatError(e, "publicReport.loadFailed");
    }
  } finally {
    isLoading.value = false;
  }
}

/** The viewer fetches its own bytes through this read. */
function loadSharedContent(signal?: AbortSignal) {
  return getSharedReportContent(token.value, signal);
}

/** Download the stored bytes under the report's title and format extension. */
async function download() {
  if (!report.value || downloading.value) {
    return;
  }
  downloading.value = true;
  try {
    let fetched: SharedReportContent;
    if (contentBytes !== undefined) {
      fetched = {
        bytes: contentBytes,
        contentType: report.value.format?.contentType ?? "",
      };
    } else {
      fetched = await getSharedReportContent(token.value);
    }
    const contentType =
      fetched.contentType || report.value.format?.contentType || "";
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

onMounted(() => void load());

onBeforeUnmount(() => {
  if (typeof document !== "undefined") {
    document.title = previousTitle;
  }
});
</script>
