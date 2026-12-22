<template>
  <div class="space-y-4">
    <div
      v-if="mode === 'admin'"
      class="flex flex-wrap items-start justify-between gap-2"
    >
      <div>
        <h3 class="text-sm font-medium">{{ t("linkedImAccounts.adminSectionTitle") }}</h3>
        <p class="text-xs text-muted-foreground">
          {{ t("linkedImAccounts.adminSectionHint") }}
        </p>
      </div>
      <Button
        variant="ghost"
        size="sm"
        :disabled="loading"
        @click="load"
      >
        <RefreshCcw
          class="mr-2 h-3.5 w-3.5"
          :class="{ 'animate-spin': loading }"
        />
        {{ t("common.refresh") }}
      </Button>
    </div>

    <PageState
      :loading="loading"
      :error="error"
    >
      <template #error>
        <Button
          variant="outline"
          size="sm"
          @click="load"
        >
          {{ t("common.refresh") }}
        </Button>
      </template>

      <EmptyState
        v-if="imAccounts.length === 0"
        :icon="AtSign"
        :title="mode === 'admin' ? t('linkedImAccounts.adminEmpty') : t('linkedImAccounts.emptyTitle')"
        :description="emptyDescription"
        :compact="mode === 'admin'"
      >
        <template v-if="mode === 'self' && availableProviders.length > 0">
          <Button
            v-for="provider in availableProviders"
            :key="provider"
            variant="outline"
            size="sm"
            @click="openLink(provider)"
          >
            <Link2 class="mr-2 h-4 w-4" />
            {{ t("linkedImAccounts.linkAccount", { provider: t(imProviderLabelKey(provider)) }) }}
          </Button>
        </template>
      </EmptyState>

      <div
        v-else
        class="space-y-4"
      >
        <div
          v-if="mode === 'self' && availableProviders.length > 0"
          class="flex flex-wrap items-center gap-2"
        >
          <Button
            v-for="provider in availableProviders"
            :key="provider"
            variant="outline"
            size="sm"
            @click="openLink(provider)"
          >
            <Link2 class="mr-2 h-4 w-4" />
            {{ t("linkedImAccounts.linkAccount", { provider: t(imProviderLabelKey(provider)) }) }}
          </Button>
        </div>
        <p
          v-if="mode === 'self' && availableProviders.length === 0"
          class="text-xs text-muted-foreground"
        >
          {{ t("linkedImAccounts.noProvidersHint") }}
        </p>
        <LinkedImAccountList
          :accounts="imAccounts"
          @unlink="openUnlink"
        />
      </div>
    </PageState>

    <LinkedImAccountLinkDialog
      v-model="linkOpen"
      :user="user"
      :provider="linkProvider"
      @linked="onLinked"
    />
    <UnlinkImAccountDialog
      v-model="unlinkOpen"
      :mode="mode"
      :account="unlinkTarget"
      :loading="unlinking"
      :error="unlinkError"
      @confirm="confirmUnlink"
    />
  </div>
</template>

<script setup lang="ts">
import { AtSign, Link2, RefreshCcw } from "lucide-vue-next";
import { computed, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { listImAccounts, unlinkImAccount } from "@/api/im-account";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import LinkedImAccountLinkDialog from "@/components/im-account/LinkedImAccountLinkDialog.vue";
import LinkedImAccountList from "@/components/im-account/LinkedImAccountList.vue";
import UnlinkImAccountDialog from "@/components/im-account/UnlinkImAccountDialog.vue";
import { Button } from "@/components/ui/button";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { notify } from "@/lib/notify";
import {
  type ImAccount,
  ImProvider,
} from "@/types/proto-es/v1/im_account_service_pb";
import { imProviderLabelKey } from "@/utils/imAccount";

const props = defineProps<{
  /** Format: users/{user}. The target user's accounts are listed. */
  user: string;
  mode: "self" | "admin";
}>();

const { t } = useI18n();
const { formatError } = useErrorMessage();

const loading = ref(false);
const error = ref("");
const imAccounts = ref<ImAccount[]>([]);
const availableProviders = ref<ImProvider[]>([]);
const linkProvider = ref<ImProvider>(ImProvider.UNSPECIFIED);
const linkOpen = ref(false);
const unlinkTarget = ref<ImAccount>();
const unlinkOpen = ref(false);
const unlinking = ref(false);
const unlinkError = ref("");
let loadTicket = 0;

const emptyDescription = computed(() => {
  if (props.mode === "admin") {
    return "";
  }
  return availableProviders.value.length > 0
    ? t("linkedImAccounts.emptyDescription")
    : t("linkedImAccounts.noProvidersHint");
});

watch(
  () => props.user,
  (user) => {
    if (!user) {
      imAccounts.value = [];
      availableProviders.value = [];
      loading.value = false;
      error.value = "";
      return;
    }
    void load();
  },
  { immediate: true }
);

async function load() {
  const user = props.user;
  if (!user) {
    return;
  }
  const ticket = ++loadTicket;
  loading.value = true;
  error.value = "";
  try {
    const result = await listImAccounts(user);
    if (ticket !== loadTicket) {
      return;
    }
    imAccounts.value = result.imAccounts;
    availableProviders.value = result.availableProviders;
  } catch (err) {
    if (ticket !== loadTicket) {
      return;
    }
    error.value = formatError(err, "linkedImAccounts.fetchError");
  } finally {
    if (ticket === loadTicket) {
      loading.value = false;
    }
  }
}

function openLink(provider: ImProvider) {
  linkProvider.value = provider;
  linkOpen.value = true;
}

function onLinked(account: ImAccount) {
  notify.success(
    t("linkedImAccounts.linkedSuccess", {
      provider: t(imProviderLabelKey(account.provider)),
      name: account.displayName || t("linkedImAccounts.unnamedAccount"),
    })
  );
  void load();
}

function openUnlink(account: ImAccount) {
  unlinkTarget.value = account;
  unlinkError.value = "";
  unlinkOpen.value = true;
}

async function confirmUnlink(reason: string) {
  const target = unlinkTarget.value;
  if (!target || unlinking.value) {
    return;
  }
  unlinking.value = true;
  unlinkError.value = "";
  try {
    await unlinkImAccount(target.name, reason);
    unlinkOpen.value = false;
    if (props.mode === "admin") {
      notify.success(t("linkedImAccounts.adminUnlinkSuccess"));
    } else {
      notify.success(
        t("linkedImAccounts.unlinkSuccess", {
          provider: t(imProviderLabelKey(target.provider)),
        })
      );
    }
    await load();
  } catch (err) {
    unlinkError.value = formatError(err, "linkedImAccounts.unlinkError");
  } finally {
    unlinking.value = false;
  }
}

defineExpose({ refresh: load, isLoading: loading });
</script>
