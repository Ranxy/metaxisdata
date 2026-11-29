package dataquality

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/agent"
	"github.com/Ranxy/metaxisdata/backend/component/llm"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// MaxDraftColumns bounds the columns one draft request (synchronous or job
	// target) may scope.
	MaxDraftColumns = 50
	// LLMFeatureRuleDraft labels the L1 model calls in metrics.
	LLMFeatureRuleDraft = "dq_rule_draft"
	// debugErrorCodeWriteTimeout bounds the best-effort classifier write on the
	// captured debug row. It is detached because the surrounding call has failed.
	debugErrorCodeWriteTimeout = 5 * time.Second
	// DiagnosticCodeParse classifies a model answer that is not the contracted
	// JSON: the call succeeded but its output is unusable.
	DiagnosticCodeParse = "PARSE"
	// draftExistingRules bounds the rule summaries a draft prompt lists.
	draftExistingRules = 20
	// maxDraftRejections bounds the refusals one drafting pass reports back, and
	// maxDraftRejectionReasonChars bounds one reason. A model answer with many
	// unusable drafts must not grow a tool result without limit.
	maxDraftRejections           = 10
	maxDraftRejectionReasonChars = 400
)

// DraftRejection is one model draft the drafting pipeline refused before
// queueing. The caller reports the reason so a person, and an agent that can
// correct its intent and retry, learns what to change instead of seeing a
// silently smaller review queue.
type DraftRejection struct {
	// Title is the draft's own title, or a placeholder when the model left it out.
	Title string
	// Reason is the validation refusal, in the server's wording.
	Reason string
}

// reportableDraftRejection reports whether a refused draft's error is the model's
// answer being wrong (a value outside an enum's labels, a column that does not
// support the rule) rather than an internal failure. An internal failure is
// logged, never surfaced as a refusal the caller should act on.
func reportableDraftRejection(err error) bool {
	switch common.ErrorCode(err) {
	case common.Invalid, common.NotFound:
		return true
	default:
		return false
	}
}

// appendDraftRejection collects one refusal within the pass's bounds.
func appendDraftRejection(rejections []DraftRejection, title, reason string) []DraftRejection {
	if len(rejections) >= maxDraftRejections {
		return rejections
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "untitled draft"
	}
	if len(reason) > maxDraftRejectionReasonChars {
		reason = common.TruncateUTF8Bytes(reason, maxDraftRejectionReasonChars)
	}
	return append(rejections, DraftRejection{Title: title, Reason: reason})
}

// Suggester is the one implementation of the L1 drafting pipeline: it resolves
// the provider configuration, builds the prompt, runs one JSON completion,
// validates every draft through the rule pipeline and queues the survivors as
// PENDING suggestions. The synchronous SuggestQualityRule RPC and the background
// suggestion runner both call it, so the prompt, validation and quota rules cannot
// drift between them.
type Suggester struct {
	store    *store.Store
	registry *llm.Registry
	quota    *LLMQuota
	metrics  *metrics.Metrics
	// newDebugLogger builds the per-call debug capture when runtime debug is on.
	// It is a field so a test can observe the attachment without a database;
	// production always uses llm.NewDBDebugLoggerForCall.
	newDebugLogger func(st *store.Store, provider, model, kind, correlationID string) llm.DebugLogger
	// setDebugErrorCode records the classifier on a captured debug row after the
	// failure is classified. It is a field so a test can observe the best-effort
	// update without a database; production updates the store.
	setDebugErrorCode func(ctx context.Context, correlationID, code string) error
	// analyses coalesces identical in-flight completions (see analysisGroup), so a
	// double click or two concurrent generation passes pay for one model call. A
	// test-built Suggester may omit it; the completion then runs uncoalesced.
	analyses *analysisGroup
}

// NewSuggester creates the shared L1 suggester. registry may be nil, in which case
// ResolveConfig reports the LLM unconfigured; quota may be nil, in which case
// drafting is unlimited (test-only).
func NewSuggester(st *store.Store, registry *llm.Registry, quota *LLMQuota, m *metrics.Metrics) *Suggester {
	return &Suggester{
		store:          st,
		registry:       registry,
		quota:          quota,
		metrics:        m,
		newDebugLogger: llm.NewDBDebugLoggerForCall,
		analyses:       newAnalysisGroup(),
		setDebugErrorCode: func(ctx context.Context, correlationID, code string) error {
			if st == nil {
				return nil
			}
			return st.SetLLMDebugLogErrorCode(ctx, correlationID, code)
		},
	}
}

// errAnalysisDisabled is the shared refusal of every model-backed path when the
// workspace switch is off.
var errAnalysisDisabled = connect.NewError(connect.CodeFailedPrecondition,
	errors.New("data quality LLM analysis is disabled in the workspace settings"))

// providerContext loads what every provider resolution needs: the workspace data
// quality settings and the enabled provider configurations. The workspace LLM
// allowlist is deliberately not read here: it restricts Explain SQL only, and the
// analyses and agents pick their model through their own settings.
func (s *Suggester) providerContext(ctx context.Context) (Settings, []llm.ResolvedConfig, error) {
	settings, err := LoadSettings(ctx, s.store)
	if err != nil {
		if common.ErrorCode(err) != common.Internal {
			return settings, nil, err
		}
		return settings, nil, connect.NewError(connect.CodeInternal,
			errors.Wrap(err, "failed to load the data quality settings"))
	}
	if s.registry == nil {
		return settings, nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("no LLM registry is configured"))
	}
	configs, err := s.registry.ListEnabled(ctx)
	if err != nil {
		return settings, nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.Wrap(err, "failed to list the enabled LLM provider profiles"))
	}
	return settings, configs, nil
}

