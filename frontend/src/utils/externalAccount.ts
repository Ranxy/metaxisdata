import { QualityAgentChannelProvider } from "@/types/proto-es/v1/agent_channel_service_pb";
import {
  type ExternalAccountChannel,
  ExternalAccountStatus,
  ExternalIdentityConflictKind,
  ExternalLoginSource,
  ExternalProvider,
  ExternalRecognitionSource,
} from "@/types/proto-es/v1/external_account_service_pb";

/** Badge tones shared with the account rows and the conflict table. */
export type ExternalAccountBadgeVariant =
  | "success"
  | "warning"
  | "secondary"
  | "outline";

/**
 * The catalog key naming one external provider. The generic OAuth2 IdP case is
 * a label the caller replaces with the configured provider title when it knows
 * which IdP the account belongs to.
 */
export function externalProviderLabelKey(provider: ExternalProvider): string {
  switch (provider) {
    case ExternalProvider.FEISHU:
      return "externalAccount.provider.feishu";
    case ExternalProvider.IDP:
      return "externalAccount.provider.idp";
    default:
      return "externalAccount.provider.unknown";
  }
}

/** Maps an agent channel's provider enum to the external-account provider enum. */
export function externalProviderFromChannelProvider(
  provider: QualityAgentChannelProvider
): ExternalProvider {
  return provider === QualityAgentChannelProvider.FEISHU
    ? ExternalProvider.FEISHU
    : ExternalProvider.UNSPECIFIED;
}

export function externalAccountStatusLabelKey(
  status: ExternalAccountStatus
): string {
  switch (status) {
    case ExternalAccountStatus.ACTIVE:
      return "externalAccount.status.active";
    case ExternalAccountStatus.REVOKED:
      return "externalAccount.status.revoked";
    default:
      return "externalAccount.status.unknown";
  }
}

export function externalAccountStatusVariant(
  status: ExternalAccountStatus
): ExternalAccountBadgeVariant {
  if (status === ExternalAccountStatus.ACTIVE) {
    return "success";
  }
  if (status === ExternalAccountStatus.REVOKED) {
    return "secondary";
  }
  return "outline";
}

export function externalLoginSourceLabelKey(
  source: ExternalLoginSource
): string {
  switch (source) {
    case ExternalLoginSource.OAUTH_LOGIN:
      return "externalAccount.loginSource.oauthLogin";
    case ExternalLoginSource.OAUTH_CLAIM:
      return "externalAccount.loginSource.oauthClaim";
    case ExternalLoginSource.OAUTH_BIND:
      return "externalAccount.loginSource.oauthBind";
    case ExternalLoginSource.OAUTH_CONNECT:
      return "externalAccount.loginSource.oauthConnect";
    default:
      return "externalAccount.loginSource.unknown";
  }
}

export function externalRecognitionSourceLabelKey(
  source: ExternalRecognitionSource
): string {
  switch (source) {
    case ExternalRecognitionSource.OAUTH_LOGIN:
      return "externalAccount.recognitionSource.oauthLogin";
    case ExternalRecognitionSource.OAUTH_CLAIM:
      return "externalAccount.recognitionSource.oauthClaim";
    case ExternalRecognitionSource.OAUTH_BIND:
      return "externalAccount.recognitionSource.oauthBind";
    case ExternalRecognitionSource.OAUTH_CONNECT:
      return "externalAccount.recognitionSource.oauthConnect";
    case ExternalRecognitionSource.LINK_CODE:
      return "externalAccount.recognitionSource.linkCode";
    default:
      return "externalAccount.recognitionSource.unknown";
  }
}

export function externalIdentityConflictKindKey(
  kind: ExternalIdentityConflictKind
): string {
  switch (kind) {
    case ExternalIdentityConflictKind.ALIAS_ISSUER_MISMATCH:
      return "externalIdentityConflict.kind.aliasIssuerMismatch";
    case ExternalIdentityConflictKind.ALIAS_STABLE_MISMATCH:
      return "externalIdentityConflict.kind.aliasStableMismatch";
    case ExternalIdentityConflictKind.PRINCIPAL_ALIAS_CONFLICT:
      return "externalIdentityConflict.kind.principalAliasConflict";
    default:
      return "externalIdentityConflict.kind.unknown";
  }
}

export function externalIdentityConflictKindVariant(
  kind: ExternalIdentityConflictKind
): ExternalAccountBadgeVariant {
  if (kind === ExternalIdentityConflictKind.ALIAS_ISSUER_MISMATCH) {
    return "warning";
  }
  if (
    kind === ExternalIdentityConflictKind.ALIAS_STABLE_MISMATCH ||
    kind === ExternalIdentityConflictKind.PRINCIPAL_ALIAS_CONFLICT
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
  alias_issuer_mismatch: "externalIdentityConflict.reason.aliasIssuerMismatch",
  alias_stable_mismatch: "externalIdentityConflict.reason.aliasStableMismatch",
  issuer_mismatch: "externalIdentityConflict.reason.issuerMismatch",
  provider_mismatch: "externalIdentityConflict.reason.providerMismatch",
  principal_alias_conflict:
    "externalIdentityConflict.reason.principalAliasConflict",
};

export function externalIdentityConflictReasonKey(
  reason: string
): string | undefined {
  return CONFLICT_REASON_KEYS[reason.trim()];
}

/**
 * The most useful display label for a channel the account is recognized on.
 * Every field is display text; the resource name is only the last fallback.
 */
export function externalAccountRecognizedLabel(
  channel: ExternalAccountChannel
): string {
  return (
    channel.agentDisplayName ||
    channel.botName ||
    channel.channelDisplayName ||
    channel.channel
  );
}
