import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import enUS from "@/locales/en-US.json";
import zhCN from "@/locales/zh-CN.json";
import {
  QualityAgentConversationBindingStatus,
  QualityAgentConversationStoragePolicy,
  QualityAgentConversationWakePolicy,
} from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  type QualityAgentAsk,
  QualityAgentAskKind,
  QualityAgentAskSchema,
  QualityAgentAskStatus,
  QualityAgentCaseState,
  QualityAgentViewerPermissionsSchema,
  QualityTargetSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  QualityAgentActionApprovalStatus,
  QualityAgentActionKind,
  QualityAgentConversationKind,
  QualityAgentRoomSenderKind,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import {
  qualityAgentActionApprovalStatusKey,
  qualityAgentActionApprovalStatusVariant,
  qualityAgentActionKindFromName,
  qualityAgentActionKindKey,
  qualityAgentApprovalId,
  qualityAgentApprovalName,
  qualityAgentApprovalPath,
  qualityAgentApprovalRoute,
  qualityAgentApprovalsPath,
  qualityAgentApprovalsRoute,
  qualityAgentAskIsApproval,
  qualityAgentAskKindKey,
  qualityAgentAskStatusKey,
  qualityAgentAskTargetGuid,
  qualityAgentCanApproveActionApprovals,
  qualityAgentCaseStateKey,
  qualityAgentCaseStateVariant,
  qualityAgentConversationId,
  qualityAgentConversationKindKey,
  qualityAgentConversationName,
  qualityAgentConversationRoute,
  qualityAgentConversationsRoute,
  qualityAgentDebugRoute,
  qualityAgentDraftsRoute,
  qualityAgentGroupBindingStatusKey,
  qualityAgentGroupBindingStatusVariant,
  qualityAgentName,
  qualityAgentPath,
  qualityAgentRoomSenderKindKey,
  qualityAgentRoute,
  qualityAgentRouteParams,
  qualityAgentSessionId,
  qualityAgentSessionName,
  qualityAgentSessionRoute,
  qualityAgentSessionsRoute,
  qualityAgentStoragePolicyKey,
  qualityAgentUsageRoute,
  qualityAgentWakePolicyKey,
} from "./qualityAgent";

