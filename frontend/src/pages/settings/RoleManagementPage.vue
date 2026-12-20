<template>
  <div class="space-y-4">
    <PageHeader
      :title="t('iam.roles.pageTitle')"
      :description="t('iam.roles.pageDescription')"
    >
      <template #actions>
        <Button
          v-if="canCreate"
          @click="openCreate"
        >
          <Plus class="h-4 w-4 mr-2" />
          {{ t("iam.roles.create") }}
        </Button>
      </template>
    </PageHeader>

    <Card>
      <PageState
        :loading="isLoading"
        :error="error"
      >
        <EmptyState
          v-if="roles.length === 0"
          :icon="Shield"
          :title="t('iam.roles.noRoles')"
        />
        <Table v-else>
          <!-- `whitespace-nowrap` on every header and badge: Chinese labels
               were wrapping one character per line (类型 became two 14x19 boxes,
               权限 two lines) and a two-line badge inflated the row to 93px. -->
          <TableHeader class="[&_th]:whitespace-nowrap">
            <TableRow>
              <TableHead class="min-w-[200px]">
                {{ t("iam.roles.titleLabel") }}
              </TableHead>
              <TableHead class="hidden md:table-cell">
                {{ t("iam.roles.nameLabel") }}
              </TableHead>
              <TableHead class="hidden w-28 md:table-cell">
                {{ t("iam.roles.typeLabel") }}
              </TableHead>
              <TableHead class="hidden w-24 md:table-cell">
                {{ t("iam.roles.permissionsLabel") }}
              </TableHead>
              <TableHead :class="[stickyActionsHead, 'w-24 text-right']">
                {{ t("common.actions") }}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow
              v-for="role in roles"
              :key="role.name"
            >
              <TableCell class="min-w-[200px]">
                <div class="font-medium">{{ role.title || role.name }}</div>
                <div
                  v-if="role.description"
                  class="text-sm text-muted-foreground"
                >
                  {{ role.description }}
                </div>
                <!-- On a phone the other three columns fold into one meta line
                     under the description instead of squeezing it to a ribbon. -->
                <div
                  class="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 md:hidden"
                >
                  <Badge
                    :variant="role.predefined ? 'secondary' : 'outline'"
                    class="whitespace-nowrap"
                  >
                    {{
                      role.predefined
                        ? t("iam.roles.predefined")
                        : t("iam.roles.custom")
                    }}
                  </Badge>
                  <span
                    class="font-mono text-xs text-muted-foreground"
                    :title="role.name"
                  >
                    {{ roleShortName(role.name) }}
                  </span>
                  <span class="text-xs text-muted-foreground">
                    {{
                      t("iam.roles.permissionsCount", {
                        count: role.permissions.length,
                      })
                    }}
                  </span>
                </div>
              </TableCell>
              <!-- The resource name keeps its last segment; the raw
                   `roles/...` name stays in the tooltip. -->
              <TableCell
                class="hidden font-mono text-xs text-muted-foreground md:table-cell"
                :title="role.name"
              >
                {{ roleShortName(role.name) }}
              </TableCell>
              <TableCell class="hidden md:table-cell">
                <!-- Neither type is a state the page is asking the reader to
                     act on, so neither takes the solid primary fill (which also
                     inverts to a white chip in dark mode). -->
                <Badge
                  :variant="role.predefined ? 'secondary' : 'outline'"
                  class="whitespace-nowrap"
                >
                  {{
                    role.predefined
                      ? t("iam.roles.predefined")
                      : t("iam.roles.custom")
                  }}
                </Badge>
              </TableCell>
              <TableCell class="hidden md:table-cell">
                {{ role.permissions.length }}
              </TableCell>
              <TableCell
                :class="[stickyActionsCell, 'space-x-1 text-right whitespace-nowrap']"
              >
                <!-- Predefined roles are read-only. Disabled icon buttons
                     cannot show a tooltip (pointer-events are off), so the
                     state is spelled out instead of leaving two dead icons. -->
                <span
                  v-if="role.predefined"
                  class="inline-flex items-center gap-1 text-xs text-muted-foreground"
                  :title="t('iam.roles.predefinedReadonly')"
                >
                  <Lock
                    class="h-3.5 w-3.5"
                    aria-hidden="true"
                  />
                  {{ t("iam.roles.readOnly") }}
                </span>
                <template v-else>
                  <Button
                    v-if="canUpdate"
                    variant="ghost"
                    size="icon"
                    :title="t('iam.roles.edit')"
                    :aria-label="t('iam.roles.edit')"
                    @click="openEdit(role)"
                  >
                    <Pencil
                      class="h-4 w-4"
                      aria-hidden="true"
                    />
                  </Button>
                  <Button
                    v-if="canDelete"
                    variant="ghost"
                    size="icon"
                    :title="t('common.delete')"
                    :aria-label="t('common.delete')"
                    @click="openDelete(role)"
                  >
                    <Trash2
                      class="h-4 w-4 text-destructive"
                      aria-hidden="true"
                    />
                  </Button>
                </template>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </PageState>
    </Card>

    <Dialog v-model:open="showEditor">
      <FormDialog
        :title="editing ? t('iam.roles.edit') : t('iam.roles.create')"
        :description="
          editing
            ? t('iam.roles.editDescription')
            : t('iam.roles.createDescription')
        "
        content-class="sm:max-w-4xl"
      >
        <div class="space-y-4">
          <div class="grid gap-1">
            <Label for="role-name">{{ t("iam.roles.nameLabel") }}</Label>
            <FormField
              id="role-name"
              v-model="form.name"
              :disabled="editing"
              :placeholder="t('iam.roles.namePlaceholder')"
            />
            <p class="text-xs text-muted-foreground">
              {{ t("iam.roles.nameHint") }}
            </p>
          </div>
          <div class="grid gap-1">
            <Label for="role-title">{{ t("iam.roles.titleLabel") }}</Label>
            <FormField
              id="role-title"
              v-model="form.title"
            />
          </div>
          <div class="grid gap-1">
            <Label for="role-description">
              {{ t("iam.roles.descriptionLabel") }}
            </Label>
            <FormField
              id="role-description"
              v-model="form.description"
            />
          </div>

          <div class="space-y-3">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <Label>{{ t("iam.roles.permissionsLabel") }}</Label>
              <div class="space-x-2">
                <Button
                  variant="ghost"
                  size="sm"
                  @click="selectAllPermissions"
                >
                  {{ t("iam.roles.selectAll") }}
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  @click="clearAllPermissions"
                >
                  {{ t("iam.roles.clearAll") }}
                </Button>
              </div>
            </div>
            <Input
              v-model="permissionFilter"
              type="search"
              :placeholder="t('iam.roles.filterPermissions')"
              :aria-label="t('iam.roles.filterPermissions')"
              class="sm:max-w-xs"
            />
            <p
              v-if="filteredPermissionGroups.length === 0"
              class="text-sm text-muted-foreground"
            >
              {{ t("iam.roles.noMatchingPermissions") }}
            </p>
            <Collapsible
              v-for="group in filteredPermissionGroups"
              :key="group.resource"
              :open="isGroupOpen(group.resource)"
              @update:open="setGroupOpen(group.resource, $event)"
            >
              <div class="rounded-md border">
                <CollapsibleTrigger as-child>
                  <button
                    type="button"
                    class="flex w-full items-center justify-between gap-3 rounded-md px-3 py-2 text-left text-sm transition-colors hover:bg-muted/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    <span class="flex min-w-0 items-center gap-2">
                      <ChevronRight
                        class="h-4 w-4 shrink-0 text-muted-foreground transition-transform"
                        :class="{ 'rotate-90': isGroupOpen(group.resource) }"
                        aria-hidden="true"
                      />
                      <span class="truncate font-mono text-sm font-medium">
                        {{ group.resource }}
                      </span>
                    </span>
                    <span
                      class="shrink-0 text-xs tabular-nums text-muted-foreground"
                    >
                      {{ selectedInGroup(group) }} / {{ group.permissions.length }}
                    </span>
                  </button>
                </CollapsibleTrigger>
                <CollapsibleContent>
                  <div
                    class="grid grid-cols-2 gap-2 border-t p-3 md:grid-cols-3"
                  >
                    <div
                      v-for="permission in group.permissions"
                      :key="permission"
                      class="flex items-center gap-2"
                    >
                      <Checkbox
                        :id="`perm-${permission}`"
                        :checked="form.permissions.includes(permission)"
                        @update:checked="
                          togglePermission(permission, $event === true)
                        "
                      />
                      <Label
                        :for="`perm-${permission}`"
                        class="cursor-pointer font-mono text-xs"
                      >
                        {{ permissionSuffix(permission) }}
                      </Label>
                    </div>
                  </div>
                </CollapsibleContent>
              </div>
            </Collapsible>
          </div>
        </div>

        <template #footer>
          <Button
            variant="outline"
            @click="showEditor = false"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            :disabled="isSaving || !isFormValid"
            @click="handleSave"
          >
            {{ t("common.save") }}
          </Button>
        </template>
      </FormDialog>
    </Dialog>

    <ConfirmDeleteDialog
      v-model="showDeleteConfirm"
      :title="t('iam.roles.deleteTitle')"
      :message="
        t('iam.roles.deleteConfirm', { name: deletingRole?.name ?? '' })
      "
      :loading="isDeleting"
      @confirm="handleDelete"
    />
  </div>
