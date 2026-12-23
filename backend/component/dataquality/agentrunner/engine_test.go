package agentrunner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/common/resource"
	"github.com/Ranxy/metaxisdata/backend/component/agent"
	"github.com/Ranxy/metaxisdata/backend/component/agent/tool"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/llm"
	"github.com/Ranxy/metaxisdata/backend/component/tools/quality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// fakeStore is the in-memory slice of the store the engine tests need.
type fakeStore struct {
	messages                []*store.QualityAgentTranscriptMessage
	recordedTokens          atomic.Int64
	memories                []*store.QualityMemoryMessage
	executions              map[int64]*store.QualityExecutionMessage
	memoryInputs            []*store.CreateQualityMemoryInput
	nextSeq                 int64
	systemUpdates           int
	contextUsage            []*storepb.QualityAgentSessionContextUsage
	agent                   *store.QualityAgentMessage
	openCases               []*store.QualityAgentCaseMessage
	rules                   []*store.QualityRuleMessage
	issues                  []*store.QualityIssueMessage
	suggestions             []*store.QualitySuggestionMessage
	issuesErr               error
	latestOwnerErr          error
	lastIssueFind           *store.FindQualityIssueMessage
	lastEnrollmentWorkspace string
	lastEnrollmentAgent     int64
	lastEnrollmentTarget    string
	contract                *store.QualityContractMessage
	participation           *store.QualityAgentParticipationLevels
	actionable              bool
	users                   map[int]*store.UserMessage
	agents                  []*store.QualityAgentMessage
	agentDatabases          []string
	lead                    *store.QualityAgentSessionMessage
	subagents               map[string]*store.QualityAgentSessionMessage
	sessionsByID            map[int64]*store.QualityAgentSessionMessage
	requests                []*store.QualityAgentRequestMessage
	requestStatusUpdates    []store.QualityAgentRequestStatus
	enrollment              *store.QualityAgentEnrollmentMessage
	lastSessionFind         *store.FindQualityAgentSessionMessage
	sessions                []*store.QualityAgentSessionMessage
	requestByID             map[string]*store.QualityAgentRequestMessage
	answerFrom              store.QualityAgentRequestStatus
	asks                    []*store.QualityAgentAskMessage
	requestsByAsk           map[int64][]*store.QualityAgentRequestMessage
	activeRequests          map[string]*store.QualityAgentRequestMessage
	activities              []recordedActivity
	activityErr             error
	files                   []*store.QualityAgentFile
	nextFileID              int64
	numbered                []*store.QualityNumberedEntity
	// collab holds the group-lane state the collab tests drive.
	collab *collabFakeStore
}

// recordedActivity is one phase write the engine made, for the activity tests.
type recordedActivity struct {
	resourceID string
	state      storepb.QualityAgentActivityState
	detail     string
	turn       int32
	at         time.Time
}

func (f *fakeStore) SetQualityAgentSessionActivity(_ context.Context, resourceID string, state storepb.QualityAgentActivityState, detail string, turn int32, at, _ time.Time) (bool, error) {
	if f.activityErr != nil {
		return false, f.activityErr
	}
	f.activities = append(f.activities, recordedActivity{
		resourceID: resourceID, state: state, detail: detail, turn: turn, at: at,
	})
	return true, nil
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		executions: map[int64]*store.QualityExecutionMessage{},
		agent:      &store.QualityAgentMessage{ID: 1, State: store.QualityAgentStateActive},
	}
}

func (*fakeStore) QualityAgentEnrollmentSummary(context.Context, string, int64) ([]*store.QualityAgentDatabaseEnrollmentSummary, error) {
	return nil, nil
}

func (*fakeStore) ListQualityAgentEnrollments(context.Context, *store.FindQualityAgentEnrollmentMessage) ([]*store.QualityAgentEnrollmentMessage, error) {
	return nil, nil
}

func (f *fakeStore) ListQualitySuggestions(_ context.Context, find *store.FindQualitySuggestionMessage) ([]*store.QualitySuggestionMessage, error) {
	var suggestions []*store.QualitySuggestionMessage
	for _, suggestion := range f.suggestions {
		if suggestion == nil {
			continue
		}
		if find.ResourceID != nil && suggestion.ResourceID != *find.ResourceID {
			continue
		}
		if len(find.ResourceIDs) > 0 && !slices.Contains(find.ResourceIDs, suggestion.ResourceID) {
			continue
		}
		if len(find.Numbers) > 0 && !slices.Contains(find.Numbers, suggestion.Number) {
			continue
		}
		if find.AgentID != nil && (suggestion.AgentID == nil || *suggestion.AgentID != *find.AgentID) {
			continue
		}
		suggestions = append(suggestions, suggestion)
	}
	return suggestions, nil
}

// FindQualityNumberedEntities is the quality_numbered_entity view read: a test
// names what a citation number resolves to instead of inferring it.
func (f *fakeStore) FindQualityNumberedEntities(_ context.Context, numbers []int64) ([]*store.QualityNumberedEntity, error) {
	var entities []*store.QualityNumberedEntity
	for _, entity := range f.numbered {
		if entity != nil && slices.Contains(numbers, entity.Number) {
			entities = append(entities, entity)
		}
	}
	return entities, nil
}

func (*fakeStore) GetQualityAgentAdoptionStatus(context.Context, int64, time.Time) (*store.QualityAgentAdoptionStatusMessage, error) {
	return &store.QualityAgentAdoptionStatusMessage{}, nil
}

func (f *fakeStore) GetQualityAgentByID(context.Context, int64) (*store.QualityAgentMessage, error) {
	return f.agent, nil
}

// GetUserByID returns the session's agent principal, which the permission gate
// checks a tool against, unless a test configured a human requester.
func (f *fakeStore) GetUserByID(_ context.Context, id int) (*store.UserMessage, error) {
	if user := f.users[id]; user != nil {
		return user, nil
	}
	return &store.UserMessage{ID: 7, Type: storepb.PrincipalType_SERVICE_ACCOUNT}, nil
}

