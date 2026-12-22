//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	apiv1 "github.com/Ranxy/metaxisdata/backend/api/v1"
	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/iam"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
	"github.com/Ranxy/metaxisdata/backend/store"
)

type approvalFixture struct {
	*httpAgentFixture
	channel        *store.QualityAgentChannelMessage
	binding        *store.QualityAgentGroupBindingMessage
	conversation   *store.QualityAgentConversationMessage
	ownerID        int32
	ownerOpenID    string
	ownerUnionID   string
	p2pChatID      string
	member         *store.UserMessage
	memberOpenID   string
	memberUnionID  string
	memberToken    string
	ruleID         int64
	ruleResourceID string
	ruleNumber     int64
	caseRow        *store.QualityAgentCaseMessage
	service        *apiv1.DataQualityService
	im             v1connect.QualityAgentImServiceClient
}

func newApprovalFixture(t *testing.T) *approvalFixture {
	t.Helper()
	f := newHTTPAgentFixture(t)
	ctx := context.Background()
	require.NotNil(t, f.agent.OwnerPrincipalID)
	ownerID := *f.agent.OwnerPrincipalID
	sequence := fixtureSequence.Add(1)
	channel, err := testEnv.Store.CreateQualityAgentChannel(ctx, &store.CreateQualityAgentChannelInput{
		WorkspaceID: f.workspaceID,
		Provider:    storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		DisplayName: fmt.Sprintf("Approval Feishu %d", sequence),
		AppID:       fmt.Sprintf("cli_it_approval_%d", sequence),
		AppSecret:   "it-approval-secret",
		Status:      storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = testEnv.Store.DeleteQualityAgentChannel(context.Background(), channel.ResourceID)
	})
	require.NoError(t, testEnv.Store.SetQualityAgentChannelBotIdentity(ctx, channel.ResourceID, "ou_it_approval_bot", "Approval Bot"))
	require.NoError(t, testEnv.Store.BindQualityAgentChannel(ctx, channel.ID, f.agent.ID, &ownerID))
	channel = ensureChannelIssuer(t, channel)
	require.Equal(t, f.agent.ID, channel.AgentID)

	ownerOpenID := fmt.Sprintf("ou_it_approval_owner_%d", sequence)
	ownerUnionID := fmt.Sprintf("on_it_approval_owner_%d", sequence)
	linkChannelAccount(t, channel, ownerID, ownerOpenID, ownerUnionID)

	chatID := fmt.Sprintf("oc_it_approval_%d", sequence)
	binding, _, err := testEnv.Store.CreateQualityAgentGroupBinding(ctx, &store.CreateQualityAgentGroupBindingInput{
		WorkspaceID:       f.workspaceID,
		AgentID:           f.agent.ID,
		ChannelID:         channel.ID,
		ExternalChatID:    chatID,
		ExternalChatMode:  "group",
		ExternalTenantKey: "tenant_it",
		Title:             "Approval Group",
		AddedByExternalID: ownerOpenID,
		AutoApprove:       true,
		ApprovedBy:        &ownerID,
	})
	require.NoError(t, err)
	policy := storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_COLLABORATE
	wakePolicy := storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY
	binding, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, f.agent.ID, binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{
		Policy:     &policy,
		WakePolicy: &wakePolicy,
	})
	require.NoError(t, err)
	conversation, err := testEnv.Store.GetQualityAgentConversationByID(ctx, binding.ConversationID)
	require.NoError(t, err)

	// The owner's direct-message binding lets the approval card be queued and
	// refreshed, while its absence would only skip the card.
	p2pChatID := fmt.Sprintf("oc_it_approval_p2p_%d", sequence)
	ownerConversation, err := testEnv.Store.EnsureOwnerConversation(ctx, f.workspaceID, f.agent.ID)
	require.NoError(t, err)
	_, err = testEnv.Store.EnsureQualityAgentP2PBinding(ctx, &store.EnsureQualityAgentP2PBindingInput{
		ConversationID: ownerConversation.ID,
		ChannelID:      channel.ID,
		ExternalChatID: p2pChatID,
		TenantKey:      "tenant_it",
	})
	require.NoError(t, err)

	memberEmail := fmt.Sprintf("itqa-approval-member-%d@example.com", sequence)
	const memberPassword = "Integration-Password-1!"
	createdMember, err := f.users.CreateUser(ctx, withToken(f.adminToken, &v1pb.CreateUserRequest{
		User: &v1pb.User{Email: memberEmail, Title: "Approval Member", Password: memberPassword, UserType: v1pb.UserType_END_USER},
	}))
	require.NoError(t, err)
	memberID, err := strconv.Atoi(resourceIDFromName(createdMember.Msg.GetName()))
	require.NoError(t, err)
	member, err := testEnv.Store.GetUserByID(ctx, memberID)
	require.NoError(t, err)
	require.NotNil(t, member)
	memberToken, err := testEnv.LoginAs(ctx, memberEmail, memberPassword)
	require.NoError(t, err)
	memberOpenID := fmt.Sprintf("ou_it_approval_member_%d", sequence)
	memberUnionID := fmt.Sprintf("on_it_approval_member_%d", sequence)
	linkChannelAccount(t, channel, int32(member.ID), memberOpenID, memberUnionID)

	var (
		ruleID         int64
		ruleResourceID string
		ruleNumber     int64
	)
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT id, resource_id, number FROM quality_rule WHERE target_guid = $1 ORDER BY id DESC LIMIT 1`, f.targetGUID).Scan(&ruleID, &ruleResourceID, &ruleNumber))
	caseRow, created, err := testEnv.Store.CreateQualityAgentCase(ctx, &store.CreateQualityAgentCaseInput{
		WorkspaceID: f.workspaceID,
		AgentID:     f.agent.ID,
		TargetGUID:  f.targetGUID,
		TargetType:  storepb.MetaType_TABLE,
		RuleID:      &ruleID,
		State:       store.QualityAgentCaseStateDiagnosed,
		Attempts:    1,
		Summary:     "approval integration case",
	})
	require.NoError(t, err)
	require.True(t, created)

	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	service.SetAuthorizer(iam.NewScopedAuthorizer(iam.NewManager(testEnv.Store), testEnv.Store))
	imClient := v1connect.NewQualityAgentImServiceClient(&http.Client{Timeout: 30 * time.Second}, testEnv.BaseURL)
	return &approvalFixture{
		httpAgentFixture: f,
		channel:          channel,
		binding:          binding,
		conversation:     conversation,
		ownerID:          ownerID,
		ownerOpenID:      ownerOpenID,
		ownerUnionID:     ownerUnionID,
		p2pChatID:        p2pChatID,
		member:           member,
		memberOpenID:     memberOpenID,
		memberUnionID:    memberUnionID,
		memberToken:      memberToken,
		ruleID:           ruleID,
		ruleResourceID:   ruleResourceID,
		ruleNumber:       ruleNumber,
		caseRow:          caseRow,
		service:          service,
		im:               imClient,
	}
}

func (f *approvalFixture) requestMessage(t *testing.T, content string) *store.QualityAgentRoomMessage {
	t.Helper()
	ctx := context.Background()
	memberID := int32(f.member.ID)
	sequence := fixtureSequence.Add(1)
	message, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, roomMessageInput(
		f.conversation.ID, f.workspaceID, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
		&memberID, fmt.Sprintf("om_it_approval_req_%d", sequence), content, false, nil))
	require.NoError(t, err)
	return message
}

func (f *approvalFixture) requestRunApproval(t *testing.T, caseResourceID string) *store.QualityAgentActionApprovalMessage {
	t.Helper()
	ctx := context.Background()
	message := f.requestMessage(t, "Please run the check now.")
	result, err := f.service.RequestQualityAgentActionApproval(ctx, dataquality.AgentActionApprovalRequest{
		AgentID:              f.agent.ID,
		ConversationID:       f.conversation.ID,
		RequestRoomMessageID: message.ID,
		Action:               storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_RUN_CHECK,
		Case:                 caseResourceID,
	})
	require.NoError(t, err)
	require.True(t, result.Created)
	approval, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, result.ApprovalResourceID)
	require.NoError(t, err)
	require.NotNil(t, approval)
	return approval
}

// claimAndExecute runs the same claim-then-execute pair the approval runner
// performs in production.
func (f *approvalFixture) claimAndExecute(ctx context.Context, approvalID int64) error {
	claimed, err := testEnv.Store.ClaimQualityAgentActionApprovals(ctx, time.Now().UTC(), 20, 10*time.Minute)
	if err != nil {
		return err
	}
	for _, approval := range claimed {
		if approval.ID == approvalID {
			return f.service.ExecuteQualityAgentActionApproval(ctx, approval)
		}
	}
	return fmt.Errorf("approval %d was not claimed", approvalID)
}

func TestQualityAgentActionApprovalApprovesAndExecutesOnce(t *testing.T) {
	ctx := context.Background()
	f := newApprovalFixture(t)
	approval := f.requestRunApproval(t, f.caseRow.ResourceID)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING, approval.Status)
	require.NotNil(t, approval.Plan)
	require.Equal(t, fmt.Sprintf("workspaces/%s/qualityRules/%s", f.workspaceID, f.ruleResourceID), approval.Plan.GetCheck())
	require.Equal(t, fmt.Sprintf("workspaces/%s/qualityAgentCases/%s", f.workspaceID, f.caseRow.ResourceID), approval.Plan.GetCase())
	require.Equal(t, f.ruleNumber, approval.Plan.GetCheckNumber())

	// The planner froze the check revision and the group notice/card/owner notice.
	roomMessages, err := testEnv.Store.ListQualityAgentRoomMessages(ctx, &store.FindQualityAgentRoomMessage{
		ConversationID: f.conversation.ID, Limit: 20,
	})
	require.NoError(t, err)
	noticeFound := false
	for _, message := range roomMessages {
		if message.SenderKind == storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT && strings.Contains(message.Content, "Action approval requested") {
			noticeFound = true
		}
	}
	require.True(t, noticeFound, "the group receives the waiting-for-owner notice")
	cardRows, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "approval-card:"+approval.ResourceID)
	require.NoError(t, err)
	require.Len(t, cardRows, 1)
	require.Equal(t, storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD, cardRows[0].Kind)
	require.Equal(t, f.p2pChatID, cardRows[0].ExternalChatID)

	// The owner list shows the pending approval and can decide; the admin cannot
	// decide while the owner is active.
	listed, err := f.im.ListQualityAgentActionApprovals(ctx, withToken(f.ownerToken, &v1pb.ListQualityAgentActionApprovalsRequest{
		Parent: f.agentName, Statuses: []v1pb.QualityAgentActionApprovalStatus{v1pb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING},
	}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetQualityAgentActionApprovals(), 1)
	require.True(t, listed.Msg.GetQualityAgentActionApprovals()[0].GetCanDecide())
	require.Equal(t, v1pb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_RUN_CHECK, listed.Msg.GetQualityAgentActionApprovals()[0].GetAction())

	approvalName := listed.Msg.GetQualityAgentActionApprovals()[0].GetName()
	_, err = f.im.ApproveQualityAgentActionApproval(ctx, withToken(f.adminToken, &v1pb.ApproveQualityAgentActionApprovalRequest{Name: approvalName}))
	require.Error(t, err, "an administrator must not approve while the owner is active")
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	approved, err := f.im.ApproveQualityAgentActionApproval(ctx, withToken(f.ownerToken, &v1pb.ApproveQualityAgentActionApprovalRequest{
		Name: approvalName, ExpectedRevision: approval.Revision,
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED, approved.Msg.GetStatus())
	require.Equal(t, "users/"+fmt.Sprint(f.ownerID), approved.Msg.GetDecidedBy())

	// The card's queued content is refreshed before it is sent, so the owner sees
	// the decision on the same card.
	cardRows, err = testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "approval-card:"+approval.ResourceID)
	require.NoError(t, err)
	require.Len(t, cardRows, 1)
	require.Contains(t, cardRows[0].Content, "Action approved")
	require.NotContains(t, cardRows[0].Content, `"decision":"approve"`)

	stored, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.NotNil(t, stored)
	require.NoError(t, f.claimAndExecute(ctx, stored.ID))

	executed, err := f.im.GetQualityAgentActionApproval(ctx, withToken(f.ownerToken, &v1pb.GetQualityAgentActionApprovalRequest{Name: approvalName}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED, executed.Msg.GetStatus(),
		"error=%q reason=%q result=%+v", executed.Msg.GetError(), executed.Msg.GetStatusReason(), executed.Msg.GetExecutionResult())
	require.NotNil(t, executed.Msg.GetExecutionResult())
	require.Greater(t, executed.Msg.GetExecutionResult().GetExecutionNumber(), int64(0))

	// The result is in the group room and its outbox copy, and the case advanced.
	roomMessages, err = testEnv.Store.ListQualityAgentRoomMessages(ctx, &store.FindQualityAgentRoomMessage{
		ConversationID: f.conversation.ID, Limit: 50,
	})
	require.NoError(t, err)
	resultFound := false
	for _, message := range roomMessages {
		if strings.Contains(message.Content, "Action approved and executed") {
			resultFound = true
		}
	}
	require.True(t, resultFound)
	resultOutbox, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "action-approval-result:"+approval.ResourceID)
	require.NoError(t, err)
	require.Len(t, resultOutbox, 1)
	cases, err := testEnv.Store.GetQualityAgentCaseByResourceID(ctx, f.caseRow.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentCaseStateActed, cases.State)

	// A second execution call cannot run the frozen plan again.
	stored, err = testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.Error(t, f.service.ExecuteQualityAgentActionApproval(ctx, stored))
}

// A queued card update that a newer approval revision overtook must not be
// delivered after the newer one, or the owner's Feishu card would regress.
func TestQualityAgentActionApprovalStaleCardUpdateIsSkipped(t *testing.T) {
	ctx := context.Background()
	f := newApprovalFixture(t)
	approval := f.requestRunApproval(t, f.caseRow.ResourceID)
	client := &fakeOutboundClient{}
	worker := newOutboxFileWorker(t, client)

	// The original card must leave the pending queue first; while it is still
	// queued, a decision rewrites that row instead of queueing a card update.
	var cardRows []*store.QualityAgentOutboundMessage
	for range 5 {
		require.NoError(t, worker.Process(ctx))
		rows, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "approval-card:"+approval.ResourceID)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		cardRows = rows
		if rows[0].State == storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT {
			break
		}
	}
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, cardRows[0].State)
	cardMessageID := cardRows[0].ExternalMessageID
	require.NotEmpty(t, cardMessageID)

	listed, err := f.im.ListQualityAgentActionApprovals(ctx, withToken(f.ownerToken, &v1pb.ListQualityAgentActionApprovalsRequest{
		Parent: f.agentName,
	}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetQualityAgentActionApprovals(), 1)
	approvalName := listed.Msg.GetQualityAgentActionApprovals()[0].GetName()
	_, err = f.im.ApproveQualityAgentActionApproval(ctx, withToken(f.ownerToken, &v1pb.ApproveQualityAgentActionApprovalRequest{
		Name: approvalName, ExpectedRevision: approval.Revision,
	}))
	require.NoError(t, err)

	approved, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED, approved.Status)
	approvedKey := fmt.Sprintf("approval-card-update:%s:%d:%d", approval.ResourceID, approved.Status, approved.Revision)
	approvedRows, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, approvedKey)
	require.NoError(t, err)
	require.Len(t, approvedRows, 1, "the decision must queue a card update")
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING, approvedRows[0].State)

	require.NoError(t, f.claimAndExecute(ctx, approved.ID))
	executed, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED, executed.Status)
	require.Greater(t, executed.Revision, approved.Revision)
	executedKey := fmt.Sprintf("approval-card-update:%s:%d:%d", approval.ResourceID, executed.Status, executed.Revision)

	// Both card updates are due: the worker must drop the older revision and
	// deliver only the execution result.
	var executedRows []*store.QualityAgentOutboundMessage
	for range 5 {
		require.NoError(t, worker.Process(ctx))
		approvedRows, err = testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, approvedKey)
		require.NoError(t, err)
		require.Len(t, approvedRows, 1)
		executedRows, err = testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, executedKey)
		require.NoError(t, err)
		require.Len(t, executedRows, 1)
		if approvedRows[0].State != storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING &&
			approvedRows[0].State != storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENDING &&
			executedRows[0].State == storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT {
			break
		}
	}
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_CANCELLED, approvedRows[0].State,
		"the stale decision update must be cancelled")
	require.Contains(t, approvedRows[0].LastError, "superseded")
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, executedRows[0].State)

	var updates []fakeCardUpdate
	for _, update := range client.cardUpdates() {
		if update.messageID == cardMessageID {
			updates = append(updates, update)
		}
	}
	require.Len(t, updates, 1, "only the newest approval revision should patch the card")
	require.Contains(t, updates[0].card, "Action executed")
	require.NotContains(t, updates[0].card, "Action approved; executing")
}

func TestQualityAgentActionApprovalIsStaleWhenTheCaseChanges(t *testing.T) {
	ctx := context.Background()
	f := newApprovalFixture(t)
	approval := f.requestRunApproval(t, f.caseRow.ResourceID)
	// The case moves on after the plan is frozen but before the owner's decision.
	_, applied, err := testEnv.Store.UpdateQualityAgentCaseState(ctx, f.caseRow.ResourceID, store.QualityAgentCaseStateDiagnosed, store.QualityAgentCaseStateEscalated, 1, nil, "changed by another path")
	require.NoError(t, err)
	require.True(t, applied)
	decided, changed, err := testEnv.Store.DecideQualityAgentActionApproval(ctx, &store.DecideQualityAgentActionApprovalInput{
		AgentID: f.agent.ID, ResourceID: approval.ResourceID, Approve: true,
		DecidedBy: f.ownerID, ExpectedRevision: approval.Revision, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED, decided.Status)
	require.NoError(t, f.claimAndExecute(ctx, decided.ID))
	stale, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE, stale.Status)
	require.Contains(t, stale.Error, "case changed")
	require.Empty(t, stale.StatusReason, "a stale execution must not duplicate error into status_reason")
	// No result outbox row is queued for a stale plan; the group gets the stale note.
	resultOutbox, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "action-approval-result:"+approval.ResourceID)
	require.NoError(t, err)
	require.Len(t, resultOutbox, 1)
	require.Contains(t, resultOutbox[0].Content, "Not applied")
}

// A finished execution carries its failure or stale reason in error; status_reason
// stays for decision and lifecycle states, so the detail page and Feishu card do
// not render the same text twice.
func TestQualityAgentActionApprovalExecutionFailureStoresOneReason(t *testing.T) {
	ctx := context.Background()
	f := newApprovalFixture(t)
	approval := f.requestRunApproval(t, f.caseRow.ResourceID)
	approved, changed, err := testEnv.Store.DecideQualityAgentActionApproval(ctx, &store.DecideQualityAgentActionApprovalInput{
		AgentID: f.agent.ID, ResourceID: approval.ResourceID, Approve: true,
		DecidedBy: f.ownerID, ExpectedRevision: approval.Revision, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED, approved.Status)
	require.Equal(t, "approved by the agent owner", approved.StatusReason)

	claimed, err := testEnv.Store.ClaimQualityAgentActionApprovals(ctx, time.Now().UTC(), 20, 10*time.Minute)
	require.NoError(t, err)
	claimedApproval := false
	for _, row := range claimed {
		if row.ID == approval.ID {
			claimedApproval = true
		}
	}
	require.True(t, claimedApproval, "the approved plan is claimable")

	failed, err := testEnv.Store.FinishQualityAgentActionApproval(ctx, &store.FinishQualityAgentActionApprovalInput{
		ApprovalID:   approval.ID,
		Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED,
		ErrorMessage: "the run budget is exhausted",
		RoomContent:  "Could not execute: the run budget is exhausted.",
		Now:          time.Now().UTC(),
	})
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED, failed.Status)
	require.Equal(t, "the run budget is exhausted", failed.Error)
	require.Empty(t, failed.StatusReason, "an execution failure must not duplicate error into status_reason")

	listed, err := f.im.ListQualityAgentActionApprovals(ctx, withToken(f.ownerToken, &v1pb.ListQualityAgentActionApprovalsRequest{
		Parent: f.agentName,
	}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetQualityAgentActionApprovals(), 1)
	require.Equal(t, "the run budget is exhausted", listed.Msg.GetQualityAgentActionApprovals()[0].GetError())
	require.Empty(t, listed.Msg.GetQualityAgentActionApprovals()[0].GetStatusReason())
}

func TestQualityAgentActionApprovalCardCallbackIsOwnerOnlyAndIdempotent(t *testing.T) {
	ctx := context.Background()
	f := newApprovalFixture(t)
	approval := f.requestRunApproval(t, f.caseRow.ResourceID)
	value := map[string]any{
		"kind":     "quality_agent_action_approval",
		"approval": approval.ResourceID,
		"decision": "deny",
	}
	// A linked member who is not the owner cannot decide through the card.
	outcome, err := f.service.HandleCardAction(ctx, f.channel, &feishu.CardAction{
		OperatorOpenID: f.memberOpenID,
		OpenChatID:     f.p2pChatID,
		OpenMessageID:  "om_it_approval_card",
		ActionValue:    value,
	})
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	still, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING, still.Status)

	// The owner's click decides once; a repeated click is idempotent.
	outcome, err = f.service.HandleCardAction(ctx, f.channel, &feishu.CardAction{
		OperatorOpenID: f.ownerOpenID,
		OpenChatID:     f.p2pChatID,
		OpenMessageID:  "om_it_approval_card",
		ActionValue:    value,
	})
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	denied, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_DENIED, denied.Status)
	require.Equal(t, f.ownerID, *denied.DecidedBy)

	outcome, err = f.service.HandleCardAction(ctx, f.channel, &feishu.CardAction{
		OperatorOpenID: f.ownerOpenID,
		OpenChatID:     f.p2pChatID,
		OpenMessageID:  "om_it_approval_card",
		ActionValue:    value,
	})
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	afterRepeat, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.Equal(t, denied.Revision, afterRepeat.Revision, "a repeated click does not decide twice")

	// The denied result reaches the group, and the card update targets the card.
	deniedOutbox, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "action-approval-denied:"+approval.ResourceID)
	require.NoError(t, err)
	require.Len(t, deniedOutbox, 1)
	require.Contains(t, deniedOutbox[0].Content, "denied")
	updates, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, fmt.Sprintf("approval-card-update:%s:%d:%d", approval.ResourceID, denied.Status, denied.Revision))
	require.NoError(t, err)
	require.Len(t, updates, 1)
	require.Equal(t, "om_it_approval_card", updates[0].ReplyToExternalID)
}

func TestQualityAgentActionApprovalIsCancelledByPolicyAndPause(t *testing.T) {
	ctx := context.Background()
	f := newApprovalFixture(t)
	approval := f.requestRunApproval(t, f.caseRow.ResourceID)
	readOnly := storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_READ_ONLY
	_, err := testEnv.Store.UpdateQualityAgentGroupBinding(ctx, f.agent.ID, f.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{Policy: &readOnly})
	require.NoError(t, err)
	cancelled, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED, cancelled.Status)
	require.Contains(t, cancelled.StatusReason, "read-only")
	late, lateChanged, err := testEnv.Store.DecideQualityAgentActionApproval(ctx, &store.DecideQualityAgentActionApprovalInput{
		AgentID: f.agent.ID, ResourceID: approval.ResourceID, Approve: true,
		DecidedBy: f.ownerID, ExpectedRevision: cancelled.Revision, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.False(t, lateChanged, "a cancelled approval cannot be revived by a late decision")
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED, late.Status)

	collaborate := storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_COLLABORATE
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, f.agent.ID, f.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{Policy: &collaborate})
	require.NoError(t, err)
	second := f.requestRunApproval(t, f.caseRow.ResourceID)
	require.NotEqual(t, approval.ResourceID, second.ResourceID, "a cancelled approval releases the dedupe key")
	_, err = testEnv.Store.UpdateQualityAgentState(ctx, f.agent.ID, store.QualityAgentStatePaused)
	require.NoError(t, err)
	paused, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, second.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED, paused.Status)
	require.Contains(t, paused.StatusReason, "paused")
}

func TestQualityAgentActionApprovalDecisionRefusesALifecycleRace(t *testing.T) {
	ctx := context.Background()
	f := newApprovalFixture(t)
	approval := f.requestRunApproval(t, f.caseRow.ResourceID)
	// Simulate a lifecycle change that committed before its cancel sweep could
	// touch the row: the decision itself must still refuse a read-only room.
	_, err := testEnv.Store.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding SET policy = $2 WHERE id = $1`,
		f.binding.ID, int16(storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_READ_ONLY))
	require.NoError(t, err)
	_, changed, err := testEnv.Store.DecideQualityAgentActionApproval(ctx, &store.DecideQualityAgentActionApprovalInput{
		AgentID: f.agent.ID, ResourceID: approval.ResourceID, Approve: true,
		DecidedBy: f.ownerID, ExpectedRevision: approval.Revision, Now: time.Now().UTC(),
	})
	require.Error(t, err)
	require.Equal(t, common.Conflict, common.ErrorCode(err))
	require.False(t, changed)
	still, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING, still.Status)
}

