//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

type httpAgentFixture struct {
	ctx          context.Context
	env          *integrationenv.ServiceEnv
	dataQuality  v1connect.DataQualityServiceClient
	reports      v1connect.ReportServiceClient
	settings     v1connect.SettingServiceClient
	llm          v1connect.LLMServiceClient
	users        v1connect.UserServiceClient
	adminToken   string
	ownerToken   string
	ownerName    string
	agentName    string
	agent        *store.QualityAgentMessage
	workspaceID  string
	targetGUID   string
	provider     *fakeAgentProvider
	providerName string
}

// defaultAgentCapabilities is the capability set most scenarios need: drafts and the
// scheduled patrol. A scenario that also exercises the workspace overrides it.
var defaultAgentCapabilities = []string{"suggest", "patrol"}

// httpAgentFixtureOptions tunes one scenario's agent. The zero value keeps the
// standard suggest+patrol agent and the workspace switch off.
type httpAgentFixtureOptions struct {
	capabilities    []string
	sandbox         bool
	keepOrders      bool
	providerBaseURL string
	providerAPIKey  string
}

func newHTTPAgentFixture(t *testing.T) *httpAgentFixture {
	t.Helper()

	return newHTTPAgentFixtureWithOptions(t, httpAgentFixtureOptions{capabilities: defaultAgentCapabilities})
}

func newHTTPAgentFixtureWithTables(t *testing.T, keepOrders bool) *httpAgentFixture {
	t.Helper()

	return newHTTPAgentFixtureWithOptions(t, httpAgentFixtureOptions{
		capabilities: defaultAgentCapabilities,
		keepOrders:   keepOrders,
	})
}