func (f *fakeStore) ListQualityRules(_ context.Context, find *store.FindQualityRuleMessage) ([]*store.QualityRuleMessage, error) {
	var rules []*store.QualityRuleMessage
	for _, rule := range f.rules {
		if rule == nil {
			continue
		}
		if !find.IncludeArchived && rule.State == storepb.QualityRuleState_QUALITY_RULE_STATE_ARCHIVED {
			continue
		}
		if find.ResourceID != nil && rule.ResourceID != *find.ResourceID {
			continue
		}
		if len(find.ResourceIDs) > 0 && !slices.Contains(find.ResourceIDs, rule.ResourceID) {
			continue
		}
		if len(find.Numbers) > 0 && !slices.Contains(find.Numbers, rule.Number) {
			continue
		}
		if find.OwnerID != nil && (rule.OwnerID == nil || *rule.OwnerID != *find.OwnerID) {
			continue
		}
		if find.Scopes != nil {
			matched := false
			for _, scope := range find.Scopes {
				if rule.TargetGUID == scope.ID || strings.HasPrefix(rule.TargetGUID, scope.ID+";") {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func (f *fakeStore) CountQualityRules(ctx context.Context, find *store.FindQualityRuleMessage) (int, error) {
	rules, err := f.ListQualityRules(ctx, find)
	if err != nil {
		return 0, err
	}
	return len(rules), nil
}

func (f *fakeStore) ListQualityAgentDatabases(context.Context, int64) ([]string, error) {
	return f.agentDatabases, nil
}

func (f *fakeStore) ListQualityAgents(context.Context) ([]*store.QualityAgentMessage, error) {
	return f.agents, nil
}

func (f *fakeStore) ListQualityRulesByIDs(_ context.Context, ids []int64) ([]*store.QualityRuleMessage, error) {
	wanted := make(map[int64]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	var rules []*store.QualityRuleMessage
	for _, rule := range f.rules {
		if rule != nil && wanted[rule.ID] {
			rules = append(rules, rule)
		}
	}
	return rules, nil
}

func (f *fakeStore) GetQualityContract(context.Context, string, storepb.MetaType) (*store.QualityContractMessage, error) {
	return f.contract, nil
}

// participation is the delegation cascade the prompt and the verbs read.
func (f *fakeStore) GetQualityAgentParticipation(context.Context, int64, string, string) (*store.QualityAgentParticipationLevels, error) {
	if f.participation == nil {
		return &store.QualityAgentParticipationLevels{Agent: store.QualityAgentParticipationRepair}, nil
	}
	return f.participation, nil
}

// openCases is what the wake prompt and the next-wake merge read.
func (f *fakeStore) ListOpenQualityAgentCasesByTarget(context.Context, int64, string, int) ([]*store.QualityAgentCaseMessage, error) {
	return f.openCases, nil
}

func (f *fakeStore) ListQualityExecutions(_ context.Context, find *store.FindQualityExecutionMessage) ([]*store.QualityExecutionMessage, error) {
	executions := make([]*store.QualityExecutionMessage, 0, len(f.executions))
	for _, execution := range f.executions {
		if execution == nil {
			continue
		}
		if len(find.IDs) > 0 && !slices.Contains(find.IDs, execution.ID) {
			continue
		}
		if len(find.Numbers) > 0 && !slices.Contains(find.Numbers, execution.Number) {
			continue
		}
		executions = append(executions, execution)
	}
	return executions, nil
}

func (f *fakeStore) ListQualityIssues(_ context.Context, find *store.FindQualityIssueMessage) ([]*store.QualityIssueMessage, error) {
	f.lastIssueFind = find
	if f.issuesErr != nil {
		return nil, f.issuesErr
	}
	matched := make([]*store.QualityIssueMessage, 0, len(f.issues))
	for _, issue := range f.issues {
		if issue == nil {
			continue
		}
		// The real store ANDs its predicates; the resolver reads the two reference
		// forms separately precisely because of that.
		if len(find.ResourceIDs) > 0 && !slices.Contains(find.ResourceIDs, issue.ResourceID) {
			continue
		}
		if len(find.Numbers) > 0 && !slices.Contains(find.Numbers, issue.Number) {
			continue
		}
		matched = append(matched, issue)
	}
	return matched, nil
}

func (f *fakeStore) GetQualityExecution(_ context.Context, id int64) (*store.QualityExecutionMessage, error) {
	return f.executions[id], nil
}

func (f *fakeStore) ListQualityMemories(context.Context, *store.FindQualityMemoryMessage) ([]*store.QualityMemoryMessage, error) {
	return f.memories, nil
}

func (f *fakeStore) CreateQualityMemory(_ context.Context, input *store.CreateQualityMemoryInput) (*store.QualityMemoryMessage, error) {
	f.memoryInputs = append(f.memoryInputs, input)
	memory := &store.QualityMemoryMessage{
		ResourceID: input.ResourceID,
		Subject:    input.Subject,
		Statement:  input.Statement,
		Status:     storepb.QualityMemoryStatus_QUALITY_MEMORY_STATUS_CONFIRMED,
		Evidence:   input.Evidence,
		ExpiresAt:  input.ExpiresAt,
	}
	f.memories = append(f.memories, memory)
	return memory, nil
}

func (f *fakeStore) AppendQualityAgentTranscriptMessage(_ context.Context, input *store.QualityAgentTranscriptMessage) (*store.QualityAgentTranscriptMessage, error) {
	if input.IdempotencyKey != "" {
		for _, existing := range f.messages {
			if existing.SessionID == input.SessionID && existing.IdempotencyKey == input.IdempotencyKey {
				return existing, nil
			}
		}
	}
	f.nextSeq++
	message := *input
	message.ID = f.nextSeq
	message.Seq = f.nextSeq
	f.messages = append(f.messages, &message)
	f.recordedTokens.Add(int64(message.Tokens))
	return &message, nil
}

// transcriptTokens is the race-safe token ledger the budget checks read while the
// engine is still writing transcript rows.
func (f *fakeStore) transcriptTokens() int64 {
	return f.recordedTokens.Load()
}

func (f *fakeStore) UpdateQualityAgentSystemMessage(_ context.Context, sessionID int64, content string) (bool, error) {
	for _, message := range f.messages {
		if message.SessionID == sessionID && message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_SYSTEM {
			message.Content = content
			f.systemUpdates++
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeStore) UpdateQualityAgentSessionContextUsage(_ context.Context, _ string, usage *storepb.QualityAgentSessionContextUsage) (bool, error) {
	f.contextUsage = append(f.contextUsage, usage)
	return true, nil
}

// LatestQualityAgentOwnerChatMessage returns the newest model-authored owner chat row
// in the in-memory transcript. A test row with a zero CreatedAt reads as long ago, which
// is what a quiet-window test that only cares about the bound wants. latestOwnerErr
// exercises the fail-open policy.
func (f *fakeStore) LatestQualityAgentOwnerChatMessage(_ context.Context, sessionID int64) (time.Time, string, bool, error) {
	if f.latestOwnerErr != nil {
		return time.Time{}, "", false, f.latestOwnerErr
	}
	var latest time.Time
	key := ""
	found := false
	for _, message := range f.messages {
		if message.SessionID != sessionID ||
			message.Role != storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT ||
			message.Audience != storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER ||
			message.Origin != storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL {
			continue
		}
		if message.Intent != storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_MESSAGE &&
			message.Intent != storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_QUESTION &&
			message.Intent != storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER {
			continue
		}
		if !found || message.CreatedAt.After(latest) {
			latest = message.CreatedAt
			key = message.IdempotencyKey
			found = true
		}
	}
	return latest, key, found, nil
}

func (f *fakeStore) ListQualityAgentTranscriptMessages(_ context.Context, find *store.FindQualityAgentTranscriptMessage) ([]*store.QualityAgentTranscriptMessage, error) {
	var matches []*store.QualityAgentTranscriptMessage
	for _, message := range f.messages {
		if message.SessionID != find.SessionID || message.Seq <= find.AfterSeq {
			continue
		}
		if find.ExcludeEngine && message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE {
			continue
		}
		if find.Role != nil && message.Role != *find.Role {
			continue
		}
		if find.InputsOnly {
			isUser := message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER
			isEvent := message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_EVENT
			isAsk := message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK
			isChannel := message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL
			isAgent := message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT
			isNotice := message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_NOTICE
			if !isUser || (!isEvent && !isAsk && !isChannel && !isAgent && !isNotice) {
				continue
			}
		}
		matches = append(matches, message)
	}
	slices.SortFunc(matches, func(a, b *store.QualityAgentTranscriptMessage) int {
		switch {
		case a.Seq < b.Seq:
			return -1
		case a.Seq > b.Seq:
			return 1
		default:
			return 0
		}
	})
	if find.NewestFirst {
		slices.Reverse(matches)
	}
	if find.Offset > 0 && find.Offset < len(matches) {
		matches = matches[find.Offset:]
	}
	limit := find.Limit
	if limit <= 0 {
		limit = 200
	}
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches, nil
}

func (*fakeStore) UpdateQualityAgentSessionCompaction(context.Context, string, string, int64) (bool, error) {
	return true, nil
}

// CreateQualityAgentFile mimics the store's idempotent insert: the same session and
// key returns the first row instead of writing a second one.
func (f *fakeStore) CreateQualityAgentFile(_ context.Context, input *store.CreateQualityAgentFileInput) (*store.QualityAgentFile, error) {
	if input == nil {
		return nil, errors.New("a file needs an input")
	}
	if input.IdempotencyKey != "" {
		for _, existing := range f.files {
			if existing.SessionID == input.SessionID && existing.IdempotencyKey == input.IdempotencyKey {
				return existing, nil
			}
		}
	}
	f.nextFileID++
	resourceID := fmt.Sprintf("file%d", f.nextFileID)
	blobStore := input.BlobStore
	if blobStore == "" {
		blobStore = "pg"
	}
	blobKey := input.BlobKey
	if blobKey == "" {
		blobKey = resourceID
	}
	file := &store.QualityAgentFile{
		ID:             f.nextFileID,
		ResourceID:     resourceID,
		WorkspaceID:    input.WorkspaceID,
		AgentID:        input.AgentID,
		SessionID:      input.SessionID,
		DisplayName:    input.DisplayName,
		ContentType:    input.ContentType,
		SizeBytes:      input.SizeBytes,
		SHA256:         input.SHA256,
		BlobStore:      blobStore,
		BlobKey:        blobKey,
		IdempotencyKey: input.IdempotencyKey,
		CreatedAt:      time.Now().UTC(),
	}
	f.files = append(f.files, file)
	return file, nil
}

func (f *fakeStore) GetQualityAgentFileBySessionKey(_ context.Context, sessionID int64, idempotencyKey string) (*store.QualityAgentFile, error) {
	for _, file := range f.files {
		if file.SessionID == sessionID && file.IdempotencyKey == idempotencyKey {
			return file, nil
		}
	}
	return nil, nil
}

func (f *fakeStore) ListQualityAgentFilesByResourceIDs(_ context.Context, sessionID int64, resourceIDs []string) ([]*store.QualityAgentFile, error) {
	files := make([]*store.QualityAgentFile, 0, len(resourceIDs))
	for _, file := range f.files {
		if file.SessionID != sessionID {
			continue
		}
		if slices.Contains(resourceIDs, file.ResourceID) {
			files = append(files, file)
		}
	}
	return files, nil
}

func (f *fakeStore) MarkQualityAgentFileReady(_ context.Context, id int64, readyAt time.Time) error {
	for _, file := range f.files {
		if file.ID != id {
			continue
		}
		if file.ReadyAt == nil {
			at := readyAt.UTC()
			file.ReadyAt = &at
		}
		return nil
	}
	return errors.New("the quality agent file does not exist")
}

func (f *fakeStore) ReclaimUnreferencedQualityAgentFile(_ context.Context, id int64) (*store.QualityAgentFile, error) {
	for index, file := range f.files {
		if file.ID != id {
			continue
		}
		f.files = append(f.files[:index], f.files[index+1:]...)
		return file, nil
	}
	return nil, nil
}

func (f *fakeStore) GetQualityAgentConversation(context.Context, int64) (*store.QualityAgentSessionMessage, error) {
	return f.lead, nil
}

func (f *fakeStore) GetQualityAgentSessionByID(_ context.Context, id int64) (*store.QualityAgentSessionMessage, error) {
	return f.sessionsByID[id], nil
}

func (f *fakeStore) GetQualityAgentSubagentByAddress(_ context.Context, _ int64, address string) (*store.QualityAgentSessionMessage, error) {
	return f.subagents[address], nil
}

func (f *fakeStore) ListQualityAgentSessions(_ context.Context, find *store.FindQualityAgentSessionMessage) ([]*store.QualityAgentSessionMessage, error) {
	f.lastSessionFind = find
	return f.sessions, nil
}

func (f *fakeStore) DeliverQualityAgentMessage(_ context.Context, _ *store.QualityAgentSessionMessage, input *store.QualityAgentTranscriptMessage) (*store.QualityAgentTranscriptMessage, error) {
	return f.AppendQualityAgentTranscriptMessage(context.Background(), input)
}

func (*fakeStore) AdvanceQualityAgentSessionWake(context.Context, string, time.Time) (bool, error) {
	return true, nil
}

func (f *fakeStore) HasActionableQualityExecutionsSince(context.Context, string, time.Time) (bool, error) {
	return f.actionable, nil
}

func (*fakeStore) CreateQualityAgentRequest(_ context.Context, message *store.QualityAgentRequestMessage) (*store.QualityAgentRequestMessage, bool, error) {
	return message, true, nil
}

func (f *fakeStore) GetQualityAgentRequestByResourceID(_ context.Context, resourceID string) (*store.QualityAgentRequestMessage, error) {
	return f.requestByID[resourceID], nil
}

func (f *fakeStore) GetQualityAgentCaseByResourceID(_ context.Context, resourceID string) (*store.QualityAgentCaseMessage, error) {
	for _, openCase := range f.openCases {
		if openCase.ResourceID == resourceID {
			return openCase, nil
		}
	}
	return nil, nil
}

func (f *fakeStore) ListQualityAgentRequests(context.Context, int64, []store.QualityAgentRequestStatus, string, int) ([]*store.QualityAgentRequestMessage, error) {
	return f.requests, nil
}

func (f *fakeStore) ListQualityAgentOpenQuestions(_ context.Context, agentID int64, targetGUID string, limit int) ([]*store.QualityAgentRequestMessage, error) {
	if limit <= 0 {
		limit = 50
	}
	out := make([]*store.QualityAgentRequestMessage, 0, len(f.requests))
	for index := len(f.requests) - 1; index >= 0 && len(out) < limit; index-- {
		request := f.requests[index]
		if request.AgentID == agentID && request.TargetGUID == targetGUID &&
			request.Kind == store.QualityAgentRequestKindQuestion &&
			(request.Status == store.QualityAgentRequestStatusOpen ||
				request.Status == store.QualityAgentRequestStatusForwarded) {
			out = append(out, request)
		}
	}
	return out, nil
}

func (f *fakeStore) UpdateQualityAgentRequestStatus(_ context.Context, _ string, _, to store.QualityAgentRequestStatus, _ *int64, _ string, _ *int32, _ time.Time) (*store.QualityAgentRequestMessage, bool, error) {
	f.requestStatusUpdates = append(f.requestStatusUpdates, to)
	return &store.QualityAgentRequestMessage{Status: to}, true, nil
}

func (*fakeStore) ResolveQualityAgentRequestsForCase(context.Context, int64, string, time.Time) (int64, error) {
	return 0, nil
}

func (*fakeStore) CreateQualityAgentAsk(_ context.Context, message *store.QualityAgentAskMessage) (*store.QualityAgentAskMessage, error) {
	return message, nil
}

func (f *fakeStore) RaiseQualityAgentRequest(_ context.Context, message *store.QualityAgentRequestMessage, lead *store.QualityAgentSessionMessage, notice *store.QualityAgentTranscriptMessage) (*store.QualityAgentRequestMessage, bool, error) {
	existing := f.activeRequests[message.DedupeKey]
	if existing == nil {
		for _, candidate := range f.requests {
			if candidate.DedupeKey == message.DedupeKey &&
				(candidate.Status == store.QualityAgentRequestStatusOpen ||
					candidate.Status == store.QualityAgentRequestStatusForwarded) {
				existing = candidate
				break
			}
		}
	}
	if existing != nil {
		// Mirrors store.normalizeQuestionText; the store pure-function test is the source
		// of truth for the normalization itself.
		if message.ConflictOnDifferentQuestion &&
			strings.Join(strings.Fields(existing.Question), " ") != strings.Join(strings.Fields(message.Question), " ") {
			return nil, false, common.Errorf(common.Conflict,
				"the question key is already used by request %s for a different question", existing.ResourceID)
		}
		return existing, false, nil
	}
	if message.ResourceID == "" {
		message.ResourceID = fmt.Sprintf("request-%d", len(f.requests)+1)
	}
	if message.Status == 0 {
		message.Status = store.QualityAgentRequestStatusOpen
	}
	f.requests = append(f.requests, message)
	notice.SessionID = lead.ID
	if _, err := f.AppendQualityAgentTranscriptMessage(context.Background(), notice); err != nil {
		return nil, false, err
	}
	return message, true, nil
}

func (f *fakeStore) AnswerQualityAgentRequestAtomic(_ context.Context, _ string, from store.QualityAgentRequestStatus, _ string, _ *store.QualityAgentSessionMessage, _ *store.QualityAgentTranscriptMessage, _ time.Time) (*store.QualityAgentRequestMessage, *store.QualityAgentTranscriptMessage, bool, error) {
	f.answerFrom = from
	return &store.QualityAgentRequestMessage{}, &store.QualityAgentTranscriptMessage{}, true, nil
}

// CreateQualityAgentAskDeduped mirrors the store's dedupe: an open ask holding the
// same key is returned and no second owner message is written.
func (f *fakeStore) CreateQualityAgentAskDeduped(_ context.Context, ask *store.QualityAgentAskMessage, lead *store.QualityAgentSessionMessage, message *store.QualityAgentTranscriptMessage, requests []*store.QualityAgentRequestMessage, _ time.Time) (*store.QualityAgentAskMessage, bool, error) {
	if ask.Status == 0 {
		ask.Status = store.QualityAgentAskStatusOpen
	}
	if ask.Kind == 0 {
		ask.Kind = store.QualityAgentAskKindQuestion
	}
	for _, existing := range f.asks {
		if existing.AgentID == ask.AgentID && existing.DedupeKey != "" && existing.DedupeKey == ask.DedupeKey &&
			existing.Status == store.QualityAgentAskStatusOpen {
			return existing, false, nil
		}
	}
	message.SessionID = lead.ID
	if _, err := f.AppendQualityAgentTranscriptMessage(context.Background(), message); err != nil {
		return nil, false, err
	}
	if ask.ID == 0 {
		ask.ID = int64(len(f.asks) + 1)
	}
	if ask.ResourceID == "" {
		ask.ResourceID = fmt.Sprintf("ask-%d", ask.ID)
	}
	for _, request := range requests {
		askID := ask.ID
		request.AskID = &askID
		request.Status = store.QualityAgentRequestStatusForwarded
	}
	f.asks = append(f.asks, ask)
	return ask, true, nil
}

func (*fakeStore) ResolveQualityAgentAskIfDrained(context.Context, int64, time.Time) (bool, error) {
	return false, nil
}

func (f *fakeStore) GetQualityAgentEnrollmentByTarget(_ context.Context, workspaceID string, agentID int64, targetGUID string) (*store.QualityAgentEnrollmentMessage, error) {
	f.lastEnrollmentWorkspace = workspaceID
	f.lastEnrollmentAgent = agentID
	f.lastEnrollmentTarget = targetGUID
	return f.enrollment, nil
}

func (f *fakeStore) GetQualityAgentAskByResourceID(_ context.Context, resourceID string) (*store.QualityAgentAskMessage, error) {
	for _, ask := range f.asks {
		if ask.ResourceID == resourceID {
			return ask, nil
		}
	}
	return nil, nil
}

func (f *fakeStore) ListQualityAgentAsks(context.Context, int64, []store.QualityAgentAskStatus, int) ([]*store.QualityAgentAskMessage, error) {
	return f.asks, nil
}

func (f *fakeStore) ListQualityAgentAsksByIDs(_ context.Context, ids []int64) (map[int64]*store.QualityAgentAskMessage, error) {
	asks := make(map[int64]*store.QualityAgentAskMessage, len(ids))
	for _, id := range ids {
		for _, ask := range f.asks {
			if ask.ID == id {
				asks[id] = ask
				break
			}
		}
	}
	return asks, nil
}

func (f *fakeStore) ListQualityAgentRequestsByAskIDs(context.Context, []int64) (map[int64][]*store.QualityAgentRequestMessage, error) {
	if f.requestsByAsk == nil {
		return map[int64][]*store.QualityAgentRequestMessage{}, nil
	}
	return f.requestsByAsk, nil
}

func (f *fakeStore) CancelQualityAgentAskAtomic(_ context.Context, resourceID string, message *store.QualityAgentTranscriptMessage, _ time.Time) (*store.QualityAgentAskMessage, *store.QualityAgentTranscriptMessage, int64, error) {
	var found *store.QualityAgentAskMessage
	for _, ask := range f.asks {
		if ask.ResourceID == resourceID && ask.Status == store.QualityAgentAskStatusOpen {
			found = ask
			break
		}
	}
	if found == nil {
		return nil, nil, 0, common.Errorf(common.Conflict, "the ask is no longer open")
	}
	found.Status = store.QualityAgentAskStatusCancelled
	if found.ConversationSessionID != nil {
		message.SessionID = *found.ConversationSessionID
	}
	if _, err := f.AppendQualityAgentTranscriptMessage(context.Background(), message); err != nil {
		return nil, nil, 0, err
	}
	var released int64
	for _, request := range f.requests {
		if request.AskID != nil && *request.AskID == found.ID && request.Status == store.QualityAgentRequestStatusForwarded {
			request.Status = store.QualityAgentRequestStatusOpen
			request.AskID = nil
			released++
		}
	}
	return found, message, released, nil
}
func (*fakeStore) ResolveQualityAgentAsk(context.Context, string, store.QualityAgentAskStatus, time.Time) (bool, error) {
	return false, nil
}

func toolCall(id, name, arguments string) llm.ToolCall {
	var call llm.ToolCall
	call.ID = id
	call.Type = "function"
	call.Function.Name = name
	call.Function.Arguments = arguments
	return call
}

// scriptedTurn is one LLM turn a scripted provider plays.
type scriptedTurn struct {
	content   string
	reasoning string
	toolCalls []llm.ToolCall
}

// scriptedChat plays a fixed sequence of LLM turns and executes their tool calls
// through the wake's executor, like the real loop does.
func scriptedChat(turns []scriptedTurn) Chat {
	return func(ctx context.Context, cfg agent.Config) <-chan agent.Event {
		events := make(chan agent.Event, 32)
		go func() {
			defer close(events)
			for i, turn := range turns {
				number := i + 1
				if cfg.BeforeModelCall != nil {
					if err := cfg.BeforeModelCall(ctx); err != nil {
						events <- agent.Event{Type: agent.EventError, Error: err}
						return
					}
				}
				events <- agent.Event{Type: agent.EventTurnStart, Turn: number}
				turnUsage := &llm.Usage{PromptTokens: 100, CompletionTokens: 10, TotalTokens: 110}
				events <- agent.Event{Type: agent.EventUsage, Turn: number, Usage: turnUsage}
				assistant := agent.Message{Role: "assistant", Content: turn.content, Reasoning: turn.reasoning, ToolCalls: turn.toolCalls}
				events <- agent.Event{Type: agent.EventAssistant, Assistant: &assistant, Turn: number}
				if len(turn.toolCalls) > 0 && cfg.BeforeToolCall != nil {
					if err := cfg.BeforeToolCall(ctx, number, turnUsage, turn.toolCalls); err != nil {
						events <- agent.Event{Type: agent.EventError, Error: err}
						return
					}
				}
				for index := range turn.toolCalls {
					events <- agent.Event{Type: agent.EventToolStart, ToolCall: &turn.toolCalls[index], Turn: number}
				}
				for _, call := range turn.toolCalls {
					results, err := cfg.Executor(call)
					content := ""
					if len(results) > 0 {
						content = results[0].Content
					}
					event := agent.Event{Type: agent.EventToolEnd, ToolCall: &call, ToolResult: content, Turn: number}
					if err != nil {
						event.ToolResult = "error: " + err.Error()
						event.ToolError = err.Error()
					}
					events <- event
				}
				if len(turn.toolCalls) == 0 {
					events <- agent.Event{Type: agent.EventEnd, Turn: number}
					return
				}
			}
			events <- agent.Event{Type: agent.EventEnd}
		}()
		return events
	}
}

func resolveToModel(context.Context, *store.QualityAgentMessage) (llm.ResolvedConfig, bool, error) {
	return llm.ResolvedConfig{ModelName: "test-model"}, true, nil
}

func testSession() *store.QualityAgentSessionMessage {
	// The claim returns the lease that becomes the activity write's ownership token.
	lease := time.Unix(20_000, 0).UTC()
	return &store.QualityAgentSessionMessage{
		ID:               1,
		ResourceID:       "session-1",
		WorkspaceID:      "ws",
		TargetGUID:       "target-1",
		TargetType:       storepb.MetaType(1),
		AgentPrincipalID: 7,
		State:            storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED,
		EngineState:      &storepb.QualityAgentSessionEngineState{},
		LeaseUntil:       &lease,
	}
}

// engineNoteContent joins the runner notes of a transcript, which is where a
// no-model wake records what it reviewed.
func engineNoteContent(messages []*store.QualityAgentTranscriptMessage) string {
	var parts []string
	for _, message := range messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE {
			parts = append(parts, message.Content)
		}
	}
	return strings.Join(parts, "\n")
}

func roles(messages []*store.QualityAgentTranscriptMessage) []storepb.QualityAgentMessageRole {
	result := make([]storepb.QualityAgentMessageRole, 0, len(messages))
	for _, message := range messages {
		result = append(result, message.Role)
	}
	return result
}

// One wake must append the wake message, the assistant turns, the tool result and the
// engine notes in order, so the transcript is the conversation the model saw.
func TestWakeRecordsTheConversation(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{content: "let me look", reasoning: "check the plan first", toolCalls: []llm.ToolCall{toolCall("call_1", "get_target_summary", "{}")}},
		{content: "nothing needs attention"},
	}), resolveToModel, nil)

	outcome, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.False(t, outcome.Blocked)
	require.Nil(t, outcome.NextWakeAt)
	require.Zero(t, outcome.ProcessedSeq, "assistant/tool/engine rows are not inputs")
	require.Contains(t, outcome.Summary, "wake finished")

	require.Equal(t, []storepb.QualityAgentMessageRole{
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_SYSTEM,
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE,
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL,
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE,
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE,
	}, roles(stores.messages))

	assistant := stores.messages[3]
	require.Equal(t, "let me look", assistant.Content)
	require.Equal(t, "check the plan first", assistant.Reasoning)
	require.Len(t, assistant.ToolCalls.GetToolCalls(), 1)
	require.Equal(t, "get_target_summary", assistant.ToolCalls.GetToolCalls()[0].GetName())
	require.Equal(t, int32(110), assistant.Tokens)

	require.Equal(t, "call_1", stores.messages[4].ToolCallID)
	require.Contains(t, stores.messages[4].Content, "gap")
}

// schedule_wake moves the next wake earlier without ending the wake by itself.
func TestWakeSchedulesAnEarlierWake(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{content: "more work to do", toolCalls: []llm.ToolCall{toolCall("call_1", "schedule_wake", `{"after_minutes":5,"reason":"wait for the next sync"}`)}},
		{content: "stopping for now"},
	}), resolveToModel, nil)

	before := time.Now()
	outcome, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.NotNil(t, outcome.NextWakeAt)
	require.WithinDuration(t, before.Add(5*time.Minute), *outcome.NextWakeAt, time.Minute)
	require.Contains(t, outcome.Summary, "scheduled an earlier wake")
}

// A scheduled wake is the earliest one: a model asking for a later wake must not
// postpone a withheld owner update the engine already scheduled.
func TestScheduleWakeDoesNotPostponeAnEarlierWake(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	engine := NewEngine(stores)
	earlier := time.Unix(10_000, 0).UTC()
	control := &wakeControl{wake: 2, nextWake: &earlier, scheduleReason: "the owner update window opens"}

	result, err := engine.executeTool(context.Background(), leadTestSession(), nil, "schedule_wake",
		`{"after_minutes":30,"reason":"later"}`, control, "call")
	require.NoError(t, err)
	require.Contains(t, result, `"scheduled":false`)
	require.Equal(t, earlier, *control.nextWake)
	require.Equal(t, "the owner update window opens", control.scheduleReason)
}

// The same infrastructure blocker has to persist for three wakes before the session parks.
func TestWakeParksTheSessionAfterRepeatedBlocker(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	session := testSession()
	session.EngineState = &storepb.QualityAgentSessionEngineState{BlockedCode: "wake-budget", BlockedRounds: 2}
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{content: "blocked", toolCalls: []llm.ToolCall{toolCall("call_1", "block_session", `{"code":"wake-budget","reason":"the hourly budget is spent"}`)}},
		{content: "stopping"},
	}), resolveToModel, nil)

	outcome, err := engine.Wake(context.Background(), session, Options{})
	require.NoError(t, err)
	require.True(t, outcome.Blocked)
	require.Equal(t, "wake-budget", outcome.BlockedCode)
	require.Contains(t, outcome.BlockedReason, "hourly budget")
	require.Equal(t, int32(3), outcome.EngineState.GetBlockedRounds())
}

