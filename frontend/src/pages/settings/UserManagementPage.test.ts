import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  type ImAccount,
  ImAccountLinkMethod,
  ImAccountSchema,
  ImAccountStatus,
  type ImIdentityConflict,
  ImIdentityConflictKind,
  ImIdentityConflictSchema,
  ImProvider,
} from "@/types/proto-es/v1/im_account_service_pb";
import { UserSchema, UserType } from "@/types/proto-es/v1/user_service_pb";
import UserManagementPage from "./UserManagementPage.vue";

const mocks = vi.hoisted(() => ({
  listAllUsers: vi.fn(),
  createUser: vi.fn(),
  updateUser: vi.fn(),
  deleteUser: vi.fn(),
  undeleteUser: vi.fn(),
  listImAccounts: vi.fn(),
  unlinkImAccount: vi.fn(),
  listImIdentityConflictsPage: vi.fn(),
}));

vi.mock("@/api/user", () => ({
  listAllUsers: mocks.listAllUsers,
  createUser: mocks.createUser,
  updateUser: mocks.updateUser,
  deleteUser: mocks.deleteUser,
  undeleteUser: mocks.undeleteUser,
}));
vi.mock("@/api/im-account", () => ({
  listImAccounts: mocks.listImAccounts,
  unlinkImAccount: mocks.unlinkImAccount,
  listImIdentityConflictsPage: mocks.listImIdentityConflictsPage,
}));
vi.mock("@/lib/notify", () => ({
  notify: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
}));

const LAST_LOGIN = timestampFromDate(new Date("2026-12-20T12:00:00Z"));

function user(overrides: {
  name: string;
  email: string;
  title: string;
  state?: State;
  userType?: UserType;
  lastLogin?: boolean;
}) {
  return create(UserSchema, {
    name: overrides.name,
    email: overrides.email,
    title: overrides.title,
    state: overrides.state ?? State.ACTIVE,
    userType: overrides.userType ?? UserType.END_USER,
    profile: overrides.lastLogin ? { lastLoginTime: LAST_LOGIN } : undefined,
  });
}

function linkedAccount(
  overrides: Partial<Omit<ImAccount, "$typeName" | "$unknown">> = {}
): ImAccount {
  return create(ImAccountSchema, {
    name: "users/2/imAccounts/acct-1",
    provider: ImProvider.FEISHU,
    displayName: "E2E ETL runner",
    linkMethod: ImAccountLinkMethod.DM_CODE,
    status: ImAccountStatus.ACTIVE,
    linkedAt: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
    ...overrides,
  });
}

function conflict(
  overrides: Partial<Omit<ImIdentityConflict, "$typeName" | "$unknown">> = {}
): ImIdentityConflict {
  return create(ImIdentityConflictSchema, {
    kind: ImIdentityConflictKind.MIGRATION_CROSS_PRINCIPAL,
    channel: "workspaces/ws/qualityAgentChannels/ch-1",
    principal: "users/2",
    legacyIdentity: "legacy-1",
    tenantKey: "tenant-a",
    unionId: "on_union_1",
    reason: "migration_cross_principal",
    createTime: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
    ...overrides,
  });
}

function dialogButton(text: string): HTMLButtonElement | undefined {
  const dialogs = document.querySelectorAll('[role="dialog"]');
  const dialog = dialogs[dialogs.length - 1];
  return Array.from(dialog?.querySelectorAll("button") ?? []).find(
    (button) => button.textContent?.trim() === text
  ) as HTMLButtonElement | undefined;
}

