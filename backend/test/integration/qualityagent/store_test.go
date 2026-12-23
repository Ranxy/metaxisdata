//go:build integration

package qualityagent

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	reportcomponent "github.com/Ranxy/metaxisdata/backend/component/report"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestQualityAgentRequestDedupeAndConflict(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)

	first, created := f.create(t, raiseOptions{dedupeKey: "it-same", question: "Raise the timeout?"})
	require.True(t, created)
	second, created := f.create(t, raiseOptions{dedupeKey: "it-same", question: "Raise the timeout?"})
	require.False(t, created, "the same key and text is a duplicate")
	require.Equal(t, first.ResourceID, second.ResourceID)
	require.Len(t, f.activeRequests(t), 1)
	require.Len(t, f.notices(t), 1, "a duplicate must not append a second lead notice")

	whitespace, created := f.create(t, raiseOptions{dedupeKey: "it-whitespace", question: "Should we pause?"})
	require.True(t, created)
	retried, created := f.create(t, raiseOptions{dedupeKey: "it-whitespace", question: " Should\nwe pause? "})
	require.False(t, created, "a whitespace-only retry is the same question")
	require.Equal(t, whitespace.ResourceID, retried.ResourceID)
	refreshed := f.getRequest(t, whitespace.ResourceID)
	require.Equal(t, " Should\nwe pause? ", refreshed.Question, "the retry refreshes the wording")
	require.Len(t, f.notices(t), 2)

	_, _, err := f.raise(t, raiseOptions{dedupeKey: "it-conflict", question: "Pause the check?", conflict: true})
	require.NoError(t, err)
	_, _, err = f.raise(t, raiseOptions{dedupeKey: "it-conflict", question: "Resume the check?", conflict: true})
	require.Error(t, err, "the same key for a different decision is a conflict")
	conflictRow, err := f.env.store.ListQualityAgentRequests(f.ctx, f.agent.ID,
		[]store.QualityAgentRequestStatus{store.QualityAgentRequestStatusOpen}, f.targetGUID, 100)
	require.NoError(t, err)
	var paused *store.QualityAgentRequestMessage
	for _, request := range conflictRow {
		if request.DedupeKey == "it-conflict" {
			paused = request
		}
	}
	require.NotNil(t, paused)
	require.Equal(t, "Pause the check?", paused.Question, "a conflict never overwrites the existing question")

	drifted, created := f.create(t, raiseOptions{dedupeKey: "it-drifted", question: "Is the target healthy?"})
	require.True(t, created)
	sameText, created := f.create(t, raiseOptions{dedupeKey: "it-drifted-other-key", question: "Is the target healthy?"})
	require.False(t, created, "the fingerprint finds the same question under a drifted key")
	require.Equal(t, drifted.ResourceID, sameText.ResourceID)
}

func TestQualityAgentRequestFingerprintKeepsKindDistinct(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	decision, created := f.create(t, raiseOptions{
		dedupeKey: "it-kind-decision", question: "The check needs a decision", kind: store.QualityAgentRequestKindDecision,
	})
	require.True(t, created)
	question, created := f.create(t, raiseOptions{
		dedupeKey: "it-kind-question", question: "The check needs a decision", kind: store.QualityAgentRequestKindQuestion,
		conflict: true,
	})
	require.True(t, created, "the same text in different kinds is a different identity")
	require.NotEqual(t, decision.ResourceID, question.ResourceID)
	require.Len(t, f.activeRequests(t), 2)
}

func TestQualityAgentRequestClosingTheActiveRowFreesItsKey(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	request, created := f.create(t, raiseOptions{dedupeKey: "it-close", question: "A question?"})
	require.True(t, created)
	_, applied, err := f.env.store.UpdateQualityAgentRequestStatus(f.ctx, request.ResourceID,
		store.QualityAgentRequestStatusOpen, store.QualityAgentRequestStatusResolved, nil, "settled", nil, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, applied)

	reopened, created := f.create(t, raiseOptions{dedupeKey: "it-close", question: "A question?"})
	require.True(t, created, "a closed request no longer owns the key")
	require.NotEqual(t, request.ResourceID, reopened.ResourceID)
	require.Len(t, f.activeRequests(t), 1)
}

// A wording refresh must move the fingerprint with the text. The old text then must
// not resolve to the rewritten row, and the new text must.
func TestQualityAgentRequestRefreshMovesTheFingerprint(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	first := f.createDirect(t, raiseOptions{
		dedupeKey: "it-refresh", question: "version one", kind: store.QualityAgentRequestKindDecision,
	})
	require.True(t, first.created)
	before := f.getRequest(t, first.request.ResourceID).QuestionFingerprint
	require.NotEmpty(t, before)

	second := f.createDirect(t, raiseOptions{
		dedupeKey: "it-refresh", question: "version two", kind: store.QualityAgentRequestKindDecision,
	})
	require.False(t, second.created)
	require.Equal(t, first.request.ResourceID, second.request.ResourceID)
	refreshed := f.getRequest(t, first.request.ResourceID)
	require.Equal(t, "version two", refreshed.Question)
	require.NotEqual(t, before, refreshed.QuestionFingerprint, "the refresh rewrites the fingerprint")

	oldText := f.createDirect(t, raiseOptions{
		dedupeKey: "it-refresh-old", question: "version one", kind: store.QualityAgentRequestKindDecision,
	})
	require.True(t, oldText.created, "the old text is not the rewritten row's identity")
	newText := f.createDirect(t, raiseOptions{
		dedupeKey: "it-refresh-new", question: "version two", kind: store.QualityAgentRequestKindDecision,
	})
	require.False(t, newText.created, "the new text is the rewritten row's identity")
	require.Equal(t, first.request.ResourceID, newText.request.ResourceID)
}

