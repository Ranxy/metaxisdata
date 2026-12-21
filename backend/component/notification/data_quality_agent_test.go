package notification

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func TestSendQualityAgentGroupBindingCarriesTypeSeverityAndDetail(t *testing.T) {
	t.Parallel()

	fake := &fakeStore{workspaceID: "ws-1"}
	service := newServiceWithStore(fake)
	long := strings.Repeat("x", MaxErrorBytes+100)
	detail := &storepb.QualityAgentGroupBindingDetail{
		Agent:        " workspaces/ws-1/qualityAgents/a1 ",
		AgentName:    long,
		GroupBinding: " workspaces/ws-1/qualityAgents/a1/groupBindings/gb1 ",
		ChatTitle:    "数据治理群",
		State:        " pending ",
		Reason:       " awaiting_approval ",
	}
	key := "dqagent:group-binding:gb1:pending:awaiting_approval"

	require.NoError(t, service.SendQualityAgentGroupBinding(context.Background(), 42, key, detail))
	require.Len(t, fake.created, 1)
	message := fake.created[0]
	require.Equal(t, storepb.NotificationType_NOTIFICATION_TYPE_QUALITY_AGENT_GROUP_BINDING, message.GetType())
	require.Equal(t, storepb.NotificationSeverity_NOTIFICATION_SEVERITY_INFO, message.GetSeverity())
	require.Equal(t, int32(42), message.GetRecipientId())
	require.Equal(t, key, message.GetDedupeKey())
	require.Equal(t, "workspaces/ws-1", message.GetParent())
	require.NotNil(t, message.GetQualityAgentGroupBinding())
	require.Equal(t, "workspaces/ws-1/qualityAgents/a1", message.GetQualityAgentGroupBinding().GetAgent())
	require.Equal(t, "workspaces/ws-1/qualityAgents/a1/groupBindings/gb1", message.GetQualityAgentGroupBinding().GetGroupBinding())
	require.Equal(t, "数据治理群", message.GetQualityAgentGroupBinding().GetChatTitle())
	require.Equal(t, "pending", message.GetQualityAgentGroupBinding().GetState())
	require.Equal(t, "awaiting_approval", message.GetQualityAgentGroupBinding().GetReason())
	// The row lives forever, so a long display name is bounded at the door.
	require.Equal(t, long[:MaxErrorBytes], message.GetQualityAgentGroupBinding().GetAgentName())

	// A repeated lifecycle notice with the same key is suppressed.
	require.NoError(t, service.SendQualityAgentGroupBinding(context.Background(), 42, key, detail))
	require.Len(t, fake.created, 1)
}

func TestSendQualityAgentGroupBindingValidatesInput(t *testing.T) {
	t.Parallel()

	fake := &fakeStore{workspaceID: "ws-1"}
	service := newServiceWithStore(fake)
	detail := &storepb.QualityAgentGroupBindingDetail{Agent: "workspaces/ws-1/qualityAgents/a1"}

	require.Error(t, service.SendQualityAgentGroupBinding(context.Background(), 0, "key", detail),
		"an owner is required")
	require.Error(t, service.SendQualityAgentGroupBinding(context.Background(), 42, "key", nil),
		"a detail is required")
	require.Empty(t, fake.created)
}

func TestQualityAgentGroupBindingMessageKeepsNilDetail(t *testing.T) {
	t.Parallel()

	message := QualityAgentGroupBindingMessage(storepb.NotificationSeverity_NOTIFICATION_SEVERITY_INFO, nil)
	require.Equal(t, storepb.NotificationType_NOTIFICATION_TYPE_QUALITY_AGENT_GROUP_BINDING, message.GetType())
	require.Equal(t, storepb.NotificationSeverity_NOTIFICATION_SEVERITY_INFO, message.GetSeverity())
	require.Nil(t, message.GetQualityAgentGroupBinding())
	require.Zero(t, message.GetRecipientId())
}
