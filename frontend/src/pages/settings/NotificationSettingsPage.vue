<template>
  <div class="space-y-4">
    <PageHeader
      :title="t('notificationSettings.title')"
      :description="t('notificationSettings.pageDescription')"
    />

    <!-- Channels: who an outbound message goes to and for what. -->
    <ChannelCard
      :channels="channels"
      :loading="loading"
      :testing="testing"
      :can-update="canUpdate"
      @create="openCreate"
      @test="testChannel"
      @edit="openEdit"
      @delete="confirmDelete"
    />

    <!-- Email delivery: the SMTP server an EMAIL channel sends through. -->
    <EmailCard
      :can-update="canUpdate"
      :can-get-settings="canGetSettings"
      @update:dirty="emailDirty = $event"
    />

    <!-- Quiet hours: hold deliveries during a recurring or maintenance window. -->
    <QuietHoursCard
      :can-update="canUpdate"
      :can-get-settings="canGetSettings"
      @update:dirty="quietDirty = $event"
    />

    <!-- Routing rules: owner and team rules that select extra channels. -->
    <RouteCard
      :routes="routes"
      :loading="routesLoading"
      :channels="channels"
      :users="users"
      :can-update="canUpdate"
      :can-get-settings="canGetSettings"
      @create="openCreateRoute"
      @edit="openEditRoute"
      @delete="confirmDeleteRoute"
    />

    <!-- Deliveries: what was queued, what was sent, what is stuck. -->
    <DeliveryCard
      :deliveries="deliveries"
      :loading="deliveriesLoading"
      :filter="deliveryFilter"
      :next-token="nextDeliveryToken"
      :can-update="canUpdate"
      @filter="setDeliveryFilter"
      @refresh="refreshDeliveries"
      @retry="retryDelivery"
      @load-more="loadMoreDeliveries"
    />

    <!-- Create / edit one channel. -->
    <ChannelDialog
      v-model:open="dialogOpen"
      :editing="editingChannel"
      :saving="saving"
      @submit="saveChannel"
    />

    <ConfirmDeleteDialog
      v-model="deleteOpen"
      :title="t('notificationSettings.deleteTitle')"
      :message="t('notificationSettings.deleteDescription')"
      :item-name="pendingDelete?.displayName ?? ''"
      @confirm="deleteChannel"
    />

    <!-- Create / edit one routing rule. -->
    <RouteDialog
      v-model:open="routeDialogOpen"
      :editing="editingRoute"
      :saving="routeSaving"
      :users="users"
      :groups="groups"
      :channels="channels"
      :choices-loading="routeChoicesLoading"
      :choices-error="routeChoicesError"
      @submit="saveRoute"
      @retry-choices="loadRouteChoices"
    />

    <ConfirmDeleteDialog
      v-model="routeDeleteOpen"
      :title="t('notificationSettings.deleteRouteTitle')"
      :message="t('notificationSettings.deleteRouteDescription')"
      :item-name="pendingDeleteRoute?.displayName ?? ''"
      @confirm="deleteRoute"
    />

    <UnsavedChangesDialog
      :open="leaveOpen"
      :title="t('common.unsaved.title')"
      :message="t('common.unsaved.message')"
      :stay-label="t('common.unsaved.stay')"
      :leave-label="t('common.unsaved.leave')"
      @stay="leaveStay"
      @leave="leaveConfirm"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { listGroups } from "@/api/group";
import {
  createNotificationChannel,
  createNotificationRoute,
  deleteNotificationChannel,
  deleteNotificationRoute,
  listNotificationChannels,
  listNotificationDeliveriesPage,
  listNotificationRoutes,
  retryNotificationDelivery,
  testNotificationChannel,
  updateNotificationChannel,
  updateNotificationRoute,
} from "@/api/notification";
import { listAllUsers } from "@/api/user";
import ConfirmDeleteDialog from "@/components/common/ConfirmDeleteDialog.vue";
import UnsavedChangesDialog from "@/components/common/UnsavedChangesDialog.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import ChannelCard from "@/components/settings/notification/ChannelCard.vue";
import ChannelDialog from "@/components/settings/notification/ChannelDialog.vue";
import DeliveryCard from "@/components/settings/notification/DeliveryCard.vue";
import EmailCard from "@/components/settings/notification/EmailCard.vue";
import QuietHoursCard from "@/components/settings/notification/QuietHoursCard.vue";
import RouteCard from "@/components/settings/notification/RouteCard.vue";
import RouteDialog from "@/components/settings/notification/RouteDialog.vue";
import { useErrorHandler } from "@/composables/useErrorHandler";
import { useUnsavedChangesGuard } from "@/composables/useUnsavedChangesGuard";
import { notify } from "@/lib/notify";
import { useAuthStore } from "@/store/modules/auth";
import type { Group } from "@/types/proto-es/v1/group_service_pb";
import {
  type NotificationChannel,
  type NotificationChannelSecret,
  type NotificationDelivery,
  NotificationDeliveryState,
  type NotificationRoute,
} from "@/types/proto-es/v1/notification_service_pb";
import type { User } from "@/types/proto-es/v1/user_service_pb";

