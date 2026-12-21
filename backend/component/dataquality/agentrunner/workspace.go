package agentrunner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"log/slog"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/agent"
	"github.com/Ranxy/metaxisdata/backend/component/agent/tool"
	"github.com/Ranxy/metaxisdata/backend/component/agentsandbox"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentcapability"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	reportcomponent "github.com/Ranxy/metaxisdata/backend/component/report"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The workspace tools let the owner conversation draft a report in a private
// sandbox workspace and publish the finished file. They are product-only and
// scoped by the session's ownership (AuthzInternal): they never read or write
// workspace business state, and the sandbox manager confines every path to the
// session workspace.
const (
	// workspaceResultBytes bounds a listing, search or mutation result.
	workspaceResultBytes = 8 << 10
	// workspaceReadResultBytes bounds one file window returned by the sandbox. The
	// rendered envelope adds line numbers and a footer, so the tool's model-visible
	// budget is larger: a pipeline truncation would cut the footer that tells the
	// model how to read on.
	workspaceReadResultBytes = 64 << 10
	// workspaceReadEnvelopeBytes is workspaceReadResultBytes plus room for line
	// numbers (up to MaxReadLines) and the continuation footer.
	workspaceReadEnvelopeBytes = workspaceReadResultBytes + 16<<10
	// workspaceToolTimeout bounds one filesystem tool call. The files involved are
	// capped by the workspace limits, so a call that exceeds this is stuck, not big.
	workspaceToolTimeout = 15 * time.Second
)

// workspaceProfile is the workspace capability: file tools and report publishing
// for the owner conversation. Target sessions get no workspace; their job is to
// report to the lead, not to write prose.
func workspaceProfile() capabilityProfile {
	return capabilityProfile{
		ID: agentcapability.Workspace,
		Prompt: func(spec *Spec) []agent.PromptSection {
			if spec == nil || spec.Name != conversationProduct.Name {
				return nil
			}
			return []agent.PromptSection{{Name: "capability-workspace", Text: strings.Join([]string{
				"Workspace and reports:",
				"- You have a private workspace for this conversation. Draft long reports there instead of writing them in one message: write a first draft, then improve it with edits.",
				"- Paths are relative to the workspace root. Use list_workspace_files, read_workspace_file, write_workspace_file, edit_workspace_file and search_workspace_files. Read a file before editing it.",
				"- Do not put a number or a fact in the report that you did not read from a tool result. Check the draft against the tool results before publishing.",
				"- Publish only the final report with publish_report, and attach the data files that belong with it via its files parameter. The report card is the report's product delivery, so do not also upload the report file itself as an attachment; when the owner's Feishu direct message is connected, the report is also sent there as a file. The owner reads the published report; do not repeat it in your reply.",
				"- A Markdown report starts with a heading. An HTML report must be a static self-contained document: inline CSS and inline SVG only, no scripts, event handlers, iframes, forms, meta refresh or base tags.",
				"- A report holds at most 256 KiB, and the workspace's daily report quota limits how many reports and bytes you may publish (10 reports and 32 MiB per rolling day unless an administrator changed it). A larger report has to be split across reports or trimmed before publishing; the tool refuses a publish that would exceed the quota.",
				"- The workspace is temporary and may be reset when the server restarts. Anything the owner must keep has to be published before the wake ends.",
				"",
				"Files to the owner:",
				"- upload_workspace_file copies one workspace file into durable storage and returns a file id. Uploading alone shows the owner nothing.",
				"- Attach the ids to the message that should deliver them: reply_owner for a message, publish_report for the data files delivered with the report. A message carries at most the workspace's per-message file limit (5 unless an administrator changed it).",
				"- Upload each file once, in the same wake you deliver it. A file you never attach is discarded after about a day, and its id cannot be recovered.",
				"- A message may carry only files. Give every file a clear display name, and put the explanation in the message when there is one. Attached files also reach the owner's Feishu direct message as file messages when the channel is connected.",
			}, "\n")}}
		},
		Tools: func(spec *Spec) []toolSpec {
			if spec == nil || spec.Name != conversationProduct.Name {
				return nil
			}
			return workspaceToolSpecs()
		},
		// A report is an investigation in prose: the model drafts the file, rereads it
		// and edits it region by region, so the capability buys a monitoring wake's
		// room rather than the handful of turns a question needs. A wake that still
		// runs out continues in the next one; a report is not squeezed into a turn
		// budget it cannot fit, and the draft it already wrote is never lost.
		TurnBonus: 24,
	}
}

