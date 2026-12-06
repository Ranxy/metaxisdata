import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import {
  type NotificationChannel,
  NotificationChannelKind,
  NotificationChannelSchema,
  NotificationDeliveryState,
  NotificationSeverity,
  NotificationType,
} from "@/types/proto-es/v1/notification_service_pb";
import type { Translate } from "@/utils/i18n";
import {
  channelKindLabel,
  channelKindOptions,
  deliveryStateLabel,
  deliveryStateVariant,
  eventTypeLabel,
  eventTypeOptions,
  routeEventTypeOptions,
  severityLabel,
  subscriptionLabel,
} from "./notificationLabels";

/** The key is the contract: a wrong key renders the wrong copy. */
const t: Translate = (key) => key;

function channel(
  eventTypes: NotificationType[],
  minSeverity: NotificationSeverity
): NotificationChannel {
  return create(NotificationChannelSchema, { eventTypes, minSeverity });
}

describe("channelKindLabel", () => {
  it("maps every kind a channel can be created as", () => {
    expect(channelKindLabel(NotificationChannelKind.WEBHOOK, t)).toBe(
      "notificationSettings.kindWebhook"
    );
    expect(channelKindLabel(NotificationChannelKind.DINGTALK, t)).toBe(
      "notificationSettings.kindDingTalk"
    );
    expect(channelKindLabel(NotificationChannelKind.WECOM, t)).toBe(
      "notificationSettings.kindWeCom"
    );
    expect(channelKindLabel(NotificationChannelKind.FEISHU, t)).toBe(
      "notificationSettings.kindFeishu"
    );
    expect(channelKindLabel(NotificationChannelKind.EMAIL, t)).toBe(
      "notificationSettings.kindEmail"
    );
  });

  it("falls back to a dash for a kind this build does not know", () => {
    expect(channelKindLabel(NotificationChannelKind.UNSPECIFIED, t)).toBe("—");
  });

  it("lists the kinds in the order the create form offers them", () => {
    const options = channelKindOptions(t);
    expect(options.map((option) => option.value)).toEqual([
      NotificationChannelKind.WEBHOOK,
      NotificationChannelKind.DINGTALK,
      NotificationChannelKind.WECOM,
      NotificationChannelKind.FEISHU,
      NotificationChannelKind.EMAIL,
    ]);
    expect(options[0].label).toBe("notificationSettings.kindWebhook");
  });
});

describe("eventTypeLabel", () => {
  it("maps every event type a channel can subscribe to", () => {
    expect(eventTypeLabel(NotificationType.DATA_QUALITY, t)).toBe(
      "notificationSettings.eventDataQuality"
    );
    expect(eventTypeLabel(NotificationType.DATA_QUALITY_DIGEST, t)).toBe(
      "notificationSettings.eventDataQualityDigest"
    );
    expect(eventTypeLabel(NotificationType.SCHEMA_SYNC, t)).toBe(
      "notificationSettings.eventSchemaSync"
    );
    expect(eventTypeLabel(NotificationType.OPENLINEAGE, t)).toBe(
      "notificationSettings.eventOpenLineage"
    );
    expect(eventTypeLabel(NotificationType.REPORT, t)).toBe(
      "notificationSettings.eventReport"
    );
  });

  it("falls back to a dash for a type this build does not know", () => {
    expect(eventTypeLabel(NotificationType.UNSPECIFIED, t)).toBe("—");
  });

  it("offers the digest only where the subscription list is rendered", () => {
    expect(eventTypeOptions(t).map((option) => option.value)).toEqual([
      NotificationType.DATA_QUALITY,
      NotificationType.DATA_QUALITY_DIGEST,
      NotificationType.SCHEMA_SYNC,
      NotificationType.OPENLINEAGE,
      NotificationType.REPORT,
    ]);
    expect(routeEventTypeOptions(t).map((option) => option.value)).toEqual([
      NotificationType.DATA_QUALITY,
      NotificationType.SCHEMA_SYNC,
      NotificationType.OPENLINEAGE,
      NotificationType.REPORT,
    ]);
  });
});

describe("severityLabel", () => {
  it("maps the thresholds a subscription can set", () => {
    expect(severityLabel(NotificationSeverity.INFO, t)).toBe(
      "notificationSettings.severityInfo"
    );
    expect(severityLabel(NotificationSeverity.WARNING, t)).toBe(
      "notificationSettings.severityWarning"
    );
    expect(severityLabel(NotificationSeverity.ERROR, t)).toBe(
      "notificationSettings.severityError"
    );
  });

  it("reads the zero value as any severity", () => {
    expect(severityLabel(NotificationSeverity.UNSPECIFIED, t)).toBe(
      "notificationSettings.severityAny"
    );
  });
});

describe("deliveryStateLabel", () => {
  it("maps the delivery lifecycle", () => {
    expect(deliveryStateLabel(NotificationDeliveryState.PENDING, t)).toBe(
      "notificationSettings.statePending"
    );
    expect(deliveryStateLabel(NotificationDeliveryState.SENDING, t)).toBe(
      "notificationSettings.stateSending"
    );
    expect(deliveryStateLabel(NotificationDeliveryState.SENT, t)).toBe(
      "notificationSettings.stateSent"
    );
    expect(deliveryStateLabel(NotificationDeliveryState.DEAD, t)).toBe(
      "notificationSettings.stateDead"
    );
  });

  it("falls back to a dash for a state this build does not know", () => {
    expect(deliveryStateLabel(NotificationDeliveryState.UNSPECIFIED, t)).toBe(
      "—"
    );
  });
});

describe("deliveryStateVariant", () => {
  it("gives a dead delivery the destructive badge and the rest a quiet one", () => {
    expect(deliveryStateVariant(NotificationDeliveryState.SENT)).toBe(
      "default"
    );
    expect(deliveryStateVariant(NotificationDeliveryState.DEAD)).toBe(
      "destructive"
    );
    expect(deliveryStateVariant(NotificationDeliveryState.SENDING)).toBe(
      "outline"
    );
    expect(deliveryStateVariant(NotificationDeliveryState.PENDING)).toBe(
      "secondary"
    );
    expect(deliveryStateVariant(NotificationDeliveryState.UNSPECIFIED)).toBe(
      "secondary"
    );
  });
});

describe("subscriptionLabel", () => {
  it("reads an empty subscription list as every event type", () => {
    expect(
      subscriptionLabel(channel([], NotificationSeverity.UNSPECIFIED), t, ", ")
    ).toBe("notificationSettings.allEvents · notificationSettings.severityAny");
  });

  it("joins the subscribed types with the list separator", () => {
    expect(
      subscriptionLabel(
        channel(
          [NotificationType.DATA_QUALITY, NotificationType.SCHEMA_SYNC],
          NotificationSeverity.WARNING
        ),
        t,
        ", "
      )
    ).toBe(
      "notificationSettings.eventDataQuality, notificationSettings.eventSchemaSync · notificationSettings.severityWarning"
    );
  });
});
