<template>
  <Collapsible
    v-model:open="open"
    class="w-full"
  >
    <Card>
      <CollapsibleTrigger class="w-full">
        <div class="flex items-center justify-between px-6 py-4 cursor-pointer hover:bg-muted/50 transition-colors">
          <div class="flex min-w-0 items-center gap-3">
            <AlertTriangle class="h-5 w-5 shrink-0 text-muted-foreground" />
            <div class="min-w-0 text-left">
              <h2 class="text-lg font-semibold">
                {{ t("userManagement.imIdentityConflicts.title") }}
              </h2>
              <p class="text-xs text-muted-foreground">
                {{ t("userManagement.imIdentityConflicts.hint") }}
              </p>
            </div>
          </div>
          <ChevronDown
            :class="[
              'h-5 w-5 shrink-0 text-muted-foreground transition-transform',
              open ? 'rotate-180' : '',
            ]"
          />
        </div>
      </CollapsibleTrigger>

      <CollapsibleContent>
        <div class="space-y-4 px-6 pb-6">
          <div class="flex justify-end">
            <Button
              variant="outline"
              size="sm"
              :disabled="isLoading"
              @click="refresh()"
            >
              <RefreshCcw
                class="mr-2 h-4 w-4"
                :class="{ 'animate-spin': isLoading }"
              />
              {{ t("common.refresh") }}
            </Button>
          </div>

          <PageState
            :loading="isLoading"
            :error="error"
          >
            <EmptyState
              v-if="conflicts.length === 0"
              :icon="AlertTriangle"
              :title="t('userManagement.imIdentityConflicts.emptyTitle')"
              :description="t('userManagement.imIdentityConflicts.emptyDescription')"
              compact
            />
            <div
              v-else
              class="space-y-4"
            >
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{{ t("userManagement.imIdentityConflicts.kind") }}</TableHead>
                    <TableHead>{{ t("userManagement.imIdentityConflicts.channel") }}</TableHead>
                    <TableHead>{{ t("userManagement.imIdentityConflicts.user") }}</TableHead>
                    <TableHead>{{ t("userManagement.imIdentityConflicts.legacyDetails") }}</TableHead>
                    <TableHead>{{ t("userManagement.imIdentityConflicts.reason") }}</TableHead>
                    <TableHead class="whitespace-nowrap">
                      {{ t("userManagement.imIdentityConflicts.recordedAt") }}
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow
                    v-for="(conflict, index) in conflicts"
                    :key="`${conflict.kind}-${conflict.channel}-${conflict.principal}-${conflict.legacyIdentity}-${conflict.reason}-${index}`"
                  >
                    <TableCell>
                      <Badge :variant="imIdentityConflictKindVariant(conflict.kind)">
                        {{ t(imIdentityConflictKindKey(conflict.kind)) }}
                      </Badge>
                    </TableCell>
                    <TableCell class="max-w-[220px] break-all text-xs">
                      {{ conflict.channel || "—" }}
                    </TableCell>
                    <TableCell class="max-w-[220px] break-words text-sm">
                      {{ userLabel(conflict.principal) }}
                    </TableCell>
                    <TableCell class="max-w-[260px]">
                      <div
                        v-if="hasLegacyDetails(conflict)"
                        class="space-y-0.5 text-xs"
                      >
                        <div v-if="conflict.legacyIdentity">
                          <span class="text-muted-foreground">
                            {{ t("userManagement.imIdentityConflicts.legacyIdentity") }}:
                          </span>
                          <span class="break-all font-mono">{{ conflict.legacyIdentity }}</span>
                        </div>
                        <div v-if="conflict.tenantKey">
                          <span class="text-muted-foreground">
                            {{ t("userManagement.imIdentityConflicts.tenantKey") }}:
                          </span>
                          <span class="break-all font-mono">{{ conflict.tenantKey }}</span>
                        </div>
                        <div v-if="conflict.unionId">
                          <span class="text-muted-foreground">
                            {{ t("userManagement.imIdentityConflicts.unionId") }}:
                          </span>
                          <span class="break-all font-mono">{{ conflict.unionId }}</span>
                        </div>
                      </div>
                      <span
                        v-else
                        class="text-muted-foreground"
                      >—</span>
                    </TableCell>
                    <TableCell class="max-w-[220px] break-words text-sm">
                      {{ reasonLabel(conflict.reason) }}
                    </TableCell>
                    <TableCell class="whitespace-nowrap text-sm">
                      {{ formatDateTime(conflict.createTime, locale) }}
                    </TableCell>
                  </TableRow>
                </TableBody>
              </Table>

              <TablePager
                v-model:page-size="pageSize"
                :has-previous="hasPrevious"
                :has-next="hasNext"
                :disabled="isLoading"
                @previous="goPrevious"
                @next="goNext"
              />
            </div>
          </PageState>
        </div>
      </CollapsibleContent>
    </Card>
  </Collapsible>
</template>

<script setup lang="ts">
import { AlertTriangle, ChevronDown, RefreshCcw } from "lucide-vue-next";
import { computed, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { listImIdentityConflictsPage } from "@/api/im-account";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import TablePager from "@/components/common/TablePager.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { usePagedFetch } from "@/composables/usePagedFetch";
import type { ImIdentityConflict } from "@/types/proto-es/v1/im_account_service_pb";
import type { User } from "@/types/proto-es/v1/user_service_pb";
import { formatDateTime } from "@/utils/datetime";
import {
  imIdentityConflictKindKey,
  imIdentityConflictKindVariant,
  imIdentityConflictReasonKey,
} from "@/utils/imAccount";

const props = withDefaults(
  defineProps<{
    /** The workspace user list, for naming the conflict's principal. */
    users?: User[];
  }>(),
  { users: () => [] }
);

const { t, locale } = useI18n();
const { formatError } = useErrorMessage();

const open = ref(false);
const loaded = ref(false);
const pageSize = ref(50);
const error = ref("");

const usersByName = computed(
  () => new Map(props.users.map((user) => [user.name, user]))
);

const {
  items: conflicts,
  isLoading,
  hasNext,
  hasPrevious,
  reset,
  refresh,
  goNext,
  goPrevious,
} = usePagedFetch<ImIdentityConflict>({
  fetchPage: async (pageToken, signal) => {
    error.value = "";
    const page = await listImIdentityConflictsPage({
      pageSize: pageSize.value,
      pageToken,
      signal,
    });
    return {
      items: page.conflicts,
      nextPageToken: page.nextPageToken,
    };
  },
  onError: (err) => {
    error.value = formatError(
      err,
      "userManagement.imIdentityConflicts.fetchError"
    );
  },
});

watch(open, (value) => {
  if (value && !loaded.value) {
    loaded.value = true;
    void reset();
  }
});

watch(pageSize, () => {
  if (loaded.value) {
    void reset();
  }
});

function userLabel(principal: string): string {
  if (!principal) {
    return "—";
  }
  const user = usersByName.value.get(principal);
  return user?.title || user?.email || principal;
}

function reasonLabel(reason: string): string {
  if (!reason.trim()) {
    return "—";
  }
  const key = imIdentityConflictReasonKey(reason);
  return key ? t(key) : reason;
}

function hasLegacyDetails(conflict: ImIdentityConflict): boolean {
  return Boolean(
    conflict.legacyIdentity || conflict.tenantKey || conflict.unionId
  );
}
</script>
