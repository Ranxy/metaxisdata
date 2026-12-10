//go:build integration

package qualityagent

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// TestQualityAgentHTTPServerWorkspaceReport drives the whole workspace path through
// the real server: the workspace switch and the capability enable the tools, the real
// runner wakes the owner conversation, the fake provider drafts, edits and publishes a
// file in the sandbox, and the owner reads exactly the published text.
func TestQualityAgentHTTPServerWorkspaceReport(t *testing.T) {
	f := newHTTPAgentFixtureWithOptions(t, httpAgentFixtureOptions{
		capabilities: []string{"patrol", "workspace"},
		sandbox:      true,
	})

	// The switch is a workspace setting; read it back through the public API so the
	// fixture's write and the runner's read share the same stored value.
	profile, err := f.settings.GetWorkspaceProfileSetting(f.ctx, withToken(f.adminToken,
		&v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	require.True(t, profile.Msg.GetDataQuality().GetAgentSandboxEnabled())

	_, err = f.dataQuality.SendQualityAgentMessage(f.ctx, withToken(f.ownerToken, &v1pb.SendQualityAgentMessageRequest{
		Name:        f.agentName,
		MessageBody: "[workspace report] write a short report about the target",
	}))
	require.NoError(t, err)

	var published *v1pb.QualityAgentSessionMessage
	require.Eventually(t, func() bool {
		conversation, err := f.dataQuality.ListQualityAgentConversationMessages(f.ctx, withToken(f.ownerToken,
			&v1pb.ListQualityAgentConversationMessagesRequest{Parent: f.agentName, PageSize: 100}))
		if err != nil {
			return false
		}
		for _, message := range conversation.Msg.GetQualityAgentConversationMessages() {
			if message.GetIntent() == v1pb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT &&
				len(message.GetReports()) > 0 {
				published = message
				return true
			}
		}
		return false
	}, 120*time.Second, 500*time.Millisecond,
		"the published report never reached the owner conversation: %s", f.env.ServerLogs())

	require.Equal(t, v1pb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT, published.GetRole())
	require.Empty(t, published.GetContent(), "the report body lives in the artifact")
	require.Len(t, published.GetReports(), 1)
	reportName := published.GetReports()[0].GetName()
	content, err := f.reports.GetReportContent(f.ctx, withToken(f.ownerToken,
		&v1pb.GetReportContentRequest{Name: reportName}))
	require.NoError(t, err)
	require.Contains(t, string(content.Msg.GetContent()), "# Quality report")
	require.Contains(t, string(content.Msg.GetContent()), "- one fact")

	// The report is the answer: the model's closing sentence is written to the
	// work-session transcript as an internal row, and the owner conversation never
	// exposes raw tool calls.
	require.Empty(t, published.GetToolCalls())
	conversationSession, err := f.env.Store.EnsureQualityAgentConversation(f.ctx, f.workspaceID, f.agent.ID)
	require.NoError(t, err)
	// The card is committed when the publish tool returns; the sentence belongs to
	// the model turn that follows it, so its row trails the card the owner sees and
	// the read has to wait for the wake to finish writing it.
	var closing *store.QualityAgentTranscriptMessage
	require.Eventually(t, func() bool {
		closing = nil
		messages, err := f.env.Store.ListQualityAgentTranscriptMessages(f.ctx, &store.FindQualityAgentTranscriptMessage{
			SessionID: conversationSession.ID,
			Limit:     200,
		})
		if err != nil {
			return false
		}
		for _, message := range messages {
			if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT &&
				message.Content == "published" {
				closing = message
			}
		}
		return closing != nil
	}, 60*time.Second, 100*time.Millisecond,
		"the model's closing sentence is never recorded: %s", f.env.ServerLogs())
	require.Equal(t, storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL, closing.Audience,
		"the closing sentence stays internal once the report was published")
}
