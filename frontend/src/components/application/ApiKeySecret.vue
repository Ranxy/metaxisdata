<template>
  <div class="min-w-0 space-y-2">
    <p class="text-sm text-muted-foreground">
      {{ t("applicationManagement.keyOnce") }}
    </p>
    <div class="flex flex-col gap-2 sm:flex-row sm:items-start">
      <pre
        class="min-w-0 flex-1 overflow-x-auto rounded-md border bg-muted p-3 text-xs"
        :data-testid="testId"
      >{{ secret }}</pre>
      <Button
        variant="outline"
        size="sm"
        class="shrink-0"
        @click="copy"
      >
        <Copy class="mr-1 h-4 w-4" />
        {{ copied ? t("common.copied") : t("common.copy") }}
      </Button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Copy } from "lucide-vue-next";
import { ref } from "vue";
import { useI18n } from "vue-i18n";
import { Button } from "@/components/ui/button";
import { useOneShot } from "@/composables/useTimers";
import { notify } from "@/lib/notify";

/**
 * A plaintext API key that is shown once. The key travels in a short-lived
 * acknowledgement of its own: no copy means no way back, so the Copy button
 * sits beside the value and a failed clipboard write says so instead of
 * looking like it copied.
 */
const props = withDefaults(
  defineProps<{
    secret: string;
    /** Keep the page-level selector stable for tests and tooling. */
    testId?: string;
  }>(),
  { testId: "api-key" }
);

const { t } = useI18n();
const copied = ref(false);
const resetCopied = useOneShot(() => {
  copied.value = false;
}, 2000);

async function copy() {
  try {
    if (!navigator.clipboard?.writeText) {
      throw new Error("Clipboard is unavailable");
    }
    await navigator.clipboard.writeText(props.secret);
    copied.value = true;
    resetCopied.start();
  } catch {
    notify.error(t("common.copyFailed"));
  }
}
</script>
