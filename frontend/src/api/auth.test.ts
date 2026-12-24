import { create } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  CompleteOAuthResponseSchema,
  LoginResponseSchema,
  OAuthAccountChoiceSchema,
  OAuthIntent,
  StartOAuthResponseSchema,
} from "@/types/proto-es/v1/auth_service_pb";

const mocks = vi.hoisted(() => ({
  login: vi.fn(),
  startOAuth: vi.fn(),
  completeOAuth: vi.fn(),
  getOAuthAccountChoice: vi.fn(),
  bindOAuthAccountToExisting: vi.fn(),
  createAccountFromOAuth: vi.fn(),
  cancelOAuthAccountChoice: vi.fn(),
  logout: vi.fn(),
  refresh: vi.fn(),
}));

vi.mock("./client", () => ({
  authClient: {
    login: mocks.login,
    startOAuth: mocks.startOAuth,
    completeOAuth: mocks.completeOAuth,
    getOAuthAccountChoice: mocks.getOAuthAccountChoice,
    bindOAuthAccountToExisting: mocks.bindOAuthAccountToExisting,
    createAccountFromOAuth: mocks.createAccountFromOAuth,
    cancelOAuthAccountChoice: mocks.cancelOAuthAccountChoice,
    logout: mocks.logout,
    refresh: mocks.refresh,
  },
}));

import {
  bindOAuthAccountToExisting,
  cancelOAuthAccountChoice,
  completeOAuth,
  createAccountFromOAuth,
  getOAuthAccountChoice,
  login,
  startOAuth,
} from "./auth";

beforeEach(() => {
  vi.clearAllMocks();
});

describe("auth API", () => {
  it("sends a password login as a web session", async () => {
    const response = create(LoginResponseSchema, {});
    mocks.login.mockResolvedValue(response);

    await expect(login("ada@example.com", "secret")).resolves.toBe(response);
    expect(mocks.login.mock.calls[0]?.[0]).toMatchObject({
      email: "ada@example.com",
      password: "secret",
      web: true,
    });
  });

  it("starts a server-side OAuth flow with the intent and redirect", async () => {
    const response = create(StartOAuthResponseSchema, {
      authorizationUrl: "https://idp.example.com/authorize?state=s",
    });
    mocks.startOAuth.mockResolvedValue(response);

    await expect(
      startOAuth("idps/acme", OAuthIntent.OAUTH_INTENT_LOGIN, "/reports")
    ).resolves.toBe(response);
    expect(mocks.startOAuth.mock.calls[0]?.[0]).toMatchObject({
      idpName: "idps/acme",
      intent: OAuthIntent.OAUTH_INTENT_LOGIN,
      redirect: "/reports",
    });
  });

  it("completes the OAuth callback with only the code and state", async () => {
    const response = create(CompleteOAuthResponseSchema, {});
    mocks.completeOAuth.mockResolvedValue(response);

    await expect(completeOAuth("code-1", "state-1")).resolves.toBe(response);
    expect(mocks.completeOAuth.mock.calls[0]?.[0]).toMatchObject({
      code: "code-1",
      state: "state-1",
    });
  });

  it("wraps the pending-choice RPCs with the choice token", async () => {
    const choice = create(OAuthAccountChoiceSchema, { token: "token-1" });
    mocks.getOAuthAccountChoice.mockResolvedValue(choice);
    mocks.bindOAuthAccountToExisting.mockResolvedValue({});
    mocks.createAccountFromOAuth.mockResolvedValue({});
    mocks.cancelOAuthAccountChoice.mockResolvedValue({});

    await expect(getOAuthAccountChoice("token-1")).resolves.toBe(choice);
    await bindOAuthAccountToExisting("token-1");
    await createAccountFromOAuth("token-1");
    await cancelOAuthAccountChoice("token-1");

    expect(mocks.getOAuthAccountChoice.mock.calls[0]?.[0]).toMatchObject({
      token: "token-1",
    });
    expect(mocks.bindOAuthAccountToExisting.mock.calls[0]?.[0]).toMatchObject({
      token: "token-1",
    });
    expect(mocks.createAccountFromOAuth.mock.calls[0]?.[0]).toMatchObject({
      token: "token-1",
    });
    expect(mocks.cancelOAuthAccountChoice.mock.calls[0]?.[0]).toMatchObject({
      token: "token-1",
    });
  });
});
