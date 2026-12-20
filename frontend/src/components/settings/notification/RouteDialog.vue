<template>
    <Dialog
      :open="open"
      @update:open="(value: boolean) => emit('update:open', value)"
    >
      <FormDialog
        :title="
          editing
            ? t('notificationSettings.editRoute')
            : t('notificationSettings.newRoute')
        "
        :description="t('notificationSettings.routeDialogDescription')"
        content-class="max-w-2xl"
      >
        <div class="space-y-4">
          <FormField
            v-model="routeForm.displayName"
            :label="t('notificationSettings.name')"
            :placeholder="t('notificationSettings.routeNamePlaceholder')"
            required
          />

          <label class="flex items-center gap-2 text-sm">
            <Checkbox
              :checked="routeForm.enabled"
              @update:checked="onRouteEnabledChange"
            />
            <span>{{ t("notificationSettings.enabled") }}</span>
          </label>

          <div class="space-y-1">
            <p class="text-sm font-medium">
              {{ t("notificationSettings.routeMatch") }}
            </p>
            <p class="text-xs text-muted-foreground">
              {{ t("notificationSettings.routeMatchHint") }}
            </p>
          </div>

          <div class="space-y-2.5">
            <Label for="route-min-severity">{{ t("notificationSettings.minSeverity") }}</Label>
            <Select
              :model-value="String(routeForm.minSeverity)"
              @update:model-value="onRouteMinSeverityChange"
            >
              <SelectTrigger
                id="route-min-severity"
                :aria-label="t('notificationSettings.minSeverity')"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="0">
                  {{ t("notificationSettings.severityAny") }}
                </SelectItem>
                <SelectItem value="1">
                  {{ t("notificationSettings.severityInfo") }}
                </SelectItem>
                <SelectItem value="2">
                  {{ t("notificationSettings.severityWarning") }}
                </SelectItem>
                <SelectItem value="3">
                  {{ t("notificationSettings.severityError") }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div class="space-y-2">
            <p class="text-sm font-medium leading-none">{{ t("notificationSettings.eventTypes") }}</p>
            <div class="space-y-2">
              <label
                v-for="option in routeEventTypeOptions"
                :key="option.value"
                class="flex items-center gap-2 text-sm"
              >
                <Checkbox
                  :checked="routeForm.eventTypes.includes(option.value)"
                  @update:checked="(value: boolean | 'indeterminate') => toggleRouteEventType(option.value, value === true)"
                />
                <span>{{ option.label }}</span>
              </label>
            </div>
          </div>

          <div class="space-y-2">
            <div class="space-y-1">
              <Label>{{ t("notificationSettings.routeOwners") }}</Label>
              <p class="text-xs text-muted-foreground">
                {{ t("notificationSettings.routeAudienceHint") }}
              </p>
            </div>
            <div class="max-h-40 space-y-2 overflow-y-auto rounded-md border p-3">
              <p
                v-if="choicesLoading"
                class="text-xs text-muted-foreground"
              >
                {{ t("notificationSettings.routeChoicesLoading") }}
              </p>
              <div
                v-else-if="choicesError"
                class="space-y-2"
              >
                <p
                  role="alert"
                  class="text-xs text-destructive"
                >
                  {{ t("notificationSettings.routeChoicesError") }}
                </p>
                <Button
                  variant="outline"
                  size="sm"
                  @click="emit('retry-choices')"
                >
                  {{ t("common.retry") }}
                </Button>
              </div>
              <template v-else>
                <p
                  v-if="users.length === 0"
                  class="text-xs text-muted-foreground"
                >
                  {{ t("notificationSettings.routeNoUsers") }}
                </p>
                <label
                  v-for="user in users"
                  :key="user.name"
                  class="flex items-center gap-2 text-sm"
                >
                  <Checkbox
                    :checked="routeForm.owners.includes(user.name)"
                    @update:checked="(value: boolean | 'indeterminate') => toggleRouteOwner(user.name, value === true)"
                  />
                  <span>{{ user.email }}</span>
                </label>
              </template>
            </div>
          </div>

          <div class="space-y-2">
            <div class="space-y-1">
              <Label>{{ t("notificationSettings.routeGroups") }}</Label>
            </div>
            <div class="max-h-40 space-y-2 overflow-y-auto rounded-md border p-3">
              <p
                v-if="choicesLoading"
                class="text-xs text-muted-foreground"
              >
                {{ t("notificationSettings.routeChoicesLoading") }}
              </p>
              <div
                v-else-if="choicesError"
                class="space-y-2"
              >
                <p
                  role="alert"
                  class="text-xs text-destructive"
                >
                  {{ t("notificationSettings.routeChoicesError") }}
                </p>
                <Button
                  variant="outline"
                  size="sm"
                  @click="emit('retry-choices')"
                >
                  {{ t("common.retry") }}
                </Button>
              </div>
              <template v-else>
                <p
                  v-if="groups.length === 0"
                  class="text-xs text-muted-foreground"
                >
                  {{ t("notificationSettings.routeNoGroups") }}
                </p>
                <label
                  v-for="group in groups"
                  :key="group.name"
                  class="flex items-center gap-2 text-sm"
                >
                  <Checkbox
                    :checked="routeForm.groups.includes(groupEmail(group))"
                    @update:checked="(value: boolean | 'indeterminate') => toggleRouteGroup(groupEmail(group), value === true)"
                  />
                  <span>{{ group.title || groupEmail(group) }}</span>
                </label>
              </template>
            </div>
          </div>

          <div class="space-y-2">
            <div class="space-y-1">
              <Label>{{ t("notificationSettings.routeChannels") }}</Label>
              <p class="text-xs text-muted-foreground">
                {{ t("notificationSettings.routeChannelsHint") }}
              </p>
            </div>
            <div class="max-h-40 space-y-2 overflow-y-auto rounded-md border p-3">
              <p
                v-if="channels.length === 0"
                class="text-xs text-muted-foreground"
              >
                {{ t("notificationSettings.routeNoChannels") }}
              </p>
              <label
                v-for="channel in channels"
                :key="channel.name"
                class="flex items-center gap-2 text-sm"
              >
                <Checkbox
                  :checked="routeForm.channels.includes(channel.name)"
                  @update:checked="(value: boolean | 'indeterminate') => toggleRouteChannel(channel.name, value === true)"
                />
                <span>{{ channel.displayName }}</span>
              </label>
            </div>
          </div>
        </div>

        <template #footer>
          <Button
            variant="outline"
            @click="emit('update:open', false)"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            :disabled="saving"
            @click="saveRoute"
          >
            <Loader2
              v-if="saving"
              class="mr-1.5 h-4 w-4 animate-spin"
            />
            {{ t("common.save") }}
          </Button>
        </template>
      </FormDialog>
    </Dialog>
</template>

<script setup lang="ts">
import { create } from "@bufbuild/protobuf";
import { Loader2 } from "lucide-vue-next";
import { computed, reactive, watch } from "vue";
import { useI18n } from "vue-i18n";
import FormDialog from "@/components/common/FormDialog.vue";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog } from "@/components/ui/dialog";
import FormField from "@/components/ui/form-field/FormField.vue";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { notify } from "@/lib/notify";
import type { Group } from "@/types/proto-es/v1/group_service_pb";
import {
  type NotificationChannel,
  type NotificationRoute,
  NotificationRouteMatchSchema,
  NotificationRouteSchema,
  NotificationSeverity,
  NotificationType,
} from "@/types/proto-es/v1/notification_service_pb";
import type { User } from "@/types/proto-es/v1/user_service_pb";
import { routeEventTypeOptions as notificationRouteEventTypeOptions } from "@/utils/notificationLabels";

