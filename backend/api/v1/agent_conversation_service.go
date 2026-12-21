package v1

import (
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	qualityAgentConversationPrefix = "conversations/"
	qualityAgentRoomMessagePrefix  = "roomMessages/"

	defaultQualityAgentConversationPageSize = 50
	maxQualityAgentConversationPageSize     = 100
	defaultQualityAgentRoomMessagePageSize  = 50
	maxQualityAgentRoomMessagePageSize      = 200
	// maxQualityAgentUnreadGroupRooms bounds the per-agent unread map built for the
	// conversation view; a page holds at most 100 conversations, and the store caps
	// the query at 200 rooms anyway.
	maxQualityAgentUnreadGroupRooms = 200
)

// QualityAgentImService implements QualityAgentImService: the read-only room view
// of a quality agent's external channel conversations. The proto permission
// metaxisdata.dataQuality.agents.get is a workspace baseline, so every handler
// enforces the owner-or-admin boundary itself. Group members have no product-side
// view in this release.
type QualityAgentImService struct {
	v1connect.UnimplementedQualityAgentImServiceHandler
	store   *store.Store
	iam     PermissionChecker
	metrics *metrics.Metrics
}

// NewQualityAgentImService creates the service.
func NewQualityAgentImService(stores *store.Store, iamChecker PermissionChecker) *QualityAgentImService {
	return &QualityAgentImService{store: stores, iam: iamChecker}
}

// SetMetrics wires the action approval and report share counters. Nil disables
// instrumentation.
func (s *QualityAgentImService) SetMetrics(m *metrics.Metrics) {
	s.metrics = m
}

// ListQualityAgentConversations lists one agent's rooms (its owner direct message
// and its bound groups), newest activity first.
func (s *QualityAgentImService) ListQualityAgentConversations(ctx context.Context, req *connect.Request[v1pb.ListQualityAgentConversationsRequest]) (*connect.Response[v1pb.ListQualityAgentConversationsResponse], error) {
	workspaceID, agent, err := s.agentForRequest(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	kind := storepb.QualityAgentConversationKind(req.Msg.GetKind())
	if !validQualityAgentConversationKind(kind) {
		return nil, connectErrorInvalid("unknown conversation kind")
	}
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), maxQualityAgentConversationPageSize, defaultQualityAgentConversationPageSize)
	if err != nil {
		return nil, err
	}
	conversations, err := s.store.ListQualityAgentConversations(ctx, &store.FindQualityAgentConversationMessage{
		AgentID:        &agent.ID,
		Kind:           kind,
		IncludeArchive: false,
		Limit:          offset.limit + 1,
		Offset:         offset.offset,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent conversations")
	}
	conversations, nextPageToken, err := paginate(conversations, offset)
	if err != nil {
		return nil, err
	}
	unread, err := s.unreadGroupRoomCounts(ctx, agent, conversations)
	if err != nil {
		return nil, err
	}
	response := &v1pb.ListQualityAgentConversationsResponse{NextPageToken: nextPageToken}
	for _, conversation := range conversations {
		view, err := s.conversationToV1(ctx, workspaceID, agent, conversation, unread)
		if err != nil {
			return nil, err
		}
		response.QualityAgentConversations = append(response.QualityAgentConversations, view)
	}
	return connect.NewResponse(response), nil
}

