<template>
  <div class="flex items-center gap-2 rounded-md border bg-background px-2 py-1.5">
    <span
      class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground"
      aria-hidden="true"
    >
      <component
        :is="icon"
        class="h-4 w-4"
      />
    </span>
    <div class="min-w-0 flex-1">
      <p
        class="truncate text-xs font-medium"
        :title="file.displayName"
      >
        {{ shortName }}
      </p>
      <p class="truncate text-[11px] text-muted-foreground">
        {{ meta }}
      </p>
    </div>
    <Button
      variant="ghost"
      size="icon"
      class="h-7 w-7 shrink-0"
      :disabled="downloading"
      :aria-busy="downloading || undefined"
      :aria-label="buttonLabel"
      @click="download"
    >
      <Loader2
        v-if="downloading"
        class="h-4 w-4 animate-spin"
      />
      <Download
        v-else
        class="h-4 w-4"
      />
    </Button>
  </div>
</template>

<script setup lang="ts">
import {
  Download,
  FileIcon,
  FileJson,
  FileText,
  ImageIcon,
  Loader2,
  Table,
} from "lucide-vue-next";
import { type Component, computed, onBeforeUnmount, ref } from "vue";
import { useI18n } from "vue-i18n";
import { downloadQualityAgentFile } from "@/api/data-quality";
import { Button } from "@/components/ui/button";
import { notify } from "@/lib/notify";
import type { QualityAgentFile } from "@/types/proto-es/v1/data_quality_service_pb";
import { downloadBlob } from "@/utils/download";
import { isAborted } from "@/utils/error";
import { formatBytes } from "@/utils/format";

/**
 * One delivered file: what it is, how big it is, and a download action.
 *
 * The name is cut in the middle rather than at the end because the tail of a
 * report name carries the version and the extension; `truncate` is the last
 * resort when the middle cut still does not fit. The button is a real button
 * with an accessible name, and the download is aborted when the card unmounts
 * so a canceled page does not leave a stream running.
 */
const props = defineProps<{ file: QualityAgentFile }>();

const { t } = useI18n();

/** Characters the name may use before the middle cut kicks in. */
const NAME_BUDGET = 44;

const downloading = ref(false);
/** The in-flight download, so unmounting cancels it. */
let controller: AbortController | undefined;

/**
 * `report-q3-…-final.csv`: keep the extension and both ends of the stem. A
 * suffix only counts as an extension when it is short and non-empty. Counting
 * by code point rather than UTF-16 unit keeps a name from being cut inside a
 * surrogate pair, which would render a lone half of an emoji.
 */
function middleEllipsis(name: string, max = NAME_BUDGET): string {
  const characters = Array.from(name);
  if (characters.length <= max) {
    return name;
  }
  const dot = name.lastIndexOf(".");
  const suffix = dot > 0 ? Array.from(name.slice(dot)) : [];
  const extension = suffix.length > 0 && suffix.length <= 12 ? suffix : [];
  const stemLength = characters.length - extension.length;
  const budget = max - extension.length - 1;
  if (budget < 2) {
    return name;
  }
  const head = Math.ceil(budget / 2);
  const tail = budget - head;
  return [
    characters.slice(0, head).join(""),
    "…",
    // The tail comes from the stem, so the extension stays whole.
    characters.slice(stemLength - tail, stemLength).join(""),
    extension.join(""),
  ].join("");
}

const shortName = computed(() => middleEllipsis(props.file.displayName));

const meta = computed(() => {
  const parts = [formatBytes(props.file.sizeBytes)];
  if (props.file.contentType !== "") {
    parts.push(props.file.contentType);
  }
  return parts.join(" · ");
});

const icon = computed((): Component => {
  const type = props.file.contentType.toLowerCase();
  const name = props.file.displayName.toLowerCase();
  if (type.startsWith("image/")) {
    return ImageIcon;
  }
  if (
    type.includes("csv") ||
    type.includes("tab-separated") ||
    name.endsWith(".csv") ||
    name.endsWith(".tsv")
  ) {
    return Table;
  }
  if (type.includes("json") || name.endsWith(".json")) {
    return FileJson;
  }
  if (type.startsWith("text/") || /\.(md|markdown|txt|log|html?)$/.test(name)) {
    return FileText;
  }
  return FileIcon;
});

const buttonLabel = computed(() =>
  downloading.value
    ? t("qualityAgent.fileDownloading")
    : t("qualityAgent.fileDownload", { name: props.file.displayName })
);

async function download() {
  if (downloading.value) {
    return;
  }
  controller = new AbortController();
  downloading.value = true;
  try {
    const bytes = await downloadQualityAgentFile(
      props.file.name,
      controller.signal
    );
    // The metadata message carries the type; the RPC only carries bytes.
    const blob =
      props.file.contentType === ""
        ? bytes
        : new Blob([bytes], { type: props.file.contentType });
    downloadBlob(blob, props.file.displayName);
  } catch (error: unknown) {
    if (!isAborted(error)) {
      notify.error(t("qualityAgent.fileDownloadFailed"));
    }
  } finally {
    controller = undefined;
    downloading.value = false;
  }
}

onBeforeUnmount(() => {
  controller?.abort();
});
</script>
