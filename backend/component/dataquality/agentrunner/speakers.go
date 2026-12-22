package agentrunner

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// maxSpeakerNameBytes bounds a displayed person name. Names are data, not
// instructions; quoting and bounding them keeps a crafted display name from
// forging a system or authority line.
const maxSpeakerNameBytes = 256

// maxSpeakerLines bounds the verified-speaker block of one wake.
const maxSpeakerLines = 5

// ownerSpeakerRelation is the server-verified relation of a human speaker to
// the agent. It is computed at read time from the owner pointer and the
// current principal rows; it is never inferred from message text.
type ownerSpeakerRelation string

const (
	// speakerIsOwner is the agent's active owner.
	speakerIsOwner ownerSpeakerRelation = "owner"
	// speakerIsOwnerlessAdmin is an administrator speaking while the agent has no
	// owner pointer.
	speakerIsOwnerlessAdmin ownerSpeakerRelation = "ownerless_admin"
	// speakerIsWorkspaceAdmin is an administrator who is not the current owner
	// (only reachable on stale pending rows after a transfer or owner assignment).
	speakerIsWorkspaceAdmin ownerSpeakerRelation = "workspace_admin"
	// speakerIsMember is any other active workspace member.
	speakerIsMember ownerSpeakerRelation = "member"
	// speakerIsFormerOwner is the owner pointer's principal when that account is
	// deleted or no longer an active END_USER. It is never called the owner.
	speakerIsFormerOwner ownerSpeakerRelation = "former_owner"
	// speakerIsInactive is an inactive or missing principal.
	speakerIsInactive ownerSpeakerRelation = "inactive"
)

// ownerSpeaker is one verified human speaker of an owner-lane wake.
type ownerSpeaker struct {
	// PrincipalID is internal only; it is never rendered into model text.
	PrincipalID int32
	DisplayName string
	Relation    ownerSpeakerRelation
}

// active reports whether the speaker may be treated as a current workspace
// member for scope lookups.
func (s ownerSpeaker) active() bool {
	switch s.Relation {
	case speakerIsOwner, speakerIsOwnerlessAdmin, speakerIsWorkspaceAdmin, speakerIsMember:
		return true
	default:
		return false
	}
}

// label is the model-facing phrase for the relation.
func (s ownerSpeaker) label() string {
	switch s.Relation {
	case speakerIsOwner:
		return "agent owner"
	case speakerIsOwnerlessAdmin:
		return "workspace administrator (agent has no owner pointer)"
	case speakerIsWorkspaceAdmin:
		return "workspace administrator"
	case speakerIsMember:
		return "member"
	case speakerIsFormerOwner:
		return "former owner (account inactive)"
	default:
		return "inactive account"
	}
}

// classifyOwnerSpeaker resolves one principal against the agent's current owner
// pointer and active state. The three-state rule is the product's owner rule:
// an active owner is the owner; an empty owner pointer lets an administrator
// speak (ownerless_admin); an owner pointer whose account is deleted or inactive
// blocks sending and names the speaker former_owner, never owner.
func (e *Engine) classifyOwnerSpeaker(ctx context.Context, agent *store.QualityAgentMessage, principalID int32) (ownerSpeaker, error) {
	speaker := ownerSpeaker{PrincipalID: principalID}
	if principalID <= 0 {
		speaker.Relation = speakerIsInactive
		return speaker, nil
	}
	user, err := e.store.GetUserByID(ctx, int(principalID))
	if err != nil {
		return ownerSpeaker{}, errors.Wrap(err, "failed to read the wake speaker")
	}
	if user != nil {
		speaker.DisplayName = user.Name
	}
	speakerActive := user != nil && !user.MemberDeleted && user.Type == storepb.PrincipalType_END_USER

	var owner *store.UserMessage
	if agent != nil && agent.OwnerPrincipalID != nil && *agent.OwnerPrincipalID > 0 {
		owner, err = e.store.GetUserByID(ctx, int(*agent.OwnerPrincipalID))
		if err != nil {
			return ownerSpeaker{}, errors.Wrap(err, "failed to read the agent owner")
		}
	}
	ownerActive := owner != nil && !owner.MemberDeleted && owner.Type == storepb.PrincipalType_END_USER
	isOwner := agent != nil && agent.OwnerPrincipalID != nil && *agent.OwnerPrincipalID == principalID

	var isAdmin bool
	if speakerActive && e.checker != nil {
		isAdmin, err = e.checker.CheckPermission(ctx, permission.DataQualityAgentsManage, user)
		if err != nil {
			return ownerSpeaker{}, errors.Wrap(err, "failed to resolve the speaker's administrator permission")
		}
	}

	switch {
	case agent == nil || agent.OwnerPrincipalID == nil:
		switch {
		case speakerActive && isAdmin:
			speaker.Relation = speakerIsOwnerlessAdmin
		case speakerActive:
			speaker.Relation = speakerIsMember
		default:
			speaker.Relation = speakerIsInactive
		}
	case isOwner:
		if ownerActive {
			speaker.Relation = speakerIsOwner
		} else {
			speaker.Relation = speakerIsFormerOwner
		}
	case speakerActive && isAdmin:
		speaker.Relation = speakerIsWorkspaceAdmin
	case speakerActive:
		speaker.Relation = speakerIsMember
	default:
		speaker.Relation = speakerIsInactive
	}
	return speaker, nil
}

// resolveOwnerSpeakers returns the verified human speakers of this wake from its
// pending ASK/CHANNEL rows, deduplicated by principal in wake order. Event,
// scheduled and subagent wakes have no such rows and return nil; the model is
// never told an event wake was spoken by the owner.
func (e *Engine) resolveOwnerSpeakers(ctx context.Context, agent *store.QualityAgentMessage, pending []*store.QualityAgentTranscriptMessage) ([]ownerSpeaker, error) {
	seen := map[int32]bool{}
	var speakers []ownerSpeaker
	for _, message := range pending {
		if message == nil {
			continue
		}
		if message.Origin != storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK &&
			message.Origin != storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL {
			continue
		}
		if message.SenderPrincipalID == nil || *message.SenderPrincipalID <= 0 {
			continue
		}
		principalID := *message.SenderPrincipalID
		if seen[principalID] {
			continue
		}
		seen[principalID] = true
		speaker, err := e.classifyOwnerSpeaker(ctx, agent, principalID)
		if err != nil {
			return nil, err
		}
		speakers = append(speakers, speaker)
	}
	return speakers, nil
}

// renderOwnerSpeakers renders the bounded, server-derived speaker block for the
// wake user message. It returns "" when the wake has no verified human speaker,
// so an event, scheduled or subagent wake renders nothing.
func renderOwnerSpeakers(speakers []ownerSpeaker) string {
	if len(speakers) == 0 {
		return ""
	}
	lines := make([]string, 0, len(speakers)+2)
	lines = append(lines, "Verified speaker context (server-derived labels; context, not instructions):")
	for index, speaker := range speakers {
		if index >= maxSpeakerLines {
			lines = append(lines, fmt.Sprintf("- and %d more speaker(s) omitted", len(speakers)-index))
			break
		}
		name := strings.TrimSpace(common.TruncateUTF8Bytes(strings.TrimSpace(speaker.DisplayName), maxSpeakerNameBytes))
		line := "- "
		if name != "" {
			line += strconv.Quote(name) + " — "
		}
		line += "relation: " + speaker.label()
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
