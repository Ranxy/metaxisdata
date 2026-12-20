package v1

import (
	"context"
	"fmt"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/notification"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestConvertToV1NotificationNamesAndMapsTheEnvelope(t *testing.T) {
	t.Parallel()

	notification := &storepb.Notification{
		Id:          7,
		Parent:      "workspaces/ws",
		RecipientId: 42,
		Severity:    storepb.NotificationSeverity_NOTIFICATION_SEVERITY_ERROR,
		Type:        storepb.NotificationType_NOTIFICATION_TYPE_SCHEMA_SYNC,
		Detail: &storepb.Notification_SchemaSync{SchemaSync: &storepb.SchemaSyncDetail{
			Instance:       "instances/inst1",
			InstanceTitle:  "prod",
			Trigger:        storepb.SyncTrigger_SYNC_TRIGGER_MANUAL,
			InstanceError:  "boom",
			SucceededCount: 3,
			FailedCount:    1,
			Databases: []*storepb.SyncDatabaseResult{
				{
					Database: "databases/inst1/app",
					State:    storepb.SyncDatabaseState_SYNC_DATABASE_STATE_FAILED,
					Error:    "permission denied",
				},
				{
					Database: "databases/inst1/audit",
					State:    storepb.SyncDatabaseState_SYNC_DATABASE_STATE_UNFINISHED,
				},
			},
		}},
	}

	converted := convertToV1Notification(notification, "ws")
	require.Equal(t, "workspaces/ws/notifications/7", converted.GetName())
	require.Equal(t, v1pb.NotificationType_NOTIFICATION_TYPE_SCHEMA_SYNC, converted.GetType())
	require.Equal(t, v1pb.NotificationSeverity_NOTIFICATION_SEVERITY_ERROR, converted.GetSeverity())
	require.Nil(t, converted.GetReadTime())
	require.Equal(t, "instances/inst1", converted.GetSchemaSync().GetInstance())
	require.Equal(t, "prod", converted.GetSchemaSync().GetInstanceTitle())
	require.Equal(t, v1pb.SyncTrigger_SYNC_TRIGGER_MANUAL, converted.GetSchemaSync().GetTrigger())
	require.Equal(t, "boom", converted.GetSchemaSync().GetInstanceError())
	require.Equal(t, int32(3), converted.GetSchemaSync().GetSucceededCount())
	require.Len(t, converted.GetSchemaSync().GetDatabases(), 2)
	require.Equal(t, v1pb.SyncDatabaseState_SYNC_DATABASE_STATE_FAILED, converted.GetSchemaSync().GetDatabases()[0].GetState())
	require.Equal(t, "permission denied", converted.GetSchemaSync().GetDatabases()[0].GetError())
	require.Equal(t, v1pb.SyncDatabaseState_SYNC_DATABASE_STATE_UNFINISHED, converted.GetSchemaSync().GetDatabases()[1].GetState())
}

func TestConvertToV1NotificationMapsAnOpenLineageDetail(t *testing.T) {
	t.Parallel()

	converted := convertToV1Notification(&storepb.Notification{
		Id:     8,
		Parent: "workspaces/ws",
		Type:   storepb.NotificationType_NOTIFICATION_TYPE_OPENLINEAGE,
		Detail: &storepb.Notification_Openlineage{Openlineage: &storepb.OpenLineageDetail{
			Kind:          storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_NAMESPACE_UNMAPPED,
			Namespace:     "mysql://db:3306",
			Dataset:       "shop.orders",
			ApiKey:        "mxd_ol_...ab12",
			ReceivedCount: 10,
			FailedCount:   2,
		}},
	}, "ws")

	require.Equal(t, "workspaces/ws/notifications/8", converted.GetName())
	require.Equal(t, v1pb.NotificationType_NOTIFICATION_TYPE_OPENLINEAGE, converted.GetType())
	require.Equal(t, "mysql://db:3306", converted.GetOpenlineage().GetNamespace())
	require.Equal(t, "shop.orders", converted.GetOpenlineage().GetDataset())
	require.Equal(t, "mxd_ol_...ab12", converted.GetOpenlineage().GetApiKey())
	require.Equal(t, v1pb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_NAMESPACE_UNMAPPED, converted.GetOpenlineage().GetKind())
	require.Equal(t, int32(10), converted.GetOpenlineage().GetReceivedCount())
	require.Equal(t, int32(2), converted.GetOpenlineage().GetFailedCount())
}

