import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import {
  type QualityAgentActionApproval,
  QualityAgentActionApprovalSchema,
  QualityAgentActionApprovalStatus,
  QualityAgentActionKind,
  QualityAgentActionPlanSchema,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import QualityAgentActionApprovalCard from "./QualityAgentActionApprovalCard.vue";

const Dummy = { template: "<div />" };
const AGENT = "workspaces/ws/qualityAgents/agent-1";
const APPROVAL = `${AGENT}/actionApprovals/ap-1`;

function approvalFixture(
  overrides: Partial<{
    status: QualityAgentActionApprovalStatus;
    canDecide: boolean;
  }> = {}
): QualityAgentActionApproval {
  return create(QualityAgentActionApprovalSchema, {
    name: APPROVAL,
    agent: AGENT,
    conversation: `${AGENT}/conversations/conv-1`,
    conversationTitle: "Orders room",
    requesterName: "Bob",
    action: QualityAgentActionKind.REPAIR_CHECK,
    summary: "Change the row count minimum to 10",
    status: overrides.status ?? QualityAgentActionApprovalStatus.PENDING,
    canDecide: overrides.canDecide ?? true,
    revision: 3,
    expiresAt: timestampFromDate(new Date("2026-12-21T10:00:00Z")),
    plan: create(QualityAgentActionPlanSchema, {
      target: "inst;db;;orders",
      targetDisplay: "shop.orders",
      check: "workspaces/ws/qualityRules/r7",
      checkNumber: 7n,
      checkTitle: "Orders must have rows",
      field: "minRows",
      currentValue: "1",
      proposedValue: "10",
    }),
  });
}

async function mountCard(
  approval: QualityAgentActionApproval,
  options: {
    canApprove?: boolean;
    busy?: boolean;
    pendingDecision?: "" | "approve" | "deny";
  } = {}
) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/data-quality/agents", name: "QualityAgents", component: Dummy },
      {
        path: "/data-quality/agents/:workspace/:agentId",
        name: "QualityAgent",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/approvals",
        name: "QualityAgentApprovals",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/approvals/:approvalId",
        name: "QualityAgentApproval",
        component: Dummy,
      },
    ],
  });
  await router.push("/data-quality/agents/ws/agent-1/approvals");
  await router.isReady();
  i18n.global.locale.value = "en-US";
  return mount(QualityAgentActionApprovalCard, {
    props: {
      approval,
      canApprove: options.canApprove ?? true,
      busy: options.busy ?? false,
      pendingDecision: options.pendingDecision ?? "",
    },
    global: { plugins: [router, i18n] },
  });
}

function buttonByText(
  wrapper: Awaited<ReturnType<typeof mountCard>>,
  text: string
) {
  return wrapper
    .findAll("button")
    .find((button) => button.text().includes(text));
}

describe("QualityAgentActionApprovalCard", () => {
  it("renders the frozen plan summary, requester, group, action, expiry and status", async () => {
    const wrapper = await mountCard(approvalFixture());

    expect(wrapper.text()).toContain("Repair check");
    expect(wrapper.text()).toContain("Pending decision");
    expect(wrapper.text()).toContain("Change the row count minimum to 10");
    expect(wrapper.text()).toContain("Bob");
    expect(wrapper.text()).toContain("Orders room");
    expect(wrapper.text()).toContain("shop.orders");
    expect(wrapper.text()).toContain("#7");
    expect(wrapper.text()).toContain("Orders must have rows");
    expect(wrapper.text()).toContain("Expires");
    expect(wrapper.find("a").attributes("href")).toBe(
      "/data-quality/agents/ws/agent-1/approvals/ap-1"
    );
  });

  it("emits approve and deny for a pending approval the viewer can decide", async () => {
    const approval = approvalFixture();
    const wrapper = await mountCard(approval);

    const approve = buttonByText(wrapper, "Approve");
    const deny = buttonByText(wrapper, "Deny");
    expect(approve).toBeDefined();
    expect(deny).toBeDefined();

    await approve?.trigger("click");
    await deny?.trigger("click");

    expect(wrapper.emitted("approve")).toEqual([[approval]]);
    expect(wrapper.emitted("deny")).toEqual([[approval]]);
  });

  it("hides decisions when the row or the viewer may not decide", async () => {
    const noRowPermission = await mountCard(
      approvalFixture({ canDecide: false })
    );
    expect(buttonByText(noRowPermission, "Approve")).toBeUndefined();
    expect(buttonByText(noRowPermission, "Deny")).toBeUndefined();

    const noPagePermission = await mountCard(approvalFixture(), {
      canApprove: false,
    });
    expect(buttonByText(noPagePermission, "Approve")).toBeUndefined();
    expect(buttonByText(noPagePermission, "Deny")).toBeUndefined();

    for (const status of [
      QualityAgentActionApprovalStatus.STALE,
      QualityAgentActionApprovalStatus.EXPIRED,
      QualityAgentActionApprovalStatus.DENIED,
      QualityAgentActionApprovalStatus.CANCELLED,
      QualityAgentActionApprovalStatus.FAILED,
      QualityAgentActionApprovalStatus.EXECUTED,
    ]) {
      const wrapper = await mountCard(approvalFixture({ status }));
      expect(
        buttonByText(wrapper, "Approve"),
        `status ${status}`
      ).toBeUndefined();
      expect(buttonByText(wrapper, "Deny"), `status ${status}`).toBeUndefined();
    }
  });

  it("marks the in-flight decision busy and disables both buttons", async () => {
    const wrapper = await mountCard(approvalFixture(), {
      busy: true,
      pendingDecision: "approve",
    });

    const approve = buttonByText(wrapper, "Approving");
    expect(approve).toBeDefined();
    expect(approve?.attributes("disabled")).toBeDefined();
    expect(approve?.attributes("aria-busy")).toBe("true");
    const deny = buttonByText(wrapper, "Deny");
    expect(deny?.attributes("disabled")).toBeDefined();
    expect(deny?.attributes("aria-busy")).toBeUndefined();
  });
});
