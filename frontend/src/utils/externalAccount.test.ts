import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import enUS from "@/locales/en-US.json";
import zhCN from "@/locales/zh-CN.json";
import { QualityAgentChannelProvider } from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  ExternalAccountChannelSchema,
  ExternalAccountStatus,
  ExternalIdentityConflictKind,
  ExternalLoginSource,
  ExternalProvider,
  ExternalRecognitionSource,
} from "@/types/proto-es/v1/external_account_service_pb";
import {
  externalAccountRecognizedLabel,
  externalAccountStatusLabelKey,
  externalAccountStatusVariant,
  externalIdentityConflictKindKey,
  externalIdentityConflictKindVariant,
  externalIdentityConflictReasonKey,
  externalLoginSourceLabelKey,
  externalProviderFromChannelProvider,
  externalProviderLabelKey,
  externalRecognitionSourceLabelKey,
} from "./externalAccount";

function valueAt(locale: unknown, key: string): unknown {
  return key
    .split(".")
    .reduce<unknown>(
      (node, part) =>
        node !== null && typeof node === "object"
          ? (node as Record<string, unknown>)[part]
          : undefined,
      locale
    );
}

function expectKey(locale: unknown, key: string) {
  expect(valueAt(locale, key)).toEqual(expect.any(String));
}

describe("external account provider vocabulary", () => {
  it("names every provider in both locales", () => {
    const cases: Array<[ExternalProvider, string]> = [
      [ExternalProvider.FEISHU, "externalAccount.provider.feishu"],
      [ExternalProvider.IDP, "externalAccount.provider.idp"],
      [ExternalProvider.UNSPECIFIED, "externalAccount.provider.unknown"],
      [99 as ExternalProvider, "externalAccount.provider.unknown"],
    ];
    for (const [provider, key] of cases) {
      expect(externalProviderLabelKey(provider)).toBe(key);
      expectKey(enUS, key);
      expectKey(zhCN, key);
    }
  });

  it("maps the agent channel provider to the external provider", () => {
    expect(
      externalProviderFromChannelProvider(QualityAgentChannelProvider.FEISHU)
    ).toBe(ExternalProvider.FEISHU);
    expect(
      externalProviderFromChannelProvider(
        QualityAgentChannelProvider.UNSPECIFIED
      )
    ).toBe(ExternalProvider.UNSPECIFIED);
    expect(
      externalProviderFromChannelProvider(99 as QualityAgentChannelProvider)
    ).toBe(ExternalProvider.UNSPECIFIED);
  });
});

