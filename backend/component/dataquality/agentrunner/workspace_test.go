package agentrunner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/agent/tool"
	"github.com/Ranxy/metaxisdata/backend/component/agentsandbox"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentcapability"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	"github.com/Ranxy/metaxisdata/backend/component/llm"
	reportcomponent "github.com/Ranxy/metaxisdata/backend/component/report"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// leadTestSession is an owner conversation session: no target, Kind 2.
func leadTestSession() *store.QualityAgentSessionMessage {
	lease := time.Unix(20_000, 0).UTC()
	return &store.QualityAgentSessionMessage{
		ID:               1,
		ResourceID:       "conversation-1",
		WorkspaceID:      "ws",
		Kind:             2,
		AgentPrincipalID: 7,
		State:            storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED,
		EngineState:      &storepb.QualityAgentSessionEngineState{},
		LeaseUntil:       &lease,
	}
}

// newWorkspaceEngine builds a model engine over a fake store and a real sandbox
// manager rooted in the test's temp dir.
func newWorkspaceEngine(t *testing.T, turns []scriptedTurn) (*Engine, *fakeStore) {
	t.Helper()
	engine, stores, _ := newWorkspaceFileEngine(t, turns)
	return engine, stores
}

// newWorkspaceFileEngine also wires the in-memory file backend the upload tool
// needs; it returns the blob store so a test can see what was stored.
func newWorkspaceFileEngine(t *testing.T, turns []scriptedTurn) (*Engine, *fakeStore, *fakeBlobStore) {
	t.Helper()
	stores := newFakeStore()
	stores.agent = capabilityTestAgent(agentcapability.Workspace)
	engine, blobs := newFileEngineOverStore(t, stores, turns)
	return engine, stores, blobs
}

// newFileEngineOverStore wires a model engine over an existing fake store, so two
// wakes of one conversation share the transcript and the file rows.
func newFileEngineOverStore(t *testing.T, stores *fakeStore, turns []scriptedTurn) (*Engine, *fakeBlobStore) {
	t.Helper()
	manager := newTestSandbox(t)
	fileStore, blobs := newTestFileStore()
	return newFileEngineOverStoreWith(t, stores, turns, manager, fileStore), blobs
}

// newFileEngineOverStoreWith binds a wake's model turns to the workspace and file
// backend a conversation already owns.
func newFileEngineOverStoreWith(t *testing.T, stores *fakeStore, turns []scriptedTurn, sandbox *agentsandbox.Manager, fileStore *filestore.Registry) *Engine {
	t.Helper()
	engine := NewModelEngine(stores, scriptedChat(turns), resolveToModel, nil)
	engine.SetSandbox(sandbox)
	engine.SetFileStore(fileStore)
	engine.SetReportCreator(&fakeReportCreator{})
	return engine
}

// fakeReportCreator stands in for the report component: it records the exact
// input so a tool test can assert the artifact the wake control carries without
// a database.
type fakeReportCreator struct {
	messages []*store.ReportMessage
}

func (f *fakeReportCreator) Create(_ context.Context, input *reportcomponent.CreateInput) (*store.ReportMessage, bool, error) {
	if strings.TrimSpace(string(input.Content)) == "" {
		return nil, false, common.Errorf(common.Invalid, "the report is empty")
	}
	message := &store.ReportMessage{
		ID:          int64(len(f.messages) + 1),
		ResourceID:  fmt.Sprintf("report-%d", len(f.messages)+1),
		WorkspaceID: input.WorkspaceID,
		AgentID:     input.AgentID,
		SessionID:   input.SessionID,
		Source:      string(input.Source),
		Title:       input.Title,
		Summary:     input.Summary,
		ContentType: input.ContentType,
		SizeBytes:   int64(len(input.Content)),
		ReadyAt:     ptrTimeForTest(time.Now().UTC()),
		CreatedAt:   time.Now().UTC(),
	}
	if message.Title == "" {
		message.Title = "Report"
	}
	f.messages = append(f.messages, message)
	return message, true, nil
}

func ptrTimeForTest(value time.Time) *time.Time { return &value }

// newTestSandbox returns a real sandbox manager rooted in the test's temp dir.
func newTestSandbox(t *testing.T) *agentsandbox.Manager {
	t.Helper()
	manager, err := agentsandbox.NewManager(agentsandbox.Config{Root: filepath.Join(t.TempDir(), "root")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = manager.Shutdown(context.Background()) })
	return manager
}

// fileTestSession is the owner conversation an upload needs: a lead session with a
// real agent, because a file row names its agent.
func fileTestSession() *store.QualityAgentSessionMessage {
	session := leadTestSession()
	session.AgentID = 1
	return session
}