// A decision never parks the session: blocking is for the runtime, and a work item goes to
// escalate_case. A parked session silenced every target it covered and nothing could wake it.
func TestWakeRefusesToParkTheSessionForADecision(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	session := testSession()
	session.EngineState = &storepb.QualityAgentSessionEngineState{BlockedCode: "needs-data", BlockedRounds: 2}
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{content: "blocked", toolCalls: []llm.ToolCall{toolCall("call_1", "block_session", `{"code":"needs-data","reason":"the source table is empty"}`)}},
		{content: "escalating"},
	}), resolveToModel, nil)

	outcome, err := engine.Wake(context.Background(), session, Options{})
	require.NoError(t, err)
	require.False(t, outcome.Blocked, "a decision is a case escalation, not a session park")
	require.Empty(t, outcome.BlockedCode)
}

// Without a model the wake still surveys the target and writes a note to the transcript.
func TestWakeFallsBackToTheDeterministicSurvey(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	engine := NewEngine(stores)

	outcome, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.False(t, outcome.Blocked)
	require.NotNil(t, outcome.NextWakeAt)
	require.WithinDuration(t, time.Now().Add(maintainWake), *outcome.NextWakeAt, time.Minute)
	require.Contains(t, outcome.Summary, "surveyed")
}

// An event whose execution failed or errored is reviewed deterministically and its
// facts stay in the transcript. An error is as much something the agent should look
// at as a FAIL; without a model there is no root cause to conclude, so no knowledge
// object is written.
func TestWakeReviewsFailedAndErroredExecutionsWithoutAModel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		executionID int64
		status      storepb.QualityStatus
		failedRows  int64
		errorCode   string
		errorReason string
		wantNote    string
	}{
		{
			name:        "failed execution",
			executionID: 7,
			status:      storepb.QualityStatus_QUALITY_STATUS_FAIL,
			failedRows:  12,
			wantNote:    "execution qualityExecutions/7 finished QUALITY_STATUS_FAIL with 12 failed rows",
		},
		{
			name:        "errored execution",
			executionID: 9,
			status:      storepb.QualityStatus_QUALITY_STATUS_ERROR,
			errorCode:   "NO_READ_ONLY_SOURCE",
			errorReason: "the source is not readable",
			wantNote:    "execution qualityExecutions/9 ended NO_READ_ONLY_SOURCE: the source is not readable",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			stores := newFakeStore()
			stores.executions[test.executionID] = &store.QualityExecutionMessage{
				ID:           test.executionID,
				TargetGUID:   "target-1",
				TargetType:   storepb.MetaType(1),
				Status:       test.status,
				FailedRows:   test.failedRows,
				ErrorCode:    test.errorCode,
				ErrorMessage: test.errorReason,
			}
			reference := fmt.Sprintf("qualityExecutions/%d", test.executionID)
			message, err := stores.AppendQualityAgentTranscriptMessage(context.Background(), &store.QualityAgentTranscriptMessage{
				SessionID: 1, WorkspaceID: "ws", Role: storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
				Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_EVENT,
				Content: "execution event", Reference: reference,
				IdempotencyKey: fmt.Sprintf("event:execution:%d", test.executionID),
			})
			require.NoError(t, err)
			session := testSession()
			session.ProcessedSeq = message.Seq - 1

			outcome, err := NewEngine(stores).Wake(context.Background(), session, Options{})
			require.NoError(t, err)
			require.False(t, outcome.Blocked)
			require.Contains(t, outcome.Summary, "reviewed 1 event(s)")
			require.Empty(t, stores.memoryInputs, "a deterministic review writes no knowledge object")
			require.Contains(t, engineNoteContent(stores.messages), test.wantNote)
		})
	}
}

