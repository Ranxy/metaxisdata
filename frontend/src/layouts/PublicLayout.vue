<template>
  <div class="flex min-h-dvh flex-col bg-background text-foreground">
    <!-- A public report link is opened by someone who may have no account and no
         session: no sidebar, no header menu, no request that needs auth. The one
         navigation affordance is the workspace sign-in; where it lands is the
         script's business, not the shell's. -->
    <header
      class="flex shrink-0 items-center gap-3 border-b border-border/70 px-4 py-3 sm:px-6"
    >
      <RouterLink
        :to="{ name: 'Home' }"
        class="flex items-center gap-2.5 rounded-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <span
          class="grid h-8 w-8 place-items-center rounded-lg bg-primary text-sm font-bold text-primary-foreground shadow-e1"
        >
          M
        </span>
        <span class="text-base font-bold tracking-tight">{{ BRAND_NAME }}</span>
      </RouterLink>

      <div class="ml-auto flex items-center gap-2">
        <div
          class="inline-flex items-center gap-0.5 rounded-full border border-border/70 bg-card p-0.5 shadow-e1"
        >
          <Button
            v-for="item in locales"
            :key="item.value"
            variant="ghost"
            size="xs"
            class="rounded-full px-2.5"
            :class="
              currentLocale === item.value
                ? 'bg-primary text-primary-foreground hover:bg-primary-hover'
                : 'text-muted-foreground hover:text-foreground'
            "
            :aria-pressed="currentLocale === item.value"
            @click="appStore.setLocale(item.value)"
          >
            {{ item.label }}
          </Button>
        </div>

        <Button
          variant="outline"
          size="sm"
          as-child
        >
          <RouterLink :to="signInTarget">
            {{ t("publicReport.signIn") }}
          </RouterLink>
        </Button>
      </div>
    </header>

    <main class="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <slot />
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink } from "vue-router";
import { Button } from "@/components/ui/button";
import { BRAND_NAME } from "@/lib/brand";
import type { AppLocale } from "@/locales";
import { useAppStore } from "@/store/modules/app";

/**
 * The shell of the anonymous report page. It is deliberately static: it reads
 * no session and asks the server nothing, so a public link renders even when the
 * viewer is signed out or has no workspace at all.
 */

const { t } = useI18n();
const appStore = useAppStore();

const locales: Array<{ value: AppLocale; label: string }> = [
  { value: "zh-CN", label: "简体中文" },
  { value: "en-US", label: "English" },
];

const currentLocale = computed(() => appStore.locale);

// The generic workspace sign-in, deliberately without a `redirect` back to this
// link. The token is the whole authorization, so a signed-in reader lands on the
// same read-only copy either way: honouring that round trip sent them straight
// back to a page still offering to sign them in, which is why the button looked
// dead once a session existed. It also keeps the token out of the login URL and
// its request log.
const signInTarget = { name: "Login" };
</script>