func TestQualityAgentRequestConcurrentDedupe(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		wg.Go(func() {
			_, _, err := f.raiseRaw(raiseOptions{dedupeKey: "it-concurrent-same", question: "The same question?"})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.Len(t, f.activeRequests(t), 1, "concurrent duplicates converge on one row")
	require.Len(t, f.notices(t), 1, "only the winner notifies the lead")

	var different sync.WaitGroup
	conflicts := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		different.Go(func() {
			_, _, err := f.raiseRaw(raiseOptions{
				dedupeKey: "it-concurrent-different",
				question:  fmt.Sprintf("Different question %d?", worker),
				conflict:  true,
			})
			conflicts <- err
		})
	}
	different.Wait()
	close(conflicts)
	successes, failures := 0, 0
	for err := range conflicts {
		if err == nil {
			successes++
		} else {
			failures++
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, workers-1, failures)
	require.Len(t, f.activeRequests(t), 2, "the different-key batch adds its own single row")
}

// A failed notice insert must roll the request back; a failed request insert must not
// leave a lead notice behind.
func TestQualityAgentRequestTransactionRollsBack(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	installFailTrigger(t, "quality_agent_message",
		"NEW.idempotency_key = 'request-notice:it-fail-notice:"+fmt.Sprint(f.session.ID)+"'")
	before := f.reloadLead(t).UpdatedAt
	_, _, err := f.raise(t, raiseOptions{dedupeKey: "it-fail-notice", question: "A question that must roll back?"})
	require.Error(t, err)
	require.Empty(t, f.activeRequests(t), "the request insert rolls back with the notice")
	require.Empty(t, f.notices(t))
	require.Equal(t, before, f.reloadLead(t).UpdatedAt, "the failed delivery does not advance the lead wake")

	installFailTrigger(t, "quality_agent_request", "NEW.dedupe_key = 'it-fail-request'")
	_, _, err = f.raise(t, raiseOptions{dedupeKey: "it-fail-request", question: "Another question?"})
	require.Error(t, err)
	require.Empty(t, f.notices(t), "a failed request insert never appends a notice")
}

func TestQualityAgentAskDedupesAndDrains(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	first, _ := f.create(t, raiseOptions{dedupeKey: "it-ask-r1", question: "First request?"})
	second, _ := f.create(t, raiseOptions{dedupeKey: "it-ask-r2", question: "Second request?"})
	askMessage := &store.QualityAgentTranscriptMessage{
		Wake:           f.lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "One owner question",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "it-ask-owner-message-1",
	}
	ask := &store.QualityAgentAskMessage{
		WorkspaceID: f.env.workspaceID, AgentID: f.agent.ID, Kind: store.QualityAgentAskKindQuestion,
		Title: "A decision", Question: "One owner question",
		TargetGUID: f.targetGUID, TargetType: storepb.MetaType_TABLE, DedupeKey: "it-ask-dedupe",
	}
	createdAsk, created, err := f.env.store.CreateQualityAgentAskDeduped(f.ctx, ask, f.lead, askMessage,
		[]*store.QualityAgentRequestMessage{first, second}, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, created)
	require.NotEmpty(t, createdAsk.ResourceID)
	require.Equal(t, store.QualityAgentAskStatusOpen, createdAsk.Status)
	for _, request := range []*store.QualityAgentRequestMessage{first, second} {
		require.Equal(t, store.QualityAgentRequestStatusForwarded, f.getRequest(t, request.ResourceID).Status)
	}

	duplicateMessage := *askMessage
	duplicateMessage.IdempotencyKey = "it-ask-owner-message-2"
	duplicateAsk, created, err := f.env.store.CreateQualityAgentAskDeduped(f.ctx, ask, f.lead, &duplicateMessage,
		[]*store.QualityAgentRequestMessage{first}, time.Now().UTC())
	require.NoError(t, err)
	require.False(t, created, "the ask dedupe key returns the open ask")
	require.Equal(t, createdAsk.ResourceID, duplicateAsk.ResourceID)
	asks, err := f.env.store.ListQualityAgentAsks(f.ctx, f.agent.ID, []store.QualityAgentAskStatus{store.QualityAgentAskStatusOpen}, 10)
	require.NoError(t, err)
	require.Len(t, asks, 1)
	require.Len(t, f.notices(t), 2, "the duplicate ask writes no second owner message")

	_, applied, err := f.env.store.MarkQualityAgentAskAnswered(f.ctx, createdAsk.ResourceID, 1, 1, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, applied)
	answer := &store.QualityAgentTranscriptMessage{
		Wake:           f.session.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
		Content:        "Use the first answer",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
		IdempotencyKey: "it-answer-r1",
	}
	_, _, applied, err = f.env.store.AnswerQualityAgentRequestAtomic(f.ctx, first.ResourceID,
		store.QualityAgentRequestStatusForwarded, "Use the first answer", f.session, answer, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, applied)
	stillOpen, err := f.env.store.GetQualityAgentAskByResourceID(f.ctx, createdAsk.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusAnswered, stillOpen.Status, "one request is still forwarded")

	answer.IdempotencyKey = "it-answer-r2"
	_, _, applied, err = f.env.store.AnswerQualityAgentRequestAtomic(f.ctx, second.ResourceID,
		store.QualityAgentRequestStatusForwarded, "Use the second answer", f.session, answer, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, applied)
	drained, err := f.env.store.GetQualityAgentAskByResourceID(f.ctx, createdAsk.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusResolved, drained.Status)
}

func TestQualityAgentAskDismissalClosesAndNotifies(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	request, _ := f.create(t, raiseOptions{dedupeKey: "it-dismiss-r", question: "Dismiss me?"})
	askMessage := &store.QualityAgentTranscriptMessage{
		Wake:           f.lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "Dismiss me?",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "it-dismiss-owner-message",
	}
	ask := &store.QualityAgentAskMessage{
		WorkspaceID: f.env.workspaceID, AgentID: f.agent.ID, Kind: store.QualityAgentAskKindQuestion,
		Title: "Dismiss", Question: "Dismiss me?", TargetGUID: f.targetGUID,
		TargetType: storepb.MetaType_TABLE, DedupeKey: "it-dismiss-ask",
	}
	created, isNew, err := f.env.store.CreateQualityAgentAskDeduped(f.ctx, ask, f.lead, askMessage,
		[]*store.QualityAgentRequestMessage{request}, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, isNew)

	content, err := dataquality.BuildRequestDismissedEnvelope(created, request)
	require.NoError(t, err)
	ownerMessage := &store.QualityAgentTranscriptMessage{
		Wake:           f.lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "Dismiss this request.",
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_DISMISS,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		ReplyTo:        dataquality.AskName(created),
		IdempotencyKey: "it-dismiss-lead",
	}
	dismissed, message, closed, err := f.env.store.DismissQualityAgentAskAtomic(f.ctx, created.ResourceID,
		ownerMessage, []*store.QualityAgentRequestDelivery{{
			Request:  request,
			Subagent: f.session,
			Message: &store.QualityAgentTranscriptMessage{
				Wake:           f.session.WakeCount + 1,
				Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
				Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
				Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_DISMISS,
				Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
				Content:        content,
				ReplyTo:        dataquality.RequestName(request),
				IdempotencyKey: "it-dismiss-subagent",
			},
		}}, time.Now().UTC())
	require.NoError(t, err)
	require.NotNil(t, dismissed)
	require.NotNil(t, message)
	require.Len(t, closed, 1)
	require.Equal(t, store.QualityAgentAskStatusDismissed, dismissed.Status)
	require.Equal(t, store.QualityAgentRequestStatusDismissed, closed[0].Status)
	require.Empty(t, closed[0].Resolution, "a dismissal never records an answer")

	storedAsk, err := f.env.store.GetQualityAgentAskByResourceID(f.ctx, created.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusDismissed, storedAsk.Status)
	require.Equal(t, store.QualityAgentRequestStatusDismissed, f.getRequest(t, request.ResourceID).Status)

	messages, err := f.env.store.ListQualityAgentTranscriptMessages(f.ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID: f.session.ID, Limit: 100,
	})
	require.NoError(t, err)
	var notified bool
	for _, entry := range messages {
		if entry.Intent == storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_DISMISS &&
			strings.Contains(entry.Content, "request_dismissed") {
			notified = true
		}
	}
	require.True(t, notified, "the origin subagent is told its request was dismissed")

	// The ask's status is the guard: a second dismissal must not append a second
	// owner message or a second notice.
	second := *ownerMessage
	second.IdempotencyKey = "it-dismiss-lead-2"
	_, _, _, err = f.env.store.DismissQualityAgentAskAtomic(f.ctx, created.ResourceID, &second, nil, time.Now().UTC())
	require.Error(t, err, "a closed ask refuses a second dismissal")
}

func TestQualityAgentAskCancellationReleasesItsRequests(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	request, _ := f.create(t, raiseOptions{dedupeKey: "it-cancel-r", question: "Still needed?"})
	askMessage := &store.QualityAgentTranscriptMessage{
		Wake:           f.lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "Still needed?",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "it-cancel-question",
	}
	ask := &store.QualityAgentAskMessage{
		WorkspaceID: f.env.workspaceID, AgentID: f.agent.ID, Kind: store.QualityAgentAskKindQuestion,
		Title: "Cancel", Question: "Still needed?", TargetGUID: f.targetGUID,
		TargetType: storepb.MetaType_TABLE, DedupeKey: "it-cancel-ask",
	}
	created, _, err := f.env.store.CreateQualityAgentAskDeduped(f.ctx, ask, f.lead, askMessage,
		[]*store.QualityAgentRequestMessage{request}, time.Now().UTC())
	require.NoError(t, err)

	notice := &store.QualityAgentTranscriptMessage{
		Wake:           f.lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:        "This question no longer applies.",
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_NOTICE,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		ReplyTo:        dataquality.AskName(created),
		IdempotencyKey: "it-cancel-lead",
	}
	cancelled, message, released, err := f.env.store.CancelQualityAgentAskAtomic(f.ctx,
		created.ResourceID, notice, time.Now().UTC())
	require.NoError(t, err)
	require.NotNil(t, message)
	require.Equal(t, int64(1), released)
	require.Equal(t, store.QualityAgentAskStatusCancelled, cancelled.Status)
	require.NotNil(t, cancelled.ResolvedAt)

	releasedRequest := f.getRequest(t, request.ResourceID)
	require.Equal(t, store.QualityAgentRequestStatusOpen, releasedRequest.Status)
	require.Nil(t, releasedRequest.AskID, "the request no longer belongs to the withdrawn ask")
	require.Nil(t, releasedRequest.ForwardedAt)

	second := *notice
	second.IdempotencyKey = "it-cancel-lead-2"
	_, _, _, err = f.env.store.CancelQualityAgentAskAtomic(f.ctx, created.ResourceID, &second, time.Now().UTC())
	require.Error(t, err, "a cancelled ask refuses a second cancellation")
}

// A case's terminal transition closes its requests and a request-backed ask, but an
// agent-level ask with no requests is not drained by an unrelated case ending.
func TestQualityAgentCaseSettlementClosesOnlyRequestBackedAsks(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	caseRequest, _ := f.create(t, raiseOptions{dedupeKey: "it-case-request", caseID: "case-1", question: "Settle this case?"})
	askMessage := &store.QualityAgentTranscriptMessage{
		Wake: f.lead.WakeCount + 1, Role: storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin: storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK, Content: "Settle?",
		Audience: storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER, IdempotencyKey: "it-case-ask-message",
	}
	ask := &store.QualityAgentAskMessage{
		WorkspaceID: f.env.workspaceID, AgentID: f.agent.ID, Kind: store.QualityAgentAskKindQuestion,
		Title: "Settle", Question: "Settle?", TargetGUID: f.targetGUID, TargetType: storepb.MetaType_TABLE, DedupeKey: "it-case-ask",
	}
	createdAsk, _, err := f.env.store.CreateQualityAgentAskDeduped(f.ctx, ask, f.lead, askMessage,
		[]*store.QualityAgentRequestMessage{caseRequest}, time.Now().UTC())
	require.NoError(t, err)

	anomaly := &store.QualityAgentAskMessage{
		WorkspaceID: f.env.workspaceID, AgentID: f.agent.ID, Kind: store.QualityAgentAskKindAnomaly,
		Title: "Anomaly", Question: "No request behind me", DedupeKey: "it-anomaly-ask",
	}
	anomalyMessage := *askMessage
	anomalyMessage.IdempotencyKey = "it-anomaly-message"
	createdAnomaly, _, err := f.env.store.CreateQualityAgentAskDeduped(f.ctx, anomaly, f.lead, &anomalyMessage, nil, time.Now().UTC())
	require.NoError(t, err)

	closed, err := f.env.store.ResolveQualityAgentRequestsForCase(f.ctx, f.agent.ID, "case-1", time.Now().UTC())
	require.NoError(t, err)
	require.Equal(t, int64(1), closed)
	resolved, err := f.env.store.ResolveQualityAgentAskIfDrained(f.ctx, createdAsk.ID, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, resolved)
	stillOpen, err := f.env.store.GetQualityAgentAskByResourceID(f.ctx, createdAnomaly.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusOpen, stillOpen.Status, "an ask with no requests is not drained")
}

func (f *draftAgent) createDirect(t *testing.T, options raiseOptions) requestCreation {
	t.Helper()

	if options.kind == 0 {
		options.kind = store.QualityAgentRequestKindDecision
	}
	origin := f.session.ID
	request, created, err := f.env.store.CreateQualityAgentRequest(f.ctx, &store.QualityAgentRequestMessage{
		WorkspaceID: f.env.workspaceID, AgentID: f.agent.ID, OriginSessionID: &origin,
		TargetGUID: f.targetGUID, TargetType: storepb.MetaType_TABLE, Kind: options.kind,
		Status: store.QualityAgentRequestStatusOpen, Title: options.title, Question: options.question,
		CaseResourceID: options.caseID, DedupeKey: options.dedupeKey, QuestionKey: options.questionKey,
		ConflictOnDifferentQuestion: options.conflict,
	})
	require.NoError(t, err)
	return requestCreation{request: request, created: created}
}

type requestCreation struct {
	request *store.QualityAgentRequestMessage
	created bool
}

// One owner answer must settle the ask and every active request behind it in one
// transaction, and a second answer must be refused instead of delivered twice.
func TestQualityAgentAskAnswerIsAtomicAndDelivered(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	request, _ := f.create(t, raiseOptions{dedupeKey: "it-answer-ask-r", question: "Keep the check?"})
	askMessage := &store.QualityAgentTranscriptMessage{
		Wake:           f.lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "Keep the check?",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "it-answer-ask-question",
	}
	ask := &store.QualityAgentAskMessage{
		WorkspaceID: f.env.workspaceID, AgentID: f.agent.ID, Kind: store.QualityAgentAskKindQuestion,
		Title: "A decision", Question: "Keep the check?",
		Questions: []*storepb.QualityAgentAskQuestion{{
			Id:       "q1",
			Question: "Keep the check?",
			Options: []*storepb.QualityAgentAskQuestionOption{
				{Label: "Keep it"},
				{Label: "Pause it"},
			},
		}},
		TargetGUID: f.targetGUID, TargetType: storepb.MetaType_TABLE, DedupeKey: "it-answer-ask",
	}
	created, isNew, err := f.env.store.CreateQualityAgentAskDeduped(f.ctx, ask, f.lead, askMessage,
		[]*store.QualityAgentRequestMessage{request}, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, isNew)

	answers := []*storepb.QualityAgentAskAnswer{{Id: "q1", Selected: []string{"Keep it"}}}
	leadMessage := &store.QualityAgentTranscriptMessage{
		Wake:           f.lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		Content:        `{"kind":"answer_to_ask","ask":"` + created.ResourceID + `"}`,
		ReplyTo:        "workspaces/" + f.env.workspaceID + "/qualityAgentAsks/" + created.ResourceID,
		IdempotencyKey: "it-answer-ask-lead",
	}
	deliveryMessage := &store.QualityAgentTranscriptMessage{
		Wake:           f.session.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
		Content:        `{"kind":"answer_to_request","request":"` + request.ResourceID + `"}`,
		ReplyTo:        "workspaces/" + f.env.workspaceID + "/qualityAgentRequests/" + request.ResourceID,
		IdempotencyKey: "it-answer-ask-sub",
	}
	answeredBy := int32(f.agent.PrincipalID)
	updated, delivered, answered, err := f.env.store.AnswerQualityAgentAskAtomic(f.ctx, created.ResourceID,
		answers, answeredBy, leadMessage,
		[]*store.QualityAgentRequestDelivery{{
			Request: request, Subagent: f.session, Message: deliveryMessage, Resolution: "Keep it",
		}}, time.Now().UTC())
	require.NoError(t, err)
	require.NotNil(t, updated)
	require.NotNil(t, delivered)
	require.Len(t, answered, 1)
	require.Equal(t, store.QualityAgentRequestStatusAnswered, f.getRequest(t, request.ResourceID).Status)

	stored, err := f.env.store.GetQualityAgentAskByResourceID(f.ctx, created.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusResolved, stored.Status, "the only request is settled")
	require.Len(t, stored.Answers, 1)
	require.Equal(t, []string{"Keep it"}, stored.Answers[0].Selected)
	require.Equal(t, "Keep it", f.getRequest(t, request.ResourceID).Resolution)

	second := *leadMessage
	second.IdempotencyKey = "it-answer-ask-lead-2"
	_, _, _, err = f.env.store.AnswerQualityAgentAskAtomic(f.ctx, created.ResourceID,
		answers, answeredBy, &second, nil, time.Now().UTC())
	require.Error(t, err, "a closed ask refuses a second answer")
}

// A batch ask delivers each question's answer only to the requests that question
// names, even when those requests share one subagent session.
func TestQualityAgentAskAnswerDeliversEachQuestionToItsRequest(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	first, _ := f.create(t, raiseOptions{dedupeKey: "it-batch-r1", question: "First?"})
	second, _ := f.create(t, raiseOptions{dedupeKey: "it-batch-r2", question: "Second?"})
	askMessage := &store.QualityAgentTranscriptMessage{
		Wake:           f.lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "First?\n\nSecond?",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "it-batch-question",
	}
	ask := &store.QualityAgentAskMessage{
		WorkspaceID: f.env.workspaceID, AgentID: f.agent.ID, Kind: store.QualityAgentAskKindQuestion,
		Title: "Two decisions", Question: "First?\n\nSecond?",
		Questions: []*storepb.QualityAgentAskQuestion{
			{Id: "first", Question: "First?", Requests: []string{dataquality.RequestName(first)}},
			{Id: "second", Question: "Second?", Requests: []string{dataquality.RequestName(second)}},
		},
		TargetGUID: f.targetGUID, TargetType: storepb.MetaType_TABLE, DedupeKey: "it-batch-ask",
	}
	created, isNew, err := f.env.store.CreateQualityAgentAskDeduped(f.ctx, ask, f.lead, askMessage,
		[]*store.QualityAgentRequestMessage{first, second}, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, isNew)

	answers := []*storepb.QualityAgentAskAnswer{
		{Id: "first", Custom: "answer one"},
		{Id: "second", Custom: "answer two"},
	}
	leadMessage := &store.QualityAgentTranscriptMessage{
		Wake:           f.lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		Content:        `{"kind":"answer_to_ask"}`,
		ReplyTo:        dataquality.AskName(created),
		IdempotencyKey: "it-batch-lead",
	}
	delivery := func(request *store.QualityAgentRequestMessage, content, key string) *store.QualityAgentRequestDelivery {
		return &store.QualityAgentRequestDelivery{
			Request:  request,
			Subagent: f.session,
			Message: &store.QualityAgentTranscriptMessage{
				Wake:           f.session.WakeCount + 1,
				Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
				Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
				Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
				Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
				Content:        content,
				ReplyTo:        dataquality.RequestName(request),
				IdempotencyKey: key,
			},
			Resolution: content,
		}
	}
	updated, _, delivered, err := f.env.store.AnswerQualityAgentAskAtomic(f.ctx, created.ResourceID, answers,
		int32(f.agent.PrincipalID), leadMessage, []*store.QualityAgentRequestDelivery{
			delivery(first, "answer one", "it-batch-sub-1"),
			delivery(second, "answer two", "it-batch-sub-2"),
		}, time.Now().UTC())
	require.NoError(t, err)
	require.NotNil(t, updated)
	require.Len(t, delivered, 2)
	require.Equal(t, "answer one", f.getRequest(t, first.ResourceID).Resolution)
	require.Equal(t, "answer two", f.getRequest(t, second.ResourceID).Resolution)

	messages, err := f.env.store.ListQualityAgentTranscriptMessages(f.ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID: f.session.ID, Limit: 100,
	})
	require.NoError(t, err)
	var firstAnswer, secondAnswer bool
	for _, message := range messages {
		if strings.Contains(message.Content, "answer one") {
			firstAnswer = true
		}
		if strings.Contains(message.Content, "answer two") {
			secondAnswer = true
		}
	}
	require.True(t, firstAnswer, "the first request's answer reached the subagent")
	require.True(t, secondAnswer, "the second request's answer reached the subagent")
}

