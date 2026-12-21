package agentrunner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/tools/quality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func testIssueReferenceStore() *fakeStore {
	stores := newFakeStore()
	stores.agent.ResourceID = "agent-1"
	stores.rules = []*store.QualityRuleMessage{{
		ID:         7,
		ResourceID: "MG95jGF8dc8U",
		Number:     42,
		Title:      "Null rate",
		TargetGUID: "prod;shop;public;orders",
		TargetPath: &storepb.QualityTargetPath{Instance: "prod", Database: "shop", Schema: "public", Object: "orders"},
	}}
	stores.issues = []*store.QualityIssueMessage{{
		ID:         11,
		ResourceID: "Rkur80IfwLi9",
		Number:     125,
		TargetGUID: "prod;shop;public;orders",
		RuleID:     7,
		Status:     storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN,
		Severity:   storepb.QualitySeverity_QUALITY_SEVERITY_ERROR,
	}, {
		ID:         12,
		ResourceID: "ZsecondIssue",
		Number:     126,
		TargetGUID: "prod;shop;public;orders",
		RuleID:     7,
		Status:     storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN,
		Severity:   storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
	}}
	stores.executions = map[int64]*store.QualityExecutionMessage{
		6451: {
			ID: 6451, Number: 4339, RuleID: 7, TargetGUID: "prod;shop;public;orders",
			TargetPath: &storepb.QualityTargetPath{Instance: "prod", Database: "shop", Schema: "public", Object: "orders"},
			State:      storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED,
			Status:     storepb.QualityStatus_QUALITY_STATUS_FAIL,
			FinishedAt: time.Date(2026, 11, 28, 12, 11, 37, 0, time.UTC),
		},
	}
	agentID := int64(1)
	stores.suggestions = []*store.QualitySuggestionMessage{{
		ID:         21,
		ResourceID: "Draft123456",
		Number:     87,
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		AgentID:    &agentID,
		TargetGUID: "prod;shop;public;orders",
		Payload: &storepb.QualitySuggestionPayload{
			Payload: &storepb.QualitySuggestionPayload_Rule{
				Rule: &storepb.QualityRuleDraftConfig{Title: "Null rate"},
			},
		},
	}}
	// The quality_numbered_entity view: number -> kind and row id.
	stores.numbered = []*store.QualityNumberedEntity{
		{Kind: store.QualityEntityKindIssue, Number: 125, EntityID: 11, ResourceID: "Rkur80IfwLi9", TargetGUID: "prod;shop;public;orders"},
		{Kind: store.QualityEntityKindIssue, Number: 126, EntityID: 12, ResourceID: "ZsecondIssue", TargetGUID: "prod;shop;public;orders"},
		{Kind: store.QualityEntityKindExecution, Number: 4339, EntityID: 6451, TargetGUID: "prod;shop;public;orders"},
		{Kind: store.QualityEntityKindSuggestion, Number: 87, EntityID: 21, ResourceID: "Draft123456", TargetGUID: "prod;shop;public;orders"},
		{Kind: store.QualityEntityKindRule, Number: 42, EntityID: 7, ResourceID: "MG95jGF8dc8U", TargetGUID: "prod;shop;public;orders"},
	}
	return stores
}

func TestParseOwnerReferencesFindsBothResourceNameForms(t *testing.T) {
	t.Parallel()

	text := "issue qualityIssues/Rkur80IfwLi9 and workspaces/ws/qualityIssues/Abc123def456"
	tokens := parseOwnerReferences(text, "ws")
	require.Len(t, tokens, 2)
	require.Equal(t, "Rkur80IfwLi9", tokens[0].ID)
	require.Equal(t, "Abc123def456", tokens[1].ID)
	require.Equal(t, text[tokens[0].Start:tokens[0].End], "qualityIssues/Rkur80IfwLi9")
	require.Equal(t, text[tokens[1].Start:tokens[1].End], "workspaces/ws/qualityIssues/Abc123def456")
}

// A full resource name for another workspace is not this session's reference; the
// text stays as written rather than being linked into a foreign workspace.
func TestParseOwnerReferencesDropsAForeignWorkspace(t *testing.T) {
	t.Parallel()

	tokens := parseOwnerReferences("see workspaces/other/qualityIssues/Rkur80IfwLi9", "ws")
	require.Empty(t, tokens)
}