func newHTTPAgentFixtureWithOptions(t *testing.T, options httpAgentFixtureOptions) *httpAgentFixture {
	t.Helper()
	if len(options.capabilities) == 0 {
		options.capabilities = defaultAgentCapabilities
	}

	require.NotNil(t, testEnv)
	ctx := context.Background()
	client := &http.Client{Timeout: 30 * time.Second}
	f := &httpAgentFixture{
		ctx:         ctx,
		env:         testEnv,
		dataQuality: v1connect.NewDataQualityServiceClient(client, testEnv.BaseURL),
		reports:     v1connect.NewReportServiceClient(client, testEnv.BaseURL),
		settings:    v1connect.NewSettingServiceClient(client, testEnv.BaseURL),
		llm:         v1connect.NewLLMServiceClient(client, testEnv.BaseURL),
		users:       v1connect.NewUserServiceClient(client, testEnv.BaseURL),
		adminToken:  testEnv.AdminToken(),
	}
	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)
	f.workspaceID = workspaceID

	// A dedicated PostgreSQL source database keeps the target GUID and sync isolated
	// from every other scenario in this package.
	sequence := fixtureSequence.Add(1)
	instanceID := fmt.Sprintf("itqa-http-%d", sequence)
	sourceDatabase := fmt.Sprintf("it_qa_http_%d", sequence)
	instance, err := testEnv.CreatePostgresInstance(ctx, instanceID)
	require.NoError(t, err)
	require.NoError(t, testEnv.ExecPostgres(ctx, "postgres", fmt.Sprintf(`CREATE DATABASE %s`, sourceDatabase)))
	require.NoError(t, testEnv.ExecPostgres(ctx, sourceDatabase, integrationenv.PostgresFixtureResetDDL))
	// The agent scope is the whole database. Unless a scenario needs a second target,
	// remove the fixture's other objects so exactly one session exists.
	require.NoError(t, testEnv.ExecPostgres(ctx, sourceDatabase,
		`DROP VIEW IF EXISTS public.user_order_view`))
	if !options.keepOrders {
		require.NoError(t, testEnv.ExecPostgres(ctx, sourceDatabase,
			`DROP TABLE IF EXISTS public.orders, public.manual_sql_summary`))
	}
	t.Cleanup(func() {
		_ = testEnv.DropPostgresSourceDatabase(context.Background(), sourceDatabase)
		_ = instance
	})
	_ = testEnv.EnsureDatabaseVisible(ctx, t, instance.GetName(), sourceDatabase)
	databaseName := common.FormatDatabase(instanceID, sourceDatabase)
	_ = testEnv.SyncDatabase(ctx, t, databaseName)
	_, err = testEnv.CreateDataSource(ctx, common.FormatInstance(instanceID), &v1pb.DataSource{
		Type:     v1pb.DataSourceType_READ_ONLY,
		Username: "postgres",
		Password: "postgres",
		Host:     testEnv.PostgresHost,
		Port:     testEnv.PostgresPort,
	}, "readonly", false)
	require.NoError(t, err)
	_ = testEnv.SyncDatabase(ctx, t, databaseName)
	f.targetGUID = waitForMetaGUIDByName(ctx, t, testEnv, instanceID+";"+sourceDatabase, "users")

	// One covered target makes the enrollment runner create a MONITOR session instead
	// of a TRIAGE admission.
	minRows := int64(1)
	_, err = f.dataQuality.CreateQualityRule(ctx, withToken(f.adminToken, &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:     "integration http agent row count",
			Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
			RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
			Target:    &v1pb.QualityTarget{MetaGuid: f.targetGUID, MetaType: v1pb.MetaType_TABLE},
			Config: &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_RowCount{
				RowCount: &v1pb.RowCountConfig{MinRows: &minRows},
			}},
			Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		},
	}))
	require.NoError(t, err)
	_, err = f.dataQuality.PublishQualityContract(ctx, withToken(f.adminToken, &v1pb.PublishQualityContractRequest{
		Parent:     "workspaces/-",
		TargetGuid: f.targetGUID,
		MetaType:   v1pb.MetaType_TABLE,
	}))
	require.NoError(t, err)

	providerURL := options.providerBaseURL
	providerAPIKey := options.providerAPIKey
	if providerURL == "" {
		f.provider = newFakeAgentProvider(t)
		providerURL = f.provider.URL()
		providerAPIKey = agentProviderAPIKey
	}
	profile, err := f.llm.CreateLLMProviderProfile(ctx, withToken(f.adminToken, &v1pb.CreateLLMProviderProfileRequest{
		Profile: &v1pb.LlmProviderProfile{
			Title:   "integration agent provider",
			Type:    v1pb.LLMProviderType_LLM_PROVIDER_TYPE_OPENAI,
			BaseUrl: providerURL,
			ApiKey:  providerAPIKey,
			Models:  []*v1pb.LlmProviderModel{{Name: "integration-agent-model", Enabled: true}},
		},
	}))
	require.NoError(t, err)
	f.providerName = profile.Msg.GetName()
	t.Cleanup(func() {
		_, _ = f.llm.DeleteLLMProviderProfile(context.Background(),
			withToken(testEnv.AdminToken(), &v1pb.DeleteLLMProviderProfileRequest{Name: f.providerName}))
	})

	originalSettings, err := f.settings.GetWorkspaceProfileSetting(ctx,
		withToken(f.adminToken, &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	originalDataQuality := &v1pb.DataQualitySetting{}
	if current := originalSettings.Msg.GetDataQuality(); current != nil {
		if cloned, ok := proto.Clone(current).(*v1pb.DataQualitySetting); ok {
			originalDataQuality = cloned
		}
	}
	enabled := &v1pb.DataQualitySetting{}
	if cloned, ok := proto.Clone(originalDataQuality).(*v1pb.DataQualitySetting); ok {
		enabled = cloned
	}
	enabled.EnableLlmAnalysis = true
	enabled.AgentRunnerEnabled = true
	enabled.AgentSandboxEnabled = options.sandbox
	_, err = f.settings.UpdateWorkspaceProfileSetting(ctx, withToken(f.adminToken, &v1pb.UpdateWorkspaceProfileSettingRequest{
		Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: enabled},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
	}))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = f.settings.UpdateWorkspaceProfileSetting(context.Background(),
			withToken(testEnv.AdminToken(), &v1pb.UpdateWorkspaceProfileSettingRequest{
				Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: originalDataQuality},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
			}))
	})

	email := fmt.Sprintf("itqa-owner-%d@example.com", sequence)
	const password = "Integration-Password-1!"
	createdOwner, err := f.users.CreateUser(ctx, withToken(f.adminToken, &v1pb.CreateUserRequest{
		User: &v1pb.User{Email: email, Title: "Integration agent owner", Password: password, UserType: v1pb.UserType_END_USER},
	}))
	require.NoError(t, err)
	f.ownerName = createdOwner.Msg.GetName()
	f.ownerToken, err = testEnv.LoginAs(ctx, email, password)
	require.NoError(t, err)

	created, err := f.dataQuality.CreateQualityAgent(ctx, withToken(f.adminToken, &v1pb.CreateQualityAgentRequest{
		Parent:          "workspaces/-",
		DisplayName:     "integration http agent",
		Owner:           f.ownerName,
		ProviderProfile: f.providerName,
		ProviderModel:   "integration-agent-model",
		Databases:       []string{databaseName},
		Capabilities:    options.capabilities,
	}))
	require.NoError(t, err)
	f.agentName = created.Msg.GetAgent().GetName()
	stored, err := testEnv.Store.GetQualityAgentByResourceID(ctx, resourceIDFromName(f.agentName))
	require.NoError(t, err)
	f.agent = stored
	_, err = f.dataQuality.StartQualityAgent(ctx, withToken(f.adminToken, &v1pb.StartQualityAgentRequest{Name: f.agentName}))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = f.dataQuality.PauseQualityAgent(context.Background(),
			withToken(f.adminToken, &v1pb.PauseQualityAgentRequest{Name: f.agentName}))
	})
	return f
}

func (f *httpAgentFixture) waitForInitialReview(t *testing.T, session *v1pb.QualityAgentSession) {
	t.Helper()

	stored, err := f.env.Store.GetQualityAgentSession(f.ctx, resourceIDFromName(session.GetName()))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		current, err := f.env.Store.GetQualityAgentSession(f.ctx, stored.ResourceID)
		return err == nil && current != nil && current.LastReviewedAt != nil
	}, 60*time.Second, 250*time.Millisecond,
		"the covered target never finished its deterministic review: %s", f.env.ServerLogs())
	require.Empty(t, f.provider.recordedCalls(), "a healthy target's review must not call the model")
}

func (f *httpAgentFixture) waitForTargetSessions(t *testing.T, count int) []*v1pb.QualityAgentSession {
	t.Helper()

	var sessions []*v1pb.QualityAgentSession
	require.Eventually(t, func() bool {
		response, err := f.dataQuality.ListQualityAgentSessions(f.ctx, withToken(f.adminToken,
			&v1pb.ListQualityAgentSessionsRequest{Parent: "workspaces/-", Agent: f.agentName, PageSize: 100}))
		if err != nil {
			return false
		}
		sessions = response.Msg.GetQualityAgentSessions()
		return len(sessions) >= count
	}, 150*time.Second, 500*time.Millisecond,
		"the enrollment runner never materialized %d target sessions: %s", count, f.env.ServerLogs())
	return sessions
}

