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
          @click="emit('confirm')"
        >
          {{ t("linkedAccounts.delete") }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
import { AlertTriangle } from "lucide-vue-next";
import { computed } from "vue";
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
import {
  type ExternalAccount,
  ExternalProvider,
} from "@/types/proto-es/v1/external_account_service_pb";
import { externalProviderLabelKey } from "@/utils/externalAccount";

const props = withDefaults(
  defineProps<{
    modelValue: boolean;
    mode: "self" | "admin";
    account?: ExternalAccount;
    /** Configured IdP titles keyed by `idps/{idp}`, for generic IdP labels. */
    idpTitles?: Record<string, string>;
    loading?: boolean;
    error?: string;
  }>(),
  { account: undefined, idpTitles: () => ({}), loading: false, error: "" }
);

const emit = defineEmits<{
  "update:modelValue": [value: boolean];
  confirm: [];
}>();

const { t } = useI18n();

const providerLabel = computed(() => {
  const account = props.account;
  if (!account) {
    return t("externalAccount.provider.unknown");
  }
  if (account.provider === ExternalProvider.IDP) {
    const title = props.idpTitles[account.idp];
    if (title) {
      return title;
    }
  }
  return t(externalProviderLabelKey(account.provider));
});
const accountName = computed(
  () => props.account?.displayName || t("linkedAccounts.unnamedAccount")
);
const title = computed(() =>
  props.mode === "admin"
    ? t("linkedAccounts.adminDeleteTitle", { provider: providerLabel.value })
    : t("linkedAccounts.deleteTitle", { provider: providerLabel.value })
);
const description = computed(() =>
  props.mode === "admin"
    ? t("linkedAccounts.adminDeleteDescription", {
        provider: providerLabel.value,
      })
    : t("linkedAccounts.deleteDescription", { provider: providerLabel.value })
);
</script>
