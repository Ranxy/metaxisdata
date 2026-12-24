import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import {
  CreateLinkCodeRequestSchema,
  DeleteExternalAccountRequestSchema,
  type ExternalAccount,
  ExternalAccountStatus,
  type ExternalIdentityConflict,
  ExternalIdentityConflictKind,
  type ExternalLinkCode,
  ExternalLoginSource,
  ExternalProvider,
  ExternalRecognitionSource,
  ListExternalAccountsRequestSchema,
  ListExternalIdentityConflictsRequestSchema,
  UpdateExternalAccountRequestSchema,
} from "@/types/proto-es/v1/external_account_service_pb";
import { externalAccountClient } from "./client";

const WORKSPACE_PARENT = "workspaces/-";

/** One user's external accounts plus the providers a link code can be used on. */
export interface ExternalAccountsView {
  externalAccounts: ExternalAccount[];
  linkableProviders: ExternalProvider[];
}

/** List a user's external accounts; `user` is the `users/{id}` resource name. */
export async function listExternalAccounts(
  user: string,
  signal?: AbortSignal
): Promise<ExternalAccountsView> {
  const response = await externalAccountClient.listExternalAccounts(
    create(ListExternalAccountsRequestSchema, { parent: user }),
    { signal }
  );
  return {
    externalAccounts: response.externalAccounts,
    linkableProviders: response.linkableProviders,
  };
}

/**
 * Update the sign-in and Agent recognition capabilities named by `updateMask`.
 * The server refuses to disable the last way the account can sign in.
 */
export async function updateExternalAccount(
  externalAccount: ExternalAccount,
  updateMask: string[]
): Promise<ExternalAccount> {
  return await externalAccountClient.updateExternalAccount(
    create(UpdateExternalAccountRequestSchema, {
      externalAccount,
      updateMask: create(FieldMaskSchema, { paths: updateMask }),
    })
  );
}

/** Delete one external account, removing its login, recognition and identifiers. */
export async function deleteExternalAccount(name: string): Promise<void> {
  await externalAccountClient.deleteExternalAccount(
    create(DeleteExternalAccountRequestSchema, { name })
  );
}

/**
 * Create a provider-level one-time link code for the signed-in user. It
 * establishes Agent recognition only; the caller sends "link <code>" to a bot.
 */
export async function createLinkCode(
  user: string,
  provider: ExternalProvider
): Promise<ExternalLinkCode> {
  return await externalAccountClient.createLinkCode(
    create(CreateLinkCodeRequestSchema, { parent: user, provider })
  );
}

export interface ExternalIdentityConflictListOptions {
  pageSize?: number;
  pageToken?: string;
  signal?: AbortSignal;
}

/** One page of the admin-only identity conflict report. */
export async function listExternalIdentityConflictsPage(
  options: ExternalIdentityConflictListOptions = {}
): Promise<{
  conflicts: ExternalIdentityConflict[];
  nextPageToken: string;
}> {
  const response = await externalAccountClient.listExternalIdentityConflicts(
    create(ListExternalIdentityConflictsRequestSchema, {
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

export type {
  ExternalAccount,
  ExternalAccountChannel,
  ExternalIdentityConflict,
  ExternalLinkCode,
} from "@/types/proto-es/v1/external_account_service_pb";
export {
  ExternalAccountStatus,
  ExternalIdentityConflictKind,
  ExternalLoginSource,
  ExternalProvider,
  ExternalRecognitionSource,
};