// A person's question cannot be answered without a model, so the session parks instead
// of silently doing nothing.
func TestWakeBlocksAQuestionWithoutAModel(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	message, err := stores.AppendQualityAgentTranscriptMessage(context.Background(), &store.QualityAgentTranscriptMessage{
		SessionID: 1, WorkspaceID: "ws", Role: storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content: "why did the row count drop?", IdempotencyKey: "ask:1",
	})
	require.NoError(t, err)
	session := testSession()
	session.ProcessedSeq = message.Seq - 1

	outcome, err := NewEngine(stores).Wake(context.Background(), session, Options{})
	require.NoError(t, err)
	require.True(t, outcome.Blocked)
	require.Equal(t, "needs-human", outcome.BlockedCode)
	require.Contains(t, outcome.BlockedReason, "needs the model")
}

// The wake message is idempotent: a retried wake reuses the stored user message instead
// of adding a second one.
func TestWakeReusesTheStoredWakeMessage(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	session := testSession()
	_, err := stores.AppendQualityAgentTranscriptMessage(context.Background(), &store.QualityAgentTranscriptMessage{
		SessionID: 1, WorkspaceID: "ws", Wake: 1,
		Role:    storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE,
		Content: "retry", IdempotencyKey: "wake:1",
	})
	require.NoError(t, err)
	before := len(stores.messages)

	outcome, err := NewEngine(stores).Wake(context.Background(), session, Options{})
	require.NoError(t, err)
	require.Zero(t, outcome.ProcessedSeq)
	userMessages := 0
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER {
			userMessages++
		}
	}
	require.Equal(t, 1, userMessages)
	require.Greater(t, len(stores.messages), before)
}

// The watermark counts only external inputs: the assistant/tool/engine rows a wake
// writes must not make the session look due again (the review's hot-loop blocker).
func TestWakeWatermarkCountsOnlyExternalInputs(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	session := testSession()
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{{content: "nothing to do"}}), resolveToModel, nil)
	outcome, err := engine.Wake(context.Background(), session, Options{})
	require.NoError(t, err)
	require.Zero(t, outcome.ProcessedSeq)
	require.Greater(t, len(stores.messages), 3, "assistant/engine rows were written")

	// A pending event is consumed by the model wake (it is in the rebuilt context).
	event, err := stores.AppendQualityAgentTranscriptMessage(context.Background(), &store.QualityAgentTranscriptMessage{
		SessionID: 1, WorkspaceID: "ws", Role: storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_EVENT,
		Content: "execution 1 failed", Reference: "qualityExecutions/1", IdempotencyKey: "event:execution:1",
	})
	require.NoError(t, err)
	outcome, err = engine.Wake(context.Background(), session, Options{})
	require.NoError(t, err)
	require.Equal(t, event.Seq, outcome.ProcessedSeq)
}

// The no-model path reviews every pending event it can up to the per-wake bound, not
// just the first; the rest stay above the watermark so the runner picks them up on the
// next wake.
func TestDeterministicWakeReviewsPendingEventsUpToTheBound(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		events       int
		wantReviewed int
	}{
		{name: "every pending event when under the bound", events: 2, wantReviewed: 2},
		{name: "the bound leaves the rest pending", events: maxDeterministicEvents + 1, wantReviewed: maxDeterministicEvents},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			stores := newFakeStore()
			for id := int64(1); id <= int64(test.events); id++ {
				stores.executions[id] = &store.QualityExecutionMessage{
					ID: id, TargetGUID: "target-1", TargetType: storepb.MetaType(1),
					Status: storepb.QualityStatus_QUALITY_STATUS_FAIL,
				}
				_, err := stores.AppendQualityAgentTranscriptMessage(context.Background(), &store.QualityAgentTranscriptMessage{
					SessionID: 1, WorkspaceID: "ws", Role: storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
					Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_EVENT,
					Content: "event", Reference: fmt.Sprintf("qualityExecutions/%d", id),
					IdempotencyKey: fmt.Sprintf("event:%d", id),
				})
				require.NoError(t, err)
			}

			outcome, err := NewEngine(stores).Wake(context.Background(), testSession(), Options{})
			require.NoError(t, err)
			require.Equal(t, test.wantReviewed, strings.Count(engineNoteContent(stores.messages), "deterministic event review"))
			// The events are the session's first rows, so the watermark is the seq of the
			// last reviewed event.
			require.Equal(t, int64(test.wantReviewed), outcome.ProcessedSeq)
			if test.wantReviewed < test.events {
				require.Less(t, outcome.ProcessedSeq, int64(test.events), "the last event is still pending")
			}
		})
	}
}

// A health event names a check, not an execution, and there is no verdict to review
// without a model. The wake must record it and move on: parking the session would
// silence the target exactly when it is reporting that it never concludes.
func TestDeterministicWakeReviewsAHealthEventWithoutParking(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	_, err := stores.AppendQualityAgentTranscriptMessage(context.Background(), &store.QualityAgentTranscriptMessage{
		SessionID: 1, WorkspaceID: "ws", Role: storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_EVENT,
		Content: "a check ran and produced no verdict", Reference: "qualityRules/r460",
		IdempotencyKey: "health:NEVER_JUDGED:460:2026-11-26",
	})
	require.NoError(t, err)

	outcome, err := NewEngine(stores).Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.False(t, outcome.Blocked, "a health event must not park the session")
	require.Contains(t, engineNoteContent(stores.messages), "deterministic health review")
	require.Equal(t, int64(1), outcome.ProcessedSeq)
}