func (f *httpAgentFixture) waitForTargetSession(t *testing.T) *v1pb.QualityAgentSession {
	t.Helper()

	var session *v1pb.QualityAgentSession
	require.Eventually(t, func() bool {
		response, err := f.dataQuality.ListQualityAgentSessions(f.ctx, withToken(f.adminToken,
			&v1pb.ListQualityAgentSessionsRequest{Parent: "workspaces/-", Agent: f.agentName, PageSize: 100}))
		if err != nil {
			return false
		}
		for _, candidate := range response.Msg.GetQualityAgentSessions() {
			if candidate.GetTarget().GetMetaGuid() == f.targetGUID {
				session = candidate
				return true
			}
		}
		return false
	}, 150*time.Second, 500*time.Millisecond,
		"the enrollment runner never materialized the covered target: %s", f.env.ServerLogs())
	return session
}

func (f *httpAgentFixture) nudgeTarget(t *testing.T, session *v1pb.QualityAgentSession) {
	t.Helper()

	stored, err := f.env.Store.GetQualityAgentSession(f.ctx, resourceIDFromName(session.GetName()))
	require.NoError(t, err)
	_, err = f.env.Store.AppendQualityAgentTranscriptMessage(f.ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      stored.ID,
		WorkspaceID:    f.workspaceID,
		Wake:           stored.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
		Content:        "Please inspect the target and ask the lead if a decision is needed.",
		SenderName:     "lead",
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ASSIGN,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
		IdempotencyKey: "it-http-target-nudge",
	})
	require.NoError(t, err)
	_, err = f.env.Store.AdvanceQualityAgentSessionWake(f.ctx, stored.ResourceID, time.Now().UTC())
	require.NoError(t, err)
}

func (f *httpAgentFixture) waitForOpenQuestion(t *testing.T) *store.QualityAgentRequestMessage {
	t.Helper()

	var request *store.QualityAgentRequestMessage
	require.Eventually(t, func() bool {
		requests, err := f.env.Store.ListQualityAgentRequests(f.ctx, f.agent.ID,
			[]store.QualityAgentRequestStatus{store.QualityAgentRequestStatusOpen}, f.targetGUID, 10)
		if err != nil || len(requests) == 0 {
			return false
		}
		request = requests[0]
		return true
	}, 90*time.Second, 250*time.Millisecond,
		"the target subagent never asked the lead: %s", f.env.ServerLogs())
	return request
}

func (f *httpAgentFixture) waitForOpenAsk(t *testing.T) *store.QualityAgentAskMessage {
	t.Helper()

	var ask *store.QualityAgentAskMessage
	require.Eventually(t, func() bool {
		asks, err := f.env.Store.ListQualityAgentAsks(f.ctx, f.agent.ID,
			[]store.QualityAgentAskStatus{store.QualityAgentAskStatusOpen}, 10)
		if err != nil || len(asks) == 0 {
			return false
		}
		ask = asks[0]
		return true
	}, 90*time.Second, 250*time.Millisecond,
		"the lead never forwarded the question to the owner: %s", f.env.ServerLogs())
	return ask
}

func (f *httpAgentFixture) diagnostics() string {
	var builder strings.Builder
	for index, call := range f.provider.recordedCalls() {
		fmt.Fprintf(&builder, "provider call %d role=%s last_user=%q\n", index+1, providerRole(call), truncate(lastUserContent(call), 120))
	}
	if lead, err := f.env.Store.GetQualityAgentConversation(f.ctx, f.agent.ID); err == nil && lead != nil {
		lease := "nil"
		if lead.LeaseUntil != nil {
			lease = lead.LeaseUntil.String()
		}
		next := "nil"
		if lead.NextWakeAt != nil {
			next = lead.NextWakeAt.String()
		}
		fmt.Fprintf(&builder, "lead session state=%d next_wake=%s lease=%s wake=%d processed=%d blocked=%q\n",
			lead.State, next, lease, lead.WakeCount, lead.ProcessedSeq, lead.BlockedCode)
		if messages, err := f.env.Store.ListQualityAgentTranscriptMessages(f.ctx, &store.FindQualityAgentTranscriptMessage{
			SessionID: lead.ID, Limit: 40,
		}); err == nil {
			for _, message := range messages {
				toolCount := 0
				if message.ToolCalls != nil {
					toolCount = len(message.ToolCalls.ToolCalls)
				}
				fmt.Fprintf(&builder, "lead %s %s intent=%s content=%q tools=%d\n",
					message.Role, message.Origin, message.Intent, truncate(message.Content, 120), toolCount)
			}
		}
	}
	if requests, err := f.env.Store.ListQualityAgentRequests(f.ctx, f.agent.ID, nil, f.targetGUID, 20); err == nil {
		for _, request := range requests {
			fmt.Fprintf(&builder, "request %s key=%s status=%d question=%q\n", request.ResourceID, request.DedupeKey, request.Status, truncate(request.Question, 80))
		}
	}
	if asks, err := f.env.Store.ListQualityAgentAsks(f.ctx, f.agent.ID, nil, 20); err == nil {
		for _, ask := range asks {
			fmt.Fprintf(&builder, "ask %s status=%d question=%q\n", ask.ResourceID, ask.Status, truncate(ask.Question, 80))
		}
	}
	return builder.String()
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "..."
}

func (f *httpAgentFixture) getHTTPRequest(t *testing.T, resourceID string) *store.QualityAgentRequestMessage {
	t.Helper()

	request, err := f.env.Store.GetQualityAgentRequestByResourceID(f.ctx, resourceID)
	require.NoError(t, err)
	require.NotNil(t, request)
	return request
}

