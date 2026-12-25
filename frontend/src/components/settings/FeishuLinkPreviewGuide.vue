<template>
  <Card>
    <span
      class="sr-only"
      aria-live="polite"
    >{{ copiedKey ? t("common.copied") : "" }}</span>
    <CardHeader>
      <CardTitle class="flex items-center gap-2">
        <Eye
          class="h-5 w-5 shrink-0 text-primary"
          aria-hidden="true"
        />
        {{ t("feishuLinkPreview.guide.title") }}
      </CardTitle>
      <CardDescription>
        {{ t("feishuLinkPreview.guide.intro") }}
      </CardDescription>
    </CardHeader>

    <CardContent class="space-y-6">
      <Alert
        v-if="!setup.externalUrlValid"
        variant="warning"
      >
        <AlertTriangle
          class="h-4 w-4"
          aria-hidden="true"
        />
        <AlertDescription class="space-y-1">
          <p>{{ t("feishuLinkPreview.externalUrl.warning") }}</p>
          <RouterLink
            class="font-medium underline underline-offset-4"
            to="/settings/general"
          >
            {{ t("feishuLinkPreview.externalUrl.configure") }}
          </RouterLink>
        </AlertDescription>
      </Alert>

      <div class="space-y-1">
        <p class="text-sm font-medium">
          {{ t("feishuLinkPreview.guide.externalUrlTitle") }}
        </p>
        <p
          v-if="currentExternalUrl"
          :class="[
            'whitespace-normal break-all font-mono text-xs',
            setup.externalUrlValid ? '' : 'text-destructive',
          ]"
        >
          {{ currentExternalUrl }}
        </p>
        <p
          v-else
          class="text-sm text-muted-foreground"
        >
          {{ t("feishuLinkPreview.guide.externalUrlMissing") }}
        </p>
      </div>

      <div class="space-y-4">
        <p class="text-sm font-semibold">
          {{ t("feishuLinkPreview.guide.stepsTitle") }}
        </p>

        <ol class="space-y-6">
          <!-- 1. Open the app -->
          <li class="flex gap-3">
            <Badge
              variant="secondary"
              class="mt-0.5 h-6 w-6 shrink-0 justify-center rounded-full"
            >
              1
            </Badge>
            <div class="min-w-0 flex-1 space-y-2">
              <p class="text-sm font-medium">
                {{ t("feishuLinkPreview.guide.step1.title") }}
              </p>
              <p class="text-sm text-muted-foreground">
                {{ t("feishuLinkPreview.guide.step1.body") }}
              </p>
              <p
                v-if="!hasAppId"
                class="text-sm text-muted-foreground"
              >
                {{ t("feishuLinkPreview.guide.step1.missingAppId") }}
              </p>
              <div class="flex flex-wrap gap-2">
                <Button
                  v-if="hasAppId"
                  variant="outline"
                  size="sm"
                  as-child
                >
                  <a
                    :href="setup.appUrl"
                    v-bind="externalLinkAttrs"
                  >
                    {{ t("feishuLinkPreview.guide.step1.openApp") }}
                    <ExternalLink
                      class="ml-1.5 h-3.5 w-3.5"
                      aria-hidden="true"
                    />
                  </a>
                </Button>
                <Button
                  v-else
                  variant="outline"
                  size="sm"
                  as-child
                >
                  <a
                    :href="setup.links.appList"
                    v-bind="externalLinkAttrs"
                  >
                    {{ t("feishuLinkPreview.guide.step1.openAppList") }}
                    <ExternalLink
                      class="ml-1.5 h-3.5 w-3.5"
                      aria-hidden="true"
                    />
                  </a>
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  as-child
                >
                  <RouterLink to="/settings/identity-providers">
                    {{ t("feishuLinkPreview.guide.step1.openIdentityProviders") }}
                  </RouterLink>
                </Button>
              </div>
            </div>
          </li>

          <!-- 2. Capability -->
          <li class="flex gap-3">
            <Badge
              variant="secondary"
              class="mt-0.5 h-6 w-6 shrink-0 justify-center rounded-full"
            >
              2
            </Badge>
            <div class="min-w-0 flex-1 space-y-2">
              <p class="text-sm font-medium">
                {{ t("feishuLinkPreview.guide.step2.title") }}
              </p>
              <p class="text-sm text-muted-foreground">
                {{ t("feishuLinkPreview.guide.step2.body") }}
              </p>
              <Button
                variant="outline"
                size="sm"
                as-child
              >
                <a
                  :href="setup.links.capability"
                  v-bind="externalLinkAttrs"
                >
                  {{ t("feishuLinkPreview.guide.step2.open") }}
                  <ExternalLink
                    class="ml-1.5 h-3.5 w-3.5"
                    aria-hidden="true"
                  />
                </a>
              </Button>
            </div>
          </li>

          <!-- 3. URL rules -->
          <li class="flex gap-3">
            <Badge
              variant="secondary"
              class="mt-0.5 h-6 w-6 shrink-0 justify-center rounded-full"
            >
              3
            </Badge>
            <div class="min-w-0 flex-1 space-y-3">
              <p class="text-sm font-medium">
                {{ t("feishuLinkPreview.guide.step3.title") }}
              </p>
              <p class="text-sm text-muted-foreground">
                {{ t("feishuLinkPreview.guide.step3.body") }}
              </p>
              <template v-if="setup.externalUrlValid">
                <div class="space-y-1">
                  <Label>{{ t("feishuLinkPreview.guide.step3.issueRule") }}</Label>
                  <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
                    <code
                      class="min-w-0 flex-1 whitespace-normal break-all rounded-md bg-muted px-3 py-2 font-mono text-xs"
                    >{{ setup.urlRules[0] }}</code>
                    <Button
                      variant="outline"
                      size="sm"
                      class="shrink-0"
                      @click="copy(setup.urlRules[0], 'issue-rule')"
                    >
                      <Check
                        v-if="copiedKey === 'issue-rule'"
                        class="mr-1.5 h-4 w-4 text-success"
                        aria-hidden="true"
                      />
                      <Copy
                        v-else
                        class="mr-1.5 h-4 w-4"
                        aria-hidden="true"
                      />
                      {{
                        copiedKey === "issue-rule"
                          ? t("common.copied")
                          : t("common.copy")
                      }}
                    </Button>
                  </div>
                </div>
                <div class="space-y-1">
                  <Label>{{ t("feishuLinkPreview.guide.step3.reportRule") }}</Label>
                  <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
                    <code
                      class="min-w-0 flex-1 whitespace-normal break-all rounded-md bg-muted px-3 py-2 font-mono text-xs"
                    >{{ setup.urlRules[1] }}</code>
                    <Button
                      variant="outline"
                      size="sm"
                      class="shrink-0"
                      @click="copy(setup.urlRules[1], 'report-rule')"
                    >
                      <Check
                        v-if="copiedKey === 'report-rule'"
                        class="mr-1.5 h-4 w-4 text-success"
                        aria-hidden="true"
                      />
                      <Copy
                        v-else
                        class="mr-1.5 h-4 w-4"
                        aria-hidden="true"
                      />
                      {{
                        copiedKey === "report-rule"
                          ? t("common.copied")
                          : t("common.copy")
                      }}
                    </Button>
                  </div>
                </div>
              </template>
              <p
                v-else
                class="text-sm text-muted-foreground"
              >
                {{ t("feishuLinkPreview.guide.step3.needsExternalUrl") }}
              </p>
              <Button
                variant="outline"
                size="sm"
                as-child
              >
                <a
                  :href="setup.links.linkPreview"
                  v-bind="externalLinkAttrs"
                >
                  {{ t("feishuLinkPreview.guide.step3.open") }}
                  <ExternalLink
                    class="ml-1.5 h-3.5 w-3.5"
                    aria-hidden="true"
                  />
                </a>
              </Button>
            </div>
          </li>

          <!-- 4. Callback event -->
          <li class="flex gap-3">
            <Badge
              variant="secondary"
              class="mt-0.5 h-6 w-6 shrink-0 justify-center rounded-full"
            >
              4
            </Badge>
            <div class="min-w-0 flex-1 space-y-3">
              <p class="text-sm font-medium">
                {{ t("feishuLinkPreview.guide.step4.title") }}
              </p>
              <p class="text-sm text-muted-foreground">
                {{ t("feishuLinkPreview.guide.step4.body") }}
              </p>
              <div class="space-y-1">
                <Label>{{ t("feishuLinkPreview.guide.step4.eventLabel") }}</Label>
                <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
                  <code
                    class="min-w-0 flex-1 whitespace-normal break-all rounded-md bg-muted px-3 py-2 font-mono text-xs"
                  >{{ setup.callbackEvent }}</code>
                  <Button
                    variant="outline"
                    size="sm"
                    class="shrink-0"
                    @click="copy(setup.callbackEvent, 'event')"
                  >
                    <Check
                      v-if="copiedKey === 'event'"
                      class="mr-1.5 h-4 w-4 text-success"
                      aria-hidden="true"
                    />
                    <Copy
                      v-else
                      class="mr-1.5 h-4 w-4"
                      aria-hidden="true"
                    />
                    {{
                      copiedKey === "event"
                        ? t("common.copied")
                        : t("common.copy")
                    }}
                  </Button>
                </div>
              </div>
              <Button
                variant="outline"
                size="sm"
                as-child
              >
                <a
                  :href="setup.links.callbacks"
                  v-bind="externalLinkAttrs"
                >
                  {{ t("feishuLinkPreview.guide.step4.open") }}
                  <ExternalLink
                    class="ml-1.5 h-3.5 w-3.5"
                    aria-hidden="true"
                  />
                </a>
              </Button>
            </div>
          </li>

          <!-- 5. Scope -->
          <li class="flex gap-3">
            <Badge
              variant="secondary"
              class="mt-0.5 h-6 w-6 shrink-0 justify-center rounded-full"
            >
              5
            </Badge>
            <div class="min-w-0 flex-1 space-y-3">
              <p class="text-sm font-medium">
                {{ t("feishuLinkPreview.guide.step5.title") }}
              </p>
              <p class="text-sm text-muted-foreground">
                {{ t("feishuLinkPreview.guide.step5.body") }}
              </p>
              <div class="space-y-1">
                <Label>{{ t("feishuLinkPreview.guide.step5.scopeLabel") }}</Label>
                <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
                  <code
                    class="min-w-0 flex-1 whitespace-normal break-all rounded-md bg-muted px-3 py-2 font-mono text-xs"
                  >{{ setup.scope }}</code>
                  <Button
                    variant="outline"
                    size="sm"
                    class="shrink-0"
                    @click="copy(setup.scope, 'scope')"
                  >
                    <Check
                      v-if="copiedKey === 'scope'"
                      class="mr-1.5 h-4 w-4 text-success"
                      aria-hidden="true"
                    />
                    <Copy
                      v-else
                      class="mr-1.5 h-4 w-4"
                      aria-hidden="true"
                    />
                    {{
                      copiedKey === "scope"
                        ? t("common.copied")
                        : t("common.copy")
                    }}
                  </Button>
                </div>
              </div>
              <Button
                variant="outline"
                size="sm"
                as-child
              >
                <a
                  :href="setup.links.scopes"
                  v-bind="externalLinkAttrs"
                >
                  {{ t("feishuLinkPreview.guide.step5.open") }}
                  <ExternalLink
                    class="ml-1.5 h-3.5 w-3.5"
                    aria-hidden="true"
                  />
                </a>
              </Button>
            </div>
          </li>

          <!-- 6. Redirect URL -->
          <li class="flex gap-3">
            <Badge
              variant="secondary"
              class="mt-0.5 h-6 w-6 shrink-0 justify-center rounded-full"
            >
              6
            </Badge>
            <div class="min-w-0 flex-1 space-y-3">
              <p class="text-sm font-medium">
                {{ t("feishuLinkPreview.guide.step6.title") }}
              </p>
              <p class="text-sm text-muted-foreground">
                {{ t("feishuLinkPreview.guide.step6.body") }}
              </p>
              <template v-if="setup.redirectUrl">
                <div class="space-y-1">
                  <Label>{{ t("feishuLinkPreview.guide.step6.label") }}</Label>
                  <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
                    <code
                      class="min-w-0 flex-1 whitespace-normal break-all rounded-md bg-muted px-3 py-2 font-mono text-xs"
                    >{{ setup.redirectUrl }}</code>
                    <Button
                      variant="outline"
                      size="sm"
                      class="shrink-0"
                      @click="copy(setup.redirectUrl, 'redirect')"
                    >
                      <Check
                        v-if="copiedKey === 'redirect'"
                        class="mr-1.5 h-4 w-4 text-success"
                        aria-hidden="true"
                      />
                      <Copy
                        v-else
                        class="mr-1.5 h-4 w-4"
                        aria-hidden="true"
                      />
                      {{
                        copiedKey === "redirect"
                          ? t("common.copied")
                          : t("common.copy")
                      }}
                    </Button>
                  </div>
                </div>
              </template>
              <p
                v-else
                class="text-sm text-muted-foreground"
              >
                {{ t("feishuLinkPreview.guide.step6.needsExternalUrl") }}
              </p>
              <Button
                variant="outline"
                size="sm"
                as-child
              >
                <a
                  :href="setup.links.security"
                  v-bind="externalLinkAttrs"
                >
                  {{ t("feishuLinkPreview.guide.step6.open") }}
                  <ExternalLink
                    class="ml-1.5 h-3.5 w-3.5"
                    aria-hidden="true"
                  />
                </a>
              </Button>
            </div>
          </li>

          <!-- 7. Publish and availability -->
          <li class="flex gap-3">
            <Badge
              variant="secondary"
              class="mt-0.5 h-6 w-6 shrink-0 justify-center rounded-full"
            >
              7
            </Badge>
            <div class="min-w-0 flex-1 space-y-2">
              <p class="text-sm font-medium">
                {{ t("feishuLinkPreview.guide.step7.title") }}
              </p>
              <p class="text-sm text-muted-foreground">
                {{ t("feishuLinkPreview.guide.step7.body") }}
              </p>
              <Button
                variant="outline"
                size="sm"
                as-child
              >
                <a
                  :href="setup.links.versions"
                  v-bind="externalLinkAttrs"
                >
                  {{ t("feishuLinkPreview.guide.step7.open") }}
                  <ExternalLink
                    class="ml-1.5 h-3.5 w-3.5"
                    aria-hidden="true"
                  />
                </a>
              </Button>
            </div>
          </li>

          <!-- 8. Turn the switch on -->
          <li class="flex gap-3">
            <Badge
              variant="secondary"
              class="mt-0.5 h-6 w-6 shrink-0 justify-center rounded-full"
            >
              8
            </Badge>
            <div class="min-w-0 flex-1 space-y-2">
              <p class="text-sm font-medium">
                {{ t("feishuLinkPreview.guide.step8.title") }}
              </p>
              <p class="text-sm text-muted-foreground">
                {{ t("feishuLinkPreview.guide.step8.body") }}
              </p>
            </div>
          </li>

          <!-- 9. Verify -->
          <li class="flex gap-3">
            <Badge
              variant="secondary"
              class="mt-0.5 h-6 w-6 shrink-0 justify-center rounded-full"
            >
              9
            </Badge>
            <div class="min-w-0 flex-1 space-y-2">
              <p class="text-sm font-medium">
                {{ t("feishuLinkPreview.guide.step9.title") }}
              </p>
              <p class="text-sm text-muted-foreground">
                {{ t("feishuLinkPreview.guide.step9.body") }}
              </p>
            </div>
          </li>
        </ol>
      </div>
    </CardContent>
  </Card>
