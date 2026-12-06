<template>
    <Card>
      <CardHeader class="flex flex-row flex-wrap items-start justify-between gap-3 border-b">
        <div class="space-y-1">
          <CardTitle class="text-base">
            {{ t("notificationSettings.emailDelivery") }}
          </CardTitle>
          <CardDescription>
            {{ t("notificationSettings.emailDeliveryDescription") }}
          </CardDescription>
        </div>
        <div class="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            :disabled="!canUpdate || emailLoading || emailSaving || emailTesting"
            @click="onSendTestEmail"
          >
            <Loader2
              v-if="emailTesting"
              class="mr-1.5 h-4 w-4 animate-spin"
            />
            {{ t("notificationSettings.sendTestEmail") }}
          </Button>
          <Button
            size="sm"
            :disabled="!canUpdate || emailLoading || emailSaving || emailTesting"
            @click="saveEmailSetting"
          >
            <Loader2
              v-if="emailSaving"
              class="mr-1.5 h-4 w-4 animate-spin"
            />
            {{ t("common.save") }}
          </Button>
        </div>
      </CardHeader>
      <CardContent class="pt-4">
        <p
          v-if="!canGetSettings"
          class="px-4 py-6 text-center text-sm text-muted-foreground"
        >
          {{ t("notificationSettings.emailReadOnly") }}
        </p>
        <PageState
          v-else
          :loading="emailLoading"
        >
          <div class="grid gap-4 sm:grid-cols-2">
            <FormField
              v-model="emailForm.from"
              :label="t('notificationSettings.emailFrom')"
              placeholder="notifications@example.com"
            />
            <FormField
              v-model="emailForm.fromName"
              :label="t('notificationSettings.emailFromName')"
            />
            <FormField
              v-model="emailForm.host"
              :label="t('notificationSettings.smtpHost')"
              placeholder="smtp.example.com"
            />
            <FormField
              v-model="emailForm.port"
              type="number"
              :label="t('notificationSettings.smtpPort')"
            />
            <div class="space-y-2.5">
              <Label>{{ t("notificationSettings.smtpEncryption") }}</Label>
              <Select
                :model-value="String(emailForm.encryption)"
                @update:model-value="onEncryptionChange"
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="1">
                    {{ t("notificationSettings.encryptionNone") }}
                  </SelectItem>
                  <SelectItem value="2">STARTTLS</SelectItem>
                  <SelectItem value="3">SSL/TLS</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="space-y-2.5">
              <Label>{{ t("notificationSettings.smtpAuthentication") }}</Label>
              <Select
                :model-value="String(emailForm.authentication)"
                @update:model-value="onAuthenticationChange"
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="1">
                    {{ t("notificationSettings.authenticationNone") }}
                  </SelectItem>
                  <SelectItem value="2">PLAIN</SelectItem>
                  <SelectItem value="3">LOGIN</SelectItem>
                  <SelectItem value="4">CRAM-MD5</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <FormField
              v-model="emailForm.username"
              :label="t('notificationSettings.smtpUsername')"
            />
            <FormField
              v-model="emailForm.password"
              type="password"
              :label="t('notificationSettings.smtpPassword')"
              :hint="
                emailPasswordSet
                  ? t('notificationSettings.smtpPasswordKeepHint')
                  : ''
              "
            />
          </div>
        </PageState>
      </CardContent>
    </Card>
</template>

<script setup lang="ts">
import { create } from "@bufbuild/protobuf";
import { Loader2 } from "lucide-vue-next";
import { onMounted, reactive, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  getEmailSetting,
  sendTestEmail,
  updateEmailSetting,
} from "@/api/setting";
import PageState from "@/components/common/PageState.vue";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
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
  EmailSettingSchema,
  SMTPAuthentication,
  SMTPConfigSchema,
  SMTPEncryption,
} from "@/types/proto-es/v1/setting_service_pb";

/**
 * The email delivery card: the workspace SMTP server an EMAIL channel sends
 * through. The setting is its own resource, so the card loads and saves it; the
 * page only hands it the caller's permissions.
 */
const props = defineProps<{
  canUpdate: boolean;
  canGetSettings: boolean;
}>();

const { t } = useI18n();
const { formatError } = useErrorHandler();

// ---- Workspace SMTP setting ------------------------------------------------

interface EmailForm {
  from: string;
  fromName: string;
  host: string;
  port: string;
  encryption: SMTPEncryption;
  authentication: SMTPAuthentication;
  username: string;
  password: string;
}

const emailLoading = ref(false);
const emailSaving = ref(false);
const emailTesting = ref(false);
const emailPasswordSet = ref(false);

// A sensible STARTTLS/587/PLAIN default, so an unset workspace starts from the
// settings most providers document and the select always has a valid option.
const emailForm = reactive<EmailForm>({
  from: "",
  fromName: "",
  host: "",
  port: "587",
  encryption: SMTPEncryption.SMTP_ENCRYPTION_STARTTLS,
  authentication: SMTPAuthentication.SMTP_AUTHENTICATION_PLAIN,
  username: "",
  password: "",
});

async function loadEmailSetting() {
  if (!props.canGetSettings) {
    return;
  }
  emailLoading.value = true;
  try {
    const setting = await getEmailSetting();
    const smtp = setting.smtp;
    emailForm.from = setting.from;
    emailForm.fromName = setting.fromName;
    emailForm.host = smtp?.host ?? "";
    emailForm.port = smtp?.port ? String(smtp.port) : "587";
    // UNSPECIFIED is the zero value of an unset server, so a falsy enum keeps
    // the documented STARTTLS / PLAIN default the select shows.
    emailForm.encryption =
      smtp?.encryption || SMTPEncryption.SMTP_ENCRYPTION_STARTTLS;
    emailForm.authentication =
      smtp?.authentication || SMTPAuthentication.SMTP_AUTHENTICATION_PLAIN;
    emailForm.username = smtp?.username ?? "";
    emailForm.password = "";
    emailPasswordSet.value = setting.passwordSet;
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    emailLoading.value = false;
  }
}

function buildEmailSetting() {
  return create(EmailSettingSchema, {
    from: emailForm.from.trim(),
    fromName: emailForm.fromName.trim(),
    smtp: create(SMTPConfigSchema, {
      host: emailForm.host.trim(),
      port: Number.parseInt(emailForm.port, 10) || 0,
      encryption: emailForm.encryption,
      authentication: emailForm.authentication,
      username: emailForm.username.trim(),
      password: emailForm.password,
    }),
  });
}

async function saveEmailSetting() {
  if (!props.canUpdate) {
    return;
  }
  emailSaving.value = true;
  try {
    await updateEmailSetting(buildEmailSetting());
    notify.success(t("notificationSettings.emailSaved"));
    await loadEmailSetting();
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    emailSaving.value = false;
  }
}

async function onSendTestEmail() {
  if (!props.canUpdate) {
    return;
  }
  emailTesting.value = true;
  try {
    await sendTestEmail();
    notify.success(t("notificationSettings.testEmailSent"));
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    emailTesting.value = false;
  }
}

function onEncryptionChange(value: unknown) {
  emailForm.encryption = Number(value) as SMTPEncryption;
}

function onAuthenticationChange(value: unknown) {
  emailForm.authentication = Number(value) as SMTPAuthentication;
}
onMounted(async () => {
  await loadEmailSetting();
});
</script>
