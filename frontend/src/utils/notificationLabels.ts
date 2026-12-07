/**
 * The notification vocabulary an administrator reads: channel kinds, event
 * types, severities and delivery states, plus the subscription summary the
 * channel row prints.
 *
 * These used to be private functions in a 2,400-line view, so neither the
 * enum-to-copy mapping nor the fallbacks could be tested without mounting it.
 * The translate-dependent readings take the caller's `t`, which keeps the
 * module pure.
 */

import {
  type NotificationChannel,
  NotificationChannelKind,
  NotificationDeliveryState,
  NotificationSeverity,
  NotificationType,
} from "@/types/proto-es/v1/notification_service_pb";
import type { Translate } from "@/utils/i18n";

/** The channel kinds a channel can be created as, in the order the form lists them. */
export function channelKindOptions(
  t: Translate
): { value: NotificationChannelKind; label: string }[] {
  return [
    NotificationChannelKind.WEBHOOK,
    NotificationChannelKind.DINGTALK,
    NotificationChannelKind.WECOM,
    NotificationChannelKind.FEISHU,
    NotificationChannelKind.EMAIL,
  ].map((value) => ({ value, label: channelKindLabel(value, t) }));
}

/** The label of a channel kind, or `—` for a kind this build does not know. */
export function channelKindLabel(
  kind: NotificationChannelKind,
  t: Translate
): string {
  switch (kind) {
    case NotificationChannelKind.WEBHOOK:
      return t("notificationSettings.kindWebhook");
    case NotificationChannelKind.DINGTALK:
      return t("notificationSettings.kindDingTalk");
    case NotificationChannelKind.WECOM:
      return t("notificationSettings.kindWeCom");
    case NotificationChannelKind.FEISHU:
      return t("notificationSettings.kindFeishu");
    case NotificationChannelKind.EMAIL:
      return t("notificationSettings.kindEmail");
    default:
      return "—";
  }
}

/**
 * The event types a channel may subscribe to. The weekly digest is opt-in: an
 * empty list means every event type except it, so a channel receives it only
 * when the box is ticked.
 */
export function eventTypeOptions(
  t: Translate
): { value: NotificationType; label: string }[] {
  return [
    {
      value: NotificationType.DATA_QUALITY,
      label: t("notificationSettings.eventDataQuality"),
    },
    {
      value: NotificationType.DATA_QUALITY_DIGEST,
      label: t("notificationSettings.eventDataQualityDigest"),
    },
    {
      value: NotificationType.SCHEMA_SYNC,
      label: t("notificationSettings.eventSchemaSync"),
    },
    {
      value: NotificationType.OPENLINEAGE,
      label: t("notificationSettings.eventOpenLineage"),
    },
    {
      value: NotificationType.REPORT,
      label: t("notificationSettings.eventReport"),
    },
  ];
}

/**
 * Routing rules select events by audience, and the digest has none: it is one
 * workspace summary delivered to the channels that opt in, never per person.
 */
export function routeEventTypeOptions(
  t: Translate
): { value: NotificationType; label: string }[] {
  return eventTypeOptions(t).filter(
    (option) => option.value !== NotificationType.DATA_QUALITY_DIGEST
  );
}

/** The label of an event type, or `—` for a type this build does not know. */
export function eventTypeLabel(value: NotificationType, t: Translate): string {
  switch (value) {
    case NotificationType.DATA_QUALITY:
      return t("notificationSettings.eventDataQuality");
    case NotificationType.DATA_QUALITY_DIGEST:
      return t("notificationSettings.eventDataQualityDigest");
    case NotificationType.SCHEMA_SYNC:
      return t("notificationSettings.eventSchemaSync");
    case NotificationType.OPENLINEAGE:
      return t("notificationSettings.eventOpenLineage");
    case NotificationType.REPORT:
      return t("notificationSettings.eventReport");
    default:
      return "—";
  }
}

/** The label of a minimum-severity threshold; the zero value reads as "any". */
export function severityLabel(
  value: NotificationSeverity,
  t: Translate
): string {
  switch (value) {
    case NotificationSeverity.INFO:
      return t("notificationSettings.severityInfo");
    case NotificationSeverity.WARNING:
      return t("notificationSettings.severityWarning");
    case NotificationSeverity.ERROR:
      return t("notificationSettings.severityError");
    default:
      return t("notificationSettings.severityAny");
  }
}

/** The label of a delivery state, or `—` for a state this build does not know. */
export function deliveryStateLabel(
  state: NotificationDeliveryState,
  t: Translate
): string {
  switch (state) {
    case NotificationDeliveryState.PENDING:
      return t("notificationSettings.statePending");
    case NotificationDeliveryState.SENDING:
      return t("notificationSettings.stateSending");
    case NotificationDeliveryState.SENT:
      return t("notificationSettings.stateSent");
    case NotificationDeliveryState.DEAD:
      return t("notificationSettings.stateDead");
    default:
      return "—";
  }
}

/** The badge variant that reads a delivery state at a glance. */
export function deliveryStateVariant(
  state: NotificationDeliveryState
): "default" | "secondary" | "destructive" | "outline" {
  switch (state) {
    case NotificationDeliveryState.SENT:
      return "default";
    case NotificationDeliveryState.DEAD:
      return "destructive";
    case NotificationDeliveryState.SENDING:
      return "outline";
    default:
      return "secondary";
  }
}

/** What a channel subscribes to, e.g. `Data quality · Warning`. */
export function subscriptionLabel(
  channel: NotificationChannel,
  t: Translate,
  separator: string
): string {
  const types =
    channel.eventTypes.length === 0
      ? t("notificationSettings.allEvents")
      : channel.eventTypes
          .map((value) => eventTypeLabel(value, t))
          .join(separator);
  return `${types} · ${severityLabel(channel.minSeverity, t)}`;
}