// ResolveConfig checks the workspace switch and the provider registry and returns
// the configuration one analysis runs with. The pair is the one the data quality
// settings name, and it is not filtered against the Explain SQL allowlist.
func (s *Suggester) ResolveConfig(ctx context.Context) (llm.ResolvedConfig, Settings, error) {
	var empty llm.ResolvedConfig
	settings, configs, err := s.providerContext(ctx)
	if err != nil {
		return empty, settings, err
	}
	if !settings.EnableLLMAnalysis {
		return empty, settings, errAnalysisDisabled
	}
	config, err := llm.ResolveAnalysisConfig(configs, settings.LLMProviderProfile, settings.LLMProviderModel)
	if err != nil {
		// A stale configured pair is a workspace configuration problem, not a
		// missing resource the caller asked for: report it as failed
		// precondition so the UI shows the actionable "not configured" copy.
		if code := connect.CodeOf(err); code == connect.CodeInvalidArgument || code == connect.CodeNotFound {
			return empty, settings, connect.NewError(connect.CodeFailedPrecondition,
				errors.Wrap(err, "the workspace's data quality LLM provider and model are not available; an administrator must update Settings -> Data Quality"))
		}
		return empty, settings, err
	}
	return *config, settings, nil
}

// ResolveAgentConfig returns the provider and model one quality agent runs on. The
// selection is exact and resolved per wake: an empty pair or a model the profile no
// longer enables is an error, never a fallback to another provider. The workspace
// analysis switch still gates model use.
func (s *Suggester) ResolveAgentConfig(ctx context.Context, agent *store.QualityAgentMessage) (llm.ResolvedConfig, Settings, error) {
	settings, configs, err := s.providerContext(ctx)
	if err != nil {
		return llm.ResolvedConfig{}, settings, err
	}
	config, err := decideAgentConfig(configs, agent, settings.EnableLLMAnalysis)
	return config, settings, err
}

// decideAgentConfig is the agent selection rule without I/O: the workspace switch,
// the required pair and the exact enabled model. Keeping it pure is what lets a
// test pin "no fallback" without a database.
func decideAgentConfig(configs []llm.ResolvedConfig, agent *store.QualityAgentMessage, analysisEnabled bool) (llm.ResolvedConfig, error) {
	var empty llm.ResolvedConfig
	if !analysisEnabled {
		return empty, errAnalysisDisabled
	}
	if agent == nil {
		return empty, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("the agent has no LLM provider configured"))
	}
	config, err := llm.ResolveModelConfig(configs, agent.ProviderProfile, agent.ProviderModel)
	if err != nil {
		return empty, err
	}
	return *config, nil
}

// ValidateAgentProvider reports whether an agent's stored selection could run now.
// It deliberately ignores the workspace analysis switch: an administrator may
// configure an agent before turning model assistance on. Unlike a one-shot
// analysis, an agent needs enough room to compact a long conversation, so a model
// whose capacities leave no pressure budget is refused here instead of blocking
// every wake at runtime.
func (s *Suggester) ValidateAgentProvider(ctx context.Context, profile, model string) error {
	_, configs, err := s.providerContext(ctx)
	if err != nil {
		return err
	}
	config, err := llm.ResolveModelConfig(configs, profile, model)
	if err != nil {
		return err
	}
	return validateAgentModel(*config, model)
}

// validateAgentModel rejects a resolved model whose capacities cannot run a
// quality agent. It is pure so the rule is testable without a store.
func validateAgentModel(config llm.ResolvedConfig, model string) error {
	resolved := llm.NormalizeModelLimits(int32(config.ContextWindow), int32(config.MaxOutputTokens))
	if resolved.MaxOutputTokens < MinAgentModelOutputTokens {
		return connect.NewError(connect.CodeFailedPrecondition, errors.Errorf(
			"model %q has an output budget of %d tokens; a quality agent needs at least %d",
			model, resolved.MaxOutputTokens, MinAgentModelOutputTokens))
	}
	trigger := llm.CompactionTrigger(resolved.ContextWindow, resolved.MaxOutputTokens)
	if trigger < MinAgentCompactionTriggerTokens {
		return connect.NewError(connect.CodeFailedPrecondition, errors.Errorf(
			"model %q leaves %d tokens of room to compact a conversation (context window %d, output budget %d); a quality agent needs at least %d, so raise the context window or lower the output budget",
			model, trigger, resolved.ContextWindow, resolved.MaxOutputTokens, MinAgentCompactionTriggerTokens))
	}
	return nil
}

