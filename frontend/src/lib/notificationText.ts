import { QualityObservedKind } from "@/types/proto-es/v1/data_quality_service_pb";
import {
  type DataQualityDetail,
  DataQualityNotificationKind,
  type Notification,
  NotificationSeverity,
  NotificationType,
  type OpenLineageDetail,
  OpenLineageFailureKind,
  type QualityAgentActionApprovalDetail,
  type QualityAgentAskDetail,
  type QualityAgentGroupBindingDetail,
  type QualityAgentOwnershipDetail,
  type ReportDetail,
  ReportNotificationKind,
  type SchemaSyncDetail,
  SyncTrigger,
} from "@/types/proto-es/v1/notification_service_pb";
import { QualityAgentActionKind } from "@/types/proto-es/v1/quality_agent_im_service_pb";
import { formatObservedValue as formatDataQualityValue } from "@/utils/dataQuality";
import { formatDateTime } from "@/utils/datetime";
import { guidToRouteParams } from "@/utils/guid";
import {
  qualityAgentActionKindFromName,
  qualityAgentApprovalPath,
  qualityAgentApprovalsPath,
  qualityAgentPath,
  qualityAgentRouteParams,
} from "@/utils/qualityAgent";
import {
  reportCommentHref,
  reportPath,
  reportRouteParams,
} from "@/utils/report";

/**
 * Everything the UI needs to render one message, as i18n keys and parameters
 * rather than text. The server stores no prose — a type plus a structured detail
 * is the whole payload — so the rendering lives here, where it is a pure
 * function the tests can pin without mounting a component and where both locales
 * are one catalog apart.
 */
export interface NotificationText {
  /** Title line, translated with the parameters below. */
  titleKey: string;
  titleParams: Record<string, string | number>;
  /**
   * Body line: what happened, in one sentence. Facts the sentence would only
   * repeat — the failing databases, the ingestion key, the raw error — are
   * rendered from the detail by the page instead of folded in here.
   */
  messageKey: string;
  messageParams: Record<string, string | number>;
  /** Where the message points, when it points anywhere. */
  href?: string;
}

const INSTANCE_PREFIX = "instances/";

/** The route of an instance resource name (`instances/{id}`). */
function instanceHref(instance: string): string | undefined {
  const id = instance.startsWith(INSTANCE_PREFIX)
    ? instance.slice(INSTANCE_PREFIX.length)
    : "";
  return id ? `/instances/${id}` : undefined;
}

/** The database's display name, from `databases/{instance}/{database}`. */
export function databaseLabel(database: string): string {
  const parts = database.split("/");
  return parts.length === 3 ? parts[2] : database;
}

function schemaSyncText(
  detail: SchemaSyncDetail,
  severity: NotificationSeverity
): NotificationText {
  const text: NotificationText = {
    titleKey: "notifications.unknownTitle",
    titleParams: { instance: detail.instanceTitle || detail.instance },
    messageKey: "notifications.schemaSyncSummary",
    messageParams: {
      succeeded: detail.succeededCount,
      failed: detail.failedCount,
      unfinished: detail.unfinishedCount,
    },
    href: instanceHref(detail.instance),
  };

  if (severity === NotificationSeverity.INFO) {
    text.titleKey = "notifications.schemaSyncSucceededTitle";
  } else if (detail.trigger === SyncTrigger.BACKGROUND) {
    // Nobody asked for this one: it is the periodic scan reporting a target that
    // stays broken, which reads differently from a failure the user just caused.
    text.titleKey = "notifications.schemaSyncBackgroundFailedTitle";
  } else {
    text.titleKey = "notifications.schemaSyncFailedTitle";
  }
  return text;
}

