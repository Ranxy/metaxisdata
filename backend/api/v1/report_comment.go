package v1

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/notification"
	"github.com/Ranxy/metaxisdata/backend/component/report"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// Comment read/write page sizes. A thread's roots are paged; a page's replies
// always travel with it.
const (
	reportCommentDefaultPageSize = 50
	reportCommentMaximumPageSize = 100
)

// ListReportComments reads one report's threads. Every caller who may read the
// report may read its comments; per-comment actions are computed by the server,
// never guessed by the client from authorship.
func (s *ReportService) ListReportComments(ctx context.Context, req *connect.Request[v1pb.ListReportCommentsRequest]) (*connect.Response[v1pb.ListReportCommentsResponse], error) {
	workspaceID, message, err := s.reportForRead(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	page, err := parseReportCommentPage(req.Msg.GetPageToken(), req.Msg.GetPageSize())
	if err != nil {
		return nil, err
	}
	comments, err := s.store.ListReportComments(ctx, message.ID, req.Msg.GetIncludeResolved(), page.limit+1, page.before)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list the report comments"))
	}
	roots, replies, more := splitCommentPage(comments, page.limit)
	rootNames := make(map[int64]string, len(roots))
	for _, root := range roots {
		rootNames[root.ID] = common.FormatReportComment(workspaceID, message.ResourceID, root.ResourceID)
	}
	threads := make([]*store.ReportCommentMessage, 0, len(roots)+len(replies))
	threads = append(threads, roots...)
	threads = append(threads, replies...)
	authorIDs := make([]int, 0, len(threads))
	for _, comment := range threads {
		if comment.AuthorPrincipalID > 0 {
			authorIDs = append(authorIDs, int(comment.AuthorPrincipalID))
		}
	}
	authorNames, err := s.store.GetUserDisplayNames(ctx, authorIDs)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the comment author names"))
	}
	admin, err := s.callerIsReportAdmin(ctx)
	if err != nil {
		return nil, err
	}
	response := &v1pb.ListReportCommentsResponse{}
	for _, comment := range threads {
		response.Comments = append(response.Comments,
			s.convertReportComment(ctx, workspaceID, message, comment, rootNames[comment.ParentID], admin, authorNames))
	}
	if more {
		last := roots[len(roots)-1]
		response.NextPageToken = encodeReportCommentCursor(store.ReportCommentCursor{CreatedAt: last.CreatedAt, ID: last.ID})
	}
	return connect.NewResponse(response), nil
}

// splitCommentPage separates a page's roots from its replies. The store returns
// at most limit+1 roots so a next page can be detected; the extra root and its
// replies are dropped here. The next-page answer counts roots alone: a page's
// replies ride along with their roots, so counting the whole slice would report
// another page whenever one page's threads happen to carry enough replies.
func splitCommentPage(comments []*store.ReportCommentMessage, limit int) (roots, replies []*store.ReportCommentMessage, more bool) {
	allowed := make(map[int64]bool, limit)
	for _, comment := range comments {
		if comment.ParentID != 0 {
			continue
		}
		if len(allowed) >= limit {
			more = true
			continue
		}
		allowed[comment.ID] = true
		roots = append(roots, comment)
	}
	for _, comment := range comments {
		if comment.ParentID != 0 && allowed[comment.ParentID] {
			replies = append(replies, comment)
		}
	}
	return roots, replies, more
}

// reportCommentPage is one requested page of a report's threads: its size and,
// for a follow-up page, the keyset position the previous page ended at.
type reportCommentPage struct {
	limit  int
	before *store.ReportCommentCursor
}

// parseReportCommentPage clamps the page size and decodes the opaque cursor. The
// cursor names the last root of the previous page; a thread deleted between two
// pages therefore cannot shift the window and skip the thread after it.
func parseReportCommentPage(token string, requested int32) (reportCommentPage, error) {
	page := reportCommentPage{limit: min(int(requested), reportCommentMaximumPageSize)}
	if page.limit <= 0 {
		page.limit = reportCommentDefaultPageSize
	}
	if token == "" {
		return page, nil
	}
	cursor, err := decodeReportCommentCursor(token)
	if err != nil {
		return reportCommentPage{}, connect.NewError(connect.CodeInvalidArgument, errors.Wrap(err, "invalid page token"))
	}
	page.before = &cursor
	return page, nil
}

// encodeReportCommentCursor packs a page position into the opaque token the
// client echoes back. The token is not signed: it names no secret, and a forged
// one can only move the caller's own window.
func encodeReportCommentCursor(cursor store.ReportCommentCursor) string {
	text := cursor.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(cursor.ID, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(text))
}

