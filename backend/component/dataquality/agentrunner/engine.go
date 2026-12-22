// Package agentrunner is the wake engine of the built-in quality agent.
//
// A session is one target's long-lived conversation. One wake appends a user message,
// rebuilds the model input from the stored transcript, gives the model one bounded
// turn (or runs the deterministic survey when no model is configured) and records every
// assistant message, tool call and tool result as it happens. The next wake continues
// the same conversation; the runner owns when that next wake is.
package agentrunner

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/common/resource"
	"github.com/Ranxy/metaxisdata/backend/component/agent"
	"github.com/Ranxy/metaxisdata/backend/component/agent/tool"
	"github.com/Ranxy/metaxisdata/backend/component/agentsandbox"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentlang"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentpolicy"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	"github.com/Ranxy/metaxisdata/backend/component/llm"
	reportcomponent "github.com/Ranxy/metaxisdata/backend/component/report"
	"github.com/Ranxy/metaxisdata/backend/component/tools/quality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// modelMaxTurns bounds one wake's LLM calls. A wake that investigates a batch of checks
	// and writes what it concluded needs room: a report or a triage pass is drafted over
	// dozens of turns, and a model cut off mid-investigation leaves the work half done. The
	// conversation is bounded by compaction and by the wake deadline, so this is the last
	// line of defence against a runaway loop, not a cost control.
	modelMaxTurns = 120
	// blockedThreshold is how many consecutive wakes must report the same blocker
	// before the session parks for a person.
	blockedThreshold = 3
	// maxConversationMessages bounds one wake's transcript read; compaction keeps the
	// real context well below this.
	maxConversationMessages = 2000
	// maxActivityToolNames and maxActivityDetailRunes bound what one phase write
	// records for a tool batch: a status line, not a trace.
	maxActivityToolNames   = 3
	maxActivityDetailRunes = 200
	// maxReasoningRunes bounds one assistant row's display-only reasoning. It is
	// never sent back, so this only protects the transcript table and the read API
	// from a provider that returns an unbounded reasoning block.
	maxReasoningRunes = 64 * 1024
)

// Store is the slice of *store.Store the engine needs.
type Store interface {
	ListQualityRules(ctx context.Context, find *store.FindQualityRuleMessage) ([]*store.QualityRuleMessage, error)
	ListQualityRulesByIDs(ctx context.Context, ids []int64) ([]*store.QualityRuleMessage, error)
	GetQualityContract(ctx context.Context, targetGUID string, targetType storepb.MetaType) (*store.QualityContractMessage, error)
	ListQualityExecutions(ctx context.Context, find *store.FindQualityExecutionMessage) ([]*store.QualityExecutionMessage, error)
	GetQualityExecution(ctx context.Context, id int64) (*store.QualityExecutionMessage, error)
	ListQualityIssues(ctx context.Context, find *store.FindQualityIssueMessage) ([]*store.QualityIssueMessage, error)
	FindQualityNumberedEntities(ctx context.Context, numbers []int64) ([]*store.QualityNumberedEntity, error)
	ListQualityMemories(ctx context.Context, find *store.FindQualityMemoryMessage) ([]*store.QualityMemoryMessage, error)
	CreateQualityMemory(ctx context.Context, input *store.CreateQualityMemoryInput) (*store.QualityMemoryMessage, error)
	AppendQualityAgentTranscriptMessage(ctx context.Context, input *store.QualityAgentTranscriptMessage) (*store.QualityAgentTranscriptMessage, error)
	ListQualityAgentTranscriptMessages(ctx context.Context, find *store.FindQualityAgentTranscriptMessage) ([]*store.QualityAgentTranscriptMessage, error)
	LatestQualityAgentOwnerChatMessage(ctx context.Context, sessionID int64) (time.Time, string, bool, error)
	CreateQualityAgentFile(ctx context.Context, input *store.CreateQualityAgentFileInput) (*store.QualityAgentFile, error)
	GetQualityAgentFileBySessionKey(ctx context.Context, sessionID int64, idempotencyKey string) (*store.QualityAgentFile, error)
	ListQualityAgentFilesByResourceIDs(ctx context.Context, sessionID int64, resourceIDs []string) ([]*store.QualityAgentFile, error)
	MarkQualityAgentFileReady(ctx context.Context, id int64, readyAt time.Time) error
	ReclaimUnreferencedQualityAgentFile(ctx context.Context, id int64) (*store.QualityAgentFile, error)
	UpdateQualityAgentSessionCompaction(ctx context.Context, resourceID, summary string, throughSeq int64) (bool, error)
	UpdateQualityAgentSessionContextUsage(ctx context.Context, resourceID string, usage *storepb.QualityAgentSessionContextUsage) (bool, error)
	SetQualityAgentSessionActivity(ctx context.Context, resourceID string, state storepb.QualityAgentActivityState, detail string, turn int32, at, leaseUntil time.Time) (bool, error)
	UpdateQualityAgentSystemMessage(ctx context.Context, sessionID int64, content string) (bool, error)
	GetUserByID(ctx context.Context, id int) (*store.UserMessage, error)
	GetQualityAgentByID(ctx context.Context, id int64) (*store.QualityAgentMessage, error)
	ListQualityAgentDatabases(ctx context.Context, agentID int64) ([]string, error)
	CountQualityRules(ctx context.Context, find *store.FindQualityRuleMessage) (int, error)
	ListQualityAgents(ctx context.Context) ([]*store.QualityAgentMessage, error)
	QualityAgentEnrollmentSummary(ctx context.Context, workspaceID string, agentID int64) ([]*store.QualityAgentDatabaseEnrollmentSummary, error)
	ListQualityAgentEnrollments(ctx context.Context, find *store.FindQualityAgentEnrollmentMessage) ([]*store.QualityAgentEnrollmentMessage, error)
	ListQualitySuggestions(ctx context.Context, find *store.FindQualitySuggestionMessage) ([]*store.QualitySuggestionMessage, error)
	GetQualityAgentAdoptionStatus(ctx context.Context, agentID int64, now time.Time) (*store.QualityAgentAdoptionStatusMessage, error)
	ListOpenQualityAgentCasesByTarget(ctx context.Context, agentID int64, targetGUID string, limit int) ([]*store.QualityAgentCaseMessage, error)
	GetQualityAgentParticipation(ctx context.Context, agentID int64, databaseRef, targetGUID string) (*store.QualityAgentParticipationLevels, error)
	GetQualityAgentEnrollmentByTarget(ctx context.Context, workspaceID string, agentID int64, targetGUID string) (*store.QualityAgentEnrollmentMessage, error)

	GetQualityAgentConversation(ctx context.Context, agentID int64) (*store.QualityAgentSessionMessage, error)
	GetQualityAgentSessionByID(ctx context.Context, id int64) (*store.QualityAgentSessionMessage, error)
	GetQualityAgentSubagentByAddress(ctx context.Context, agentID int64, address string) (*store.QualityAgentSessionMessage, error)
	ListQualityAgentSessions(ctx context.Context, find *store.FindQualityAgentSessionMessage) ([]*store.QualityAgentSessionMessage, error)
	DeliverQualityAgentMessage(ctx context.Context, session *store.QualityAgentSessionMessage, input *store.QualityAgentTranscriptMessage) (*store.QualityAgentTranscriptMessage, error)
	AdvanceQualityAgentSessionWake(ctx context.Context, resourceID string, now time.Time) (bool, error)
	HasActionableQualityExecutionsSince(ctx context.Context, targetGUID string, since time.Time) (bool, error)

	// The group lane (COLLAB): bound rooms, their messages and thread cursors.
	GetQualityAgentConversationByResourceID(ctx context.Context, resourceID string) (*store.QualityAgentConversationMessage, error)
	GetQualityAgentConversationByID(ctx context.Context, id int64) (*store.QualityAgentConversationMessage, error)
	ListQualityAgentConversations(ctx context.Context, find *store.FindQualityAgentConversationMessage) ([]*store.QualityAgentConversationMessage, error)
	GetQualityAgentActiveGroupBindingByConversation(ctx context.Context, conversationID int64) (*store.QualityAgentGroupBindingMessage, error)
	ListQualityAgentRoomMessages(ctx context.Context, find *store.FindQualityAgentRoomMessage) ([]*store.QualityAgentRoomMessage, error)
	CreateQualityAgentRoomMessageBumpVersion(ctx context.Context, input *store.CreateQualityAgentRoomMessageInput) (*store.QualityAgentRoomMessage, error)
	GetQualityAgentRoomMessageByResourceID(ctx context.Context, conversationID int64, resourceID string) (*store.QualityAgentRoomMessage, error)
	GetQualityAgentRoomMessageByID(ctx context.Context, id int64) (*store.QualityAgentRoomMessage, error)
	GetQualityAgentRoomCursor(ctx context.Context, agentID, conversationID int64) (int64, bool, error)
	ListQualityAgentUnreadGroupRooms(ctx context.Context, agentID int64, includeGuests bool, limit int) ([]*store.QualityAgentGroupRoomUpdate, error)
	ListQualityAgentUnreadGroupMessages(ctx context.Context, agentID, conversationID, afterVersion int64, includeGuests bool, limit int) ([]*store.QualityAgentRoomMessage, error)
	ListQualityAgentGroupThreadUpdates(ctx context.Context, agentID int64, includeGuests bool) ([]*store.QualityAgentThreadUpdate, error)
	HasQualityAgentUnreadGroupWork(ctx context.Context, agentID int64, includeGuests bool) (bool, error)
	ResolveQualityAgentThreadRoot(ctx context.Context, conversationID int64, externalThreadID, rootExternalID, parentExternalID string) (*int64, error)
	IsQualityAgentThreadParticipant(ctx context.Context, conversationID, threadRootMessageID, agentID int64) (bool, error)
	GetQualityAgentThreadProcessedVersion(ctx context.Context, conversationID, threadRootMessageID, agentID int64) (int64, bool, error)
	ListQualityAgentThreadMessages(ctx context.Context, conversationID, threadRootMessageID, afterVersion int64, limit int) ([]*store.QualityAgentRoomMessage, error)
	AckQualityAgentRoom(ctx context.Context, agentID, conversationID, processedVersion int64, includeGuests bool) (*store.QualityAgentRoomAckResult, error)
	AckQualityAgentThread(ctx context.Context, agentID, conversationID, threadRootMessageID, processedVersion int64) (int64, error)
	ReplyQualityAgentRoom(ctx context.Context, input *store.QualityAgentRoomReplyInput) (*store.QualityAgentRoomReplyResult, error)

	CreateQualityAgentRequest(ctx context.Context, message *store.QualityAgentRequestMessage) (*store.QualityAgentRequestMessage, bool, error)
	RaiseQualityAgentRequest(ctx context.Context, message *store.QualityAgentRequestMessage, lead *store.QualityAgentSessionMessage, notice *store.QualityAgentTranscriptMessage) (*store.QualityAgentRequestMessage, bool, error)
	AnswerQualityAgentRequestAtomic(ctx context.Context, resourceID string, fromStatus store.QualityAgentRequestStatus, answer string, subagent *store.QualityAgentSessionMessage, message *store.QualityAgentTranscriptMessage, at time.Time) (*store.QualityAgentRequestMessage, *store.QualityAgentTranscriptMessage, bool, error)
	GetQualityAgentRequestByResourceID(ctx context.Context, resourceID string) (*store.QualityAgentRequestMessage, error)
	GetQualityAgentCaseByResourceID(ctx context.Context, resourceID string) (*store.QualityAgentCaseMessage, error)
	ListQualityAgentRequests(ctx context.Context, agentID int64, statuses []store.QualityAgentRequestStatus, targetGUID string, limit int) ([]*store.QualityAgentRequestMessage, error)
	ListQualityAgentOpenQuestions(ctx context.Context, agentID int64, targetGUID string, limit int) ([]*store.QualityAgentRequestMessage, error)
	ListQualityAgentRequestsByAskIDs(ctx context.Context, askIDs []int64) (map[int64][]*store.QualityAgentRequestMessage, error)
	UpdateQualityAgentRequestStatus(ctx context.Context, resourceID string, from, to store.QualityAgentRequestStatus, askID *int64, resolution string, resolvedBy *int32, at time.Time) (*store.QualityAgentRequestMessage, bool, error)
	ResolveQualityAgentRequestsForCase(ctx context.Context, agentID int64, caseResourceID string, at time.Time) (int64, error)

	CreateQualityAgentAsk(ctx context.Context, message *store.QualityAgentAskMessage) (*store.QualityAgentAskMessage, error)
	CreateQualityAgentAskDeduped(ctx context.Context, ask *store.QualityAgentAskMessage, lead *store.QualityAgentSessionMessage, message *store.QualityAgentTranscriptMessage, requests []*store.QualityAgentRequestMessage, at time.Time) (*store.QualityAgentAskMessage, bool, error)
	ResolveQualityAgentAskIfDrained(ctx context.Context, askID int64, at time.Time) (bool, error)
	GetQualityAgentAskByResourceID(ctx context.Context, resourceID string) (*store.QualityAgentAskMessage, error)
	ListQualityAgentAsks(ctx context.Context, agentID int64, statuses []store.QualityAgentAskStatus, limit int) ([]*store.QualityAgentAskMessage, error)
	ListQualityAgentAsksByIDs(ctx context.Context, ids []int64) (map[int64]*store.QualityAgentAskMessage, error)
	ResolveQualityAgentAsk(ctx context.Context, resourceID string, status store.QualityAgentAskStatus, at time.Time) (bool, error)
	CancelQualityAgentAskAtomic(ctx context.Context, resourceID string, message *store.QualityAgentTranscriptMessage, at time.Time) (*store.QualityAgentAskMessage, *store.QualityAgentTranscriptMessage, int64, error)
}

