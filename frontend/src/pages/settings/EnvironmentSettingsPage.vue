<template>
  <div class="space-y-4">
    <PageHeader
      :title="t('environmentSettings.title')"
      :description="t('environmentSettings.description')"
    >
      <template #actions>
        <Button
          v-if="canUpdate"
          :disabled="isLoading"
          @click="startCreate"
        >
          <Plus class="mr-2 h-4 w-4" />
          {{ t("environmentSettings.add") }}
        </Button>
      </template>
    </PageHeader>

    <p
      v-if="!canUpdate"
      class="text-sm text-muted-foreground"
    >
      {{ t("environmentSettings.readOnlyHint") }}
    </p>

    <Card>
      <CardContent class="p-0">
        <PageState
          :loading="isLoading"
          :error="error"
          :title="t('environmentSettings.loadError')"
        >
          <template #error>
            <Button
              variant="outline"
              @click="fetchEnvironments"
            >
              {{ t("common.retry") }}
            </Button>
          </template>
          <EmptyState
            v-if="environments.length === 0"
            :icon="Globe"
            :title="t('environmentSettings.empty')"
            :description="t('environmentSettings.emptyDescription')"
          />
          <Table v-else>
            <TableHeader>
              <TableRow>
                <TableHead>{{ t("environmentSettings.nameColumn") }}</TableHead>
                <TableHead class="hidden sm:table-cell">
                  {{ t("environmentSettings.idColumn") }}
                </TableHead>
                <TableHead>{{ t("environmentSettings.usageColumn") }}</TableHead>
                <TableHead
                  v-if="canUpdate"
                  class="w-[92px] text-right sm:w-[112px]"
                >
                  {{ t("environmentSettings.actionsColumn") }}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow
                v-for="environment in environments"
                :key="environment.name"
              >
                <TableCell class="px-2 sm:px-4">
                  <span class="flex min-w-0 items-start gap-2">
                    <span
                      class="mt-1.5 h-2.5 w-2.5 shrink-0 rounded-full"
                      :style="{ backgroundColor: environmentColorHex(environment) }"
                    />
                    <span class="min-w-0">
                      <span
                        class="block break-words"
                        :title="environmentTitle(environment)"
                      >
                        {{ environmentTitle(environment) }}
                      </span>
                      <!-- Below `sm` the ID column is dropped; keep the id
                           visible under the name so the table stays readable
                           without a horizontal scroller. -->
                      <span
                        class="block font-mono text-xs text-muted-foreground sm:hidden"
                      >
                        {{ environmentId(environment.name) }}
                      </span>
                    </span>
                  </span>
                </TableCell>
                <TableCell
                  class="hidden px-2 font-mono text-xs text-muted-foreground sm:table-cell sm:px-4"
                >
                  {{ environmentId(environment.name) }}
                </TableCell>
                <TableCell class="px-2 sm:px-4">
                  <Badge variant="secondary">
                    {{
                      t("environmentSettings.instanceCount", {
                        count: environment.instanceCount,
                      })
                    }}
                  </Badge>
                </TableCell>
                <TableCell
                  v-if="canUpdate"
                  class="px-2 text-right sm:px-4"
                >
                  <div class="flex items-center justify-end gap-1">
                  <Button
                    variant="ghost"
                    size="icon"
                    class="shrink-0"
                    :title="t('common.edit')"
                    :aria-label="t('common.edit')"
                    @click="startEdit(environment)"
                  >
                    <Pencil class="h-4 w-4 text-muted-foreground" />
                  </Button>
                  <!-- A disabled button receives no pointer events (the Button
                       primitive sets `disabled:pointer-events-none`), so its
                       own `title` tooltip can never be seen. The wrapper carries
                       the explanation for the pointer; the button keeps it as
                       its accessible name. -->
                  <span
                    v-if="environment.instanceCount > 0"
                    class="inline-flex cursor-not-allowed"
                    :title="t('environmentSettings.inUseHint')"
                  >
                    <Button
                      variant="ghost"
                      size="icon"
                      class="shrink-0"
                      disabled
                      :title="t('environmentSettings.inUseHint')"
                      :aria-label="t('environmentSettings.inUseHint')"
                    >
                      <Trash2 class="h-4 w-4 text-muted-foreground" />
                    </Button>
                  </span>
                  <Button
                    v-else
                    variant="ghost"
                    size="icon"
                    class="shrink-0"
                    :title="t('common.delete')"
                    :aria-label="t('common.delete')"
                    @click="startDelete(environment)"
                  >
                    <Trash2 class="h-4 w-4 text-muted-foreground hover:text-destructive" />
                  </Button>
                  </div>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </PageState>
      </CardContent>
    </Card>

    <Dialog v-model:open="showEditModal">
      <DialogContent class="max-w-sm">
        <DialogHeader>
          <DialogTitle>{{ editing ? t("environmentSettings.editTitle") : t("environmentSettings.createTitle") }}</DialogTitle>
          <DialogDescription>
            {{
              editing
                ? t("environmentSettings.idImmutableHint")
                : t("environmentSettings.createDescription")
            }}
          </DialogDescription>
        </DialogHeader>

        <div class="space-y-4">
          <FormField
            v-model="formTitle"
            :label="t('environmentSettings.nameLabel')"
            required
            :error="formError"
            @update:model-value="onNameInput"
            @keyup.enter="save"
          />
          <div class="space-y-2">
            <Label id="environment-color-label">
              {{ t("environmentSettings.colorLabel") }}
            </Label>
            <div
              role="radiogroup"
              aria-labelledby="environment-color-label"
              class="flex flex-wrap gap-1.5"
            >
              <button
                v-for="key in ENVIRONMENT_COLOR_KEYS"
                :key="key"
                type="button"
                role="radio"
                :aria-checked="formColor === key"
                :aria-label="colorName(key)"
                :title="colorName(key)"
                class="grid h-9 w-9 place-items-center rounded-full transition-transform hover:scale-105 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
                :class="
                  formColor === key
                    ? 'ring-2 ring-foreground ring-offset-2 ring-offset-background'
                    : ''
                "
                @click="formColor = key"
              >
                <span
                  class="grid h-7 w-7 place-items-center rounded-full"
                  :style="{ backgroundColor: environmentColorHexByKey(key) }"
                >
                  <Check
                    v-if="formColor === key"
                    class="h-4 w-4 text-white drop-shadow-[0_1px_2px_rgba(0,0,0,0.65)]"
                  />
                </span>
              </button>
            </div>
          </div>
        </div>

        <DialogFooter>
          <Button
            variant="outline"
            @click="showEditModal = false"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            :disabled="isSaving"
            @click="save"
          >
            <Loader2
              v-if="isSaving"
              class="mr-2 h-4 w-4 animate-spin"
            />
            {{ t("common.save") }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <ConfirmDeleteDialog
      v-model="showDeleteModal"
      :title="t('environmentSettings.deleteTitle')"
      :message="
        t('environmentSettings.deleteConfirm', {
          name: deleting ? environmentTitle(deleting) : '',
        })
      "
      :loading="isDeleting"
      @confirm="confirmDelete"
    />
  </div>
</template>

<script setup lang="ts">
import { create } from "@bufbuild/protobuf";
import { Check, Globe, Loader2, Pencil, Plus, Trash2 } from "lucide-vue-next";
import { computed, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { environmentId } from "@/api/environment";
import ConfirmDeleteDialog from "@/components/common/ConfirmDeleteDialog.vue";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormField } from "@/components/ui/form-field";
import { Label } from "@/components/ui/label";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useErrorHandler } from "@/composables/useErrorHandler";
import { useAuthStore } from "@/store/modules/auth";
import { useEnvironmentStore } from "@/store/modules/environment";
import type { Environment } from "@/types/proto-es/v1/environment_service_pb";
import { EnvironmentSchema } from "@/types/proto-es/v1/environment_service_pb";
import {
  ENVIRONMENT_COLOR_KEYS,
  type EnvironmentColorKey,
  environmentColorHex,
  environmentColorHexByKey,
  environmentColorKey,
} from "@/utils/environment";