// A citation number is a bare token: it carries no kind, which is why the resolver
// looks the kind up instead of the model writing it.
func TestParseOwnerReferencesReadsCitationNumbers(t *testing.T) {
	t.Parallel()

	text := "see #125 and #7 for details"
	tokens := parseOwnerReferences(text, "ws")
	require.Len(t, tokens, 2)
	require.Equal(t, int64(125), tokens[0].Number)
	require.Equal(t, int64(7), tokens[1].Number)
	require.Equal(t, "#125", text[tokens[0].Start:tokens[0].End])
	require.Equal(t, "#7", text[tokens[1].Start:tokens[1].End])

	// Not citations: zero, a leading zero, a glued suffix, the other # markers, a
	// hexadecimal colour and a heading with a space.
	for _, text := range []string{"#0", "#012", "#125abc", "C#125", "##125", "# 125", "#1a2b3c"} {
		require.Emptyf(t, parseOwnerReferences(text, "ws"), "%q must not parse as a citation", text)
	}

	// Code, links and URL fragments are not prose.
	require.Empty(t, parseOwnerReferences("`#125`", "ws"))
	require.Empty(t, parseOwnerReferences("```\n#125\n```", "ws"))
	require.Empty(t, parseOwnerReferences("https://example.com/x#125", "ws"))
	require.Empty(t, parseOwnerReferences("[docs](https://example.com/x#125)", "ws"))

	// A CJK character is a boundary, as it is for a resource name.
	tokens = parseOwnerReferences("订单#125 复现", "ws")
	require.Len(t, tokens, 1)
	require.Equal(t, int64(125), tokens[0].Number)
}

func TestParseOwnerReferencesRequiresWordBoundaries(t *testing.T) {
	t.Parallel()

	for _, text := range []string{
		"xqualityIssues/Rkur80IfwLi9",
		"qualityIssues/Rkur80IfwLi9/extra",
		"qualityIssues/",
		"qualityIssues/" + strings.Repeat("a", 33),
	} {
		t.Run(text, func(t *testing.T) {
			t.Parallel()
			require.Empty(t, parseOwnerReferences(text, "ws"), text)
		})
	}

	// A Chinese character is not a resource byte, so a reference next to it is a
	// whole word.
	tokens := parseOwnerReferences("问题qualityIssues/Rkur80IfwLi9已解决", "ws")
	require.Len(t, tokens, 1)
}

func TestParseOwnerReferencesSkipsFencedCode(t *testing.T) {
	t.Parallel()

	text := "before\n```json\n{\"issue\": \"qualityIssues/Rkur80IfwLi9\"}\n```\nafter qualityIssues/Abc123def456"
	tokens := parseOwnerReferences(text, "ws")
	require.Len(t, tokens, 1)
	require.Equal(t, "Abc123def456", tokens[0].ID)
}

func TestParseOwnerReferencesHandlesInlineCode(t *testing.T) {
	t.Parallel()

	// A code span that is exactly one reference is how a model usually names it;
	// the span is the token, so the replacement also removes the backticks.
	text := "see `qualityIssues/Rkur80IfwLi9` now"
	tokens := parseOwnerReferences(text, "ws")
	require.Len(t, tokens, 1)
	require.Equal(t, "`qualityIssues/Rkur80IfwLi9`", text[tokens[0].Start:tokens[0].End])

	// Code that merely contains a reference is code.
	require.Empty(t, parseOwnerReferences("run `select * from qualityIssues/Rkur80IfwLi9`", "ws"))
}

func TestParseOwnerReferencesRewritesAWholeQualityLink(t *testing.T) {
	t.Parallel()

	text := "open [the issue](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9) for details"
	tokens := parseOwnerReferences(text, "ws")
	require.Len(t, tokens, 1)
	require.Equal(t, "[the issue](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9)",
		text[tokens[0].Start:tokens[0].End])
	require.Equal(t, "Rkur80IfwLi9", tokens[0].ID)

	// A link to something else is a link, not a reference.
	require.Empty(t, parseOwnerReferences("[docs](https://example.com/qualityIssues/Rkur80IfwLi9)", "ws"))
	// A quality link naming another workspace is left alone as well.
	require.Empty(t, parseOwnerReferences("[x](/data-quality/issues/workspaces/other/qualityIssues/Rkur80IfwLi9)", "ws"))
}

func TestParseOwnerReferencesCapsTheDistinctReferences(t *testing.T) {
	t.Parallel()

	var builder strings.Builder
	for index := 0; index < ownerReferenceLimit+2; index++ {
		_, _ = fmt.Fprintf(&builder, "qualityIssues/id%02d ", index)
	}
	tokens := parseOwnerReferences(builder.String(), "ws")
	unique := map[string]bool{}
	for _, token := range tokens {
		unique[token.ID] = true
	}
	require.Len(t, unique, ownerReferenceLimit)
}

// The same cap applies to citations; over it the remaining tokens stay as written.
func TestParseOwnerReferencesCapsCitationNumbers(t *testing.T) {
	t.Parallel()

	var builder strings.Builder
	for index := 1; index <= ownerReferenceLimit+2; index++ {
		_, _ = fmt.Fprintf(&builder, "#%d ", index)
	}
	tokens := parseOwnerReferences(builder.String(), "ws")
	require.Len(t, tokens, ownerReferenceLimit)
	require.Equal(t, int64(1), tokens[0].Number)
	require.Equal(t, int64(ownerReferenceLimit), tokens[len(tokens)-1].Number)
}