// Chat runs the LLM tool loop. Production passes agent.RunLoop; a test drives the
// engine with a scripted event stream.
type Chat func(ctx context.Context, cfg agent.Config) <-chan agent.Event

// ResolveModel reports the LLM configuration of one agent, or ok=false when that
// agent has no usable model (no selection, a stale one, or disabled analysis).
type ResolveModel func(ctx context.Context, agent *store.QualityAgentMessage) (llm.ResolvedConfig, bool, error)

// Engine runs one wake of one session.
type Engine struct {
	store        Store
	now          func() time.Time
	chat         Chat
	resolveModel ResolveModel
	metrics      *metrics.Metrics
	// tableContext and draftChecks are the optional triage capabilities. A process that
	// does not wire them still runs; a triage wake reports the missing capability
	// instead of pretending to have analysed the table.
	tableContext TableContextReader
	draftChecks  DraftChecksFunc
	// evidence is the application-layer read the evidence tools use. It is wired
	// after the service exists, like adoption, because the engine is constructed
	// first.
	evidence quality.AgentEvidence
	// control applies a state change to one case. It is a setter for the same reason.
	control quality.ControlFunc
	// run executes one check now. It is a setter for the same reason.
	run quality.RunFunc
	// propose records one proposed change for the owner. It is a setter for the same reason.
	propose quality.ProposeFunc
	// revise applies a case's deterministic repair. It is a setter for the same reason.
	revise quality.ReviseFunc
	// flag records the agent's own objection to a draft it queued. It is a setter for the same reason.
	flag quality.FlagFunc
	// withdraw retracts a pending draft the agent queued. It is a setter for the same reason.
	withdraw quality.WithdrawFunc
	// escalate hands one work item to a person. It is a setter for the same reason.
	escalate quality.EscalateFunc
	// adoption applies the agent's auto-adoption guardrails after a target wake that queued drafts.
	adoption AdoptionFunc
	// ownerAdoption executes an owner-requested adoption from the model tool. A
	// process that does not wire it keeps the tool out of reach.
	ownerAdoption OwnerAdoptionFunc
	// actionApproval freezes a group-lane publish request into an owner-approved
	// plan. A process that does not wire it refuses publish requests.
	actionApproval dataquality.AgentActionApprovalFunc
	// checker enforces each tool's IAM permission against the session's agent
	// principal. A process that does not wire it skips the check; production wires
	// it, because an in-process tool call does not pass the RPC ACL interceptor.
	checker tool.PermissionChecker
	// maxParallelReads bounds concurrent parallel-safe tool calls in one batch.
	maxParallelReads int
	// auditSink records side-effecting tool calls in the deployment ledger.
	auditSink tool.AuditSink
	// askNotifier rings the owner's inbox when the lead asks a question. It is a
	// setter because the service that owns notifications is built after the engine.
	askNotifier AskNotifier
	// sandbox owns the per-session workspace the owner conversation drafts reports
	// in. A process that does not wire it keeps every workspace tool out of reach.
	sandbox *agentsandbox.Manager
	// fileStore stores the bytes of the files the owner conversation delivers. A
	// process that does not wire it keeps the upload tool out of reach; the
	// delivery tools stay available because attaching an already uploaded file
	// does not need the backend.
	fileStore *filestore.Registry
	// reports creates the durable report artifact publish_report delivers. A
	// process that does not wire it keeps the publish tool out of reach.
	reports ReportCreator
	// settingsLoader reads the workspace data quality settings the group lane
	// needs (the guest switch). A process that does not wire it reads the
	// defaults, so guests stay out of the group lane rather than the read failing.
	settingsLoader func(ctx context.Context) (dataquality.Settings, error)
}

// ReportCreator is the report component's create path, narrowed so the engine
// stays independent of the storage backend.
type ReportCreator interface {
	Create(ctx context.Context, input *reportcomponent.CreateInput) (*store.ReportMessage, bool, error)
}

// AskNotice is one owner-facing question the lead just asked. RequestCount and
// Targets let the notification name what the answer will unblock.
type AskNotice struct {
	AgentID      int64
	Ask          *store.QualityAgentAskMessage
	RequestCount int
	Targets      []string
}

// AskNotifier delivers the doorbell behind an ask. A failed delivery must never fail
// the wake: the ask row is the durable to-do.
type AskNotifier func(ctx context.Context, notice AskNotice)

// SetAskNotifier wires the owner notification after the service exists.
func (e *Engine) SetAskNotifier(notifier AskNotifier) {
	e.askNotifier = notifier
}

// SetAdoption wires the auto-adoption pass after the API service exists. The
// engine is constructed before the service that owns the rule-creation path, so
// this is a setter rather than an option.
func (e *Engine) SetAdoption(adoption AdoptionFunc) {
	e.adoption = adoption
}

// SetEvidence wires the application-layer evidence read after the API service
// exists, for the same reason SetAdoption is a setter. Without it the evidence tools
// report that the read is not configured instead of falling back to a store query.
func (e *Engine) SetEvidence(evidence quality.AgentEvidence) {
	e.evidence = evidence
}

// SetControl wires the control verb after the API service exists, for the same reason
// SetAdoption is a setter. Without it the control tool reports that the verb is not configured
// instead of silently doing nothing.
func (e *Engine) SetControl(control quality.ControlFunc) {
	e.control = control
}

// SetRun wires the diagnostic run verb after the API service exists, for the same reason
// SetAdoption is a setter.
func (e *Engine) SetRun(run quality.RunFunc) {
	e.run = run
}

// SetPropose wires the proposal verb after the API service exists, for the same reason
// SetAdoption is a setter. Without it the tool reports that the verb is not configured instead
// of quietly doing nothing.
func (e *Engine) SetPropose(propose quality.ProposeFunc) {
	e.propose = propose
}

// SetRevise wires the repair verb after the API service exists, for the same reason SetAdoption is
// a setter.
func (e *Engine) SetRevise(revise quality.ReviseFunc) {
	e.revise = revise
}

// SetFlag wires the draft-flagging verb after the API service exists, for the same reason
// SetAdoption is a setter.
func (e *Engine) SetFlag(flag quality.FlagFunc) {
	e.flag = flag
}

// SetWithdraw wires the draft-withdrawal verb after the API service exists, for the same
// reason SetAdoption is a setter.
func (e *Engine) SetWithdraw(withdraw quality.WithdrawFunc) {
	e.withdraw = withdraw
}

// SetEscalate wires the escalation verb after the API service exists, for the same reason
// SetAdoption is a setter.
func (e *Engine) SetEscalate(escalate quality.EscalateFunc) {
	e.escalate = escalate
}