// A batch may leave one question unanswered on purpose. The empty answer is still
// delivered to that question's request as the literal "skipped", not as a resolution
// the agent could mistake for a decision.
func TestQualityAgentAskEmptyAnswerIsDeliveredAsSkipped(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	request, _ := f.create(t, raiseOptions{dedupeKey: "it-skip-r", question: "Optional?"})
	askMessage := &store.QualityAgentTranscriptMessage{
		Wake:           f.lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "Optional?",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "it-skip-question",
	}
	ask := &store.QualityAgentAskMessage{
		WorkspaceID: f.env.workspaceID, AgentID: f.agent.ID, Kind: store.QualityAgentAskKindQuestion,
		Title: "Optional", Question: "Optional?",
		Questions: []*storepb.QualityAgentAskQuestion{{
			Id: "q1", Question: "Optional?", Requests: []string{dataquality.RequestName(request)},
		}},
		TargetGUID: f.targetGUID, TargetType: storepb.MetaType_TABLE, DedupeKey: "it-skip-ask",
	}
	created, _, err := f.env.store.CreateQualityAgentAskDeduped(f.ctx, ask, f.lead, askMessage,
		[]*store.QualityAgentRequestMessage{request}, time.Now().UTC())
	require.NoError(t, err)

	answers := []*storepb.QualityAgentAskAnswer{{Id: "q1"}}
	content, text, err := dataquality.BuildRequestAnswerEnvelope(created, request, created.Questions[0], answers[0])
	require.NoError(t, err)
	require.Equal(t, "skipped", text)
	leadMessage := &store.QualityAgentTranscriptMessage{
		Wake:           f.lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		Content:        `{"kind":"answer_to_ask"}`,
		ReplyTo:        dataquality.AskName(created),
		IdempotencyKey: "it-skip-lead",
	}
	delivery := &store.QualityAgentRequestDelivery{
		Request:  request,
		Subagent: f.session,
		Message: &store.QualityAgentTranscriptMessage{
			Wake:           f.session.WakeCount + 1,
			Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
			Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
			Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
			Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
			Content:        content,
			ReplyTo:        dataquality.RequestName(request),
			IdempotencyKey: "it-skip-sub",
		},
		Resolution: text,
	}
	_, _, delivered, err := f.env.store.AnswerQualityAgentAskAtomic(f.ctx, created.ResourceID, answers,
		int32(f.agent.PrincipalID), leadMessage, []*store.QualityAgentRequestDelivery{delivery}, time.Now().UTC())
	require.NoError(t, err)
	require.Len(t, delivered, 1)
	require.Equal(t, "skipped", f.getRequest(t, request.ResourceID).Resolution)

	messages, err := f.env.store.ListQualityAgentTranscriptMessages(f.ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID: f.session.ID, Limit: 100,
	})
	require.NoError(t, err)
	var skipped bool
	for _, message := range messages {
		envelope, ok := dataquality.ParseRequestAnswerEnvelope(message.Content)
		if ok && envelope.Request == dataquality.RequestName(request) && envelope.Text == "skipped" {
			skipped = true
		}
	}
	require.True(t, skipped, "the subagent sees the skip as skipped, not as an unreadable answer")
}

