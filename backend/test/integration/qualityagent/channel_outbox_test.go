//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/agentim"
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