function openLineageText(detail: OpenLineageDetail): NotificationText {
  const text: NotificationText = {
    titleKey: "notifications.openlineageUnknownTitle",
    titleParams: {},
    messageKey: "notifications.openlineageUnknownMessage",
    messageParams: {},
    href: "/openlineage/events",
  };

  switch (detail.kind) {
    case OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_INVALID_EVENT:
      text.titleKey = "notifications.openlineageInvalidEventTitle";
      text.messageKey = "notifications.openlineageInvalidEventMessage";
      break;
    case OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_LIMIT_EXCEEDED:
      text.titleKey = "notifications.openlineageLimitExceededTitle";
      text.messageKey = "notifications.openlineageLimitExceededMessage";
      break;
    case OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_SCOPE_MISMATCH:
      text.titleKey = "notifications.openlineageScopeMismatchTitle";
      text.messageKey = "notifications.openlineageScopeMismatchMessage";
      text.messageParams = { namespace: detail.namespace };
      break;
    case OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_PERSIST_FAILED:
    case OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_PROCESS_FAILED:
      text.titleKey = "notifications.openlineageFailedTitle";
      text.messageKey = "notifications.openlineageFailedMessage";
      text.messageParams = { namespace: detail.namespace };
      break;
    case OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_NAMESPACE_UNMAPPED:
      text.titleKey = "notifications.openlineageNamespaceUnmappedTitle";
      text.messageKey = "notifications.openlineageNamespaceUnmappedMessage";
      text.messageParams = { dataset: detail.dataset };
      // A dataset the registry could not place is fixed in the namespace mapping
      // settings, not on the events page.
      text.href = "/settings/openlineage";
      break;
    default:
      // A kind this build does not know: the title and message stay generic, and
      // the message still points at the events page.
      break;
  }
  return text;
}

const DATA_QUALITY_PATH = "/data-quality";

/** The app path of a quality issue or execution, from its full resource name. */
function qualityResourceHref(
  resource: "issues" | "executions",
  name: string
): string | undefined {
  return name ? `${DATA_QUALITY_PATH}/${resource}/${name}` : undefined;
}

/**
 * The target workspace path of a registry GUID: the same repeated-param encoding
 * every other target link uses (`guidToRouteParams`), so a target link reads the
 * same wherever it is built.
 */
function qualityTargetHref(guid: string): string | undefined {
  const params = guidToRouteParams(guid);
  if (params.length < 3) {
    return undefined;
  }
  return `${DATA_QUALITY_PATH}/targets/${params.map(encodeURIComponent).join("/")}`;
}

/** The unit a data quality detail recorded, mapped to the observed-value kind. */
function observedKindFromUnit(unit: string): QualityObservedKind {
  switch (unit) {
    case "%":
      return QualityObservedKind.RATIO;
    case "rows":
      return QualityObservedKind.COUNT;
    case "s":
      return QualityObservedKind.SECONDS;
    case "timestamp":
      return QualityObservedKind.TIMESTAMP;
    default:
      return QualityObservedKind.NUMBER;
  }
}

/** The observed value as a sentence fragment: "4%", "1,204", "12 s". */
function observedLabel(detail: DataQualityDetail): string {
  const kind = observedKindFromUnit(detail.observedUnit);
  const value = formatDataQualityValue(detail.observedValue, kind);
  return kind === QualityObservedKind.NUMBER && detail.observedUnit
    ? `${value} ${detail.observedUnit}`
    : value;
}

