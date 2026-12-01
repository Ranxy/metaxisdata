package agentrunner

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentcapability"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentpolicy"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The adoption gate reaches the model as configuration, not as folklore: the
// eligible types, the confidence floor, the daily ceiling and the critical switch
// are all rendered, and so is the consequence of drafting outside them, which a
// wake otherwise learns only by watching an adoption be skipped.
func TestAdoptionPolicySectionRendersTheConfiguredGate(t *testing.T) {
	t.Parallel()

	agent := capabilityTestAgent(agentcapability.Suggest, agentcapability.Adopt)
	section := adoptionPolicySection(agent, conversationProduct)
	require.Contains(t, section, "mode ACTIVE")
	require.Contains(t, section, "eligible check types: NULL_PERCENT")
	require.Contains(t, section, "minimum model confidence: 0.70")
	require.Contains(t, section, "daily ceiling: 20")
	require.Contains(t, section, "critical assets: not allowed")
	require.Contains(t, section, "waits for a person")

	// The defaults are stated as numbers, because the model reasons about them.
	agent.AdoptionRuleTypes = nil
	agent.AdoptionConfidenceThreshold = 0
	agent.AdoptionMaxPerDay = 0
	agent.AdoptionAllowCritical = true
	section = adoptionPolicySection(agent, conversationProduct)
	require.Contains(t, section, "the default low-risk check types")
	require.Contains(t, section, "minimum model confidence: 0.70")
	require.Contains(t, section, "daily ceiling: 10")
	require.Contains(t, section, "critical assets: allowed")

	// An agent that cannot adopt is told so instead of being shown a policy it
	// cannot use.
	require.Contains(t, adoptionPolicySection(capabilityTestAgent(agentcapability.Suggest), conversationProduct), "Adoption is unavailable")
}

// A monitoring wake must be told what a blocker is not. It once read "escalate a blocker instead of
// guessing", judged a persistent FAIL a blocker, and invented a case id out of the execution it had
// — while the issue ledger had already reported that failure to the owner. The boundary belongs to
// the base prompt, not to an optional capability: an agent with only suggest and adopt made the
// same mistake when the sentence lived in patrol.
func TestBasePromptSaysAFailingCheckIsNotAWorkItem(t *testing.T) {
	t.Parallel()

	base := monitorSpec().Prompt.Render()
	require.Contains(t, base, "A failing check is a finding, not a work item")
	require.Contains(t, base, "issue ledger")
	require.Contains(t, base, "list_issues")
	// The citation number is the anchor: the model writes #<number>, and the app,
	// not the model, builds the link. A check, a run and a draft work the same way.
	require.Contains(t, base, "#<number>")
	require.Contains(t, base, "tool result that names one carries its number")
	require.Contains(t, base, "do not write a link or a resource name")
	require.Contains(t, base, "app turns that into a link")
	require.Contains(t, base, "preview shows the check title and target")
	require.Contains(t, base, "never invent one")
	require.Contains(t, base, "not the digits in its resource name")
	require.Contains(t, base, "A table cell or a list item is prose too")
	require.Contains(t, base, "never a bare number, a bare id or a resource name")
	require.Contains(t, base, "A WARN keeps an existing FAIL issue alive but opens none")
	require.Contains(t, base, "An empty target is a fact, not a case")
}

// The lead is the only surface the owner talks to, so it must know the same boundary and must not
// invent a UI action the product does not have.
func TestLeadPromptStatesTheWorkItemBoundary(t *testing.T) {
	t.Parallel()

	base := conversationProduct.Prompt.Render()
	require.Contains(t, base, "A failing check is a finding, not a work item")
	require.Contains(t, base, "list_issues")
	require.Contains(t, base, "#<number>")
	require.Contains(t, base, "tool results that name")
	require.Contains(t, base, "app turns it into a link with a preview")
	require.Contains(t, base, "never invent one")
	require.Contains(t, base, "not the digits in its resource name")
	require.Contains(t, base, "Do not write a link or a")
	require.Contains(t, base, "resource name yourself")
	require.Contains(t, base, "you cannot create one and neither can")
	require.Contains(t, base, "A WARN alone opens no")
	require.Contains(t, base, "opened automatically")
	require.Contains(t, base, "A table cell or a list item is prose too")
	require.Contains(t, base, "never a bare number, a bare id or a resource name")
	require.Contains(t, base, "Offer the owner only an action the product has")
}