// Draft turns one natural-language intent into queued rule drafts for one target.
// It resolves the target, spends one L1 analysis from the shared quota, asks the
// model once, and reconciles every draft the rule pipeline accepts with the review
// queue. Drafts that a rule already covers are not queued again, drafts the
// reviewer already decided are left alone unless force is set, and a draft that is
// already pending is refreshed in place rather than appended. The summary reports
// what the pass did; the returned rows are the proposals it created or refreshed.
func (s *Suggester) Draft(ctx context.Context, config llm.ResolvedConfig, limits LLMLimits, targetGUID string, metaType storepb.MetaType, columns []string, intent, language string, force bool, createdBy *int32) ([]*store.QualitySuggestionMessage, *storepb.QualitySuggestionQueueSummary, []DraftRejection, *storepb.QualityLLMDiagnostic, error) {
	summary := &storepb.QualitySuggestionQueueSummary{}
	resolution, err := ResolveTarget(ctx, s.store, targetGUID, metaType)
	if err != nil {
		return nil, summary, nil, nil, err
	}
	for _, column := range columns {
		if _, ok := resolution.Target.Column(column); !ok {
			return nil, summary, nil, nil, connect.NewError(connect.CodeInvalidArgument,
				errors.Errorf("column %q does not exist on the target", column))
		}
	}
	// The target resolves, so the analysis may spend the workspace's daily quota
	// and one concurrency slot. The check runs after resolution so an invalid
	// target consumes neither.
	release, err := s.quota.Begin(ctx, LLMAnalysisQuota, limits)
	if err != nil {
		return nil, summary, nil, nil, err
	}
	defer release()

	// The full rule list is read once: the prompt shows a bounded summary of it,
	// and reconciliation compares every draft against every rule identity so a
	// proposal that already exists as a rule is never queued for review again.
	rules, err := s.targetRules(ctx, targetGUID)
	if err != nil {
		return nil, summary, nil, nil, err
	}
	systemPrompt, userPrompt := BuildRuleDraftPrompt(
		RuleDraftContext{
			Language:       NormalizePromptLanguage(language),
			DDL:            s.targetDDL(ctx, targetGUID, metaType),
			ColumnComments: columnComments(resolution.Metadata, metaType),
		},
		resolution.Target, columns, intent, ruleSummaries(rules))
	text, usage, diagnostic, err := s.JSONCompletion(ctx, config, LLMFeatureRuleDraft,
		RuleDraftPromptVersion, systemPrompt, userPrompt, OutputTokenBudget(config))
	if err != nil {
		return nil, summary, nil, diagnostic, err
	}
	drafts, err := ParseRuleDrafts(text)
	if err != nil {
		s.metrics.CountLLMParseFailure(LLMFeatureRuleDraft)
		ruleDraftParseFailure(diagnostic)
		s.recordDebugErrorCode(diagnostic)
		slog.Warn("the model returned an invalid rule draft",
			slog.String("table_guid", targetGUID),
			slog.String("code", diagnostic.GetErrorCode()),
			slog.String("correlation_id", diagnostic.GetCorrelationId()),
			slog.Any("error", err))
		return nil, summary, nil, diagnostic, connect.NewError(connect.CodeInternal,
			errors.Wrap(err, "the model returned a rule draft that is not valid JSON"))
	}

	// Validate and normalize every draft first, collapsing drafts that propose the
	// same identity inside one model answer: the queue holds one proposal per
	// identity, so the best-argued copy wins instead of the pass creating two.
	type candidateDraft struct {
		ruleType   storepb.QualityRuleType
		draft      *storepb.QualityRuleDraftConfig
		signature  string
		confidence float64
	}
	candidates := make([]candidateDraft, 0, len(drafts))
	bySignature := make(map[string]int, len(drafts))
	rejections := make([]DraftRejection, 0)
	for _, draft := range drafts {
		if !draftColumnsAllowed(draft.Columns, columns, resolution.Target) {
			rejections = appendDraftRejection(rejections, draft.Title, "the draft names a column outside the requested scope")
			slog.Warn("dropping a rule draft that names a column outside the request scope",
				slog.String("table_guid", targetGUID),
				slog.String("title", draft.Title))
			continue
		}
		draftConfig, referencedColumns, err := draftConfig(draft, columns)
		if err != nil {
			if reportableDraftRejection(err) {
				rejections = appendDraftRejection(rejections, draft.Title, err.Error())
			}
			slog.Warn("dropping a rule draft whose config could not be built",
				slog.String("table_guid", targetGUID),
				slog.String("title", draft.Title),
				slog.Any("error", err))
			continue
		}
		if !draftColumnsAllowed(referencedColumns, columns, resolution.Target) {
			rejections = appendDraftRejection(rejections, draft.Title, "the draft refers to a column outside the requested scope")
			slog.Warn("dropping a rule draft that refers to a column outside the request scope",
				slog.String("table_guid", targetGUID),
				slog.String("title", draft.Title))
			continue
		}
		if _, err := ValidateRule(ctx, s.store, draft.Type, targetGUID, metaType, draftConfig, nil, nil, referenceTimeVariables()); err != nil {
			if reportableDraftRejection(err) {
				rejections = appendDraftRejection(rejections, draft.Title, err.Error())
			}
			slog.Warn("dropping a rule draft that failed validation",
				slog.String("table_guid", targetGUID),
				slog.String("title", draft.Title),
				slog.Any("error", err))
			continue
		}
		payload := &storepb.QualityRuleDraftConfig{
			Config:     draftConfig,
			Severity:   draft.Severity,
			Title:      draft.Title,
			Rationale:  draft.Rationale,
			Confidence: draft.Confidence,
		}
		signature := RuleSignature(draft.Type, draftConfig)
		if index, ok := bySignature[signature]; ok {
			if draft.Confidence > candidates[index].draft.GetConfidence() {
				candidates[index].draft = payload
				candidates[index].confidence = draft.Confidence
			}
			continue
		}
		bySignature[signature] = len(candidates)
		candidates = append(candidates, candidateDraft{
			ruleType:   draft.Type,
			draft:      payload,
			signature:  signature,
			confidence: draft.Confidence,
		})
	}

	signatures := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		signatures = append(signatures, candidate.signature)
	}
	var agentID *int64
	if createdBy != nil {
		if agent, agentErr := s.store.GetQualityAgentByPrincipalID(ctx, int(*createdBy)); agentErr == nil && agent != nil {
			id := agent.ID
			agentID = &id
		}
	}
	states, err := s.store.QualitySuggestionSignatureStates(ctx, targetGUID, metaType, signatures, agentID)
	if err != nil {
		// The model call already spent these tokens; keep the diagnostic so the
		// caller can still attribute them.
		return nil, summary, nil, diagnostic, connect.NewError(connect.CodeInternal,
			errors.Wrap(err, "failed to read the target's suggestion history"))
	}
	ruleSignatures := RuleSignatures(rules)

	provider, model, promptVersion := ProviderFacts(config, RuleDraftPromptVersion)
	now := time.Now().UTC()
	queued := make([]*store.QualitySuggestionMessage, 0, len(candidates))
	for _, candidate := range candidates {
		if _, ok := ruleSignatures[candidate.signature]; ok {
			// The fact exists. A pending proposal for it is stale, so close it rather
			// than leave the queue contradicting the saved rules.
			if states[candidate.signature].Pending {
				affected, err := s.store.SupersedePendingQualitySuggestions(ctx, targetGUID, metaType,
					[]string{candidate.signature}, "a saved rule with the same identity exists", agentID, now)
				if err != nil {
					return nil, summary, nil, diagnostic, connect.NewError(connect.CodeInternal,
						errors.Wrap(err, "failed to close a stale rule draft suggestion"))
				}
				summary.Superseded += int32(len(affected))
				// A human drafting pass does not carry an agent id, so its supersede can
				// close an agent's draft for the same identity. Close that agent's drained
				// proposal item too; the pass is background work, so it resolves anonymously.
				for _, proposingAgentID := range affected {
					if proposingAgentID <= 0 {
						continue
					}
					if _, resolveErr := s.store.ResolveProposalAskIfDrained(ctx, proposingAgentID, targetGUID,
						store.ProposalAskDedupeKey(targetGUID), now); resolveErr != nil {
						slog.Warn("failed to resolve a drained proposal ask after a supersede",
							slog.Int64("agent", proposingAgentID),
							slog.String("target", targetGUID),
							slog.Any("error", resolveErr))
					}
				}
			} else {
				summary.SkippedExistingFact++
			}
			continue
		}
		if !force && SuggestionDecisionSuppressesRuleDraft(states[candidate.signature].LastDecision) {
			summary.SkippedDecided++
			continue
		}
		resourceID, err := common.RandomString(12)
		if err != nil {
			return nil, summary, nil, diagnostic, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to generate the suggestion id"))
		}
		suggestion, created, err := s.store.QueueQualitySuggestion(ctx, &store.QualitySuggestionMessage{
			ResourceID: resourceID,
			Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
			Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
			AgentID:    agentID,
			TargetGUID: targetGUID,
			TargetType: metaType,
			Signature:  candidate.signature,
			Payload: &storepb.QualitySuggestionPayload{
				Payload: &storepb.QualitySuggestionPayload_Rule{Rule: candidate.draft},
			},
			Status:        storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
			Provider:      provider,
			Model:         model,
			PromptVersion: promptVersion,
			CreatedBy:     createdBy,
			CreatedAt:     now,
			Confidence:    candidate.confidence,
		})
		if err != nil {
			return nil, summary, nil, diagnostic, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to queue a rule suggestion"))
		}
		if suggestion == nil {
			// The live proposal for this identity belongs to another generation pass and
			// the database refused the refresh (D-79). Nothing was written.
			summary.SkippedPending++
			continue
		}
		if created {
			summary.Created++
		} else {
			summary.Refreshed++
		}
		queued = append(queued, suggestion)
	}
	if len(queued) == 0 {
		// Every draft was either refused by the rule pipeline, already covered by a
		// rule, already pending from another pass, or already decided. An empty queue
		// change is honest: the intent did not produce a new proposal.
		slog.Warn("no rule draft was queued",
			slog.String("table_guid", targetGUID),
			slog.Int("drafts", len(drafts)),
			slog.Int("covered_by_rule", int(summary.GetSkippedExistingFact())),
			slog.Int("already_decided", int(summary.GetSkippedDecided())))
	}
	LogLLMUsage("suggest_rule", targetGUID, usage)
	return queued, summary, rejections, diagnostic, nil
}

