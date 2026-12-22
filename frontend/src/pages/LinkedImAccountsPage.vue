<template>
  <div class="space-y-4">
    <PageHeader
      :title="t('linkedImAccounts.title')"
      :description="t('linkedImAccounts.description')"
    >
      <template #actions>
        <Button
          variant="outline"
          :disabled="section?.isLoading"
          @click="section?.refresh()"
        >
          <RefreshCcw
            class="mr-2 h-4 w-4"
            :class="{ 'animate-spin': section?.isLoading }"
          />
          {{ t("common.refresh") }}
        </Button>
      </template>
    </PageHeader>

    <Card>
      <CardContent class="pt-6">
        <LinkedImAccountsSection
          ref="section"
          mode="self"
          :user="currentUser"
        />
      </CardContent>
    </Card>
  </div>
</template>

<script setup lang="ts">
import { RefreshCcw } from "lucide-vue-next";
import { computed, useTemplateRef } from "vue";
import { useI18n } from "vue-i18n";
import LinkedImAccountsSection from "@/components/im-account/LinkedImAccountsSection.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { useAuthStore } from "@/store/modules/auth";

interface SectionExposed {
  refresh: () => Promise<void>;
  isLoading: boolean;
}

const { t } = useI18n();
const authStore = useAuthStore();
const section = useTemplateRef<SectionExposed>("section");
const currentUser = computed(() => authStore.user?.name ?? "");
</script>