describe("quality agent route helpers", () => {
  const name = "workspaces/ws-1/qualityAgents/agent-1";

  it("splits a full resource name into the real workspace and id", () => {
    expect(qualityAgentRouteParams(name)).toEqual({
      workspace: "ws-1",
      agentId: "agent-1",
    });
    expect(qualityAgentRoute(name)).toEqual({
      name: "QualityAgent",
      params: { workspace: "ws-1", agentId: "agent-1" },
    });
  });

  it("builds the resource name and product path", () => {
    expect(qualityAgentName("ws-1", "agent-1")).toBe(name);
    expect(qualityAgentPath(name)).toBe("/data-quality/agents/ws-1/agent-1");
  });

  it("falls back to the agent list for a malformed name", () => {
    expect(qualityAgentRouteParams("qualityAgents/agent-1")).toBeUndefined();
    expect(qualityAgentRoute("qualityAgents/agent-1")).toEqual({
      name: "QualityAgents",
    });
    expect(qualityAgentPath("qualityAgents/agent-1")).toBe(
      "/data-quality/agents"
    );
  });

  it("builds the work-session routes and resource names", () => {
    expect(qualityAgentSessionsRoute(name)).toEqual({
      name: "QualityAgentSessions",
      params: { workspace: "ws-1", agentId: "agent-1" },
    });
    expect(
      qualityAgentSessionId("workspaces/ws-1/qualityAgentSessions/session-1")
    ).toBe("session-1");
    expect(qualityAgentSessionName("ws-1", "session-1")).toBe(
      "workspaces/ws-1/qualityAgentSessions/session-1"
    );
    expect(
      qualityAgentSessionRoute(
        name,
        "workspaces/ws-1/qualityAgentSessions/session-1"
      )
    ).toEqual({
      name: "QualityAgentSession",
      params: {
        workspace: "ws-1",
        agentId: "agent-1",
        sessionId: "session-1",
      },
    });
    expect(qualityAgentSessionId("workspaces/ws-1/qualityAgentSessions")).toBe(
      ""
    );
    expect(qualityAgentSessionRoute(name, "bad")).toEqual({
      name: "QualityAgents",
    });
    expect(qualityAgentSessionsRoute("bad")).toEqual({ name: "QualityAgents" });
  });

  it("builds the draft-list route with its target and status scopes", () => {
    expect(qualityAgentDraftsRoute(name)).toEqual({
      name: "QualityAgentDrafts",
      params: { workspace: "ws-1", agentId: "agent-1" },
      query: {},
    });
    expect(qualityAgentDraftsRoute(name, "inst;db;;orders")).toEqual({
      name: "QualityAgentDrafts",
      params: { workspace: "ws-1", agentId: "agent-1" },
      query: { target: "inst;db;;orders" },
    });
    expect(qualityAgentDraftsRoute(name, "", "0")).toEqual({
      name: "QualityAgentDrafts",
      params: { workspace: "ws-1", agentId: "agent-1" },
      query: { status: "0" },
    });
    expect(qualityAgentDraftsRoute("bad")).toEqual({ name: "QualityAgents" });
  });

  it("builds the token-usage route and falls back for a malformed name", () => {
    expect(qualityAgentUsageRoute(name)).toEqual({
      name: "QualityAgentUsage",
      params: { workspace: "ws-1", agentId: "agent-1" },
    });
    expect(qualityAgentUsageRoute("bad")).toEqual({ name: "QualityAgents" });
  });

  it("builds the developer debug route and falls back for a malformed name", () => {
    expect(qualityAgentDebugRoute(name)).toEqual({
      name: "QualityAgentDebug",
      params: { workspace: "ws-1", agentId: "agent-1" },
    });
    expect(qualityAgentDebugRoute("bad")).toEqual({ name: "QualityAgents" });
  });

  it("builds the conversation routes and room resource names", () => {
    expect(qualityAgentConversationsRoute(name)).toEqual({
      name: "QualityAgentConversations",
      params: { workspace: "ws-1", agentId: "agent-1" },
    });
    expect(
      qualityAgentConversationId(
        "workspaces/ws-1/qualityAgents/agent-1/conversations/conv-1"
      )
    ).toBe("conv-1");
    expect(qualityAgentConversationName("ws-1", "agent-1", "conv-1")).toBe(
      "workspaces/ws-1/qualityAgents/agent-1/conversations/conv-1"
    );
    expect(
      qualityAgentConversationRoute(
        name,
        "workspaces/ws-1/qualityAgents/agent-1/conversations/conv-1"
      )
    ).toEqual({
      name: "QualityAgentConversation",
      params: {
        workspace: "ws-1",
        agentId: "agent-1",
        conversationId: "conv-1",
      },
    });
    expect(
      qualityAgentConversationId(
        "workspaces/ws-1/qualityAgents/agent-1/conversations"
      )
    ).toBe("");
    expect(qualityAgentConversationRoute(name, "bad")).toEqual({
      name: "QualityAgents",
    });
    expect(qualityAgentConversationsRoute("bad")).toEqual({
      name: "QualityAgents",
    });
  });

  it("builds the action-approval routes, resource names and product paths", () => {
    const approval =
      "workspaces/ws-1/qualityAgents/agent-1/actionApprovals/ap-1";
    expect(qualityAgentApprovalsRoute(name)).toEqual({
      name: "QualityAgentApprovals",
      params: { workspace: "ws-1", agentId: "agent-1" },
    });
    expect(qualityAgentApprovalsRoute("bad")).toEqual({
      name: "QualityAgents",
    });
    expect(qualityAgentApprovalName("ws-1", "agent-1", "ap-1")).toBe(approval);
    expect(qualityAgentApprovalId(approval)).toBe("ap-1");
    expect(qualityAgentApprovalRoute(name, approval)).toEqual({
      name: "QualityAgentApproval",
      params: {
        workspace: "ws-1",
        agentId: "agent-1",
        approvalId: "ap-1",
      },
    });
    expect(qualityAgentApprovalRoute(name, "bad")).toEqual({
      name: "QualityAgents",
    });
    expect(qualityAgentApprovalRoute("bad", approval)).toEqual({
      name: "QualityAgents",
    });
    expect(qualityAgentApprovalsPath(name)).toBe(
      "/data-quality/agents/ws-1/agent-1/approvals"
    );
    expect(qualityAgentApprovalPath(name, approval)).toBe(
      "/data-quality/agents/ws-1/agent-1/approvals/ap-1"
    );
    expect(qualityAgentApprovalsPath("bad")).toBeUndefined();
    expect(qualityAgentApprovalPath("bad", approval)).toBeUndefined();
    expect(qualityAgentApprovalPath(name, "bad")).toBeUndefined();
  });

  it("rejects malformed action-approval resource names", () => {
    expect(
      qualityAgentApprovalId(
        "workspaces/ws-1/qualityAgents/agent-1/actionApprovals"
      )
    ).toBe("");
    expect(
      qualityAgentApprovalId(
        "workspaces/ws-1/qualityAgents/agent-1/actionApprovals/"
      )
    ).toBe("");
    expect(
      qualityAgentApprovalId(
        "workspaces//qualityAgents/agent-1/actionApprovals/ap-1"
      )
    ).toBe("");
    expect(
      qualityAgentApprovalId(
        "workspaces/ws-1/qualityAgents//actionApprovals/ap-1"
      )
    ).toBe("");
    expect(
      qualityAgentApprovalId(
        "workspaces/ws-1/qualityAgents/agent-1/approvals/ap-1"
      )
    ).toBe("");
    expect(
      qualityAgentApprovalId(
        "projects/ws-1/qualityAgents/agent-1/actionApprovals/ap-1"
      )
    ).toBe("");
  });

  it("rejects names with the wrong prefix or an empty segment", () => {
    expect(
      qualityAgentRouteParams("projects/ws/qualityAgents/agent-1")
    ).toBeUndefined();
    expect(
      qualityAgentRouteParams("workspaces//qualityAgents/agent-1")
    ).toBeUndefined();
    expect(
      qualityAgentRouteParams("workspaces/ws/qualityAgents/")
    ).toBeUndefined();
    expect(
      qualityAgentRouteParams("workspaces/ws/qualityAgents")
    ).toBeUndefined();
  });
});