// A draft's author may retract it before a person decides, which closes the target's
// approval ask once nothing else is pending. The retraction records no decider and does
// not suppress the same identity, but a reviewer's decision that landed first wins and
// another agent's draft is not the caller's to take back.
// A draft's author may retract it before a person decides, which closes the target's
// approval ask once nothing else is pending. The retraction records no decider and does
// not suppress the same identity, but a reviewer's decision wins in either order and
// another agent's draft is not the caller's to take back.
func TestQualitySuggestionWithdrawalIsAnAuthorRetraction(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	sequence := fixtureSequence.Add(1)
	first := queueDraft(t, f, fmt.Sprintf("itwd%d-a", sequence), "id")
	second := queueDraft(t, f, fmt.Sprintf("itwd%d-b", sequence), "email")
	ask := seedProposalAsk(t, f)

	// Another agent's draft is not the caller's to withdraw, even with the right id.
	other := newDraftAgent(t)
	foreign := queueDraft(t, other, fmt.Sprintf("itwd%d-foreign", sequence), "id")
	_, applied, err := f.env.store.WithdrawQualitySuggestion(f.ctx, foreign.ResourceID,
		f.agent.ID, "not mine", time.Now().UTC())
	require.NoError(t, err)
	require.False(t, applied)
	untouched, err := f.env.store.GetQualitySuggestion(f.ctx, &store.FindQualitySuggestionMessage{
		ResourceID: &foreign.ResourceID,
	})
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, untouched.Status)

	// The author's own withdrawal leaves no decider and keeps the note as its record.
	withdrawn, applied, err := f.env.store.WithdrawQualitySuggestion(f.ctx, first.ResourceID,
		f.agent.ID, "the primary key already makes this unique", time.Now().UTC())
	require.NoError(t, err)
	require.True(t, applied)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_WITHDRAWN, withdrawn.Status)
	require.Nil(t, withdrawn.DecidedBy, "a withdrawal is not a decision")
	require.NotNil(t, withdrawn.DecidedAt)
	require.Equal(t, "the primary key already makes this unique", withdrawn.DecisionNote)
	require.Nil(t, withdrawn.RefreshedAt)

	// A withdrawal is final in the other direction too: a reviewer can no longer accept
	// the draft it retracted.
	_, err = f.env.store.DecideQualitySuggestion(f.ctx, first.ResourceID,
		storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED, 1, "late", time.Now().UTC())
	require.ErrorContains(t, err, "already decided")

	// One draft remains, so the approval ask stays open.
	resolved, err := f.env.store.ResolveProposalAskIfDrained(f.ctx, f.agent.ID, f.targetGUID,
		store.ProposalAskDedupeKey(f.targetGUID), time.Now().UTC())
	require.NoError(t, err)
	require.False(t, resolved)

	// A reviewer decision that lands first wins: the same draft can no longer be withdrawn.
	_, err = f.env.store.DecideQualitySuggestion(f.ctx, second.ResourceID,
		storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED, 1, "noise", time.Now().UTC())
	require.NoError(t, err)
	_, applied, err = f.env.store.WithdrawQualitySuggestion(f.ctx, second.ResourceID,
		f.agent.ID, "too late", time.Now().UTC())
	require.NoError(t, err)
	require.False(t, applied, "a decided draft is no longer the author's to retract")

	// The queue is empty, so the approval ask drains.
	resolved, err = f.env.store.ResolveProposalAskIfDrained(f.ctx, f.agent.ID, f.targetGUID,
		store.ProposalAskDedupeKey(f.targetGUID), time.Now().UTC())
	require.NoError(t, err)
	require.True(t, resolved)
	open, err := f.env.store.ListQualityAgentAsks(f.ctx, f.agent.ID,
		[]store.QualityAgentAskStatus{store.QualityAgentAskStatusOpen}, 10)
	require.NoError(t, err)
	require.Empty(t, open, "a drained approval ask leaves the owner's to-do list")
	storedAsk, err := f.env.store.GetQualityAgentAskByResourceID(f.ctx, ask.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusResolved, storedAsk.Status)

	// Withdrawal does not suppress the identity: a corrected draft of the same rule
	// may be proposed again, with the same signature and a new row.
	requeued := queueDraft(t, f, fmt.Sprintf("itwd%d-c", sequence), "id")
	require.NotEqual(t, first.ID, requeued.ID, "a withdrawal frees the identity for a corrected draft")
	require.Equal(t, first.Signature, requeued.Signature)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, requeued.Status)
}

