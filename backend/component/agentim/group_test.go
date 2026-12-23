package agentim

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestClassifyGroupSenderMirrorsEligibilitySQL(t *testing.T) {
	t.Parallel()

	principalID := int32(7)
	cases := []struct {
		name        string
		linked      bool
		active      bool
		allowGuests bool
		guestRead   bool
		wantKind    storepb.QualityAgentRoomSenderKind
		wantElig    bool
		wantGuide   string
	}{
		{
			name:     "linked active member is USER",
			linked:   true,
			active:   true,
			wantKind: storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
			wantElig: true,
		},
		{
			name:      "linked inactive member is EXTERNAL with inactive guidance",
			linked:    true,
			active:    false,
			wantKind:  storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL,
			wantElig:  false,
			wantGuide: groupGuidanceInactive,
		},
		{
			name:        "unlinked member is a GUEST only with both switches",
			linked:      false,
			allowGuests: true,
			guestRead:   true,
			wantKind:    storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST,
			wantElig:    true,
		},
		{
			name:        "unlinked member stays EXTERNAL when only the binding allows guests",
			linked:      false,
			allowGuests: true,
			guestRead:   false,
			wantKind:    storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL,
			wantElig:    false,
			wantGuide:   groupGuidanceUnlinked,
		},
		{
			name:        "unlinked member stays EXTERNAL when only the workspace allows guests",
			linked:      false,
			allowGuests: false,
			guestRead:   true,
			wantKind:    storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL,
			wantElig:    false,
			wantGuide:   groupGuidanceUnlinked,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			var principal *int32
			if testCase.linked {
				principal = &principalID
			}
			sender := classifyGroupSender(testCase.linked, principal, "Member", testCase.active, testCase.allowGuests, testCase.guestRead)
			require.Equal(t, testCase.wantKind, sender.Kind)
			require.Equal(t, testCase.wantElig, sender.Eligible)
			require.Equal(t, testCase.wantGuide, sender.Guidance)
			if testCase.linked && testCase.active {
				require.Equal(t, &principalID, sender.PrincipalID)
			} else {
				require.Nil(t, sender.PrincipalID)
			}
		})
	}
}

func TestGroupMessageRelevanceMirrorsWakePolicySQL(t *testing.T) {
	t.Parallel()

	all := storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL
	ownerAll := storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_OWNER_ALL
	mentionOnly := storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY
	unspecified := storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_UNSPECIFIED

	cases := []struct {
		name        string
		eligible    bool
		mentioned   bool
		inThread    bool
		subscribed  bool
		ownerSender bool
		policy      storepb.QualityAgentConversationWakePolicy
		want        bool
	}{
		{name: "ineligible sender never wakes", eligible: false, mentioned: true, policy: all, want: false},
		{name: "subscribed thread reply wakes without a mention", eligible: true, inThread: true, subscribed: true, policy: mentionOnly, want: true},
		{name: "unsubscribed thread reply stays quiet even under all", eligible: true, inThread: true, subscribed: false, policy: all, want: false},
		{name: "mention in a thread wakes once subscribed", eligible: true, mentioned: true, inThread: true, subscribed: true, policy: mentionOnly, want: true},
		{name: "top-level mention wakes under mention_only", eligible: true, mentioned: true, policy: mentionOnly, want: true},
		{name: "top-level message wakes under all", eligible: true, policy: all, want: true},
		{name: "owner message wakes under owner_all", eligible: true, ownerSender: true, policy: ownerAll, want: true},
		{name: "member message stays quiet under owner_all", eligible: true, ownerSender: false, policy: ownerAll, want: false},
		{name: "mentioned member wakes under owner_all", eligible: true, mentioned: true, policy: ownerAll, want: true},
		{name: "unmentioned member stays quiet under mention_only", eligible: true, policy: mentionOnly, want: false},
		{name: "unspecified policy behaves like mention_only", eligible: true, policy: unspecified, want: false},
		{name: "mentioned message wakes under unspecified policy", eligible: true, mentioned: true, policy: unspecified, want: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			got := groupMessageRelevant(testCase.eligible, testCase.mentioned, testCase.inThread,
				testCase.subscribed, testCase.ownerSender, testCase.policy)
			require.Equal(t, testCase.want, got)
		})
	}
}

