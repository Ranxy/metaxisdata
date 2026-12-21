import {
  QualityAgentConversationBindingStatus,
  QualityAgentConversationStoragePolicy,
  QualityAgentConversationWakePolicy,
} from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  type QualityAgent,
  type QualityAgentAsk,
  QualityAgentAskKind,
  QualityAgentAskStatus,
  QualityAgentCaseState,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  QualityAgentActionApprovalStatus,
  QualityAgentActionKind,
  QualityAgentConversationKind,
  QualityAgentRoomSenderKind,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import type { QualityBadgeVariant } from "./dataQuality";

/**
 * Resource-name and route helpers for quality agents. A single-resource RPC needs
 * the real workspace segment, so a page opened from an agent name carries both the
 * workspace and the resource id in its route instead of rebuilding `workspaces/-`.
 */
export interface QualityAgentRouteParams {
  [key: string]: string;
  workspace: string;
  agentId: string;
}

/** Splits `workspaces/{workspace}/qualityAgents/{id}` into route params. */
export function qualityAgentRouteParams(
  name: string
): QualityAgentRouteParams | undefined {
  const parts = name.split("/");
  if (
    parts.length < 4 ||
    parts[0] !== "workspaces" ||
    parts[2] !== "qualityAgents"
  ) {
    return undefined;
  }
  if (parts[1] === "" || parts[3] === "") {
    return undefined;
  }
  return { workspace: parts[1], agentId: parts[3] };
}

/** Builds the agent home route for a full resource name. */
export function qualityAgentRoute(name: string) {
  const params = qualityAgentRouteParams(name);
  return params === undefined
    ? { name: "QualityAgents" }
    : { name: "QualityAgent", params };
}

/** Builds the full resource name from route params. */
export function qualityAgentName(workspace: string, agentId: string): string {
  return `workspaces/${workspace}/qualityAgents/${agentId}`;
}

/** Builds the product URL of an agent from its full resource name. */
export function qualityAgentPath(name: string): string {
  const params = qualityAgentRouteParams(name);
  return params === undefined
    ? "/data-quality/agents"
    : `/data-quality/agents/${params.workspace}/${params.agentId}`;
}

/** Builds the agent's work-session list route from the agent resource name. */
export function qualityAgentSessionsRoute(name: string) {
  const params = qualityAgentRouteParams(name);
  return params === undefined
    ? { name: "QualityAgents" }
    : { name: "QualityAgentSessions", params };
}

/**
 * Builds the agent's draft-list route. A target GUID narrows the list to one
 * subagent's drafts (the approval ask uses it to open the drafts it is about); a
 * status uses the page's own encoding, where `0` is every status and an absent
 * value opens on pending.
 */
export function qualityAgentDraftsRoute(
  name: string,
  targetGuid = "",
  status = ""
) {
  const params = qualityAgentRouteParams(name);
  if (params === undefined) {
    return { name: "QualityAgents" };
  }
  const query: Record<string, string> = {};
  if (targetGuid !== "") {
    query.target = targetGuid;
  }
  if (status !== "") {
    query.status = status;
  }
  return { name: "QualityAgentDrafts", params, query };
}

/** Builds the agent's token-usage route from the agent resource name. */
export function qualityAgentUsageRoute(name: string) {
  const params = qualityAgentRouteParams(name);
  return params === undefined
    ? { name: "QualityAgents" }
    : { name: "QualityAgentUsage", params };
}

/** Builds the agent's external-channel route from the agent resource name. */
export function qualityAgentChannelsRoute(name: string) {
  const params = qualityAgentRouteParams(name);
  return params === undefined
    ? { name: "QualityAgents" }
    : { name: "QualityAgentChannels", params };
}

/** Builds the agent's room-list route from the agent resource name. */
export function qualityAgentConversationsRoute(name: string) {
  const params = qualityAgentRouteParams(name);
  return params === undefined
    ? { name: "QualityAgents" }
    : { name: "QualityAgentConversations", params };
}

