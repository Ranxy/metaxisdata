import { create } from "@bufbuild/protobuf";
import { type Timestamp, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";
import enUS from "@/locales/en-US.json";
import zhCN from "@/locales/zh-CN.json";
import {
  DataQualityDetailSchema,
  DataQualityNotificationKind,
  NotificationSchema,
  NotificationSeverity,
  NotificationType,
  OpenLineageDetailSchema,
  OpenLineageFailureKind,
  QualityAgentActionApprovalDetailSchema,
  QualityAgentAskDetailSchema,
  QualityAgentGroupBindingDetailSchema,
  QualityAgentOwnershipDetailSchema,
  ReportDetailSchema,
  ReportNotificationKind,
  SchemaSyncDetailSchema,
  SyncTrigger,
} from "@/types/proto-es/v1/notification_service_pb";
import { formatDateTime } from "@/utils/datetime";
import { databaseLabel, describeNotification } from "./notificationText";

const CATALOGS: Record<string, unknown> = { "en-US": enUS, "zh-CN": zhCN };

function label(catalog: unknown, key: string): unknown {
  return key.split(".").reduce<unknown>((node, part) => {
    if (typeof node !== "object" || node === null) {
      return undefined;
    }
    return (node as Record<string, unknown>)[part];
  }, catalog);
}

function schemaSync(
  detail: Partial<{
    instance: string;
    instanceTitle: string;
    trigger: SyncTrigger;
    succeeded: number;
    failed: number;
    unfinished: number;
  }>,
  severity: NotificationSeverity
) {
  return create(NotificationSchema, {
    type: NotificationType.SCHEMA_SYNC,
    severity,
    detail: {
      case: "schemaSync",
      value: create(SchemaSyncDetailSchema, {
        instance: detail.instance ?? "instances/inst1",
        instanceTitle: detail.instanceTitle ?? "",
        trigger: detail.trigger ?? SyncTrigger.MANUAL,
        succeededCount: detail.succeeded ?? 0,
        failedCount: detail.failed ?? 0,
        unfinishedCount: detail.unfinished ?? 0,
      }),
    },
  });
}

function openLineage(kind: OpenLineageFailureKind, fields = {}) {
  return create(NotificationSchema, {
    type: NotificationType.OPENLINEAGE,
    severity: NotificationSeverity.WARNING,
    detail: {
      case: "openlineage",
      value: create(OpenLineageDetailSchema, { kind, ...fields }),
    },
  });
}

function dataQuality(
  kind: DataQualityNotificationKind,
  fields: Partial<{
    rule: string;
    ruleTitle: string;
    targetPath: string;
    targetGuid: string;
    observedValue: number;
    observedUnit: string;
    issue: string;
    execution: string;
    errorCode: string;
    failedRuleCount: number;
    totalRuleCount: number;
  }> = {}
) {
  return create(NotificationSchema, {
    type: NotificationType.DATA_QUALITY,
    severity: NotificationSeverity.WARNING,
    detail: {
      case: "dataQuality",
      value: create(DataQualityDetailSchema, { kind, ...fields }),
    },
  });
}

describe("describeNotification", () => {
  it("titles a successful sync by the instance and points at it", () => {
    const text = describeNotification(
      schemaSync(
        { instanceTitle: "prod", succeeded: 4 },
        NotificationSeverity.INFO
      )
    );
    expect(text.titleKey).toBe("notifications.schemaSyncSucceededTitle");
    expect(text.titleParams).toEqual({ instance: "prod" });
    expect(text.messageKey).toBe("notifications.schemaSyncSummary");
    expect(text.messageParams).toEqual({
      succeeded: 4,
      failed: 0,
      unfinished: 0,
    });
    expect(text.href).toBe("/instances/inst1");
  });

  // A user who asked for the sync gets the instance's name; the periodic scan
  // has no initiator, so the same failure reads as one the scheduler hit.
  it("distinguishes a failed manual sync from a failed scheduled one", () => {
    const manual = describeNotification(
      schemaSync({ failed: 1 }, NotificationSeverity.ERROR)
    );
    expect(manual.titleKey).toBe("notifications.schemaSyncFailedTitle");

    const background = describeNotification(
      schemaSync(
        { trigger: SyncTrigger.BACKGROUND, failed: 1 },
        NotificationSeverity.ERROR
      )
    );
    expect(background.titleKey).toBe(
      "notifications.schemaSyncBackgroundFailedTitle"
    );
  });

  it("falls back to the resource name when the instance has no title", () => {
    const text = describeNotification(
      schemaSync({}, NotificationSeverity.INFO)
    );
    expect(text.titleParams).toEqual({ instance: "instances/inst1" });
  });

  it("has no link for an instance name it cannot address", () => {
    const text = describeNotification(
      schemaSync(
        { instance: "not-an-instance", succeeded: 1 },
        NotificationSeverity.INFO
      )
    );
    expect(text.href).toBeUndefined();
  });

  it("names every OpenLineage failure kind", () => {
    const cases: Array<[OpenLineageFailureKind, string, string]> = [
      [
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_INVALID_EVENT,
        "notifications.openlineageInvalidEventTitle",
        "notifications.openlineageInvalidEventMessage",
      ],
      [
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_LIMIT_EXCEEDED,
        "notifications.openlineageLimitExceededTitle",
        "notifications.openlineageLimitExceededMessage",
      ],
      [
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_SCOPE_MISMATCH,
        "notifications.openlineageScopeMismatchTitle",
        "notifications.openlineageScopeMismatchMessage",
      ],
      [
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_PERSIST_FAILED,
        "notifications.openlineageFailedTitle",
        "notifications.openlineageFailedMessage",
      ],
      [
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_PROCESS_FAILED,
        "notifications.openlineageFailedTitle",
        "notifications.openlineageFailedMessage",
      ],
      [
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_NAMESPACE_UNMAPPED,
        "notifications.openlineageNamespaceUnmappedTitle",
        "notifications.openlineageNamespaceUnmappedMessage",
      ],
      // The server always sets a kind; a numeric value this build does not know
      // still has to render.
      [
        99 as OpenLineageFailureKind,
        "notifications.openlineageUnknownTitle",
        "notifications.openlineageUnknownMessage",
      ],
    ];
    for (const [kind, titleKey, messageKey] of cases) {
      const text = describeNotification(openLineage(kind));
      expect(text.titleKey, `kind ${kind}`).toBe(titleKey);
      expect(text.messageKey, `kind ${kind}`).toBe(messageKey);
    }
  });

  it("sends a producer-side failure to the events page and a mapping gap to the mappings", () => {
    expect(
      describeNotification(
        openLineage(
          OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_INVALID_EVENT
        )
      ).href
    ).toBe("/openlineage/events");
    expect(
      describeNotification(
        openLineage(
          OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_NAMESPACE_UNMAPPED,
          {
            dataset: "shop.orders",
          }
        )
      )
    ).toMatchObject({
      href: "/settings/openlineage",
      messageParams: { dataset: "shop.orders" },
    });
  });

  it("carries the namespace a scoped key collided with", () => {
    const text = describeNotification(
      openLineage(
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_SCOPE_MISMATCH,
        {
          namespace: "mysql://db:3306",
        }
      )
    );
    expect(text.messageParams).toEqual({ namespace: "mysql://db:3306" });
  });

  it("renders an opened quality issue with its observed value and deep link", () => {
    const text = describeNotification(
      dataQuality(DataQualityNotificationKind.ISSUE_OPENED, {
        rule: "workspaces/ws/qualityRules/rule-1",
        ruleTitle: "Null rate on orders.id",
        targetPath: "prod · shop.public.orders.id",
        observedValue: 0.04,
        observedUnit: "%",
        issue: "workspaces/ws/qualityIssues/issue-1",
        execution: "workspaces/ws/qualityExecutions/exec-1",
      })
    );
    expect(text.titleKey).toBe("notifications.dataQualityIssueOpenedTitle");
    expect(text.titleParams).toEqual({ rule: "Null rate on orders.id" });
    expect(text.messageKey).toBe("notifications.dataQualityIssueOpenedMessage");
    expect(text.messageParams).toEqual({
      observed: "4%",
      target: "prod · shop.public.orders.id",
    });
    expect(text.href).toBe(
      "/data-quality/issues/workspaces/ws/qualityIssues/issue-1"
    );
  });

  it("links a recovered issue and falls back to the execution when there is no issue", () => {
    const recovered = describeNotification(
      dataQuality(DataQualityNotificationKind.ISSUE_RECOVERED, {
        rule: "workspaces/ws/qualityRules/rule-1",
        ruleTitle: "Null rate",
        targetPath: "prod · public.orders",
        issue: "workspaces/ws/qualityIssues/issue-1",
      })
    );
    expect(recovered.titleKey).toBe(
      "notifications.dataQualityIssueRecoveredTitle"
    );
    expect(recovered.messageParams).toEqual({ target: "prod · public.orders" });
    expect(recovered.href).toBe(
      "/data-quality/issues/workspaces/ws/qualityIssues/issue-1"
    );

    const withoutIssue = describeNotification(
      dataQuality(DataQualityNotificationKind.ISSUE_RECOVERED, {
        execution: "workspaces/ws/qualityExecutions/exec-1",
      })
    );
    expect(withoutIssue.titleParams).toEqual({ rule: "" });
    expect(withoutIssue.href).toBe(
      "/data-quality/executions/workspaces/ws/qualityExecutions/exec-1"
    );
  });

  it("renders an execution failure with its error class and execution link", () => {
    const text = describeNotification(
      dataQuality(DataQualityNotificationKind.EXECUTION_FAILED, {
        ruleTitle: "Row count",
        errorCode: "CONNECTION",
        execution: "workspaces/ws/qualityExecutions/exec-2",
      })
    );
    expect(text.titleKey).toBe("notifications.dataQualityExecutionFailedTitle");
    expect(text.messageParams).toEqual({ code: "CONNECTION" });
    expect(text.href).toBe(
      "/data-quality/executions/workspaces/ws/qualityExecutions/exec-2"
    );

    const noExecution = describeNotification(
      dataQuality(DataQualityNotificationKind.EXECUTION_FAILED, {
        ruleTitle: "Row count",
      })
    );
    expect(noExecution.messageParams).toEqual({ code: "-" });
    expect(noExecution.href).toBe("/data-quality/executions");
  });

  it("renders the storm summary's tallies and falls back to the list", () => {
    const text = describeNotification(
      dataQuality(DataQualityNotificationKind.STORM_SUMMARY, {
        failedRuleCount: 7,
        totalRuleCount: 20,
        targetGuid: "inst1;shop;public;orders",
        targetPath: "prod.shop.public.orders",
      })
    );
    expect(text.titleKey).toBe("notifications.dataQualityStormSummaryTitle");
    expect(text.messageParams).toEqual({
      failed: 7,
      total: 20,
      target: "prod.shop.public.orders",
    });
    // A storm merges a whole dispatch batch, so it has no single execution to
    // link to; the executions list is the honest destination.
    expect(text.href).toBe("/data-quality/executions");
  });

  it("names the target of a structure change and links to its workspace", () => {
    const text = describeNotification(
      dataQuality(DataQualityNotificationKind.TARGET_SCHEMA_CHANGED, {
        targetGuid: "inst1;shop;public;orders",
        targetPath: "prod.shop.public.orders",
      })
    );
    expect(text.titleKey).toBe(
      "notifications.dataQualityTargetSchemaChangedTitle"
    );
    expect(text.messageKey).toBe(
      "notifications.dataQualityTargetSchemaChangedMessage"
    );
    expect(text.titleParams).toEqual({ target: "prod.shop.public.orders" });
    // One event for the whole target: it links to the target's workspace, not to
    // a rule or an execution.
    expect(text.href).toBe("/data-quality/targets/inst1/shop/public/orders");
  });

  it("links a structure change to the target even without a display path", () => {
    const text = describeNotification(
      dataQuality(DataQualityNotificationKind.TARGET_SCHEMA_CHANGED, {
        targetGuid: "inst1;shop;;orders",
      })
    );
    // The GUID is the fallback label, and an empty segment travels as `~`.
    expect(text.messageParams).toEqual({ target: "inst1;shop;;orders" });
    expect(text.href).toBe("/data-quality/targets/inst1/shop/~/orders");
  });

  it("degrades a kind this build does not know", () => {
    const text = describeNotification(
      dataQuality(99 as DataQualityNotificationKind)
    );
    expect(text.titleKey).toBe("notifications.dataQualityUnknownTitle");
    expect(text.messageKey).toBe("notifications.dataQualityUnknownMessage");
    expect(text.href).toBeUndefined();
  });

  // A client older than the server must render its inbox, not an empty row.
  it("falls back for a type or a detail this build does not know", () => {
    const unknown = describeNotification(
      create(NotificationSchema, { type: 99 as NotificationType })
    );
    expect(unknown.titleKey).toBe("notifications.unknownTitle");
    expect(unknown.messageKey).toBe("notifications.unknownMessage");

    const detailMismatch = describeNotification(
      create(NotificationSchema, { type: NotificationType.OPENLINEAGE })
    );
    expect(detailMismatch.titleKey).toBe("notifications.unknownTitle");

    const dataQualityMismatch = describeNotification(
      create(NotificationSchema, { type: NotificationType.DATA_QUALITY })
    );
    expect(dataQualityMismatch.titleKey).toBe("notifications.unknownTitle");

    const unspecified = describeNotification(
      create(NotificationSchema, {
        type: NotificationType.SCHEMA_SYNC,
        detail: { case: undefined },
      })
    );
    expect(unspecified.messageKey).toBe("notifications.unknownMessage");
  });

  // The static i18n checks cannot follow a key a helper returns, so this is what
  // keeps the messages and the catalogs from drifting apart.
  it("names keys every catalog defines", () => {
    const notifications = [
      schemaSync({ succeeded: 1 }, NotificationSeverity.INFO),
      schemaSync({ failed: 1 }, NotificationSeverity.ERROR),
      schemaSync(
        { trigger: SyncTrigger.BACKGROUND, failed: 1 },
        NotificationSeverity.ERROR
      ),
      openLineage(
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_INVALID_EVENT
      ),
      openLineage(
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_LIMIT_EXCEEDED
      ),
      openLineage(
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_SCOPE_MISMATCH
      ),
      openLineage(
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_PERSIST_FAILED
      ),
      openLineage(
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_PROCESS_FAILED
      ),
      openLineage(
        OpenLineageFailureKind.OPENLINEAGE_FAILURE_KIND_NAMESPACE_UNMAPPED
      ),
      dataQuality(DataQualityNotificationKind.ISSUE_OPENED, {
        ruleTitle: "x",
        issue: "workspaces/ws/qualityIssues/1",
      }),
      dataQuality(DataQualityNotificationKind.ISSUE_RECOVERED, {
        ruleTitle: "x",
      }),
      dataQuality(DataQualityNotificationKind.EXECUTION_FAILED, {
        ruleTitle: "x",
      }),
      dataQuality(DataQualityNotificationKind.STORM_SUMMARY),
      dataQuality(DataQualityNotificationKind.TARGET_SCHEMA_CHANGED),
      dataQuality(99 as DataQualityNotificationKind),
      create(NotificationSchema, {
        type: NotificationType.QUALITY_AGENT_GROUP_BINDING,
        detail: {
          case: "qualityAgentGroupBinding",
          value: create(QualityAgentGroupBindingDetailSchema, {
            agent: "workspaces/ws/qualityAgents/agent1",
            agentName: "Orders agent",
            groupBinding:
              "workspaces/ws/qualityAgents/agent1/groupBindings/gb-1",
            chatTitle: "Orders room",
            state: "pending",
            reason: "awaiting_approval",
          }),
        },
      }),
      create(NotificationSchema, { type: 99 as NotificationType }),
    ];
    for (const notification of notifications) {
      const text = describeNotification(notification);
      for (const key of [text.titleKey, text.messageKey]) {
        for (const [locale, catalog] of Object.entries(CATALOGS)) {
          expect(label(catalog, key), `${locale} is missing ${key}`).toEqual(
            expect.any(String)
          );
        }
      }
    }
  });
});

describe("quality agent ask", () => {
  it("renders the lead's question and links to the conversation", () => {
    const text = describeNotification(
      create(NotificationSchema, {
        type: NotificationType.DATA_QUALITY_AGENT,
        severity: NotificationSeverity.WARNING,
        detail: {
          case: "qualityAgentAsk",
          value: create(QualityAgentAskDetailSchema, {
            agent: "workspaces/ws/qualityAgents/agent1",
            ask: "workspaces/ws/qualityAgentAsks/a1",
            kind: 1,
            title: "Drafts need a decision",
            question: "Approve the two drafts?",
            requestCount: 2,
            targets: ["inst;db;;orders"],
          }),
        },
      })
    );
    expect(text.titleKey).toBe("notifications.qualityAgentTitleWithQuestion");
    expect(text.titleParams).toEqual({
      title: "Drafts need a decision",
      question: "Approve the two drafts?",
    });
    expect(text.href).toBe("/data-quality/agents/ws/agent1");
  });

  it("lists the offered options in the inbox line", () => {
    const text = describeNotification(
      create(NotificationSchema, {
        type: NotificationType.DATA_QUALITY_AGENT,
        severity: NotificationSeverity.WARNING,
        detail: {
          case: "qualityAgentAsk",
          value: create(QualityAgentAskDetailSchema, {
            agent: "workspaces/ws/qualityAgents/agent1",
            ask: "workspaces/ws/qualityAgentAsks/a1",
            kind: 1,
            title: "Drafts need a decision",
            question: "Approve the two drafts?",
            options: ["Keep it", "Pause it"],
          }),
        },
      })
    );
    expect(text.messageKey).toBe(
      "notifications.qualityAgentMessageWithOptions"
    );
    expect(text.messageParams).toEqual({
      agent: "agent1",
      options: "Keep it / Pause it",
    });
  });
});

describe("quality agent ownership", () => {
  it("names the new owner and links to the agent", () => {
    const text = describeNotification(
      create(NotificationSchema, {
        type: NotificationType.QUALITY_AGENT_OWNERSHIP,
        severity: NotificationSeverity.INFO,
        detail: {
          case: "qualityAgentOwnership",
          value: create(QualityAgentOwnershipDetailSchema, {
            agent: "workspaces/ws/qualityAgents/agent1",
            agentName: "Orders agent",
            previousOwnerName: "Old Owner",
            newOwnerName: "New Owner",
          }),
        },
      })
    );
    expect(text.titleKey).toBe("notifications.qualityAgentOwnershipTitle");
    expect(text.titleParams).toEqual({ agent: "Orders agent" });
    expect(text.messageKey).toBe("notifications.qualityAgentOwnershipMessage");
    expect(text.messageParams).toEqual({
      previous: "Old Owner",
      owner: "New Owner",
    });
    expect(text.href).toBe("/data-quality/agents/ws/agent1");
    for (const [locale, catalog] of Object.entries(CATALOGS)) {
      for (const key of [text.titleKey, text.messageKey]) {
        expect(label(catalog, key), `${locale} is missing ${key}`).toEqual(
          expect.any(String)
        );
      }
    }
  });

  it("falls back when the transfer names are missing", () => {
    const unnamed = describeNotification(
      create(NotificationSchema, {
        type: NotificationType.QUALITY_AGENT_OWNERSHIP,
        severity: NotificationSeverity.INFO,
        detail: {
          case: "qualityAgentOwnership",
          value: create(QualityAgentOwnershipDetailSchema, {
            agent: "",
            agentName: "",
            previousOwnerName: "",
            newOwnerName: "",
          }),
        },
      })
    );
    expect(unnamed.titleParams).toEqual({ agent: "Quality agent" });
    expect(unnamed.messageParams).toEqual({ previous: "-", owner: "-" });
    expect(unnamed.href).toBeUndefined();

    const withAgent = describeNotification(
      create(NotificationSchema, {
        type: NotificationType.QUALITY_AGENT_OWNERSHIP,
        severity: NotificationSeverity.INFO,
        detail: {
          case: "qualityAgentOwnership",
          value: create(QualityAgentOwnershipDetailSchema, {
            agent: "workspaces/ws/qualityAgents/agent1",
            newOwnerName: "New Owner",
          }),
        },
      })
    );
    expect(withAgent.titleParams).toEqual({ agent: "agent1" });
    expect(withAgent.href).toBe("/data-quality/agents/ws/agent1");
  });

  it("degrades an ownership or ask notification without its detail", () => {
    for (const type of [
      NotificationType.DATA_QUALITY_AGENT,
      NotificationType.QUALITY_AGENT_OWNERSHIP,
      NotificationType.QUALITY_AGENT_GROUP_BINDING,
      NotificationType.QUALITY_AGENT_ACTION_APPROVAL,
    ]) {
      const text = describeNotification(
        create(NotificationSchema, {
          type,
          severity: NotificationSeverity.INFO,
        })
      );
      expect(text.titleKey).toBe("notifications.unknownTitle");
    }
  });
});

describe("quality agent group binding", () => {
  function groupBinding(
    fields: Partial<{
      agent: string;
      agentName: string;
      groupBinding: string;
      chatTitle: string;
      state: string;
      reason: string;
    }> = {}
  ) {
    return create(NotificationSchema, {
      type: NotificationType.QUALITY_AGENT_GROUP_BINDING,
      severity: NotificationSeverity.INFO,
      detail: {
        case: "qualityAgentGroupBinding",
        value: create(QualityAgentGroupBindingDetailSchema, {
          agent: fields.agent ?? "workspaces/ws/qualityAgents/agent1",
          agentName: fields.agentName ?? "Orders agent",
          groupBinding:
            fields.groupBinding ??
            "workspaces/ws/qualityAgents/agent1/groupBindings/gb-1",
          chatTitle: fields.chatTitle ?? "Orders room",
          state: fields.state ?? "pending",
          reason: fields.reason ?? "awaiting_approval",
        }),
      },
    });
  }

  it("asks the owner to approve a pending group chat and links to the Channels tab", () => {
    const text = describeNotification(groupBinding());
    expect(text.titleKey).toBe(
      "notifications.qualityAgentGroupBindingPendingTitle"
    );
    expect(text.messageKey).toBe(
      "notifications.qualityAgentGroupBindingAwaitingApprovalMessage"
    );
    expect(text.messageParams).toEqual({
      agent: "Orders agent",
      chat: "Orders room",
    });
    expect(text.href).toBe("/data-quality/agents/ws/agent1/channels");
  });

  it("names the state and reason of every lifecycle notice", () => {
    const cases: Array<[string, string, string, string]> = [
      [
        "pending",
        "awaiting_approval",
        "notifications.qualityAgentGroupBindingPendingTitle",
        "notifications.qualityAgentGroupBindingAwaitingApprovalMessage",
      ],
      [
        "active",
        "approved",
        "notifications.qualityAgentGroupBindingActiveTitle",
        "notifications.qualityAgentGroupBindingApprovedMessage",
      ],
      [
        "revoked",
        "external",
        "notifications.qualityAgentGroupBindingRevokedTitle",
        "notifications.qualityAgentGroupBindingExternalMessage",
      ],
      [
        "revoked",
        "removed",
        "notifications.qualityAgentGroupBindingRevokedTitle",
        "notifications.qualityAgentGroupBindingRemovedMessage",
      ],
      [
        "revoked",
        "dissolved",
        "notifications.qualityAgentGroupBindingRevokedTitle",
        "notifications.qualityAgentGroupBindingDissolvedMessage",
      ],
      [
        "revoked",
        "expired",
        "notifications.qualityAgentGroupBindingRevokedTitle",
        "notifications.qualityAgentGroupBindingExpiredMessage",
      ],
      [
        "suspended",
        "suspended",
        "notifications.qualityAgentGroupBindingSuspendedTitle",
        "notifications.qualityAgentGroupBindingSuspendedMessage",
      ],
    ];
    for (const [state, reason, titleKey, messageKey] of cases) {
      const text = describeNotification(groupBinding({ state, reason }));
      expect(text.titleKey, `${state}/${reason}`).toBe(titleKey);
      expect(text.messageKey, `${state}/${reason}`).toBe(messageKey);
    }
  });

  it("falls back to the state when the reason is unknown", () => {
    const pending = describeNotification(
      groupBinding({ state: "pending", reason: "future" })
    );
    expect(pending.titleKey).toBe(
      "notifications.qualityAgentGroupBindingPendingTitle"
    );
    expect(pending.messageKey).toBe(
      "notifications.qualityAgentGroupBindingPendingMessage"
    );

    const revoked = describeNotification(
      groupBinding({ state: "revoked", reason: "future" })
    );
    expect(revoked.titleKey).toBe(
      "notifications.qualityAgentGroupBindingRevokedTitle"
    );
    expect(revoked.messageKey).toBe(
      "notifications.qualityAgentGroupBindingRevokedMessage"
    );

    const unknown = describeNotification(
      groupBinding({ state: "mystery", reason: "future" })
    );
    expect(unknown.titleKey).toBe(
      "notifications.qualityAgentGroupBindingUnknownTitle"
    );
    expect(unknown.messageKey).toBe(
      "notifications.qualityAgentGroupBindingUnknownMessage"
    );
  });

  it("falls back to the binding id and omits the link without an agent", () => {
    const text = describeNotification(
      groupBinding({
        agent: "",
        agentName: "",
        chatTitle: "",
        groupBinding: "workspaces/ws/qualityAgents/agent1/groupBindings/gb-9",
      })
    );
    expect(text.messageParams).toEqual({
      agent: "Quality agent",
      chat: "gb-9",
    });
    expect(text.href).toBeUndefined();

    expect(
      describeNotification(groupBinding({ agent: "not-an-agent" })).href
    ).toBeUndefined();
  });

  it("renders every group binding key in both catalogs", () => {
    for (const key of [
      "notifications.qualityAgentGroupBindingPendingTitle",
      "notifications.qualityAgentGroupBindingActiveTitle",
      "notifications.qualityAgentGroupBindingSuspendedTitle",
      "notifications.qualityAgentGroupBindingRevokedTitle",
      "notifications.qualityAgentGroupBindingUnknownTitle",
      "notifications.qualityAgentGroupBindingAwaitingApprovalMessage",
      "notifications.qualityAgentGroupBindingApprovedMessage",
      "notifications.qualityAgentGroupBindingExternalMessage",
      "notifications.qualityAgentGroupBindingRemovedMessage",
      "notifications.qualityAgentGroupBindingDissolvedMessage",
      "notifications.qualityAgentGroupBindingExpiredMessage",
      "notifications.qualityAgentGroupBindingSuspendedMessage",
      "notifications.qualityAgentGroupBindingPendingMessage",
      "notifications.qualityAgentGroupBindingRevokedMessage",
      "notifications.qualityAgentGroupBindingUnknownMessage",
    ]) {
      expect(label(CATALOGS["en-US"], key), `en-US ${key}`).toEqual(
        expect.any(String)
      );
      expect(label(CATALOGS["zh-CN"], key), `zh-CN ${key}`).toEqual(
        expect.any(String)
      );
    }
  });
});

describe("quality agent action approval", () => {
  const EXPIRES = new Date("2026-12-21T10:00:00Z");

  function actionApproval(
    fields: Partial<{
      agent: string;
      approval: string;
      conversationTitle: string;
      action: string;
      summary: string;
      requesterName: string;
      expiresAt: Timestamp | undefined;
    }> = {}
  ) {
    return create(NotificationSchema, {
      type: NotificationType.QUALITY_AGENT_ACTION_APPROVAL,
      severity: NotificationSeverity.WARNING,
      detail: {
        case: "qualityAgentActionApproval",
        value: create(QualityAgentActionApprovalDetailSchema, {
          agent: fields.agent ?? "workspaces/ws/qualityAgents/agent1",
          agentName: "Orders agent",
          approval:
            fields.approval ??
            "workspaces/ws/qualityAgents/agent1/actionApprovals/ap1",
          conversationTitle: fields.conversationTitle ?? "Orders room",
          action: fields.action ?? "control_check",
          summary: fields.summary ?? "Pause check #7",
          requesterName: fields.requesterName ?? "Bob",
          expiresAt:
            "expiresAt" in fields
              ? fields.expiresAt
              : timestampFromDate(EXPIRES),
        }),
      },
    });
  }

  it("names each action, renders the facts and links to the approval detail", () => {
    const cases: Array<[string, string]> = [
      ["run_check", "notifications.qualityAgentActionApprovalRunTitle"],
      ["repair_check", "notifications.qualityAgentActionApprovalRepairTitle"],
      ["control_check", "notifications.qualityAgentActionApprovalControlTitle"],
      [
        "adopt_pending_drafts",
        "notifications.qualityAgentActionApprovalAdoptTitle",
      ],
      ["future_action", "notifications.qualityAgentActionApprovalUnknownTitle"],
    ];
    for (const [action, titleKey] of cases) {
      const text = describeNotification(actionApproval({ action }));
      expect(text.titleKey, action).toBe(titleKey);
      expect(text.titleParams).toEqual({ summary: "Pause check #7" });
      expect(text.messageKey).toBe(
        "notifications.qualityAgentActionApprovalMessage"
      );
      expect(text.messageParams).toEqual({
        requester: "Bob",
        group: "Orders room",
        expires: formatDateTime(timestampFromDate(EXPIRES), "en-US"),
      });
      expect(text.href).toBe("/data-quality/agents/ws/agent1/approvals/ap1");
    }
  });

  it("formats the expiry in the reader's locale", () => {
    const text = describeNotification(actionApproval(), "zh-CN");
    expect(text.messageParams.expires).toBe(
      formatDateTime(timestampFromDate(EXPIRES), "zh-CN")
    );
  });

  it("falls back to the approvals tab when only the agent is addressable", () => {
    const text = describeNotification(actionApproval({ approval: "" }));
    expect(text.href).toBe("/data-quality/agents/ws/agent1/approvals");
  });

  it("omits the link when neither field is addressable", () => {
    const text = describeNotification(
      actionApproval({ agent: "", approval: "" })
    );
    expect(text.href).toBeUndefined();
  });

  it("uses dashes when the detail omits the optional facts", () => {
    const text = describeNotification(
      actionApproval({
        summary: "",
        requesterName: "",
        conversationTitle: "",
        expiresAt: undefined,
      })
    );
    expect(text.titleParams).toEqual({ summary: "-" });
    expect(text.messageParams).toEqual({
      requester: "-",
      group: "-",
      expires: "-",
    });
  });

  it("renders every action approval key in both catalogs", () => {
    for (const key of [
      "notifications.qualityAgentActionApprovalRunTitle",
      "notifications.qualityAgentActionApprovalRepairTitle",
      "notifications.qualityAgentActionApprovalControlTitle",
      "notifications.qualityAgentActionApprovalAdoptTitle",
      "notifications.qualityAgentActionApprovalUnknownTitle",
      "notifications.qualityAgentActionApprovalMessage",
    ]) {
      expect(label(CATALOGS["en-US"], key), `en-US ${key}`).toEqual(
        expect.any(String)
      );
      expect(label(CATALOGS["zh-CN"], key), `zh-CN ${key}`).toEqual(
        expect.any(String)
      );
    }
  });
});

describe("databaseLabel", () => {
  it("shows the database name of a resource name", () => {
    expect(databaseLabel("databases/inst1/app")).toBe("app");
    expect(databaseLabel("app")).toBe("app");
  });
});

describe("report notifications", () => {
  function report(
    kind: ReportNotificationKind,
    fields: Record<string, unknown> = {}
  ) {
    return create(NotificationSchema, {
      type: NotificationType.REPORT,
      severity: NotificationSeverity.INFO,
      detail: {
        case: "report",
        value: create(ReportDetailSchema, {
          kind,
          report: "workspaces/ws/reports/r1",
          reportTitle: "Weekly quality",
          actorDisplayName: "Ada",
          comment: "",
          quotedText: "",
          resolved: false,
          ...fields,
        }),
      },
    });
  }

  it("renders a reply on a shared report", () => {
    const text = describeNotification(
      report(ReportNotificationKind.REPLIED, { actorDisplayName: "Ada" })
    );
    expect(text.titleKey).toBe("notifications.reportRepliedTitle");
    expect(text.messageKey).toBe("notifications.reportRepliedMessage");
    expect(text.messageParams).toEqual({ actor: "Ada" });
  });

  it("links a share to the report itself", () => {
    const text = describeNotification(report(ReportNotificationKind.SHARED));
    expect(text.titleKey).toBe("notifications.reportSharedTitle");
    expect(text.titleParams).toEqual({ title: "Weekly quality" });
    expect(text.messageParams).toEqual({ actor: "Ada" });
    expect(text.href).toBe("/reports/ws/r1");
  });

  it("deep-links a comment to its anchor", () => {
    const text = describeNotification(
      report(ReportNotificationKind.COMMENTED, {
        comment: "workspaces/ws/reports/r1/comments/c1",
        quotedText: "ten percent",
      })
    );
    expect(text.messageKey).toBe("notifications.reportCommentedMessage");
    expect(text.messageParams).toEqual({ actor: "Ada", quote: "ten percent" });
    expect(text.href).toBe("/reports/ws/r1#comment-c1");
  });

  it("distinguishes resolving from reopening a thread", () => {
    expect(
      describeNotification(
        report(ReportNotificationKind.RESOLVED, { resolved: true })
      ).titleKey
    ).toBe("notifications.reportResolvedTitle");
    expect(
      describeNotification(
        report(ReportNotificationKind.RESOLVED, { resolved: false })
      ).titleKey
    ).toBe("notifications.reportReopenedTitle");
  });

  it("has no link for a report name it cannot address", () => {
    const text = describeNotification(
      report(ReportNotificationKind.SHARED, { report: "not-a-report" })
    );
    expect(text.href).toBeUndefined();
  });

  it("degrades an unknown kind to a generic report line", () => {
    const text = describeNotification(
      report(ReportNotificationKind.UNSPECIFIED)
    );
    expect(text.titleKey).toBe("notifications.reportUnknownTitle");
    expect(text.messageKey).toBe("notifications.reportUnknownMessage");
  });

  it("falls back to the generic line when the type has no report detail", () => {
    const text = describeNotification(
      create(NotificationSchema, {
        type: NotificationType.REPORT,
        severity: NotificationSeverity.INFO,
      })
    );
    expect(text.titleKey).toBe("notifications.unknownTitle");
    expect(text.href).toBeUndefined();
  });

  it("renders every new key in both catalogs", () => {
    for (const key of [
      "notifications.reportSharedTitle",
      "notifications.reportSharedMessage",
      "notifications.reportCommentedTitle",
      "notifications.reportCommentedMessage",
      "notifications.reportRepliedTitle",
      "notifications.reportRepliedMessage",
      "notifications.reportResolvedTitle",
      "notifications.reportResolvedMessage",
      "notifications.reportReopenedTitle",
      "notifications.reportReopenedMessage",
      "notifications.reportUnknownTitle",
      "notifications.reportUnknownMessage",
    ]) {
      expect(label(CATALOGS["en-US"], key)).toEqual(expect.any(String));
      expect(label(CATALOGS["zh-CN"], key)).toEqual(expect.any(String));
    }
  });
});
