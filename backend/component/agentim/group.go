package agentim

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
)

// GroupAPI is the Feishu chat metadata surface the bridge reads to bind and
// reconcile groups. *feishu.Client implements it; tests use a fake.
type GroupAPI interface {
	ChatInfo(ctx context.Context, chatID string) (*feishu.ChatInfo, error)
	ListChats(ctx context.Context) ([]feishu.ChatInfo, error)
}

// GroupClientFactory builds a chat-metadata client for one app credential pair.
// The runner uses it to cache one client per channel; tests return a fake.
type GroupClientFactory func(appID, appSecret string) GroupAPI

// GroupBindingNotice is one group-binding lifecycle notice for the agent's
// owner. State is pending, active, suspended or revoked; Reason explains the
// transition (awaiting_approval, approved, external, removed, dissolved,
// expired or suspended). BindingResourceID is the binding's store resource id,
// not a full resource name.
type GroupBindingNotice struct {
	AgentID           int64
	OwnerPrincipalID  int32
	AgentName         string
	BindingResourceID string
	ChatTitle         string
	State             string
	Reason            string
}

// GroupBindingNotifier delivers a group-binding lifecycle notice to the agent's
// owner. The API service implements it; nil disables notifications.
type GroupBindingNotifier interface {
	NotifyQualityAgentGroupBinding(ctx context.Context, notice GroupBindingNotice) error
}

// Feishu chat lifecycle event types the bridge reacts to. The adapter only
// classifies im.chat.* events; the bridge decides which ones matter.
const (
	eventTypeBotAdded      = "im.chat.member.bot.added_v1"
	eventTypeBotDeleted    = "im.chat.member.bot.deleted_v1"
	eventTypeChatUpdated   = "im.chat.updated_v1"
	eventTypeChatDisbanded = "im.chat.disbanded_v1"
	eventTypeUserAdded     = "im.chat.member.user.added_v1"
	eventTypeUserDeleted   = "im.chat.member.user.deleted_v1"
	eventTypeUserWithdrawn = "im.chat.member.user.withdrawn_v1"
)

// groupTitleLimit mirrors the store's 200-byte cap on a conversation title.
const groupTitleLimit = 200

// Guidance kinds. Each is a rate-limit bucket and the key into the guidance
// text; one sender gets at most one guidance of a kind per window.
const (
	groupGuidanceNotEnabled = "not-enabled"
	groupGuidancePending    = "pending"
	groupGuidanceSuspended  = "suspended"
	groupGuidanceUnlinked   = "unlinked"
	groupGuidanceInactive   = "inactive"
	groupGuidanceConflict   = "conflict"
	groupGuidancePaused     = "paused"
	groupGuidanceDisabled   = "disabled"
)

// Binding notice states and reasons; they mirror the proto comments on
// QualityAgentGroupBindingDetail.
const (
	bindingStatePending   = "pending"
	bindingStateActive    = "active"
	bindingStateSuspended = "suspended"
	bindingStateRevoked   = "revoked"

	bindingReasonAwaitingApproval = "awaiting_approval"
	bindingReasonApproved         = "approved"
	bindingReasonExternal         = "external"
	bindingReasonRemoved          = "removed"
	bindingReasonDissolved        = "dissolved"
	bindingReasonExpired          = "expired"
	bindingReasonSuspended        = "suspended"
)

// groupSender is the resolved role of one inbound group message sender.
type groupSender struct {
	Kind        storepb.QualityAgentRoomSenderKind
	PrincipalID *int32
	DisplayName string
	Eligible    bool
	// Guidance is the rate-limit kind sent when an ineligible sender mentions
	// the bot.
	Guidance string
}

// classifyGroupSender maps a linked identity and the workspace/binding guest
// switches onto the store's sender kinds. It mirrors qualityAgentGroupEligibilitySQL:
// an active product member is USER, an unlinked member is a GUEST only when both
// switches allow it, and everyone else is EXTERNAL.
func classifyGroupSender(linked bool, principalID *int32, displayName string, memberActive, allowGuests, guestReadOnly bool) groupSender {
	if linked {
		if memberActive {
			return groupSender{
				Kind:        storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
				PrincipalID: principalID,
				DisplayName: displayName,
				Eligible:    true,
			}
		}
		return groupSender{
			Kind:        storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL,
			DisplayName: displayName,
			Guidance:    groupGuidanceInactive,
		}
	}
	if allowGuests && guestReadOnly {
		return groupSender{
			Kind:     storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST,
			Eligible: true,
		}
	}
	return groupSender{
		Kind:     storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL,
		Guidance: groupGuidanceUnlinked,
	}
}

