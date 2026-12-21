//go:build integration

package qualityagent

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The outbox sorts failures into retry, terminal and chunked delivery: a DLP
// refusal stays dead, a rate-limited send retries, and a long message arrives
// as ordered chunks with retry-stable uuids.
func TestQualityAgentOutboxClassifiesFailuresAndChunks(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	worker := agentim.NewOutboxWorker(testEnv.Store)
	client := &fakeOutboundClient{}
	worker.SetClientFactory(func(_, _ string) agentim.OutboundClient { return client })

	// A content-policy refusal is terminal and visible.
	client.setErr(&feishu.APIError{Code: 230028, Msg: "sensitive content", HTTPStatus: 400})
	_, err := testEnv.Store.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ChannelID:      fixture.channel.ID,
		ExternalChatID: "oc_outbox",
		Content:        "blocked text",
		IdempotencyKey: "it-outbox-dlp",
	})
	require.NoError(t, err)
	require.NoError(t, worker.Process(ctx))
	dlp, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "it-outbox-dlp")
	require.NoError(t, err)
	require.Len(t, dlp, 1)
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED, dlp[0].State)
	require.Contains(t, dlp[0].LastError, "sensitive content")
	require.Empty(t, client.messages())

	// A rate-limited send retries, and succeeds once the window passes.
	client.setErr(&feishu.APIError{Code: 99991400, Msg: "rate limited", HTTPStatus: 429, RetryAfter: 30 * time.Second})
	_, err = testEnv.Store.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ChannelID:      fixture.channel.ID,
		ExternalChatID: "oc_outbox",
		Content:        "retry me",
		IdempotencyKey: "it-outbox-rate",
	})
	require.NoError(t, err)
	require.NoError(t, worker.Process(ctx))
	limited, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "it-outbox-rate")
	require.NoError(t, err)
	require.Len(t, limited, 1)
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING, limited[0].State)
	require.Equal(t, int32(1), limited[0].Attempts)
	require.True(t, limited[0].NextAttemptAt.After(time.Now().UTC().Add(20*time.Second)))

	client.setErr(nil)
	_, err = testEnv.Store.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_outbound_message SET next_attempt_at = NOW() - INTERVAL '1 minute'
		WHERE id = $1`, limited[0].ID)
	require.NoError(t, err)
	require.NoError(t, worker.Process(ctx))
	limited, err = testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "it-outbox-rate")
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, limited[0].State)
	require.Equal(t, int32(2), limited[0].Attempts)

	// A long message is split into ordered chunks and reassembles exactly.
	longText := strings.Repeat("data quality ", 800)
	_, err = testEnv.Store.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ChannelID:      fixture.channel.ID,
		ExternalChatID: "oc_outbox",
		Content:        longText,
		IdempotencyKey: "it-outbox-long",
	})
	require.NoError(t, err)
	chunks, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "it-outbox-long")
	require.NoError(t, err)
	require.Greater(t, len(chunks), 1)
	require.NoError(t, worker.Process(ctx))
	sent := client.messages()
	require.Len(t, sent, 1+len(chunks))
	afterChunks, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "it-outbox-long")
	require.NoError(t, err)
	var joined strings.Builder
	uuids := map[string]bool{}
	for index, chunk := range chunks {
		require.Equal(t, int32(index), chunk.ChunkIndex)
		require.Equal(t, int32(len(chunks)), chunk.ChunkCount)
		require.False(t, uuids[chunk.UUID], "chunk uuids must be unique")
		uuids[chunk.UUID] = true
		require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, afterChunks[index].State)
		_, writeErr := joined.WriteString(sent[1+index].text)
		require.NoError(t, writeErr)
	}
	require.Equal(t, longText, joined.String())

	// A terminal failure is not retried by a later pass.
	require.NoError(t, worker.Process(ctx))
	require.Len(t, client.messages(), 1+len(chunks))
}

func TestQualityAgentOutboundTextIsARichPostWithAbsoluteLinks(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	worker := agentim.NewOutboxWorker(testEnv.Store)
	client := &fakeOutboundClient{}
	worker.SetClientFactory(func(_, _ string) agentim.OutboundClient { return client })

	previous, err := testEnv.Store.GetSetting(ctx, storepb.SettingName_WORKSPACE_PROFILE)
	require.NoError(t, err)
	t.Cleanup(func() {
		if previous == nil {
			_ = testEnv.Store.DeleteSetting(context.Background(), storepb.SettingName_WORKSPACE_PROFILE)
			return
		}
		_, _ = testEnv.Store.UpsertSetting(context.Background(), &store.SetSettingMessage{
			Name: storepb.SettingName_WORKSPACE_PROFILE, Value: previous.Value,
		})
	})
	_, err = testEnv.Store.UpsertSetting(ctx, &store.SetSettingMessage{
		Name:  storepb.SettingName_WORKSPACE_PROFILE,
		Value: `{"externalUrl":"https://metaxisdata.example/"}`,
	})
	require.NoError(t, err)

	binding, err := testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.NotNil(t, binding)
	conversationID, bindingID := fixture.conversation.ID, binding.ID
	content := "See [#7439](/data-quality/issues/ws/qualityIssues/a1) and [docs](https://example.test/x)."
	_, err = testEnv.Store.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationID,
		ConversationBindingID: &bindingID,
		ChannelID:             fixture.channel.ID,
		ExternalChatID:        binding.ExternalChatID,
		Content:               content,
		IdempotencyKey:        fmt.Sprintf("it-outbox-post-%d", fixtureSequence.Add(1)),
		IncludeOwnerLink:      true,
	})
	require.NoError(t, err)
	require.NoError(t, worker.Process(ctx))

	sent := client.messages()
	require.Len(t, sent, 1)
	require.Equal(t, "post", sent[0].kind)
	ownerLink := "[Open in metaxisdata](https://metaxisdata.example/data-quality/agents/" +
		fixture.agent.env.workspaceID + "/" + fixture.agent.agent.ResourceID + ")"
	require.Equal(t,
		"See [#7439](https://metaxisdata.example/data-quality/issues/ws/qualityIssues/a1) and [docs](https://example.test/x).\n\n"+ownerLink,
		sent[0].text)
}

// The owner's Feishu mirror carries downloadable files, not just prose: a
// published report and its supporting data files each become their own file
// message after the text, in delivery order.
func TestQualityAgentOutboundDeliversReportFilesAndAttachments(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	lead, err := testEnv.Store.EnsureQualityAgentConversation(ctx, fixture.agent.env.workspaceID, fixture.agent.agent.ID)
	require.NoError(t, err)
	client := &fakeOutboundClient{}
	worker := newOutboxFileWorker(t, client)

	reportData := []byte("# Quality status\n\nAll checks passed.\n")
	attachmentData := []byte("account,status\nalpha,ok\n")
	report := createOutboxReport(ctx, t, fixture, lead.ID, "Quality status", "text/markdown", reportData)
	attachment := createOutboxFile(ctx, t, fixture, lead.ID, "accounts.csv", "text/csv", attachmentData)

	message := appendOutboxOwnerMessage(ctx, t, fixture, lead, "", []*store.QualityAgentFile{attachment}, []*store.ReportMessage{report})
	require.NotNil(t, message.ID)

	textKey := fmt.Sprintf("owner-outbox:%d", message.ID)
	reportKey := fmt.Sprintf("owner-outbox:%d:report:%s", message.ID, report.ResourceID)
	fileKey := fmt.Sprintf("owner-outbox:%d:file:%s", message.ID, attachment.ResourceID)
	textRows := requireOutboxRows(ctx, t, textKey)
	reportRows := requireOutboxRows(ctx, t, reportKey)
	fileRows := requireOutboxRows(ctx, t, fileKey)

	require.Equal(t, storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT, textRows[0].Kind)
	require.Contains(t, textRows[0].Content, "Report ready: Quality status")
	require.NotNil(t, textRows[0].RoomMessageID)
	require.Equal(t, storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_REPORT_FILE, reportRows[0].Kind)
	require.Equal(t, report.ResourceID, reportRows[0].Content)
	require.Nil(t, reportRows[0].RoomMessageID, "a file row must not own the room message's external id")
	require.Equal(t, storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_FILE, fileRows[0].Kind)
	require.Equal(t, attachment.ResourceID, fileRows[0].Content)
	require.Nil(t, fileRows[0].RoomMessageID)
	require.Equal(t, message.ID, *reportRows[0].TranscriptMessageID)
	require.Equal(t, message.ID, *fileRows[0].TranscriptMessageID)

	require.NoError(t, worker.Process(ctx))

	sent := client.messages()
	require.Len(t, sent, 3)
	require.Equal(t, "post", sent[0].kind)
	require.Contains(t, sent[0].text, "Report ready: Quality status")
	require.Equal(t, "file", sent[1].kind)
	require.Equal(t, "file", sent[2].kind)
	uploads := client.uploadedFiles()
	require.Len(t, uploads, 2)
	require.Equal(t, "Quality status.md", uploads[0].name)
	require.Equal(t, reportData, uploads[0].data)
	require.Equal(t, "accounts.csv", uploads[1].name)
	require.Equal(t, attachmentData, uploads[1].data)
	require.Equal(t, uploads[0].fileKey, sent[1].fileKey)
	require.Equal(t, uploads[1].fileKey, sent[2].fileKey)

	textRows = requireOutboxRows(ctx, t, textKey)
	reportRows = requireOutboxRows(ctx, t, reportKey)
	fileRows = requireOutboxRows(ctx, t, fileKey)
	for _, row := range []*store.QualityAgentOutboundMessage{textRows[0], reportRows[0], fileRows[0]} {
		require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, row.State)
		require.NotEmpty(t, row.ExternalMessageID)
	}
	require.NoError(t, worker.Process(ctx))
	require.Len(t, client.messages(), 3, "a sent file must not be delivered again")
}

// A file upload that Feishu calls transient is retried; a missing scope or a
// file that vanished is terminal. The text row is independent and still arrives.
func TestQualityAgentOutboundFileRetriesAndTerminalFailures(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	lead, err := testEnv.Store.EnsureQualityAgentConversation(ctx, fixture.agent.env.workspaceID, fixture.agent.agent.ID)
	require.NoError(t, err)
	client := &fakeOutboundClient{}
	worker := newOutboxFileWorker(t, client)

	retryFile := createOutboxFile(ctx, t, fixture, lead.ID, "retry.csv", "text/csv", []byte("a,b\n1,2\n"))
	retryMessage := appendOutboxOwnerMessage(ctx, t, fixture, lead, "Retrying a file.", []*store.QualityAgentFile{retryFile}, nil)
	retryFileKey := fmt.Sprintf("owner-outbox:%d:file:%s", retryMessage.ID, retryFile.ResourceID)

	client.setUploadErr(&feishu.APIError{Code: 99991400, Msg: "rate limited", HTTPStatus: 429, RetryAfter: 30 * time.Second})
	require.NoError(t, worker.Process(ctx))
	textRows := requireOutboxRows(ctx, t, fmt.Sprintf("owner-outbox:%d", retryMessage.ID))
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, textRows[0].State)
	fileRows := requireOutboxRows(ctx, t, retryFileKey)
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING, fileRows[0].State)
	require.Equal(t, int32(1), fileRows[0].Attempts)
	require.Contains(t, fileRows[0].LastError, "rate limited")
	require.True(t, fileRows[0].NextAttemptAt.After(time.Now().UTC().Add(20*time.Second)))
	require.Empty(t, client.uploadedFiles())
	require.Len(t, client.messages(), 1)

	client.setUploadErr(nil)
	_, err = testEnv.Store.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_outbound_message SET next_attempt_at = NOW() - INTERVAL '1 minute'
		WHERE id = $1`, fileRows[0].ID)
	require.NoError(t, err)
	require.NoError(t, worker.Process(ctx))
	fileRows = requireOutboxRows(ctx, t, retryFileKey)
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, fileRows[0].State)
	require.Len(t, client.uploadedFiles(), 1)
	sent := client.messages()
	require.Len(t, sent, 2)
	require.Equal(t, "file", sent[1].kind)

	blockedFile := createOutboxFile(ctx, t, fixture, lead.ID, "blocked.csv", "text/csv", []byte("x,y\n1,2\n"))
	blockedMessage := appendOutboxOwnerMessage(ctx, t, fixture, lead, "This one is refused.", []*store.QualityAgentFile{blockedFile}, nil)
	blockedFileKey := fmt.Sprintf("owner-outbox:%d:file:%s", blockedMessage.ID, blockedFile.ResourceID)
	client.setUploadErr(&feishu.APIError{Code: 99991672, Msg: "missing scope", HTTPStatus: 400})
	require.NoError(t, worker.Process(ctx))
	blockedRows := requireOutboxRows(ctx, t, blockedFileKey)
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED, blockedRows[0].State)
	require.Contains(t, blockedRows[0].LastError, "missing scope")
	require.Equal(t, int32(1), blockedRows[0].Attempts)
	require.Len(t, client.uploadedFiles(), 1, "a refused upload must not be called again")
	require.Len(t, client.messages(), 3)
	client.setUploadErr(nil)

	binding, err := testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.NotNil(t, binding)
	conversationID, bindingID := fixture.conversation.ID, binding.ID
	missingKey := fmt.Sprintf("it-outbox-missing-file-%d", fixtureSequence.Add(1))
	_, err = testEnv.Store.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationID,
		ConversationBindingID: &bindingID,
		ChannelID:             fixture.channel.ID,
		ExternalChatID:        binding.ExternalChatID,
		Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_FILE,
		Content:               "missing-file-resource",
		IdempotencyKey:        missingKey,
	})
	require.NoError(t, err)
	require.NoError(t, worker.Process(ctx))
	missingRows := requireOutboxRows(ctx, t, missingKey)
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED, missingRows[0].State)
	require.Contains(t, missingRows[0].LastError, "no longer exists")
	require.Len(t, client.uploadedFiles(), 1)
	require.Len(t, client.messages(), 3)
}