func (f *httpAgentFixture) waitForAskStatus(t *testing.T, resourceID string, status store.QualityAgentAskStatus) {
	t.Helper()

	require.Eventually(t, func() bool {
		candidate, err := f.env.Store.GetQualityAgentAskByResourceID(f.ctx, resourceID)
		return err == nil && candidate != nil && candidate.Status == status
	}, 90*time.Second, 250*time.Millisecond,
		"ask %s never reached status %d: %s\nstate:\n%s", resourceID, status, f.env.ServerLogs(), f.diagnostics())
}

// TestQualityAgentHTTPServerOwnerLoop is the HTTP wire test: a real runner wakes a
// real target and lead through an OpenAI-compatible fake provider, the owner answers
// through the public API, and the answer is delivered to the request and its subagent
// in one transaction. The lead model's own answer_request path is covered against the
// real store in the engine suite.
func TestQualityAgentHTTPServerOwnerLoop(t *testing.T) {
	f := newHTTPAgentFixture(t)
	session := f.waitForTargetSession(t)
	f.waitForInitialReview(t, session)
	f.nudgeTarget(t, session)

	request := f.waitForOpenQuestion(t)
	require.NotNil(t, request)
	ask := f.waitForOpenAsk(t)
	require.NotEmpty(t, ask.ResourceID)
	askName := common.FormatWorkspace(f.workspaceID) + "/qualityAgentAsks/" + ask.ResourceID

	_, err := f.dataQuality.SendQualityAgentMessage(f.ctx, withToken(f.ownerToken, &v1pb.SendQualityAgentMessageRequest{
		Name:    f.agentName,
		ReplyTo: askName,
		Answers: []*v1pb.QualityAgentAnswer{{
			Id:     "q1",
			Custom: "Yes, raise it to five minutes.",
		}},
	}))
	require.NoError(t, err)
	f.waitForAskStatus(t, ask.ResourceID, store.QualityAgentAskStatusResolved)
	answered := f.getHTTPRequest(t, request.ResourceID)
	require.Equal(t, store.QualityAgentRequestStatusAnswered, answered.Status,
		"the answer is delivered directly to the request")
	require.Contains(t, answered.Resolution, "raise it to five minutes")

	// The subagent receives the answer as an internal lead message carrying the
	// request-scoped envelope; no second store call or model turn is involved.
	storedSession, err := f.env.Store.GetQualityAgentSession(f.ctx, resourceIDFromName(session.GetName()))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		messages, err := f.env.Store.ListQualityAgentTranscriptMessages(f.ctx, &store.FindQualityAgentTranscriptMessage{
			SessionID: storedSession.ID, Limit: 100,
		})
		if err != nil {
			return false
		}
		for _, message := range messages {
			if message.Intent == storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER &&
				strings.Contains(message.Content, "raise it to five minutes") {
				return true
			}
		}
		return false
	}, 60*time.Second, 250*time.Millisecond, "the subagent never received the owner's answer")

	conversation, err := f.dataQuality.ListQualityAgentConversationMessages(f.ctx, withToken(f.ownerToken,
		&v1pb.ListQualityAgentConversationMessagesRequest{Parent: f.agentName, PageSize: 100}))
	require.NoError(t, err)
	var ownerAnswer bool
	for _, message := range conversation.Msg.GetQualityAgentConversationMessages() {
		require.Empty(t, message.GetToolCalls(), "the owner conversation never exposes raw tool calls")
		if message.GetRole() == v1pb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER &&
			message.GetReplyTo() != "" && strings.Contains(message.GetContent(), "raise it to five minutes") {
			ownerAnswer = true
		}
	}
	require.True(t, ownerAnswer, "the owner sees their own reply in the front office")
	require.GreaterOrEqual(t, len(f.provider.recordedCalls()), 5, "the scripted lead/target turns all ran")
	var attentionTable int
	require.NoError(t, f.env.Store.GetDB().QueryRowContext(f.ctx,
		`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'quality_agent_attention'`).Scan(&attentionTable))
	require.Zero(t, attentionTable, "the legacy attention table is gone")
}

