import {
  type QualityAgentAsk,
  QualityAgentAskKind,
  QualityAgentAskStatus,
  QualityAgentCaseState,
} from "@/types/proto-es/v1/data_quality_service_pb";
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
