package agentrunner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/llm"
	"github.com/Ranxy/metaxisdata/backend/component/tools/quality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// A triage wake without a model is an analysis that cannot be faked: it parks for a
// person instead of running the deterministic survey.
func TestTriageWakeWithoutAModelParksTheSession(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	session := testSession()
	session.Mode = storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_TRIAGE
	engine := NewEngine(stores)
	engine.now = func() time.Time { return time.Unix(10_000, 0).UTC() }

	outcome, err := engine.Wake(context.Background(), session, Options{})
	require.NoError(t, err)
	require.False(t, outcome.TriageComplete)
	require.True(t, outcome.Blocked)
	require.Equal(t, "needs-human", outcome.BlockedCode)
	require.Contains(t, outcome.BlockedReason, "needs a model")
	require.Nil(t, outcome.NextWakeAt)
	require.Empty(t, stores.memoryInputs)
}

func TestGetTableContextToolReadsTheReader(t *testing.T) {
	t.Parallel()

	engine := NewEngine(newFakeStore())
	engine.tableContext = fakeTableContextReader{}
	result, err := engine.executeTool(context.Background(), testSession(), nil, "get_table_context", "{}", &wakeControl{}, "")
	require.NoError(t, err)
	require.Contains(t, result, `"object":"orders"`)
	require.Contains(t, result, `"downstreamConsumers":3`)
	require.Contains(t, result, `"enumValues":["draft","published"]`)
	// The drafting guidance points at this field, so it must reach the model with
	// the spelling the tool description promises.
	require.Contains(t, result, `"allowedRuleTypes":["ROW_COUNT","ROW_COUNT_CHANGE"]`)
}

func TestDraftChecksToolBoundsColumnsAndNamesItsDrafts(t *testing.T) {
	t.Parallel()

	var gotColumns []string
	var gotIntent string
	engine := NewEngine(newFakeStore())
	engine.draftChecks = func(_ context.Context, _ string, _ storepb.MetaType, columns []string, intent string, _ int32) ([]DraftedCheck, []dataquality.DraftRejection, *storepb.QualitySuggestionQueueSummary, *llm.Usage, error) {
		gotColumns = columns
		gotIntent = intent
		return []DraftedCheck{
			{ID: "qualitySuggestions/draft-1", Title: "orders amount not null", RuleType: "NULL_RATE", Confidence: 0.8},
			{ID: "qualitySuggestions/draft-2", Title: "orders id unique", RuleType: "UNIQUE"},
		}, nil, nil, nil, nil
	}
	args := `{"intent":"watch order integrity","columns":["a","b","c","d","e","f","g","h","i","j"]}`
	result, err := engine.executeTool(context.Background(), testSession(), nil, "draft_checks", args, &wakeControl{}, "")
	require.NoError(t, err)
	require.Len(t, gotColumns, quality.MaxTriageDraftColumns)
	require.Equal(t, "watch order integrity", gotIntent)
	require.Contains(t, result, `"queued":2`)
	require.Contains(t, result, `"id":"qualitySuggestions/draft-1"`, "the model must be able to withdraw what it just queued")
	require.Contains(t, result, `"ruleType":"NULL_RATE"`)
	require.Contains(t, result, `"confidence":0.8`)
	require.Contains(t, result, "orders id unique")
	require.Contains(t, result, "withdraw_draft")
	require.NotContains(t, result, `"rejected"`)
}

// A draft that is not queued is explained to the model: a refused draft carries its
// reason so the intent can be corrected, and a valid draft skipped by the queue is
// counted so the model does not repeat it.
func TestDraftChecksToolExplainsUnqueuedDrafts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		draft DraftChecksFunc
		want  []string
	}{
		{
			name: "a refused draft carries its reason",
			draft: func(context.Context, string, storepb.MetaType, []string, string, int32) ([]DraftedCheck, []dataquality.DraftRejection, *storepb.QualitySuggestionQueueSummary, *llm.Usage, error) {
				return nil, []dataquality.DraftRejection{{
					Title:  "Status must be a declared enum label",
					Reason: `value "discontinued" is not a declared label of column "status"; valid labels: "active", "draft"`,
				}}, nil, nil, nil
			},
			want: []string{`"queued":0`, `"rejected"`, "Status must be a declared enum label", "valid labels"},
		},
		{
			name: "a valid draft skipped by the queue is counted",
			draft: func(context.Context, string, storepb.MetaType, []string, string, int32) ([]DraftedCheck, []dataquality.DraftRejection, *storepb.QualitySuggestionQueueSummary, *llm.Usage, error) {
				return nil, nil, &storepb.QualitySuggestionQueueSummary{
					SkippedExistingFact: 2,
					SkippedDecided:      1,
				}, nil, nil
			},
			want: []string{`"queued":0`, `"existingFact":2`, `"decided":1`},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			engine := NewEngine(newFakeStore())
			engine.draftChecks = test.draft
			result, err := engine.executeTool(context.Background(), testSession(), nil, "draft_checks", `{"intent":"check status"}`, &wakeControl{}, "")
			require.NoError(t, err)
			for _, want := range test.want {
				require.Contains(t, result, want)
			}
		})
	}
}