function dataQualityText(detail: DataQualityDetail): NotificationText {
  const rule = detail.ruleTitle || detail.rule.split("/").pop() || "";
  const target = detail.targetPath || detail.targetGuid;
  const issue = qualityResourceHref("issues", detail.issue);
  const execution = qualityResourceHref("executions", detail.execution);
  const executionsPage = `${DATA_QUALITY_PATH}/executions`;
  switch (detail.kind) {
    case DataQualityNotificationKind.ISSUE_OPENED:
      return {
        titleKey: "notifications.dataQualityIssueOpenedTitle",
        titleParams: { rule },
        messageKey: "notifications.dataQualityIssueOpenedMessage",
        messageParams: { observed: observedLabel(detail), target },
        href: issue ?? execution,
      };
    case DataQualityNotificationKind.ISSUE_RECOVERED:
      return {
        titleKey: "notifications.dataQualityIssueRecoveredTitle",
        titleParams: { rule },
        messageKey: "notifications.dataQualityIssueRecoveredMessage",
        messageParams: { target },
        href: issue ?? execution,
      };
    case DataQualityNotificationKind.EXECUTION_FAILED:
      return {
        titleKey: "notifications.dataQualityExecutionFailedTitle",
        titleParams: { rule },
        messageKey: "notifications.dataQualityExecutionFailedMessage",
        messageParams: { code: detail.errorCode || "-" },
        href: execution ?? executionsPage,
      };
    case DataQualityNotificationKind.STORM_SUMMARY: {
      // A run belongs to one target now, so the summary names that target. Old
      // rows may predate the target fields and fall back to the instance.
      const stormTarget =
        detail.targetPath || detail.targetGuid || detail.instance || "-";
      return {
        titleKey: "notifications.dataQualityStormSummaryTitle",
        titleParams: {},
        messageKey: "notifications.dataQualityStormSummaryMessage",
        messageParams: {
          failed: detail.failedRuleCount,
          total: detail.totalRuleCount,
          target: stormTarget,
        },
        // A storm summary merges one target's batch, so it links to no single
        // execution: the executions list is where the individual rows live.
        href: execution ?? executionsPage,
      };
    }
    case DataQualityNotificationKind.TARGET_SCHEMA_CHANGED:
      // One event for a whole target, so the message names the target and links
      // to its workspace; there is no single rule or execution to point at.
      return {
        titleKey: "notifications.dataQualityTargetSchemaChangedTitle",
        titleParams: { target },
        messageKey: "notifications.dataQualityTargetSchemaChangedMessage",
        messageParams: { target },
        href: qualityTargetHref(detail.targetGuid),
      };
    default:
      return {
        titleKey: "notifications.dataQualityUnknownTitle",
        titleParams: {},
        messageKey: "notifications.dataQualityUnknownMessage",
        messageParams: {},
      };
  }
}

/** One ask: the lead's question, linked to the conversation where it waits. */
function qualityAgentAskText(detail: QualityAgentAskDetail): NotificationText {
  const question = detail.question.trim();
  const agentID = qualityAgentRouteParams(detail.agent)?.agentId ?? "";
  const options = detail.options
    .map((option) => option.trim())
    .filter((option) => option !== "");
  return {
    titleKey:
      question === ""
        ? "notifications.qualityAgentTitle"
        : "notifications.qualityAgentTitleWithQuestion",
    titleParams: {
      title: detail.title || "Quality agent",
      question,
    },
    messageKey:
      options.length > 0
        ? "notifications.qualityAgentMessageWithOptions"
        : "notifications.qualityAgentMessage",
    messageParams:
      options.length > 0
        ? { agent: agentID, options: options.join(" / ") }
        : { agent: agentID },
    href: detail.agent === "" ? undefined : qualityAgentPath(detail.agent),
  };
}

/** An ownership handover: who now owns the agent and where to open it. */
function qualityAgentOwnershipText(
  detail: QualityAgentOwnershipDetail
): NotificationText {
  const agentID = qualityAgentRouteParams(detail.agent)?.agentId ?? "";
  return {
    titleKey: "notifications.qualityAgentOwnershipTitle",
    titleParams: { agent: detail.agentName || agentID || "Quality agent" },
    messageKey: "notifications.qualityAgentOwnershipMessage",
    messageParams: {
      previous: detail.previousOwnerName || "-",
      owner: detail.newOwnerName || "-",
    },
    href: detail.agent === "" ? undefined : qualityAgentPath(detail.agent),
  };
}

/**
 * One group-chat binding notice: the state names what happened to the chat and
 * the reason names why. The body links to the agent's Channels tab, where the
 * owner approves, resumes or reviews the binding.
 */