// The activity snapshot is observability against a real row: it never moves the
// revision or updated_at a human CAS and the list order read, it writes only while
// the session holds its lease, and the heartbeat is monotonic. The lease here is set
// directly because the claim is the runner's path, not this contract.
func TestQualityAgentActivitySnapshotIsObservability(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	lease := now.Add(15 * time.Minute)
	_, err := f.env.store.GetDB().ExecContext(f.ctx,
		`UPDATE quality_agent_session SET lease_until = $2 WHERE resource_id = $1`,
		f.session.ResourceID, lease)
	require.NoError(t, err)

	before, err := f.env.store.GetQualityAgentSession(f.ctx, f.session.ResourceID)
	require.NoError(t, err)
	applied, err := f.env.store.SetQualityAgentSessionActivity(f.ctx, f.session.ResourceID,
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING, "", 1, now, lease)
	require.NoError(t, err)
	require.True(t, applied)

	row, err := f.env.store.GetQualityAgentSession(f.ctx, f.session.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING, row.ActivityState)
	require.Equal(t, int32(1), row.ActivityTurn)
	require.Equal(t, before.Revision, row.Revision, "activity must not move the human CAS revision")
	require.True(t, before.UpdatedAt.Equal(row.UpdatedAt), "activity must not reorder the session list")
	require.NotNil(t, row.ActivityAt)

	// The same phase is a no-op, not a row version the heartbeat would have to follow.
	applied, err = f.env.store.SetQualityAgentSessionActivity(f.ctx, f.session.ResourceID,
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING, "", 1, now, lease)
	require.NoError(t, err)
	require.False(t, applied)

	heartbeat := now.Add(30 * time.Second)
	applied, err = f.env.store.HeartbeatQualityAgentSessionActivity(f.ctx, f.session.ResourceID, heartbeat, lease)
	require.NoError(t, err)
	require.True(t, applied)
	row, err = f.env.store.GetQualityAgentSession(f.ctx, f.session.ResourceID)
	require.NoError(t, err)
	require.Equal(t, heartbeat, row.ActivityAt.UTC())

	// A late tick cannot move the clock backwards.
	applied, err = f.env.store.HeartbeatQualityAgentSessionActivity(f.ctx, f.session.ResourceID, now, lease)
	require.NoError(t, err)
	require.False(t, applied)

	running, err := f.env.store.CountRunningQualityAgentSubagents(f.ctx, f.agent.ID, now)
	require.NoError(t, err)
	require.Equal(t, int32(1), running)

	released, err := f.env.store.ReleaseQualityAgentSessionLease(f.ctx, f.session.ResourceID, nil)
	require.NoError(t, err)
	require.True(t, released)
	row, err = f.env.store.GetQualityAgentSession(f.ctx, f.session.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE, row.ActivityState)
	require.Empty(t, row.ActivityDetail)
	require.Equal(t, int32(0), row.ActivityTurn)
	require.NotNil(t, row.ActivityAt, "the last heartbeat stays as the last active time")

	// Without the lease the phase write is refused: a paused process cannot repaint a
	// session it no longer owns.
	applied, err = f.env.store.SetQualityAgentSessionActivity(f.ctx, f.session.ResourceID,
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING, "", 2, heartbeat, lease)
	require.NoError(t, err)
	require.False(t, applied)

	// A re-claim moves the lease. The old wake still holds the row's resource id, but
	// its lease is no longer the stored one, so it cannot repaint the new owner.
	newLease := lease.Add(15 * time.Minute)
	_, err = f.env.store.GetDB().ExecContext(f.ctx,
		`UPDATE quality_agent_session SET lease_until = $2 WHERE resource_id = $1`,
		f.session.ResourceID, newLease)
	require.NoError(t, err)
	applied, err = f.env.store.SetQualityAgentSessionActivity(f.ctx, f.session.ResourceID,
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_ACTING, "", 1, heartbeat, lease)
	require.NoError(t, err)
	require.False(t, applied, "an orphaned wake must not repaint a re-claimed session's activity")
	applied, err = f.env.store.SetQualityAgentSessionActivity(f.ctx, f.session.ResourceID,
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_ACTING, "", 1, heartbeat, newLease)
	require.NoError(t, err)
	require.True(t, applied)
	running, err = f.env.store.CountRunningQualityAgentSubagents(f.ctx, f.agent.ID, now)
	require.NoError(t, err)
	require.Equal(t, int32(1), running, "the re-claimed session is the new owner's running work")

	released, err = f.env.store.ReleaseQualityAgentSessionLease(f.ctx, f.session.ResourceID, nil)
	require.NoError(t, err)
	require.True(t, released)
	running, err = f.env.store.CountRunningQualityAgentSubagents(f.ctx, f.agent.ID, now)
	require.NoError(t, err)
	require.Equal(t, int32(0), running)
}

// The claim is the first activity write: a due session becomes STARTING with a fresh
// heartbeat in the same statement that takes the lease. Not parallel: the claim takes
// every due session in the shared disposable database, so it must not run beside
// another test's fixture.
func TestClaimDueQualityAgentSessionsStartsItsActivity(t *testing.T) {
	f := newDraftAgent(t)
	now := time.Now().UTC()
	claimed, err := f.env.store.ClaimDueQualityAgentSessions(f.ctx, now, 15*time.Minute, 100)
	require.NoError(t, err)
	t.Cleanup(func() {
		// The claim takes every due session in the shared disposable database; release
		// them all so a leaked lease cannot outlive this test.
		cleanup := context.Background()
		for _, session := range claimed {
			if _, releaseErr := f.env.store.ReleaseQualityAgentSessionLease(cleanup, session.ResourceID, nil); releaseErr != nil {
				t.Logf("cleanup: failed to release claimed session %s: %v", session.ResourceID, releaseErr)
			}
		}
	})

	var ours *store.QualityAgentSessionMessage
	for _, session := range claimed {
		if session.ResourceID == f.session.ResourceID {
			ours = session
		}
	}
	require.NotNil(t, ours, "the due fixture session must be claimed")
	require.Equal(t, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_STARTING, ours.ActivityState)
	require.Empty(t, ours.ActivityDetail)
	require.Equal(t, int32(0), ours.ActivityTurn)
	require.NotNil(t, ours.ActivityAt)
}

// Every path that drops the lease also drops the phase: a parked, reviewed, swept or
// archived session must not keep showing the last wake's activity.
func TestActivityIsClearedByEveryLeaseClearingPath(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	thinking := storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING
	claim := func(expiry time.Time) {
		_, err := f.env.store.GetDB().ExecContext(f.ctx,
			`UPDATE quality_agent_session SET lease_until = $2 WHERE resource_id = $1`,
			f.session.ResourceID, expiry)
		require.NoError(t, err)
		applied, err := f.env.store.SetQualityAgentSessionActivity(f.ctx, f.session.ResourceID,
			thinking, "", 1, now, expiry)
		require.NoError(t, err)
		require.True(t, applied)
	}
	reload := func() *store.QualityAgentSessionMessage {
		row, err := f.env.store.GetQualityAgentSession(f.ctx, f.session.ResourceID)
		require.NoError(t, err)
		return row
	}

	// A runtime block parks the session.
	claim(now.Add(15 * time.Minute))
	row := reload()
	_, applied, err := f.env.store.UpdateQualityAgentSessionState(f.ctx, f.session.ResourceID,
		row.Revision, storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED,
		"token-budget", "the monthly token budget is spent", nil)
	require.NoError(t, err)
	require.True(t, applied)
	require.Equal(t, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE, reload().ActivityState)

	// A deterministic review records its outcome, goes idle, and clears the transient
	// block it just ran through before scheduling the next review.
	_, err = f.env.store.RecordQualityAgentReview(f.ctx, f.session.ResourceID, now, now.Add(24*time.Hour))
	require.NoError(t, err)
	row = reload()
	require.Equal(t, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE, row.ActivityState)
	require.Equal(t, storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED, row.State)
	require.Empty(t, row.BlockedCode)
	require.Empty(t, row.BlockedReason)
	require.NotNil(t, row.NextWakeAt)
	require.Equal(t, now.Add(24*time.Hour), row.NextWakeAt.UTC())

	// The restart sweep recovers an expired lease and clears the phase with it.
	claim(now.Add(-time.Minute))
	_, err = f.env.store.ResetStaleQualityAgentSessionLeases(f.ctx, now, 3)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE, reload().ActivityState)

	// An archived session refuses a phase write even if a lease value is supplied.
	claim(now.Add(15 * time.Minute))
	_, err = f.env.store.GetDB().ExecContext(f.ctx,
		`UPDATE quality_agent_session SET archived_at = NOW() WHERE resource_id = $1`, f.session.ResourceID)
	require.NoError(t, err)
	applied, err = f.env.store.SetQualityAgentSessionActivity(f.ctx, f.session.ResourceID,
		thinking, "", 1, now, now.Add(15*time.Minute))
	require.NoError(t, err)
	require.False(t, applied)
}

// appendUsageMessage appends one transcript row with a token count and returns it, so
// a usage test can place the row on the day it wants.
func appendUsageMessage(t *testing.T, f *draftAgent, session *store.QualityAgentSessionMessage,
	role storepb.QualityAgentMessageRole, origin storepb.QualityAgentMessageOrigin, tokens int32,
) *store.QualityAgentTranscriptMessage {
	t.Helper()

	message, err := f.env.store.AppendQualityAgentTranscriptMessage(f.ctx, &store.QualityAgentTranscriptMessage{
		SessionID:   session.ID,
		WorkspaceID: f.env.workspaceID,
		Wake:        1,
		Role:        role,
		Origin:      origin,
		Content:     "integration usage row",
		Tokens:      tokens,
	})
	require.NoError(t, err)
	return message
}

// setUsageMessageTime moves an appended row onto a chosen instant: append sets
// created_at to now, and the day-bucket queries are the one thing under test.
func setUsageMessageTime(t *testing.T, f *draftAgent, id int64, at time.Time) {
	t.Helper()

	_, err := f.env.store.GetDB().ExecContext(f.ctx,
		`UPDATE quality_agent_message SET created_at = $1 WHERE id = $2`, at, id)
	require.NoError(t, err)
}

