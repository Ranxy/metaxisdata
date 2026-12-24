<template>
  <Card class="rounded-2xl border-border/70 shadow-e3">
    <CardContent class="p-7 sm:p-8">
      <!-- The authorization code is being exchanged server-side. -->
      <template v-if="!settled">
        <div class="flex items-center justify-center gap-2 py-8 text-muted-foreground">
          <Loader2 class="h-4 w-4 animate-spin" />
          <span>{{ t("oauthCallback.working") }}</span>
        </div>
      </template>

      <!-- A provider test: the administrator stays signed in. -->
      <template v-else-if="isTest && identity">
        <div class="mb-5 space-y-1.5">
          <h2 class="text-2xl font-semibold tracking-tight">
            {{ t("oauthCallback.testSucceeded") }}
          </h2>
          <p class="text-sm text-muted-foreground">
            {{ t("oauthCallback.testDescription") }}
          </p>
        </div>
        <dl class="space-y-2 text-sm">
          <div
            v-for="field in identityFields"
            :key="field.label"
            class="flex gap-3"
          >
            <dt class="w-28 shrink-0 text-muted-foreground">
              {{ field.label }}
            </dt>
            <dd class="min-w-0 break-all">
              {{ field.value }}
            </dd>
          </div>
        </dl>
        <div class="mt-6">
          <Button
            class="w-full"
            @click="backToSettings"
          >
            {{ t("oauthCallback.backToSettings") }}
          </Button>
        </div>
      </template>

      <!-- Anything that did not produce a session, a connection or a test result. -->
      <template v-else>
        <div class="mb-5 space-y-1.5">
          <h2 class="text-2xl font-semibold tracking-tight">
            {{ t("oauthCallback.failed") }}
          </h2>
          <p class="text-sm text-muted-foreground">
            {{ t("oauthCallback.failedDescription") }}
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
            class="w-full"
            @click="retry"
          >
            {{ t("oauthCallback.backToLogin") }}
          </Button>
          <Button
            v-if="isAuthenticated"
            variant="outline"
            class="w-full"
            @click="backToSettings"
          >
            {{ t("oauthCallback.backToSettings") }}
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
import { completeOAuth } from "@/api/auth";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { useErrorHandler } from "@/composables/useErrorHandler";
import { notify } from "@/lib/notify";
import { resolveSignInTarget, signInRouteFacts } from "@/lib/signInRedirect";
import { useAuthStore } from "@/store/modules/auth";
import type { IdentityProviderUserInfo } from "@/types/proto-es/v1/identity_types_pb";

const { t } = useI18n();
const route = useRoute();
const router = useRouter();
const authStore = useAuthStore();
const { formatError } = useErrorHandler();

const settled = ref(false);
const isTest = ref(false);
const identity = ref<IdentityProviderUserInfo | undefined>();
const errorMessage = ref("");
const isAuthenticated = computed(() => authStore.isAuthenticated);

const identityFields = computed(() => {
  const userInfo = identity.value;
  if (!userInfo) {
    return [];
  }
  return [
    {
      label: t("oauthCallback.fieldIdentifier"),
      value: userInfo.identifier,
    },
    {
      label: t("oauthCallback.fieldSubject"),
      value: userInfo.subject,
    },
    {
      label: t("oauthCallback.fieldDisplayName"),
      value: userInfo.displayName,
    },
    {
      label: t("oauthCallback.fieldGroups"),
      value:
        userInfo.groups.length > 0
          ? userInfo.groups.join(", ")
          : t("oauthCallback.noGroups"),
    },
  ];
});

function backToSettings() {
  void router.replace({ name: "IdentityProviderSettings" });
}

function retry() {
  void router.replace({ name: "Login" });
}

/**
 * Sends the browser to the redirect the server chose, using the same target
 * rules as the sign-in form: a server route (`/oauth/authorize?...`, `/device`)
 * needs a full page load, an in-app route can go through the router, and a
 * public page is never a landing.
 */
async function landOn(
  redirect: string | undefined,
  fallback: "home" | "linkedAccounts"
) {
  const target = resolveSignInTarget(redirect, (path) =>
    signInRouteFacts(router.resolve(path))
  );
  if (target.kind === "server") {
    window.location.replace(target.path);
    return;
  }
  if (target.kind === "spa") {
    await router.replace(target.path);
    return;
  }
  await router.replace(
    fallback === "linkedAccounts" ? { name: "LinkedAccounts" } : "/"
  );
}

function providerErrorText(): string {
  const description = route.query.error_description;
  const error = route.query.error;
  if (typeof description === "string" && description) {
    return description;
  }
  return typeof error === "string" ? error : "";
}

async function exchange(code: string, state: string) {
  try {
    const response = await completeOAuth(code, state);
    const outcome = response.outcome;
    switch (outcome.case) {
      case "login": {
        const login = outcome.value;
        if (login.accountChoice) {
          await router.replace({
            name: "OAuthAccountChoice",
            query: { token: login.accountChoice.token },
          });
          return;
        }
        authStore.adoptLoginResponse({ user: login.user });
        if (login.accountClaimed) {
          notify.success(t("oauthCallback.accountClaimed"));
        }
        await landOn(login.redirect, "home");
        return;
      }
      case "connect": {
        notify.success(t("oauthCallback.connected"));
        await landOn(outcome.value.redirect, "linkedAccounts");
        return;
      }
      case "test": {
        identity.value = outcome.value.userInfo;
        isTest.value = true;
        settled.value = true;
        return;
      }
      default:
        errorMessage.value = t("oauthCallback.failedDescription");
        settled.value = true;
    }
  } catch (error) {
    errorMessage.value = formatError(error, "oauthCallback.failedDescription");
    settled.value = true;
  }
}

onMounted(async () => {
  // The flow runs once per mount. The code and state are read from the query
  // because that is where the provider puts them; an error query is the
  // provider's own refusal and names no code to exchange.
  const providerError = providerErrorText();
  if (providerError) {
    errorMessage.value = t("oauthCallback.providerError", {
      error: providerError,
    });
    settled.value = true;
    return;
  }
  const code = route.query.code;
  const state = route.query.state;
  if (
    typeof code !== "string" ||
    !code ||
    typeof state !== "string" ||
    !state
  ) {
    errorMessage.value = t("oauthCallback.invalidState");
    settled.value = true;
    return;
  }
  await exchange(code, state);
});
</script>