// isWorkspaceToolName reports whether a declaration belongs to the workspace
// capability. The wake filters the whole group on the workspace switch.
func isWorkspaceToolName(name string) bool {
	switch name {
	case "list_workspace_files", "read_workspace_file", "write_workspace_file",
		"edit_workspace_file", "search_workspace_files", "upload_workspace_file",
		"publish_report":
		return true
	default:
		return false
	}
}

// workspaceToolSpecs is the workspace capability's tool set. The declarations are
// static so the model-facing schema stays byte-stable while the configuration does
// not change.
func workspaceToolSpecs() []toolSpec {
	return []toolSpec{
		workspaceListSpec(),
		workspaceReadSpec(),
		workspaceWriteSpec(),
		workspaceEditSpec(),
		workspaceSearchSpec(),
		uploadWorkspaceFileSpec(),
		publishReportSpec(),
	}
}

// workspaceReadMeta is the metadata of a read-only workspace tool. The tools only
// touch the session's private workspace, so they are parallel-safe.
func workspaceReadMeta(maxBytes int) tool.Meta {
	return tool.Meta{
		Group:          "agent",
		Scope:          tool.ScopeProductOnly,
		Authz:          tool.AuthzInternal,
		ReadOnly:       true,
		ParallelSafe:   true,
		Timeout:        workspaceToolTimeout,
		MaxResultBytes: maxBytes,
	}
}

// workspaceMutationMeta is the metadata of a workspace tool that changes files.
func workspaceMutationMeta() tool.Meta {
	return tool.Meta{
		Group:          "agent",
		Scope:          tool.ScopeProductOnly,
		Authz:          tool.AuthzInternal,
		Timeout:        workspaceToolTimeout,
		MaxResultBytes: 1 << 10,
	}
}

// publishReportMeta is the metadata of the one publish-class workspace tool. The
// pipeline audits it because it is the only workspace action the owner sees.
func publishReportMeta() tool.Meta {
	meta := workspaceMutationMeta()
	meta.SideEffect = tool.SideEffectPublish
	return meta
}

func workspaceListSpec() toolSpec {
	return toolSpec{
		name:        "list_workspace_files",
		description: "List files and directories in your workspace. Paths are relative to the workspace root; the default lists the root. Use recursive to walk a tree.",
		parameters: map[string]any{"type": "object", "properties": map[string]any{
			"path":      map[string]any{"type": "string", "description": "workspace-relative directory; defaults to the root"},
			"recursive": map[string]any{"type": "boolean", "description": "walk subdirectories; defaults to false"},
		}},
		meta: workspaceReadMeta(workspaceResultBytes),
	}
}

func workspaceReadSpec() toolSpec {
	return toolSpec{
		name:        "read_workspace_file",
		description: "Read a UTF-8 text file from your workspace. Returns numbered lines; a long file returns one window and a footer telling you the offset to continue from.",
		parameters: map[string]any{"type": "object", "properties": map[string]any{
			"path":   map[string]any{"type": "string", "description": "workspace-relative file path"},
			"offset": map[string]any{"type": "integer", "description": "first line to read, 1-based; defaults to 1"},
			"limit":  map[string]any{"type": "integer", "description": "maximum lines to read; defaults to 2000 and is capped at 2000"},
		}, "required": []string{"path"}},
		meta: workspaceReadMeta(workspaceReadEnvelopeBytes),
	}
}

func workspaceWriteSpec() toolSpec {
	return toolSpec{
		name:        "write_workspace_file",
		description: "Create or fully replace a UTF-8 text file in your workspace. Parent directories are created. Use edit_workspace_file for a targeted change to an existing draft.",
		parameters: map[string]any{"type": "object", "properties": map[string]any{
			"path":    map[string]any{"type": "string", "description": "workspace-relative file path"},
			"content": map[string]any{"type": "string", "description": "full UTF-8 text content"},
		}, "required": []string{"path", "content"}},
		meta: workspaceMutationMeta(),
	}
}