// A batch ask written to the real store is answered through the public API, and each
// question's answer reaches only the request that question names. This is the HTTP
// counterpart of the store-level per-question delivery test.
func TestQualityAgentHTTPServerBatchAnswer(t *testing.T) {
	f := newHTTPAgentFixture(t)
	session := f.waitForTargetSession(t)
	storedSession, err := f.env.Store.GetQualityAgentSession(f.ctx, resourceIDFromName(session.GetName()))
	require.NoError(t, err)
	lead, err := f.env.Store.EnsureQualityAgentConversation(f.ctx, f.workspaceID, f.agent.ID)
	require.NoError(t, err)

	createRequest := func(key, question string) *store.QualityAgentRequestMessage {
		origin := storedSession.ID
		request, created, err := f.env.Store.CreateQualityAgentRequest(f.ctx, &store.QualityAgentRequestMessage{
			WorkspaceID:     f.workspaceID,
			AgentID:         f.agent.ID,
			OriginSessionID: &origin,
			TargetGUID:      f.targetGUID,
			TargetType:      storepb.MetaType_TABLE,
			Kind:            store.QualityAgentRequestKindQuestion,
			Status:          store.QualityAgentRequestStatusOpen,
			Title:           question,
			Question:        question,
			DedupeKey:       key,
		})
		require.NoError(t, err)
		require.True(t, created)
		return request
	}
	first := createRequest("it-batch-http-1", "Which window should the first check use?")
	second := createRequest("it-batch-http-2", "Which window should the second check use?")

	created, isNew, err := f.env.Store.CreateQualityAgentAskDeduped(f.ctx, &store.QualityAgentAskMessage{
		WorkspaceID: f.workspaceID,
		AgentID:     f.agent.ID,
		Kind:        store.QualityAgentAskKindQuestion,
		Title:       "Two windows",
		Question:    "Which window should each check use?",
		Questions: []*storepb.QualityAgentAskQuestion{
			{Id: "first", Question: first.Question, Requests: []string{dataquality.RequestName(first)}},
			{Id: "second", Question: second.Question, Requests: []string{dataquality.RequestName(second)}},
		},
		TargetGUID: f.targetGUID,
		TargetType: storepb.MetaType_TABLE,
		DedupeKey:  "it-batch-http-ask",
	}, lead, &store.QualityAgentTranscriptMessage{
		Wake:           lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "Which window should each check use?",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "it-batch-http-ask-message",
	}, []*store.QualityAgentRequestMessage{first, second}, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, isNew)

	read, err := f.dataQuality.GetQualityAgentAsk(f.ctx, withToken(f.ownerToken,
		&v1pb.GetQualityAgentAskRequest{Name: dataquality.AskName(created)}))
	require.NoError(t, err)
	require.Len(t, read.Msg.GetQuestions(), 2)
	require.Equal(t, []string{dataquality.RequestName(first)}, read.Msg.GetQuestions()[0].GetRequests())

	firstAnswer, err := f.dataQuality.SendQualityAgentMessage(f.ctx, withToken(f.ownerToken, &v1pb.SendQualityAgentMessageRequest{
		Name:      f.agentName,
		ReplyTo:   dataquality.AskName(created),
		RequestId: "it-batch-http-answer",
		Answers: []*v1pb.QualityAgentAnswer{
			{Id: "first", Custom: "one day"},
			{Id: "second", Custom: "seven days"},
		},
	}))
	require.NoError(t, err)
	f.waitForAskStatus(t, created.ResourceID, store.QualityAgentAskStatusResolved)
	require.Equal(t, "one day", f.getHTTPRequest(t, first.ResourceID).Resolution)
	require.Equal(t, "seven days", f.getHTTPRequest(t, second.ResourceID).Resolution,
		"each question's answer reaches its own request")

	// The response may be lost after the commit. The same request_id must return the
	// message that already landed, not "the question is no longer open".
	replayed, err := f.dataQuality.SendQualityAgentMessage(f.ctx, withToken(f.ownerToken, &v1pb.SendQualityAgentMessageRequest{
		Name:      f.agentName,
		ReplyTo:   dataquality.AskName(created),
		RequestId: "it-batch-http-answer",
		Answers: []*v1pb.QualityAgentAnswer{
			{Id: "first", Custom: "one day"},
			{Id: "second", Custom: "seven days"},
		},
	}))
	require.NoError(t, err)
	require.Equal(t, firstAnswer.Msg.GetSeq(), replayed.Msg.GetSeq(), "the retry returns the original answer")

	require.Eventually(t, func() bool {
		messages, err := f.env.Store.ListQualityAgentTranscriptMessages(f.ctx,
			&store.FindQualityAgentTranscriptMessage{SessionID: storedSession.ID, Limit: 100})
		if err != nil {
			return false
		}
		firstAnswer, secondAnswer := false, false
		for _, message := range messages {
			if message.Intent != storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER {
				continue
			}
			if strings.Contains(message.Content, "one day") {
				firstAnswer = true
			}
			if strings.Contains(message.Content, "seven days") {
				secondAnswer = true
			}
		}
		return firstAnswer && secondAnswer
	}, 60*time.Second, 250*time.Millisecond,
		"the subagent never received both per-question answers: %s", f.env.ServerLogs())
}

// The A architecture materializes every in-scope target, not one session per agent
// under an old active-session cap. Two fixture tables produce two sessions.
func TestQualityAgentMaterializesEveryTarget(t *testing.T) {
	f := newHTTPAgentFixtureWithTables(t, true)
	sessions := f.waitForTargetSessions(t, 2)
	targets := map[string]bool{}
	for _, session := range sessions {
		targets[session.GetTarget().GetMetaGuid()] = true
	}
	require.True(t, targets[f.targetGUID], "the covered users table has a session")
	var orders bool
	for target := range targets {
		if strings.HasSuffix(target, ";orders") {
			orders = true
		}
	}
	require.True(t, orders, "the uncovered orders table is admitted too")
}

func withToken[T any](token string, message *T) *connect.Request[T] {
	request := connect.NewRequest(message)
	request.Header().Set("Authorization", "Bearer "+token)
	return request
}

func resourceIDFromName(name string) string {
	return name[strings.LastIndex(name, "/")+1:]
}

func waitForMetaGUIDByName(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, prefix, name string) string {
	t.Helper()

	var guid string
	require.Eventually(t, func() bool {
		metaType := storepb.MetaType_TABLE
		resources, err := env.Store.ListMetaRegistry(ctx, &store.FindMetaRegistryResourceMessage{
			GUIDPrefix: &prefix,
			ObjectType: &metaType,
		})
		if err != nil {
			return false
		}
		for _, resource := range resources {
			if strings.HasSuffix(resource.GUID, ";"+name) {
				guid = resource.GUID
				return true
			}
		}
		return false
	}, 30*time.Second, 200*time.Millisecond, "the fixture table was not synced under prefix %s", prefix)
	return guid
}