// A case is the agent's queue, so the wake tells it what is queued and the session wakes
// when the case is due instead of sleeping until the idle cadence. Without both halves, a
// case opened by the runner would wait a day for a wake that never mentioned it.
func TestWakeRendersOpenCasesAndWakesForThem(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	dueAt := time.Now().UTC().Add(5 * time.Minute)
	stores.openCases = []*store.QualityAgentCaseMessage{{
		ResourceID:   "c1",
		FailureClass: "CONFIG_VALUE_INVALID",
		State:        store.QualityAgentCaseStateDiagnosed,
		Attempts:     1,
		MaxAttempts:  2,
		Summary:      "the target database refused a bound value",
		NextActionAt: ptrTime(dueAt),
	}}

	session := testSession()
	session.AgentID = 1
	outcome, err := NewEngine(stores).Wake(context.Background(), session, Options{})
	require.NoError(t, err)

	var wake string
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER &&
			message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE {
			wake = message.Content
			break
		}
	}
	require.Contains(t, wake, "Open work items")
	require.Contains(t, wake, "CONFIG_VALUE_INVALID")
	require.Contains(t, wake, "DIAGNOSED")
	require.Contains(t, wake, "the target database refused a bound value")

	require.NotNil(t, outcome.NextWakeAt)
	require.WithinDuration(t, dueAt, *outcome.NextWakeAt, time.Minute)
}

// The wake states the authority the target runs under, in the level the cascade resolved.
// The sentence is the prompt's view of the same table the verbs enforce; a model that reads
// it should not have to discover the boundary by being refused.
func TestWakeStatesTheParticipationBoundary(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		level store.QualityAgentParticipation
		want  string
	}{
		{store.QualityAgentParticipationObserve, "OBSERVE"},
		{store.QualityAgentParticipationRepair, "REPAIR"},
		{store.QualityAgentParticipationTune, "TUNE"},
	} {
		stores := newFakeStore()
		stores.participation = &store.QualityAgentParticipationLevels{Agent: test.level}
		session := testSession()
		session.AgentID = 1
		_, err := NewEngine(stores).Wake(context.Background(), session, Options{})
		require.NoError(t, err)

		var wake string
		for _, message := range stores.messages {
			if message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE {
				wake = message.Content
				break
			}
		}
		require.Contains(t, wake, "Participation for this target: "+test.want)
	}
}

// The work list is bounded: a target may hold a hundred broken checks, and the prompt must
// not grow with them.
func TestOpenCaseBlockIsBounded(t *testing.T) {
	t.Parallel()

	cases := make([]*store.QualityAgentCaseMessage, 0, maxWakeCases+2)
	for i := 0; i < maxWakeCases+2; i++ {
		cases = append(cases, &store.QualityAgentCaseMessage{
			ResourceID:   fmt.Sprintf("c%d", i),
			FailureClass: "NEVER_JUDGED",
			State:        store.QualityAgentCaseStateOpen,
			Summary:      "a check ran without concluding",
		})
	}
	block := openCaseBlock(cases)
	require.Equal(t, maxWakeCases, strings.Count(block, "qualityAgentCases/"))
	require.Empty(t, openCaseBlock(nil))
}

// A case whose class describes the target is a fact the server settles, so the wake must not offer
// it as work: an empty table once reached a person as one work item per check because the wake
// rendered it and escalation was the only verb left.
func TestOpenCaseBlockSkipsFactsNotWork(t *testing.T) {
	t.Parallel()

	block := openCaseBlock([]*store.QualityAgentCaseMessage{
		{
			ResourceID:   "fact",
			FailureClass: string(dataquality.ClassNoVerdictEmpty),
			State:        store.QualityAgentCaseStateDiagnosed,
			Summary:      "the target holds no rows",
		},
		{
			ResourceID:   "real",
			FailureClass: string(dataquality.ClassConfigUnsupported),
			State:        store.QualityAgentCaseStateDiagnosed,
			Summary:      "the check asks for something the target cannot do",
		},
	})
	require.NotContains(t, block, "qualityAgentCases/fact")
	require.Contains(t, block, "qualityAgentCases/real")
}

// A crash between the assistant message and its tool result is repaired before the next
// model request, so the stored transcript stays legal.
func TestWakeRepairsADanglingToolCall(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	engine := NewEngine(stores)
	_, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	dangling, err := stores.AppendQualityAgentTranscriptMessage(context.Background(), &store.QualityAgentTranscriptMessage{
		SessionID: 1, WorkspaceID: "ws", Role: storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Content:   "calling a tool",
		ToolCalls: &storepb.QualityToolCallList{ToolCalls: []*storepb.QualityToolCall{{Id: "call_crash", Name: "get_target_summary"}}},
	})
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT, dangling.Role)

	_, err = engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	found := false
	for _, message := range stores.messages {
		if message.ToolCallID == "call_crash" {
			found = true
			require.Contains(t, message.Content, "restarted")
			require.Equal(t, "interrupted", message.Error)
		}
	}
	require.True(t, found, "the dangling call got a synthetic result")
}

// A model wake records what it sent: an engine estimate before the first call, then
// the provider's prompt count after the call. The sample carries the capacities it was
// measured against, so the session detail can render used/window without resolving the
// model again.
func TestModelWakeRecordsTheContextItSent(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{{content: "done"}}), resolveToModel, nil)
	_, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(stores.contextUsage), 2)

	estimate := stores.contextUsage[0]
	require.True(t, estimate.GetEstimated())
	require.Positive(t, estimate.GetUsedTokens())
	require.Equal(t, int32(llm.DefaultContextWindow), estimate.GetContextWindow())
	require.Positive(t, estimate.GetCompactionTriggerTokens())
	require.Equal(t, "test-model", estimate.GetModel())
	require.Equal(t, int32(1), estimate.GetWake())
	require.Equal(t, int32(0), estimate.GetTurn())
	require.NotNil(t, estimate.GetMeasuredAt())

	provider := stores.contextUsage[len(stores.contextUsage)-1]
	require.False(t, provider.GetEstimated())
	require.Equal(t, int32(100), provider.GetUsedTokens(), "the provider's prompt count wins over the estimate")
	require.Equal(t, int32(1), provider.GetTurn())
}

// A provider that reports no usage still leaves a usable sample: the pre-call estimate
// stays the last measurement instead of the meter going blank.
func TestModelWakeKeepsTheEstimateWithoutProviderUsage(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	chat := func(_ context.Context, _ agent.Config) <-chan agent.Event {
		events := make(chan agent.Event, 4)
		go func() {
			defer close(events)
			events <- agent.Event{Type: agent.EventTurnStart, Turn: 1}
			assistant := agent.Message{Role: "assistant", Content: "done"}
			events <- agent.Event{Type: agent.EventAssistant, Assistant: &assistant, Turn: 1}
			events <- agent.Event{Type: agent.EventEnd, Turn: 1}
		}()
		return events
	}
	engine := NewModelEngine(stores, chat, resolveToModel, nil)
	_, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.Len(t, stores.contextUsage, 1)
	require.True(t, stores.contextUsage[0].GetEstimated())
	require.Positive(t, stores.contextUsage[0].GetUsedTokens())
}

// A turn can report usage and then fail without writing an assistant row. The
// workspace token ledger must still see what that failed call spent.
func TestModelWakeRecordsUsageFromAFailedTurn(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	chat := func(_ context.Context, _ agent.Config) <-chan agent.Event {
		events := make(chan agent.Event, 4)
		go func() {
			defer close(events)
			events <- agent.Event{Type: agent.EventTurnStart, Turn: 1}
			events <- agent.Event{Type: agent.EventUsage, Turn: 1, Usage: &llm.Usage{PromptTokens: 60, CompletionTokens: 10, TotalTokens: 70}}
			events <- agent.Event{Type: agent.EventError, Error: errors.New("the provider dropped the stream")}
		}()
		return events
	}
	engine := NewModelEngine(stores, chat, resolveToModel, nil)
	outcome, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.True(t, outcome.Failed)
	var total int64
	for _, message := range stores.messages {
		total += int64(message.Tokens)
	}
	require.Equal(t, int64(70), total, "the failed turn's reported usage is still recorded")
}

// The deterministic survey never builds a model input, so it must not overwrite the
// last model sample with an empty or fabricated one.
func TestDeterministicWakeLeavesTheContextSampleAlone(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	_, err := NewEngine(stores).Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.Empty(t, stores.contextUsage)
}

// Distinct asset facts can be recorded in one session; an identical statement is
// deduplicated against the confirmed fact already stored for the target.
func TestRecordAssetFactKeepsDistinctFacts(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	turns := []scriptedTurn{
		{content: "first", toolCalls: []llm.ToolCall{toolCall("call_1", "record_asset_fact", `{"statement":"the table has 12 rows"}`)}},
		{content: "second", toolCalls: []llm.ToolCall{toolCall("call_2", "record_asset_fact", `{"statement":"the owner column is nullable"}`)}},
		{content: "third", toolCalls: []llm.ToolCall{toolCall("call_3", "record_asset_fact", `{"statement":"the table has 12 rows"}`)}},
		{content: "done"},
	}
	engine := NewModelEngine(stores, scriptedChat(turns), resolveToModel, nil)
	_, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.Len(t, stores.memoryInputs, 2, "an identical statement is not recorded twice")
	statements := []string{stores.memoryInputs[0].Statement, stores.memoryInputs[1].Statement}
	require.ElementsMatch(t, []string{"the table has 12 rows", "the owner column is nullable"}, statements)
	require.NotNil(t, stores.memoryInputs[0].Evidence)
	require.Equal(t, "MODEL", stores.memoryInputs[0].Evidence.GetEvidence()[0].GetKind())
}