func workspaceEditSpec() toolSpec {
	return toolSpec{
		name:        "edit_workspace_file",
		description: "Edit an existing UTF-8 text file in your workspace by replacing literal text. When replace_all is false the old_string must occur exactly once.",
		parameters: map[string]any{"type": "object", "properties": map[string]any{
			"path":        map[string]any{"type": "string", "description": "workspace-relative file path"},
			"old_string":  map[string]any{"type": "string", "description": "literal text to replace"},
			"new_string":  map[string]any{"type": "string", "description": "replacement text; an empty string deletes the match"},
			"replace_all": map[string]any{"type": "boolean", "description": "replace every match; defaults to false"},
		}, "required": []string{"path", "old_string", "new_string"}},
		meta: workspaceMutationMeta(),
	}
}

func workspaceSearchSpec() toolSpec {
	return toolSpec{
		name:        "search_workspace_files",
		description: "Search your workspace text files with a regular expression. Returns file:line matches, at most 100, and skips binary files.",
		parameters: map[string]any{"type": "object", "properties": map[string]any{
			"pattern": map[string]any{"type": "string", "description": "RE2 regular expression"},
			"path":    map[string]any{"type": "string", "description": "workspace-relative directory to search; defaults to the root"},
			"include": map[string]any{"type": "string", "description": "optional base-name glob, such as *.md"},
		}, "required": []string{"pattern"}},
		meta: workspaceReadMeta(workspaceResultBytes),
	}
}

// uploadWorkspaceFileSpec declares the durable-copy tool. It proposes a file row
// rather than changing product state: the bytes are delivered only when a later
// delivery tool attaches the returned id.
func uploadWorkspaceFileSpec() toolSpec {
	meta := workspaceMutationMeta()
	meta.SideEffect = tool.SideEffectPropose
	return toolSpec{
		name:        "upload_workspace_file",
		description: "Copy one workspace file into durable storage and get its file id. Uploading does not show the file to the owner: pass the returned file id in reply_owner or publish_report to deliver it. Upload a file at most once; an id that is never attached is discarded after a day.",
		parameters: map[string]any{"type": "object", "properties": map[string]any{
			"path": map[string]any{"type": "string", "description": "workspace-relative file path"},
			"name": map[string]any{"type": "string", "description": "display name the owner sees; defaults to the file's base name"},
		}, "required": []string{"path"}},
		meta: meta,
	}
}

func publishReportSpec() toolSpec {
	return toolSpec{
		name:        "publish_report",
		description: "Publish the finished report to the owner as a durable report artifact. Reads the workspace file and delivers it as a report card the owner can reopen later; call it once, only when the report is final. The owner reads the report itself, so do not repeat it in your reply.",
		parameters: map[string]any{"type": "object", "properties": map[string]any{
			"path":    map[string]any{"type": "string", "description": "workspace-relative path of the final report"},
			"title":   map[string]any{"type": "string", "description": "optional report title; the first heading or the file name is used when omitted"},
			"summary": map[string]any{"type": "string", "description": "optional one-paragraph summary for the report list and card"},
			"files":   deliverableFilesParameters("File ids returned by upload_workspace_file to deliver with the report as supporting data, in display order; never the report file itself. The workspace's per-message limit applies (5 by default)."),
		}, "required": []string{"path"}},
		meta: publishReportMeta(),
	}
}

// workspaceFor resolves the session's workspace. A conversation session runs on
// its own workspace; the manager rejects an unconfigured deployment and a
// non-lead session.
func (e *Engine) workspaceFor(session *store.QualityAgentSessionMessage) (*agentsandbox.Workspace, error) {
	if e.sandbox == nil {
		return nil, tool.NewError(tool.CodeUnavailable, "the workspace is not available on this deployment")
	}
	if !isLeadSession(session) {
		return nil, tool.NewError(tool.CodePermissionDenied, "the workspace is available only in the owner conversation")
	}
	return e.sandbox.Workspace(session.WorkspaceID, session.AgentID, session.ResourceID)
}

