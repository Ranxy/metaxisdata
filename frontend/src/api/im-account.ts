import { create } from "@bufbuild/protobuf";
import {
  CreateImLinkCodeRequestSchema,
  type ImAccount,
  ImAccountLinkMethod,
  ImAccountStatus,
  type ImIdentityConflict,
  ImIdentityConflictKind,
  type ImLinkCode,
  ImProvider,
  ListImAccountsRequestSchema,
  ListImIdentityConflictsRequestSchema,
  UnlinkImAccountRequestSchema,
} from "@/types/proto-es/v1/im_account_service_pb";
import { imAccountClient } from "./client";

const WORKSPACE_PARENT = "workspaces/-";

/** One user's active linked accounts plus the providers that can be linked now. */
export interface ImAccountsView {
  imAccounts: ImAccount[];
  availableProviders: ImProvider[];
}

/** List a user's active linked accounts; `user` is the `users/{id}` resource name. */
export async function listImAccounts(
  user: string,
  signal?: AbortSignal
): Promise<ImAccountsView> {
  const response = await imAccountClient.listImAccounts(
    create(ListImAccountsRequestSchema, { parent: user }),
    { signal }
  );
  return {
    imAccounts: response.imAccounts,
    availableProviders: response.availableProviders,
  };
}

/** Create a one-time provider-level link code for the signed-in user. */
export async function createImLinkCode(
  user: string,
  provider: ImProvider
): Promise<ImLinkCode> {
  return await imAccountClient.createImLinkCode(
    create(CreateImLinkCodeRequestSchema, { parent: user, provider })
  );
}

/**
 * Unlink one account and every channel alias it owns. Unlinking another user's
 * account needs `reason`; the server refuses an administrator's empty reason.
 */
export async function unlinkImAccount(
  name: string,
  reason = ""
): Promise<void> {
  await imAccountClient.unlinkImAccount(
    create(UnlinkImAccountRequestSchema, { name, reason })
  );
}

export interface ImIdentityConflictListOptions {
  pageSize?: number;
  pageToken?: string;
  signal?: AbortSignal;
}

/** One page of the admin-only identity conflict report. */
export async function listImIdentityConflictsPage(
  options: ImIdentityConflictListOptions = {}
): Promise<{ conflicts: ImIdentityConflict[]; nextPageToken: string }> {
  const response = await imAccountClient.listImIdentityConflicts(
    create(ListImIdentityConflictsRequestSchema, {
      parent: WORKSPACE_PARENT,
      pageSize: options.pageSize ?? 50,
      pageToken: options.pageToken ?? "",
    }),
    { signal: options.signal }
  );
  return {
    conflicts: response.conflicts,
    nextPageToken: response.nextPageToken,
  };
}

export {
  ImAccountLinkMethod,
  ImAccountStatus,
  ImIdentityConflictKind,
  ImProvider,
};
