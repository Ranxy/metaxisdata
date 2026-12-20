<template>
  <div
    v-show="shown"
    ref="barEl"
    :class="
      compact
        ? 'sticky bottom-0 z-10 flex flex-wrap items-center justify-between gap-3 border-t border-border/70 bg-card px-6 py-3'
        : 'sticky bottom-0 z-20 -mx-4 flex flex-wrap items-center justify-between gap-3 border-t border-border/70 bg-background/95 px-4 py-3 shadow-[0_-4px_12px_rgba(0,0,0,0.06)] backdrop-blur sm:-mx-6 sm:px-6'
    "
    data-sticky-save-bar
  >
    <span
      :class="
        compact ? 'text-xs text-muted-foreground' : 'text-sm text-muted-foreground'
      "
    >
      {{ hint }}
    </span>
    <Button
      :size="compact ? 'sm' : 'default'"
      :disabled="disabled || saving"
      class="shrink-0"
      @click="emit('save')"
    >
      <Loader2
        v-if="saving"
        class="mr-2 h-4 w-4 animate-spin"
      />
      {{ saveLabel || t("common.save") }}
    </Button>
  </div>
</template>

<script setup lang="ts">
import { Loader2 } from "lucide-vue-next";
import { onBeforeUnmount, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { Button } from "@/components/ui/button";

/**
 * A dirty-only save bar docked to the bottom of the scrollport. The page header
 * still owns the primary Save, but a long form can scroll it thousands of
 * pixels away; this keeps the same action reachable while editing any card.
 * It is sticky rather than fixed, so it sits in the flow at the end of the form
 * and never hides the last field when the page is scrolled to the bottom. It
 * appears only once the page's own Save control has scrolled out of view, so a
 * short page (or the top of a long one) never shows two Saves at once. The
 * compact variant docks inside a long settings card and watches that card's
 * header instead.
 */
const props = withDefaults(
  defineProps<{
    hint: string;
    saving?: boolean;
    disabled?: boolean;
    saveLabel?: string;
    compact?: boolean;
    /** `parent` watches the enclosing card's header; `page` watches PageHeader. */
    anchor?: "page" | "parent";
  }>(),
  {
    saving: false,
    disabled: false,
    saveLabel: "",
    compact: false,
    anchor: "page",
  }
);

const emit = defineEmits<{ save: [] }>();

const { t } = useI18n();

const barEl = ref<HTMLElement | null>(null);
// Without IntersectionObserver (unit tests, very old browsers) the bar is
// always available while the form is dirty, matching the old behaviour.
const shown = ref(typeof IntersectionObserver === "undefined");
let observer: IntersectionObserver | undefined;

onMounted(() => {
  if (typeof IntersectionObserver === "undefined") {
    shown.value = true;
    return;
  }
  const el = barEl.value;
  if (!el) {
    shown.value = true;
    return;
  }
  const anchor =
    props.anchor === "parent"
      ? el.parentElement?.querySelector<HTMLElement>("[data-save-anchor]")
      : (el.closest("main")?.querySelector<HTMLElement>("[data-save-anchor]") ??
        document.querySelector<HTMLElement>("main [data-save-anchor]"));
  if (!anchor) {
    shown.value = true;
    return;
  }
  observer = new IntersectionObserver((entries) => {
    const entry = entries[entries.length - 1];
    if (entry) {
      shown.value = !entry.isIntersecting;
    }
  });
  observer.observe(anchor);
});

onBeforeUnmount(() => {
  observer?.disconnect();
  observer = undefined;
});
</script>
