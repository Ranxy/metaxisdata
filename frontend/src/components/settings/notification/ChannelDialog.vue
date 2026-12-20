<template>
    <Dialog
      :open="open"
      @update:open="(value: boolean) => emit('update:open', value)"
    >
      <FormDialog
        :title="
          editing
            ? t('notificationSettings.editChannel')
            : t('notificationSettings.newChannel')
        "
        :description="t('notificationSettings.dialogDescription')"
        content-class="max-w-xl"
      >
        <div class="space-y-4">
          <FormField
            v-model="form.displayName"
            :label="t('notificationSettings.name')"
            :placeholder="t('notificationSettings.namePlaceholder')"
            required
          />

          <div class="space-y-2.5">
            <Label
              v-if="!editing"
              for="channel-kind"
            >{{ t("notificationSettings.kind") }}</Label>
            <Label v-else>{{ t("notificationSettings.kind") }}</Label>
            <Select
              v-if="!editing"
              :model-value="String(form.kind)"
              @update:model-value="onKindChange"
            >
              <SelectTrigger
                id="channel-kind"
                :aria-label="t('notificationSettings.kind')"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="option in kindOptions"
                  :key="option.value"
                  :value="String(option.value)"
                >
                  {{ option.label }}
                </SelectItem>
              </SelectContent>
            </Select>
            <p
              v-else
              class="text-sm"
            >
              {{ channelKindLabel(form.kind, t) }}
            </p>
          </div>

          <template v-if="isEmailKind">
            <FormField
              v-model="form.addresses"
              :label="t('notificationSettings.recipients')"
              :placeholder="t('notificationSettings.recipientsPlaceholder')"
              :hint="t('notificationSettings.recipientsHint')"
            />
            <label class="flex items-start gap-2 text-sm">
              <Checkbox
                :checked="form.includeAudience"
                class="mt-0.5"
                @update:checked="onIncludeAudienceChange"
              />
              <span class="leading-5">{{ t("notificationSettings.includeAudience") }}</span>
            </label>
            <p class="text-xs text-muted-foreground">
              {{ t("notificationSettings.emailSmtpHint") }}
            </p>
          </template>
          <template v-else>
            <FormField
              v-model="form.endpoint"
              :label="t('notificationSettings.endpoint')"
              placeholder="https://..."
              :hint="endpointHint"
              :required="!editing"
            />
            <template v-if="supportsSigning">
              <label class="flex items-center gap-2 text-sm">
                <Checkbox
                  :checked="form.sign"
                  @update:checked="onSignChange"
                />
                <span>{{ signingLabel }}</span>
              </label>
              <FormField
                v-if="form.sign"
                v-model="form.signingSecret"
                type="password"
                :label="t('notificationSettings.signingSecret')"
                :hint="signingSecretHint"
              />
            </template>
          </template>

          <div class="grid gap-4 sm:grid-cols-2">
            <div class="space-y-2.5">
              <Label for="channel-min-severity">{{ t("notificationSettings.minSeverity") }}</Label>
              <Select
                :model-value="String(form.minSeverity)"
                @update:model-value="onMinSeverityChange"
              >
                <SelectTrigger
                  id="channel-min-severity"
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
            <div class="space-y-2.5">
              <Label for="channel-language">{{ t("notificationSettings.language") }}</Label>
              <Select
                :model-value="form.language"
                @update:model-value="onLanguageChange"
              >
                <SelectTrigger
                  id="channel-language"
                  :aria-label="t('notificationSettings.language')"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="zh-CN">简体中文</SelectItem>
                  <SelectItem value="en-US">English</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <div class="space-y-2.5">
            <p class="text-sm font-medium leading-none">{{ t("notificationSettings.eventTypes") }}</p>
            <div class="space-y-2">
              <label
                v-for="option in eventTypeOptions"
                :key="option.value"
                class="flex items-center gap-2 text-sm"
              >
                <Checkbox
                  :checked="form.eventTypes.includes(option.value)"
                  @update:checked="(value: boolean | 'indeterminate') => toggleEventType(option.value, value === true)"
                />
                <span>{{ option.label }}</span>
              </label>
              <p class="text-xs text-muted-foreground">
                {{ t("notificationSettings.eventTypesHint") }}
              </p>
            </div>
          </div>

          <label class="flex items-center gap-2 text-sm">
            <Checkbox
              :checked="form.enabled"
              @update:checked="onEnabledChange"
            />
            <span>{{ t("notificationSettings.enabled") }}</span>
          </label>

          <div class="space-y-3">
            <label class="flex items-start gap-2 text-sm">
              <Checkbox
                :checked="form.bypassQuietHours"
                @update:checked="onBypassQuietHoursChange"
              />
              <span>
                {{ t("notificationSettings.bypassQuietHours") }}
                <span class="block text-xs text-muted-foreground">
                  {{ t("notificationSettings.bypassQuietHoursHint") }}
                </span>
              </span>
            </label>
            <label class="flex items-start gap-2 text-sm">
              <Checkbox
                :checked="form.routedOnly"
                @update:checked="onRoutedOnlyChange"
              />
              <span>
                {{ t("notificationSettings.routedOnly") }}
                <span class="block text-xs text-muted-foreground">
                  {{ t("notificationSettings.routedOnlyHint") }}
                </span>
              </span>
            </label>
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
            @click="saveChannel"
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
import {
  type NotificationChannel,
  NotificationChannelConfigSchema,
  NotificationChannelKind,
  NotificationChannelSchema,
  type NotificationChannelSecret,
  NotificationChannelSecretSchema,
  NotificationSeverity,
  NotificationType,
} from "@/types/proto-es/v1/notification_service_pb";
import {
  channelKindLabel,
  channelKindOptions,
  eventTypeOptions as notificationEventTypeOptions,
} from "@/utils/notificationLabels";

