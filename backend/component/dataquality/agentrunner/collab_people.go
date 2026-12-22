package agentrunner

import (
	"context"
	"strings"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// maxRoomSenderNameBytes bounds the display name rendered in a room preview or
// tool row. A name is data, never an authority; quoting and bounding it keeps a
// crafted display name from forging a system line.
const maxRoomSenderNameBytes = 256

// collabPerson is the verified product state of one room sender.
type collabPerson struct {
	Name   string
	Active bool
}

// collabSpeakerContext resolves the room senders of one read against current
// principal and owner state. It is computed per read, never cached on a room or
// binding, so an ownership transfer or a deleted account changes the next render.
type collabSpeakerContext struct {
	people           map[int32]collabPerson
	ownerPrincipalID int32
	ownerActive      bool
}

// resolveCollabSpeakers resolves every principal named by a USER message plus
// the agent's current owner, so the reader can show the current display name and
// the owner mark without trusting a stored label.
func (e *Engine) resolveCollabSpeakers(ctx context.Context, agent *store.QualityAgentMessage, messages []*store.QualityAgentRoomMessage) (*collabSpeakerContext, error) {
	speakers := &collabSpeakerContext{people: map[int32]collabPerson{}}
	if agent != nil && agent.OwnerPrincipalID != nil && *agent.OwnerPrincipalID > 0 {
		speakers.ownerPrincipalID = *agent.OwnerPrincipalID
	}
	seen := make(map[int32]bool, len(messages)+1)
	ids := make([]int32, 0, len(messages)+1)
	for _, message := range messages {
		if message == nil || message.SenderKind != storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER ||
			message.SenderPrincipalID == nil || *message.SenderPrincipalID <= 0 {
			continue
		}
		id := *message.SenderPrincipalID
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if speakers.ownerPrincipalID > 0 && !seen[speakers.ownerPrincipalID] {
		ids = append(ids, speakers.ownerPrincipalID)
	}
	for _, id := range ids {
		user, err := e.store.GetUserByID(ctx, int(id))
		if err != nil {
			return nil, errors.Wrap(err, "failed to read a room sender")
		}
		active := user != nil && !user.MemberDeleted && user.Type == storepb.PrincipalType_END_USER
		name := ""
		if user != nil {
			name = strings.TrimSpace(common.TruncateUTF8Bytes(strings.TrimSpace(user.Name), maxRoomSenderNameBytes))
		}
		speakers.people[id] = collabPerson{Name: name, Active: active}
		if id == speakers.ownerPrincipalID {
			speakers.ownerActive = active
		}
	}
	return speakers, nil
}

// view returns the model-facing sender kind, display name and owner mark for one
// room message. An inactive member keeps the stored label but is no longer USER
// or the owner; a message with no recorded principal keeps its stored view.
func (s *collabSpeakerContext) view(message *store.QualityAgentRoomMessage) (kind, name string, fromOwner bool) {
	if message == nil {
		return collabSenderKindLabel(storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_UNSPECIFIED), "", false
	}
	storedName := strings.TrimSpace(common.TruncateUTF8Bytes(strings.TrimSpace(message.SenderName), maxRoomSenderNameBytes))
	if s != nil && message.SenderKind == storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER &&
		message.SenderPrincipalID != nil && *message.SenderPrincipalID > 0 {
		if person, ok := s.people[*message.SenderPrincipalID]; ok {
			if person.Active {
				name = person.Name
				if name == "" {
					name = storedName
				}
				return collabSenderKindLabel(message.SenderKind), name,
					s.ownerActive && *message.SenderPrincipalID == s.ownerPrincipalID
			}
			// A linked account that is now deleted or inactive keeps its stored
			// label as history, but is no longer USER and never the owner.
			return collabSenderKindLabel(storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL), storedName, false
		}
	}
	return collabSenderKindLabel(message.SenderKind), storedName, false
}
