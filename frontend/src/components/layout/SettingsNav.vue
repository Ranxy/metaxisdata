<template>
  <!-- One root, so SettingsLayout's sticky/width classes fall through to the
       flex item it lays out. On a phone the section list is a picker showing
       the current page: the previous horizontally scrolling chip strip was
       2,175px wide and left the active entry off-screen on most routes, so a
       reader could not tell which settings page they were on or see the other
       destinations without swiping through the whole row. From `md` up the
       grouped rail stays pinned beside the content. -->
  <div>
    <nav
      class="md:hidden"
      :aria-label="t('menu.settings')"
    >
      <Select
        :model-value="activePath"
        @update:model-value="navigate"
      >
        <SelectTrigger
          class="w-full"
          :aria-label="t('settingsNav.pickerLabel', { section: activeLabel })"
        >
          <span class="flex min-w-0 items-center gap-2">
            <component
              :is="activeItem?.icon ?? SlidersHorizontal"
              class="h-4 w-4 shrink-0 text-muted-foreground"
            />
            <span class="truncate">{{ activeLabel }}</span>
          </span>
        </SelectTrigger>
        <SelectContent class="max-h-[70dvh]">
          <SelectGroup
            v-for="group in visibleGroups"
            :key="group.key"
          >
            <SelectLabel>{{ t(group.labelKey) }}</SelectLabel>
            <SelectItem
              v-for="item in group.items"
              :key="item.key"
              :value="item.path"
            >
              {{ item.label }}
            </SelectItem>
          </SelectGroup>
        </SelectContent>
      </Select>
    </nav>

    <nav
      class="hidden md:flex md:max-h-[calc(100dvh-3rem)] md:flex-col md:gap-2 md:overflow-y-auto md:[scrollbar-width:thin]"
      :aria-label="t('menu.settings')"
    >
      <div
        v-for="group in visibleGroups"
        :key="group.key"
        class="flex flex-col gap-0.5"
        role="group"
        :aria-labelledby="`settings-group-${group.key}`"
      >
        <p
          :id="`settings-group-${group.key}`"
          class="px-3 text-[11px] font-semibold uppercase tracking-[0.08em] text-muted-foreground/80"
        >
          {{ t(group.labelKey) }}
        </p>
        <router-link
          v-for="item in group.items"
          :key="item.key"
          :to="item.path"
          :class="[
            'flex items-center gap-2 whitespace-nowrap rounded-md px-3 py-2 text-sm transition-colors',
            isActive(item.path)
              ? 'bg-accent font-medium text-accent-foreground'
              : 'text-muted-foreground hover:bg-accent/50 hover:text-foreground',
          ]"
        >
          <component
            :is="item.icon"
            class="h-4 w-4 shrink-0"
          />
          <span class="truncate">{{ item.label }}</span>
        </router-link>
      </div>
    </nav>
  </div>
</template>

<script setup lang="ts">
import {
  AppWindow,
  Bell,
  Bot,
  ClipboardList,
  Eye,
  Gauge,
  Globe,
  KeyRound,
  Link2,
  MessageCircle,
  Network,
  Shield,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  UserRound,
  Users,
} from "lucide-vue-next";
import { type Component, computed } from "vue";
import { useI18n } from "vue-i18n";
import { useRoute, useRouter } from "vue-router";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
} from "@/components/ui/select";
import type { Permission } from "@/lib/permissions";
import { useAuthStore } from "@/store/modules/auth";

const { t } = useI18n();
const route = useRoute();
const router = useRouter();
const authStore = useAuthStore();

interface SettingsNavItem {
  key: string;
  label: string;
  path: string;
  icon: Component;
  permission: Permission;
}

interface SettingsNavGroup {
  key: string;
  labelKey: string;
  itemKeys: string[];
}

// Settings is a local section: its pages live behind one sidebar entry and are
// navigated here, so they stop competing with the product navigation. The
// groups keep the fifteen destinations scannable; the order within each group
// is the one the pages have always had.
const GROUP_DEFS: SettingsNavGroup[] = [
  {
    key: "workspace",
    labelKey: "menu.settingsGroups.workspace",
    itemKeys: ["general", "environments", "notifications"],
  },
  {
    key: "dataAi",
    labelKey: "menu.settingsGroups.dataAi",
    itemKeys: ["qualityAgents", "dataQuality", "llmProviders"],
  },
  {
    key: "access",
    labelKey: "menu.settingsGroups.access",
    itemKeys: [
      "iam",
      "users",
      "identityProviders",
      "feishuLinkPreview",
      "connectedApps",
      "roles",
      "groups",
    ],
  },
  {
    key: "ingestion",
    labelKey: "menu.settingsGroups.ingestion",
    itemKeys: ["applications", "openlineage"],
  },
  {
    key: "audit",
    labelKey: "menu.settingsGroups.audit",
    itemKeys: ["auditLogs"],
  },
];

