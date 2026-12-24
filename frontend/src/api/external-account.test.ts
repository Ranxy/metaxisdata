import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  ExternalAccountSchema,
  ExternalAccountStatus,
  ExternalIdentityConflictKind,
  ExternalIdentityConflictSchema,
  ExternalLinkCodeSchema,
  ExternalLoginSource,
  ExternalProvider,
  ListExternalAccountsResponseSchema,
  ListExternalIdentityConflictsResponseSchema,
} from "@/types/proto-es/v1/external_account_service_pb";

const mocks = vi.hoisted(() => ({
  listExternalAccounts: vi.fn(),
  updateExternalAccount: vi.fn(),
  deleteExternalAccount: vi.fn(),
  createLinkCode: vi.fn(),
  listExternalIdentityConflicts: vi.fn(),
}));

vi.mock("./client", () => ({
  externalAccountClient: {
    listExternalAccounts: mocks.listExternalAccounts,
    updateExternalAccount: mocks.updateExternalAccount,
    deleteExternalAccount: mocks.deleteExternalAccount,
    createLinkCode: mocks.createLinkCode,
    listExternalIdentityConflicts: mocks.listExternalIdentityConflicts,
  },
}));

import {
  ExternalProvider as ApiProvider,
  ExternalAccountStatus as ApiStatus,
  createLinkCode,
  deleteExternalAccount,
  listExternalAccounts,
  listExternalIdentityConflictsPage,
  updateExternalAccount,
} from "./external-account";

const ACCOUNT = create(ExternalAccountSchema, {
  name: "users/1/externalAccounts/acct-1",
  provider: ExternalProvider.FEISHU,
  displayName: "Owner Person",
  status: ExternalAccountStatus.ACTIVE,
  loginEnabled: true,
  recognitionEnabled: true,
  loginSource: ExternalLoginSource.OAUTH_LOGIN,
  linkedAt: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
});

beforeEach(() => {
  vi.clearAllMocks();
});

describe("external account API", () => {
  it("lists a user's accounts with the providers a link code can be used on", async () => {
    mocks.listExternalAccounts.mockResolvedValue(
      create(ListExternalAccountsResponseSchema, {
        externalAccounts: [ACCOUNT],
        linkableProviders: [ExternalProvider.FEISHU],
      })
    );

    await expect(listExternalAccounts("users/1")).resolves.toEqual({
      externalAccounts: [ACCOUNT],
      linkableProviders: [ExternalProvider.FEISHU],
    });
    expect(mocks.listExternalAccounts.mock.calls[0]?.[0]).toMatchObject({
      parent: "users/1",
    });
  });

  it("updates capabilities through a field mask", async () => {
    mocks.updateExternalAccount.mockResolvedValue(ACCOUNT);

    const updated = await updateExternalAccount(ACCOUNT, ["login_enabled"]);

    expect(updated).toBe(ACCOUNT);
    const request = mocks.updateExternalAccount.mock.calls[0]?.[0] as {
      externalAccount?: { name?: string };
      updateMask?: { paths?: string[] };
    };
    expect(request.externalAccount?.name).toBe(
      "users/1/externalAccounts/acct-1"
    );
    expect(request.updateMask?.paths).toEqual(["login_enabled"]);
  });

  it("deletes one account by name", async () => {
    mocks.deleteExternalAccount.mockResolvedValue(undefined);

    await deleteExternalAccount("users/1/externalAccounts/acct-1");

    expect(mocks.deleteExternalAccount.mock.calls[0]?.[0]).toMatchObject({
      name: "users/1/externalAccounts/acct-1",
    });
  });

  it("creates a provider-level link code for the signed-in user", async () => {
    const code = create(ExternalLinkCodeSchema, {
      code: "ABCD234567",
      linkCommand: "link ABCD234567",
      expiresAt: timestampFromDate(new Date("2026-12-20T10:10:00Z")),
      provider: ExternalProvider.FEISHU,
    });
    mocks.createLinkCode.mockResolvedValue(code);

    await expect(
      createLinkCode("users/1", ExternalProvider.FEISHU)
    ).resolves.toBe(code);
    expect(mocks.createLinkCode.mock.calls[0]?.[0]).toMatchObject({
      parent: "users/1",
      provider: ExternalProvider.FEISHU,
    });
  });

  it("walks the admin conflict report page by page", async () => {
    const conflict = create(ExternalIdentityConflictSchema, {
      kind: ExternalIdentityConflictKind.ALIAS_STABLE_MISMATCH,
      channel: "workspaces/ws/qualityAgentChannels/ch-1",
    });
    mocks.listExternalIdentityConflicts
      .mockResolvedValueOnce(
        create(ListExternalIdentityConflictsResponseSchema, {
          conflicts: [conflict],
          nextPageToken: "next",
        })
      )
      .mockResolvedValueOnce(
        create(ListExternalIdentityConflictsResponseSchema, {
          conflicts: [],
          nextPageToken: "",
        })
      );

    await expect(
      listExternalIdentityConflictsPage({ pageSize: 20, pageToken: "start" })
    ).resolves.toEqual({ conflicts: [conflict], nextPageToken: "next" });
    expect(
      mocks.listExternalIdentityConflicts.mock.calls[0]?.[0]
    ).toMatchObject({
      parent: "workspaces/-",
      pageSize: 20,
      pageToken: "start",
    });

    mocks.listExternalIdentityConflicts.mockClear();
    mocks.listExternalIdentityConflicts.mockResolvedValueOnce(
      create(ListExternalIdentityConflictsResponseSchema, {
        conflicts: [],
        nextPageToken: "",
      })
    );
    await listExternalIdentityConflictsPage();
    expect(
      mocks.listExternalIdentityConflicts.mock.calls[0]?.[0]
    ).toMatchObject({
      parent: "workspaces/-",
      pageSize: 50,
      pageToken: "",
    });
  });

  it("re-exports the enums the views compare against", () => {
    expect(ApiProvider.FEISHU).toBe(ExternalProvider.FEISHU);
    expect(ApiStatus.ACTIVE).toBe(ExternalAccountStatus.ACTIVE);
    expect(ApiProvider).toMatchObject({ FEISHU: 1, IDP: 2 });
  });
});