// The day buckets are cut in the requested zone, split by session role, and count one
// wake per WAKE row. A 23:00 UTC row belongs to the next local day in Asia/Shanghai.
func TestQualityAgentUsageBucketsTokensByLocalDay(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	location, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)

	// Lead: one wake and one 100-token turn on local 2026-11-28 (00:30 +08).
	leadWake := appendUsageMessage(t, f, f.lead, storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE, 0)
	leadTurn := appendUsageMessage(t, f, f.lead, storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL, 100)
	for _, message := range []*store.QualityAgentTranscriptMessage{leadWake, leadTurn} {
		setUsageMessageTime(t, f, message.ID, time.Date(2026, 11, 27, 16, 30, 0, 0, time.UTC))
	}
	// Subagent: one wake, one 200-token turn and a 50-token drafting tool row on local
	// 2026-11-29 (07:00 +08). The lead also wakes and answers that day, so the day counts
	// two active sessions.
	subWake := appendUsageMessage(t, f, f.session, storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE, 0)
	subTurn := appendUsageMessage(t, f, f.session, storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL, 200)
	subDraft := appendUsageMessage(t, f, f.session, storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL,
		storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL, 50)
	leadWakeNextDay := appendUsageMessage(t, f, f.lead, storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE, 0)
	leadTurnNextDay := appendUsageMessage(t, f, f.lead, storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL, 10)
	for _, message := range []*store.QualityAgentTranscriptMessage{subWake, subTurn, subDraft, leadWakeNextDay, leadTurnNextDay} {
		setUsageMessageTime(t, f, message.ID, time.Date(2026, 11, 28, 23, 0, 0, 0, time.UTC))
	}

	rows, err := f.env.store.SumQualityAgentTokensByDay(f.ctx, f.env.workspaceID, f.agent.ID,
		time.Date(2026, 11, 28, 0, 0, 0, 0, location), time.Date(2026, 11, 30, 0, 0, 0, 0, location), "Asia/Shanghai")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	byDate := map[string]*store.QualityAgentUsageDayRow{}
	for _, row := range rows {
		byDate[row.Date] = row
	}
	require.Equal(t, int64(100), byDate["2026-11-28"].TotalTokens)
	require.Equal(t, int64(0), byDate["2026-11-28"].SubagentTokens)
	require.Equal(t, int32(1), byDate["2026-11-28"].Wakes)
	require.Equal(t, int32(1), byDate["2026-11-28"].ActiveSessions)
	require.Equal(t, int64(260), byDate["2026-11-29"].TotalTokens)
	require.Equal(t, int64(250), byDate["2026-11-29"].SubagentTokens, "the drafting tool row is subagent spend")
	require.Equal(t, int32(2), byDate["2026-11-29"].Wakes)
	require.Equal(t, int32(2), byDate["2026-11-29"].ActiveSessions,
		"the pre-aggregation counts one session-day per session, like the old DISTINCT")
}

// The session list pins the lead, ranks the rest by the day's spend, and reports that
// the limit cut a larger set. An archived session that spent today is counted rather
// than forgotten.
func TestQualityAgentUsageSessionsPinTheLeadAndKeepArchivedSpend(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	now := time.Now().UTC()
	second, err := f.env.store.CreateQualityAgentSession(f.ctx, &store.CreateQualityAgentSessionInput{
		WorkspaceID:     f.env.workspaceID,
		AgentID:         f.agent.ID,
		TargetGUID:      f.targetGUID + ";second",
		TargetType:      storepb.MetaType_TABLE,
		Mode:            storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_MONITOR,
		Role:            storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT,
		ParentSessionID: &f.lead.ID,
		SubagentName:    "second",
	})
	require.NoError(t, err)
	for _, testCase := range []struct {
		session *store.QualityAgentSessionMessage
		tokens  int32
	}{
		{f.lead, 10},
		{f.session, 100},
		{second, 50},
	} {
		message := appendUsageMessage(t, f, testCase.session,
			storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
			storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL, testCase.tokens)
		// Pin the rows to the captured `now` so the day bounds and the rows cannot
		// straddle UTC midnight between the appends and the query.
		setUsageMessageTime(t, f, message.ID, now)
	}
	// Archiving the second session keeps its spend in the list: the day happened.
	_, err = f.env.store.GetDB().ExecContext(f.ctx,
		`UPDATE quality_agent_session SET archived_at = NOW() WHERE id = $1`, second.ID)
	require.NoError(t, err)

	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	rows, truncated, err := f.env.store.ListQualityAgentUsageSessions(f.ctx, f.env.workspaceID, f.agent.ID,
		from, to, now, 2)
	require.NoError(t, err)
	require.True(t, truncated)
	require.Len(t, rows, 2)
	require.Equal(t, storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD, rows[0].Session.Role,
		"the lead is pinned even when its spend is the smallest")
	require.Equal(t, int64(100), rows[1].TodayTokens)

	rows, truncated, err = f.env.store.ListQualityAgentUsageSessions(f.ctx, f.env.workspaceID, f.agent.ID,
		from, to, now, 10)
	require.NoError(t, err)
	require.False(t, truncated)
	require.Len(t, rows, 3)
	var archived *store.QualityAgentUsageSessionRow
	for _, row := range rows {
		if row.Session.ID == second.ID {
			archived = row
		}
	}
	require.NotNil(t, archived)
	require.Equal(t, int64(50), archived.TodayTokens)
}

// A live lease is running; a blocked session without a lease is parked. A blocked
// session that is currently leased is retrying inside its window, not parked.
func TestQualityAgentUsageCountsRunningAndParkedSessions(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	now := time.Now().UTC()
	lease := now.Add(5 * time.Minute)
	_, err := f.env.store.GetDB().ExecContext(f.ctx,
		`UPDATE quality_agent_session SET lease_until = $1 WHERE id = $2`, lease, f.session.ID)
	require.NoError(t, err)
	_, err = f.env.store.GetDB().ExecContext(f.ctx,
		`UPDATE quality_agent_session SET state = $1, lease_until = NULL WHERE id = $2`,
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED), f.lead.ID)
	require.NoError(t, err)

	running, err := f.env.store.CountQualityAgentRunningSessions(f.ctx, f.env.workspaceID, f.agent.ID, now)
	require.NoError(t, err)
	require.Equal(t, int32(1), running)
	parked, err := f.env.store.CountQualityAgentParkedSessions(f.ctx, f.env.workspaceID, f.agent.ID, now)
	require.NoError(t, err)
	require.Equal(t, int32(1), parked)

	// The lead is leased again, so it is retrying and no longer parked.
	_, err = f.env.store.GetDB().ExecContext(f.ctx,
		`UPDATE quality_agent_session SET lease_until = $1 WHERE id = $2`, lease, f.lead.ID)
	require.NoError(t, err)
	parked, err = f.env.store.CountQualityAgentParkedSessions(f.ctx, f.env.workspaceID, f.agent.ID, now)
	require.NoError(t, err)
	require.Equal(t, int32(0), parked)
	running, err = f.env.store.CountQualityAgentRunningSessions(f.ctx, f.env.workspaceID, f.agent.ID, now)
	require.NoError(t, err)
	require.Equal(t, int32(2), running)
}

// A drafting call recorded on a tool row is the agent's model spend, so the
// workspace sum the runner enforces the monthly limit against must include it.
// This is the regression the fixed ledger exists for: before the fix, drafting
// escaped the budget read.
func TestQualityAgentUsageDraftingSpendCountsTowardTheTokenBudget(t *testing.T) {
	f := newDraftAgent(t)
	now := time.Now().UTC()
	since := now.Add(-time.Hour)
	before, err := f.env.store.SumQualityAgentWorkspaceTokensSince(f.ctx, f.env.workspaceID, since)
	require.NoError(t, err)
	turn := appendUsageMessage(t, f, f.session,
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL, 100)
	drafting := appendUsageMessage(t, f, f.session,
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL,
		storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL, 50)
	for _, message := range []*store.QualityAgentTranscriptMessage{turn, drafting} {
		setUsageMessageTime(t, f, message.ID, now)
	}

	after, err := f.env.store.SumQualityAgentWorkspaceTokensSince(f.ctx, f.env.workspaceID, since)
	require.NoError(t, err)
	require.Equal(t, int64(150), after-before, "the drafting tool row is part of the workspace spend")
}

// A relayed agent message makes the lead due after the coalescing delay while a
// message to a target wakes it at once. The debounce lives in the delivery call site,
// not only in the SQL text the unit test pins, and an owner's own message takes a
// different path that must stay immediate.
func TestQualityAgentDeliveryCoalescesOnlyTheLeadWake(t *testing.T) {
	t.Parallel()

	f := newDraftAgent(t)
	future := time.Now().UTC().Add(time.Hour)
	for _, session := range []*store.QualityAgentSessionMessage{f.lead, f.session} {
		_, err := f.env.store.GetDB().ExecContext(f.ctx,
			`UPDATE quality_agent_session SET next_wake_at = $2 WHERE id = $1`, session.ID, future)
		require.NoError(t, err)
	}
	deliver := func(session *store.QualityAgentSessionMessage, key string) {
		_, err := f.env.store.DeliverQualityAgentMessage(f.ctx, session, &store.QualityAgentTranscriptMessage{
			SessionID:      session.ID,
			WorkspaceID:    session.WorkspaceID,
			Wake:           session.WakeCount + 1,
			Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
			Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
			Content:        "Agent peer sent a message:\nrelayed",
			Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT,
			Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
			IdempotencyKey: key,
		})
		require.NoError(t, err)
	}

	deliver(f.lead, "it-coalesce-lead")
	lead, err := f.env.store.GetQualityAgentConversation(f.ctx, f.agent.ID)
	require.NoError(t, err)
	require.NotNil(t, lead.NextWakeAt)
	require.WithinDuration(t, time.Now().UTC().Add(time.Minute), *lead.NextWakeAt, 5*time.Second,
		"a relayed message debounces the lead instead of waking it at once")

	deliver(f.session, "it-coalesce-target")
	target, err := f.env.store.GetQualityAgentSession(f.ctx, f.session.ResourceID)
	require.NoError(t, err)
	require.NotNil(t, target.NextWakeAt)
	require.WithinDuration(t, time.Now().UTC(), *target.NextWakeAt, 5*time.Second,
		"a target wakes at once")
}

