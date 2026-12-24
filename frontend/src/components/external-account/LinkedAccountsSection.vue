<template>
  <div class="space-y-4">
    <div
      v-if="mode === 'admin'"
      class="flex flex-wrap items-start justify-between gap-2"
    >
      <div>
        <h3 class="text-sm font-medium">{{ t("linkedAccounts.adminSectionTitle") }}</h3>
        <p class="text-xs text-muted-foreground">
          {{ t("linkedAccounts.adminSectionHint") }}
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
        v-if="externalAccounts.length === 0"
        :icon="AtSign"
        :title="
          mode === 'admin'
            ? t('linkedAccounts.adminEmpty')
            : t('linkedAccounts.emptyTitle')
        "
        :description="emptyDescription"
        :compact="mode === 'admin'"
      >
        <template v-if="mode === 'self'">
          <Button
            v-for="provider in providers"
            :key="provider.name"
            variant="outline"
            size="sm"
            :disabled="connecting === provider.name"
            @click="connect(provider)"
          >
            <Link2 class="mr-2 h-4 w-4" />
            {{ t("linkedAccounts.connectWith", { provider: providerLabel(provider) }) }}
          </Button>
          <Button
            v-for="provider in linkableProviders"
            :key="`code-${provider}`"
            variant="outline"
            size="sm"
            @click="openLink(provider)"
          >
            <Link2 class="mr-2 h-4 w-4" />
            {{ t("linkedAccounts.linkCodeButton", { provider: t(externalProviderLabelKey(provider)) }) }}
          </Button>
        </template>
      </EmptyState>

      <div
        v-else
        class="space-y-4"
      >
        <div
          v-if="mode === 'self'"
          class="space-y-2"
        >
          <div
            v-if="providers.length > 0 || linkableProviders.length > 0"
            class="flex flex-wrap items-center gap-2"
          >
            <Button
              v-for="provider in providers"
              :key="provider.name"
              variant="outline"
              size="sm"
              :disabled="connecting === provider.name"
              @click="connect(provider)"
            >
              <Link2 class="mr-2 h-4 w-4" />
              {{ t("linkedAccounts.connectWith", { provider: providerLabel(provider) }) }}
            </Button>
            <Button
              v-for="provider in linkableProviders"
              :key="`code-${provider}`"
              variant="outline"
              size="sm"
              @click="openLink(provider)"
            >
              <Link2 class="mr-2 h-4 w-4" />
              {{ t("linkedAccounts.linkCodeButton", { provider: t(externalProviderLabelKey(provider)) }) }}
            </Button>
          </div>
          <p
            v-else
            class="text-xs text-muted-foreground"
          >
            {{ t("linkedAccounts.noProvidersHint") }}
          </p>
          <p
            v-if="linkableProviders.length > 0"
            class="text-xs text-muted-foreground"
          >
            {{ t("linkedAccounts.linkCodeOnlyHint") }}
          </p>
        </div>
        <LinkedAccountList
          :accounts="externalAccounts"
          :idp-titles="idpTitles"
          :busy-account="busyAccount"
          :can-manage="true"
          @update-login="setLogin"
          @update-recognition="setRecognition"
          @delete="openDelete"
        />
      </div>
    </PageState>

    <LinkedAccountLinkDialog
      v-model="linkOpen"
      :user="user"
      :provider="linkProvider"
      @linked="onLinked"
    />
    <DeleteExternalAccountDialog
      v-model="deleteOpen"
      :mode="mode"
      :account="deleteTarget"
      :idp-titles="idpTitles"
      :loading="deleting"
      :error="deleteError"
      @confirm="confirmDelete"
    />
  </div>
</template>