const { t } = useI18n();
const authStore = useAuthStore();
const environmentStore = useEnvironmentStore();
const { formatError, handleError, showSuccess } = useErrorHandler();

const canUpdate = computed(() =>
  authStore.hasPermission("metaxisdata.settings.update")
);

const isLoading = ref(false);
const error = ref<string | null>(null);
const environments = computed(() => environmentStore.environments);

const showEditModal = ref(false);
const editing = ref<Environment | null>(null);
const formTitle = ref("");
const formColor = ref<EnvironmentColorKey>("slate");
const formError = ref("");
const isSaving = ref(false);

const showDeleteModal = ref(false);
const deleting = ref<Environment | null>(null);
const isDeleting = ref(false);

onMounted(() => {
  void fetchEnvironments();
});

async function fetchEnvironments() {
  isLoading.value = true;
  error.value = null;
  try {
    await environmentStore.fetch(true);
  } catch (e) {
    // The empty state must never stand in for a failed read: the caller cannot
    // tell "no environments" from "the list did not load", and the toast is gone
    // after a few seconds. Render the failure in place with a retry.
    error.value = formatError(e, "environmentSettings.loadError");
  } finally {
    isLoading.value = false;
  }
}

function environmentTitle(environment: Environment): string {
  return environment.title || environmentId(environment.name);
}