// A SYSTEM report is reclaimed only when neither a patrol row nor a message
// references it: that is the crash window between the patrol runner creating the
// artifact and linking it. A linked patrol artifact, a saved (USER) report and a
// system report a message delivers all survive.
func TestUndeliveredSystemReportsAreReclaimedButReferencedOnesSurvive(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	db := testEnv.Store.GetDB()
	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)

	createReport := func(source string, title string) *store.ReportMessage {
		t.Helper()
		content := []byte("# " + title + "\n")
		resourceID, err := common.RandomString(12)
		require.NoError(t, err)
		sum := sha256.Sum256(content)
		row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
			ResourceID:     resourceID,
			WorkspaceID:    workspaceID,
			Source:         source,
			Title:          title,
			ContentType:    "text/markdown",
			SizeBytes:      int64(len(content)),
			SHA256:         sum[:],
			BlobStore:      filestore.BackendPostgres,
			BlobKey:        resourceID,
			IdempotencyKey: "it-system-reclaim:" + resourceID,
		})
		require.NoError(t, err)
		require.True(t, created)
		require.NoError(t, testEnv.Store.PutFileBlob(ctx, resourceID, content))
		require.NoError(t, testEnv.Store.MarkReportReady(ctx, row.ID))
		// The reclaimer's cutoff is "older than a day"; the row must be older so a
		// report another parallel test is still using can never be a candidate.
		_, err = db.ExecContext(ctx, `UPDATE report SET created_at = NOW() - INTERVAL '48 hours' WHERE id = $1`, row.ID)
		require.NoError(t, err)
		t.Cleanup(func() {
			cleanupCtx := context.Background()
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM report WHERE id = $1`, row.ID)
			_ = testEnv.Store.DeleteFileBlob(cleanupCtx, resourceID)
		})
		return row
	}

	orphan := createReport(store.ReportSourceSystem, "Orphan patrol artifact")
	linked := createReport(store.ReportSourceSystem, "Linked patrol artifact")
	saved := createReport(store.ReportSourceUser, "Saved by a person")

	suffix, err := common.RandomString(8)
	require.NoError(t, err)
	agent, err := testEnv.Store.CreateQualityAgent(ctx, "it-reclaim-"+suffix, "Reclaim agent", "", nil)
	require.NoError(t, err)
	periodKey := "it-reclaim-" + suffix
	generatedAt := time.Now().Add(-24 * time.Hour)
	patrol, created, err := testEnv.Store.CreateQualityAgentReport(ctx, &store.QualityAgentReportMessage{
		WorkspaceID: workspaceID, AgentID: agent.ID, PeriodKey: periodKey,
		PeriodStart: time.Now().Add(-25 * time.Hour), PeriodEnd: time.Now().Add(-24 * time.Hour),
		Scope: []string{}, GeneratedAt: &generatedAt,
		BodyMarkdown: "# Patrol",
	})
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, testEnv.Store.SetQualityAgentReportReportID(ctx, patrol.ID, linked.ResourceID))
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM quality_agent_report WHERE id = $1`, patrol.ID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM quality_agent WHERE id = $1`, agent.ID)
	})

	deleted, err := testEnv.Store.DeleteUndeliveredSystemReports(ctx, time.Now().Add(-24*time.Hour), 100)
	require.NoError(t, err)
	require.Equal(t, int64(1), deleted, "only the unreferenced SYSTEM artifact is reclaimed")

	for _, test := range []struct {
		name     string
		row      *store.ReportMessage
		survives bool
	}{
		{"orphan artifact", orphan, false},
		{"artifact a patrol row links", linked, true},
		{"report a person saved", saved, true},
	} {
		read, err := testEnv.Store.GetReportByID(ctx, test.row.ID)
		require.NoError(t, err)
		if test.survives {
			require.NotNil(t, read, "%s must survive", test.name)
		} else {
			require.Nil(t, read, "%s must be reclaimed", test.name)
		}
	}
}

// The write side of the group guard: a grant or policy binding that names a
// group that does not exist is refused instead of stored. The store locks the
// group row for the duration of the write, so a concurrent delete serializes
// with it (the delete path's own lock test covers the blocking half).
func TestGroupBindingWritesRefuseADeletedGroup(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	missing := fmt.Sprintf("it-missing-group-%d@example.com", time.Now().UnixNano())

	_, err := testEnv.Store.CreateIamGrant(ctx, &store.IamGrantMessage{
		ResourceType: "database",
		ResourceID:   "it-missing-db",
		Role:         "roles/it-missing",
		Member:       "groups/" + missing,
	})
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err), "a grant cannot name a group that does not exist")

	current, err := testEnv.Store.GetWorkspaceIamPolicy(ctx)
	require.NoError(t, err)
	require.NotNil(t, current.Policy)
	policy, ok := proto.Clone(current.Policy).(*storepb.IamPolicy)
	require.True(t, ok, "the stored policy clones to its own type")
	policy.Bindings = append(policy.Bindings, &storepb.Binding{
		Role:    common.FormatRole(common.WorkspaceMember),
		Members: []string{"groups/" + missing},
	})
	_, err = testEnv.Store.SetWorkspaceIamPolicy(ctx, policy, current.Etag)
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err), "a policy binding cannot name a group that does not exist")

	// The refused write changed nothing.
	after, err := testEnv.Store.GetWorkspaceIamPolicy(ctx)
	require.NoError(t, err)
	require.True(t, proto.Equal(current.Policy, after.Policy), "a refused policy write leaves the stored policy untouched")
}

// The policy side of the guarded group delete: a group a workspace policy binds
// blocks the delete and the guard names the policy. Restoring the policy lets the
// same delete succeed, which proves the refusal came from the binding and not
// from something the test left behind.
func TestGroupDeleteGuardReportsAWorkspacePolicyBinding(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	email := fmt.Sprintf("it-guard-policy-%d@example.com", time.Now().UnixNano())
	member := "groups/" + email
	_, err := testEnv.Store.CreateGroup(ctx, &store.GroupMessage{
		Email: email, Title: "Policy-guarded group", Payload: &storepb.GroupPayload{},
	})
	require.NoError(t, err)

	current, err := testEnv.Store.GetWorkspaceIamPolicy(ctx)
	require.NoError(t, err)
	require.NotNil(t, current.Policy)
	policy, ok := proto.Clone(current.Policy).(*storepb.IamPolicy)
	require.True(t, ok, "the stored policy clones to its own type")
	policy.Bindings = append(policy.Bindings, &storepb.Binding{
		Role:    common.FormatRole(common.WorkspaceMember),
		Members: []string{member},
	})
	_, err = testEnv.Store.SetWorkspaceIamPolicy(ctx, policy, current.Etag)
	require.NoError(t, err)
	restorePolicy := func() {
		latest, getErr := testEnv.Store.GetWorkspaceIamPolicy(context.Background())
		if getErr != nil {
			t.Logf("cleanup: failed to read the workspace policy: %v", getErr)
			return
		}
		if _, setErr := testEnv.Store.SetWorkspaceIamPolicy(context.Background(), current.Policy, latest.Etag); setErr != nil {
			t.Logf("cleanup: failed to restore the workspace policy: %v", setErr)
		}
	}
	t.Cleanup(restorePolicy)

	deleted, guard, err := testEnv.Store.DeleteGroupGuarded(ctx, email)
	require.NoError(t, err)
	require.False(t, deleted, "a group a workspace policy binds is not deletable")
	require.Contains(t, guard.PolicyNames, "the workspace IAM policy",
		"the guard names the policy that still binds the group")
	group, err := testEnv.Store.GetGroup(ctx, email)
	require.NoError(t, err)
	require.NotNil(t, group, "a refused delete leaves the group in place")

	restorePolicy()
	deleted, guard, err = testEnv.Store.DeleteGroupGuarded(ctx, email)
	require.NoError(t, err)
	require.True(t, deleted, "the group is deletable once the binding is gone")
	require.Empty(t, guard.PolicyNames)
}

// The notification-route side of the guarded group delete: a route whose audience
// filter names the group blocks the delete, the guard names the route, and the
// route write itself refuses a group that does not exist.
func TestGroupDeleteGuardReportsANotificationRoute(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	email := fmt.Sprintf("it-guard-route-%d@example.com", time.Now().UnixNano())
	_, err := testEnv.Store.CreateGroup(ctx, &store.GroupMessage{
		Email: email, Title: "Route-guarded group", Payload: &storepb.GroupPayload{},
	})
	require.NoError(t, err)

	route, err := testEnv.Store.CreateNotificationRoute(ctx, &store.CreateNotificationRouteMessage{
		Payload: &storepb.NotificationRoute{Match: &storepb.NotificationRouteMatch{Groups: []string{email}}},
	})
	require.NoError(t, err)
	require.NotEmpty(t, route.ResourceID)
	t.Cleanup(func() {
		_ = testEnv.Store.DeleteNotificationRoute(context.Background(), route.ResourceID)
	})

	deleted, guard, err := testEnv.Store.DeleteGroupGuarded(ctx, email)
	require.NoError(t, err)
	require.False(t, deleted, "a group a notification route selects is not deletable")
	require.Equal(t, []string{route.ResourceID}, guard.RouteNames,
		"the guard names the route that still selects the group")

	require.NoError(t, testEnv.Store.DeleteNotificationRoute(ctx, route.ResourceID))
	deleted, guard, err = testEnv.Store.DeleteGroupGuarded(ctx, email)
	require.NoError(t, err)
	require.True(t, deleted, "the group is deletable once the route is gone")
	require.Empty(t, guard.RouteNames)

	// A route write that names a group that does not exist is refused instead of
	// stored, and the store reports it as invalid input.
	_, err = testEnv.Store.CreateNotificationRoute(ctx, &store.CreateNotificationRouteMessage{
		Payload: &storepb.NotificationRoute{Match: &storepb.NotificationRouteMatch{Groups: []string{email}}},
	})
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err),
		"a route cannot select a group that does not exist")
}

// The legacy patrol backfill adopts the patrol runner's artifact instead of
// writing a second report: both producers use report.PatrolReportIdempotencyKey,
// so the component's Create finds the existing SYSTEM report for that key and the
// row is linked to it. The maintenance unit test covers the pass wiring; this case
// drives the shared key through the real component and store, and proves a second
// pass changes nothing. The row this test starts from is the crash window the key
// exists for: the artifact was written, the link was not.
func TestPatrolBackfillAdoptsTheRunnersArtifact(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	db := testEnv.Store.GetDB()
	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)

	agent, err := testEnv.Store.CreateQualityAgent(ctx,
		fmt.Sprintf("itpatrol%09d", time.Now().UnixNano()%1_000_000_000), "Patrol agent", "", nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM quality_agent_report WHERE agent_id = $1`, agent.ID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM report WHERE agent_id = $1`, agent.ID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM quality_agent WHERE id = $1`, agent.ID)
	})

	periodKey := fmt.Sprintf("itpatrol-%d", time.Now().UnixNano())
	generatedAt := time.Now().UTC()
	patrol, created, err := testEnv.Store.CreateQualityAgentReport(ctx, &store.QualityAgentReportMessage{
		WorkspaceID:  workspaceID,
		AgentID:      agent.ID,
		PeriodKey:    periodKey,
		PeriodStart:  generatedAt.Add(-24 * time.Hour),
		PeriodEnd:    generatedAt,
		Scope:        []string{},
		GeneratedAt:  &generatedAt,
		BodyMarkdown: "# Patrol\n\nthe same report the artifact holds\n",
	})
	require.NoError(t, err)
	require.True(t, created)

	registry := filestore.NewRegistry(map[string]filestore.Store{
		filestore.BackendPostgres: filestore.NewPostgres(testEnv.Store),
	})
	service := reportcomponent.NewService(testEnv.Store, registry)
	key := reportcomponent.PatrolReportIdempotencyKey(patrol.ResourceID)
	backfillInput := func() *reportcomponent.CreateInput {
		return &reportcomponent.CreateInput{
			WorkspaceID:    workspaceID,
			AgentID:        agent.ID,
			Source:         reportcomponent.SourceSystem,
			Title:          "Quality patrol report " + periodKey,
			ContentType:    "text/markdown",
			Content:        []byte("# Patrol\n\nthe same report the artifact holds\n"),
			PeriodStart:    &patrol.PeriodStart,
			PeriodEnd:      &patrol.PeriodEnd,
			IdempotencyKey: key,
		}
	}
	artifact, created, err := service.Create(ctx, backfillInput())
	require.NoError(t, err)
	require.True(t, created)

	// The patrol row still carries its markdown and no link, so the backfill would
	// pick it up; the Create sees the artifact already holding the key and adopts it.
	adopted, created, err := service.Create(ctx, backfillInput())
	require.NoError(t, err)
	require.False(t, created, "the second create adopts the artifact instead of writing another")
	require.Equal(t, artifact.ResourceID, adopted.ResourceID)

	var live int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM report
		WHERE idempotency_key = $1 AND source = 'SYSTEM' AND deleted_at IS NULL`, key).Scan(&live))
	require.Equal(t, 1, live, "one key, one live artifact")

	require.NoError(t, testEnv.Store.SetQualityAgentReportReportID(ctx, patrol.ID, artifact.ResourceID))
	linked, err := testEnv.Store.GetQualityAgentReportByPeriod(ctx, agent.ID, periodKey)
	require.NoError(t, err)
	require.NotZero(t, linked.ReportID, "the backfill links the row to the adopted artifact")
	require.Equal(t, artifact.ID, linked.ReportID)

	// A second pass finds no legacy row for this report and the adopted Create stays
	// a no-op: the key never grows a duplicate.
	legacy, err := testEnv.Store.ListLegacyQualityAgentReports(ctx, 100)
	require.NoError(t, err)
	for _, row := range legacy {
		require.NotEqual(t, patrol.ID, row.ID, "a linked patrol row is not legacy")
	}
	_, created, err = service.Create(ctx, backfillInput())
	require.NoError(t, err)
	require.False(t, created)
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM report
		WHERE idempotency_key = $1 AND source = 'SYSTEM'`, key).Scan(&live))
	require.Equal(t, 1, live)

	// The agent page projects the linked artifact, resolved for the whole page in
	// one read; a tombstoned artifact resolves to no link rather than one that
	// answers NotFound.
	httpClient := &http.Client{Timeout: 30 * time.Second}
	qualityAgentClient := v1connect.NewDataQualityServiceClient(httpClient, testEnv.BaseURL)
	page := func() *v1pb.QualityAgentReport {
		t.Helper()
		response, err := qualityAgentClient.ListQualityAgentReports(ctx, withToken(testEnv.AdminToken(),
			&v1pb.ListQualityAgentReportsRequest{
				Parent: common.FormatWorkspace(workspaceID) + "/qualityAgents/" + agent.ResourceID,
			}))
		require.NoError(t, err)
		require.Len(t, response.Msg.GetQualityAgentReports(), 1)
		return response.Msg.GetQualityAgentReports()[0]
	}
	require.Equal(t, common.FormatReport(workspaceID, artifact.ResourceID), page().GetReport(),
		"the patrol row links the artifact it adopted")
	require.NoError(t, testEnv.Store.SoftDeleteReport(ctx, artifact.ID, time.Now().UTC()))
	require.Empty(t, page().GetReport(), "a tombstoned artifact is not projected as a link")
}

