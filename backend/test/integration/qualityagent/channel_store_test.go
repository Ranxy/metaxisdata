//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/imidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// Channels are one-to-one with agents, their secret is encrypted and write-only,
// link codes are single-use and expiring, and unlinking the owner revokes the
// direct-message binding and its pending messages.
func TestQualityAgentChannelStoreOwnsCredentialsLinksAndUnbind(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	channel := fixture.channel
	ownerID := int32(fixture.owner.ID)

	// A channel is created for an explicit provider; the store never guesses one.
	_, err := testEnv.Store.CreateQualityAgentChannel(ctx, &store.CreateQualityAgentChannelInput{
		WorkspaceID: fixture.agent.env.workspaceID,
		DisplayName: "No provider channel",
		AppID:       fmt.Sprintf("cli_it_noprovider_%d", fixtureSequence.Add(1)),
		AppSecret:   "no-provider-secret",
	})
	require.Error(t, err)

	// The credential is sealed at rest and readable only through the adapter path.
	secret, err := testEnv.Store.GetQualityAgentChannelSecret(ctx, channel.ID)
	require.NoError(t, err)
	require.Equal(t, "it-channel-secret", secret)
	var ciphertext string
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx,
		`SELECT app_secret_ciphertext FROM quality_agent_channel WHERE id = $1`, channel.ID).Scan(&ciphertext))
	require.NotEmpty(t, ciphertext)
	require.NotContains(t, ciphertext, "it-channel-secret")
	listed, err := testEnv.Store.ListQualityAgentChannels(ctx, fixture.agent.env.workspaceID)
	require.NoError(t, err)
	var found *store.QualityAgentChannelMessage
	for _, candidate := range listed {
		if candidate.ID == channel.ID {
			found = candidate
		}
	}
	require.NotNil(t, found)
	require.True(t, found.HasAppSecret)
	require.Equal(t, fixture.agent.agent.ID, found.AgentID)
	require.Equal(t, fixture.agent.agent.ResourceID, found.AgentResourceID)

	// One channel per agent: binding a second channel is a conflict, never a silent
	// steal.
	other, err := testEnv.Store.CreateQualityAgentChannel(ctx, &store.CreateQualityAgentChannelInput{
		WorkspaceID: fixture.agent.env.workspaceID,
		Provider:    storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		DisplayName: "Second integration channel",
		AppID:       fmt.Sprintf("cli_it_second_%d", fixtureSequence.Add(1)),
		AppSecret:   "second-secret",
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = testEnv.Store.DeleteQualityAgentChannel(context.Background(), other.ResourceID) })
	require.Error(t, testEnv.Store.BindQualityAgentChannel(ctx, other.ID, fixture.agent.agent.ID, nil))
	// Binding the same pair twice is idempotent.
	require.NoError(t, testEnv.Store.BindQualityAgentChannel(ctx, channel.ID, fixture.agent.agent.ID, nil))

	// A channel-scoped code links a fresh member once. The same sender sending a
	// fresh code confirms without consuming it, a different sender cannot redeem
	// a used code, and an expired code reports expiry.
	linkedMember := newIntegrationMember(t, "channel-link", "Channel Link")
	channelTarget := func(principalID int32) *store.CreateImLinkCodeInput {
		return &store.CreateImLinkCodeInput{
			WorkspaceID:     fixture.agent.env.workspaceID,
			PrincipalID:     principalID,
			Provider:        storepb.ImProvider_IM_PROVIDER_FEISHU,
			TargetChannelID: &channel.ID,
			TargetIssuer:    "tenant_it",
		}
	}
	linkedCode, err := testEnv.Store.CreateImLinkCode(ctx, channelTarget(int32(linkedMember.ID)))
	require.NoError(t, err)
	require.Len(t, linkedCode.Code, store.ImLinkCodeLength)
	linkedOpenID := fmt.Sprintf("ou_it_link_%d", fixtureSequence.Add(1))
	linkedUnionID := fmt.Sprintf("on_it_link_%d", fixtureSequence.Add(1))
	linked, err := testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  channelImSender(linkedOpenID, linkedUnionID),
		Code:    linkedCode.Code,
	})
	require.NoError(t, err)
	require.Equal(t, store.ImLinkConsumeLinked, linked.Outcome)
	require.True(t, linked.LinkedNow)
	require.Equal(t, int32(linkedMember.ID), linked.PrincipalID)
	require.Equal(t, "tenant_it", linked.Issuer)
	var used bool
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx,
		`SELECT used_at IS NOT NULL FROM im_link_code WHERE code = $1`, linkedCode.Code).Scan(&used))
	require.True(t, used)

	_, err = testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  channelImSender(fmt.Sprintf("ou_it_used_%d", fixtureSequence.Add(1)), fmt.Sprintf("on_it_used_%d", fixtureSequence.Add(1))),
		Code:    linkedCode.Code,
	})
	require.ErrorIs(t, err, store.ErrImLinkCodeInvalid)

	again, err := testEnv.Store.CreateImLinkCode(ctx, channelTarget(int32(linkedMember.ID)))
	require.NoError(t, err)
	already, err := testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  channelImSender(linkedOpenID, linkedUnionID),
		Code:    again.Code,
	})
	require.NoError(t, err)
	require.Equal(t, store.ImLinkConsumeAlreadyLinked, already.Outcome)
	require.False(t, already.LinkedNow)
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx,
		`SELECT used_at IS NOT NULL FROM im_link_code WHERE code = $1`, again.Code).Scan(&used))
	require.False(t, used, "an already-linked sender must not burn the new code")

	expired, err := testEnv.Store.CreateImLinkCode(ctx, channelTarget(int32(linkedMember.ID)))
	require.NoError(t, err)
	_, err = testEnv.Store.GetDB().ExecContext(ctx,
		`UPDATE im_link_code SET expires_at = NOW() - interval '1 minute' WHERE code = $1`, expired.Code)
	require.NoError(t, err)
	_, err = testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  channelImSender(fmt.Sprintf("ou_it_expired_%d", fixtureSequence.Add(1)), fmt.Sprintf("on_it_expired_%d", fixtureSequence.Add(1))),
		Code:    expired.Code,
	})
	require.ErrorIs(t, err, store.ErrImLinkCodeExpired)

	// An identity that belongs to another member cannot be stolen by a new code;
	// the conflicting code is not consumed.
	otherMember := newIntegrationMember(t, "channel-other", "Other Member")
	steal, err := testEnv.Store.CreateImLinkCode(ctx, channelTarget(int32(otherMember.ID)))
	require.NoError(t, err)
	_, err = testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  channelImSender(fixture.openID, fixture.ownerUnionID),
		Code:    steal.Code,
	})
	require.ErrorIs(t, err, store.ErrImIdentityConflict)
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx,
		`SELECT used_at IS NOT NULL FROM im_link_code WHERE code = $1`, steal.Code).Scan(&used))
	require.False(t, used, "a conflicting link must not burn the code")

	// An owner message queues an outbound row; unlinking the owner revokes the p2p
	// binding and cancels that pending row.
	binding, err := testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.NotNil(t, binding)
	conversationID := fixture.conversation.ID
	bindingID := binding.ID
	unlinkKey := fmt.Sprintf("it-unlink-%d", fixtureSequence.Add(1))
	_, err = testEnv.Store.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationID,
		ConversationBindingID: &bindingID,
		ChannelID:             channel.ID,
		ExternalChatID:        binding.ExternalChatID,
		Content:               "pending before unlink",
		IdempotencyKey:        unlinkKey,
	})
	require.NoError(t, err)
	unlinked, err := testEnv.Store.UnlinkImAccountForChannel(ctx, channel.ID, ownerID)
	require.NoError(t, err)
	require.True(t, unlinked)
	links, err := testEnv.Store.ListImChannelLinksByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.NotContains(t, links, channel.ID)
	resolved, err := testEnv.Store.ResolveImIdentity(ctx, &store.ImResolveInput{
		Channel: channel,
		Sender:  channelImSender(fixture.openID, fixture.ownerUnionID),
	})
	require.NoError(t, err)
	require.Equal(t, imidentity.StatusUnlinked, resolved.Status)
	memberLinks, err := testEnv.Store.ListImChannelLinksByPrincipal(ctx, int32(linkedMember.ID))
	require.NoError(t, err)
	require.Contains(t, memberLinks, channel.ID, "unlinking the owner must not affect another user's account")
	active, err := testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.Nil(t, active)
	cancelled, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, unlinkKey)
	require.NoError(t, err)
	require.Len(t, cancelled, 1)
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_CANCELLED, cancelled[0].State)

	// Unbinding the channel revokes its agent binding and leaves the stored room.
	require.NoError(t, testEnv.Store.UnbindQualityAgentChannel(ctx, channel.ID))
	afterUnbind, err := testEnv.Store.GetQualityAgentChannelByID(ctx, channel.ID)
	require.NoError(t, err)
	require.Zero(t, afterUnbind.AgentID)
}

