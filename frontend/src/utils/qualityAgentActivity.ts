import {
  QualityAgentActivityState,
  type QualityAgentSessionActivity,
  QualityAgentState,
} from "@/types/proto-es/v1/data_quality_service_pb";
import type { QualityBadgeVariant } from "./dataQuality";

/**
 * The agent home's one status, composed from the facts the activity read returns.
 *
 * The order is fixed so the pill, the secondary line and the conversation indicator
 * cannot disagree: lifecycle, then the workspace runtime switch, then the lead's
 * runtime block, then pending, then the phase. Lifecycle labels live under
 * `qualityAgents.*` because the settings and list pages own them; the runtime ones
 * live under `qualityAgent.activity*`.
 */
export type QualityAgentStatusKind =
  | "lifecycle"
  | "runtime-off"
  | "blocked"
  | "pending"
  | "activity";

export interface QualityAgentStatus {
  kind: QualityAgentStatusKind;
  /** Badge variant of the pill. */
  variant: QualityBadgeVariant;
  /** The i18n key of the pill label. */
  labelKey: string;
  /** The resolved phase; UNSPECIFIED when the status is not a phase. */
  state: QualityAgentActivityState;
  /** The lead's phase, when the status is an activity or pending. */
  activity?: QualityAgentSessionActivity;
  /** Raw tool names of an ACTING phase; empty otherwise. */
  detail: string;
  /** The model turn of a THINKING phase; 0 when unknown. */
  turn: number;
}

export interface QualityAgentStatusSource {
  state: QualityAgentState | undefined;
  /** Absent while the read is pending, failed, or served by an older backend. */
  activity:
    | {
        activity?: QualityAgentSessionActivity;
        runnerEnabled: boolean;
        pending: boolean;
        blockedCode: string;
        blockedReason: string;
      }
    | undefined;
}

/** Compose the agent's status from its lifecycle and its activity read. */
export function qualityAgentStatus(
  source: QualityAgentStatusSource
): QualityAgentStatus {
  if (source.state !== QualityAgentState.ACTIVE) {
    return lifecycleStatus(source.state);
  }
  const activity = source.activity;
  if (activity === undefined) {
    // No reading yet: claiming "idle" or "thinking" would be a guess, so keep the
    // lifecycle badge the page showed before this feature.
    return lifecycleStatus(source.state);
  }
  const session = activity.activity;
  const state = session?.state ?? QualityAgentActivityState.IDLE;
  const live =
    state !== QualityAgentActivityState.IDLE &&
    state !== QualityAgentActivityState.UNSPECIFIED;
  // A live wake is the most concrete fact: it outranks a stale block code (a
  // retryably blocked row keeps its code while the retry runs) and a switch flipped
  // off mid-wake. The API already suppresses the block in those windows; this is the
  // second guard, so a stale payload cannot contradict the phase.
  if (live) {
    return {
      ...baseStatus("activity", activityVariant(state), activityKey(state)),
      state,
      activity: session,
      detail: session?.detail ?? "",
      turn: session?.turn ?? 0,
    };
  }
  if (!activity.runnerEnabled) {
    return baseStatus(
      "runtime-off",
      "warning",
      "qualityAgent.activityRuntimeOff"
    );
  }
  if (activity.pending) {
    return {
      ...baseStatus("pending", "neutral", "qualityAgent.activityStarting"),
      state,
      activity: session,
    };
  }
  if (activity.blockedCode !== "") {
    return baseStatus("blocked", "warning", "qualityAgent.activityBlocked");
  }
  return {
    ...baseStatus("activity", activityVariant(state), activityKey(state)),
    state,
    activity: session,
  };
}

/** Whether the pill should pulse: a model call or a tool batch is live. */
export function qualityAgentStatusPulses(status: QualityAgentStatus): boolean {
  return (
    status.state === QualityAgentActivityState.THINKING ||
    status.state === QualityAgentActivityState.ACTING
  );
}

