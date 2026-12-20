<template>
  <DialogContent
    :class="
      cn('max-h-[90vh] gap-0 overflow-hidden p-0', contentClass)
    "
  >
    <!-- The header and footer stay put while the body scrolls: these dialogs
         are forms, and a Save button two screens down is a dead end. The
         close control lives on DialogContent itself, so it also stays fixed.
         Callers supply a description, because a title-only dialog leaves
         assistive technology with no summary of what it is asking. -->
    <div class="flex max-h-[90vh] min-h-0 flex-col">
      <DialogHeader class="shrink-0 space-y-1.5 border-b px-6 py-5 pr-12 text-left">
        <DialogTitle>{{ title }}</DialogTitle>
        <DialogDescription v-if="description || $slots.description">
          <slot name="description">{{ description }}</slot>
        </DialogDescription>
      </DialogHeader>

      <div
        :class="
          cn(
            'min-h-0 flex-1 space-y-4 overflow-y-auto px-6 py-5',
            bodyClass
          )
        "
      >
        <slot />
      </div>

      <DialogFooter
        v-if="$slots.footer"
        class="shrink-0 gap-2 border-t px-6 py-4 sm:gap-0"
      >
        <slot name="footer" />
      </DialogFooter>
    </div>
  </DialogContent>
</template>

<script setup lang="ts">
import {
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { cn } from "@/lib/utils";

/**
 * A scrollable form dialog: pinned header, scrollable body and pinned footer.
 * The close button stays fixed with the outer DialogContent. Use this for any
 * dialog whose form can outgrow the viewport; short confirmations keep the
 * plain DialogContent.
 */
withDefaults(
  defineProps<{
    title: string;
    description?: string;
    /** Extra classes for DialogContent, usually a wider `sm:max-w-*`. */
    contentClass?: string;
    /** Extra classes for the scrollable body. */
    bodyClass?: string;
  }>(),
  { description: "", contentClass: "", bodyClass: "" }
);
</script>