// The owner lane's transcript hook writes the room row and the outbound copy in
// the same transaction, skips Feishu-origin messages, and counts channel turns
// against the hourly budget.
func TestQualityAgentOwnerTranscriptMirrorsToRoomAndOutbox(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	ownerID := int32(fixture.owner.ID)
	lead, err := testEnv.Store.EnsureQualityAgentConversation(ctx, fixture.agent.env.workspaceID, fixture.agent.agent.ID)
	require.NoError(t, err)

	productMessage, err := testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      lead.ID,
		WorkspaceID:    fixture.agent.env.workspaceID,
		Wake:           lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "from the product page",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: fmt.Sprintf("it-product-%d", fixtureSequence.Add(1)),
	})
	require.NoError(t, err)
	require.NotNil(t, productMessage.RoomMessageID, "an owner question gets a room row")
	room, err := testEnv.Store.GetQualityAgentConversationByID(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), room.Version)
	var roomSender int16
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT sender_kind FROM quality_agent_room_message WHERE id = $1`,
		*productMessage.RoomMessageID).Scan(&roomSender))
	require.Equal(t, int16(storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER), roomSender)
	mirrored, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx,
		fmt.Sprintf("owner-outbox:%d", productMessage.ID))
	require.NoError(t, err)
	require.Len(t, mirrored, 1, "the owner question was not mirrored to the outbox")
	require.Equal(t, "from the product page", mirrored[0].Content)
	require.NotNil(t, mirrored[0].TranscriptMessageID)
	require.Equal(t, productMessage.ID, *mirrored[0].TranscriptMessageID)
	require.NotNil(t, mirrored[0].ConversationBindingID)

	// A Feishu-origin message is already in the room and must not echo back.
	ownerPrincipalID := ownerID
	roomMessage, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, &store.CreateQualityAgentRoomMessageInput{
		WorkspaceID:       fixture.agent.env.workspaceID,
		ConversationID:    fixture.conversation.ID,
		SenderKind:        storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
		SenderPrincipalID: &ownerPrincipalID,
		SenderExternalID:  fixture.openID,
		SenderName:        fixture.owner.Name,
		Content:           "from feishu",
		Source:            "FEISHU",
		ExternalMessageID: fmt.Sprintf("om_it_feishu_%d", fixtureSequence.Add(1)),
	})
	require.NoError(t, err)
	channelMessage, err := testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:        lead.ID,
		WorkspaceID:      fixture.agent.env.workspaceID,
		Wake:             lead.WakeCount + 2,
		Role:             storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:           storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL,
		Content:          "from feishu",
		Audience:         storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		RoomMessageID:    &roomMessage.ID,
		SenderExternalID: fixture.openID,
		IdempotencyKey:   fmt.Sprintf("it-feishu-%d", fixtureSequence.Add(1)),
	})
	require.NoError(t, err)
	require.NotNil(t, channelMessage.RoomMessageID)
	require.Equal(t, roomMessage.ID, *channelMessage.RoomMessageID)
	conversationAfter, err := testEnv.Store.GetQualityAgentConversationByID(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.Equal(t, roomMessage.RoomVersion, conversationAfter.Version, "no duplicate room row")
	var echoCount int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_agent_outbound_message WHERE transcript_message_id = $1`,
		channelMessage.ID).Scan(&echoCount))
	require.Zero(t, echoCount, "Feishu-origin messages do not echo")

	// An owner-visible assistant reply is room history and outbound, and the count
	// includes channel turns.
	answer, err := testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      lead.ID,
		WorkspaceID:    fixture.agent.env.workspaceID,
		Wake:           lead.WakeCount + 3,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:        "the answer",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: fmt.Sprintf("it-answer-%d", fixtureSequence.Add(1)),
	})
	require.NoError(t, err)
	require.NotNil(t, answer.RoomMessageID)
	var answerOutbound int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_agent_outbound_message WHERE transcript_message_id = $1`,
		answer.ID).Scan(&answerOutbound))
	require.Equal(t, 1, answerOutbound)
	count, err := testEnv.Store.CountQualityAgentConversationMessagesSince(ctx, fixture.agent.agent.ID, time.Now().UTC().Add(-time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(2), count, "the product turn and the channel turn share the budget")
}

// A structured owner answer keeps its envelope in the transcript so the product
// UI can render it, while the room row and Feishu copy must carry readable text.
func TestQualityAgentOwnerAnswerMirrorsReadableText(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	lead, err := testEnv.Store.EnsureQualityAgentConversation(ctx, fixture.agent.env.workspaceID, fixture.agent.agent.ID)
	require.NoError(t, err)
	content := `{"kind":"answer_to_ask","ask":"workspaces/it/qualityAgentAsks/ask1",` +
		`"questions":[{"id":"q1","header":"存量处置","question":"怎么处置？"}],` +
		`"answers":[{"id":"q1","selected":["交供数方修数据 (Recommended)"]}]}`
	answer, err := testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      lead.ID,
		WorkspaceID:    fixture.agent.env.workspaceID,
		Wake:           lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		ReplyTo:        "workspaces/it/qualityAgentAsks/ask1",
		Content:        content,
		IdempotencyKey: fmt.Sprintf("it-answer-%d", fixtureSequence.Add(1)),
	})
	require.NoError(t, err)
	require.Equal(t, content, answer.Content, "the transcript keeps the structured envelope")
	require.NotNil(t, answer.RoomMessageID)
	var roomContent string
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT content FROM quality_agent_room_message WHERE id = $1`, *answer.RoomMessageID).Scan(&roomContent))
	require.Equal(t, "存量处置: 交供数方修数据 (Recommended)", roomContent)
	outbox, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx,
		fmt.Sprintf("owner-outbox:%d", answer.ID))
	require.NoError(t, err)
	require.Len(t, outbox, 1)
	require.Equal(t, "存量处置: 交供数方修数据 (Recommended)", outbox[0].Content)
	require.NotContains(t, outbox[0].Content, "answer_to_ask")
}

