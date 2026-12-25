<template>
  <div class="space-y-4">
    <span
      class="sr-only"
      aria-live="polite"
    >{{ copiedLink ? t("common.copied") : "" }}</span>
    <PageHeader
      :title="t('feishuLinkPreview.title')"
      :description="t('feishuLinkPreview.description')"
    />

    <Alert
      v-if="canList && profileLoaded && !externalUrlValid"
      variant="warning"
    >
      <AlertTriangle
        class="h-4 w-4"
        aria-hidden="true"
      />
      <AlertDescription class="space-y-1">
        <p>{{ t("feishuLinkPreview.externalUrl.warning") }}</p>
        <RouterLink
          class="font-medium underline underline-offset-4"
          to="/settings/general"
        >
          {{ t("feishuLinkPreview.externalUrl.configure") }}
        </RouterLink>
      </AlertDescription>
    </Alert>

    <p
      v-if="!canList"
      class="text-sm text-muted-foreground"
    >
      {{ t("feishuLinkPreview.noPermission") }}
    </p>

    <PageState
      v-else
      :loading="isLoading"
      :error="providersError"
      :title="t('feishuLinkPreview.loadFailed')"
    >
      <template #error>
        <Button
          variant="outline"
          @click="retryLoad"
        >
          {{ t("common.retry") }}
        </Button>
      </template>

      <Card v-if="feishuProviders.length === 0">
        <CardContent class="p-0">
          <EmptyState
            :icon="Eye"
            :title="t('feishuLinkPreview.empty.title')"
            :description="t('feishuLinkPreview.empty.description')"
          >
            <Button
              variant="outline"
              size="sm"
              as-child
            >
              <RouterLink to="/settings/identity-providers">
                {{ t("feishuLinkPreview.empty.action") }}
              </RouterLink>
            </Button>
          </EmptyState>
        </CardContent>
      </Card>

      <template v-else>
        <!-- Provider selection and the way back to the app's credentials. -->
        <div class="flex flex-wrap items-end justify-between gap-3">
          <div class="min-w-0 space-y-1">
            <template v-if="feishuProviders.length > 1">
              <Label for="feishu-link-preview-provider">
                {{ t("feishuLinkPreview.provider.label") }}
              </Label>
              <Select
                :model-value="selectedName"
                @update:model-value="selectProvider"
              >
                <SelectTrigger
                  id="feishu-link-preview-provider"
                  class="w-full max-w-xs"
                >
                  <SelectValue
                    :placeholder="
                      t('feishuLinkPreview.provider.selectPlaceholder')
                    "
                  />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem
                    v-for="provider in feishuProviders"
                    :key="provider.name"
                    :value="provider.name"
                  >
                    {{ provider.title || identityProviderId(provider.name) }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </template>
            <p
              v-else-if="selectedProvider"
              class="text-sm font-medium"
            >
              {{ selectedProvider.title }}
            </p>
            <p
              v-if="selectedProvider"
              class="text-xs text-muted-foreground"
            >
              {{ t("feishuLinkPreview.provider.appId", { appId: selectedAppId }) }}
            </p>
          </div>
          <Button
            variant="outline"
            size="sm"
            as-child
          >
            <RouterLink to="/settings/identity-providers">
              {{ t("feishuLinkPreview.provider.edit") }}
            </RouterLink>
          </Button>
        </div>

        <!-- The switch. An invalid external URL does not disable it: the server
             refuses enabling, and an enabled switch must always be turnable off. -->
        <Card>
          <CardHeader>
            <CardTitle>{{ t("feishuLinkPreview.switch.title") }}</CardTitle>
            <CardDescription>
              {{ t("feishuLinkPreview.switch.hint") }}
            </CardDescription>
          </CardHeader>
          <CardContent>
            <div class="flex items-start gap-3">
              <Checkbox
                id="feishu-link-preview-enabled"
                :checked="linkPreviewEnabled"
                :disabled="!canUpdate || isSaving"
                @update:checked="toggleLinkPreview($event === true)"
              />
              <div class="grid gap-1">
                <Label for="feishu-link-preview-enabled">
                  {{ t("feishuLinkPreview.switch.label") }}
                </Label>
                <p
                  v-if="!canUpdate"
                  class="text-sm text-muted-foreground"
                >
                  {{ t("feishuLinkPreview.switch.readOnly") }}
                </p>
              </div>
            </div>
          </CardContent>
        </Card>

        <!-- Process-local runtime state: never polled, refreshed by hand. -->
        <Card v-if="canGetStatus">
          <CardHeader>
            <div class="flex flex-wrap items-start justify-between gap-3">
              <div class="space-y-1.5">
                <CardTitle>{{ t("feishuLinkPreview.status.title") }}</CardTitle>
                <CardDescription>
                  {{ t("feishuLinkPreview.status.description") }}
                </CardDescription>
              </div>
              <Button
                variant="outline"
                size="sm"
                class="shrink-0"
                :disabled="isLoadingStatus"
                @click="loadStatus"
              >
                <RefreshCw
                  class="mr-2 h-4 w-4"
                  :class="{ 'animate-spin': isLoadingStatus }"
                  aria-hidden="true"
                />
                {{ t("feishuLinkPreview.status.refresh") }}
              </Button>
            </div>
          </CardHeader>
          <CardContent class="space-y-3">
            <Alert
              v-if="statusError"
              variant="destructive"
            >
              <AlertTriangle
                class="h-4 w-4"
                aria-hidden="true"
              />
              <AlertDescription class="break-words">
                {{ statusError }}
              </AlertDescription>
            </Alert>
            <template v-else-if="status">
              <div class="space-y-1">
                <p class="text-sm font-medium">
                  {{ t("feishuLinkPreview.status.connection") }}
                </p>
                <div class="flex flex-wrap items-center gap-2">
                  <Badge :variant="status.connected ? 'success' : 'secondary'">
                    {{
                      status.connected
                        ? t("feishuLinkPreview.status.connected")
                        : t("feishuLinkPreview.status.notConnected")
                    }}
                  </Badge>
                  <span
                    v-if="status.connectionError"
                    class="whitespace-normal break-words text-sm text-destructive"
                  >
                    {{
                      t("feishuLinkPreview.status.connectionError", {
                        error: status.connectionError,
                      })
                    }}
                  </span>
                  <span
                    v-else-if="status.connectionTime"
                    class="text-sm text-muted-foreground"
                  >
                    {{
                      t("feishuLinkPreview.status.connectionSince", {
                        time: formatDateTime(status.connectionTime, locale),
                      })
                    }}
                  </span>
                </div>
              </div>
              <div class="space-y-1">
                <p class="text-sm font-medium">
                  {{ t("feishuLinkPreview.status.lastPreview") }}
                </p>
                <p
                  v-if="status.lastPreviewTime"
                  class="text-sm text-muted-foreground"
                >
                  {{ formatDateTime(status.lastPreviewTime, locale) }} ·
                  {{ outcomeLabel(status.lastPreviewResult) }} ·
                  {{ kindLabel(status.lastPreviewKind) }}
                </p>
                <p
                  v-else
                  class="text-sm text-muted-foreground"
                >
                  {{ t("feishuLinkPreview.status.lastPreviewNone") }}
                </p>
              </div>
            </template>
            <p
              v-else
              class="text-sm text-muted-foreground"
            >
              {{ t("common.loading") }}
            </p>
            <p class="text-xs text-muted-foreground">
              {{ t("feishuLinkPreview.status.processNote") }}
            </p>
          </CardContent>
        </Card>

        <!-- Test links are absolute and only exist for a valid external URL. -->
        <Card v-if="externalUrlValid && (canShowIssues || canReadReports)">
          <CardHeader>
            <CardTitle>{{ t("feishuLinkPreview.verify.title") }}</CardTitle>
            <CardDescription>
              {{ t("feishuLinkPreview.verify.description") }}
            </CardDescription>
          </CardHeader>
          <CardContent class="space-y-4">
            <div
              v-if="canShowIssues"
              class="space-y-2"
            >
              <p class="text-sm font-medium">
                {{ t("feishuLinkPreview.verify.issueLabel") }}
              </p>
              <p
                v-if="isLoadingTestLinks"
                class="text-sm text-muted-foreground"
              >
                {{ t("common.loading") }}
              </p>
              <div
                v-else-if="testIssueLink"
                class="flex flex-col gap-2 sm:flex-row sm:items-center"
              >
                <code
                  class="min-w-0 flex-1 whitespace-normal break-all rounded-md bg-muted px-3 py-2 font-mono text-xs"
                >{{ testIssueLink }}</code>
                <Button
                  variant="outline"
                  size="sm"
                  class="shrink-0"
                  @click="copyLink(testIssueLink, 'issue-link')"
                >
                  <Check
                    v-if="copiedLink === 'issue-link'"
                    class="mr-1.5 h-4 w-4 text-success"
                    aria-hidden="true"
                  />
                  <Copy
                    v-else
                    class="mr-1.5 h-4 w-4"
                    aria-hidden="true"
                  />
                  {{
                    copiedLink === "issue-link"
                      ? t("feishuLinkPreview.verify.copied")
                      : t("feishuLinkPreview.verify.copy")
                  }}
                </Button>
              </div>
              <p
                v-else
                class="text-sm text-muted-foreground"
              >
                {{ t("feishuLinkPreview.verify.noIssues") }}
                <RouterLink
                  class="font-medium text-primary underline underline-offset-4"
                  to="/data-quality/issues"
                >
                  {{ t("feishuLinkPreview.verify.openIssues") }}
                </RouterLink>
              </p>
            </div>

            <div
              v-if="canReadReports"
              class="space-y-2"
            >
              <p class="text-sm font-medium">
                {{ t("feishuLinkPreview.verify.reportLabel") }}
              </p>
              <p
                v-if="isLoadingTestLinks"
                class="text-sm text-muted-foreground"
              >
                {{ t("common.loading") }}
              </p>
              <div
                v-else-if="testReportLink"
                class="flex flex-col gap-2 sm:flex-row sm:items-center"
              >
                <code
                  class="min-w-0 flex-1 whitespace-normal break-all rounded-md bg-muted px-3 py-2 font-mono text-xs"
                >{{ testReportLink }}</code>
                <Button
                  variant="outline"
                  size="sm"
                  class="shrink-0"
                  @click="copyLink(testReportLink, 'report-link')"
                >
                  <Check
                    v-if="copiedLink === 'report-link'"
                    class="mr-1.5 h-4 w-4 text-success"
                    aria-hidden="true"
                  />
                  <Copy
                    v-else
                    class="mr-1.5 h-4 w-4"
                    aria-hidden="true"
                  />
                  {{
                    copiedLink === "report-link"
                      ? t("feishuLinkPreview.verify.copied")
                      : t("feishuLinkPreview.verify.copy")
                  }}
                </Button>
              </div>
              <p
                v-else
                class="text-sm text-muted-foreground"
              >
                {{ t("feishuLinkPreview.verify.noReports") }}
                <RouterLink
                  class="font-medium text-primary underline underline-offset-4"
                  to="/reports"
                >
                  {{ t("feishuLinkPreview.verify.openReports") }}
                </RouterLink>
              </p>
            </div>
          </CardContent>
        </Card>

        <FeishuLinkPreviewGuide
          :external-url="externalUrl"
          :app-id="selectedAppId"
          :base-domain="selectedBaseDomain"
        />
      </template>
    </PageState>
  </div>
</template>

<script setup lang="ts">
import { create } from "@bufbuild/protobuf";
import { AlertTriangle, Check, Copy, Eye, RefreshCw } from "lucide-vue-next";
import { computed, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink } from "vue-router";
import { listQualityIssues } from "@/api/data-quality";
import {
  getFeishuLinkPreviewStatus,
  identityProviderId,
  listIdentityProviders,
  updateIdentityProvider,
} from "@/api/identity-provider";
import { listReports } from "@/api/report";
import { getWorkspaceProfileSetting } from "@/api/setting";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import FeishuLinkPreviewGuide from "@/components/settings/FeishuLinkPreviewGuide.vue";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useErrorHandler } from "@/composables/useErrorHandler";
import { useOneShot } from "@/composables/useTimers";
import { notify } from "@/lib/notify";
import { useAuthStore } from "@/store/modules/auth";
import type { QualityIssue } from "@/types/proto-es/v1/data_quality_service_pb";
import {
  FeishuIdentityProviderConfigSchema,
  type FeishuLinkPreviewStatus,
  type IdentityProvider,
  IdentityProviderConfigSchema,
  IdentityProviderSchema,
  IdentityProviderType,
} from "@/types/proto-es/v1/identity_provider_service_pb";
import type { Report } from "@/types/proto-es/v1/report_service_pb";
import { formatDateTime } from "@/utils/datetime";
import { buildFeishuLinkPreviewSetup } from "@/utils/feishuLinkPreview";
import { reportPath, reportRouteParams } from "@/utils/report";