// A reference built without a number keeps its label, and the label is escaped so a
// bracket or pipe cannot break the markdown it lands in. The resolver never produces
// such a reference from a migrated row; this pins the defensive branch.
func TestRenderOwnerMarkdownEscapesTheLabel(t *testing.T) {
	t.Parallel()

	text := "issue qualityIssues/Rkur80IfwLi9"
	tokens := parseOwnerReferences(text, "ws")
	require.Len(t, tokens, 1)
	references := map[ownerReferenceKey]dataquality.Reference{
		{Kind: dataquality.ReferenceKindIssue, ID: "Rkur80IfwLi9"}: {
			Label: "null ]rate[ on `orders` | id",
			Path:  "/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9",
		},
	}
	rendered := renderOwnerMarkdown(text, tokens, references)
	require.Equal(t,
		"issue [null \\]rate\\[ on \\`orders\\` \\| id](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9)",
		rendered)
	require.NotContains(t, rendered, "]](")
	// A pipe in label text would split a markdown table cell.
	require.NotContains(t, rendered, " | ")
}

func TestRenderOwnerMarkdownAddsAShortEscapedTitleToCitations(t *testing.T) {
	t.Parallel()

	path := "/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9"
	tokens := parseOwnerReferences("issue qualityIssues/Rkur80IfwLi9", "ws")
	references := map[ownerReferenceKey]dataquality.Reference{
		{Kind: dataquality.ReferenceKindIssue, ID: "Rkur80IfwLi9"}: {
			Number: 125,
			Label:  "null ]rate[ on `orders` | id — prod/shop/public/orders",
			Path:   path,
		},
	}
	rendered := renderOwnerMarkdown("issue qualityIssues/Rkur80IfwLi9", tokens, references)
	require.Equal(t, "issue [#125 · null \\]rate\\[ on \\`orders\\` \\| id]("+path+")", rendered)
	require.NotContains(t, rendered, "prod/shop/public/orders")

	references[ownerReferenceKey{Kind: dataquality.ReferenceKindIssue, ID: "Rkur80IfwLi9"}] = dataquality.Reference{
		Number: 125,
		Label:  "A very long rule title that should be shortened — prod/shop/public/orders",
		Path:   path,
	}
	rendered = renderOwnerMarkdown("issue qualityIssues/Rkur80IfwLi9", tokens, references)
	require.Equal(t, "issue [#125 · A very long rule title that…]("+path+")", rendered)
}

// A model that ignores the instruction may write the display and the name next to
// each other; only the name is replaced, and the result stays valid markdown without
// a nested link.
func TestRenderOwnerMarkdownToleratesTheDisplayBesideTheName(t *testing.T) {
	t.Parallel()

	text := "Null rate — prod/shop/public/orders (qualityIssues/Rkur80IfwLi9)"
	tokens := parseOwnerReferences(text, "ws")
	references := map[ownerReferenceKey]dataquality.Reference{
		{Kind: dataquality.ReferenceKindIssue, ID: "Rkur80IfwLi9"}: {Number: 125, Label: "Null rate — prod/shop/public/orders", Path: "/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9"},
	}
	rendered := renderOwnerMarkdown(text, tokens, references)
	require.Equal(t, "Null rate — prod/shop/public/orders ([#125 · Null rate](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9))", rendered)
	require.Equal(t, strings.Count(rendered, "](/data-quality"), 1)
}

// A model that ignores the citation instruction still writes a resource name or a
// link of its own. Whatever form it wrote, the owner-facing text names the entity by
// its number: the label was the old rendering, and it is not what a citation is.
func TestRenderOwnerMarkdownCitesEveryResolvedFormByNumber(t *testing.T) {
	t.Parallel()

	path := "/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9"
	references := map[ownerReferenceKey]dataquality.Reference{
		{Kind: dataquality.ReferenceKindIssue, ID: "Rkur80IfwLi9"}: {
			Number: 125,
			Label:  "Null rate — prod/shop/public/orders",
			Path:   path,
		},
	}
	for _, text := range []string{
		"see qualityIssues/Rkur80IfwLi9",
		"see workspaces/ws/qualityIssues/Rkur80IfwLi9",
		"see `qualityIssues/Rkur80IfwLi9`",
		"see [the issue](" + path + ")",
	} {
		t.Run(text, func(t *testing.T) {
			t.Parallel()
			tokens := parseOwnerReferences(text, "ws")
			require.Len(t, tokens, 1)
			require.Equal(t, "see [#125 · Null rate]("+path+")", renderOwnerMarkdown(text, tokens, references))
			require.Equal(t, "see #125", renderOwnerPlain(text, tokens, references))
		})
	}
}

// A link the model wrote to an issue that no longer resolves is downgraded to its
// label: the owner never gets a dead link.
func TestRenderOwnerMarkdownDowngradesAnUnresolvedQualityLink(t *testing.T) {
	t.Parallel()

	text := "open [the issue](/data-quality/issues/workspaces/ws/qualityIssues/Gone123456) for details"
	tokens := parseOwnerReferences(text, "ws")
	require.Len(t, tokens, 1)
	require.Equal(t, "open the issue for details", renderOwnerMarkdown(text, tokens, nil))
}

