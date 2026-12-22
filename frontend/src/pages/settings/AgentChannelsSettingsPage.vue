<template>
  <div class="space-y-4">
    <PageHeader
      :title="t('agentChannelsSettings.title')"
      :description="t('agentChannelsSettings.description')"
    >
      <template #actions>
        <Button
          :disabled="loading"
          @click="openCreate"
        >
          <Plus class="mr-2 h-4 w-4" />
          {{ t("agentChannelsSettings.create") }}
        </Button>
        <Button
          variant="outline"
          :disabled="loading"
          @click="load"
        >
          <RefreshCcw
            class="mr-2 h-4 w-4"
            :class="{ 'animate-spin': loading }"
          />
          {{ t("common.refresh") }}
        </Button>
      </template>
    </PageHeader>

    <Alert
      v-if="error"
      variant="destructive"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertDescription class="break-words">{{ error }}</AlertDescription>
    </Alert>

    <Card>
      <CardHeader>
        <CardTitle>{{ t("agentChannelsSettings.workspaceTitle") }}</CardTitle>
        <CardDescription>{{ t("agentChannelsSettings.workspaceHint") }}</CardDescription>
      </CardHeader>
      <CardContent class="space-y-4">
        <div class="flex items-start gap-3">
          <Checkbox
            id="agent-im-enabled"
            :checked="dataQuality.qualityAgentImEnabled"
            :disabled="!canManage || savingSwitch"
            @update:checked="saveSwitch('im', $event === true)"
          />
          <div>
            <Label for="agent-im-enabled">{{ t("agentChannelsSettings.imEnabled") }}</Label>
            <p class="text-sm text-muted-foreground">
              {{ t("agentChannelsSettings.imEnabledHint") }}
            </p>
          </div>
        </div>
        <div class="flex items-start gap-3">
          <Checkbox
            id="agent-guest-read-only"
            :checked="dataQuality.imGuestReadOnly"
            :disabled="!canManage || savingSwitch"
            @update:checked="saveSwitch('guest', $event === true)"
          />
          <div>
            <Label for="agent-guest-read-only">{{ t("agentChannelsSettings.guestEnabled") }}</Label>
            <p class="text-sm text-muted-foreground">
              {{ t("agentChannelsSettings.guestEnabledHint") }}
            </p>
          </div>
        </div>
        <p class="text-xs text-muted-foreground">
          {{ t("agentChannelsSettings.separateFromAlerts") }}
        </p>
      </CardContent>
    </Card>

    <Card>
      <CardHeader>
        <CardTitle>{{ t("agentChannelsSettings.retentionTitle") }}</CardTitle>
        <CardDescription>{{ t("agentChannelsSettings.retentionHint") }}</CardDescription>
      </CardHeader>
      <CardContent class="space-y-4">
        <div class="grid gap-4 sm:grid-cols-3">
          <div class="space-y-1">
            <Label for="agent-room-retention">{{ t("agentChannelsSettings.retentionRoom") }}</Label>
            <Input
              id="agent-room-retention"
              v-model="retention.room"
              type="number"
              min="0"
              max="3650"
              :disabled="!canManage || savingRetention"
            />
            <p class="text-xs text-muted-foreground">
              {{ t("agentChannelsSettings.retentionRoomHint") }}
            </p>
          </div>
          <div class="space-y-1">
            <Label for="agent-event-retention">{{ t("agentChannelsSettings.retentionEvent") }}</Label>
            <Input
              id="agent-event-retention"
              v-model="retention.event"
              type="number"
              min="0"
              max="3650"
              :disabled="!canManage || savingRetention"
            />
            <p class="text-xs text-muted-foreground">
              {{ t("agentChannelsSettings.retentionEventHint") }}
            </p>
          </div>
          <div class="space-y-1">
            <Label for="agent-outbound-retention">{{ t("agentChannelsSettings.retentionOutbound") }}</Label>
            <Input
              id="agent-outbound-retention"
              v-model="retention.outbound"
              type="number"
              min="0"
              max="3650"
              :disabled="!canManage || savingRetention"
            />
            <p class="text-xs text-muted-foreground">
              {{ t("agentChannelsSettings.retentionOutboundHint") }}
            </p>
          </div>
        </div>
        <Alert v-if="retentionError">
          <AlertTriangle class="h-4 w-4" />
          <AlertDescription>{{ retentionError }}</AlertDescription>
        </Alert>
        <div class="flex justify-end">
          <Button
            :disabled="!canManage || savingRetention"
            @click="saveRetention"
          >
            {{ t("agentChannelsSettings.retentionSave") }}
          </Button>
        </div>
      </CardContent>
    </Card>

    <Card>
      <CardHeader>
        <CardTitle>{{ t("agentChannelsSettings.listTitle") }}</CardTitle>
        <CardDescription>{{ t("agentChannelsSettings.listHint") }}</CardDescription>
      </CardHeader>
      <CardContent>
        <PageState :loading="loading">
          <div
            v-if="channels.length === 0"
            class="rounded-lg border border-dashed p-8 text-center"
          >
            <p class="font-medium">{{ t("agentChannelsSettings.emptyTitle") }}</p>
            <p class="mt-1 text-sm text-muted-foreground">
              {{ t("agentChannelsSettings.emptyDescription") }}
            </p>
          </div>
          <Table v-else>
            <TableHeader>
              <TableRow>
                <TableHead>{{ t("agentChannelsSettings.columnApp") }}</TableHead>
                <TableHead>{{ t("agentChannelsSettings.columnBot") }}</TableHead>
                <TableHead>{{ t("agentChannelsSettings.columnAgent") }}</TableHead>
                <TableHead>{{ t("agentChannelsSettings.columnStatus") }}</TableHead>
                <TableHead class="text-right">{{ t("common.actions") }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow
                v-for="channel in channels"
                :key="channel.name"
              >
                <TableCell>
                  <div class="flex flex-col">
                    <span class="font-medium">{{ channel.displayName || channel.name }}</span>
                    <span class="text-xs text-muted-foreground">{{ channel.appId }}</span>
                    <span
                      v-if="channel.lastError"
                      class="text-xs text-destructive"
                    >{{ channel.lastError }}</span>
                  </div>
                </TableCell>
                <TableCell>
                  <div class="flex flex-col">
                    <span>{{ channel.botName || "—" }}</span>
                    <span class="text-xs text-muted-foreground">{{ channel.botOpenId || "" }}</span>
                  </div>
                </TableCell>
                <TableCell>
                  <span v-if="channel.agent">
                    {{ agentLabel(channel.agent) }}
                  </span>
                  <span
                    v-else
                    class="text-muted-foreground"
                  >{{ t("agentChannelsSettings.unboundLabel") }}</span>
                </TableCell>
                <TableCell>
                  <Badge :variant="channel.status === QualityAgentChannelStatus.ENABLED ? 'default' : 'secondary'">
                    {{
                      channel.status === QualityAgentChannelStatus.ENABLED
                        ? t("agentChannelsSettings.statusEnabled")
                        : t("agentChannelsSettings.statusDisabled")
                    }}
                  </Badge>
                </TableCell>
                <TableCell class="text-right">
                  <div class="flex flex-wrap justify-end gap-1">
                    <Button
                      variant="ghost"
                      size="sm"
                      :disabled="busyChannel === channel.name"
                      @click="test(channel)"
                    >
                      {{ t("agentChannelsSettings.actionTest") }}
                    </Button>
                    <Button
                      v-if="channel.status !== QualityAgentChannelStatus.ENABLED"
                      variant="ghost"
                      size="sm"
                      :disabled="busyChannel === channel.name"
                      @click="setStatus(channel, QualityAgentChannelStatus.ENABLED)"
                    >
                      {{ t("agentChannelsSettings.actionEnable") }}
                    </Button>
                    <Button
                      v-else
                      variant="ghost"
                      size="sm"
                      :disabled="busyChannel === channel.name"
                      @click="setStatus(channel, QualityAgentChannelStatus.DISABLED)"
                    >
                      {{ t("agentChannelsSettings.actionDisable") }}
                    </Button>
                    <Button
                      v-if="!channel.agent"
                      variant="ghost"
                      size="sm"
                      @click="openBind(channel)"
                    >
                      {{ t("agentChannelsSettings.actionBind") }}
                    </Button>
                    <Button
                      v-else
                      variant="ghost"
                      size="sm"
                      :disabled="busyChannel === channel.name"
                      @click="openUnbind(channel)"
                    >
                      {{ t("agentChannelsSettings.actionUnbind") }}
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      @click="openEdit(channel)"
                    >
                      {{ t("agentChannelsSettings.actionEdit") }}
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      class="text-destructive"
                      :disabled="busyChannel === channel.name"
                      @click="openDelete(channel)"
                    >
                      {{ t("agentChannelsSettings.actionDelete") }}
                    </Button>
                  </div>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </PageState>
      </CardContent>
    </Card>

    <Dialog
      :open="formOpen"
      @update:open="formOpen = $event"
    >
      <DialogContent class="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>
            {{ editingChannel ? t("agentChannelsSettings.editTitle") : t("agentChannelsSettings.createTitle") }}
          </DialogTitle>
          <DialogDescription>
            {{ editingChannel ? t("agentChannelsSettings.editDescription") : t("agentChannelsSettings.createDescription") }}
          </DialogDescription>
        </DialogHeader>
        <div class="space-y-3">
          <div class="space-y-1">
            <Label for="channel-display-name">{{ t("agentChannelsSettings.name") }}</Label>
            <Input
              id="channel-display-name"
              v-model="form.displayName"
              maxlength="200"
            />
          </div>
          <div class="space-y-1">
            <Label for="channel-app-id">{{ t("agentChannelsSettings.appId") }}</Label>
            <Input
              id="channel-app-id"
              v-model="form.appId"
              maxlength="200"
            />
          </div>
          <div class="space-y-1">
            <Label for="channel-app-secret">{{ t("agentChannelsSettings.appSecret") }}</Label>
            <Input
              id="channel-app-secret"
              v-model="form.appSecret"
              type="password"
              autocomplete="new-password"
              maxlength="512"
              :placeholder="editingChannel ? t('agentChannelsSettings.secretKeep') : ''"
            />
            <p class="text-xs text-muted-foreground">
              {{ editingChannel ? t("agentChannelsSettings.secretEditHint") : t("agentChannelsSettings.secretCreateHint") }}
            </p>
          </div>
          <Alert v-if="formError">
            <AlertTriangle class="h-4 w-4" />
            <AlertDescription>{{ formError }}</AlertDescription>
          </Alert>
        </div>
        <div class="flex justify-end gap-2">
          <Button
            variant="outline"
            @click="formOpen = false"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            :disabled="savingForm"
            @click="submitForm"
          >
            {{ t("common.save") }}
          </Button>
        </div>
      </DialogContent>
    </Dialog>

    <Dialog
      :open="bindOpen"
      @update:open="bindOpen = $event"
    >
      <DialogContent class="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{{ t("agentChannelsSettings.bindTitle") }}</DialogTitle>
          <DialogDescription>{{ t("agentChannelsSettings.bindDescription") }}</DialogDescription>
        </DialogHeader>
        <div class="space-y-2">
          <Label for="channel-bind-agent">{{ t("agentChannelsSettings.bindAgent") }}</Label>
          <Select v-model="bindAgent">
            <SelectTrigger id="channel-bind-agent">
              <SelectValue :placeholder="t('agentChannelsSettings.bindAgentPlaceholder')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem
                v-for="agent in agents"
                :key="agent.name"
                :value="agent.name"
              >
                {{ agent.displayName }}
              </SelectItem>
            </SelectContent>
          </Select>
          <Alert v-if="bindError">
            <AlertTriangle class="h-4 w-4" />
            <AlertDescription>{{ bindError }}</AlertDescription>
          </Alert>
        </div>
        <div class="flex justify-end gap-2">
          <Button
            variant="outline"
            @click="bindOpen = false"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            :disabled="!bindAgent || binding"
            @click="bind"
          >
            {{ t("agentChannelsSettings.actionBind") }}
          </Button>
        </div>
      </DialogContent>
    </Dialog>

    <Dialog
      :open="confirmOpen"
      @update:open="confirmOpen = $event"
    >
      <DialogContent class="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{{ confirmTitle }}</DialogTitle>
          <DialogDescription>{{ confirmDescription }}</DialogDescription>
        </DialogHeader>
        <div class="flex justify-end gap-2">
          <Button
            variant="outline"
            @click="confirmOpen = false"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            variant="destructive"
            :disabled="busyChannel === confirmChannel?.name"
            @click="confirmAction"
          >
            {{ confirmButton }}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  </div>
</template>

<script setup lang="ts">
import { create } from "@bufbuild/protobuf";
import { AlertTriangle, Plus, RefreshCcw } from "lucide-vue-next";
import { computed, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  bindQualityAgentChannel,
  createQualityAgentChannel,
  deleteQualityAgentChannel,
  listQualityAgentChannels,
  QualityAgentChannelSchema,
  QualityAgentChannelStatus,
  testQualityAgentChannel,
  unbindQualityAgentChannel,
  updateQualityAgentChannel,
} from "@/api/agent-channel";
import { listQualityAgents } from "@/api/data-quality";
import {
  getWorkspaceProfileSetting,
  updateDataQualitySetting,
} from "@/api/setting";
import PageState from "@/components/common/PageState.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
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
import { useErrorMessage } from "@/composables/useErrorHandler";
import { notify } from "@/lib/notify";
import { useAuthStore } from "@/store/modules/auth";
import type { QualityAgentChannel } from "@/types/proto-es/v1/agent_channel_service_pb";
import type { QualityAgent } from "@/types/proto-es/v1/data_quality_service_pb";
import type { DataQualitySetting } from "@/types/proto-es/v1/setting_service_pb";
import { DataQualitySettingSchema } from "@/types/proto-es/v1/setting_service_pb";

const { t } = useI18n();
const { formatError } = useErrorMessage();
const authStore = useAuthStore();
const canManage = computed(() =>
  authStore.hasPermission("metaxisdata.dataQuality.agents.manage")
);

const loading = ref(true);
const error = ref("");
const channels = ref<QualityAgentChannel[]>([]);
const agents = ref<QualityAgent[]>([]);
const dataQuality = ref<DataQualitySetting>(
  create(DataQualitySettingSchema, {})
);
const savingSwitch = ref(false);
const busyChannel = ref("");
const retention = ref({
  room: 0 as number | string,
  event: 0 as number | string,
  outbound: 0 as number | string,
});
const savingRetention = ref(false);
const retentionError = ref("");

const formOpen = ref(false);
const editingChannel = ref<QualityAgentChannel>();
const form = ref({ displayName: "", appId: "", appSecret: "" });
const formError = ref("");
const savingForm = ref(false);

const bindOpen = ref(false);
const bindChannel = ref<QualityAgentChannel>();
const bindAgent = ref("");
const bindError = ref("");
const binding = ref(false);

const confirmOpen = ref(false);
const confirmChannel = ref<QualityAgentChannel>();
const confirmKind = ref<"unbind" | "delete">("unbind");
const confirmTitle = computed(() =>
  confirmKind.value === "unbind"
    ? t("agentChannelsSettings.unbindTitle")
    : t("agentChannelsSettings.deleteTitle")
);
const confirmDescription = computed(() =>
  confirmKind.value === "unbind"
    ? t("agentChannelsSettings.unbindDescription")
    : t("agentChannelsSettings.deleteDescription")
);
const confirmButton = computed(() =>
  confirmKind.value === "unbind"
    ? t("agentChannelsSettings.actionUnbind")
    : t("agentChannelsSettings.actionDelete")
);

async function load() {
  loading.value = true;
  error.value = "";
  try {
    const [setting, channelList, agentList] = await Promise.all([
      getWorkspaceProfileSetting(),
      listQualityAgentChannels(),
      listQualityAgents(),
    ]);
    dataQuality.value =
      setting.dataQuality ?? create(DataQualitySettingSchema, {});
    retention.value = {
      room: dataQuality.value.qualityAgentRoomRetentionDays,
      event: dataQuality.value.qualityAgentEventRetentionDays,
      outbound: dataQuality.value.qualityAgentOutboundRetentionDays,
    };
    channels.value = channelList;
    agents.value = agentList;
  } catch (err) {
    error.value = formatError(err);
  } finally {
    loading.value = false;
  }
}

async function saveSwitch(kind: "im" | "guest", value: boolean) {
  savingSwitch.value = true;
  try {
    const next = create(DataQualitySettingSchema, { ...dataQuality.value });
    if (kind === "im") {
      next.qualityAgentImEnabled = value;
    } else {
      next.imGuestReadOnly = value;
      // Keep the legacy field in step while older clients still read it.
      next.feishuGuestReadOnly = value;
    }
    const updated = await updateDataQualitySetting(next);
    dataQuality.value = updated.dataQuality ?? next;
    notify.success(t("agentChannelsSettings.saved"));
  } catch (err) {
    notify.error(formatError(err));
  } finally {
    savingSwitch.value = false;
  }
}

/** Parse one retention input: blank means the server default (0); whole days only. */
function parseRetentionDays(value: number | string): number | undefined {
  const raw = typeof value === "string" ? value.trim() : String(value);
  if (raw === "") {
    return 0;
  }
  if (!/^\d+$/.test(raw)) {
    return undefined;
  }
  const days = Number(raw);
  return days <= 3650 ? days : undefined;
}

async function saveRetention() {
  retentionError.value = "";
  const room = parseRetentionDays(retention.value.room);
  const event = parseRetentionDays(retention.value.event);
  const outbound = parseRetentionDays(retention.value.outbound);
  if (room === undefined || event === undefined || outbound === undefined) {
    retentionError.value = t("agentChannelsSettings.retentionInvalid");
    return;
  }
  savingRetention.value = true;
  try {
    const next = create(DataQualitySettingSchema, {
      ...dataQuality.value,
      qualityAgentRoomRetentionDays: room,
      qualityAgentEventRetentionDays: event,
      qualityAgentOutboundRetentionDays: outbound,
    });
    const updated = await updateDataQualitySetting(next);
    dataQuality.value = updated.dataQuality ?? next;
    retention.value = {
      room: dataQuality.value.qualityAgentRoomRetentionDays,
      event: dataQuality.value.qualityAgentEventRetentionDays,
      outbound: dataQuality.value.qualityAgentOutboundRetentionDays,
    };
    notify.success(t("agentChannelsSettings.saved"));
  } catch (err) {
    retentionError.value = formatError(err);
  } finally {
    savingRetention.value = false;
  }
}

function agentLabel(name: string): string {
  return agents.value.find((agent) => agent.name === name)?.displayName ?? name;
}

function openCreate() {
  editingChannel.value = undefined;
  form.value = { displayName: "", appId: "", appSecret: "" };
  formError.value = "";
  formOpen.value = true;
}

function openEdit(channel: QualityAgentChannel) {
  editingChannel.value = channel;
  form.value = {
    displayName: channel.displayName,
    appId: channel.appId,
    appSecret: "",
  };
  formError.value = "";
  formOpen.value = true;
}

async function submitForm() {
  formError.value = "";
  if (editingChannel.value) {
    if (
      form.value.appId !== editingChannel.value.appId &&
      !form.value.appSecret
    ) {
      formError.value = t("agentChannelsSettings.secretRequiredForAppChange");
      return;
    }
  }
  savingForm.value = true;
  try {
    if (editingChannel.value) {
      const next = create(QualityAgentChannelSchema, {
        ...editingChannel.value,
        displayName: form.value.displayName.trim(),
        appId: form.value.appId.trim(),
      });
      const paths = ["display_name", "app_id"];
      if (form.value.appSecret) {
        paths.push("app_secret");
      }
      await updateQualityAgentChannel({
        channel: next,
        paths,
        appSecret: form.value.appSecret || undefined,
      });
      notify.success(t("agentChannelsSettings.updated"));
    } else {
      await createQualityAgentChannel({
        displayName: form.value.displayName.trim(),
        appId: form.value.appId.trim(),
        appSecret: form.value.appSecret,
      });
      notify.success(t("agentChannelsSettings.created"));
    }
    formOpen.value = false;
    await load();
  } catch (err) {
    formError.value = formatError(err);
  } finally {
    savingForm.value = false;
  }
}

async function test(channel: QualityAgentChannel) {
  busyChannel.value = channel.name;
  try {
    await testQualityAgentChannel(channel.name);
    notify.success(t("agentChannelsSettings.tested"));
    await load();
  } catch (err) {
    notify.error(formatError(err));
    await load();
  } finally {
    busyChannel.value = "";
  }
}

async function setStatus(
  channel: QualityAgentChannel,
  status: QualityAgentChannelStatus
) {
  busyChannel.value = channel.name;
  try {
    const next = create(QualityAgentChannelSchema, { ...channel, status });
    await updateQualityAgentChannel({ channel: next, paths: ["status"] });
    notify.success(t("agentChannelsSettings.saved"));
    await load();
  } catch (err) {
    notify.error(formatError(err));
  } finally {
    busyChannel.value = "";
  }
}

function openBind(channel: QualityAgentChannel) {
  bindChannel.value = channel;
  bindAgent.value = agents.value[0]?.name ?? "";
  bindError.value = "";
  bindOpen.value = true;
}

async function bind() {
  if (!bindChannel.value || !bindAgent.value) {
    return;
  }
  binding.value = true;
  bindError.value = "";
  try {
    await bindQualityAgentChannel(bindChannel.value.name, bindAgent.value);
    bindOpen.value = false;
    notify.success(t("agentChannelsSettings.bound"));
    await load();
  } catch (err) {
    bindError.value = formatError(err);
  } finally {
    binding.value = false;
  }
}

function openUnbind(channel: QualityAgentChannel) {
  confirmChannel.value = channel;
  confirmKind.value = "unbind";
  confirmOpen.value = true;
}

function openDelete(channel: QualityAgentChannel) {
  confirmChannel.value = channel;
  confirmKind.value = "delete";
  confirmOpen.value = true;
}

async function confirmAction() {
  const channel = confirmChannel.value;
  if (!channel) {
    return;
  }
  busyChannel.value = channel.name;
  try {
    if (confirmKind.value === "unbind") {
      await unbindQualityAgentChannel(channel.name);
      notify.success(t("agentChannelsSettings.unbound"));
    } else {
      await deleteQualityAgentChannel(channel.name);
      notify.success(t("agentChannelsSettings.deleted"));
    }
    confirmOpen.value = false;
    await load();
  } catch (err) {
    notify.error(formatError(err));
  } finally {
    busyChannel.value = "";
  }
}

onMounted(() => {
  void load();
});
</script>
