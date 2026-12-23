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
            {{ t("oauthChoice.errorTitle") }}
          </h2>
          <p class="text-sm text-muted-foreground">
            {{ t("oauthChoice.errorDescription") }}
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
            @click="backToSignIn"
          >
            {{ t("oauthChoice.backToSignIn") }}
          </Button>
        </div>
      </template>

      <template v-else-if="choice">
        <div class="mb-6 space-y-1.5">
          <h2 class="text-2xl font-semibold tracking-tight">
            {{ t("oauthChoice.title") }}
          </h2>
          <p class="text-sm text-muted-foreground">
            {{ t("oauthChoice.description", { provider: providerLabel }) }}
          </p>
        </div>

        <div class="mb-5 space-y-1 rounded-lg border bg-muted/40 p-4 text-sm">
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

        <template v-if="isAuthenticated">
          <p class="mb-4 text-sm text-muted-foreground">
            {{ t("oauthChoice.signedInAs", { name: currentUserName }) }}
          </p>
          <div class="space-y-2">
            <Button
              class="w-full"
              size="lg"
              :disabled="creating || cancelling"
              @click="goToBind"
            >
              {{ t("oauthChoice.bindCurrent") }}
            </Button>
            <Button
              variant="outline"
              class="w-full"
              :disabled="creating || cancelling"
              @click="useAnotherAccount"
            >
              {{ t("oauthChoice.useAnotherAccount") }}
            </Button>
            <Button
              variant="ghost"
              class="w-full"
              :disabled="creating || cancelling"
              @click="cancelChoice"
            >
              {{ t("common.cancel") }}
            </Button>
          </div>
        </template>

        <template v-else>
          <div class="space-y-2">
            <Button
              class="w-full"
              size="lg"
              :disabled="creating || cancelling"
              @click="bindExisting"
            >
              {{ t("oauthChoice.bindExisting") }}
            </Button>
            <Button
              variant="outline"
              class="w-full"
              :disabled="creating || cancelling"
              @click="createAccount"
            >
              <Loader2
                v-if="creating"
                class="mr-2 h-4 w-4 animate-spin"
              />
              {{ t("oauthChoice.createNew") }}
            </Button>
            <Button
              variant="ghost"
              class="w-full"
              :disabled="creating || cancelling"
              @click="cancelChoice"
            >
              {{ t("common.cancel") }}
            </Button>
          </div>
          <p class="mt-4 text-xs text-muted-foreground">
            {{ t("oauthChoice.createHint") }}
          </p>
        </template>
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
  cancelOAuthAccountChoice,
  createAccountFromOAuth,
  getOAuthAccountChoice,
} from "@/api/auth";
import { Alert, AlertDescription } from "@/components/ui/alert";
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
const creating = ref(false);
const cancelling = ref(false);

const token = computed(() =>
  typeof route.query.token === "string" ? route.query.token : ""
);
const isAuthenticated = computed(
  () => authStore.isAuthenticated && !!authStore.user
);
const currentUserName = computed(
  () => authStore.user?.title || authStore.user?.email || ""
);
const providerLabel = computed(
  () => choice.value?.providerTitle || t("externalAccount.provider.unknown")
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
    errorMessage.value = formatError(error, "oauthChoice.loadFailed");
    state.value = "error";
  }
}

function backToSignIn() {
  void router.replace({ name: "Login" });
}

function goToBind() {
  void router.push({
    name: "OAuthAccountBind",
    query: { token: token.value },
  });
}

function bindExisting() {
  void router.push({
    name: "Login",
    query: {
      redirect: `/oauth/choose/bind?token=${encodeURIComponent(token.value)}`,
    },
  });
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

async function createAccount() {
  if (creating.value || !token.value) {
    return;
  }
  creating.value = true;
  actionError.value = "";
  try {
    const response = await createAccountFromOAuth(token.value);
    authStore.adoptLoginResponse({ user: response.user });
    if (response.emailGenerated) {
      notify.info(t("oauthChoice.emailGenerated"));
    }
    await landOn(response.redirect);
  } catch (error) {
    actionError.value = formatError(error, "oauthChoice.createFailed");
  } finally {
    creating.value = false;
  }
}

async function cancelChoice() {
  if (cancelling.value) {
    return;
  }
  cancelling.value = true;
  try {
    if (token.value) {
      await cancelOAuthAccountChoice(token.value).catch(() => undefined);
    }
    await router.replace(
      isAuthenticated.value ? { name: "LinkedAccounts" } : { name: "Login" }
    );
  } finally {
    cancelling.value = false;
  }
}

async function landOn(redirect: string | undefined) {
  const target = resolveSignInTarget(redirect, (path) =>
    signInRouteFacts(router.resolve(path))
  );
  if (target.kind === "server") {
    window.location.replace(target.path);
    return;
  }
  await router.replace(target.kind === "spa" ? target.path : "/");
}

onMounted(load);
</script>
