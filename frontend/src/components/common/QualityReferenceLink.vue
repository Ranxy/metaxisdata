<script setup lang="ts">
import { computed } from "vue";
import { RouterLink } from "vue-router";
import QualityReferenceCard from "@/components/data-quality/QualityReferenceCard.vue";
import {
  HoverCard,
  HoverCardContent,
  HoverCardTrigger,
} from "@/components/ui/hover-card";
import {
  qualityCitationNumber,
  qualityReferenceSurface,
} from "@/utils/dataQualityReference";

/**
 * The link renderer the markdown panel uses for every link.
 *
 * An internal route opens through the router, so a citation or a detail link no
 * longer reloads the SPA. A citation number ("#125") additionally opens a preview
 * on hover and focus: the text is the only identity a reader sees, so the card is
 * what tells them what it names.
 */
interface MarkdownLinkNode {
  href: string;
  text: string;
  title?: string | null;
}

const props = defineProps<{ node: MarkdownLinkNode }>();

const citationNumber = computed(() => {
  const number = qualityCitationNumber(props.node.text);
  if (number === null || qualityReferenceSurface(props.node.href) === null) {
    return null;
  }
  return number;
});

const internal = computed(() => props.node.href.startsWith("/"));
// Only a web link opens in a new tab; a relative destination, a mail link or a
// fragment stays in the same tab, like the renderer's own link node.
const webLink = computed(() => /^https?:\/\//.test(props.node.href));

const linkClass =
  "text-primary underline-offset-4 hover:underline decoration-primary/50";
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
  <RouterLink v-else-if="internal" :to="node.href" :class="linkClass">
    {{ node.text }}
  </RouterLink>
  <a
    v-else
    :href="node.href"
    :title="node.title ?? undefined"
    :class="linkClass"
    :target="webLink ? '_blank' : undefined"
    :rel="webLink ? 'noopener noreferrer' : undefined"
  >
    {{ node.text }}
  </a>
</template>