func TestGroupMessageStorageHonoursStoragePolicy(t *testing.T) {
	t.Parallel()

	fullRoom := storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_FULL_ROOM
	relevantOnly := storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY
	unspecified := storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_UNSPECIFIED

	require.True(t, groupMessageStored(false, fullRoom))
	require.True(t, groupMessageStored(true, fullRoom))
	require.False(t, groupMessageStored(false, relevantOnly))
	require.True(t, groupMessageStored(true, relevantOnly))
	require.True(t, groupMessageStored(false, unspecified))
}

func TestGroupGuidanceKeyIsScopedToSenderChatKindAndWindow(t *testing.T) {
	t.Parallel()

	base := time.Date(2026, 12, 20, 10, 7, 30, 0, time.UTC)
	key := groupGuidanceKey(1, "oc_group", "ou_member", groupGuidanceUnlinked, base)
	require.Equal(t, key, groupGuidanceKey(1, "oc_group", "ou_member", groupGuidanceUnlinked, base.Add(2*time.Minute)),
		"the same sender, chat and kind share one bucket within the window")
	require.NotEqual(t, key, groupGuidanceKey(1, "oc_group", "ou_member", groupGuidanceUnlinked, base.Add(10*time.Minute)),
		"a new bucket admits a fresh guidance")
	require.NotEqual(t, key, groupGuidanceKey(1, "oc_other", "ou_member", groupGuidanceUnlinked, base))
	require.NotEqual(t, key, groupGuidanceKey(1, "oc_group", "ou_other", groupGuidanceUnlinked, base))
	require.NotEqual(t, key, groupGuidanceKey(1, "oc_group", "ou_member", groupGuidanceSuspended, base))
	require.NotEqual(t, key, groupGuidanceKey(2, "oc_group", "ou_member", groupGuidanceUnlinked, base))
}

func TestGroupChatRejectReasonPrefersTheFetchedChatInfo(t *testing.T) {
	t.Parallel()

	require.Equal(t, bindingReasonExternal, chatRejectReason(&ch.ChatInfo{External: true}, nil))
	require.Equal(t, bindingReasonDissolved, chatRejectReason(&ch.ChatInfo{Dissolved: true}, nil))
	require.Empty(t, chatRejectReason(&ch.ChatInfo{}, nil))
	require.Equal(t, bindingReasonExternal, chatRejectReason(nil, &ch.ChatLifecycle{External: true}))
	require.Empty(t, chatRejectReason(nil, &ch.ChatLifecycle{External: false}))
	require.Equal(t, bindingReasonExternal,
		chatRejectReason(&ch.ChatInfo{External: false}, &ch.ChatLifecycle{External: true}),
		"an event that says the chat became external must reject it even if ChatInfo lags")
	require.Equal(t, bindingReasonExternal,
		chatRejectReason(&ch.ChatInfo{External: true, Dissolved: true}, nil),
		"external wins over dissolved so the guard names the stricter reason")
}

func TestGroupChatUnavailableReasonSeparatesRemovalFromTransientFailure(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		err        error
		wantReason string
		wantFatal  bool
	}{
		{name: "dissolved chat", err: &ch.APIError{Kind: ch.ErrorKindChatDissolved, HTTPStatus: 400}, wantReason: bindingReasonDissolved, wantFatal: true},
		{name: "invalid container is removed", err: &ch.APIError{Kind: ch.ErrorKindInvalid, HTTPStatus: 400}, wantReason: bindingReasonRemoved, wantFatal: true},
		{name: "unknown API code is permanent", err: &ch.APIError{Kind: ch.ErrorKindPermanent, HTTPStatus: 400}, wantReason: bindingReasonRemoved, wantFatal: true},
		{name: "server error is retried", err: &ch.APIError{Kind: ch.ErrorKindTransient, HTTPStatus: 500}, wantFatal: false},
		{name: "rate limit is retried", err: &ch.APIError{Kind: ch.ErrorKindRateLimited, HTTPStatus: 429}, wantFatal: false},
		{name: "permission error is retried so a bad scope never revokes", err: &ch.APIError{Kind: ch.ErrorKindPermission, HTTPStatus: 403}, wantFatal: false},
		{name: "deadline is retried", err: context.DeadlineExceeded, wantFatal: false},
		{name: "unclassified transport error is retried", err: errors.New("connection refused"), wantFatal: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			reason, fatal := groupChatUnavailableReason(testCase.err)
			require.Equal(t, testCase.wantReason, reason)
			require.Equal(t, testCase.wantFatal, fatal)
		})
	}
}