// The agent's draft list is the owner's and the administrators' read. A member who is
// neither must not learn that the drafts exist, and the owner reads it without the
// suggest permission the review queue asks for: approving a draft does not need it,
// so a blind approval must not be the only path.
func TestListQualityAgentDraftsIsOwnerOrAdministrator(t *testing.T) {
	f := newHTTPAgentFixture(t)
	resourceID := fmt.Sprintf("itlist%d", fixtureSequence.Add(1))
	queueAgentDraft(t, f.agent.ID, f.targetGUID, resourceID, "itlist-http-signature", "unique id", "id")
	draftName := common.FormatWorkspace(f.workspaceID) + "/qualitySuggestions/" + resourceID
	// A target outside the agent's database scope is still the agent's draft: the owner
	// must see it here even though the review queue's suggest scope cannot.
	outsideID := fmt.Sprintf("itlist%d-outside", fixtureSequence.Add(1))
	queueAgentDraft(t, f.agent.ID, "another-instance;another_db;;users", outsideID,
		"itlist-http-outside", "outside target", "id")
	outsideName := common.FormatWorkspace(f.workspaceID) + "/qualitySuggestions/" + outsideID
	request := &v1pb.ListQualityAgentDraftsRequest{Parent: f.agentName, PageSize: 50}

	admin, err := f.dataQuality.ListQualityAgentDrafts(f.ctx, withToken(f.adminToken, request))
	require.NoError(t, err)
	require.Contains(t, draftNames(admin.Msg.GetQualitySuggestions()), draftName)
	require.Contains(t, draftNames(admin.Msg.GetQualitySuggestions()), outsideName)

	owner, err := f.dataQuality.ListQualityAgentDrafts(f.ctx, withToken(f.ownerToken, request))
	require.NoError(t, err)
	require.Contains(t, draftNames(owner.Msg.GetQualitySuggestions()), draftName)
	require.Contains(t, draftNames(owner.Msg.GetQualitySuggestions()), outsideName)
	// The read reports the caller's target permissions like the review queue does; the
	// in-scope target grants suggest through the agent's derived owner role, the
	// out-of-scope one grants nothing.
	for _, draft := range owner.Msg.GetQualitySuggestions() {
		switch draft.GetName() {
		case draftName:
			require.Contains(t, draft.GetViewerPermissions(), "metaxisdata.dataQuality.suggest")
		case outsideName:
			require.Empty(t, draft.GetViewerPermissions())
		default:
			// The listing test seeds exactly these two drafts.
		}
	}
	// This is the gap the read exists for: the owner's review queue cannot see what the
	// agent proposed outside the databases the owner's grant covers.
	queue, err := f.dataQuality.ListQualitySuggestions(f.ctx, withToken(f.ownerToken,
		&v1pb.ListQualitySuggestionsRequest{Parent: "workspaces/-", PageSize: 100}))
	if err != nil {
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	} else {
		require.NotContains(t, draftNames(queue.Msg.GetQualitySuggestions()), outsideName)
	}

	sequence := fixtureSequence.Add(1)
	email := fmt.Sprintf("itqa-intruder-%d@example.com", sequence)
	const password = "Integration-Password-1!"
	_, err = f.users.CreateUser(f.ctx, withToken(f.adminToken, &v1pb.CreateUserRequest{
		User: &v1pb.User{
			Email:    email,
			Title:    "Integration intruder",
			Password: password,
			UserType: v1pb.UserType_END_USER,
		},
	}))
	require.NoError(t, err)
	intruderToken, err := testEnv.LoginAs(f.ctx, email, password)
	require.NoError(t, err)
	_, err = f.dataQuality.ListQualityAgentDrafts(f.ctx, withToken(intruderToken, request))
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func draftNames(drafts []*v1pb.QualitySuggestion) []string {
	names := make([]string, 0, len(drafts))
	for _, draft := range drafts {
		names = append(names, draft.GetName())
	}
	return names
}

// queueAgentDraft seeds one pending check draft for an agent, the shape the drafting
// path writes, and removes it afterwards (drafts do not cascade from the agent).
func queueAgentDraft(t *testing.T, agentID int64, targetGUID, resourceID, signature, title, column string) {
	t.Helper()

	_, _, err := testEnv.Store.QueueQualitySuggestion(context.Background(), &store.QualitySuggestionMessage{
		ResourceID: resourceID,
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
		AgentID:    &agentID,
		TargetGUID: targetGUID,
		TargetType: storepb.MetaType_TABLE,
		Signature:  signature,
		Payload: &storepb.QualitySuggestionPayload{Payload: &storepb.QualitySuggestionPayload_Rule{
			Rule: &storepb.QualityRuleDraftConfig{
				Title:      title,
				Confidence: 0.8,
				Severity:   storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
				Config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Unique{
					Unique: &storepb.UniqueConfig{Column: column},
				}},
			},
		}},
		Status: storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = testEnv.Store.GetDB().ExecContext(context.Background(),
			`DELETE FROM quality_suggestion WHERE resource_id = $1`, resourceID)
	})
}

