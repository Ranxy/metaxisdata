<template>
    <Card>
      <CardHeader
        data-save-anchor
        class="flex flex-row flex-wrap items-start justify-between gap-3 border-b"
      >
        <div class="space-y-1">
          <CardTitle class="text-base">
            {{ t("notificationSettings.quietHours") }}
          </CardTitle>
          <CardDescription>
            {{ t("notificationSettings.quietHoursDescription") }}
          </CardDescription>
        </div>
        <div class="flex flex-col items-start gap-1.5 sm:items-end">
          <Button
            size="sm"
            :disabled="saveDisabled"
            @click="saveQuietHours"
          >
            <Loader2
              v-if="quietHoursSaving"
              class="mr-1.5 h-4 w-4 animate-spin"
            />
            {{ t("common.save") }}
          </Button>
          <p
            v-if="isDirty"
            class="text-xs text-muted-foreground"
          >
            {{ t("notificationSettings.unsavedHint") }}
          </p>
        </div>
      </CardHeader>
      <CardContent class="pt-4">
        <p
          v-if="!canGetSettings"
          class="px-4 py-6 text-center text-sm text-muted-foreground"
        >
          {{ t("notificationSettings.quietHoursReadOnly") }}
        </p>
        <PageState
          v-else
          :loading="quietHoursLoading"
        >
          <div class="space-y-5">
            <div class="space-y-1.5">
              <label class="flex items-center gap-2 text-sm">
                <Checkbox
                  :checked="quietHoursForm.enabled"
                  :disabled="!canUpdate"
                  @update:checked="onQuietHoursEnabledChange"
                />
                <span>{{ t("notificationSettings.quietHoursEnabled") }}</span>
              </label>
              <p
                v-if="!quietHoursForm.enabled"
                class="text-sm text-muted-foreground"
              >
                {{ t("notificationSettings.quietHoursOffHint") }}
              </p>
              <p
                v-else-if="needsWindow"
                role="alert"
                class="text-sm text-destructive"
              >
                {{ t("notificationSettings.quietHoursNeedWindow") }}
              </p>
            </div>

            <div class="max-w-sm space-y-2.5">
              <Label for="quiet-hours-timezone">{{ t("notificationSettings.quietHoursTimezone") }}</Label>
              <Select
                :model-value="quietHoursForm.timezone"
                :disabled="quietHoursDisabled"
                @update:model-value="onQuietHoursTimezoneChange"
              >
                <SelectTrigger
                  id="quiet-hours-timezone"
                  :aria-label="t('notificationSettings.quietHoursTimezone')"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem
                    v-for="zone in timezoneOptions"
                    :key="zone"
                    :value="zone"
                  >
                    {{ zone }}
                  </SelectItem>
                </SelectContent>
              </Select>
              <p class="text-xs text-muted-foreground">
                {{ t("notificationSettings.quietHoursTimezoneHint") }}
              </p>
            </div>

            <div class="space-y-3">
              <div class="flex flex-wrap items-start justify-between gap-2">
                <div class="space-y-1">
                  <p class="text-sm font-medium">
                    {{ t("notificationSettings.quietWindows") }}
                  </p>
                  <p class="text-xs text-muted-foreground">
                    {{ t("notificationSettings.quietWindowsHint") }}
                  </p>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  :disabled="quietHoursDisabled"
                  @click="addQuietWindow"
                >
                  <Plus class="mr-1.5 h-4 w-4" />
                  {{ t("notificationSettings.addQuietWindow") }}
                </Button>
              </div>
              <p
                v-if="quietHoursForm.windows.length === 0"
                class="text-sm text-muted-foreground"
              >
                {{ t("notificationSettings.noQuietWindows") }}
              </p>
              <div
                v-for="(window, index) in quietHoursForm.windows"
                :key="index"
                class="rounded-md border p-3"
              >
                <div class="flex flex-wrap items-end gap-3">
                  <div class="min-w-56 flex-1 space-y-1.5">
                    <Label class="text-xs">
                      {{ t("notificationSettings.quietWindowDays") }}
                    </Label>
                    <div class="flex flex-wrap gap-x-3 gap-y-1.5">
                      <label
                        v-for="day in dayOptions"
                        :key="day.value"
                        class="flex min-h-8 cursor-pointer items-center gap-1.5 rounded-md px-1.5 text-xs hover:bg-accent/50"
                      >
                        <Checkbox
                          :checked="window.days.includes(day.value)"
                          :disabled="quietHoursDisabled"
                          @update:checked="(value: boolean | 'indeterminate') => toggleQuietWindowDay(window, day.value, value === true)"
                        />
                        <span>{{ day.label }}</span>
                      </label>
                    </div>
                  </div>
                  <div class="w-32">
                    <FormField
                      v-model="window.start"
                      type="time"
                      :label="t('notificationSettings.quietWindowStart')"
                      :disabled="quietHoursDisabled"
                      :error="windowErrors[index]"
                    />
                  </div>
                  <div class="w-32">
                    <FormField
                      v-model="window.end"
                      type="time"
                      :label="t('notificationSettings.quietWindowEnd')"
                      :disabled="quietHoursDisabled"
                    />
                  </div>
                  <Button
                    variant="ghost"
                    size="sm"
                    class="text-destructive"
                    :disabled="!canUpdate"
                    @click="removeQuietWindow(index)"
                  >
                    {{ t("common.delete") }}
                  </Button>
                </div>
              </div>
            </div>

            <div class="space-y-3">
              <div class="flex flex-wrap items-start justify-between gap-2">
                <div class="space-y-1">
                  <p class="text-sm font-medium">
                    {{ t("notificationSettings.maintenanceWindows") }}
                  </p>
                  <p class="text-xs text-muted-foreground">
                    {{ t("notificationSettings.maintenanceWindowsHint") }}
                  </p>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  :disabled="quietHoursDisabled"
                  @click="addMaintenanceWindow"
                >
                  <Plus class="mr-1.5 h-4 w-4" />
                  {{ t("notificationSettings.addMaintenanceWindow") }}
                </Button>
              </div>
              <p
                v-if="quietHoursForm.maintenanceWindows.length === 0"
                class="text-sm text-muted-foreground"
              >
                {{ t("notificationSettings.noMaintenanceWindows") }}
              </p>
              <div
                v-for="(window, index) in quietHoursForm.maintenanceWindows"
                :key="index"
                class="rounded-md border p-3"
              >
                <div class="flex flex-wrap items-end gap-3">
                  <div class="min-w-56 flex-1">
                    <FormField
                      v-model="window.start"
                      type="datetime-local"
                      :label="t('notificationSettings.maintenanceWindowStart')"
                      :disabled="quietHoursDisabled"
                      :error="maintenanceWindowErrors[index]"
                    />
                  </div>
                  <div class="min-w-56 flex-1">
                    <FormField
                      v-model="window.end"
                      type="datetime-local"
                      :label="t('notificationSettings.maintenanceWindowEnd')"
                      :disabled="quietHoursDisabled"
                    />
                  </div>
                  <Button
                    variant="ghost"
                    size="sm"
                    class="text-destructive"
                    :disabled="!canUpdate"
                    @click="removeMaintenanceWindow(index)"
                  >
                    {{ t("common.delete") }}
                  </Button>
                </div>
              </div>
            </div>
          </div>
        </PageState>
      </CardContent>
      <StickySaveBar
        v-if="isDirty"
        compact
        anchor="parent"
        class="rounded-b-lg"
        :hint="t('notificationSettings.unsavedHint')"
        :saving="quietHoursSaving"
        :disabled="saveDisabled"
        @save="saveQuietHours"
      />
    </Card>