// workspaceError maps a sandbox failure onto the model-facing tool error
// vocabulary. The hint says what the model can do instead, because a bare refusal
// makes it retry the same call.
func workspaceError(err error, path string) error {
	if err == nil {
		return nil
	}
	var toolErr *tool.Error
	if stderrors.As(err, &toolErr) {
		return err
	}
	switch {
	case stderrors.Is(err, agentsandbox.ErrInvalidPath):
		return tool.NewError(tool.CodeInvalidArgument, fmt.Sprintf("cannot access %q: paths are relative to the workspace root and cannot contain '..'", path))
	case stderrors.Is(err, agentsandbox.ErrNotFound):
		return tool.NewError(tool.CodeNotFound, fmt.Sprintf("workspace file %q was not found", path))
	case stderrors.Is(err, agentsandbox.ErrNotDir):
		return tool.NewError(tool.CodeInvalidArgument, fmt.Sprintf("%q is not a directory", path))
	case stderrors.Is(err, agentsandbox.ErrNotFile):
		return tool.NewError(tool.CodeInvalidArgument, fmt.Sprintf("%q is not a regular file", path))
	case stderrors.Is(err, agentsandbox.ErrBinary):
		return tool.NewError(tool.CodeInvalidArgument, fmt.Sprintf("%q is binary or not valid UTF-8; only text files are supported", path))
	case stderrors.Is(err, agentsandbox.ErrTooLarge):
		return tool.NewError(tool.CodeResourceExhausted, fmt.Sprintf("%q is too large for this tool", path))
	case stderrors.Is(err, agentsandbox.ErrQuota):
		quotaErr := tool.NewError(tool.CodeResourceExhausted, fmt.Sprintf("the workspace is full (%d MiB); delete or shrink files before writing", agentsandbox.MaxWorkspaceBytes>>20))
		quotaErr.Hint = "the workspace holds at most 32 MiB and 200 files"
		return quotaErr
	case stderrors.Is(err, agentsandbox.ErrEmpty):
		return tool.NewError(tool.CodeInvalidArgument, fmt.Sprintf("%q is empty; write the report before publishing it", path))
	case stderrors.Is(err, agentsandbox.ErrNoMatch):
		matchErr := tool.NewError(tool.CodeInvalidArgument, fmt.Sprintf("old_string was not found in %q", path))
		matchErr.Hint = "read the file first and use the exact text you saw"
		return matchErr
	case stderrors.Is(err, agentsandbox.ErrAmbiguous):
		ambiguousErr := tool.NewError(tool.CodeInvalidArgument, fmt.Sprintf("old_string occurs more than once in %q", path))
		ambiguousErr.Hint = "use a longer old_string, or set replace_all=true"
		return ambiguousErr
	case stderrors.Is(err, context.DeadlineExceeded):
		return tool.NewError(tool.CodeTimeout, "the workspace operation timed out")
	case stderrors.Is(err, context.Canceled):
		return tool.NewError(tool.CodeUnavailable, "the workspace operation was cancelled")
	default:
		return tool.NewError(tool.CodeInternal, "the workspace operation failed: "+err.Error())
	}
}

// workspaceList lists one workspace directory.
func (e *Engine) workspaceList(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	var input struct {
		Path      string `json:"path"`
		Recursive bool   `json:"recursive"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", tool.NewError(tool.CodeInvalidArgument, "invalid list_workspace_files arguments")
	}
	workspace, err := e.workspaceFor(session)
	if err != nil {
		return "", err
	}
	result, err := workspace.List(ctx, input.Path, input.Recursive)
	if err != nil {
		return "", workspaceError(err, input.Path)
	}
	var builder strings.Builder
	if len(result.Entries) == 0 {
		_, _ = builder.WriteString("The workspace is empty.")
	}
	for _, entry := range result.Entries {
		name := entry.Path
		if entry.IsDir {
			name += "/"
			fmt.Fprintf(&builder, "%s\n", name)
			continue
		}
		fmt.Fprintf(&builder, "%s (%s)\n", name, humanBytes(entry.Size))
	}
	if result.Truncated {
		fmt.Fprintf(&builder, "(listing truncated at %d entries; use path to narrow it)\n", agentsandbox.MaxListEntries)
	}
	return strings.TrimRight(builder.String(), "\n"), nil
}

// workspaceRead returns one numbered-line window of a workspace file.
func (e *Engine) workspaceRead(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	var input struct {
		Path   string `json:"path"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", tool.NewError(tool.CodeInvalidArgument, "invalid read_workspace_file arguments")
	}
	workspace, err := e.workspaceFor(session)
	if err != nil {
		return "", err
	}
	result, err := workspace.Read(ctx, input.Path, input.Offset, input.Limit)
	if err != nil {
		return "", workspaceError(err, input.Path)
	}
	var builder strings.Builder
	_, _ = builder.WriteString("<path>" + result.Path + "</path>\n<type>file</type>\n<content>\n")
	lines := strings.Split(result.Content, "\n")
	for index, line := range lines {
		if result.Content == "" {
			break
		}
		fmt.Fprintf(&builder, "%d: %s\n", result.StartLine+index, line)
	}
	_, _ = builder.WriteString("</content>")
	if result.Truncated || result.EndLine < result.TotalLines {
		fmt.Fprintf(&builder, "\n(Showing lines %d-%d of %d. Use offset=%d to continue.)", result.StartLine, result.EndLine, result.TotalLines, result.EndLine+1)
	}
	if result.LineTruncated {
		fmt.Fprintf(&builder, "\n(Some lines were truncated at %d characters.)", agentsandbox.MaxLineChars)
	}
	return builder.String(), nil
}