func newOutboxFileWorker(t *testing.T, client *fakeOutboundClient) *agentim.OutboxWorker {
	t.Helper()
	worker := agentim.NewOutboxWorker(testEnv.Store)
	worker.SetClientFactory(func(_, _ string) agentim.OutboundClient { return client })
	worker.SetFileStore(filestore.NewRegistry(map[string]filestore.Store{
		filestore.BackendPostgres: filestore.NewPostgres(testEnv.Store),
	}))
	worker.SetSendInterval(0)
	return worker
}

func createOutboxFile(
	ctx context.Context,
	t *testing.T,
	fixture *channelFixture,
	sessionID int64,
	name, contentType string,
	data []byte,
) *store.QualityAgentFile {
	t.Helper()
	sum := sha256.Sum256(data)
	file, err := testEnv.Store.CreateQualityAgentFile(ctx, &store.CreateQualityAgentFileInput{
		WorkspaceID:    fixture.agent.env.workspaceID,
		AgentID:        fixture.agent.agent.ID,
		SessionID:      sessionID,
		DisplayName:    name,
		ContentType:    contentType,
		SizeBytes:      int64(len(data)),
		SHA256:         sum[:],
		BlobStore:      filestore.BackendPostgres,
		IdempotencyKey: fmt.Sprintf("it-outbox-file-%d", fixtureSequence.Add(1)),
	})
	require.NoError(t, err)
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, file.BlobKey, data))
	require.NoError(t, testEnv.Store.MarkQualityAgentFileReady(ctx, file.ID, time.Now().UTC()))
	return file
}