// A fact is durable knowledge, not a wake log. The dev agent stored 188 "facts" averaging 500
// characters, one per wake, because both the tool and the wake wording invited a summary of the
// reasoning; the guidance now says what a fact is, without constraining what the tool accepts.
func TestFactRecordingIsGuidedNotConstrained(t *testing.T) {
	t.Parallel()

	var recordSpec toolSpec
	for _, spec := range triageSpec().Tools {
		if spec.name == "record_asset_fact" {
			recordSpec = spec
		}
	}
	require.Equal(t, "record_asset_fact", recordSpec.name, "the fact tool is on the triage product")
	require.Contains(t, recordSpec.description, "durable fact")
	require.Contains(t, recordSpec.description, "reasoning in your message")
	require.Contains(t, recordSpec.description, "Record nothing when a wake concluded nothing new")

	profile, ok := profileFor(agentcapability.Patrol)
	require.True(t, ok)
	sections := profile.Prompt(monitorSpec())
	require.Contains(t, sections[0].Text, "one durable sentence per fact")
}

// The wake prompt must show the key the tool accepts, not the internal dedupe key, and
// must not invite the model to reuse a question_key for a proposal or decision.
func TestOpenRequestBlockNamesTheStoredQuestionKey(t *testing.T) {
	t.Parallel()

	requests := []*store.QualityAgentRequestMessage{
		{
			ResourceID: "r1", Kind: store.QualityAgentRequestKindQuestion,
			Status: store.QualityAgentRequestStatusOpen, QuestionKey: "timeout",
			CaseResourceID: "c1", Question: "Raise the timeout?",
		},
		{
			ResourceID: "r2", Kind: store.QualityAgentRequestKindQuestion,
			Status: store.QualityAgentRequestStatusForwarded, CaseResourceID: "c1",
			Question: "Is the case settled?",
		},
		{
			ResourceID: "r3", Kind: store.QualityAgentRequestKindProposal,
			Status: store.QualityAgentRequestStatusOpen, Question: "Approve the change?",
		},
	}

	block := openRequestBlock(requests)
	require.Contains(t, block, "question_key=timeout (case c1)")
	require.Contains(t, block, "no question_key (case c1; omit question_key to retry)")
	require.Contains(t, block, "[FORWARDED]")
	require.NotContains(t, block, "r3", "a proposal does not accept a question_key")
}

// A no-case question must not be retried with a case: case is part of both the dedupe
// key and the fingerprint, so adding one would create a second request.
func TestOpenRequestBlockMarksQuestionsWithoutACase(t *testing.T) {
	t.Parallel()

	requests := []*store.QualityAgentRequestMessage{
		{
			ResourceID: "r1", Kind: store.QualityAgentRequestKindQuestion,
			Status: store.QualityAgentRequestStatusOpen, QuestionKey: "timeout",
			Question: "Raise the timeout?",
		},
		{
			ResourceID: "r2", Kind: store.QualityAgentRequestKindQuestion,
			Status:   store.QualityAgentRequestStatusOpen,
			Question: "Is the target healthy?",
		},
	}

	block := openRequestBlock(requests)
	require.Contains(t, block, "question_key=timeout (no case)")
	require.Contains(t, block, "no question_key (no case; omit question_key and the case, keep the wording)")
}