// workspaceWrite creates or replaces one workspace file.
func (e *Engine) workspaceWrite(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	var input struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", tool.NewError(tool.CodeInvalidArgument, "invalid write_workspace_file arguments")
	}
	workspace, err := e.workspaceFor(session)
	if err != nil {
		return "", err
	}
	result, err := workspace.Write(ctx, input.Path, []byte(input.Content))
	if err != nil {
		return "", workspaceError(err, input.Path)
	}
	verb := "Updated"
	if result.Created {
		verb = "Created"
	}
	return fmt.Sprintf("%s file %s (%s)", verb, result.Path, humanBytes(int64(result.Bytes))), nil
}

// workspaceEdit applies one literal replacement to a workspace file.
func (e *Engine) workspaceEdit(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	var input struct {
		Path       string `json:"path"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", tool.NewError(tool.CodeInvalidArgument, "invalid edit_workspace_file arguments")
	}
	if input.OldString == "" {
		return "", tool.NewError(tool.CodeInvalidArgument, "old_string must not be empty")
	}
	if input.OldString == input.NewString {
		return "", tool.NewError(tool.CodeInvalidArgument, "old_string and new_string must differ")
	}
	workspace, err := e.workspaceFor(session)
	if err != nil {
		return "", err
	}
	result, err := workspace.Edit(ctx, input.Path, input.OldString, input.NewString, input.ReplaceAll)
	if err != nil {
		return "", workspaceError(err, input.Path)
	}
	return fmt.Sprintf("The file %s has been updated (%s).", result.Path, humanBytes(int64(result.Bytes))), nil
}

// workspaceSearch greps the workspace.
func (e *Engine) workspaceSearch(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	var input struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
		Include string `json:"include"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", tool.NewError(tool.CodeInvalidArgument, "invalid search_workspace_files arguments")
	}
	if strings.TrimSpace(input.Pattern) == "" {
		return "", tool.NewError(tool.CodeInvalidArgument, "pattern must not be empty")
	}
	workspace, err := e.workspaceFor(session)
	if err != nil {
		return "", err
	}
	result, err := workspace.Search(ctx, input.Pattern, input.Path, input.Include)
	if err != nil {
		return "", workspaceError(err, input.Path)
	}
	if len(result.Matches) == 0 {
		return "No matches.", nil
	}
	var builder strings.Builder
	for _, match := range result.Matches {
		fmt.Fprintf(&builder, "%s:%d: %s\n", match.Path, match.Line, match.Text)
	}
	if result.Truncated {
		fmt.Fprintf(&builder, "(stopped at %d matches; narrow the pattern or path)\n", agentsandbox.MaxSearchMatches)
	}
	return strings.TrimRight(builder.String(), "\n"), nil
}