// A named approval is the person's decision about those drafts only: its siblings
// stay pending, a retry of a decided draft is skipped instead of failing, and a draft
// whose target left the agent's scope is skipped without writing a check.
func TestAdoptNamedQualityAgentDraftApprovesOnlyThatDraft(t *testing.T) {
	f := newHTTPAgentFixture(t)
	sequence := fixtureSequence.Add(1)
	firstID := fmt.Sprintf("itnamed%d-a", sequence)
	secondID := fmt.Sprintf("itnamed%d-b", sequence)
	outsideID := fmt.Sprintf("itnamed%d-c", sequence)
	queueAgentDraft(t, f.agent.ID, f.targetGUID, firstID, "itnamed-a", "unique id", "id")
	queueAgentDraft(t, f.agent.ID, f.targetGUID, secondID, "itnamed-b", "unique name", "name")
	queueAgentDraft(t, f.agent.ID, "another-instance;another_db;;users", outsideID, "itnamed-c", "outside", "id")
	draftName := func(id string) string {
		return common.FormatWorkspace(f.workspaceID) + "/qualitySuggestions/" + id
	}
	adopt := func(names ...string) *v1pb.AdoptQualityAgentPendingSuggestionsResponse {
		t.Helper()
		response, err := f.dataQuality.AdoptQualityAgentPendingSuggestions(f.ctx,
			withToken(f.ownerToken, &v1pb.AdoptQualityAgentPendingSuggestionsRequest{
				Name:   f.agentName,
				Drafts: names,
			}))
		require.NoError(t, err)
		return response.Msg
	}
	statusOf := func(id string) storepb.QualitySuggestionStatus {
		t.Helper()
		stored, err := testEnv.Store.GetQualitySuggestion(f.ctx,
			&store.FindQualitySuggestionMessage{ResourceID: &id})
		require.NoError(t, err)
		return stored.Status
	}

	first := adopt(draftName(firstID))
	require.EqualValues(t, 1, first.GetAdopted())
	require.Zero(t, first.GetFailed())
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED, statusOf(firstID))
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, statusOf(secondID),
		"the sibling draft is not part of the decision")
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, statusOf(outsideID))

	// Exactly one check was written, and it is the named draft's.
	rules, err := f.dataQuality.ListQualityRules(f.ctx, withToken(f.adminToken,
		&v1pb.ListQualityRulesRequest{Parent: "workspaces/-", TargetGuid: f.targetGUID, PageSize: 100}))
	require.NoError(t, err)
	var titles []string
	adoptedRules := 0
	for _, rule := range rules.Msg.GetQualityRules() {
		titles = append(titles, rule.GetTitle())
		if rule.GetTitle() == "unique id" {
			adoptedRules++
		}
	}
	require.Equal(t, 1, adoptedRules, "a named approval writes one check")
	require.NotContains(t, titles, "unique name")

	// A retry names a decided draft: the request is stale, not invalid.
	again := adopt(draftName(firstID))
	require.Zero(t, again.GetAdopted())
	require.EqualValues(t, 1, again.GetSkipped())

	// When a caller names a target too, a named draft outside it is another target's
	// decision and stays pending.
	mismatched, err := f.dataQuality.AdoptQualityAgentPendingSuggestions(f.ctx,
		withToken(f.ownerToken, &v1pb.AdoptQualityAgentPendingSuggestionsRequest{
			Name:       f.agentName,
			TargetGuid: "another-instance;another_db;;users",
			Drafts:     []string{draftName(secondID)},
		}))
	require.NoError(t, err)
	require.Zero(t, mismatched.Msg.GetAdopted())
	require.EqualValues(t, 1, mismatched.Msg.GetSkipped())
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, statusOf(secondID))

	// A whole-queue approval still matches the target filter's GUID subtree, as it did
	// before named drafts existed: a database reference approves its tables' drafts.
	parts := common.SplitMetaGUID(f.targetGUID)
	require.GreaterOrEqual(t, len(parts), 2)
	subtree, err := f.dataQuality.AdoptQualityAgentPendingSuggestions(f.ctx,
		withToken(f.ownerToken, &v1pb.AdoptQualityAgentPendingSuggestionsRequest{
			Name:       f.agentName,
			TargetGuid: parts[0] + ";" + parts[1],
		}))
	require.NoError(t, err)
	require.EqualValues(t, 1, subtree.Msg.GetAdopted(), "the database prefix still approves its table's draft")
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED, statusOf(secondID))

	// The target left the agent's scope, so its draft waits for an administrator to
	// widen the agent's databases; nothing is written for it.
	outside := adopt(draftName(outsideID))
	require.Zero(t, outside.GetAdopted())
	require.EqualValues(t, 1, outside.GetSkipped())
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, statusOf(outsideID))
}