type fakeTableContextReader struct{}

func (fakeTableContextReader) ReadTableContext(context.Context, string, storepb.MetaType) (*TableContext, error) {
	return &TableContext{
		TargetGUID: "target-1",
		TargetType: "TABLE",
		Engine:     "MYSQL",
		Object:     "orders",
		Columns: []TableContextColumn{
			{Name: "id", Type: "int", Key: true},
			{Name: "amount", Type: "decimal", Nullable: true},
			{Name: "status", Type: "enum('draft','published')", EnumValues: []string{"draft", "published"}},
		},
		Downstream:       3,
		AllowedRuleTypes: []string{"ROW_COUNT", "ROW_COUNT_CHANGE"},
	}, nil
}

// withdraw_draft is the author's exit from the review queue. The wake must pass the
// agent principal and the draft the model named to the application layer; the tool
// body and the spec already keep the arguments, and this proves the dispatch branch.
func TestWithdrawDraftToolReachesTheApplicationLayer(t *testing.T) {
	t.Parallel()

	var gotPrincipal int32
	var gotDraft, gotReason string
	engine := NewEngine(newFakeStore())
	engine.withdraw = func(_ context.Context, principalID int32, draftResourceID, reason string) (quality.WithdrawOutcome, error) {
		gotPrincipal, gotDraft, gotReason = principalID, draftResourceID, reason
		return quality.WithdrawOutcome{DraftNumber: 87, Reason: reason, State: "WITHDRAWN"}, nil
	}
	result, err := engine.executeTool(context.Background(), testSession(), nil, "withdraw_draft",
		`{"draft":"qualitySuggestions/s1","reason":"the target is emptied nightly"}`, &wakeControl{}, "")
	require.NoError(t, err)
	require.Equal(t, int32(7), gotPrincipal)
	require.Equal(t, "qualitySuggestions/s1", gotDraft)
	require.Equal(t, "the target is emptied nightly", gotReason)
	require.Contains(t, result, `"state":"WITHDRAWN"`)
}

// A drafting call spends the agent's own model tokens even though it happens inside
// a tool. The usage is recorded on the tool's transcript row, which is the one ledger
// both the workspace monthly token limit and the usage report read.
func TestDraftChecksRecordsItsModelUsageOnTheToolRow(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.agent.Capabilities = []string{"suggest"}
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{content: "drafting", toolCalls: []llm.ToolCall{toolCall("call_1", "draft_checks", `{"intent":"watch order integrity"}`)}},
		{content: "done"},
	}), resolveToModel, nil)
	engine.draftChecks = func(context.Context, string, storepb.MetaType, []string, string, int32) ([]DraftedCheck, []dataquality.DraftRejection, *storepb.QualitySuggestionQueueSummary, *llm.Usage, error) {
		return nil, nil, nil, &llm.Usage{PromptTokens: 120, CompletionTokens: 10, TotalTokens: 130}, nil
	}

	_, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)

	var toolRow *store.QualityAgentTranscriptMessage
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL {
			toolRow = message
		}
	}
	require.NotNil(t, toolRow, "the tool result must be in the transcript")
	require.Equal(t, int32(130), toolRow.Tokens, "the drafting call's usage belongs on the tool row")

	// The ledger is the sum of every model call the wake made: two assistant turns
	// (110 each) and the drafting call (130).
	var total int64
	for _, message := range stores.messages {
		total += int64(message.Tokens)
	}
	require.Equal(t, int64(350), total)
}

// A drafting call that reports no usage (the provider did not count it) leaves the
// tool row at zero instead of inventing a number.
func TestDraftChecksWithoutReportedUsageLeavesTheToolRowEmpty(t *testing.T) {
	t.Parallel()

	control := &wakeControl{}
	engine := NewEngine(newFakeStore())
	engine.draftChecks = func(context.Context, string, storepb.MetaType, []string, string, int32) ([]DraftedCheck, []dataquality.DraftRejection, *storepb.QualitySuggestionQueueSummary, *llm.Usage, error) {
		return nil, nil, nil, nil, nil
	}
	_, err := engine.executeTool(context.Background(), testSession(), nil, "draft_checks",
		`{"intent":"check status"}`, control, "call-1")
	require.NoError(t, err)
	require.Nil(t, control.usageForTool("call-1"))
}

