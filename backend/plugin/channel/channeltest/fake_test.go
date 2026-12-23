package channeltest

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel"
)

func awaitEvent(t *testing.T, events <-chan *channel.Event) *channel.Event {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("the fake did not deliver the scripted event")
		return nil
	}
}

func TestNewFakeHasTheUnconstrainedDefaults(t *testing.T) {
	t.Parallel()
	fake := New()
	assert.Equal(t, DefaultProvider, fake.Provider())
	assert.Equal(t, "Fake", fake.Label())
	assert.Equal(t, DefaultCapabilities(), fake.Capabilities())

	bot, err := fake.BotInfo(t.Context())
	require.NoError(t, err)
	assert.Equal(t, channel.BotIdentity{
		Provider:       DefaultProvider,
		ChannelLocalID: "fake_bot",
		DisplayName:    "Fake Bot",
	}, bot)
}

func TestFakeConfigurationOverrides(t *testing.T) {
	t.Parallel()
	fake := New().
		WithProvider("custom").
		WithLabel("Custom").
		WithBot(channel.BotIdentity{ChannelLocalID: "bot-1", DisplayName: "Custom Bot"})
	capabilities := DefaultCapabilities()
	capabilities.Cards = false
	capabilities.CardUpdate = false
	capabilities.InboundConnection = false
	capabilities.MaxUploadBytes = 1024
	capabilities.SendInterval = time.Second
	fake.WithCapabilities(capabilities)

	assert.Equal(t, channel.Provider("custom"), fake.Provider())
	assert.Equal(t, "Custom", fake.Label())
	assert.Equal(t, capabilities, fake.Capabilities())
	bot, err := fake.BotInfo(t.Context())
	require.NoError(t, err)
	assert.Equal(t, channel.Provider("custom"), bot.Provider, "an empty bot provider follows the fake provider")
	assert.Equal(t, "bot-1", bot.ChannelLocalID)
	assert.Equal(t, "Custom Bot", bot.DisplayName)
}

func TestFakeStartDeliversScriptedEventsAndNormalizeReplaysTheStoredRaw(t *testing.T) {
	t.Parallel()
	fake := New()
	message := &channel.MessageEvent{
		MessageID: "om_1",
		ChatID:    "oc_1",
		ChatType:  channel.ChatTypeGroup,
		Text:      "hello",
		Sender: channel.Sender{
			Key:            channel.IdentityKey{Provider: DefaultProvider, Issuer: "tenant_a", Subject: "on_1"},
			ChannelLocalID: "ou_1",
			Kind:           channel.SenderHuman,
		},
	}
	event := &channel.Event{
		EventID:   "evt_1",
		EventType: "message",
		Issuer:    "tenant_a",
		Kind:      channel.EventMessage,
		Message:   message,
	}
	fake.ScriptEvents(event)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	received := make(chan *channel.Event, 1)
	done := make(chan error, 1)
	go func() {
		done <- fake.Start(ctx, func(_ context.Context, event *channel.Event) {
			received <- event
		})
	}()

	delivered := awaitEvent(t, received)
	require.NotNil(t, delivered)
	assert.Equal(t, "evt_1", delivered.EventID)
	assert.Equal(t, []byte("evt_1"), delivered.Raw, "an event without Raw falls back to its EventID")
	assert.Equal(t, "message", delivered.EventType)
	assert.Equal(t, "tenant_a", delivered.Issuer)

	normalized, err := fake.Normalize(delivered.EventType, delivered.Raw, channel.BotIdentity{})
	require.NoError(t, err)
	require.NotNil(t, normalized)
	assert.Equal(t, delivered.EventID, normalized.EventID)
	assert.Equal(t, delivered.Kind, normalized.Kind)
	assert.Equal(t, message.Text, normalized.Message.Text)
	assert.Equal(t, message.Sender, normalized.Message.Sender)

	cancel()
	require.NoError(t, <-done)
}

func TestFakeStartRejectsMissingCallbackAndHonorsScriptedError(t *testing.T) {
	t.Parallel()
	fake := New()
	require.Error(t, fake.Start(context.Background(), nil))

	boom := errors.New("connection refused")
	fake.SetStartError(boom)
	received := false
	err := fake.Start(t.Context(), func(context.Context, *channel.Event) { received = true })
	require.ErrorIs(t, err, boom)
	assert.False(t, received, "a failed start must not deliver scripted events")

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	require.NoError(t, fake.Start(canceled, func(context.Context, *channel.Event) {
		t.Error("a canceled start must not deliver events")
	}))
}

func TestFakeNormalizeFallsBackToTheScriptedQueue(t *testing.T) {
	t.Parallel()
	fake := New()
	queued := &channel.Event{EventID: "evt_queued", EventType: "card_action", Kind: channel.EventCardAction}
	fake.ScriptNormalize(queued)

	normalized, err := fake.Normalize("card_action", []byte("unknown-raw"), channel.BotIdentity{})
	require.NoError(t, err)
	assert.Equal(t, "evt_queued", normalized.EventID)

	_, err = fake.Normalize("card_action", []byte("unknown-raw"), channel.BotIdentity{})
	require.Error(t, err, "the scripted queue is consumed once")

	boom := errors.New("malformed event")
	fake.SetNormalizeError(boom)
	_, err = fake.Normalize("message", []byte("x"), channel.BotIdentity{})
	require.ErrorIs(t, err, boom)
}

