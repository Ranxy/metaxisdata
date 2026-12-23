<template>
  <Dialog
    :open="modelValue"
    @update:open="(open: boolean) => emit('update:modelValue', open)"
  >
    <DialogContent class="sm:max-w-lg">
      <DialogHeader>
        <DialogTitle>{{ t("linkedAccounts.linkCodeTitle", { provider: providerLabel }) }}</DialogTitle>
        <DialogDescription>{{ t("linkedAccounts.linkCodeDescription", { provider: providerLabel }) }}</DialogDescription>
      </DialogHeader>

      <div class="space-y-4">
        <div
          v-if="!linkCode"
          class="flex justify-end"
        >
          <Button
            :disabled="generating"
            @click="generate"
          >
            {{ generating ? t("common.loading") : t("linkedAccounts.generateCode") }}
          </Button>
        </div>
        <template v-else>
          <div class="space-y-1">
            <Label>{{ t("linkedAccounts.sendCommand") }}</Label>
            <div class="flex items-center gap-2 rounded-md border bg-muted/40 px-3 py-2">
              <code class="min-w-0 flex-1 truncate font-mono text-sm">{{ linkCode.linkCommand }}</code>
              <Button
                variant="ghost"
                size="sm"
                @click="copy"
              >
                <Copy class="mr-1 h-3.5 w-3.5" />
                {{ copied ? t("common.copied") : t("common.copy") }}
              </Button>
            </div>
            <p class="text-xs text-muted-foreground">
              {{ t("linkedAccounts.codeExpires", { time: formatDateTime(linkCode.expiresAt, locale) }) }}
            </p>
          </div>
          <Alert v-if="notice">
            <AlertTriangle class="h-4 w-4" />
            <AlertDescription>{{ notice }}</AlertDescription>
          </Alert>
          <Alert
            v-if="error"
            variant="destructive"
          >
            <AlertTriangle class="h-4 w-4" />
            <AlertDescription>{{ error }}</AlertDescription>
          </Alert>
          <div class="flex flex-wrap justify-end gap-2">
            <Button
              v-if="expired"
              variant="outline"
              :disabled="generating"
              @click="generate"
            >
              {{ t("linkedAccounts.generateCode") }}
            </Button>
            <Button
              v-else
              variant="outline"
              :disabled="checking"
              @click="check"
            >
              {{ checking ? t("common.loading") : t("linkedAccounts.checkStatus") }}
            </Button>
            <Button @click="emit('update:modelValue', false)">
              {{ t("common.close") }}
            </Button>
          </div>
        </template>
        <Alert
          v-if="!linkCode && error"
          variant="destructive"
        >
          <AlertTriangle class="h-4 w-4" />
          <AlertDescription>{{ error }}</AlertDescription>
        </Alert>
      </div>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { AlertTriangle, Copy } from "lucide-vue-next";
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import {
  createLinkCode,
  type ExternalAccount,
  ExternalAccountStatus,
  type ExternalProvider,
  listExternalAccounts,
} from "@/api/external-account";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { formatDateTime } from "@/utils/datetime";
import { externalProviderLabelKey } from "@/utils/externalAccount";

const props = defineProps<{
  modelValue: boolean;
  /** The signed-in user's resource name; the server only issues self codes. */
  user: string;
  provider: ExternalProvider;
}>();

const emit = defineEmits<{
  "update:modelValue": [value: boolean];
  linked: [account: ExternalAccount];
}>();

const { t, locale } = useI18n();
const { formatError } = useErrorMessage();

const providerLabel = computed(() =>
  t(externalProviderLabelKey(props.provider))
);
const linkCode = ref<Awaited<ReturnType<typeof createLinkCode>>>();
const generating = ref(false);
const checking = ref(false);
const copied = ref(false);
const expired = ref(false);
const notice = ref("");
const error = ref("");
let copiedTimer: number | undefined;

watch(
  () => props.modelValue,
  (open) => {
    if (!open) {
      return;
    }
    linkCode.value = undefined;
    generating.value = false;
    checking.value = false;
    copied.value = false;
    expired.value = false;
    notice.value = "";
    error.value = "";
  }
);

onBeforeUnmount(() => {
  window.clearTimeout(copiedTimer);
});

function codeIsExpired(): boolean {
  const expiresAt = linkCode.value?.expiresAt;
  if (!expiresAt) {
    return false;
  }
  return timestampDate(expiresAt).getTime() <= Date.now();
}

async function generate() {
  if (generating.value) {
    return;
  }
  generating.value = true;
  error.value = "";
  notice.value = "";
  expired.value = false;
  copied.value = false;
  try {
    linkCode.value = await createLinkCode(props.user, props.provider);
  } catch (err) {
    linkCode.value = undefined;
    error.value = formatError(err, "linkedAccounts.linkCodeError");
  } finally {
    generating.value = false;
  }
}

async function check() {
  if (checking.value || !linkCode.value) {
    return;
  }
  checking.value = true;
  error.value = "";
  notice.value = "";
  if (codeIsExpired()) {
    expired.value = true;
    notice.value = t("linkedAccounts.codeExpired");
    checking.value = false;
    return;
  }
  try {
    const { externalAccounts } = await listExternalAccounts(props.user);
    // A link code only turns on Agent recognition, so an account that is
    // recognized but cannot sign in still counts as linked.
    const linked = externalAccounts.find(
      (account) =>
        account.provider === props.provider &&
        account.status === ExternalAccountStatus.ACTIVE &&
        account.recognitionEnabled
    );
    if (linked) {
      emit("update:modelValue", false);
      emit("linked", linked);
    } else {
      notice.value = t("linkedAccounts.linkNotYet");
    }
  } catch (err) {
    error.value = formatError(err, "linkedAccounts.checkError");
  } finally {
    checking.value = false;
  }
}

async function copy() {
  if (!linkCode.value) {
    return;
  }
  try {
    await navigator.clipboard.writeText(linkCode.value.linkCommand);
    copied.value = true;
    window.clearTimeout(copiedTimer);
    copiedTimer = window.setTimeout(() => {
      copied.value = false;
    }, 2000);
  } catch {
    error.value = t("linkedAccounts.copyError");
  }
}
</script>
