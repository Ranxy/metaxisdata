package agentrunner

import (
	"context"

	"github.com/Ranxy/metaxisdata/backend/component/agent/tool"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// maxToolResultBytes bounds one tool result fed back to the model. The context is
// the scarce resource: an oversized result is cut, and the transcript records the
// truncation.
const maxToolResultBytes = 8 << 10

// toolSet binds the mode's declarations to this wake's execution body. The set is
// per wake because a tool body reads the session and its wake state; the
// declarations are shared.
func (e *Engine) toolSet(session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, control *wakeControl, options Options) (*tool.Set, error) {
	specs := toolsFor(specForSession(session), agent)
	registry := tool.NewRegistry()
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		spec := spec
		// The adoption tool is the one capability-granted write. It stays in the schema
		// whenever the capability and adoption configuration are ready, so the tool
		// prefix is stable between wakes and provider prefix caching survives; the
		// execution branch refuses it on any wake that is not answering an owner
		// question, and the audit records the refusal.
		// In the owner lane the adoption tool needs the adoption configuration; the
		// group lane's adopt request is a frozen plan the owner decides, so a
		// pending draft can be requested even while automatic adoption is off.
		if spec.name == "adopt_pending_drafts" && !isCollabSpec(specForSession(session)) && !dataquality.AgentAdoptionReady(agent) {
			continue
		}
		// The workspace tools follow the workspace switch and the manager wiring,
		// not the capability alone: an agent keeps its capability while an
		// administrator turns the sandbox off, and the schema must not claim a
		// workspace the wake cannot open.
		if isWorkspaceToolName(spec.name) && (!options.SandboxEnabled || e.sandbox == nil) {
			continue
		}
		// Uploading also needs the byte backend. The delivery tools stay: attaching
		// a file the model already uploaded needs no backend of its own.
		if spec.name == "upload_workspace_file" && e.fileStore == nil {
			continue
		}
		names = append(names, spec.name)
		err := registry.Register(tool.Tool{
			Name:        spec.name,
			Description: spec.description,
			Parameters:  spec.parameters,
			Meta:        spec.meta,
			Execute: func(ctx context.Context, call tool.Call, _ *tool.Invocation) (tool.Result, error) {
				content, err := e.executeTool(ctx, session, agent, spec.name, string(call.Arguments), control, call.ID)
				if err != nil {
					return tool.Result{}, err
				}
				return tool.Result{Content: content}, nil
			},
		})
		if err != nil {
			return nil, err
		}
	}
	return registry.Resolve(names)
}
