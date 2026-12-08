import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { flushPromises, mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import { i18n } from "@/locales";
import {
  type QualityAgentCase,
  QualityAgentCaseSchema,
  QualityAgentCaseState,
  QualityAgentCheckRefSchema,
  QualityTargetPathSchema,
  QualityTargetSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import QualityAgentCaseStory from "./QualityAgentCaseStory.vue";

const listQualityAgentCaseActions = vi.fn();

vi.mock("@/api/data-quality", () => ({
  listQualityAgentCaseActions: (...args: unknown[]) =>
    listQualityAgentCaseActions(...args),
}));

function caseFixture(
  overrides: Record<string, unknown> = {}
): QualityAgentCase {
  return create(QualityAgentCaseSchema, {
    name: "workspaces/ws/qualityAgentCases/c35",
    agent: "workspaces/ws/qualityAgents/a1",
    target: create(QualityTargetSchema, {
      metaGuid: "test-pg-1;gug;public;product_audit_log",
      path: create(QualityTargetPathSchema, {
        instance: "test-pg-1",
        database: "gug",
        schema: "public",
        object: "product_audit_log",
      }),
    }),
    checkRef: create(QualityAgentCheckRefSchema, {
      number: 3501n,
      title: "performed_at must be recent and not in the future",
      rule: "workspaces/ws/qualityRules/r460",
      path: create(QualityTargetPathSchema, {
        instance: "test-pg-1",
        database: "gug",
        schema: "public",
        object: "product_audit_log",
      }),
    }),
    class: "CONFIG_UNSUPPORTED",
    state: QualityAgentCaseState.ESCALATED,
    attempts: 0,
    maxAttempts: 2,
    summary:
      'check "performed_at must be recent and not in the future" (#3501): the check asks for something the target cannot do',
    resolution:
      "the agent paused the check because it cannot run; a person decides whether to resume, archive or replace it",
    createTime: timestampFromDate(new Date("2026-11-26T10:26:00Z")),
    updateTime: timestampFromDate(new Date("2026-11-26T12:01:00Z")),
    ...overrides,
  } as never);
}

function mountStory(openCase: QualityAgentCase) {
  return mount(QualityAgentCaseStory, {
    props: { agentName: "workspaces/ws/qualityAgents/a1", openCase },
    global: {
      plugins: [i18n],
      stubs: {
        RouterLink: {
          name: "RouterLink",
          props: ["to"],
          template: "<a><slot /></a>",
        },
      },
    },
  });
}

describe("QualityAgentCaseStory", () => {
  it("tells the work item's story from its check number to its outcome", async () => {
    listQualityAgentCaseActions.mockResolvedValue({
      actions: [],
      nextPageToken: "",
    });

    const wrapper = mountStory(caseFixture());
    await flushPromises();

    const text = wrapper.text();
    expect(text).toContain("#3501");
    expect(text).toContain("performed_at must be recent and not in the future");
    expect(text).toContain("the check asks for something the target cannot do");
    expect(text).toContain("the agent paused the check because it cannot run");
    expect(text).toContain("Escalated");
    expect(text).toContain("test-pg-1 · gug");
    expect(text).toContain("public.product_audit_log");
    expect(text).toContain("Open the check");

    // The timeline is the story: it must read this work item, not every write the agent made.
    expect(listQualityAgentCaseActions).toHaveBeenCalledWith(
      "workspaces/ws/qualityAgents/a1",
      expect.objectContaining({
        caseName: "workspaces/ws/qualityAgentCases/c35",
      })
    );
  });

  it("opens the check it names and the run it planned", async () => {
    listQualityAgentCaseActions.mockResolvedValue({
      actions: [],
      nextPageToken: "",
    });

    const wrapper = mountStory(
      caseFixture({ execution: "workspaces/ws/qualityExecutions/4577" })
    );
    await flushPromises();

    const links = wrapper.findAllComponents({ name: "RouterLink" });
    expect(links[0]?.props("to")).toEqual({
      name: "DataQualityRuleRedirect",
      params: {
        ruleId: ["workspaces", "ws", "qualityRules", "r460"],
      },
    });
    expect(links[1]?.props("to")).toEqual({
      name: "DataQualityExecutionDetail",
      params: {
        executionId: ["workspaces", "ws", "qualityExecutions", "4577"],
      },
    });
  });

  it("says the outcome is still open and hides a deleted check's identity", async () => {
    listQualityAgentCaseActions.mockResolvedValue({
      actions: [],
      nextPageToken: "",
    });

    const wrapper = mountStory(
      caseFixture({
        checkRef: undefined,
        resolution: "",
        state: QualityAgentCaseState.ACTED,
      })
    );
    await flushPromises();

    const text = wrapper.text();
    expect(text).toContain("this work item is still in progress");
    // The check is gone, so there is no citation chip and nothing to open; the header
    // falls back to the neutral title instead of inventing an identity.
    expect(text).toContain("Check unavailable");
    expect(text).not.toContain("Open the check");
    expect(wrapper.findAllComponents({ name: "RouterLink" })).toHaveLength(0);
  });
});