const { t, locale } = useI18n();
const authStore = useAuthStore();
const { formatError, handleError } = useErrorHandler();

const canList = computed(() =>
  authStore.hasPermission("metaxisdata.identityProviders.list")
);
const canGetStatus = computed(() =>
  authStore.hasPermission("metaxisdata.identityProviders.get")
);
const canUpdate = computed(() =>
  authStore.hasPermission("metaxisdata.identityProviders.update")
);
const canListIssues = computed(() =>
  authStore.hasPermission("metaxisdata.dataQuality.issues.list")
);
// A preview is authorized by dataQuality.issues.get. A role that can list but
// not get would see a test link whose preview and page are denied, so both
// permissions are required before offering an Issue test link.
const canShowIssues = computed(
  () =>
    canListIssues.value &&
    authStore.hasPermission("metaxisdata.dataQuality.issues.get")
);
const canReadReports = computed(() =>
  authStore.hasPermission("metaxisdata.reports.read")
);

const externalUrl = ref("");
const profileLoaded = ref(false);
const isLoading = ref(true);
const providersError = ref("");
const feishuProviders = ref<IdentityProvider[]>([]);
const selectedName = ref("");

const selectedProvider = computed<IdentityProvider | undefined>(
  () =>
    feishuProviders.value.find(
      (provider) => provider.name === selectedName.value
    ) ?? feishuProviders.value[0]
);
const selectedFeishuConfig = computed(() => {
  const config = selectedProvider.value?.config?.config;
  return config?.case === "feishuConfig" ? config.value : undefined;
});
const selectedAppId = computed(() => selectedFeishuConfig.value?.appId ?? "");
const selectedBaseDomain = computed(
  () => selectedFeishuConfig.value?.baseDomain ?? ""
);
const linkPreviewEnabled = computed(
  () => selectedFeishuConfig.value?.linkPreviewEnabled ?? false
);
const setup = computed(() =>
  buildFeishuLinkPreviewSetup(
    externalUrl.value,
    selectedAppId.value,
    selectedBaseDomain.value
  )
);
const externalUrlValid = computed(() => setup.value.externalUrlValid);