</template>

<script setup lang="ts">
import { create } from "@bufbuild/protobuf";
import { Loader2, Plus } from "lucide-vue-next";
import { computed, onMounted, reactive, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { getQuietHoursSetting, updateQuietHoursSetting } from "@/api/setting";
import PageState from "@/components/common/PageState.vue";
import StickySaveBar from "@/components/common/StickySaveBar.vue";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import FormField from "@/components/ui/form-field/FormField.vue";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useErrorHandler } from "@/composables/useErrorHandler";
import { notify } from "@/lib/notify";
import {
  DayOfWeek,
  type MaintenanceWindow,
  MaintenanceWindowSchema,
  type QuietHoursSetting,
  QuietHoursSettingSchema,
  type QuietWindow,
  QuietWindowSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  fromLocalDateTimeInput,
  HHMM_RE,
  toLocalDateTimeInput,
} from "@/utils/scheduleWindow";

/**
 * The quiet hours card: the timezone and the recurring or maintenance windows
 * that hold deliveries. The schedule is its own resource, so the card loads and
 * saves it; the page only hands it the caller's permissions.
 */
const props = defineProps<{
  canUpdate: boolean;
  canGetSettings: boolean;
}>();

const emit = defineEmits<{
  "update:dirty": [value: boolean];
}>();

