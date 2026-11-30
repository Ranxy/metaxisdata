//go:build integration

package qualityagent

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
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

// TestQualityAgentHTTPServerFileDownloadAuthorization covers the refusal branches of
// the download RPC against the real server: an uploaded-but-undelivered file, a
// PENDING file and a non-owner member all get the same NotFound, while the owner and
// an administrator can read a delivered file's bytes. It also proves the reclaimer
// re-checks the delivery reference after the prune read.
func TestQualityAgentHTTPServerFileDownloadAuthorization(t *testing.T) {
	f := newHTTPAgentFixtureWithOptions(t, httpAgentFixtureOptions{
		capabilities: []string{"patrol", "workspace"},
		sandbox:      true,
	})
	ctx := f.ctx
	conversation, err := f.env.Store.EnsureQualityAgentConversation(ctx, f.workspaceID, f.agent.ID)
	require.NoError(t, err)

	content := []byte("id,name\n1,alpha\n")
	sum := sha256.Sum256(content)
	createReady := func(key, name string) *store.QualityAgentFile {
		file, err := f.env.Store.CreateQualityAgentFile(ctx, &store.CreateQualityAgentFileInput{
			WorkspaceID: f.workspaceID, AgentID: f.agent.ID, SessionID: conversation.ID,
			DisplayName: name, ContentType: "text/csv", SizeBytes: int64(len(content)),
			SHA256: sum[:], BlobStore: filestore.BackendPostgres, IdempotencyKey: key,
		})
		require.NoError(t, err)
		require.NoError(t, f.env.Store.PutFileBlob(ctx, file.BlobKey, content))
		require.NoError(t, f.env.Store.MarkQualityAgentFileReady(ctx, file.ID, time.Now().UTC()))
		return file
	}
	delivered := createReady("integration-delivered", "delivered.csv")
	undelivered := createReady("integration-undelivered", "undelivered.csv")
	pending, err := f.env.Store.CreateQualityAgentFile(ctx, &store.CreateQualityAgentFileInput{
		WorkspaceID: f.workspaceID, AgentID: f.agent.ID, SessionID: conversation.ID,
		DisplayName: "pending.csv", ContentType: "text/csv", SizeBytes: int64(len(content)),
		SHA256: sum[:], BlobStore: filestore.BackendPostgres, IdempotencyKey: "integration-pending",
	})
	require.NoError(t, err)

	// Delivery: an owner-visible assistant row attaches exactly the delivered file.
	_, err = f.env.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID: conversation.ID, WorkspaceID: f.workspaceID,
		Role:    storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content: "The extracted rows are attached.", Audience: storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		SenderName: "lead", Intent: storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_MESSAGE,
		Attachments: []*store.QualityAgentFile{delivered},
	})
	require.NoError(t, err)

	// The owner and an administrator read the delivered bytes.
	for label, token := range map[string]string{"owner": f.ownerToken, "admin": f.adminToken} {
		bytesRead, err := downloadAs(f, token, delivered.ResourceID)
		require.NoError(t, err, label)
		require.Equal(t, content, bytesRead, label)
	}

	// An uploaded-but-undelivered READY file is invisible even to the owner.
	_, err = downloadAs(f, f.ownerToken, undelivered.ResourceID)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "an undelivered file must read as missing")

	// A PENDING file is refused as not-yet-stored for the owner (who may read the
	// agent), never as a missing or foreign file.
	_, err = downloadAs(f, f.ownerToken, pending.ResourceID)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// A second workspace member who is neither the owner nor an administrator gets
	// the same NotFound as a missing id.
	const password = "Integration-Password-1!"
	email := fmt.Sprintf("itqa-stranger-%d@example.com", fixtureSequence.Add(1))
	_, err = f.users.CreateUser(ctx, withToken(f.adminToken, &v1pb.CreateUserRequest{
		User: &v1pb.User{Email: email, Title: "Integration stranger", Password: password, UserType: v1pb.UserType_END_USER},
	}))
	require.NoError(t, err)
	strangerToken, err := f.env.LoginAs(ctx, email, password)
	require.NoError(t, err)
	_, err = downloadAs(f, strangerToken, delivered.ResourceID)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// The reclaimer re-checks the reference after the prune read: the delivered file
	// survives a reclaim attempt even when a list selected it, while the two
	// undelivered rows are reclaimable.
	_, err = f.env.Store.ListQualityAgentFilesForPrune(ctx, time.Now().Add(time.Hour), time.Now().Add(time.Hour), 100)
	require.NoError(t, err)
	kept, err := f.env.Store.ReclaimUnreferencedQualityAgentFile(ctx, delivered.ID)
	require.NoError(t, err)
	require.Nil(t, kept, "a file a message delivers must never be reclaimed")
	stillThere, err := f.env.Store.GetQualityAgentFileByResourceID(ctx, delivered.ResourceID)
	require.NoError(t, err)
	require.Equal(t, delivered.ID, stillThere.ID)
	for _, candidate := range []*store.QualityAgentFile{undelivered, pending} {
		reclaimed, err := f.env.Store.ReclaimUnreferencedQualityAgentFile(ctx, candidate.ID)
		require.NoError(t, err)
		require.NotNil(t, reclaimed, "an undelivered file is reclaimable")
	}

	// The conversation projection lists only the delivered file.
	conversationPage, err := f.dataQuality.ListQualityAgentConversationMessages(ctx, withToken(f.ownerToken,
		&v1pb.ListQualityAgentConversationMessagesRequest{Parent: f.agentName, PageSize: 100}))
	require.NoError(t, err)
	var deliveredAttachments int
	for _, message := range conversationPage.Msg.GetQualityAgentConversationMessages() {
		deliveredAttachments += len(message.GetAttachments())
	}
	require.Equal(t, 1, deliveredAttachments, "only the delivered message carries an attachment")
}

func downloadAs(f *httpAgentFixture, token, resourceID string) ([]byte, error) {
	stream, err := f.dataQuality.DownloadQualityAgentFile(f.ctx, withToken(token,
		&v1pb.DownloadQualityAgentFileRequest{Name: common.FormatQualityAgentFile(f.workspaceID, resourceID)}))
	if err != nil {
		return nil, err
	}
	var data []byte
	for stream.Receive() {
		data = append(data, stream.Msg().GetData()...)
	}
	if err := stream.Err(); err != nil {
		return nil, err
	}
	return data, nil
}