// SetOwnerAdoption wires the owner-requested adoption path after the API service
// exists, for the same reason SetAdoption is a setter.
func (e *Engine) SetOwnerAdoption(ownerAdoption OwnerAdoptionFunc) {
	e.ownerAdoption = ownerAdoption
}

// SetActionApproval wires the frozen-plan approval request path used by the
// COLLABORATE group lane. Nil keeps publish requests refused.
func (e *Engine) SetActionApproval(actionApproval dataquality.AgentActionApprovalFunc) {
	e.actionApproval = actionApproval
}

// SetSandbox wires the workspace manager. Without it the workspace capability
// grants no tools: the declarations exist, but a wake cannot run them, so the
// tool set filter drops them.
func (e *Engine) SetSandbox(sandbox *agentsandbox.Manager) {
	e.sandbox = sandbox
}

// SetFileStore wires the file byte storage. Without it the upload tool is filtered
// out of the tool set: a declaration is not a capability, and a wake must never
// claim an upload it cannot store.
func (e *Engine) SetFileStore(fileStore *filestore.Registry) {
	e.fileStore = fileStore
}

// SetReportCreator wires the durable report store. Without it publish_report
// refuses: a card that names no artifact would be a dead link.
func (e *Engine) SetReportCreator(creator ReportCreator) {
	e.reports = creator
}

// SetSettingsLoader wires the workspace settings read the group lane uses to
// decide whether guest messages may take part. The engine is constructed before
// the loader that owns the store exists, so this is a setter. A nil loader
// restores the defaults (guests excluded).
func (e *Engine) SetSettingsLoader(loader func(ctx context.Context) (dataquality.Settings, error)) {
	if loader == nil {
		loader = defaultSettingsLoader
	}
	e.settingsLoader = loader
}

// defaultSettingsLoader is the settings loader of an engine whose process has
// not wired one: the workspace defaults, with the guest switch off.
func defaultSettingsLoader(context.Context) (dataquality.Settings, error) {
	return dataquality.DefaultSettings(), nil
}

// loadSettings resolves the workspace settings the group lane reads. An engine
// built without a loader (a focused test or an embedded caller) reads the
// defaults instead of failing the read.
func (e *Engine) loadSettings(ctx context.Context) (dataquality.Settings, error) {
	if e.settingsLoader == nil {
		return dataquality.DefaultSettings(), nil
	}
	settings, err := e.settingsLoader(ctx)
	if err != nil {
		return dataquality.Settings{}, errors.Wrap(err, "failed to load the data quality settings")
	}
	return settings, nil
}

// collabIncludeGuests reports whether guest messages take part in the group
// lane. The workspace switch (guests may read the agent as a guest) and each
// binding's own allow_guests both have to be on; the store applies the binding
// half in its relevance query.
func (e *Engine) collabIncludeGuests(ctx context.Context) (bool, error) {
	settings, err := e.loadSettings(ctx)
	if err != nil {
		return false, err
	}
	return settings.GuestReadOnly(), nil
}

// NewEngine creates the deterministic engine.
func NewEngine(store Store) *Engine {
	return &Engine{
		store:          store,
		now:            func() time.Time { return time.Now().UTC() },
		settingsLoader: defaultSettingsLoader,
	}
}

// NewModelEngine creates an engine that reasons with a model, falling back to the
// deterministic survey when the model is disabled or unavailable.
func NewModelEngine(store Store, chat Chat, resolve ResolveModel, m *metrics.Metrics, options ...Option) *Engine {
	engine := NewEngine(store)
	engine.chat = chat
	engine.resolveModel = resolve
	engine.metrics = m
	for _, option := range options {
		option(engine)
	}
	return engine
}

// Options carries per-wake runtime overrides. The compaction trigger is derived
// from the pinned model's capacities; an explicit value is a test/override hook
// only.
type Options struct {
	// CompactionTriggerTokens overrides the derived context size that triggers
	// compaction; zero derives it from the model capacities.
	CompactionTriggerTokens int
	// SandboxEnabled reports the workspace switch of the wake. It gates both the
	// workspace tool set and the workspace prompt fragment, so the model never
	// sees a capability the workspace administrator turned off.
	SandboxEnabled bool
	// BeforeModelCall runs before every model call of the wake. The runner uses it
	// to re-check the workspace monthly token limit before a new turn starts; nil
	// permits the call.
	BeforeModelCall func(ctx context.Context) error
	// BeforeToolCall runs before a tool batch that may spend model tokens inside a
	// tool (the drafting call). The runner uses it to re-check the workspace monthly
	// token limit with the current turn's usage added when that usage is not in the
	// transcript ledger yet; nil permits the call.
	BeforeToolCall func(ctx context.Context, extraTokens int64) error
}

// Outcome is what the runner persists after one wake.
type Outcome struct {
	Blocked       bool
	BlockedCode   string
	BlockedReason string
	// NextWakeAt is the wake the engine asks for; nil lets the runner use the idle
	// cadence.
	NextWakeAt *time.Time
	// TriageComplete tells the runner this wake finished a TRIAGE analysis of an
	// uncovered target, so the enrollment row can park until its next review.
	TriageComplete bool
	// ProcessedSeq is the largest message seq this wake consumed. A newer message
	// (an event that arrived mid-wake) triggers an immediate follow-up wake.
	ProcessedSeq int64
	// Failed reports that the wake did not finish: its model call failed, so the
	// pending input is still unconsumed. The runner schedules the retry, and it must
	// not read that unconsumed input as newly arrived work and wake the session again
	// at once.
	Failed bool
	// WakeSeq is the seq of this wake's instruction row: the transcript watermark of
	// what the wake was shown. Input above it arrived while the wake ran, so a failed
	// wake's retry must not mistake it for the request that failed.
	WakeSeq int64
	// adoptionUsed reports that the model called the owner-requested adoption tool,
	// so the wake must not also run the automatic adoption pass.
	adoptionUsed bool
	// ReviewedAt is when this wake consumed the evidence it read. The runner writes it
	// to last_reviewed_at so the next deterministic review starts after it.
	ReviewedAt  *time.Time
	EngineState *storepb.QualityAgentSessionEngineState
	Summary     string
}

// Wake runs one wake of a session. It repairs a tool call a crash left unanswered,
// appends the wake's user message, continues the stored conversation (model wake) or
// surveys the target (deterministic wake), and records the outcome on the transcript.
func (e *Engine) Wake(ctx context.Context, session *store.QualityAgentSessionMessage, options Options) (Outcome, error) {
	if session == nil || session.ID == 0 {
		return Outcome{}, common.Errorf(common.Invalid, "a session is required")
	}
	// One effective flag for the prompt and the tool set: the switch alone would
	// advertise tools a wake without a manager cannot run.
	options.SandboxEnabled = options.SandboxEnabled && e.sandbox != nil
	agent, err := e.store.GetQualityAgentByID(ctx, session.AgentID)
	if err != nil {
		return Outcome{}, errors.Wrap(err, "failed to read the session agent")
	}
	language := e.sessionLanguage(ctx, agent)
	// The group lane is a separate product: it builds its own turn batch, skips
	// the lead/target prompt and case machinery, and never falls into the
	// conversation or triage deterministic paths.
	if isCollabSession(session) {
		return e.collabWake(ctx, session, agent, language, options)
	}
	system, systemChanged, err := e.ensureSystemMessage(ctx, session, agent, language, options)
	if err != nil {
		return Outcome{}, err
	}
	// A crash can leave an assistant tool call without its result. Close it now, before
	// the new turn, so the stored transcript is legal for every reader and for the
	// compaction cut.
	if err := e.repairInterruptedToolCalls(ctx, session); err != nil {
		return Outcome{}, err
	}
	pending, err := e.pendingMessages(ctx, session)
	if err != nil {
		return Outcome{}, err
	}
	wake := session.WakeCount + 1
	wakeStartedAt := e.now()
	cases := e.openCases(ctx, session)
	requests := e.openRequests(ctx, session)
	instruction := wakePrompt(session, wake, pending, agent, cases, requests, e.participation(ctx, session), e.now())
	var speakers []ownerSpeaker
	if isLeadSession(session) {
		speakers, err = e.resolveOwnerSpeakers(ctx, agent, pending)
		if err != nil {
			return Outcome{}, err
		}
	}
	if systemChanged {
		// The stored system prompt was rewritten on this wake. The notice is part of
		// the wake message, so the transcript stays append-only and the model is told
		// once that earlier statements about its abilities may be stale.
		instruction = configurationChangeNotice(agent) + "\n\n" + instruction
	}
	if block := renderOwnerSpeakers(speakers); block != "" {
		instruction = instruction + "\n\n" + block
	}
	wakeRow, err := e.appendMessage(ctx, session, &store.QualityAgentTranscriptMessage{
		Wake:           wake,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE,
		Content:        instruction + "\n\n" + languageReminder(language),
		IdempotencyKey: fmt.Sprintf("wake:%d", wake),
	})
	if err != nil {
		return Outcome{}, err
	}
	outcome, err := e.runWake(ctx, session, agent, wake, system, pending, speakers, wakeStartedAt, options)
	if err != nil {
		return Outcome{}, err
	}
	// The instruction row is the watermark of what this wake was shown: anything above
	// it arrived while the wake ran, which a failure retry must not treat as already read.
	if wakeRow != nil {
		outcome.WakeSeq = wakeRow.Seq
	}
	// A case is due work, not background: without this the session would sleep until its
	// idle cadence and the case would wait a day. The runner merges it again at release,
	// because a case can be opened by another pass while this wake is running.
	if earliest := earliestCaseAction(cases, e.now()); earliest != nil {
		if outcome.NextWakeAt == nil || earliest.Before(*outcome.NextWakeAt) {
			outcome.NextWakeAt = earliest
		}
	}
	if outcome.EngineState == nil {
		outcome.EngineState = cloneEngineState(session.EngineState)
	}
	e.recordEngine(ctx, session, wake, 0, "wake finished: "+outcome.Summary)
	outcome.ReviewedAt = ptrTime(e.now())
	return outcome, nil
}