/**
 * The create/edit dialog for one routing rule. It owns the draft, so a cancelled
 * edit leaves no half-filled form behind; the page owns the request, the update
 * mask and the reload.
 */
const props = defineProps<{
  open: boolean;
  /** The rule being edited, or null while creating one. */
  editing: NotificationRoute | null;
  saving: boolean;
  /** The owner picker's choices. */
  users: User[];
  /** The group picker's choices. */
  groups: Group[];
  /** The channel picker's choices. */
  channels: NotificationChannel[];
  /** Whether the owner/group choices are still being fetched. */
  choicesLoading?: boolean;
  /** Whether fetching the owner/group choices failed. */
  choicesError?: boolean;
}>();

const emit = defineEmits<{
  "update:open": [value: boolean];
  submit: [route: NotificationRoute];
  "retry-choices": [];
}>();

const { t } = useI18n();

const routeEventTypeOptions = computed(() =>
  notificationRouteEventTypeOptions(t)
);

interface RouteForm {
  displayName: string;
  enabled: boolean;
  eventTypes: NotificationType[];
  minSeverity: NotificationSeverity;
  owners: string[];
  groups: string[];
  channels: string[];
}

const routeForm = reactive<RouteForm>({
  displayName: "",
  enabled: true,
  eventTypes: [],
  minSeverity: NotificationSeverity.UNSPECIFIED,
  owners: [],
  groups: [],
  channels: [],
});