func TestGroupSystemAndGuidanceTexts(t *testing.T) {
	t.Parallel()

	require.Equal(t, `The group chat was renamed to "Quality room".`, groupRenameSystemText("Quality room"))
	require.Equal(t, "A member joined the group.", groupMembershipSystemText(ch.ChatLifecycleUserAdded, 1, 0))
	require.Equal(t, "2 members joined the group.", groupMembershipSystemText(ch.ChatLifecycleUserAdded, 2, 0))
	require.Equal(t, "A member left the group.", groupMembershipSystemText(ch.ChatLifecycleUserRemoved, 0, 1))
	require.Equal(t, "2 members left the group.", groupMembershipSystemText(ch.ChatLifecycleUserWithdrawn, 0, 2))
	require.Empty(t, groupMembershipSystemText(ch.ChatLifecycleUserAdded, 0, 0))
	require.Empty(t, groupMembershipSystemText(ch.ChatLifecycleBotAdded, 1, 0))

	require.Equal(t, "group-welcome:abc", groupWelcomeKey("abc"))
	require.Equal(t, "system:evt_1", groupSystemMessageKey("evt_1"))
	require.Empty(t, groupSystemMessageKey("  "))

	for _, kind := range []string{
		groupGuidanceNotEnabled, groupGuidancePending, groupGuidanceSuspended,
		groupGuidanceUnlinked, groupGuidanceInactive, groupGuidancePaused, groupGuidanceDisabled,
	} {
		require.NotEmpty(t, groupGuidanceText(kind), kind)
	}
	require.Empty(t, groupGuidanceText("unknown"))
	require.Contains(t, groupWelcomeText("Quality Bot"), "Quality Bot")
	require.NotEmpty(t, groupWelcomeText(""))
}

func TestGroupRevokeReasonTextIsReadable(t *testing.T) {
	t.Parallel()

	require.Equal(t, "group chat became external", groupRevokeReasonText(bindingReasonExternal))
	require.Equal(t, "the bot was removed from the group", groupRevokeReasonText(bindingReasonRemoved))
	require.Equal(t, "the group was dissolved", groupRevokeReasonText(bindingReasonDissolved))
	require.Equal(t, "the pending group binding expired", groupRevokeReasonText(bindingReasonExpired))
	require.Equal(t, "group binding revoked", groupRevokeReasonText("other"))
}

func TestChatTitleAndModePrefersChatInfoAndFallsBackToTheEvent(t *testing.T) {
	t.Parallel()

	info := &ch.ChatInfo{Name: "Fetched name", Mode: "topic"}
	title, mode := chatTitleAndMode(info, &ch.ChatLifecycle{Name: "Event name", Mode: "group"})
	require.Equal(t, "Fetched name", title)
	require.Equal(t, "topic", mode)

	title, mode = chatTitleAndMode(nil, &ch.ChatLifecycle{Name: " Event name ", Mode: " group "})
	require.Equal(t, "Event name", title)
	require.Equal(t, "group", mode)

	title, mode = chatTitleAndMode(&ch.ChatInfo{}, &ch.ChatLifecycle{Name: "Event name", Mode: "group"})
	require.Equal(t, "Event name", title)
	require.Equal(t, "group", mode)

	title, mode = chatTitleAndMode(nil, nil)
	require.Empty(t, title)
	require.Empty(t, mode)
}