// The workspace fragment and its tools are composed only for the owner
// conversation, and the prompt follows the workspace switch so it never claims
// tools the wake does not carry.
func TestWorkspaceCompositionFollowsCapabilityProductAndSwitch(t *testing.T) {
	t.Parallel()

	agent := capabilityTestAgent(agentcapability.Workspace)

	require.Contains(t, renderSystemPrompt(conversationProduct, agent, "en-US", true), "Workspace and reports:")
	require.Contains(t, renderSystemPrompt(conversationProduct, agent, "en-US", true), "Files to the owner:")
	require.NotContains(t, renderSystemPrompt(conversationProduct, agent, "en-US", false), "Workspace and reports:")
	require.NotContains(t, renderSystemPrompt(conversationProduct, agent, "en-US", false), "Files to the owner:")

	conversationTools := toolSpecNames(toolsFor(conversationProduct, agent))
	for _, name := range []string{
		"list_workspace_files", "read_workspace_file", "write_workspace_file",
		"edit_workspace_file", "search_workspace_files", "upload_workspace_file", "publish_report",
	} {
		require.Contains(t, conversationTools, name)
	}
	require.NotContains(t, toolSpecNames(toolsFor(monitorSpec(), agent)), "publish_report")
	require.NotContains(t, toolSpecNames(toolsFor(monitorSpec(), agent)), "upload_workspace_file")
	require.NotContains(t, toolSpecNames(toolsFor(triageSpec(), agent)), "publish_report")
	require.NotContains(t, toolSpecNames(toolsFor(triageSpec(), agent)), "upload_workspace_file")
	require.NotContains(t, renderSystemPrompt(monitorSpec(), agent, "en-US", true), "Workspace and reports:")

	require.Equal(t, conversationProduct.MaxTurns+24, maxTurnsFor(conversationProduct, agent, true))
	require.Equal(t, conversationProduct.MaxTurns, maxTurnsFor(conversationProduct, agent, false),
		"a switched-off workspace buys no turns")
	require.Equal(t, monitorProduct.MaxTurns, maxTurnsFor(monitorSpec(), agent, true),
		"the workspace capability buys no turns for a target product")
}

// The wake filters the workspace group on the workspace switch and the manager
// wiring: an agent keeps its capability while an administrator turns the sandbox
// off, and the schema must not claim a workspace the wake cannot open.
func TestWorkspaceToolSetFollowsTheSwitch(t *testing.T) {
	t.Parallel()

	agent := capabilityTestAgent(agentcapability.Workspace)
	stores := newFakeStore()
	stores.agent = agent
	manager, err := agentsandbox.NewManager(agentsandbox.Config{Root: filepath.Join(t.TempDir(), "root")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = manager.Shutdown(context.Background()) })

	engine := NewModelEngine(stores, scriptedChat(nil), resolveToModel, nil)
	session := leadTestSession()

	off, err := engine.toolSet(session, agent, &wakeControl{}, Options{})
	require.NoError(t, err)
	require.NotContains(t, off.Names(), "publish_report")

	engine.SetSandbox(manager)
	offWithManager, err := engine.toolSet(session, agent, &wakeControl{}, Options{})
	require.NoError(t, err)
	require.NotContains(t, offWithManager.Names(), "publish_report", "a wired manager does not override the switch")

	on, err := engine.toolSet(session, agent, &wakeControl{}, Options{SandboxEnabled: true})
	require.NoError(t, err)
	require.Contains(t, on.Names(), "publish_report")
	require.Contains(t, on.Names(), "read_workspace_file")
}