/**
 * Outbound notification channels. A channel is a destination an administrator
 * configures; every in-app message an event produces is posted to it once. The
 * credential (the endpoint URL, and the signing key when signing) is write-only:
 * the read reports only whether one is stored, so editing keeps it unless the
 * field is filled in again. An email channel has no credential — it delivers
 * through the workspace SMTP setting rendered above the delivery table.
 */

const { t } = useI18n();
const authStore = useAuthStore();
const { formatError } = useErrorHandler();

const canUpdate = computed(() =>
  authStore.hasPermission("metaxisdata.settings.update")
);
const canGetSettings = computed(() =>
  authStore.hasPermission("metaxisdata.settings.get")
);

const loading = ref(false);
const channels = ref<NotificationChannel[]>([]);
const testing = ref("");

// The two editable cards report whether they have unsaved edits; the guard
// below asks before navigating away with either draft still dirty.
const emailDirty = ref(false);
const quietDirty = ref(false);
const {
  open: leaveOpen,
  stay: leaveStay,
  leave: leaveConfirm,
} = useUnsavedChangesGuard(() => emailDirty.value || quietDirty.value);

const deliveriesLoading = ref(false);
const deliveries = ref<NotificationDelivery[]>([]);
const nextDeliveryToken = ref("");
const deliveryFilter = ref<"all" | "pending" | "sending" | "dead" | "sent">(
  "all"
);

const dialogOpen = ref(false);
const saving = ref(false);
const editingChannel = ref<NotificationChannel | null>(null);
const pendingDelete = ref<NotificationChannel | null>(null);
const deleteOpen = ref(false);

async function loadChannels() {
  loading.value = true;
  try {
    channels.value = await listNotificationChannels();
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    loading.value = false;
  }
}

function deliveryStateForFilter(): NotificationDeliveryState {
  switch (deliveryFilter.value) {
    case "pending":
      return NotificationDeliveryState.PENDING;
    case "dead":
      return NotificationDeliveryState.DEAD;
    case "sending":
      return NotificationDeliveryState.SENDING;
    case "sent":
      return NotificationDeliveryState.SENT;
    default:
      return NotificationDeliveryState.UNSPECIFIED;
  }
}

async function loadDeliveries(reset: boolean) {
  deliveriesLoading.value = true;
  try {
    const page = await listNotificationDeliveriesPage({
      pageSize: 50,
      pageToken: reset ? "" : nextDeliveryToken.value,
      state: deliveryStateForFilter(),
    });
    deliveries.value = reset
      ? page.items
      : [...deliveries.value, ...page.items];
    nextDeliveryToken.value = page.nextPageToken;
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    deliveriesLoading.value = false;
  }
}

async function refreshDeliveries() {
  await loadDeliveries(true);
}

function setDeliveryFilter(value: string) {
  deliveryFilter.value = value as typeof deliveryFilter.value;
  deliveries.value = [];
  nextDeliveryToken.value = "";
  void loadDeliveries(true);
}

async function loadMoreDeliveries() {
  await loadDeliveries(false);
}

async function retryDelivery(delivery: NotificationDelivery) {
  try {
    await retryNotificationDelivery(delivery.name);
    notify.success(t("notificationSettings.retried"));
    await refreshDeliveries();
  } catch (error) {
    notify.error(formatError(error));
  }
}

// ---- Routing rules ---------------------------------------------------------

const routes = ref<NotificationRoute[]>([]);
const routesLoading = ref(false);
const users = ref<User[]>([]);
const groups = ref<Group[]>([]);

const routeDialogOpen = ref(false);
const routeSaving = ref(false);
const editingRoute = ref<NotificationRoute | null>(null);
const pendingDeleteRoute = ref<NotificationRoute | null>(null);
const routeDeleteOpen = ref(false);
const routeChoicesLoading = ref(false);
const routeChoicesError = ref(false);

