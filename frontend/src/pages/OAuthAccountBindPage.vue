<template>
  <Card class="rounded-2xl border-border/70 shadow-e3">
    <CardContent class="p-7 sm:p-8">
      <template v-if="state === 'loading'">
        <div class="flex items-center justify-center gap-2 py-8 text-muted-foreground">
          <Loader2 class="h-4 w-4 animate-spin" />
          <span>{{ t("common.loading") }}</span>
        </div>
      </template>

      <template v-else-if="state === 'error'">
        <div class="mb-5 space-y-1.5">
          <h2 class="text-2xl font-semibold tracking-tight">
            {{ t("oauthBind.errorTitle") }}
          </h2>
          <p class="text-sm text-muted-foreground">
            {{ t("oauthBind.errorDescription") }}
          </p>
        </div>
        <Alert
          variant="destructive"
          class="mb-4"
        >
          <AlertCircle class="h-4 w-4" />
          <AlertDescription>{{ errorMessage }}</AlertDescription>
        </Alert>
        <div class="space-y-2">
          <Button
            v-if="token"
            class="w-full"
            @click="load"
          >
            {{ t("oauthChoice.retry") }}
          </Button>
          <Button
            variant="outline"
            class="w-full"
            @click="backToAccounts"
          >
            {{ t("oauthBind.backToAccounts") }}
          </Button>
        </div>
      </template>

      <template v-else-if="choice">
        <div class="mb-6 space-y-1.5">
          <h2 class="text-2xl font-semibold tracking-tight">
            {{ t("oauthBind.title", { provider: providerLabel }) }}
          </h2>
          <p class="text-sm text-muted-foreground">
            {{ t("oauthBind.description") }}
          </p>
        </div>

        <div class="mb-4 space-y-1 rounded-lg border bg-muted/40 p-4 text-sm">
          <p class="text-xs text-muted-foreground">
            {{ t("oauthBind.currentAccount") }}
          </p>
          <div class="flex items-center gap-2">
            <Avatar class="h-8 w-8">
              <AvatarFallback class="bg-primary/10 text-primary text-xs">
                {{ initials }}
              </AvatarFallback>
            </Avatar>
            <div class="min-w-0">
              <p class="truncate font-medium">{{ currentUserName }}</p>
              <p
                v-if="currentUserEmail"
                class="truncate text-xs text-muted-foreground"
              >
                {{ currentUserEmail }}
              </p>
            </div>
          </div>
        </div>

        <div class="mb-5 space-y-1 rounded-lg border bg-muted/40 p-4 text-sm">
          <p class="text-xs text-muted-foreground">
            {{ t("oauthBind.pendingAccount", { provider: providerLabel }) }}
          </p>
          <p class="font-medium">
            {{ choice.displayName || t("linkedAccounts.unnamedAccount") }}
          </p>
          <p
            v-if="choice.email"
            class="break-all text-xs text-muted-foreground"
          >
            {{ choice.email }}
          </p>
        </div>

        <Alert
          v-if="actionError"
          variant="destructive"
          class="mb-4"
        >
          <AlertCircle class="h-4 w-4" />
          <AlertDescription>{{ actionError }}</AlertDescription>
        </Alert>

        <div class="space-y-2">
          <Button
            class="w-full"
            size="lg"
            :disabled="binding"
            @click="confirmBind"
          >
            <Loader2
              v-if="binding"
              class="mr-2 h-4 w-4 animate-spin"
            />
            {{ t("oauthBind.confirm") }}
          </Button>
          <Button
            variant="outline"
            class="w-full"
            :disabled="binding"
            @click="useAnotherAccount"
          >
            {{ t("oauthBind.useAnotherAccount") }}
          </Button>
          <Button
            variant="ghost"
            class="w-full"
            :disabled="binding"
            @click="cancelChoice"
          >
            {{ t("common.cancel") }}
          </Button>
        </div>
      </template>
    </CardContent>
  </Card>
</template>

<script setup lang="ts">
import { AlertCircle, Loader2 } from "lucide-vue-next";
import { computed, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { useRoute, useRouter } from "vue-router";
import {
  bindOAuthAccountToExisting,
  cancelOAuthAccountChoice,
  getOAuthAccountChoice,
} from "@/api/auth";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { notify } from "@/lib/notify";
import { resolveSignInTarget, signInRouteFacts } from "@/lib/signInRedirect";
import { useAuthStore } from "@/store/modules/auth";
import type { OAuthAccountChoice } from "@/types/proto-es/v1/auth_service_pb";

const { t } = useI18n();
const route = useRoute();
const router = useRouter();
const authStore = useAuthStore();
const { formatError } = useErrorMessage();

const choice = ref<OAuthAccountChoice>();
const state = ref<"loading" | "ready" | "error">("loading");
const errorMessage = ref("");
const actionError = ref("");
const binding = ref(false);

const token = computed(() =>
  typeof route.query.token === "string" ? route.query.token : ""
);
const providerLabel = computed(
  () => choice.value?.providerTitle || t("externalAccount.provider.unknown")
);
const currentUserName = computed(
  () => authStore.user?.title || authStore.user?.email || ""
);
const currentUserEmail = computed(() => authStore.user?.email ?? "");
const initials = computed(
  () => currentUserName.value.trim().charAt(0).toUpperCase() || "?"
);

async function load() {
  if (!token.value) {
    errorMessage.value = t("oauthChoice.invalidToken");
    state.value = "error";
    return;
  }
  state.value = "loading";
  errorMessage.value = "";
  actionError.value = "";
  try {
    choice.value = await getOAuthAccountChoice(token.value);
    state.value = "ready";
  } catch (error) {
    errorMessage.value = formatError(error, "oauthBind.loadFailed");
    state.value = "error";
  }
}

function backToAccounts() {
  void router.replace({ name: "LinkedAccounts" });
}

async function confirmBind() {
  if (binding.value || !token.value) {
    return;
  }
  binding.value = true;
  actionError.value = "";
  try {
    const response = await bindOAuthAccountToExisting(token.value);
    notify.success(
      t("oauthBind.bound", {
        name:
          response.externalAccount?.displayName ||
          t("linkedAccounts.unnamedAccount"),
      })
    );
    const target = resolveSignInTarget(response.redirect, (path) =>
      signInRouteFacts(router.resolve(path))
    );
    if (target.kind === "server") {
      window.location.replace(target.path);
      return;
    }
    await router.replace(
      target.kind === "spa" ? target.path : { name: "LinkedAccounts" }
    );
  } catch (error) {
    actionError.value = formatError(error, "oauthBind.bindFailed");
  } finally {
    binding.value = false;
  }
}

async function useAnotherAccount() {
  await authStore.logout();
  await router.push({
    name: "Login",
    query: {
      redirect: `/oauth/choose/bind?token=${encodeURIComponent(token.value)}`,
    },
  });
}

async function cancelChoice() {
  if (token.value) {
    await cancelOAuthAccountChoice(token.value).catch(() => undefined);
  }
  await router.replace({ name: "LinkedAccounts" });
}

onMounted(load);
</script>
