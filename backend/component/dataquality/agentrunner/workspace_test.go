package agentrunner

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/agentsandbox"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentcapability"
	"github.com/Ranxy/metaxisdata/backend/component/llm"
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
	stores := newFakeStore()
	stores.agent = capabilityTestAgent(agentcapability.Workspace)
	manager, err := agentsandbox.NewManager(agentsandbox.Config{Root: filepath.Join(t.TempDir(), "root")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = manager.Shutdown(context.Background()) })
	engine := NewModelEngine(stores, scriptedChat(turns), resolveToModel, nil)
	engine.SetSandbox(manager)
	return engine, stores
}

// The workspace fragment and its tools are composed only for the owner
// conversation, and the prompt follows the workspace switch so it never claims
// tools the wake does not carry.
func TestWorkspaceCompositionFollowsCapabilityProductAndSwitch(t *testing.T) {
	t.Parallel()

	agent := capabilityTestAgent(agentcapability.Workspace)

	require.Contains(t, renderSystemPrompt(conversationProduct, agent, "en-US", true), "Workspace and reports:")
	require.NotContains(t, renderSystemPrompt(conversationProduct, agent, "en-US", false), "Workspace and reports:")

	conversationTools := toolSpecNames(toolsFor(conversationProduct, agent))
	for _, name := range []string{
		"list_workspace_files", "read_workspace_file", "write_workspace_file",
		"edit_workspace_file", "search_workspace_files", "publish_report",
	} {
		require.Contains(t, conversationTools, name)
	}
	require.NotContains(t, toolSpecNames(toolsFor(monitorSpec(), agent)), "publish_report")
	require.NotContains(t, toolSpecNames(toolsFor(triageSpec(), agent)), "publish_report")
	require.NotContains(t, renderSystemPrompt(monitorSpec(), agent, "en-US", true), "Workspace and reports:")

	require.Equal(t, conversationProduct.MaxTurns+8, maxTurnsFor(conversationProduct, agent, true))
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
	require.Equal(t, "# Weekly report\n- one fact", report.Content)
	require.Equal(t, "lead", report.SenderName)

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
func TestWorkspaceWakeAuditsOnlyThePublish(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.agent = capabilityTestAgent(agentcapability.Workspace)
	manager, err := agentsandbox.NewManager(agentsandbox.Config{Root: filepath.Join(t.TempDir(), "root")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = manager.Shutdown(context.Background()) })
	sink := &fakeToolAudit{}
	engine := NewModelEngine(stores, scriptedChat([]scriptedTurn{
		{content: "drafting", toolCalls: []llm.ToolCall{
			toolCall("call_1", "write_workspace_file", `{"path":"draft.md","content":"# Report"}`),
		}},
		{content: "publishing", toolCalls: []llm.ToolCall{
			toolCall("call_2", "publish_report", `{"path":"draft.md"}`),
		}},
		{content: "done"},
	}), resolveToModel, nil, WithToolAudit(sink))
	engine.SetSandbox(manager)

	_, err = engine.Wake(context.Background(), leadTestSession(), Options{SandboxEnabled: true})
	require.NoError(t, err)
	require.Len(t, sink.entries, 1)
	require.Equal(t, "publish_report", sink.entries[0].Tool)
}

// The publish tool requires a non-empty text file and a lead session.
func TestPublishReportRejectsEmptyContent(t *testing.T) {
	t.Parallel()

	engine, _ := newWorkspaceEngine(t, nil)
	control := &wakeControl{}
	require.ErrorContains(t, engine.publishReport(context.Background(), leadTestSession(), nil, control), "empty")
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
	require.Len(t, control.report, agentsandbox.MaxPublishBytes)

	_, err = workspace.Write(context.Background(), "over.md", append(exact, 'a'))
	require.NoError(t, err)
	overControl := &wakeControl{}
	_, err = engine.executePublishReport(context.Background(), session, `{"path":"over.md"}`, overControl)
	require.Error(t, err)
	require.Contains(t, err.Error(), "too large")
	require.Nil(t, overControl.report)

	_, err = workspace.Write(context.Background(), "blank.md", []byte(" \n\t"))
	require.NoError(t, err)
	require.ErrorContains(t, engine.publishReport(context.Background(), session, []byte(" \n\t"), &wakeControl{}), "empty")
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
