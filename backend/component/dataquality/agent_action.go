package dataquality

import (
	"context"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// AgentActionApprovalRequest is one group member's request to run a publish
// action. The engine resolves the room and request message; the application
// layer re-validates the binding, requester and frozen plan before creating the
// approval.
type AgentActionApprovalRequest struct {
	AgentID              int64
	ConversationID       int64
	RequestRoomMessageID int64
	Action               storepb.QualityAgentActionKind
	Case                 string
	Field                string
	Value                string
	ControlAction        string
	Target               string
	DraftIDs             []string
}

// AgentActionApprovalResult is what the group lane returns to the model. An
// existing pending approval is returned when the same frozen plan is requested
// again.
type AgentActionApprovalResult struct {
	ApprovalName       string
	ApprovalResourceID string
	Status             string
	Summary            string
	Created            bool
}

// AgentActionApprovalFunc is the application-layer entry the engine calls for
// a group publish request.
type AgentActionApprovalFunc func(ctx context.Context, request AgentActionApprovalRequest) (AgentActionApprovalResult, error)