const { t } = useI18n();
const { formatError } = useErrorHandler();

// ---- Workspace quiet hours -------------------------------------------------

const browserTimezone = (() => {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
})();

// A short curated list; the browser zone and any stored zone are added to it.
const QUIET_HOURS_TIMEZONES = [
  "UTC",
  "Asia/Shanghai",
  "Asia/Tokyo",
  "Asia/Singapore",
  "Asia/Kolkata",
  "Europe/London",
  "Europe/Berlin",
  "Europe/Paris",
  "America/New_York",
  "America/Chicago",
  "America/Denver",
  "America/Los_Angeles",
  "Australia/Sydney",
];

interface QuietWindowForm {
  days: DayOfWeek[];
  start: string;
  end: string;
}

interface MaintenanceWindowForm {
  start: string;
  end: string;
}

interface QuietHoursFormState {
  enabled: boolean;
  timezone: string;
  windows: QuietWindowForm[];
  maintenanceWindows: MaintenanceWindowForm[];
}

const quietHoursLoading = ref(false);
const quietHoursSaving = ref(false);
const quietHoursForm = reactive<QuietHoursFormState>({
  enabled: false,
  timezone: browserTimezone,
  windows: [],
  maintenanceWindows: [],
});

function formSnapshot(): string {
  return JSON.stringify({
    enabled: quietHoursForm.enabled,
    timezone: quietHoursForm.timezone,
    windows: quietHoursForm.windows.map((window) => ({
      days: [...window.days],
      start: window.start,
      end: window.end,
    })),
    maintenanceWindows: quietHoursForm.maintenanceWindows.map((window) => ({
      start: window.start,
      end: window.end,
    })),
  });
}

const savedSnapshot = ref(formSnapshot());
const isDirty = computed(() => formSnapshot() !== savedSnapshot.value);

watch(
  isDirty,
  (value) => {
    emit("update:dirty", value);
  },
  { immediate: true }
);

const quietHoursDisabled = computed(
  () => !props.canUpdate || !quietHoursForm.enabled
);

function isBlankQuietWindow(window: QuietWindowForm): boolean {
  return window.days.length === 0 && !window.start.trim() && !window.end.trim();
}

function isBlankMaintenanceWindow(window: MaintenanceWindowForm): boolean {
  return !window.start.trim() && !window.end.trim();
}

/**
 * A row the user added is never silently dropped: an empty or half-filled row
 * is marked where it stands, so Save cannot skip something that looks filled.
 */
const windowErrors = computed<string[]>(() =>
  quietHoursForm.windows.map((window) => {
    if (isBlankQuietWindow(window)) {
      return t("notificationSettings.quietWindowIncomplete");
    }
    const start = window.start.trim();
    const end = window.end.trim();
    if (
      window.days.length === 0 ||
      !HHMM_RE.test(start) ||
      !HHMM_RE.test(end) ||
      start === end
    ) {
      return t("notificationSettings.quietWindowInvalid");
    }
    return "";
  })
);

const maintenanceWindowErrors = computed<string[]>(() =>
  quietHoursForm.maintenanceWindows.map((window) => {
    if (isBlankMaintenanceWindow(window)) {
      return t("notificationSettings.maintenanceWindowIncomplete");
    }
    const start = fromLocalDateTimeInput(window.start.trim());
    const end = fromLocalDateTimeInput(window.end.trim());
    if (!start || !end || start.seconds >= end.seconds) {
      return t("notificationSettings.maintenanceWindowInvalid");
    }
    return "";
  })
);

const rowsValid = computed(
  () =>
    windowErrors.value.every((error) => error === "") &&
    maintenanceWindowErrors.value.every((error) => error === "")
);

const needsWindow = computed(
  () =>
    quietHoursForm.enabled &&
    quietHoursForm.windows.length === 0 &&
    quietHoursForm.maintenanceWindows.length === 0
);

const quietHoursValid = computed(() => !needsWindow.value && rowsValid.value);

const saveDisabled = computed(
  () =>
    !props.canUpdate ||
    quietHoursLoading.value ||
    quietHoursSaving.value ||
    !isDirty.value ||
    !quietHoursValid.value
);