// collabWake runs one group-lane wake: check the model, build the turn batch,
// append the batch as the wake instruction, and continue the collab transcript
// through the shared model wake. The runner persists the outcome and schedules
// the next group wake; the engine only asks for a retry when nothing can run.
func (e *Engine) collabWake(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, language string, options Options) (Outcome, error) {
	if agent == nil {
		return Outcome{}, common.Errorf(common.NotFound, "the session's agent was not found")
	}
	config, modelReady, err := e.collabModel(ctx, agent)
	if err != nil {
		return Outcome{}, err
	}
	if !modelReady {
		// A group lane without a model stays usable: it records the skip and
		// retries on the transient cadence instead of parking the session for a
		// person or falling into the target products' deterministic surveys.
		return e.collabSkippedWake(ctx, session, collabSkipNoModelKey, collabNoModelNote), nil
	}
	system, _, err := e.ensureSystemMessage(ctx, session, agent, language, options)
	if err != nil {
		return Outcome{}, err
	}
	if err := e.repairInterruptedToolCalls(ctx, session); err != nil {
		return Outcome{}, err
	}
	wake := session.WakeCount + 1
	batch, err := e.buildCollabBatch(ctx, session, agent)
	if err != nil {
		e.metrics.CountAgentCollabWake(metrics.AgentCollabWakeFailed)
		return Outcome{}, err
	}
	if batch.empty() {
		// Another pass drained the unread work between the needs-model check and
		// this wake: do not spend a model call on an empty batch.
		e.metrics.CountAgentCollabWake(metrics.AgentCollabWakeIdle)
		return e.collabSkippedWake(ctx, session, collabSkipNoWorkKey, collabNoWorkNote), nil
	}
	wakeRow, err := e.appendMessage(ctx, session, &store.QualityAgentTranscriptMessage{
		Wake:           wake,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE,
		Content:        batch.render(wake) + "\n\n" + languageReminder(language),
		IdempotencyKey: fmt.Sprintf("wake:%d", wake),
	})
	if err != nil {
		return Outcome{}, err
	}
	e.metrics.CountAgentCollabWake(metrics.AgentCollabWakeStarted)
	outcome, wakeErr := e.modelWake(ctx, session, agent, wake, system, nil, nil, config, options)
	if wakeErr != nil {
		e.metrics.CountAgentCollabWake(metrics.AgentCollabWakeFailed)
		return Outcome{}, wakeErr
	}
	switch {
	case outcome.Failed:
		e.metrics.CountAgentCollabWake(metrics.AgentCollabWakeFailed)
	case outcome.Blocked:
		e.metrics.CountAgentCollabWake(metrics.AgentCollabWakeBudgetBlocked)
	default:
		e.metrics.CountAgentCollabWake(metrics.AgentCollabWakeDrained)
	}
	// The group lane never completes triage and never parks an enrollment.
	outcome.TriageComplete = false
	if wakeRow != nil {
		outcome.WakeSeq = wakeRow.Seq
	}
	if outcome.EngineState == nil {
		outcome.EngineState = cloneEngineState(session.EngineState)
	}
	e.recordEngine(ctx, session, wake, 0, "wake finished: "+outcome.Summary)
	outcome.ReviewedAt = ptrTime(e.now())
	return outcome, nil
}

const (
	// collabNoModelNote records a group-lane wake that could not call a model.
	collabNoModelNote = "group lane skipped: no model is configured"
	// collabNoWorkNote records a group-lane wake whose batch was emptied by a
	// concurrent ack or reply.
	collabNoWorkNote = "group lane skipped: no unread group work"
	// The skip notes use stable keys so a retry loop collapses onto one row
	// instead of appending a fresh note each time.
	collabSkipNoModelKey = "collab-skip:no-model"
	collabSkipNoWorkKey  = "collab-skip:no-work"
)

// collabModel resolves the model the group lane runs on. A missing chat, a nil
// resolver or an unresolvable agent model is not an error: the lane records a
// skip and retries rather than parking the session. Only a resolver failure is
// an error the runner retries.
func (e *Engine) collabModel(ctx context.Context, agent *store.QualityAgentMessage) (llm.ResolvedConfig, bool, error) {
	if e.chat == nil || e.resolveModel == nil {
		return llm.ResolvedConfig{}, false, nil
	}
	config, ok, err := e.resolveModel(ctx, agent)
	if err != nil {
		return llm.ResolvedConfig{}, false, err
	}
	if !ok {
		return llm.ResolvedConfig{}, false, nil
	}
	return config, true, nil
}

// collabSkippedWake records the engine note for a group-lane wake that has
// nothing to run and asks for a retry without blocking the session. The runner
// honours NextWakeAt for a group wake, so the unread-work fast path cannot turn
// the skip into a one-second loop.
func (e *Engine) collabSkippedWake(ctx context.Context, session *store.QualityAgentSessionMessage, key, note string) Outcome {
	e.recordEngineKeyed(ctx, session, session.WakeCount+1, 0, note, key)
	return Outcome{
		NextWakeAt:   ptrTime(e.now().Add(retryWake)),
		ProcessedSeq: session.ProcessedSeq,
		EngineState:  cloneEngineState(session.EngineState),
		Summary:      note,
	}
}

// caseWakeFloor is the soonest a case may wake a session that is otherwise idle: the
// session tick is three seconds, and a case whose action time is in the past must not make
// the runner spin.
const caseWakeFloor = time.Minute

// openCases reads the target's unfinished work for the wake prompt and the next-wake
// merge. A read failure degrades to "no work items" instead of failing the wake: the
// transcript, not this read, is what the wake cannot lose.
func (e *Engine) openCases(ctx context.Context, session *store.QualityAgentSessionMessage) []*store.QualityAgentCaseMessage {
	// Kind 2 is the owner conversation, which has no target; any other kind is a target
	// session (Kind 1 in the database, unset in a focused test).
	if session == nil || isLeadSession(session) || session.AgentID == 0 || session.TargetGUID == "" {
		return nil
	}
	cases, err := e.store.ListOpenQualityAgentCasesByTarget(ctx, session.AgentID, session.TargetGUID, 3)
	if err != nil {
		slog.Warn("failed to read the target's open cases",
			slog.String("session", session.ResourceID), log.WithError(err))
		return nil
	}
	return cases
}

// openRequests reads the questions this target's subagent already has with the lead. A
// read failure degrades to no block, not a failed wake. The query is target-scoped so a
// re-created session still sees the questions its predecessor raised.
func (e *Engine) openRequests(ctx context.Context, session *store.QualityAgentSessionMessage) []*store.QualityAgentRequestMessage {
	if session == nil || isLeadSession(session) || session.AgentID == 0 || session.TargetGUID == "" {
		return nil
	}
	requests, err := e.store.ListQualityAgentOpenQuestions(ctx, session.AgentID, session.TargetGUID, 5)
	if err != nil {
		slog.Warn("failed to read the target's open questions",
			slog.String("session", session.ResourceID), log.WithError(err))
		return nil
	}
	return requests
}

// participation resolves how far this agent may go on this target. A read failure degrades to
// the delegation default rather than failing the wake: the prompt is a view of the policy, and
// the verbs re-read it when one is requested.
func (e *Engine) participation(ctx context.Context, session *store.QualityAgentSessionMessage) agentpolicy.Participation {
	if session == nil || isLeadSession(session) || session.AgentID == 0 {
		return agentpolicy.DefaultParticipation
	}
	levels, err := e.store.GetQualityAgentParticipation(ctx, session.AgentID, session.DatabaseRef, session.TargetGUID)
	if err != nil || levels == nil {
		if err != nil {
			slog.Warn("failed to read the agent's participation",
				slog.String("session", session.ResourceID), log.WithError(err))
		}
		return agentpolicy.DefaultParticipation
	}
	return agentpolicy.Effective(
		agentpolicy.Participation(levels.Agent),
		participationOf(levels.Database),
		participationOf(levels.Target),
	)
}

// participationOf maps the store's optional level onto the policy's, keeping nil as nil so the
// cascade can tell "inherit" from "the same value written down".
func participationOf(level *store.QualityAgentParticipation) *agentpolicy.Participation {
	if level == nil {
		return nil
	}
	converted := agentpolicy.Participation(*level)
	return &converted
}

// earliestCaseAction turns the soonest due case into a wake time, clamped so a past-due
// case does not make the runner spin.
func earliestCaseAction(cases []*store.QualityAgentCaseMessage, now time.Time) *time.Time {
	var earliest *time.Time
	for _, openCase := range cases {
		if openCase == nil || openCase.NextActionAt == nil {
			continue
		}
		if earliest == nil || openCase.NextActionAt.Before(*earliest) {
			at := openCase.NextActionAt.UTC()
			earliest = &at
		}
	}
	if earliest == nil {
		return nil
	}
	floor := now.Add(caseWakeFloor)
	if earliest.Before(floor) {
		return &floor
	}
	return earliest
}

// runWake selects the model wake or the deterministic survey.
func (e *Engine) runWake(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, wake int32, system *store.QualityAgentTranscriptMessage, pending []*store.QualityAgentTranscriptMessage, speakers []ownerSpeaker, wakeStartedAt time.Time, options Options) (Outcome, error) {
	if e.resolveModel != nil && e.chat != nil {
		config, ok, err := e.resolveModel(ctx, agent)
		if err == nil && ok {
			outcome, wakeErr := e.modelWake(ctx, session, agent, wake, system, pending, speakers, config, options)
			// Automatic adoption follows any target wake that queued a draft, not just a triage
			// wake: a monitoring wake drafts only when its check cannot express the intent, and
			// the same guardrails (mode, confidence, allowlist, critical switch, scope, daily
			// ceiling) decide whether the replacement is created. The pass filters by the wake's
			// start, so a wake that queued nothing adopts nothing.
			if wakeErr == nil && !outcome.adoptionUsed && isSubagentSession(session) && e.adoption != nil {
				e.adoption(ctx, session, wakeStartedAt)
			}
			return outcome, wakeErr
		}
	}
	// Everything below this point is deterministic work: the daily survey, the
	// no-model conversation answer or a triage skip. Record it once rather than in
	// each branch.
	e.recordActivity(ctx, session, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_REVIEWING, "", 0)
	// The front office must stay usable without a model: answer with a deterministic
	// scope summary instead of parking the conversation.
	if isLeadSession(session) {
		return e.conversationWake(ctx, session, wake, pending)
	}
	// Triage is an analysis, not a bookkeeping survey: without a model there is nothing
	// honest to record. Park the session for a person instead of retrying every ten
	// minutes and appending an ENGINE row each time; a person configures the provider and
	// resumes it.
	if session.Mode == storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_TRIAGE {
		e.recordEngine(ctx, session, wake, 0, "triage skipped: no model is configured")
		return Outcome{
			Blocked:       true,
			BlockedCode:   "needs-human",
			BlockedReason: "triage needs a model; configure an LLM provider and resume the session",
			ProcessedSeq:  session.ProcessedSeq,
			EngineState:   cloneEngineState(session.EngineState),
			Summary:       "blocked: triage needs a model",
		}, nil
	}
	return e.deterministicWake(ctx, session, wake, pending)
}