func TestConvertToV1NotificationMapsADataQualityDetail(t *testing.T) {
	t.Parallel()

	converted := convertToV1Notification(&storepb.Notification{
		Id:       10,
		Parent:   "workspaces/ws",
		Type:     storepb.NotificationType_NOTIFICATION_TYPE_DATA_QUALITY,
		Severity: storepb.NotificationSeverity_NOTIFICATION_SEVERITY_ERROR,
		Detail: &storepb.Notification_DataQuality{DataQuality: &storepb.DataQualityDetail{
			Kind:            storepb.DataQualityNotificationKind_DATA_QUALITY_NOTIFICATION_KIND_ISSUE_OPENED,
			Rule:            "workspaces/ws/qualityRules/rule1",
			RuleTitle:       "orders status must not be null",
			TargetGuid:      "inst;db;public;orders",
			TargetPath:      "inst1/db1/public/orders.status",
			FromStatus:      storepb.QualityStatus_QUALITY_STATUS_UNSPECIFIED,
			ToStatus:        storepb.QualityStatus_QUALITY_STATUS_FAIL,
			Severity:        storepb.QualitySeverity_QUALITY_SEVERITY_ERROR,
			ObservedValue:   42,
			ObservedUnit:    "rows",
			Issue:           "workspaces/ws/qualityIssues/issue1",
			Execution:       "workspaces/ws/qualityExecutions/42",
			FailedRows:      42,
			TotalRows:       100,
			ErrorCode:       "TIMEOUT",
			FailedRuleCount: 12,
			TotalRuleCount:  40,
			Instance:        "instances/instance_1",
		}},
	}, "ws")

	require.Equal(t, "workspaces/ws/notifications/10", converted.GetName())
	require.Equal(t, v1pb.NotificationType_NOTIFICATION_TYPE_DATA_QUALITY, converted.GetType())
	require.Equal(t, v1pb.NotificationSeverity_NOTIFICATION_SEVERITY_ERROR, converted.GetSeverity())
	detail := converted.GetDataQuality()
	require.NotNil(t, detail)
	require.Equal(t, v1pb.DataQualityNotificationKind_DATA_QUALITY_NOTIFICATION_KIND_ISSUE_OPENED, detail.GetKind())
	require.Equal(t, "workspaces/ws/qualityRules/rule1", detail.GetRule())
	require.Equal(t, "orders status must not be null", detail.GetRuleTitle())
	require.Equal(t, "inst;db;public;orders", detail.GetTargetGuid())
	require.Equal(t, "inst1/db1/public/orders.status", detail.GetTargetPath())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_UNSPECIFIED, detail.GetFromStatus())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, detail.GetToStatus())
	require.Equal(t, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR, detail.GetSeverity())
	require.InDelta(t, 42, detail.GetObservedValue(), 1e-9)
	require.Equal(t, "rows", detail.GetObservedUnit())
	require.Equal(t, "workspaces/ws/qualityIssues/issue1", detail.GetIssue())
	require.Equal(t, "workspaces/ws/qualityExecutions/42", detail.GetExecution())
	require.Equal(t, int64(42), detail.GetFailedRows())
	require.Equal(t, int64(100), detail.GetTotalRows())
	require.Equal(t, "TIMEOUT", detail.GetErrorCode())
	require.Equal(t, int32(12), detail.GetFailedRuleCount())
	require.Equal(t, int32(40), detail.GetTotalRuleCount())
	require.Equal(t, "instances/instance_1", detail.GetInstance())
}

// A notification written by a newer server may carry a detail this build does
// not know; the envelope still has to render.
// An ask notification renders its structured detail, including how many requests and
// which targets the answer covers.
func TestConvertToV1NotificationMapsAQualityAgentAskDetail(t *testing.T) {
	t.Parallel()

	notification := convertToV1Notification(&storepb.Notification{
		Id:       9,
		Type:     storepb.NotificationType_NOTIFICATION_TYPE_DATA_QUALITY_AGENT,
		Severity: storepb.NotificationSeverity_NOTIFICATION_SEVERITY_WARNING,
		Detail: &storepb.Notification_QualityAgentAsk{QualityAgentAsk: &storepb.QualityAgentAskDetail{
			Agent:        "workspaces/ws/qualityAgents/a1",
			Ask:          "workspaces/ws/qualityAgentAsks/ask1",
			Kind:         3,
			Title:        "Drafts need a decision",
			Question:     "Approve the drafts?",
			RequestCount: 2,
			Targets:      []string{"inst;db;;orders"},
			Options:      []string{"Keep it", "Pause it"},
		}},
	}, "ws")
	detail := notification.GetQualityAgentAsk()
	require.NotNil(t, detail)
	require.Equal(t, "workspaces/ws/qualityAgentAsks/ask1", detail.GetAsk())
	require.Equal(t, int32(3), detail.GetKind())
	require.Equal(t, int32(2), detail.GetRequestCount())
	require.Equal(t, []string{"inst;db;;orders"}, detail.GetTargets())
	require.Equal(t, []string{"Keep it", "Pause it"}, detail.GetOptions())
}