// A provider context-overflow rejection forces a compaction and retries the wake once
// inside the same wake, instead of parking the session for a retry cycle. The retried
// estimate reflects the compacted conversation, so the session rail does not stay
// critical until the next wake.
func TestWakeCompactsAndRetriesAfterAContextOverflow(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	session := testSession()
	for index := 0; index < 12; index++ {
		_, err := stores.AppendQualityAgentTranscriptMessage(context.Background(), &store.QualityAgentTranscriptMessage{
			SessionID: 1, WorkspaceID: "ws",
			Role:    storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
			Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE,
			Content: strings.Repeat("earlier conversation. ", 200),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	chat := func(_ context.Context, _ agent.Config) <-chan agent.Event {
		calls++
		events := make(chan agent.Event, 8)
		go func() {
			defer close(events)
			switch calls {
			case 1:
				events <- agent.Event{Type: agent.EventError,
					Error: &llm.ResponseError{Code: llm.FailureContextOverflow}}
			case 2:
				events <- agent.Event{Type: agent.EventAssistant,
					Assistant: &agent.Message{Role: "assistant", Content: "## Next Step\n- (none)"}}
				events <- agent.Event{Type: agent.EventEnd}
			default:
				events <- agent.Event{Type: agent.EventTurnStart, Turn: 1}
				events <- agent.Event{Type: agent.EventAssistant,
					Assistant: &agent.Message{Role: "assistant", Content: "recovered"}}
				events <- agent.Event{Type: agent.EventEnd}
			}
		}()
		return events
	}
	engine := NewModelEngine(stores, chat, resolveToModel, nil)
	outcome, err := engine.Wake(context.Background(), session, Options{CompactionTriggerTokens: 1_000_000})
	require.NoError(t, err)
	require.False(t, outcome.Blocked)
	require.Contains(t, outcome.Summary, "wake finished")
	require.NotEmpty(t, session.Summary, "the overflow forced a compaction")
	require.Equal(t, 3, calls, "overflow -> summary -> retried wake")
	found := false
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT && message.Content == "recovered" {
			found = true
		}
	}
	require.True(t, found)
	// The provider reported no usage on the retry, so the compressed estimate must be the
	// last sample: leaving the pre-compaction one would keep the session rail critical.
	require.Len(t, stores.contextUsage, 2, "one estimate before each model call")
	require.True(t, stores.contextUsage[0].GetEstimated())
	require.True(t, stores.contextUsage[1].GetEstimated())
	require.Less(t, stores.contextUsage[1].GetUsedTokens(), stores.contextUsage[0].GetUsedTokens(),
		"the retried estimate reflects the compacted conversation")
}

// A wake whose oversized request has nothing worth summarizing fails once, with an
// explanation, instead of spending another call that resends the same conversation and
// reports the same error.
func TestWakeSkipsTheRetryWhenNothingCanBeCompacted(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	calls := 0
	chat := func(_ context.Context, _ agent.Config) <-chan agent.Event {
		calls++
		events := make(chan agent.Event, 1)
		defer close(events)
		events <- agent.Event{Type: agent.EventError, Error: agent.ErrConversationTooLarge}
		return events
	}
	engine := NewModelEngine(stores, chat, resolveToModel, nil)
	outcome, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.Contains(t, outcome.Summary, "the model call failed")
	require.True(t, outcome.Failed)
	require.Equal(t, testSession().ProcessedSeq, outcome.ProcessedSeq,
		"a failed model call must not consume the pending input")
	require.NotNil(t, outcome.NextWakeAt)
	require.WithinDuration(t, time.Now().Add(retryWake), *outcome.NextWakeAt, time.Minute,
		"a transient failure waits out the retry cadence")
	require.Equal(t, 1, calls, "a retry with nothing compacted would resend the same request")
	require.Contains(t, engineContents(stores), "retry skipped")
}

// A wake cut off by its model-turn budget is a continuation, not a transient failure: it
// leaves the pending input unconsumed so the retry still reads the request, and it comes
// back promptly instead of waiting out the transient retry cadence.
func TestWakeContinuesPromptlyWhenTheModelRunsOutOfTurns(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	now := time.Unix(10_000, 0).UTC()
	chat := func(_ context.Context, _ agent.Config) <-chan agent.Event {
		events := make(chan agent.Event, 1)
		defer close(events)
		events <- agent.Event{Type: agent.EventError,
			Error: fmt.Errorf("LLM agent reached the maximum of 24 turns without producing a final answer: %w", agent.ErrMaxTurns)}
		return events
	}
	engine := NewModelEngine(stores, chat, resolveToModel, nil)
	engine.now = func() time.Time { return now }

	outcome, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.True(t, outcome.Failed)
	require.Equal(t, testSession().ProcessedSeq, outcome.ProcessedSeq,
		"a cut-off wake must not consume the input it did not answer")
	require.NotNil(t, outcome.NextWakeAt)
	require.WithinDuration(t, now.Add(turnLimitContinuation), *outcome.NextWakeAt, time.Second)
	require.Greater(t, outcome.WakeSeq, int64(0),
		"the wake instruction's seq is what tells the runner which input arrived later")
}

// A model stream can close without a terminal event when the wake's context ends: the
// loop's cancellation event is dropped with the request. That is not a finished wake —
// reporting success would consume the input the model never answered.
func TestWakeTreatsACancelledStreamAsFailed(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	chat := func(context.Context, agent.Config) <-chan agent.Event {
		events := make(chan agent.Event)
		close(events)
		return events
	}
	engine := NewModelEngine(stores, chat, resolveToModel, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	outcome, err := engine.Wake(ctx, testSession(), Options{})
	require.NoError(t, err)
	require.True(t, outcome.Failed)
	require.Equal(t, testSession().ProcessedSeq, outcome.ProcessedSeq,
		"a cancelled wake must not consume the input")
	require.NotNil(t, outcome.NextWakeAt)
	require.WithinDuration(t, time.Now().Add(retryWake), *outcome.NextWakeAt, time.Minute,
		"a cancellation is a transient failure")
}

// A wake cut by its own deadline is the same situation as a turn-limit cut: it is a
// continuation, not a provider failure, so it resumes promptly with the work preserved.
func TestWakeContinuesAfterItsDeadlineCutsTheStream(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	chat := func(context.Context, agent.Config) <-chan agent.Event {
		events := make(chan agent.Event)
		close(events)
		return events
	}
	engine := NewModelEngine(stores, chat, resolveToModel, nil)
	deadline := time.Now().Add(-time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	outcome, err := engine.Wake(ctx, testSession(), Options{})
	require.NoError(t, err)
	require.True(t, outcome.Failed)
	require.Equal(t, testSession().ProcessedSeq, outcome.ProcessedSeq)
	require.NotNil(t, outcome.NextWakeAt)
	require.WithinDuration(t, time.Now().Add(turnLimitContinuation), *outcome.NextWakeAt, time.Minute)
}

// A turn stopped by the loop's own byte cap is the same condition as a provider
// overflow — measured in memory instead of tokens — so the wake compacts and retries
// instead of failing on a conversation it can never shrink. Everything else is a
// failure a smaller context would not fix.
func TestCompactableCoversTheByteCapAndTheProviderOverflow(t *testing.T) {
	t.Parallel()

	require.True(t, compactable(&llm.ResponseError{Code: llm.FailureContextOverflow}))
	require.True(t, compactable(agent.ErrConversationTooLarge))
	require.True(t, compactable(fmt.Errorf("wrapped: %w", agent.ErrConversationTooLarge)),
		"a wrapped cause must still classify")
	require.False(t, compactable(errors.New("the provider is unreachable")))
	require.False(t, compactable(nil))
}

// denyingChecker refuses every permission and records which half of the scoped
// checker the engine asked.
type denyingChecker struct {
	asked           []permission.Permission
	capabilityCalls int
	resourceCalls   int
	ref             resource.Ref
}

func (c *denyingChecker) CheckPermission(_ context.Context, perm permission.Permission, _ *store.UserMessage) (bool, error) {
	c.capabilityCalls++
	c.asked = append(c.asked, perm)
	return false, nil
}

// CheckResource makes the fake a target-aware checker: a target session asks the
// resource-scoped half, which the engine requires.
func (c *denyingChecker) CheckResource(_ context.Context, perm permission.Permission, _ *store.UserMessage, ref resource.Ref) (bool, error) {
	c.resourceCalls++
	c.ref = ref
	c.asked = append(c.asked, perm)
	return false, nil
}

// A tool call runs under the session's agent principal, and its declared IAM
// permission is checked before the body runs. A target session checks the permission
// on the session target, so the agent's derived database scope cannot be used to reach
// a sibling target; a conversation session has no target and keeps the capability
// check. A refusal is a tool error the wake survives, not a wake failure.
func TestWakeChecksEachToolAgainstTheAgentPrincipal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		tool              string
		conversation      bool
		wantPermission    permission.Permission
		wantResourceCheck bool
	}{
		// The evidence tool declares rules.evidence: a baseline permission such as
		// rules.list is granted to every principal on every target, so it could not
		// scope the read to the agent's databases.
		{name: "target session checks the session target", tool: "list_recent_executions", wantPermission: permission.DataQualityRulesEvidence, wantResourceCheck: true},
		{name: "conversation session keeps the capability check", tool: "get_scope_summary", wantPermission: permission.DataQualityRulesList, conversation: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			session := testSession()
			if test.conversation {
				session.Kind = 2
				session.TargetGUID = ""
			}
			stores := newFakeStore()
			checker := &denyingChecker{}
			engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
				{content: "checking", toolCalls: []llm.ToolCall{toolCall("call_1", test.tool, "{}")}},
				{content: "done"},
			}), resolveToModel, nil, WithPermissionChecker(checker))

			outcome, err := engine.Wake(context.Background(), session, Options{})
			require.NoError(t, err)
			require.False(t, outcome.Blocked)
			require.Equal(t, []permission.Permission{test.wantPermission}, checker.asked)
			if test.wantResourceCheck {
				require.Equal(t, 1, checker.resourceCalls)
				require.Zero(t, checker.capabilityCalls)
				require.Equal(t, resource.NewRef(resource.TypeTable, "target-1"), checker.ref)
			} else {
				require.Equal(t, 1, checker.capabilityCalls)
				require.Zero(t, checker.resourceCalls)
			}

			var toolRow *store.QualityAgentTranscriptMessage
			for _, message := range stores.messages {
				if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL {
					toolRow = message
				}
			}
			require.NotNil(t, toolRow)
			require.Contains(t, toolRow.Content, "does not hold "+string(test.wantPermission))
			require.NotEmpty(t, toolRow.Error)
		})
	}
}

// Every wake records one agent tool metric per executed tool, labelled with the
// product spec and the tool name.
func TestWakeRecordsToolMetrics(t *testing.T) {
	t.Parallel()

	registry := prometheus.NewRegistry()
	m := metrics.New()
	require.NoError(t, m.Register(registry))

	stores := newFakeStore()
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{content: "looking", toolCalls: []llm.ToolCall{toolCall("call_1", "get_target_summary", "{}")}},
		{content: "done"},
	}), resolveToModel, m)

	_, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)

	families, err := registry.Gather()
	require.NoError(t, err)
	found := false
	for _, family := range families {
		if family.GetName() != "metaxisdata_agent_tool_calls_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := map[string]string{}
			for _, label := range metric.GetLabel() {
				labels[label.GetName()] = label.GetValue()
			}
			require.Equal(t, "quality-monitor", labels["product"])
			require.Equal(t, "get_target_summary", labels["tool"])
			require.Equal(t, "success", labels["outcome"])
			require.Equal(t, float64(1), metric.GetCounter().GetValue())
			found = true
		}
	}
	require.True(t, found, "the tool call metric was not recorded")
}

