<template>
  <div class="space-y-3">
    <div
      v-for="account in accounts"
      :key="account.name"
      class="space-y-2 rounded-lg border p-4"
    >
      <div class="flex flex-wrap items-start justify-between gap-2">
        <div class="min-w-0 flex-1 space-y-1">
          <div class="flex flex-wrap items-center gap-2">
            <Badge variant="secondary">
              {{ t(imProviderLabelKey(account.provider)) }}
            </Badge>
            <p class="break-words font-medium">
              {{ account.displayName || t("linkedImAccounts.unnamedAccount") }}
            </p>
            <Badge :variant="imAccountStatusVariant(account.status)">
              {{ t(imAccountStatusLabelKey(account.status)) }}
            </Badge>
          </div>
          <p class="text-xs text-muted-foreground">
            {{ t("linkedImAccounts.linkMethod") }}:
            {{ t(imAccountLinkMethodLabelKey(account.linkMethod)) }}
            · {{ t("linkedImAccounts.linkedAt") }}:
            {{ formatDateTime(account.linkedAt, locale) }}
          </p>
          <p
            v-if="recognizedLabels(account).length > 0"
            class="break-words text-xs text-muted-foreground"
          >
            {{ t("linkedImAccounts.recognizedBy") }}:
            {{ recognizedLabels(account).join(" · ") }}
          </p>
        </div>
        <Button
          v-if="canUnlink && account.status === ImAccountStatus.ACTIVE"
          variant="outline"
          size="sm"
          @click="emit('unlink', account)"
        >
          {{ t("linkedImAccounts.unlink") }}
        </Button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from "vue-i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  type ImAccount,
  ImAccountStatus,
} from "@/types/proto-es/v1/im_account_service_pb";
import { formatDateTime } from "@/utils/datetime";
import {
  imAccountLinkMethodLabelKey,
  imAccountRecognizedLabel,
  imAccountStatusLabelKey,
  imAccountStatusVariant,
  imProviderLabelKey,
} from "@/utils/imAccount";

withDefaults(
  defineProps<{
    accounts: ImAccount[];
    canUnlink?: boolean;
  }>(),
  { canUnlink: true }
);

const emit = defineEmits<{
  unlink: [account: ImAccount];
}>();

const { t, locale } = useI18n();

function recognizedLabels(account: ImAccount): string[] {
  return account.recognizedChannels
    .map(imAccountRecognizedLabel)
    .filter((label) => label !== "");
}
</script>