/** Builds the agent's action-approval list route from the agent resource name. */
export function qualityAgentApprovalsRoute(name: string) {
  const params = qualityAgentRouteParams(name);
  return params === undefined
    ? { name: "QualityAgents" }
    : { name: "QualityAgentApprovals", params };
}

/** Builds the full action-approval resource name from route params. */
export function qualityAgentApprovalName(
  workspace: string,
  agentId: string,
  approvalId: string
): string {
  return `${qualityAgentName(workspace, agentId)}/actionApprovals/${approvalId}`;
}

/** The resource id inside `workspaces/{workspace}/qualityAgents/{agent}/actionApprovals/{id}`. */
export function qualityAgentApprovalId(name: string): string {
  const parts = name.split("/");
  if (
    parts.length < 6 ||
    parts[0] !== "workspaces" ||
    parts[2] !== "qualityAgents" ||
    parts[4] !== "actionApprovals" ||
    parts[1] === "" ||
    parts[3] === "" ||
    parts[5] === ""
  ) {
    return "";
  }
  return parts[5];
}

/** Builds one action-approval detail route from the agent and approval names. */
export function qualityAgentApprovalRoute(
  agentName: string,
  approvalName: string
) {
  const params = qualityAgentRouteParams(agentName);
  const approvalId = qualityAgentApprovalId(approvalName);
  if (params === undefined || approvalId === "") {
    return { name: "QualityAgents" };
  }
  return {
    name: "QualityAgentApproval",
    params: { ...params, approvalId },
  };
}

/** The product URL of the agent's action-approval list. */
export function qualityAgentApprovalsPath(
  agentName: string
): string | undefined {
  const params = qualityAgentRouteParams(agentName);
  return params === undefined
    ? undefined
    : `/data-quality/agents/${params.workspace}/${params.agentId}/approvals`;
}

/** The product URL of one action approval, or undefined for a malformed name. */
export function qualityAgentApprovalPath(
  agentName: string,
  approvalName: string
): string | undefined {
  const params = qualityAgentRouteParams(agentName);
  const approvalId = qualityAgentApprovalId(approvalName);
  if (params === undefined || approvalId === "") {
    return undefined;
  }
  return `/data-quality/agents/${params.workspace}/${params.agentId}/approvals/${approvalId}`;
}

/** The resource id inside `workspaces/{workspace}/qualityAgents/{agent}/conversations/{id}`. */
export function qualityAgentConversationId(name: string): string {
  const parts = name.split("/");
  if (
    parts.length < 6 ||
    parts[0] !== "workspaces" ||
    parts[2] !== "qualityAgents" ||
    parts[4] !== "conversations" ||
    parts[1] === "" ||
    parts[3] === "" ||
    parts[5] === ""
  ) {
    return "";
  }
  return parts[5];
}

/** Builds the full room resource name from route params. */
export function qualityAgentConversationName(
  workspace: string,
  agentId: string,
  conversationId: string
): string {
  return `workspaces/${workspace}/qualityAgents/${agentId}/conversations/${conversationId}`;
}

/** Builds one room detail route from the agent and room names. */
export function qualityAgentConversationRoute(
  agentName: string,
  conversationName: string
) {
  const params = qualityAgentRouteParams(agentName);
  const conversationId = qualityAgentConversationId(conversationName);
  if (params === undefined || conversationId === "") {
    return { name: "QualityAgents" };
  }
  return {
    name: "QualityAgentConversation",
    params: { ...params, conversationId },
  };
}

/** Builds the agent's developer debug route from the agent resource name. */
export function qualityAgentDebugRoute(name: string) {
  const params = qualityAgentRouteParams(name);
  return params === undefined
    ? { name: "QualityAgents" }
    : { name: "QualityAgentDebug", params };
}

/** The resource id inside `workspaces/{workspace}/qualityAgentSessions/{id}`. */
export function qualityAgentSessionId(name: string): string {
  const parts = name.split("/");
  if (
    parts.length < 4 ||
    parts[0] !== "workspaces" ||
    parts[2] !== "qualityAgentSessions" ||
    parts[1] === "" ||
    parts[3] === ""
  ) {
    return "";
  }
  return parts[3];
}

