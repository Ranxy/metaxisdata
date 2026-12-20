<template>
    <Card>
      <CardHeader class="flex flex-row flex-wrap items-start justify-between gap-3 border-b">
        <div class="space-y-1">
          <CardTitle class="text-base">
            {{ t("notificationSettings.deliveries") }}
          </CardTitle>
          <CardDescription>
            {{ t("notificationSettings.deliveriesDescription") }}
          </CardDescription>
        </div>
        <div class="flex items-center gap-2">
          <Select
            :model-value="filter"
            @update:model-value="onDeliveryFilter"
          >
            <SelectTrigger
              class="h-8 w-44"
              :aria-label="t('notificationSettings.stateFilterLabel')"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">
                {{ t("notificationSettings.allStates") }}
              </SelectItem>
              <SelectItem value="dead">
                {{ t("notificationSettings.stateDead") }}
              </SelectItem>
              <SelectItem value="pending">
                {{ t("notificationSettings.statePending") }}
              </SelectItem>
              <SelectItem value="sending">
                {{ t("notificationSettings.stateSending") }}
              </SelectItem>
              <SelectItem value="sent">
                {{ t("notificationSettings.stateSent") }}
              </SelectItem>
            </SelectContent>
          </Select>
          <Button
            variant="outline"
            size="sm"
            :disabled="loading"
            @click="emit('refresh')"
          >
            <RefreshCcw class="mr-1.5 h-4 w-4" />
            {{ t("common.refresh") }}
          </Button>
        </div>
      </CardHeader>
      <CardContent class="pt-4">
        <PageState :loading="loading">
          <div
            v-if="deliveries.length === 0"
            class="px-4 py-10 text-center"
          >
            <p class="text-sm font-medium">
              {{
                filter === "all"
                  ? t("notificationSettings.noDeliveriesTitle")
                  : t("notificationSettings.noDeliveriesFilteredTitle")
              }}
            </p>
            <p class="mt-1 text-sm text-muted-foreground">
              {{
                filter === "all"
                  ? t("notificationSettings.noDeliveriesDescription")
                  : t("notificationSettings.noDeliveriesFilteredDescription")
              }}
            </p>
          </div>
          <div
            v-else
            class="rounded-md border"
          >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{{ t("notificationSettings.deliveryTime") }}</TableHead>
                <TableHead>{{ t("notificationSettings.channel") }}</TableHead>
                <TableHead>{{ t("notificationSettings.event") }}</TableHead>
                <TableHead>{{ t("notificationSettings.status") }}</TableHead>
                <TableHead>{{ t("notificationSettings.attempts") }}</TableHead>
                <TableHead>{{ t("notificationSettings.nextAttempt") }}</TableHead>
                <TableHead>{{ t("notificationSettings.lastError") }}</TableHead>
                <TableHead class="text-right">
                  {{ t("common.actions") }}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow
                v-for="delivery in deliveries"
                :key="delivery.name"
              >
                <TableCell class="whitespace-nowrap text-xs text-muted-foreground">
                  {{ formatDateTime(delivery.createTime, locale) }}
                </TableCell>
                <TableCell class="text-xs">
                  {{ delivery.channelName || "—" }}
                </TableCell>
                <TableCell class="whitespace-nowrap text-xs">
                  {{ eventTypeLabel(delivery.eventType, t) }}
                </TableCell>
                <TableCell>
                  <Badge
                    :variant="deliveryStateVariant(delivery.state)"
                    class="font-normal"
                  >
                    {{ deliveryStateLabel(delivery.state, t) }}
                  </Badge>
                </TableCell>
                <TableCell class="text-xs">
                  {{ delivery.attempts }}
                </TableCell>
                <TableCell class="whitespace-nowrap text-xs text-muted-foreground">
                  {{
                    delivery.nextAttemptTime
                      ? formatDateTime(delivery.nextAttemptTime, locale)
                      : "—"
                  }}
                </TableCell>
                <TableCell
                  class="max-w-[22rem] truncate text-xs text-muted-foreground"
                  :title="delivery.lastError"
                >
                  {{ delivery.lastError || "—" }}
                </TableCell>
                <TableCell class="text-right">
                  <Button
                    v-if="delivery.state === NotificationDeliveryState.DEAD"
                    variant="ghost"
                    size="sm"
                    :disabled="!canUpdate"
                    @click="emit('retry', delivery)"
                  >
                    {{ t("notificationSettings.retry") }}
                  </Button>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
          </div>
        </PageState>
        <div
          v-if="nextToken"
          class="mt-3 flex justify-center"
        >
          <Button
            variant="outline"
            size="sm"
            :disabled="loading"
            @click="emit('load-more')"
          >
            {{ t("notificationSettings.loadMore") }}
          </Button>
        </div>
      </CardContent>
    </Card>
</template>

<script setup lang="ts">
import { RefreshCcw } from "lucide-vue-next";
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
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  type NotificationDelivery,
  NotificationDeliveryState,
} from "@/types/proto-es/v1/notification_service_pb";
import { formatDateTime } from "@/utils/datetime";
import {
  deliveryStateLabel,
  deliveryStateVariant,
  eventTypeLabel,
} from "@/utils/notificationLabels";

/**
 * The deliveries card: what was queued, what was sent and what is stuck. The
 * page owns the paged list and runs the requests; this card renders the rows
 * and reports the intent.
 */
defineProps<{
  deliveries: NotificationDelivery[];
  loading: boolean;
  filter: "all" | "pending" | "sending" | "dead" | "sent";
  /** The cursor for one more page, or the empty string on the last page. */
  nextToken: string;
  canUpdate: boolean;
}>();

const emit = defineEmits<{
  filter: [value: string];
  refresh: [];
  retry: [delivery: NotificationDelivery];
  "load-more": [];
}>();

const { t, locale } = useI18n();

function onDeliveryFilter(value: unknown) {
  emit("filter", String(value));
}
</script>