// A report is drafted through the file tools and delivered verbatim: the owner
// message is the edited file, and the model's closing sentence stays internal.
func TestWorkspaceDraftAndPublishDeliversTheFile(t *testing.T) {
	t.Parallel()

	engine, stores := newWorkspaceEngine(t, []scriptedTurn{
		{content: "drafting", toolCalls: []llm.ToolCall{
			toolCall("call_1", "write_workspace_file", `{"path":"draft.md","content":"# Draft\n- one fact"}`),
		}},
		{content: "revising", toolCalls: []llm.ToolCall{
			toolCall("call_2", "edit_workspace_file", `{"path":"draft.md","old_string":"# Draft","new_string":"# Weekly report"}`),
		}},
		{content: "publishing", toolCalls: []llm.ToolCall{
			toolCall("call_3", "publish_report", `{"path":"draft.md"}`),
		}},
		{content: "done"},
	})

	session := leadTestSession()
	_, err := engine.Wake(context.Background(), session, Options{SandboxEnabled: true})
	require.NoError(t, err)

	var report *store.QualityAgentTranscriptMessage
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT &&
			message.Audience == storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER &&
			message.Intent == storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT {
			report = message
		}
	}
	require.NotNil(t, report, "the published report must be an owner-visible assistant row")
	require.Empty(t, report.Content, "the report body lives in the artifact, not the message")
	require.Len(t, report.Reports, 1, "the owner row delivers exactly the artifact")
	require.Equal(t, int64(len("# Weekly report\n- one fact")), report.Reports[0].SizeBytes)
	require.Equal(t, "text/markdown", report.Reports[0].ContentType)

	var closing *store.QualityAgentTranscriptMessage
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT && message.Content == "done" {
			closing = message
		}
	}
	require.NotNil(t, closing)
	require.Equal(t, storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL, closing.Audience,
		"the closing sentence stays internal once the report was published")

	var toolResults []string
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL {
			toolResults = append(toolResults, message.Content)
		}
	}
	require.Len(t, toolResults, 3)
	require.Contains(t, toolResults[0], "Created file draft.md")
	require.Contains(t, toolResults[1], "has been updated")
	require.Contains(t, toolResults[2], "Published report draft.md")
}

// One wake delivers one report: a second publish is refused, because the owner
// needs one answer, not a stream of drafts.
func TestWorkspacePublishTwiceInOneWakeIsRefused(t *testing.T) {
	t.Parallel()

	engine, stores := newWorkspaceEngine(t, []scriptedTurn{
		{content: "drafting", toolCalls: []llm.ToolCall{
			toolCall("call_1", "write_workspace_file", `{"path":"draft.md","content":"first"}`),
		}},
		{content: "publishing", toolCalls: []llm.ToolCall{
			toolCall("call_2", "publish_report", `{"path":"draft.md"}`),
			toolCall("call_3", "publish_report", `{"path":"draft.md"}`),
		}},
		{content: "done"},
	})

	_, err := engine.Wake(context.Background(), leadTestSession(), Options{SandboxEnabled: true})
	require.NoError(t, err)

	var publishErrors []string
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL && message.ToolName == "publish_report" {
			publishErrors = append(publishErrors, message.Error)
		}
	}
	require.Len(t, publishErrors, 2)
	require.Empty(t, publishErrors[0])
	require.Contains(t, publishErrors[1], "already published")
}

// The switch alone is not enough: without a manager the prompt must not
// advertise workspace tools the wake cannot run.
func TestWorkspaceNeedsTheManagerForPromptAndTools(t *testing.T) {
	t.Parallel()

	agent := capabilityTestAgent(agentcapability.Workspace)
	stores := newFakeStore()
	stores.agent = agent
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{{content: "done"}}), resolveToModel, nil)

	set, err := engine.toolSet(leadTestSession(), agent, &wakeControl{}, Options{SandboxEnabled: true})
	require.NoError(t, err)
	require.NotContains(t, set.Names(), "publish_report")

	_, err = engine.Wake(context.Background(), leadTestSession(), Options{SandboxEnabled: true})
	require.NoError(t, err)
	var system string
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_SYSTEM {
			system = message.Content
		}
	}
	require.NotEmpty(t, system)
	require.NotContains(t, system, "Workspace and reports:", "the prompt follows the effective workspace availability")
}

// Only the publish-class tool is audited; the file tools change only the sandbox
// and stay in the transcript.
func TestWorkspaceWakeAuditsTheUploadAndThePublish(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.agent = capabilityTestAgent(agentcapability.Workspace)
	manager, err := agentsandbox.NewManager(agentsandbox.Config{Root: filepath.Join(t.TempDir(), "root")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = manager.Shutdown(context.Background()) })
	fileStore, _ := newTestFileStore()
	sink := &fakeToolAudit{}
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{content: "drafting", toolCalls: []llm.ToolCall{
			toolCall("call_1", "write_workspace_file", `{"path":"draft.md","content":"# Report"}`),
		}},
		{content: "uploading", toolCalls: []llm.ToolCall{
			toolCall("call_2", "upload_workspace_file", `{"path":"draft.md"}`),
		}},
		{content: "publishing", toolCalls: []llm.ToolCall{
			toolCall("call_3", "publish_report", `{"path":"draft.md"}`),
		}},
		{content: "done"},
	}), resolveToModel, nil, WithToolAudit(sink))
	engine.SetSandbox(manager)
	engine.SetFileStore(fileStore)

	_, err = engine.Wake(context.Background(), leadTestSession(), Options{SandboxEnabled: true})
	require.NoError(t, err)
	require.Len(t, sink.entries, 2, "the upload (a propose-class write) and the publish are audited; the file tools are not")
	require.Equal(t, "upload_workspace_file", sink.entries[0].Tool)
	require.Equal(t, "publish_report", sink.entries[1].Tool)
}