// GetQualityAgentConversation reads one conversation with its binding state and
// latest message.
func (s *QualityAgentImService) GetQualityAgentConversation(ctx context.Context, req *connect.Request[v1pb.GetQualityAgentConversationRequest]) (*connect.Response[v1pb.QualityAgentConversation], error) {
	workspaceID, agent, conversation, err := s.conversationForRequest(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	unread, err := s.unreadGroupRoomCounts(ctx, agent, []*store.QualityAgentConversationMessage{conversation})
	if err != nil {
		return nil, err
	}
	view, err := s.conversationToV1(ctx, workspaceID, agent, conversation, unread)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(view), nil
}

// ListQualityAgentRoomMessages lists one room's messages. after_version polls
// newer messages in ascending order, before_version walks older history in
// chronological order, and page_token (an offset) walks pages from the newest
// message; the three are mutually exclusive.
func (s *QualityAgentImService) ListQualityAgentRoomMessages(ctx context.Context, req *connect.Request[v1pb.ListQualityAgentRoomMessagesRequest]) (*connect.Response[v1pb.ListQualityAgentRoomMessagesResponse], error) {
	workspaceID, agent, conversation, err := s.conversationForRequest(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	find, offset, err := qualityAgentRoomMessageQuery(conversation.ID, req.Msg.GetPageSize(), req.Msg.GetPageToken(), req.Msg.GetAfterVersion(), req.Msg.GetBeforeVersion())
	if err != nil {
		return nil, err
	}
	messages, err := s.store.ListQualityAgentRoomMessages(ctx, find)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the room messages")
	}
	nextPageToken := ""
	if find.AfterVersion == 0 {
		if find.BeforeVersion == 0 {
			messages, nextPageToken, err = paginate(messages, offset)
			if err != nil {
				return nil, err
			}
		}
		// The store returned the newest page first; every response is chronological.
		slices.Reverse(messages)
	}
	response := &v1pb.ListQualityAgentRoomMessagesResponse{NextPageToken: nextPageToken}
	roots := make(map[int64]string)
	for _, message := range messages {
		converted, err := s.roomMessageToV1(ctx, workspaceID, agent.ResourceID, conversation.ResourceID, message, roots)
		if err != nil {
			return nil, err
		}
		response.QualityAgentRoomMessages = append(response.QualityAgentRoomMessages, converted)
	}
	return connect.NewResponse(response), nil
}

// agentForRequest resolves an agent parent name and enforces the owner-or-admin
// read boundary.
func (s *QualityAgentImService) agentForRequest(ctx context.Context, parent string) (string, *store.QualityAgentMessage, error) {
	workspace, resourceID, err := parseQualityAgentName(parent)
	if err != nil {
		return "", nil, connectErrorInvalid("%v", err)
	}
	workspaceID, err := resolveQualityAgentWorkspace(ctx, s.store, workspace)
	if err != nil {
		return "", nil, err
	}
	agent, err := s.store.GetQualityAgentByResourceID(ctx, resourceID)
	if err != nil {
		return "", nil, errors.Wrap(err, "failed to read the quality agent")
	}
	if agent == nil {
		return "", nil, connect.NewError(connect.CodeNotFound, errors.Errorf("quality agent %q not found", resourceID))
	}
	if err := s.requireAgentOwnerOrAdmin(ctx, agent); err != nil {
		return "", nil, err
	}
	return workspaceID, agent, nil
}

// conversationForRequest parses a conversation name, resolves its agent and checks
// that the room belongs to that agent and workspace. Authorization runs before the
// room lookup so a non-owner cannot probe conversation ids.
func (s *QualityAgentImService) conversationForRequest(ctx context.Context, name string) (string, *store.QualityAgentMessage, *store.QualityAgentConversationMessage, error) {
	workspace, agentResourceID, conversationResourceID, err := parseQualityAgentImConversationName(name)
	if err != nil {
		return "", nil, nil, connectErrorInvalid("%v", err)
	}
	workspaceID, agent, err := s.agentForRequest(ctx, qualityAgentResourceName(workspace, agentResourceID))
	if err != nil {
		return "", nil, nil, err
	}
	conversation, err := s.store.GetQualityAgentConversationByResourceID(ctx, conversationResourceID)
	if err != nil {
		return "", nil, nil, errors.Wrap(err, "failed to read the quality agent conversation")
	}
	if conversation == nil || conversation.AgentID != agent.ID || !isCurrentWorkspace(conversation.WorkspaceID, workspaceID) {
		return "", nil, nil, connect.NewError(connect.CodeNotFound, errors.Errorf("quality agent conversation %q not found", conversationResourceID))
	}
	return workspaceID, agent, conversation, nil
}

// requireAgentOwnerOrAdmin enforces the read boundary of the room view: the caller
// must be the agent's owner or a workspace administrator. An ownerless agent is
// readable by administrators only.
func (s *QualityAgentImService) requireAgentOwnerOrAdmin(ctx context.Context, agent *store.QualityAgentMessage) error {
	return requireQualityAgentOwnerOrAdmin(ctx, s.iam, agent,
		"only the agent's owner or an administrator may read its conversations")
}

// unreadGroupRoomCounts maps each group conversation with relevant unread work to
// its count. The guest switch matches the agent runtime: a guest message counts
// only when the workspace allows guests and the binding's allow_guests is set (the
// store checks the binding flag).
func (s *QualityAgentImService) unreadGroupRoomCounts(ctx context.Context, agent *store.QualityAgentMessage, conversations []*store.QualityAgentConversationMessage) (map[int64]int32, error) {
	hasGroup := false
	for _, conversation := range conversations {
		if conversation != nil && conversation.Kind == storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP {
			hasGroup = true
			break
		}
	}
	if !hasGroup {
		return nil, nil
	}
	settings, err := dataquality.LoadSettings(ctx, s.store)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to load the data quality settings"))
	}
	rooms, err := s.store.ListQualityAgentUnreadGroupRooms(ctx, agent.ID, settings.FeishuGuestReadOnly, maxQualityAgentUnreadGroupRooms)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the unread group rooms")
	}
	counts := make(map[int64]int32, len(rooms))
	for _, room := range rooms {
		if room != nil && room.Conversation != nil {
			counts[room.Conversation.ID] = room.UnreadCount
		}
	}
	return counts, nil
}