// uploadWorkspaceFile copies one workspace file into durable storage. The metadata
// row is written first, so a crash leaves a PENDING row the reclaimer can find, never
// an unreferenced blob nothing points at. It returns the file's resource id, which
// the delivery tools attach; uploading alone never shows the owner anything.
func (e *Engine) uploadWorkspaceFile(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string, control *wakeControl) (string, error) {
	var input struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", tool.NewError(tool.CodeInvalidArgument, "invalid upload_workspace_file arguments")
	}
	if strings.TrimSpace(input.Path) == "" {
		return "", tool.NewError(tool.CodeInvalidArgument, "upload_workspace_file needs a workspace path")
	}
	if e.fileStore == nil {
		return "", tool.NewError(tool.CodeUnavailable, "file uploads are not available on this deployment")
	}
	// Resolve the one configured backend before anything is written: a deployment
	// whose registry does not name the backend every row uses must fail before a
	// PENDING row exists, not after.
	backend, backendErr := e.fileStore.For(filestore.BackendPostgres)
	if backendErr != nil {
		slog.Error("Failed to resolve the file storage backend for an upload", log.WithError(backendErr))
		return "", tool.NewError(tool.CodeUnavailable, "file uploads are not available on this deployment")
	}
	workspace, err := e.workspaceFor(session)
	if err != nil {
		return "", err
	}
	data, err := workspace.ReadForUpload(ctx, input.Path)
	if err != nil {
		return "", uploadReadError(err, input.Path)
	}
	limits := control.agentFileLimits()
	maxBytes := min(limits.MaxBytes, int64(agentsandbox.MaxUploadBytes))
	if int64(len(data)) > maxBytes {
		tooLargeErr := tool.NewError(tool.CodeResourceExhausted,
			fmt.Sprintf("the file is %s; this workspace allows at most %s per upload", humanBytes(int64(len(data))), humanBytes(maxBytes)))
		tooLargeErr.Hint = "split the data into smaller files and upload each one"
		return "", tooLargeErr
	}
	wake := session.WakeCount + 1
	uploads := 0
	if control != nil {
		uploads = control.uploads
		wake = control.wake
	}
	// The retry key is computed before the quota checks: a retried call must finish
	// or return the row it already wrote, never be refused because the retry itself
	// would add nothing to the budget.
	sum := sha256.Sum256(data)
	key := fmt.Sprintf("upload:%d:%s:%x", wake, uploadIdempotencyPath(input.Path), sum)
	existing, findErr := e.store.GetQualityAgentFileBySessionKey(ctx, session.ID, key)
	if findErr != nil {
		slog.Error("Failed to read the quality agent file upload key",
			slog.Int64("sessionID", session.ID), log.WithError(findErr))
		return "", tool.NewError(tool.CodeInternal, "the upload could not be recorded; try the upload again")
	}
	if existing != nil {
		return e.finishQualityAgentFileUpload(ctx, session, existing, backend, data, control)
	}
	if uploads >= limits.MaxUploadsPerWake {
		slog.Warn("Refused a quality agent file upload: per-wake cap reached",
			slog.Int64("sessionID", session.ID), slog.Int("limit", limits.MaxUploadsPerWake))
		limitErr := tool.NewError(tool.CodeInvalidArgument,
			fmt.Sprintf("this wake already uploaded its maximum number of files (%d)", limits.MaxUploadsPerWake))
		limitErr.Hint = "deliver the files you already uploaded and upload the rest in a later wake"
		return "", limitErr
	}
	count, bytes, err := e.store.CountQualityAgentFilesSince(ctx, session.AgentID, e.now().Add(-24*time.Hour))
	if err != nil {
		return "", tool.NewError(tool.CodeInternal, "the daily upload budget could not be checked; try the upload again")
	}
	if count >= int64(limits.DailyFiles) || bytes+int64(len(data)) > limits.DailyBytes {
		slog.Warn("Refused a quality agent file upload: daily budget spent",
			slog.Int64("agentID", session.AgentID), slog.Int64("filesToday", count),
			slog.Int64("bytesToday", bytes), slog.Int("fileLimit", limits.DailyFiles), slog.Int64("byteLimit", limits.DailyBytes))
		quotaErr := tool.NewError(tool.CodeResourceExhausted,
			"the daily upload budget is spent; it resets tomorrow and you can still deliver files uploaded earlier")
		quotaErr.Hint = fmt.Sprintf("this agent uploaded %d of %d files (%s of %s) in the last day",
			count, limits.DailyFiles, humanBytes(bytes), humanBytes(limits.DailyBytes))
		return "", quotaErr
	}
	displayName := strings.TrimSpace(input.Name)
	if displayName == "" {
		displayName = path.Base(filepath.ToSlash(input.Path))
	}
	displayName = sanitizeDisplayName(displayName)
	row, err := e.store.CreateQualityAgentFile(ctx, &store.CreateQualityAgentFileInput{
		WorkspaceID:    session.WorkspaceID,
		AgentID:        session.AgentID,
		SessionID:      session.ID,
		DisplayName:    displayName,
		ContentType:    deriveContentType(displayName, input.Path, data),
		SizeBytes:      int64(len(data)),
		SHA256:         sum[:],
		BlobStore:      filestore.BackendPostgres,
		IdempotencyKey: key,
	})
	if err != nil {
		slog.Error("Failed to record a quality agent file upload",
			slog.Int64("sessionID", session.ID), log.WithError(err))
		return "", tool.NewError(tool.CodeInternal, "the upload could not be recorded; try the upload again")
	}
	return e.finishQualityAgentFileUpload(ctx, session, row, backend, data, control)
}

