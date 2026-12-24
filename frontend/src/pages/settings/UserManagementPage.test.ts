import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  ExternalIdentityConflictKind as ConflictKind,
  type ExternalAccount,
  ExternalAccountSchema,
  ExternalAccountStatus,
  type ExternalIdentityConflict,
  ExternalIdentityConflictKind,
  ExternalIdentityConflictSchema,
  ExternalLoginSource,
  ExternalProvider,
  ExternalRecognitionSource,
} from "@/types/proto-es/v1/external_account_service_pb";
import { UserSchema, UserType } from "@/types/proto-es/v1/user_service_pb";
import UserManagementPage from "./UserManagementPage.vue";

const mocks = vi.hoisted(() => ({
  listAllUsers: vi.fn(),
  createUser: vi.fn(),
  updateUser: vi.fn(),
  deleteUser: vi.fn(),
  undeleteUser: vi.fn(),
  listExternalAccounts: vi.fn(),
  updateExternalAccount: vi.fn(),
  deleteExternalAccount: vi.fn(),
  listExternalIdentityConflictsPage: vi.fn(),
  listIdentityProviders: vi.fn(),
}));

vi.mock("@/api/user", () => ({
  listAllUsers: mocks.listAllUsers,
  createUser: mocks.createUser,
  updateUser: mocks.updateUser,
  deleteUser: mocks.deleteUser,
  undeleteUser: mocks.undeleteUser,
}));
vi.mock("@/api/external-account", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/external-account")>()),
  listExternalAccounts: mocks.listExternalAccounts,
  updateExternalAccount: mocks.updateExternalAccount,
  deleteExternalAccount: mocks.deleteExternalAccount,
  listExternalIdentityConflictsPage: mocks.listExternalIdentityConflictsPage,
}));
vi.mock("@/api/identity-provider", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/identity-provider")>()),
  listIdentityProviders: mocks.listIdentityProviders,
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
  emailGenerated?: boolean;
  passwordSet?: boolean;
}) {
  return create(UserSchema, {
    name: overrides.name,
    email: overrides.email,
    title: overrides.title,
    state: overrides.state ?? State.ACTIVE,
    userType: overrides.userType ?? UserType.END_USER,
    emailGenerated: overrides.emailGenerated ?? false,
    passwordSet: overrides.passwordSet ?? true,
    profile: overrides.lastLogin ? { lastLoginTime: LAST_LOGIN } : undefined,
  });
}

function linkedAccount(
  overrides: Partial<Omit<ExternalAccount, "$typeName" | "$unknown">> = {}
): ExternalAccount {
  return create(ExternalAccountSchema, {
    name: "users/2/externalAccounts/acct-1",
    provider: ExternalProvider.FEISHU,
    displayName: "E2E ETL runner",
    status: ExternalAccountStatus.ACTIVE,
    loginEnabled: true,
    recognitionEnabled: true,
    loginSource: ExternalLoginSource.OAUTH_LOGIN,
    recognitionSource: ExternalRecognitionSource.OAUTH_LOGIN,
    linkedAt: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
    ...overrides,
  });
}