// modelWake continues the session with the model.
func (e *Engine) modelWake(
	ctx context.Context,
	session *store.QualityAgentSessionMessage,
	sessionAgent *store.QualityAgentMessage,
	wake int32,
	system *store.QualityAgentTranscriptMessage,
	pending []*store.QualityAgentTranscriptMessage,
	speakers []ownerSpeaker,
	config llm.ResolvedConfig,
	options Options,
) (Outcome, error) {
	// Every pending event/question is in the rebuilt context, so the wake consumes all
	// of them. Rows the wake itself writes (assistant/tool/engine) are not inputs and
	// must never move this watermark.
	consumed := session.ProcessedSeq
	for _, message := range pending {
		if message.Seq > consumed {
			consumed = message.Seq
		}
	}
	// A deferred owner update this wake may consume is re-armed if the wake ends
	// without publishing it. An owner question or subagent request can wake the lead
	// before the window opens; that wake must not end the deferral.
	deferredDue, hadDeferred := deferredOwnerUpdateDue(pending)
	var (
		messages      []*store.QualityAgentTranscriptMessage
		err           error
		guardedBefore func(context.Context) error
	)
	buildContext := func() ([]agent.Message, error) {
		messages, err = e.loadTranscript(ctx, session)
		if err != nil {
			return nil, err
		}
		_, compacted, compactErr := e.maybeCompact(ctx, session, wake, system, config, messages, options.CompactionTriggerTokens, false, guardedBefore)
		if compactErr != nil {
			slog.Warn("failed to compact the session context",
				slog.String("session", session.ResourceID), slog.Any("error", compactErr))
		} else if compacted {
			messages, err = e.loadTranscript(ctx, session)
			if err != nil {
				return nil, err
			}
		}
		// Old tool results keep their head and tail only: the middle of an oversized
		// result from days ago is not worth resending on every turn.
		return pruneToolResults(BuildConversation(session, system, messages), keepRecentToolResults), nil
	}

	state := cloneEngineState(session.EngineState)
	var (
		turn           int32
		toolNames      []string
		truncatedTools = map[string]bool{}
		turnUsage      = map[int32]*llm.Usage{}
		recordedTurns  = map[int32]bool{}
		assistantMu    sync.Mutex
	)
	// The control tools write this state; the wake applies it once, after the loop.
	askedByOwner := ownerAsked(pending)
	control := &wakeControl{
		wake:          wake,
		ownerAsked:    askedByOwner,
		ownerSpeakers: speakers,
		fileDelivery:  options.SandboxEnabled,
	}
	// The one token-limit guard of this wake: the loop runs it before every model
	// turn, and tools that call a model inside themselves (drafting) run it before
	// starting. It wraps the runner's check so the wake can report a refusal even
	// when the loop ends before another model turn observes it.
	guardedBefore = func(ctx context.Context) error {
		if options.BeforeModelCall == nil {
			return nil
		}
		if err := options.BeforeModelCall(ctx); err != nil {
			if errors.Is(err, dataquality.ErrWorkspaceTokenBudgetExhausted) {
				control.tokenBudgetExhausted = true
			}
			return err
		}
		control.tokenBudgetExhausted = false
		return nil
	}
	control.beforeModelCall = guardedBefore
	checkToolBudget := options.BeforeToolCall
	if checkToolBudget == nil && options.BeforeModelCall != nil {
		checkToolBudget = func(ctx context.Context, _ int64) error { return options.BeforeModelCall(ctx) }
	}
	// A drafting call is a model call inside a tool, and the assistant row of the
	// turn that requested it may still be in flight. The lock serializes the budget
	// read with the assistant-row write so the guard sees that turn's usage exactly
	// once: either the row is already counted in the ledger or it is added here.
	beforeToolCall := func(ctx context.Context, toolTurn int, usage *llm.Usage, calls []llm.ToolCall) error {
		if checkToolBudget == nil || !toolCallsSpendModelTokens(calls) {
			return nil
		}
		assistantMu.Lock()
		defer assistantMu.Unlock()
		extra := int64(0)
		if !recordedTurns[int32(toolTurn)] && usage != nil {
			extra = int64(usage.TotalTokens)
			if extra == 0 {
				extra = int64(usage.PromptTokens) + int64(usage.CompletionTokens)
			}
		}
		if err := checkToolBudget(ctx, extra); err != nil {
			if errors.Is(err, dataquality.ErrWorkspaceTokenBudgetExhausted) {
				control.tokenBudgetExhausted = true
			}
			return err
		}
		control.tokenBudgetExhausted = false
		return nil
	}
	// A failed or empty turn can report usage without producing an assistant row;
	// record that spend on a runner note so the workspace token ledger sees it.
	flushUnrecordedUsage := func() {
		assistantMu.Lock()
		defer assistantMu.Unlock()
		var total int64
		var unrecorded []int32
		for turnNumber, usage := range turnUsage {
			if usage == nil || recordedTurns[turnNumber] {
				continue
			}
			spent := int64(usage.TotalTokens)
			if spent == 0 {
				spent = int64(usage.PromptTokens) + int64(usage.CompletionTokens)
			}
			if spent <= 0 {
				continue
			}
			total += spent
			unrecorded = append(unrecorded, turnNumber)
		}
		if total <= 0 {
			return
		}
		e.recordModelSpend(ctx, session, wake, 0, total, "the model call spent tokens without a recorded reply")
		for _, turnNumber := range unrecorded {
			recordedTurns[turnNumber] = true
		}
	}
	set, err := e.toolSet(session, sessionAgent, control, options)
	if err != nil {
		return Outcome{}, err
	}
	spec := specForSession(session)
	invocation, err := e.toolInvocation(ctx, session, spec.Name)
	if err != nil {
		return Outcome{}, err
	}
	executor := toolExecutor(ctx, set, truncatedTools, invocation)
	runLoop := func(conversation []agent.Message) *agent.Event {
		chatConfig := agent.Config{
			Provider: config,
			Feature:  spec.Feature,
			History:  conversation,
			Tools:    agent.ToolDefs(set.Schemas()),
			Executor: executor,
			MaxTurns: maxTurnsFor(spec, sessionAgent, options.SandboxEnabled),
			// The loop's byte cap can bind before the token trigger on a window wide
			// enough that the conversation outgrows it, which is why a cap failure is
			// compactable rather than a dead end.
			MaxConversationBytes: agent.DefaultMaxConversationBytes,
			IncludeUsage:         true,
			Metrics:              e.metrics,
			BeforeModelCall:      guardedBefore,
			BeforeToolCall:       beforeToolCall,
			ParallelSafe:         set.IsParallelSafe,
			MaxParallelToolCalls: e.maxParallelReads,
		}
		ended := false
		for event := range e.chat(ctx, chatConfig) {
			switch event.Type {
			case agent.EventTurnStart:
				turn = int32(event.Turn)
				control.turn = turn
				toolNames = nil
				e.recordEngineKeyed(ctx, session, wake, turn,
					fmt.Sprintf("model turn %d started", turn),
					fmt.Sprintf("wake:%d:turn:%d:start", wake, turn))
				e.recordActivity(ctx, session, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING, "", turn)
			case agent.EventToolStart:
				if event.ToolCall == nil {
					continue
				}
				if len(toolNames) < maxActivityToolNames {
					toolNames = append(toolNames, event.ToolCall.GetName())
				}
				e.recordActivity(ctx, session, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_ACTING,
					truncateRunes(strings.Join(toolNames, ", "), maxActivityDetailRunes), turn)
			case agent.EventUsage:
				if event.Usage != nil {
					turnUsage[int32(event.Turn)] = event.Usage
					if event.Usage.PromptTokens > 0 {
						// The provider counted the whole request it saw, which is the real
						// context occupancy for this turn.
						e.recordContextUsage(ctx, session, config, wake, int32(event.Turn),
							int(event.Usage.PromptTokens), false)
					}
				}
			case agent.EventAssistant:
				if event.Assistant == nil {
					continue
				}
				usage := turnUsage[int32(event.Turn)]
				audience := storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL
				if len(event.Assistant.ToolCalls) == 0 && !control.ownerMessageWritten && (control.ownerFacing || askedByOwner) {
					audience = storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER
				}
				content := event.Assistant.Content
				if audience == storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER {
					// The answer the owner reads is where each quality reference becomes
					// its citation number and route. The raw content still owns the
					// idempotency key below.
					content, _ = e.normalizeOwnerText(ctx, session, content)
					// A wake that answers the owner publishes its final text; the
					// proactive paths count their own writes.
					e.metrics.ObserveAgentOwnerMessage("answer")
				}
				assistantMu.Lock()
				e.recordMessage(ctx, session, &store.QualityAgentTranscriptMessage{
					Wake:           wake,
					Turn:           int32(event.Turn),
					Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
					Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
					Content:        content,
					Reasoning:      truncateRunes(event.Assistant.Reasoning, maxReasoningRunes),
					ToolCalls:      toolCallsToStore(event.Assistant.ToolCalls),
					Tokens:         usageTokens(usage),
					Audience:       audience,
					IdempotencyKey: assistantIdempotencyKey(wake, int32(event.Turn), event.Assistant),
				})
				recordedTurns[int32(event.Turn)] = true
				assistantMu.Unlock()
			case agent.EventToolEnd:
				if event.ToolCall == nil {
					continue
				}
				e.recordMessage(ctx, session, &store.QualityAgentTranscriptMessage{
					Wake:       wake,
					Turn:       int32(event.Turn),
					Role:       storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL,
					Origin:     storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
					Content:    event.ToolResult,
					ToolCallID: event.ToolCall.ID,
					ToolName:   event.ToolCall.GetName(),
					Error:      event.ToolError,
					Truncated:  truncatedTools[event.ToolCall.ID],
					// A tool may spend model tokens inside itself (triage drafts with
					// the agent's own model). Its usage belongs on this row, so the
					// transcript stays the one token ledger the workspace limit and the usage
					// report read; a failed call still spent what it reported.
					Tokens:         usageTokens(control.usageForTool(event.ToolCall.ID)),
					IdempotencyKey: fmt.Sprintf("wake:%d:tool:%s", wake, event.ToolCall.ID),
				})
				// The publish tool read the finished file into the wake control;
				// the engine writes the owner row here so the transcript has one
				// writer and the report follows the tool row that produced it.
				if event.ToolCall.GetName() == "publish_report" && event.ToolError == "" &&
					control.report != nil && !control.publishedReport {
					if publishErr := e.publishReport(ctx, session, control.report, control.reportFiles, control); publishErr != nil {
						slog.Warn("failed to publish the workspace report",
							slog.String("session", session.ResourceID), log.WithError(publishErr))
						e.recordEngine(ctx, session, wake, int32(event.Turn),
							"the report could not be published: "+publishErr.Error())
					}
				}
			case agent.EventError:
				err := event.Error
				return &agent.Event{Type: agent.EventError, Error: err}
			case agent.EventEnd:
				ended = true
			default:
			}
		}
		if !ended {
			// The loop can close its stream without a terminal event when the wake's
			// context ended mid-turn: its cancellation event is dropped with the
			// cancelled request. Reporting that as a finished wake would consume the
			// input the model never answered, so it fails instead.
			if err := ctx.Err(); err != nil {
				return &agent.Event{Type: agent.EventError, Error: err}
			}
			return &agent.Event{Type: agent.EventError, Error: errors.New("the model stream ended without a final answer")}
		}
		return nil
	}

	conversation, err := buildContext()
	if err != nil {
		return Outcome{}, err
	}
	// Record the engine's text estimate of the full model input before each call. It
	// covers providers that report no usage; the compaction decision itself uses the
	// transcript pressure alone, so the meter's warning line is an approximation.
	// Replacing the previous provider reading here is intentional: a failed call is then
	// honestly labeled as an estimate for this wake.
	recordEstimate := func() {
		e.recordContextUsage(ctx, session, config, wake, 0, EstimateTokens(conversation), true)
	}
	recordEstimate()
	failure := runLoop(conversation)
	if failure != nil && compactable(failure.Error) {
		// The request was too large for the model: the provider rejected the context
		// window, or the loop's own byte cap stopped the conversation. Compact as much as
		// possible, rebuild, and retry once inside this wake instead of wasting a whole
		// retry cycle.
		_, compacted, compactErr := e.maybeCompact(ctx, session, wake, system, config, messages,
			options.CompactionTriggerTokens, true, guardedBefore)
		if compactErr != nil && errors.Is(compactErr, dataquality.ErrWorkspaceTokenBudgetExhausted) {
			failure = &agent.Event{Type: agent.EventError, Error: compactErr}
		}
		if compactErr == nil && !compacted {
			// Nothing was worth summarizing, so a retry would resend the same oversized
			// request; say why the wake is failing instead of spending another call on it.
			e.recordEngine(ctx, session, wake, turn,
				"retry skipped: the conversation has no region left to compact")
		}
		if compactErr == nil && compacted {
			if conversation, err = buildContext(); err != nil {
				return Outcome{}, err
			}
			recordEstimate()
			failure = runLoop(conversation)
		}
	}
	flushUnrecordedUsage()
	if control.tokenBudgetExhausted {
		failure = &agent.Event{Type: agent.EventError, Error: dataquality.ErrWorkspaceTokenBudgetExhausted}
	}
	if failure != nil && errors.Is(failure.Error, dataquality.ErrWorkspaceTokenBudgetExhausted) {
		summary := "the workspace reached its monthly agent token limit"
		e.recordEngine(ctx, session, wake, turn, summary)
		return Outcome{
			Blocked:       true,
			BlockedCode:   "token-budget",
			BlockedReason: summary,
			ProcessedSeq:  session.ProcessedSeq,
			EngineState:   state,
			Summary:       summary,
		}, nil
	}
	if failure != nil {
		summary := "the model call failed; retrying later"
		if failure.Error != nil {
			summary = "the model call failed: " + truncateRunes(failure.Error.Error(), 200)
		}
		e.recordEngine(ctx, session, wake, turn, summary)
		// Do not advance the watermark on a failed model call: the request or event was
		// never answered, and marking it consumed would lose it until some unrelated
		// message wakes the session. The runner retries on a failure backoff; it must not
		// treat the unconsumed input as new work and wake the session again immediately.
		outcome := Outcome{
			Failed:       true,
			ProcessedSeq: session.ProcessedSeq,
			EngineState:  state,
			Summary:      summary,
		}
		if agent.IsMaxTurns(failure.Error) || errors.Is(failure.Error, context.DeadlineExceeded) {
			// The model was mid-investigation, not unreachable: the same conversation
			// resumes promptly. A streak that never converges is the runner's to bound.
			// A wake cut by its own deadline belongs here too: the work is preserved and
			// a ten-minute transient-failure wait would only stall it.
			outcome.NextWakeAt = ptrTime(e.now().Add(turnLimitContinuation))
		} else {
			outcome.NextWakeAt = ptrTime(e.now().Add(retryWake))
		}
		return outcome, nil
	}

	e.rearmDeferredOwnerUpdate(ctx, session, control, deferredDue, hadDeferred)
	summary := "wake finished"
	if control.blocked {
		if state.BlockedCode == control.blockedCode {
			state.BlockedRounds++
		} else {
			state.BlockedCode = control.blockedCode
			state.BlockedRounds = 1
		}
		if state.BlockedRounds >= blockedThreshold {
			return Outcome{
				Blocked:       true,
				BlockedCode:   control.blockedCode,
				BlockedReason: control.blockedWhy,
				ProcessedSeq:  consumed,
				EngineState:   state,
				adoptionUsed:  control.adoptionUsed,
				Summary:       "blocked: " + control.blockedWhy,
			}, nil
		}
		return Outcome{
			NextWakeAt:   ptrTime(e.now().Add(retryWake)),
			ProcessedSeq: consumed,
			EngineState:  state,
			adoptionUsed: control.adoptionUsed,
			Summary:      fmt.Sprintf("reported the blocker %q once; waiting for it to persist", control.blockedCode),
		}, nil
	}
	state.BlockedCode = ""
	state.BlockedRounds = 0
	if control.scheduleReason != "" {
		summary = "wake finished; scheduled an earlier wake: " + control.scheduleReason
	}
	return Outcome{
		NextWakeAt:     control.nextWake,
		TriageComplete: session.Mode == storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_TRIAGE,
		ProcessedSeq:   consumed,
		EngineState:    state,
		adoptionUsed:   control.adoptionUsed,
		Summary:        summary,
	}, nil
}

