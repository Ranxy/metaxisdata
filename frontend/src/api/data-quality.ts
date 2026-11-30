import { create } from "@bufbuild/protobuf";
import type { Duration, Timestamp } from "@bufbuild/protobuf/wkt";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import {
  AcknowledgeQualityTargetSchemaRequestSchema,
  AdoptQualityAgentPendingSuggestionsRequestSchema,
  type AdoptQualityAgentPendingSuggestionsResponse,
  type BatchCreateQualityRuleResult,
  BatchCreateQualityRulesRequestSchema,
  type BatchUpdateQualityRuleResult,
  BatchUpdateQualityRulesRequestSchema,
  type BatchUpdateQualitySuggestionResult,
  BatchUpdateQualitySuggestionsRequestSchema,
  ColumnLabelAction,
  type ColumnProfile,
  type ColumnSemanticLabel,
  CreateQualityAgentRequestSchema,
  type CreateQualityAgentResponse,
  CreateQualityCodeTableRequestSchema,
  CreateQualityRuleRequestSchema,
  CreateQualityRuleTemplateRequestSchema,
  DeleteQualityCodeTableRequestSchema,
  DeleteQualityRuleRequestSchema,
  DeleteQualityRuleTemplateRequestSchema,
  DisableQualityAgentRequestSchema,
  DownloadQualityAgentFileRequestSchema,
  ExplainQualityExecutionRequestSchema,
  type ExplainQualityExecutionResponse,
  ExportQualityExecutionsRequestSchema,
  ExportQualityIssuesRequestSchema,
  ExportQualityReportRequestSchema,
  type ExportQualityReportResponse,
  ExportQualityTargetsRequestSchema,
  GetQualityAgentActivityRequestSchema,
  GetQualityAgentAskRequestSchema,
  GetQualityAgentRequestSchema,
  GetQualityAgentSessionRequestSchema,
  GetQualityAgentUsageRequestSchema,
  GetQualityCodeTableRequestSchema,
  GetQualityConsumptionCoverageRequestSchema,
  type GetQualityConsumptionCoverageResponse,
  GetQualityContractRequestSchema,
  GetQualityContractRevisionRequestSchema,
  type GetQualityContractRevisionResponse,
  GetQualityExecutionRequestSchema,
  GetQualityIssueRequestSchema,
  GetQualityLLMUsageRequestSchema,
  GetQualityOverviewRequestSchema,
  GetQualityRuleRequestSchema,
  GetQualityRuleTemplateRequestSchema,
  GetQualityRuleTrendRequestSchema,
  GetQualityRunRequestSchema,
  GetQualitySuggestionRequestSchema,
  GetQualityTargetImpactRequestSchema,
  type GetQualityTargetImpactResponse,
  GetQualityTargetRequestSchema,
  type GetQualityTargetResponse,
  GetQualityTargetScheduleRequestSchema,
  ListColumnLabelsRequestSchema,
  ListColumnProfilesRequestSchema,
  ListQualityAgentAsksRequestSchema,
  ListQualityAgentCaseActionsRequestSchema,
  ListQualityAgentCasesRequestSchema,
  ListQualityAgentConversationMessagesRequestSchema,
  type ListQualityAgentConversationMessagesResponse,
  ListQualityAgentDraftsRequestSchema,
  ListQualityAgentReportsRequestSchema,
  ListQualityAgentSessionMessagesRequestSchema,
  ListQualityAgentSessionsRequestSchema,
  ListQualityAgentsRequestSchema,
  ListQualityCodeTablesRequestSchema,
  ListQualityContractRevisionsRequestSchema,
  ListQualityExecutionsRequestSchema,
  ListQualityIssuesRequestSchema,
  ListQualityRulesRequestSchema,
  ListQualityRuleTemplatesRequestSchema,
  ListQualityRunsRequestSchema,
  ListQualitySuggestionsRequestSchema,
  ListQualityTargetsRequestSchema,
  PauseQualityAgentRequestSchema,
  PreviewQualityRuleRequestSchema,
  ProfileColumnsRequestSchema,
  PublishQualityContractRequestSchema,
  type PublishQualityContractResponse,
  type QualityAgent,
  type QualityAgentActivity,
  QualityAgentAdoptionMode,
  type QualityAgentAnswer,
  type QualityAgentAsk,
  QualityAgentAskStatus,
  type QualityAgentCase,
  type QualityAgentCaseAction,
  QualityAgentCaseState,
  QualityAgentMessageIntent,
  type QualityAgentReport,
  QualityAgentReportFrequency,
  type QualityAgentSession,
  type QualityAgentSessionMessage,
  QualityAgentSessionMode,
  QualityAgentSessionRole,
  QualityAgentSessionState,
  type QualityAgentUsage,
  type QualityCodeTable,
  type QualityContract,
  type QualityContractRevision,
  type QualityContractSettings,
  QualityDimension,
  type QualityExecution,
  QualityExecutionState,
  QualityExecutionTrigger,
  type QualityIssue,
  QualityIssueSchema,
  QualityIssueStatus,
  type QualityLLMUsage,
  type QualityOverview,
  type QualityPlan,
  type QualityReference,
  QualityResolutionReason,
  type QualityRule,
  QualityRuleState,
  type QualityRuleTemplate,
  type QualityRuleTrend,
  QualityRuleType,
  type QualityRun,
  type QualitySemanticType,
  QualitySeverity,
  QualityStatus,
  type QualitySuggestion,
  QualitySuggestionKind,
  QualitySuggestionSource,
  QualitySuggestionStatus,
  QualityTargetKeySchema,
  QualityTargetOrder,
  type QualityTargetSchedule,
  type QualityTargetSummary,
  RecommendQualityChecksRequestSchema,
  type RecommendQualityChecksResponse,
  ResolveQualityReferenceRequestSchema,
  ResumeQualityAgentSessionRequestSchema,
  RunQualityRulesRequestSchema,
  SendQualityAgentMessageRequestSchema,
  SetQualityAgentAdoptionRequestSchema,
  StartQualityAgentRequestSchema,
  SuggestColumnLabelsRequestSchema,
  type SuggestColumnLabelsResponse,
  SuggestQualityRuleRequestSchema,
  type SuggestQualityRuleResponse,
  UpdateColumnLabelRequestSchema,
  UpdateQualityAgentRequestSchema,
  UpdateQualityCodeTableRequestSchema,
  UpdateQualityContractRequestSchema,
  UpdateQualityIssueRequestSchema,
  type UpdateQualityRuleRequest,
  UpdateQualityRuleRequestSchema,
  UpdateQualityRuleTemplateRequestSchema,
  UpdateQualitySuggestionRequestSchema,
  UpdateQualityTargetScheduleRequestSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import { type CsvDownload, collectCsvStream } from "@/utils/csv";
import { dataQualityClient } from "./client";
import { type ListPage, listAll } from "./list";

/**
 * The workspace the quality surfaces belong to. The service scopes every query
 * to the authenticated caller's workspace, so `-` only names the resource.
 */
const WORKSPACE_PARENT = "workspaces/-";

/** The resource-name segment a quality rule's id occupies. */
const RULE_SEGMENT = "qualityRules";

/** Format: workspaces/{workspace}/qualityRules/{quality_rule}. */
export function qualityRuleName(id: string): string {
  return `${WORKSPACE_PARENT}/${RULE_SEGMENT}/${id}`;
}

/** The id part of a quality rule's resource name; the name itself if it has none. */
export function qualityRuleID(name: string): string {
  return name.slice(name.lastIndexOf("/") + 1);
}

/** The resource-name segment a quality execution's id occupies. */
const EXECUTION_SEGMENT = "qualityExecutions";

/** Format: workspaces/{workspace}/qualityExecutions/{quality_execution}. */
export function qualityExecutionName(id: string): string {
  return `${WORKSPACE_PARENT}/${EXECUTION_SEGMENT}/${id}`;
}

/** The id part of a quality execution's resource name; the name itself if it has none. */
export function qualityExecutionID(name: string): string {
  return name.slice(name.lastIndexOf("/") + 1);
}

/** The resource-name segment a quality run's id occupies. */
const RUN_SEGMENT = "qualityRuns";

/** Format: workspaces/{workspace}/qualityRuns/{quality_run}. */
export function qualityRunName(id: string): string {
  return `${WORKSPACE_PARENT}/${RUN_SEGMENT}/${id}`;
}

/** The id part of a quality run's resource name; the name itself if it has none. */
export function qualityRunID(name: string): string {
  return name.slice(name.lastIndexOf("/") + 1);
}

/** The resource-name segment a quality issue's id occupies. */
const ISSUE_SEGMENT = "qualityIssues";

/** Format: workspaces/{workspace}/qualityIssues/{quality_issue}. */
export function qualityIssueName(id: string): string {
  return `${WORKSPACE_PARENT}/${ISSUE_SEGMENT}/${id}`;
}

/** The id part of a quality issue's resource name; the name itself if it has none. */
export function qualityIssueID(name: string): string {
  return name.slice(name.lastIndexOf("/") + 1);
}

// ---- targets ----

/** One page of the target directory: every target with rules, in the requested order. */
export async function listQualityTargets(options: {
  pageSize?: number;
  pageToken?: string;
  /** A GUID path prefix, not a name match. */
  instance?: string;
  database?: string;
  schema?: string;
  table?: string;
  /** A case-insensitive substring over the target's path and GUID. */
  search?: string;
  /**
   * The exact targets to answer, in request order. A selection is not a page:
   * the server ignores `pageSize`, `pageToken` and `orderBy`, caps one request
   * at 200 keys, and omits a key with no live rule — that target is simply not
   * monitored.
   */
  targets?: ReadonlyArray<{ targetGuid: string; metaType: MetaType }>;
  /** Only targets whose worst latest result is this status. */
  worstStatus?: QualityStatus;
  hasOpenIssue?: boolean;
  hasPendingDraft?: boolean;
  orderBy?: QualityTargetOrder;
  signal?: AbortSignal;
}): Promise<ListPage<QualityTargetSummary>> {
  const request = create(ListQualityTargetsRequestSchema, {
    parent: WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
    instance: options.instance ?? "",
    database: options.database ?? "",
    schema: options.schema ?? "",
    table: options.table ?? "",
    search: options.search ?? "",
    targets: (options.targets ?? []).map((target) =>
      create(QualityTargetKeySchema, {
        targetGuid: target.targetGuid,
        metaType: target.metaType,
      })
    ),
    worstStatus: options.worstStatus ?? QualityStatus.UNSPECIFIED,
    hasOpenIssue: options.hasOpenIssue ?? false,
    hasPendingDraft: options.hasPendingDraft ?? false,
    orderBy: options.orderBy ?? QualityTargetOrder.UNSPECIFIED,
  });
  const response = await dataQualityClient.listQualityTargets(request, {
    signal: options.signal,
  });
  return {
    items: response.qualityTargets,
    nextPageToken: response.nextPageToken,
  };
}

/**
 * One target's workspace: its health summary, every live rule and its unresolved
 * issues. AI drafts are absent because reading them needs the suggest
 * permission this RPC does not require; the caller reads that queue separately.
 * A target with no rules still resolves when its metadata type is known.
 */
export async function getQualityTarget(options: {
  targetGuid: string;
  /** UNSPECIFIED lets the server derive it from the target's rules. */
  metaType?: MetaType;
  signal?: AbortSignal;
}): Promise<GetQualityTargetResponse> {
  const request = create(GetQualityTargetRequestSchema, {
    parent: WORKSPACE_PARENT,
    targetGuid: options.targetGuid,
    metaType: options.metaType ?? MetaType.UNSPECIFIED,
  });
  return await dataQualityClient.getQualityTarget(request, {
    signal: options.signal,
  });
}

/**
 * One target's recorded lineage impact: the assets its data reaches downstream
 * and the upstream targets whose checks failed or whose structure changed in
 * the window before `asOf`. Both lists are bounded walks over the recorded
 * lineage, so an empty list means no recorded edge, not "no consumers".
 */
export async function getQualityTargetImpact(options: {
  targetGuid: string;
  metaType: MetaType;
  /** How many levels downstream to walk, 1-3; zero means two. */
  depth?: number;
  /** The instant the root-cause window ends; unset means now. */
  asOf?: Timestamp;
  /** How far back root-cause evidence is read, in hours 1-168; zero means 24. */
  windowHours?: number;
  signal?: AbortSignal;
}): Promise<GetQualityTargetImpactResponse> {
  const request = create(GetQualityTargetImpactRequestSchema, {
    parent: WORKSPACE_PARENT,
    target: create(QualityTargetKeySchema, {
      targetGuid: options.targetGuid,
      metaType: options.metaType,
    }),
    depth: options.depth ?? 2,
    asOf: options.asOf,
    windowHours: options.windowHours ?? 24,
  });
  return await dataQualityClient.getQualityTargetImpact(request, {
    signal: options.signal,
  });
}

/**
 * Re-baseline a target's checks to its current structure, clearing the
 * schema-changed signal after a review. The checks keep their definitions; only
 * their saved structure snapshot moves, so no rule revision is written. Returns
 * how many checks moved (zero when they were already current).
 */
export async function acknowledgeQualityTargetSchema(options: {
  targetGuid: string;
  /** UNSPECIFIED lets the server derive it from the target's rules. */
  metaType?: MetaType;
}): Promise<number> {
  const request = create(AcknowledgeQualityTargetSchemaRequestSchema, {
    parent: WORKSPACE_PARENT,
    targetGuid: options.targetGuid,
    metaType: options.metaType ?? MetaType.UNSPECIFIED,
  });
  const response =
    await dataQualityClient.acknowledgeQualityTargetSchema(request);
  return response.baselinedRuleCount;
}

/**
 * Set a target's one schedule. Every enabled check on the target runs at this
 * cadence; scheduling is rescheduled from now and does not run the checks. The
 * two forms are exclusive: a fixed interval, or a five-field cron expression in
 * an IANA time zone.
 */
export async function updateQualityTargetSchedule(
  options: {
    targetGuid: string;
    /** UNSPECIFIED lets the server derive it from the target's rules. */
    metaType?: MetaType;
  } & ({ scheduleInterval: Duration } | { cron: string; timezone: string })
): Promise<QualityTargetSchedule> {
  const request = create(UpdateQualityTargetScheduleRequestSchema, {
    parent: WORKSPACE_PARENT,
    targetGuid: options.targetGuid,
    metaType: options.metaType ?? MetaType.UNSPECIFIED,
    ...("scheduleInterval" in options
      ? { scheduleInterval: options.scheduleInterval }
      : { cron: options.cron, timezone: options.timezone }),
  });
  return await dataQualityClient.updateQualityTargetSchedule(request);
}

/**
 * Read one target's schedule without its rules, executions and issues. A rule
 * lifecycle change can move the target's next run, so the workspace refreshes
 * this instead of re-reading the whole target after every check edit.
 */
export async function getQualityTargetSchedule(options: {
  targetGuid: string;
  /** UNSPECIFIED lets the server derive it from the target's rules. */
  metaType?: MetaType;
  signal?: AbortSignal;
}): Promise<QualityTargetSchedule> {
  const request = create(GetQualityTargetScheduleRequestSchema, {
    parent: WORKSPACE_PARENT,
    targetGuid: options.targetGuid,
    metaType: options.metaType ?? MetaType.UNSPECIFIED,
  });
  return await dataQualityClient.getQualityTargetSchedule(request, {
    signal: options.signal,
  });
}

// ---- contract ----

/**
 * Read one target's contract: its target-level defaults, the newest published
 * version and whether the live rules differ from that snapshot. The target is
 * named by GUID, like GetQualityTarget; a contract is a projection of the rules,
 * so it needs no resource name of its own.
 */
export async function getQualityContract(options: {
  targetGuid: string;
  /** UNSPECIFIED lets the server derive it from the target's rules. */
  metaType?: MetaType;
  signal?: AbortSignal;
}): Promise<QualityContract> {
  const request = create(GetQualityContractRequestSchema, {
    parent: WORKSPACE_PARENT,
    targetGuid: options.targetGuid,
    metaType: options.metaType ?? MetaType.UNSPECIFIED,
  });
  return await dataQualityClient.getQualityContract(request, {
    signal: options.signal,
  });
}

/**
 * Replace the target-level defaults. The settings message is complete, so a field
 * left unset is cleared rather than kept; the server records the change as an
 * unpublished difference from the published version.
 */
export async function updateQualityContract(options: {
  targetGuid: string;
  metaType?: MetaType;
  settings: QualityContractSettings;
  /** The complete plan declaration; absent leaves the current one untouched. */
  draft?: QualityPlan;
  /** The published version the declaration is aligned to; required with draft. */
  stagedBaseVersion?: number;
}): Promise<QualityContract> {
  const request = create(UpdateQualityContractRequestSchema, {
    parent: WORKSPACE_PARENT,
    targetGuid: options.targetGuid,
    metaType: options.metaType ?? MetaType.UNSPECIFIED,
    settings: options.settings,
    draft: options.draft,
    stagedBaseVersion: options.stagedBaseVersion ?? 0,
  });
  return await dataQualityClient.updateQualityContract(request);
}

/**
 * Record the live rules and settings as the target's next version. Republishing an
 * unchanged contract is a no-op: the response says so rather than creating a
 * version that promises nothing new.
 */
export async function publishQualityContract(options: {
  targetGuid: string;
  metaType?: MetaType;
  /** Why this version exists; shown in the history. */
  note?: string;
}): Promise<PublishQualityContractResponse> {
  const request = create(PublishQualityContractRequestSchema, {
    parent: WORKSPACE_PARENT,
    targetGuid: options.targetGuid,
    metaType: options.metaType ?? MetaType.UNSPECIFIED,
    note: options.note ?? "",
  });
  return await dataQualityClient.publishQualityContract(request);
}

/** One page of published versions, newest first. */
export async function listQualityContractRevisions(options: {
  targetGuid: string;
  metaType?: MetaType;
  pageSize?: number;
  pageToken?: string;
  signal?: AbortSignal;
}): Promise<ListPage<QualityContractRevision>> {
  const request = create(ListQualityContractRevisionsRequestSchema, {
    parent: WORKSPACE_PARENT,
    targetGuid: options.targetGuid,
    metaType: options.metaType ?? MetaType.UNSPECIFIED,
    pageSize: options.pageSize ?? 20,
    pageToken: options.pageToken ?? "",
  });
  const response = await dataQualityClient.listQualityContractRevisions(
    request,
    { signal: options.signal }
  );
  return {
    items: response.revisions,
    nextPageToken: response.nextPageToken,
  };
}

/** One published version with its checks, so a client can diff it locally. */
export async function getQualityContractRevision(options: {
  targetGuid: string;
  metaType?: MetaType;
  version: number;
}): Promise<GetQualityContractRevisionResponse> {
  const request = create(GetQualityContractRevisionRequestSchema, {
    parent: WORKSPACE_PARENT,
    targetGuid: options.targetGuid,
    metaType: options.metaType ?? MetaType.UNSPECIFIED,
    version: options.version,
  });
  return await dataQualityClient.getQualityContractRevision(request);
}

/** One page of rules, newest first. */
export async function listQualityRules(options: {
  pageSize?: number;
  pageToken?: string;
  /** A GUID path prefix, not a name match. */
  instance?: string;
  database?: string;
  schema?: string;
  table?: string;
  targetGuid?: string;
  dimension?: QualityDimension;
  ruleType?: QualityRuleType;
  severity?: QualitySeverity;
  state?: QualityRuleState;
  owner?: string;
  /** When true, only rules with no owner; mutually exclusive with a non-empty owner. */
  ownerUnassigned?: boolean;
  /** A substring match over the title and description. */
  search?: string;
  signal?: AbortSignal;
}): Promise<ListPage<QualityRule>> {
  const request = create(ListQualityRulesRequestSchema, {
    parent: WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
    instance: options.instance ?? "",
    database: options.database ?? "",
    schema: options.schema ?? "",
    table: options.table ?? "",
    targetGuid: options.targetGuid ?? "",
    dimension: options.dimension ?? QualityDimension.UNSPECIFIED,
    ruleType: options.ruleType ?? QualityRuleType.UNSPECIFIED,
    severity: options.severity ?? QualitySeverity.UNSPECIFIED,
    state: options.state ?? QualityRuleState.UNSPECIFIED,
    owner: options.owner ?? "",
    ownerUnassigned: options.ownerUnassigned ?? false,
    search: options.search ?? "",
  });
  const response = await dataQualityClient.listQualityRules(request, {
    signal: options.signal,
  });
  return {
    items: response.qualityRules,
    nextPageToken: response.nextPageToken,
  };
}

export async function listAllQualityRules(
  options: { pageSize?: number; state?: QualityRuleState } = {}
): Promise<QualityRule[]> {
  return await listAll((pageToken) =>
    listQualityRules({
      pageSize: options.pageSize ?? 1000,
      pageToken,
      state: options.state,
    })
  );
}

/** Read one rule, including its latest result summary. */
export async function getQualityRule(name: string): Promise<QualityRule> {
  const request = create(GetQualityRuleRequestSchema, { name });
  return await dataQualityClient.getQualityRule(request);
}

/**
 * One check's measured history, oldest point first, plus the threshold band its
 * newest point was judged against and a threshold suggested from the same
 * history. `limit` counts judged executions, not executions: skipped or
 * never-judged runs are not points.
 */
export async function getQualityRuleTrend(
  name: string,
  options: { limit?: number; signal?: AbortSignal } = {}
): Promise<QualityRuleTrend> {
  const request = create(GetQualityRuleTrendRequestSchema, {
    name,
    limit: options.limit ?? 0,
  });
  return await dataQualityClient.getQualityRuleTrend(request, {
    signal: options.signal,
  });
}

/**
 * Create a rule. The server assigns its name and first revision.
 *
 * When `suggestionName` is set the rule is created from that suggestion in one
 * request: the server takes the target from the suggestion, compiles the rule,
 * saves it and marks the suggestion accepted. The decision is a side effect —
 * a failed decision does not roll the rule back.
 */
export async function createQualityRule(
  rule: QualityRule,
  suggestionName = ""
): Promise<QualityRule> {
  const request = create(CreateQualityRuleRequestSchema, {
    parent: WORKSPACE_PARENT,
    rule,
    suggestion: suggestionName,
  });
  return await dataQualityClient.createQualityRule(request);
}

/**
 * Update exactly the fields named by `updateMask`. A semantic edit appends a
 * revision, so the mask should stay as narrow as the change.
 */
export async function updateQualityRule(
  rule: QualityRule,
  updateMask: string[]
): Promise<QualityRule> {
  const request = create(UpdateQualityRuleRequestSchema, {
    rule,
    updateMask: create(FieldMaskSchema, { paths: updateMask }),
  });
  return await dataQualityClient.updateQualityRule(request);
}

/**
 * Update up to 200 rules in one call. Every item carries its own mask, so one
 * batch can edit different fields, and its rule's revision, so a stale item is
 * rejected instead of overwriting a newer definition. Results are aligned with
 * `requests`; a failed item carries its error and does not stop the rest.
 */
export async function batchUpdateQualityRules(
  requests: UpdateQualityRuleRequest[]
): Promise<BatchUpdateQualityRuleResult[]> {
  const request = create(BatchUpdateQualityRulesRequestSchema, {
    parent: WORKSPACE_PARENT,
    requests,
  });
  const response = await dataQualityClient.batchUpdateQualityRules(request);
  return response.results;
}

/** Archive a rule. Its revisions and executions stay readable. */
export async function deleteQualityRule(name: string): Promise<void> {
  const request = create(DeleteQualityRuleRequestSchema, { name });
  await dataQualityClient.deleteQualityRule(request);
}

// ---- rule templates and code tables ----

/** One page of the workspace's custom rule templates, newest first. */
export async function listQualityRuleTemplates(
  options: { pageSize?: number; pageToken?: string; signal?: AbortSignal } = {}
): Promise<ListPage<QualityRuleTemplate>> {
  const request = create(ListQualityRuleTemplatesRequestSchema, {
    parent: WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
  });
  const response = await dataQualityClient.listQualityRuleTemplates(request, {
    signal: options.signal,
  });
  return {
    items: response.qualityRuleTemplates,
    nextPageToken: response.nextPageToken,
  };
}

/** Every custom rule template the caller can see, walking the cursor pages. */
export async function listAllQualityRuleTemplates(
  options: { pageSize?: number } = {}
): Promise<QualityRuleTemplate[]> {
  return await listAll((pageToken) =>
    listQualityRuleTemplates({ pageSize: options.pageSize ?? 1000, pageToken })
  );
}

/** Read one custom rule template by resource name. */
export async function getQualityRuleTemplate(
  name: string,
  signal?: AbortSignal
): Promise<QualityRuleTemplate> {
  const request = create(GetQualityRuleTemplateRequestSchema, { name });
  return await dataQualityClient.getQualityRuleTemplate(request, { signal });
}

/**
 * Create a custom rule template. The server assigns its name and clears the
 * target-bound fields (columns, filter, schema-drift snapshot) from the config.
 */
export async function createQualityRuleTemplate(
  template: QualityRuleTemplate
): Promise<QualityRuleTemplate> {
  const request = create(CreateQualityRuleTemplateRequestSchema, {
    parent: WORKSPACE_PARENT,
    qualityRuleTemplate: template,
  });
  return await dataQualityClient.createQualityRuleTemplate(request);
}

/** Update exactly the fields named by `updateMask`. */
export async function updateQualityRuleTemplate(
  template: QualityRuleTemplate,
  updateMask: string[]
): Promise<QualityRuleTemplate> {
  const request = create(UpdateQualityRuleTemplateRequestSchema, {
    qualityRuleTemplate: template,
    updateMask: create(FieldMaskSchema, { paths: updateMask }),
  });
  return await dataQualityClient.updateQualityRuleTemplate(request);
}

/** Delete a custom template. Checks already created from it are unaffected. */
export async function deleteQualityRuleTemplate(name: string): Promise<void> {
  const request = create(DeleteQualityRuleTemplateRequestSchema, { name });
  await dataQualityClient.deleteQualityRuleTemplate(request);
}

/**
 * One page of the workspace's code tables, newest first. A summary carries each
 * table's value count but not its values; read one with GetQualityCodeTable.
 */
export async function listQualityCodeTables(
  options: { pageSize?: number; pageToken?: string; signal?: AbortSignal } = {}
): Promise<ListPage<QualityCodeTable>> {
  const request = create(ListQualityCodeTablesRequestSchema, {
    parent: WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
  });
  const response = await dataQualityClient.listQualityCodeTables(request, {
    signal: options.signal,
  });
  return {
    items: response.qualityCodeTables,
    nextPageToken: response.nextPageToken,
  };
}

/** Every code table summary the caller can see, walking the cursor pages. */
export async function listAllQualityCodeTables(
  options: { pageSize?: number } = {}
): Promise<QualityCodeTable[]> {
  return await listAll((pageToken) =>
    listQualityCodeTables({ pageSize: options.pageSize ?? 1000, pageToken })
  );
}

/** Read one code table including its values. */
export async function getQualityCodeTable(
  name: string,
  signal?: AbortSignal
): Promise<QualityCodeTable> {
  const request = create(GetQualityCodeTableRequestSchema, { name });
  return await dataQualityClient.getQualityCodeTable(request, { signal });
}

/** Create a code table. The server sorts, de-duplicates and caps the values. */
export async function createQualityCodeTable(
  table: QualityCodeTable
): Promise<QualityCodeTable> {
  const request = create(CreateQualityCodeTableRequestSchema, {
    parent: WORKSPACE_PARENT,
    qualityCodeTable: table,
  });
  return await dataQualityClient.createQualityCodeTable(request);
}

/** Update exactly the fields named by `updateMask`; replacing values is the import path. */
export async function updateQualityCodeTable(
  table: QualityCodeTable,
  updateMask: string[]
): Promise<QualityCodeTable> {
  const request = create(UpdateQualityCodeTableRequestSchema, {
    qualityCodeTable: table,
    updateMask: create(FieldMaskSchema, { paths: updateMask }),
  });
  return await dataQualityClient.updateQualityCodeTable(request);
}

/**
 * Delete a code table. A table still referenced by a rule or a template is
 * refused with FailedPrecondition rather than silently breaking those checks.
 */
export async function deleteQualityCodeTable(name: string): Promise<void> {
  const request = create(DeleteQualityCodeTableRequestSchema, { name });
  await dataQualityClient.deleteQualityCodeTable(request);
}

/** Compile and probe a rule without saving it or creating an execution. */
export async function previewQualityRule(rule: QualityRule) {
  const request = create(PreviewQualityRuleRequestSchema, {
    parent: WORKSPACE_PARENT,
    rule,
  });
  return await dataQualityClient.previewQualityRule(request);
}

/**
 * Run rules now. At least one of `rules`, `instance` or `targetGuid` selects the
 * rules; the server plans one execution per rule and returns them PENDING.
 */
export async function runQualityRules(options: {
  rules?: string[];
  /** Format: instances/{instance}. */
  instance?: string;
  targetGuid?: string;
}): Promise<QualityExecution[]> {
  const request = create(RunQualityRulesRequestSchema, {
    parent: WORKSPACE_PARENT,
    rules: options.rules ?? [],
    instance: options.instance ?? "",
    targetGuid: options.targetGuid ?? "",
  });
  const response = await dataQualityClient.runQualityRules(request);
  return response.executions;
}

/** One page of executions, newest first. */
export async function listQualityExecutions(options: {
  pageSize?: number;
  pageToken?: string;
  /** The lifecycle to filter by, e.g. only PENDING executions. */
  state?: QualityExecutionState;
  /** The verdict to filter by; completed executions only. */
  outcome?: QualityStatus;
  trigger?: QualityExecutionTrigger;
  /** Format: workspaces/{workspace}/qualityRules/{quality_rule}. */
  rule?: string;
  /** The exact target GUID. */
  targetGuid?: string;
  /** Only the executions planned by this run. */
  run?: string;
  /** Format: instances/{instance}. */
  instance?: string;
  /** Format: users/{user}. */
  initiator?: string;
  startTime?: Timestamp;
  endTime?: Timestamp;
  signal?: AbortSignal;
}): Promise<ListPage<QualityExecution>> {
  const request = create(ListQualityExecutionsRequestSchema, {
    parent: WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
    state: options.state ?? QualityExecutionState.UNSPECIFIED,
    outcome: options.outcome ?? QualityStatus.UNSPECIFIED,
    trigger: options.trigger ?? QualityExecutionTrigger.UNSPECIFIED,
    rule: options.rule ?? "",
    targetGuid: options.targetGuid ?? "",
    run: options.run ?? "",
    instance: options.instance ?? "",
    initiator: options.initiator ?? "",
    ...(options.startTime ? { startTime: options.startTime } : {}),
    ...(options.endTime ? { endTime: options.endTime } : {}),
  });
  const response = await dataQualityClient.listQualityExecutions(request, {
    signal: options.signal,
  });
  return {
    items: response.qualityExecutions,
    nextPageToken: response.nextPageToken,
  };
}

/** Read one execution with its state, verdict and evidence. */
export async function getQualityExecution(
  name: string,
  options: { signal?: AbortSignal } = {}
): Promise<QualityExecution> {
  const request = create(GetQualityExecutionRequestSchema, { name });
  return await dataQualityClient.getQualityExecution(request, {
    signal: options.signal,
  });
}

/**
 * Resolve one public citation number ("#125") into the entity it names. The number
 * carries no kind, so this read is what turns it into a route and a preview; an
 * unknown number and one the caller may not read both answer NotFound, which the
 * caller renders as an unavailable citation rather than a dead link.
 */
export async function resolveQualityReference(
  number: number,
  options: { signal?: AbortSignal } = {}
): Promise<QualityReference> {
  const request = create(ResolveQualityReferenceRequestSchema, {
    parent: "workspaces/-",
    number: BigInt(number),
  });
  return await dataQualityClient.resolveQualityReference(request, {
    signal: options.signal,
  });
}

/**
 * One page of runs, newest first. A run is one dispatch batch: the executions a
 * scheduler tick or a manual request planned for exactly one target, so the run's
 * target, counts and outcome answer "what did this batch do to this table?"
 * without reading every execution.
 */
export async function listQualityRuns(options: {
  pageSize?: number;
  pageToken?: string;
  /** Only runs that planned at least one execution for this target GUID. */
  targetGuid?: string;
  /** The target's object type; pairs with targetGuid to filter by identity. */
  metaType?: MetaType;
  /** Format: instances/{instance}. */
  instance?: string;
  trigger?: QualityExecutionTrigger;
  state?: QualityExecutionState;
  outcome?: QualityStatus;
  startTime?: Timestamp;
  endTime?: Timestamp;
  signal?: AbortSignal;
}): Promise<ListPage<QualityRun>> {
  const request = create(ListQualityRunsRequestSchema, {
    parent: WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
    targetGuid: options.targetGuid ?? "",
    metaType: options.metaType ?? MetaType.UNSPECIFIED,
    instance: options.instance ?? "",
    trigger: options.trigger ?? QualityExecutionTrigger.UNSPECIFIED,
    state: options.state ?? QualityExecutionState.UNSPECIFIED,
    outcome: options.outcome ?? QualityStatus.UNSPECIFIED,
    ...(options.startTime ? { startTime: options.startTime } : {}),
    ...(options.endTime ? { endTime: options.endTime } : {}),
  });
  const response = await dataQualityClient.listQualityRuns(request, {
    signal: options.signal,
  });
  return {
    items: response.qualityRuns,
    nextPageToken: response.nextPageToken,
  };
}

/** Read one run with every target slice it touched. */
export async function getQualityRun(name: string): Promise<QualityRun> {
  const request = create(GetQualityRunRequestSchema, { name });
  return await dataQualityClient.getQualityRun(request);
}

/** One page of issues, most recently seen first. */
export async function listQualityIssues(options: {
  pageSize?: number;
  pageToken?: string;
  status?: QualityIssueStatus;
  severity?: QualitySeverity;
  /** Format: workspaces/{workspace}/qualityRules/{quality_rule}. */
  rule?: string;
  targetGuid?: string;
  /** Format: users/{user}. */
  owner?: string;
  startTime?: Timestamp;
  endTime?: Timestamp;
  signal?: AbortSignal;
}): Promise<ListPage<QualityIssue>> {
  const request = create(ListQualityIssuesRequestSchema, {
    parent: WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
    status: options.status ?? QualityIssueStatus.UNSPECIFIED,
    severity: options.severity ?? QualitySeverity.UNSPECIFIED,
    rule: options.rule ?? "",
    targetGuid: options.targetGuid ?? "",
    owner: options.owner ?? "",
    ...(options.startTime ? { startTime: options.startTime } : {}),
    ...(options.endTime ? { endTime: options.endTime } : {}),
  });
  const response = await dataQualityClient.listQualityIssues(request, {
    signal: options.signal,
  });
  return {
    items: response.qualityIssues,
    nextPageToken: response.nextPageToken,
  };
}

/** Every issue the caller can see, walking the cursor pages. */
export async function listAllQualityIssues(
  options: { pageSize?: number } = {}
): Promise<QualityIssue[]> {
  return await listAll((pageToken) =>
    listQualityIssues({ pageSize: options.pageSize ?? 1000, pageToken })
  );
}

/** Read one issue by its full resource name. */
export async function getQualityIssue(name: string): Promise<QualityIssue> {
  const request = create(GetQualityIssueRequestSchema, { name });
  return await dataQualityClient.getQualityIssue(request);
}

/**
 * Acknowledge an open issue. Acknowledgement is an action rather than a stored
 * field, so the update mask names the input-only path `acknowledged`.
 */
export async function acknowledgeQualityIssue(
  issue: QualityIssue
): Promise<QualityIssue> {
  const request = create(UpdateQualityIssueRequestSchema, {
    issue,
    updateMask: create(FieldMaskSchema, { paths: ["acknowledged"] }),
    acknowledged: true,
  });
  return await dataQualityClient.updateQualityIssue(request);
}

/** Close an issue with a reason and an optional note. */
export async function resolveQualityIssue(
  issue: QualityIssue,
  reason: QualityResolutionReason,
  note: string
): Promise<QualityIssue> {
  const resolved = create(QualityIssueSchema, issue);
  resolved.status = QualityIssueStatus.RESOLVED;
  resolved.resolutionReason = reason;
  resolved.resolutionNote = note.trim();
  const request = create(UpdateQualityIssueRequestSchema, {
    issue: resolved,
    updateMask: create(FieldMaskSchema, {
      paths: ["status", "resolution_reason", "resolution_note"],
    }),
  });
  return await dataQualityClient.updateQualityIssue(request);
}

/**
 * Mute an issue's notifications until `mutedUntil`. The rule keeps running and
 * executions keep being recorded; only the notifications stop.
 */
export async function muteQualityIssue(
  issue: QualityIssue,
  mutedUntil: Timestamp
): Promise<QualityIssue> {
  const muted = create(QualityIssueSchema, issue);
  muted.mutedUntil = mutedUntil;
  const request = create(UpdateQualityIssueRequestSchema, {
    issue: muted,
    updateMask: create(FieldMaskSchema, { paths: ["muted_until"] }),
  });
  return await dataQualityClient.updateQualityIssue(request);
}

/** The workspace-level quality summary the overview page renders. */
export async function getQualityOverview(
  options: { trendDays?: number; signal?: AbortSignal } = {}
): Promise<QualityOverview> {
  const request = create(GetQualityOverviewRequestSchema, {
    parent: WORKSPACE_PARENT,
    trendDays: options.trendDays ?? 0,
  });
  return await dataQualityClient.getQualityOverview(request, {
    signal: options.signal,
  });
}

/**
 * The share of recorded consumer assets — assets another object's lineage reads
 * — that have an enabled check, plus the unmonitored ones. It is a separate read
 * because answering it costs one grouped scan of the lineage table, which the
 * overview must not pay on every load.
 */
export async function getQualityConsumptionCoverage(
  options: {
    /** How many gaps to return, 1-100; zero means 20. */
    pageSize?: number;
    signal?: AbortSignal;
  } = {}
): Promise<GetQualityConsumptionCoverageResponse> {
  const request = create(GetQualityConsumptionCoverageRequestSchema, {
    parent: WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 0,
  });
  return await dataQualityClient.getQualityConsumptionCoverage(request, {
    signal: options.signal,
  });
}

// ---- suggestions ----

/** One page of the suggestion queue, newest first. */
export async function listQualitySuggestions(options: {
  pageSize?: number;
  pageToken?: string;
  status?: QualitySuggestionStatus;
  kind?: QualitySuggestionKind;
  source?: QualitySuggestionSource;
  targetGuid?: string;
  /** GUID path prefixes, like the rule list: the deepest one narrows the list. */
  instance?: string;
  database?: string;
  schema?: string;
  table?: string;
  signal?: AbortSignal;
}): Promise<ListPage<QualitySuggestion>> {
  const request = create(ListQualitySuggestionsRequestSchema, {
    parent: WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
    status: options.status ?? QualitySuggestionStatus.UNSPECIFIED,
    kind: options.kind ?? QualitySuggestionKind.UNSPECIFIED,
    source: options.source ?? QualitySuggestionSource.UNSPECIFIED,
    targetGuid: options.targetGuid ?? "",
    instance: options.instance ?? "",
    database: options.database ?? "",
    schema: options.schema ?? "",
    table: options.table ?? "",
  });
  const response = await dataQualityClient.listQualitySuggestions(request, {
    signal: options.signal,
  });
  return {
    items: response.qualitySuggestions,
    nextPageToken: response.nextPageToken,
  };
}

/** Read one suggestion by resource name; a missing one is `NotFound`. */
export async function getQualitySuggestion(
  name: string,
  signal?: AbortSignal
): Promise<QualitySuggestion> {
  const request = create(GetQualitySuggestionRequestSchema, { name });
  return await dataQualityClient.getQualitySuggestion(request, { signal });
}

/** Accept or reject a suggestion, optionally recording why. */
export async function updateQualitySuggestion(options: {
  name: string;
  decision: QualitySuggestionStatus;
  note?: string;
  signal?: AbortSignal;
}): Promise<QualitySuggestion> {
  const request = create(UpdateQualitySuggestionRequestSchema, {
    name: options.name,
    decision: options.decision,
    decisionNote: options.note ?? "",
  });
  return await dataQualityClient.updateQualitySuggestion(request, {
    signal: options.signal,
  });
}

/**
 * Decide up to 200 suggestions in one call. The results are aligned with
 * `items`; a decided suggestion has its message set, a failed one has `error`
 * set and does not stop the rest.
 */
export async function batchUpdateQualitySuggestions(
  items: Array<{
    name: string;
    decision: QualitySuggestionStatus;
    note?: string;
  }>
): Promise<BatchUpdateQualitySuggestionResult[]> {
  const request = create(BatchUpdateQualitySuggestionsRequestSchema, {
    parent: WORKSPACE_PARENT,
    requests: items.map((item) =>
      create(UpdateQualitySuggestionRequestSchema, {
        name: item.name,
        decision: item.decision,
        decisionNote: item.note ?? "",
      })
    ),
  });
  const response =
    await dataQualityClient.batchUpdateQualitySuggestions(request);
  return response.results;
}

/**
 * Create up to 200 rules in one call. Each item may name the suggestion it is
 * created from, which accepts that suggestion server-side. The results are
 * aligned with `items`; a failed item does not stop the rest.
 */
export async function batchCreateQualityRules(
  items: Array<{ rule: QualityRule; suggestion?: string }>
): Promise<BatchCreateQualityRuleResult[]> {
  const request = create(BatchCreateQualityRulesRequestSchema, {
    parent: WORKSPACE_PARENT,
    requests: items.map((item) =>
      create(CreateQualityRuleRequestSchema, {
        parent: WORKSPACE_PARENT,
        rule: item.rule,
        suggestion: item.suggestion ?? "",
      })
    ),
  });
  const response = await dataQualityClient.batchCreateQualityRules(request);
  return response.results;
}

// ---- LLM usage ----

/**
 * The process-wide data-quality LLM usage: today's L1/L2 and column-analysis
 * counters, the concurrency slot usage, and when the daily counters reset.
 * Read-only; requires the data-quality suggest permission.
 */
export async function getQualityLLMUsage(
  options: { parent?: string; signal?: AbortSignal } = {}
): Promise<QualityLLMUsage> {
  const request = create(GetQualityLLMUsageRequestSchema, {
    parent: options.parent ?? WORKSPACE_PARENT,
  });
  return await dataQualityClient.getQualityLLMUsage(request, {
    signal: options.signal,
  });
}

// ---- column profiles and labels ----

/** Stored profiles of one table's columns. */
export async function listColumnProfiles(options: {
  tableGuid: string;
  metaType: MetaType;
  columns?: string[];
  pageSize?: number;
  pageToken?: string;
  signal?: AbortSignal;
}): Promise<ColumnProfile[]> {
  const request = create(ListColumnProfilesRequestSchema, {
    parent: WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 200,
    pageToken: options.pageToken ?? "",
    tableGuid: options.tableGuid,
    metaType: options.metaType,
    columns: options.columns ?? [],
  });
  const response = await dataQualityClient.listColumnProfiles(request, {
    signal: options.signal,
  });
  return response.columnProfiles;
}

/** Stored semantic labels of one table's columns. */
export async function listColumnLabels(options: {
  tableGuid: string;
  metaType: MetaType;
  columns?: string[];
  pageSize?: number;
  pageToken?: string;
  signal?: AbortSignal;
}): Promise<ColumnSemanticLabel[]> {
  const request = create(ListColumnLabelsRequestSchema, {
    parent: WORKSPACE_PARENT,
    pageSize: options.pageSize ?? 200,
    pageToken: options.pageToken ?? "",
    tableGuid: options.tableGuid,
    metaType: options.metaType,
    columns: options.columns ?? [],
  });
  const response = await dataQualityClient.listColumnLabels(request, {
    signal: options.signal,
  });
  return response.columnLabels;
}

/** Accept a label, or clear the column's label. */
export async function updateColumnLabel(options: {
  tableGuid: string;
  metaType: MetaType;
  column: string;
  action: ColumnLabelAction;
  label?: QualitySemanticType;
  signal?: AbortSignal;
}): Promise<ColumnSemanticLabel | undefined> {
  const request = create(UpdateColumnLabelRequestSchema, {
    parent: WORKSPACE_PARENT,
    tableGuid: options.tableGuid,
    metaType: options.metaType,
    column: options.column,
    action: options.action,
    label: options.label ?? 0,
  });
  const response = await dataQualityClient.updateColumnLabel(request, {
    signal: options.signal,
  });
  return response.columnLabel;
}

/** Measure the columns now (the deterministic profile, no model). */
export async function profileColumns(options: {
  tableGuid: string;
  metaType: MetaType;
  columns: string[];
  signal?: AbortSignal;
}): Promise<ColumnProfile[]> {
  const request = create(ProfileColumnsRequestSchema, {
    parent: WORKSPACE_PARENT,
    tableGuid: options.tableGuid,
    metaType: options.metaType,
    columns: options.columns,
  });
  const response = await dataQualityClient.profileColumns(request, {
    signal: options.signal,
  });
  return response.columnProfiles;
}

/**
 * Ask the model for rule drafts and queue them as suggestions. The response
 * carries the queue summary, which explains why a pass may queue nothing.
 */
export async function suggestQualityRule(options: {
  tableGuid: string;
  metaType: MetaType;
  columns?: string[];
  intent?: string;
  language?: string;
  /** Re-propose drafts the queue already decided; pending ones are refreshed. */
  forceRegenerate?: boolean;
  signal?: AbortSignal;
}): Promise<SuggestQualityRuleResponse> {
  const request = create(SuggestQualityRuleRequestSchema, {
    parent: WORKSPACE_PARENT,
    tableGuid: options.tableGuid,
    metaType: options.metaType,
    columns: options.columns ?? [],
    intent: options.intent ?? "",
    language: options.language ?? "",
    forceRegenerate: options.forceRegenerate ?? false,
  });
  return await dataQualityClient.suggestQualityRule(request, {
    signal: options.signal,
  });
}

/**
 * Ask the model for semantic column labels and queue them as suggestions. The
 * response carries the queue summary, including the columns the pass left out.
 */
export async function suggestColumnLabels(options: {
  tableGuid: string;
  metaType: MetaType;
  columns?: string[];
  language?: string;
  /** Re-analyze labeled columns and decided proposals; pending ones are refreshed. */
  forceRegenerate?: boolean;
  signal?: AbortSignal;
}): Promise<SuggestColumnLabelsResponse> {
  const request = create(SuggestColumnLabelsRequestSchema, {
    parent: WORKSPACE_PARENT,
    tableGuid: options.tableGuid,
    metaType: options.metaType,
    columns: options.columns ?? [],
    language: options.language ?? "",
    forceRegenerate: options.forceRegenerate ?? false,
  });
  return await dataQualityClient.suggestColumnLabels(request, {
    signal: options.signal,
  });
}

/**
 * Derive checks and starting thresholds from the stored column profiles. The
 * deterministic counterpart to the label pass: no model is involved, but every
 * requested column must carry a fresh profile. The response carries the queue
 * summary, including the columns no check was derived for.
 */
export async function recommendQualityChecks(options: {
  tableGuid: string;
  metaType: MetaType;
  columns?: string[];
  language?: string;
  /** Re-propose checks already decided; pending ones are refreshed in place. */
  forceRegenerate?: boolean;
  signal?: AbortSignal;
}): Promise<RecommendQualityChecksResponse> {
  const request = create(RecommendQualityChecksRequestSchema, {
    parent: WORKSPACE_PARENT,
    tableGuid: options.tableGuid,
    metaType: options.metaType,
    columns: options.columns ?? [],
    language: options.language ?? "",
    forceRegenerate: options.forceRegenerate ?? false,
  });
  return await dataQualityClient.recommendQualityChecks(request, {
    signal: options.signal,
  });
}

/**
 * Stream an AI explanation of one failed execution. The server sends progress
 * steps, markdown content fragments and a final metadata frame;
 * `forceRegenerate` bypasses a cached explanation.
 */
export function explainQualityExecution(options: {
  name: string;
  language?: string;
  forceRegenerate?: boolean;
  signal?: AbortSignal;
}): AsyncIterable<ExplainQualityExecutionResponse> {
  const request = create(ExplainQualityExecutionRequestSchema, {
    name: options.name,
    language: options.language ?? "",
    forceRegenerate: options.forceRegenerate ?? false,
  });
  return dataQualityClient.explainQualityExecution(request, {
    signal: options.signal,
  });
}

// ---- exports ----
//
// The CSV exports are server-streaming and select every row the directory's
// current filters match, not one page of it. The server writes the CSV itself
// (the first slice carries the UTF-8 BOM and the header row) and the client
// only concatenates the slices into one file. The report export is one unary
// call that returns a finished, self-contained HTML document.

/** The filters a CSV execution export accepts: the list's, minus the paging. */
export interface QualityExecutionExportOptions {
  state?: QualityExecutionState;
  outcome?: QualityStatus;
  trigger?: QualityExecutionTrigger;
  /** Format: workspaces/{workspace}/qualityRules/{quality_rule}. */
  rule?: string;
  /** The exact target GUID. */
  targetGuid?: string;
  /** Format: instances/{instance}. */
  instance?: string;
  /** Format: users/{user}. */
  initiator?: string;
  startTime?: Timestamp;
  endTime?: Timestamp;
  /** Format: workspaces/{workspace}/qualityRuns/{quality_run}. */
  run?: string;
  /** The server's row ceiling; zero means its default (100,000). */
  maxRows?: number;
  signal?: AbortSignal;
}

/** Every execution the filters select, as one CSV file. */
export async function exportQualityExecutions(
  options: QualityExecutionExportOptions = {}
): Promise<CsvDownload> {
  const request = create(ExportQualityExecutionsRequestSchema, {
    parent: WORKSPACE_PARENT,
    state: options.state ?? QualityExecutionState.UNSPECIFIED,
    outcome: options.outcome ?? QualityStatus.UNSPECIFIED,
    trigger: options.trigger ?? QualityExecutionTrigger.UNSPECIFIED,
    rule: options.rule ?? "",
    targetGuid: options.targetGuid ?? "",
    instance: options.instance ?? "",
    initiator: options.initiator ?? "",
    run: options.run ?? "",
    maxRows: options.maxRows ?? 0,
    ...(options.startTime ? { startTime: options.startTime } : {}),
    ...(options.endTime ? { endTime: options.endTime } : {}),
  });
  return await collectCsvStream(
    dataQualityClient.exportQualityExecutions(request, {
      signal: options.signal,
    })
  );
}

/** The filters a CSV issue export accepts: the list's, minus the paging. */
export interface QualityIssueExportOptions {
  status?: QualityIssueStatus;
  severity?: QualitySeverity;
  /** Format: workspaces/{workspace}/qualityRules/{quality_rule}. */
  rule?: string;
  /** The exact target GUID. */
  targetGuid?: string;
  /** Format: users/{user}. */
  owner?: string;
  startTime?: Timestamp;
  endTime?: Timestamp;
  /** The server's row ceiling; zero means its default (100,000). */
  maxRows?: number;
  signal?: AbortSignal;
}

/** Every issue the filters select, as one CSV file. */
export async function exportQualityIssues(
  options: QualityIssueExportOptions = {}
): Promise<CsvDownload> {
  const request = create(ExportQualityIssuesRequestSchema, {
    parent: WORKSPACE_PARENT,
    status: options.status ?? QualityIssueStatus.UNSPECIFIED,
    severity: options.severity ?? QualitySeverity.UNSPECIFIED,
    rule: options.rule ?? "",
    targetGuid: options.targetGuid ?? "",
    owner: options.owner ?? "",
    maxRows: options.maxRows ?? 0,
    ...(options.startTime ? { startTime: options.startTime } : {}),
    ...(options.endTime ? { endTime: options.endTime } : {}),
  });
  return await collectCsvStream(
    dataQualityClient.exportQualityIssues(request, { signal: options.signal })
  );
}

/** The filters a CSV target export accepts: the list's, minus the paging. */
export interface QualityTargetExportOptions {
  /** A GUID path prefix, not a name match. */
  instance?: string;
  database?: string;
  schema?: string;
  table?: string;
  /** A case-insensitive substring over the target's path and GUID. */
  search?: string;
  /** Only targets whose worst latest result is this status. */
  worstStatus?: QualityStatus;
  /** Only failing targets (FAIL or ERROR); never combine with `worstStatus`. */
  failingOnly?: boolean;
  hasOpenIssue?: boolean;
  hasPendingDraft?: boolean;
  orderBy?: QualityTargetOrder;
  /** The server's row ceiling; zero means its default (100,000). */
  maxRows?: number;
  signal?: AbortSignal;
}

/** Every target the filters select, as one CSV file. */
export async function exportQualityTargets(
  options: QualityTargetExportOptions = {}
): Promise<CsvDownload> {
  const request = create(ExportQualityTargetsRequestSchema, {
    parent: WORKSPACE_PARENT,
    instance: options.instance ?? "",
    database: options.database ?? "",
    schema: options.schema ?? "",
    table: options.table ?? "",
    search: options.search ?? "",
    worstStatus: options.worstStatus ?? QualityStatus.UNSPECIFIED,
    failingOnly: options.failingOnly ?? false,
    hasOpenIssue: options.hasOpenIssue ?? false,
    hasPendingDraft: options.hasPendingDraft ?? false,
    orderBy: options.orderBy ?? QualityTargetOrder.UNSPECIFIED,
    maxRows: options.maxRows ?? 0,
  });
  return await collectCsvStream(
    dataQualityClient.exportQualityTargets(request, { signal: options.signal })
  );
}

/**
 * One target's report as a self-contained HTML document. `language` decides
 * the language its text is written in; empty means "en-US".
 */
export async function exportQualityReport(options: {
  targetGuid: string;
  /** UNSPECIFIED lets the server derive it from the target's rules. */
  metaType?: MetaType;
  /** Days of execution history; zero means 30 (capped at the 90-day retention). */
  trendDays?: number;
  language?: string;
  signal?: AbortSignal;
}): Promise<ExportQualityReportResponse> {
  const request = create(ExportQualityReportRequestSchema, {
    parent: WORKSPACE_PARENT,
    targetGuid: options.targetGuid,
    metaType: options.metaType ?? MetaType.UNSPECIFIED,
    trendDays: options.trendDays ?? 0,
    language: options.language ?? "",
  });
  return await dataQualityClient.exportQualityReport(request, {
    signal: options.signal,
  });
}

// ---- quality agents ----

/** One agent's runtime configuration as the create/edit form holds it. */
export interface QualityAgentConfigInput {
  displayName: string;
  description?: string;
  owner: string;
  language?: string;
  databases: string[];
  capabilities: string[];
  /** Profile resource name; the server requires it together with providerModel. */
  providerProfile: string;
  /** The model the profile must currently enable. */
  providerModel: string;
  reportSchedule?: {
    frequency: QualityAgentReportFrequency;
    time?: string;
    timezone?: string;
    dayOfWeek?: number;
  };
  adoption?: {
    mode: QualityAgentAdoptionMode;
    ruleTypes?: number[];
    confidenceThreshold?: number;
    maxPerDay?: number;
    allowCritical?: boolean;
  };
  budget?: {
    tokensPerHour?: bigint;
    wakesPerHour?: number;
    maxConcurrentSessions?: number;
    maxNewSessionsPerHour?: number;
    maxActiveSessions?: number;
    conversationMessagesPerHour?: number;
    /** Writes to checks per rolling day; zero means the server default. */
    repairMaxPerDay?: number;
    /** Immediate runs per check per rolling day; zero means the server default. */
    runMaxPerRulePerDay?: number;
    /** Uncovered targets that may be triaged at once; zero uses the server default. */
    maxTriageSessions?: number;
    /** Uncovered targets that may enter triage per hour; zero uses the server default. */
    maxNewTriageSessionsPerHour?: number;
  };
}

/** Create an agent; it stays DRAFT unless `start` is set. */
export async function createQualityAgent(options: {
  config: QualityAgentConfigInput;
  start?: boolean;
  signal?: AbortSignal;
}): Promise<CreateQualityAgentResponse> {
  const config = options.config;
  const request = create(CreateQualityAgentRequestSchema, {
    parent: WORKSPACE_PARENT,
    displayName: config.displayName,
    description: config.description ?? "",
    owner: config.owner,
    language: config.language ?? "",
    databases: config.databases,
    capabilities: config.capabilities,
    providerProfile: config.providerProfile,
    providerModel: config.providerModel,
    reportSchedule: config.reportSchedule,
    adoption: config.adoption,
    budget: config.budget,
    start: options.start ?? false,
  });
  return await dataQualityClient.createQualityAgent(request, {
    signal: options.signal,
  });
}

/** The agents the caller may see; non-administrators see only their own. */
export async function listQualityAgents(
  signal?: AbortSignal
): Promise<QualityAgent[]> {
  const request = create(ListQualityAgentsRequestSchema, {
    parent: WORKSPACE_PARENT,
  });
  const response = await dataQualityClient.listQualityAgents(request, {
    signal,
  });
  return response.qualityAgents;
}

/** Read one agent with its configuration and scope. */
export async function getQualityAgent(
  name: string,
  signal?: AbortSignal
): Promise<QualityAgent> {
  const request = create(GetQualityAgentRequestSchema, { name });
  return await dataQualityClient.getQualityAgent(request, { signal });
}

/** Read what the agent's lead conversation is doing right now. */
export async function getQualityAgentActivity(
  name: string,
  signal?: AbortSignal
): Promise<QualityAgentActivity> {
  const request = create(GetQualityAgentActivityRequestSchema, { name });
  return await dataQualityClient.getQualityAgentActivity(request, { signal });
}

/**
 * One agent's provider-reported token spend: the lead/subagent split, the last
 * `days` daily buckets cut in the workspace check time zone (default 30, max 90;
 * the last bucket is today and still partial), the live running/parked snapshot
 * with the current hourly budget, and today's most expensive sessions. A provider
 * that reported no usage contributes zero, so the totals are a lower bound rather
 * than a bill. The owner and administrators may read it, like the rest of the
 * agent's surfaces.
 */
export async function getQualityAgentUsage(
  name: string,
  options: { days?: number; signal?: AbortSignal } = {}
): Promise<QualityAgentUsage> {
  const request = create(GetQualityAgentUsageRequestSchema, {
    name,
    days: options.days ?? 0,
  });
  return await dataQualityClient.getQualityAgentUsage(request, {
    signal: options.signal,
  });
}

/** Replace the masked configuration of one agent. */
export async function updateQualityAgent(
  agent: QualityAgent,
  paths: string[],
  signal?: AbortSignal
): Promise<QualityAgent> {
  const request = create(UpdateQualityAgentRequestSchema, {
    qualityAgent: agent,
    updateMask: create(FieldMaskSchema, { paths }),
  });
  return await dataQualityClient.updateQualityAgent(request, { signal });
}

/** Activate a DRAFT or PAUSED agent. */
export async function startQualityAgent(
  name: string,
  signal?: AbortSignal
): Promise<QualityAgent> {
  const request = create(StartQualityAgentRequestSchema, { name });
  return await dataQualityClient.startQualityAgent(request, { signal });
}

/** Pause an ACTIVE agent without disabling its identity. */
export async function pauseQualityAgent(
  name: string,
  signal?: AbortSignal
): Promise<QualityAgent> {
  const request = create(PauseQualityAgentRequestSchema, { name });
  return await dataQualityClient.pauseQualityAgent(request, { signal });
}

/** Owner/admin adoption switch; ACTIVE is administrator-only. */
export async function setQualityAgentAdoption(
  name: string,
  mode: QualityAgentAdoptionMode,
  signal?: AbortSignal
): Promise<QualityAgent> {
  const request = create(SetQualityAgentAdoptionRequestSchema, {
    name,
    adoption: { mode },
  });
  return await dataQualityClient.setQualityAgentAdoption(request, { signal });
}

/**
 * Approve the agent's pending drafts as the caller's decision. The approval is
 * attributed to the caller and the autonomous adoption guardrails do not apply. A
 * target GUID narrows it to one target, empty approves every pending draft; named
 * drafts approve exactly those, and a target GUID additionally restricts them.
 */
export async function adoptQualityAgentPendingSuggestions(
  name: string,
  targetGuid = "",
  drafts: string[] = [],
  signal?: AbortSignal
): Promise<AdoptQualityAgentPendingSuggestionsResponse> {
  const request = create(AdoptQualityAgentPendingSuggestionsRequestSchema, {
    name,
    targetGuid,
    drafts,
  });
  return await dataQualityClient.adoptQualityAgentPendingSuggestions(request, {
    signal,
  });
}

/** Disable an agent permanently; its sessions stop waking. */
export async function disableQualityAgent(
  name: string,
  signal?: AbortSignal
): Promise<QualityAgent> {
  const request = create(DisableQualityAgentRequestSchema, { name });
  return await dataQualityClient.disableQualityAgent(request, { signal });
}

/** One page of an agent's owner-facing questions. */
export async function listQualityAgentAsksPage(
  agentName: string,
  options: {
    status?: QualityAgentAskStatus;
    statuses?: QualityAgentAskStatus[];
    pageSize?: number;
    pageToken?: string;
    signal?: AbortSignal;
  } = {}
): Promise<{ asks: QualityAgentAsk[]; nextPageToken: string }> {
  const request = create(ListQualityAgentAsksRequestSchema, {
    parent: agentName,
    status: options.status ?? QualityAgentAskStatus.UNSPECIFIED,
    statuses: options.statuses ?? [],
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
  });
  const response = await dataQualityClient.listQualityAgentAsks(request, {
    signal: options.signal,
  });
  return {
    asks: response.qualityAgentAsks,
    nextPageToken: response.nextPageToken,
  };
}

/** One agent's owner-facing questions. The open ones are the "needs you" list. */
export async function listQualityAgentAsks(
  agentName: string,
  status?: QualityAgentAskStatus,
  signal?: AbortSignal
): Promise<QualityAgentAsk[]> {
  const page = await listQualityAgentAsksPage(agentName, {
    status,
    pageSize: 100,
    signal,
  });
  return page.asks;
}

/** Read one ask, for a deep link or after an answer. */
export async function getQualityAgentAsk(
  name: string,
  signal?: AbortSignal
): Promise<QualityAgentAsk> {
  const request = create(GetQualityAgentAskRequestSchema, { name });
  return await dataQualityClient.getQualityAgentAsk(request, { signal });
}

/**
 * One agent's work items: the checks it could not settle by itself. Empty states lists every
 * state; the board asks for the open ones and lets the server order them.
 */
export async function listQualityAgentCases(
  agentName: string,
  states: QualityAgentCaseState[] = [],
  signal?: AbortSignal
): Promise<QualityAgentCase[]> {
  const request = create(ListQualityAgentCasesRequestSchema, {
    parent: agentName,
    states,
    pageSize: 50,
  });
  const response = await dataQualityClient.listQualityAgentCases(request, {
    signal,
  });
  return response.qualityAgentCases;
}

/**
 * One page of an agent's check drafts, newest first: what its target subagents
 * proposed, pending and already decided. It is the review queue narrowed to the
 * agent, readable by the owner and administrators without the suggest permission.
 */
export async function listQualityAgentDrafts(
  agentName: string,
  options: {
    status?: QualitySuggestionStatus;
    targetGuid?: string;
    pageToken?: string;
    pageSize?: number;
    signal?: AbortSignal;
  } = {}
): Promise<ListPage<QualitySuggestion>> {
  const request = create(ListQualityAgentDraftsRequestSchema, {
    parent: agentName,
    status: options.status ?? QualitySuggestionStatus.UNSPECIFIED,
    targetGuid: options.targetGuid ?? "",
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
  });
  const response = await dataQualityClient.listQualityAgentDrafts(request, {
    signal: options.signal,
  });
  return {
    items: response.qualitySuggestions,
    nextPageToken: response.nextPageToken,
  };
}

/**
 * The writes one agent made to checks, newest first. A case narrows it to that work item's history.
 * It is the record behind the write budget: what it changed, from which revision to which, and why.
 */
export async function listQualityAgentCaseActions(
  agentName: string,
  options: {
    caseName?: string;
    pageToken?: string;
    pageSize?: number;
    signal?: AbortSignal;
  } = {}
): Promise<{
  actions: QualityAgentCaseAction[];
  nextPageToken: string;
}> {
  const request = create(ListQualityAgentCaseActionsRequestSchema, {
    parent: agentName,
    case: options.caseName ?? "",
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
  });
  const response = await dataQualityClient.listQualityAgentCaseActions(
    request,
    {
      signal: options.signal,
    }
  );
  return {
    actions: response.qualityAgentCaseActions,
    nextPageToken: response.nextPageToken,
  };
}

/** One agent's patrol reports, newest period first. */
export async function listQualityAgentReports(
  agentName: string,
  signal?: AbortSignal
): Promise<QualityAgentReport[]> {
  const request = create(ListQualityAgentReportsRequestSchema, {
    parent: agentName,
    pageSize: 50,
  });
  const response = await dataQualityClient.listQualityAgentReports(request, {
    signal,
  });
  return response.qualityAgentReports;
}

/**
 * Append the owner's message to the agent conversation and wake it. `requestId` is
 * a client idempotency id; a repeated id returns the existing message.
 */
export async function sendQualityAgentMessage(
  name: string,
  messageBody: string,
  options: {
    requestId?: string;
    replyTo?: string;
    intent?: QualityAgentMessageIntent;
    answers?: QualityAgentAnswer[];
    signal?: AbortSignal;
  } = {}
): Promise<QualityAgentSessionMessage> {
  const request = create(SendQualityAgentMessageRequestSchema, {
    name,
    messageBody,
    requestId: options.requestId ?? "",
    replyTo: options.replyTo ?? "",
    intent: options.intent ?? QualityAgentMessageIntent.UNSPECIFIED,
    answers: options.answers ?? [],
  });
  return await dataQualityClient.sendQualityAgentMessage(request, {
    signal: options.signal,
  });
}

/** One page of the agent's front-office conversation. */
export async function listQualityAgentConversationMessages(
  agentName: string,
  options: {
    pageSize?: number;
    pageToken?: string;
    afterSeq?: bigint;
    beforeSeq?: bigint;
    signal?: AbortSignal;
  } = {}
): Promise<ListQualityAgentConversationMessagesResponse> {
  const request = create(ListQualityAgentConversationMessagesRequestSchema, {
    parent: agentName,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
    afterSeq: options.afterSeq ?? 0n,
    beforeSeq: options.beforeSeq ?? 0n,
  });
  return await dataQualityClient.listQualityAgentConversationMessages(request, {
    signal: options.signal,
  });
}

// ---- quality agent sessions ----

/** The filters the session walk accepts. */
export interface QualityAgentSessionListOptions {
  state?: QualityAgentSessionState;
  agent?: string;
  database?: string;
  targetGuid?: string;
  /** UNSPECIFIED keeps both monitor and triage sessions. */
  mode?: QualityAgentSessionMode;
  /** UNSPECIFIED lists the target work threads; SUBAGENT lists the roster. */
  role?: QualityAgentSessionRole;
  /** Keep only one lead's subagents. */
  parentSession?: string;
  /** Keep only the subagent with this model-facing name. */
  subagentName?: string;
  /** Case-insensitive match against the subagent name or target GUID. */
  query?: string;
  pageSize?: number;
  pageToken?: string;
  signal?: AbortSignal;
}

/**
 * One page of the agent's work sessions, newest activity first. `state` defaults
 * to every non-archived session; archived sessions are a tombstone and must be
 * asked for explicitly.
 */
export async function listQualityAgentSessionsPage(
  options: QualityAgentSessionListOptions = {}
): Promise<{ sessions: QualityAgentSession[]; nextPageToken: string }> {
  const request = create(ListQualityAgentSessionsRequestSchema, {
    parent: WORKSPACE_PARENT,
    state: options.state ?? QualityAgentSessionState.UNSPECIFIED,
    database: options.database ?? "",
    targetGuid: options.targetGuid ?? "",
    mode: options.mode ?? QualityAgentSessionMode.UNSPECIFIED,
    role: options.role ?? QualityAgentSessionRole.UNSPECIFIED,
    parentSession: options.parentSession ?? "",
    subagentName: options.subagentName ?? "",
    query: options.query ?? "",
    agent: options.agent ?? "",
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
  });
  const response = await dataQualityClient.listQualityAgentSessions(request, {
    signal: options.signal,
  });
  return {
    sessions: response.qualityAgentSessions,
    nextPageToken: response.nextPageToken,
  };
}

/** Read one target work session's durable state. */
export async function getQualityAgentSession(
  name: string,
  signal?: AbortSignal
): Promise<QualityAgentSession> {
  const request = create(GetQualityAgentSessionRequestSchema, { name });
  return await dataQualityClient.getQualityAgentSession(request, { signal });
}

/** Resume a stuck (blocked) session; administrator recovery from the work-session detail. */
export async function resumeQualityAgentSession(
  name: string,
  expectedRevision: number,
  signal?: AbortSignal
): Promise<QualityAgentSession> {
  const request = create(ResumeQualityAgentSessionRequestSchema, {
    name,
    expectedRevision,
  });
  return await dataQualityClient.resumeQualityAgentSession(request, { signal });
}

/**
 * One page of a session's transcript. With no watermark the NEWEST page is
 * returned in chronological order and `nextPageToken` walks towards older
 * messages; with `afterSeq` only newer messages are returned, ascending; with
 * `beforeSeq` the page strictly older than that seq is returned, still in
 * chronological order. The modes are mutually exclusive.
 */
export async function listQualityAgentSessionMessages(
  sessionName: string,
  options: {
    afterSeq?: bigint;
    beforeSeq?: bigint;
    pageSize?: number;
    pageToken?: string;
    signal?: AbortSignal;
  } = {}
): Promise<{ messages: QualityAgentSessionMessage[]; nextPageToken: string }> {
  const request = create(ListQualityAgentSessionMessagesRequestSchema, {
    parent: sessionName,
    pageSize: options.pageSize ?? 50,
    pageToken: options.pageToken ?? "",
    afterSeq: options.afterSeq ?? 0n,
    beforeSeq: options.beforeSeq ?? 0n,
  });
  const response = await dataQualityClient.listQualityAgentSessionMessages(
    request,
    { signal: options.signal }
  );
  return {
    messages: response.qualityAgentSessionMessages,
    nextPageToken: response.nextPageToken,
  };
}

// ---- quality agent files ----

/**
 * One file the quality agent delivered to a person, as the bytes the browser
 * saves. The RPC is server-streaming: the body may split a multi-byte sequence
 * across chunks, so the chunks are concatenated as bytes and never decoded.
 * The metadata message (name, display name, content type) travels on the
 * assistant message; the blob here is intentionally untyped.
 */
export async function downloadQualityAgentFile(
  name: string,
  signal?: AbortSignal
): Promise<Blob> {
  const request = create(DownloadQualityAgentFileRequestSchema, { name });
  const parts: BlobPart[] = [];
  let bytes = 0;
  for await (const chunk of dataQualityClient.downloadQualityAgentFile(
    request,
    { signal }
  )) {
    if (chunk.data.byteLength === 0) {
      continue;
    }
    // A byte view is typed over `ArrayBufferLike`, which BlobPart excludes, but
    // Blob copies any view at run time.
    parts.push(chunk.data as BlobPart);
    bytes += chunk.data.byteLength;
  }
  if (bytes === 0) {
    throw new Error("The file download returned no data.");
  }
  return new Blob(parts);
}