/** Builds the full session resource name from the route's workspace and id. */
export function qualityAgentSessionName(
  workspace: string,
  sessionId: string
): string {
  return `workspaces/${workspace}/qualityAgentSessions/${sessionId}`;
}

/** Builds one work-session detail route from the agent and session names. */
export function qualityAgentSessionRoute(
  agentName: string,
  sessionName: string
) {
  const params = qualityAgentRouteParams(agentName);
  const sessionId = qualityAgentSessionId(sessionName);
  if (params === undefined || sessionId === "") {
    return { name: "QualityAgents" };
  }
  return {
    name: "QualityAgentSession",
    params: { ...params, sessionId },
  };
}

/** The label key for what one ask is: a question, an anomaly or an approval. */
export function qualityAgentAskKindKey(kind: QualityAgentAskKind): string {
  switch (kind) {
    case QualityAgentAskKind.QUESTION:
      return "qualityAgent.askKindQuestion";
    case QualityAgentAskKind.ANOMALY:
      return "qualityAgent.askKindAnomaly";
    case QualityAgentAskKind.APPROVAL:
      return "qualityAgent.askKindApproval";
    default:
      return "qualityAgent.askKindUnspecified";
  }
}

/** The label key for an ask's lifecycle. */
export function qualityAgentAskStatusKey(
  status: QualityAgentAskStatus
): string {
  switch (status) {
    case QualityAgentAskStatus.OPEN:
      return "qualityAgent.askStatusOpen";
    case QualityAgentAskStatus.ANSWERED:
      return "qualityAgent.askStatusAnswered";
    case QualityAgentAskStatus.RESOLVED:
      return "qualityAgent.askStatusResolved";
    case QualityAgentAskStatus.DISMISSED:
      return "qualityAgent.askStatusDismissed";
    case QualityAgentAskStatus.CANCELLED:
      return "qualityAgent.askStatusCancelled";
    default:
      return "qualityAgent.askStatusUnspecified";
  }
}

/** Whether the ask is the pending-draft approval that can reuse the adoption path. */
export function qualityAgentAskIsApproval(ask: QualityAgentAsk): boolean {
  return (
    ask.kind === QualityAgentAskKind.APPROVAL &&
    ask.status === QualityAgentAskStatus.OPEN
  );
}

// ---- action approvals ----

/** The label key for a frozen plan's action kind. */
export function qualityAgentActionKindKey(
  kind: QualityAgentActionKind
): string {
  switch (kind) {
    case QualityAgentActionKind.RUN_CHECK:
      return "qualityAgent.actionKind.runCheck";
    case QualityAgentActionKind.REPAIR_CHECK:
      return "qualityAgent.actionKind.repairCheck";
    case QualityAgentActionKind.CONTROL_CHECK:
      return "qualityAgent.actionKind.controlCheck";
    case QualityAgentActionKind.ADOPT_PENDING_DRAFTS:
      return "qualityAgent.actionKind.adoptPendingDrafts";
    default:
      return "qualityAgent.actionKind.unspecified";
  }
}

/** The action kind a notification detail names; an unknown slug stays UNSPECIFIED. */
export function qualityAgentActionKindFromName(
  name: string
): QualityAgentActionKind {
  switch (name.trim()) {
    case "run_check":
      return QualityAgentActionKind.RUN_CHECK;
    case "repair_check":
      return QualityAgentActionKind.REPAIR_CHECK;
    case "control_check":
      return QualityAgentActionKind.CONTROL_CHECK;
    case "adopt_pending_drafts":
      return QualityAgentActionKind.ADOPT_PENDING_DRAFTS;
    default:
      return QualityAgentActionKind.UNSPECIFIED;
  }
}