/**
 * A swatch is only a colour; its name is the only label a screen reader or a
 * colour-blind operator gets. Keep the eight palette entries mapped to localised
 * names instead of exposing the raw palette key.
 */
function colorName(key: EnvironmentColorKey): string {
  switch (key) {
    case "slate":
      return t("environmentSettings.color.slate");
    case "blue":
      return t("environmentSettings.color.blue");
    case "green":
      return t("environmentSettings.color.green");
    case "amber":
      return t("environmentSettings.color.amber");
    case "orange":
      return t("environmentSettings.color.orange");
    case "red":
      return t("environmentSettings.color.red");
    case "violet":
      return t("environmentSettings.color.violet");
    case "pink":
      return t("environmentSettings.color.pink");
  }
}

// Clearing the message as the field becomes valid stops a red "name is
// required" error from sitting over a name the user has already typed.
function onNameInput(value: string) {
  if (value.trim() !== "") {
    formError.value = "";
  }
}

function startCreate() {
  editing.value = null;
  formTitle.value = "";
  formColor.value = ENVIRONMENT_COLOR_KEYS[0];
  formError.value = "";
  showEditModal.value = true;
}

function startEdit(environment: Environment) {
  editing.value = environment;
  formTitle.value = environmentTitle(environment);
  formColor.value = environmentColorKey(environment);
  formError.value = "";
  showEditModal.value = true;
}

async function save() {
  const title = formTitle.value.trim();
  if (!title) {
    formError.value = t("environmentSettings.nameRequired");
    return;
  }
  isSaving.value = true;
  formError.value = "";
  try {
    if (editing.value) {
      const target = create(EnvironmentSchema, {
        name: editing.value.name,
        title,
        color: formColor.value,
        tags: editing.value.tags,
      });
      await environmentStore.update(target, ["title", "color"]);
      showSuccess("environmentSettings.updated");
    } else {
      await environmentStore.create(title, formColor.value);
      showSuccess("environmentSettings.created");
    }
    showEditModal.value = false;
  } catch (error) {
    formError.value = formatError(error);
  } finally {
    isSaving.value = false;
  }
}

function startDelete(environment: Environment) {
  deleting.value = environment;
  showDeleteModal.value = true;
}

async function confirmDelete() {
  if (!deleting.value) return;
  isDeleting.value = true;
  try {
    await environmentStore.remove(deleting.value.name);
    showSuccess("environmentSettings.deleted");
    showDeleteModal.value = false;
  } catch (error) {
    handleError(error, "error.unknown");
  } finally {
    isDeleting.value = false;
  }
}
</script>