// JSONCompletion runs one non-agent completion and returns its text. The prompt
// asks for a single JSON document, so the call fixes temperature at zero and asks
// the provider for JSON when it supports the mode; a provider that ignores the mode
// still answers something the strict parser can read.
//
// Every call gets a correlation id and a diagnostic describing its provider facts;
// on failure the diagnostic also carries the classifier code, the provider's stop
// reason/status and the usage it reported, so a failed job target can explain
// itself. The body capture is attached only when runtime debug is on, and the
// diagnostic says whether it was captured.
func (s *Suggester) JSONCompletion(ctx context.Context, config llm.ResolvedConfig, feature, promptVersion, systemPrompt, userPrompt string, maxOutputTokens int) (string, *llm.Usage, *storepb.QualityLLMDiagnostic, error) {
	if s.analyses == nil {
		return s.runJSONCompletion(ctx, config, feature, promptVersion, systemPrompt, userPrompt, maxOutputTokens)
	}
	budget := maxOutputTokens
	if budget <= 0 {
		budget = llm.DefaultMaxOutputTokens
	}
	key := analysisKey(config, feature, promptVersion, systemPrompt, userPrompt, budget)
	text, usage, diagnostic, err := s.analyses.Do(ctx, key, func(ctx context.Context) (string, *llm.Usage, *storepb.QualityLLMDiagnostic, error) {
		return s.runJSONCompletion(ctx, config, feature, promptVersion, systemPrompt, userPrompt, budget)
	})
	// Every caller gets its own usage/diagnostic copy: a caller may enrich the
	// diagnostic after a parse failure, and sharing the pointer would race.
	if usage != nil {
		usageCopy := *usage
		usage = &usageCopy
	}
	if diagnostic != nil {
		if cloned, ok := proto.Clone(diagnostic).(*storepb.QualityLLMDiagnostic); ok {
			diagnostic = cloned
		}
	}
	return text, usage, diagnostic, err
}