/**
 * Whether the lead is doing work the reader is waiting on; the poll runs faster while
 * it is. A blocked lead is waiting for a window or a person, not working, so it uses
 * the idle cadence.
 */
export function qualityAgentStatusIsWorking(
  status: QualityAgentStatus
): boolean {
  if (status.kind === "pending") {
    return true;
  }
  if (status.kind !== "activity") {
    return false;
  }
  switch (status.state) {
    case QualityAgentActivityState.STARTING:
    case QualityAgentActivityState.THINKING:
    case QualityAgentActivityState.ACTING:
    case QualityAgentActivityState.REVIEWING:
    case QualityAgentActivityState.STALE:
      return true;
    case QualityAgentActivityState.IDLE:
    case QualityAgentActivityState.UNSPECIFIED:
      return false;
    default:
      return false;
  }
}

/** Whether the conversation should say the agent is composing an answer. */
export function qualityAgentIsReplying(status: QualityAgentStatus): boolean {
  if (status.kind === "pending") {
    return true;
  }
  if (status.kind !== "activity") {
    return false;
  }
  return (
    status.state === QualityAgentActivityState.STARTING ||
    status.state === QualityAgentActivityState.THINKING ||
    status.state === QualityAgentActivityState.ACTING
  );
}

/** The label key of one phase. */
export function activityKey(state: QualityAgentActivityState): string {
  switch (state) {
    case QualityAgentActivityState.THINKING:
      return "qualityAgent.activityThinking";
    case QualityAgentActivityState.ACTING:
      return "qualityAgent.activityActing";
    case QualityAgentActivityState.REVIEWING:
      return "qualityAgent.activityReviewing";
    case QualityAgentActivityState.STARTING:
      return "qualityAgent.activityStarting";
    case QualityAgentActivityState.STALE:
      return "qualityAgent.activityStale";
    case QualityAgentActivityState.IDLE:
    case QualityAgentActivityState.UNSPECIFIED:
      return "qualityAgent.activityIdle";
    default:
      return "qualityAgent.activityIdle";
  }
}

/** The badge variant of one phase. */
export function activityVariant(
  state: QualityAgentActivityState
): QualityBadgeVariant {
  switch (state) {
    case QualityAgentActivityState.THINKING:
    case QualityAgentActivityState.ACTING:
      return "info";
    case QualityAgentActivityState.STALE:
      return "warning";
    case QualityAgentActivityState.STARTING:
    case QualityAgentActivityState.REVIEWING:
    case QualityAgentActivityState.IDLE:
    case QualityAgentActivityState.UNSPECIFIED:
      return "neutral";
    default:
      return "outline";
  }
}

function baseStatus(
  kind: QualityAgentStatusKind,
  variant: QualityBadgeVariant,
  labelKey: string
): QualityAgentStatus {
  return {
    kind,
    variant,
    labelKey,
    state: QualityAgentActivityState.UNSPECIFIED,
    detail: "",
    turn: 0,
  };
}

function lifecycleStatus(
  state: QualityAgentState | undefined
): QualityAgentStatus {
  switch (state) {
    case QualityAgentState.ACTIVE:
      return baseStatus("lifecycle", "success", "qualityAgents.stateActive");
    case QualityAgentState.PAUSED:
      return baseStatus("lifecycle", "warning", "qualityAgents.statePaused");
    case QualityAgentState.DISABLED:
      return baseStatus("lifecycle", "neutral", "qualityAgents.stateDisabled");
    case QualityAgentState.DRAFT:
      return baseStatus("lifecycle", "outline", "qualityAgents.stateDraft");
    case QualityAgentState.UNSPECIFIED:
    case undefined:
      return baseStatus(
        "lifecycle",
        "outline",
        "qualityAgents.stateUnspecified"
      );
    default:
      return baseStatus(
        "lifecycle",
        "outline",
        "qualityAgents.stateUnspecified"
      );
  }
}
