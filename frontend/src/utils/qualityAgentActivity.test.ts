import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import {
  type QualityAgentActivity,
  QualityAgentActivitySchema,
  QualityAgentActivityState,
  type QualityAgentSessionActivity,
  QualityAgentSessionActivitySchema,
  QualityAgentState,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  activityKey,
  activityVariant,
  qualityAgentIsReplying,
  qualityAgentStatus,
  qualityAgentStatusIsWorking,
  qualityAgentStatusPulses,
} from "./qualityAgentActivity";

interface ActivityOverrides {
  runnerEnabled?: boolean;
  pending?: boolean;
  blockedCode?: string;
  blockedReason?: string;
  runningSubagents?: number;
  activity?: QualityAgentSessionActivity;
}

function activityFixture(
  overrides: ActivityOverrides = {}
): QualityAgentActivity {
  return create(QualityAgentActivitySchema, {
    runnerEnabled: true,
    ...overrides,
  });
}

function phase(
  state: QualityAgentActivityState,
  detail = "",
  turn = 0
): QualityAgentSessionActivity {
  return create(QualityAgentSessionActivitySchema, { state, detail, turn });
}

function status(
  state: QualityAgentState,
  activity: QualityAgentActivity | undefined
) {
  return qualityAgentStatus({ state, activity });
}