/**
 * The create/edit dialog for one outbound channel. It owns the draft, so a
 * cancelled edit leaves no half-filled form behind; the page owns the request,
 * the update mask and the reload.
 */
const props = defineProps<{
  open: boolean;
  /** The channel being edited, or null while creating one. */
  editing: NotificationChannel | null;
  saving: boolean;
}>();

const emit = defineEmits<{
  "update:open": [value: boolean];
  submit: [channel: NotificationChannel, secret?: NotificationChannelSecret];
}>();

const { t, locale } = useI18n();

interface ChannelForm {
  displayName: string;
  kind: NotificationChannelKind;
  endpoint: string;
  signingSecret: string;
  sign: boolean;
  addresses: string;
  includeAudience: boolean;
  bypassQuietHours: boolean;
  routedOnly: boolean;
  enabled: boolean;
  eventTypes: NotificationType[];
  minSeverity: NotificationSeverity;
  language: string;
}

const form = reactive<ChannelForm>({
  displayName: "",
  kind: NotificationChannelKind.WEBHOOK,
  endpoint: "",
  signingSecret: "",
  sign: false,
  addresses: "",
  includeAudience: false,
  bypassQuietHours: false,
  routedOnly: false,
  enabled: true,
  eventTypes: [],
  minSeverity: NotificationSeverity.UNSPECIFIED,
  language: locale.value === "zh-CN" ? "zh-CN" : "en-US",
});

const isEmailKind = computed(() => form.kind === NotificationChannelKind.EMAIL);

const supportsSigning = computed(
  () =>
    form.kind === NotificationChannelKind.WEBHOOK ||
    form.kind === NotificationChannelKind.DINGTALK ||
    form.kind === NotificationChannelKind.FEISHU
);

const kindOptions = computed(() => channelKindOptions(t));

const endpointHint = computed(() => {
  if (props.editing) {
    return t("notificationSettings.endpointKeepHint");
  }
  if (form.kind === NotificationChannelKind.WECOM) {
    return t("notificationSettings.wecomEndpointHint");
  }
  return t("notificationSettings.endpointHint");
});

const signingLabel = computed(() =>
  form.kind === NotificationChannelKind.WEBHOOK
    ? t("notificationSettings.signBody")
    : t("notificationSettings.signRequest")
);

const signingSecretHint = computed(() => {
  if (props.editing) {
    return t("notificationSettings.secretKeepHint");
  }
  if (form.kind === NotificationChannelKind.WEBHOOK) {
    return t("notificationSettings.signingSecretHint");
  }
  return t("notificationSettings.robotSigningSecretHint");
});

const eventTypeOptions = computed(() => notificationEventTypeOptions(t));

function resetKindFields() {
  form.endpoint = "";
  form.signingSecret = "";
  form.sign = false;
  form.addresses = "";
  form.includeAudience = false;
}

function resetForm() {
  form.displayName = "";
  form.kind = NotificationChannelKind.WEBHOOK;
  resetKindFields();
  form.bypassQuietHours = false;
  form.routedOnly = false;
  form.enabled = true;
  form.eventTypes = [];
  form.minSeverity = NotificationSeverity.UNSPECIFIED;
  form.language = locale.value === "zh-CN" ? "zh-CN" : "en-US";
}