// finishQualityAgentFileUpload stores the bytes of a row that is not READY yet and
// returns the model-facing result. A row that is already READY is returned as is: a
// retried upload must not copy the bytes twice or charge the budget twice.
func (e *Engine) finishQualityAgentFileUpload(ctx context.Context, session *store.QualityAgentSessionMessage, row *store.QualityAgentFile, backend filestore.Store, data []byte, control *wakeControl) (string, error) {
	if row.ReadyAt == nil {
		if putErr := backend.Put(ctx, row.BlobKey, data); putErr != nil {
			slog.Error("Failed to store a quality agent file's bytes",
				slog.Int64("fileID", row.ID), log.WithError(putErr))
			return "", tool.NewError(tool.CodeUnavailable, "the file could not be stored; try the upload again")
		}
		if readyErr := e.store.MarkQualityAgentFileReady(ctx, row.ID, e.now()); readyErr != nil {
			slog.Error("Failed to mark a quality agent file ready",
				slog.Int64("fileID", row.ID), log.WithError(readyErr))
			return "", tool.NewError(tool.CodeInternal, "the upload could not be finalized; try the upload again")
		}
		if control != nil {
			control.uploads++
		}
	}
	return marshalJSON(uploadedFileResultOf(session, row))
}

// uploadIdempotencyPath normalizes a workspace path for the upload retry key, so
// "./a.csv" and "a.csv" are the same upload. The workspace read has already accepted
// the path, so cleaning cannot change which file was read.
func uploadIdempotencyPath(workspacePath string) string {
	cleaned := path.Clean("/" + strings.ReplaceAll(strings.TrimSpace(workspacePath), "\\", "/"))
	return strings.TrimPrefix(cleaned, "/")
}

// uploadReadError maps a workspace read for upload onto a model-facing error whose
// wording names what to do. Publishing has its own sentences, so the shared
// workspaceError would tell the model to write the report instead of the file.
func uploadReadError(err error, workspacePath string) error {
	switch {
	case stderrors.Is(err, agentsandbox.ErrEmpty):
		return tool.NewError(tool.CodeInvalidArgument,
			fmt.Sprintf("%q is empty; write content to it before uploading", workspacePath))
	case stderrors.Is(err, agentsandbox.ErrTooLarge):
		return tool.NewError(tool.CodeResourceExhausted,
			fmt.Sprintf("%q is larger than the %s upload limit; split it into smaller files", workspacePath, humanBytes(int64(agentsandbox.MaxUploadBytes))))
	default:
		return workspaceError(err, workspacePath)
	}
}

// publishReadError maps a publish read onto a model-facing error whose wording
// names the cap and a next step. A file over the publish cap can exist even
// though one write cannot create it (an edit may grow a file up to the read
// ceiling), so the refusal must not be the shared "too large for this tool".
func publishReadError(err error, workspacePath string) error {
	if stderrors.Is(err, agentsandbox.ErrTooLarge) {
		publishErr := tool.NewError(tool.CodeResourceExhausted,
			fmt.Sprintf("%q is larger than the %s report limit; shorten it before publishing", workspacePath, humanBytes(int64(agentsandbox.MaxPublishBytes))))
		publishErr.Hint = "a report may be at most " + humanBytes(int64(agentsandbox.MaxPublishBytes)) + "; keep the evidence in the draft and publish a shorter summary"
		return publishErr
	}
	return workspaceError(err, workspacePath)
}

