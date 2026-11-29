//go:build integration

package qualityagent

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// TestQualityAgentHTTPServerWorkspaceFiles drives the whole file delivery path
// through the real server: the agent writes a CSV in its sandbox workspace,
// uploads it into durable storage, attaches the returned file id to an owner
// message, and the owner reads the attachment on the message and downloads its
// exact bytes.
func TestQualityAgentHTTPServerWorkspaceFiles(t *testing.T) {
	const content = "id,name\n1,alpha\n2,beta\n"
	f := newHTTPAgentFixtureWithOptions(t, httpAgentFixtureOptions{
		capabilities: []string{"patrol", "workspace"},
		sandbox:      true,
	})

	_, err := f.dataQuality.SendQualityAgentMessage(f.ctx, withToken(f.ownerToken, &v1pb.SendQualityAgentMessageRequest{
		Name:        f.agentName,
		MessageBody: "[workspace files] export the extracted rows",
	}))
	require.NoError(t, err)

	var delivered *v1pb.QualityAgentSessionMessage
	require.Eventually(t, func() bool {
		conversation, err := f.dataQuality.ListQualityAgentConversationMessages(f.ctx, withToken(f.ownerToken,
			&v1pb.ListQualityAgentConversationMessagesRequest{Parent: f.agentName, PageSize: 100}))
		if err != nil {
			return false
		}
		for _, message := range conversation.Msg.GetQualityAgentConversationMessages() {
			if len(message.GetAttachments()) > 0 {
				delivered = message
				return true
			}
		}
		return false
	}, 120*time.Second, 500*time.Millisecond,
		"the delivered file never reached the owner conversation: %s", f.env.ServerLogs())

	require.Equal(t, "The extracted rows are in the attachment.", delivered.GetContent())
	require.Len(t, delivered.GetAttachments(), 1)
	file := delivered.GetAttachments()[0]
	require.Equal(t, "data.csv", file.GetDisplayName())
	require.Equal(t, "text/csv", file.GetContentType())
	require.Equal(t, int64(len(content)), file.GetSizeBytes())
	require.True(t, strings.HasPrefix(file.GetName(), "workspaces/"+f.workspaceID+"/qualityAgentFiles/"),
		"the attachment carries the file resource name, got %q", file.GetName())
	require.NotNil(t, file.GetCreateTime())

	// The message's attachment is a join row, not a second copy of the file: the
	// transcript row and the file row are linked by quality_agent_message_attachment.
	conversationSession, err := f.env.Store.EnsureQualityAgentConversation(f.ctx, f.workspaceID, f.agent.ID)
	require.NoError(t, err)
	storedMessages, err := f.env.Store.ListQualityAgentTranscriptMessages(f.ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID: conversationSession.ID,
		Limit:     200,
	})
	require.NoError(t, err)
	messageIDs := make([]int64, 0, len(storedMessages))
	for _, message := range storedMessages {
		messageIDs = append(messageIDs, message.ID)
	}
	filesByMessage, err := f.env.Store.ListQualityAgentMessageAttachments(f.ctx, messageIDs)
	require.NoError(t, err)
	var linked bool
	for _, files := range filesByMessage {
		for _, linkedFile := range files {
			if linkedFile.ResourceID == resourceIDFromName(file.GetName()) {
				linked = true
			}
		}
	}
	require.True(t, linked, "the delivered message and the stored file are linked by one attachment row")

	// The owner downloads exactly the bytes the agent wrote.
	stream, err := f.dataQuality.DownloadQualityAgentFile(f.ctx, withToken(f.ownerToken,
		&v1pb.DownloadQualityAgentFileRequest{Name: file.GetName()}))
	require.NoError(t, err)
	var downloaded []byte
	var lastReceived int64
	for stream.Receive() {
		chunk := stream.Msg()
		downloaded = append(downloaded, chunk.GetData()...)
		lastReceived = chunk.GetReceivedBytes()
	}
	require.NoError(t, stream.Err())
	require.Equal(t, content, string(downloaded))
	require.Equal(t, file.GetSizeBytes(), lastReceived)

	// An unknown file id answers NotFound, the same answer a non-owner would get:
	// the API never discloses whether an id exists.
	unknown, err := f.dataQuality.DownloadQualityAgentFile(f.ctx, withToken(f.ownerToken,
		&v1pb.DownloadQualityAgentFileRequest{
			Name: "workspaces/" + f.workspaceID + "/qualityAgentFiles/doesnotexist",
		}))
	require.NoError(t, err)
	for unknown.Receive() {
	}
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(unknown.Err()))
}
