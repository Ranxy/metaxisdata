<template>
  <Dialog
    :open="open"
    @update:open="handleOpenChange"
  >
    <DialogContent class="max-w-sm">
      <DialogHeader>
        <DialogTitle class="flex items-center justify-center gap-2 sm:justify-start">
          <AlertTriangle class="h-5 w-5 shrink-0 text-warning" />
          {{ title }}
        </DialogTitle>
        <DialogDescription>{{ message }}</DialogDescription>
      </DialogHeader>

      <DialogFooter>
        <Button
          variant="outline"
          @click="emit('stay')"
        >
          {{ stayLabel }}
        </Button>
        <Button
          variant="destructive"
          @click="emit('leave')"
        >
          {{ leaveLabel }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
import { AlertTriangle } from "lucide-vue-next";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";

/**
 * The discard confirmation shared by every dirty settings form. Closing it
 * through its X or Escape keeps the user on the page (the same as "stay");
 * only the destructive button resolves a pending navigation or reload.
 */
defineProps<{
  open: boolean;
  title: string;
  message: string;
  stayLabel: string;
  leaveLabel: string;
}>();

const emit = defineEmits<{
  "update:open": [value: boolean];
  stay: [];
  leave: [];
}>();

function handleOpenChange(next: boolean) {
  emit("update:open", next);
  if (!next) {
    emit("stay");
  }
}
</script>