// The publish tool requires a non-empty text file and a lead session.
func TestPublishReportRejectsEmptyContent(t *testing.T) {
	t.Parallel()

	engine, _ := newWorkspaceEngine(t, nil)
	control := &wakeControl{}
	require.ErrorContains(t, engine.publishReport(context.Background(), leadTestSession(), nil, nil, control), "not readable")
	require.False(t, control.publishedReport)
}

// An empty file is a draft the agent has not written yet, not a report; the
// publish tool says so instead of delivering an empty message.
func TestPublishReportRejectsEmptyFile(t *testing.T) {
	t.Parallel()

	engine, _ := newWorkspaceEngine(t, nil)
	session := leadTestSession()
	workspace, err := engine.workspaceFor(session)
	require.NoError(t, err)
	_, err = workspace.Write(context.Background(), "draft.md", nil)
	require.NoError(t, err)

	_, err = engine.executePublishReport(context.Background(), session, `{"path":"draft.md"}`, &wakeControl{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "is empty")
}

// The publish cap is exact: the maximum size is delivered, one byte more is
// refused, and a whitespace-only file is not a report.
func TestPublishReportBoundaries(t *testing.T) {
	t.Parallel()

	engine, _ := newWorkspaceEngine(t, nil)
	session := leadTestSession()
	workspace, err := engine.workspaceFor(session)
	require.NoError(t, err)

	exact := bytes.Repeat([]byte("a"), agentsandbox.MaxPublishBytes)
	_, err = workspace.Write(context.Background(), "exact.md", exact)
	require.NoError(t, err)
	control := &wakeControl{}
	_, err = engine.executePublishReport(context.Background(), session, `{"path":"exact.md"}`, control)
	require.NoError(t, err)
	require.NotNil(t, control.report)
	require.Equal(t, int64(agentsandbox.MaxPublishBytes), control.report.SizeBytes)

	// A file over the publish cap can exist: a single write is capped, but an edit
	// may grow a file up to the read ceiling. Publishing it must answer the cap and
	// a next step instead of the shared "too large for this tool" wording.
	overContent := append([]byte("MARK"), bytes.Repeat([]byte("a"), agentsandbox.MaxPublishBytes-4)...)
	_, err = workspace.Write(context.Background(), "over.md", overContent)
	require.NoError(t, err)
	_, err = workspace.Edit(context.Background(), "over.md", "MARK", "MARKXXXX", false)
	require.NoError(t, err)
	_, err = engine.executePublishReport(context.Background(), session, `{"path":"over.md"}`, &wakeControl{})
	require.ErrorContains(t, err, humanBytes(int64(agentsandbox.MaxPublishBytes)))
	require.ErrorContains(t, err, "report limit")

	_, err = workspace.Write(context.Background(), "blank.md", []byte(" \n\t"))
	require.NoError(t, err)
	blankControl := &wakeControl{}
	_, err = engine.executePublishReport(context.Background(), session, `{"path":"blank.md"}`, blankControl)
	require.ErrorContains(t, err, "empty")
	require.Nil(t, blankControl.report)
}

// Workspace tools are not available to a target session even if a declaration
// slipped into its schema: the manager resolves a lead workspace only.
func TestWorkspaceToolsRefuseTargetSessions(t *testing.T) {
	t.Parallel()

	engine, _ := newWorkspaceEngine(t, nil)
	_, err := engine.workspaceList(context.Background(), testSession(), `{}`)
	require.Error(t, err)
	require.Contains(t, err.Error(), "owner conversation")
}

// The tool result of a failed read is a model-facing message that names the
// problem and what to do, not a raw sandbox error.
func TestWorkspaceErrorsAreModelFacing(t *testing.T) {
	t.Parallel()

	engine, _ := newWorkspaceEngine(t, nil)
	_, err := engine.workspaceRead(context.Background(), leadTestSession(), `{"path":"missing.md"}`)
	require.Error(t, err)
	require.Contains(t, err.Error(), "was not found")
	require.False(t, strings.Contains(err.Error(), "agentsandbox"), "the raw sandbox package must not leak into the model message")
}

// writeWorkspaceTestFile is the file setup the upload tests need.
func writeWorkspaceTestFile(t *testing.T, engine *Engine, session *store.QualityAgentSessionMessage, path, content string) {
	t.Helper()
	workspace, err := engine.workspaceFor(session)
	require.NoError(t, err)
	_, err = workspace.Write(context.Background(), path, []byte(content))
	require.NoError(t, err)
}

// uploadWorkspaceTestFile uploads one workspace file and returns the parsed tool
// result.
func uploadWorkspaceTestFile(t *testing.T, engine *Engine, session *store.QualityAgentSessionMessage, control *wakeControl, workspacePath string) uploadedFileResult {
	t.Helper()
	result, err := engine.uploadWorkspaceFile(context.Background(), session,
		fmt.Sprintf(`{"path":%q}`, workspacePath), control)
	require.NoError(t, err)
	var payload uploadedFileResult
	require.NoError(t, json.Unmarshal([]byte(result), &payload))
	return payload
}

// fileTestControl is a wake control with the server default file quota.
func fileTestControl() *wakeControl {
	return &wakeControl{wake: 2, fileLimits: dataquality.DefaultAgentFileLimits()}
}

// ownerMessages lists the owner-visible assistant rows of a transcript.
func ownerMessages(messages []*store.QualityAgentTranscriptMessage) []*store.QualityAgentTranscriptMessage {
	owner := make([]*store.QualityAgentTranscriptMessage, 0)
	for _, message := range messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT &&
			message.Audience == storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER {
			owner = append(owner, message)
		}
	}
	return owner
}

