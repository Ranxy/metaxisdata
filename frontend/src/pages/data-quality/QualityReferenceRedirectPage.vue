<script setup lang="ts">
import { Code, ConnectError } from "@connectrpc/connect";
import { onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { isNavigationFailure, useRoute, useRouter } from "vue-router";
import { resolveQualityReference } from "@/api/data-quality";

/**
 * The bare-number entry point: a "#125" pasted into the address bar (or linked by
 * an external system) resolves here and then replaces itself with the entity's
 * canonical route. The number carries no kind, so this page asks the service
 * instead of guessing.
 */
type State = "resolving" | "invalid" | "unavailable" | "failed";

const route = useRoute();
const router = useRouter();
const { t } = useI18n();
const state = ref<State>("resolving");

onMounted(async () => {
  const raw = route.params.number;
  const text = Array.isArray(raw) ? raw[0] : raw;
  const number = Number(text);
  if (!Number.isSafeInteger(number) || number <= 0) {
    state.value = "invalid";
    return;
  }
  try {
    const reference = await resolveQualityReference(number);
    const failure = await router.replace(reference.route);
    if (isNavigationFailure(failure)) {
      // The target route refused the navigation (for example an entry guard for a
      // page this reader may not open); say so instead of leaving a blank page.
      state.value = "failed";
    }
  } catch (error) {
    state.value =
      error instanceof ConnectError && error.code === Code.NotFound
        ? "unavailable"
        : "failed";
  }
});
</script>

<template>
  <div class="mx-auto flex max-w-md flex-col items-center p-10 text-center">
    <p v-if="state === 'resolving'" class="text-sm text-muted-foreground">
      {{ t("dataQuality.citation.resolving") }}
    </p>
    <p v-else-if="state === 'invalid'" class="text-sm text-destructive">
      {{ t("dataQuality.citation.invalid") }}
    </p>
    <p v-else-if="state === 'unavailable'" class="text-sm text-muted-foreground">
      {{ t("dataQuality.citation.unavailable") }}
    </p>
    <p v-else class="text-sm text-destructive">
      {{ t("dataQuality.citation.failed") }}
    </p>
  </div>
</template>