/** The label key for an action approval's lifecycle status. */
export function qualityAgentActionApprovalStatusKey(
  status: QualityAgentActionApprovalStatus
): string {
  switch (status) {
    case QualityAgentActionApprovalStatus.PENDING:
      return "qualityAgent.actionApprovalStatus.pending";
    case QualityAgentActionApprovalStatus.APPROVED:
      return "qualityAgent.actionApprovalStatus.approved";
    case QualityAgentActionApprovalStatus.EXECUTING:
      return "qualityAgent.actionApprovalStatus.executing";
    case QualityAgentActionApprovalStatus.EXECUTED:
      return "qualityAgent.actionApprovalStatus.executed";
    case QualityAgentActionApprovalStatus.FAILED:
      return "qualityAgent.actionApprovalStatus.failed";
    case QualityAgentActionApprovalStatus.STALE:
      return "qualityAgent.actionApprovalStatus.stale";
    case QualityAgentActionApprovalStatus.DENIED:
      return "qualityAgent.actionApprovalStatus.denied";
    case QualityAgentActionApprovalStatus.EXPIRED:
      return "qualityAgent.actionApprovalStatus.expired";
    case QualityAgentActionApprovalStatus.CANCELLED:
      return "qualityAgent.actionApprovalStatus.cancelled";
    default:
      return "qualityAgent.actionApprovalStatus.unspecified";
  }
}

/** The badge variant for an action approval's lifecycle status. */
export function qualityAgentActionApprovalStatusVariant(
  status: QualityAgentActionApprovalStatus
): QualityBadgeVariant {
  switch (status) {
    case QualityAgentActionApprovalStatus.PENDING:
      return "warning";
    case QualityAgentActionApprovalStatus.APPROVED:
    case QualityAgentActionApprovalStatus.EXECUTING:
      return "info";
    case QualityAgentActionApprovalStatus.EXECUTED:
      return "success";
    case QualityAgentActionApprovalStatus.FAILED:
      return "destructive";
    case QualityAgentActionApprovalStatus.STALE:
      return "danger";
    case QualityAgentActionApprovalStatus.DENIED:
      return "neutral";
    case QualityAgentActionApprovalStatus.EXPIRED:
    case QualityAgentActionApprovalStatus.CANCELLED:
      return "outline";
    default:
      return "secondary";
  }
}

/** Whether the server says the caller may decide this agent's action approvals. */
export function qualityAgentCanApproveActionApprovals(
  agent: Pick<QualityAgent, "viewerPermissions"> | undefined
): boolean {
  return agent?.viewerPermissions?.canApproveActionApprovals ?? false;
}

// ---- conversations and group bindings ----

/** The label key for a conversation's kind: the owner direct message or one bound group. */
export function qualityAgentConversationKindKey(
  kind: QualityAgentConversationKind
): string {
  switch (kind) {
    case QualityAgentConversationKind.OWNER_DM:
      return "qualityAgent.conversationKindOwnerDm";
    case QualityAgentConversationKind.GROUP:
      return "qualityAgent.conversationKindGroup";
    default:
      return "qualityAgent.conversationKindUnspecified";
  }
}

/** The label key for the author kind of one room message. */
export function qualityAgentRoomSenderKindKey(
  kind: QualityAgentRoomSenderKind
): string {
  switch (kind) {
    case QualityAgentRoomSenderKind.USER:
      return "qualityAgent.senderKindUser";
    case QualityAgentRoomSenderKind.AGENT:
      return "qualityAgent.senderKindAgent";
    case QualityAgentRoomSenderKind.SYSTEM:
      return "qualityAgent.senderKindSystem";
    case QualityAgentRoomSenderKind.GUEST:
      return "qualityAgent.senderKindGuest";
    case QualityAgentRoomSenderKind.EXTERNAL:
      return "qualityAgent.senderKindExternal";
    default:
      return "qualityAgent.senderKindUnspecified";
  }
}

