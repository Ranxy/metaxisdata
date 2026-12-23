import { create } from "@bufbuild/protobuf";
import {
  BindOAuthAccountToExistingRequestSchema,
  CancelOAuthAccountChoiceRequestSchema,
  CompleteOAuthRequestSchema,
  CreateAccountFromOAuthRequestSchema,
  GetOAuthAccountChoiceRequestSchema,
  LoginRequestSchema,
  OAuthIntent,
  StartOAuthRequestSchema,
} from "@/types/proto-es/v1/auth_service_pb";
import { authClient } from "./client";

export async function login(email: string, password: string) {
  const request = create(LoginRequestSchema, { email, password, web: true });
  return await authClient.login(request);
}

/**
 * Starts a server-side OAuth authorization-code flow for the named identity
 * provider. The server builds the authorization URL, generates PKCE and the
 * state, and binds the flow to this browser through an HttpOnly cookie, so the
 * browser only has to navigate to the returned URL.
 *
 * LOGIN needs no session; CONNECT attaches the account to the signed-in caller.
 */
export async function startOAuth(
  idpName: string,
  intent: OAuthIntent,
  redirect = ""
) {
  return await authClient.startOAuth(
    create(StartOAuthRequestSchema, { idpName, intent, redirect })
  );
}

/**
 * Completes the flow started by StartOAuth or StartIdentityProviderTest. The
 * outcome oneof says whether a session was established, an account was
 * connected, or a provider test resolved an identity.
 */
export async function completeOAuth(code: string, state: string) {
  return await authClient.completeOAuth(
    create(CompleteOAuthRequestSchema, { code, state })
  );
}

/** The pending OAuth identity waiting on the account choice page. */
export async function getOAuthAccountChoice(token: string) {
  return await authClient.getOAuthAccountChoice(
    create(GetOAuthAccountChoiceRequestSchema, { token })
  );
}

/** Attaches a pending OAuth identity to the signed-in caller's account. */
export async function bindOAuthAccountToExisting(token: string) {
  return await authClient.bindOAuthAccountToExisting(
    create(BindOAuthAccountToExistingRequestSchema, { token })
  );
}

/** Creates a new account for a pending OAuth identity and signs it in. */
export async function createAccountFromOAuth(token: string) {
  return await authClient.createAccountFromOAuth(
    create(CreateAccountFromOAuthRequestSchema, { token })
  );
}

/** Discards a pending OAuth account choice. */
export async function cancelOAuthAccountChoice(token: string): Promise<void> {
  await authClient.cancelOAuthAccountChoice(
    create(CancelOAuthAccountChoiceRequestSchema, { token })
  );
}

export async function logout() {
  return await authClient.logout({});
}

/**
 * Renews the session from the refresh cookie. The transport calls it when a
 * request is refused with `Unauthenticated`; it needs no arguments because both
 * credentials travel in HttpOnly cookies.
 */
export async function refresh(): Promise<void> {
  await authClient.refresh({});
}

export { OAuthIntent };
