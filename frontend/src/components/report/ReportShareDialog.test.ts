import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { i18n } from "@/locales";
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
}));

vi.mock("@/api/report", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/report")>()),
  setReportSharing: mocks.setReportSharing,
  listReportShareCandidates: mocks.listReportShareCandidates,
  createReportShareLink: mocks.createReportShareLink,
  revokeReportShareLink: mocks.revokeReportShareLink,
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
  }
): Report {
  return create(ReportSchema, {
    name: REPORT_NAME,
    title: "Weekly quality",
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