function qualityAgentGroupBindingText(
  detail: QualityAgentGroupBindingDetail
): NotificationText {
  const params = qualityAgentRouteParams(detail.agent);
  const agentID = params?.agentId ?? "";
  const groupBindingID = detail.groupBinding.split("/").pop() ?? "";
  const chat = detail.chatTitle.trim() || groupBindingID || "-";
  const agentLabel = detail.agentName.trim() || agentID || "Quality agent";
  const state = detail.state.trim();
  const reason = detail.reason.trim();

  let titleKey = "notifications.qualityAgentGroupBindingUnknownTitle";
  switch (state) {
    case "pending":
      titleKey = "notifications.qualityAgentGroupBindingPendingTitle";
      break;
    case "active":
      titleKey = "notifications.qualityAgentGroupBindingActiveTitle";
      break;
    case "suspended":
      titleKey = "notifications.qualityAgentGroupBindingSuspendedTitle";
      break;
    case "revoked":
      titleKey = "notifications.qualityAgentGroupBindingRevokedTitle";
      break;
    default:
      break;
  }

  let messageKey = "notifications.qualityAgentGroupBindingUnknownMessage";
  switch (reason) {
    case "awaiting_approval":
      messageKey =
        "notifications.qualityAgentGroupBindingAwaitingApprovalMessage";
      break;
    case "approved":
      messageKey = "notifications.qualityAgentGroupBindingApprovedMessage";
      break;
    case "external":
      messageKey = "notifications.qualityAgentGroupBindingExternalMessage";
      break;
    case "removed":
      messageKey = "notifications.qualityAgentGroupBindingRemovedMessage";
      break;
    case "dissolved":
      messageKey = "notifications.qualityAgentGroupBindingDissolvedMessage";
      break;
    case "expired":
      messageKey = "notifications.qualityAgentGroupBindingExpiredMessage";
      break;
    case "suspended":
      messageKey = "notifications.qualityAgentGroupBindingSuspendedMessage";
      break;
    default:
      // A reason this build does not know still reads correctly from the state.
      switch (state) {
        case "pending":
          messageKey = "notifications.qualityAgentGroupBindingPendingMessage";
          break;
        case "active":
          messageKey = "notifications.qualityAgentGroupBindingApprovedMessage";
          break;
        case "suspended":
          messageKey = "notifications.qualityAgentGroupBindingSuspendedMessage";
          break;
        case "revoked":
          messageKey = "notifications.qualityAgentGroupBindingRevokedMessage";
          break;
        default:
          break;
      }
  }

  return {
    titleKey,
    titleParams: {},
    messageKey,
    messageParams: { agent: agentLabel, chat },
    href:
      params === undefined
        ? undefined
        : `/data-quality/agents/${params.workspace}/${params.agentId}/channels`,
  };
}

/**
 * One action approval: the action and frozen plan summary in the title, and who
 * requested it, in which group, and when it expires in the body. The link opens
 * the approval detail, falling back to the approvals tab when only the agent is
 * addressable.
 */
function qualityAgentActionApprovalText(
  detail: QualityAgentActionApprovalDetail,
  locale: string
): NotificationText {
  let titleKey = "notifications.qualityAgentActionApprovalUnknownTitle";
  switch (qualityAgentActionKindFromName(detail.action)) {
    case QualityAgentActionKind.RUN_CHECK:
      titleKey = "notifications.qualityAgentActionApprovalRunTitle";
      break;
    case QualityAgentActionKind.REPAIR_CHECK:
      titleKey = "notifications.qualityAgentActionApprovalRepairTitle";
      break;
    case QualityAgentActionKind.CONTROL_CHECK:
      titleKey = "notifications.qualityAgentActionApprovalControlTitle";
      break;
    case QualityAgentActionKind.ADOPT_PENDING_DRAFTS:
      titleKey = "notifications.qualityAgentActionApprovalAdoptTitle";
      break;
    default:
      break;
  }
  const summary = detail.summary.trim() || "-";
  const requester = detail.requesterName.trim() || "-";
  const group = detail.conversationTitle.trim() || "-";
  const expires = detail.expiresAt
    ? formatDateTime(detail.expiresAt, locale)
    : "-";
  return {
    titleKey,
    titleParams: { summary },
    messageKey: "notifications.qualityAgentActionApprovalMessage",
    messageParams: { requester, group, expires },
    href:
      qualityAgentApprovalPath(detail.agent, detail.approval) ??
      qualityAgentApprovalsPath(detail.agent),
  };
}

