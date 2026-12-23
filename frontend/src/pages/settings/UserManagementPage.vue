<template>
  <div class="space-y-4">
    <PageHeader
      :title="t('userManagement.title')"
      :description="t('userManagement.description')"
    >
      <template #actions>
        <Button
          v-if="canCreateUser"
          @click="openCreateModal"
        >
          <Plus class="h-4 w-4 mr-2" />
          {{ t("userManagement.addUser") }}
        </Button>
      </template>
    </PageHeader>

    <!-- Search Bar -->
    <div class="flex items-center gap-4">
      <div class="flex-1">
        <FormField
          v-model="searchQuery"
          :placeholder="t('userManagement.searchPlaceholder')"
          :aria-label="t('userManagement.searchPlaceholder')"
        >
          <template #suffix>
            <Search class="absolute right-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
          </template>
        </FormField>
      </div>
    </div>

    <!-- Users Table -->
    <Card>
      <PageState
        :loading="isLoading"
        :error="error"
      >
        <!-- Empty State -->
        <EmptyState
          v-if="activeUsers.length === 0"
          :icon="Users"
          :title="
            isSearching
              ? t('userManagement.noMatchingUsers')
              : t('userManagement.noUsers')
          "
          :description="
            isSearching
              ? t('userManagement.noMatchingUsersDescription')
              : t('userManagement.noUsersDescription')
          "
        >
          <Button
            v-if="isSearching"
            variant="outline"
            @click="clearSearch"
          >
            {{ t("userManagement.clearSearch") }}
          </Button>
          <Button
            v-else-if="canCreateUser"
            @click="openCreateModal"
          >
            <Plus class="mr-2 h-4 w-4" />
            {{ t("userManagement.addUser") }}
          </Button>
        </EmptyState>

        <!-- Users List -->
        <Table v-else>
          <TableHeader>
            <TableRow>
              <TableHead>{{ t("userManagement.user") }}</TableHead>
              <TableHead class="hidden md:table-cell">
                {{ t("userManagement.email") }}
              </TableHead>
              <TableHead class="hidden md:table-cell">
                {{ t("userManagement.userType") }}
              </TableHead>
              <TableHead class="hidden md:table-cell">
                {{ t("userManagement.phone") }}
              </TableHead>
              <TableHead class="hidden md:table-cell">
                {{ t("userManagement.lastLogin") }}
              </TableHead>
              <TableHead
                :class="[stickyActionsHead, 'w-[108px] text-right']"
              >
                {{ t("userManagement.actions") }}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow
              v-for="user in activeUsers"
              :key="user.name"
            >
              <TableCell class="min-w-[170px] md:min-w-[190px]">
                <div class="flex items-center">
                  <Avatar class="h-10 w-10">
                    <AvatarFallback class="bg-primary/10 text-primary text-sm">
                      {{ getInitials(user.title || user.email) }}
                    </AvatarFallback>
                  </Avatar>
                  <div class="ml-4 min-w-0">
                    <div class="font-medium">
                      {{ user.title || user.email }}
                    </div>
                    <!-- Below `md` the email and type columns would only
                         squeeze the actions off the screen, so they move under
                         the name instead. -->
                    <div class="truncate text-xs text-muted-foreground md:hidden">
                      {{ user.email }}
                      <span v-if="user.emailGenerated"> · {{ t("userManagement.emailGenerated") }}</span>
                    </div>
                    <Badge
                      class="mt-1 md:hidden"
                      :variant="
                        user.userType === UserType.SERVICE_ACCOUNT
                          ? 'default'
                          : 'secondary'
                      "
                    >
                      {{ getUserTypeLabel(user.userType) }}
                    </Badge>
                  </div>
                </div>
              </TableCell>
              <TableCell
                class="hidden min-w-[190px] text-muted-foreground md:table-cell md:min-w-[205px]"
              >
                {{ user.email }}
                <Badge
                  v-if="user.emailGenerated"
                  variant="outline"
                  class="ml-1 align-middle"
                >
                  {{ t("userManagement.emailGenerated") }}
                </Badge>
              </TableCell>
              <TableCell class="hidden whitespace-nowrap md:table-cell">
                <!-- The emphasis goes on the notable case, as it does on the
                     roles table: a service account is worth spotting, an
                     ordinary member is the default row. -->
                <Badge :variant="user.userType === UserType.SERVICE_ACCOUNT ? 'default' : 'secondary'">
                  {{ getUserTypeLabel(user.userType) }}
                </Badge>
              </TableCell>
              <TableCell class="hidden whitespace-nowrap text-muted-foreground md:table-cell">
                {{ user.phone || "-" }}
              </TableCell>
              <TableCell
                class="hidden whitespace-nowrap text-muted-foreground md:table-cell"
                :title="formatLastLoginExact(user.profile?.lastLoginTime)"
              >
                {{ formatLastLogin(user.profile?.lastLoginTime) }}
              </TableCell>
              <TableCell :class="[stickyActionsCell, 'text-right']">
                <div class="flex items-center justify-end gap-1">
                  <Button
                    v-if="canEditUser(user)"
                    variant="ghost"
                    size="icon"
                    :title="t('common.edit')"
                    :aria-label="
                      t('userManagement.editUserAria', { email: user.email })
                    "
                    @click="openEditModal(user)"
                  >
                    <Pencil
                      class="h-4 w-4 text-muted-foreground"
                      aria-hidden="true"
                    />
                  </Button>
                  <span
                    v-else
                    class="inline-flex h-9 w-9 items-center justify-center"
                    :title="t('userManagement.cannotEditNonUser')"
                  >
                    <Button
                      variant="ghost"
                      size="icon"
                      disabled
                      :aria-label="t('userManagement.cannotEditNonUser')"
                    >
                      <Pencil
                        class="h-4 w-4 text-muted-foreground"
                        aria-hidden="true"
                      />
                    </Button>
                  </span>
                  <Button
                    v-if="canDeleteUser(user)"
                    variant="ghost"
                    size="icon"
                    :title="t('common.delete')"
                    :aria-label="
                      t('userManagement.deleteUserAria', { email: user.email })
                    "
                    @click="confirmDelete(user)"
                  >
                    <Trash2
                      class="h-4 w-4 text-muted-foreground hover:text-destructive"
                      aria-hidden="true"
                    />
                  </Button>
                  <span
                    v-else
                    class="inline-flex h-9 w-9 items-center justify-center"
                    :title="getCannotDeleteReason(user)"
                  >
                    <Button
                      variant="ghost"
                      size="icon"
                      disabled
                      :aria-label="getCannotDeleteReason(user)"
                    >
                      <Trash2
                        class="h-4 w-4 text-muted-foreground"
                        aria-hidden="true"
                      />
                    </Button>
                  </span>
                </div>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </PageState>
    </Card>

    <!-- Deleted Users (Recycle Bin) -->
    <Collapsible
      v-model:open="showRecycleBin"
      class="w-full"
    >
      <Card>
        <CollapsibleTrigger class="w-full">
          <div class="flex items-center justify-between px-6 py-4 cursor-pointer hover:bg-muted/50 transition-colors">
            <div class="flex items-center gap-3">
              <Trash2 class="h-5 w-5 text-muted-foreground" />
              <h2 class="text-lg font-semibold">
                {{ t("userManagement.recycleBin") }}
              </h2>
            </div>
            <ChevronDown
              :class="[
                'h-5 w-5 text-muted-foreground transition-transform',
                showRecycleBin ? 'rotate-180' : '',
              ]"
            />
          </div>
        </CollapsibleTrigger>

        <CollapsibleContent>
          <PageState :loading="isLoading">
            <!-- Empty State -->
            <EmptyState
              v-if="deletedUsers.length === 0"
              :icon="RotateCcw"
              :title="t('userManagement.noDeletedUsers')"
              :description="t('userManagement.noDeletedUsersDescription')"
            />

            <!-- Deleted Users List -->
            <Table v-else>
              <TableHeader>
                <TableRow>
                  <TableHead>{{ t("userManagement.user") }}</TableHead>
                  <TableHead>{{ t("userManagement.email") }}</TableHead>
                  <TableHead class="hidden md:table-cell">
                    {{ t("userManagement.userType") }}
                  </TableHead>
                  <TableHead :class="[stickyActionsHead, 'text-right']">
                    {{ t("userManagement.actions") }}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow
                  v-for="user in deletedUsers"
                  :key="user.name"
                  class="[&>td:not(:last-child)]:opacity-60"
                >
                  <TableCell>
                    <div class="flex items-center">
                      <Avatar class="h-10 w-10">
                        <AvatarFallback class="bg-muted text-muted-foreground text-sm">
                          {{ getInitials(user.title || user.email) }}
                        </AvatarFallback>
                      </Avatar>
                      <div class="ml-4">
                        <div class="font-medium text-muted-foreground">
                          {{ user.title || user.email }}
                        </div>
                      </div>
                    </div>
                  </TableCell>
                  <TableCell class="break-all text-muted-foreground">
                    {{ user.email }}
                  </TableCell>
                  <TableCell class="hidden md:table-cell">
                    <Badge variant="secondary">
                      {{ getUserTypeLabel(user.userType) }}
                    </Badge>
                  </TableCell>
                  <TableCell :class="[stickyActionsCell, 'text-right']">
                    <Button
                      variant="secondary"
                      size="sm"
                      :disabled="restoringUser === user.name"
                      :aria-label="
                        t('userManagement.restoreUserAria', {
                          email: user.email,
                        })
                      "
                      @click="restoreUser(user)"
                    >
                      <RotateCcw class="h-4 w-4 mr-1" />
                      {{ t("userManagement.restore") }}
                    </Button>
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </PageState>
        </CollapsibleContent>
      </Card>
    </Collapsible>

    <!-- Identity conflicts are an administrative review queue beside the
         recycle bin; the card is read-only and loads only when expanded. -->
    <ExternalIdentityConflictsCard
      v-if="canManageExternalAccounts"
      :users="allUsers"
    />

    <!-- Create User Modal -->
    <Dialog v-model:open="showCreateModal">
      <DialogContent class="max-w-lg">
        <DialogHeader>
          <DialogTitle>{{ t("userManagement.addUser") }}</DialogTitle>
        </DialogHeader>

        <form @submit.prevent="handleCreateUser">
          <div class="space-y-4">
            <FormField
              v-model="createForm.email"
              type="email"
              :label="t('userManagement.email')"
              :placeholder="t('userManagement.emailPlaceholder')"
              required
              :error="createFormErrors.email"
            />
            <FormField
              v-model="createForm.title"
              :label="t('userManagement.userName')"
              :placeholder="t('userManagement.userNamePlaceholder')"
              required
              :error="createFormErrors.title"
            />
            <FormField
              v-model="createForm.password"
              type="password"
              :label="t('userManagement.password')"
              :placeholder="t('userManagement.passwordPlaceholder')"
              required
              :error="createFormErrors.password"
            />
            <FormField
              v-model="createForm.confirmPassword"
              type="password"
              :label="t('userManagement.confirmPassword')"
              :placeholder="t('userManagement.confirmPasswordPlaceholder')"
              required
              :error="createFormErrors.confirmPassword"
            />
          </div>
        </form>
        <DialogFooter>
          <Button
            variant="outline"
            @click="showCreateModal = false"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            :disabled="isCreating"
            @click="handleCreateUser"
          >
            {{ t("userManagement.createUser") }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <!-- Edit User Modal -->
    <Dialog v-model:open="showEditModal">
      <DialogContent class="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{{ t("userManagement.editUser") }}</DialogTitle>
        </DialogHeader>

        <form @submit.prevent="handleUpdateUser">
          <div class="space-y-4">
            <FormField
              v-model="editForm.email"
              type="email"
              :label="t('userManagement.email')"
              :placeholder="t('userManagement.emailPlaceholder')"
              required
              :disabled="!canEditEmailForTarget"
              :hint="emailFieldHint"
              :error="editFormErrors.email"
            />
            <FormField
              v-model="editForm.title"
              :label="t('userManagement.userName')"
              :placeholder="t('userManagement.userNamePlaceholder')"
            />
            <FormField
              v-model="editForm.phone"
              :label="t('userManagement.phone')"
              :placeholder="t('userManagement.phonePlaceholder')"
              :error="editFormErrors.phone"
            />
            <div class="pt-4 border-t">
              <p class="text-sm text-muted-foreground mb-3">
                {{ t("userManagement.changePasswordHint") }}
              </p>
              <FormField
                v-if="mustProveCurrentPassword"
                v-model="editForm.currentPassword"
                type="password"
                :label="t('userManagement.currentPassword')"
                :placeholder="t('userManagement.currentPasswordPlaceholder')"
                :error="editFormErrors.currentPassword"
              />
              <FormField
                v-model="editForm.password"
                type="password"
                :label="t('userManagement.newPassword')"
                :placeholder="t('userManagement.newPasswordPlaceholder')"
                :error="editFormErrors.password"
              />
            </div>
          </div>
        </form>
        <div
          v-if="canManageExternalAccounts && userToEdit"
          class="border-t pt-4"
        >
          <LinkedAccountsSection
            :key="userToEdit.name"
            mode="admin"
            :user="userToEdit.name"
          />
        </div>
        <DialogFooter>
          <Button
            variant="outline"
            @click="showEditModal = false"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            :disabled="isUpdating"
            @click="handleUpdateUser"
          >
            {{ t("common.save") }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <!-- Delete Confirmation Modal -->
    <ConfirmDeleteDialog
      v-model="showDeleteModal"
      :title="t('userManagement.deleteUser')"
      :message="t('userManagement.deleteConfirmMessage')"
      :item-name="userToDelete?.email"
      :loading="isDeleting"
      @confirm="handleDeleteUser"
    />
  </div>
</template>

<script setup lang="ts">
import type { Timestamp } from "@bufbuild/protobuf/wkt";
import {
  ChevronDown,
  Pencil,
  Plus,
  RotateCcw,
  Search,
  Trash2,
  Users,
} from "lucide-vue-next";
import { computed, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  createUser,
  deleteUser,
  listAllUsers,
  undeleteUser,
  updateUser,
} from "@/api/user";
import ConfirmDeleteDialog from "@/components/common/ConfirmDeleteDialog.vue";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import ExternalIdentityConflictsCard from "@/components/external-account/ExternalIdentityConflictsCard.vue";
import LinkedAccountsSection from "@/components/external-account/LinkedAccountsSection.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormField } from "@/components/ui/form-field";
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
import { State } from "@/types/proto-es/v1/common_pb";
import { type User, UserType } from "@/types/proto-es/v1/user_service_pb";
import { formatDate, formatDateTime } from "@/utils/datetime";

const { t, locale } = useI18n();
const authStore = useAuthStore();

// users.create / users.delete in addition to the existing self-service rules.
const canCreateUser = computed(() =>
  authStore.hasPermission("metaxisdata.users.create")
);
// An email address is an administrative field: the server refuses to move one
// — anyone's, including your own — without users.update.
const canUpdateEmail = computed(() =>
  authStore.hasPermission("metaxisdata.users.update")
);
// The admin external-account surface is an administrator errand: the server
// allows reading another user's accounts with users.get or users.update and
// changing or deleting them with users.update, so gating the whole section on
// users.update keeps the actions in one place.
const canManageExternalAccounts = computed(() =>
  authStore.hasPermission("metaxisdata.users.update")
);
const { formatError, handleError, showSuccess } = useErrorHandler();

// State
const isLoading = ref(false);
const isCreating = ref(false);
const isUpdating = ref(false);
const isDeleting = ref(false);
const restoringUser = ref<string | null>(null);
const error = ref<string | null>(null);
const searchQuery = ref("");
const showRecycleBin = ref(false);
const allUsers = ref<User[]>([]);

// Modals
const showCreateModal = ref(false);
const showEditModal = ref(false);
const showDeleteModal = ref(false);
const userToDelete = ref<User | null>(null);
const userToEdit = ref<User | null>(null);

// Forms
const createForm = ref({
  email: "",
  title: "",
  password: "",
  confirmPassword: "",
});

const createFormErrors = ref({
  email: "",
  title: "",
  password: "",
  confirmPassword: "",
});

const editForm = ref({
  email: "",
  title: "",
  phone: "",
  password: "",
  currentPassword: "",
});

const editFormErrors = ref({
  email: "",
  password: "",
  phone: "",
  title: "",
  currentPassword: "",
});

// Computed
// One walked fetch feeds both lists and the search runs locally, so a filtered
// page can no longer silently drop the users past the first page.
const activeUsers = computed(() => {
  const query = searchQuery.value.trim().toLowerCase();
  const active = allUsers.value.filter((u) => u.state !== State.DELETED);
  if (!query) {
    return active;
  }
  return active.filter(
    (user) =>
      user.email.toLowerCase().includes(query) ||
      (user.title ?? "").toLowerCase().includes(query)
  );
});

const isSearching = computed(() => searchQuery.value.trim().length > 0);

const deletedUsers = computed(() =>
  allUsers.value.filter((u) => u.state === State.DELETED)
);

// Below `md` the action column pins to the right edge so Edit/Delete/Restore
// stay reachable while the table scrolls sideways. The header keeps its tint
// and both cells cast a soft left shadow so the pinned column reads as chrome.
const stickyActionsHead =
  "sticky right-0 z-10 bg-muted/40 shadow-[-8px_0_8px_-8px_rgba(0,0,0,0.12)] md:static md:shadow-none";
const stickyActionsCell =
  "sticky right-0 z-[1] bg-card shadow-[-8px_0_8px_-8px_rgba(0,0,0,0.12)] md:static md:shadow-none";

// Changing your own password requires proving you know the current one — unless
// the account has never had a password (an OAuth-created account before its
// first one is set): there is nothing to prove, and the server accepts the
// initial password without the current one.
const isEditingSelf = computed(
  () => !!userToEdit.value && authStore.user?.name === userToEdit.value.name
);

const mustProveCurrentPassword = computed(
  () => isEditingSelf.value && userToEdit.value?.passwordSet !== false
);

// A generated `.invalid` address is the account's own placeholder to replace:
// the server accepts a self-service replacement without users.update, so the
// field is editable when an administrator may move it or the user owns a
// generated address.
const canEditEmailForTarget = computed(
  () =>
    canUpdateEmail.value ||
    (isEditingSelf.value && userToEdit.value?.emailGenerated === true)
);

// An OAuth-created account may carry a generated `.invalid` address; the edit
// form says so next to the field so an administrator knows it is a placeholder
// to replace rather than a deliverable mailbox.
const emailFieldHint = computed(() => {
  if (!canEditEmailForTarget.value) {
    return t("userManagement.emailAdminOnly");
  }
  return userToEdit.value?.emailGenerated
    ? t("userManagement.emailGeneratedHint")
    : "";
});

// Methods
function getInitials(name: string): string {
  if (!name) return "?";
  const parts = name.split(/[@\s]+/);
  if (parts.length >= 2) {
    return (parts[0][0] + parts[1][0]).toUpperCase();
  }
  return name.substring(0, 2).toUpperCase();
}

// Permission checks
function canEditUser(user: User): boolean {
  // Only normal users (UserType.END_USER) can be edited
  return user.userType === UserType.END_USER;
}

function canDeleteUser(user: User): boolean {
  // Cannot delete SYSTEM_BOT
  if (user.userType === UserType.SYSTEM_BOT) {
    return false;
  }
  // Cannot delete self
  if (authStore.user?.name === user.name) {
    return false;
  }
  return true;
}

function getCannotDeleteReason(user: User): string {
  if (user.userType === UserType.SYSTEM_BOT) {
    return t("userManagement.cannotDeleteSystemBot");
  }
  if (authStore.user?.name === user.name) {
    return t("userManagement.cannotDeleteSelf");
  }
  return "";
}

function getUserTypeLabel(userType: UserType): string {
  switch (userType) {
    case UserType.END_USER:
      return t("userManagement.typeUser");
    case UserType.SERVICE_ACCOUNT:
      return t("userManagement.typeServiceAccount");
    case UserType.SYSTEM_BOT:
      return t("userManagement.typeSystemBot");
    default:
      return t("userManagement.typeUnknown");
  }
}

function formatLastLogin(timestamp: Timestamp | undefined): string {
  return formatDate(timestamp, locale.value);
}

function formatLastLoginExact(timestamp: Timestamp | undefined): string {
  return formatDateTime(timestamp, locale.value, { seconds: true });
}

function clearSearch() {
  searchQuery.value = "";
}

async function fetchUsers() {
  isLoading.value = true;
  error.value = null;
  try {
    // One walked fetch serves both lists; the filter runs locally so a filtered
    // page cannot silently drop the users past the first page.
    const all = await listAllUsers({ showDeleted: true });
    allUsers.value = all;
  } catch (e) {
    error.value = formatError(e, "userManagement.fetchError");
  } finally {
    isLoading.value = false;
  }
}

function openCreateModal() {
  createForm.value = {
    email: "",
    title: "",
    password: "",
    confirmPassword: "",
  };
  createFormErrors.value = {
    email: "",
    title: "",
    password: "",
    confirmPassword: "",
  };
  showCreateModal.value = true;
}

function openEditModal(user: User) {
  userToEdit.value = user;
  editForm.value = {
    email: user.email,
    title: user.title,
    phone: user.phone,
    password: "",
    currentPassword: "",
  };
  editFormErrors.value = {
    email: "",
    password: "",
    phone: "",
    title: "",
    currentPassword: "",
  };
  showEditModal.value = true;
}

function confirmDelete(user: User) {
  userToDelete.value = user;
  showDeleteModal.value = true;
}

function validateCreateForm(): boolean {
  let valid = true;
  createFormErrors.value = {
    email: "",
    title: "",
    password: "",
    confirmPassword: "",
  };

  if (!createForm.value.email) {
    createFormErrors.value.email = t("userManagement.emailRequired");
    valid = false;
  } else if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(createForm.value.email)) {
    createFormErrors.value.email = t("userManagement.emailInvalid");
    valid = false;
  }

  if (!createForm.value.title) {
    createFormErrors.value.title = t("userManagement.userNameRequired");
    valid = false;
  }

  if (!createForm.value.password) {
    createFormErrors.value.password = t("userManagement.passwordRequired");
    valid = false;
  } else if (createForm.value.password.length < 8) {
    createFormErrors.value.password = t("userManagement.passwordTooShort");
    valid = false;
  }

  if (createForm.value.password !== createForm.value.confirmPassword) {
    createFormErrors.value.confirmPassword = t(
      "userManagement.passwordMismatch"
    );
    valid = false;
  }

  return valid;
}

function validateEditForm(): boolean {
  let valid = true;
  editFormErrors.value = {
    email: "",
    password: "",
    phone: "",
    title: "",
    currentPassword: "",
  };

  if (!editForm.value.email) {
    editFormErrors.value.email = t("userManagement.emailRequired");
    valid = false;
  } else if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(editForm.value.email)) {
    editFormErrors.value.email = t("userManagement.emailInvalid");
    valid = false;
  }

  if (editForm.value.password && editForm.value.password.length < 8) {
    editFormErrors.value.password = t("userManagement.passwordTooShort");
    valid = false;
  }

  if (
    editForm.value.password &&
    mustProveCurrentPassword.value &&
    !editForm.value.currentPassword
  ) {
    editFormErrors.value.currentPassword = t(
      "userManagement.currentPasswordRequired"
    );
    valid = false;
  }

  return valid;
}