describe("quality agent ask helpers", () => {
  function ask(
    kind: QualityAgentAskKind,
    status: QualityAgentAskStatus
  ): QualityAgentAsk {
    return {
      kind,
      status,
    } as QualityAgentAsk;
  }

  it("maps every kind and status to a catalog key", () => {
    expect(qualityAgentAskKindKey(QualityAgentAskKind.QUESTION)).toBe(
      "qualityAgent.askKindQuestion"
    );
    expect(qualityAgentAskKindKey(QualityAgentAskKind.ANOMALY)).toBe(
      "qualityAgent.askKindAnomaly"
    );
    expect(qualityAgentAskKindKey(QualityAgentAskKind.APPROVAL)).toBe(
      "qualityAgent.askKindApproval"
    );
    expect(qualityAgentAskStatusKey(QualityAgentAskStatus.OPEN)).toBe(
      "qualityAgent.askStatusOpen"
    );
    expect(qualityAgentAskStatusKey(QualityAgentAskStatus.DISMISSED)).toBe(
      "qualityAgent.askStatusDismissed"
    );
    expect(qualityAgentAskStatusKey(QualityAgentAskStatus.CANCELLED)).toBe(
      "qualityAgent.askStatusCancelled"
    );
    expect(qualityAgentAskKindKey(QualityAgentAskKind.UNSPECIFIED)).toBe(
      "qualityAgent.askKindUnspecified"
    );
    expect(qualityAgentAskStatusKey(QualityAgentAskStatus.ANSWERED)).toBe(
      "qualityAgent.askStatusAnswered"
    );
    expect(qualityAgentAskStatusKey(QualityAgentAskStatus.RESOLVED)).toBe(
      "qualityAgent.askStatusResolved"
    );
    expect(qualityAgentAskStatusKey(QualityAgentAskStatus.UNSPECIFIED)).toBe(
      "qualityAgent.askStatusUnspecified"
    );
  });

  it("only an open approval ask reuses the adoption path", () => {
    expect(
      qualityAgentAskIsApproval(
        ask(QualityAgentAskKind.APPROVAL, QualityAgentAskStatus.OPEN)
      )
    ).toBe(true);
    expect(
      qualityAgentAskIsApproval(
        ask(QualityAgentAskKind.APPROVAL, QualityAgentAskStatus.ANSWERED)
      )
    ).toBe(false);
    expect(
      qualityAgentAskIsApproval(
        ask(QualityAgentAskKind.ANOMALY, QualityAgentAskStatus.OPEN)
      )
    ).toBe(false);
  });
});

