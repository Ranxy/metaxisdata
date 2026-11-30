<script setup lang="ts">
import { type Component, computed, defineOptions } from "vue";
import { RouterLink, useRouter } from "vue-router";
import QualityReferenceCard from "@/components/data-quality/QualityReferenceCard.vue";
import {
  HoverCard,
  HoverCardContent,
  HoverCardTrigger,
} from "@/components/ui/hover-card";
import { isKnownSpaRouteName } from "@/lib/signInRedirect";
import {
  qualityCitationNumber,
  qualityReferenceSurface,
} from "@/utils/dataQualityReference";

defineOptions({ inheritAttrs: false });

/**
 * The link renderer the markdown panel uses for every link.
 *
 * A citation number ("#125") becomes a router link with a preview on hover and
 * focus: the number is the only identity a reader sees, so the card is what tells
 * them what it names. Every other link keeps the renderer's own node — rich inline
 * children, external-link target handling and its tooltip — and only its click is
 * intercepted so an internal route stays inside the SPA.
 */
interface MarkdownLinkNode {
  href: string;
  text: string;
  title?: string | null;
}

const props = defineProps<{
  node: MarkdownLinkNode;
  // The renderer's link node, passed by the lazy markdown loader: this file may
  // not import the renderer (see the bundle-shape test).
  fallback?: Component;
}>();

const router = useRouter();

const citationNumber = computed(() => {
  const number = qualityCitationNumber(props.node.text);
  if (number === null || qualityReferenceSurface(props.node.href) === null) {
    return null;
  }
  return number;
});

const internal = computed(() => {
  if (!props.node.href.startsWith("/")) {
    return false;
  }
  try {
    return isKnownSpaRouteName(router.resolve(props.node.href).name);
  } catch {
    return false;
  }
});

// A modified click or a non-primary button belongs to the browser (new tab,
// download), not to the router.
function onClick(event: MouseEvent) {
  if (
    !internal.value ||
    event.defaultPrevented ||
    event.button !== 0 ||
    event.metaKey ||
    event.ctrlKey ||
    event.shiftKey ||
    event.altKey
  ) {
    return;
  }
  event.preventDefault();
  void router.push(props.node.href);
}

const linkClass =
  "text-primary underline-offset-4 decoration-primary/50 hover:underline";
</script>

<template>
  <HoverCard v-if="citationNumber !== null">
    <HoverCardTrigger as-child>
      <RouterLink :to="node.href" :class="linkClass">{{ node.text }}</RouterLink>
    </HoverCardTrigger>
    <HoverCardContent>
      <QualityReferenceCard :number="citationNumber" />
    </HoverCardContent>
  </HoverCard>
  <component
    :is="fallback"
    v-else-if="fallback"
    v-bind="$attrs"
    :node="node"
    @click="onClick"
  />
  <a
    v-else
    :href="node.href"
    :title="node.title ?? undefined"
    :class="linkClass"
    @click="onClick"
  >
    {{ node.text }}
  </a>
</template>