async function mountPage(options: { permissions?: string[] } = {}) {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/1",
    email: "admin@example.com",
    permissions: options.permissions ?? [
      "metaxisdata.users.list",
      "metaxisdata.users.update",
    ],
  });
  const wrapper = mount(UserManagementPage, {
    global: { plugins: [i18n, pinia] },
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
  mocks.listImAccounts.mockResolvedValue({
    imAccounts: [],
    availableProviders: [],
  });
  mocks.unlinkImAccount.mockResolvedValue(undefined);
  mocks.listImIdentityConflictsPage.mockResolvedValue({
    conflicts: [],
    nextPageToken: "",
  });
  mocks.listAllUsers.mockResolvedValue([
    user({
      name: "users/1",
      email: "admin@example.com",
      title: "admin",
    }),
    user({
      name: "users/2",
      email: "e2e-etl@example.com",
      title: "E2E ETL runner",
      lastLogin: true,
    }),
    user({
      name: "users/3",
      email: "agent-xp0nmkumrrmd@agents.metaxisdata.local",
      title: "rei",
      state: State.DELETED,
      userType: UserType.SERVICE_ACCOUNT,
    }),
  ]);
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("UserManagementPage", () => {
  it("describes the page, names row actions, and keeps disabled placeholders accessible", async () => {
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      "People who can sign in to this workspace"
    );
    expect(
      wrapper.find('button[aria-label="Edit e2e-etl@example.com"]').exists()
    ).toBe(true);
    expect(
      wrapper.find('button[aria-label="Delete e2e-etl@example.com"]').exists()
    ).toBe(true);
    expect(
      wrapper
        .find('button[disabled][aria-label="Cannot delete yourself"]')
        .exists()
    ).toBe(true);
  });

  it("shows Last Login as a date with the exact timestamp in the title", async () => {
    const wrapper = await mountPage();
    const row = wrapper
      .findAll("tbody tr")
      .find((candidate) => candidate.text().includes("e2e-etl@example.com"));
    const cells = row?.findAll("td") ?? [];
    const lastLogin = cells[cells.length - 2];

    expect(lastLogin.text()).toBe("12/20/2026");
    expect(lastLogin.attributes("title")).toMatch(
      /^12\/20\/2026, \d{2}:\d{2}:\d{2}$/
    );
  });

  it("offers a matching-empty state with a Clear search action", async () => {
    const wrapper = await mountPage();
    const search = wrapper.find('input[type="text"]');
    await search.setValue("zzzz-no-match");
    await flushPromises();

    expect(wrapper.text()).toContain("No users match your search");
    expect(wrapper.text()).toContain(
      "Try a different email or name, or clear the search."
    );

    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Clear search")
      ?.trigger("click");
    await flushPromises();

    expect((search.element as HTMLInputElement).value).toBe("");
    expect(wrapper.findAll("tbody tr").length).toBe(2);
  });

  it("names the recycle-bin Restore action after the deleted account", async () => {
    const wrapper = await mountPage();
    await wrapper
      .findAll("button")
      .find((button) => button.text().includes("Recycle Bin"))
      ?.trigger("click");
    await flushPromises();

    expect(
      wrapper
        .find(
          'button[aria-label="Restore agent-xp0nmkumrrmd@agents.metaxisdata.local"]'
        )
        .exists()
    ).toBe(true);
  });

  it("lists and unlinks a user's linked IM accounts in the edit dialog with a required reason", async () => {
    mocks.listImAccounts.mockResolvedValueOnce({
      imAccounts: [linkedAccount()],
      availableProviders: [],
    });
    const wrapper = await mountPage();

    await wrapper
      .find('button[aria-label="Edit e2e-etl@example.com"]')
      .trigger("click");
    await flushPromises();

    expect(mocks.listImAccounts).toHaveBeenCalledWith("users/2");
    expect(document.body.textContent).toContain("Linked IM accounts");
    expect(document.body.textContent).toContain("Feishu");
    expect(document.body.textContent).toContain("E2E ETL runner");

    dialogButton("Unlink")?.click();
    await flushPromises();
    expect(document.body.textContent).toContain(
      "Unlink this user's Feishu account?"
    );

    dialogButton("Unlink")?.click();
    await flushPromises();
    expect(mocks.unlinkImAccount).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain("Enter a reason.");

    const textarea = document.querySelector(
      '[role="dialog"] textarea'
    ) as HTMLTextAreaElement;
    textarea.value = "person left";
    textarea.dispatchEvent(new Event("input"));
    await nextTick();
    dialogButton("Unlink")?.click();
    await flushPromises();

    expect(mocks.unlinkImAccount).toHaveBeenCalledWith(
      "users/2/imAccounts/acct-1",
      "person left"
    );
    expect(mocks.listImAccounts).toHaveBeenCalledTimes(2);
  });

  it("hides the admin IM-account surfaces without users.update", async () => {
    const wrapper = await mountPage({
      permissions: ["metaxisdata.users.list"],
    });

    expect(wrapper.text()).not.toContain("IM identity conflicts");
    await wrapper
      .find('button[aria-label="Edit e2e-etl@example.com"]')
      .trigger("click");
    await flushPromises();

    expect(mocks.listImAccounts).not.toHaveBeenCalled();
    expect(document.body.textContent).not.toContain("Linked IM accounts");
  });

  it("lists legacy and runtime identity conflicts with migration details only on migration rows", async () => {
    const runtime = conflict({
      kind: ImIdentityConflictKind.ALIAS_STABLE_MISMATCH,
      legacyIdentity: "",
      tenantKey: "",
      unionId: "",
      reason: "alias_stable_mismatch",
      channel: "workspaces/ws/qualityAgentChannels/ch-2",
    });
    mocks.listImIdentityConflictsPage.mockResolvedValueOnce({
      conflicts: [conflict(), runtime],
      nextPageToken: "",
    });
    const wrapper = await mountPage();

    await wrapper
      .findAll("button")
      .find((button) => button.text().includes("IM identity conflicts"))
      ?.trigger("click");
    await flushPromises();

    expect(mocks.listImIdentityConflictsPage).toHaveBeenCalledWith(
      expect.objectContaining({ pageSize: 50, pageToken: "" })
    );
    const text = wrapper.text();
    expect(text).toContain("Migration conflict (shared IM account)");
    expect(text).toContain("Legacy link shared by several users");
    expect(text).toContain("legacy-1");
    expect(text).toContain("tenant-a");
    expect(text).toContain("on_union_1");
    expect(text).toContain("Alias / account mismatch");
    expect(text).toContain("Alias and stable account disagree");
    expect(text).toContain("E2E ETL runner");
    expect(text.match(/tenant-a/g)).toHaveLength(1);
  });
});