// A drafting call that fails after the provider answered still spent its tokens; the
// tool row keeps the usage so a failed draft cannot hide spend.
func TestDraftChecksRecordsUsageWhenTheCallFails(t *testing.T) {
	t.Parallel()

	control := &wakeControl{}
	engine := NewEngine(newFakeStore())
	engine.draftChecks = func(context.Context, string, storepb.MetaType, []string, string, int32) ([]DraftedCheck, []dataquality.DraftRejection, *storepb.QualitySuggestionQueueSummary, *llm.Usage, error) {
		return nil, nil, nil, &llm.Usage{PromptTokens: 40, CompletionTokens: 0, TotalTokens: 40},
			errors.New("the drafting pipeline refused the target")
	}
	_, err := engine.executeTool(context.Background(), testSession(), nil, "draft_checks",
		`{"intent":"check status"}`, control, "call-2")
	require.Error(t, err)
	require.Equal(t, int64(40), control.usageForTool("call-2").TotalTokens)
}

// A drafting call that fails after the provider answered still wrote its spend to the
// tool row, so a refused draft cannot hide it and the budget still sees it.
func TestDraftChecksFailureWritesUsageToTheToolRow(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.agent.Capabilities = []string{"suggest"}
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{content: "drafting", toolCalls: []llm.ToolCall{toolCall("call_fail", "draft_checks", `{"intent":"watch order integrity"}`)}},
		{content: "done"},
	}), resolveToModel, nil)
	engine.draftChecks = func(context.Context, string, storepb.MetaType, []string, string, int32) ([]DraftedCheck, []dataquality.DraftRejection, *storepb.QualitySuggestionQueueSummary, *llm.Usage, error) {
		return nil, nil, nil, &llm.Usage{PromptTokens: 40, TotalTokens: 40}, errors.New("the drafting pipeline refused the target")
	}

	_, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)

	var toolRow *store.QualityAgentTranscriptMessage
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL {
			toolRow = message
		}
	}
	require.NotNil(t, toolRow)
	require.Equal(t, int32(40), toolRow.Tokens)
	require.NotEmpty(t, toolRow.Error)
}

// A drafting call is a model call inside a tool; a wake whose workspace limit is
// already spent must refuse it before the drafting pipeline starts.
func TestDraftChecksDoesNotStartWhenTheWorkspaceTokenLimitIsSpent(t *testing.T) {
	t.Parallel()

	control := &wakeControl{beforeModelCall: func(context.Context) error {
		return dataquality.ErrWorkspaceTokenBudgetExhausted
	}}
	engine := NewEngine(newFakeStore())
	calls := 0
	engine.draftChecks = func(context.Context, string, storepb.MetaType, []string, string, int32) ([]DraftedCheck, []dataquality.DraftRejection, *storepb.QualitySuggestionQueueSummary, *llm.Usage, error) {
		calls++
		return nil, nil, nil, nil, nil
	}

	_, err := engine.executeTool(context.Background(), testSession(), nil, "draft_checks",
		`{"intent":"check status"}`, control, "call-1")
	require.ErrorIs(t, err, dataquality.ErrWorkspaceTokenBudgetExhausted)
	require.Zero(t, calls, "the drafting pipeline must not start after the guard refused")
	require.True(t, control.tokenBudgetExhausted)
}

// When a turn's own usage crosses the workspace limit, a drafting call from that
// same turn must not start another model call, and the wake ends as token-budget.
func TestWakeStopsBeforeADraftingCallAfterTheLimitIsCrossed(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.agent.Capabilities = []string{"suggest"}
	draftingCalls := 0
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{content: "drafting", toolCalls: []llm.ToolCall{toolCall("call_1", "draft_checks", `{"intent":"watch order integrity"}`)}},
		{content: "done"},
	}), resolveToModel, nil)
	engine.draftChecks = func(context.Context, string, storepb.MetaType, []string, string, int32) ([]DraftedCheck, []dataquality.DraftRejection, *storepb.QualitySuggestionQueueSummary, *llm.Usage, error) {
		draftingCalls++
		return nil, nil, nil, &llm.Usage{TotalTokens: 10}, nil
	}
	check := func(extraTokens int64) error {
		var total int64
		for _, message := range stores.messages {
			total += int64(message.Tokens)
		}
		total += extraTokens
		if total >= 100 {
			return dataquality.ErrWorkspaceTokenBudgetExhausted
		}
		return nil
	}
	options := Options{
		BeforeModelCall: func(context.Context) error { return check(0) },
		BeforeToolCall:  func(_ context.Context, extraTokens int64) error { return check(extraTokens) },
	}

	outcome, err := engine.Wake(context.Background(), testSession(), options)
	require.NoError(t, err)
	require.True(t, outcome.Blocked)
	require.Equal(t, "token-budget", outcome.BlockedCode)
	require.Zero(t, draftingCalls, "the turn's own 110 tokens crossed the limit before the drafting call")
}