func decodeReportCommentCursor(token string) (store.ReportCommentCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return store.ReportCommentCursor{}, errors.Wrap(err, "failed to decode page token")
	}
	createdText, idText, ok := strings.Cut(string(raw), "|")
	if !ok {
		return store.ReportCommentCursor{}, errors.New("page token is not a comment cursor")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, createdText)
	if err != nil {
		return store.ReportCommentCursor{}, errors.Wrap(err, "failed to read the page token's position")
	}
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || id <= 0 {
		return store.ReportCommentCursor{}, errors.New("page token names no comment")
	}
	return store.ReportCommentCursor{CreatedAt: createdAt.UTC(), ID: id}, nil
}

// CreateReportComment writes one thread root or one reply. A root must carry an
// anchor the report's format understands; a reply inherits the thread's anchor.
func (s *ReportService) CreateReportComment(ctx context.Context, req *connect.Request[v1pb.CreateReportCommentRequest]) (*connect.Response[v1pb.ReportComment], error) {
	workspaceID, message, err := s.reportForRead(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	if !message.CommentsEnabled {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("comments are turned off for this report"))
	}
	authorID := int32(currentUserID(ctx))
	if authorID <= 0 {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("a comment needs a signed-in author"))
	}
	body, err := report.ValidateCommentBody(req.Msg.GetMessageBody())
	if err != nil {
		return nil, connectErrorInvalid("%s", err)
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to generate the comment id"))
	}
	input := &store.ReportCommentMessage{
		ResourceID:        resourceID,
		ReportID:          message.ID,
		AuthorPrincipalID: authorID,
		Body:              body,
		ContentSHA256:     message.SHA256,
	}
	parentName := ""
	if replyTo := strings.TrimSpace(req.Msg.GetReplyTo()); replyTo != "" {
		root, err := s.commentForReport(ctx, message, replyTo)
		if err != nil {
			return nil, err
		}
		if root.ParentID != 0 {
			return nil, connectErrorInvalid("a reply must answer a thread, not another reply")
		}
		input.ParentID = root.ID
		input.MaxThreadReplies = report.MaxThreadReplies
		parentName = common.FormatReportComment(workspaceID, message.ResourceID, root.ResourceID)
	} else {
		format, ok := report.FormatForContentType(message.ContentType)
		if !ok || len(format.AnchorKinds) == 0 {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the report format cannot be annotated"))
		}
		anchor := req.Msg.GetAnchor()
		if err := report.ValidateCommentAnchor(format, anchorFromV1(anchor)); err != nil {
			return nil, connectErrorInvalid("%s", err)
		}
		input.AnchorKind = strings.TrimSpace(anchor.GetKind())
		input.QuotedText = report.NormalizedAnchorQuote(anchor.GetQuote())
		selector, err := protojson.Marshal(storeAnchorFromV1(anchor))
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to encode the comment anchor"))
		}
		input.AnchorSelector = selector
	}
	created, err := s.store.CreateReportComment(ctx, input)
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			return nil, commentNotFound(resourceID)
		}
		if errors.Is(err, store.ErrReportCommentReplyLimit) {
			// The thread is full: an actionable precondition, not an internal
			// failure. The rail shows the server wording.
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to create the comment"))
	}
	admin, err := s.callerIsReportAdmin(ctx)
	if err != nil {
		return nil, err
	}
	view := s.convertReportComment(ctx, workspaceID, message, created, parentName, admin, nil)
	s.notifyComment(ctx, workspaceID, message, created)
	return connect.NewResponse(view), nil
}

// UpdateReportComment edits one's own comment inside the edit window.
func (s *ReportService) UpdateReportComment(ctx context.Context, req *connect.Request[v1pb.UpdateReportCommentRequest]) (*connect.Response[v1pb.ReportComment], error) {
	workspaceID, message, comment, err := s.commentForWrite(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	if int32(currentUserID(ctx)) != comment.AuthorPrincipalID {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only the author may edit a comment"))
	}
	if time.Since(comment.CreatedAt) > report.CommentEditWindow {
		return nil, connect.NewError(connect.CodeFailedPrecondition, report.ErrCommentEditWindow)
	}
	body, err := report.ValidateCommentBody(req.Msg.GetMessageBody())
	if err != nil {
		return nil, connectErrorInvalid("%s", err)
	}
	updated, err := s.store.UpdateReportCommentBody(ctx, comment.ID, body, time.Now().UTC())
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			return nil, commentNotFound(comment.ResourceID)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to update the comment"))
	}
	admin, err := s.callerIsReportAdmin(ctx)
	if err != nil {
		return nil, err
	}
	view := s.convertReportComment(ctx, workspaceID, message, updated, s.commentParentName(ctx, workspaceID, message, updated), admin, nil)
	return connect.NewResponse(view), nil
}

