//go:build integration

package qualityagent

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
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

	_, err := f.dataQuality.SendQualityAgentMessage(f.ctx, withToken(f.ownerToken, &v1pb.SendQualityAgentMessageRequest{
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
				strings.Contains(message.GetContent(), "Quality report") {
				published = message
				return true
			}
		}
		return false
	}, 120*time.Second, 500*time.Millisecond,
		"the published report never reached the owner conversation: %s", f.env.ServerLogs())

	require.Equal(t, v1pb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT, published.GetRole())
	require.Contains(t, published.GetContent(), "# Quality report")
	require.Contains(t, published.GetContent(), "- one fact")

	// The report is the answer: the model's closing sentence is internal, and the
	// owner conversation never exposes raw tool calls.
	require.Empty(t, published.GetToolCalls())
	conversation, err := f.dataQuality.ListQualityAgentConversationMessages(f.ctx, withToken(f.ownerToken,
		&v1pb.ListQualityAgentConversationMessagesRequest{Parent: f.agentName, PageSize: 100}))
	require.NoError(t, err)
	for _, message := range conversation.Msg.GetQualityAgentConversationMessages() {
		require.NotEqual(t, "published", strings.TrimSpace(message.GetContent()),
			"the closing sentence must stay internal once the report was published")
	}
}
