<template>
  <div class="space-y-4">
    <PageHeader
      :title="t('identityProviderSettings.title')"
      :description="t('identityProviderSettings.description')"
    >
      <template #actions>
        <Button
          v-if="canList"
          variant="outline"
          as-child
        >
          <RouterLink to="/settings/feishu-link-preview">
            <Eye class="mr-2 h-4 w-4" />
            {{ t("identityProviderSettings.linkPreviewsAction") }}
          </RouterLink>
        </Button>
        <Button
          v-if="canCreate"
          @click="startCreate"
        >
          <Plus class="mr-2 h-4 w-4" />
          {{ t("identityProviderSettings.add") }}
        </Button>
      </template>
    </PageHeader>

    <p
      v-if="!canList"
      class="text-sm text-muted-foreground"
    >
      {{ t("identityProviderSettings.noPermission") }}
    </p>

    <Card>
      <CardContent class="p-0">
        <PageState :loading="isLoading">
          <EmptyState
            v-if="identityProviders.length === 0"
            :icon="ShieldCheck"
            :title="t('identityProviderSettings.empty')"
            :description="t('identityProviderSettings.emptyDescription')"
          />
          <Table v-else>
            <TableHeader>
              <TableRow>
                <TableHead>{{ t("identityProviderSettings.columnTitle") }}</TableHead>
                <TableHead>{{ t("identityProviderSettings.columnId") }}</TableHead>
                <TableHead>{{ t("identityProviderSettings.columnType") }}</TableHead>
                <TableHead>{{ t("identityProviderSettings.columnDomain") }}</TableHead>
                <TableHead>{{ t("identityProviderSettings.columnConfig") }}</TableHead>
                <TableHead class="text-right">
                  {{ t("common.actions") }}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow
                v-for="identityProvider in identityProviders"
                :key="identityProvider.name"
              >
                <TableCell class="font-medium">
                  {{ identityProvider.title }}
                </TableCell>
                <TableCell class="font-mono text-xs text-muted-foreground">
                  {{ identityProviderId(identityProvider.name) }}
                </TableCell>
                <TableCell>
                  <Badge variant="secondary">
                    {{ typeLabel(identityProvider.type) }}
                  </Badge>
                </TableCell>
                <TableCell class="text-muted-foreground">
                  {{ identityProvider.domain || t("identityProviderSettings.none") }}
                </TableCell>
                <TableCell class="font-mono text-xs text-muted-foreground">
                  {{ configSummary(identityProvider) }}
                </TableCell>
                <TableCell class="text-right">
                  <Button
                    v-if="canUpdate"
                    variant="ghost"
                    size="icon"
                    :title="t('identityProviderSettings.testConnection')"
                    :aria-label="
                      t('identityProviderSettings.testConnectionAria', {
                        title: identityProvider.title,
                      })
                    "
                    :disabled="isTesting !== ''"
                    @click="testConnection(identityProvider)"
                  >
                    <PlugZap
                      class="h-4 w-4 text-muted-foreground"
                      aria-hidden="true"
                    />
                  </Button>
                  <Button
                    v-if="canUpdate"
                    variant="ghost"
                    size="icon"
                    :title="t('common.edit')"
                    :aria-label="
                      t('identityProviderSettings.editProviderAria', {
                        title: identityProvider.title,
                      })
                    "
                    @click="startEdit(identityProvider)"
                  >
                    <Pencil
                      class="h-4 w-4 text-muted-foreground"
                      aria-hidden="true"
                    />
                  </Button>
                  <Button
                    v-if="canDelete"
                    variant="ghost"
                    size="icon"
                    :title="t('common.delete')"
                    :aria-label="
                      t('identityProviderSettings.deleteProviderAria', {
                        title: identityProvider.title,
                      })
                    "
                    @click="deleteTarget = identityProvider"
                  >
                    <Trash2
                      class="h-4 w-4 text-muted-foreground hover:text-destructive"
                      aria-hidden="true"
                    />
                  </Button>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </PageState>
      </CardContent>
    </Card>

    <!-- Create / edit -->
    <Dialog v-model:open="showForm">
      <FormDialog
        :title="
          editing
            ? t('identityProviderSettings.editTitle')
            : t('identityProviderSettings.createTitle')
        "
        :description="
          editing
            ? t('identityProviderSettings.editDescription')
            : t('identityProviderSettings.createDescription')
        "
        content-class="sm:max-w-2xl"
      >
        <div class="space-y-4">
          <FormField
            id="idp-title"
            v-model="form.title"
            :label="t('identityProviderSettings.fieldTitle')"
            :placeholder="t('identityProviderSettings.fieldTitlePlaceholder')"
            :error="errors.title"
            required
          />

          <FormField
            v-if="!editing"
            id="idp-id"
            v-model="form.id"
            :label="t('identityProviderSettings.fieldId')"
            :placeholder="t('identityProviderSettings.fieldIdPlaceholder')"
            :hint="t('identityProviderSettings.fieldIdHint')"
            :error="errors.id"
            required
          />

          <div class="space-y-2">
            <Label for="idp-type">{{ t("identityProviderSettings.fieldType") }}</Label>
            <Select
              v-model="form.type"
              :disabled="!!editing"
            >
              <SelectTrigger
                id="idp-type"
                class="w-full"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="OAUTH2">
                  {{ t("identityProviderSettings.typeOAuth2") }}
                </SelectItem>
                <SelectItem value="FEISHU">
                  {{ t("identityProviderSettings.typeFeishu") }}
                </SelectItem>
              </SelectContent>
            </Select>
            <p class="text-xs text-muted-foreground">
              {{ t("identityProviderSettings.fieldTypeHint") }}
            </p>
          </div>

          <!-- Generic OAuth2 provider -->
          <template v-if="form.type === 'OAUTH2'">
            <FormField
              id="idp-domain"
              v-model="form.domain"
              :label="t('identityProviderSettings.fieldDomain')"
              :placeholder="t('identityProviderSettings.fieldDomainPlaceholder')"
              :hint="t('identityProviderSettings.fieldDomainHint')"
            />

            <div class="grid gap-4 sm:grid-cols-2">
              <FormField
                id="idp-client-id"
                v-model="form.clientId"
                :label="t('identityProviderSettings.fieldClientId')"
                :placeholder="t('identityProviderSettings.fieldClientIdPlaceholder')"
                :error="errors.clientId"
                required
              />
              <FormField
                id="idp-client-secret"
                v-model="form.clientSecret"
                type="password"
                :label="t('identityProviderSettings.fieldClientSecret')"
                :placeholder="
                  editing
                    ? t('identityProviderSettings.fieldClientSecretKept')
                    : t('identityProviderSettings.fieldClientSecretPlaceholder')
                "
                :error="errors.clientSecret"
                :required="!editing"
              />
            </div>

            <FormField
              id="idp-auth-url"
              v-model="form.authUrl"
              :label="t('identityProviderSettings.fieldAuthUrl')"
              :placeholder="t('identityProviderSettings.fieldAuthUrlPlaceholder')"
              :error="errors.authUrl"
              required
            />
            <FormField
              id="idp-token-url"
              v-model="form.tokenUrl"
              :label="t('identityProviderSettings.fieldTokenUrl')"
              :placeholder="t('identityProviderSettings.fieldTokenUrlPlaceholder')"
              :error="errors.tokenUrl"
              required
            />
            <FormField
              id="idp-userinfo-url"
              v-model="form.userInfoUrl"
              :label="t('identityProviderSettings.fieldUserInfoUrl')"
              :placeholder="t('identityProviderSettings.fieldUserInfoUrlPlaceholder')"
              :error="errors.userInfoUrl"
              required
            />
            <FormField
              id="idp-scopes"
              v-model="form.scopes"
              :label="t('identityProviderSettings.fieldScopes')"
              :placeholder="t('identityProviderSettings.fieldScopesPlaceholder')"
              :hint="t('identityProviderSettings.fieldScopesHint')"
            />

            <div class="space-y-2">
              <Label>{{ t("identityProviderSettings.fieldMappingTitle") }}</Label>
              <p class="text-xs text-muted-foreground">
                {{ t("identityProviderSettings.fieldMappingDescription") }}
              </p>
            </div>

            <div class="grid gap-4 sm:grid-cols-2">
              <FormField
                id="idp-identifier"
                v-model="form.identifier"
                :label="t('identityProviderSettings.fieldIdentifier')"
                :placeholder="t('identityProviderSettings.fieldIdentifierPlaceholder')"
                :hint="t('identityProviderSettings.fieldIdentifierHint')"
                :error="errors.identifier"
                required
              />
              <FormField
                id="idp-display-name"
                v-model="form.displayName"
                :label="t('identityProviderSettings.fieldDisplayName')"
                :placeholder="t('identityProviderSettings.fieldDisplayNamePlaceholder')"
              />
              <FormField
                id="idp-subject"
                v-model="form.subject"
                :label="t('identityProviderSettings.fieldSubject')"
                :placeholder="t('identityProviderSettings.fieldSubjectPlaceholder')"
                :hint="t('identityProviderSettings.fieldSubjectHint')"
              />
              <FormField
                id="idp-groups"
                v-model="form.groups"
                :label="t('identityProviderSettings.fieldGroups')"
                :placeholder="t('identityProviderSettings.fieldGroupsPlaceholder')"
                :hint="t('identityProviderSettings.fieldGroupsHint')"
              />
            </div>

            <div class="space-y-2">
              <Label for="idp-auth-style">{{ t("identityProviderSettings.fieldAuthStyle") }}</Label>
              <Select v-model="form.authStyle">
                <SelectTrigger
                  id="idp-auth-style"
                  class="w-full"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="IN_PARAMS">
                    {{ t("identityProviderSettings.fieldAuthStyleInParams") }}
                  </SelectItem>
                  <SelectItem value="IN_HEADER">
                    {{ t("identityProviderSettings.fieldAuthStyleInHeader") }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div class="flex items-start gap-3 rounded-md border p-3">
              <Checkbox
                id="skip-tls-verify"
                :checked="form.skipTlsVerify"
                @update:checked="form.skipTlsVerify = $event === true"
              />
              <div class="grid gap-1">
                <Label for="skip-tls-verify">
                  {{ t("identityProviderSettings.fieldSkipTlsVerify") }}
                </Label>
                <p
                  v-if="form.skipTlsVerify"
                  class="text-xs text-destructive"
                >
                  {{ t("identityProviderSettings.fieldSkipTlsVerifyWarning") }}
                </p>
                <p
                  v-else
                  class="text-xs text-muted-foreground"
                >
                  {{ t("identityProviderSettings.fieldSkipTlsVerifyHint") }}
                </p>
              </div>
            </div>
          </template>

          <!-- Feishu self-built app -->
          <template v-else>
            <div class="grid gap-4 sm:grid-cols-2">
              <FormField
                id="idp-app-id"
                v-model="form.appId"
                :label="t('identityProviderSettings.fieldAppId')"
                :placeholder="t('identityProviderSettings.fieldAppIdPlaceholder')"
                :error="errors.appId"
                required
              />
              <FormField
                id="idp-app-secret"
                v-model="form.appSecret"
                type="password"
                :label="t('identityProviderSettings.fieldAppSecret')"
                :placeholder="
                  editing
                    ? t('identityProviderSettings.fieldAppSecretKept')
                    : t('identityProviderSettings.fieldAppSecretPlaceholder')
                "
                :error="errors.appSecret"
                :required="!editing"
              />
            </div>

            <div class="grid gap-4 sm:grid-cols-2">
              <FormField
                id="idp-oauth-domain"
                v-model="form.oauthDomain"
                :label="t('identityProviderSettings.fieldOauthDomain')"
                :placeholder="t('identityProviderSettings.fieldOauthDomainPlaceholder')"
                :hint="t('identityProviderSettings.fieldOauthDomainHint')"
              />
              <FormField
                id="idp-base-domain"
                v-model="form.baseDomain"
                :label="t('identityProviderSettings.fieldBaseDomain')"
                :placeholder="t('identityProviderSettings.fieldBaseDomainPlaceholder')"
                :hint="t('identityProviderSettings.fieldBaseDomainHint')"
              />
            </div>

            <FormField
              id="idp-feishu-scopes"
              v-model="form.feishuScopes"
              :label="t('identityProviderSettings.fieldFeishuScopes')"
              :placeholder="t('identityProviderSettings.fieldFeishuScopesPlaceholder')"
              :hint="t('identityProviderSettings.fieldFeishuScopesHint')"
            />

            <p class="text-xs text-muted-foreground">
              {{ t("identityProviderSettings.feishuMappingHint") }}
            </p>

            <p class="text-xs text-muted-foreground">
              {{ t("identityProviderSettings.linkPreviewNote") }}
              <RouterLink
                class="font-medium text-primary underline underline-offset-4"
                to="/settings/feishu-link-preview"
              >
                {{ t("identityProviderSettings.linkPreviewSettings") }}
              </RouterLink>
            </p>
          </template>

          <div class="rounded-md border bg-muted/40 p-3 text-xs">
            <p class="font-medium">
              {{ t("identityProviderSettings.callbackUrlTitle") }}
            </p>
            <code class="mt-1 block break-all font-mono">{{ callbackUrl }}</code>
            <p class="mt-1 text-muted-foreground">
              {{ t("identityProviderSettings.callbackUrlHint") }}
            </p>
          </div>
        </div>

        <template #footer>
          <Button
            variant="outline"
            @click="showForm = false"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            :disabled="isSaving"
            @click="save"
          >
            <Loader2
              v-if="isSaving"
              class="mr-2 h-4 w-4 animate-spin"
            />
            {{ t("common.save") }}
          </Button>
        </template>
      </FormDialog>
    </Dialog>

    <ConfirmDeleteDialog
      v-model="isDeleteOpen"
      :title="t('identityProviderSettings.deleteTitle')"
      :message="t('identityProviderSettings.deleteMessage')"
      :item-name="deleteTarget?.title ?? ''"
      :loading="isDeleting"
      @confirm="confirmDelete"
    />
  </div>
</template>

<script setup lang="ts">
import { create } from "@bufbuild/protobuf";
import {
  Eye,
  Loader2,
  Pencil,
  PlugZap,
  Plus,
  ShieldCheck,
  Trash2,
} from "lucide-vue-next";
import { computed, nextTick, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import {
  createIdentityProvider,
  deleteIdentityProvider,
  identityProviderId,
  listIdentityProviders,
  startIdentityProviderTest,
  updateIdentityProvider,
} from "@/api/identity-provider";
import { getWorkspaceProfileSetting } from "@/api/setting";
import ConfirmDeleteDialog from "@/components/common/ConfirmDeleteDialog.vue";
import EmptyState from "@/components/common/EmptyState.vue";
import FormDialog from "@/components/common/FormDialog.vue";
import PageState from "@/components/common/PageState.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog } from "@/components/ui/dialog";
import { FormField } from "@/components/ui/form-field";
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
import { useErrorHandler } from "@/composables/useErrorHandler";
import { notify } from "@/lib/notify";
import { useAuthStore } from "@/store/modules/auth";
import {
  type IdentityProvider,
  IdentityProviderSchema,
  IdentityProviderType,
} from "@/types/proto-es/v1/identity_provider_service_pb";
import { OAuth2AuthStyle } from "@/types/proto-es/v1/identity_types_pb";
import { slugify } from "@/utils/slug";

const { t } = useI18n();
const authStore = useAuthStore();
const { formatError } = useErrorHandler();

const canList = computed(() =>
  authStore.hasPermission("metaxisdata.identityProviders.list")
);
const canCreate = computed(() =>
  authStore.hasPermission("metaxisdata.identityProviders.create")
);
const canUpdate = computed(() =>
  authStore.hasPermission("metaxisdata.identityProviders.update")
);
const canDelete = computed(() =>
  authStore.hasPermission("metaxisdata.identityProviders.delete")
);

const isLoading = ref(true);
const identityProviders = ref<IdentityProvider[]>([]);
const externalUrl = ref("");
const isTesting = ref("");

// The provider test redirect URI is the same callback the login flow uses, so
// the administrator knows exactly what to register at the provider.
const callbackUrl = computed(() => {
  const base = externalUrl.value.replace(/\/+$/, "");
  return `${base || window.location.origin}/oauth/callback`;
});

// The id must start with a lower-case letter and stay immutable after create;
// the server re-validates all of it, this list points at the wrong field.
const ID_PATTERN = /^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$/;

type ProviderKind = "OAUTH2" | "FEISHU";

interface ProviderForm {
  id: string;
  title: string;
  domain: string;
  type: ProviderKind;
  authUrl: string;
  tokenUrl: string;
  userInfoUrl: string;
  clientId: string;
  clientSecret: string;
  scopes: string;
  identifier: string;
  displayName: string;
  subject: string;
  groups: string;
  skipTlsVerify: boolean;
  authStyle: "IN_PARAMS" | "IN_HEADER";
  appId: string;
  appSecret: string;
  oauthDomain: string;
  baseDomain: string;
  feishuScopes: string;
  linkPreviewEnabled: boolean;
}

function emptyForm(): ProviderForm {
  return {
    id: "",
    title: "",
    domain: "",
    type: "OAUTH2",
    authUrl: "",
    tokenUrl: "",
    userInfoUrl: "",
    clientId: "",
    clientSecret: "",
    scopes: "openid email profile",
    identifier: "email",
    displayName: "name",
    subject: "sub",
    groups: "",
    skipTlsVerify: false,
    authStyle: "IN_PARAMS",
    appId: "",
    appSecret: "",
    oauthDomain: "",
    baseDomain: "",
    feishuScopes: "",
    linkPreviewEnabled: false,
  };
}

const showForm = ref(false);
const editing = ref<IdentityProvider | null>(null);
const form = ref<ProviderForm>(emptyForm());
const isSaving = ref(false);
const errors = ref<FieldErrors>({});
// Set once the operator types an id, so editing the title stops rewriting it.
// A title with no ASCII letters slugifies to nothing, and the id is immutable
// after create: it has to be a deliberate choice, not an accident of the title.
let idTouched = false;

const deleteTarget = ref<IdentityProvider | null>(null);
const isDeleting = ref(false);

const isDeleteOpen = computed({
  get: () => deleteTarget.value !== null,
  set: (open: boolean) => {
    if (!open) {
      deleteTarget.value = null;
    }
  },
});

watch(
  () => form.value.title,
  (title) => {
    if (!editing.value && !idTouched) {
      form.value.id = slugify(title);
    }
  }
);

// Clear a field's error as soon as the operator fixes it, without waiting for
// another Save click.
watch(
  form,
  (value) => {
    if (Object.keys(errors.value).length === 0) {
      return;
    }
    const next = { ...errors.value };
    if (next.title && value.title.trim()) delete next.title;
    if (next.id && ID_PATTERN.test(value.id)) delete next.id;
    if (next.clientId && value.clientId.trim()) delete next.clientId;
    if (next.clientSecret && (value.clientSecret || editing.value)) {
      delete next.clientSecret;
    }
    if (next.authUrl && value.authUrl.trim()) delete next.authUrl;
    if (next.tokenUrl && value.tokenUrl.trim()) delete next.tokenUrl;
    if (next.userInfoUrl && value.userInfoUrl.trim()) delete next.userInfoUrl;
    if (next.identifier && value.identifier.trim()) delete next.identifier;
    if (next.appId && value.appId.trim()) delete next.appId;
    if (next.appSecret && (value.appSecret || editing.value)) {
      delete next.appSecret;
    }
    errors.value = next;
  },
  { deep: true }
);

function typeLabel(type: IdentityProviderType): string {
  return type === IdentityProviderType.FEISHU
    ? t("identityProviderSettings.typeFeishu")
    : t("identityProviderSettings.typeOAuth2");
}

function configSummary(provider: IdentityProvider): string {
  const config = provider.config?.config;
  if (config?.case === "feishuConfig") {
    return config.value.appId || t("identityProviderSettings.none");
  }
  if (config?.case === "oauth2Config") {
    return (
      config.value.fieldMapping?.subject || t("identityProviderSettings.none")
    );
  }
  return t("identityProviderSettings.none");
}

function startCreate() {
  editing.value = null;
  form.value = emptyForm();
  errors.value = {};
  idTouched = false;
  showForm.value = true;
}

function startEdit(identityProvider: IdentityProvider) {
  const config = identityProvider.config?.config;
  const oauth2 = config?.case === "oauth2Config" ? config.value : undefined;
  const feishu = config?.case === "feishuConfig" ? config.value : undefined;
  editing.value = identityProvider;
  errors.value = {};
  idTouched = true;
  form.value = {
    id: identityProviderId(identityProvider.name),
    title: identityProvider.title,
    domain: identityProvider.domain,
    type:
      identityProvider.type === IdentityProviderType.FEISHU
        ? "FEISHU"
        : "OAUTH2",
    authUrl: oauth2?.authUrl ?? "",
    tokenUrl: oauth2?.tokenUrl ?? "",
    userInfoUrl: oauth2?.userInfoUrl ?? "",
    clientId: oauth2?.clientId ?? "",
    // The read path never returns the stored secret, so an empty field means
    // "keep it". The hint on the field says so.
    clientSecret: "",
    scopes: (oauth2?.scopes ?? []).join(" "),
    identifier: oauth2?.fieldMapping?.identifier ?? "",
    displayName: oauth2?.fieldMapping?.displayName ?? "",
    subject: oauth2?.fieldMapping?.subject ?? "",
    groups: oauth2?.fieldMapping?.groups ?? "",
    skipTlsVerify: oauth2?.skipTlsVerify ?? false,
    authStyle:
      oauth2?.authStyle === OAuth2AuthStyle.IN_HEADER
        ? "IN_HEADER"
        : "IN_PARAMS",
    appId: feishu?.appId ?? "",
    appSecret: "",
    oauthDomain: feishu?.oauthDomain ?? "",
    baseDomain: feishu?.baseDomain ?? "",
    feishuScopes: (feishu?.scopes ?? []).join(" "),
    linkPreviewEnabled: feishu?.linkPreviewEnabled ?? false,
  };
  showForm.value = true;
}

type RequiredField =
  | "title"
  | "id"
  | "clientId"
  | "clientSecret"
  | "authUrl"
  | "tokenUrl"
  | "userInfoUrl"
  | "identifier"
  | "appId"
  | "appSecret";
type FieldErrors = Partial<Record<RequiredField, string>>;

const FIELD_IDS: Record<RequiredField, string> = {
  title: "idp-title",
  id: "idp-id",
  clientId: "idp-client-id",
  clientSecret: "idp-client-secret",
  authUrl: "idp-auth-url",
  tokenUrl: "idp-token-url",
  userInfoUrl: "idp-userinfo-url",
  identifier: "idp-identifier",
  appId: "idp-app-id",
  appSecret: "idp-app-secret",
};
const FIELD_ORDER_BY_TYPE: Record<ProviderKind, RequiredField[]> = {
  OAUTH2: [
    "title",
    "id",
    "clientId",
    "clientSecret",
    "authUrl",
    "tokenUrl",
    "userInfoUrl",
    "identifier",
  ],
  FEISHU: ["title", "id", "appId", "appSecret"],
};

function validate(): FieldErrors {
  const value = form.value;
  const next: FieldErrors = {};
  if (!value.title.trim())
    next.title = t("identityProviderSettings.invalidTitle");
  if (!editing.value && !ID_PATTERN.test(value.id)) {
    next.id = t("identityProviderSettings.invalidId");
  }
  if (value.type === "FEISHU") {
    if (!value.appId.trim()) {
      next.appId = t("identityProviderSettings.invalidAppId");
    }
    if (!value.appSecret && !editing.value) {
      next.appSecret = t("identityProviderSettings.invalidAppSecret");
    }
    return next;
  }
  if (!value.clientId.trim()) {
    next.clientId = t("identityProviderSettings.invalidClientId");
  }
  if (!value.clientSecret && !editing.value) {
    next.clientSecret = t("identityProviderSettings.invalidClientSecret");
  }
  // Each URL is named on its own so the message points at the field that is
  // empty; a table would need a dynamic key the i18n checker cannot follow.
  if (!value.authUrl.trim()) {
    next.authUrl = t("identityProviderSettings.invalidAuthUrl");
  }
  if (!value.tokenUrl.trim()) {
    next.tokenUrl = t("identityProviderSettings.invalidTokenUrl");
  }
  if (!value.userInfoUrl.trim()) {
    next.userInfoUrl = t("identityProviderSettings.invalidUserInfoUrl");
  }
  if (!value.identifier.trim()) {
    next.identifier = t("identityProviderSettings.invalidIdentifier");
  }
  return next;
}

function splitScopes(input: string): string[] {
  return input
    .split(/\s+/)
    .map((scope) => scope.trim())
    .filter(Boolean);
}

function buildConfig() {
  if (form.value.type === "FEISHU") {
    return {
      config: {
        case: "feishuConfig" as const,
        value: {
          appId: form.value.appId.trim(),
          appSecret: form.value.appSecret,
          oauthDomain: form.value.oauthDomain.trim(),
          baseDomain: form.value.baseDomain.trim(),
          scopes: splitScopes(form.value.feishuScopes),
          linkPreviewEnabled: form.value.linkPreviewEnabled,
        },
      },
    };
  }
  return {
    config: {
      case: "oauth2Config" as const,
      value: {
        authUrl: form.value.authUrl.trim(),
        tokenUrl: form.value.tokenUrl.trim(),
        userInfoUrl: form.value.userInfoUrl.trim(),
        clientId: form.value.clientId.trim(),
        clientSecret: form.value.clientSecret,
        scopes: splitScopes(form.value.scopes),
        fieldMapping: {
          identifier: form.value.identifier.trim(),
          displayName: form.value.displayName.trim(),
          subject: form.value.subject.trim(),
          groups: form.value.groups.trim(),
        },
        skipTlsVerify: form.value.skipTlsVerify,
        authStyle:
          form.value.authStyle === "IN_HEADER"
            ? OAuth2AuthStyle.IN_HEADER
            : OAuth2AuthStyle.IN_PARAMS,
      },
    },
  };
}

async function save() {
  const invalid = validate();
  errors.value = invalid;
  const firstInvalid = FIELD_ORDER_BY_TYPE[form.value.type].find(
    (field) => invalid[field]
  );
  if (firstInvalid) {
    await nextTick();
    const input = document.getElementById(FIELD_IDS[firstInvalid]);
    input?.focus({ preventScroll: true });
    input?.scrollIntoView?.({ block: "center" });
    return;
  }
  isSaving.value = true;
  try {
    const identityProvider = create(IdentityProviderSchema, {
      name: editing.value?.name ?? "",
      title: form.value.title.trim(),
      domain:
        form.value.type === "FEISHU"
          ? ""
          : form.value.domain.trim().toLowerCase(),
      type:
        form.value.type === "FEISHU"
          ? IdentityProviderType.FEISHU
          : IdentityProviderType.OAUTH2,
      config: buildConfig(),
    });
    if (editing.value) {
      await updateIdentityProvider(identityProvider, [
        "title",
        "domain",
        "config",
      ]);
      notify.success(t("identityProviderSettings.saved"));
    } else {
      await createIdentityProvider(form.value.id, identityProvider);
      notify.success(t("identityProviderSettings.created"));
    }
    showForm.value = false;
    await load();
  } catch (error) {
    notify.error(
      editing.value
        ? `${t("identityProviderSettings.saveFailed")}: ${formatError(error)}`
        : `${t("identityProviderSettings.createFailed")}: ${formatError(error)}`
    );
  } finally {
    isSaving.value = false;
  }
}

async function confirmDelete() {
  const target = deleteTarget.value;
  if (!target) {
    return;
  }
  isDeleting.value = true;
  try {
    await deleteIdentityProvider(target.name);
    notify.success(t("identityProviderSettings.deleted"));
    deleteTarget.value = null;
    await load();
  } catch (error) {
    notify.error(
      `${t("identityProviderSettings.deleteFailed")}: ${formatError(error)}`
    );
  } finally {
    isDeleting.value = false;
  }
}

/**
 * Sends the administrator's browser through the provider and back to the normal
 * OAuth callback. The server marks the flow as a test, so the callback reports
 * the resolved identity without changing the session: this is the only way to
 * prove the stored credentials work.
 */
async function testConnection(identityProvider: IdentityProvider) {
  if (isTesting.value !== "") {
    return;
  }
  isTesting.value = identityProvider.name;
  try {
    const response = await startIdentityProviderTest(identityProvider.name);
    if (!response.authorizationUrl) {
      notify.error(t("identityProviderSettings.testUnavailable"));
      return;
    }
    window.location.assign(response.authorizationUrl);
  } catch (error) {
    notify.error(formatError(error));
  } finally {
    isTesting.value = "";
  }
}

async function loadCallbackBase() {
  try {
    externalUrl.value = (await getWorkspaceProfileSetting()).externalUrl;
  } catch {
    // The hint falls back to this browser's origin.
  }
}

async function load() {
  isLoading.value = true;
  try {
    identityProviders.value = await listIdentityProviders();
  } catch (error) {
    notify.error(
      `${t("identityProviderSettings.loadFailed")}: ${formatError(error)}`
    );
  } finally {
    isLoading.value = false;
  }
}

onMounted(() => {
  void load();
  void loadCallbackBase();
});
</script>