func createOutboxReport(
	ctx context.Context,
	t *testing.T,
	fixture *channelFixture,
	sessionID int64,
	title, contentType string,
	data []byte,
) *store.ReportMessage {
	t.Helper()
	key := fmt.Sprintf("it-report-%d", fixtureSequence.Add(1))
	sum := sha256.Sum256(data)
	report, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:           key,
		WorkspaceID:          fixture.agent.env.workspaceID,
		OwnerPrincipalID:     int32(fixture.owner.ID),
		CreatedByPrincipalID: int32(fixture.agent.agent.PrincipalID),
		AgentID:              fixture.agent.agent.ID,
		SessionID:            sessionID,
		Source:               store.ReportSourceAgent,
		Title:                title,
		Summary:              "integration outbox report",
		ContentType:          contentType,
		SizeBytes:            int64(len(data)),
		SHA256:               sum[:],
		BlobStore:            filestore.BackendPostgres,
		BlobKey:              key,
		IdempotencyKey:       "it-outbox-report-" + key,
	})
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, report.BlobKey, data))
	require.NoError(t, testEnv.Store.MarkReportReady(ctx, report.ID))
	return report
}

func appendOutboxOwnerMessage(
	ctx context.Context,
	t *testing.T,
	fixture *channelFixture,
	session *store.QualityAgentSessionMessage,
	content string,
	attachments []*store.QualityAgentFile,
	reports []*store.ReportMessage,
) *store.QualityAgentTranscriptMessage {
	t.Helper()
	intent := storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_MESSAGE
	if len(reports) > 0 {
		intent = storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT
	}
	message, err := testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      session.ID,
		WorkspaceID:    fixture.agent.env.workspaceID,
		Wake:           session.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:        content,
		SenderName:     "lead",
		Intent:         intent,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		Attachments:    attachments,
		Reports:        reports,
		IdempotencyKey: fmt.Sprintf("it-outbox-message-%d", fixtureSequence.Add(1)),
	})
	require.NoError(t, err)
	return message
}

func requireOutboxRows(ctx context.Context, t *testing.T, key string) []*store.QualityAgentOutboundMessage {
	t.Helper()
	rows, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, key)
	require.NoError(t, err)
	require.Len(t, rows, 1, "outbox rows for %q", key)
	return rows
}