function resetRouteForm() {
  routeForm.displayName = "";
  routeForm.enabled = true;
  routeForm.eventTypes = [];
  routeForm.minSeverity = NotificationSeverity.UNSPECIFIED;
  routeForm.owners = [];
  routeForm.groups = [];
  routeForm.channels = [];
}

function populateForm(route: NotificationRoute) {
  routeForm.displayName = route.displayName;
  routeForm.enabled = route.enabled;
  routeForm.eventTypes = [...(route.match?.eventTypes ?? [])];
  routeForm.minSeverity =
    route.match?.minSeverity ?? NotificationSeverity.UNSPECIFIED;
  routeForm.owners = [...(route.match?.owners ?? [])];
  routeForm.groups = [...(route.match?.groups ?? [])];
  routeForm.channels = [...route.channels];
}

watch(
  () => props.open,
  (open) => {
    if (!open) {
      return;
    }
    if (props.editing) {
      populateForm(props.editing);
    } else {
      resetRouteForm();
    }
  }
);

function onRouteEnabledChange(value: boolean | "indeterminate") {
  routeForm.enabled = value === true;
}

function onRouteMinSeverityChange(value: unknown) {
  routeForm.minSeverity = Number(value) as NotificationSeverity;
}

function toggleRouteEventType(value: NotificationType, checked: boolean) {
  if (checked) {
    if (!routeForm.eventTypes.includes(value)) {
      routeForm.eventTypes.push(value);
    }
    return;
  }
  routeForm.eventTypes = routeForm.eventTypes.filter((item) => item !== value);
}

function toggleRouteOwner(name: string, checked: boolean) {
  routeForm.owners = checked
    ? [...routeForm.owners, name]
    : routeForm.owners.filter((item) => item !== name);
}

function toggleRouteGroup(email: string, checked: boolean) {
  routeForm.groups = checked
    ? [...routeForm.groups, email]
    : routeForm.groups.filter((item) => item !== email);
}

function toggleRouteChannel(name: string, checked: boolean) {
  routeForm.channels = checked
    ? [...routeForm.channels, name]
    : routeForm.channels.filter((item) => item !== name);
}

function buildRoute(): NotificationRoute {
  return create(NotificationRouteSchema, {
    name: props.editing?.name ?? "",
    displayName: routeForm.displayName.trim(),
    enabled: routeForm.enabled,
    match: create(NotificationRouteMatchSchema, {
      eventTypes: routeForm.eventTypes,
      minSeverity: routeForm.minSeverity,
      owners: routeForm.owners,
      groups: routeForm.groups,
    }),
    channels: routeForm.channels,
  });
}

function groupEmail(group: Group): string {
  return group.name.replace(/^groups\//, "");
}

function saveRoute() {
  if (routeForm.displayName.trim() === "") {
    notify.error(t("notificationSettings.routeNameRequired"));
    return;
  }
  if (routeForm.channels.length === 0) {
    notify.error(t("notificationSettings.routeChannelsRequired"));
    return;
  }
  emit("submit", buildRoute());
}
</script>