func TestRenderOwnerPlainDegradesMarkdownLinks(t *testing.T) {
	t.Parallel()

	text := "see [the docs](https://example.com) and qualityIssues/Rkur80IfwLi9"
	tokens := parseOwnerReferences(text, "ws")
	// The reference carries no number: the defensive branch keeps the label.
	references := map[ownerReferenceKey]dataquality.Reference{
		{Kind: dataquality.ReferenceKindIssue, ID: "Rkur80IfwLi9"}: {Label: "Null rate — prod/shop/orders"},
	}
	require.Equal(t, "see the docs and Null rate — prod/shop/orders", renderOwnerPlain(text, tokens, references))

	// No reference at all still loses the link syntax, because the plain form is
	// what a notification title interpolates.
	require.Equal(t, "see the docs", renderOwnerPlain("see [the docs](https://example.com)", nil, nil))
}

func TestNormalizeOwnerTextResolvesAnIssueOfTheTarget(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	engine := NewEngine(stores)
	session := testSession()
	session.TargetGUID = "prod;shop;public;orders"

	markdown, plain := engine.normalizeOwnerText(context.Background(), session,
		"the check qualityIssues/Rkur80IfwLi9 is still failing")
	require.Equal(t, "the check [#125 · Null rate](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9) is still failing", markdown)
	require.Equal(t, "the check #125 is still failing", plain)
	require.NotNil(t, stores.lastIssueFind)
	require.Equal(t, []string{"Rkur80IfwLi9"}, stores.lastIssueFind.ResourceIDs)
}

// The normalization guard is the delegation boundary: a target session links only
// its own target's issue, and a lead links only a target still in its scope.
func TestNormalizeOwnerTextKeepsOutOfScopeReferencesRaw(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	session := testSession()
	session.TargetGUID = "some-other-target"
	engine := NewEngine(stores)
	markdown, plain := engine.normalizeOwnerText(context.Background(), session, "issue qualityIssues/Rkur80IfwLi9")
	require.Equal(t, "issue qualityIssues/Rkur80IfwLi9", markdown)
	require.Equal(t, "issue qualityIssues/Rkur80IfwLi9", plain)

	// The lead resolves an enrolled target and leaves an out-of-scope one alone.
	stores.enrollment = &store.QualityAgentEnrollmentMessage{
		State: storepb.QualityAgentEnrollmentState_QUALITY_AGENT_ENROLLMENT_STATE_ACTIVE,
	}
	lead := &store.QualityAgentSessionMessage{
		ID: 2, ResourceID: "lead", WorkspaceID: "ws", AgentID: 1,
		Role: storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD,
	}
	leadEngine := NewEngine(stores)
	markdown, _ = leadEngine.normalizeOwnerText(context.Background(), lead, "issue qualityIssues/Rkur80IfwLi9")
	require.Equal(t, "issue [#125 · Null rate](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9)", markdown)

	stores.enrollment = &store.QualityAgentEnrollmentMessage{
		State: storepb.QualityAgentEnrollmentState_QUALITY_AGENT_ENROLLMENT_STATE_OUT_OF_SCOPE,
	}
	markdown, _ = leadEngine.normalizeOwnerText(context.Background(), lead, "issue qualityIssues/Rkur80IfwLi9")
	require.Equal(t, "issue qualityIssues/Rkur80IfwLi9", markdown)
}

// A citation number is rewritten into a link whose text carries the number and a
// short title, so the sentence still reads as the model wrote it and the route is
// the server's.
func TestNormalizeOwnerTextLinksACitationToItsRoute(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	engine := NewEngine(stores)
	session := testSession()
	session.AgentID = 1
	session.TargetGUID = "prod;shop;public;orders"

	markdown, plain := engine.normalizeOwnerText(context.Background(), session, "issue #125 needs a look")
	require.Equal(t,
		"issue [#125 · Null rate](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9) needs a look",
		markdown)
	require.Equal(t, "issue #125 needs a look", plain)

	// The other three kinds resolve to their own routes and their own kind in the
	// view, with no kind written in the text.
	markdown, _ = engine.normalizeOwnerText(context.Background(), session, "run #4339, draft #87, check #42")
	require.Equal(t,
		"run [#4339 · Null rate](/data-quality/executions/workspaces/ws/qualityExecutions/6451), "+
			"draft [#87 · Null rate](/data-quality/agents/ws/agent-1/drafts?draft=workspaces/ws/qualitySuggestions/Draft123456), "+
			"check [#42 · Null rate](/data-quality/rules/workspaces/ws/qualityRules/MG95jGF8dc8U)",
		markdown)

	// An unknown number stays as written: a number that resolves to nothing must
	// not become a dead link.
	markdown, plain = engine.normalizeOwnerText(context.Background(), session, "issue #999 needs a look")
	require.Equal(t, "issue #999 needs a look", markdown)
	require.Equal(t, "issue #999 needs a look", plain)

	// A number whose entity is on a target the session may not read stays verbatim
	// as well, exactly like an out-of-scope resource name.
	stores.issues[0].TargetGUID = "other;db;;t"
	markdown, _ = engine.normalizeOwnerText(context.Background(), session, "issue #125 needs a look")
	require.Equal(t, "issue #125 needs a look", markdown)
}