async function handleCreateUser() {
  if (!validateCreateForm()) return;

  isCreating.value = true;
  try {
    await createUser(
      createForm.value.email,
      createForm.value.password,
      createForm.value.title
    );
    showCreateModal.value = false;
    showSuccess("userManagement.createSuccess");
    await fetchUsers();
  } catch (e) {
    handleError(e, "userManagement.createError");
  } finally {
    isCreating.value = false;
  }
}

async function handleUpdateUser() {
  if (!validateEditForm() || !userToEdit.value) return;

  isUpdating.value = true;
  try {
    // The address is only sent when the caller may move it; the server rejects
    // the whole request otherwise.
    const updateFields: string[] = ["title", "phone"];
    const userData: Partial<User> & { name: string } = {
      name: userToEdit.value.name,
      title: editForm.value.title,
      phone: editForm.value.phone,
    };

    if (canEditEmailForTarget.value) {
      updateFields.push("email");
      userData.email = editForm.value.email;
    }

    if (editForm.value.password) {
      updateFields.push("password");
      userData.password = editForm.value.password;
    }

    await updateUser(
      userData,
      updateFields,
      editForm.value.currentPassword || undefined
    );
    showEditModal.value = false;
    showSuccess("userManagement.updateSuccess");
    await fetchUsers();
  } catch (e) {
    handleError(e, "userManagement.updateError");
  } finally {
    isUpdating.value = false;
  }
}

async function handleDeleteUser() {
  if (!userToDelete.value) return;

  isDeleting.value = true;
  try {
    await deleteUser(userToDelete.value.name);
    showDeleteModal.value = false;
    userToDelete.value = null;
    showSuccess("userManagement.deleteSuccess");
    await fetchUsers();
  } catch (e) {
    handleError(e, "userManagement.deleteError");
  } finally {
    isDeleting.value = false;
  }
}

async function restoreUser(user: User) {
  restoringUser.value = user.name;
  try {
    await undeleteUser(user.name);
    showSuccess("userManagement.restoreSuccess");
    await fetchUsers();
  } catch (e) {
    handleError(e, "userManagement.restoreError");
  } finally {
    restoringUser.value = null;
  }
}

// Lifecycle
onMounted(() => {
  void fetchUsers();
});
</script>