// groupMessageRelevant mirrors qualityAgentGroupRelevanceSQL: an ineligible
// sender never wakes the agent; a thread reply counts only while the agent is
// subscribed; a top-level message counts on a mention or under the binding's
// wake policy.
func groupMessageRelevant(eligible, mentionedBot, inThread, subscribed, ownerSender bool, wakePolicy storepb.QualityAgentConversationWakePolicy) bool {
	if !eligible {
		return false
	}
	if inThread {
		return subscribed
	}
	if mentionedBot {
		return true
	}
	switch wakePolicy {
	case storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL:
		return true
	case storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_OWNER_ALL:
		return ownerSender
	case storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_UNSPECIFIED,
		storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY:
		return false
	default:
		return false
	}
}

// groupMessageStored reports whether a message is kept in the room: full_room
// keeps every human message, relevant_only keeps only what can wake the agent.
func groupMessageStored(relevant bool, policy storepb.QualityAgentConversationStoragePolicy) bool {
	switch policy {
	case storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY:
		return relevant
	case storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_UNSPECIFIED,
		storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_FULL_ROOM:
		return true
	default:
		return true
	}
}

// chatRejectReason returns the reject reason for a chat that must never carry a
// binding: an external chat is a hard reject and a dissolved chat has no room
// left to bind. A fetched ChatInfo is authoritative; the event's flags only
// apply when no ChatInfo was read.
func chatRejectReason(info *feishu.ChatInfo, hint *feishu.ChatLifecycle) string {
	external := info != nil && info.External
	dissolved := info != nil && strings.EqualFold(strings.TrimSpace(info.ChatStatus), "dissolved")
	if hint != nil && hint.External != nil && *hint.External {
		external = true
	}
	switch {
	case external:
		return bindingReasonExternal
	case dissolved:
		return bindingReasonDissolved
	default:
		return ""
	}
}

// chatTitleAndMode prefers the fetched ChatInfo and falls back to the event's
// before/after snapshot when the chat client is unavailable.
func chatTitleAndMode(info *feishu.ChatInfo, hint *feishu.ChatLifecycle) (title, mode string) {
	if info != nil {
		title, mode = strings.TrimSpace(info.Name), strings.TrimSpace(info.ChatMode)
	}
	if hint != nil {
		if title == "" {
			title = strings.TrimSpace(hint.Name)
		}
		if mode == "" {
			mode = strings.TrimSpace(hint.ChatMode)
		}
	}
	return title, mode
}

// groupChatUnavailableReason classifies a ChatInfo failure. A permanent
// rejection means the bot is no longer in the chat or the chat is gone; a
// transient failure must be retried and must never revoke a binding.
func groupChatUnavailableReason(err error) (reason string, fatal bool) {
	var apiErr *feishu.APIError
	if errors.As(err, &apiErr) && apiErr != nil && apiErr.Code == 232009 {
		return bindingReasonDissolved, true
	}
	switch feishu.ClassifyError(err) {
	case feishu.ErrorKindInvalid, feishu.ErrorKindPermanent:
		return bindingReasonRemoved, true
	case feishu.ErrorKindUnknown, feishu.ErrorKindRateLimited, feishu.ErrorKindTransient,
		feishu.ErrorKindDLP, feishu.ErrorKindPermission, feishu.ErrorKindThreadUnsupported:
		return "", false
	default:
		return "", false
	}
}

// guidanceBucket is the 10-minute window a guidance key is scoped to.
func guidanceBucket(now time.Time) int64 {
	return now.UTC().Truncate(guidanceWindow).Unix()
}

// groupGuidanceKey scopes one guidance kind to one sender in one group chat;
// the sender can be told the same thing at most once per window.
func groupGuidanceKey(channelID int64, chatID, openID, kind string, now time.Time) string {
	return fmt.Sprintf("guidance:group:%d:%s:%s:%s:%d", channelID, chatID, openID, kind, guidanceBucket(now))
}