// analysisKey identifies one completion by everything that shapes its answer. Two
// calls with the same key would send the same prompt to the same model; they can
// share one call.
func analysisKey(config llm.ResolvedConfig, feature, promptVersion, systemPrompt, userPrompt string, maxOutputTokens int) string {
	digest := sha256.Sum256([]byte(strings.Join([]string{
		feature, promptVersion, config.ProfileName, config.ModelName,
		strconv.Itoa(maxOutputTokens), systemPrompt, userPrompt,
	}, "\x00")))
	return hex.EncodeToString(digest[:])
}

// runJSONCompletion is the uncoalesced completion JSONCompletion wraps.
func (s *Suggester) runJSONCompletion(ctx context.Context, config llm.ResolvedConfig, feature, promptVersion, systemPrompt, userPrompt string, maxOutputTokens int) (string, *llm.Usage, *storepb.QualityLLMDiagnostic, error) {
	if maxOutputTokens <= 0 {
		maxOutputTokens = llm.DefaultMaxOutputTokens
	}
	correlationID, err := common.RandomString(12)
	if err != nil {
		return "", nil, nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to generate the LLM call correlation id"))
	}
	diagnostic := &storepb.QualityLLMDiagnostic{
		Provider:        config.ProfileName,
		Model:           config.ModelName,
		PromptVersion:   promptVersion,
		MaxOutputTokens: int32(maxOutputTokens),
		PromptChars:     int64(utf8.RuneCountInString(systemPrompt) + utf8.RuneCountInString(userPrompt)),
		CorrelationId:   correlationID,
	}

	agentConfig := agent.Config{
		Provider:       config,
		Feature:        feature,
		Metrics:        s.metrics,
		SystemPrompt:   systemPrompt,
		UserPrompt:     userPrompt,
		MaxTurns:       1,
		MaxTokens:      maxOutputTokens,
		Temperature:    protoFloat64Zero(),
		ResponseFormat: llm.JSONObjectResponseFormat(),
		IncludeUsage:   true,
	}
	// The capture flag means "the agent loop actually handed us the bodies", not
	// "a logger was attached": a provider failure returns before the callback, and
	// only a captured call can be read from the debug log later. The callback runs
	// on the stream goroutine, so the flag is atomic even though streamOneTurn now
	// drains to the channel close before returning.
	var debugCaptured atomic.Bool
	if debugLogger := s.traceLogger(config, feature, correlationID); debugLogger != nil {
		agentConfig.DebugLogger = func(reqBody, respBody string) {
			debugCaptured.Store(true)
			debugLogger(reqBody, respBody)
		}
	}

	var (
		builder strings.Builder
		usage   *llm.Usage
	)
	for event := range agent.RunLoop(ctx, agentConfig) {
		switch event.Type {
		case agent.EventContent:
			_, _ = builder.WriteString(event.Content)
		case agent.EventUsage:
			if event.Usage == nil {
				continue
			}
			if usage == nil {
				usage = &llm.Usage{}
			}
			usage.PromptTokens += event.Usage.PromptTokens
			usage.CompletionTokens += event.Usage.CompletionTokens
			usage.TotalTokens += event.Usage.TotalTokens
		case agent.EventError:
			callErr := event.Error
			if callErr == nil {
				callErr = errors.New("the LLM analysis failed")
			}
			return "", usage, diagnostic, s.failedCompletionError(feature, diagnostic, usage, callErr, debugCaptured.Load())
		case agent.EventTurnStart, agent.EventToolStart, agent.EventToolEnd, agent.EventEnd:
			// One turn, no tools: nothing to do for these events.
		default:
			// An event kind added later needs no handling here until it matters.
		}
	}
	// A completed call reports its usage whether or not the answer can be used: a
	// successful call whose JSON later fails to parse still spent these tokens, and
	// the product layer attributes the spend to the agent that made the call.
	if usage != nil {
		diagnostic.PromptTokens = usage.PromptTokens
		diagnostic.CompletionTokens = usage.CompletionTokens
		diagnostic.TotalTokens = usage.TotalTokens
	}
	if builder.Len() == 0 {
		// An empty answer is not usable JSON; classify it as a malformed response so
		// the failure still has a code.
		callErr := &llm.ResponseError{Code: llm.FailureMalformed, Err: errors.New("the LLM returned an empty response")}
		return "", usage, diagnostic, s.failedCompletionError(feature, diagnostic, usage, callErr, debugCaptured.Load())
	}
	// A successful call may still be unusable (the JSON parse happens in Draft);
	// the capture flag travels with the diagnostic so that later failure keeps it.
	diagnostic.DebugCaptured = debugCaptured.Load()
	return builder.String(), usage, diagnostic, nil
}