async function loadRoutes() {
  if (!canGetSettings.value) {
    return;
  }
  routesLoading.value = true;
  try {
    routes.value = await listNotificationRoutes();
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    routesLoading.value = false;
  }
}

// The routing dialog's owner and group pickers are loaded on first open, not on
// page load: a reader with settings.get but without users.list/groups.list would
// otherwise get an error toast every visit, and the routes card itself still works.
let routeChoicesLoaded = false;

async function loadRouteChoices() {
  if (
    routeChoicesLoaded ||
    routeChoicesLoading.value ||
    !canGetSettings.value
  ) {
    return;
  }
  routeChoicesLoading.value = true;
  routeChoicesError.value = false;
  try {
    const [userResult, groupResult] = await Promise.allSettled([
      listAllUsers(),
      listGroups(),
    ]);
    if (userResult.status === "fulfilled") {
      users.value = userResult.value;
    }
    if (groupResult.status === "fulfilled") {
      groups.value = groupResult.value.groups;
    }
    // Cache only a complete load: a failed picker must be retryable on the
    // next open instead of masquerading as "no users to choose from".
    routeChoicesError.value =
      userResult.status === "rejected" || groupResult.status === "rejected";
    routeChoicesLoaded = !routeChoicesError.value;
  } finally {
    routeChoicesLoading.value = false;
  }
}

function openCreateRoute() {
  editingRoute.value = null;
  void loadRouteChoices();
  routeDialogOpen.value = true;
}

function openEditRoute(route: NotificationRoute) {
  editingRoute.value = route;
  void loadRouteChoices();
  routeDialogOpen.value = true;
}

async function saveRoute(route: NotificationRoute) {
  routeSaving.value = true;
  try {
    if (editingRoute.value) {
      await updateNotificationRoute(route, [
        "display_name",
        "enabled",
        "match",
        "channels",
      ]);
      notify.success(t("notificationSettings.routeUpdated"));
    } else {
      await createNotificationRoute(route);
      notify.success(t("notificationSettings.routeCreated"));
    }
    routeDialogOpen.value = false;
    await loadRoutes();
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    routeSaving.value = false;
  }
}

function confirmDeleteRoute(route: NotificationRoute) {
  pendingDeleteRoute.value = route;
  routeDeleteOpen.value = true;
}

async function deleteRoute() {
  const route = pendingDeleteRoute.value;
  if (!route) {
    return;
  }
  try {
    await deleteNotificationRoute(route.name);
    notify.success(t("notificationSettings.routeDeleted"));
    pendingDeleteRoute.value = null;
    routeDeleteOpen.value = false;
    await loadRoutes();
  } catch (error) {
    notify.error(formatError(error));
  }
}

// ---- Channel dialog --------------------------------------------------------

function openCreate() {
  editingChannel.value = null;
  dialogOpen.value = true;
}

function openEdit(channel: NotificationChannel) {
  editingChannel.value = channel;
  dialogOpen.value = true;
}

async function saveChannel(
  channel: NotificationChannel,
  secret?: NotificationChannelSecret
) {
  saving.value = true;
  try {
    if (editingChannel.value) {
      await updateNotificationChannel(
        channel,
        [
          "display_name",
          "enabled",
          "event_types",
          "min_severity",
          "language",
          "config",
          "bypass_quiet_hours",
          "routed_only",
        ],
        secret
      );
      notify.success(t("notificationSettings.updated"));
    } else {
      await createNotificationChannel(channel, secret);
      notify.success(t("notificationSettings.created"));
    }
    dialogOpen.value = false;
    await loadChannels();
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    saving.value = false;
  }
}

async function testChannel(channel: NotificationChannel) {
  testing.value = channel.name;
  try {
    await testNotificationChannel(channel.name);
    notify.success(t("notificationSettings.testSent"));
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    testing.value = "";
  }
}

function confirmDelete(channel: NotificationChannel) {
  pendingDelete.value = channel;
  deleteOpen.value = true;
}

async function deleteChannel() {
  const channel = pendingDelete.value;
  if (!channel) {
    return;
  }
  try {
    await deleteNotificationChannel(channel.name);
    notify.success(t("notificationSettings.deleted"));
    pendingDelete.value = null;
    deleteOpen.value = false;
    await loadChannels();
    await refreshDeliveries();
  } catch (error) {
    notify.error(formatError(error));
  }
}

onMounted(async () => {
  await Promise.all([loadChannels(), loadDeliveries(true), loadRoutes()]);
});
</script>