// The upload result carries the id the model must attach and the metadata the owner
// will see; the bytes are durably stored and the row is READY.
func TestUploadReturnsFileIDAndSize(t *testing.T) {
	t.Parallel()

	engine, stores, blobs := newWorkspaceFileEngine(t, nil)
	session := fileTestSession()
	content := "a,b\n1,2\n"
	writeWorkspaceTestFile(t, engine, session, "results.csv", content)

	control := fileTestControl()
	payload := uploadWorkspaceTestFile(t, engine, session, control, "results.csv")

	require.Len(t, stores.files, 1)
	row := stores.files[0]
	require.Equal(t, common.FormatQualityAgentFile("ws", row.ResourceID), payload.File)
	require.Equal(t, "results.csv", payload.DisplayName)
	require.Equal(t, "text/csv", payload.ContentType)
	require.Equal(t, int64(len(content)), payload.SizeBytes)
	require.NotNil(t, row.ReadyAt)
	stored, err := blobs.Get(context.Background(), row.BlobKey)
	require.NoError(t, err)
	require.Equal(t, []byte(content), stored)
	require.Equal(t, 1, control.uploads)
}

// A repeat call in the same wake, for the same path and unchanged bytes, returns the
// same file instead of writing a second row or a second copy.
func TestUploadIsIdempotentWithinAWake(t *testing.T) {
	t.Parallel()

	engine, stores, _ := newWorkspaceFileEngine(t, nil)
	session := fileTestSession()
	writeWorkspaceTestFile(t, engine, session, "results.csv", "a,b\n1,2\n")

	control := fileTestControl()
	first := uploadWorkspaceTestFile(t, engine, session, control, "results.csv")
	second := uploadWorkspaceTestFile(t, engine, session, control, "results.csv")

	require.Equal(t, first, second)
	require.Len(t, stores.files, 1)
	require.Equal(t, 1, control.uploads, "a retried upload is not a second file")
}

func TestUploadPerWakeCap(t *testing.T) {
	t.Parallel()

	engine, stores, _ := newWorkspaceFileEngine(t, nil)
	session := fileTestSession()
	writeWorkspaceTestFile(t, engine, session, "a.md", "a")
	writeWorkspaceTestFile(t, engine, session, "b.md", "b")

	limits := dataquality.DefaultAgentFileLimits()
	limits.MaxUploadsPerWake = 1
	control := &wakeControl{wake: 2, fileLimits: limits}
	uploadWorkspaceTestFile(t, engine, session, control, "a.md")

	_, err := engine.uploadWorkspaceFile(context.Background(), session, `{"path":"b.md"}`, control)
	var toolErr *tool.Error
	require.ErrorAs(t, err, &toolErr)
	require.Equal(t, tool.CodeInvalidArgument, toolErr.Code)
	require.Contains(t, err.Error(), "this wake already uploaded its maximum number of files (1)")
	require.Len(t, stores.files, 1)
}