const ALL_ITEMS = computed<SettingsNavItem[]>(() => [
  {
    key: "general",
    label: t("menu.generalSettings"),
    path: "/settings/general",
    icon: SlidersHorizontal,
    permission: "metaxisdata.settings.get",
  },
  {
    key: "environments",
    label: t("menu.environments"),
    path: "/settings/environments",
    icon: Globe,
    permission: "metaxisdata.settings.get",
  },
  {
    key: "notifications",
    label: t("menu.notifications"),
    path: "/settings/notifications",
    icon: Bell,
    permission: "metaxisdata.settings.get",
  },
  {
    key: "qualityAgents",
    label: t("menu.qualityAgents"),
    path: "/settings/quality-agents",
    icon: Bot,
    permission: "metaxisdata.settings.get",
  },
  {
    key: "agentChannels",
    label: t("menu.agentChannels"),
    path: "/settings/agent-channels",
    icon: MessageCircle,
    permission: "metaxisdata.settings.get",
  },
  {
    key: "dataQuality",
    label: t("menu.dataQualitySettings"),
    path: "/settings/data-quality",
    icon: Gauge,
    permission: "metaxisdata.settings.get",
  },
  {
    key: "llmProviders",
    label: t("llmProvider.sidebar"),
    path: "/settings/llm-providers",
    icon: Sparkles,
    permission: "metaxisdata.llm.profiles.list",
  },
  // The policy page and the account list it governs are one job, so they stay
  // adjacent: a reader looking for "who is in this workspace" should not have
  // to notice that the answer is spread across two entries.
  {
    key: "iam",
    label: t("menu.iam"),
    path: "/settings/iam",
    icon: KeyRound,
    permission: "metaxisdata.iam.getPolicy",
  },
  {
    key: "users",
    label: t("menu.users"),
    path: "/settings/users",
    icon: Users,
    permission: "metaxisdata.users.list",
  },
  {
    key: "identityProviders",
    label: t("menu.identityProviders"),
    path: "/settings/identity-providers",
    icon: ShieldCheck,
    permission: "metaxisdata.identityProviders.list",
  },
  {
    key: "feishuLinkPreview",
    label: t("menu.feishuLinkPreview"),
    path: "/settings/feishu-link-preview",
    icon: Eye,
    permission: "metaxisdata.identityProviders.list",
  },
  // The connected-app entry takes the page's own title key, for the same reason
  // the applications entry below does: the entry and the heading it opens have
  // to read the same, and two keys drift apart.
  {
    key: "connectedApps",
    label: t("connectedApps.title"),
    path: "/settings/connected-apps",
    icon: Link2,
    permission: "metaxisdata.connectedApps.list",
  },
  {
    key: "roles",
    label: t("menu.roles"),
    path: "/settings/roles",
    icon: Shield,
    permission: "metaxisdata.roles.list",
  },
  {
    key: "groups",
    label: t("menu.groups"),
    path: "/settings/groups",
    icon: UserRound,
    permission: "metaxisdata.groups.list",
  },
  // The two ingestion surfaces sit together, after everything an administrator sets up
  // once for the workspace itself. The application-SQL entry takes the page's own title
  // key rather than holding a second copy of the string: the entry and the heading it
  // opens have to read the same, and two keys drift apart.
  {
    key: "applications",
    label: t("applicationManagement.title"),
    path: "/settings/applications",
    icon: AppWindow,
    permission: "metaxisdata.applications.list",
  },
  {
    key: "openlineage",
    label: t("openlineage.ingestionSettings"),
    path: "/settings/openlineage",
    icon: Network,
    permission: "metaxisdata.openlineage.namespaceMappings.list",
  },
  // The audit ledger is a read-only record of what the rest of the section
  // configured, not a setting, so it closes the list rather than interleaving
  // with the pages an administrator changes.
  {
    key: "auditLogs",
    label: t("menu.auditLogs"),
    path: "/settings/audit-logs",
    icon: ClipboardList,
    permission: "metaxisdata.auditLogs.search",
  },
]);

const visibleItems = computed(() =>
  ALL_ITEMS.value.filter((item) => authStore.canAccess(item.permission))
);

// A group with no page the caller may open disappears entirely, so a member
// never sees an empty "Access" heading.
const visibleGroups = computed(() =>
  GROUP_DEFS.map((group) => ({
    key: group.key,
    labelKey: group.labelKey,
    items: group.itemKeys
      .map((key) => visibleItems.value.find((item) => item.key === key))
      .filter((item): item is SettingsNavItem => item !== undefined),
  })).filter((group) => group.items.length > 0)
);

const items = computed(() =>
  visibleGroups.value.flatMap((group) => group.items)
);

const activeItem = computed(
  () => items.value.find((item) => isActive(item.path)) ?? items.value[0]
);
const activePath = computed(() => activeItem.value?.path ?? "");
const activeLabel = computed(
  () => activeItem.value?.label ?? t("menu.settings")
);

function navigate(value: unknown) {
  if (typeof value === "string" && value !== route.path) {
    void router.push(value);
  }
}

function isActive(path: string): boolean {
  return route.path === path || route.path.startsWith(`${path}/`);
}
</script>