/** The label key for a group binding's lifecycle state. */
export function qualityAgentGroupBindingStatusKey(
  status: QualityAgentConversationBindingStatus
): string {
  switch (status) {
    case QualityAgentConversationBindingStatus.PENDING:
      return "qualityAgent.bindingStatusPending";
    case QualityAgentConversationBindingStatus.ACTIVE:
      return "qualityAgent.bindingStatusActive";
    case QualityAgentConversationBindingStatus.SUSPENDED:
      return "qualityAgent.bindingStatusSuspended";
    case QualityAgentConversationBindingStatus.REVOKED:
      return "qualityAgent.bindingStatusRevoked";
    default:
      return "qualityAgent.bindingStatusUnspecified";
  }
}

/** The badge variant for a group binding's lifecycle state. */
export function qualityAgentGroupBindingStatusVariant(
  status: QualityAgentConversationBindingStatus
): QualityBadgeVariant {
  switch (status) {
    case QualityAgentConversationBindingStatus.PENDING:
      return "warning";
    case QualityAgentConversationBindingStatus.ACTIVE:
      return "success";
    case QualityAgentConversationBindingStatus.SUSPENDED:
      return "warning";
    case QualityAgentConversationBindingStatus.REVOKED:
      return "neutral";
    default:
      return "outline";
  }
}

/** The label key for which group messages wake the agent. */
export function qualityAgentWakePolicyKey(
  policy: QualityAgentConversationWakePolicy
): string {
  switch (policy) {
    case QualityAgentConversationWakePolicy.ALL:
      return "qualityAgent.wakePolicyAll";
    case QualityAgentConversationWakePolicy.OWNER_ALL:
      return "qualityAgent.wakePolicyOwnerAll";
    case QualityAgentConversationWakePolicy.MENTION_ONLY:
      return "qualityAgent.wakePolicyMentionOnly";
    default:
      return "qualityAgent.wakePolicyUnspecified";
  }
}

/** The label key for how much of a group's message history is stored. */
export function qualityAgentStoragePolicyKey(
  policy: QualityAgentConversationStoragePolicy
): string {
  switch (policy) {
    case QualityAgentConversationStoragePolicy.FULL_ROOM:
      return "qualityAgent.storagePolicyFullRoom";
    case QualityAgentConversationStoragePolicy.RELEVANT_ONLY:
      return "qualityAgent.storagePolicyRelevantOnly";
    default:
      return "qualityAgent.storagePolicyUnspecified";
  }
}

/**
 * The target an approval ask covers. Exactly one target is required: approving an ask
 * that names several targets would create checks the owner did not see, so an ambiguous
 * ask yields "" and the caller refuses the action.
 */
export function qualityAgentAskTargetGuid(ask: QualityAgentAsk): string {
  if (ask.targets.length !== 1) {
    return "";
  }
  return ask.targets[0]?.metaGuid ?? "";
}

/**
 * qualityAgentCaseStateKey names one work-item state. The work-item board and the
 * work-item story both render it, so the mapping lives here rather than in one page.
 */
export function qualityAgentCaseStateKey(state: QualityAgentCaseState): string {
  switch (state) {
    case QualityAgentCaseState.OPEN:
      return "qualityAgent.caseState.open";
    case QualityAgentCaseState.DIAGNOSED:
      return "qualityAgent.caseState.diagnosed";
    case QualityAgentCaseState.ACTED:
      return "qualityAgent.caseState.acted";
    case QualityAgentCaseState.AWAITING_VERIFICATION:
      return "qualityAgent.caseState.awaitingVerification";
    case QualityAgentCaseState.RESOLVED:
      return "qualityAgent.caseState.resolved";
    case QualityAgentCaseState.FROZEN:
      return "qualityAgent.caseState.frozen";
    case QualityAgentCaseState.ESCALATED:
      return "qualityAgent.caseState.escalated";
    default:
      return "qualityAgent.caseState.unspecified";
  }
}

/** qualityAgentCaseStateVariant is the pill colour of one work-item state. */
export function qualityAgentCaseStateVariant(
  state: QualityAgentCaseState
): QualityBadgeVariant {
  switch (state) {
    case QualityAgentCaseState.ESCALATED:
    case QualityAgentCaseState.FROZEN:
      return "warning";
    case QualityAgentCaseState.RESOLVED:
      return "success";
    default:
      return "neutral";
  }
}