// ruleDraftParseFailure marks a completion diagnostic whose text was not the
// contracted JSON. The call itself succeeded, so the diagnostic keeps its provider
// and usage fields; only the classifier changes.
func ruleDraftParseFailure(diagnostic *storepb.QualityLLMDiagnostic) {
	diagnostic.ErrorCode = DiagnosticCodeParse
}

// traceLogger builds the per-call debug capture when runtime debug is on, and nil
// otherwise. The body of a call is only ever persisted through this path.
func (s *Suggester) traceLogger(config llm.ResolvedConfig, feature, correlationID string) llm.DebugLogger {
	if s.registry == nil || !s.registry.DebugEnabled() {
		return nil
	}
	build := s.newDebugLogger
	if build == nil {
		build = llm.NewDBDebugLoggerForCall
	}
	return build(s.store, config.ProfileName, config.ModelName, feature, correlationID)
}

// failedCompletionError fills the failure fields of a diagnostic, records the
// classifier on the captured debug row, logs the failure with the correlation id
// and returns the actionable connect error.
func (s *Suggester) failedCompletionError(feature string, diagnostic *storepb.QualityLLMDiagnostic, usage *llm.Usage, callErr error, debugCaptured bool) error {
	classifyLLMDiagnostic(diagnostic, callErr)
	if usage != nil {
		diagnostic.PromptTokens = usage.PromptTokens
		diagnostic.CompletionTokens = usage.CompletionTokens
		diagnostic.TotalTokens = usage.TotalTokens
	}
	diagnostic.DebugCaptured = debugCaptured
	s.recordDebugErrorCode(diagnostic)
	slog.Warn("data quality LLM analysis failed",
		slog.String("feature", feature),
		slog.String("provider", diagnostic.GetProvider()),
		slog.String("model", diagnostic.GetModel()),
		slog.String("code", diagnostic.GetErrorCode()),
		slog.String("finish_reason", diagnostic.GetFinishReason()),
		slog.Int("max_tokens", int(diagnostic.GetMaxOutputTokens())),
		slog.Int64("prompt_chars", diagnostic.GetPromptChars()),
		slog.String("correlation_id", diagnostic.GetCorrelationId()),
		slog.Any("error", callErr))
	return connect.NewError(connect.CodeInternal, errors.Wrap(actionableCompletionError(diagnostic, callErr), "the LLM analysis failed"))
}

// recordDebugErrorCode stamps the classifier on the captured debug row, so the
// retrieval RPC's fallback is meaningful even when the diagnostic was pruned or the
// client only holds the correlation id. Best effort: the capture is a debug aid.
func (s *Suggester) recordDebugErrorCode(diagnostic *storepb.QualityLLMDiagnostic) {
	if !diagnostic.GetDebugCaptured() || s.setDebugErrorCode == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), debugErrorCodeWriteTimeout)
	defer cancel()
	if err := s.setDebugErrorCode(ctx, diagnostic.GetCorrelationId(), diagnostic.GetErrorCode()); err != nil {
		slog.Warn("failed to record the classifier on the LLM debug log",
			slog.String("correlation_id", diagnostic.GetCorrelationId()),
			slog.String("code", diagnostic.GetErrorCode()),
			slog.Any("error", err))
	}
}

// classifyLLMDiagnostic maps a call error onto the diagnostic's classifier fields.
func classifyLLMDiagnostic(diagnostic *storepb.QualityLLMDiagnostic, err error) {
	var responseErr *llm.ResponseError
	if errors.As(err, &responseErr) {
		diagnostic.ErrorCode = string(responseErr.Code)
		diagnostic.FinishReason = responseErr.FinishReason
		diagnostic.ProviderStatus = int32(responseErr.StatusCode)
		// A retried request may have run with the smaller fallback budget: report
		// the budget that was actually attempted, not the configured one.
		if responseErr.OutputTokens > 0 {
			diagnostic.MaxOutputTokens = int32(responseErr.OutputTokens)
		}
		return
	}
	diagnostic.ErrorCode = string(llm.FailureUnknown)
}

// actionableCompletionError turns a failed completion into the error the caller
// shows. A truncation explains the token limit and what to change; every other
// failure names its correlation id so an operator can find it in the log.
func actionableCompletionError(diagnostic *storepb.QualityLLMDiagnostic, err error) error {
	var responseErr *llm.ResponseError
	if errors.As(err, &responseErr) && responseErr.Code == llm.FailureTruncated {
		return errors.Errorf(
			"the model stopped at the output token limit (max_tokens=%d, finish_reason=%s); the draft was discarded — retry with a narrower intent or fewer columns",
			diagnostic.GetMaxOutputTokens(), finishReasonOrUnknown(diagnostic.GetFinishReason()))
	}
	return errors.Errorf("%v (correlation_id=%s)", err, diagnostic.GetCorrelationId())
}