describe("quality agent ask target", () => {
  it("returns the one target an approval ask covers", () => {
    const ask = create(QualityAgentAskSchema, {
      targets: [create(QualityTargetSchema, { metaGuid: "inst;db;;orders" })],
    });
    expect(qualityAgentAskTargetGuid(ask)).toBe("inst;db;;orders");
  });

  it("refuses an ask with no target or several targets", () => {
    expect(qualityAgentAskTargetGuid(create(QualityAgentAskSchema, {}))).toBe(
      ""
    );
    const many = create(QualityAgentAskSchema, {
      targets: [
        create(QualityTargetSchema, { metaGuid: "a" }),
        create(QualityTargetSchema, { metaGuid: "b" }),
      ],
    });
    expect(qualityAgentAskTargetGuid(many)).toBe("");
  });
});

describe("quality agent action approval vocabulary", () => {
  it("maps every action kind and status to a catalog key", () => {
    expect(qualityAgentActionKindKey(QualityAgentActionKind.RUN_CHECK)).toBe(
      "qualityAgent.actionKind.runCheck"
    );
    expect(qualityAgentActionKindKey(QualityAgentActionKind.REPAIR_CHECK)).toBe(
      "qualityAgent.actionKind.repairCheck"
    );
    expect(
      qualityAgentActionKindKey(QualityAgentActionKind.CONTROL_CHECK)
    ).toBe("qualityAgent.actionKind.controlCheck");
    expect(
      qualityAgentActionKindKey(QualityAgentActionKind.ADOPT_PENDING_DRAFTS)
    ).toBe("qualityAgent.actionKind.adoptPendingDrafts");
    expect(qualityAgentActionKindKey(QualityAgentActionKind.UNSPECIFIED)).toBe(
      "qualityAgent.actionKind.unspecified"
    );
    expect(
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.PENDING
      )
    ).toBe("qualityAgent.actionApprovalStatus.pending");
    expect(
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.APPROVED
      )
    ).toBe("qualityAgent.actionApprovalStatus.approved");
    expect(
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.EXECUTING
      )
    ).toBe("qualityAgent.actionApprovalStatus.executing");
    expect(
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.EXECUTED
      )
    ).toBe("qualityAgent.actionApprovalStatus.executed");
    expect(
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.FAILED
      )
    ).toBe("qualityAgent.actionApprovalStatus.failed");
    expect(
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.STALE
      )
    ).toBe("qualityAgent.actionApprovalStatus.stale");
    expect(
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.DENIED
      )
    ).toBe("qualityAgent.actionApprovalStatus.denied");
    expect(
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.EXPIRED
      )
    ).toBe("qualityAgent.actionApprovalStatus.expired");
    expect(
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.CANCELLED
      )
    ).toBe("qualityAgent.actionApprovalStatus.cancelled");
    expect(
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.UNSPECIFIED
      )
    ).toBe("qualityAgent.actionApprovalStatus.unspecified");
  });

  it("translates the notification detail's action slug back to its enum", () => {
    expect(qualityAgentActionKindFromName("run_check")).toBe(
      QualityAgentActionKind.RUN_CHECK
    );
    expect(qualityAgentActionKindFromName("repair_check")).toBe(
      QualityAgentActionKind.REPAIR_CHECK
    );
    expect(qualityAgentActionKindFromName("control_check")).toBe(
      QualityAgentActionKind.CONTROL_CHECK
    );
    expect(qualityAgentActionKindFromName(" adopt_pending_drafts ")).toBe(
      QualityAgentActionKind.ADOPT_PENDING_DRAFTS
    );
    expect(qualityAgentActionKindFromName("future_action")).toBe(
      QualityAgentActionKind.UNSPECIFIED
    );
    expect(qualityAgentActionKindFromName("")).toBe(
      QualityAgentActionKind.UNSPECIFIED
    );
  });

  it("gives each approval status its reading pill colour", () => {
    expect(
      qualityAgentActionApprovalStatusVariant(
        QualityAgentActionApprovalStatus.PENDING
      )
    ).toBe("warning");
    expect(
      qualityAgentActionApprovalStatusVariant(
        QualityAgentActionApprovalStatus.APPROVED
      )
    ).toBe("info");
    expect(
      qualityAgentActionApprovalStatusVariant(
        QualityAgentActionApprovalStatus.EXECUTING
      )
    ).toBe("info");
    expect(
      qualityAgentActionApprovalStatusVariant(
        QualityAgentActionApprovalStatus.EXECUTED
      )
    ).toBe("success");
    expect(
      qualityAgentActionApprovalStatusVariant(
        QualityAgentActionApprovalStatus.FAILED
      )
    ).toBe("destructive");
    expect(
      qualityAgentActionApprovalStatusVariant(
        QualityAgentActionApprovalStatus.STALE
      )
    ).toBe("danger");
    expect(
      qualityAgentActionApprovalStatusVariant(
        QualityAgentActionApprovalStatus.DENIED
      )
    ).toBe("neutral");
    expect(
      qualityAgentActionApprovalStatusVariant(
        QualityAgentActionApprovalStatus.EXPIRED
      )
    ).toBe("outline");
    expect(
      qualityAgentActionApprovalStatusVariant(
        QualityAgentActionApprovalStatus.CANCELLED
      )
    ).toBe("outline");
    expect(
      qualityAgentActionApprovalStatusVariant(
        QualityAgentActionApprovalStatus.UNSPECIFIED
      )
    ).toBe("secondary");
  });

  it("trusts the server's canApproveActionApprovals permission", () => {
    const allowed = {
      viewerPermissions: create(QualityAgentViewerPermissionsSchema, {
        canApproveActionApprovals: true,
      }),
    };
    const denied = {
      viewerPermissions: create(QualityAgentViewerPermissionsSchema, {
        canApproveActionApprovals: false,
      }),
    };
    expect(qualityAgentCanApproveActionApprovals(allowed)).toBe(true);
    expect(qualityAgentCanApproveActionApprovals(denied)).toBe(false);
    expect(qualityAgentCanApproveActionApprovals(undefined)).toBe(false);
  });
});