// Only a written citation or a prefixed resource name is a reference. A bare number
// or a bare id stays as written: the same message carries row counts, observed values
// and revisions, so turning an arbitrary integer into a citation would mislink data.
func TestNormalizeOwnerTextLeavesBareNumbersAndIdsAsWritten(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	engine := NewEngine(stores)
	session := testSession()
	session.TargetGUID = "prod;shop;public;orders"

	text := "run 9334, check GA1u1zuu4aeM, issue 125"
	markdown, plain := engine.normalizeOwnerText(context.Background(), session, text)
	require.Equal(t, text, markdown)
	require.Equal(t, text, plain)
	require.Nil(t, stores.lastIssueFind, "a bare number is not worth a store read")
}

// Enrichment is best effort: a store failure must leave the model's words alone,
// never fail the wake or the ask that is writing them.
func TestNormalizeOwnerTextDegradesOnStoreFailure(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	stores.issuesErr = errors.New("store down")
	engine := NewEngine(stores)
	markdown, plain := engine.normalizeOwnerText(context.Background(), testSession(), "issue qualityIssues/Rkur80IfwLi9")
	require.Equal(t, "issue qualityIssues/Rkur80IfwLi9", markdown)
	require.Equal(t, "issue qualityIssues/Rkur80IfwLi9", plain)
}

// A message that names no issue must not pay for a store read.
func TestNormalizeOwnerTextSkipsTheStoreWithoutReferences(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	engine := NewEngine(stores)
	markdown, plain := engine.normalizeOwnerText(context.Background(), testSession(), "nothing to report")
	require.Equal(t, "nothing to report", markdown)
	require.Equal(t, "nothing to report", plain)
	require.Nil(t, stores.lastIssueFind)
}

func TestNormalizeAskQuestionsRendersEachFieldForItsSurface(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	engine := NewEngine(stores)
	session := testSession()
	session.TargetGUID = "prod;shop;public;orders"
	raw := []*storepb.QualityAgentAskQuestion{{
		Id:       "q1",
		Header:   "issue qualityIssues/Rkur80IfwLi9",
		Question: "Should I pause qualityIssues/Rkur80IfwLi9? [details](https://example.com)",
		Detail:   "opened at qualityIssues/Rkur80IfwLi9",
		Options:  []*storepb.QualityAgentAskQuestionOption{{Label: "Pause it", Description: "Stop the failures."}},
	}}
	normalized, summaryMarkdown, summaryPlain, ok := engine.normalizeAskQuestions(context.Background(), session, raw)
	require.True(t, ok)
	require.Len(t, normalized, 1)
	require.Equal(t, "issue #125", normalized[0].GetHeader())
	require.Equal(t, "Should I pause [#125 · Null rate](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9)? [details](https://example.com)", normalized[0].GetQuestion())
	require.Equal(t, "opened at #125", normalized[0].GetDetail())
	require.Equal(t, "Pause it", normalized[0].GetOptions()[0].GetLabel(), "an option label is the answer value and stays untouched")
	require.Equal(t, normalized[0].GetQuestion(), summaryMarkdown)
	require.Equal(t, "Should I pause #125? details", summaryPlain)
	require.NotContains(t, summaryPlain, "](")
}

// The rewrite must not be able to lose an ask: a question that passes validation
// raw but grows past the byte cap through a link keeps its raw text.
func TestNormalizeAskQuestionsFallsBackWhenTheRewriteBreaksValidation(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	engine := NewEngine(stores)
	raw := []*storepb.QualityAgentAskQuestion{{
		Id:       "q1",
		Question: strings.Repeat("x", dataquality.MaxAskQuestionBytes-40) + " qualityIssues/Rkur80IfwLi9",
	}}
	require.NoError(t, dataquality.ValidateAskQuestions(raw))

	session := testSession()
	session.TargetGUID = "prod;shop;public;orders"
	normalized, _, summaryPlain, ok := engine.normalizeAskQuestions(context.Background(), session, raw)
	require.False(t, ok)
	require.Equal(t, raw[0].GetQuestion(), normalized[0].GetQuestion())
	require.Equal(t, raw[0].GetQuestion(), summaryPlain, "the plain fallback only strips link syntax")
}

func TestReplyOwnerStoresTheLinkAndKeepsTheRawIdempotencyKey(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	engine := NewEngine(stores)
	session := testSession()
	session.TargetGUID = "prod;shop;public;orders"
	raw := "the check qualityIssues/Rkur80IfwLi9 is still failing"
	err := engine.appendOwnerMessage(context.Background(), session, raw, nil, nil)
	require.NoError(t, err)
	require.Len(t, stores.messages, 1)
	require.Equal(t, "the check [#125 · Null rate](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9) is still failing",
		stores.messages[0].Content)
	require.Contains(t, stores.messages[0].IdempotencyKey, "ownermsg:",
		"the key exists so a retried wake finds this row")
}