func TestQualityAgentActionApprovalAdoptsFrozenDrafts(t *testing.T) {
	ctx := context.Background()
	f := newApprovalFixture(t)
	sequence := fixtureSequence.Add(1)
	minRows := int64(0)
	agentID := f.agent.ID
	agentPrincipal := int32(f.agent.PrincipalID)
	draft, created, err := testEnv.Store.QueueQualitySuggestion(ctx, &store.QualitySuggestionMessage{
		ResourceID: fmt.Sprintf("itapprovaldraft%d", sequence),
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_RECOMMENDATION,
		AgentID:    &agentID,
		TargetGUID: f.targetGUID,
		TargetType: storepb.MetaType_TABLE,
		Payload: &storepb.QualitySuggestionPayload{Payload: &storepb.QualitySuggestionPayload_Rule{
			Rule: &storepb.QualityRuleDraftConfig{
				Config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{
					RowCount: &storepb.RowCountConfig{MinRows: &minRows},
				}},
				Severity:   storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
				Title:      "Group-requested adoption check",
				Rationale:  "the group asked for this check",
				Confidence: 0.9,
			},
		}},
		Signature:  fmt.Sprintf("it-approval-signature-%d", sequence),
		Status:     storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		Provider:   "integration",
		Model:      "integration",
		CreatedBy:  &agentPrincipal,
		Confidence: 0.9,
		CreatedAt:  time.Now().UTC(),
	})
	require.NoError(t, err)
	require.True(t, created)
	message := f.requestMessage(t, "Please adopt the pending draft.")
	result, err := f.service.RequestQualityAgentActionApproval(ctx, dataquality.AgentActionApprovalRequest{
		AgentID:              f.agent.ID,
		ConversationID:       f.conversation.ID,
		RequestRoomMessageID: message.ID,
		Action:               storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_ADOPT_PENDING_DRAFTS,
		Target:               f.targetGUID,
	})
	require.NoError(t, err)
	require.True(t, result.Created)
	approval, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, result.ApprovalResourceID)
	require.NoError(t, err)
	require.NotNil(t, approval.Plan)
	require.Equal(t, []string{fmt.Sprintf("workspaces/%s/qualitySuggestions/%s", f.workspaceID, draft.ResourceID)}, approval.Plan.GetDraftIds())

	decided, changed, err := testEnv.Store.DecideQualityAgentActionApproval(ctx, &store.DecideQualityAgentActionApprovalInput{
		AgentID: f.agent.ID, ResourceID: approval.ResourceID, Approve: true,
		DecidedBy: f.ownerID, ExpectedRevision: approval.Revision, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.True(t, changed)
	require.NoError(t, f.claimAndExecute(ctx, decided.ID))
	executed, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED, executed.Status,
		"error=%q result=%+v", executed.Error, executed.ExecutionResult)
	require.Contains(t, executed.ExecutionResult.GetAdoptedDrafts(), fmt.Sprintf("workspaces/%s/qualitySuggestions/%s", f.workspaceID, draft.ResourceID))
	accepted, err := testEnv.Store.GetQualitySuggestion(ctx, &store.FindQualitySuggestionMessage{ResourceID: &draft.ResourceID})
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED, accepted.Status)
	var adoptionOrigin int16
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT origin FROM quality_agent_adoption WHERE agent_id = $1 AND suggestion_id = $2`,
		f.agent.ID, draft.ID).Scan(&adoptionOrigin))
	require.Equal(t, int16(3), adoptionOrigin, "a human-approved adoption is recorded with origin APPROVAL")
}

func TestQualityAgentOwnerTransferMovesPendingActionApprovalAuthority(t *testing.T) {
	ctx := context.Background()
	f := newApprovalFixture(t)
	approval := f.requestRunApproval(t, f.caseRow.ResourceID)
	newOwnerID := int32(f.member.ID)
	_, err := testEnv.Store.TransferQualityAgentOwnership(ctx, f.agent.ID, newOwnerID)
	require.NoError(t, err)
	moved, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.NotNil(t, moved.ApproverPrincipalID)
	require.Equal(t, newOwnerID, *moved.ApproverPrincipalID)
	// The old owner loses the decision immediately; the new owner gains it.
	_, _, err = testEnv.Store.DecideQualityAgentActionApproval(ctx, &store.DecideQualityAgentActionApprovalInput{
		AgentID: f.agent.ID, ResourceID: approval.ResourceID, Approve: true,
		DecidedBy: f.ownerID, ExpectedRevision: moved.Revision, Now: time.Now().UTC(),
	})
	require.Error(t, err)
	require.Equal(t, common.NotAuthorized, common.ErrorCode(err))
	denied, changed, err := testEnv.Store.DecideQualityAgentActionApproval(ctx, &store.DecideQualityAgentActionApprovalInput{
		AgentID: f.agent.ID, ResourceID: approval.ResourceID, Approve: false,
		DecidedBy: newOwnerID, ExpectedRevision: moved.Revision, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_DENIED, denied.Status)
	require.NotNil(t, denied.DecidedBy)
	require.Equal(t, newOwnerID, *denied.DecidedBy)
}

// The owner may decide a card on an agent whose channel never linked their
// open_id: the operator carries the stable subject from another channel of the
// same issuer, and the resolver observes an alias on the approval channel (D1).
func TestQualityAgentActionApprovalCardCallbackAcrossAgentChannels(t *testing.T) {
	ctx := context.Background()
	f := newApprovalFixture(t)
	approval := f.requestRunApproval(t, f.caseRow.ResourceID)
	unlinked, err := testEnv.Store.UnlinkImAccountForChannel(ctx, f.channel.ID, f.ownerID)
	require.NoError(t, err)
	require.True(t, unlinked)
	channelB := newAgentChannelForOwner(t, f.ownerID, "card")
	const otherOpenID = "ou_it_d1_card_operator"
	linkChannelAccount(t, channelB, f.ownerID, otherOpenID, f.ownerUnionID)

	value := map[string]any{
		"kind":     "quality_agent_action_approval",
		"approval": approval.ResourceID,
		"decision": "deny",
	}
	outcome, err := f.service.HandleCardAction(ctx, f.channel, &feishu.CardAction{
		OperatorOpenID:  otherOpenID,
		OperatorUnionID: f.ownerUnionID,
		OpenChatID:      f.p2pChatID,
		OpenMessageID:   "om_it_d1_card",
		ActionValue:     value,
	})
	require.NoError(t, err)
	require.False(t, outcome.Ignored, "the cross-channel owner click was ignored: %s", outcome.Reason)
	denied, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_DENIED, denied.Status)
	require.NotNil(t, denied.DecidedBy)
	require.Equal(t, f.ownerID, *denied.DecidedBy)
	links, err := testEnv.Store.ListImChannelLinksByPrincipal(ctx, f.ownerID)
	require.NoError(t, err)
	require.Contains(t, links, f.channel.ID, "the card operator's account is observed on the approval channel")
}

func TestQualityAgentReportSharePostsSummaryAndAudits(t *testing.T) {
	ctx := context.Background()
	f := newApprovalFixture(t)
	sequence := fixtureSequence.Add(1)
	report, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		WorkspaceID:          f.workspaceID,
		OwnerPrincipalID:     f.ownerID,
		CreatedByPrincipalID: f.ownerID,
		AgentID:              f.agent.ID,
		Source:               store.ReportSourceAgent,
		Title:                fmt.Sprintf("Approval share report %d", sequence),
		Summary:              "The orders table is healthy this week.",
		ContentType:          "text/markdown",
		SizeBytes:            12,
		SHA256:               make([]byte, 32),
		BlobStore:            "test",
		BlobKey:              fmt.Sprintf("it-approval-report-%d", sequence),
	})
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, testEnv.Store.MarkReportReady(ctx, report.ID))
	reportName := fmt.Sprintf("workspaces/%s/reports/%s", f.workspaceID, report.ResourceID)
	conversationName := fmt.Sprintf("workspaces/%s/qualityAgents/%s/conversations/%s", f.workspaceID, f.agent.ResourceID, f.conversation.ResourceID)
	shared, err := f.im.ShareQualityAgentReport(ctx, withToken(f.ownerToken, &v1pb.ShareQualityAgentReportRequest{
		Report: reportName, Conversation: conversationName,
	}))
	require.NoError(t, err)
	require.Equal(t, reportName, shared.Msg.GetReport())
	require.Contains(t, shared.Msg.GetRoomMessage(), "/roomMessages/")
	repeated, err := f.im.ShareQualityAgentReport(ctx, withToken(f.ownerToken, &v1pb.ShareQualityAgentReportRequest{
		Report: reportName, Conversation: conversationName,
	}))
	require.NoError(t, err)
	require.Equal(t, shared.Msg.GetRoomMessage(), repeated.Msg.GetRoomMessage(), "a same-minute share converges on one room message")

	roomMessages, err := testEnv.Store.ListQualityAgentRoomMessages(ctx, &store.FindQualityAgentRoomMessage{
		ConversationID: f.conversation.ID, Limit: 50,
	})
	require.NoError(t, err)
	sharedMessage := false
	for _, message := range roomMessages {
		if strings.Contains(message.Content, report.Title) && strings.Contains(message.Content, report.Summary) && strings.Contains(message.Content, "Shared by the agent owner") {
			sharedMessage = true
		}
	}
	require.True(t, sharedMessage, "the group room carries the report summary")
	var auditRows int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM audit_log WHERE payload->>'method' = 'qualityAgent/reportShare'`).Scan(&auditRows))
	require.GreaterOrEqual(t, auditRows, 1)

	// Another member cannot share the agent's report into the group.
	_, err = f.im.ShareQualityAgentReport(context.Background(), withToken(f.memberToken, &v1pb.ShareQualityAgentReportRequest{
		Report: reportName, Conversation: conversationName,
	}))
	require.Error(t, err)
}