describe("quality agent work-item state helpers", () => {
  it("names every lifecycle state", () => {
    expect(qualityAgentCaseStateKey(QualityAgentCaseState.OPEN)).toBe(
      "qualityAgent.caseState.open"
    );
    expect(qualityAgentCaseStateKey(QualityAgentCaseState.DIAGNOSED)).toBe(
      "qualityAgent.caseState.diagnosed"
    );
    expect(qualityAgentCaseStateKey(QualityAgentCaseState.ACTED)).toBe(
      "qualityAgent.caseState.acted"
    );
    expect(
      qualityAgentCaseStateKey(QualityAgentCaseState.AWAITING_VERIFICATION)
    ).toBe("qualityAgent.caseState.awaitingVerification");
    expect(qualityAgentCaseStateKey(QualityAgentCaseState.RESOLVED)).toBe(
      "qualityAgent.caseState.resolved"
    );
    expect(qualityAgentCaseStateKey(QualityAgentCaseState.FROZEN)).toBe(
      "qualityAgent.caseState.frozen"
    );
    expect(qualityAgentCaseStateKey(QualityAgentCaseState.ESCALATED)).toBe(
      "qualityAgent.caseState.escalated"
    );
    expect(qualityAgentCaseStateKey(QualityAgentCaseState.UNSPECIFIED)).toBe(
      "qualityAgent.caseState.unspecified"
    );
  });

  it("warns on an escalated or frozen item and closes a settled one", () => {
    expect(qualityAgentCaseStateVariant(QualityAgentCaseState.ESCALATED)).toBe(
      "warning"
    );
    expect(qualityAgentCaseStateVariant(QualityAgentCaseState.FROZEN)).toBe(
      "warning"
    );
    expect(qualityAgentCaseStateVariant(QualityAgentCaseState.RESOLVED)).toBe(
      "success"
    );
    expect(qualityAgentCaseStateVariant(QualityAgentCaseState.OPEN)).toBe(
      "neutral"
    );
    expect(
      qualityAgentCaseStateVariant(QualityAgentCaseState.UNSPECIFIED)
    ).toBe("neutral");
  });
});