// The usage read is the owner's and the administrators'; another member is refused
// before any number is returned. Today's totals include the transcript rows the
// agent actually wrote, and the lead's share is one of them.
func TestGetQualityAgentUsageIsOwnerOrAdministrator(t *testing.T) {
	f := newHTTPAgentFixture(t)
	lead, err := testEnv.Store.EnsureQualityAgentConversation(f.ctx, f.workspaceID, f.agent.ID)
	require.NoError(t, err)
	request := &v1pb.GetQualityAgentUsageRequest{Name: f.agentName, Days: 30}
	before, err := f.dataQuality.GetQualityAgentUsage(f.ctx, withToken(f.ownerToken, request))
	require.NoError(t, err)
	beforeUsed := before.Msg.GetLive().GetWorkspaceTokenBudget().GetUsed()
	_, err = testEnv.Store.AppendQualityAgentTranscriptMessage(f.ctx, &store.QualityAgentTranscriptMessage{
		SessionID:   lead.ID,
		WorkspaceID: f.workspaceID,
		Wake:        lead.WakeCount + 1,
		Role:        storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:      storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:     "integration usage row",
		Tokens:      250,
	})
	require.NoError(t, err)

	owner, err := f.dataQuality.GetQualityAgentUsage(f.ctx, withToken(f.ownerToken, request))
	require.NoError(t, err)
	require.Equal(t, int32(30), owner.Msg.GetDays())
	require.NotEmpty(t, owner.Msg.GetTimeZone())
	require.Len(t, owner.Msg.GetDaily(), 30)
	require.GreaterOrEqual(t, owner.Msg.GetToday().GetTotalTokens(), int64(250))
	require.GreaterOrEqual(t, owner.Msg.GetToday().GetLeadTokens(), int64(250))
	require.NotEmpty(t, owner.Msg.GetSessions())
	budget := owner.Msg.GetLive().GetWorkspaceTokenBudget()
	require.NotNil(t, budget)
	require.Positive(t, budget.GetLimit())
	require.GreaterOrEqual(t, budget.GetUsed()-beforeUsed, int64(250))
	require.NotNil(t, budget.GetPeriodStart())
	require.NotNil(t, budget.GetResetsAt())
	require.True(t, budget.GetResetsAt().AsTime().After(budget.GetPeriodStart().AsTime()))

	// The window is clamped server-side and echoed, so a client cannot ask for years.
	clamped, err := f.dataQuality.GetQualityAgentUsage(f.ctx, withToken(f.ownerToken,
		&v1pb.GetQualityAgentUsageRequest{Name: f.agentName, Days: 1000}))
	require.NoError(t, err)
	require.Equal(t, int32(90), clamped.Msg.GetDays())
	require.Len(t, clamped.Msg.GetDaily(), 90)

	admin, err := f.dataQuality.GetQualityAgentUsage(f.ctx, withToken(f.adminToken, request))
	require.NoError(t, err)
	require.GreaterOrEqual(t, admin.Msg.GetToday().GetTotalTokens(), int64(250))

	sequence := fixtureSequence.Add(1)
	email := fmt.Sprintf("itqa-usage-intruder-%d@example.com", sequence)
	const password = "Integration-Password-1!"
	_, err = f.users.CreateUser(f.ctx, withToken(f.adminToken, &v1pb.CreateUserRequest{
		User: &v1pb.User{
			Email:    email,
			Title:    "Integration usage intruder",
			Password: password,
			UserType: v1pb.UserType_END_USER,
		},
	}))
	require.NoError(t, err)
	intruderToken, err := testEnv.LoginAs(f.ctx, email, password)
	require.NoError(t, err)
	_, err = f.dataQuality.GetQualityAgentUsage(f.ctx, withToken(intruderToken, request))
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

// The lead session's internal transcript is a developer read: administrators only,
// and only while the process runtime debug switch is on. A target work session keeps
// the product rule.
func TestHTTPAgentLeadTranscriptIsADebugRead(t *testing.T) {
	f := newHTTPAgentFixture(t)

	agent, err := f.dataQuality.GetQualityAgent(f.ctx, withToken(f.adminToken,
		&v1pb.GetQualityAgentRequest{Name: f.agentName}))
	require.NoError(t, err)
	conversation := agent.Msg.GetConversation()
	require.NotEmpty(t, conversation)

	original, err := f.settings.GetDebugConfig(f.ctx, withToken(f.adminToken,
		&v1pb.GetDebugConfigRequest{}))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = f.settings.UpdateDebugConfig(context.Background(),
			withToken(testEnv.AdminToken(), &v1pb.UpdateDebugConfigRequest{Enabled: original.Msg.GetEnabled()}))
	})

	setDebug := func(enabled bool) {
		_, err := f.settings.UpdateDebugConfig(f.ctx, withToken(f.adminToken,
			&v1pb.UpdateDebugConfigRequest{Enabled: enabled}))
		require.NoError(t, err)
	}

	setDebug(false)
	_, err = f.dataQuality.GetQualityAgentSession(f.ctx, withToken(f.adminToken,
		&v1pb.GetQualityAgentSessionRequest{Name: conversation}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	setDebug(true)
	session, err := f.dataQuality.GetQualityAgentSession(f.ctx, withToken(f.adminToken,
		&v1pb.GetQualityAgentSessionRequest{Name: conversation}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD, session.Msg.GetRole())

	_, err = f.dataQuality.ListQualityAgentSessionMessages(f.ctx, withToken(f.adminToken,
		&v1pb.ListQualityAgentSessionMessagesRequest{Parent: conversation}))
	require.NoError(t, err)

	// The switch is about the lead session only: a target work session keeps its
	// owner-or-administrator product rule while the switch is on (and a future
	// change that gates every session on the switch must fail this).
	subagentSession := f.waitForTargetSession(t)
	subagent, err := f.dataQuality.GetQualityAgentSession(f.ctx, withToken(f.ownerToken,
		&v1pb.GetQualityAgentSessionRequest{Name: subagentSession.GetName()}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT, subagent.Msg.GetRole())
	_, err = f.dataQuality.ListQualityAgentSessionMessages(f.ctx, withToken(f.ownerToken,
		&v1pb.ListQualityAgentSessionMessagesRequest{Parent: subagentSession.GetName()}))
	require.NoError(t, err)

	// The owner is not an administrator, so the lead transcript stays hidden from
	// them even in debug mode, and the answer does not disclose that it exists.
	_, err = f.dataQuality.GetQualityAgentSession(f.ctx, withToken(f.ownerToken,
		&v1pb.GetQualityAgentSessionRequest{Name: conversation}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = f.dataQuality.ListQualityAgentSessionMessages(f.ctx, withToken(f.ownerToken,
		&v1pb.ListQualityAgentSessionMessagesRequest{Parent: conversation}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	setDebug(false)
	_, err = f.dataQuality.GetQualityAgentSession(f.ctx, withToken(f.adminToken,
		&v1pb.GetQualityAgentSessionRequest{Name: conversation}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}
