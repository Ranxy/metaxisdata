<script setup lang="ts">
import {
  HoverCardRoot,
  type HoverCardRootEmits,
  type HoverCardRootProps,
  useForwardPropsEmits,
} from "radix-vue";

// A citation preview opens on a short hover, not on the browser's default delay,
// because the link itself is only a number and the card is what tells a reader
// what it names.
const props = withDefaults(defineProps<HoverCardRootProps>(), {
  openDelay: 250,
  closeDelay: 120,
});

const emits = defineEmits<HoverCardRootEmits>();

const forwarded = useForwardPropsEmits(props, emits);
</script>

<template>
  <HoverCardRoot v-bind="forwarded">
    <slot />
  </HoverCardRoot>
</template>
