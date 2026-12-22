import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  ImAccountLinkMethod,
  ImAccountSchema,
  ImAccountStatus,
  ImIdentityConflictKind,
  ImIdentityConflictSchema,
  ImLinkCodeSchema,
  ImProvider,
  ListImAccountsResponseSchema,
  ListImIdentityConflictsResponseSchema,
} from "@/types/proto-es/v1/im_account_service_pb";

const mocks = vi.hoisted(() => ({
  listImAccounts: vi.fn(),
  createImLinkCode: vi.fn(),
  unlinkImAccount: vi.fn(),
  listImIdentityConflicts: vi.fn(),
}));

vi.mock("./client", () => ({
  imAccountClient: {
    listImAccounts: mocks.listImAccounts,
    createImLinkCode: mocks.createImLinkCode,
    unlinkImAccount: mocks.unlinkImAccount,
    listImIdentityConflicts: mocks.listImIdentityConflicts,
  },
}));

import {
  createImLinkCode,
  listImAccounts,
  listImIdentityConflictsPage,
  unlinkImAccount,
} from "./im-account";

const ACCOUNT = create(ImAccountSchema, {
  name: "users/1/imAccounts/acct-1",
  provider: ImProvider.FEISHU,
  displayName: "Owner Person",
  linkMethod: ImAccountLinkMethod.DM_CODE,
  status: ImAccountStatus.ACTIVE,
  linkedAt: timestampFromDate(new Date("2026-12-20T10:00:00Z")),
});

beforeEach(() => {
  vi.clearAllMocks();
});

describe("IM account API", () => {
  it("lists a user's accounts with the providers that can be linked", async () => {
    mocks.listImAccounts.mockResolvedValue(
      create(ListImAccountsResponseSchema, {
        imAccounts: [ACCOUNT],
        availableProviders: [ImProvider.FEISHU],
      })
    );

    await expect(listImAccounts("users/1")).resolves.toEqual({
      imAccounts: [ACCOUNT],
      availableProviders: [ImProvider.FEISHU],
    });
    expect(mocks.listImAccounts.mock.calls[0]?.[0]).toMatchObject({
      parent: "users/1",
    });
  });

  it("creates a provider-level link code for the signed-in user", async () => {
    const code = create(ImLinkCodeSchema, {
      code: "ABCD234567",
      linkCommand: "link ABCD234567",
      expiresAt: timestampFromDate(new Date("2026-12-20T10:10:00Z")),
      provider: ImProvider.FEISHU,
    });
    mocks.createImLinkCode.mockResolvedValue(code);

    await expect(createImLinkCode("users/1", ImProvider.FEISHU)).resolves.toBe(
      code
    );
    expect(mocks.createImLinkCode.mock.calls[0]?.[0]).toMatchObject({
      parent: "users/1",
      provider: ImProvider.FEISHU,
    });
  });

  it("sends the reason only when unlinking another user's account", async () => {
    mocks.unlinkImAccount.mockResolvedValue(undefined);

    await unlinkImAccount("users/1/imAccounts/acct-1");
    await unlinkImAccount("users/2/imAccounts/acct-2", "person left");

    expect(mocks.unlinkImAccount.mock.calls[0]?.[0]).toMatchObject({
      name: "users/1/imAccounts/acct-1",
      reason: "",
    });
    expect(mocks.unlinkImAccount.mock.calls[1]?.[0]).toMatchObject({
      name: "users/2/imAccounts/acct-2",
      reason: "person left",
    });
  });

  it("walks the admin conflict report page by page", async () => {
    const conflict = create(ImIdentityConflictSchema, {
      kind: ImIdentityConflictKind.MIGRATION_CROSS_PRINCIPAL,
      channel: "workspaces/ws/qualityAgentChannels/ch-1",
    });
    mocks.listImIdentityConflicts
      .mockResolvedValueOnce(
        create(ListImIdentityConflictsResponseSchema, {
          conflicts: [conflict],
          nextPageToken: "next",
        })
      )
      .mockResolvedValueOnce(
        create(ListImIdentityConflictsResponseSchema, {
          conflicts: [],
          nextPageToken: "",
        })
      );

    await expect(
      listImIdentityConflictsPage({ pageSize: 20, pageToken: "start" })
    ).resolves.toEqual({ conflicts: [conflict], nextPageToken: "next" });
    expect(mocks.listImIdentityConflicts.mock.calls[0]?.[0]).toMatchObject({
      parent: "workspaces/-",
      pageSize: 20,
      pageToken: "start",
    });

    mocks.listImIdentityConflicts.mockClear();
    mocks.listImIdentityConflicts.mockResolvedValueOnce(
      create(ListImIdentityConflictsResponseSchema, {
        conflicts: [],
        nextPageToken: "",
      })
    );
    await listImIdentityConflictsPage();
    expect(mocks.listImIdentityConflicts.mock.calls[0]?.[0]).toMatchObject({
      parent: "workspaces/-",
      pageSize: 50,
      pageToken: "",
    });
  });
});