func TestGroupEffectiveTitleMatchesTheStoredTitleCap(t *testing.T) {
	t.Parallel()

	require.Equal(t, "Quality room", groupEffectiveTitle(" Quality room "))
	atCap := strings.Repeat("x", groupTitleLimit)
	require.Equal(t, atCap, groupEffectiveTitle(atCap))
	overCap := strings.Repeat("x", groupTitleLimit+10)
	require.Equal(t, overCap[:groupTitleLimit], groupEffectiveTitle(overCap),
		"an over-long title is truncated the way the store persists it, so the next event looks unchanged")
}

func TestProcessRejectsMismatchedEventsBeforeTouchingTheStore(t *testing.T) {
	t.Parallel()

	bridge := NewBridge(nil, nil)
	channel := &store.QualityAgentChannelMessage{
		ID:          1,
		AgentID:     5,
		AppID:       "cli_this",
		TenantKey:   "tenant_this",
		WorkspaceID: "ws",
	}
	cases := []struct {
		name           string
		channel        *store.QualityAgentChannelMessage
		event          *ch.Event
		wantIgnored    bool
		wantReasonPart string
	}{
		{name: "nil channel", event: &ch.Event{Kind: ch.EventUnknown}, wantIgnored: true, wantReasonPart: "missing channel"},
		{name: "nil event", channel: channel, wantIgnored: true, wantReasonPart: "missing channel or event"},
		{
			name:        "another app",
			channel:     channel,
			event:       &ch.Event{AppID: "cli_other", Kind: ch.EventMessage, Message: &ch.MessageEvent{Sender: ch.Sender{Kind: ch.SenderHuman}, ChatType: ch.ChatTypeGroup, MessageID: "om_1", ChatID: "oc_1", Text: "hi"}},
			wantIgnored: true, wantReasonPart: "another app",
		},
		{
			name:        "another tenant",
			channel:     channel,
			event:       &ch.Event{Issuer: "tenant_other", Kind: ch.EventMessage, Message: &ch.MessageEvent{Sender: ch.Sender{Kind: ch.SenderHuman}, ChatType: ch.ChatTypeGroup, MessageID: "om_1", ChatID: "oc_1", Text: "hi"}},
			wantIgnored: true, wantReasonPart: "another tenant",
		},
		{
			name:        "bot message",
			channel:     channel,
			event:       &ch.Event{Kind: ch.EventMessage, Message: &ch.MessageEvent{Sender: ch.Sender{Kind: ch.SenderBot}, ChatType: ch.ChatTypeGroup, MessageID: "om_1", ChatID: "oc_1", Text: "hi"}},
			wantIgnored: true, wantReasonPart: "bot message",
		},
		{
			name:        "card action without a body",
			channel:     channel,
			event:       &ch.Event{Kind: ch.EventCardAction},
			wantIgnored: true, wantReasonPart: "no body",
		},
		{
			name:        "group message without id",
			channel:     channel,
			event:       &ch.Event{Kind: ch.EventMessage, Message: &ch.MessageEvent{Sender: ch.Sender{Kind: ch.SenderHuman}, ChatType: ch.ChatTypeGroup, ChatID: "oc_1", Text: "hi"}},
			wantIgnored: true, wantReasonPart: "no id",
		},
		{
			name:        "group message without a sender",
			channel:     channel,
			event:       &ch.Event{Kind: ch.EventMessage, Message: &ch.MessageEvent{Sender: ch.Sender{Kind: ch.SenderHuman}, ChatType: ch.ChatTypeGroup, MessageID: "om_1", ChatID: "oc_1", Text: "hi"}},
			wantIgnored: true, wantReasonPart: "no sender",
		},
		{
			name:        "group message without readable text",
			channel:     channel,
			event:       &ch.Event{Kind: ch.EventMessage, Message: &ch.MessageEvent{Sender: ch.Sender{Kind: ch.SenderHuman, ChannelLocalID: "ou_1"}, ChatType: ch.ChatTypeGroup, MessageID: "om_1", ChatID: "oc_1", Text: "  "}},
			wantIgnored: true, wantReasonPart: "no text",
		},
		{
			name:        "lifecycle event without a chat id",
			channel:     channel,
			event:       &ch.Event{Kind: ch.EventChatLifecycle, Chat: &ch.ChatLifecycle{Kind: ch.ChatLifecycleUserAdded}},
			wantIgnored: true, wantReasonPart: "no chat id",
		},
		{
			name:        "bot added for an unbound channel",
			channel:     &store.QualityAgentChannelMessage{ID: 2, AppID: "cli_this", TenantKey: "tenant_this"},
			event:       &ch.Event{Kind: ch.EventChatLifecycle, Chat: &ch.ChatLifecycle{Kind: ch.ChatLifecycleBotAdded, ChatID: "oc_1"}},
			wantIgnored: true, wantReasonPart: "not bound",
		},
		{
			name:        "unknown lifecycle event",
			channel:     channel,
			event:       &ch.Event{Kind: ch.EventChatLifecycle, Chat: &ch.ChatLifecycle{Kind: ch.ChatLifecycleUnknown, ChatID: "oc_1"}},
			wantIgnored: true, wantReasonPart: "not handled",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			outcome, err := bridge.Process(context.Background(), testCase.channel, testCase.event, nil)
			require.NoError(t, err)
			require.Equal(t, testCase.wantIgnored, outcome.Ignored)
			require.Contains(t, outcome.Reason, testCase.wantReasonPart)
		})
	}
}