// A retried create that finds its row still PENDING (a crashed two-phase write)
// finishes the byte write instead of returning an unreadable report. The
// idempotent lookup and the concurrent-insert race share one completion path, so
// this case covers that path end to end through the real component and store.
func TestReportCreateFinishesAPendingRetry(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	content := []byte("# Pending retry\n\none fact\n")
	sum := sha256.Sum256(content)
	key := "it-pending-retry:" + resourceID
	row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:       resourceID,
		WorkspaceID:      workspaceID,
		OwnerPrincipalID: 1,
		Source:           store.ReportSourceSystem,
		Title:            "Pending retry",
		ContentType:      "text/markdown",
		SizeBytes:        int64(len(content)),
		SHA256:           sum[:],
		BlobStore:        filestore.BackendPostgres,
		BlobKey:          resourceID,
		IdempotencyKey:   key,
	})
	require.NoError(t, err)
	require.True(t, created)
	require.Nil(t, row.ReadyAt, "the row starts PENDING")
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM report WHERE id = $1`, row.ID)
		_ = testEnv.Store.DeleteFileBlob(cleanupCtx, resourceID)
	})

	registry := filestore.NewRegistry(map[string]filestore.Store{
		filestore.BackendPostgres: filestore.NewPostgres(testEnv.Store),
	})
	service := reportcomponent.NewService(testEnv.Store, registry)
	finished, created, err := service.Create(ctx, &reportcomponent.CreateInput{
		WorkspaceID:          workspaceID,
		OwnerPrincipalID:     1,
		CreatedByPrincipalID: 1,
		Source:               reportcomponent.SourceSystem,
		Title:                "Pending retry",
		ContentType:          "text/markdown",
		Content:              content,
		IdempotencyKey:       key,
	})
	require.NoError(t, err)
	require.False(t, created, "the retry adopts its own pending row")
	require.Equal(t, row.ID, finished.ID)
	require.NotNil(t, finished.ReadyAt, "the retry finishes the two-phase write")

	ready, err := testEnv.Store.GetReportByID(ctx, row.ID)
	require.NoError(t, err)
	require.NotNil(t, ready.ReadyAt, "the stored row is READY, so every read can open it")
	stored, err := testEnv.Store.GetFileBlob(ctx, resourceID)
	require.NoError(t, err)
	require.Equal(t, content, stored)
}