// A retried upload is resolved before the quotas: after the first call spent the last
// file of the day, the retry must return the row it already wrote, not be refused
// because the retry itself would add nothing to the budget.
func TestUploadRetryIsNotRefusedByASpentQuota(t *testing.T) {
	t.Parallel()

	engine, stores, _ := newWorkspaceFileEngine(t, nil)
	session := fileTestSession()
	writeWorkspaceTestFile(t, engine, session, "results.csv", "a,b\n1,2\n")

	limits := dataquality.DefaultAgentFileLimits()
	limits.MaxUploadsPerWake = 1
	limits.DailyFiles = 1
	control := &wakeControl{wake: 2, fileLimits: limits}
	first := uploadWorkspaceTestFile(t, engine, session, control, "results.csv")
	require.Equal(t, 1, control.uploads)
	require.Equal(t, int64(1), countFileRows(stores))

	// The retry runs in a fresh control for the same wake, exactly like a wake the
	// engine restarted after a crash: its counters are zero, the budget is spent.
	retryControl := &wakeControl{wake: 2, fileLimits: limits}
	retried := uploadWorkspaceTestFile(t, engine, session, retryControl, "results.csv")

	require.Equal(t, first.File, retried.File)
	require.Equal(t, int64(1), countFileRows(stores), "the retry wrote no second row")
	require.Equal(t, 0, retryControl.uploads, "returning an existing file charges no upload")
}

func countFileRows(stores *fakeStore) int64 {
	return int64(len(stores.files))
}

// The rolling-day budget refuses the upload with an actionable message instead of
// letting the model retry a call that cannot succeed.
func TestUploadDailyQuotaRefusesWithResourceExhausted(t *testing.T) {
	t.Parallel()

	countLimits := dataquality.DefaultAgentFileLimits()
	countLimits.DailyFiles = 1
	byteLimits := dataquality.DefaultAgentFileLimits()
	byteLimits.DailyBytes = 10

	for _, testCase := range []struct {
		label      string
		limits     dataquality.AgentFileLimits
		priorBytes int64
	}{
		{label: "daily file count", limits: countLimits, priorBytes: 0},
		{label: "daily byte budget", limits: byteLimits, priorBytes: 6},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			t.Parallel()
			engine, stores, _ := newWorkspaceFileEngine(t, nil)
			session := fileTestSession()
			writeWorkspaceTestFile(t, engine, session, "data.csv", "0123456789")

			stores.files = append(stores.files, &store.QualityAgentFile{
				ID: 1, ResourceID: "prior", AgentID: session.AgentID, SessionID: session.ID,
				SizeBytes: testCase.priorBytes, CreatedAt: time.Now().UTC(),
			})
			stores.nextFileID = 1

			control := &wakeControl{wake: 2, fileLimits: testCase.limits}
			_, err := engine.uploadWorkspaceFile(context.Background(), session, `{"path":"data.csv"}`, control)
			var toolErr *tool.Error
			require.ErrorAs(t, err, &toolErr)
			require.Equal(t, tool.CodeResourceExhausted, toolErr.Code)
			require.Contains(t, err.Error(), "daily upload budget is spent")
			require.Contains(t, err.Error(), "deliver files uploaded earlier")
			require.Len(t, stores.files, 1, "a refused upload writes no file row")
		})
	}
}

// Uploading stores the bytes but shows the owner nothing; only attaching the id to
// an owner-visible message delivers the file.
func TestWorkspaceUploadIsNotOwnerVisibleUntilAttached(t *testing.T) {
	t.Parallel()

	engine, stores, _ := newWorkspaceFileEngine(t, nil)
	session := fileTestSession()
	writeWorkspaceTestFile(t, engine, session, "results.csv", "a,b\n1,2\n")

	control := fileTestControl()
	payload := uploadWorkspaceTestFile(t, engine, session, control, "results.csv")
	require.Empty(t, ownerMessages(stores.messages), "an upload alone shows the owner nothing")

	_, err := engine.replyOwner(context.Background(), session,
		fmt.Sprintf(`{"files":[%q]}`, payload.File), control)
	require.NoError(t, err)

	owner := ownerMessages(stores.messages)
	require.Len(t, owner, 1)
	require.Empty(t, owner[0].Content, "a files-only message carries no prose")
	require.Len(t, owner[0].Attachments, 1)
	require.Equal(t, stores.files[0].ID, owner[0].Attachments[0].ID)
}

// reply_owner accepts a files-only delivery; a call with neither prose nor files is
// still refused.
func TestReplyOwnerAcceptsFilesOnly(t *testing.T) {
	t.Parallel()

	engine, stores, _ := newWorkspaceFileEngine(t, nil)
	session := fileTestSession()
	control := fileTestControl()

	_, err := engine.replyOwner(context.Background(), session, `{}`, control)
	require.ErrorContains(t, err, "message or at least one attached file")

	writeWorkspaceTestFile(t, engine, session, "results.csv", "a,b\n1,2\n")
	payload := uploadWorkspaceTestFile(t, engine, session, control, "results.csv")
	result, err := engine.replyOwner(context.Background(), session,
		fmt.Sprintf(`{"message":"","files":[%q]}`, payload.File), control)
	require.NoError(t, err)
	var delivered map[string]any
	require.NoError(t, json.Unmarshal([]byte(result), &delivered))
	require.Equal(t, true, delivered["delivered"])
	require.Equal(t, float64(1), delivered["files"])
	require.Len(t, ownerMessages(stores.messages), 1)
}