func TestOutboxSpacingKeepsOneIntervalPerChat(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	var sleeps []time.Duration
	worker := &OutboxWorker{
		now:          func() time.Time { return now },
		sentAt:       map[string]time.Time{},
		sendInterval: defaultOutboundSendInterval,
		sleep: func(_ context.Context, d time.Duration) error {
			sleeps = append(sleeps, d)
			now = now.Add(d)
			return nil
		},
	}
	require.NoError(t, worker.waitForChat(context.Background(), 1, "oc_a"), "the first send to a chat waits nothing")
	worker.markSent(1, "oc_a")
	require.NoError(t, worker.waitForChat(context.Background(), 1, "oc_a"))
	require.Equal(t, []time.Duration{defaultOutboundSendInterval}, sleeps)
	require.NoError(t, worker.waitForChat(context.Background(), 1, "oc_a"), "the chat is now inside the interval")
	require.Len(t, sleeps, 1)

	// Another chat has its own spacing budget.
	require.NoError(t, worker.waitForChat(context.Background(), 1, "oc_b"))
	// Another channel to the same chat id is a separate bot and budget.
	require.NoError(t, worker.waitForChat(context.Background(), 2, "oc_a"))
	require.Len(t, sleeps, 1)

	now = now.Add(defaultOutboundSendInterval)
	require.NoError(t, worker.waitForChat(context.Background(), 1, "oc_a"))
	require.Len(t, sleeps, 1, "a send after the interval does not wait")

	worker.SetSendInterval(0)
	worker.markSent(1, "oc_a")
	require.NoError(t, worker.waitForChat(context.Background(), 1, "oc_a"))
	require.Len(t, sleeps, 1, "zero disables the spacing")
}

func TestOutboxSpacingStopsOnCancellation(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	worker := &OutboxWorker{
		now:          func() time.Time { return now },
		sentAt:       map[string]time.Time{chatSendKey(1, "oc_a"): now},
		sendInterval: defaultOutboundSendInterval,
		sleep:        sleepContext,
	}
	require.ErrorIs(t, worker.waitForChat(ctx, 1, "oc_a"), context.Canceled)
}

func TestChatSendKeyScopesByChannelAndChat(t *testing.T) {
	t.Parallel()

	require.Equal(t, "1:oc_a", chatSendKey(1, "oc_a"))
	require.NotEqual(t, chatSendKey(1, "oc_a"), chatSendKey(2, "oc_a"))
}
