<template>
  <Dialog
    :open="modelValue"
    @update:open="(open: boolean) => emit('update:modelValue', open)"
  >
    <DialogContent class="sm:max-w-md">
      <DialogHeader>
        <DialogTitle>{{ title }}</DialogTitle>
        <DialogDescription>{{ description }}</DialogDescription>
      </DialogHeader>

      <div class="space-y-3">
        <p
          v-if="accountName"
          class="text-sm text-muted-foreground"
        >
          <strong>{{ accountName }}</strong>
        </p>
        <div
          v-if="mode === 'admin'"
          class="space-y-1"
        >
          <Label :for="reasonId">{{ t("linkedImAccounts.unlinkReasonLabel") }}</Label>
          <textarea
            :id="reasonId"
            v-model="reason"
            rows="3"
            maxlength="512"
            class="w-full resize-none rounded-md border border-input bg-background px-3 py-2 text-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            :placeholder="t('linkedImAccounts.unlinkReasonPlaceholder')"
            :disabled="loading"
          />
          <p
            v-if="validationError"
            class="text-xs text-destructive"
          >
            {{ validationError }}
          </p>
        </div>
        <Alert
          v-if="error"
          variant="destructive"
        >
          <AlertTriangle class="h-4 w-4" />
          <AlertDescription>{{ error }}</AlertDescription>
        </Alert>
      </div>

      <DialogFooter>
        <Button
          variant="outline"
          :disabled="loading"
          @click="emit('update:modelValue', false)"
        >
          {{ t("common.cancel") }}
        </Button>
        <Button
          variant="destructive"
          :disabled="loading"
          @click="confirm"
        >
          {{ t("linkedImAccounts.unlink") }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
import { AlertTriangle } from "lucide-vue-next";
import { computed, ref, useId, watch } from "vue";
import { useI18n } from "vue-i18n";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import {
  type ImAccount,
  ImProvider,
} from "@/types/proto-es/v1/im_account_service_pb";
import { imProviderLabelKey } from "@/utils/imAccount";

const props = withDefaults(
  defineProps<{
    modelValue: boolean;
    mode: "self" | "admin";
    account?: ImAccount;
    loading?: boolean;
    error?: string;
  }>(),
  { account: undefined, loading: false, error: "" }
);

const emit = defineEmits<{
  "update:modelValue": [value: boolean];
  confirm: [reason: string];
}>();

const { t } = useI18n();
const reasonId = useId();
const reason = ref("");
const validationError = ref("");

const providerLabel = computed(() =>
  t(imProviderLabelKey(props.account?.provider ?? ImProvider.UNSPECIFIED))
);
const accountName = computed(
  () => props.account?.displayName || t("linkedImAccounts.unnamedAccount")
);
const title = computed(() =>
  props.mode === "admin"
    ? t("linkedImAccounts.adminUnlinkTitle", { provider: providerLabel.value })
    : t("linkedImAccounts.unlinkTitle", { provider: providerLabel.value })
);
const description = computed(() =>
  props.mode === "admin"
    ? t("linkedImAccounts.adminUnlinkDescription", {
        provider: providerLabel.value,
      })
    : t("linkedImAccounts.unlinkConfirm", { provider: providerLabel.value })
);

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      reason.value = "";
      validationError.value = "";
    }
  }
);

function confirm() {
  if (props.mode === "admin" && reason.value.trim() === "") {
    validationError.value = t("linkedImAccounts.unlinkReasonRequired");
    return;
  }
  validationError.value = "";
  emit("confirm", reason.value.trim());
}
</script>