const status = ref<FeishuLinkPreviewStatus>();
const statusError = ref("");
const isLoadingStatus = ref(false);

const latestIssue = ref<QualityIssue>();
const latestReport = ref<Report>();
const isLoadingTestLinks = ref(true);

// Test links are the absolute URLs the preview callback matches, so the
// operator can paste exactly what the product would put in a notification.
const testIssueLink = computed(() => {
  const issue = latestIssue.value;
  if (!issue || setup.value.externalBase === "") {
    return "";
  }
  return `${setup.value.externalBase}/data-quality/issues/${issue.name}`;
});
const testReportLink = computed(() => {
  const report = latestReport.value;
  if (!report || setup.value.externalBase === "") {
    return "";
  }
  const params = reportRouteParams(report.name);
  if (!params) {
    return "";
  }
  return `${setup.value.externalBase}${reportPath(params.workspace, params.reportId)}`;
});

const isSaving = ref(false);
const copiedLink = ref("");
let copiedLinkID = "";
const resetCopiedLink = useOneShot(() => {
  if (copiedLink.value === copiedLinkID) {
    copiedLink.value = "";
  }
}, 2000);

function outcomeLabel(result: string): string {
  switch (result) {
    case "ok":
      return t("feishuLinkPreview.status.outcome.ok");
    case "unlinked":
      return t("feishuLinkPreview.status.outcome.unlinked");
    case "denied":
      return t("feishuLinkPreview.status.outcome.denied");
    case "unknown":
      return t("feishuLinkPreview.status.outcome.unknown");
    case "error":
      return t("feishuLinkPreview.status.outcome.error");
    case "timeout":
      return t("feishuLinkPreview.status.outcome.timeout");
    case "overloaded":
      return t("feishuLinkPreview.status.outcome.overloaded");
    default:
      return t("feishuLinkPreview.status.outcome.other");
  }
}