const timezoneOptions = computed(() => {
  const options = [...QUIET_HOURS_TIMEZONES];
  for (const zone of [browserTimezone, quietHoursForm.timezone]) {
    if (zone && !options.includes(zone)) {
      options.unshift(zone);
    }
  }
  return options;
});

const dayOptions = computed(() => [
  { value: DayOfWeek.MONDAY, label: t("notificationSettings.dayMonday") },
  { value: DayOfWeek.TUESDAY, label: t("notificationSettings.dayTuesday") },
  { value: DayOfWeek.WEDNESDAY, label: t("notificationSettings.dayWednesday") },
  { value: DayOfWeek.THURSDAY, label: t("notificationSettings.dayThursday") },
  { value: DayOfWeek.FRIDAY, label: t("notificationSettings.dayFriday") },
  { value: DayOfWeek.SATURDAY, label: t("notificationSettings.daySaturday") },
  { value: DayOfWeek.SUNDAY, label: t("notificationSettings.daySunday") },
]);

async function loadQuietHours() {
  if (!props.canGetSettings) {
    return;
  }
  quietHoursLoading.value = true;
  try {
    const setting = await getQuietHoursSetting();
    quietHoursForm.enabled = setting.enabled;
    quietHoursForm.timezone = setting.timezone || browserTimezone;
    quietHoursForm.windows = setting.windows.map((window) => ({
      days: [...window.days],
      start: window.start,
      end: window.end,
    }));
    quietHoursForm.maintenanceWindows = setting.maintenanceWindows.map(
      (window) => ({
        start: toLocalDateTimeInput(window.start),
        end: toLocalDateTimeInput(window.end),
      })
    );
    savedSnapshot.value = formSnapshot();
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    quietHoursLoading.value = false;
  }
}

function onQuietHoursEnabledChange(value: boolean | "indeterminate") {
  quietHoursForm.enabled = value === true;
}

function onQuietHoursTimezoneChange(value: unknown) {
  quietHoursForm.timezone = String(value);
}

function addQuietWindow() {
  quietHoursForm.windows.push({ days: [], start: "", end: "" });
}

function removeQuietWindow(index: number) {
  quietHoursForm.windows.splice(index, 1);
}

function toggleQuietWindowDay(
  window: QuietWindowForm,
  day: DayOfWeek,
  checked: boolean
) {
  if (checked) {
    if (!window.days.includes(day)) {
      window.days.push(day);
    }
    return;
  }
  window.days = window.days.filter((item) => item !== day);
}

function addMaintenanceWindow() {
  quietHoursForm.maintenanceWindows.push({ start: "", end: "" });
}

function removeMaintenanceWindow(index: number) {
  quietHoursForm.maintenanceWindows.splice(index, 1);
}

/**
 * The schedule to write. The Save button is disabled while a row is invalid,
 * so nothing is silently skipped or sent half-filled; the timezone guard covers
 * the one value the select cannot produce.
 */
function buildQuietHoursSetting(): QuietHoursSetting | null {
  const enabled = quietHoursForm.enabled;
  const timezone = quietHoursForm.timezone.trim();
  if (enabled && timezone === "") {
    notify.error(t("notificationSettings.quietHoursTimezoneRequired"));
    return null;
  }
  if (!quietHoursValid.value) {
    return null;
  }
  const windows: QuietWindow[] = quietHoursForm.windows.map((window) =>
    create(QuietWindowSchema, {
      days: window.days,
      start: window.start.trim(),
      end: window.end.trim(),
    })
  );
  const maintenanceWindows: MaintenanceWindow[] =
    quietHoursForm.maintenanceWindows.map((window) =>
      create(MaintenanceWindowSchema, {
        start: fromLocalDateTimeInput(window.start.trim())!,
        end: fromLocalDateTimeInput(window.end.trim())!,
      })
    );
  return create(QuietHoursSettingSchema, {
    enabled,
    timezone,
    windows,
    maintenanceWindows,
  });
}

async function saveQuietHours() {
  if (
    !props.canUpdate ||
    quietHoursSaving.value ||
    !isDirty.value ||
    !quietHoursValid.value
  ) {
    return;
  }
  const setting = buildQuietHoursSetting();
  if (!setting) {
    return;
  }
  quietHoursSaving.value = true;
  try {
    await updateQuietHoursSetting(setting);
    notify.success(t("notificationSettings.quietHoursSaved"));
    await loadQuietHours();
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    quietHoursSaving.value = false;
  }
}
onMounted(async () => {
  await loadQuietHours();
});
</script>
