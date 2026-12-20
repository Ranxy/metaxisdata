import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { Select } from "@/components/ui/select";
import { i18n } from "@/locales";
import {
  QualityAgentConversationBindingStatus,
  QualityAgentGroupBindingSchema,
} from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  QualityAgentConversationKind,
  QualityAgentConversationSchema,
  ShareQualityAgentReportResponseSchema,
} from "@/types/proto-es/v1/quality_agent_im_service_pb";
import {
  type Report,
  ReportSchema,
  ReportShareCandidateSchema,
  ReportShareLinkSchema,
  ReportShareMemberType,
  ReportShareSchema,
  ReportSharingSchema,
} from "@/types/proto-es/v1/report_service_pb";
import ReportShareDialog from "./ReportShareDialog.vue";

const mocks = vi.hoisted(() => ({
  setReportSharing: vi.fn(),
  listReportShareCandidates: vi.fn(),
  createReportShareLink: vi.fn(),
  revokeReportShareLink: vi.fn(),
  getQualityAgent: vi.fn(),
  listQualityAgentConversations: vi.fn(),
  shareQualityAgentReport: vi.fn(),
}));

vi.mock("@/api/report", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/report")>()),
  setReportSharing: mocks.setReportSharing,
  listReportShareCandidates: mocks.listReportShareCandidates,
  createReportShareLink: mocks.createReportShareLink,
  revokeReportShareLink: mocks.revokeReportShareLink,
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
}));

vi.mock("@/api/quality-agent-im", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/quality-agent-im")>()),
  listQualityAgentConversations: mocks.listQualityAgentConversations,
  shareQualityAgentReport: mocks.shareQualityAgentReport,
}));

const REPORT_NAME = "workspaces/ws/reports/r1";

interface ShareFixture {
  member: string;
  memberType: ReportShareMemberType;
  displayName: string;
}

function report(
  shares: ShareFixture[] = [],
  workspaceVisible = false,
  publicLinks: {
    enabled: boolean;
    link?: { exists: boolean; fingerprint: string };
  } = {
    enabled: false,
  },
  agent = ""
): Report {
  return create(ReportSchema, {
    name: REPORT_NAME,
    title: "Weekly quality",
    agent,
    sharing: create(ReportSharingSchema, {
      shares: shares.map((share) => create(ReportShareSchema, share)),
      workspaceVisible,
      publicLinksEnabled: publicLinks.enabled,
      link:
        publicLinks.link === undefined
          ? undefined
          : create(ReportShareLinkSchema, publicLinks.link),
    }),
  });
}

function candidate(
  member: string,
  memberType: ReportShareMemberType,
  displayName: string
) {
  return create(ReportShareCandidateSchema, {
    member,
    memberType,
    displayName,
  });
}

const ADA: ShareFixture = {
  member: "users/1",
  memberType: ReportShareMemberType.USER,
  displayName: "Ada",
};
const ENGINEERING: ShareFixture = {
  member: "groups/eng@example.com",
  memberType: ReportShareMemberType.GROUP,
  displayName: "Engineering",
};

function mountDialog(target: Report = report(), open = true) {
  return mount(ReportShareDialog, {
    attachTo: document.body,
    props: { open, report: target },
    global: { plugins: [i18n] },
  });
}

function dialogButton(text: string): HTMLElement | undefined {
  return [
    ...document.body.querySelectorAll<HTMLElement>('[role="dialog"] button'),
  ].find((button) => button.textContent?.trim() === text);
}

function searchInput(): HTMLInputElement | null {
  return document.querySelector<HTMLInputElement>("#report-share-search");
}

function switchButton(): HTMLElement | null {
  return document.querySelector<HTMLElement>('[role="switch"]');
}

function dialogText(): string {
  return document.body.textContent ?? "";
}

beforeEach(() => {
  vi.clearAllMocks();
  document.body.innerHTML = "";
  i18n.global.locale.value = "en-US";
  mocks.listReportShareCandidates.mockResolvedValue([]);
  mocks.setReportSharing.mockResolvedValue(report());
  mocks.getQualityAgent.mockResolvedValue({
    viewerPermissions: { canApproveActionApprovals: true },
  });
  mocks.listQualityAgentConversations.mockResolvedValue([]);
});