// toolInvocation is the caller identity every tool in this wake runs under: the
// session's agent principal, never the person who woke it. A product without a
// checker (tests, a deployment that has not wired IAM) returns nil, which the
// pipeline treats as "the transport already authorized this call".
func (e *Engine) toolInvocation(ctx context.Context, session *store.QualityAgentSessionMessage, product string) (*tool.Invocation, error) {
	if e.checker == nil && e.metrics == nil && e.auditSink == nil {
		return nil, nil
	}
	invocation := &tool.Invocation{Workspace: session.WorkspaceID, Now: e.now, Logger: slog.Default()}
	if e.metrics != nil {
		invocation.Observer = agentToolObserver{metrics: e.metrics, product: product}
	}
	if e.auditSink != nil {
		invocation.Audit = e.auditSink
	}
	if e.checker == nil && e.auditSink == nil {
		return invocation, nil
	}
	if session.AgentPrincipalID == 0 {
		return nil, errors.New("the session has no agent principal")
	}
	principal, err := e.store.GetUserByID(ctx, int(session.AgentPrincipalID))
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the agent principal")
	}
	if principal == nil {
		return nil, errors.New("the session's agent principal no longer exists")
	}
	invocation.Principal = principal
	if e.checker != nil {
		invocation.Checker = sessionPermissionChecker{checker: e.checker, targetGUID: session.TargetGUID}
	}
	return invocation, nil
}

// sessionPermissionChecker binds a target session's tool checks to the session
// target: the agent's derived database scope is checked against the target, so a
// tool cannot reach a sibling target outside the agent's databases. A
// conversation session has no target and keeps the capability check (the agent
// may read across its scope).
type sessionPermissionChecker struct {
	checker    tool.PermissionChecker
	targetGUID string
}

// resourcePermissionChecker is the resource-scoped half of the scoped checker.
type resourcePermissionChecker interface {
	CheckResource(context.Context, permission.Permission, *store.UserMessage, resource.Ref) (bool, error)
}

func (c sessionPermissionChecker) CheckPermission(ctx context.Context, perm permission.Permission, principal *store.UserMessage) (bool, error) {
	if c.targetGUID != "" {
		targetChecker, ok := c.checker.(resourcePermissionChecker)
		if !ok {
			return false, errors.New("the tool checker cannot check a target resource")
		}
		return targetChecker.CheckResource(ctx, perm, principal, resource.NewRef(resource.TypeTable, c.targetGUID))
	}
	return c.checker.CheckPermission(ctx, perm, principal)
}

// agentToolObserver labels the shared tool metrics with this product's name.
type agentToolObserver struct {
	metrics *metrics.Metrics
	product string
}

// ObserveToolCall records one tool execution for this product.
func (o agentToolObserver) ObserveToolCall(toolName, outcome string, duration time.Duration, resultBytes int) {
	o.metrics.ObserveAgentToolCall(o.product, toolName, outcome, duration, resultBytes)
}