func TestConvertToV1NotificationMapsAQualityAgentGroupBindingDetail(t *testing.T) {
	t.Parallel()

	converted := convertToV1Notification(&storepb.Notification{
		Id:       12,
		Parent:   "workspaces/ws",
		Type:     storepb.NotificationType_NOTIFICATION_TYPE_QUALITY_AGENT_GROUP_BINDING,
		Severity: storepb.NotificationSeverity_NOTIFICATION_SEVERITY_INFO,
		Detail: &storepb.Notification_QualityAgentGroupBinding{QualityAgentGroupBinding: &storepb.QualityAgentGroupBindingDetail{
			Agent:        "workspaces/ws/qualityAgents/a1",
			AgentName:    "Agent A",
			GroupBinding: "workspaces/ws/qualityAgents/a1/groupBindings/gb1",
			ChatTitle:    "Data team",
			State:        "pending",
			Reason:       "awaiting_approval",
		}},
	}, "ws")

	require.Equal(t, "workspaces/ws/notifications/12", converted.GetName())
	require.Equal(t, v1pb.NotificationType_NOTIFICATION_TYPE_QUALITY_AGENT_GROUP_BINDING, converted.GetType())
	require.Equal(t, v1pb.NotificationSeverity_NOTIFICATION_SEVERITY_INFO, converted.GetSeverity())
	detail := converted.GetQualityAgentGroupBinding()
	require.NotNil(t, detail)
	require.Equal(t, "workspaces/ws/qualityAgents/a1", detail.GetAgent())
	require.Equal(t, "Agent A", detail.GetAgentName())
	require.Equal(t, "workspaces/ws/qualityAgents/a1/groupBindings/gb1", detail.GetGroupBinding())
	require.Equal(t, "Data team", detail.GetChatTitle())
	require.Equal(t, "pending", detail.GetState())
	require.Equal(t, "awaiting_approval", detail.GetReason())
}

func TestConvertToV1NotificationWithoutAKnownDetail(t *testing.T) {
	t.Parallel()

	converted := convertToV1Notification(&storepb.Notification{Id: 9, Parent: "workspaces/ws"}, "ws")
	require.Equal(t, "workspaces/ws/notifications/9", converted.GetName())
	require.Nil(t, converted.GetDetail())
	require.Equal(t, v1pb.NotificationType_NOTIFICATION_TYPE_UNSPECIFIED, converted.GetType())
	require.Equal(t, v1pb.NotificationSeverity_NOTIFICATION_SEVERITY_UNSPECIFIED, converted.GetSeverity())
}

func TestConvertToV1NotificationHandlesNil(t *testing.T) {
	t.Parallel()

	require.Nil(t, convertToV1Notification(nil, "ws"))
}

// A mark-read batch is refused on its own shape before anything is read: the request
// body limit allows tens of thousands of names, and each one would be an id in the
// update's array. The nil store proves no query runs for a malformed batch.
func TestBatchMarkNotificationsReadValidatesTheBatch(t *testing.T) {
	t.Parallel()

	service := NewNotificationService(nil, nil)
	ctx := context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{ID: 7})

	_, err := service.BatchMarkNotificationsRead(ctx, connect.NewRequest(&v1pb.BatchMarkNotificationsReadRequest{
		Parent: "workspaces/-",
	}))
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeInvalidArgument, connectErr.Code(), "an empty batch is refused")

	tooMany := make([]string, maxNotificationsPerBatch+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("workspaces/ws/notifications/%d", i+1)
	}
	_, err = service.BatchMarkNotificationsRead(ctx, connect.NewRequest(&v1pb.BatchMarkNotificationsReadRequest{
		Parent: "workspaces/-",
		Names:  tooMany,
	}))
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeInvalidArgument, connectErr.Code(), "an over-long batch is refused")
}

