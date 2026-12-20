<template>
  <div class="space-y-4">
    <PageHeader
      :title="t('applicationManagement.title')"
      :description="t('applicationManagement.pageDescription')"
    >
      <template #actions>
        <Button
          v-if="canCreate"
          @click="openCreate"
        >
          <Plus class="mr-2 h-4 w-4" />
          {{ t("applicationManagement.create") }}
        </Button>
      </template>
    </PageHeader>

    <Card>
      <PageState
        :loading="isLoading"
        :error="error"
        :title="t('applicationManagement.fetchError')"
      >
        <template #error>
          <Button
            variant="outline"
            size="sm"
            @click="resetPage"
          >
            <RefreshCcw class="mr-2 h-4 w-4" />
            {{ t("common.retry") }}
          </Button>
        </template>

        <EmptyState
          v-if="applications.length === 0"
          :icon="AppWindow"
          :title="t('applicationManagement.noApplications')"
          :description="t('applicationManagement.noApplicationsHint')"
        />

        <div v-else>
          <!-- Below md the row actions do not fit beside the columns, so each
               application becomes a card with its actions in reach. -->
          <div class="space-y-3 p-4 md:hidden">
            <div
              v-for="application in applications"
              :key="application.name"
              class="min-w-0 space-y-3 rounded-lg border p-4"
            >
              <div class="flex items-start justify-between gap-3">
                <div class="min-w-0">
                  <div class="truncate font-medium">{{ application.displayName }}</div>
                  <div class="truncate text-xs text-muted-foreground">
                    {{ application.applicationId }}
                  </div>
                </div>
                <Badge :variant="application.disabled ? 'secondary' : 'success'">
                  {{
                    application.disabled
                      ? t("applicationManagement.stopped")
                      : t("applicationManagement.active")
                  }}
                </Badge>
              </div>
              <p
                v-if="application.description"
                class="break-words text-sm text-muted-foreground"
              >
                {{ application.description }}
              </p>
              <p class="text-xs text-muted-foreground">
                {{ t("applicationManagement.createdAt") }}:
                {{ formatDateTime(application.createdAt, locale, { seconds: false }) }}
              </p>
              <div class="flex flex-wrap gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  @click="openKeys(application)"
                >
                  <KeyRound class="mr-2 h-4 w-4" />
                  {{ t("applicationManagement.keys") }}
                </Button>
                <Button
                  v-if="canUpdate"
                  variant="outline"
                  size="sm"
                  :disabled="togglingName === application.name"
                  @click="requestToggle(application)"
                >
                  {{
                    application.disabled
                      ? t("applicationManagement.enable")
                      : t("applicationManagement.stop")
                  }}
                </Button>
                <Button
                  v-if="canDelete"
                  variant="outline"
                  size="sm"
                  :aria-label="t('common.delete')"
                  :title="t('common.delete')"
                  @click="confirmDelete(application)"
                >
                  <Trash2 class="h-4 w-4" />
                </Button>
              </div>
            </div>
          </div>

          <div class="hidden md:block">
            <Table
              role="region"
              tabindex="0"
              :aria-label="t('applicationManagement.tableLabel')"
            >
              <TableHeader>
                <TableRow>
                  <TableHead>{{ t("applicationManagement.application") }}</TableHead>
                  <TableHead>{{ t("applicationManagement.description") }}</TableHead>
                  <TableHead>{{ t("applicationManagement.state") }}</TableHead>
                  <TableHead>{{ t("applicationManagement.createdAt") }}</TableHead>
                  <TableHead class="w-64 text-right">
                    {{ t("applicationManagement.actions") }}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow
                  v-for="application in applications"
                  :key="application.name"
                >
                  <TableCell>
                    <div class="font-medium">{{ application.displayName }}</div>
                    <div class="text-xs text-muted-foreground">
                      {{ application.applicationId }}
                    </div>
                  </TableCell>
                  <TableCell class="text-sm text-muted-foreground">
                    {{ application.description || "-" }}
                  </TableCell>
                  <TableCell>
                    <!-- Enabled is a state, not the page's primary action: a
                         solid black pill read as a second primary button. -->
                    <Badge :variant="application.disabled ? 'secondary' : 'success'">
                      {{
                        application.disabled
                          ? t("applicationManagement.stopped")
                          : t("applicationManagement.active")
                      }}
                    </Badge>
                  </TableCell>
                  <TableCell class="text-sm">
                    {{ formatDateTime(application.createdAt, locale, { seconds: false }) }}
                  </TableCell>
                  <TableCell class="text-right">
                    <div class="flex justify-end gap-2">
                      <Button
                        variant="outline"
                        size="sm"
                        @click="openKeys(application)"
                      >
                        <KeyRound class="mr-2 h-4 w-4" />
                        {{ t("applicationManagement.keys") }}
                      </Button>
                      <Button
                        v-if="canUpdate"
                        variant="outline"
                        size="sm"
                        :disabled="togglingName === application.name"
                        @click="requestToggle(application)"
                      >
                        {{
                          application.disabled
                            ? t("applicationManagement.enable")
                            : t("applicationManagement.stop")
                        }}
                      </Button>
                      <Button
                        v-if="canDelete"
                        variant="outline"
                        size="sm"
                        :aria-label="t('common.delete')"
                        :title="t('common.delete')"
                        @click="confirmDelete(application)"
                      >
                        <Trash2 class="h-4 w-4" />
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>

          <!-- The pager footer keeps the card's content inset. -->
          <div class="px-6 pb-6">
            <TablePager
              v-model:page-size="pageSize"
              :has-previous="hasPrevious"
              :has-next="hasNext"
              :disabled="isLoading"
              @previous="goToPreviousPage"
              @next="goToNextPage"
            />
          </div>
        </div>
      </PageState>
    </Card>

    <!-- Creating an application issues its first key, and the plaintext key is shown once. -->
    <Dialog
      :open="createOpen"
      @update:open="handleCreateOpenChange"
    >
      <FormDialog
        :title="t('applicationManagement.create')"
        :description="t('applicationManagement.createHint')"
        content-class="sm:max-w-lg"
      >
        <form
          v-if="!createdKey"
          id="create-application-form"
          class="space-y-3"
          @submit.prevent="handleCreate"
        >
          <div class="space-y-1">
            <Label for="application-name">
              {{ t("applicationManagement.displayName") }}
            </Label>
            <Input
              id="application-name"
              v-model="createForm.displayName"
              required
              :placeholder="t('applicationManagement.displayNamePlaceholder')"
            />
          </div>
          <div class="space-y-1">
            <Label for="application-description">
              {{ t("applicationManagement.description") }}
            </Label>
            <Input
              id="application-description"
              v-model="createForm.description"
              :placeholder="t('applicationManagement.descriptionPlaceholder')"
            />
          </div>
        </form>

        <ApiKeySecret
          v-else
          :secret="createdKey"
          test-id="created-key"
        />

        <template #footer>
          <template v-if="!createdKey">
            <Button
              variant="outline"
              @click="createOpen = false"
            >
              {{ t("common.cancel") }}
            </Button>
            <Button
              type="submit"
              form="create-application-form"
              :disabled="saving || !createForm.displayName.trim()"
            >
              {{ t("applicationManagement.createSubmit") }}
            </Button>
          </template>
          <Button
            v-else
            @click="dismissCreatedKey"
          >
            {{ t("common.close") }}
          </Button>
        </template>
      </FormDialog>
    </Dialog>

    <!-- Keys: the masked list, issuing another one, and revoking. -->
    <Dialog
      :open="keysOpen"
      @update:open="handleKeysOpenChange"
    >
      <FormDialog
        :title="t('applicationManagement.keysOf', { name: keysFor?.displayName ?? '' })"
        :description="t('applicationManagement.keysHint')"
        content-class="sm:max-w-3xl"
      >
        <ApiKeySecret
          v-if="issuedKey"
          :secret="issuedKey"
          test-id="issued-key"
        />

        <PageState
          v-else
          :loading="keysLoading"
          :error="keysError"
          :title="t('applicationManagement.keysFetchError')"
        >
          <template #error>
            <Button
              variant="outline"
              size="sm"
              @click="loadKeys(keysFor)"
            >
              <RefreshCcw class="mr-2 h-4 w-4" />
              {{ t("common.retry") }}
            </Button>
          </template>

          <EmptyState
            v-if="keys.length === 0"
            compact
            :icon="KeyRound"
            :title="t('applicationManagement.noKeys')"
            :description="t('applicationManagement.noKeysHint')"
          />

          <template v-else>
            <!-- On a phone the five-column table squeezed the masked key into a
                 character-per-line strip; each key is a card there instead. -->
            <div class="space-y-3 md:hidden">
              <div
                v-for="key in keys"
                :key="key.name"
                class="min-w-0 space-y-3 rounded-lg border p-3"
              >
                <div class="min-w-0 space-y-0.5">
                  <div class="text-xs text-muted-foreground">
                    {{ t("applicationManagement.key") }}
                  </div>
                  <code class="break-all font-mono text-xs">{{ key.maskedKey }}</code>
                </div>
                <dl class="grid grid-cols-2 gap-x-3 gap-y-2 text-xs">
                  <div class="min-w-0">
                    <dt class="text-muted-foreground">
                      {{ t("applicationManagement.description") }}
                    </dt>
                    <dd class="break-words">{{ key.description || "-" }}</dd>
                  </div>
                  <div class="min-w-0">
                    <dt class="text-muted-foreground">
                      {{ t("applicationManagement.lastUsedAt") }}
                    </dt>
                    <dd>
                      {{ key.lastUsedAt ? formatDateTime(key.lastUsedAt, locale) : "-" }}
                    </dd>
                  </div>
                  <div class="col-span-2 min-w-0">
                    <dt class="text-muted-foreground">
                      {{ t("applicationManagement.counters") }}
                    </dt>
                    <dd class="text-muted-foreground">
                      {{ counterValue(key) }}
                    </dd>
                  </div>
                </dl>
                <Button
                  v-if="canManageKeys"
                  variant="outline"
                  size="sm"
                  class="w-full"
                  :disabled="revokingKeyName === key.name"
                  :aria-label="t('applicationManagement.revokeKeyAria', { key: shortKeyLabel(key) })"
                  @click="confirmRevoke(key)"
                >
                  {{ t("applicationManagement.revoke") }}
                </Button>
              </div>
            </div>

            <div class="hidden md:block">
              <Table
                role="region"
                tabindex="0"
                :aria-label="t('applicationManagement.keysTableLabel')"
              >
                <TableHeader>
                  <TableRow>
                    <TableHead>{{ t("applicationManagement.key") }}</TableHead>
                    <TableHead>{{ t("applicationManagement.description") }}</TableHead>
                    <TableHead>{{ t("applicationManagement.lastUsedAt") }}</TableHead>
                    <TableHead>{{ t("applicationManagement.counters") }}</TableHead>
                    <TableHead class="w-24 text-right">
                      <span class="sr-only">{{ t("applicationManagement.actions") }}</span>
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow
                    v-for="key in keys"
                    :key="key.name"
                  >
                    <!-- A masked key is 60 characters of monospace; allowed to size the
                         column it pushes the revoke button out of the dialog. It wraps
                         instead, which keeps every character of the mask visible. -->
                    <TableCell class="max-w-[18rem] break-all font-mono text-xs">
                      {{ key.maskedKey }}
                    </TableCell>
                    <TableCell class="text-sm">{{ key.description || "-" }}</TableCell>
                    <TableCell class="text-sm">
                      {{ key.lastUsedAt ? formatDateTime(key.lastUsedAt, locale) : "-" }}
                    </TableCell>
                    <TableCell class="whitespace-nowrap text-xs text-muted-foreground">
                      {{ counterValue(key) }}
                    </TableCell>
                    <TableCell class="text-right">
                      <Button
                        v-if="canManageKeys"
                        variant="outline"
                        size="sm"
                        :disabled="revokingKeyName === key.name"
                        :aria-label="t('applicationManagement.revokeKeyAria', { key: shortKeyLabel(key) })"
                        @click="confirmRevoke(key)"
                      >
                        {{ t("applicationManagement.revoke") }}
                      </Button>
                    </TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </div>
          </template>
        </PageState>

        <template #footer>
          <Button
            v-if="!issuedKey && canManageKeys && !keysError"
            variant="outline"
            :disabled="saving || keysLoading"
            @click="handleIssueKey"
          >
            {{ t("applicationManagement.issueKey") }}
          </Button>
          <Button @click="closeKeys">
            {{ t("common.close") }}
          </Button>
        </template>
      </FormDialog>
    </Dialog>

    <ConfirmDeleteDialog
      v-model="deleteOpen"
      :title="t('applicationManagement.deleteTitle')"
      :message="t('applicationManagement.deleteConfirm')"
      :item-name="deleting?.displayName"
      :loading="saving"
      @confirm="handleDelete"
    />

    <ConfirmDeleteDialog
      v-model="stopConfirmOpen"
      :title="t('applicationManagement.stopTitle')"
      :message="t('applicationManagement.stopConfirm')"
      :item-name="stoppingApplication?.displayName"
      :loading="togglingName !== ''"
      :confirm-label="t('applicationManagement.stop')"
      @confirm="handleStop"
    />

    <ConfirmDeleteDialog
      v-model="revokeConfirmOpen"
      :title="t('applicationManagement.revokeKeyTitle')"
      :message="t('applicationManagement.revokeKeyConfirm')"
      :item-name="revokingKey ? shortKeyLabel(revokingKey) : ''"
      :loading="revokingKeyName !== ''"
      :confirm-label="t('applicationManagement.revoke')"
      @confirm="handleRevokeKey"
    />

    <!-- A one-time secret closes only when the operator says so; the X,
         backdrop and Escape land here first. -->
    <Dialog v-model:open="dismissKeyConfirmOpen">
      <DialogContent class="max-w-sm">
        <DialogHeader>
          <DialogTitle>{{ t("applicationManagement.dismissKeyTitle") }}</DialogTitle>
          <DialogDescription>
            {{ t("applicationManagement.dismissKeyMessage") }}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button
            variant="outline"
            @click="keepPendingKey"
          >
            {{ t("applicationManagement.dismissKeyKeep") }}
          </Button>
          <Button
            variant="destructive"
            @click="dismissPendingKey"
          >
            {{ t("applicationManagement.dismissKeyClose") }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>
</template>

<script setup lang="ts">
import { AppWindow, KeyRound, Plus, RefreshCcw, Trash2 } from "lucide-vue-next";
import { computed, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import {
  createApplication,
  createApplicationAPIKey,
  deleteApplication,
  listApplicationAPIKeys,
  listApplications,
  revokeApplicationAPIKey,
  updateApplication,
} from "@/api/application";
import ApiKeySecret from "@/components/application/ApiKeySecret.vue";
import ConfirmDeleteDialog from "@/components/common/ConfirmDeleteDialog.vue";
import EmptyState from "@/components/common/EmptyState.vue";
import FormDialog from "@/components/common/FormDialog.vue";
import PageState from "@/components/common/PageState.vue";
import TablePager from "@/components/common/TablePager.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import Badge from "@/components/ui/badge/Badge.vue";
import Button from "@/components/ui/button/Button.vue";
import Card from "@/components/ui/card/Card.vue";
import Dialog from "@/components/ui/dialog/Dialog.vue";
import DialogContent from "@/components/ui/dialog/DialogContent.vue";
import DialogDescription from "@/components/ui/dialog/DialogDescription.vue";
import DialogFooter from "@/components/ui/dialog/DialogFooter.vue";
import DialogHeader from "@/components/ui/dialog/DialogHeader.vue";
import DialogTitle from "@/components/ui/dialog/DialogTitle.vue";
import Input from "@/components/ui/input/Input.vue";
import Label from "@/components/ui/label/Label.vue";
import Table from "@/components/ui/table/Table.vue";
import TableBody from "@/components/ui/table/TableBody.vue";
import TableCell from "@/components/ui/table/TableCell.vue";
import TableHead from "@/components/ui/table/TableHead.vue";
import TableHeader from "@/components/ui/table/TableHeader.vue";
import TableRow from "@/components/ui/table/TableRow.vue";
import { useErrorHandler } from "@/composables/useErrorHandler";
import { usePagedFetch } from "@/composables/usePagedFetch";
import { notify } from "@/lib/notify";
import { useAuthStore } from "@/store/modules/auth";
import type {
  Application,
  ApplicationAPIKey,
} from "@/types/proto-es/v1/application_service_pb";
import { formatDateTime } from "@/utils/datetime";

const { t, locale } = useI18n();
const { handleError } = useErrorHandler();
const authStore = useAuthStore();

const canCreate = computed(() =>
  authStore.hasPermission("metaxisdata.applications.create")
);
const canUpdate = computed(() =>
  authStore.hasPermission("metaxisdata.applications.update")
);
const canDelete = computed(() =>
  authStore.hasPermission("metaxisdata.applications.delete")
);
const canManageKeys = computed(() =>
  authStore.hasPermission("metaxisdata.applications.apiKeys.create")
);

const error = ref("");
const saving = ref(false);
const pageSize = ref(50);

const createOpen = ref(false);
const createForm = ref({ displayName: "", description: "" });
const createdKey = ref("");

const keysOpen = ref(false);
const keysFor = ref<Application>();
const keys = ref<ApplicationAPIKey[]>([]);
const keysLoading = ref(false);
const keysError = ref("");
const issuedKey = ref("");
const revokeConfirmOpen = ref(false);
const revokingKey = ref<ApplicationAPIKey>();
const revokingKeyName = ref("");

const deleteOpen = ref(false);
const deleting = ref<Application>();

const stopConfirmOpen = ref(false);
const stoppingApplication = ref<Application>();
const togglingName = ref("");

const dismissKeyConfirmOpen = ref(false);
const pendingDismiss = ref<"create" | "keys" | null>(null);

const {
  items: applications,
  isLoading,
  hasNext,
  hasPrevious,
  reset: resetPage,
  refresh: refreshPage,
  goNext: goToNextPage,
  goPrevious: goToPreviousPage,
} = usePagedFetch<Application>({
  fetchPage: async (pageToken, signal) => {
    error.value = "";
    const response = await listApplications({
      pageSize: pageSize.value,
      pageToken,
      // Stopped applications stay listed with a Stopped badge; the page has no
      // filter for hiding them, so asking for them is the contract.
      showDisabled: true,
      signal,
    });
    return {
      items: response.applications,
      nextPageToken: response.nextPageToken,
    };
  },
  onError: (e) => {
    error.value = handleError(e, "applicationManagement.fetchError");
  },
});

// A bigger page restarts the walk: a cursor belongs to the query that produced it.
watch(pageSize, () => void resetPage());

function counterValue(key: ApplicationAPIKey): string {
  return t("applicationManagement.counterValue", {
    accepted: key.statementAcceptedCount,
    rejected: key.statementRejectedCount,
  });
}

/** A short, readable name for a key in a confirmation or an action label. */
function shortKeyLabel(key: ApplicationAPIKey): string {
  const description = key.description?.trim();
  if (description) {
    return description;
  }
  const mask = key.maskedKey ?? "";
  return mask.length > 18
    ? `${mask.slice(0, 12)}…${mask.slice(-4)}`
    : mask || key.name;
}

function openCreate() {
  createForm.value = { displayName: "", description: "" };
  createdKey.value = "";
  createOpen.value = true;
}

function dismissCreatedKey() {
  createdKey.value = "";
  createOpen.value = false;
}

/** Dismissing the create dialog while the one-time key is shown asks first. */
function handleCreateOpenChange(open: boolean) {
  if (open) {
    createOpen.value = true;
    return;
  }
  if (createdKey.value) {
    pendingDismiss.value = "create";
    dismissKeyConfirmOpen.value = true;
    return;
  }
  createOpen.value = false;
}

/** Same guard for the key issued from the Keys dialog. */
function handleKeysOpenChange(open: boolean) {
  if (open) {
    keysOpen.value = true;
    return;
  }
  if (issuedKey.value) {
    pendingDismiss.value = "keys";
    dismissKeyConfirmOpen.value = true;
    return;
  }
  keysOpen.value = false;
}

function keepPendingKey() {
  dismissKeyConfirmOpen.value = false;
}

function dismissPendingKey() {
  const target = pendingDismiss.value;
  dismissKeyConfirmOpen.value = false;
  pendingDismiss.value = null;
  activateTargetDismiss(target);
}

function activateTargetDismiss(target: "create" | "keys" | null) {
  if (target === "create") {
    dismissCreatedKey();
  } else if (target === "keys") {
    closeKeys();
  }
}

watch(dismissKeyConfirmOpen, (open) => {
  if (!open) {
    pendingDismiss.value = null;
  }
});

async function handleCreate() {
  saving.value = true;
  try {
    const response = await createApplication({
      displayName: createForm.value.displayName.trim(),
      description: createForm.value.description.trim(),
    });
    // The key is only ever returned here, so it is held on screen until the operator
    // dismisses it rather than shown as a toast that fades.
    createdKey.value = response.apiKey;
    await refreshPage();
  } catch (e: unknown) {
    handleError(e, "applicationManagement.createError");
  } finally {
    saving.value = false;
  }
}

function openKeys(application: Application) {
  keysFor.value = application;
  issuedKey.value = "";
  keys.value = [];
  keysError.value = "";
  keysOpen.value = true;
  void loadKeys(application);
}

async function loadKeys(application: Application | undefined) {
  if (!application) {
    return;
  }
  keysLoading.value = true;
  keysError.value = "";
  try {
    const response = await listApplicationAPIKeys({ parent: application.name });
    if (keysFor.value?.name !== application.name) {
      return;
    }
    keys.value = response.keys;
  } catch (e: unknown) {
    if (keysFor.value?.name !== application.name) {
      return;
    }
    keysError.value = handleError(e, "applicationManagement.keysFetchError");
  } finally {
    if (keysFor.value?.name === application.name) {
      keysLoading.value = false;
    }
  }
}

function closeKeys() {
  issuedKey.value = "";
  keysOpen.value = false;
}

async function handleIssueKey() {
  if (!keysFor.value) return;
  saving.value = true;
  try {
    const response = await createApplicationAPIKey({
      parent: keysFor.value.name,
      description: keysFor.value.displayName,
    });
    issuedKey.value = response.apiKey;
  } catch (e: unknown) {
    handleError(e, "applicationManagement.keyCreateError");
  } finally {
    saving.value = false;
  }
}

function confirmRevoke(key: ApplicationAPIKey) {
  revokingKey.value = key;
  revokeConfirmOpen.value = true;
}

async function handleRevokeKey() {
  const key = revokingKey.value;
  if (!key) {
    return;
  }
  revokingKeyName.value = key.name;
  try {
    await revokeApplicationAPIKey(key.name);
    notify.success(t("applicationManagement.keyRevoked"));
    revokeConfirmOpen.value = false;
    await loadKeys(keysFor.value);
  } catch (e: unknown) {
    handleError(e, "applicationManagement.keyRevokeError");
  } finally {
    revokingKeyName.value = "";
  }
}

function requestToggle(application: Application) {
  if (application.disabled) {
    void resumeApplication(application);
    return;
  }
  stoppingApplication.value = application;
  stopConfirmOpen.value = true;
}

async function handleStop() {
  const application = stoppingApplication.value;
  if (!application) {
    return;
  }
  togglingName.value = application.name;
  try {
    await updateApplication({
      name: application.name,
      disabled: true,
    });
    notify.success(t("applicationManagement.stopSuccess"));
    stopConfirmOpen.value = false;
    await refreshPage();
  } catch (e: unknown) {
    handleError(e, "applicationManagement.updateError");
  } finally {
    togglingName.value = "";
  }
}

async function resumeApplication(application: Application) {
  if (togglingName.value) {
    return;
  }
  togglingName.value = application.name;
  try {
    await updateApplication({
      name: application.name,
      disabled: false,
    });
    notify.success(t("applicationManagement.resumeSuccess"));
    await refreshPage();
  } catch (e: unknown) {
    handleError(e, "applicationManagement.updateError");
  } finally {
    togglingName.value = "";
  }
}

function confirmDelete(application: Application) {
  deleting.value = application;
  deleteOpen.value = true;
}

async function handleDelete() {
  if (!deleting.value) return;
  saving.value = true;
  try {
    await deleteApplication(deleting.value.name);
    notify.success(t("applicationManagement.deleted"));
    deleteOpen.value = false;
    await refreshPage();
  } catch (e: unknown) {
    handleError(e, "applicationManagement.deleteError");
  } finally {
    saving.value = false;
  }
}

onMounted(async () => {
  await resetPage();
});
</script>