// An owner answer must reach the model with its ask and question ids. The old wake
// saw only the sentence and guessed from message order when two asks were open.
func TestPendingOwnerAnswerBlockNamesTheAskAndQuestion(t *testing.T) {
	t.Parallel()

	ask := &store.QualityAgentAskMessage{
		ResourceID:  "a1",
		WorkspaceID: "ws",
		Question:    "Keep the check?",
		Questions: []*storepb.QualityAgentAskQuestion{{
			Id:       "q1",
			Question: "Keep the check?",
			Options:  []*storepb.QualityAgentAskQuestionOption{{Label: "Keep it"}},
			Requests: []string{"workspaces/ws/qualityAgentRequests/r1"},
		}},
	}
	content, err := dataquality.BuildAnswerEnvelope(ask, []*storepb.QualityAgentAskAnswer{
		{Id: "q1", Selected: []string{"Keep it"}},
	}, []string{"workspaces/ws/qualityAgentRequests/r1"})
	require.NoError(t, err)

	block := pendingOwnerAnswerBlock([]*store.QualityAgentTranscriptMessage{{
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Intent:  storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
		ReplyTo: "workspaces/ws/qualityAgentAsks/a1",
		Content: content,
	}}, 5)
	require.Contains(t, block, "ask workspaces/ws/qualityAgentAsks/a1")
	require.Contains(t, block, "question q1")
	require.Contains(t, block, "Keep it")
	require.Contains(t, block, "requests: workspaces/ws/qualityAgentRequests/r1")
	require.Contains(t, block, "delivered to: workspaces/ws/qualityAgentRequests/r1")
}

func TestPendingOwnerAnswerBlockTruncatesALongCustomAnswer(t *testing.T) {
	t.Parallel()

	ask := &store.QualityAgentAskMessage{
		ResourceID:  "a1",
		WorkspaceID: "ws",
		Questions:   []*storepb.QualityAgentAskQuestion{{Id: "q1", Question: "Explain?"}},
	}
	custom := strings.Repeat("x", 1000)
	content, err := dataquality.BuildAnswerEnvelope(ask, []*storepb.QualityAgentAskAnswer{
		{Id: "q1", Custom: custom},
	}, nil)
	require.NoError(t, err)

	block := pendingOwnerAnswerBlock([]*store.QualityAgentTranscriptMessage{{
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Intent:  storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
		ReplyTo: "workspaces/ws/qualityAgentAsks/a1",
		Content: content,
	}}, 5)
	require.Contains(t, block, strings.Repeat("x", 300))
	require.NotContains(t, block, strings.Repeat("x", 301))
}

// A subagent's answer must name the request it settles; otherwise two open questions
// are indistinguishable in its inbox.
// A dismissed request is closed without an answer; the subagent must see that as a
// dismissal, not as an unreadable instruction that leaves it waiting.
func TestPendingAgentMessagesBlockRendersTheRequestDismissal(t *testing.T) {
	t.Parallel()

	ask := &store.QualityAgentAskMessage{ResourceID: "a1", WorkspaceID: "ws", Question: "Keep the check?"}
	request := &store.QualityAgentRequestMessage{ResourceID: "r1", WorkspaceID: "ws", Question: "Keep the check?"}
	content, err := dataquality.BuildRequestDismissedEnvelope(ask, request)
	require.NoError(t, err)

	block := pendingAgentMessagesBlock([]*store.QualityAgentTranscriptMessage{{
		Origin:     storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
		Intent:     storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_DISMISS,
		SenderName: "lead",
		Content:    content,
	}}, 5)
	require.Contains(t, block, "[DISMISSED] workspaces/ws/qualityAgentRequests/r1")
	require.Contains(t, block, "do not wait for an answer")
}

func TestPendingAgentMessagesBlockRendersTheRequestAnswer(t *testing.T) {
	t.Parallel()

	ask := &store.QualityAgentAskMessage{
		ResourceID:  "a1",
		WorkspaceID: "ws",
		Question:    "Keep the check?",
		Questions: []*storepb.QualityAgentAskQuestion{{
			Id:       "q1",
			Question: "Keep the check?",
			Options:  []*storepb.QualityAgentAskQuestionOption{{Label: "Keep it"}},
		}},
	}
	request := &store.QualityAgentRequestMessage{
		ResourceID:  "r1",
		WorkspaceID: "ws",
		Question:    "Keep the check?",
	}
	content, _, err := dataquality.BuildRequestAnswerEnvelope(ask, request, ask.Questions[0],
		&storepb.QualityAgentAskAnswer{Id: "q1", Selected: []string{"Keep it"}})
	require.NoError(t, err)

	block := pendingAgentMessagesBlock([]*store.QualityAgentTranscriptMessage{{
		Origin:     storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
		Intent:     storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
		SenderName: "lead",
		Content:    content,
	}}, 5)
	require.Contains(t, block, "workspaces/ws/qualityAgentRequests/r1")
	require.Contains(t, block, "Keep it")
}

