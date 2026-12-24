<template>
  <div class="space-y-3">
    <div
      v-for="account in accounts"
      :key="account.name"
      class="space-y-3 rounded-lg border p-4"
    >
      <div class="flex flex-wrap items-start justify-between gap-2">
        <div class="min-w-0 flex-1 space-y-1">
          <div class="flex flex-wrap items-center gap-2">
            <Badge variant="secondary">
              {{ providerLabel(account) }}
            </Badge>
            <p class="break-words font-medium">
              {{ account.displayName || t("linkedAccounts.unnamedAccount") }}
            </p>
            <Badge :variant="externalAccountStatusVariant(account.status)">
              {{ t(externalAccountStatusLabelKey(account.status)) }}
            </Badge>
          </div>
          <p
            v-if="account.linkedAt"
            class="text-xs text-muted-foreground"
          >
            {{ t("linkedAccounts.linkedAt") }}:
            {{ formatDateTime(account.linkedAt, locale) }}
          </p>
        </div>
        <Button
          v-if="canManage && account.status === ExternalAccountStatus.ACTIVE"
          variant="outline"
          size="sm"
          class="text-destructive"
          @click="emit('delete', account)"
        >
          {{ t("linkedAccounts.delete") }}
        </Button>
      </div>

      <div class="grid gap-3 sm:grid-cols-2">
        <div class="flex items-start justify-between gap-3 rounded-md border p-3">
          <div class="min-w-0 space-y-0.5">
            <p class="text-sm font-medium">
              {{ t("linkedAccounts.loginCapability") }}
            </p>
            <p class="text-xs text-muted-foreground">
              {{ t("linkedAccounts.loginCapabilityHint") }}
            </p>
            <p
              v-if="account.loginEnabled && account.loginSource !== ExternalLoginSource.UNSPECIFIED"
              class="text-xs text-muted-foreground"
            >
              {{ t(externalLoginSourceLabelKey(account.loginSource)) }}
              <template v-if="account.loginLinkedAt">
                · {{ formatDateTime(account.loginLinkedAt, locale) }}
              </template>
            </p>
          </div>
          <Switch
            :checked="account.loginEnabled"
            :disabled="
              !canManage ||
              account.status !== ExternalAccountStatus.ACTIVE ||
              busyAccount === account.name
            "
            :aria-label="
              t('linkedAccounts.loginSwitchAria', {
                name: account.displayName || t('linkedAccounts.unnamedAccount'),
              })
            "
            @update:checked="emit('update-login', account, $event === true)"
          />
        </div>

        <div class="flex items-start justify-between gap-3 rounded-md border p-3">
          <div class="min-w-0 space-y-0.5">
            <p class="text-sm font-medium">
              {{ t("linkedAccounts.recognitionCapability") }}
            </p>
            <p
              v-if="account.provider === ExternalProvider.FEISHU"
              class="text-xs text-muted-foreground"
            >
              {{ t("linkedAccounts.recognitionCapabilityHint") }}
            </p>
            <p
              v-else
              class="text-xs text-muted-foreground"
            >
              {{ t("linkedAccounts.recognitionOnlyFeishu") }}
            </p>
            <p
              v-if="account.recognitionEnabled && account.recognitionSource !== ExternalRecognitionSource.UNSPECIFIED"
              class="text-xs text-muted-foreground"
            >
              {{ t(externalRecognitionSourceLabelKey(account.recognitionSource)) }}
              <template v-if="account.recognitionLinkedAt">
                · {{ formatDateTime(account.recognitionLinkedAt, locale) }}
              </template>
            </p>
          </div>
          <Switch
            v-if="account.provider === ExternalProvider.FEISHU"
            :checked="account.recognitionEnabled"
            :disabled="
              !canManage ||
              account.status !== ExternalAccountStatus.ACTIVE ||
              busyAccount === account.name
            "
            :aria-label="
              t('linkedAccounts.recognitionSwitchAria', {
                name: account.displayName || t('linkedAccounts.unnamedAccount'),
              })
            "
            @update:checked="emit('update-recognition', account, $event === true)"
          />
        </div>
      </div>

      <p
        v-if="recognizedLabels(account).length > 0"
        class="break-words text-xs text-muted-foreground"
      >
        {{ t("linkedAccounts.recognizedBy") }}:
        {{ recognizedLabels(account).join(" · ") }}
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from "vue-i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import {
  type ExternalAccount,
  ExternalAccountStatus,
  ExternalLoginSource,
  ExternalProvider,
  ExternalRecognitionSource,
} from "@/types/proto-es/v1/external_account_service_pb";
import { formatDateTime } from "@/utils/datetime";
import {
  externalAccountRecognizedLabel,
  externalAccountStatusLabelKey,
  externalAccountStatusVariant,
  externalLoginSourceLabelKey,
  externalProviderLabelKey,
  externalRecognitionSourceLabelKey,
} from "@/utils/externalAccount";

const props = withDefaults(
  defineProps<{
    accounts: ExternalAccount[];
    /** Configured IdP titles keyed by `idps/{idp}`, for generic IdP labels. */
    idpTitles?: Record<string, string>;
    /** The account whose capability is being written right now. */
    busyAccount?: string;
    canManage?: boolean;
  }>(),
  { idpTitles: () => ({}), busyAccount: "", canManage: true }
);

const emit = defineEmits<{
  "update-login": [account: ExternalAccount, enabled: boolean];
  "update-recognition": [account: ExternalAccount, enabled: boolean];
  delete: [account: ExternalAccount];
}>();

const { t, locale } = useI18n();

function providerLabel(account: ExternalAccount): string {
  if (account.provider === ExternalProvider.IDP) {
    const title = props.idpTitles[account.idp];
    if (title) {
      return title;
    }
  }
  return t(externalProviderLabelKey(account.provider));
}

function recognizedLabels(account: ExternalAccount): string[] {
  return account.recognizedChannels
    .map(externalAccountRecognizedLabel)
    .filter((label) => label !== "");
}
</script>
