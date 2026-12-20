package v1

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestValidateQualityAgentChannelCredentials(t *testing.T) {
	t.Parallel()

	displayName, appID, secret, err := validateQualityAgentChannelCredentials(" Feishu ", " cli_1 ", " s3cret ")
	require.NoError(t, err)
	require.Equal(t, "Feishu", displayName)
	require.Equal(t, "cli_1", appID)
	require.Equal(t, "s3cret", secret)

	for _, testCase := range []struct {
		name, display, app, secret string
	}{
		{"no name", "", "cli_1", "s"},
		{"no app", "Feishu", "", "s"},
		{"no secret", "Feishu", "cli_1", " "},
	} {
		_, _, _, err := validateQualityAgentChannelCredentials(testCase.display, testCase.app, testCase.secret)
		require.Error(t, err, testCase.name)
	}
}

func TestParseQualityAgentChannelName(t *testing.T) {
	t.Parallel()

	workspace, id, err := parseQualityAgentChannelName("workspaces/ws-1/qualityAgentChannels/ch-1")
	require.NoError(t, err)
	require.Equal(t, "ws-1", workspace)
	require.Equal(t, "ch-1", id)
	_, _, err = parseQualityAgentChannelName("workspaces/ws-1/qualityAgents/a")
	require.Error(t, err)
}

func TestQualityAgentChannelViewIsWriteOnlyAndCarriesBinding(t *testing.T) {
	t.Parallel()

	now := time.Unix(1000, 0).UTC()
	boundBy, owner := int32(7), int32(9)
	service := NewAgentChannelService(nil, nil)
	view := service.channelToV1("ws-1", &store.QualityAgentChannelMessage{
		ResourceID:      "ch-1",
		DisplayName:     "Feishu app",
		AppID:           "cli_1",
		HasAppSecret:    true,
		BotOpenID:       "ou_bot",
		BotName:         "Bot",
		TenantKey:       "tenant",
		Status:          storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED,
		AgentID:         5,
		AgentResourceID: "agent-1",
		BoundBy:         &boundBy,
		BoundAt:         &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}, &store.QualityAgentExternalIdentityMessage{
		PrincipalID: owner,
		DisplayName: "Owner",
	})
	require.Equal(t, "workspaces/ws-1/qualityAgentChannels/ch-1", view.GetName())
	require.True(t, view.GetHasAppSecret())
	require.Equal(t, "workspaces/ws-1/qualityAgents/agent-1", view.GetAgent())
	require.Equal(t, "users/7", view.GetBoundBy())
	require.True(t, view.GetCallerLinked())
	require.Equal(t, "Owner", view.GetCallerDisplayName())
	require.Equal(t, v1pb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED, view.GetStatus())
	require.Equal(t, timestamppb.New(now), view.GetBoundAt())
}

func TestConvertQualityAgentOwnershipNotification(t *testing.T) {
	t.Parallel()

	notification := &storepb.Notification{
		Type:     storepb.NotificationType_NOTIFICATION_TYPE_QUALITY_AGENT_OWNERSHIP,
		Severity: storepb.NotificationSeverity_NOTIFICATION_SEVERITY_INFO,
		Detail: &storepb.Notification_QualityAgentOwnership{
			QualityAgentOwnership: &storepb.QualityAgentOwnershipDetail{
				Agent:             "workspaces/ws/qualityAgents/a",
				AgentName:         "Agent",
				PreviousOwnerName: "Old",
				NewOwnerName:      "New",
			},
		},
	}
	view := convertToV1Notification(notification, "ws")
	require.Equal(t, v1pb.NotificationType_NOTIFICATION_TYPE_QUALITY_AGENT_OWNERSHIP, view.GetType())
	require.NotNil(t, view.GetQualityAgentOwnership())
	require.Equal(t, "Agent", view.GetQualityAgentOwnership().GetAgentName())
	require.Equal(t, "Old", view.GetQualityAgentOwnership().GetPreviousOwnerName())
	require.Equal(t, "New", view.GetQualityAgentOwnership().GetNewOwnerName())
}

func TestQualityAgentIMSwitchesResolveFromTheWorkspaceSetting(t *testing.T) {
	t.Parallel()

	resolved := resolveDataQualitySetting(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{
			QualityAgentImEnabled: true,
			FeishuGuestReadOnly:   true,
		},
	})
	converted := convertDataQualitySetting(resolved)
	require.True(t, converted.GetQualityAgentImEnabled())
	require.True(t, converted.GetFeishuGuestReadOnly())

	defaults := convertDataQualitySetting(resolveDataQualitySetting(&storepb.WorkspaceProfileSetting{}))
	require.False(t, defaults.GetQualityAgentImEnabled())
	require.False(t, defaults.GetFeishuGuestReadOnly())
}