describe("quality agent conversation vocabulary", () => {
  it("maps every conversation kind and binding state to a catalog key", () => {
    expect(
      qualityAgentConversationKindKey(QualityAgentConversationKind.OWNER_DM)
    ).toBe("qualityAgent.conversationKindOwnerDm");
    expect(
      qualityAgentConversationKindKey(QualityAgentConversationKind.GROUP)
    ).toBe("qualityAgent.conversationKindGroup");
    expect(
      qualityAgentConversationKindKey(QualityAgentConversationKind.UNSPECIFIED)
    ).toBe("qualityAgent.conversationKindUnspecified");
    expect(
      qualityAgentGroupBindingStatusKey(
        QualityAgentConversationBindingStatus.PENDING
      )
    ).toBe("qualityAgent.bindingStatusPending");
    expect(
      qualityAgentGroupBindingStatusKey(
        QualityAgentConversationBindingStatus.ACTIVE
      )
    ).toBe("qualityAgent.bindingStatusActive");
    expect(
      qualityAgentGroupBindingStatusKey(
        QualityAgentConversationBindingStatus.SUSPENDED
      )
    ).toBe("qualityAgent.bindingStatusSuspended");
    expect(
      qualityAgentGroupBindingStatusKey(
        QualityAgentConversationBindingStatus.REVOKED
      )
    ).toBe("qualityAgent.bindingStatusRevoked");
    expect(
      qualityAgentGroupBindingStatusKey(
        QualityAgentConversationBindingStatus.UNSPECIFIED
      )
    ).toBe("qualityAgent.bindingStatusUnspecified");
  });

  it("gives each binding state its reading pill colour", () => {
    expect(
      qualityAgentGroupBindingStatusVariant(
        QualityAgentConversationBindingStatus.PENDING
      )
    ).toBe("warning");
    expect(
      qualityAgentGroupBindingStatusVariant(
        QualityAgentConversationBindingStatus.ACTIVE
      )
    ).toBe("success");
    expect(
      qualityAgentGroupBindingStatusVariant(
        QualityAgentConversationBindingStatus.SUSPENDED
      )
    ).toBe("warning");
    expect(
      qualityAgentGroupBindingStatusVariant(
        QualityAgentConversationBindingStatus.REVOKED
      )
    ).toBe("neutral");
    expect(
      qualityAgentGroupBindingStatusVariant(
        QualityAgentConversationBindingStatus.UNSPECIFIED
      )
    ).toBe("outline");
  });

  it("maps wake and storage policies and sender kinds to catalog keys", () => {
    expect(
      qualityAgentWakePolicyKey(QualityAgentConversationWakePolicy.ALL)
    ).toBe("qualityAgent.wakePolicyAll");
    expect(
      qualityAgentWakePolicyKey(QualityAgentConversationWakePolicy.OWNER_ALL)
    ).toBe("qualityAgent.wakePolicyOwnerAll");
    expect(
      qualityAgentWakePolicyKey(QualityAgentConversationWakePolicy.MENTION_ONLY)
    ).toBe("qualityAgent.wakePolicyMentionOnly");
    expect(
      qualityAgentWakePolicyKey(QualityAgentConversationWakePolicy.UNSPECIFIED)
    ).toBe("qualityAgent.wakePolicyUnspecified");
    expect(
      qualityAgentStoragePolicyKey(
        QualityAgentConversationStoragePolicy.FULL_ROOM
      )
    ).toBe("qualityAgent.storagePolicyFullRoom");
    expect(
      qualityAgentStoragePolicyKey(
        QualityAgentConversationStoragePolicy.RELEVANT_ONLY
      )
    ).toBe("qualityAgent.storagePolicyRelevantOnly");
    expect(
      qualityAgentStoragePolicyKey(
        QualityAgentConversationStoragePolicy.UNSPECIFIED
      )
    ).toBe("qualityAgent.storagePolicyUnspecified");
    expect(qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.USER)).toBe(
      "qualityAgent.senderKindUser"
    );
    expect(
      qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.AGENT)
    ).toBe("qualityAgent.senderKindAgent");
    expect(
      qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.SYSTEM)
    ).toBe("qualityAgent.senderKindSystem");
    expect(
      qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.GUEST)
    ).toBe("qualityAgent.senderKindGuest");
    expect(
      qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.EXTERNAL)
    ).toBe("qualityAgent.senderKindExternal");
    expect(
      qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.UNSPECIFIED)
    ).toBe("qualityAgent.senderKindUnspecified");
  });
});

