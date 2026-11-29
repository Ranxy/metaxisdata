<template>
  <Badge
    :variant="variant"
    class="gap-1.5 font-normal"
    :title="hint || undefined"
  >
    <span
      v-if="showDot"
      aria-hidden="true"
      class="h-1.5 w-1.5 shrink-0 rounded-full bg-current"
      :class="{ 'motion-safe:animate-pulse': pulsing }"
    />
    {{ label }}
  </Badge>
</template>

<script setup lang="ts">
import { Badge } from "@/components/ui/badge";
import type { QualityBadgeVariant } from "@/utils/dataQuality";

/**
 * The agent home's one status pill: a dot plus a word. The word is the carrier of
 * the meaning; the dot only makes a running phase easy to spot, and the pulse is
 * decorative so a reader who prefers reduced motion still gets the label.
 */
withDefaults(
  defineProps<{
    label: string;
    variant?: QualityBadgeVariant;
    pulsing?: boolean;
    /** The dot is for runtime phases; the lifecycle badge stays a plain badge. */
    showDot?: boolean;
    /** A tooltip carrying the reason or the stale hint; the label carries the state. */
    hint?: string;
  }>(),
  { variant: "neutral", pulsing: false, showDot: true, hint: "" }
);
</script>