// The owner's answer to a question is written by the engine, not by reply_owner, so
// the same normalization has to sit on that path too.
func TestOwnerAnswerWakeStoresTheLink(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	stores.enrollment = &store.QualityAgentEnrollmentMessage{
		State: storepb.QualityAgentEnrollmentState_QUALITY_AGENT_ENROLLMENT_STATE_ACTIVE,
	}
	lead := &store.QualityAgentSessionMessage{
		ID: 5, ResourceID: "lead", WorkspaceID: "ws", AgentID: 1,
		Role: storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD,
		Kind: 2, State: storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED,
		EngineState: &storepb.QualityAgentSessionEngineState{},
	}
	stores.lead = lead
	stores.messages = append(stores.messages, &store.QualityAgentTranscriptMessage{
		ID: 1, Seq: 1, SessionID: lead.ID, WorkspaceID: "ws",
		Role:    storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content: "is that check still failing?",
	})
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{{content: "yes: qualityIssues/Rkur80IfwLi9"}}), resolveToModel, nil)
	_, err := engine.Wake(context.Background(), lead, Options{})
	require.NoError(t, err)

	var answer *store.QualityAgentTranscriptMessage
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT &&
			message.Audience == storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER {
			answer = message
			break
		}
	}
	require.NotNil(t, answer, "the wake wrote the owner's answer")
	require.Contains(t, answer.Content, "[#125 · Null rate](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9)")
}

func TestAskOwnerNormalizesEverySurfaceAndKeepsTheRawQuestionDistinct(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	stores.enrollment = &store.QualityAgentEnrollmentMessage{
		State: storepb.QualityAgentEnrollmentState_QUALITY_AGENT_ENROLLMENT_STATE_ACTIVE,
	}
	_, lead, _ := orchestrationStore()
	engine := NewEngine(stores)

	_, err := engine.askOwner(context.Background(), lead, `{
		"questions": [{
			"id": "q1",
			"header": "issue qualityIssues/Rkur80IfwLi9",
			"question": "Should I pause qualityIssues/Rkur80IfwLi9? [details](https://example.com)",
			"detail": "opened at qualityIssues/Rkur80IfwLi9",
			"options": [{"label": "Pause it", "description": "Stop the failures."}]
		}]
	}`, nil)
	require.NoError(t, err)
	require.Len(t, stores.asks, 1)
	ask := stores.asks[0]
	require.Equal(t, "Should I pause [#125 · Null rate](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9)? [details](https://example.com)",
		ask.Questions[0].GetQuestion())
	require.Equal(t, "issue #125", ask.Questions[0].GetHeader())
	require.Equal(t, "opened at #125", ask.Questions[0].GetDetail())
	require.Equal(t, "Pause it", ask.Questions[0].GetOptions()[0].GetLabel())
	require.Equal(t, "Should I pause #125? details", ask.Question,
		"the notification text carries no markup")
	require.Contains(t, stores.messages[0].Content, "[#125 · Null rate]",
		"the transcript row the conversation renders is markdown")

	// The same question written with the citation number instead of the resource name
	// renders identically, but the dedupe key hashes the raw text: a retry of the same
	// wording stays one ask, and a different wording stays two.
	_, err = engine.askOwner(context.Background(), lead, `{
		"questions": [{
			"id": "q1",
			"header": "issue #125",
			"question": "Should I pause #125? [details](https://example.com)",
			"detail": "opened at #125",
			"options": [{"label": "Pause it", "description": "Stop the failures."}]
		}]
	}`, nil)
	require.NoError(t, err)
	require.Len(t, stores.asks, 2)
	require.NotEqual(t, stores.asks[0].DedupeKey, stores.asks[1].DedupeKey,
		"the dedupe key hashes the raw text, not the normalized question")
	require.Equal(t, stores.asks[0].Questions[0].GetQuestion(), stores.asks[1].Questions[0].GetQuestion(),
		"the two raw forms render as one citation link")
}

func TestCancelAskNormalizesTheNotice(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	_, lead, _ := orchestrationStore()
	stores.enrollment = &store.QualityAgentEnrollmentMessage{
		State: storepb.QualityAgentEnrollmentState_QUALITY_AGENT_ENROLLMENT_STATE_ACTIVE,
	}
	conversationID := lead.ID
	stores.asks = []*store.QualityAgentAskMessage{{
		ID: 3, ResourceID: "ask-1", WorkspaceID: "ws", AgentID: lead.AgentID,
		Kind: store.QualityAgentAskKindQuestion, Status: store.QualityAgentAskStatusOpen,
		ConversationSessionID: &conversationID,
	}}
	engine := NewEngine(stores)

	_, err := engine.cancelAsk(context.Background(), lead, `{
		"ask": "ask-1",
		"message": "withdrawn: qualityIssues/Rkur80IfwLi9 is resolved"
	}`, nil)
	require.NoError(t, err)
	require.Len(t, stores.messages, 1)
	require.Equal(t, "withdrawn: [#125 · Null rate](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9) is resolved",
		stores.messages[0].Content)
}

