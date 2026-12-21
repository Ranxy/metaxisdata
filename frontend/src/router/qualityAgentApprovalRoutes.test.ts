import { describe, expect, it } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import router from "@/router";

// The approval pages are reached by literal product URLs, including the Feishu
// card links and notification deep links, so resolve those URLs against the
// patterns the application actually ships rather than a copied path in a page
// test.
const APPROVAL_ROUTES = ["QualityAgentApprovals", "QualityAgentApproval"];
const Dummy = { render: () => null };

const approvalRouter = createRouter({
  history: createMemoryHistory(),
  routes: router
    .getRoutes()
    .filter((record) => APPROVAL_ROUTES.includes(String(record.name)))
    .map((record) => ({
      path: record.path,
      name: record.name,
      component: Dummy,
    })),
});

describe("quality agent approval routes", () => {
  it("resolves the approvals list path with its params", async () => {
    await approvalRouter.push("/data-quality/agents/ws/agent-1/approvals");

    const route = approvalRouter.currentRoute.value;
    expect(route.name).toBe("QualityAgentApprovals");
    expect(route.params).toMatchObject({ workspace: "ws", agentId: "agent-1" });
  });

  it("resolves one approval's product path with its params", async () => {
    await approvalRouter.push("/data-quality/agents/ws/agent-1/approvals/ap-1");

    const route = approvalRouter.currentRoute.value;
    expect(route.name).toBe("QualityAgentApproval");
    expect(route.params).toMatchObject({
      workspace: "ws",
      agentId: "agent-1",
      approvalId: "ap-1",
    });
  });
});