// fakeToolAudit collects the tool audit entries a wake reports.
// A lead without a model still routes the owner's answer to the requests behind the
// ask; otherwise a configured-out model turns every owner decision into a dead end.
func TestConversationWakeAnswersTheAskWithoutAModel(t *testing.T) {
	t.Parallel()

	stores, engine, _ := newOrchestrationHarness(t)
	lead := stores.lead
	subagent := stores.sessionsByID[3]
	ask := &store.QualityAgentAskMessage{
		ID: 4, ResourceID: "a1", AgentID: lead.AgentID,
		Kind: store.QualityAgentAskKindQuestion, Status: store.QualityAgentAskStatusAnswered,
		AnswerMessageSeq: 10,
	}
	stores.asks = []*store.QualityAgentAskMessage{ask}
	stores.requestsByAsk = map[int64][]*store.QualityAgentRequestMessage{
		ask.ID: {{
			ResourceID: "r1", AgentID: lead.AgentID,
			Status: store.QualityAgentRequestStatusForwarded, OriginSessionID: &subagent.ID,
		}},
	}
	pending := []*store.QualityAgentTranscriptMessage{{
		SessionID: lead.ID, Seq: 10,
		Role:    storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:  storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content: "keep it covered",
	}}

	outcome, err := engine.conversationWake(context.Background(), lead, 1, pending)
	require.NoError(t, err)
	require.Contains(t, outcome.Summary, "answered 1 ask")
	require.Equal(t, store.QualityAgentRequestStatusForwarded, stores.answerFrom)
}

// A request the lead already forwarded to the owner is answered by the owner's reply;
// the lead's answer_request must accept FORWARDED, not only OPEN, or the closed loop
// stops before the subagent ever hears the answer.
func TestAnswerRequestAcceptsAForwardedRequest(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status store.QualityAgentRequestStatus
	}{
		{name: "open", status: store.QualityAgentRequestStatusOpen},
		{name: "forwarded", status: store.QualityAgentRequestStatusForwarded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stores, engine, _ := newOrchestrationHarness(t)
			lead := stores.lead
			subagent := stores.sessionsByID[3]
			request := &store.QualityAgentRequestMessage{
				ResourceID:      "r1",
				AgentID:         lead.AgentID,
				Status:          tc.status,
				OriginSessionID: &subagent.ID,
			}
			stores.requestByID = map[string]*store.QualityAgentRequestMessage{"r1": request}

			output, err := engine.answerRequest(context.Background(), lead,
				`{"request":"qualityAgentRequests/r1","answer":"keep it covered"}`)
			require.NoError(t, err)
			require.Contains(t, output, `"answered":true`)
			require.Equal(t, tc.status, stores.answerFrom)
		})
	}
}

// The roster filters and pages in SQL: the engine must hand the store the search, state
// and offset instead of filtering one unfiltered page in Go.
func TestListSubagentsFiltersAndPagesInTheStore(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	lead := &store.QualityAgentSessionMessage{
		ID: 2, ResourceID: "lead", WorkspaceID: "ws", AgentID: 1,
		Role: storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD,
	}
	stores.sessions = []*store.QualityAgentSessionMessage{{
		ID: 3, ResourceID: "sub-3", WorkspaceID: "ws", AgentID: 1,
		Role:         storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT,
		SubagentName: "orders", TargetGUID: "t", BlockedCode: "needs-human",
		State: storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED,
	}}
	engine := &Engine{store: stores, now: func() time.Time { return time.Unix(10_000, 0).UTC() }}

	output, err := engine.listSubagents(context.Background(), lead,
		`{"query":"ord","state":"BLOCKED","mode":"MONITOR","limit":10,"offset":20}`)
	require.NoError(t, err)
	require.Equal(t, "ord", stores.lastSessionFind.Search)
	require.Equal(t, []storepb.QualityAgentSessionState{storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED},
		stores.lastSessionFind.States)
	require.Equal(t, storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_MONITOR, stores.lastSessionFind.Mode)
	require.Equal(t, 20, *stores.lastSessionFind.Offset)
	require.Equal(t, 10, *stores.lastSessionFind.Limit)
	require.Contains(t, output, `"next_offset":21`)
	require.Contains(t, output, `"has_more":false`)
}

// A message to a needs-human subagent is queued but reported as not wakeable, so the
// lead knows to involve the owner instead of waiting for a report.
func TestSendSubagentMessageReportsWhetherTheTargetIsWakeable(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	lead := &store.QualityAgentSessionMessage{
		ID: 2, ResourceID: "lead", WorkspaceID: "ws", AgentID: 1,
		Role: storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD,
	}
	subagent := &store.QualityAgentSessionMessage{
		ID: 3, ResourceID: "sub", WorkspaceID: "ws", AgentID: 1,
		Role:            storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT,
		ParentSessionID: &lead.ID, SubagentName: "orders", TargetGUID: "t",
		State:       storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED,
		BlockedCode: "needs-human",
	}
	stores.subagents = map[string]*store.QualityAgentSessionMessage{"orders": subagent}
	engine := &Engine{store: stores, now: func() time.Time { return time.Unix(10_000, 0).UTC() }}

	output, err := engine.sendSubagentMessage(context.Background(), lead, `{"agent":"orders","message":"check the batch"}`)
	require.NoError(t, err)
	require.Contains(t, output, `"wakeable":false`)
	require.Contains(t, output, `"blocked":"needs-human"`)
}

// A question key is the stable identity of one question; two different decisions on the
// same target must produce two requests, while a case-scoped question derives its key
// from the case before any explicit suffix is needed.
func TestSendLeadMessageDerivesQuestionDedupeKeys(t *testing.T) {
	t.Parallel()

	stores, engine, session := newOrchestrationHarness(t)
	stores.openCases = []*store.QualityAgentCaseMessage{{ResourceID: "c1", AgentID: 1, TargetGUID: "t"}}
	_, err := engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"Raise the timeout?","question_key":"timeout"}`)
	require.NoError(t, err)
	_, err = engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"Pause the check?","question_key":"pause-check"}`)
	require.NoError(t, err)
	require.Len(t, stores.requests, 2)
	require.Equal(t, "target:t:question:timeout", stores.requests[0].DedupeKey)
	require.Equal(t, "timeout", stores.requests[0].QuestionKey)
	require.Equal(t, "target:t:question:pause-check", stores.requests[1].DedupeKey)
	require.Equal(t, "pause-check", stores.requests[1].QuestionKey)

	_, err = engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"Is this case settled?","case":"qualityAgentCases/c1"}`)
	require.NoError(t, err)
	require.Equal(t, "target:t:case:c1:question", stores.requests[2].DedupeKey)
	require.Equal(t, "c1", stores.requests[2].CaseResourceID)

	_, err = engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"Should the timeout change?","case":"c1","question_key":"timeout"}`)
	require.NoError(t, err)
	require.Equal(t, "target:t:case:c1:question:timeout", stores.requests[3].DedupeKey)
}

// A retry with the same question and key reports the existing request instead of
// appending a second question or a second notice.
func TestSendLeadMessageReportsADuplicateQuestion(t *testing.T) {
	t.Parallel()

	stores, engine, session := newOrchestrationHarness(t)
	stores.activeRequests = map[string]*store.QualityAgentRequestMessage{
		"target:t:question:timeout": {ResourceID: "r1", Question: "Raise the timeout?", QuestionKey: "timeout"},
	}

	output, err := engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"Raise the timeout?","question_key":"timeout"}`)
	require.NoError(t, err)
	require.Contains(t, output, `"duplicate":true`)
	require.Contains(t, output, "qualityAgentRequests/r1")
	require.Contains(t, output, `"question_key":"timeout"`)
	require.Empty(t, stores.requests)
}

func TestSendLeadMessageRejectsAnInvalidQuestionKey(t *testing.T) {
	t.Parallel()

	_, engine, session := newOrchestrationHarness(t)
	for _, key := range []string{"Timeout", "has space", "q_123", "-leading"} {
		_, err := engine.sendLeadMessage(context.Background(), session,
			`{"intent":"QUESTION","message":"A question?","question_key":"`+key+`"}`)
		require.Error(t, err)
	}
}

func TestSendLeadMessageRejectsACaseFromAnotherTarget(t *testing.T) {
	t.Parallel()

	stores, engine, session := newOrchestrationHarness(t)
	stores.openCases = []*store.QualityAgentCaseMessage{{ResourceID: "c9", AgentID: 1, TargetGUID: "other"}}

	_, err := engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"Is this case settled?","case":"c9"}`)
	require.Error(t, err)
	require.Empty(t, stores.requests)
}

func TestSendLeadMessageRejectsAnUnknownCase(t *testing.T) {
	t.Parallel()

	_, engine, session := newOrchestrationHarness(t)
	_, err := engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"Is this case settled?","case":"missing"}`)
	require.Error(t, err)
}

func TestSendLeadMessageRejectsAColonInACaseID(t *testing.T) {
	t.Parallel()

	_, engine, session := newOrchestrationHarness(t)
	_, err := engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"Is this case settled?","case":"c1:timeout"}`)
	require.Error(t, err)
}

func TestSendLeadMessageRejectsAnEmptyQuestion(t *testing.T) {
	t.Parallel()

	_, engine, session := newOrchestrationHarness(t)
	_, err := engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"  ","question_key":"timeout"}`)
	require.Error(t, err)
}

// A retry that regenerates the same question with different whitespace is the same
// question, not a key conflict.
func TestSendLeadMessageTreatsAWhitespaceRetryAsTheSameQuestion(t *testing.T) {
	t.Parallel()

	stores, engine, session := newOrchestrationHarness(t)
	_, err := engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"Raise the timeout?","question_key":"timeout"}`)
	require.NoError(t, err)

	output, err := engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":" Raise\nthe timeout? ","question_key":"timeout"}`)
	require.NoError(t, err)
	require.Contains(t, output, `"duplicate":true`)
	require.Len(t, stores.requests, 1)
}

