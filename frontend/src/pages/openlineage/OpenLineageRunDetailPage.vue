<template>
  <div class="space-y-4">
    <!-- The run's state belongs next to the title: the page exists to answer
         "did this run succeed?", and it used to answer it nowhere outside the
         raw payload. PageHeader is used directly so the badge can sit in the
         `title-extra` slot. -->
    <PageHeader
      eyebrow="OpenLineage"
      :title="run?.jobName || t('openlineage.events')"
      :description="t('openlineage.runDetailDescription')"
    >
      <template #title-extra>
        <Badge
          v-if="run"
          :variant="openLineageStatusVariant(run.eventType)"
        >
          {{ t(openLineageStatusKey(run.eventType)) }}
        </Badge>
      </template>
      <template #actions>
        <Button v-if="runLogUrl" variant="secondary" asChild>
          <a :href="runLogUrl" target="_blank" rel="noreferrer noopener">
            {{ t("openlineageSettings.openRunLogInAirflow") }}
          </a>
        </Button>
        <Button variant="outline" @click="goBack">
          {{ t("openlineage.backToEvents") }}
        </Button>
      </template>
    </PageHeader>

    <p class="-mt-2 break-all font-mono text-sm text-muted-foreground">
      {{ run?.guid || currentGuid }}
    </p>

    <div v-if="isLoading" class="p-8 flex justify-center">
      <AppLoading />
    </div>

    <div v-else-if="run" class="space-y-6">
      <div class="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
        <Card>
          <CardHeader>
            <CardTitle>{{ t("openlineage.nextActions") }}</CardTitle>
            <CardDescription>{{ t("openlineage.runNextActionsDescription") }}</CardDescription>
          </CardHeader>
          <CardContent class="flex flex-col gap-3">
            <Button variant="outline" :disabled="!run.taskGuid" @click="openJobDetail">
              {{ t("openlineage.openJobDetail") }}
            </Button>
            <Button
              variant="outline"
              :disabled="!run.taskGuid || !hasRelatedDatasets"
              @click="openGraph"
            >
              {{ t("openlineage.openGraph") }}
            </Button>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>{{ t("openlineage.relatedDatasets") }}</CardTitle>
            <CardDescription>{{ t("openlineage.relatedDatasetsDescription") }}</CardDescription>
          </CardHeader>
          <CardContent class="space-y-4">
            <div>
              <div class="mb-2 text-sm font-medium text-muted-foreground">
                {{ t("openlineage.inputs") }}
              </div>
              <div v-if="inputDatasets.length > 0" class="space-y-2">
                <button
                  v-for="dataset in inputDatasets"
                  :key="`input-${dataset.namespace}-${dataset.name}`"
                  class="w-full rounded-md border px-3 py-2 text-left transition-colors hover:bg-accent hover:text-accent-foreground"
                  type="button"
                  @click="openDatasetSearch(dataset.namespace, dataset.name)"
                >
                  <div class="font-medium">{{ dataset.name }}</div>
                  <div class="font-mono text-xs text-muted-foreground">{{ dataset.namespace }}</div>
                </button>
              </div>
              <p v-else class="text-sm text-muted-foreground">
                {{ t("openlineage.noInputs") }}
              </p>
            </div>

            <div>
              <div class="mb-2 text-sm font-medium text-muted-foreground">
                {{ t("openlineage.outputs") }}
              </div>
              <div v-if="outputDatasets.length > 0" class="space-y-2">
                <button
                  v-for="dataset in outputDatasets"
                  :key="`output-${dataset.namespace}-${dataset.name}`"
                  class="w-full rounded-md border px-3 py-2 text-left transition-colors hover:bg-accent hover:text-accent-foreground"
                  type="button"
                  @click="openDatasetSearch(dataset.namespace, dataset.name)"
                >
                  <div class="font-medium">{{ dataset.name }}</div>
                  <div class="font-mono text-xs text-muted-foreground">{{ dataset.namespace }}</div>
                </button>
              </div>
              <p v-else class="text-sm text-muted-foreground">
                {{ t("openlineage.noOutputs") }}
              </p>
            </div>
          </CardContent>
        </Card>
      </div>

      <Alert v-if="extractionErrors.length > 0" variant="destructive">
        <AlertTitle>{{ t("openlineage.extractionErrorTitle") }}</AlertTitle>
        <AlertDescription>
          <p>{{ t("openlineage.extractionErrorDescription") }}</p>
          <ul class="mt-3 space-y-3">
            <li v-for="(error, index) in extractionErrors" :key="index">
              <div>{{ error.message }}</div>
              <code
                v-if="error.task"
                class="mt-1 block whitespace-pre-wrap break-all rounded-md bg-muted p-2 text-xs"
              >
                {{ error.task }}
              </code>
            </li>
          </ul>
        </AlertDescription>
      </Alert>

      <Alert v-else-if="unparsedSQL" variant="destructive">
        <AlertTitle>{{ t("openlineage.unparsedSQLTitle") }}</AlertTitle>
        <AlertDescription>{{ t("openlineage.unparsedSQLDescription") }}</AlertDescription>
      </Alert>

      <Card>
        <CardHeader>
          <CardTitle>{{ t("openlineage.runSummary") }}</CardTitle>
          <CardDescription>{{ t("openlineageSettings.runSummaryDescription") }}</CardDescription>
        </CardHeader>
        <CardContent>
          <div class="grid gap-4 md:grid-cols-2">
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.runId") }}</div>
              <div class="font-mono text-sm break-all">{{ run.runId }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineage.eventType") }}</div>
              <Badge :variant="openLineageStatusVariant(run.eventType)">
                {{ t(openLineageStatusKey(run.eventType)) }}
              </Badge>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.eventTime") }}</div>
              <div>{{ formatTimestamp(run.eventTime) }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.namespace") }}</div>
              <div class="font-mono text-sm break-all">{{ run.jobNamespace }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.jobName") }}</div>
              <div>{{ run.jobName }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.jobType") }}</div>
              <div>{{ run.jobType || "-" }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.producer") }}</div>
              <div class="break-all">{{ run.producer || "-" }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.integration") }}</div>
              <div>{{ run.integration || "-" }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.processingType") }}</div>
              <div>{{ run.processingType || "-" }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.sourceLabel") }}</div>
              <div>{{ run.source || "-" }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.inputCount") }}</div>
              <div>{{ run.inputCount }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.outputCount") }}</div>
              <div>{{ run.outputCount }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.parentJob") }}</div>
              <div>{{ formatJobRef(run.parentJobNamespace, run.parentJobName) }}</div>
            </div>
            <div>
              <div class="text-sm text-muted-foreground">{{ t("openlineageSettings.rootJob") }}</div>
              <div>{{ formatJobRef(run.rootJobNamespace, run.rootJobName) }}</div>
            </div>
          </div>
        </CardContent>
      </Card>

      <!-- The payload is the evidence, not the page: it starts collapsed so a
           >1000px JSON wall does not dominate the run, and it is copyable. No
           inner scroller — the page's `main` stays the only scroll container. -->
      <Card>
        <CardHeader class="flex flex-row flex-wrap items-start justify-between gap-3 space-y-0">
          <div class="min-w-0 space-y-1">
            <CardTitle>{{ t("openlineage.eventPayload") }}</CardTitle>
          </div>
          <div class="flex flex-wrap items-center gap-1">
            <Button
              variant="ghost"
              size="sm"
              :disabled="!formattedPayload"
              @click="copyPayload"
            >
              <Check
                v-if="copied"
                class="mr-2 h-4 w-4"
              />
              <Copy
                v-else
                class="mr-2 h-4 w-4"
              />
              {{ copied ? t("common.copied") : t("openlineage.copyPayload") }}
            </Button>
            <Button
              variant="outline"
              size="sm"
              @click="payloadOpen = !payloadOpen"
            >
              {{ payloadOpen ? t("openlineage.hidePayload") : t("openlineage.showPayload") }}
            </Button>
          </div>
        </CardHeader>
        <CardContent v-if="payloadOpen">
          <pre class="rounded-md bg-muted p-4 text-xs leading-6 whitespace-pre-wrap break-words">{{ formattedPayload }}</pre>
        </CardContent>
      </Card>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { Timestamp } from "@bufbuild/protobuf/wkt";
import { Check, Copy } from "lucide-vue-next";
import { computed, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { useRoute, useRouter } from "vue-router";
import { getOpenLineageRun } from "@/api/openlineage";
import AppLoading from "@/components/common/AppLoading.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { useErrorHandler } from "@/composables/useErrorHandler";
import { useOneShot } from "@/composables/useTimers";
import {
  extractOpenLineageExtractionErrors,
  hasOpenLineageUnparsedSQL,
} from "@/lib/openlineage";
import type { OpenLineageRun } from "@/types/proto-es/v1/openlineage_service_pb";
import { formatDateTime } from "@/utils/datetime";
import { guidToRouteParams } from "@/utils/guid";
import {
  openLineageStatusKey,
  openLineageStatusVariant,
} from "@/utils/openlineageStatus";
import { safeExternalUrl } from "@/utils/safeUrl";

const route = useRoute();
const router = useRouter();
const { t, locale } = useI18n();
const { handleError } = useErrorHandler();

const isLoading = ref(false);
const run = ref<OpenLineageRun | null>(null);
const payloadOpen = ref(false);
const copied = ref(false);

/** The "copied" confirmation is a short-lived acknowledgement, not state. */
const resetCopied = useOneShot(() => {
  copied.value = false;
}, 2000);

async function copyPayload() {
  if (!formattedPayload.value) {
    return;
  }
  await navigator.clipboard.writeText(formattedPayload.value);
  copied.value = true;
  resetCopied.start();
}

const currentGuid = computed(() => {
  const guidParam = route.params.guid;
  return Array.isArray(guidParam) ? guidParam[0] : (guidParam ?? "");
});

// Derived server-side from a caller-supplied facet, so it is validated again
// before it is bound to an href.
const runLogUrl = computed(() => safeExternalUrl(run.value?.airflowRunLogUrl));

const formattedPayload = computed(() => {
  if (!run.value?.rawPayload) return "";
  try {
    return JSON.stringify(JSON.parse(run.value.rawPayload), null, 2);
  } catch {
    return run.value.rawPayload;
  }
});

// The run's stored references, not the raw payload: a producer such as Flink
// reports its datasets on START and then sends a bare terminal event, so the
// latest payload names no dataset even though the run did.
const inputDatasets = computed(() => {
  return run.value?.inputDatasets ?? [];
});

const outputDatasets = computed(() => {
  return run.value?.outputDatasets ?? [];
});

/** A run graph is the datasets this run referenced and their lineage. */
const hasRelatedDatasets = computed(() => {
  return inputDatasets.value.length > 0 || outputDatasets.value.length > 0;
});

// An event that carries SQL but no dataset says "this run has no lineage"; the
// producer meant to contribute some and the extractor dropped it all.
const unparsedSQL = computed(() => {
  return hasOpenLineageUnparsedSQL(run.value?.rawPayload ?? "");
});

// A statement the extractor could not parse contributes no lineage and leaves
// only this run facet, so the run reads as if its SQL had less lineage.
const extractionErrors = computed(() => {
  return extractOpenLineageExtractionErrors(run.value?.rawPayload ?? "");
});

function formatTimestamp(ts: Timestamp | undefined): string {
  return formatDateTime(ts, locale.value);
}

function formatJobRef(namespace: string, name: string): string {
  if (!namespace && !name) return "-";
  if (!namespace) return name;
  if (!name) return namespace;
  return `${namespace} / ${name}`;
}

function goBack() {
  const from = route.query.from;
  if (typeof from === "string" && from.length > 0) {
    router.push(from);
    return;
  }

  router.push({ name: "OpenLineageEvents" });
}

function openDatasetSearch(namespace: string, name: string) {
  router.push({
    name: "OpenLineageDatasets",
    query: {
      search: `${namespace} ${name}`,
      from: route.fullPath,
    },
  });
}

function openJobDetail() {
  if (!run.value?.taskGuid) {
    return;
  }

  router.push({
    name: "OpenLineageTaskDetail",
    params: { guid: run.value.taskGuid },
    query: { from: route.fullPath },
  });
}

function openGraph() {
  if (!run.value?.taskGuid || !hasRelatedDatasets.value) {
    return;
  }

  router.push({
    name: "LineageGraph",
    params: { guid: guidToRouteParams(run.value.taskGuid) },
    query: {
      metaType: "100",
      from: route.fullPath,
    },
  });
}

async function fetchRun() {
  if (!currentGuid.value) return;
  isLoading.value = true;
  try {
    run.value = await getOpenLineageRun(currentGuid.value);
  } catch (error) {
    handleError(error);
  } finally {
    isLoading.value = false;
  }
}

onMounted(() => {
  fetchRun();
});
</script>