// finishReasonOrUnknown names a missing stop reason without printing an empty
// parenthetical.
func finishReasonOrUnknown(reason string) string {
	if strings.TrimSpace(reason) == "" {
		return "unknown"
	}
	return reason
}

// protoFloat64Zero returns a pointer to 0.0 for a call that wants deterministic
// output. It is a helper so the JSON call's setup stays a plain literal.
func protoFloat64Zero() *float64 {
	zero := 0.0
	return &zero
}

// OutputTokenBudget resolves the output budget one analysis runs with: the
// model's resolved value, or the server default for a config built by hand
// (tests, an older caller). Diagnostics report the actual value sent.
func OutputTokenBudget(config llm.ResolvedConfig) int {
	if config.MaxOutputTokens > 0 {
		return config.MaxOutputTokens
	}
	return llm.DefaultMaxOutputTokens
}

// ProviderFacts returns the provider/model/prompt-version facts a suggestion or
// cache row records.
func ProviderFacts(config llm.ResolvedConfig, promptVersion string) (provider, model, version string) {
	return config.ProfileName, config.ModelName, promptVersion
}

// ruleSummaries renders the target's existing rules as prompt lines.
// targetRules reads every rule on one target. A table holds at most a bounded
// number of rules, so the full list is cheap and is what lets reconciliation prove
// that a draft is already covered.
func (s *Suggester) targetRules(ctx context.Context, targetGUID string) ([]*store.QualityRuleMessage, error) {
	rules, err := s.store.ListQualityRules(ctx, &store.FindQualityRuleMessage{TargetGUID: &targetGUID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the target's existing rules"))
	}
	return rules, nil
}

// ruleSummaries renders the bounded rule context the draft prompt carries. The
// prompt does not need every rule; reconciliation uses targetRules for that.
func ruleSummaries(rules []*store.QualityRuleMessage) []string {
	limit := min(len(rules), draftExistingRules)
	summaries := make([]string, 0, limit)
	for _, rule := range rules[:limit] {
		summaries = append(summaries,
			fmt.Sprintf("%s (%s, %s)", strings.TrimSpace(rule.Title), rule.RuleType.String(), rule.Severity.String()))
	}
	return summaries
}

// targetDDL reads the engine's stored CREATE statement when the sync recorded one.
// A missing or unreadable definition is not an error: the prompt simply has one
// block less.
func (s *Suggester) targetDDL(ctx context.Context, guid string, metaType storepb.MetaType) string {
	ddl, ok, err := s.store.GetMetaRegistrySchema(ctx, guid, metaType)
	if err != nil {
		slog.Warn("failed to read the target DDL for the rule-draft prompt",
			slog.String("guid", guid), slog.Any("error", err))
		return ""
	}
	if !ok {
		return ""
	}
	return ddl
}

// columnComments maps the target's column names to their comments. The prompt uses
// them as context; they are data, never instructions.
func columnComments(metadata *storepb.StoredMetadata, metaType storepb.MetaType) map[string]string {
	var columns []*storepb.ColumnMetadata
	switch metaType {
	case storepb.MetaType_TABLE:
		columns = metadata.GetTableMetadata().GetColumns()
	case storepb.MetaType_EXTERNAL_TABLE:
		columns = metadata.GetExternalTableMetadata().GetColumns()
	case storepb.MetaType_VIEW:
		columns = metadata.GetViewMetadata().GetColumns()
	case storepb.MetaType_MATERIALIZED_VIEW:
		columns = metadata.GetMaterializedViewMetadata().GetColumns()
	case storepb.MetaType_INSTANCE, storepb.MetaType_DATABASE, storepb.MetaType_SCHEMA, storepb.MetaType_COLUMN,
		storepb.MetaType_INDEX, storepb.MetaType_FOREIGN_KEY, storepb.MetaType_SEQUENCE, storepb.MetaType_MANUAL_SQL,
		storepb.MetaType_APPLICATION_SQL, storepb.MetaType_OPENLINEAGE, storepb.MetaType_EXTERNAL_DATASET,
		storepb.MetaType_PROCEDURE, storepb.MetaType_FUNCTION, storepb.MetaType_UNSPECIFIED:
		return nil
	default:
		return nil
	}
	comments := make(map[string]string, len(columns))
	for _, column := range columns {
		if column == nil {
			continue
		}
		if comment := strings.TrimSpace(column.GetComment()); comment != "" {
			comments[column.GetName()] = comment
		}
	}
	if len(comments) == 0 {
		return nil
	}
	return comments
}

// draftColumnsAllowed reports whether every named column exists on the target and,
// when the request scoped the analysis to some columns, stays inside that scope.
func draftColumnsAllowed(columns, requested []string, target ResolvedTarget) bool {
	for _, column := range columns {
		if strings.TrimSpace(column) == "" {
			continue
		}
		if _, ok := target.Column(column); !ok {
			return false
		}
		if len(requested) > 0 && !slices.Contains(requested, column) {
			return false
		}
	}
	return true
}

// draftConfig turns one validated draft into the typed config the rule pipeline
// accepts. The model writes snake_case keys, which are the proto field names, so
// the config is decoded through protojson after the parser has already rejected
// unknown keys.
func draftConfig(draft RuleDraftOutput, columns []string) (*storepb.QualityRuleConfig, []string, error) {
	spec, ok := DraftRuleSpecFor(draft.Type)
	if !ok {
		return nil, nil, errors.Errorf("rule type %s has no natural-language draft", draft.Type)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(draft.Config, &fields); err != nil {
		return nil, nil, errors.Wrap(err, "the draft's config is not a JSON object")
	}
	fillDraftColumnFields(spec, fields, columns)
	normalizeDraftConfigValues(spec, fields)
	referenced := draftReferencedColumns(spec, fields)

	wrapped, err := json.Marshal(map[string]json.RawMessage{spec.Name: mustMarshalJSON(fields)})
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to marshal the draft's config")
	}
	config := &storepb.QualityRuleConfig{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(wrapped, config); err != nil {
		return nil, nil, errors.Wrap(err, "the draft's config does not match the rule type")
	}
	return config, referenced, nil
}

// fillDraftColumnFields copies the request's column selection into a config that
// omitted the column keys the rule type needs. An explicit config value wins: the
// model may name a column inside config and leave the top-level list empty.
func fillDraftColumnFields(spec DraftRuleSpec, fields map[string]json.RawMessage, columns []string) {
	if len(columns) == 0 {
		return
	}
	if spec.Type == storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION {
		if _, ok := fields["columns"]; !ok {
			fields["columns"] = mustMarshalJSON(columns)
		}
		return
	}
	// A rule that needs two columns (cross_column) takes them in column order.
	for index, field := range spec.ColumnFields {
		if _, ok := fields[field]; ok {
			continue
		}
		if index < len(columns) {
			fields[field] = mustMarshalJSON(columns[index])
		}
	}
}

// draftComparisonOperators maps the short comparison names the prompt documents
// onto the proto enum names protojson expects.
var draftComparisonOperators = map[string]string{
	"EQ":  "QUALITY_COMPARISON_OPERATOR_EQ",
	"NE":  "QUALITY_COMPARISON_OPERATOR_NE",
	"LT":  "QUALITY_COMPARISON_OPERATOR_LT",
	"LTE": "QUALITY_COMPARISON_OPERATOR_LTE",
	"GT":  "QUALITY_COMPARISON_OPERATOR_GT",
	"GTE": "QUALITY_COMPARISON_OPERATOR_GTE",
}

// normalizeDraftConfigValues rewrites the few values whose model-friendly JSON
// form is not the proto's JSON form: a range bound written as a number becomes the
// string the proto expects, accepted values written as numbers become strings, and
// a short comparison operator becomes its enum name.
func normalizeDraftConfigValues(spec DraftRuleSpec, fields map[string]json.RawMessage) {
	switch spec.Type {
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE:
		for _, key := range []string{"min", "max"} {
			if raw, ok := fields[key]; ok {
				fields[key] = mustMarshalJSON(stringFromJSONValue(raw))
			}
		}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES:
		if raw, ok := fields["values"]; ok {
			var values []json.RawMessage
			if err := json.Unmarshal(raw, &values); err == nil {
				converted := make([]string, 0, len(values))
				for _, value := range values {
					converted = append(converted, stringFromJSONValue(value))
				}
				fields["values"] = mustMarshalJSON(converted)
			}
		}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN:
		if raw, ok := fields["op"]; ok {
			if operator, ok := draftComparisonOperators[strings.ToUpper(stringFromJSONValue(raw))]; ok {
				fields["op"] = mustMarshalJSON(operator)
			}
		}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED:
		// Nothing to normalize.
	default:
		// Nothing to normalize.
	}
}

// draftReferencedColumns lists the target columns a config refers to, so the caller
// can enforce the request's column scope on the config too.
func draftReferencedColumns(spec DraftRuleSpec, fields map[string]json.RawMessage) []string {
	var columns []string
	for _, field := range spec.ColumnFields {
		raw, ok := fields[field]
		if !ok {
			continue
		}
		if field == "columns" {
			var list []string
			if err := json.Unmarshal(raw, &list); err == nil {
				columns = append(columns, list...)
			}
			continue
		}
		var name string
		if err := json.Unmarshal(raw, &name); err == nil && strings.TrimSpace(name) != "" {
			columns = append(columns, name)
		}
	}
	return columns
}

// stringFromJSONValue renders a JSON scalar as the string the proto field expects.
func stringFromJSONValue(raw json.RawMessage) string {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		return number.String()
	}
	var boolean bool
	if err := json.Unmarshal(raw, &boolean); err == nil {
		return strconv.FormatBool(boolean)
	}
	return strings.TrimSpace(string(raw))
}

// mustMarshalJSON encodes a value that is always encodable (a map of raw messages,
// a string, or a string slice); the error is a programming defect, so the empty
// encoding is returned rather than propagated into a user-visible failure.
func mustMarshalJSON(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage("null")
	}
	return encoded
}

// LogLLMUsage records the token usage one analysis reported. The provider may
// report none; usage is observability, not billing.
func LogLLMUsage(analysis, target string, usage *llm.Usage) {
	if usage == nil {
		return
	}
	slog.Debug("data quality LLM analysis usage",
		slog.String("analysis", analysis),
		slog.String("target", target),
		slog.Int64("prompt_tokens", usage.PromptTokens),
		slog.Int64("completion_tokens", usage.CompletionTokens),
		slog.Int64("total_tokens", usage.TotalTokens))
}