// Reusing a key for a different decision is a conflict, not an overwrite.
func TestSendLeadMessageRejectsReusingAKeyForAnotherQuestion(t *testing.T) {
	t.Parallel()

	stores, engine, session := newOrchestrationHarness(t)
	_, err := engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"Raise the timeout?","question_key":"timeout"}`)
	require.NoError(t, err)

	_, err = engine.sendLeadMessage(context.Background(), session,
		`{"intent":"QUESTION","message":"Pause the check?","question_key":"timeout"}`)
	require.Error(t, err)
	require.Len(t, stores.requests, 1)
}

// The prompt only needs the target's active questions; non-question requests must not
// crowd them out of the bounded read.
func TestOpenRequestsListsOnlyTheTargetOpenQuestions(t *testing.T) {
	t.Parallel()

	stores, engine, session := newOrchestrationHarness(t)
	stores.requests = []*store.QualityAgentRequestMessage{
		{ResourceID: "q1", AgentID: session.AgentID, TargetGUID: session.TargetGUID, Kind: store.QualityAgentRequestKindQuestion, Status: store.QualityAgentRequestStatusOpen},
		{ResourceID: "d1", AgentID: session.AgentID, TargetGUID: session.TargetGUID, Kind: store.QualityAgentRequestKindDecision, Status: store.QualityAgentRequestStatusOpen},
		{ResourceID: "q2", AgentID: session.AgentID, TargetGUID: "other", Kind: store.QualityAgentRequestKindQuestion, Status: store.QualityAgentRequestStatusOpen},
	}

	requests := engine.openRequests(context.Background(), session)
	require.Len(t, requests, 1)
	require.Equal(t, "q1", requests[0].ResourceID)
}

// A case verb raises its request before the write so a refused write can never leave
// an escalated case the lead cannot see; the request it created is then dismissed.
func TestEscalateCaseDismissesTheRequestWhenTheCaseRefuses(t *testing.T) {
	t.Parallel()

	stores, engine, session := newOrchestrationHarness(t)
	stores.openCases = []*store.QualityAgentCaseMessage{{ResourceID: "case-1", AgentID: 1, TargetGUID: "t"}}
	engine.SetEscalate(func(context.Context, int32, string, string) (quality.EscalationOutcome, error) {
		return quality.EscalationOutcome{}, errors.New("the case moved on")
	})

	_, err := engine.executeTool(context.Background(), session, stores.agent, "escalate_case",
		`{"case":"case-1","reason":"a person must decide"}`, &wakeControl{}, "")
	require.Error(t, err)
	require.Len(t, stores.requests, 1, "the request is raised before the refused case write")
	require.Equal(t, []store.QualityAgentRequestStatus{store.QualityAgentRequestStatusDismissed},
		stores.requestStatusUpdates)
}

// The model reads case names from the prompt and may pass the relative or full
// resource name. The request stores the bare id so the case's terminal transition can
// find and close it.
func TestEscalateCaseStoresTheBareCaseID(t *testing.T) {
	t.Parallel()

	for _, name := range []string{
		"qualityAgentCases/case-1",
		"workspaces/ws/qualityAgentCases/case-1",
		"case-1",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stores, engine, session := newOrchestrationHarness(t)
			stores.openCases = []*store.QualityAgentCaseMessage{{ResourceID: "case-1", AgentID: 1, TargetGUID: "t"}}
			engine.SetEscalate(func(context.Context, int32, string, string) (quality.EscalationOutcome, error) {
				return quality.EscalationOutcome{State: "ESCALATED"}, nil
			})
			_, err := engine.executeTool(context.Background(), session, stores.agent, "escalate_case",
				`{"case":"`+name+`","reason":"a person must decide"}`, &wakeControl{}, "")
			require.NoError(t, err)
			require.Len(t, stores.requests, 1)
			require.Equal(t, "case-1", stores.requests[0].CaseResourceID)
		})
	}
}

// A successful escalation keeps the request it raised for the lead.
func TestEscalateCaseKeepsTheRequestItRaised(t *testing.T) {
	t.Parallel()

	stores, engine, session := newOrchestrationHarness(t)
	stores.openCases = []*store.QualityAgentCaseMessage{{ResourceID: "case-1", AgentID: 1, TargetGUID: "t"}}
	engine.SetEscalate(func(context.Context, int32, string, string) (quality.EscalationOutcome, error) {
		return quality.EscalationOutcome{State: "ESCALATED", Reason: "a person must decide"}, nil
	})

	_, err := engine.executeTool(context.Background(), session, stores.agent, "escalate_case",
		`{"case":"case-1","reason":"a person must decide"}`, &wakeControl{}, "")
	require.NoError(t, err)
	require.Len(t, stores.requests, 1)
	require.Empty(t, stores.requestStatusUpdates)
}

// newOrchestrationHarness builds a subagent with a live lead and one engine over the
// fake store, which is all the coordination verbs read.
func newOrchestrationHarness(t *testing.T) (*fakeStore, *Engine, *store.QualityAgentSessionMessage) {
	t.Helper()
	agent := &store.QualityAgentMessage{ID: 1, State: store.QualityAgentStateActive}
	lead := &store.QualityAgentSessionMessage{
		ID: 2, ResourceID: "lead", WorkspaceID: "ws", AgentID: 1,
		Role: storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD,
	}
	session := &store.QualityAgentSessionMessage{
		ID: 3, ResourceID: "sub", WorkspaceID: "ws", AgentID: 1,
		Role:            storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT,
		ParentSessionID: &lead.ID, SubagentName: "orders", TargetGUID: "t",
	}
	stores := newFakeStore()
	stores.agent = agent
	stores.lead = lead
	stores.sessionsByID = map[int64]*store.QualityAgentSessionMessage{lead.ID: lead, session.ID: session}
	engine := &Engine{store: stores, now: func() time.Time { return time.Unix(10_000, 0).UTC() }}
	return stores, engine, session
}

type fakeToolAudit struct {
	entries []tool.AuditEntry
}

func (s *fakeToolAudit) RecordToolCall(_ context.Context, entry tool.AuditEntry) {
	s.entries = append(s.entries, entry)
}

// Side-effecting tool calls run under the agent principal and are reported to the
// ledger; reads are not audited.
func TestWakeAuditsProposeTools(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	sink := &fakeToolAudit{}
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{content: "checking", toolCalls: []llm.ToolCall{
			toolCall("call_1", "get_target_summary", "{}"),
			toolCall("call_2", "record_asset_fact", `{"statement":"the table has 12 rows"}`),
		}},
		{content: "done"},
	}), resolveToModel, nil, WithToolAudit(sink))

	_, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.Len(t, sink.entries, 1)
	require.Equal(t, "record_asset_fact", sink.entries[0].Tool)
	require.Equal(t, 7, sink.entries[0].Principal.ID)
	require.Nil(t, sink.entries[0].Failure)
}

// A language change rewrites the existing system row instead of appending a
// second system prompt, and the wake carries a short reminder for models that
// mirror long English instructions.
func TestWakeUpdatesTheSystemPromptLanguage(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.agent.Language = "zh-CN"
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{{content: "no work"}}), resolveToModel, nil)
	session := testSession()

	_, err := engine.Wake(context.Background(), session, Options{})
	require.NoError(t, err)
	system := stores.messages[0]
	require.Contains(t, system.Content, "Simplified Chinese (zh-CN)")
	require.Contains(t, stores.messages[1].Content, "Owner-facing language: Simplified Chinese (zh-CN)")

	stores.agent.Language = "en-US"
	_, err = engine.Wake(context.Background(), session, Options{})
	require.NoError(t, err)
	systemCount := 0
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_SYSTEM {
			systemCount++
			require.Contains(t, message.Content, "English (en-US)")
			require.NotContains(t, message.Content, "Simplified Chinese (zh-CN)")
		}
	}
	require.Equal(t, 1, systemCount, "the system prompt is updated in place")
	require.Equal(t, 1, stores.systemUpdates, "the stored system row is rewritten")
}

// The adoption hook must receive the wake's start, not the moment the model loop
// ended: eligibility is computed against it, and a draft from an earlier wake must
// not slip in because the pass ran late.
func TestWakePassesTheWakeStartToAdoption(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{{content: "done"}}), resolveToModel, nil)
	fixed := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	engine.now = func() time.Time { return fixed }
	var got time.Time
	engine.SetAdoption(func(_ context.Context, _ *store.QualityAgentSessionMessage, since time.Time) {
		got = since
	})
	for _, mode := range []storepb.QualityAgentSessionMode{
		storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_TRIAGE,
		storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_MONITOR,
	} {
		// A monitoring wake drafts only when its check cannot express the intent, and the same
		// guardrails decide whether the replacement is created; withholding the pass would leave
		// that draft waiting for a person on the one path meant to avoid one.
		got = time.Time{}
		session := testSession()
		session.Mode = mode
		_, err := engine.Wake(context.Background(), session, Options{})
		require.NoError(t, err)
		require.Equal(t, fixed, got, "the hook sees the wake start for %s", mode)
	}
}

// agentIDCheckedStore returns the agent only for the requested id, so a test proves the
// engine looks the agent up by the session's AgentID instead of reusing a row.
type agentIDCheckedStore struct {
	*fakeStore
	want int64
}

func (s agentIDCheckedStore) GetQualityAgentByID(ctx context.Context, id int64) (*store.QualityAgentMessage, error) {
	if id != s.want {
		return nil, nil
	}
	return s.fakeStore.GetQualityAgentByID(ctx, id)
}

// The model resolver decides per agent, so a wake must hand it the session's own
// agent, not a workspace-wide default.
func TestWakeResolvesTheSessionsAgentProvider(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.agent = &store.QualityAgentMessage{
		ID:              7,
		State:           store.QualityAgentStateActive,
		ProviderProfile: "llm-provider-profiles/main",
		ProviderModel:   "reasoner",
	}
	session := testSession()
	session.AgentID = 7
	var seen *store.QualityAgentMessage
	engine := NewModelEngine(agentIDCheckedStore{fakeStore: stores, want: 7},
		scriptedChat([]scriptedTurn{{content: "nothing to do"}}),
		func(_ context.Context, agent *store.QualityAgentMessage) (llm.ResolvedConfig, bool, error) {
			seen = agent
			return llm.ResolvedConfig{ModelName: "reasoner"}, true, nil
		}, nil)

	_, err := engine.Wake(context.Background(), session, Options{})
	require.NoError(t, err)
	require.NotNil(t, seen)
	require.Equal(t, int64(7), seen.ID)
	require.Equal(t, "llm-provider-profiles/main", seen.ProviderProfile)
	require.Equal(t, "reasoner", seen.ProviderModel)
}

// A session whose agent row disappeared still resolves; the resolver reports "no
// model" and the deterministic survey keeps the front office usable.
func TestWakePassesAMissingAgentToTheResolver(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.agent = nil
	called := false
	engine := NewModelEngine(stores, scriptedChat(nil),
		func(_ context.Context, agent *store.QualityAgentMessage) (llm.ResolvedConfig, bool, error) {
			called = true
			require.Nil(t, agent)
			return llm.ResolvedConfig{}, false, nil
		}, nil)

	outcome, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.True(t, called)
	require.False(t, outcome.Blocked)
	require.Contains(t, outcome.Summary, "surveyed")
}

// A model wake reports what it is doing while it does it: thinking before each
// provider call and acting once the model's tool batch starts. A later diff that
// drops an event branch turns this red.
func TestModelWakeRecordsThinkingThenActing(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{toolCalls: []llm.ToolCall{toolCall("call-1", "get_table_context", "{}")}},
		{content: "done"},
	}), resolveToModel, nil)
	_, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.Len(t, stores.activities, 3)
	require.Equal(t, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING, stores.activities[0].state)
	require.Equal(t, int32(1), stores.activities[0].turn)
	require.Equal(t, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_ACTING, stores.activities[1].state)
	require.Equal(t, "get_table_context", stores.activities[1].detail)
	require.Equal(t, int32(1), stores.activities[1].turn)
	require.Equal(t, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING, stores.activities[2].state)
	require.Equal(t, int32(2), stores.activities[2].turn)
}

// A wake with no model is deterministic work, and the status says so instead of
// leaving the session on its claim's STARTING phase.
func TestDeterministicWakeRecordsReviewing(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	engine := NewEngine(stores)
	_, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.NotEmpty(t, stores.activities)
	require.Equal(t, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_REVIEWING,
		stores.activities[len(stores.activities)-1].state)
}

// The status is observability: a failed phase write must not fail the wake or change
// its outcome.
func TestAFailedActivityWriteDoesNotFailTheWake(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.activityErr = errors.New("activity write failed")
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{{content: "done"}}), resolveToModel, nil)
	outcome, err := engine.Wake(context.Background(), testSession(), Options{})
	require.NoError(t, err)
	require.Equal(t, "wake finished", outcome.Summary)
	require.Empty(t, stores.activities)
}
