<template>
  <div class="mx-auto flex min-h-0 w-full max-w-[1100px] flex-col gap-3">
    <QualityAgentHeader
      :agent-name="agentName"
      :agent-label="agent?.displayName || agentId"
      active="channels"
      :hint="t('qualityAgentChannels.description')"
    >
      <template #actions>
        <Button
          variant="outline"
          size="sm"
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
    </QualityAgentHeader>

    <Alert
      v-if="error"
      variant="destructive"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertDescription class="break-words">{{ error }}</AlertDescription>
    </Alert>

    <PageState :loading="loading">
      <div
        v-if="!agent"
        class="rounded-lg border border-dashed p-8 text-center"
      >
        <p class="font-medium">{{ t("qualityAgent.missingTitle") }}</p>
        <p class="mt-1 text-sm text-muted-foreground">
          {{ t("qualityAgent.missingDescription") }}
        </p>
      </div>
      <div
        v-else
        class="flex flex-col gap-4"
      >
        <Card>
          <CardHeader>
            <CardTitle>{{ t("qualityAgentChannels.channelCardTitle") }}</CardTitle>
            <CardDescription>{{ t("qualityAgentChannels.channelCardHint") }}</CardDescription>
          </CardHeader>
          <CardContent class="space-y-4">
            <div
              v-if="!boundChannel"
              class="rounded-lg border border-dashed p-6 text-center"
            >
              <p class="font-medium">{{ t("qualityAgentChannels.unboundTitle") }}</p>
              <p class="mt-1 text-sm text-muted-foreground">
                {{ t("qualityAgentChannels.unboundHint") }}
              </p>
              <Button
                v-if="canManageChannels"
                variant="outline"
                size="sm"
                class="mt-3"
                as-child
              >
                <RouterLink to="/settings/agent-channels">
                  {{ t("qualityAgentChannels.manageChannels") }}
                </RouterLink>
              </Button>
            </div>
            <template v-else>
              <div class="grid gap-3 sm:grid-cols-2">
                <div class="space-y-1">
                  <p class="text-xs text-muted-foreground">{{ t("qualityAgentChannels.app") }}</p>
                  <p class="font-medium">{{ boundChannel.displayName }}</p>
                  <p class="text-xs text-muted-foreground">{{ boundChannel.appId }}</p>
                </div>
                <div class="space-y-1">
                  <p class="text-xs text-muted-foreground">{{ t("qualityAgentChannels.bot") }}</p>
                  <p class="font-medium">{{ boundChannel.botName || "—" }}</p>
                  <p class="text-xs text-muted-foreground">{{ boundChannel.botOpenId || "—" }}</p>
                </div>
                <div class="space-y-1">
                  <p class="text-xs text-muted-foreground">{{ t("qualityAgentChannels.status") }}</p>
                  <Badge :variant="boundChannel.status === QualityAgentChannelStatus.ENABLED ? 'default' : 'secondary'">
                    {{
                      boundChannel.status === QualityAgentChannelStatus.ENABLED
                        ? t("qualityAgentChannels.statusEnabled")
                        : t("qualityAgentChannels.statusDisabled")
                    }}
                  </Badge>
                </div>
                <div class="space-y-1">
                  <p class="text-xs text-muted-foreground">{{ t("qualityAgentChannels.mode") }}</p>
                  <p class="text-sm">{{ t("qualityAgentChannels.modeOwnerDm") }}</p>
                </div>
              </div>
              <p
                v-if="boundChannel.lastError"
                class="rounded-md bg-destructive/10 px-3 py-2 text-xs text-destructive"
              >
                {{ boundChannel.lastError }}
              </p>
            </template>
          </CardContent>
        </Card>

        <Card v-if="boundChannel">
          <CardHeader>
            <CardTitle>{{ t("qualityAgentChannels.identityTitle") }}</CardTitle>
            <CardDescription>{{ t("qualityAgentChannels.identityHint") }}</CardDescription>
          </CardHeader>
          <CardContent class="space-y-3">
            <div
              v-if="boundChannel.callerLinked"
              class="flex flex-wrap items-center justify-between gap-3"
            >
              <div class="flex items-center gap-2">
                <Badge variant="default">
                  <Check class="mr-1 h-3 w-3" />
                  {{ t("qualityAgentChannels.linked") }}
                </Badge>
                <span class="text-sm">
                  {{ boundChannel.callerDisplayName || t("qualityAgentChannels.linkedFallback") }}
                </span>
              </div>
              <Button
                variant="outline"
                size="sm"
                @click="unlinkOpen = true"
              >
                {{ t("qualityAgentChannels.unlink") }}
              </Button>
            </div>
            <div
              v-else
              class="flex flex-wrap items-center justify-between gap-3"
            >
              <div class="flex items-center gap-2">
                <Badge variant="secondary">{{ t("qualityAgentChannels.notLinked") }}</Badge>
                <span class="text-sm text-muted-foreground">
                  {{ t("qualityAgentChannels.notLinkedHint") }}
                </span>
              </div>
              <Button
                size="sm"
                @click="openLinkDialog"
              >
                <Link2 class="mr-2 h-4 w-4" />
                {{ t("qualityAgentChannels.connect") }}
              </Button>
            </div>
            <p class="text-xs text-muted-foreground">
              {{ t("qualityAgentChannels.ownerDmOnly") }}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>{{ t("qualityAgentChannels.ownerTitle") }}</CardTitle>
            <CardDescription>{{ t("qualityAgentChannels.ownerHint") }}</CardDescription>
          </CardHeader>
          <CardContent class="space-y-4">
            <div class="flex flex-wrap items-center justify-between gap-3">
              <div>
                <p class="text-xs text-muted-foreground">{{ t("qualityAgentChannels.currentOwner") }}</p>
                <p class="font-medium">
                  {{ agent.ownerDisplayName || agent.owner || "—" }}
                </p>
              </div>
            </div>
            <div
              v-if="canTransfer"
              class="flex flex-col gap-2 border-t pt-4 sm:flex-row sm:items-end"
            >
              <div class="min-w-0 flex-1 space-y-1">
                <Label for="qa-transfer-owner">{{ t("qualityAgentChannels.transferOwnerLabel") }}</Label>
                <Select v-model="transferOwner">
                  <SelectTrigger id="qa-transfer-owner">
                    <SelectValue :placeholder="t('qualityAgentChannels.transferOwnerPlaceholder')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem
                      v-for="user in transferCandidates"
                      :key="user.name"
                      :value="user.name"
                    >
                      {{ user.title || user.email }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <Button
                variant="outline"
                :disabled="!transferOwner || usersLoading"
                @click="transferOpen = true"
              >
                {{ t("qualityAgentChannels.transfer") }}
              </Button>
            </div>
            <p
              v-else
              class="text-xs text-muted-foreground"
            >
              {{ t("qualityAgentChannels.transferNotAllowed") }}
            </p>
          </CardContent>
        </Card>
      </div>
    </PageState>

    <Dialog
      :open="linkOpen"
      @update:open="linkOpen = $event"
    >
      <DialogContent class="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{{ t("qualityAgentChannels.linkCodeTitle") }}</DialogTitle>
          <DialogDescription>{{ t("qualityAgentChannels.linkCodeDescription") }}</DialogDescription>
        </DialogHeader>
        <div class="space-y-4">
          <div
            v-if="!linkCode"
            class="flex justify-end"
          >
            <Button
              :disabled="linkCodeLoading"
              @click="generateLinkCode"
            >
              {{ t("qualityAgentChannels.generateCode") }}
            </Button>
          </div>
          <template v-else>
            <div class="space-y-1">
              <Label>{{ t("qualityAgentChannels.sendCommand") }}</Label>
              <div class="flex items-center gap-2 rounded-md border bg-muted/40 px-3 py-2">
                <code class="min-w-0 flex-1 truncate font-mono text-sm">{{ linkCode.linkCommand }}</code>
                <Button
                  variant="ghost"
                  size="sm"
                  @click="copyCommand"
                >
                  <Copy class="mr-1 h-3.5 w-3.5" />
                  {{ copied ? t("common.copied") : t("common.copy") }}
                </Button>
              </div>
              <p class="text-xs text-muted-foreground">
                {{ t("qualityAgentChannels.codeExpires", { time: formatDateTime(linkCode.expiresAt, locale) }) }}
              </p>
            </div>
            <Alert v-if="linkError">
              <AlertTriangle class="h-4 w-4" />
              <AlertDescription>{{ linkError }}</AlertDescription>
            </Alert>
            <div class="flex justify-end gap-2">
              <Button
                variant="outline"
                :disabled="linkChecking"
                @click="checkLinkStatus"
              >
                {{ linkChecking ? t("common.loading") : t("qualityAgentChannels.checkStatus") }}
              </Button>
              <Button @click="linkOpen = false">
                {{ t("common.close") }}
              </Button>
            </div>
          </template>
        </div>
      </DialogContent>
    </Dialog>

    <Dialog
      :open="unlinkOpen"
      @update:open="unlinkOpen = $event"
    >
      <DialogContent class="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{{ t("qualityAgentChannels.unlinkTitle") }}</DialogTitle>
          <DialogDescription>{{ t("qualityAgentChannels.unlinkDescription") }}</DialogDescription>
        </DialogHeader>
        <div class="flex justify-end gap-2">
          <Button
            variant="outline"
            @click="unlinkOpen = false"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            variant="destructive"
            :disabled="unlinking"
            @click="unlink"
          >
            {{ t("qualityAgentChannels.unlink") }}
          </Button>
        </div>
      </DialogContent>
    </Dialog>

    <Dialog
      :open="transferOpen"
      @update:open="transferOpen = $event"
    >
      <DialogContent class="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{{ t("qualityAgentChannels.confirmTransferTitle") }}</DialogTitle>
          <DialogDescription>{{ t("qualityAgentChannels.confirmTransferDescription") }}</DialogDescription>
        </DialogHeader>
        <div class="space-y-2 text-sm">
          <p>
            {{ t("qualityAgentChannels.transferTo", { owner: transferOwnerLabel }) }}
          </p>
          <Alert v-if="transferError">
            <AlertTriangle class="h-4 w-4" />
            <AlertDescription>{{ transferError }}</AlertDescription>
          </Alert>
        </div>
        <div class="flex justify-end gap-2">
          <Button
            variant="outline"
            @click="transferOpen = false"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            :disabled="transferring"
            @click="transfer"
          >
            {{ t("qualityAgentChannels.confirmTransfer") }}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  </div>
</template>

<script setup lang="ts">
import { AlertTriangle, Check, Copy, Link2, RefreshCcw } from "lucide-vue-next";
import { computed, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { useRoute, useRouter } from "vue-router";
import {
  createQualityAgentLinkCode,
  listQualityAgentChannels,
  QualityAgentChannelStatus,
  unlinkQualityAgentIdentity,
} from "@/api/agent-channel";
import {
  getQualityAgent,
  transferQualityAgentOwnership,
} from "@/api/data-quality";
import { listAllUsers } from "@/api/user";
import PageState from "@/components/common/PageState.vue";
import QualityAgentHeader from "@/components/data-quality/QualityAgentHeader.vue";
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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { notify } from "@/lib/notify";
import type { QualityAgentLinkCode } from "@/types/proto-es/v1/agent_channel_service_pb";
import type { QualityAgent } from "@/types/proto-es/v1/data_quality_service_pb";
import type { User } from "@/types/proto-es/v1/user_service_pb";
import { formatDateTime } from "@/utils/datetime";
import { qualityAgentName } from "@/utils/qualityAgent";

const { t, locale } = useI18n();
const route = useRoute();
const router = useRouter();
const { formatError } = useErrorMessage();

const agentId = computed(() => String(route.params.agentId));
const agentName = computed(() =>
  qualityAgentName(String(route.params.workspace), agentId.value)
);

const loading = ref(true);
const error = ref("");
const agent = ref<QualityAgent>();
const channels = ref<Awaited<ReturnType<typeof listQualityAgentChannels>>>([]);
const users = ref<User[]>([]);
const usersLoading = ref(false);

const boundChannel = computed(() =>
  channels.value.find((channel) => channel.agent === agentName.value)
);
const canManageChannels = computed(
  () => agent.value?.viewerPermissions?.canManageChannels ?? false
);
const canTransfer = computed(
  () => agent.value?.viewerPermissions?.canTransferOwnership ?? false
);
const transferCandidates = computed(() =>
  users.value.filter((user) => user.name !== agent.value?.owner)
);

const transferOwner = ref("");
const transferOwnerLabel = computed(() => {
  const user = users.value.find(
    (candidate) => candidate.name === transferOwner.value
  );
  return user?.title || user?.email || transferOwner.value;
});

const linkOpen = ref(false);
const linkCode = ref<QualityAgentLinkCode>();
const linkCodeLoading = ref(false);
const linkChecking = ref(false);
const linkError = ref("");
const copied = ref(false);
const unlinkOpen = ref(false);
const unlinking = ref(false);
const transferOpen = ref(false);
const transferring = ref(false);
const transferError = ref("");
let copiedTimer: number | undefined;

async function load() {
  loading.value = true;
  error.value = "";
  try {
    const [nextAgent, nextChannels] = await Promise.all([
      getQualityAgent(agentName.value),
      listQualityAgentChannels(),
    ]);
    agent.value = nextAgent;
    channels.value = nextChannels;
    if (nextAgent.viewerPermissions?.canTransferOwnership) {
      usersLoading.value = true;
      try {
        users.value = await listAllUsers();
      } finally {
        usersLoading.value = false;
      }
      if (
        transferOwner.value === "" ||
        transferOwner.value === nextAgent.owner ||
        !users.value.some((user) => user.name === transferOwner.value)
      ) {
        transferOwner.value =
          users.value.find((user) => user.name !== nextAgent.owner)?.name ?? "";
      }
    }
  } catch (err) {
    error.value = formatError(err);
  } finally {
    loading.value = false;
  }
}

async function openLinkDialog() {
  linkOpen.value = true;
  linkCode.value = undefined;
  linkError.value = "";
  copied.value = false;
}

async function generateLinkCode() {
  if (!boundChannel.value) {
    return;
  }
  linkCodeLoading.value = true;
  linkError.value = "";
  try {
    linkCode.value = await createQualityAgentLinkCode(boundChannel.value.name);
  } catch (err) {
    linkError.value = formatError(err);
  } finally {
    linkCodeLoading.value = false;
  }
}

async function copyCommand() {
  if (!linkCode.value) {
    return;
  }
  await navigator.clipboard.writeText(linkCode.value.linkCommand);
  copied.value = true;
  window.clearTimeout(copiedTimer);
  copiedTimer = window.setTimeout(() => {
    copied.value = false;
  }, 2000);
}

async function checkLinkStatus() {
  linkChecking.value = true;
  linkError.value = "";
  try {
    const nextChannels = await listQualityAgentChannels();
    channels.value = nextChannels;
    if (boundChannel.value?.callerLinked) {
      linkOpen.value = false;
      notify.success(t("qualityAgentChannels.linkedSuccess"));
    } else {
      linkError.value = t("qualityAgentChannels.linkNotYet");
    }
  } catch (err) {
    linkError.value = formatError(err);
  } finally {
    linkChecking.value = false;
  }
}

async function unlink() {
  if (!boundChannel.value) {
    return;
  }
  unlinking.value = true;
  try {
    await unlinkQualityAgentIdentity(boundChannel.value.name);
    unlinkOpen.value = false;
    notify.success(t("qualityAgentChannels.unlinkedSuccess"));
    await load();
  } catch (err) {
    notify.error(formatError(err));
  } finally {
    unlinking.value = false;
  }
}

async function transfer() {
  if (!agent.value || !transferOwner.value) {
    return;
  }
  transferring.value = true;
  transferError.value = "";
  try {
    const wasAdmin = agent.value.viewerPermissions?.canManageAgent ?? false;
    await transferQualityAgentOwnership(agent.value.name, transferOwner.value);
    transferOpen.value = false;
    notify.success(t("qualityAgentChannels.transferSuccess"));
    if (wasAdmin) {
      await load();
    } else {
      await router.push({ name: "QualityAgents" });
    }
  } catch (err) {
    transferError.value = formatError(err);
  } finally {
    transferring.value = false;
  }
}

watch(
  () => [route.params.workspace, route.params.agentId],
  () => {
    void load();
  }
);

onMounted(() => {
  void load();
});
</script>