// The participation sentence is model-facing policy too: a repair-level delegation may
// pause a check whose own definition cannot run, not every check that failed to conclude
// (an empty target or a missing baseline is refused by DecideControl).
func TestRepairParticipationDoesNotPromiseEveryNonVerdictPause(t *testing.T) {
	t.Parallel()

	text := participationBlock(agentpolicy.ParticipationRepair)
	require.Contains(t, text, "pause one whose own definition cannot run")
	require.NotContains(t, text, "pause one that cannot conclude")
}

// The owner conversation is a mailbox, not a live feed: an owner message is the
// terminal act of a settled investigation, not a narration of the current wake. The
// dev agent published a conclusion, then a correction, then a narrower correction on
// consecutive wakes because nothing in the prompt made publication final.
func TestLeadPromptMakesOwnerUpdatesSettledPublications(t *testing.T) {
	t.Parallel()

	base := conversationProduct.Prompt.Render()
	for _, want := range []string{
		"The owner conversation is a mailbox, not a live log",
		"every claim is backed by a tool",
		"result you read in this wake",
		"Never send an interim state",
		"A finding still under investigation produces no owner message",
		"One investigation produces one message",
		"would itself need a correction",
		"Your last owner chat message starts a ten-minute window",
		"An ask is not delayed by the window",
		"You do not open investigations",
		"A wake may write at most one owner update",
	} {
		require.Contains(t, base, want)
	}
}

// An event wake once instructed the lead to "tell the owner what matters", which made
// every batch of events a publication. The wake now asks for a decision or a settled
// fact and says silence is the default while a finding is investigated.
func TestEventWakeDoesNotAskTheLeadToReportEveryEvent(t *testing.T) {
	t.Parallel()

	pending := []*store.QualityAgentTranscriptMessage{{
		Role:    storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_EVENT,
		Content: "qualityExecutions/1 failed",
	}}
	text := wakePrompt(leadTestSession(), 7, pending, nil, nil, nil, agentpolicy.ParticipationRepair, time.Unix(10_000, 0))
	require.Contains(t, text, "An event you are still investigating produces no owner message")
	require.NotContains(t, text, "tell the owner what matters")
}

// A wake that consumed a deferred publication must be told whether it may publish:
// before the due instant it is withheld, at it the update is due. Otherwise an
// intervening wake either publishes too early or the scheduled wake never sends it.
func TestDeferredOwnerUpdateWakeTellsTheModelWhenToPublish(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	due := now.Add(5 * time.Minute)
	pending := []*store.QualityAgentTranscriptMessage{{
		Role:   storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin: storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_NOTICE,
		IdempotencyKey: fmt.Sprintf("%s%d:%s", store.QualityAgentDeferredOwnerUpdateKeyPrefix,
			2, due.UTC().Format(time.RFC3339)),
		Content: "[deferred owner update] the window opens",
	}}

	early := wakePrompt(leadTestSession(), 9, pending, nil, nil, nil, agentpolicy.ParticipationRepair, now)
	require.Contains(t, early, "withheld until "+due.UTC().Format(time.RFC3339))
	require.Contains(t, early, "do not publish it in this wake")
	require.NotContains(t, early, "A settled owner update is due")

	atDue := wakePrompt(leadTestSession(), 10, pending, nil, nil, nil, agentpolicy.ParticipationRepair, due)
	require.Contains(t, atDue, "A settled owner update is due")
	require.Contains(t, atDue, "publish it with reply_owner")
}

// A subagent's report is evidence for the lead, not a reason to publish one.
func TestSubagentWakeDoesNotTreatAReportAsAPublication(t *testing.T) {
	t.Parallel()

	pending := []*store.QualityAgentTranscriptMessage{{
		Role:    storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
		Content: "Agent orders sent a message: done",
	}}
	text := wakePrompt(leadTestSession(), 8, pending, nil, nil, nil, agentpolicy.ParticipationRepair, time.Unix(10_000, 0))
	require.Contains(t, text, "A subagent report is not by itself a reason to message the owner")
}