/** The string a dotted i18n key resolves to, or undefined when the catalog has no such key. */
function catalogValue(catalog: unknown, key: string): unknown {
  return key.split(".").reduce<unknown>((node, part) => {
    if (typeof node !== "object" || node === null) {
      return undefined;
    }
    return (node as Record<string, unknown>)[part];
  }, catalog);
}

// The state helper's keys are exempt from the unused-key check because the checker cannot follow a
// key a helper returns. That exemption would also hide a typo, so the catalog itself is asserted.
describe("quality agent action approval catalog", () => {
  it("has every action kind and status key in both locales", () => {
    const keys = [
      qualityAgentActionKindKey(QualityAgentActionKind.RUN_CHECK),
      qualityAgentActionKindKey(QualityAgentActionKind.REPAIR_CHECK),
      qualityAgentActionKindKey(QualityAgentActionKind.CONTROL_CHECK),
      qualityAgentActionKindKey(QualityAgentActionKind.ADOPT_PENDING_DRAFTS),
      qualityAgentActionKindKey(QualityAgentActionKind.UNSPECIFIED),
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.PENDING
      ),
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.APPROVED
      ),
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.EXECUTING
      ),
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.EXECUTED
      ),
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.FAILED
      ),
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.STALE
      ),
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.DENIED
      ),
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.EXPIRED
      ),
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.CANCELLED
      ),
      qualityAgentActionApprovalStatusKey(
        QualityAgentActionApprovalStatus.UNSPECIFIED
      ),
    ];
    for (const key of keys) {
      expect(catalogValue(enUS, key), `en-US ${key}`).toEqual(
        expect.any(String)
      );
      expect(catalogValue(zhCN, key), `zh-CN ${key}`).toEqual(
        expect.any(String)
      );
    }
  });
});

