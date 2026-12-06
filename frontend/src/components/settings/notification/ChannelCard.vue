<template>
    <Card>
      <CardHeader class="flex flex-row flex-wrap items-start justify-between gap-3 border-b">
        <div class="space-y-1">
          <CardTitle class="text-base">
            {{ t("notificationSettings.channels") }}
          </CardTitle>
          <CardDescription>
            {{ t("notificationSettings.channelsDescription") }}
          </CardDescription>
        </div>
        <Button
          size="sm"
          :disabled="!canUpdate"
          @click="emit('create')"
        >
          <Plus class="mr-1.5 h-4 w-4" />
          {{ t("notificationSettings.newChannel") }}
        </Button>
      </CardHeader>
      <CardContent class="pt-4">
        <PageState :loading="loading">
          <div
            v-if="channels.length === 0"
            class="px-4 py-10 text-center"
          >
            <p class="text-sm font-medium">
              {{ t("notificationSettings.emptyTitle") }}
            </p>
            <p class="mt-1 text-sm text-muted-foreground">
              {{ t("notificationSettings.emptyDescription") }}
            </p>
          </div>
          <div
            v-else
            class="rounded-md border"
          >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{{ t("notificationSettings.name") }}</TableHead>
                <TableHead>{{ t("notificationSettings.kind") }}</TableHead>
                <TableHead>{{ t("notificationSettings.subscription") }}</TableHead>
                <TableHead>{{ t("notificationSettings.status") }}</TableHead>
                <TableHead class="text-right">
                  {{ t("common.actions") }}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow
                v-for="channel in channels"
                :key="channel.name"
              >
                <TableCell class="font-medium">
                  {{ channel.displayName }}
                </TableCell>
                <TableCell>
                  {{ channelKindLabel(channel.kind, t) }}
                </TableCell>
                <TableCell class="text-xs text-muted-foreground">
                  {{ subscriptionLabel(channel, t, listSeparator) }}
                </TableCell>
                <TableCell>
                  <Badge
                    :variant="channel.enabled ? 'default' : 'secondary'"
                    class="font-normal"
                  >
                    {{
                      channel.enabled
                        ? t("notificationSettings.enabled")
                        : t("notificationSettings.disabled")
                    }}
                  </Badge>
                </TableCell>
                <TableCell class="text-right">
                  <div class="flex justify-end gap-1">
                    <Button
                      variant="ghost"
                      size="sm"
                      :disabled="!canUpdate || testing === channel.name"
                      @click="emit('test', channel)"
                    >
                      <Loader2
                        v-if="testing === channel.name"
                        class="mr-1 h-4 w-4 animate-spin"
                      />
                      {{ t("notificationSettings.test") }}
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      :disabled="!canUpdate"
                      @click="emit('edit', channel)"
                    >
                      {{ t("common.edit") }}
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      class="text-destructive"
                      :disabled="!canUpdate"
                      @click="emit('delete', channel)"
                    >
                      {{ t("common.delete") }}
                    </Button>
                  </div>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
          </div>
        </PageState>
      </CardContent>
    </Card>
</template>

<script setup lang="ts">
import { Loader2, Plus } from "lucide-vue-next";
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import PageState from "@/components/common/PageState.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import type { NotificationChannel } from "@/types/proto-es/v1/notification_service_pb";
import {
  channelKindLabel,
  subscriptionLabel,
} from "@/utils/notificationLabels";

/**
 * The channels card: one row per destination with its subscription, status and
 * the actions an administrator takes on it. The page owns the list and runs the
 * requests; this card renders the rows and reports the intent.
 */
defineProps<{
  channels: NotificationChannel[];
  loading: boolean;
  /** The channel whose test request is in flight, if any. */
  testing: string;
  canUpdate: boolean;
}>();

const emit = defineEmits<{
  create: [];
  test: [channel: NotificationChannel];
  edit: [channel: NotificationChannel];
  delete: [channel: NotificationChannel];
}>();

const { t } = useI18n();
const listSeparator = computed(() => t("common.listSeparator"));
</script>
