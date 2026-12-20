<template>
  <Toaster
    position="top-right"
    :offset="{ top: 80, right: 16 }"
    :mobile-offset="{ top: 64, right: 12 }"
    :theme="appStore.theme"
  />
</template>

<script setup lang="ts">
import { Toaster } from "@/components/ui/sonner";
import { useAppStore } from "@/store/modules/app";

const appStore = useAppStore();
</script>