// groupWelcomeKey is the outbox idempotency key of a binding's welcome, so a
// retried bot-added event or a reconcile pass cannot welcome twice.
func groupWelcomeKey(bindingResourceID string) string {
	return "group-welcome:" + bindingResourceID
}

// groupSystemMessageKey makes one lifecycle event's system note idempotent; an
// event without an id yields an empty key and no note is written.
func groupSystemMessageKey(eventID string) string {
	if strings.TrimSpace(eventID) == "" {
		return ""
	}
	return "system:" + eventID
}

// groupRevokeReasonText is the last_error text recorded on a binding's queued
// outbound messages when it is revoked.
func groupRevokeReasonText(reason string) string {
	switch reason {
	case bindingReasonExternal:
		return "group chat became external"
	case bindingReasonRemoved:
		return "the bot was removed from the group"
	case bindingReasonDissolved:
		return "the group was dissolved"
	case bindingReasonExpired:
		return "the pending group binding expired"
	default:
		return "group binding revoked"
	}
}

// groupGuidanceText is the one-line answer a group gets when the bot is
// mentioned but cannot act. It never reveals quality data.
func groupGuidanceText(kind string) string {
	switch kind {
	case groupGuidanceNotEnabled:
		return "This group is not enabled for this agent. Ask the agent's owner to add the bot to the group and approve it."
	case groupGuidancePending:
		return "This group is waiting for the agent owner's approval. I will answer once it is approved."
	case groupGuidanceSuspended:
		return "This group is paused. I will answer again once it is resumed."
	case groupGuidanceUnlinked:
		return "Link your IM account to metaxisdata first. Open metaxisdata, go to Linked IM accounts, generate a link code, and send `link <code>` to the bot in a direct message."
	case groupGuidanceInactive:
		return "Your linked metaxisdata account is no longer active. Contact an administrator."
	case groupGuidanceConflict:
		return "I could not verify your linked account in this group. Ask an administrator to review the identity conflict in metaxisdata, then try again."
	case groupGuidancePaused:
		return "This agent is paused and cannot answer right now."
	case groupGuidanceDisabled:
		return "This agent is disabled and can no longer answer."
	default:
		return ""
	}
}

// groupWelcomeText introduces the bot to a newly bound group. It states the
// read-only boundary and the visibility of group history up front.
func groupWelcomeText(agentName string) string {
	name := strings.TrimSpace(agentName)
	if name == "" {
		return "Hi! I am a data quality agent. Mention me with @ to ask about data quality in my scope. Write actions need my owner's approval. Messages in this group are visible to my owner and workspace administrators."
	}
	return fmt.Sprintf("Hi! I am %s, a data quality agent. Mention me with @ to ask about data quality in my scope. Write actions need my owner's approval. Messages in this group are visible to my owner and workspace administrators.", name)
}

// groupRenameSystemText is the room note written when a chat's title changes.
func groupRenameSystemText(title string) string {
	return fmt.Sprintf("The group chat was renamed to %q.", strings.TrimSpace(title))
}

// groupEffectiveTitle truncates a chat title the way the store persists it, so
// an over-long name does not look renamed on every chat-updated event.
func groupEffectiveTitle(title string) string {
	title = strings.TrimSpace(title)
	if len(title) <= groupTitleLimit {
		return title
	}
	return title[:groupTitleLimit]
}

// groupMembershipSystemText is the room note written for a user join or leave
// event. It counts people instead of naming them: the product does not mirror
// the group's member list and must not leak open_ids into room history.
func groupMembershipSystemText(eventType string, added, removed []string) string {
	switch eventType {
	case eventTypeUserAdded:
		return groupMemberCountText(len(added), "joined")
	case eventTypeUserDeleted, eventTypeUserWithdrawn:
		return groupMemberCountText(len(removed), "left")
	default:
		return ""
	}
}

func groupMemberCountText(count int, verb string) string {
	switch {
	case count <= 0:
		return ""
	case count == 1:
		return "A member " + verb + " the group."
	default:
		return fmt.Sprintf("%d members %s the group.", count, verb)
	}
}
