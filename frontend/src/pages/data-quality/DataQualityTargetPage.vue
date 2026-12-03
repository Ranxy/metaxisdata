<template>
  <div class="space-y-4">
    <PageHeader :title="displayName">
      <template #breadcrumb>
        <nav class="flex flex-wrap items-center gap-1 text-sm text-muted-foreground">
          <RouterLink
            :to="{ name: 'DataQualityOverview' }"
            class="transition-colors hover:text-foreground"
          >
            {{ t("menu.dataQuality") }}
          </RouterLink>
          <ChevronRight class="h-3.5 w-3.5" />
          <RouterLink
            :to="{ name: 'DataQualityTargets' }"
            class="transition-colors hover:text-foreground"
          >
            {{ t("dataQuality.workspace.backToTargets") }}
          </RouterLink>
        </nav>
      </template>

      <template #title-extra>
        <Badge
          v-if="orphaned"
          variant="danger"
          :title="t('dataQuality.workspace.orphanedHint')"
        >
          {{ t("dataQuality.orphaned") }}
        </Badge>
        <Badge
          v-if="summary.schemaChanged"
          variant="warning"
          :title="t('dataQuality.targetChanged')"
        >
          {{ t("dataQuality.targetChanged") }}
        </Badge>
        <Button
          v-if="summary.schemaChanged && canUpdate"
          variant="outline"
          size="sm"
          :disabled="acknowledgingSchema"
          :title="t('dataQuality.workspace.acknowledgeSchemaChangeHint')"
          @click="acknowledgeSchemaChange"
        >
          <Loader2
            v-if="acknowledgingSchema"
            class="mr-2 h-4 w-4 animate-spin"
          />
          {{ t("dataQuality.workspace.acknowledgeSchemaChange") }}
        </Button>
      </template>

      <template #description>
        <RouterLink
          v-if="metadataRoute"
          :to="metadataRoute"
          :title="t('dataQuality.viewMetadata')"
          class="break-all transition-colors hover:text-primary hover:underline"
        >
          <ExternalLink class="mr-1 inline h-3.5 w-3.5 align-[-0.125em]" />{{ description }}
        </RouterLink>
        <template v-else>
          {{ description }}
        </template>
      </template>

      <template #actions>
        <Button
          v-if="canRun"
          variant="outline"
          :disabled="runningAll || summary.ruleCount === 0"
          :title="t('dataQuality.workspace.runAllHint')"
          @click="runAll"
        >
          <Loader2
            v-if="runningAll"
            class="mr-2 h-4 w-4 animate-spin"
          />
          <Zap
            v-else
            class="mr-2 h-4 w-4"
          />
          {{ t("dataQuality.workspace.runAll") }}
        </Button>
        <Button
          v-if="canExportReport"
          variant="outline"
          :disabled="savingReport"
          :title="t('dataQuality.workspace.saveAsReportHint')"
          @click="saveReport"
        >
          <Loader2
            v-if="savingReport"
            class="mr-2 h-4 w-4 animate-spin"
          />
          <BookmarkPlus
            v-else
            class="mr-2 h-4 w-4"
          />
          {{ t("dataQuality.workspace.saveAsReport") }}
        </Button>
        <Button
          variant="outline"
          :disabled="!canExportReport"
          :title="t('dataQuality.workspace.exportReportHint')"
          @click="exportReport"
        >
          <Loader2
            v-if="reportRunning"
            class="mr-2 h-4 w-4 animate-spin"
          />
          <Download
            v-else
            class="mr-2 h-4 w-4"
          />
          {{ t("dataQuality.workspace.exportReport") }}
        </Button>
        <Button
          v-if="canCreate"
          variant="outline"
          :title="t('dataQuality.workspace.addRuleHint')"
          @click="openComposer()"
        >
          <Plus class="mr-2 h-4 w-4" />
          {{ t("dataQuality.workspace.addRule") }}
        </Button>
      </template>
    </PageHeader>

    <PageState
      :loading="loading"
      :error="error"
      :title="t('dataQuality.workspace.rulesLoadFailed')"
    >
      <template #error>
        <Button
          variant="outline"
          size="sm"
          @click="load"
        >
          {{ t("common.refresh") }}
        </Button>
      </template>

      <div class="space-y-4">
        <!-- The target's health as one compact line: the header answers "is this
             table okay?" before the reader scans a single rule. -->
        <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-sm">
          <span class="text-muted-foreground">
            {{ t("dataQuality.workspace.summaryRules", { count: summary.ruleCount }) }}
          </span>
          <Badge variant="success">
            {{ t("dataQuality.workspace.summaryPassing", { count: passingCount }) }}
          </Badge>
          <Badge :variant="failingCount > 0 ? 'destructive' : 'neutral'">
            {{ t("dataQuality.workspace.summaryFailing", { count: failingCount }) }}
          </Badge>
          <!-- A check that could not run is not a data failure; keeping it out of
               the failing badge prevents a broken check from being read as bad data,
               while its own badge keeps it visible. -->
          <Badge
            v-if="cannotRunCount > 0"
            variant="warning"
            :title="t('dataQuality.workspace.summaryCannotRunHint')"
          >
            {{ t("dataQuality.workspace.summaryCannotRun", { count: cannotRunCount }) }}
          </Badge>
          <Badge :variant="summary.pendingDraftCount > 0 ? 'info' : 'neutral'">
            {{ t("dataQuality.workspace.summaryDrafts", { count: summary.pendingDraftCount }) }}
          </Badge>
          <Badge :variant="summary.openIssueCount > 0 ? 'danger' : 'neutral'">
            {{ t("dataQuality.workspace.summaryIssues", { count: summary.openIssueCount }) }}
          </Badge>
          <!-- The score answers "how good is it?", not just "did it pass?";
               the judged count says how much evidence backs the number. -->
          <template v-if="summary.ruleCount > 0">
            <Badge variant="outline">
              {{
                t("dataQuality.workspace.summaryQualityScore", {
                  score: formatQualityScore(summary.qualityScore),
                })
              }}
            </Badge>
            <span class="text-xs tabular-nums text-muted-foreground">
              {{
                t("dataQuality.workspace.summaryJudged", {
                  judged: summary.scoredRuleCount,
                  total: summary.enabledRuleCount,
                })
              }}
            </span>
          </template>
          <span class="text-xs text-muted-foreground">
            {{ lastRunText }}
          </span>
          <span
            v-if="summary.ruleCount > 0"
            class="inline-flex flex-wrap items-center gap-x-1.5 gap-y-1 text-xs text-muted-foreground"
          >
            <Clock class="h-3.5 w-3.5" />
            <span>{{ t("dataQuality.schedule") }}:</span>
            <template v-if="cronSchedule">
              <span class="font-mono">{{ cronSchedule.cron }}</span>
              <span class="text-muted-foreground">{{
                cronSchedule.timezone
              }}</span>
            </template>
            <span
              v-else
              class="tabular-nums"
            >
              {{ intervalScheduleLabel }}
            </span>
            <span aria-hidden="true">·</span>
            <span
              class="tabular-nums"
              :title="nextRunTitle"
            >
              {{ nextRunLabel }}
            </span>
            <Button
              v-if="canUpdate"
              variant="ghost"
              size="icon"
              class="h-6 w-6"
              :title="t('dataQuality.workspace.editSchedule')"
              :aria-label="t('dataQuality.workspace.editSchedule')"
              @click="openScheduleEditor"
            >
              <Pencil class="h-3 w-3" />
            </Button>
          </span>
        </div>

        <!-- The contract sits under the health line: the rules' state first, then
             the promise they add up to. Its read degrades on its own. -->
        <TargetContractCard
          :target-guid="targetGuid"
          :meta-type="effectiveMetaType"
          :contract="contract"
          :loading="contractLoading"
          :error="contractError"
          :can-publish="canPublish"
          :can-update="canUpdate"
          @published="onContractChanged"
          @updated="onContractChanged"
          @retry="loadContract()"
        />

        <TargetPlanCard
          :contract="contract"
          :can-update="canUpdate"
          @updated="onContractChanged"
          @refresh="loadContract()"
        />

        <p
          v-if="orphaned"
          class="text-xs text-danger"
        >
          {{ t("dataQuality.workspace.targetMissingTitle") }} —
          {{ t("dataQuality.workspace.targetMissingHint") }}
        </p>

        <div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_380px]">
          <div class="min-w-0 space-y-4">
            <div
              v-if="draftStripVisible"
              class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-dashed px-3 py-2"
            >
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
                <Sparkles class="h-3.5 w-3.5 shrink-0 text-primary" />
                <span class="font-medium">
                  {{ t("dataQuality.workspace.draftsTitle") }}
                </span>
                <span class="text-muted-foreground">
                  {{ t("dataQuality.workspace.draftsHint") }}
                </span>
              </div>
              <RouterLink
                :to="{ name: 'DataQualitySuggestions' }"
                class="text-xs text-primary hover:underline"
              >
                {{ t("dataQuality.workspace.draftsLink") }}
              </RouterLink>
            </div>
            <p
              v-if="draftsFailed"
              class="text-sm text-danger"
            >
              {{ t("dataQuality.workspace.draftsLoadFailed") }}
            </p>
            <!-- A field's label pass reports its failure here, above the sections
                 it would have queued proposals into. -->
            <p
              v-if="labelError"
              class="text-sm text-danger"
            >
              {{ labelError }}
            </p>
            <div
              v-if="pendingLabelSuggestions.length > 0"
              class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-dashed px-3 py-2"
            >
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
                <Sparkles class="h-3.5 w-3.5 shrink-0 text-primary" />
                <span class="font-medium">
                  {{ t("dataQuality.workspace.labelSuggestionsTitle") }}
                </span>
                <span class="text-muted-foreground">
                  {{ t("dataQuality.workspace.labelSuggestionsHint", { count: pendingLabelSuggestions.length }) }}
                </span>
              </div>
              <RouterLink
                :to="{ name: 'DataQualitySuggestions' }"
                class="text-xs text-primary hover:underline"
              >
                {{ t("dataQuality.workspace.draftsLink") }}
              </RouterLink>
            </div>

            <TargetCoverageCard
              :target-guid="targetGuid"
              :meta-type="effectiveMetaType"
              :rules="rules"
              :columns="targetColumns"
              :can-create="canCreate"
              @create="openComposer"
            />

            <EmptyState
              v-if="sections.length === 0"
              :icon="ShieldCheck"
              :title="t('dataQuality.workspace.noRulesTitle')"
              :description="t('dataQuality.workspace.noRulesHint')"
            >
              <Button
                v-if="canCreate"
                variant="outline"
                size="sm"
                @click="openComposer()"
              >
                <Plus class="mr-2 h-4 w-4" />
                {{ t("dataQuality.workspace.addRule") }}
              </Button>
            </EmptyState>

            <Card
              v-for="section in sections"
              :key="section.key"
            >
              <CardHeader class="flex flex-row items-start justify-between gap-3 border-b">
                <div class="min-w-0 space-y-1">
                  <div class="flex flex-wrap items-center gap-2">
                    <CardTitle class="text-base">
                      {{ sectionTitle(section) }}
                    </CardTitle>
                    <Badge
                      variant="secondary"
                      class="tabular-nums"
                      :title="t('dataQuality.workspace.rulesTitle')"
                    >
                      {{ section.rules.length }}
                    </Badge>
                  </div>
                  <CardDescription>
                    {{ sectionHint(section) }}
                  </CardDescription>
                </div>
                <div class="flex shrink-0 items-center gap-1">
                  <!-- Labeling is a field action, so it sits with the field's own
                       checks; recommendation lives with the monitoring actions in
                       the copilot panel, never beside it. -->
                  <SuggestLabelsButton
                    v-if="canLabel && section.kind === 'column'"
                    compact
                    :target-guid="targetGuid"
                    :meta-type="effectiveMetaType"
                    :columns="[section.column]"
                    :can-profile="canProfile"
                    :disabled="orphaned"
                    size="sm"
                    @started="labelError = ''"
                    @suggested="onDraftsSuggested"
                    @failed="onLabelsFailed"
                  />
                  <Button
                    v-if="canCreate && section.kind === 'dataset'"
                    variant="ghost"
                    size="sm"
                    class="shrink-0"
                    @click="openAddCheck({ scope: 'dataset' })"
                  >
                    <Plus class="mr-1 h-4 w-4" />
                    {{ t("dataQuality.workspace.addDatasetCheck") }}
                  </Button>
                  <Button
                    v-if="canCreate && section.kind === 'column'"
                    variant="ghost"
                    size="sm"
                    class="shrink-0"
                    @click="openAddCheck({ scope: 'column', column: section.column })"
                  >
                    <Plus class="mr-1 h-4 w-4" />
                    {{ t("dataQuality.workspace.addColumnCheck") }}
                  </Button>
                </div>
              </CardHeader>
              <CardContent class="p-0">
                <div
                  v-if="section.drafts.length > 0"
                  class="space-y-2 border-b p-4"
                >
                  <TargetDraftCard
                    v-for="draft in section.drafts"
                    :key="draft.name"
                    :suggestion="draft"
                    :can-create="canCreate"
                    :can-suggest="canSuggest"
                    :highlight="newNames.has(draft.name)"
                    @accepted="onDraftAccepted(draft, $event)"
                    @rejected="onDraftRejected"
                    @edit="openComposer(draft)"
                    @refresh="refreshDrafts"
                  />
                </div>
                <ul
                  v-if="section.rules.length > 0"
                  class="divide-y"
                >
                  <TargetCheckRow
                    v-for="rule in section.rules"
                    :key="rule.name"
                    :rule="rule"
                    :issue-count="issuesByRule.get(rule.name)?.length ?? 0"
                    :can-run="canRun"
                    :can-update="canUpdate"
                    :history="ruleHistory.get(rule.name) ?? []"
                    :highlight="highlightedRule === rule.name"
                    @run="runRule(rule)"
                    @edit="openEditor(rule)"
                    @open="openCheck(rule)"
                  />
                </ul>
              </CardContent>
            </Card>
          </div>

          <div class="min-w-0 space-y-4 lg:sticky lg:top-0 lg:self-start">
            <TargetRecentScanCard
              :summary="summary"
              :target-guid="targetGuid"
            />

            <Card v-if="canListIssues">
              <CardHeader class="border-b">
                <CardTitle class="text-base">
                  {{ t("dataQuality.workspace.issuesTitle") }}
                </CardTitle>
                <CardDescription>
                  {{ t("dataQuality.workspace.issuesHint") }}
                </CardDescription>
              </CardHeader>
              <CardContent class="pt-4">
                <p
                  v-if="visibleIssues.length === 0"
                  class="text-sm text-muted-foreground"
                >
                  {{ t("dataQuality.workspace.issuesEmpty") }}
                </p>
                <ul
                  v-else
                  class="divide-y"
                >
                  <li
                    v-for="issue in visibleIssues"
                    :key="issue.name"
                    class="flex items-center justify-between gap-2 py-2"
                  >
                    <div class="min-w-0">
                      <RouterLink
                        v-if="canViewIssue"
                        :to="issueTo(issue)"
                        class="block truncate text-sm font-medium hover:underline"
                      >
                        {{ issueRuleTitle(issue) }}
                      </RouterLink>
                      <span
                        v-else
                        class="block truncate text-sm font-medium"
                      >
                        {{ issueRuleTitle(issue) }}
                      </span>
                      <div class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
                        <Badge :variant="qualityIssueStatusVariant(issue.status)">
                          {{ t(qualityIssueStatusKey(issue.status)) }}
                        </Badge>
                        <span :title="formatDateTime(issue.lastSeenTime, locale)">
                          {{ formatRelativeTime(issue.lastSeenTime, locale) }}
                        </span>
                      </div>
                    </div>
                    <RouterLink
                      v-if="canViewIssue"
                      :to="issueTo(issue)"
                      class="shrink-0 text-xs text-primary hover:underline"
                    >
                      {{ t("dataQuality.viewIssue") }}
                    </RouterLink>
                  </li>
                </ul>
                <Button
                  variant="ghost"
                  size="sm"
                  class="mt-2 w-full"
                  as-child
                >
                  <RouterLink :to="{ name: 'DataQualityIssues' }">
                    {{ t("dataQuality.workspace.issuesViewAll") }}
                  </RouterLink>
                </Button>
              </CardContent>
            </Card>
          </div>
        </div>
      </div>
    </PageState>

    <!-- Rule authoring stays on the target: the dialog fixes the target, and the
         saved rule joins (or replaces itself in) its section without a page read. -->
    <TargetRuleComposer
      v-if="canCreate || canUpdate"
      v-model:open="composerOpen"
      :rule="editingRule"
      :suggestion="composerSuggestion"
      :column-details="targetColumns"
      :scope="composerScope"
      :initial-column="composerInitialColumn"
      :target-guid="targetGuid"
      :meta-type="effectiveMetaType"
      :target-label="displayName"
      :default-severity="contractDefaultSeverity"
      :can-create="canCreate"
      :can-update="canUpdate"
      :can-run="canRun"
      @saved="onRuleSaved"
    />

    <!-- The target's one schedule: every enabled check runs on it, so it is
         edited here rather than on each check. -->
    <Dialog
      :open="scheduleOpen"
      @update:open="onScheduleOpenChange"
    >
      <DialogContent class="max-w-md">
        <DialogHeader>
          <DialogTitle>{{ t("dataQuality.workspace.editSchedule") }}</DialogTitle>
          <DialogDescription>
            {{ t("dataQuality.workspace.scheduleHint") }}
          </DialogDescription>
        </DialogHeader>

        <div class="space-y-3">
          <!-- The two exclusive forms: a fixed interval, or a cron expression in
               a time zone. Exactly one reaches the request. -->
          <div
            class="flex w-fit gap-1 rounded-md border p-1"
            role="group"
            :aria-label="t('dataQuality.workspace.scheduleMode')"
          >
            <Button
              type="button"
              size="sm"
              :variant="scheduleMode === 'interval' ? 'secondary' : 'ghost'"
              @click="setScheduleMode('interval')"
            >
              {{ t("dataQuality.workspace.scheduleInterval") }}
            </Button>
            <Button
              type="button"
              size="sm"
              :variant="scheduleMode === 'cron' ? 'secondary' : 'ghost'"
              @click="setScheduleMode('cron')"
            >
              {{ t("dataQuality.workspace.scheduleCron") }}
            </Button>
          </div>

          <div
            v-if="scheduleMode === 'interval'"
            class="space-y-2"
          >
            <div class="flex gap-2">
              <FormField
                id="dq-target-schedule"
                v-model="scheduleValue"
                type="number"
                class="min-w-0 flex-1"
                :aria-label="t('dataQuality.workspace.scheduleInterval')"
              />
              <Select
                :model-value="scheduleUnit"
                @update:model-value="setScheduleUnit"
              >
                <SelectTrigger
                  id="dq-target-schedule-unit"
                  class="w-32"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="minutes">
                    {{ t("dataQuality.editor.unitMinutes") }}
                  </SelectItem>
                  <SelectItem value="hours">
                    {{ t("dataQuality.editor.unitHours") }}
                  </SelectItem>
                  <SelectItem value="days">
                    {{ t("dataQuality.editor.unitDays") }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <p class="text-sm text-muted-foreground">
              {{ t("dataQuality.workspace.scheduleDialogHint") }}
            </p>
          </div>

          <div
            v-else
            class="space-y-3"
          >
            <div class="space-y-2">
              <FormField
                id="dq-target-schedule-cron"
                v-model="cronExpression"
                class="font-mono"
                :aria-label="t('dataQuality.workspace.scheduleCron')"
                :placeholder="t('dataQuality.workspace.cronPlaceholder')"
                :hint="t('dataQuality.workspace.cronHint')"
              />
            </div>
            <div class="space-y-2">
              <Label for="dq-target-schedule-timezone">
                {{ t("dataQuality.workspace.scheduleTimezone") }}
              </Label>
              <Select
                :model-value="scheduleTimezone"
                @update:model-value="setScheduleTimezone"
              >
                <SelectTrigger id="dq-target-schedule-timezone">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem
                    v-for="zone in timezoneOptions"
                    :key="zone"
                    :value="zone"
                  >
                    {{ zone }}
                  </SelectItem>
                </SelectContent>
              </Select>
              <p class="text-sm text-muted-foreground">
                {{ t("dataQuality.workspace.scheduleTimezoneHint") }}
              </p>
            </div>
          </div>

          <p
            v-if="scheduleIssueKey"
            class="text-sm text-destructive"
          >
            {{ t(scheduleIssueKey) }}
          </p>
          <div
            v-else-if="scheduleError"
            class="space-y-1 text-sm text-destructive"
          >
            <p class="font-medium">
              {{ t("dataQuality.workspace.scheduleUpdateFailed") }}
            </p>
            <p
              v-if="scheduleError !== t('dataQuality.workspace.scheduleUpdateFailed')"
              class="text-xs break-words"
            >
              {{ scheduleError }}
            </p>
          </div>
        </div>

        <DialogFooter>
          <Button
            variant="outline"
            :disabled="scheduleSaving"
            @click="scheduleOpen = false"
          >
            {{ t("common.cancel") }}
          </Button>
          <Button
            :disabled="scheduleSaving || scheduleIssueKey !== ''"
            @click="saveSchedule"
          >
            {{
              scheduleSaving
                ? t("dataQuality.composer.saving")
                : t("common.save")
            }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <!-- One check's own side sheet. It replaces the old rule page: opening a row
         keeps the target workspace behind it, so its siblings stay in view. -->
    <QualityCheckDrawer
      :open="selectedCheck !== ''"
      :rule-name="selectedCheck"
      :target-guid="targetGuid"
      :meta-type="effectiveMetaType"
      @update:open="onCheckOpenChange"
      @edit="onCheckEdit"
      @changed="onCheckChanged"
      @deleted="onCheckDeleted"
    />
  </div>
</template>

<script setup lang="ts">
import { create } from "@bufbuild/protobuf";
import {
  BookmarkPlus,
  ChevronRight,
  Clock,
  Download,
  ExternalLink,
  Loader2,
  Pencil,
  Plus,
  ShieldCheck,
  Sparkles,
  Zap,
} from "lucide-vue-next";
import { computed, nextTick, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink, useRoute, useRouter } from "vue-router";
import {
  acknowledgeQualityTargetSchema,
  exportQualityReport,
  getQualityContract,
  getQualityExecution,
  getQualityTarget,
  getQualityTargetSchedule,
  listQualitySuggestions,
  runQualityRules,
} from "@/api/data-quality";
import { saveQualityReport } from "@/api/report";
import { getWorkspaceProfileSetting } from "@/api/setting";
import EmptyState from "@/components/common/EmptyState.vue";
import PageState from "@/components/common/PageState.vue";
import QualityCheckDrawer from "@/components/data-quality/QualityCheckDrawer.vue";
import SuggestLabelsButton from "@/components/data-quality/SuggestLabelsButton.vue";
import TargetCheckRow from "@/components/data-quality/TargetCheckRow.vue";
import TargetContractCard from "@/components/data-quality/TargetContractCard.vue";
import TargetCoverageCard from "@/components/data-quality/TargetCoverageCard.vue";
import TargetDraftCard from "@/components/data-quality/TargetDraftCard.vue";
import TargetPlanCard from "@/components/data-quality/TargetPlanCard.vue";
import TargetRecentScanCard from "@/components/data-quality/TargetRecentScanCard.vue";
import TargetRuleComposer from "@/components/data-quality/TargetRuleComposer.vue";
import PageHeader from "@/components/layout/PageHeader.vue";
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
import { useDataQualityPermissions } from "@/composables/useDataQualityPermissions";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { useResourcePermissions } from "@/composables/useResourcePermissions";
import { useTargetScheduleEditor } from "@/composables/useTargetScheduleEditor";
import { useTargetWorkspaceDialogs } from "@/composables/useTargetWorkspaceDialogs";
import { notify } from "@/lib/notify";
import {
  type QualityContract,
  type QualityExecution,
  type QualityExecutionSummary,
  type QualityIssue,
  type QualityRule,
  QualityRuleState,
  QualitySeverity,
  QualityStatus,
  type QualitySuggestion,
  QualitySuggestionStatus,
  type QualityTargetSummary,
  QualityTargetSummarySchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import {
  formatScheduleInterval,
  isExecutionInProgress,
  qualityIssueStatusKey,
  qualityIssueStatusVariant,
  qualityTargetMetadataRoute,
  resourceTypeForMetaType,
} from "@/utils/dataQuality";
import { type TargetColumnDetail } from "@/utils/dataQualityForm";
import { formatQualityScore } from "@/utils/dataQualityOverview";
import {
  isLabelSuggestion,
  isPendingDraft,
} from "@/utils/dataQualitySuggestion";
import {
  groupTargetChecks,
  type TargetCheckSection,
  targetDisplayName,
  unresolvedIssuesByRule,
} from "@/utils/dataQualityTarget";
import { formatDateTime, formatRelativeTime } from "@/utils/datetime";
import { downloadBlob, fileTimestamp } from "@/utils/download";
import { routeParamToGuid } from "@/utils/guid";
import { parseMetaType } from "@/utils/metaType";
import { reportRouteParams } from "@/utils/report";

/**
 * One target's quality workspace: every rule on a table or view, read in the
 * three sections a reader maintains it in (dataset-level, cross-column, one per
 * field), with the AI copilot pinned beside them. Drafts appear inline under the
 * section they would join, so accepting one creates the rule exactly there.
 *
 * One aggregate read supplies the health summary, the rules and the open issues;
 * its failure is the page's own error because it is what the workspace is. AI
 * drafts need the suggest permission the aggregate read does not require, so a
 * suggest-capable reader loads that queue separately and a failed draft read
 * degrades one region. Local decisions then adjust the summary counts in place
 * rather than re-reading everything.
 */

/** The page re-reads the target's draft queue in one request. */
const RULE_PAGE_SIZE = 1000;

const { t, locale } = useI18n();
const route = useRoute();
const router = useRouter();
const { formatError } = useErrorMessage();

const targetGuid = computed(() => routeParamToGuid(route.params.targetGuid));

const {
  canRun: canRunFlat,
  canCreate: canCreateFlat,
  canUpdate: canUpdateFlat,
  canSuggest: canSuggestFlat,
  canProfile: canProfileFlat,
  canListIssues,
  canViewIssue,
  canPublish: canPublishFlat,
} = useDataQualityPermissions();

const rules = ref<QualityRule[]>([]);
/** Per-rule recent completed executions, newest first (server order). */
const ruleHistory = ref<Map<string, QualityExecutionSummary[]>>(new Map());
const suggestions = ref<QualitySuggestion[]>([]);
const issues = ref<QualityIssue[]>([]);
/** The server's health summary; adjusted in place by local draft decisions. */
const summary = ref<QualityTargetSummary>(
  create(QualityTargetSummarySchema, {})
);

/**
 * The metadata type the target is read as: the query wins, then the summary the
 * server resolved, then the rules it returned, then the table default.
 */
const effectiveMetaType = computed<MetaType>(() => {
  const fromQuery = parseMetaType(route.query.metaType);
  if (fromQuery !== null) {
    return fromQuery;
  }
  const fromSummary = summary.value.target?.metaType;
  if (fromSummary !== undefined && fromSummary !== MetaType.UNSPECIFIED) {
    return fromSummary;
  }
  const fromRule = rules.value[0]?.target?.metaType;
  return fromRule !== undefined && fromRule !== MetaType.UNSPECIFIED
    ? fromRule
    : MetaType.TABLE;
});

// The target-scoped actions are decided by the server: a scoped grant can allow
// a rule edit or run that the workspace-level permission does not, and a page
// must not show an action the server will refuse. The flat permission stays the
// immediate fallback, so an administrator is not blocked waiting for the check.
const targetResource = computed(() => {
  if (!targetGuid.value) {
    return null;
  }
  return {
    resourceType: resourceTypeForMetaType(effectiveMetaType.value),
    resourceId: targetGuid.value,
  };
});
const { can: targetCan, resolved: targetPermissionsResolved } =
  useResourcePermissions(targetResource, [
    "metaxisdata.dataQuality.rules.create",
    "metaxisdata.dataQuality.rules.update",
    "metaxisdata.dataQuality.rules.run",
    "metaxisdata.dataQuality.contracts.publish",
    "metaxisdata.dataQuality.suggest",
    "metaxisdata.dataQuality.profile.run",
  ] as const);

const canCreate = computed(
  () => canCreateFlat.value || targetCan("metaxisdata.dataQuality.rules.create")
);
const canUpdate = computed(
  () => canUpdateFlat.value || targetCan("metaxisdata.dataQuality.rules.update")
);
const canRun = computed(
  () => canRunFlat.value || targetCan("metaxisdata.dataQuality.rules.run")
);
const canPublish = computed(
  () =>
    canPublishFlat.value ||
    targetCan("metaxisdata.dataQuality.contracts.publish")
);
const canSuggest = computed(
  () => canSuggestFlat.value || targetCan("metaxisdata.dataQuality.suggest")
);
const canProfile = computed(
  () => canProfileFlat.value || targetCan("metaxisdata.dataQuality.profile.run")
);
/**
 * The target's columns as the aggregate read resolved them. They come from the
 * API rather than the column registry, so a view or external table (which gets
 * no COLUMN registry rows) still shows its columns.
 */
const targetColumns = ref<TargetColumnDetail[]>([]);
const orphaned = ref(false);
/** The target's contract: defaults, published version and drift. */
const contract = ref<QualityContract>();
const contractLoading = ref(true);
const contractError = ref("");
const loading = ref(true);
const error = ref("");
/** True while the target's checks are re-baselined to the current structure. */
const acknowledgingSchema = ref(false);
const draftsFailed = ref(false);
/** The field label pass's failure, shown above the field sections. */
const labelError = ref("");
/** The workspace's model switch; the label action needs it, recommendation does not. */
const llmEnabled = ref(false);
const canLabel = computed(() => canSuggest.value && llmEnabled.value);
const runningAll = ref(false);
const runningRule = ref("");
/** One report download at a time; the server renders the whole document. */
const reportRunning = ref(false);
const savingReport = ref(false);
/**
 * The report request needs the target's identity. Until the aggregate read
 * resolves, `effectiveMetaType` is only a guess (it falls back to TABLE), so the
 * action waits rather than asking the server about the wrong object.
 */
const canExportReport = computed(
  () =>
    !loading.value &&
    error.value === "" &&
    targetGuid.value !== "" &&
    !reportRunning.value
);
const newNames = ref<Set<string>>(new Set());
const {
  composerOpen,
  editingRule,
  composerScope,
  composerInitialColumn,
  composerSuggestion,
  selectedCheck,
  openAddCheck,
  openComposer,
  openEditor,
  openCheck,
  closeCheck,
  onCheckOpenChange,
} = useTargetWorkspaceDialogs({
  rules,
  loading,
  canCreate,
  permissionResolved: targetPermissionsResolved,
});

const {
  targetSchedule,
  scheduleOpen,
  scheduleMode,
  scheduleValue,
  scheduleUnit,
  cronExpression,
  scheduleTimezone,
  timezoneOptions,
  scheduleSaving,
  scheduleError,
  scheduleIssueKey,
  openScheduleEditor,
  setScheduleMode,
  setScheduleUnit,
  setScheduleTimezone,
  onScheduleOpenChange,
  saveSchedule,
} = useTargetScheduleEditor({
  summary,
  targetGuid,
  effectiveMetaType,
});

const displayName = computed(() => targetDisplayName(summary.value));

const description = computed(() => {
  const path = summary.value.target?.path;
  const parts = [path?.instance, path?.database, path?.schema].filter(Boolean);
  return [...parts, kindLabel.value].filter(Boolean).join(" · ");
});

/**
 * The target's object kind, as a singular label. `metaTypeSingularLabel` falls
 * back to the plural catalog label ("Tables") for relation types, which reads
 * wrong inside a one-line description.
 */
const kindLabel = computed(() => {
  switch (effectiveMetaType.value) {
    case MetaType.VIEW:
      return t("dataQuality.workspace.kindView");
    case MetaType.MATERIALIZED_VIEW:
      return t("dataQuality.workspace.kindMaterializedView");
    case MetaType.EXTERNAL_TABLE:
      return t("dataQuality.workspace.kindExternalTable");
    case MetaType.TABLE:
      return t("dataQuality.workspace.kindTable");
    default:
      return "";
  }
});

/**
 * The target's own page in the metadata browser. The description names the
 * object, so it doubles as the way there; an orphaned target has lost its
 * registry row and gets plain text instead of a dead link.
 */
const metadataRoute = computed(() =>
  orphaned.value ? null : qualityTargetMetadataRoute(summary.value.target)
);

const sections = computed(() =>
  groupTargetChecks(rules.value, suggestions.value)
);

/**
 * The rule a back-link from another page named with `?highlight=` (a full rule
 * resource name). It survives the local edits: it only names the row to mark.
 */
const highlightedRule = computed(() =>
  typeof route.query.highlight === "string" ? route.query.highlight : ""
);

/**
 * Bring the named row into view once the sections have rendered. A highlight for
 * a rule that this target does not have (deleted, or another target's) simply
 * does not resolve; the workspace renders normally.
 */
async function scrollToHighlightedRule() {
  const name = highlightedRule.value;
  if (name === "") {
    return;
  }
  await nextTick();
  const element = document.getElementById(
    `dq-rule-${name.split("/").pop() ?? ""}`
  );
  element?.scrollIntoView?.({ block: "center" });
}

const pendingDrafts = computed(() => suggestions.value.filter(isPendingDraft));

/**
 * Semantic-label proposals the one-click pass queued. They are not rendered
 * beside the checks (a label is not a check); the strip points at the queue.
 */
const pendingLabelSuggestions = computed(() =>
  suggestions.value.filter(isLabelSuggestion)
);

const draftStripVisible = computed(
  () => canSuggest.value && pendingDrafts.value.length > 0
);

const issuesByRule = computed(() => unresolvedIssuesByRule(issues.value));

/** The card previews the newest problems; the rest are one click away. */
const ISSUE_PREVIEW_LIMIT = 5;
const visibleIssues = computed(() =>
  issues.value.slice(0, ISSUE_PREVIEW_LIMIT)
);

const passingCount = computed(
  () =>
    rules.value.filter((rule) => rule.lastResult?.status === QualityStatus.PASS)
      .length
);
const failingCount = computed(
  () =>
    rules.value.filter((rule) => rule.lastResult?.status === QualityStatus.FAIL)
      .length
);
const cannotRunCount = computed(
  () =>
    rules.value.filter(
      (rule) => rule.lastResult?.status === QualityStatus.ERROR
    ).length
);

const lastRunText = computed(() =>
  summary.value.lastRunTime
    ? t("dataQuality.workspace.summaryLastRun", {
        time: formatRelativeTime(summary.value.lastRunTime, locale.value),
      })
    : t("dataQuality.workspace.summaryNeverRun")
);

const scheduleIntervalLabel = computed(() =>
  formatScheduleInterval(targetSchedule.value?.scheduleInterval)
);

/** A cron schedule carries the expression and zone instead of an interval. */
const cronSchedule = computed(() =>
  targetSchedule.value?.cron ? targetSchedule.value : undefined
);

/** An interval cadence reads "every 2h"; a missing schedule keeps its dash. */
const intervalScheduleLabel = computed(() =>
  targetSchedule.value?.scheduleInterval
    ? t("dataQuality.workspace.scheduleEvery", {
        interval: scheduleIntervalLabel.value,
      })
    : scheduleIntervalLabel.value
);

/** A paused (or empty) target has an interval but no next run. */
const nextRunLabel = computed(() => {
  const next = targetSchedule.value?.nextRunTime;
  return next
    ? t("dataQuality.workspace.nextRun", {
        time: formatRelativeTime(next, locale.value),
      })
    : t("dataQuality.workspace.noNextRun");
});

const nextRunTitle = computed(() => {
  const next = targetSchedule.value?.nextRunTime;
  return next ? formatDateTime(next, locale.value) : undefined;
});

const contractDefaultSeverity = computed(
  () => contract.value?.settings?.defaultSeverity ?? QualitySeverity.UNSPECIFIED
);

function sectionTitle(section: TargetCheckSection): string {
  switch (section.kind) {
    case "dataset":
      return t("dataQuality.workspace.datasetRulesTitle");
    case "multi":
      return t("dataQuality.workspace.crossColumnRulesTitle");
    default:
      return section.column;
  }
}

function sectionHint(section: TargetCheckSection): string {
  switch (section.kind) {
    case "dataset":
      return t("dataQuality.workspace.datasetRulesHint");
    case "multi":
      return t("dataQuality.workspace.crossColumnRulesHint");
    default:
      return t("dataQuality.workspace.columnRulesHint");
  }
}

const ruleTitles = computed(() =>
  Object.fromEntries(rules.value.map((rule) => [rule.name, rule.title]))
);

function issueRuleTitle(issue: QualityIssue): string {
  return (
    ruleTitles.value[issue.rule] ||
    issue.rule.split("/").pop() ||
    issue.rule ||
    "-"
  );
}

function issueTo(issue: QualityIssue) {
  return {
    name: "DataQualityIssueDetail",
    params: { issueId: issue.name.split("/") },
  };
}

/** Guards against a slow read of the previous target landing on this one. */
let loadTicket = 0;
/** The load ticket whose drafts read was started, once the permission allowed it. */
let draftsTicket = -1;

/**
 * Loads the target's pending drafts. The draft queue needs the suggest
 * permission, which for a scoped member arrives with the server's answer to
 * CheckPermissions *after* the workspace load starts; the permission watcher
 * calls this again with the same ticket, and the ticket keeps that to one read.
 */
async function loadDrafts(ticket = loadTicket, force = false) {
  if (!canSuggest.value || (!force && draftsTicket === ticket)) {
    return;
  }
  draftsTicket = ticket;
  try {
    const page = await listQualitySuggestions({
      targetGuid: targetGuid.value,
      status: QualitySuggestionStatus.PENDING,
      pageSize: RULE_PAGE_SIZE,
    });
    if (ticket !== loadTicket) {
      return;
    }
    suggestions.value = page.items;
    draftsFailed.value = false;
  } catch {
    if (ticket !== loadTicket) {
      return;
    }
    draftsFailed.value = true;
  }
}

/**
 * Read the contract beside the workspace. A failure degrades only the contract
 * strip: the rules, drafts and issues are still the page, and the strip offers a
 * retry of its own.
 */
async function loadContract(ticket = loadTicket) {
  contractLoading.value = true;
  contractError.value = "";
  const guid = targetGuid.value;
  const metaType = parseMetaType(route.query.metaType) ?? MetaType.UNSPECIFIED;
  try {
    const loaded = await getQualityContract({
      targetGuid: guid,
      metaType,
    });
    if (ticket !== loadTicket) {
      return;
    }
    contract.value = loaded;
  } catch (cause: unknown) {
    if (ticket !== loadTicket) {
      return;
    }
    contract.value = undefined;
    contractError.value = formatError(cause, "dataQuality.contract.loadFailed");
  } finally {
    if (ticket === loadTicket) {
      contractLoading.value = false;
    }
  }
}

/**
 * A rule lifecycle change can move the target's next run: pausing the last
 * enabled check clears it, resuming one schedules it, and the first check creates
 * the schedule. Re-read only the schedule so the header stays truthful without
 * reloading the page and losing local row state.
 */
async function refreshTargetSchedule() {
  const ticket = loadTicket;
  const guid = targetGuid.value;
  const metaType = parseMetaType(route.query.metaType) ?? MetaType.UNSPECIFIED;
  try {
    const schedule = await getQualityTargetSchedule({
      targetGuid: guid,
      metaType,
    });
    if (ticket !== loadTicket) {
      return;
    }
    // A cron schedule carries no interval, so either form is a real schedule.
    if (schedule.scheduleInterval || schedule.cron !== "") {
      summary.value.schedule = schedule;
    }
  } catch {
    // The schedule is supplementary; keep the last known value on failure.
  }
}

/** Apply a target read to the page. The caller owns the ticket check. */
function applyTarget(response: Awaited<ReturnType<typeof getQualityTarget>>) {
  summary.value = response.summary ?? create(QualityTargetSummarySchema, {});
  rules.value = response.qualityRules;
  ruleHistory.value = new Map(
    response.ruleHistory.map((history) => [history.rule, history.executions])
  );
  targetColumns.value = response.targetColumns.map((column) => ({
    name: column.name,
    type: column.type,
    nullable: column.nullable,
  }));
  issues.value = response.openIssues;
  orphaned.value = response.orphanedReason !== "";
}

/**
 * Re-read the workspace without the resetting work `load` does. A "Run now"
 * leaves the page mounted and the drawer open, so it uses this to pick up the
 * new executions instead of flashing the empty skeleton.
 */
async function refreshWorkspace() {
  const ticket = ++loadTicket;
  const guid = targetGuid.value;
  const metaType = parseMetaType(route.query.metaType) ?? MetaType.UNSPECIFIED;
  try {
    const response = await getQualityTarget({ targetGuid: guid, metaType });
    if (ticket !== loadTicket) {
      return;
    }
    applyTarget(response);
  } catch {
    // A refresh that fails keeps the last good page; the action's own toast
    // already reported whether the run was submitted.
  }
}

/**
 * Wait until the executions a run planned leave PENDING/RUNNING, then let the
 * caller re-read the workspace. The page used to only toast "submitted", so a
 * reader saw "Never run" until they refreshed by hand.
 */
const RUN_SETTLE_TIMEOUT_MS = 30_000;
const RUN_SETTLE_POLL_MS = 1_500;

async function waitForExecutions(executions: QualityExecution[]) {
  const names = executions.map((execution) => execution.name).filter(Boolean);
  if (names.length === 0) {
    return;
  }
  const deadline = Date.now() + RUN_SETTLE_TIMEOUT_MS;
  while (Date.now() < deadline) {
    const current = await Promise.all(
      names.map((name) => getQualityExecution(name).catch(() => undefined))
    );
    if (
      current.every(
        (execution) => !execution || !isExecutionInProgress(execution.state)
      )
    ) {
      return;
    }
    await new Promise((resolve) => setTimeout(resolve, RUN_SETTLE_POLL_MS));
  }
}

async function load() {
  const ticket = ++loadTicket;
  loading.value = true;
  error.value = "";
  rules.value = [];
  ruleHistory.value = new Map();
  targetColumns.value = [];
  suggestions.value = [];
  issues.value = [];
  summary.value = create(QualityTargetSummarySchema, {});
  orphaned.value = false;
  draftsFailed.value = false;
  contract.value = undefined;
  contractError.value = "";
  contractLoading.value = true;
  newNames.value = new Set();
  selectedCheck.value = "";
  composerSuggestion.value = undefined;
  const guid = targetGuid.value;
  const metaType = parseMetaType(route.query.metaType) ?? MetaType.UNSPECIFIED;
  // Drafts need the suggest permission the aggregate read does not, and the
  // contract is a projection read of its own; both start alongside the workspace
  // and degrade one region each instead of failing the page.
  const draftsRead = loadDrafts(ticket);
  const contractRead = loadContract(ticket);
  try {
    const response = await getQualityTarget({ targetGuid: guid, metaType });
    if (ticket !== loadTicket) {
      return;
    }
    applyTarget(response);
  } catch (cause: unknown) {
    if (ticket !== loadTicket) {
      return;
    }
    error.value = formatError(cause, "dataQuality.workspace.rulesLoadFailed");
  } finally {
    await draftsRead;
    await contractRead;
    if (ticket === loadTicket) {
      loading.value = false;
      void scrollToHighlightedRule();
    }
  }
}

/** The drafts region refreshes within one workspace load, so force its read. */
function refreshDrafts() {
  void loadDrafts(loadTicket, true);
}

function onDraftsSuggested() {
  void loadDrafts(loadTicket, true);
}

/** A field's label pass reports its own failure; the queue is re-read either way. */
function onLabelsFailed(message: string) {
  labelError.value = message;
  void loadDrafts(loadTicket, true);
}

function onDraftAccepted(draft: QualitySuggestion, rule: QualityRule) {
  suggestions.value = suggestions.value.filter(
    (item) => item.name !== draft.name
  );
  newNames.value.delete(draft.name);
  rules.value = [...rules.value, rule];
  summary.value.ruleCount += 1;
  if (rule.state === QualityRuleState.ENABLED) {
    summary.value.enabledRuleCount += 1;
  }
  summary.value.pendingDraftCount = Math.max(
    0,
    summary.value.pendingDraftCount - 1
  );
  // The live checks changed, so the contract's published-vs-live diff changed too.
  void loadContract();
  void refreshTargetSchedule();
}

/**
 * A rule created in the composer joins the local list where the section grouping
 * files it; only the counts it changed are adjusted, nothing is re-read.
 */
function onRuleCreated(rule: QualityRule) {
  rules.value = [...rules.value, rule];
  summary.value.ruleCount += 1;
  if (rule.state === QualityRuleState.ENABLED) {
    summary.value.enabledRuleCount += 1;
  }
  // The contract strip must learn that the live checks no longer match the
  // published version, otherwise Publish stays disabled until a full reload.
  void loadContract();
  void refreshTargetSchedule();
}

/** A saved rule replaces itself in the list; an edit changes no count. */
function onRuleSaved(rule: QualityRule) {
  const suggestion = composerSuggestion.value;
  composerSuggestion.value = undefined;
  if (editingRule.value) {
    editingRule.value = undefined;
    replaceRule(rule);
    void loadContract();
    void refreshTargetSchedule();
    return;
  }
  if (suggestion) {
    // Creating from a draft accepts it server-side in the same request, so the
    // local queue drops it and the header's draft count follows.
    suggestions.value = suggestions.value.filter(
      (item) => item.name !== suggestion.name
    );
    newNames.value.delete(suggestion.name);
    summary.value.pendingDraftCount = Math.max(
      0,
      summary.value.pendingDraftCount - 1
    );
  }
  onRuleCreated(rule);
}

/** Replaces a rule in place, or appends it when it is new to this page. */
function replaceRule(rule: QualityRule) {
  const index = rules.value.findIndex((item) => item.name === rule.name);
  rules.value =
    index === -1
      ? [...rules.value, rule]
      : rules.value.map((item, position) => (position === index ? rule : item));
}

/** The drawer's edit hands the rule to the page's composer, then closes. */
function onCheckEdit(rule: QualityRule) {
  openEditor(rule);
  closeCheck();
}

/** A pause/resume writes only the state; the counts move with it. */
function onCheckChanged(rule: QualityRule) {
  const previous = rules.value.find((item) => item.name === rule.name);
  replaceRule(rule);
  if (!previous) {
    return;
  }
  const wasEnabled = previous.state === QualityRuleState.ENABLED;
  const isEnabled = rule.state === QualityRuleState.ENABLED;
  if (wasEnabled !== isEnabled) {
    summary.value.enabledRuleCount += isEnabled ? 1 : -1;
  }
  const wasPaused = previous.state === QualityRuleState.PAUSED;
  const isPaused = rule.state === QualityRuleState.PAUSED;
  if (wasPaused !== isPaused) {
    summary.value.pausedRuleCount += isPaused ? 1 : -1;
  }
  void loadContract();
  void refreshTargetSchedule();
}

/** Archiving drops the row and its count, and closes the sheet. */
function onCheckDeleted(name: string) {
  const removed = rules.value.find((item) => item.name === name);
  rules.value = rules.value.filter((item) => item.name !== name);
  const history = new Map(ruleHistory.value);
  history.delete(name);
  ruleHistory.value = history;
  if (removed) {
    summary.value.ruleCount = Math.max(0, summary.value.ruleCount - 1);
    if (removed.state === QualityRuleState.ENABLED) {
      summary.value.enabledRuleCount = Math.max(
        0,
        summary.value.enabledRuleCount - 1
      );
    }
    if (removed.state === QualityRuleState.PAUSED) {
      summary.value.pausedRuleCount = Math.max(
        0,
        summary.value.pausedRuleCount - 1
      );
    }
  }
  closeCheck();
  void loadContract();
  void refreshTargetSchedule();
}

/**
 * A publish or a settings save returns the contract it produced; the strip shows
 * that response rather than re-reading, so the version and drift counts are the
 * server's own.
 */
function onContractChanged(next: QualityContract) {
  contract.value = next;
  contractError.value = "";
}

function onDraftRejected(name: string) {
  suggestions.value = suggestions.value.filter((item) => item.name !== name);
  newNames.value.delete(name);
  summary.value.pendingDraftCount = Math.max(
    0,
    summary.value.pendingDraftCount - 1
  );
}

async function runAll() {
  if (runningAll.value || summary.value.ruleCount === 0) {
    return;
  }
  runningAll.value = true;
  try {
    const executions = await runQualityRules({ targetGuid: targetGuid.value });
    notify.success(
      t("dataQuality.workspace.runAllSubmitted", { count: executions.length })
    );
    await waitForExecutions(executions);
    await load();
  } catch (cause: unknown) {
    notify.error(formatError(cause, "dataQuality.workspace.runAllFailed"));
  } finally {
    runningAll.value = false;
  }
}

/**
 * Record that the target's checks were reviewed against its new structure. The
 * server moves only the saved structure snapshot, so the checks keep their
 * definitions and no revision is written; the summary's flag clears in place and
 * the next read confirms it.
 */
async function acknowledgeSchemaChange() {
  if (acknowledgingSchema.value) {
    return;
  }
  acknowledgingSchema.value = true;
  try {
    const count = await acknowledgeQualityTargetSchema({
      targetGuid: targetGuid.value,
      metaType: effectiveMetaType.value,
    });
    // The server moved every check's snapshot, so both the target's badge and the
    // per-check flags in the list (and the open drawer) are stale now.
    summary.value.schemaChanged = false;
    for (const rule of rules.value) {
      rule.targetSchemaChanged = false;
    }
    notify.success(
      t("dataQuality.workspace.acknowledgeSchemaChangeSuccess", { count })
    );
  } catch (cause: unknown) {
    notify.error(
      formatError(cause, "dataQuality.workspace.acknowledgeSchemaChangeFailed")
    );
  } finally {
    acknowledgingSchema.value = false;
  }
}

/**
 * Download this target's report as one self-contained HTML file. The server
 * writes the document in the language the page is reading and names the file;
 * the client only saves the returned bytes, so a report reads the same wherever
 * it is opened.
 */
async function exportReport() {
  if (reportRunning.value) {
    return;
  }
  reportRunning.value = true;
  try {
    const report = await exportQualityReport({
      targetGuid: targetGuid.value,
      metaType: effectiveMetaType.value,
      language: locale.value,
    });
    downloadBlob(
      new Blob([report.htmlContent], { type: "text/html;charset=utf-8" }),
      report.fileName || `quality-report-${fileTimestamp()}.html`
    );
    notify.success(t("dataQuality.workspace.reportDownloaded"));
  } catch (cause: unknown) {
    notify.error(
      formatError(cause, "dataQuality.workspace.exportReportFailed")
    );
  } finally {
    reportRunning.value = false;
  }
}

/**
 * Save the same rendered document as a durable report the owner can forward and
 * annotate. The report is rendered by the server through the export path, so a
 * saved report and a downloaded one are the same bytes.
 */
async function saveReport() {
  if (savingReport.value) {
    return;
  }
  savingReport.value = true;
  try {
    const report = await saveQualityReport({
      targetGuid: targetGuid.value,
      metaType: effectiveMetaType.value,
      language: locale.value,
    });
    notify.success(t("dataQuality.workspace.reportSaved"));
    const params = reportRouteParams(report.name);
    await router.push(
      params === undefined
        ? { name: "Reports" }
        : { name: "Report", params: { ...params } }
    );
  } catch (cause: unknown) {
    notify.error(formatError(cause, "dataQuality.workspace.saveReportFailed"));
  } finally {
    savingReport.value = false;
  }
}

async function runRule(rule: QualityRule) {
  if (runningRule.value !== "") {
    return;
  }
  runningRule.value = rule.name;
  try {
    const executions = await runQualityRules({ rules: [rule.name] });
    notify.success(t("dataQuality.executionStarted"));
    await waitForExecutions(executions);
    await refreshWorkspace();
  } catch (cause: unknown) {
    notify.error(formatError(cause, "dataQuality.workspace.runRuleFailed"));
  } finally {
    runningRule.value = "";
  }
}

/** Only read the workspace switch; the settings page owns changing it. */
async function loadLlmSetting() {
  try {
    const profile = await getWorkspaceProfileSetting();
    llmEnabled.value = profile.dataQuality?.enableLlmAnalysis ?? false;
  } catch {
    // A failed read is not evidence that the model is off. Keep the label action
    // available; the server refuses it with an actionable error if the switch is off.
    llmEnabled.value = true;
  }
}

onMounted(() => {
  void load();
  void loadLlmSetting();
});

// Navigating from one target's workspace to another reuses this component, so
// the whole workspace reloads with the GUID.
watch(targetGuid, () => {
  void load();
});

// A scoped member's suggest permission is answered after the first workspace
// load; without this the draft cards never appear even though the server counts
// them in the target summary.
watch(canSuggest, (allowed, previous) => {
  if (allowed && !previous) {
    void loadDrafts();
  }
});
</script>