// Only owner-facing prose is rewritten. A target session's working notes are the
// model's own record and the next wake's context, so an id there stays as written.
func TestTargetWakeKeepsInternalProseUnchanged(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	session := testSession()
	session.TargetGUID = "prod;shop;public;orders"
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{{content: "still failing: qualityIssues/Rkur80IfwLi9"}}), resolveToModel, nil)
	_, err := engine.Wake(context.Background(), session, Options{})
	require.NoError(t, err)

	var assistant *store.QualityAgentTranscriptMessage
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT &&
			message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL {
			assistant = message
			break
		}
	}
	require.NotNil(t, assistant)
	require.Equal(t, "still failing: qualityIssues/Rkur80IfwLi9", assistant.Content)
	require.Equal(t, storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL, assistant.Audience)
}

// A check, a run and a draft are resolved like an issue: the citation number and a
// short title as the link text, and the route of their own surface.
func TestNormalizeOwnerTextResolvesChecksRunsAndDrafts(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	engine := NewEngine(stores)
	session := testSession()
	session.AgentID = 1
	session.TargetGUID = "prod;shop;public;orders"

	markdown, plain := engine.normalizeOwnerText(context.Background(), session,
		"check qualityRules/MG95jGF8dc8U, run qualityExecutions/6451, draft qualitySuggestions/Draft123456")
	require.Equal(t,
		"check [#42 · Null rate](/data-quality/rules/workspaces/ws/qualityRules/MG95jGF8dc8U), "+
			"run [#4339 · Null rate](/data-quality/executions/workspaces/ws/qualityExecutions/6451), "+
			"draft [#87 · Null rate](/data-quality/agents/ws/agent-1/drafts?draft=workspaces/ws/qualitySuggestions/Draft123456)",
		markdown)
	require.Equal(t, "check #42, run #4339, draft #87", plain)
}

// A reference to a resource another agent owns or to a target outside the delegation
// is not this conversation's to open, so it stays as written.
func TestNormalizeOwnerTextKeepsForeignChecksRunsAndDraftsRaw(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	otherAgent := int64(9)
	stores.suggestions[0].AgentID = &otherAgent
	stores.rules[0].TargetGUID = "other;db;public;table"
	stores.executions[6451].TargetGUID = "other;db;public;table"
	engine := NewEngine(stores)
	session := testSession()
	session.AgentID = 1
	session.TargetGUID = "prod;shop;public;orders"

	markdown, plain := engine.normalizeOwnerText(context.Background(), session,
		"qualityRules/MG95jGF8dc8U qualityExecutions/6451 qualitySuggestions/Draft123456")
	require.Equal(t, "qualityRules/MG95jGF8dc8U qualityExecutions/6451 qualitySuggestions/Draft123456", markdown)
	require.Equal(t, markdown, plain)
}

// A model-authored link to a check or run route is treated as one reference, so the
// label and the destination are the canonical ones.
func TestParseOwnerReferencesRewritesCheckAndRunRoutes(t *testing.T) {
	t.Parallel()

	text := "[the check](/data-quality/rules/workspaces/ws/qualityRules/MG95jGF8dc8U) and " +
		"[the run](/data-quality/executions/workspaces/ws/qualityExecutions/6451)"
	tokens := parseOwnerReferences(text, "ws")
	require.Len(t, tokens, 2)
	require.Equal(t, dataquality.ReferenceKindRule, tokens[0].Kind)
	require.Equal(t, "MG95jGF8dc8U", tokens[0].ID)
	require.Equal(t, dataquality.ReferenceKindExecution, tokens[1].Kind)
	require.Equal(t, "6451", tokens[1].ID)

	// A route whose path segment and resource collection disagree is not a reference.
	require.Empty(t, parseOwnerReferences("[x](/data-quality/rules/workspaces/ws/qualityIssues/Rkur80IfwLi9)", "ws"))
}

// A standard markdown link may carry a title or a space before its closing paren;
// the scanner must recognize the whole link, or the rewriter would leave broken
// markup and the plain form would leak it into a notification.
func TestParseOwnerReferencesHandlesTitlesAndWhitespace(t *testing.T) {
	t.Parallel()

	for _, text := range []string{
		`[the issue](qualityIssues/Rkur80IfwLi9 "Null rate details")`,
		`[the issue](qualityIssues/Rkur80IfwLi9 )`,
		`[the issue](<qualityIssues/Rkur80IfwLi9>)`,
	} {
		tokens := parseOwnerReferences(text, "ws")
		require.Len(t, tokens, 1, text)
		require.Equal(t, "Rkur80IfwLi9", tokens[0].ID)
	}

	plain := stripMarkdownLinks(`see [the docs](https://example.com "the docs") now`)
	require.Equal(t, "see the docs now", plain)
	require.NotContains(t, plain, "](")
}