describe("qualityAgentStatus", () => {
  it("keeps the lifecycle badge for a non-active agent", () => {
    const paused = status(QualityAgentState.PAUSED, activityFixture());
    expect(paused.kind).toBe("lifecycle");
    expect(paused.labelKey).toBe("qualityAgents.statePaused");
    expect(paused.variant).toBe("warning");

    expect(status(QualityAgentState.DRAFT, undefined).labelKey).toBe(
      "qualityAgents.stateDraft"
    );
    expect(status(QualityAgentState.DISABLED, undefined).labelKey).toBe(
      "qualityAgents.stateDisabled"
    );
    expect(status(QualityAgentState.UNSPECIFIED, undefined).labelKey).toBe(
      "qualityAgents.stateUnspecified"
    );
  });

  it("does not guess while the activity read has not landed", () => {
    const active = status(QualityAgentState.ACTIVE, undefined);
    expect(active.kind).toBe("lifecycle");
    expect(active.labelKey).toBe("qualityAgents.stateActive");
    // A lifecycle status is neither working nor replying, so the poll may idle.
    expect(qualityAgentStatusIsWorking(active)).toBe(false);
    expect(qualityAgentIsReplying(active)).toBe(false);
  });

  it("falls back to an unknown lifecycle for a value the client does not know", () => {
    const unknown = status(99 as QualityAgentState, undefined);
    expect(unknown.labelKey).toBe("qualityAgents.stateUnspecified");
    expect(unknown.variant).toBe("outline");
  });

  it("names the workspace switch when the runtime is off", () => {
    const off = status(
      QualityAgentState.ACTIVE,
      activityFixture({ runnerEnabled: false })
    );
    expect(off.kind).toBe("runtime-off");
    expect(off.labelKey).toBe("qualityAgent.activityRuntimeOff");
    expect(off.variant).toBe("warning");
  });

  it("reports a parked runtime block", () => {
    const blocked = status(
      QualityAgentState.ACTIVE,
      activityFixture({
        blockedCode: "token-budget",
        blockedReason: "the workspace reached its monthly agent token limit",
      })
    );
    expect(blocked.kind).toBe("blocked");
    expect(blocked.labelKey).toBe("qualityAgent.activityBlocked");
    expect(blocked.variant).toBe("warning");

    const guarded = status(
      QualityAgentState.ACTIVE,
      activityFixture({
        blockedCode: "wake-guard",
        blockedReason: "wake guard limit reached",
      })
    );
    expect(guarded.kind).toBe("blocked");
    expect(guarded.labelKey).toBe("qualityAgent.activityBlocked");
  });

  it("lets a live phase outrank a stale block or a flipped switch", () => {
    // A retryably blocked row keeps its code while the retry runs, and the runtime
    // switch can be flipped mid-wake; neither means the wake stopped.
    const retried = status(
      QualityAgentState.ACTIVE,
      activityFixture({
        blockedCode: "token-budget",
        activity: phase(QualityAgentActivityState.THINKING),
      })
    );
    expect(retried.kind).toBe("activity");
    expect(retried.labelKey).toBe("qualityAgent.activityThinking");

    const switched = status(
      QualityAgentState.ACTIVE,
      activityFixture({
        runnerEnabled: false,
        activity: phase(QualityAgentActivityState.ACTING, "get_table_context"),
      })
    );
    expect(switched.kind).toBe("activity");
    expect(switched.labelKey).toBe("qualityAgent.activityActing");
  });

  it("reports a due but unclaimed lead as starting", () => {
    const pending = status(
      QualityAgentState.ACTIVE,
      activityFixture({
        pending: true,
        activity: phase(QualityAgentActivityState.IDLE),
      })
    );
    expect(pending.kind).toBe("pending");
    expect(pending.labelKey).toBe("qualityAgent.activityStarting");

    // A claimed wake is a phase, not the pre-claim gap; both read "Starting".
    const claimed = status(
      QualityAgentState.ACTIVE,
      activityFixture({ activity: phase(QualityAgentActivityState.STARTING) })
    );
    expect(claimed.kind).toBe("activity");
    expect(claimed.labelKey).toBe("qualityAgent.activityStarting");
  });

  it("carries the phase, its tool detail and its turn", () => {
    const thinking = status(
      QualityAgentState.ACTIVE,
      activityFixture({
        activity: phase(QualityAgentActivityState.THINKING, "", 3),
      })
    );
    expect(thinking.kind).toBe("activity");
    expect(thinking.labelKey).toBe("qualityAgent.activityThinking");
    expect(thinking.variant).toBe("info");
    expect(thinking.turn).toBe(3);

    const acting = status(
      QualityAgentState.ACTIVE,
      activityFixture({
        activity: phase(QualityAgentActivityState.ACTING, "get_table_context"),
      })
    );
    expect(acting.labelKey).toBe("qualityAgent.activityActing");
    expect(acting.detail).toBe("get_table_context");
  });

  it("reads stale and idle", () => {
    const stale = status(
      QualityAgentState.ACTIVE,
      activityFixture({ activity: phase(QualityAgentActivityState.STALE) })
    );
    expect(stale.labelKey).toBe("qualityAgent.activityStale");
    expect(stale.variant).toBe("warning");

    const idle = status(
      QualityAgentState.ACTIVE,
      activityFixture({ activity: phase(QualityAgentActivityState.IDLE) })
    );
    expect(idle.kind).toBe("activity");
    expect(idle.labelKey).toBe("qualityAgent.activityIdle");
    expect(idle.variant).toBe("neutral");
  });

  it("treats a missing activity message as idle", () => {
    const idle = status(QualityAgentState.ACTIVE, activityFixture());
    expect(idle.kind).toBe("activity");
    expect(idle.labelKey).toBe("qualityAgent.activityIdle");
    expect(idle.state).toBe(QualityAgentActivityState.IDLE);
  });

  it("keeps an unspecified phase idle rather than inventing one", () => {
    const unspecified = status(
      QualityAgentState.ACTIVE,
      activityFixture({
        activity: phase(QualityAgentActivityState.UNSPECIFIED),
      })
    );
    expect(unspecified.state).toBe(QualityAgentActivityState.UNSPECIFIED);
    expect(qualityAgentStatusIsWorking(unspecified)).toBe(false);
    expect(qualityAgentStatusPulses(unspecified)).toBe(false);
  });
});