// conversationToV1 renders one room with its live binding, processed cursor and
// newest message.
func (s *QualityAgentImService) conversationToV1(ctx context.Context, workspaceID string, agent *store.QualityAgentMessage, conversation *store.QualityAgentConversationMessage, unread map[int64]int32) (*v1pb.QualityAgentConversation, error) {
	processedVersion, found, err := s.store.GetQualityAgentRoomCursor(ctx, agent.ID, conversation.ID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the room cursor")
	}
	if !found {
		processedVersion = conversation.Version
	}
	binding, err := s.store.GetQualityAgentLiveConversationBindingByConversation(ctx, conversation.ID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the conversation binding")
	}
	lastMessages, err := s.store.ListQualityAgentRoomMessages(ctx, &store.FindQualityAgentRoomMessage{
		ConversationID: conversation.ID,
		Limit:          1,
		NewestFirst:    true,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the last room message")
	}
	var lastMessage *v1pb.QualityAgentRoomMessage
	if len(lastMessages) > 0 {
		lastMessage, err = s.roomMessageToV1(ctx, workspaceID, agent.ResourceID, conversation.ResourceID, lastMessages[0], make(map[int64]string))
		if err != nil {
			return nil, err
		}
	}
	unreadCount := int32(0)
	if conversation.Kind == storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP {
		unreadCount = unread[conversation.ID]
	}
	return convertQualityAgentConversationToV1(workspaceID, agent.ResourceID, conversation,
		qualityAgentGroupBindingToV1(workspaceID, agent.ResourceID, binding),
		processedVersion, unreadCount, lastMessage), nil
}

// roomMessageToV1 converts one message, resolving its thread root's resource name
// once per conversation through roots.
func (s *QualityAgentImService) roomMessageToV1(ctx context.Context, workspaceID, agentResourceID, conversationResourceID string, message *store.QualityAgentRoomMessage, roots map[int64]string) (*v1pb.QualityAgentRoomMessage, error) {
	threadRoot := ""
	if message.ThreadRootMessageID != nil && *message.ThreadRootMessageID > 0 {
		rootID := *message.ThreadRootMessageID
		rootResourceID, known := roots[rootID]
		if !known {
			root, err := s.store.GetQualityAgentRoomMessageByID(ctx, rootID)
			if err != nil {
				return nil, errors.Wrap(err, "failed to resolve the room message thread root")
			}
			if root != nil {
				rootResourceID = root.ResourceID
			}
			roots[rootID] = rootResourceID
		}
		if rootResourceID != "" {
			threadRoot = qualityAgentRoomMessageName(workspaceID, agentResourceID, conversationResourceID, rootResourceID)
		}
	}
	return convertQualityAgentRoomMessageToV1(workspaceID, agentResourceID, conversationResourceID, message, threadRoot), nil
}

// qualityAgentRoomMessageQuery validates the mutually exclusive room-history cursors
// and builds the store query and page offset. The newest-page mode asks for one extra
// row so the caller can tell whether an older page exists; it reverses the page into
// chronological order because the store returns it newest first.
func qualityAgentRoomMessageQuery(conversationID int64, pageSize int32, pageToken string, afterVersion, beforeVersion int64) (*store.FindQualityAgentRoomMessage, *pageOffset, error) {
	if afterVersion < 0 || beforeVersion < 0 {
		return nil, nil, connectErrorInvalid("after_version and before_version must be non-negative")
	}
	pageToken = strings.TrimSpace(pageToken)
	modes := 0
	if afterVersion > 0 {
		modes++
	}
	if beforeVersion > 0 {
		modes++
	}
	if pageToken != "" {
		modes++
	}
	if modes > 1 {
		return nil, nil, connectErrorInvalid("after_version, before_version and page_token are mutually exclusive")
	}
	offset, err := parsePage(pageToken, pageSize, maxQualityAgentRoomMessagePageSize, defaultQualityAgentRoomMessagePageSize)
	if err != nil {
		return nil, nil, err
	}
	find := &store.FindQualityAgentRoomMessage{ConversationID: conversationID, Limit: offset.limit}
	switch {
	case afterVersion > 0:
		find.AfterVersion = afterVersion
	case beforeVersion > 0:
		find.BeforeVersion = beforeVersion
		find.NewestFirst = true
	default:
		find.Limit = offset.limit + 1
		find.Offset = offset.offset
		find.NewestFirst = true
	}
	return find, offset, nil
}

// convertQualityAgentConversationToV1 renders one room. The owner direct message
// has no external title and never carries unread work.
func convertQualityAgentConversationToV1(workspaceID, agentResourceID string, conversation *store.QualityAgentConversationMessage, binding *v1pb.QualityAgentGroupBinding, processedVersion int64, unreadCount int32, lastMessage *v1pb.QualityAgentRoomMessage) *v1pb.QualityAgentConversation {
	if conversation == nil {
		return nil
	}
	kind := qualityAgentConversationKindToV1(conversation.Kind)
	title := conversation.Title
	if kind == v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM {
		title = ""
		unreadCount = 0
	}
	return &v1pb.QualityAgentConversation{
		Name:             qualityAgentImConversationName(workspaceID, agentResourceID, conversation.ResourceID),
		Kind:             kind,
		Title:            title,
		Version:          conversation.Version,
		Agent:            qualityAgentResourceName(workspaceID, agentResourceID),
		Binding:          binding,
		ProcessedVersion: processedVersion,
		UnreadCount:      unreadCount,
		LastMessage:      lastMessage,
		CreateTime:       timestamppb.New(conversation.CreatedAt),
		UpdateTime:       timestamppb.New(conversation.UpdatedAt),
	}
}

// convertQualityAgentRoomMessageToV1 renders one room message. sender is users/{id}
// only when the message carries a product principal; guests and external senders
// carry the platform name in sender_name instead.
func convertQualityAgentRoomMessageToV1(workspaceID, agentResourceID, conversationResourceID string, message *store.QualityAgentRoomMessage, threadRoot string) *v1pb.QualityAgentRoomMessage {
	if message == nil {
		return nil
	}
	sender := ""
	if message.SenderPrincipalID != nil && *message.SenderPrincipalID > 0 {
		sender = common.FormatUserUID(int(*message.SenderPrincipalID))
	}
	return &v1pb.QualityAgentRoomMessage{
		Name:         qualityAgentRoomMessageName(workspaceID, agentResourceID, conversationResourceID, message.ResourceID),
		RoomVersion:  message.RoomVersion,
		SenderKind:   qualityAgentRoomSenderKindToV1(message.SenderKind),
		Sender:       sender,
		SenderName:   message.SenderName,
		Content:      message.Content,
		MentionedBot: message.MentionedBot,
		Source:       message.Source,
		ThreadRoot:   threadRoot,
		CreateTime:   timestamppb.New(message.CreatedAt),
	}
}

func validQualityAgentConversationKind(kind storepb.QualityAgentConversationKind) bool {
	switch kind {
	case storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_UNSPECIFIED,
		storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM,
		storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP:
		return true
	default:
		return false
	}
}

func qualityAgentConversationKindToV1(kind storepb.QualityAgentConversationKind) v1pb.QualityAgentConversationKind {
	switch kind {
	case storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM:
		return v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM
	case storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP:
		return v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP
	case storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_UNSPECIFIED:
		return v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_UNSPECIFIED
	default:
		return v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_UNSPECIFIED
	}
}

func qualityAgentRoomSenderKindToV1(kind storepb.QualityAgentRoomSenderKind) v1pb.QualityAgentRoomSenderKind {
	switch kind {
	case storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER:
		return v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER
	case storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT:
		return v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT
	case storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_SYSTEM:
		return v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_SYSTEM
	case storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST:
		return v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST
	case storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL:
		return v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL
	case storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_UNSPECIFIED:
		return v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_UNSPECIFIED
	default:
		return v1pb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_UNSPECIFIED
	}
}

func parseQualityAgentImConversationName(name string) (string, string, string, error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, qualityAgentPrefix, qualityAgentConversationPrefix)
	if err != nil {
		return "", "", "", errors.Wrap(err, "invalid quality agent conversation name")
	}
	return tokens[0], tokens[1], tokens[2], nil
}

func qualityAgentImConversationName(workspaceID, agentResourceID, conversationResourceID string) string {
	return qualityAgentResourceName(workspaceID, agentResourceID) + "/" + qualityAgentConversationPrefix + conversationResourceID
}

func qualityAgentRoomMessageName(workspaceID, agentResourceID, conversationResourceID, messageResourceID string) string {
	return qualityAgentImConversationName(workspaceID, agentResourceID, conversationResourceID) + "/" + qualityAgentRoomMessagePrefix + messageResourceID
}
