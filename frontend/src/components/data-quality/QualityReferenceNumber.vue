<script setup lang="ts">
/**
 * The public citation number of one quality entity, as an owner sees and cites
 * it. It is display only: the number identifies the row, and the service resolves
 * it into a route and a preview, so this component never builds a link from the
 * number itself.
 */
defineProps<{
  number: number | bigint;
}>();
</script>

<template>
  <span class="font-mono text-xs text-muted-foreground">#{{ number }}</span>
</template>