// deterministicWake runs the no-model survey or event review. It consumes every pending
// event it can process (bounded per wake); an ask parks the session because only a
// model can answer it, and anything it leaves unprocessed keeps a seq above the
// watermark so the runner wakes it again immediately.
func (e *Engine) deterministicWake(
	ctx context.Context,
	session *store.QualityAgentSessionMessage,
	wake int32,
	pending []*store.QualityAgentTranscriptMessage,
) (Outcome, error) {
	asks := false
	events := make([]*store.QualityAgentTranscriptMessage, 0, len(pending))
	for _, message := range pending {
		switch message.Origin {
		case storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK:
			asks = true
		case storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_EVENT:
			if message.Reference != "" {
				events = append(events, message)
			}
		default:
		}
	}
	if asks {
		return Outcome{
			Blocked:       true,
			BlockedCode:   "needs-human",
			BlockedReason: "a person's question needs the model; configure an LLM provider",
			ProcessedSeq:  session.ProcessedSeq,
			EngineState:   cloneEngineState(session.EngineState),
			Summary:       "blocked: answering a person needs a model",
		}, nil
	}
	if len(events) > 0 {
		consumed := session.ProcessedSeq
		investigated := 0
		for _, event := range events {
			if investigated >= maxDeterministicEvents {
				break
			}
			// A health event names a check, not an execution: without a model there is no
			// verdict to review, so the wake records it and moves on. Parking the session
			// on an event that carries no failure would silence the target exactly when it
			// is telling us it never concludes.
			if !strings.HasPrefix(event.Reference, "qualityExecutions/") {
				e.recordEngine(ctx, session, wake, 0, "deterministic health review: the check produced no verdict")
				consumed = event.Seq
				investigated++
				continue
			}
			outcome, err := e.reviewFailedExecution(ctx, session, wake, event.Reference)
			if err != nil {
				return Outcome{}, err
			}
			if outcome.Blocked {
				outcome.ProcessedSeq = consumed
				return outcome, nil
			}
			consumed = event.Seq
			investigated++
		}
		return Outcome{
			NextWakeAt:   ptrTime(e.now().Add(maintainWake)),
			ProcessedSeq: consumed,
			EngineState:  cloneEngineState(session.EngineState),
			Summary:      fmt.Sprintf("reviewed %d event(s)", investigated),
		}, nil
	}
	outcome, err := e.maintain(ctx, session, wake)
	if err != nil {
		return Outcome{}, err
	}
	outcome.ProcessedSeq = session.ProcessedSeq
	return outcome, nil
}

// coverageGaps lists the declared properties the target's plan leaves uncovered.
// It is the read half of maintain, shared with the deterministic review so a no-op
// day writes nothing.
func (e *Engine) coverageGaps(ctx context.Context, session *store.QualityAgentSessionMessage) ([]string, error) {
	rules, err := e.store.ListQualityRules(ctx, &store.FindQualityRuleMessage{TargetGUID: &session.TargetGUID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the target's rules")
	}
	contract, err := e.store.GetQualityContract(ctx, session.TargetGUID, storepb.MetaType(session.TargetType))
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the target's contract")
	}
	var contractSettings *storepb.QualityContractSettings
	if contract != nil {
		contractSettings = contract.Settings
	}
	plan := dataquality.DerivePlan(contract != nil, dataquality.ActiveIntent(contractSettings.GetIntent(), e.now()), quality.RuleShapes(rules))
	gaps := make([]string, 0, len(plan.Requirements))
	for _, requirement := range plan.Requirements {
		if requirement.Satisfied || requirement.Exempted {
			continue
		}
		gaps = append(gaps, quality.GapLabel(requirement))
	}
	return gaps, nil
}

// maintain surveys the target's plan. A fully surveyed target sleeps until the next
// daily look; uncovered declared properties are recorded as one asset fact.
func (e *Engine) maintain(ctx context.Context, session *store.QualityAgentSessionMessage, wake int32) (Outcome, error) {
	rules, err := e.store.ListQualityRules(ctx, &store.FindQualityRuleMessage{TargetGUID: &session.TargetGUID})
	if err != nil {
		return Outcome{}, errors.Wrap(err, "failed to read the target's rules")
	}
	contract, err := e.store.GetQualityContract(ctx, session.TargetGUID, storepb.MetaType(session.TargetType))
	if err != nil {
		return Outcome{}, errors.Wrap(err, "failed to read the target's contract")
	}
	var contractSettings *storepb.QualityContractSettings
	if contract != nil {
		contractSettings = contract.Settings
	}
	plan := dataquality.DerivePlan(contract != nil, dataquality.ActiveIntent(contractSettings.GetIntent(), e.now()), quality.RuleShapes(rules))
	state := cloneEngineState(session.EngineState)
	done := doneSet(state)

	gapLabels := make([]string, 0, len(plan.Requirements))
	for _, requirement := range plan.Requirements {
		if requirement.Satisfied || requirement.Exempted {
			continue
		}
		gapLabels = append(gapLabels, quality.GapLabel(requirement))
	}
	if len(gapLabels) == 0 {
		e.recordEngine(ctx, session, wake, 0, "deterministic survey: no coverage gap")
		return Outcome{
			NextWakeAt:  ptrTime(e.now().Add(maintainWake)),
			EngineState: state,
			Summary:     "surveyed: no coverage gap",
		}, nil
	}

	statement := fmt.Sprintf("the plan declares %d uncovered propert(ies): %s", len(gapLabels), joinLabels(gapLabels))
	factKey := fmt.Sprintf("gapfact:%x", contentHash(statement))
	if !done[factKey] {
		if err := e.agentTools().RecordAssetFactStatement(ctx, agentSessionOf(session), statement); err != nil {
			return Outcome{}, err
		}
		state.Done = append(state.Done, factKey)
		e.recordEngine(ctx, session, wake, 0, "deterministic survey: "+statement)
	}
	return Outcome{
		NextWakeAt:  ptrTime(e.now().Add(maintainWake)),
		EngineState: state,
		Summary:     fmt.Sprintf("surveyed %d uncovered propert(ies)", len(gapLabels)),
	}, nil
}

// reviewFailedExecution reviews one failed execution without a model. The facts stay in
// the session transcript; without a model there is no root cause to conclude.
func (e *Engine) reviewFailedExecution(ctx context.Context, session *store.QualityAgentSessionMessage, wake int32, reference string) (Outcome, error) {
	executionID, parseReason := executionIDFromReference(reference)
	if parseReason != "" {
		return Outcome{
			Blocked:       true,
			BlockedCode:   "needs-human",
			BlockedReason: parseReason,
			Summary:       "blocked: the event reference is not an execution",
		}, nil
	}
	execution, err := e.store.GetQualityExecution(ctx, executionID)
	if err != nil {
		return Outcome{}, errors.Wrap(err, "failed to read the triggering execution")
	}
	if execution == nil {
		return Outcome{
			Blocked:       true,
			BlockedCode:   "needs-human",
			BlockedReason: "the triggering execution no longer exists",
			Summary:       "blocked: the triggering execution is gone",
		}, nil
	}
	if execution.TargetGUID != session.TargetGUID || execution.TargetType != storepb.MetaType(session.TargetType) {
		return Outcome{
			Blocked:       true,
			BlockedCode:   "needs-human",
			BlockedReason: "the triggering execution belongs to another target",
			Summary:       "blocked: the execution does not match the session target",
		}, nil
	}
	if execution.Status != storepb.QualityStatus_QUALITY_STATUS_FAIL &&
		execution.Status != storepb.QualityStatus_QUALITY_STATUS_ERROR {
		return Outcome{
			Blocked:       true,
			BlockedCode:   "needs-human",
			BlockedReason: "the triggering execution neither failed nor errored",
			Summary:       "blocked: the execution is not a failure",
		}, nil
	}
	summary := fmt.Sprintf("execution %s finished %s with %d failed rows",
		reference, execution.Status.String(), execution.FailedRows)
	if execution.ErrorCode != "" {
		summary = fmt.Sprintf("execution %s ended %s: %s", reference, execution.ErrorCode, execution.ErrorMessage)
	}
	e.recordEngine(ctx, session, wake, 0, "deterministic event review: "+summary)
	return Outcome{
		NextWakeAt:  ptrTime(e.now().Add(maintainWake)),
		EngineState: cloneEngineState(session.EngineState),
		Summary:     "reviewed the event",
	}, nil
}

// ensureSystemMessage returns the session's system message, creating it on the
// first wake and rewriting it in place when the composed prompt changed. changed
// reports a rewrite of an existing row: the wake uses it to append one
// configuration-change notice instead of silently leaving the old wording in the
// model's history.
func (e *Engine) ensureSystemMessage(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, language string, options Options) (*store.QualityAgentTranscriptMessage, bool, error) {
	systemRole := storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_SYSTEM
	messages, err := e.store.ListQualityAgentTranscriptMessages(ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID: session.ID,
		Role:      &systemRole,
		Limit:     1,
	})
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to read the session's system message")
	}
	desired := renderSystemPrompt(specForSession(session), agent, language, options.SandboxEnabled)
	if len(messages) > 0 {
		if messages[0].Content != desired {
			updated, err := e.store.UpdateQualityAgentSystemMessage(ctx, session.ID, desired)
			if err != nil {
				return nil, false, errors.Wrap(err, "failed to update the session system message")
			}
			if !updated {
				return nil, false, errors.New("the session system message disappeared while updating it")
			}
			messages[0].Content = desired
			return messages[0], true, nil
		}
		return messages[0], false, nil
	}
	created, err := e.appendMessage(ctx, session, &store.QualityAgentTranscriptMessage{
		Wake:           0,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_SYSTEM,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_RUNNER,
		Content:        desired,
		IdempotencyKey: "system:v1",
	})
	if err != nil {
		return nil, false, err
	}
	return created, false, nil
}

// sessionLanguage is the single language decision for a session: the agent's
// configured language, then its owner's profile language, then English. A missing
// owner falls back to the language defaults, so it cannot fail.
func (e *Engine) sessionLanguage(ctx context.Context, agent *store.QualityAgentMessage) string {
	if agent == nil {
		return agentlang.English
	}
	var owner *store.UserMessage
	if agent.OwnerPrincipalID != nil {
		owner, _ = e.store.GetUserByID(ctx, int(*agent.OwnerPrincipalID))
	}
	return agentlang.ForAgent(agent, owner)
}