function kindLabel(kind: string): string {
  switch (kind) {
    case "issue":
      return t("feishuLinkPreview.status.kind.issue");
    case "report":
      return t("feishuLinkPreview.status.kind.report");
    default:
      return t("feishuLinkPreview.status.kind.other");
  }
}

async function loadExternalUrl() {
  try {
    externalUrl.value = (await getWorkspaceProfileSetting()).externalUrl ?? "";
  } catch {
    // An unreadable profile leaves the warning in place; no toast on load.
    externalUrl.value = "";
  } finally {
    profileLoaded.value = true;
  }
}

async function loadProviders(showLoading = true) {
  if (showLoading) {
    isLoading.value = true;
  }
  providersError.value = "";
  try {
    const providers = await listIdentityProviders();
    feishuProviders.value = providers.filter(
      (provider) => provider.type === IdentityProviderType.FEISHU
    );
    if (
      !feishuProviders.value.some(
        (provider) => provider.name === selectedName.value
      )
    ) {
      selectedName.value = feishuProviders.value[0]?.name ?? "";
    }
  } catch (error) {
    providersError.value = formatError(error);
    feishuProviders.value = [];
  } finally {
    if (showLoading) {
      isLoading.value = false;
    }
  }
}

async function loadStatus() {
  const provider = selectedProvider.value;
  if (!provider || !canGetStatus.value) {
    status.value = undefined;
    statusError.value = "";
    return;
  }
  const requestedName = provider.name;
  isLoadingStatus.value = true;
  statusError.value = "";
  try {
    const next = await getFeishuLinkPreviewStatus(requestedName);
    // A slow answer for a provider that is no longer selected must not replace
    // the current provider's status.
    if (selectedProvider.value?.name === requestedName) {
      status.value = next;
    }
  } catch (error) {
    if (selectedProvider.value?.name === requestedName) {
      status.value = undefined;
      statusError.value = `${t("feishuLinkPreview.status.loadFailed")}: ${formatError(error)}`;
    }
  } finally {
    if (selectedProvider.value?.name === requestedName) {
      isLoadingStatus.value = false;
    }
  }
}