describe("ReportShareDialog", () => {
  it("starts from the report's stored sharing", async () => {
    const wrapper = mountDialog(report([ADA, ENGINEERING], true));
    await flushPromises();

    const text = dialogText();
    expect(text).toContain("Ada");
    expect(text).toContain("Engineering");
    expect(text).toContain("User");
    expect(text).toContain("Group");
    // A user arrives as a display name; the directory never hands out an email.
    expect(text).not.toContain("eng@example.com");
    expect(switchButton()?.getAttribute("data-state")).toBe("checked");
    wrapper.unmount();
  });

  it("searches, selects a candidate, and saves the complete member list", async () => {
    const wrapper = mountDialog(report([ADA]));
    await flushPromises();

    vi.useFakeTimers();
    try {
      mocks.listReportShareCandidates.mockResolvedValue([
        // Already selected: the picker must not offer it again.
        candidate(ADA.member, ADA.memberType, ADA.displayName),
        candidate(ENGINEERING.member, ENGINEERING.memberType, "Engineering"),
      ]);

      const input = searchInput();
      expect(input).not.toBeNull();
      input!.value = "eng";
      input!.dispatchEvent(new Event("input"));
      await vi.advanceTimersByTimeAsync(250);
      await vi.advanceTimersByTimeAsync(0);

      expect(mocks.listReportShareCandidates).toHaveBeenLastCalledWith(
        expect.objectContaining({ query: "eng", pageSize: 20 })
      );

      const candidateRows = [
        ...document.body.querySelectorAll<HTMLElement>(
          '[role="dialog"] button'
        ),
      ].filter((row) => row.textContent?.includes("Engineering"));
      expect(candidateRows).toHaveLength(1);

      candidateRows[0].click();
      await nextTick();
      expect(dialogText()).toContain("Engineering");

      const saved = report([ADA, ENGINEERING], true);
      let resolveSave: (value: Report) => void = () => {};
      mocks.setReportSharing.mockImplementation(
        () =>
          new Promise<Report>((resolve) => {
            resolveSave = resolve;
          })
      );

      // The workspace switch toggles independently of the member list.
      switchButton()?.click();
      await nextTick();
      expect(switchButton()?.getAttribute("data-state")).toBe("checked");

      dialogButton("Save")?.click();
      await nextTick();

      // Saving disables the dialog's actions until the server answers.
      expect(dialogButton("Saving…")?.hasAttribute("disabled")).toBe(true);

      resolveSave(saved);
      await vi.advanceTimersByTimeAsync(0);

      expect(mocks.setReportSharing).toHaveBeenCalledWith({
        report: REPORT_NAME,
        members: [ADA.member, ENGINEERING.member],
        workspaceVisible: true,
      });
      expect(wrapper.emitted("saved")).toEqual([[saved]]);
      expect(wrapper.emitted("update:open")).toEqual([[false]]);
    } finally {
      vi.useRealTimers();
      wrapper.unmount();
    }
  });

  it("removes a selected member from the chips and the next write", async () => {
    const wrapper = mountDialog(report([ADA, ENGINEERING]));
    await flushPromises();

    vi.useFakeTimers();
    try {
      const remove = document.body.querySelector<HTMLElement>(
        '[aria-label="Remove Ada"]'
      );
      expect(remove).not.toBeNull();
      remove!.click();
      await nextTick();
      expect(dialogText()).not.toContain("Ada");

      mocks.setReportSharing.mockResolvedValue(report([ENGINEERING]));
      dialogButton("Save")?.click();
      await vi.advanceTimersByTimeAsync(0);

      expect(mocks.setReportSharing).toHaveBeenCalledWith({
        report: REPORT_NAME,
        members: [ENGINEERING.member],
        workspaceVisible: false,
      });
      wrapper.unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it("starts a fresh search the next time it opens", async () => {
    const wrapper = mountDialog(report([ADA]));
    await flushPromises();

    vi.useFakeTimers();
    try {
      const input = searchInput();
      input!.value = "eng";
      input!.dispatchEvent(new Event("input"));
      // The input's model update reaches the handler on the next tick.
      await nextTick();
      // Closing inside the debounce window must cancel the pending term instead
      // of letting it replace the next open's candidates.
      await wrapper.setProps({ open: false });
      mocks.listReportShareCandidates.mockClear();
      await vi.advanceTimersByTimeAsync(250);
      expect(mocks.listReportShareCandidates).not.toHaveBeenCalled();

      await wrapper.setProps({ open: true });
      await vi.advanceTimersByTimeAsync(0);

      expect(searchInput()?.value).toBe("");
      expect(mocks.listReportShareCandidates).toHaveBeenCalledTimes(1);
      expect(mocks.listReportShareCandidates).toHaveBeenCalledWith(
        expect.objectContaining({ query: "" })
      );
    } finally {
      vi.useRealTimers();
      wrapper.unmount();
    }
  });

  it("shows a save failure in place and stays open", async () => {
    mocks.setReportSharing.mockRejectedValue(
      new ConnectError("not allowed", Code.PermissionDenied)
    );
    const wrapper = mountDialog(report([ADA]));
    await flushPromises();

    dialogButton("Save")?.click();
    await flushPromises();

    expect(dialogText()).toContain("Sharing could not be saved.");
    expect(wrapper.emitted("saved")).toBeUndefined();
    expect(wrapper.emitted("update:open")).toBeUndefined();
    wrapper.unmount();
  });
});

// The public link is a separate capability from the member list: it is created,
// shown exactly once, rotated and revoked through its own calls, and it hides
// entirely while the workspace switch is off.
describe("ReportShareDialog public link", () => {
  it("explains that public links are off instead of offering one", async () => {
    const wrapper = mountDialog(report());
    await flushPromises();

    expect(dialogText()).toContain("Public links are turned off");
    expect(dialogButton("Create link")).toBeUndefined();
    wrapper.unmount();
  });

  it("creates a link and shows the full URL exactly once", async () => {
    const created = report([], false, {
      enabled: true,
      link: { exists: true, fingerprint: "abcdef" },
    });
    mocks.createReportShareLink.mockResolvedValue({
      token: "7fJt0Q",
      report: created,
    });
    const wrapper = mountDialog(report([], false, { enabled: true }));
    await flushPromises();

    dialogButton("Create link")?.click();
    await flushPromises();

    expect(mocks.createReportShareLink).toHaveBeenCalledWith({
      report: REPORT_NAME,
      expiresAt: undefined,
    });
    const url = document.body.querySelector<HTMLInputElement>(
      '[role="dialog"] input[readonly]'
    );
    expect(url).not.toBeNull();
    expect(url!.value).toContain("/share/7fJt0Q");
    expect(dialogText()).toContain("shown only once");
    // A link write refreshes the host's report state but must not close the
    // dialog: the URL is the only place the token is ever visible.
    expect(wrapper.emitted("report-changed")).toEqual([[created]]);
    expect(wrapper.emitted("saved")).toBeUndefined();
    wrapper.unmount();
  });

  it("revokes the live link and returns the report's new state", async () => {
    const revoked = report([], false, {
      enabled: true,
      link: { exists: false, fingerprint: "abcdef" },
    });
    mocks.revokeReportShareLink.mockResolvedValue(revoked);
    const wrapper = mountDialog(
      report([], false, {
        enabled: true,
        link: { exists: true, fingerprint: "abcdef" },
      })
    );
    await flushPromises();

    dialogButton("Revoke")?.click();
    await flushPromises();

    expect(mocks.revokeReportShareLink).toHaveBeenCalledWith(REPORT_NAME);
    expect(wrapper.emitted("report-changed")).toEqual([[revoked]]);
    expect(wrapper.emitted("saved")).toBeUndefined();
    wrapper.unmount();
  });
});

describe("ReportShareDialog group share", () => {
  const AGENT = "workspaces/ws/qualityAgents/agent-1";
  const GROUP = `${AGENT}/conversations/conv-1`;

  function groupConversation(
    id: string,
    title: string,
    status: QualityAgentConversationBindingStatus
  ) {
    return create(QualityAgentConversationSchema, {
      name: `${AGENT}/conversations/${id}`,
      agent: AGENT,
      kind: QualityAgentConversationKind.GROUP,
      title,
      binding: create(QualityAgentGroupBindingSchema, {
        name: `${AGENT}/groupBindings/${id}`,
        status,
      }),
    });
  }

  function agentReport(): Report {
    return report([], false, { enabled: false }, AGENT);
  }

  it("shares an agent report to an active group chat and shows the returned link", async () => {
    mocks.listQualityAgentConversations.mockResolvedValue([
      groupConversation(
        "conv-1",
        "Orders room",
        QualityAgentConversationBindingStatus.ACTIVE
      ),
      groupConversation(
        "conv-2",
        "Pending room",
        QualityAgentConversationBindingStatus.PENDING
      ),
      create(QualityAgentConversationSchema, {
        name: `${AGENT}/conversations/conv-dm`,
        agent: AGENT,
        kind: QualityAgentConversationKind.OWNER_DM,
      }),
    ]);
    mocks.shareQualityAgentReport.mockResolvedValue(
      create(ShareQualityAgentReportResponseSchema, {
        report: REPORT_NAME,
        conversation: GROUP,
        roomMessage: `${GROUP}/roomMessages/m-1`,
        link: "https://metaxis.example.com/reports/ws/r1",
      })
    );
    const wrapper = mountDialog(agentReport());
    await flushPromises();

    expect(mocks.listQualityAgentConversations).toHaveBeenCalledWith(AGENT);
    expect(dialogText()).toContain("Share to group chat");
    const select = wrapper.findAllComponents(Select)[0];
    expect(select).toBeDefined();
    select?.vm.$emit("update:modelValue", GROUP);
    await nextTick();

    dialogButton("Share to group")?.click();
    await flushPromises();

    expect(mocks.shareQualityAgentReport).toHaveBeenCalledWith(
      REPORT_NAME,
      GROUP
    );
    expect(dialogText()).toContain("Shared to group chat");
    expect(dialogText()).toContain("The summary was posted to Orders room.");
    const link = document.body.querySelector<HTMLAnchorElement>(
      '[role="dialog"] a[target="_blank"]'
    );
    expect(link?.getAttribute("href")).toBe(
      "https://metaxis.example.com/reports/ws/r1"
    );
    wrapper.unmount();
  });

  it("hides the group share for a report that does not belong to an agent", async () => {
    const wrapper = mountDialog(report());
    await flushPromises();

    expect(dialogText()).not.toContain("Share to group chat");
    expect(mocks.listQualityAgentConversations).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("explains when the agent has no active group chat", async () => {
    mocks.listQualityAgentConversations.mockResolvedValue([
      groupConversation(
        "conv-2",
        "Pending room",
        QualityAgentConversationBindingStatus.PENDING
      ),
    ]);
    const wrapper = mountDialog(agentReport());
    await flushPromises();

    expect(dialogText()).toContain(
      "This agent has no active group chat to share to."
    );
    expect(dialogButton("Share to group")).toBeUndefined();
    wrapper.unmount();
  });

  it("hides the group share when the viewer cannot share the agent's reports", async () => {
    mocks.getQualityAgent.mockResolvedValue({
      viewerPermissions: { canApproveActionApprovals: false },
    });
    const wrapper = mountDialog(agentReport());
    await flushPromises();

    expect(dialogText()).not.toContain("Share to group chat");
    expect(mocks.listQualityAgentConversations).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("explains when the agent's group chats cannot be loaded", async () => {
    mocks.listQualityAgentConversations.mockRejectedValue(new Error("boom"));
    const wrapper = mountDialog(agentReport());
    await flushPromises();

    expect(dialogText()).toContain(
      "The agent's group chats could not be loaded."
    );
    expect(dialogButton("Share to group")).toBeUndefined();
    wrapper.unmount();
  });

  it("shows the group-share error when the agent permission read fails", async () => {
    mocks.getQualityAgent.mockRejectedValue(new Error("boom"));
    const wrapper = mountDialog(agentReport());
    await flushPromises();

    expect(dialogText()).toContain(
      "The agent's group chats could not be loaded."
    );
    expect(mocks.listQualityAgentConversations).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("shows a non-http link as plain text instead of an anchor", async () => {
    mocks.listQualityAgentConversations.mockResolvedValue([
      groupConversation(
        "conv-1",
        "Orders room",
        QualityAgentConversationBindingStatus.ACTIVE
      ),
    ]);
    mocks.shareQualityAgentReport.mockResolvedValue(
      create(ShareQualityAgentReportResponseSchema, {
        report: REPORT_NAME,
        conversation: GROUP,
        roomMessage: `${GROUP}/roomMessages/m-1`,
        link: "javascript:alert(1)",
      })
    );
    const wrapper = mountDialog(agentReport());
    await flushPromises();

    const select = wrapper.findAllComponents(Select)[0];
    select?.vm.$emit("update:modelValue", GROUP);
    await nextTick();
    dialogButton("Share to group")?.click();
    await flushPromises();

    expect(
      document.body.querySelector('[role="dialog"] a[target="_blank"]')
    ).toBeNull();
    expect(dialogText()).toContain("javascript:alert(1)");
    wrapper.unmount();
  });

  it("shows a group-share failure in place and keeps the dialog open", async () => {
    mocks.listQualityAgentConversations.mockResolvedValue([
      groupConversation(
        "conv-1",
        "Orders room",
        QualityAgentConversationBindingStatus.ACTIVE
      ),
    ]);
    mocks.shareQualityAgentReport.mockRejectedValue(new Error("boom"));
    const wrapper = mountDialog(agentReport());
    await flushPromises();

    const select = wrapper.findAllComponents(Select)[0];
    select?.vm.$emit("update:modelValue", GROUP);
    await nextTick();
    dialogButton("Share to group")?.click();
    await flushPromises();

    expect(dialogText()).toContain(
      "The report could not be shared to the group."
    );
    expect(wrapper.emitted("update:open")).toBeUndefined();
    wrapper.unmount();
  });
});
