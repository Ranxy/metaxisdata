package v1

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// qualityAgentDraftPageLimit is the default page a draft list reads.
	qualityAgentDraftPageLimit = 50
	// maxQualityAgentDraftPageLimit bounds one page: the queue is reviewed in
	// blocks, not exported in one call.
	maxQualityAgentDraftPageLimit = 200
)

// ListQualityAgentDrafts lists one agent's check drafts, newest first. It is the
// review queue's rows filtered by proposing agent, not a second queue: a draft here
// is the same proposal a reviewer decides there.
//
// The read is owner-or-administrator and deliberately does not ask for the suggest
// permission the review queue requires. Approving a draft does not require it either
// (see AdoptQualityAgentPendingSuggestions), and an owner who could approve a list
// they could not read was the reason this read exists. Scoping by agent keeps it from
// becoming a second way to enumerate the workspace's review queue.
func (s *DataQualityService) ListQualityAgentDrafts(ctx context.Context, req *connect.Request[v1pb.ListQualityAgentDraftsRequest]) (*connect.Response[v1pb.ListQualityAgentDraftsResponse], error) {
	workspaceID, resourceID, err := s.qualityAgentResourceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	agent, err := s.qualityAgentConversationAccess(ctx, resourceID, false)
	if err != nil {
		return nil, err
	}
	status, err := qualityAgentDraftStatus(req.Msg.GetStatus())
	if err != nil {
		return nil, err
	}
	offset, err := parseLimitAndOffset(&pageSize{
		token:        req.Msg.GetPageToken(),
		limit:        int(req.Msg.GetPageSize()),
		maximum:      maxQualityAgentDraftPageLimit,
		defaultLimit: qualityAgentDraftPageLimit,
	})
	if err != nil {
		return nil, err
	}
	find := &store.FindQualitySuggestionMessage{
		AgentID: &agent.ID,
		Kinds:   []storepb.QualitySuggestionKind{storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT},
		Limit:   intPointer(offset.limit + 1),
		Offset:  &offset.offset,
	}
	if status != storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_UNSPECIFIED {
		find.Statuses = []storepb.QualitySuggestionStatus{status}
	}
	if targetGUID := strings.TrimSpace(req.Msg.GetTargetGuid()); targetGUID != "" {
		find.TargetGUID = &targetGUID
	}
	drafts, err := s.store.ListQualitySuggestions(ctx, find)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent drafts")
	}
	page, nextPageToken, err := paginate(drafts, offset)
	if err != nil {
		return nil, err
	}
	// The caller's per-target permissions are filled like the review queue's, so a
	// generic client can gate "create rule" on the draft it reads; this page itself
	// approves through the agent instead.
	viewer, err := s.qualitySuggestionViewerPermissions(ctx, page)
	if err != nil {
		return nil, errors.Wrap(err, "failed to check the draft permissions")
	}
	response := &v1pb.ListQualityAgentDraftsResponse{NextPageToken: nextPageToken}
	for _, draft := range page {
		converted := convertQualitySuggestion(workspaceID, draft)
		converted.ViewerPermissions = viewer[draft.ID]
		response.QualitySuggestions = append(response.QualitySuggestions, converted)
	}
	return connect.NewResponse(response), nil
}

// qualityAgentDraftStatus maps the requested status onto the stored queue. A single
// status field is unambiguous when omitted, so UNSPECIFIED lists every status; an
// unknown value is refused rather than silently listing more than was asked for.
func qualityAgentDraftStatus(status v1pb.QualitySuggestionStatus) (storepb.QualitySuggestionStatus, error) {
	switch status {
	case v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_UNSPECIFIED:
		return storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_UNSPECIFIED, nil
	case v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_SUPERSEDED,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_WITHDRAWN:
		return storepb.QualitySuggestionStatus(status), nil
	default:
		return storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_UNSPECIFIED,
			connectErrorInvalid("unknown quality suggestion status %d", status)
	}
}