// DeleteReportComment soft-deletes a comment. Its author may always delete it;
// the report's owner and administrators may delete any comment.
func (s *ReportService) DeleteReportComment(ctx context.Context, req *connect.Request[v1pb.DeleteReportCommentRequest]) (*connect.Response[emptypb.Empty], error) {
	_, message, comment, err := s.commentForWrite(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	admin, err := s.callerIsReportAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if int32(currentUserID(ctx)) != comment.AuthorPrincipalID && !s.callerOwnsReport(ctx, message, admin) {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("deleting another person's comment requires the report owner or an administrator"))
	}
	if err := s.store.DeleteReportComment(ctx, comment.ID, time.Now().UTC()); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to delete the comment"))
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

// ResolveReportComment closes or reopens one thread. The thread's author, the
// report's owner and administrators may decide; a reply's author may not.
func (s *ReportService) ResolveReportComment(ctx context.Context, req *connect.Request[v1pb.ResolveReportCommentRequest]) (*connect.Response[v1pb.ReportComment], error) {
	workspaceID, message, comment, err := s.commentForWrite(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	if comment.ParentID != 0 {
		return nil, connectErrorInvalid("only a thread can be resolved")
	}
	admin, err := s.callerIsReportAdmin(ctx)
	if err != nil {
		return nil, err
	}
	actorID := int32(currentUserID(ctx))
	allowed := actorID == comment.AuthorPrincipalID || s.callerOwnsReport(ctx, message, admin)
	if !allowed {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("resolving a thread requires its author, the report owner or an administrator"))
	}
	resolved, err := s.store.ResolveReportComment(ctx, comment.ID, req.Msg.GetResolved(), actorID, time.Now().UTC())
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			return nil, commentNotFound(comment.ResourceID)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the comment thread"))
	}
	view := s.convertReportComment(ctx, workspaceID, message, resolved, "", admin, nil)
	s.notifyReport(ctx, comment.AuthorPrincipalID,
		fmt.Sprintf("report-comment-resolve:%s:%d:%t",
			common.FormatReportComment(workspaceID, message.ResourceID, comment.ResourceID), actorID, req.Msg.GetResolved()),
		storepb.ReportNotificationKind_REPORT_NOTIFICATION_KIND_RESOLVED,
		workspaceID, message, view.GetName(), comment.QuotedText, req.Msg.GetResolved())
	return connect.NewResponse(view), nil
}

// reportForRead resolves a report name and applies the object read rule. It is
// the entry point of the comment surface: an unreadable report is NotFound.
func (s *ReportService) reportForRead(ctx context.Context, name string) (string, *store.ReportMessage, error) {
	workspaceID, message, err := s.reportResourceID(ctx, name)
	if err != nil {
		return "", nil, err
	}
	allowed, err := s.canViewReport(ctx, message)
	if err != nil {
		return "", nil, err
	}
	if !allowed {
		return "", nil, reportNotFound(message.ResourceID)
	}
	return workspaceID, message, nil
}

// commentForWrite resolves a comment name and its report, applying the report's
// own read rule so every comment write is gated by it.
func (s *ReportService) commentForWrite(ctx context.Context, name string) (string, *store.ReportMessage, *store.ReportCommentMessage, error) {
	workspaceID, reportResourceID, commentResourceID, err := common.ParseReportCommentName(name)
	if err != nil {
		return "", nil, nil, connectErrorInvalid("invalid comment name")
	}
	message, err := s.reports.Get(ctx, reportResourceID)
	if err != nil {
		return "", nil, nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the report"))
	}
	if message == nil || message.WorkspaceID != workspaceID || message.ReadyAt == nil || message.DeletedAt != nil {
		return "", nil, nil, reportNotFound(reportResourceID)
	}
	allowed, err := s.canViewReport(ctx, message)
	if err != nil {
		return "", nil, nil, err
	}
	if !allowed {
		return "", nil, nil, reportNotFound(reportResourceID)
	}
	comment, err := s.store.GetReportCommentByResourceID(ctx, commentResourceID)
	if err != nil {
		return "", nil, nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the comment"))
	}
	if comment == nil || comment.ReportID != message.ID || comment.DeletedAt != nil {
		return "", nil, nil, commentNotFound(commentResourceID)
	}
	return workspaceID, message, comment, nil
}