describe("qualityAgent status predicates", () => {
  it("pulses only for a live model call or tool batch", () => {
    const thinking = status(
      QualityAgentState.ACTIVE,
      activityFixture({ activity: phase(QualityAgentActivityState.THINKING) })
    );
    expect(qualityAgentStatusPulses(thinking)).toBe(true);
    const acting = status(
      QualityAgentState.ACTIVE,
      activityFixture({ activity: phase(QualityAgentActivityState.ACTING) })
    );
    expect(qualityAgentStatusPulses(acting)).toBe(true);
    const idle = status(
      QualityAgentState.ACTIVE,
      activityFixture({ activity: phase(QualityAgentActivityState.IDLE) })
    );
    expect(qualityAgentStatusPulses(idle)).toBe(false);
  });

  it("polls fast while a phase runs or a wake is queued, not while blocked", () => {
    expect(
      qualityAgentStatusIsWorking(
        status(QualityAgentState.ACTIVE, activityFixture({ pending: true }))
      )
    ).toBe(true);
    expect(
      qualityAgentStatusIsWorking(
        status(
          QualityAgentState.ACTIVE,
          activityFixture({ blockedCode: "token-budget" })
        )
      )
    ).toBe(false);
    expect(
      qualityAgentStatusIsWorking(
        status(
          QualityAgentState.ACTIVE,
          activityFixture({
            activity: phase(QualityAgentActivityState.REVIEWING),
          })
        )
      )
    ).toBe(true);
    expect(
      qualityAgentStatusIsWorking(
        status(
          QualityAgentState.ACTIVE,
          activityFixture({ activity: phase(QualityAgentActivityState.IDLE) })
        )
      )
    ).toBe(false);
    expect(
      qualityAgentStatusIsWorking(
        status(
          QualityAgentState.ACTIVE,
          activityFixture({ runnerEnabled: false })
        )
      )
    ).toBe(false);
  });

  it("says replying only for a phase that composes an answer", () => {
    const replying = (state: QualityAgentActivityState) =>
      qualityAgentIsReplying(
        status(
          QualityAgentState.ACTIVE,
          activityFixture({ activity: phase(state) })
        )
      );
    expect(replying(QualityAgentActivityState.THINKING)).toBe(true);
    expect(replying(QualityAgentActivityState.ACTING)).toBe(true);
    expect(replying(QualityAgentActivityState.STARTING)).toBe(true);
    expect(replying(QualityAgentActivityState.REVIEWING)).toBe(false);
    expect(replying(QualityAgentActivityState.IDLE)).toBe(false);
    expect(
      qualityAgentIsReplying(
        status(QualityAgentState.ACTIVE, activityFixture({ pending: true }))
      )
    ).toBe(true);
    expect(
      qualityAgentIsReplying(
        status(
          QualityAgentState.ACTIVE,
          activityFixture({ blockedCode: "token-budget" })
        )
      )
    ).toBe(false);
  });
});

describe("activity vocabulary", () => {
  it("maps every phase to its exact label and variant", () => {
    const cases: Array<[QualityAgentActivityState, string, string]> = [
      [QualityAgentActivityState.IDLE, "qualityAgent.activityIdle", "neutral"],
      [
        QualityAgentActivityState.STARTING,
        "qualityAgent.activityStarting",
        "neutral",
      ],
      [
        QualityAgentActivityState.THINKING,
        "qualityAgent.activityThinking",
        "info",
      ],
      [QualityAgentActivityState.ACTING, "qualityAgent.activityActing", "info"],
      [
        QualityAgentActivityState.REVIEWING,
        "qualityAgent.activityReviewing",
        "neutral",
      ],
      [
        QualityAgentActivityState.STALE,
        "qualityAgent.activityStale",
        "warning",
      ],
      [
        QualityAgentActivityState.UNSPECIFIED,
        "qualityAgent.activityIdle",
        "neutral",
      ],
    ];
    for (const [state, key, variant] of cases) {
      expect(activityKey(state)).toBe(key);
      expect(activityVariant(state)).toBe(variant);
    }
  });

  it("falls back for a value the server does not know", () => {
    const unknown = 99 as QualityAgentActivityState;
    expect(activityKey(unknown)).toBe("qualityAgent.activityIdle");
    expect(activityVariant(unknown)).toBe("outline");
  });
});
