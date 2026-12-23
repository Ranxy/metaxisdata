import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import enUS from "@/locales/en-US.json";
import zhCN from "@/locales/zh-CN.json";
import { QualityAgentChannelProvider } from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  ImAccountChannelSchema,
  ImAccountLinkMethod,
  ImAccountStatus,
  ImIdentityConflictKind,
  ImProvider,
} from "@/types/proto-es/v1/im_account_service_pb";
import {
  imAccountLinkMethodLabelKey,
  imAccountRecognizedLabel,
  imAccountStatusLabelKey,
  imAccountStatusVariant,
  imIdentityConflictKindKey,
  imIdentityConflictKindVariant,
  imIdentityConflictReasonKey,
  imProviderFromChannelProvider,
  imProviderLabelKey,
} from "./imAccount";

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

describe("IM account provider vocabulary", () => {
  it("names every provider in both locales", () => {
    const cases: Array<[ImProvider, string]> = [
      [ImProvider.FEISHU, "imAccount.provider.feishu"],
      [ImProvider.DINGTALK, "imAccount.provider.dingtalk"],
      [ImProvider.WECOM, "imAccount.provider.wecom"],
      [ImProvider.SLACK, "imAccount.provider.slack"],
      [ImProvider.MSTEAMS, "imAccount.provider.msteams"],
      [ImProvider.UNSPECIFIED, "imAccount.provider.unknown"],
      [99 as ImProvider, "imAccount.provider.unknown"],
    ];
    for (const [provider, key] of cases) {
      expect(imProviderLabelKey(provider)).toBe(key);
      expectKey(enUS, key);
      expectKey(zhCN, key);
    }
  });

  it("maps the agent channel provider to the account provider", () => {
    expect(
      imProviderFromChannelProvider(QualityAgentChannelProvider.FEISHU)
    ).toBe(ImProvider.FEISHU);
    expect(
      imProviderFromChannelProvider(QualityAgentChannelProvider.UNSPECIFIED)
    ).toBe(ImProvider.UNSPECIFIED);
    expect(
      imProviderFromChannelProvider(99 as QualityAgentChannelProvider)
    ).toBe(ImProvider.UNSPECIFIED);
  });
});

describe("IM account lifecycle vocabulary", () => {
  it("names every link method in both locales", () => {
    const cases: Array<[ImAccountLinkMethod, string]> = [
      [ImAccountLinkMethod.DM_CODE, "imAccount.linkMethod.dmCode"],
      [ImAccountLinkMethod.MIGRATED, "imAccount.linkMethod.migrated"],
      [ImAccountLinkMethod.OAUTH, "imAccount.linkMethod.oauth"],
      [ImAccountLinkMethod.UNSPECIFIED, "imAccount.linkMethod.unknown"],
      [99 as ImAccountLinkMethod, "imAccount.linkMethod.unknown"],
    ];
    for (const [method, key] of cases) {
      expect(imAccountLinkMethodLabelKey(method)).toBe(key);
      expectKey(enUS, key);
      expectKey(zhCN, key);
    }
  });

  it("names every status and picks its badge tone", () => {
    const cases: Array<[ImAccountStatus, string, string]> = [
      [ImAccountStatus.ACTIVE, "imAccount.status.active", "success"],
      [ImAccountStatus.REVOKED, "imAccount.status.revoked", "secondary"],
      [ImAccountStatus.UNSPECIFIED, "imAccount.status.unknown", "outline"],
      [99 as ImAccountStatus, "imAccount.status.unknown", "outline"],
    ];
    for (const [status, key, variant] of cases) {
      expect(imAccountStatusLabelKey(status)).toBe(key);
      expect(imAccountStatusVariant(status)).toBe(variant);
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
        imAccountRecognizedLabel(create(ImAccountChannelSchema, fields))
      ).toBe(expected);
    }
  });
});

describe("IM identity conflict vocabulary", () => {
  it("names every conflict kind and picks its badge tone", () => {
    const cases: Array<[ImIdentityConflictKind, string, string]> = [
      [
        ImIdentityConflictKind.MIGRATION_CROSS_PRINCIPAL,
        "imIdentityConflict.kind.migrationCrossPrincipal",
        "warning",
      ],
      [
        ImIdentityConflictKind.ALIAS_STABLE_MISMATCH,
        "imIdentityConflict.kind.aliasStableMismatch",
        "secondary",
      ],
      [
        ImIdentityConflictKind.PRINCIPAL_ALIAS_CONFLICT,
        "imIdentityConflict.kind.principalAliasConflict",
        "secondary",
      ],
      [
        ImIdentityConflictKind.UNSPECIFIED,
        "imIdentityConflict.kind.unknown",
        "outline",
      ],
      [
        99 as ImIdentityConflictKind,
        "imIdentityConflict.kind.unknown",
        "outline",
      ],
    ];
    for (const [kind, key, variant] of cases) {
      expect(imIdentityConflictKindKey(kind)).toBe(key);
      expect(imIdentityConflictKindVariant(kind)).toBe(variant);
      expectKey(enUS, key);
      expectKey(zhCN, key);
    }
  });

  it("maps the known resolver reasons and leaves unknown tokens to the caller", () => {
    const cases: Array<[string, string]> = [
      [
        "migration_cross_principal",
        "imIdentityConflict.reason.migrationCrossPrincipal",
      ],
      [
        "alias_issuer_mismatch",
        "imIdentityConflict.reason.aliasIssuerMismatch",
      ],
      [
        "alias_stable_mismatch",
        "imIdentityConflict.reason.aliasStableMismatch",
      ],
      ["issuer_mismatch", "imIdentityConflict.reason.issuerMismatch"],
      ["provider_mismatch", "imIdentityConflict.reason.providerMismatch"],
      [
        "principal_alias_conflict",
        "imIdentityConflict.reason.principalAliasConflict",
      ],
      [
        "  alias_stable_mismatch  ",
        "imIdentityConflict.reason.aliasStableMismatch",
      ],
    ];
    for (const [reason, key] of cases) {
      expect(imIdentityConflictReasonKey(reason)).toBe(key);
      expectKey(enUS, key);
      expectKey(zhCN, key);
    }
    expect(imIdentityConflictReasonKey("some_future_reason")).toBeUndefined();
    expect(imIdentityConflictReasonKey("")).toBeUndefined();
  });
});