func TestFormatNotificationRoundTrips(t *testing.T) {
	t.Parallel()

	name := common.FormatNotification("ws", 12)
	require.Equal(t, "workspaces/ws/notifications/12", name)
	id, err := common.GetNotificationID(name)
	require.NoError(t, err)
	require.Equal(t, int64(12), id)

	_, err = common.GetNotificationID("workspaces/ws/notifications/abc")
	require.Error(t, err)
	_, err = common.GetNotificationID("notifications/12")
	require.Error(t, err)
}

// A streamed message is the same envelope the list serves, so a client renders both
// with one code path.
func TestConvertToV1NotificationEventNamesAndCounts(t *testing.T) {
	t.Parallel()

	converted := convertToV1NotificationEvent(notification.Event{
		Notification: &storepb.Notification{
			Id:       9,
			Parent:   "workspaces/ws",
			Type:     storepb.NotificationType_NOTIFICATION_TYPE_SCHEMA_SYNC,
			Severity: storepb.NotificationSeverity_NOTIFICATION_SEVERITY_INFO,
			Detail: &storepb.Notification_SchemaSync{
				SchemaSync: &storepb.SchemaSyncDetail{Instance: "instances/inst1"},
			},
		},
		UnreadCount: 4,
		UnseenCount: 2,
		CountsKnown: true,
	}, "ws")

	event, ok := converted.GetEvent().(*v1pb.SubscribeNotificationsResponse_Notification)
	require.True(t, ok)
	require.Equal(t, "workspaces/ws/notifications/9", event.Notification.GetNotification().GetName())
	require.Equal(t, "instances/inst1", event.Notification.GetNotification().GetSchemaSync().GetInstance())
	require.Equal(t, int32(4), event.Notification.GetUnreadCount())
	require.Equal(t, int32(2), event.Notification.GetUnseenCount())
}

// A count the store could not answer must stay absent rather than arrive as a zero
// the client would read as "everything is read".
func TestConvertToV1NotificationEventWithoutACount(t *testing.T) {
	t.Parallel()

	converted := convertToV1NotificationEvent(notification.Event{
		Notification: &storepb.Notification{Id: 3, Parent: "workspaces/ws"},
	}, "ws")

	event, ok := converted.GetEvent().(*v1pb.SubscribeNotificationsResponse_Notification)
	require.True(t, ok)
	require.Nil(t, event.Notification.UnreadCount)
	require.Equal(t, int32(0), event.Notification.GetUnreadCount())
	require.Nil(t, event.Notification.UnseenCount)
	require.Equal(t, int32(0), event.Notification.GetUnseenCount())
}

// Opening the inbox is a write to the caller's own watermark, so it is refused without
// credentials like every other method here — before the store is touched, which the nil
// store proves: reaching the update would panic instead of answering.
func TestMarkNotificationsSeenRequiresAuthentication(t *testing.T) {
	t.Parallel()

	service := NewNotificationService(nil, nil)
	_, err := service.MarkNotificationsSeen(context.Background(), connect.NewRequest(&v1pb.MarkNotificationsSeenRequest{
		Parent: "workspaces/-",
	}))

	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeUnauthenticated, connectErr.Code())
}

// A subscription is not reachable without credentials: the handler refuses before it
// registers anything or reads the store.
func TestSubscribeNotificationsRequiresAuthentication(t *testing.T) {
	t.Parallel()

	service := NewNotificationService(nil, fakeSubscriptions{})
	err := service.SubscribeNotifications(context.Background(), connect.NewRequest(&v1pb.SubscribeNotificationsRequest{
		Parent: "workspaces/-",
	}), nil)

	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeUnauthenticated, connectErr.Code())
}

// A service built without a push channel refuses the stream instead of accepting one that
// could never deliver anything. The nil store proves the refusal comes before the
// workspace read: a request that reached that read would panic instead of answering.
func TestSubscribeNotificationsWithoutAPushChannel(t *testing.T) {
	t.Parallel()

	service := NewNotificationService(nil, nil)
	ctx := context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{ID: 7})
	err := service.SubscribeNotifications(ctx, connect.NewRequest(&v1pb.SubscribeNotificationsRequest{
		Parent: "workspaces/-",
	}), nil)

	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeUnimplemented, connectErr.Code())
}

// fakeSubscriptions satisfies the push interface. Nothing is asserted through it: the
// scope it would record is covered end to end, by the integration test that connects two
// principals at once, because reaching the registration needs a workspace read.
type fakeSubscriptions struct{}

func (fakeSubscriptions) Subscribe(int) (<-chan notification.Event, func(), error) {
	events := make(chan notification.Event)
	return events, func() {}, nil
}