// The idempotency key folds the attached file ids in: a retry with the same files
// finds the row it wrote, while the same prose with another file is a new delivery.
// A different delivery in the same wake is refused, because one wake is one owner
// message; the next wake may deliver it.
func TestReplyOwnerIdempotencyIncludesFiles(t *testing.T) {
	t.Parallel()

	engine, stores, _ := newWorkspaceFileEngine(t, nil)
	session := fileTestSession()
	control := fileTestControl()
	writeWorkspaceTestFile(t, engine, session, "a.csv", "a")
	writeWorkspaceTestFile(t, engine, session, "b.csv", "b")
	first := uploadWorkspaceTestFile(t, engine, session, control, "a.csv")
	second := uploadWorkspaceTestFile(t, engine, session, control, "b.csv")

	deliver := func(file string, wakeControl *wakeControl) error {
		_, err := engine.replyOwner(context.Background(), session,
			fmt.Sprintf(`{"message":"here","files":[%q]}`, file), wakeControl)
		return err
	}
	require.NoError(t, deliver(first.File, control))
	require.NoError(t, deliver(first.File, control))
	require.Len(t, ownerMessages(stores.messages), 1, "a retried delivery is not a second message")

	require.ErrorContains(t, deliver(second.File, control), "one owner message")

	nextWake := fileTestControl()
	require.NoError(t, deliver(second.File, nextWake))
	owner := ownerMessages(stores.messages)
	require.Len(t, owner, 2, "another file is a different delivery")
	require.NotEqual(t, owner[0].IdempotencyKey, owner[1].IdempotencyKey)
	require.Equal(t, first.File, common.FormatQualityAgentFile("ws", owner[0].Attachments[0].ResourceID))
	require.Equal(t, second.File, common.FormatQualityAgentFile("ws", owner[1].Attachments[0].ResourceID))
}

// One owner message carries at most the workspace's attachment bound; the refusal
// names the limit instead of silently dropping files.
func TestReplyOwnerAttachmentCap(t *testing.T) {
	t.Parallel()

	engine, stores, _ := newWorkspaceFileEngine(t, nil)
	session := fileTestSession()
	limits := dataquality.DefaultAgentFileLimits()
	limits.MaxUploadsPerWake = limits.MaxAttachmentsPerMessage + 1
	control := &wakeControl{wake: 2, fileLimits: limits}
	addresses := make([]string, 0, limits.MaxAttachmentsPerMessage+1)
	for index := 0; index <= limits.MaxAttachmentsPerMessage; index++ {
		name := fmt.Sprintf("file%d.csv", index)
		writeWorkspaceTestFile(t, engine, session, name, name)
		addresses = append(addresses, fmt.Sprintf("%q", uploadWorkspaceTestFile(t, engine, session, control, name).File))
	}

	_, err := engine.replyOwner(context.Background(), session,
		fmt.Sprintf(`{"message":"all of them","files":[%s]}`, strings.Join(addresses, ",")), control)
	var toolErr *tool.Error
	require.ErrorAs(t, err, &toolErr)
	require.Equal(t, tool.CodeInvalidArgument, toolErr.Code)
	require.Contains(t, err.Error(), fmt.Sprintf("attach at most %d files per message", limits.MaxAttachmentsPerMessage))
	require.Empty(t, ownerMessages(stores.messages))
}