async function loadLatestIssue(): Promise<QualityIssue | undefined> {
  try {
    const page = await listQualityIssues({ pageSize: 1 });
    return page.items[0];
  } catch {
    // A missing list permission or a failed read hides the link, not the page.
    return undefined;
  }
}

async function loadLatestReport(): Promise<Report | undefined> {
  try {
    const page = await listReports({ pageSize: 1 });
    return page.items[0];
  } catch {
    return undefined;
  }
}

async function loadTestLinks() {
  if (!externalUrlValid.value) {
    isLoadingTestLinks.value = false;
    return;
  }
  isLoadingTestLinks.value = true;
  try {
    const [issue, report] = await Promise.all([
      canShowIssues.value ? loadLatestIssue() : Promise.resolve(undefined),
      canReadReports.value ? loadLatestReport() : Promise.resolve(undefined),
    ]);
    latestIssue.value = issue;
    latestReport.value = report;
  } finally {
    isLoadingTestLinks.value = false;
  }
}

async function loadDetails() {
  if (feishuProviders.value.length === 0) {
    return;
  }
  await Promise.all([loadStatus(), loadTestLinks()]);
}

async function retryLoad() {
  await loadProviders();
  await loadDetails();
}

function selectProvider(value: unknown) {
  if (typeof value !== "string" || value === selectedName.value) {
    return;
  }
  selectedName.value = value;
  // Drop the previous provider's answer immediately; the new request owns the
  // card until it resolves.
  status.value = undefined;
  statusError.value = "";
  void loadStatus();
}

async function toggleLinkPreview(enabled: boolean) {
  const provider = selectedProvider.value;
  const feishu = selectedFeishuConfig.value;
  if (!provider || !feishu || isSaving.value) {
    return;
  }
  isSaving.value = true;
  try {
    // The list read never returns the stored secret; an empty one on update
    // keeps it. Every other field travels so only the flag changes.
    const updated = create(IdentityProviderSchema, {
      name: provider.name,
      title: provider.title,
      domain: provider.domain,
      type: provider.type,
      config: create(IdentityProviderConfigSchema, {
        config: {
          case: "feishuConfig",
          value: create(FeishuIdentityProviderConfigSchema, {
            appId: feishu.appId,
            appSecret: "",
            oauthDomain: feishu.oauthDomain,
            baseDomain: feishu.baseDomain,
            scopes: [...feishu.scopes],
            linkPreviewEnabled: enabled,
          }),
        },
      }),
    });
    await updateIdentityProvider(updated, ["config"]);
    if (enabled) {
      notify.success(t("feishuLinkPreview.switch.enabled"));
    } else {
      notify.success(t("feishuLinkPreview.switch.disabled"));
    }
    // Keep the page in place while the switch confirms the stored value.
    await loadProviders(false);
    await loadStatus();
  } catch (error) {
    notify.error(
      `${t("feishuLinkPreview.switch.saveFailed")}: ${formatError(error)}`
    );
  } finally {
    isSaving.value = false;
  }
}

async function copyLink(value: string, key: string) {
  try {
    await navigator.clipboard.writeText(value);
    copiedLink.value = key;
    copiedLinkID = key;
    resetCopiedLink.start();
  } catch (error) {
    handleError(error, "common.copyFailed");
  }
}

onMounted(async () => {
  await loadExternalUrl();
  if (!canList.value) {
    isLoading.value = false;
    return;
  }
  await loadProviders();
  await loadDetails();
});
</script>
