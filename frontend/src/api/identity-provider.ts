import { create } from "@bufbuild/protobuf";
import type { StartOAuthResponse } from "@/types/proto-es/v1/auth_service_pb";
import {
  CreateIdentityProviderRequestSchema,
  DeleteIdentityProviderRequestSchema,
  GetIdentityProviderRequestSchema,
  type IdentityProvider,
  ListIdentityProvidersRequestSchema,
  StartIdentityProviderTestRequestSchema,
  UpdateIdentityProviderRequestSchema,
} from "@/types/proto-es/v1/identity_provider_service_pb";
import { identityProviderClient } from "./client";

/**
 * The id inside an `idps/{id}` resource name. The settings table shows it
 * because re-creating a provider under the same id is what makes the accounts
 * bound to it reachable again.
 */
export function identityProviderId(name: string): string {
  return name.startsWith("idps/") ? name.slice("idps/".length) : name;
}

export async function listIdentityProviders(): Promise<IdentityProvider[]> {
  const response = await identityProviderClient.listIdentityProviders(
    create(ListIdentityProvidersRequestSchema, {})
  );
  return response.identityProviders;
}

export async function getIdentityProvider(
  name: string
): Promise<IdentityProvider> {
  return await identityProviderClient.getIdentityProvider(
    create(GetIdentityProviderRequestSchema, { name })
  );
}

export async function createIdentityProvider(
  identityProviderId: string,
  identityProvider: IdentityProvider
): Promise<IdentityProvider> {
  return await identityProviderClient.createIdentityProvider(
    create(CreateIdentityProviderRequestSchema, {
      identityProviderId,
      identityProvider,
    })
  );
}

export async function updateIdentityProvider(
  identityProvider: IdentityProvider,
  updateMask: string[]
): Promise<IdentityProvider> {
  return await identityProviderClient.updateIdentityProvider(
    create(UpdateIdentityProviderRequestSchema, {
      identityProvider,
      updateMask: { paths: updateMask },
    })
  );
}

export async function deleteIdentityProvider(name: string): Promise<void> {
  await identityProviderClient.deleteIdentityProvider(
    create(DeleteIdentityProviderRequestSchema, { name })
  );
}

/**
 * Starts a real authorization-code exchange against a stored provider. The
 * browser navigates to the returned authorization URL and the normal callback
 * (`/oauth/callback`) finishes the flow with a test outcome, which reports the
 * resolved identity without changing the administrator's session. The stored
 * client secret stays server-side.
 */
export async function startIdentityProviderTest(
  name: string
): Promise<StartOAuthResponse> {
  return await identityProviderClient.startIdentityProviderTest(
    create(StartIdentityProviderTestRequestSchema, { name })
  );
}
