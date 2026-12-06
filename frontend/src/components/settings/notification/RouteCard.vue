<template>
    <Card>
      <CardHeader class="flex flex-row flex-wrap items-start justify-between gap-3 border-b">
        <div class="space-y-1">
          <CardTitle class="text-base">
            {{ t("notificationSettings.routes") }}
          </CardTitle>
          <CardDescription>
            {{ t("notificationSettings.routesDescription") }}
          </CardDescription>
        </div>
        <Button
          size="sm"
          :disabled="!canUpdate"
          @click="emit('create')"
        >
          <Plus class="mr-1.5 h-4 w-4" />
          {{ t("notificationSettings.newRoute") }}
        </Button>
      </CardHeader>
      <CardContent class="pt-4">
        <p
          v-if="!canGetSettings"
          class="px-4 py-6 text-center text-sm text-muted-foreground"
        >
          {{ t("notificationSettings.routesReadOnly") }}
        </p>
        <PageState
          v-else
          :loading="loading"
        >
          <div
            v-if="routes.length === 0"
            class="px-4 py-10 text-center"
          >
            <p class="text-sm font-medium">
              {{ t("notificationSettings.emptyRoutesTitle") }}
            </p>
            <p class="mt-1 text-sm text-muted-foreground">
              {{ t("notificationSettings.emptyRoutesDescription") }}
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
                  <TableHead>{{ t("notificationSettings.status") }}</TableHead>
                  <TableHead>{{ t("notificationSettings.routeMatch") }}</TableHead>
                  <TableHead>{{ t("notificationSettings.routeChannels") }}</TableHead>
                  <TableHead class="text-right">
                    {{ t("common.actions") }}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow
                  v-for="route in routes"
                  :key="route.name"
                >
                  <TableCell class="font-medium">
                    {{ route.displayName }}
                  </TableCell>
                  <TableCell>
                    <Badge
                      :variant="route.enabled ? 'default' : 'secondary'"
                      class="font-normal"
                    >
                      {{
                        route.enabled
                          ? t("notificationSettings.enabled")
                          : t("notificationSettings.disabled")
                      }}
                    </Badge>
                  </TableCell>
                  <TableCell class="text-xs text-muted-foreground">
                    {{ routeMatchLabel(route) }}
                  </TableCell>
                  <TableCell class="text-xs text-muted-foreground">
                    {{ routeChannelsLabel(route) }}
                  </TableCell>
                  <TableCell class="text-right">
                    <div class="flex justify-end gap-1">
                      <Button
                        variant="ghost"
                        size="sm"
                        :disabled="!canUpdate"
                        @click="emit('edit', route)"
                      >
                        {{ t("common.edit") }}
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        class="text-destructive"
                        :disabled="!canUpdate"
                        @click="emit('delete', route)"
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
import { Plus } from "lucide-vue-next";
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
import {
  type NotificationChannel,
  type NotificationRoute,
  type NotificationRouteMatch,
  NotificationSeverity,
} from "@/types/proto-es/v1/notification_service_pb";
import type { User } from "@/types/proto-es/v1/user_service_pb";
import { eventTypeLabel, severityLabel } from "@/utils/notificationLabels";

/**
 * The routing rules card: the owner and team rules that select extra channels
 * for the events they match. The page owns the list and runs the requests; this
 * card renders the rows and reports the intent.
 */
const props = defineProps<{
  routes: NotificationRoute[];
  loading: boolean;
  channels: NotificationChannel[];
  /** Route targets and owner labels are resolved from these two lists. */
  users: User[];
  canUpdate: boolean;
  canGetSettings: boolean;
}>();

const emit = defineEmits<{
  create: [];
  edit: [route: NotificationRoute];
  delete: [route: NotificationRoute];
}>();

const { t } = useI18n();
const listSeparator = computed(() => t("common.listSeparator"));

function userLabel(name: string): string {
  return props.users.find((user) => user.name === name)?.email ?? name;
}

function audienceLabel(match?: NotificationRouteMatch): string {
  const owners = match?.owners ?? [];
  const routeGroups = match?.groups ?? [];
  if (owners.length === 0 && routeGroups.length === 0) {
    return t("notificationSettings.matchAnyAudience");
  }
  return [...owners.map((name) => userLabel(name)), ...routeGroups].join(
    listSeparator.value
  );
}

function routeMatchLabel(route: NotificationRoute): string {
  const match = route.match;
  const types = match?.eventTypes.length
    ? match.eventTypes
        .map((value) => eventTypeLabel(value, t))
        .join(listSeparator.value)
    : t("notificationSettings.allEvents");
  const severity = severityLabel(
    match?.minSeverity ?? NotificationSeverity.UNSPECIFIED,
    t
  );
  return `${types} · ${severity} · ${audienceLabel(match)}`;
}

function channelDisplayName(name: string): string {
  return (
    props.channels.find((channel) => channel.name === name)?.displayName ?? name
  );
}

function routeChannelsLabel(route: NotificationRoute): string {
  if (route.channels.length === 0) {
    return t("notificationSettings.noChannels");
  }
  return route.channels
    .map((name) => channelDisplayName(name))
    .join(listSeparator.value);
}
</script>