/** The report's own page, or the comment's anchor on it. */
function reportHref(detail: ReportDetail): string | undefined {
  if (detail.comment !== "") {
    return reportCommentHref(detail.report, detail.comment);
  }
  const params = reportRouteParams(detail.report);
  return params === undefined
    ? undefined
    : reportPath(params.workspace, params.reportId);
}

/** One report activity: a share, a comment, a reply or a resolution. */
function reportText(detail: ReportDetail): NotificationText {
  const title = detail.reportTitle || detail.report;
  const actor = detail.actorDisplayName || "-";
  const href = reportHref(detail);
  switch (detail.kind) {
    case ReportNotificationKind.SHARED:
      return {
        titleKey: "notifications.reportSharedTitle",
        titleParams: { title },
        messageKey: "notifications.reportSharedMessage",
        messageParams: { actor },
        href,
      };
    case ReportNotificationKind.COMMENTED:
      return {
        titleKey: "notifications.reportCommentedTitle",
        titleParams: { title },
        messageKey: "notifications.reportCommentedMessage",
        messageParams: { actor, quote: detail.quotedText },
        href,
      };
    case ReportNotificationKind.REPLIED:
      return {
        titleKey: "notifications.reportRepliedTitle",
        titleParams: { title },
        messageKey: "notifications.reportRepliedMessage",
        messageParams: { actor },
        href,
      };
    case ReportNotificationKind.RESOLVED:
      return {
        titleKey: detail.resolved
          ? "notifications.reportResolvedTitle"
          : "notifications.reportReopenedTitle",
        titleParams: { title },
        messageKey: detail.resolved
          ? "notifications.reportResolvedMessage"
          : "notifications.reportReopenedMessage",
        messageParams: { actor },
        href,
      };
    default:
      return {
        titleKey: "notifications.reportUnknownTitle",
        titleParams: { title },
        messageKey: "notifications.reportUnknownMessage",
        messageParams: {},
        href,
      };
  }
}

/**
 * Describes one notification in the reader's language. A type or a detail this
 * build does not know degrades to a generic line instead of an empty row, so a
 * client older than its server still renders its inbox.
 */
export function describeNotification(
  notification: Notification,
  locale = "en-US"
): NotificationText {
  switch (notification.type) {
    case NotificationType.SCHEMA_SYNC:
      if (notification.detail.case === "schemaSync") {
        return schemaSyncText(notification.detail.value, notification.severity);
      }
      break;
    case NotificationType.OPENLINEAGE:
      if (notification.detail.case === "openlineage") {
        return openLineageText(notification.detail.value);
      }
      break;
    case NotificationType.DATA_QUALITY:
      if (notification.detail.case === "dataQuality") {
        return dataQualityText(notification.detail.value);
      }
      break;
    case NotificationType.DATA_QUALITY_AGENT:
      if (notification.detail.case === "qualityAgentAsk") {
        return qualityAgentAskText(notification.detail.value);
      }
      break;
    case NotificationType.QUALITY_AGENT_OWNERSHIP:
      if (notification.detail.case === "qualityAgentOwnership") {
        return qualityAgentOwnershipText(notification.detail.value);
      }
      break;
    case NotificationType.QUALITY_AGENT_GROUP_BINDING:
      if (notification.detail.case === "qualityAgentGroupBinding") {
        return qualityAgentGroupBindingText(notification.detail.value);
      }
      break;
    case NotificationType.QUALITY_AGENT_ACTION_APPROVAL:
      if (notification.detail.case === "qualityAgentActionApproval") {
        return qualityAgentActionApprovalText(
          notification.detail.value,
          locale
        );
      }
      break;
    case NotificationType.REPORT:
      if (notification.detail.case === "report") {
        return reportText(notification.detail.value);
      }
      break;
    default:
      // An unknown type, or a known one whose detail the server did not send.
      break;
  }
  return {
    titleKey: "notifications.unknownTitle",
    titleParams: {},
    messageKey: "notifications.unknownMessage",
    messageParams: {},
  };
}