</template>

<script setup lang="ts">
import {
  ChevronRight,
  Lock,
  Pencil,
  Plus,
  Shield,
  Trash2,
} from "lucide-vue-next";
import { computed, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { createRole, deleteRole, listRoles, updateRole } from "@/api/role";
import ConfirmDeleteDialog from "@/components/common/ConfirmDeleteDialog.vue";
import EmptyState from "@/components/common/EmptyState.vue";
import FormDialog from "@/components/common/FormDialog.vue";
import PageState from "@/components/common/PageState.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { Dialog } from "@/components/ui/dialog";
import { FormField } from "@/components/ui/form-field";
import { Input } from "@/components/ui/input";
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
import { PERMISSION_GROUPS, permissionSuffix } from "@/lib/permissions";
import { useAuthStore } from "@/store/modules/auth";
import type { Role } from "@/types/proto-es/v1/role_service_pb";

const { t } = useI18n();

/** The last segment of a resource name: `roles/data-analyst` reads
 *  `data-analyst` in the table, and the full name stays in the tooltip. */
function roleShortName(name: string): string {
  const segments = name.split("/");
  return segments[segments.length - 1] || name;
}
const authStore = useAuthStore();
const { formatError, handleError, showSuccess } = useErrorHandler();

const canCreate = computed(() =>
  authStore.hasPermission("metaxisdata.roles.create")
);
const canUpdate = computed(() =>
  authStore.hasPermission("metaxisdata.roles.update")
);
const canDelete = computed(() =>
  authStore.hasPermission("metaxisdata.roles.delete")
);

const roles = ref<Role[]>([]);
const isLoading = ref(false);
const isSaving = ref(false);
const isDeleting = ref(false);
const error = ref<string | null>(null);
const showEditor = ref(false);
const showDeleteConfirm = ref(false);
const editing = ref(false);
const deletingRole = ref<Role | null>(null);

const form = ref({
  name: "roles/",
  title: "",
  description: "",
  permissions: [] as string[],
});

const isFormValid = computed(
  () => form.value.name.startsWith("roles/") && form.value.name.length > 6
);

// Permission groups collapse to a header and the list can be narrowed by
// suffix/resource, so 107 checkboxes no longer bury the dialog footer.
const permissionFilter = ref("");
const permissionQuery = computed(() =>
  permissionFilter.value.trim().toLowerCase()
);
const filteredPermissionGroups = computed(() => {
  const query = permissionQuery.value;
  if (!query) {
    return PERMISSION_GROUPS;
  }
  return PERMISSION_GROUPS.map((group) => ({
    resource: group.resource,
    permissions: group.permissions.filter(
      (permission) =>
        permissionSuffix(permission).toLowerCase().includes(query) ||
        permission.toLowerCase().includes(query)
    ),
  })).filter((group) => group.permissions.length > 0);
});
const collapsedGroups = ref<Record<string, boolean>>({});

// Below `md` the action slot pins to the right so read-only state and custom
// role actions stay visible while the table scrolls sideways.
const stickyActionsHead =
  "sticky right-0 z-10 bg-muted/40 shadow-[-8px_0_8px_-8px_rgba(0,0,0,0.12)] md:static md:shadow-none";
const stickyActionsCell =
  "sticky right-0 z-[1] bg-card shadow-[-8px_0_8px_-8px_rgba(0,0,0,0.12)] md:static md:shadow-none";

function isGroupOpen(resource: string): boolean {
  if (permissionQuery.value) {
    return true;
  }
  return !collapsedGroups.value[resource];
}

function setGroupOpen(resource: string, open: boolean) {
  if (permissionQuery.value) {
    return;
  }
  collapsedGroups.value = { ...collapsedGroups.value, [resource]: !open };
}

function selectedInGroup(group: { permissions: readonly string[] }): number {
  return group.permissions.filter((permission) =>
    form.value.permissions.includes(permission)
  ).length;
}

async function loadRoles() {
  isLoading.value = true;
  error.value = null;
  try {
    const response = await listRoles();
    roles.value = response.roles;
  } catch (err) {
    error.value = formatError(err);
  } finally {
    isLoading.value = false;
  }
}

function openCreate() {
  editing.value = false;
  permissionFilter.value = "";
  collapsedGroups.value = {};
  form.value = {
    name: "roles/",
    title: "",
    description: "",
    permissions: [],
  };
  showEditor.value = true;
}

function openEdit(role: Role) {
  editing.value = true;
  permissionFilter.value = "";
  collapsedGroups.value = {};
  form.value = {
    name: role.name,
    title: role.title,
    description: role.description,
    permissions: [...role.permissions],
  };
  showEditor.value = true;
}

function openDelete(role: Role) {
  deletingRole.value = role;
  showDeleteConfirm.value = true;
}

function togglePermission(permission: string, checked: boolean) {
  if (checked) {
    form.value.permissions = [...form.value.permissions, permission];
  } else {
    form.value.permissions = form.value.permissions.filter(
      (p) => p !== permission
    );
  }
}

function selectAllPermissions() {
  const next = new Set(form.value.permissions);
  for (const group of filteredPermissionGroups.value) {
    for (const permission of group.permissions) {
      next.add(permission);
    }
  }
  form.value.permissions = [...next];
}

function clearAllPermissions() {
  const visible = new Set<string>(
    filteredPermissionGroups.value.flatMap((group) => group.permissions)
  );
  form.value.permissions = form.value.permissions.filter(
    (permission) => !visible.has(permission)
  );
}

async function handleSave() {
  isSaving.value = true;
  try {
    if (editing.value) {
      await updateRole(
        {
          name: form.value.name,
          title: form.value.title,
          description: form.value.description,
          permissions: form.value.permissions,
        },
        ["title", "description", "permissions"]
      );
      showSuccess("iam.roles.updated");
    } else {
      await createRole({
        name: form.value.name,
        title: form.value.title,
        description: form.value.description,
        permissions: form.value.permissions,
      });
      showSuccess("iam.roles.created");
    }
    showEditor.value = false;
    await loadRoles();
  } catch (err) {
    handleError(err, "error.unknown");
  } finally {
    isSaving.value = false;
  }
}

async function handleDelete() {
  if (!deletingRole.value) {
    return;
  }
  isDeleting.value = true;
  try {
    await deleteRole(deletingRole.value.name);
    showSuccess("iam.roles.deleted");
    showDeleteConfirm.value = false;
    await loadRoles();
  } catch (err) {
    handleError(err, "error.unknown");
  } finally {
    isDeleting.value = false;
  }
}

onMounted(loadRoles);
</script>