// executePublishReport publishes one workspace file to the owner, optionally with
// data files the model uploaded in the same wake.
func (e *Engine) executePublishReport(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string, control *wakeControl) (string, error) {
	var input struct {
		Path    string   `json:"path"`
		Title   string   `json:"title"`
		Summary string   `json:"summary"`
		Files   []string `json:"files"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", tool.NewError(tool.CodeInvalidArgument, "invalid publish_report arguments")
	}
	if control != nil && (control.report != nil || control.publishedReport) {
		return "", tool.NewError(tool.CodeInvalidArgument,
			"a report was already published in this wake; edit the file and publish it in a later wake")
	}
	if e.reports == nil {
		return "", tool.NewError(tool.CodeUnavailable, "report storage is not configured on this deployment")
	}
	workspace, err := e.workspaceFor(session)
	if err != nil {
		return "", err
	}
	content, err := workspace.ReadForPublish(ctx, input.Path)
	if err != nil {
		return "", publishReadError(err, input.Path)
	}
	format, ok := reportcomponent.FormatForExtension(strings.ToLower(filepath.Ext(input.Path)))
	if !ok {
		return "", tool.NewError(tool.CodeInvalidArgument,
			fmt.Sprintf("unsupported report format %q; supported: .md, .html", filepath.Ext(input.Path)))
	}
	files, err := e.resolveDeliverableFiles(ctx, session, control, input.Files)
	if err != nil {
		return "", err
	}
	agent, err := e.store.GetQualityAgentByID(ctx, session.AgentID)
	if err != nil {
		return "", tool.NewError(tool.CodeInternal, "the agent could not be read for this report")
	}
	ownerPrincipalID := int32(0)
	if agent != nil && agent.OwnerPrincipalID != nil {
		ownerPrincipalID = *agent.OwnerPrincipalID
	}
	createdByPrincipalID := int32(0)
	if agent != nil {
		createdByPrincipalID = int32(agent.PrincipalID)
	}
	// The idempotency key hashes the raw file; the stored sha256 is the served
	// bytes. A retried wake therefore finds the artifact it already created even
	// if owner-facing citation normalization changed the stored copy.
	sum := sha256.Sum256(content)
	reportContent := content
	if format.ContentType == "text/markdown" {
		normalized, _ := e.normalizeOwnerText(ctx, session, string(content))
		reportContent = []byte(normalized)
	}
	artifact, _, err := e.reports.Create(ctx, &reportcomponent.CreateInput{
		WorkspaceID:          session.WorkspaceID,
		OwnerPrincipalID:     ownerPrincipalID,
		CreatedByPrincipalID: createdByPrincipalID,
		AgentID:              session.AgentID,
		SessionID:            session.ID,
		Source:               reportcomponent.SourceAgent,
		Title:                input.Title,
		Summary:              input.Summary,
		ContentType:          format.ContentType,
		Content:              reportContent,
		IdempotencyKey:       fmt.Sprintf("report-card:%s:%d:%s", session.ResourceID, session.WakeCount+1, hex.EncodeToString(sum[:])),
		Quota:                reportQuota(control.agentReportLimits()),
	})
	if err != nil {
		return "", reportToolError(err)
	}
	// The engine writes the owner row when this tool's result event arrives:
	// publishing from the tool goroutine would race the engine's transcript
	// writes and could order the card before the tool call it answers.
	if control != nil {
		control.report = artifact
		control.reportFiles = files
	}
	return fmt.Sprintf("Published report %s (%s, %s) as %s; report: workspaces/%s/reports/%s; with %d attached file(s).",
		input.Path, artifact.Title, artifact.ContentType, humanBytes(artifact.SizeBytes),
		session.WorkspaceID, artifact.ResourceID, len(files)), nil
}

// reportToolError maps the report component's application errors onto the
// model-facing tool vocabulary, so an unsupported format or a spent quota reads
// as something the model can act on.
func reportToolError(err error) error {
	if err == nil {
		return nil
	}
	var toolErr *tool.Error
	if stderrors.As(err, &toolErr) {
		return err
	}
	switch common.ErrorCode(err) {
	case common.Invalid:
		return tool.NewError(tool.CodeInvalidArgument, err.Error())
	case common.SizeExceeded:
		return tool.NewError(tool.CodeResourceExhausted, err.Error())
	case common.NotImplemented:
		return tool.NewError(tool.CodeUnavailable, err.Error())
	case common.NotFound:
		return tool.NewError(tool.CodeNotFound, err.Error())
	default:
		return tool.NewError(tool.CodeInternal, "the report could not be stored")
	}
}

// humanBytes renders a compact size for a model-facing result.
func humanBytes(size int64) string {
	switch {
	case size >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(size)/(1<<20))
	case size >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(size)/(1<<10))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

// reportQuota copies the wake's resolved report quota into the component's shape.
func reportQuota(limits dataquality.AgentReportLimits) *reportcomponent.AgentReportQuota {
	return &reportcomponent.AgentReportQuota{DailyCount: limits.DailyCount, DailyBytes: limits.DailyBytes}
}