function populateForm(channel: NotificationChannel) {
  form.displayName = channel.displayName;
  form.kind = channel.kind;
  resetKindFields();
  const config = channel.config?.config;
  if (
    config?.case === "webhook" ||
    config?.case === "dingtalk" ||
    config?.case === "feishu"
  ) {
    form.sign = Boolean(config.value.sign);
  }
  if (config?.case === "email") {
    form.addresses = config.value.addresses.join(", ");
    form.includeAudience = config.value.includeAudience;
  }
  form.bypassQuietHours = channel.bypassQuietHours;
  form.routedOnly = channel.routedOnly;
  form.enabled = channel.enabled;
  form.eventTypes = [...channel.eventTypes];
  form.minSeverity = channel.minSeverity;
  form.language = channel.language || "en-US";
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
      resetForm();
    }
  }
);

function onKindChange(value: unknown) {
  form.kind = Number(value) as NotificationChannelKind;
  resetKindFields();
}

function onSignChange(value: boolean | "indeterminate") {
  form.sign = value === true;
}

function onIncludeAudienceChange(value: boolean | "indeterminate") {
  form.includeAudience = value === true;
}

function onMinSeverityChange(value: unknown) {
  form.minSeverity = Number(value) as NotificationSeverity;
}

function onLanguageChange(value: unknown) {
  form.language = String(value);
}

function onEnabledChange(value: boolean | "indeterminate") {
  form.enabled = value === true;
}

function onBypassQuietHoursChange(value: boolean | "indeterminate") {
  form.bypassQuietHours = value === true;
}

function onRoutedOnlyChange(value: boolean | "indeterminate") {
  form.routedOnly = value === true;
}

function toggleEventType(value: NotificationType, checked: boolean) {
  if (checked) {
    if (!form.eventTypes.includes(value)) {
      form.eventTypes.push(value);
    }
    return;
  }
  form.eventTypes = form.eventTypes.filter((item) => item !== value);
}

/** Recipients as typed: commas, semicolons, spaces or newlines separate addresses. */
function parseRecipients(): string[] {
  return form.addresses
    .split(/[\s,;]+/)
    .map((address) => address.trim())
    .filter((address) => address !== "");
}

function buildConfig() {
  switch (form.kind) {
    case NotificationChannelKind.DINGTALK:
      return create(NotificationChannelConfigSchema, {
        config: { case: "dingtalk", value: { sign: form.sign } },
      });
    case NotificationChannelKind.WECOM:
      return create(NotificationChannelConfigSchema, {
        config: { case: "wecom", value: {} },
      });
    case NotificationChannelKind.FEISHU:
      return create(NotificationChannelConfigSchema, {
        config: { case: "feishu", value: { sign: form.sign } },
      });
    case NotificationChannelKind.EMAIL:
      return create(NotificationChannelConfigSchema, {
        config: {
          case: "email",
          value: {
            addresses: parseRecipients(),
            includeAudience: form.includeAudience,
          },
        },
      });
    default:
      return create(NotificationChannelConfigSchema, {
        config: { case: "webhook", value: { sign: form.sign } },
      });
  }
}

function buildChannel(): NotificationChannel {
  return create(NotificationChannelSchema, {
    name: props.editing?.name ?? "",
    displayName: form.displayName.trim(),
    kind: form.kind,
    enabled: form.enabled,
    eventTypes: form.eventTypes,
    minSeverity: form.minSeverity,
    language: form.language,
    config: buildConfig(),
    bypassQuietHours: form.bypassQuietHours,
    routedOnly: form.routedOnly,
  });
}

function buildSecret() {
  if (isEmailKind.value) {
    return undefined;
  }
  const endpoint = form.endpoint.trim();
  const signingSecret = supportsSigning.value ? form.signingSecret : "";
  if (!endpoint && !signingSecret) {
    return undefined;
  }
  return create(NotificationChannelSecretSchema, {
    endpoint,
    signingSecret,
  });
}

function saveChannel() {
  if (form.displayName.trim() === "") {
    notify.error(t("notificationSettings.nameRequired"));
    return;
  }
  if (isEmailKind.value) {
    if (parseRecipients().length === 0 && !form.includeAudience) {
      notify.error(t("notificationSettings.recipientsRequired"));
      return;
    }
  } else if (!props.editing && form.endpoint.trim() === "") {
    notify.error(t("notificationSettings.endpointRequired"));
    return;
  }
  if (
    supportsSigning.value &&
    form.sign &&
    !form.signingSecret &&
    !props.editing?.secretSet
  ) {
    notify.error(t("notificationSettings.signingSecretRequired"));
    return;
  }
  emit("submit", buildChannel(), buildSecret());
}
</script>