func TestFakeSendCapturesRequestsAndReportsInvalidBodies(t *testing.T) {
	t.Parallel()
	fake := New()
	card := channel.CardSpec{
		Title: "Approval",
		Tone:  channel.CardToneWarning,
		Lines: []string{"line"},
		Buttons: []channel.CardButton{
			{Label: "Approve", Style: channel.CardButtonPrimary, Payload: map[string]any{"kind": "approval", "decision": "approve"}},
		},
	}
	fileData := []byte("report body")
	requests := []channel.SendRequest{
		{ChatID: "oc_1", Text: "hello", IdempotencyKey: "uuid-1"},
		{ChatID: "oc_1", ReplyTo: "om_1", InThread: true, Card: &card, IdempotencyKey: "uuid-2"},
		{ChatID: "oc_1", File: &channel.FileUpload{Name: "report.md", Data: fileData}, IdempotencyKey: "uuid-3"},
	}
	for i, request := range requests {
		messageID, err := fake.Send(t.Context(), request)
		require.NoError(t, err)
		assert.Equal(t, fmt.Sprintf("fake_message_%d", i+1), messageID)
	}
	// The capture is a deep copy: mutating the caller's buffers after sending
	// must not change what was recorded.
	fileData[0] = 'X'
	card.Lines[0] = "changed"
	card.Buttons[0].Payload["decision"] = "deny"

	captured := fake.Sends()
	require.Len(t, captured, 3)
	assert.Equal(t, "hello", captured[0].Text)
	assert.Equal(t, "uuid-1", captured[0].IdempotencyKey)
	assert.Equal(t, "om_1", captured[1].ReplyTo)
	assert.True(t, captured[1].InThread)
	require.NotNil(t, captured[1].Card)
	assert.Equal(t, "line", captured[1].Card.Lines[0])
	assert.Equal(t, "approve", captured[1].Card.Buttons[0].Payload["decision"])
	require.NotNil(t, captured[2].File)
	assert.Equal(t, "report body", string(captured[2].File.Data))

	_, err := fake.Send(t.Context(), channel.SendRequest{})
	require.Error(t, err)
	assert.Equal(t, channel.ErrorKindInvalid, channel.ErrorKindOf(err))
	assert.Len(t, fake.Sends(), 3, "a rejected request must not be recorded")
}

func TestFakeSendValidatesFilesAgainstItsCapabilities(t *testing.T) {
	t.Parallel()
	fake := New()
	capabilities := DefaultCapabilities()
	capabilities.MaxUploadBytes = 4
	fake.WithCapabilities(capabilities)

	tests := []struct {
		name string
		file *channel.FileUpload
	}{
		{name: "empty name", file: &channel.FileUpload{Name: " ", Data: []byte("abc")}},
		{name: "empty data", file: &channel.FileUpload{Name: "a.txt"}},
		{name: "over the limit", file: &channel.FileUpload{Name: "a.txt", Data: []byte("abcde")}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := fake.Send(t.Context(), channel.SendRequest{ChatID: "oc_1", File: test.file})
			require.Error(t, err)
			assert.Equal(t, channel.ErrorKindInvalid, channel.ErrorKindOf(err))
		})
	}
	_, err := fake.Send(t.Context(), channel.SendRequest{ChatID: "oc_1", File: &channel.FileUpload{Name: "a.txt", Data: []byte("abcd")}})
	require.NoError(t, err)
}

func TestFakeSendAndUpdateCardExposeScriptedErrors(t *testing.T) {
	t.Parallel()
	fake := New()
	rateLimited := &channel.APIError{Provider: DefaultProvider, Kind: channel.ErrorKindRateLimited, RetryAfter: 2 * time.Second}
	fake.SetSendError(rateLimited)
	_, err := fake.Send(t.Context(), channel.SendRequest{ChatID: "oc_1", Text: "hello"})
	require.ErrorIs(t, err, rateLimited)
	assert.True(t, channel.IsRetryable(err))
	assert.Equal(t, 2*time.Second, channel.RetryAfter(err))
	assert.Empty(t, fake.Sends(), "a failed send must not be recorded as delivered")

	fake.SetSendError(nil)
	_, err = fake.Send(t.Context(), channel.SendRequest{ChatID: "oc_1", Text: "hello"})
	require.NoError(t, err)

	dlp := &channel.APIError{Provider: DefaultProvider, Kind: channel.ErrorKindDLP, Message: "sensitive content"}
	fake.SetUpdateCardError(dlp)
	err = fake.UpdateCard(t.Context(), channel.CardUpdate{MessageID: "om_1", Card: channel.CardSpec{Title: "x"}})
	require.ErrorIs(t, err, dlp)
	assert.False(t, channel.IsRetryable(err))
	assert.Empty(t, fake.CardUpdates())

	fake.SetUpdateCardError(nil)
	require.NoError(t, fake.UpdateCard(t.Context(), channel.CardUpdate{MessageID: "om_1", Card: channel.CardSpec{Title: "Updated"}}))
	updates := fake.CardUpdates()
	require.Len(t, updates, 1)
	assert.Equal(t, "om_1", updates[0].MessageID)
	assert.Equal(t, "Updated", updates[0].Card.Title)

	err = fake.UpdateCard(t.Context(), channel.CardUpdate{})
	require.Error(t, err)
	assert.Equal(t, channel.ErrorKindInvalid, channel.ErrorKindOf(err))
}