describe("external account lifecycle vocabulary", () => {
  it("names every status and picks its badge tone", () => {
    const cases: Array<[ExternalAccountStatus, string, string]> = [
      [
        ExternalAccountStatus.ACTIVE,
        "externalAccount.status.active",
        "success",
      ],
      [
        ExternalAccountStatus.REVOKED,
        "externalAccount.status.revoked",
        "secondary",
      ],
      [
        ExternalAccountStatus.UNSPECIFIED,
        "externalAccount.status.unknown",
        "outline",
      ],
      [
        99 as ExternalAccountStatus,
        "externalAccount.status.unknown",
        "outline",
      ],
    ];
    for (const [status, key, variant] of cases) {
      expect(externalAccountStatusLabelKey(status)).toBe(key);
      expect(externalAccountStatusVariant(status)).toBe(variant);
      expectKey(enUS, key);
      expectKey(zhCN, key);
    }
  });

  it("names every login source in both locales", () => {
    const cases: Array<[ExternalLoginSource, string]> = [
      [
        ExternalLoginSource.OAUTH_LOGIN,
        "externalAccount.loginSource.oauthLogin",
      ],
      [
        ExternalLoginSource.OAUTH_CLAIM,
        "externalAccount.loginSource.oauthClaim",
      ],
      [ExternalLoginSource.OAUTH_BIND, "externalAccount.loginSource.oauthBind"],
      [
        ExternalLoginSource.OAUTH_CONNECT,
        "externalAccount.loginSource.oauthConnect",
      ],
      [ExternalLoginSource.UNSPECIFIED, "externalAccount.loginSource.unknown"],
      [99 as ExternalLoginSource, "externalAccount.loginSource.unknown"],
    ];
    for (const [source, key] of cases) {
      expect(externalLoginSourceLabelKey(source)).toBe(key);
      expectKey(enUS, key);
      expectKey(zhCN, key);
    }
  });

  it("names every recognition source in both locales", () => {
    const cases: Array<[ExternalRecognitionSource, string]> = [
      [
        ExternalRecognitionSource.OAUTH_LOGIN,
        "externalAccount.recognitionSource.oauthLogin",
      ],
      [
        ExternalRecognitionSource.OAUTH_CLAIM,
        "externalAccount.recognitionSource.oauthClaim",
      ],
      [
        ExternalRecognitionSource.OAUTH_BIND,
        "externalAccount.recognitionSource.oauthBind",
      ],
      [
        ExternalRecognitionSource.OAUTH_CONNECT,
        "externalAccount.recognitionSource.oauthConnect",
      ],
      [
        ExternalRecognitionSource.LINK_CODE,
        "externalAccount.recognitionSource.linkCode",
      ],
      [
        ExternalRecognitionSource.UNSPECIFIED,
        "externalAccount.recognitionSource.unknown",
      ],
      [
        99 as ExternalRecognitionSource,
        "externalAccount.recognitionSource.unknown",
      ],
    ];
    for (const [source, key] of cases) {
      expect(externalRecognitionSourceLabelKey(source)).toBe(key);
      expectKey(enUS, key);
      expectKey(zhCN, key);
    }
  });

  it("labels the most useful recognized channel name", () => {
    const cases: Array<
      [
        {
          agentDisplayName?: string;
          botName?: string;
          channelDisplayName?: string;
          channel?: string;
        },
        string,
      ]
    > = [
      [
        {
          agentDisplayName: "Orders agent",
          botName: "Bot",
          channelDisplayName: "App",
          channel: "ch-1",
        },
        "Orders agent",
      ],
      [{ botName: "Bot", channelDisplayName: "App", channel: "ch-1" }, "Bot"],
      [{ channelDisplayName: "App", channel: "ch-1" }, "App"],
      [{ channel: "ch-1" }, "ch-1"],
      [{}, ""],
    ];
    for (const [fields, expected] of cases) {
      expect(
        externalAccountRecognizedLabel(
          create(ExternalAccountChannelSchema, fields)
        )
      ).toBe(expected);
    }
  });
});

describe("external identity conflict vocabulary", () => {
  it("names every conflict kind and picks its badge tone", () => {
    const cases: Array<[ExternalIdentityConflictKind, string, string]> = [
      [
        ExternalIdentityConflictKind.ALIAS_ISSUER_MISMATCH,
        "externalIdentityConflict.kind.aliasIssuerMismatch",
        "warning",
      ],
      [
        ExternalIdentityConflictKind.ALIAS_STABLE_MISMATCH,
        "externalIdentityConflict.kind.aliasStableMismatch",
        "secondary",
      ],
      [
        ExternalIdentityConflictKind.PRINCIPAL_ALIAS_CONFLICT,
        "externalIdentityConflict.kind.principalAliasConflict",
        "secondary",
      ],
      [
        ExternalIdentityConflictKind.UNSPECIFIED,
        "externalIdentityConflict.kind.unknown",
        "outline",
      ],
      [
        99 as ExternalIdentityConflictKind,
        "externalIdentityConflict.kind.unknown",
        "outline",
      ],
    ];
    for (const [kind, key, variant] of cases) {
      expect(externalIdentityConflictKindKey(kind)).toBe(key);
      expect(externalIdentityConflictKindVariant(kind)).toBe(variant);
      expectKey(enUS, key);
      expectKey(zhCN, key);
    }
  });

  it("maps the known resolver reasons and leaves unknown tokens to the caller", () => {
    const cases: Array<[string, string]> = [
      [
        "alias_issuer_mismatch",
        "externalIdentityConflict.reason.aliasIssuerMismatch",
      ],
      [
        "alias_stable_mismatch",
        "externalIdentityConflict.reason.aliasStableMismatch",
      ],
      ["issuer_mismatch", "externalIdentityConflict.reason.issuerMismatch"],
      ["provider_mismatch", "externalIdentityConflict.reason.providerMismatch"],
      [
        "principal_alias_conflict",
        "externalIdentityConflict.reason.principalAliasConflict",
      ],
      [
        "  alias_stable_mismatch  ",
        "externalIdentityConflict.reason.aliasStableMismatch",
      ],
    ];
    for (const [reason, key] of cases) {
      expect(externalIdentityConflictReasonKey(reason)).toBe(key);
      expectKey(enUS, key);
      expectKey(zhCN, key);
    }
    expect(
      externalIdentityConflictReasonKey("some_future_reason")
    ).toBeUndefined();
    expect(externalIdentityConflictReasonKey("")).toBeUndefined();
  });
});