describe("quality agent work-item state catalog", () => {
  it("has every key the state helper returns, in both locales", () => {
    const states = [
      QualityAgentCaseState.OPEN,
      QualityAgentCaseState.DIAGNOSED,
      QualityAgentCaseState.ACTED,
      QualityAgentCaseState.AWAITING_VERIFICATION,
      QualityAgentCaseState.RESOLVED,
      QualityAgentCaseState.FROZEN,
      QualityAgentCaseState.ESCALATED,
      QualityAgentCaseState.UNSPECIFIED,
    ];
    for (const state of states) {
      const key = qualityAgentCaseStateKey(state);
      expect(catalogValue(enUS, key), `en-US ${key}`).toEqual(
        expect.any(String)
      );
      expect(catalogValue(zhCN, key), `zh-CN ${key}`).toEqual(
        expect.any(String)
      );
    }
  });
});

// The conversation vocabulary helpers return catalog keys; assert both locales
// carry every key so a rename cannot silently render the key name.
describe("quality agent conversation catalog", () => {
  it("has every conversation, binding, policy and sender key in both locales", () => {
    const keys = [
      qualityAgentConversationKindKey(QualityAgentConversationKind.OWNER_DM),
      qualityAgentConversationKindKey(QualityAgentConversationKind.GROUP),
      qualityAgentConversationKindKey(QualityAgentConversationKind.UNSPECIFIED),
      qualityAgentGroupBindingStatusKey(
        QualityAgentConversationBindingStatus.PENDING
      ),
      qualityAgentGroupBindingStatusKey(
        QualityAgentConversationBindingStatus.ACTIVE
      ),
      qualityAgentGroupBindingStatusKey(
        QualityAgentConversationBindingStatus.SUSPENDED
      ),
      qualityAgentGroupBindingStatusKey(
        QualityAgentConversationBindingStatus.REVOKED
      ),
      qualityAgentGroupBindingStatusKey(
        QualityAgentConversationBindingStatus.UNSPECIFIED
      ),
      qualityAgentWakePolicyKey(QualityAgentConversationWakePolicy.ALL),
      qualityAgentWakePolicyKey(QualityAgentConversationWakePolicy.OWNER_ALL),
      qualityAgentWakePolicyKey(
        QualityAgentConversationWakePolicy.MENTION_ONLY
      ),
      qualityAgentWakePolicyKey(QualityAgentConversationWakePolicy.UNSPECIFIED),
      qualityAgentStoragePolicyKey(
        QualityAgentConversationStoragePolicy.FULL_ROOM
      ),
      qualityAgentStoragePolicyKey(
        QualityAgentConversationStoragePolicy.RELEVANT_ONLY
      ),
      qualityAgentStoragePolicyKey(
        QualityAgentConversationStoragePolicy.UNSPECIFIED
      ),
      qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.USER),
      qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.AGENT),
      qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.SYSTEM),
      qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.GUEST),
      qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.EXTERNAL),
      qualityAgentRoomSenderKindKey(QualityAgentRoomSenderKind.UNSPECIFIED),
    ];
    for (const key of keys) {
      expect(catalogValue(enUS, key), `en-US ${key}`).toEqual(
        expect.any(String)
      );
      expect(catalogValue(zhCN, key), `zh-CN ${key}`).toEqual(
        expect.any(String)
      );
    }
  });
});