func TestFakeChatMetadataAndErrors(t *testing.T) {
	t.Parallel()
	fake := New()
	fake.SetChats(
		channel.ChatInfo{ChatID: "oc_1", Name: "Quality room", Mode: "group", External: false},
		channel.ChatInfo{ChatID: "oc_2", Name: "External room", External: true},
	)

	info, err := fake.ChatInfo(t.Context(), "oc_2")
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, "External room", info.Name)
	assert.True(t, info.External)

	_, err = fake.ChatInfo(t.Context(), "oc_missing")
	require.Error(t, err)
	assert.Equal(t, channel.ErrorKindUnknown, channel.ErrorKindOf(err))

	list, err := fake.ListChats(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "oc_1", list[0].ChatID)
	assert.Equal(t, "oc_2", list[1].ChatID)

	fake.AddChat(channel.ChatInfo{ChatID: "oc_1", Name: "Renamed room"})
	list, err = fake.ListChats(t.Context())
	require.NoError(t, err)
	assert.Len(t, list, 2, "re-adding a chat id replaces it")
	assert.Equal(t, "Renamed room", list[0].Name)

	removed := &channel.APIError{Provider: DefaultProvider, Kind: channel.ErrorKindChatRemoved, Message: "chat gone"}
	fake.SetChatInfoError(removed)
	_, err = fake.ChatInfo(t.Context(), "oc_1")
	require.ErrorIs(t, err, removed)
	reason, unavailable := channel.ChatUnavailable(err)
	assert.Equal(t, channel.ErrorKindChatRemoved, reason)
	assert.True(t, unavailable)

	fake.SetChatInfoError(nil)
	listError := errors.New("list unavailable")
	fake.SetListChatsError(listError)
	_, err = fake.ListChats(t.Context())
	require.ErrorIs(t, err, listError)
	fake.SetListChatsError(nil)
	_, err = fake.ListChats(t.Context())
	require.NoError(t, err)
}

func TestFakeSanitizeRawAndBotErrors(t *testing.T) {
	t.Parallel()
	fake := New()
	raw := []byte(`{"event":"value"}`)
	sanitized := fake.SanitizeRaw(raw)
	require.Equal(t, raw, sanitized)
	sanitized[0] = 'X'
	assert.Equal(t, byte('{'), raw[0], "SanitizeRaw returns a copy")

	boom := errors.New("bot info unavailable")
	fake.SetBotError(boom)
	_, err := fake.BotInfo(t.Context())
	require.ErrorIs(t, err, boom)
}

func TestFakeRegistersUnderItsProviderForOpen(t *testing.T) {
	t.Parallel()
	fake := New().WithProvider("channeltest-register-test").WithLabel("Channel test fake")
	Register(fake)

	opened, err := channel.Open(fake.Provider(), channel.Credentials{AppID: "app", AppSecret: "secret"})
	require.NoError(t, err)
	assert.Equal(t, fake, opened)
	registration, ok := channel.Lookup(fake.Provider())
	require.True(t, ok)
	assert.Equal(t, "Channel test fake", registration.Label)
	assert.Equal(t, fake.Capabilities(), registration.Capabilities)
}

var _ channel.Adapter = (*Fake)(nil)

func TestFakeConnectionHooksReportReadyAndStartFailure(t *testing.T) {
	t.Parallel()
	ready := make(chan struct{}, 1)
	readyFake := New()
	readyFake.SetConnectionHooks(channel.ConnectionCallbacks{
		OnReady: func() { ready <- struct{}{} },
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- readyFake.Start(ctx, func(context.Context, *channel.Event) {})
	}()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("the ready hook was not called")
	}
	cancel()
	require.NoError(t, <-done)

	boom := errors.New("connection refused")
	failed := make(chan error, 1)
	failingFake := New()
	failingFake.SetConnectionHooks(channel.ConnectionCallbacks{
		OnError: func(err error) { failed <- err },
	})
	failingFake.SetStartError(boom)
	err := failingFake.Start(t.Context(), func(context.Context, *channel.Event) {})
	require.ErrorIs(t, err, boom)
	assert.ErrorIs(t, <-failed, boom)
}

func TestFakeStartRequiresTheInboundConnectionCapability(t *testing.T) {
	t.Parallel()
	capabilities := DefaultCapabilities()
	capabilities.InboundConnection = false
	fake := New().WithCapabilities(capabilities)
	err := fake.Start(t.Context(), func(context.Context, *channel.Event) {
		t.Error("an adapter without an inbound connection must not deliver events")
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no inbound connection")
}
