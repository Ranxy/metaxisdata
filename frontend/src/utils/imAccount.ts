import { QualityAgentChannelProvider } from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  type ImAccountChannel,
  ImAccountLinkMethod,
  ImAccountStatus,
  ImIdentityConflictKind,
  ImProvider,
} from "@/types/proto-es/v1/im_account_service_pb";

/** Badge tones shared with the account rows and the conflict table. */
export type ImAccountBadgeVariant =
  | "success"
  | "warning"
  | "secondary"
  | "outline";

/**
 * The catalog key naming one IM provider. The UI renders through `t(key)` so a
 * provider label never turns into a hardcoded product name.
 */
export function imProviderLabelKey(provider: ImProvider): string {
  switch (provider) {
    case ImProvider.FEISHU:
      return "imAccount.provider.feishu";
    case ImProvider.DINGTALK:
      return "imAccount.provider.dingtalk";
    case ImProvider.WECOM:
      return "imAccount.provider.wecom";
    case ImProvider.SLACK:
      return "imAccount.provider.slack";
    case ImProvider.MSTEAMS:
      return "imAccount.provider.msteams";
    default:
      return "imAccount.provider.unknown";
  }
}

/** Maps an agent channel's provider enum to the user-account provider enum. */
export function imProviderFromChannelProvider(
  provider: QualityAgentChannelProvider
): ImProvider {
  return provider === QualityAgentChannelProvider.FEISHU
    ? ImProvider.FEISHU
    : ImProvider.UNSPECIFIED;
}

export function imAccountLinkMethodLabelKey(
  method: ImAccountLinkMethod
): string {
  switch (method) {
    case ImAccountLinkMethod.DM_CODE:
      return "imAccount.linkMethod.dmCode";
    case ImAccountLinkMethod.MIGRATED:
      return "imAccount.linkMethod.migrated";
    case ImAccountLinkMethod.OAUTH:
      return "imAccount.linkMethod.oauth";
    default:
      return "imAccount.linkMethod.unknown";
  }
}

export function imAccountStatusLabelKey(status: ImAccountStatus): string {
  switch (status) {
    case ImAccountStatus.ACTIVE:
      return "imAccount.status.active";
    case ImAccountStatus.REVOKED:
      return "imAccount.status.revoked";
    default:
      return "imAccount.status.unknown";
  }
}

export function imAccountStatusVariant(
  status: ImAccountStatus
): ImAccountBadgeVariant {
  if (status === ImAccountStatus.ACTIVE) {
    return "success";
  }
  if (status === ImAccountStatus.REVOKED) {
    return "secondary";
  }
  return "outline";
}

export function imIdentityConflictKindKey(
  kind: ImIdentityConflictKind
): string {
  switch (kind) {
    case ImIdentityConflictKind.MIGRATION_CROSS_PRINCIPAL:
      return "imIdentityConflict.kind.migrationCrossPrincipal";
    case ImIdentityConflictKind.ALIAS_STABLE_MISMATCH:
      return "imIdentityConflict.kind.aliasStableMismatch";
    case ImIdentityConflictKind.PRINCIPAL_ALIAS_CONFLICT:
      return "imIdentityConflict.kind.principalAliasConflict";
    default:
      return "imIdentityConflict.kind.unknown";
  }
}

export function imIdentityConflictKindVariant(
  kind: ImIdentityConflictKind
): ImAccountBadgeVariant {
  if (kind === ImIdentityConflictKind.MIGRATION_CROSS_PRINCIPAL) {
    return "warning";
  }
  if (
    kind === ImIdentityConflictKind.ALIAS_STABLE_MISMATCH ||
    kind === ImIdentityConflictKind.PRINCIPAL_ALIAS_CONFLICT
  ) {
    return "secondary";
  }
  return "outline";
}

/**
 * The machine-readable reasons the server records. Unknown reasons stay as the
 * raw token so a new resolver reason is still readable before this catalog
 * learns it.
 */
const CONFLICT_REASON_KEYS: Readonly<Record<string, string>> = {
  migration_cross_principal:
    "imIdentityConflict.reason.migrationCrossPrincipal",
  alias_issuer_mismatch: "imIdentityConflict.reason.aliasIssuerMismatch",
  alias_stable_mismatch: "imIdentityConflict.reason.aliasStableMismatch",
  issuer_mismatch: "imIdentityConflict.reason.issuerMismatch",
  provider_mismatch: "imIdentityConflict.reason.providerMismatch",
  principal_alias_conflict: "imIdentityConflict.reason.principalAliasConflict",
};

export function imIdentityConflictReasonKey(
  reason: string
): string | undefined {
  return CONFLICT_REASON_KEYS[reason.trim()];
}

/**
 * The most useful display label for a channel the account is recognized on.
 * Every field is display text; the resource name is only the last fallback.
 */
export function imAccountRecognizedLabel(channel: ImAccountChannel): string {
  return (
    channel.agentDisplayName ||
    channel.botName ||
    channel.channelDisplayName ||
    channel.channel
  );
}