// The inbound inbox stores one raw event per id, claims due rows once and
// retries a failed row after its backoff; the raw JSONB shape is exercised here
// because the runner's accept path depends on it.
func TestQualityAgentChannelEventInboxDeduplicatesAndClaims(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	payload := []byte(`{"schema":"2.0","header":{"event_id":"evt_it_1","event_type":"im.message.receive_v1"},"event":{"message":{"message_id":"om_it_1","chat_id":"oc_it_1","chat_type":"p2p"}}}`)
	input := &store.AcceptQualityAgentChannelEventInput{
		ChannelID:         fixture.channel.ID,
		EventID:           "evt_it_1",
		EventType:         "im.message.receive_v1",
		ExternalMessageID: "om_it_1",
		ExternalChatID:    "oc_it_1",
		ExternalOpenID:    fixture.openID,
		Payload:           payload,
	}
	event, created, err := testEnv.Store.AcceptQualityAgentChannelEvent(ctx, input)
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, "evt_it_1", event.EventID)
	require.JSONEq(t, string(payload), string(event.Payload))
	duplicate, created, err := testEnv.Store.AcceptQualityAgentChannelEvent(ctx, input)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, event.ID, duplicate.ID)

	claimed, err := testEnv.Store.ClaimQualityAgentChannelEvents(ctx, time.Now().UTC(), 10, 6)
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	require.Equal(t, int32(1), claimed[0].Attempts)
	require.JSONEq(t, string(payload), string(claimed[0].Payload))
	require.NoError(t, testEnv.Store.FinishQualityAgentChannelEvent(ctx, claimed[0].ID,
		storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_FAILED,
		"temporary", time.Now().UTC().Add(-time.Minute)))
	retried, err := testEnv.Store.ClaimQualityAgentChannelEvents(ctx, time.Now().UTC(), 10, 6)
	require.NoError(t, err)
	require.Len(t, retried, 1)
	require.Equal(t, int32(2), retried[0].Attempts)
	require.NoError(t, testEnv.Store.FinishQualityAgentChannelEvent(ctx, retried[0].ID,
		storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_PROCESSED,
		"", time.Now().UTC()))
	none, err := testEnv.Store.ClaimQualityAgentChannelEvents(ctx, time.Now().UTC(), 10, 6)
	require.NoError(t, err)
	require.Empty(t, none)
}