</template>

<script setup lang="ts">
import { AlertTriangle, Check, Copy, ExternalLink, Eye } from "lucide-vue-next";
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink } from "vue-router";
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
import { Label } from "@/components/ui/label";
import { useErrorHandler } from "@/composables/useErrorHandler";
import { useOneShot } from "@/composables/useTimers";
import { buildFeishuLinkPreviewSetup } from "@/utils/feishuLinkPreview";

/**
 * The Feishu console is outside the product, so this guide is where a
 * self-hosted deployment learns which capability, URL rules, callback, scope,
 * redirect and version its own self-built app needs. Every value is derived
 * from the workspace External URL and the provider's App ID, and the links open
 * the matching page in the operator's Feishu developer console.
 */
const props = defineProps<{
  externalUrl: string;
  appId: string;
  baseDomain: string;
}>();

const { t } = useI18n();
const { handleError } = useErrorHandler();

const externalLinkAttrs = {
  target: "_blank",
  rel: "noopener noreferrer",
} as const;

const setup = computed(() =>
  buildFeishuLinkPreviewSetup(props.externalUrl, props.appId, props.baseDomain)
);
const currentExternalUrl = computed(() => props.externalUrl.trim());
const hasAppId = computed(() => props.appId.trim() !== "");

const copiedKey = ref("");
let copiedKeyID = "";
const resetCopied = useOneShot(() => {
  if (copiedKey.value === copiedKeyID) {
    copiedKey.value = "";
  }
}, 2000);

async function copy(value: string, key: string) {
  try {
    await navigator.clipboard.writeText(value);
    copiedKey.value = key;
    copiedKeyID = key;
    resetCopied.start();
  } catch (error) {
    // The clipboard is a browser permission, not a server call: report it
    // instead of leaving a rejected promise with no visible feedback.
    handleError(error, "common.copyFailed");
  }
}
</script>
