<template>
  <Dialog
    :open="open"
    @update:open="onOpenChange"
  >
    <DialogContent
      class="max-h-[90vh] gap-0 overflow-hidden p-0 sm:max-w-4xl"
      @open-auto-focus="onOpenAutoFocus"
    >
      <div class="flex max-h-[90vh] min-h-0 flex-col">
        <DialogHeader class="shrink-0 border-b px-6 py-5">
          <DialogTitle>{{ title }}</DialogTitle>
          <DialogDescription>
            {{
              suggestion
                ? t("dataQuality.editor.suggestionPrefilledHint", { title: suggestionTitle })
                : t("dataQuality.composer.description")
            }}
          </DialogDescription>
        </DialogHeader>

        <!-- Two panes inside the dialog: the check catalogue on the left, the
             check's form on the right. Each scrolls on its own, so the type list
             stays reachable while a long parameter form is scrolled. -->
        <div class="flex min-h-0 flex-1 overflow-hidden">
          <aside
            ref="catalogue"
            class="w-64 shrink-0 space-y-4 overflow-auto border-r px-3 py-4"
          >
            <!-- Templates start a check from a ready-made config: the built-in
                 catalogue and the workspace's stored templates. They edit the
                 form only; saving stays the reader's decision. -->
            <div
              v-if="showTemplates"
              class="space-y-2 border-b pb-4"
            >
              <p class="px-2 text-xs font-medium tracking-wide text-muted-foreground uppercase">
                {{ t("dataQuality.composer.templates") }}
              </p>
              <div
                v-for="group in builtInTemplateGroups"
                :key="group.id"
                class="space-y-1"
              >
                <p class="px-2 text-xs font-medium text-muted-foreground">
                  {{ t(group.labelKey) }}
                </p>
                <button
                  v-for="template in group.templates"
                  :key="template.id"
                  type="button"
                  :data-template="template.id"
                  class="w-full rounded-md px-2 py-1.5 text-left transition-colors hover:bg-muted"
                  @click="applyTemplate(template)"
                >
                  <span class="block text-sm font-medium">
                    {{ templateLabel(template) }}
                  </span>
                  <span class="mt-0.5 block text-xs text-muted-foreground">
                    {{ templateSummary(template) }}
                  </span>
                </button>
              </div>

              <div
                v-if="canListTemplates"
                class="space-y-1"
              >
                <p class="px-2 text-xs font-medium text-muted-foreground">
                  {{ t("dataQuality.composer.workspaceTemplates") }}
                </p>
                <p
                  v-if="workspaceTemplatesLoading"
                  class="px-2 text-xs text-muted-foreground"
                >
                  {{ t("common.loading") }}
                </p>
                <div
                  v-else-if="workspaceTemplatesError"
                  class="space-y-1 px-2"
                >
                  <p class="text-xs text-muted-foreground">
                    {{ t("dataQuality.composer.workspaceTemplatesError") }}
                  </p>
                  <button
                    type="button"
                    class="text-xs font-medium text-primary underline underline-offset-4"
                    @click="loadWorkspaceTemplates"
                  >
                    {{ t("common.retry") }}
                  </button>
                </div>
                <p
                  v-else-if="workspaceTemplates.length === 0"
                  class="px-2 text-xs text-muted-foreground"
                >
                  {{ t("dataQuality.composer.workspaceTemplatesEmpty") }}
                </p>
                <template v-else>
                  <div
                    v-for="template in workspaceTemplates"
                    :key="template.id"
                    class="flex items-start gap-1"
                  >
                    <button
                      type="button"
                      :data-template="template.id"
                      class="min-w-0 flex-1 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-muted"
                      @click="applyTemplate(template)"
                    >
                      <span class="block text-sm font-medium">
                        {{ templateLabel(template) }}
                      </span>
                      <span
                        v-if="templateSummary(template)"
                        class="mt-0.5 block text-xs text-muted-foreground"
                      >
                        {{ templateSummary(template) }}
                      </span>
                    </button>
                    <Button
                      v-if="canManageTemplates"
                      variant="ghost"
                      size="icon"
                      class="mt-0.5 h-7 w-7 shrink-0"
                      :title="t('dataQuality.composer.manageTemplate')"
                      :data-manage-template="template.id"
                      @click="openManageTemplate(template)"
                    >
                      <Pencil class="h-3.5 w-3.5 text-muted-foreground" />
                    </Button>
                  </div>
                </template>
              </div>
            </div>

            <p class="px-2 text-xs font-medium tracking-wide text-muted-foreground uppercase">
              {{ t("dataQuality.composer.chooseType") }}
            </p>
            <div
              v-for="group in checkGroups"
              :key="group.id"
              class="space-y-1"
            >
              <p class="px-2 text-xs font-medium text-muted-foreground">
                {{ groupLabels[group.id] }}
              </p>
              <button
                v-for="ruleType in group.types"
                :key="ruleType"
                type="button"
                :data-rule-type="ruleType"
                :aria-pressed="ruleType === form.ruleType"
                class="w-full rounded-md px-2 py-1.5 text-left transition-colors"
                :class="
                  ruleType === form.ruleType
                    ? 'bg-primary/10 ring-1 ring-primary/40'
                    : 'hover:bg-muted'
                "
                @click="changeRuleType(ruleType)"
              >
                <span class="block text-sm font-medium">
                  {{ t(qualityRuleTypeKey(ruleType)) }}
                </span>
                <span class="mt-0.5 block text-xs text-muted-foreground">
                  {{ t(qualityRuleTypeDescriptionKey(ruleType)) }}
                </span>
              </button>
            </div>
          </aside>

          <div class="min-h-0 flex-1 space-y-5 overflow-auto px-6 py-5">
            <!-- The target is fixed by the page; an unusable GUID can only come
                 from a malformed route, so the dialog says so and disables save. -->
            <Alert
              v-if="!target"
              variant="destructive"
            >
              <AlertTriangle class="h-4 w-4" />
              <AlertTitle>{{ t("dataQuality.editor.targetTitle") }}</AlertTitle>
              <AlertDescription>
                {{ t("dataQuality.editor.targetEmpty") }}
              </AlertDescription>
            </Alert>

            <Alert
              v-if="issues.length > 0"
              variant="destructive"
            >
              <AlertTriangle class="h-4 w-4" />
              <AlertTitle>{{ t("dataQuality.editor.validationTitle") }}</AlertTitle>
              <AlertDescription>
                <ul class="list-disc space-y-1 pl-5">
                  <li
                    v-for="(issue, index) in issues"
                    :key="`${issue.key}-${index}`"
                  >
                    {{ t(issue.key, issue.params ?? {}) }}
                  </li>
                </ul>
              </AlertDescription>
            </Alert>

            <Alert
              v-if="saveError"
              variant="destructive"
            >
              <AlertTriangle class="h-4 w-4" />
              <AlertTitle>{{ t("dataQuality.editor.saveFailed") }}</AlertTitle>
              <AlertDescription class="break-words">
                {{ saveError }}
              </AlertDescription>
            </Alert>

            <div class="space-y-1">
              <h3 class="text-base font-medium">
                {{ t(qualityRuleTypeKey(form.ruleType)) }}
              </h3>
              <p
                v-if="selectedTypeDescription"
                class="text-sm text-muted-foreground"
              >
                {{ selectedTypeDescription }}
              </p>
              <p
                v-if="isViewTarget"
                class="text-sm text-muted-foreground"
              >
                {{ t("dataQuality.editor.ruleTypeViewHint") }}
              </p>
            </div>

            <section class="grid gap-4 sm:grid-cols-2">
              <div class="sm:col-span-2">
                <FormField
                  id="dq-composer-title"
                  v-model="form.title"
                  required
                  :label="t('dataQuality.editor.title')"
                  :placeholder="t('dataQuality.editor.titlePlaceholder')"
                />
              </div>
              <div class="space-y-2 sm:col-span-2">
                <Label for="dq-composer-description">
                  {{ t("dataQuality.editor.description") }}
                </Label>
                <textarea
                  id="dq-composer-description"
                  v-model="form.description"
                  class="min-h-20 w-full rounded-md border border-input bg-background px-3 py-2 text-sm"
                  :placeholder="t('dataQuality.editor.descriptionPlaceholder')"
                />
              </div>
            </section>

            <!-- How the check is graded: the fields every check has, independent
                 of its type. Scheduling belongs to the target workspace. -->
            <section class="space-y-3 border-t pt-4">
              <h3 class="text-base font-medium">
                {{ t("dataQuality.editor.basicsTitle") }}
              </h3>
              <div class="grid gap-4 sm:grid-cols-2">
                <div class="flex flex-col gap-1.5">
                  <Label for="dq-composer-severity">
                    {{ t("dataQuality.filterSeverity") }}
                  </Label>
                  <Select
                    :model-value="String(form.severity)"
                    @update:model-value="setSeverity"
                  >
                    <SelectTrigger id="dq-composer-severity">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="option in severityOptions"
                        :key="option.value"
                        :value="String(option.value)"
                      >
                        {{ t(option.key) }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div class="flex flex-col gap-1.5">
                  <Label for="dq-composer-enforcement">
                    {{ t("dataQuality.enforcement.label") }}
                  </Label>
                  <Select
                    :model-value="String(form.enforcement)"
                    @update:model-value="setEnforcement"
                  >
                    <SelectTrigger id="dq-composer-enforcement">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="option in enforcementOptions"
                        :key="option.value"
                        :value="String(option.value)"
                      >
                        {{ t(option.key) }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <p class="text-xs text-muted-foreground">
                    {{ t("dataQuality.enforcementHint") }}
                  </p>
                </div>

                <div class="flex flex-col gap-1.5">
                  <Label for="dq-composer-dimension">
                    {{ t("dataQuality.filterDimension") }}
                  </Label>
                  <Select
                    :model-value="String(form.dimension)"
                    @update:model-value="setDimension"
                  >
                    <SelectTrigger id="dq-composer-dimension">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="option in dimensionOptions"
                        :key="option.value"
                        :value="String(option.value)"
                      >
                        {{ t(option.key) }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div class="flex flex-col gap-1.5">
                  <Label for="dq-composer-frequency-tier">
                    {{ t("dataQuality.frequencyTierLabel") }}
                  </Label>
                  <Select
                    :model-value="String(form.frequencyTier)"
                    @update:model-value="setFrequencyTier"
                  >
                    <SelectTrigger id="dq-composer-frequency-tier">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="option in QUALITY_FREQUENCY_TIER_OPTIONS"
                        :key="option.value"
                        :value="String(option.value)"
                      >
                        {{ t(option.labelKey) }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <p class="text-sm text-muted-foreground">
                    {{ t("dataQuality.frequencyTierHint") }}
                  </p>
                </div>

                <p class="text-sm text-muted-foreground sm:col-span-2">
                  {{ t("dataQuality.composer.targetScheduleHint") }}
                </p>
              </div>
            </section>

            <!-- The typed parameters, through the same controlled form the
                 editor used; its threshold-unit select appears only where the
                 check type actually has a row total to measure against. -->
            <section class="space-y-3 border-t pt-4">
              <div class="space-y-1">
                <h3 class="text-base font-medium">
                  {{ t("dataQuality.editor.configTitle") }}
                </h3>
                <p class="text-sm text-muted-foreground">
                  {{ t("dataQuality.editor.configDescription") }}
                </p>
              </div>
              <RuleConfigForm
                v-model="form.config"
                v-model:threshold-metric="form.thresholdMetric"
                v-model:threshold-mode="form.thresholdMode"
                v-model:baseline="form.baseline"
                :rule-type="form.ruleType"
                :column-details="columns"
                :engine="engine"
              />
              <!-- Editing an existing check only: a new one has no history to
                   derive a threshold from. -->
              <QualityThresholdSuggestion
                v-if="rule && form.thresholdMode !== QualityThresholdMode.BASELINE"
                :rule="rule"
                :rule-type="form.ruleType"
                :threshold-metric="form.thresholdMetric"
                :null-metric="form.config.nullMetric"
                @apply="useThresholdSuggestion"
              />
            </section>

            <!-- Everything that is not a parameter of the check itself. Kept
                 collapsed so the common case stays short; an edit that already
                 carries any of them opens it. -->
            <details
              class="rounded-md border"
              :open="extraOpen"
              @toggle="onDetailsToggle"
            >
              <summary class="cursor-pointer px-4 py-3 text-sm font-medium select-none">
                {{ t("common.details") }}
              </summary>
              <div class="space-y-5 border-t px-4 py-4">
                <RuleFilterEditor
                  v-model="form.filter"
                  :columns="columns"
                />

                <RuleExecutionFields
                  v-model="form.config"
                  :rule-type="form.ruleType"
                  :engine="engine"
                  :meta-type="target?.metaType"
                />

                <UserSelect
                  id="dq-composer-owner"
                  v-model="form.owner"
                  :label="t('dataQuality.editor.owner')"
                  :hint="t('dataQuality.editor.ownerHint')"
                />

                <FormField
                  id="dq-composer-tags"
                  v-model="form.tags"
                  :label="t('dataQuality.editor.tags')"
                  :hint="t('dataQuality.editor.tagsHint')"
                />

                <div
                  v-if="isOnEmptyRelevant(form.ruleType)"
                  class="max-w-sm space-y-1.5"
                >
                  <Label for="dq-composer-on-empty">
                    {{ t("dataQuality.editor.onEmpty") }}
                  </Label>
                  <Select
                    :model-value="String(form.onEmpty)"
                    @update:model-value="setOnEmpty"
                  >
                    <SelectTrigger id="dq-composer-on-empty">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="behavior in EMPTY_BEHAVIORS"
                        :key="behavior"
                        :value="String(behavior)"
                      >
                        {{ t(qualityEmptyBehaviorKey(behavior)) }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <p class="text-sm text-muted-foreground">
                    {{ t("dataQuality.editor.onEmptyHint") }}
                  </p>
                  <!-- A count-change check's first run records the baseline and
                       has no verdict; PASS is the setting that spells that out. -->
                  <p
                    v-if="form.ruleType === QualityRuleType.ROW_COUNT_CHANGE"
                    class="text-sm text-muted-foreground"
                  >
                    {{ t("dataQuality.editor.onEmptyRowCountChangeHint") }}
                  </p>
                </div>
              </div>
            </details>
          </div>
        </div>

        <DialogFooter class="shrink-0 border-t px-6 py-4">
          <Button
            v-if="canSaveAsTemplate"
            variant="outline"
            class="mr-auto"
            :disabled="saving"
            data-save-template
            @click="openSaveAsTemplate"
          >
            <BookmarkPlus class="mr-2 h-4 w-4" />
            {{ t("dataQuality.composer.saveAsTemplate") }}
          </Button>
          <Button
            variant="outline"
            :disabled="saving"
            @click="close"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            :disabled="saving || !target || !canSave"
            @click="save"
          >
            {{
              saving
                ? t("dataQuality.composer.saving")
                : isEdit
                  ? t("dataQuality.editor.saveChanges")
                  : t("dataQuality.editor.create")
            }}
          </Button>
        </DialogFooter>
      </div>
    </DialogContent>
  </Dialog>

  <!-- Save the form as a workspace template. It sends the template only; the
       check itself stays unsaved, exactly like applying one never saves. -->
  <Dialog v-model:open="saveTemplateOpen">
    <DialogContent class="max-w-md">
      <DialogHeader>
        <DialogTitle>{{ t("dataQuality.composer.saveAsTemplate") }}</DialogTitle>
        <DialogDescription>
          {{ t("dataQuality.composer.saveAsTemplateHint") }}
        </DialogDescription>
      </DialogHeader>
      <div class="space-y-4">
        <FormField
          id="dq-save-template-title"
          v-model="saveTemplateTitle"
          required
          :label="t('dataQuality.composer.templateTitle')"
          :placeholder="t('dataQuality.composer.templateTitlePlaceholder')"
        />
        <div class="space-y-2">
          <Label for="dq-save-template-description">
            {{ t("dataQuality.composer.templateDescription") }}
          </Label>
          <textarea
            id="dq-save-template-description"
            v-model="saveTemplateDescription"
            class="min-h-20 w-full rounded-md border border-input bg-background px-3 py-2 text-sm"
            :placeholder="t('dataQuality.composer.templateDescriptionPlaceholder')"
          />
        </div>
        <p
          v-if="saveTemplateError"
          class="text-sm text-destructive"
        >
          {{ saveTemplateError }}
        </p>
      </div>
      <DialogFooter>
        <Button
          variant="outline"
          :disabled="saveTemplateSaving"
          @click="saveTemplateOpen = false"
        >
          {{ t("common.cancel") }}
        </Button>
        <Button
          :disabled="saveTemplateSaving"
          data-submit-template
          @click="saveAsTemplate"
        >
          {{
            saveTemplateSaving
              ? t("dataQuality.composer.savingTemplate")
              : t("common.save")
          }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>

  <!-- Rename or delete one workspace template. Built-ins never open this. -->
  <Dialog v-model:open="manageTemplateOpen">
    <DialogContent class="max-w-md">
      <DialogHeader>
        <DialogTitle>{{ t("dataQuality.composer.manageTemplate") }}</DialogTitle>
        <DialogDescription>
          {{ templateTypeLabel }}
        </DialogDescription>
      </DialogHeader>
      <div class="space-y-4">
        <FormField
          id="dq-manage-template-title"
          v-model="manageTemplateTitle"
          required
          :label="t('dataQuality.composer.templateTitle')"
        />
        <div class="space-y-2">
          <Label for="dq-manage-template-description">
            {{ t("dataQuality.composer.templateDescription") }}
          </Label>
          <textarea
            id="dq-manage-template-description"
            v-model="manageTemplateDescription"
            class="min-h-20 w-full rounded-md border border-input bg-background px-3 py-2 text-sm"
          />
        </div>
        <p
          v-if="manageTemplateError"
          class="text-sm text-destructive"
        >
          {{ manageTemplateError }}
        </p>
      </div>
      <DialogFooter>
        <Button
          v-if="canDeleteTemplate"
          variant="destructive"
          class="mr-auto"
          :disabled="manageTemplateSaving || manageTemplateDeleting"
          data-delete-template
          @click="deleteManagedTemplate"
        >
          <Trash2 class="mr-2 h-4 w-4" />
          {{ t("dataQuality.composer.deleteTemplate") }}
        </Button>
        <Button
          variant="outline"
          :disabled="manageTemplateSaving || manageTemplateDeleting"
          @click="manageTemplateOpen = false"
        >
          {{ t("common.cancel") }}
        </Button>
        <Button
          v-if="canUpdateTemplate"
          :disabled="manageTemplateSaving || manageTemplateDeleting"
          data-save-template-copy
          @click="saveManagedTemplate"
        >
          {{ t("common.save") }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
import { create } from "@bufbuild/protobuf";
import { AlertTriangle, BookmarkPlus, Pencil, Trash2 } from "lucide-vue-next";
import { computed, nextTick, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import {
  createQualityRule,
  createQualityRuleTemplate,
  deleteQualityRuleTemplate,
  listAllQualityRuleTemplates,
  previewQualityRule,
  updateQualityRule,
  updateQualityRuleTemplate,
} from "@/api/data-quality";
import { getMetadata, listAllMetadata } from "@/api/database";
import UserSelect from "@/components/common/UserSelect.vue";
import QualityThresholdSuggestion from "@/components/data-quality/QualityThresholdSuggestion.vue";
import RuleConfigForm from "@/components/data-quality/RuleConfigForm.vue";
import RuleExecutionFields from "@/components/data-quality/RuleExecutionFields.vue";
import RuleFilterEditor from "@/components/data-quality/RuleFilterEditor.vue";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import FormField from "@/components/ui/form-field/FormField.vue";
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
import { useAuthStore } from "@/store/modules/auth";
import { useInstanceStore } from "@/store/modules/instance";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  QualityDimension,
  QualityEmptyBehavior,
  QualityFrequencyTier,
  type QualityRule,
  QualityRuleEnforcement,
  QualityRuleState,
  type QualityRuleTemplate,
  QualityRuleTemplateSchema,
  QualityRuleType,
  QualitySeverity,
  type QualitySuggestion,
  QualityThresholdMetric,
  QualityThresholdMode,
  type QualityThresholdSuggestion as QualityThresholdSuggestionMessage,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import {
  QUALITY_FREQUENCY_TIER_OPTIONS,
  qualityDimensionKey,
  qualityEmptyBehaviorKey,
  qualityEnforcementKey,
  qualityRuleTypeDescriptionKey,
  qualityRuleTypeKey,
  qualitySeverityKey,
} from "@/utils/dataQuality";
import {
  allowedRuleTypes,
  applyThresholdSuggestion,
  computeUpdateMask,
  defaultOnEmptyForNewRule,
  emptyConfig,
  emptyRuleForm,
  formToRule,
  isOnEmptyRelevant,
  isThresholdMetricType,
  type RuleFormState,
  ruleToForm,
  suggestedDimension,
  type TargetColumnDetail,
  type TargetSelection,
  targetFromQuery,
  targetSelectionFromRule,
  trimmed,
  type ValidationIssue,
  validateRuleForm,
} from "@/utils/dataQualityForm";
import {
  formToRuleTemplate,
  ruleTemplateToForm,
  templateDescription,
  templateTitle,
  templateToCatalogueItem,
} from "@/utils/dataQualityRuleTemplate";
import { parseRuleError } from "@/utils/dataQualitySchema";
import { suggestionToEditorPrefill } from "@/utils/dataQualitySuggestion";
import {
  RULE_TEMPLATE_GROUPS,
  type RuleTemplate,
  templateForm,
} from "@/utils/dataQualityTemplate";
import {
  enumValuesFromColumnType,
  enumValuesFromSchemaType,
  qualifiedTypeSchema,
} from "@/utils/enumLabels";
import { parentGuid, unescapeGuidPart } from "@/utils/guid";

/**
 * The one authoring surface for a quality check: a dialog fixed to the target the
 * workspace already names.
 *
 * It creates and edits checks, and it accepts an AI draft (the suggestion's
 * prefill becomes the form, and saving accepts the suggestion in the same
 * request). The target is never picked here; filters, owner, tags and the empty
 * result behaviour live in the collapsible details section rather than a separate
 * editor page.
 *
 * With `rule` set the dialog edits that rule instead: the form starts from it and
 * saving sends only the fields that actually changed, so a rename does not rewrite
 * the config, and an edit with no change sends nothing at all.
 */

/** The pane the workspace opened the dialog from, which seeds the check type. */
type ComposerScope = "dataset" | "column";

/**
 * The single-column config field each check type fills from `initialColumn`.
 * A segment check groups by several columns, so it has no single field to fill.
 */
const SINGLE_COLUMN_FIELD: Partial<
  Record<QualityRuleType, keyof RuleFormState["config"]>
> = {
  [QualityRuleType.NULL_PERCENT]: "nullColumn",
  [QualityRuleType.UNIQUE]: "column",
  [QualityRuleType.ACCEPTED_VALUES]: "column",
  [QualityRuleType.RANGE]: "column",
  [QualityRuleType.REGEX]: "column",
  [QualityRuleType.STRING_LENGTH]: "column",
  [QualityRuleType.FRESHNESS]: "timestampColumn",
  [QualityRuleType.REFERENTIAL_INTEGRITY]: "childColumn",
  [QualityRuleType.AGGREGATE]: "aggregateColumn",
  [QualityRuleType.CROSS_COLUMN]: "leftColumn",
  [QualityRuleType.STANDARD_CODE]: "column",
};

/** The types a reader reaches for first, in the order the left pane lists them. */
const COMMON_TYPES = [
  QualityRuleType.ROW_COUNT,
  QualityRuleType.NULL_PERCENT,
  QualityRuleType.UNIQUE,
  QualityRuleType.ACCEPTED_VALUES,
  QualityRuleType.FRESHNESS,
  QualityRuleType.CUSTOM_SQL,
];

/** Dataset-level checks that are not in the common group. */
const DATASET_TYPES = [
  QualityRuleType.ROW_COUNT_CHANGE,
  QualityRuleType.SCHEMA_DRIFT,
];

/** Checks on one or several columns. */
const COLUMN_TYPES = [
  QualityRuleType.UNIQUE_COMBINATION,
  QualityRuleType.RANGE,
  QualityRuleType.REGEX,
  QualityRuleType.STRING_LENGTH,
  QualityRuleType.REFERENTIAL_INTEGRITY,
  QualityRuleType.STANDARD_CODE,
];

/** The remaining types: relations, grouping, aggregates and expressions. */
const ADVANCED_TYPES = [
  QualityRuleType.CROSS_COLUMN,
  QualityRuleType.GROUP_CHECK,
  QualityRuleType.SEGMENT_CHECK,
  QualityRuleType.AGGREGATE,
  QualityRuleType.CROSS_TABLE,
  QualityRuleType.CEL_EXPRESSION,
];

type CheckGroupId = "common" | "dataset" | "column" | "advanced";

/** The catalogue's sections, in the order the left pane renders them. */
const CHECK_GROUPS: Array<{ id: CheckGroupId; types: QualityRuleType[] }> = [
  { id: "common", types: COMMON_TYPES },
  { id: "dataset", types: DATASET_TYPES },
  { id: "column", types: COLUMN_TYPES },
  { id: "advanced", types: ADVANCED_TYPES },
];

const EMPTY_BEHAVIORS = [
  QualityEmptyBehavior.NOT_EVALUATED,
  QualityEmptyBehavior.PASS,
  QualityEmptyBehavior.FAIL,
];

const props = withDefaults(
  defineProps<{
    open: boolean;
    /** The metadata GUID of the target the rule belongs to. */
    targetGuid: string;
    metaType: MetaType;
    /** The target's display name, used in the create title. */
    targetLabel: string;
    /** The rule to edit; absent means the dialog creates a new one. */
    rule?: QualityRule;
    /** An AI draft to prefill from; saving accepts it in the same request. */
    suggestion?: QualitySuggestion;
    /** The contract's default severity for new rules; UNSPECIFIED keeps the form's. */
    defaultSeverity?: QualitySeverity;
    /** Where the workspace opened the dialog from, which seeds the check type. */
    scope?: ComposerScope;
    /** A column the workspace named, written into the first single-column field. */
    initialColumn?: string;
    /**
     * The target's columns as the workspace already read them. When non-empty the
     * dialog uses these and makes no metadata request of its own.
     */
    columnDetails?: TargetColumnDetail[];
    /** The caller's target-scoped write/run permissions, from the workspace page. */
    canCreate?: boolean;
    canUpdate?: boolean;
    canRun?: boolean;
  }>(),
  {
    defaultSeverity: QualitySeverity.UNSPECIFIED,
    initialColumn: "",
    columnDetails: () => [],
    canCreate: false,
    canUpdate: false,
    canRun: false,
  }
);

const emit = defineEmits<{
  "update:open": [open: boolean];
  saved: [rule: QualityRule];
}>();

const { t } = useI18n();
const { formatError } = useErrorMessage();
const authStore = useAuthStore();

const isEdit = computed(() => props.rule !== undefined);
// The target page resolves the caller's target-scoped permissions; the workspace
// permission stays the fallback for surfaces that do not pass one.
const canSave = computed(() =>
  isEdit.value
    ? props.canUpdate ||
      authStore.hasPermission("metaxisdata.dataQuality.rules.update")
    : props.canCreate ||
      authStore.hasPermission("metaxisdata.dataQuality.rules.create")
);
// Preview is a separate permission on the service (`rules.run`): a role allowed
// to author a rule may still not run one, so the dry run is only attempted when
// it can succeed — same rule the old editor followed.
const canPreview = computed(
  () =>
    props.canRun || authStore.hasPermission("metaxisdata.dataQuality.rules.run")
);
// Workspace templates are a separate resource from checks: reading them is one
// permission, writing the catalogue is another.
const canListTemplates = computed(() =>
  authStore.hasPermission("metaxisdata.dataQuality.templates.list")
);
const canCreateTemplate = computed(() =>
  authStore.hasPermission("metaxisdata.dataQuality.templates.create")
);
const canUpdateTemplate = computed(() =>
  authStore.hasPermission("metaxisdata.dataQuality.templates.update")
);
const canDeleteTemplate = computed(() =>
  authStore.hasPermission("metaxisdata.dataQuality.templates.delete")
);
const canManageTemplates = computed(
  () => canUpdateTemplate.value || canDeleteTemplate.value
);

/** The suggestion's draft, as the form it would open as. */
const suggestionPrefill = computed(() =>
  props.suggestion ? suggestionToEditorPrefill(props.suggestion) : undefined
);

/**
 * The fixed target: the edited rule's own, the draft's own, or the page's GUID and
 * meta type. `rule` wins over `suggestion`; the two are never set together.
 */
const target = computed<TargetSelection | undefined>(() => {
  if (props.rule) {
    return targetSelectionFromRule(props.rule);
  }
  if (suggestionPrefill.value?.target) {
    return suggestionPrefill.value.target;
  }
  return targetFromQuery(props.targetGuid, String(props.metaType));
});

/** The metadata GUID whose columns the config fields suggest. */
const columnGuid = computed(() => target.value?.guid ?? props.targetGuid);

const form = ref<RuleFormState>(emptyRuleForm());
/**
 * Whether the current form can be saved as a workspace template. The server
 * refuses a segment check (its grouping columns are target-bound) and an
 * accepted-values check with a dynamic source (the reference column or query is
 * target-bound), so the action is hidden instead of failing after the reader
 * typed a title.
 */
const canSaveAsTemplate = computed(() => {
  if (!canCreateTemplate.value) {
    return false;
  }
  if (form.value.ruleType === QualityRuleType.SEGMENT_CHECK) {
    return false;
  }
  return !(
    form.value.ruleType === QualityRuleType.ACCEPTED_VALUES &&
    (form.value.config.acceptedSource ?? "list") !== "list"
  );
});
/**
 * The target engine, which decides which rule types, aggregates and sampling
 * methods are offered. The instance cache serves every page; a failed read
 * leaves it unknown rather than hiding a stored choice, and validation only
 * refuses what it can prove.
 */
const engine = ref<Engine | undefined>();
const instanceStore = useInstanceStore();
/** The check-type catalogue pane, focused on the selected type when the dialog opens. */
const catalogue = ref<HTMLElement | null>(null);
const columns = ref<TargetColumnDetail[]>([]);
/**
 * The enum types one schema declares, cached per schema GUID for this dialog.
 * The accepted-values editor names an enum column's declared labels, and a
 * dialog reopened on the same target must not re-read the schema.
 */
const schemaEnumTypes = new Map<string, Record<string, string[]>>();
/** Whether the page handed the columns down, so no metadata read is needed. */
const hasProvidedColumns = computed(() => props.columnDetails.length > 0);
const columnNames = computed(() => columns.value.map((column) => column.name));
const issues = ref<ValidationIssue[]>([]);
const saveError = ref("");
const saving = ref(false);
/** Whether the details section starts open. */
const extraOpen = ref(false);
/** The column the workspace named, kept across type changes. */
const prefillColumn = ref("");
/** The edit baseline the update mask is computed against. */
let originalForm: RuleFormState | undefined;
let originalTarget: TargetSelection | undefined;

/** The save-as-template dialog's form. */
const saveTemplateOpen = ref(false);
const saveTemplateTitle = ref("");
const saveTemplateDescription = ref("");
const saveTemplateSaving = ref(false);
const saveTemplateError = ref("");

/** The manage dialog: rename or delete one workspace template. */
const manageTemplateOpen = ref(false);
const managingTemplate = ref<RuleTemplate>();
const manageTemplateTitle = ref("");
const manageTemplateDescription = ref("");
const manageTemplateSaving = ref(false);
const manageTemplateDeleting = ref(false);
const manageTemplateError = ref("");

/** The check types the target can watch, in catalogue order. */
const checkGroups = computed(() => {
  const allowed = allowedRuleTypes(props.metaType, engine.value);
  return CHECK_GROUPS.map((group) => ({
    id: group.id,
    types: group.types.filter((ruleType) => allowed.includes(ruleType)),
  })).filter((group) => group.types.length > 0);
});

/**
 * The built-in templates the current target can use. A template is a starting
 * point for a new check, so an edit and a prefilled draft keep their own form.
 */
const builtInTemplateGroups = computed(() => {
  if (isEdit.value || props.suggestion) {
    return [];
  }
  const allowed = allowedRuleTypes(props.metaType, engine.value);
  return RULE_TEMPLATE_GROUPS.map((group) => ({
    id: group.id,
    labelKey: group.labelKey,
    templates: group.templates.filter((template) =>
      allowed.includes(template.ruleType)
    ),
  })).filter((group) => group.templates.length > 0);
});

/** The stored templates the dialog has read, before the target filter. */
const workspaceTemplateMessages = ref<QualityRuleTemplate[]>([]);
const workspaceTemplatesLoading = ref(false);
const workspaceTemplatesError = ref(false);

/**
 * The workspace templates the target can use, in the catalogue shape. A stored
 * template names a check type; one a view cannot run is left out, like a
 * built-in it could not use.
 */
const workspaceTemplates = computed<RuleTemplate[]>(() => {
  const allowed = allowedRuleTypes(props.metaType, engine.value);
  return workspaceTemplateMessages.value
    .filter((template) => allowed.includes(template.ruleType))
    .map(templateToCatalogueItem);
});

/**
 * The Templates section is a new-check affordance: an edit and a prefilled draft
 * keep their own form. It also stays visible when only workspace templates exist.
 */
const showTemplates = computed(
  () =>
    !isEdit.value &&
    !props.suggestion &&
    (builtInTemplateGroups.value.length > 0 || canListTemplates.value)
);

/** The catalogue section headings; one literal key per group, translated. */
const groupLabels = computed<Record<CheckGroupId, string>>(() => ({
  common: t("dataQuality.composer.commonGroup"),
  dataset: t("dataQuality.composer.datasetGroup"),
  column: t("dataQuality.composer.columnGroup"),
  advanced: t("dataQuality.composer.advancedGroup"),
}));

const selectedTypeDescription = computed(() => {
  const key = qualityRuleTypeDescriptionKey(form.value.ruleType);
  return key ? t(key) : "";
});

/** Views and materialized views accept table-level rules only. */
const isViewTarget = computed(
  () =>
    props.metaType === MetaType.VIEW ||
    props.metaType === MetaType.MATERIALIZED_VIEW
);

const dimensionOptions = [
  QualityDimension.COMPLETENESS,
  QualityDimension.VALIDITY,
  QualityDimension.UNIQUENESS,
  QualityDimension.CONSISTENCY,
  QualityDimension.TIMELINESS,
  QualityDimension.ACCURACY,
].map((value) => ({ value, key: qualityDimensionKey(value) }));

const severityOptions = [
  QualitySeverity.WARNING,
  QualitySeverity.ERROR,
  QualitySeverity.CRITICAL,
].map((value) => ({ value, key: qualitySeverityKey(value) }));

// Both states are offered; UNSPECIFIED is not a choice, it is what an older rule
// reads as, and the form normalizes it to WARN_ONLY.
const enforcementOptions = [
  QualityRuleEnforcement.WARN_ONLY,
  QualityRuleEnforcement.BLOCK,
].map((value) => ({ value, key: qualityEnforcementKey(value) }));

const title = computed(() => {
  const rule = props.rule;
  if (rule) {
    return t("dataQuality.composer.editTitle", {
      title: rule.title || rule.name.split("/").pop() || rule.name,
    });
  }
  return t("dataQuality.composer.title", { target: props.targetLabel });
});

/** The draft's own title, for the prefill hint above the form. */
const suggestionTitle = computed(
  () =>
    suggestionPrefill.value?.form.title ||
    props.suggestion?.name.split("/").pop() ||
    ""
);

/** The type a create starts on: the workspace's scope, else the target default. */
function initialRuleType(): QualityRuleType {
  const allowed = allowedRuleTypes(props.metaType, engine.value);
  const preferred =
    props.scope === "column"
      ? QualityRuleType.NULL_PERCENT
      : props.scope === "dataset"
        ? QualityRuleType.ROW_COUNT
        : undefined;
  if (preferred !== undefined && allowed.includes(preferred)) {
    return preferred;
  }
  return allowed.includes(QualityRuleType.ROW_COUNT)
    ? QualityRuleType.ROW_COUNT
    : (allowed[0] ?? QualityRuleType.ROW_COUNT);
}

/** A detached copy of a prefill form, so the cached draft cannot be mutated. */
function cloneForm(source: RuleFormState): RuleFormState {
  return {
    ...source,
    filter: source.filter.map((clause) => ({ ...clause })),
    config: {
      ...source.config,
      expectedColumns:
        source.config.expectedColumns?.map((column) => ({ ...column })) ?? [],
    },
  };
}

/** Applies the contract's defaults that every new form starts from. */
function applyContractDefaults(form: RuleFormState) {
  if (props.defaultSeverity !== QualitySeverity.UNSPECIFIED) {
    form.severity = props.defaultSeverity;
  }
  const onEmpty = defaultOnEmptyForNewRule(form.ruleType);
  if (onEmpty !== undefined) {
    form.onEmpty = onEmpty;
  }
}

/** The form a new rule starts from: the contract's defaults, else the built-ins. */
function initialForm(): RuleFormState {
  const form = emptyRuleForm(initialRuleType());
  applyContractDefaults(form);
  return form;
}

/** Writes a column into the config field its check type reads. */
function applyColumn(ruleType: QualityRuleType, column: string) {
  const field = SINGLE_COLUMN_FIELD[ruleType];
  if (!field || column === "") {
    return;
  }
  // Every mapped field is a string-valued column name.
  (form.value.config as Record<string, string>)[field] = column;
}

/** The single column the current config already names, if it names one. */
function currentSingleColumn(): string {
  const field = SINGLE_COLUMN_FIELD[form.value.ruleType];
  if (!field) {
    return "";
  }
  const value = form.value.config[field];
  return typeof value === "string" ? value.trim() : "";
}

/** True when the details section already carries something worth showing. */
function hasDetails(form: RuleFormState): boolean {
  return (
    form.owner !== "" ||
    form.tags !== "" ||
    form.filter.length > 0 ||
    form.config.sampleMethod !== "none" ||
    trimmed(form.config.timeoutSeconds) !== ""
  );
}

/**
 * The form each opening starts from: the rule being edited, the AI draft, or a
 * blank new one carrying the contract's defaults and the workspace's scope.
 * Closing resets too, so a reopened dialog never shows stale values or errors.
 */
function reset(template?: RuleTemplate) {
  const rule = props.rule;
  const prefill = suggestionPrefill.value;
  prefillColumn.value = "";
  originalForm = undefined;
  originalTarget = undefined;
  if (rule) {
    form.value = ruleToForm(rule);
    originalForm = ruleToForm(rule);
    originalTarget = targetSelectionFromRule(rule);
  } else if (prefill) {
    form.value = cloneForm(prefill.form);
  } else if (template) {
    form.value = cloneForm(
      template.template
        ? ruleTemplateToForm(template.template)
        : templateForm(template)
    );
    // A workspace template carries its own copy; a built-in one names i18n keys.
    if (!template.template) {
      form.value.title = t(template.titleKey);
      form.value.description = t(template.descriptionKey);
    }
    // The contract's default severity still wins over the template's stored one,
    // like it does for every other new check. A template that stated its own
    // on_empty keeps that statement; the type default only fills the blank case.
    // Only workspace templates carry a stored config (and thus an on_empty); a
    // built-in preset patches config fields only and never states one.
    const explicitOnEmpty =
      template.template !== undefined &&
      template.template.config?.onEmpty !== undefined &&
      template.template.config.onEmpty !== QualityEmptyBehavior.UNSPECIFIED;
    const templateOnEmpty = form.value.onEmpty;
    applyContractDefaults(form.value);
    if (explicitOnEmpty) {
      form.value.onEmpty = templateOnEmpty;
    }
    prefillColumn.value = props.initialColumn.trim();
    applyColumn(form.value.ruleType, prefillColumn.value);
  } else {
    prefillColumn.value = props.initialColumn.trim();
    form.value = initialForm();
    applyColumn(form.value.ruleType, prefillColumn.value);
  }
  extraOpen.value = hasDetails(form.value);
  columns.value = hasProvidedColumns.value ? [...props.columnDetails] : [];
  issues.value = [];
  saveError.value = "";
  saving.value = false;
}

/** Fill the new-check form from a template; saving is still manual. */
function applyTemplate(template: RuleTemplate) {
  reset(template);
}

/** The title a template entry renders as: stored copy, else its i18n key. */
function templateLabel(template: RuleTemplate): string {
  return templateTitle(template, (key) => t(key));
}

/** The description a template entry renders as: stored copy, else its i18n key. */
function templateSummary(template: RuleTemplate): string {
  return templateDescription(template, (key) => t(key));
}

/**
 * Read the workspace templates. A failed read is quiet: the dialog still opens
 * with the built-ins and the form, and the aside offers a retry.
 */
async function loadWorkspaceTemplates() {
  if (!canListTemplates.value) {
    return;
  }
  workspaceTemplatesLoading.value = true;
  workspaceTemplatesError.value = false;
  try {
    const templates = await listAllQualityRuleTemplates();
    if (!props.open) {
      return;
    }
    workspaceTemplateMessages.value = templates;
  } catch {
    if (props.open) {
      workspaceTemplateMessages.value = [];
      workspaceTemplatesError.value = true;
    }
  } finally {
    if (props.open) {
      workspaceTemplatesLoading.value = false;
    }
  }
}

/** Open the save-as-template dialog with the check's own copy as the seed. */
function openSaveAsTemplate() {
  saveTemplateTitle.value =
    form.value.title.trim() || t(qualityRuleTypeKey(form.value.ruleType));
  saveTemplateDescription.value = form.value.description.trim();
  saveTemplateError.value = "";
  saveTemplateOpen.value = true;
}

/**
 * Create the template from the current form. It never saves the check: the form
 * stays open and the catalogue refreshes in the aside.
 */
async function saveAsTemplate() {
  const title = saveTemplateTitle.value.trim();
  if (!title) {
    saveTemplateError.value = t("dataQuality.composer.templateTitleRequired");
    return;
  }
  saveTemplateSaving.value = true;
  saveTemplateError.value = "";
  try {
    await createQualityRuleTemplate(
      formToRuleTemplate(form.value, {
        title,
        description: saveTemplateDescription.value,
      })
    );
    notify.success(t("dataQuality.composer.templateSaved"));
    saveTemplateOpen.value = false;
    if (canListTemplates.value) {
      await loadWorkspaceTemplates();
    }
  } catch (e: unknown) {
    saveTemplateError.value = formatError(
      e,
      "dataQuality.composer.templateSaveFailed"
    );
  } finally {
    saveTemplateSaving.value = false;
  }
}

/** The check type the manage dialog is editing, for its description line. */
const templateTypeLabel = computed(() => {
  const ruleType = managingTemplate.value?.ruleType;
  return ruleType === undefined ? "" : t(qualityRuleTypeKey(ruleType));
});

/** Open the manage dialog for one stored template; built-ins are read-only. */
function openManageTemplate(template: RuleTemplate) {
  if (!template.template) {
    return;
  }
  managingTemplate.value = template;
  manageTemplateTitle.value = template.title ?? "";
  manageTemplateDescription.value = template.description ?? "";
  manageTemplateError.value = "";
  manageTemplateOpen.value = true;
}

/** Rename the managed template, sending only its copy fields. */
async function saveManagedTemplate() {
  const template = managingTemplate.value?.template;
  if (!template || !canUpdateTemplate.value) {
    return;
  }
  const title = manageTemplateTitle.value.trim();
  if (!title) {
    manageTemplateError.value = t("dataQuality.composer.templateTitleRequired");
    return;
  }
  const updated = create(QualityRuleTemplateSchema, template);
  updated.title = title;
  updated.description = manageTemplateDescription.value.trim();
  manageTemplateSaving.value = true;
  manageTemplateError.value = "";
  try {
    await updateQualityRuleTemplate(updated, ["title", "description"]);
    notify.success(t("dataQuality.composer.templateUpdated"));
    manageTemplateOpen.value = false;
    await loadWorkspaceTemplates();
  } catch (e: unknown) {
    manageTemplateError.value = formatError(
      e,
      "dataQuality.composer.templateSaveFailed"
    );
  } finally {
    manageTemplateSaving.value = false;
  }
}

/** Delete the managed template. Checks created from it are unaffected. */
async function deleteManagedTemplate() {
  const template = managingTemplate.value?.template;
  if (!template || !canDeleteTemplate.value) {
    return;
  }
  manageTemplateDeleting.value = true;
  manageTemplateError.value = "";
  try {
    await deleteQualityRuleTemplate(template.name);
    notify.success(t("dataQuality.composer.templateDeleted"));
    manageTemplateOpen.value = false;
    await loadWorkspaceTemplates();
  } catch (e: unknown) {
    manageTemplateError.value = formatError(
      e,
      "dataQuality.composer.templateDeleteFailed"
    );
  } finally {
    manageTemplateDeleting.value = false;
  }
}

function changeRuleType(ruleType: QualityRuleType) {
  if (ruleType === form.value.ruleType) {
    return;
  }
  // A new type is a new config arm: the old values belong to controls that are
  // no longer rendered, so they are cleared rather than sent along. The execution
  // settings are type-independent, so they follow the reader across the change.
  // The column the workspace named (or the one already typed) follows too.
  const column = currentSingleColumn() || prefillColumn.value;
  const previous = form.value.config;
  form.value.ruleType = ruleType;
  form.value.config = {
    ...emptyConfig(),
    timeoutSeconds: previous.timeoutSeconds,
    sampleMethod: previous.sampleMethod,
    sampleMaxRows: previous.sampleMaxRows,
    samplePercent: previous.samplePercent,
  };
  form.value.dimension = suggestedDimension(ruleType);
  if (!isThresholdMetricType(ruleType)) {
    form.value.thresholdMetric = QualityThresholdMetric.COUNT;
  }
  // Only a new check adopts the type's own empty behaviour; an edit keeps what
  // was saved, exactly like the config itself.
  if (!isEdit.value) {
    form.value.onEmpty =
      defaultOnEmptyForNewRule(ruleType) ?? emptyRuleForm(ruleType).onEmpty;
  }
  applyColumn(ruleType, column);
  issues.value = [];
  saveError.value = "";
}

function setDimension(value: unknown) {
  form.value.dimension = Number(value) as QualityDimension;
}

function setSeverity(value: unknown) {
  form.value.severity = Number(value) as QualitySeverity;
}

function setEnforcement(value: unknown) {
  form.value.enforcement = Number(value) as QualityRuleEnforcement;
}

/**
 * The check's run cadence. It is scheduling metadata, not part of the rule
 * definition: the server records it without appending a revision.
 */
function setFrequencyTier(value: unknown) {
  form.value.frequencyTier = Number(value) as QualityFrequencyTier;
}

function setOnEmpty(value: unknown) {
  form.value.onEmpty = Number(value) as QualityEmptyBehavior;
}

/**
 * Fill the form from the suggested thresholds. Reading a suggestion is not a
 * save: the form now holds the values and the reader still has to submit the
 * check, which is what lets them adjust a bound before committing it.
 */
function useThresholdSuggestion(suggestion: QualityThresholdSuggestionMessage) {
  form.value = applyThresholdSuggestion(form.value, suggestion);
  issues.value = [];
  saveError.value = "";
  notify.success(t("dataQuality.trend.suggestion.applied"));
}

function onDetailsToggle(event: Event) {
  extraOpen.value = (event.target as HTMLDetailsElement).open;
}

/**
 * Column suggestions for the config fields. The workspace already reads the
 * target's columns with its own payload and hands them down, so those are used
 * verbatim: a VIEW or an EXTERNAL_TABLE has no registry column rows to list, and
 * a metadata read would only empty the pickers. Only a dialog used on its own
 * (with no list handed in) falls back to reading them.
 *
 * The fallback read is best effort: every column control accepts free text, so
 * the dialog keeps working when it fails.
 */
async function loadColumns() {
  if (hasProvidedColumns.value) {
    columns.value = [...props.columnDetails];
    if (target.value) {
      void applyColumnEnumValues(target.value);
    }
    return;
  }
  const guid = columnGuid.value;
  try {
    const items = await listAllMetadata({
      parentGuid: guid,
      metaType: MetaType.COLUMN,
    });
    if (!props.open || guid !== columnGuid.value) {
      return;
    }
    columns.value = items.map((item) => {
      const value = item.type.value as
        | { name?: string; type?: string; nullable?: boolean }
        | undefined;
      return {
        name: value?.name ?? item.guid,
        type: value?.type ?? "",
        nullable: value?.nullable ?? true,
      };
    });
    if (target.value && guid === columnGuid.value) {
      void applyColumnEnumValues(target.value);
    }
  } catch {
    if (props.open && guid === columnGuid.value) {
      columns.value = [];
    }
  }
}

/** The enum labels one schema's registry metadata declares, by type name. */
async function loadSchemaEnumTypes(
  schemaGuid: string
): Promise<Record<string, string[]>> {
  const cached = schemaEnumTypes.get(schemaGuid);
  if (cached) {
    return cached;
  }
  const declared: Record<string, string[]> = {};
  try {
    const response = await getMetadata({
      guid: schemaGuid,
      metaType: MetaType.SCHEMA,
    });
    const metadata = response.metadata;
    if (metadata?.type.case === "schemaMetadata") {
      for (const enumType of metadata.type.value.enumTypes) {
        if (enumType.values.length > 0) {
          declared[enumType.name] = enumType.values;
        }
      }
    }
  } catch {
    // The hints are best effort: a failed read leaves the column without labels
    // and the server still refuses a value the enum cannot hold.
  }
  schemaEnumTypes.set(schemaGuid, declared);
  return declared;
}

/**
 * Adds the declared enum labels to the current columns, best effort. The MySQL
 * family and ClickHouse spell them inline in the column type; PostgreSQL keeps
 * them in the target schema's metadata, read once per schema.
 */
async function applyColumnEnumValues(
  selection: TargetSelection
): Promise<void> {
  const current = columns.value;
  if (!props.open || target.value?.guid !== selection.guid) {
    return;
  }
  if (current.length === 0) {
    return;
  }
  // The schema is the target's parent object, so its GUID is the target GUID
  // without the last segment: no name has to be re-escaped to address it.
  const schemaGuid = parentGuid(selection.guid);
  const schema = unescapeGuidPart(
    schemaGuid.slice(schemaGuid.lastIndexOf(";") + 1)
  );
  const mayHaveSchemaEnums =
    engine.value === Engine.POSTGRES &&
    schema !== "" &&
    current.some((column) => qualifiedTypeSchema(column.type) !== "");
  let enumTypes: Record<string, string[]> = {};
  if (mayHaveSchemaEnums) {
    try {
      enumTypes = await loadSchemaEnumTypes(schemaGuid);
    } catch {
      // The hints are best effort: a failed read leaves the column without
      // labels and the server still refuses a value the enum cannot hold.
      return;
    }
    if (!props.open || target.value?.guid !== selection.guid) {
      return;
    }
  }
  // A newer load replaced the list while the schema metadata was in flight; it
  // owns the list now, so this enrichment is stale.
  if (columns.value !== current) {
    return;
  }
  columns.value = current.map((column) => {
    const inline = enumValuesFromColumnType(column.type);
    const declared =
      inline.length > 0
        ? inline
        : enumValuesFromSchemaType(column.type, enumTypes, schema);
    return declared.length > 0 ? { ...column, enumValues: declared } : column;
  });
}

/**
 * Resolve the engine of the target's instance. It is a cache read after the
 * first dialog opens, and a superseded load (the target changed while the list
 * was in flight) is dropped so the control never describes the wrong engine.
 */
watch(
  () => target.value?.path.instance.trim() ?? "",
  async (instance) => {
    if (instance === "") {
      engine.value = undefined;
      return;
    }
    try {
      await instanceStore.ensureLoaded();
    } catch {
      // The engine stays unknown; the sampling control keeps the methods it
      // cannot rule out, and the server remains the authority on the save.
    }
    if (target.value?.path.instance.trim() !== instance) {
      return;
    }
    engine.value = instanceStore.byName(`instances/${instance}`)?.engine;
    if (engine.value && target.value && props.open) {
      void applyColumnEnumValues(target.value);
    }
  },
  { immediate: true }
);

watch(
  () => [props.open, props.rule?.name, props.suggestion?.name] as const,
  ([isOpen]) => {
    reset();
    if (isOpen) {
      void loadColumns();
      if (!isEdit.value && !props.suggestion) {
        void loadWorkspaceTemplates();
      }
    }
  },
  { immediate: true }
);

/**
 * The workspace reads the target's columns with the workspace payload, so they
 * can arrive after the dialog opened; a non-empty hand-down replaces whatever
 * the dialog had. An emptied hand-down falls back to the metadata read again.
 */
watch(
  () => props.columnDetails,
  (next) => {
    if (next.length > 0) {
      columns.value = [...next];
      if (target.value) {
        void applyColumnEnumValues(target.value);
      }
      return;
    }
    if (props.open) {
      void loadColumns();
    }
  },
  { deep: true }
);

function close() {
  emit("update:open", false);
}

function onOpenChange(value: boolean) {
  if (value) {
    return;
  }
  close();
}

/**
 * Focus the check type the dialog already selected instead of the first item in
 * the catalogue. Radix autofocuses the first tabbable element, which in edit mode
 * left a focus ring on an unrelated type at the top of the list while the selected
 * one sat below the fold.
 */
function onOpenAutoFocus(event: Event) {
  event.preventDefault();
  void nextTick(() => {
    const selected = catalogue.value?.querySelector<HTMLButtonElement>(
      `button[data-rule-type="${form.value.ruleType}"]`
    );
    selected?.focus({ preventScroll: true });
    selected?.scrollIntoView({ block: "nearest" });
  });
}

/** The server's own wording for a rejected rule, rendered in place. */
function saveFailure(e: unknown) {
  saveError.value = parseRuleError(
    formatError(e, "dataQuality.editor.saveFailed")
  ).message;
}

/**
 * Compile and probe the rule without saving it. Returns false when the server
 * rejected it; the message is already in the dialog.
 */
async function runPreview(rule: QualityRule): Promise<boolean> {
  try {
    await previewQualityRule(rule);
    return true;
  } catch (e: unknown) {
    saveFailure(e);
    return false;
  }
}

/**
 * Validate, dry-run when allowed, then create or update. The dry run turns a rule
 * that cannot compile into an inline message instead of a write failure; a caller
 * without `rules.run` skips it and lets the write carry the verdict.
 */
async function save() {
  if (!canSave.value || saving.value) {
    return;
  }
  saveError.value = "";
  issues.value = validateRuleForm(
    form.value,
    target.value,
    columnNames.value,
    engine.value
  );
  if (issues.value.length > 0 || !target.value) {
    return;
  }
  if (props.rule) {
    await saveEdit(props.rule, target.value);
  } else {
    await saveCreate(target.value);
  }
}

async function saveCreate(selection: TargetSelection) {
  const rule = formToRule(form.value, { target: selection });
  rule.state = QualityRuleState.ENABLED;
  // A rule created from a draft accepts the suggestion in the same request: the
  // server takes the target from the suggestion and decides it server-side.
  const suggestionName = props.suggestion?.name ?? "";
  saving.value = true;
  try {
    if (canPreview.value && !(await runPreview(rule))) {
      return;
    }
    let created: QualityRule;
    try {
      created = await createQualityRule(rule, suggestionName);
    } catch (e: unknown) {
      // The server's Invalid message names the field or the compiled-SQL
      // problem; showing it here keeps the form and its input intact.
      saveFailure(e);
      return;
    }
    notify.success(t("dataQuality.editor.created"));
    emit("saved", created);
    emit("update:open", false);
  } finally {
    saving.value = false;
  }
}

/**
 * An edit sends only the fields that changed. The local mask runs before the dry
 * run, so a save with nothing to record closes the dialog instead of sending a
 * request whose only possible answer is "no changes".
 */
async function saveEdit(original: QualityRule, selection: TargetSelection) {
  const rule = formToRule(form.value, { base: original, target: selection });
  const mask = computeUpdateMask(
    { form: originalForm ?? form.value, target: originalTarget },
    { form: form.value, target: selection }
  );
  if (mask.length === 0) {
    notify.info(t("dataQuality.editor.noChanges"));
    emit("update:open", false);
    return;
  }
  saving.value = true;
  try {
    if (canPreview.value && !(await runPreview(rule))) {
      return;
    }
    let updated: QualityRule;
    try {
      updated = await updateQualityRule(rule, mask);
    } catch (e: unknown) {
      saveFailure(e);
      return;
    }
    notify.success(t("dataQuality.editor.updated"));
    emit("saved", updated);
    emit("update:open", false);
  } finally {
    saving.value = false;
  }
}
</script>