// commentForReport resolves a comment name against one known report; it is the
// reply target's lookup.
func (s *ReportService) commentForReport(ctx context.Context, message *store.ReportMessage, name string) (*store.ReportCommentMessage, error) {
	workspaceID, reportResourceID, commentResourceID, err := common.ParseReportCommentName(name)
	if err != nil || reportResourceID != message.ResourceID || workspaceID != message.WorkspaceID {
		return nil, commentNotFound("")
	}
	comment, err := s.store.GetReportCommentByResourceID(ctx, commentResourceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the comment"))
	}
	if comment == nil || comment.ReportID != message.ID || comment.DeletedAt != nil {
		return nil, commentNotFound(commentResourceID)
	}
	return comment, nil
}

// commentParentName renders a reply's thread name; a root has no parent.
func (s *ReportService) commentParentName(ctx context.Context, workspaceID string, message *store.ReportMessage, comment *store.ReportCommentMessage) string {
	if comment == nil || comment.ParentID <= 0 {
		return ""
	}
	parent, err := s.store.GetReportCommentByID(ctx, comment.ParentID)
	if err != nil || parent == nil {
		return ""
	}
	return common.FormatReportComment(workspaceID, message.ResourceID, parent.ResourceID)
}

// callerOwnsReport answers whether the caller is the report's owner or an
// administrator.
func (*ReportService) callerOwnsReport(ctx context.Context, message *store.ReportMessage, admin bool) bool {
	return admin || (message.OwnerPrincipalID > 0 && int32(currentUserID(ctx)) == message.OwnerPrincipalID)
}

// convertReportComment projects one stored comment. The parent name is the
// thread the caller already resolved; a root passes an empty string. A nil
// authorNames means the single-item path, which reads the one author row; a page
// passes its batched map.
func (s *ReportService) convertReportComment(ctx context.Context, workspaceID string, message *store.ReportMessage, comment *store.ReportCommentMessage, parentName string, admin bool, authorNames map[int]string) *v1pb.ReportComment {
	view := &v1pb.ReportComment{
		Name:        common.FormatReportComment(workspaceID, message.ResourceID, comment.ResourceID),
		Report:      common.FormatReport(workspaceID, message.ResourceID),
		Parent:      parentName,
		Author:      common.FormatUserUID(int(comment.AuthorPrincipalID)),
		MessageBody: comment.Body,
		QuotedText:  comment.QuotedText,
		Resolved:    comment.ResolvedAt != nil,
		CreateTime:  timestamppb.New(comment.CreatedAt),
		UpdateTime:  timestamppb.New(comment.UpdatedAt),
		Edited:      comment.UpdatedAt.Sub(comment.CreatedAt) > time.Millisecond,
	}
	if authorNames != nil {
		view.AuthorDisplayName = displayNameFor(authorNames, comment.AuthorPrincipalID)
	} else if author, err := s.store.GetUserByID(ctx, int(comment.AuthorPrincipalID)); err == nil && author != nil {
		view.AuthorDisplayName = author.Name
	}
	if comment.ParentID == 0 {
		view.Anchor = commentAnchorToV1(comment)
	}
	view.ViewerPermissions = s.commentViewerPermissions(ctx, message, comment, admin)
	return view
}

// commentViewerPermissions is the per-comment action answer: the client renders
// the edit, delete and resolve affordances from it instead of guessing.
func (*ReportService) commentViewerPermissions(ctx context.Context, message *store.ReportMessage, comment *store.ReportCommentMessage, admin bool) []string {
	return commentPermissions(int32(currentUserID(ctx)), message, comment, admin, time.Now())
}

// commentPermissions is the pure mapping behind the per-comment action answer:
// the short names comment, edit, delete and resolve, computed from the object
// decision and the edit window.
func commentPermissions(callerID int32, message *store.ReportMessage, comment *store.ReportCommentMessage, admin bool, now time.Time) []string {
	owns := admin || (message.OwnerPrincipalID > 0 && callerID == message.OwnerPrincipalID)
	author := callerID == comment.AuthorPrincipalID
	permissions := make([]string, 0, 4)
	if message.CommentsEnabled {
		permissions = append(permissions, "comment")
	}
	if author && now.Sub(comment.CreatedAt) <= report.CommentEditWindow {
		permissions = append(permissions, "edit")
	}
	if author || owns {
		permissions = append(permissions, "delete")
	}
	if comment.ParentID == 0 && (author || owns) {
		permissions = append(permissions, "resolve")
	}
	return permissions
}

