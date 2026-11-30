<script setup lang="ts">
import { computed } from "vue";

/**
 * The public citation number of one quality entity, as an owner sees and cites
 * it. It is display only: the number identifies the row, and the service resolves
 * it into a route and a preview, so this component never builds a link from the
 * number itself.
 *
 * Zero is the proto default, not a citation: a row whose conversion forgot the
 * field must show nothing rather than a "#0" a reader could copy.
 */
const props = defineProps<{
  number: number | bigint;
}>();

const valid = computed(() => Number(props.number) > 0);
</script>

<template>
  <span
    v-if="valid"
    class="font-mono text-xs text-muted-foreground"
  >#{{ number }}</span>
</template>