function conflict(
  overrides: Partial<
    Omit<ExternalIdentityConflict, "$typeName" | "$unknown">
  > = {}
): ExternalIdentityConflict {
  return create(ExternalIdentityConflictSchema, {
    kind: ExternalIdentityConflictKind.ALIAS_STABLE_MISMATCH,
    channel: "workspaces/ws/qualityAgentChannels/ch-1",
    principal: "users/2",
    aliasKind: "open_id",
    reason: "alias_stable_mismatch",
    occurrences: 3,
    firstSeenAt: timestampFromDate(new Date("2026-12-19T10:00:00Z")),
    lastSeenAt: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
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

async function mountPage(
  options: {
    permissions?: string[];
    self?: {
      name: string;
      email: string;
      title?: string;
      emailGenerated?: boolean;
      passwordSet?: boolean;
    };
  } = {}
) {
  const pinia = createPinia();
  setActivePinia(pinia);
  const self = options.self;
  useAuthStore().user = create(UserSchema, {
    name: self?.name ?? "users/1",
    email: self?.email ?? "admin@example.com",
    title: self?.title ?? "admin",
    emailGenerated: self?.emailGenerated ?? false,
    passwordSet: self?.passwordSet ?? true,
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
  vi.resetAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
  mocks.listExternalAccounts.mockResolvedValue({
    externalAccounts: [],
    linkableProviders: [],
  });
  mocks.deleteExternalAccount.mockResolvedValue(undefined);
  mocks.updateUser.mockResolvedValue(undefined);
  mocks.listExternalIdentityConflictsPage.mockResolvedValue({
    conflicts: [],
    nextPageToken: "",
  });
  mocks.listIdentityProviders.mockResolvedValue([]);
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
    user({
      name: "users/4",
      email: "oauth-feishu-abc@users.metaxisdata.invalid",
      title: "Ada",
      emailGenerated: true,
      passwordSet: false,
    }),
  ]);
});

afterEach(() => {
  document.body.innerHTML = "";
});

function setInput(selector: string, value: string) {
  const element = document.querySelector(selector) as HTMLInputElement;
  Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    "value"
  )?.set?.call(element, value);
  element.dispatchEvent(new Event("input", { bubbles: true }));
}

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

  it("marks an OAuth-generated address in the table and explains it in the edit form", async () => {
    const wrapper = await mountPage();
    const generatedRow = wrapper
      .findAll("tbody tr")
      .find((candidate) =>
        candidate.text().includes("oauth-feishu-abc@users.metaxisdata.invalid")
      );
    expect(generatedRow?.text()).toContain("Auto-generated");

    await wrapper
      .find(
        'button[aria-label="Edit oauth-feishu-abc@users.metaxisdata.invalid"]'
      )
      .trigger("click");
    await flushPromises();

    expect(document.body.textContent).toContain(
      "This address was generated for an OAuth account. Replace it with a real address when convenient."
    );
  });

  it("lets a user replace their own generated address and set a first password without users.update", async () => {
    const wrapper = await mountPage({
      permissions: ["metaxisdata.users.list"],
      self: {
        name: "users/4",
        email: "oauth-feishu-abc@users.metaxisdata.invalid",
        title: "Ada",
        emailGenerated: true,
        passwordSet: false,
      },
    });

    await wrapper
      .find(
        'button[aria-label="Edit oauth-feishu-abc@users.metaxisdata.invalid"]'
      )
      .trigger("click");
    await flushPromises();

    const email = document.querySelector(
      '[role="dialog"] input[type="email"]'
    ) as HTMLInputElement;
    expect(email.disabled).toBe(false);
    // No password exists yet: there is no current password to prove.
    expect(
      document.querySelectorAll('[role="dialog"] input[type="password"]')
    ).toHaveLength(1);

    setInput('[role="dialog"] input[type="email"]', "ada@real.example.com");
    setInput('[role="dialog"] input[type="password"]', "newpassword123");
    await flushPromises();
    dialogButton("Save")?.click();
    await flushPromises();

    expect(mocks.updateUser).toHaveBeenCalledTimes(1);
    const [userData, fields, currentPassword] = mocks.updateUser.mock
      .calls[0] as [Record<string, unknown>, string[], string | undefined];
    expect(fields).toEqual(expect.arrayContaining(["email", "password"]));
    expect(userData.email).toBe("ada@real.example.com");
    expect(userData.password).toBe("newpassword123");
    expect(currentPassword).toBeUndefined();
  });

  it("still requires the current password when the account already has one", async () => {
    const wrapper = await mountPage();

    await wrapper
      .find('button[aria-label="Edit admin@example.com"]')
      .trigger("click");
    await flushPromises();

    expect(
      document.querySelectorAll('[role="dialog"] input[type="password"]')
    ).toHaveLength(2);
    const passwordInputs = document.querySelectorAll(
      '[role="dialog"] input[type="password"]'
    );
    const newPassword = passwordInputs[
      passwordInputs.length - 1
    ] as HTMLInputElement;
    Object.getOwnPropertyDescriptor(
      HTMLInputElement.prototype,
      "value"
    )?.set?.call(newPassword, "newpassword123");
    newPassword.dispatchEvent(new Event("input", { bubbles: true }));
    await flushPromises();

    dialogButton("Save")?.click();
    await flushPromises();

    expect(document.body.textContent).toContain(
      "Enter your current password to change it"
    );
    expect(mocks.updateUser).not.toHaveBeenCalled();
  });

  it("locks the email field for a non-generated address without users.update", async () => {
    const wrapper = await mountPage({
      permissions: ["metaxisdata.users.list"],
    });

    await wrapper
      .find('button[aria-label="Edit admin@example.com"]')
      .trigger("click");
    await flushPromises();

    const email = document.querySelector(
      '[role="dialog"] input[type="email"]'
    ) as HTMLInputElement;
    expect(email.disabled).toBe(true);
    expect(document.body.textContent).toContain(
      "Only a workspace admin can change an email address"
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
    expect(wrapper.findAll("tbody tr").length).toBe(3);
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

  it("lists and deletes a user's external account from the edit dialog", async () => {
    mocks.listExternalAccounts
      .mockResolvedValueOnce({
        externalAccounts: [linkedAccount()],
        linkableProviders: [ExternalProvider.FEISHU],
      })
      .mockResolvedValue({
        externalAccounts: [],
        linkableProviders: [ExternalProvider.FEISHU],
      });
    const wrapper = await mountPage();

    await wrapper
      .find('button[aria-label="Edit e2e-etl@example.com"]')
      .trigger("click");
    await flushPromises();

    expect(mocks.listExternalAccounts).toHaveBeenCalledWith("users/2");
    expect(document.body.textContent).toContain("Linked accounts");
    expect(document.body.textContent).toContain("Feishu");
    expect(document.body.textContent).toContain("E2E ETL runner");

    dialogButton("Delete")?.click();
    await flushPromises();
    expect(document.body.textContent).toContain(
      "Delete this user's Feishu account?"
    );

    dialogButton("Delete")?.click();
    await flushPromises();

    expect(mocks.deleteExternalAccount).toHaveBeenCalledWith(
      "users/2/externalAccounts/acct-1"
    );
    expect(mocks.listExternalAccounts).toHaveBeenCalledTimes(2);
    expect(document.body.textContent).toContain("No linked accounts");
  });

  it("hides the admin external-account surfaces without users.update", async () => {
    const wrapper = await mountPage({
      permissions: ["metaxisdata.users.list"],
    });

    expect(wrapper.text()).not.toContain("Identity conflicts");
    await wrapper
      .find('button[aria-label="Edit e2e-etl@example.com"]')
      .trigger("click");
    await flushPromises();

    expect(mocks.listExternalAccounts).not.toHaveBeenCalled();
    expect(document.body.textContent).not.toContain("Linked accounts");
  });

  it("lists identity conflicts with the display-only fields", async () => {
    mocks.listExternalIdentityConflictsPage.mockResolvedValueOnce({
      conflicts: [
        conflict(),
        conflict({
          kind: ConflictKind.ALIAS_ISSUER_MISMATCH,
          channel: "workspaces/ws/qualityAgentChannels/ch-2",
          aliasKind: "open_id",
          reason: "alias_issuer_mismatch",
          occurrences: 1,
        }),
      ],
      nextPageToken: "",
    });
    const wrapper = await mountPage();

    await wrapper
      .findAll("button")
      .find((button) => button.text().includes("Identity conflicts"))
      ?.trigger("click");
    await flushPromises();

    expect(mocks.listExternalIdentityConflictsPage).toHaveBeenCalledWith(
      expect.objectContaining({ pageSize: 50, pageToken: "" })
    );
    const text = wrapper.text();
    expect(text).toContain("Alias / account mismatch");
    expect(text).toContain("Alias and stable account disagree");
    expect(text).toContain("Alias issuer mismatch");
    expect(text).toContain("Alias and account issuers differ");
    expect(text).toContain("E2E ETL runner");
    expect(text).toContain("open_id");
    expect(text).not.toContain("Legacy details");
  });
});