// commentAnchorToV1 decodes the stored selector. A row whose selector cannot be
// decoded still renders its kind and quote: the anchor is a convenience for
// re-locating, not the identity of the comment.
func commentAnchorToV1(comment *store.ReportCommentMessage) *v1pb.ReportAnchor {
	if comment.AnchorKind == "" {
		return nil
	}
	view := &v1pb.ReportAnchor{Kind: comment.AnchorKind, Quote: comment.QuotedText}
	selector := &storepb.ReportAnchor{}
	if len(comment.AnchorSelector) > 0 {
		if err := common.ProtojsonUnmarshaler.Unmarshal(comment.AnchorSelector, selector); err == nil {
			view.SectionId = selector.GetSectionId()
			view.SectionLabel = selector.GetSectionLabel()
			view.BlockIndex = selector.GetBlockIndex()
			view.CharOffset = selector.GetCharOffset()
			view.X = selector.GetX()
			view.Y = selector.GetY()
			view.Path = selector.GetPath()
		}
	}
	return view
}

func anchorFromV1(anchor *v1pb.ReportAnchor) *report.Anchor {
	if anchor == nil {
		return nil
	}
	return &report.Anchor{
		Kind:         anchor.GetKind(),
		Quote:        anchor.GetQuote(),
		SectionID:    anchor.GetSectionId(),
		SectionLabel: anchor.GetSectionLabel(),
		BlockIndex:   anchor.GetBlockIndex(),
		CharOffset:   anchor.GetCharOffset(),
		X:            anchor.GetX(),
		Y:            anchor.GetY(),
		Path:         anchor.GetPath(),
	}
}

func storeAnchorFromV1(anchor *v1pb.ReportAnchor) *storepb.ReportAnchor {
	if anchor == nil {
		return &storepb.ReportAnchor{}
	}
	return &storepb.ReportAnchor{
		X:            anchor.GetX(),
		Y:            anchor.GetY(),
		Path:         anchor.GetPath(),
		SectionId:    anchor.GetSectionId(),
		SectionLabel: anchor.GetSectionLabel(),
		BlockIndex:   anchor.GetBlockIndex(),
		CharOffset:   anchor.GetCharOffset(),
	}
}

// notifyComment rings the thread's participants: the report's owner for a new
// thread, the thread's author for a reply. It never rings the actor's own inbox.
func (s *ReportService) notifyComment(ctx context.Context, workspaceID string, message *store.ReportMessage, comment *store.ReportCommentMessage) {
	commentName := common.FormatReportComment(workspaceID, message.ResourceID, comment.ResourceID)
	if comment.ParentID == 0 {
		s.notifyReport(ctx, message.OwnerPrincipalID,
			fmt.Sprintf("report-comment:%s:%d", commentName, message.OwnerPrincipalID),
			storepb.ReportNotificationKind_REPORT_NOTIFICATION_KIND_COMMENTED,
			workspaceID, message, commentName, comment.QuotedText, false)
		return
	}
	parent, err := s.store.GetReportCommentByID(ctx, comment.ParentID)
	if err != nil || parent == nil {
		return
	}
	s.notifyReport(ctx, parent.AuthorPrincipalID,
		fmt.Sprintf("report-comment:%s:%d", commentName, parent.AuthorPrincipalID),
		storepb.ReportNotificationKind_REPORT_NOTIFICATION_KIND_REPLIED,
		workspaceID, message, commentName, parent.QuotedText, false)
}

// notifyReport writes one report notification. It is a doorbell, so a failure is
// logged and never rolled back into the write that produced it.
func (s *ReportService) notifyReport(ctx context.Context, recipientID int32, dedupeKey string, kind storepb.ReportNotificationKind, workspaceID string, message *store.ReportMessage, commentName, quote string, resolved bool) {
	if s.notifier == nil || recipientID <= 0 || recipientID == int32(currentUserID(ctx)) {
		return
	}
	actorName := ""
	if user, ok := GetUserFromContext(ctx); ok && user != nil {
		actorName = user.Name
	}
	detail := &storepb.ReportDetail{
		Report:           common.FormatReport(workspaceID, message.ResourceID),
		ReportTitle:      message.Title,
		ActorDisplayName: actorName,
		Comment:          commentName,
		QuotedText:       quote,
		Resolved:         resolved,
	}
	if err := s.notifier.SendReport(ctx, recipientID, dedupeKey, notification.ReportMessage(kind, detail)); err != nil {
		slog.Warn("failed to deliver a report notification",
			slog.String("report", message.ResourceID), log.WithError(err))
	}
}

func commentNotFound(resourceID string) error {
	return connect.NewError(connect.CodeNotFound, errors.Errorf("comment %q not found", resourceID))
}