// repairInterruptedToolCalls closes the trailing assistant tool call a crash left
// unanswered. Only the newest assistant is considered: an older one was followed by a
// later turn and has already been repaired by the wake that followed it.
func (e *Engine) repairInterruptedToolCalls(ctx context.Context, session *store.QualityAgentSessionMessage) error {
	messages, err := e.store.ListQualityAgentTranscriptMessages(ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID:   session.ID,
		Limit:       50,
		NewestFirst: true,
	})
	if err != nil {
		return errors.Wrap(err, "failed to read the session tail")
	}
	answers := map[string]bool{}
	for _, message := range messages {
		switch message.Role {
		case storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL:
			answers[message.ToolCallID] = true
		case storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT:
			for _, call := range message.ToolCalls.GetToolCalls() {
				if answers[call.GetId()] {
					continue
				}
				answers[call.GetId()] = true
				_, appendErr := e.appendMessage(ctx, session, &store.QualityAgentTranscriptMessage{
					Wake:           session.WakeCount,
					Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL,
					Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_RUNNER,
					Content:        interruptedToolResult,
					ToolCallID:     call.GetId(),
					ToolName:       call.GetName(),
					Error:          "interrupted",
					IdempotencyKey: "interrupted:" + call.GetId(),
				})
				if appendErr != nil {
					return appendErr
				}
			}
			return nil
		case storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE:
			// Runner notes may follow a completed assistant turn; keep looking for the
			// assistant they belong to.
		default:
			// A user/system message means the tail is complete, not a crash.
			return nil
		}
	}
	return nil
}

// pendingMessages reads the messages a previous wake did not consume.
func (e *Engine) pendingMessages(ctx context.Context, session *store.QualityAgentSessionMessage) ([]*store.QualityAgentTranscriptMessage, error) {
	// Only an event or a person's question is an input that needs consuming; assistant,
	// tool and engine rows the wake itself writes must never keep the session hot.
	messages, err := e.store.ListQualityAgentTranscriptMessages(ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID:  session.ID,
		AfterSeq:   session.ProcessedSeq,
		InputsOnly: true,
		Limit:      100,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the pending session inputs")
	}
	return messages, nil
}

// ownerAsked reports whether this wake is answering a person's question. The
// adoption tool is reachable only then; a scheduled or event wake has no owner
// instruction behind it. A message that arrived through the owner's external
// channel is the same kind of owner instruction as a product question.
func ownerAsked(pending []*store.QualityAgentTranscriptMessage) bool {
	for _, message := range pending {
		if message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK ||
			message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL {
			return true
		}
	}
	return false
}

// loadTranscript reads the messages after the compaction checkpoint.
func (e *Engine) loadTranscript(ctx context.Context, session *store.QualityAgentSessionMessage) ([]*store.QualityAgentTranscriptMessage, error) {
	messages, err := e.store.ListQualityAgentTranscriptMessages(ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID:     session.ID,
		AfterSeq:      session.SummaryThroughSeq,
		ExcludeEngine: true,
		Limit:         maxConversationMessages,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the session transcript")
	}
	return messages, nil
}

// appendMessage writes one transcript entry and returns it (the store returns the
// existing row for a retried idempotency key).
func (e *Engine) appendMessage(ctx context.Context, session *store.QualityAgentSessionMessage, message *store.QualityAgentTranscriptMessage) (*store.QualityAgentTranscriptMessage, error) {
	message.SessionID = session.ID
	message.WorkspaceID = session.WorkspaceID
	created, err := e.store.AppendQualityAgentTranscriptMessage(ctx, message)
	if err != nil {
		return nil, errors.Wrap(err, "failed to append the session message")
	}
	return created, nil
}

// recordMessage persists a message best-effort: the transcript is observability, so a
// failed write must not abort a wake that already did real work. The step is logged and
// the wake continues.
func (e *Engine) recordMessage(ctx context.Context, session *store.QualityAgentSessionMessage, message *store.QualityAgentTranscriptMessage) {
	if _, err := e.appendMessage(ctx, session, message); err != nil {
		slog.Warn("failed to record a session message",
			slog.String("session", session.ResourceID), slog.String("role", message.Role.String()),
			slog.Any("error", err))
	}
}

// recordEngine writes one runner note (UI/observability only, never model context).
func (e *Engine) recordEngine(ctx context.Context, session *store.QualityAgentSessionMessage, wake, turn int32, content string) {
	message := &store.QualityAgentTranscriptMessage{
		Wake:    wake,
		Turn:    turn,
		Role:    storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE,
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_RUNNER,
		Content: truncateRunes(content, 2000),
	}
	// Identical notes within one wake/turn collapse onto one row.
	message.IdempotencyKey = fmt.Sprintf("wake:%d:turn:%d:engine:%x", wake, turn, contentHash(content))
	e.recordMessage(ctx, session, message)
}

// recordEngineKeyed writes one runner note under an explicit idempotency key.
func (e *Engine) recordEngineKeyed(ctx context.Context, session *store.QualityAgentSessionMessage, wake, turn int32, content, key string) {
	e.recordMessage(ctx, session, &store.QualityAgentTranscriptMessage{
		Wake:           wake,
		Turn:           turn,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_RUNNER,
		Content:        truncateRunes(content, 2000),
		IdempotencyKey: key,
	})
}

// recordModelSpend writes a runner note carrying model tokens that no assistant or
// tool row owns (a discarded compaction, a failed or empty turn), so the workspace
// token ledger stays complete. Engine notes never enter the model context.
func (e *Engine) recordModelSpend(ctx context.Context, session *store.QualityAgentSessionMessage, wake, turn int32, tokens int64, note string) {
	if session == nil || tokens <= 0 {
		return
	}
	e.recordMessage(ctx, session, &store.QualityAgentTranscriptMessage{
		Wake:    wake,
		Turn:    turn,
		Role:    storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE,
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_RUNNER,
		Content: truncateRunes(note, 2000),
		Tokens:  clampInt32(tokens),
	})
}

// toolCallsSpendModelTokens reports whether a tool batch contains a tool that
// calls a model inside itself (the drafting pipeline). Only those batches need the
// workspace token guard before they start; a reply or a file write may still finish
// after the limit is crossed, because it spends no model tokens.
func toolCallsSpendModelTokens(calls []llm.ToolCall) bool {
	for _, call := range calls {
		if call.Function.Name == "draft_checks" {
			return true
		}
	}
	return false
}

// recordActivity stores the wake's current phase. It is observability: a failure is
// logged and the wake continues, because a status write must never decide the work.
func (e *Engine) recordActivity(ctx context.Context, session *store.QualityAgentSessionMessage, state storepb.QualityAgentActivityState, detail string, turn int32) {
	// The lease the claim returned is the ownership token; a wake that has no lease
	// (a focused test, or an embedded caller) writes no activity at all.
	if session.LeaseUntil == nil {
		return
	}
	if _, err := e.store.SetQualityAgentSessionActivity(ctx, session.ResourceID, state, detail, turn, e.now(), *session.LeaseUntil); err != nil {
		slog.Debug("failed to record the session activity",
			slog.String("session", session.ResourceID), log.WithError(err))
	}
}

// recordContextUsage persists the engine's latest model-input sample for the session
// detail's context meter. It is best-effort observability: a failed sample never
// aborts a wake, and the sample carries the model capacities it was measured against.
func (e *Engine) recordContextUsage(ctx context.Context, session *store.QualityAgentSessionMessage, config llm.ResolvedConfig, wake, turn int32, used int, estimated bool) {
	if session == nil || used <= 0 {
		return
	}
	// The resolved config is normalized in production; normalize again so a caller that
	// passes zero capacities cannot persist an unusable window.
	limits := llm.NormalizeModelLimits(int32(config.ContextWindow), int32(config.MaxOutputTokens))
	usage := &storepb.QualityAgentSessionContextUsage{
		UsedTokens:              clampInt32(int64(used)),
		ContextWindow:           int32(limits.ContextWindow),
		MaxOutputTokens:         int32(limits.MaxOutputTokens),
		CompactionTriggerTokens: int32(llm.CompactionTrigger(limits.ContextWindow, limits.MaxOutputTokens)),
		Model:                   config.ModelName,
		Wake:                    wake,
		Turn:                    turn,
		MeasuredAt:              timestamppb.New(e.now()),
		Estimated:               estimated,
	}
	if _, err := e.store.UpdateQualityAgentSessionContextUsage(ctx, session.ResourceID, usage); err != nil {
		slog.Warn("failed to record the session context usage",
			slog.String("session", session.ResourceID), slog.Any("error", err))
	}
}

// toolCallsToStore maps the provider's tool calls to the stored shape.
func toolCallsToStore(calls []llm.ToolCall) *storepb.QualityToolCallList {
	if len(calls) == 0 {
		return &storepb.QualityToolCallList{}
	}
	list := &storepb.QualityToolCallList{ToolCalls: make([]*storepb.QualityToolCall, 0, len(calls))}
	for _, call := range calls {
		list.ToolCalls = append(list.ToolCalls, &storepb.QualityToolCall{
			Id:        call.ID,
			Name:      call.GetName(),
			Arguments: call.Function.Arguments,
		})
	}
	return list
}

// compactable reports whether a failed turn is the request being too large: the
// provider's context window, or the loop's conversation byte cap, which is the same
// condition measured in memory. Compacting answers both; every other failure is a
// provider or tool problem that a smaller context would not fix.
func compactable(err error) bool {
	return llm.IsContextOverflow(err) || agent.IsConversationTooLarge(err)
}

func usageTokens(usage *llm.Usage) int32 {
	if usage == nil {
		return 0
	}
	if usage.TotalTokens > 0 {
		return clampInt32(usage.TotalTokens)
	}
	return clampInt32(usage.PromptTokens + usage.CompletionTokens)
}

func clampInt32(value int64) int32 {
	if value > int64(^uint32(0)>>1) {
		return int32(^uint32(0) >> 1)
	}
	return int32(value)
}
