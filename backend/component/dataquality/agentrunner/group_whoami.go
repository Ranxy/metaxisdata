package agentrunner

import (
	"context"
	"strings"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// groupWhoami is the group-lane identity read. It accepts only the full
// roomMessage resource name of a message that actually triggered work for this
// agent — an eligible mention, an unread subscribed-thread reply, or an unread
// top-level message admitted by the room's wake policy. It reports the verified
// member's relation, current display name and in-scope owned checks only; no
// principal id, contact data, IAM scopes, owned-agent list or other members.
func (e *Engine) groupWhoami(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, arguments string) (string, error) {
	var input struct {
		RoomMessage string `json:"room_message"`
	}
	if err := decodeWhoamiArguments(arguments, &input); err != nil {
		return "", err
	}
	reference := strings.TrimSpace(input.RoomMessage)
	if reference == "" {
		return "", errors.New("whoami needs room_message: the full roomMessage resource name that asked the question or mentioned the bot")
	}
	roomID, messageID, err := parseCollabRoomMessageReference(collabAgentName(session.WorkspaceID, agent), reference)
	if err != nil {
		return "", err
	}
	room, binding, err := e.collabRoom(ctx, session, roomID)
	if err != nil {
		return "", err
	}
	message, err := e.collabMessage(ctx, room, messageID)
	if err != nil {
		return "", err
	}
	eligible, err := e.collabMessageEligible(ctx, binding, message)
	if err != nil {
		return "", err
	}
	if !eligible {
		return "", errors.New("whoami only accepts a message from an active linked member or an allowed guest")
	}
	triggered, err := e.collabMessageTriggeredWake(ctx, session, agent, room, binding, message)
	if err != nil {
		return "", err
	}
	if !triggered {
		return "", errors.New("whoami only accepts the request message that triggered this wake: a mention, an unread subscribed-thread reply, or an unread top-level message admitted by the room's wake policy")
	}

	speakers, err := e.resolveCollabSpeakers(ctx, agent, []*store.QualityAgentRoomMessage{message})
	if err != nil {
		return "", err
	}
	kind, displayName, fromOwner := speakers.view(message)
	var relation string
	switch kind {
	case "user":
		relation = "member"
	case "guest":
		relation = "guest"
	case "external":
		relation = "external"
	default:
		return "", errors.New("whoami requires a message from a person")
	}

	payload := map[string]any{"relation": relation}
	if relation != "member" {
		payload["message"] = "This sender has no linked product account; there is no personal scope to report."
		return marshalJSON(payload)
	}
	if message.SenderPrincipalID == nil || *message.SenderPrincipalID <= 0 {
		return "", errors.New("the request message has no verified member identity")
	}
	if name := strings.TrimSpace(common.TruncateUTF8Bytes(strings.TrimSpace(displayName), maxSpeakerNameBytes)); name != "" {
		payload["display_name"] = name
	}
	checks, count, err := e.whoamiOwnedChecks(ctx, session.WorkspaceID, agent, *message.SenderPrincipalID)
	if err != nil {
		return "", err
	}
	payload["owned_checks"] = map[string]any{
		"count":     count,
		"items":     checks,
		"truncated": count > len(checks),
	}
	if fromOwner {
		payload["from_agent_owner"] = true
	}
	return marshalJSON(payload)
}

// parseCollabRoomMessageReference requires the full roomMessage resource name
// of this agent's room; a bare message id or another agent's room is refused so
// a message from an unrelated room cannot be used to look up a person.
func parseCollabRoomMessageReference(agentName, reference string) (roomID, messageID string, err error) {
	prefix := agentName + "/conversations/"
	if !strings.HasPrefix(reference, prefix) {
		return "", "", errors.New("whoami needs the full roomMessage resource name (workspaces/{workspace}/qualityAgents/{agent}/conversations/{room}/roomMessages/{id})")
	}
	parts := strings.Split(strings.TrimPrefix(reference, prefix), "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] != "roomMessages" || parts[2] == "" {
		return "", "", errors.New("whoami needs the full roomMessage resource name (…/conversations/{room}/roomMessages/{id})")
	}
	return parts[0], parts[2], nil
}

// collabMessageEligible mirrors qualityAgentGroupEligibilitySQL: an active linked
// member, or a guest when both the binding and the workspace allow guests. A
// historical USER row whose account is now inactive is no longer eligible.
func (e *Engine) collabMessageEligible(ctx context.Context, binding *store.QualityAgentGroupBindingMessage, message *store.QualityAgentRoomMessage) (bool, error) {
	if message == nil {
		return false, nil
	}
	switch message.SenderKind {
	case storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER:
		if message.SenderPrincipalID == nil || *message.SenderPrincipalID <= 0 {
			return false, nil
		}
		user, err := e.store.GetUserByID(ctx, int(*message.SenderPrincipalID))
		if err != nil {
			return false, errors.Wrap(err, "failed to read the request sender")
		}
		return user != nil && !user.MemberDeleted && user.Type == storepb.PrincipalType_END_USER, nil
	case storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST:
		if binding == nil || !binding.AllowGuests {
			return false, nil
		}
		includeGuests, err := e.collabIncludeGuests(ctx)
		if err != nil {
			return false, errors.Wrap(err, "failed to read the workspace guest switch")
		}
		return includeGuests, nil
	default:
		return false, nil
	}
}

// collabMessageTriggeredWake reports whether the message could have caused this
// agent's current group work: an eligible mention, an unread subscribed-thread
// reply, or an unread top-level message admitted by the binding's wake policy.
func (e *Engine) collabMessageTriggeredWake(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, room *store.QualityAgentConversationMessage, binding *store.QualityAgentGroupBindingMessage, message *store.QualityAgentRoomMessage) (bool, error) {
	if message.MentionedBot {
		return true, nil
	}
	if message.ThreadRootMessageID != nil && *message.ThreadRootMessageID != message.ID {
		processed, found, err := e.store.GetQualityAgentThreadProcessedVersion(ctx, room.ID, *message.ThreadRootMessageID, session.AgentID)
		if err != nil {
			return false, errors.Wrap(err, "failed to read the thread cursor")
		}
		return found && message.RoomVersion > processed, nil
	}
	processed, found, err := e.store.GetQualityAgentRoomCursor(ctx, session.AgentID, room.ID)
	if err != nil {
		return false, errors.Wrap(err, "failed to read the room cursor")
	}
	if !found {
		// Mirror read_room_messages: no cursor row means the agent starts caught up
		// to the room's creation.
		processed = room.Version
	}
	if message.RoomVersion <= processed {
		return false, nil
	}
	if binding == nil {
		return false, nil
	}
	switch binding.WakePolicy {
	case storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL:
		return true, nil
	case storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_OWNER_ALL:
		if message.SenderPrincipalID == nil || agent == nil || agent.OwnerPrincipalID == nil {
			return false, nil
		}
		return *message.SenderPrincipalID == *agent.OwnerPrincipalID, nil
	case storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_UNSPECIFIED,
		storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY:
		return false, nil
	default:
		return false, nil
	}
}