// A link to an absolute URL of this app is the same reference as its relative
// route; the owner is sent to the canonical in-app path.
func TestReferenceFromDestinationAcceptsTheAppURL(t *testing.T) {
	t.Parallel()

	kind, workspace, id, ok := referenceFromDestination(
		"https://quality.example.com/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9")
	require.True(t, ok)
	require.Equal(t, dataquality.ReferenceKindIssue, kind)
	require.Equal(t, "ws", workspace)
	require.Equal(t, "Rkur80IfwLi9", id)

	// A bare reference inside a URL's query is not prose the owner reads.
	require.Empty(t, parseOwnerReferences("see https://example.com/?ref=qualityIssues/Rkur80IfwLi9", "ws"))
}

// The server's own draft-queue route names the draft in its query, so copying that
// link back into the prose still resolves to the draft.
func TestReferenceFromDestinationAcceptsTheDraftsRoute(t *testing.T) {
	t.Parallel()

	destination := "/data-quality/agents/ws/agent-1/drafts?draft=workspaces/ws/qualitySuggestions/Draft123456"
	kind, workspace, id, ok := referenceFromDestination(destination)
	require.True(t, ok)
	require.Equal(t, dataquality.ReferenceKindSuggestion, kind)
	require.Equal(t, "ws", workspace)
	require.Equal(t, "Draft123456", id)
}

// An empty-but-present target snapshot is what a scanned row actually carries; the
// display label must fall back to the identity encoded in the GUID rather than losing
// the target, while the owner-facing citation stays the number.
func TestIssueDisplayFallsBackFromAnEmptyTargetSnapshot(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	stores.rules[0].TargetPath = &storepb.QualityTargetPath{}
	engine := NewEngine(stores)
	session := testSession()
	session.TargetGUID = "prod;shop;public;orders"

	markdown, plain := engine.normalizeOwnerText(context.Background(), session, "issue qualityIssues/Rkur80IfwLi9")
	require.Equal(t, "issue [#125 · Null rate](/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9)", markdown)
	require.Equal(t, "issue #125", plain)

	result, err := engine.listIssues(context.Background(), quality.AgentSession{TargetGUID: "t"}, `{}`)
	require.NoError(t, err)
	require.Contains(t, result, `"display":"Null rate — prod/shop/public/orders"`)
}

// Normalizing the stored form again is a no-op: a later surface that re-renders a
// message must not double-wrap its links.
func TestNormalizeOwnerTextIsIdempotent(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	engine := NewEngine(stores)
	session := testSession()
	session.AgentID = 1
	session.TargetGUID = "prod;shop;public;orders"

	markdown, _ := engine.normalizeOwnerText(context.Background(), session,
		"check qualityRules/MG95jGF8dc8U, run qualityExecutions/6451, issue `qualityIssues/Rkur80IfwLi9`")
	again, _ := engine.normalizeOwnerText(context.Background(), session, markdown)
	require.Equal(t, markdown, again)

	// A citation link the normalizer wrote re-parses as its number, so a second pass
	// keeps the same link text instead of wrapping or losing its title.
	citation, _ := engine.normalizeOwnerText(context.Background(), session, "issue #125")
	require.Contains(t, citation, "[#125 · Null rate](")
	againCitation, plainCitation := engine.normalizeOwnerText(context.Background(), session, citation)
	require.Equal(t, citation, againCitation)
	require.Equal(t, "issue #125", plainCitation)
}

// The idempotency keys are the contract that a retried wake cannot write twice, and
// they hash the model's raw words, not the rewritten copy.
func TestOwnerWriteIdempotencyKeysHashTheRawText(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	engine := NewEngine(stores)
	session := testSession()
	session.TargetGUID = "prod;shop;public;orders"
	raw := "issue qualityIssues/Rkur80IfwLi9"

	require.NoError(t, engine.appendOwnerMessage(context.Background(), session, raw, nil, nil))
	require.Len(t, stores.messages, 1)
	require.Equal(t,
		fmt.Sprintf("ownermsg:%d:%x", session.WakeCount+1, contentHash(raw)),
		stores.messages[0].IdempotencyKey)

	// A retry of the same raw text writes nothing new.
	require.NoError(t, engine.appendOwnerMessage(context.Background(), session, raw, nil, nil))
	require.Len(t, stores.messages, 1)
}

func TestListIssuesDoesNotFlagATruncatedPageWhenItFits(t *testing.T) {
	t.Parallel()

	stores := testIssueReferenceStore()
	engine := &Engine{store: stores, now: func() time.Time { return time.Unix(10_000, 0).UTC() }}
	result, err := engine.listIssues(context.Background(), quality.AgentSession{TargetGUID: "t"}, `{}`)
	require.NoError(t, err)
	require.NotContains(t, result, `"truncated"`)
}