<script setup lang="ts">
import { AtSign, Link2, RefreshCcw } from "lucide-vue-next";
import { computed, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { OAuthIntent, startOAuth } from "@/api/auth";
import {
  deleteExternalAccount,
  type ExternalAccount,
  ExternalProvider,
  listExternalAccounts,
  updateExternalAccount,
} from "@/api/external-account";
import {
  identityProviderId,
  listIdentityProviders,
} from "@/api/identity-provider";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import DeleteExternalAccountDialog from "@/components/external-account/DeleteExternalAccountDialog.vue";
import LinkedAccountLinkDialog from "@/components/external-account/LinkedAccountLinkDialog.vue";
import LinkedAccountList from "@/components/external-account/LinkedAccountList.vue";
import { Button } from "@/components/ui/button";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { notify } from "@/lib/notify";
import type { IdentityProvider } from "@/types/proto-es/v1/identity_provider_service_pb";
import { externalProviderLabelKey } from "@/utils/externalAccount";

const props = defineProps<{
  /** Format: users/{user}. The target user's accounts are listed. */
  user: string;
  mode: "self" | "admin";
}>();

const { t } = useI18n();
const { formatError } = useErrorMessage();

const loading = ref(false);
const error = ref("");
const externalAccounts = ref<ExternalAccount[]>([]);
const linkableProviders = ref<ExternalProvider[]>([]);
const providers = ref<IdentityProvider[]>([]);
const linkProvider = ref<ExternalProvider>(ExternalProvider.UNSPECIFIED);
const linkOpen = ref(false);
const deleteTarget = ref<ExternalAccount>();
const deleteOpen = ref(false);
const deleting = ref(false);
const deleteError = ref("");
const connecting = ref("");
const busyAccount = ref("");
let loadTicket = 0;

const idpTitles = computed<Record<string, string>>(() =>
  Object.fromEntries(
    providers.value.map((provider) => [
      provider.name,
      provider.title || identityProviderId(provider.name),
    ])
  )
);

const emptyDescription = computed(() => {
  if (props.mode === "admin") {
    return "";
  }
  return providers.value.length > 0 || linkableProviders.value.length > 0
    ? t("linkedAccounts.emptyDescription")
    : t("linkedAccounts.noProvidersHint");
});

watch(
  () => props.user,
  (user) => {
    if (!user) {
      externalAccounts.value = [];
      linkableProviders.value = [];
      providers.value = [];
      loading.value = false;
      error.value = "";
      return;
    }
    void load();
  },
  { immediate: true }
);

function providerLabel(provider: IdentityProvider): string {
  return provider.title || identityProviderId(provider.name);
}

async function load() {
  const user = props.user;
  if (!user) {
    return;
  }
  const ticket = ++loadTicket;
  loading.value = true;
  error.value = "";
  try {
    const [view, idpList] = await Promise.all([
      listExternalAccounts(user),
      // The provider list only labels the IdP rows and renders the connect
      // buttons. A refused or unreachable list must not hide the accounts.
      listIdentityProviders().catch(() => [] as IdentityProvider[]),
    ]);
    if (ticket !== loadTicket) {
      return;
    }
    externalAccounts.value = view.externalAccounts;
    linkableProviders.value = view.linkableProviders;
    providers.value = idpList;
  } catch (err) {
    if (ticket !== loadTicket) {
      return;
    }
    error.value = formatError(err, "linkedAccounts.fetchError");
  } finally {
    if (ticket === loadTicket) {
      loading.value = false;
    }
  }
}

function replaceAccount(updated: ExternalAccount) {
  externalAccounts.value = externalAccounts.value.map((account) =>
    account.name === updated.name ? updated : account
  );
}

async function setLogin(account: ExternalAccount, enabled: boolean) {
  if (busyAccount.value !== "") {
    return;
  }
  busyAccount.value = account.name;
  try {
    replaceAccount(
      await updateExternalAccount({ ...account, loginEnabled: enabled }, [
        "login_enabled",
      ])
    );
    notify.success(t("linkedAccounts.loginUpdated"));
  } catch (err) {
    notify.error(formatError(err, "linkedAccounts.updateError"));
  } finally {
    busyAccount.value = "";
  }
}

async function setRecognition(account: ExternalAccount, enabled: boolean) {
  if (busyAccount.value !== "") {
    return;
  }
  busyAccount.value = account.name;
  try {
    replaceAccount(
      await updateExternalAccount({ ...account, recognitionEnabled: enabled }, [
        "recognition_enabled",
      ])
    );
    notify.success(t("linkedAccounts.recognitionUpdated"));
  } catch (err) {
    notify.error(formatError(err, "linkedAccounts.updateError"));
  } finally {
    busyAccount.value = "";
  }
}

async function connect(provider: IdentityProvider) {
  if (connecting.value !== "") {
    return;
  }
  connecting.value = provider.name;
  try {
    const response = await startOAuth(
      provider.name,
      OAuthIntent.OAUTH_INTENT_CONNECT,
      "/linked-accounts"
    );
    window.location.assign(response.authorizationUrl);
  } catch (err) {
    notify.error(formatError(err, "linkedAccounts.connectError"));
  } finally {
    connecting.value = "";
  }
}

function openLink(provider: ExternalProvider) {
  linkProvider.value = provider;
  linkOpen.value = true;
}

function onLinked(account: ExternalAccount) {
  notify.success(
    t("linkedAccounts.linkedSuccess", {
      provider: t(externalProviderLabelKey(account.provider)),
      name: account.displayName || t("linkedAccounts.unnamedAccount"),
    })
  );
  void load();
}

function openDelete(account: ExternalAccount) {
  deleteTarget.value = account;
  deleteError.value = "";
  deleteOpen.value = true;
}

async function confirmDelete() {
  const target = deleteTarget.value;
  if (!target || deleting.value) {
    return;
  }
  deleting.value = true;
  deleteError.value = "";
  try {
    await deleteExternalAccount(target.name);
    deleteOpen.value = false;
    if (props.mode === "admin") {
      notify.success(t("linkedAccounts.adminDeleteSuccess"));
    } else {
      notify.success(
        t("linkedAccounts.deleteSuccess", {
          provider: t(externalProviderLabelKey(target.provider)),
        })
      );
    }
    await load();
  } catch (err) {
    deleteError.value = formatError(err, "linkedAccounts.deleteError");
  } finally {
    deleting.value = false;
  }
}

defineExpose({ refresh: load, isLoading: loading });
</script>