// publish_report carries the uploaded data files on the OWNER report row the engine
// writes when the tool result arrives.
func TestPublishReportCarriesAttachments(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.agent = capabilityTestAgent(agentcapability.Workspace)
	session := fileTestSession()
	manager := newTestSandbox(t)
	fileStore, _ := newTestFileStore()

	engine := newFileEngineOverStoreWith(t, stores, []scriptedTurn{
		{content: "drafting", toolCalls: []llm.ToolCall{
			toolCall("call_1", "write_workspace_file", `{"path":"report.md","content":"# Report\n- one fact"}`),
			toolCall("call_2", "write_workspace_file", `{"path":"results.csv","content":"a,b\n1,2\n"}`),
		}},
		{content: "uploading", toolCalls: []llm.ToolCall{
			toolCall("call_3", "upload_workspace_file", `{"path":"results.csv","name":"monthly results.csv"}`),
		}},
		{content: "done"},
	}, manager, fileStore)
	_, err := engine.Wake(context.Background(), session, Options{SandboxEnabled: true})
	require.NoError(t, err)
	require.Len(t, stores.files, 1)
	file := stores.files[0]
	require.Empty(t, ownerMessages(stores.messages), "the uploaded file alone is not delivered")

	address := common.FormatQualityAgentFile("ws", file.ResourceID)
	engine = newFileEngineOverStoreWith(t, stores, []scriptedTurn{
		{content: "publishing", toolCalls: []llm.ToolCall{
			toolCall("call_4", "publish_report", fmt.Sprintf(`{"path":"report.md","files":[%q]}`, address)),
		}},
		{content: "done"},
	}, manager, fileStore)
	_, err = engine.Wake(context.Background(), session, Options{SandboxEnabled: true})
	require.NoError(t, err)

	owner := ownerMessages(stores.messages)
	require.Len(t, owner, 1)
	require.Equal(t, storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT, owner[0].Intent)
	require.Empty(t, owner[0].Content, "the report body lives in the artifact, not the message")
	require.Len(t, owner[0].Reports, 1)
	require.Len(t, owner[0].Attachments, 1)
	require.Equal(t, file.ID, owner[0].Attachments[0].ID)

	var publishResult string
	for _, message := range stores.messages {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL && message.ToolName == "publish_report" {
			publishResult = message.Content
		}
	}
	require.Contains(t, publishResult, "with 1 attached file")
}

// A delivery refuses a file uploaded in another conversation and a file whose bytes
// are not durably stored yet, with a message that says what to do.
func TestPublishReportRefusesForeignFile(t *testing.T) {
	t.Parallel()

	readyAt := time.Now().UTC()
	for _, testCase := range []struct {
		label   string
		session int64
		readyAt *time.Time
		want    string
	}{
		{label: "foreign session", session: 2, readyAt: &readyAt,
			want: "upload the file first with upload_workspace_file"},
		{label: "not ready", session: 1, readyAt: nil,
			want: "still being stored"},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			t.Parallel()
			engine, stores, _ := newWorkspaceFileEngine(t, nil)
			session := fileTestSession()
			writeWorkspaceTestFile(t, engine, session, "report.md", "# Report")
			stores.files = append(stores.files, &store.QualityAgentFile{
				ID: 9, ResourceID: "file9", SessionID: testCase.session, ReadyAt: testCase.readyAt,
			})

			control := fileTestControl()
			_, err := engine.executePublishReport(context.Background(), session,
				fmt.Sprintf(`{"path":"report.md","files":[%q]}`, common.FormatQualityAgentFile("ws", "file9")), control)
			require.ErrorContains(t, err, testCase.want)
			require.Nil(t, control.report, "a refused delivery stores no report")
		})
	}
}

// The upload tool follows the sandbox switch and the file-store wiring: the schema
// must never claim an upload the wake cannot run.
func TestUploadToolSetFollowsTheSandboxSwitch(t *testing.T) {
	t.Parallel()

	agent := capabilityTestAgent(agentcapability.Workspace)
	stores := newFakeStore()
	stores.agent = agent
	manager, err := agentsandbox.NewManager(agentsandbox.Config{Root: filepath.Join(t.TempDir(), "root")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = manager.Shutdown(context.Background()) })
	engine := NewModelEngine(stores, scriptedChat(nil), resolveToModel, nil)
	session := leadTestSession()

	withoutSandbox, err := engine.toolSet(session, agent, &wakeControl{}, Options{SandboxEnabled: true})
	require.NoError(t, err)
	require.NotContains(t, withoutSandbox.Names(), "upload_workspace_file")

	engine.SetSandbox(manager)
	withoutFileStore, err := engine.toolSet(session, agent, &wakeControl{}, Options{SandboxEnabled: true})
	require.NoError(t, err)
	require.NotContains(t, withoutFileStore.Names(), "upload_workspace_file",
		"the upload tool needs the byte backend")

	fileStore, _ := newTestFileStore()
	engine.SetFileStore(fileStore)
	on, err := engine.toolSet(session, agent, &wakeControl{}, Options{SandboxEnabled: true})
	require.NoError(t, err)
	require.Contains(t, on.Names(), "upload_workspace_file")
	require.Contains(t, on.Names(), "publish_report")

	off, err := engine.toolSet(session, agent, &wakeControl{}, Options{})
	require.NoError(t, err)
	require.NotContains(t, off.Names(), "upload_workspace_file", "the switch still gates the upload")
}
