package agentrunner

import (
	"context"
	"errors"
	"time"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/llm"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// wakeControl is the state one wake's control tools may change. The engine owns it
// and applies it once after the tool batch, so a tool returns a value instead of
// mutating five out-parameters through pointers.
type wakeControl struct {
	blocked        bool
	blockedCode    string
	blockedWhy     string
	nextWake       *time.Time
	scheduleReason string
	// wake is the wake number, for the adoption audit correlation.
	wake int32
	// turn is the model turn the wake is currently on, so a tool that writes a
	// transcript row of its own (a group reply) attributes it to the right turn.
	turn int32
	// ownerAsked reports that this wake is answering a person's question. The
	// adoption tool is exposed only then: a scheduled or event wake must never
	// adopt on its own.
	ownerAsked bool
	// ownerSpeakers are the verified human speakers whose ASK/CHANNEL rows are
	// pending in this wake. They are resolved at wake start and never rendered
	// with a principal id; whoami reads them.
	ownerSpeakers []ownerSpeaker
	// adoptionUsed reports that the adoption tool ran, so the automatic pass is
	// suppressed for this wake.
	adoptionUsed bool
	// ownerFacing reports that this wake wrote or may write owner-visible prose.
	ownerFacing bool
	// ownerMessageWritten reports that ask_owner, reply_owner or publish_report
	// already wrote the OWNER row, so the final assistant text must stay INTERNAL.
	ownerMessageWritten bool
	// ownerChatWritten reports that this wake already used its one owner chat
	// message (reply_owner or ask_owner). A second write is refused: the owner
	// needs one answer, not a stream of drafts. A cancellation notice and a
	// published report are card state, not chat, and do not spend the slot.
	ownerChatWritten bool
	// ownerChatKey is the idempotency key of the chat message this wake wrote, so
	// a retried delivery of the same message is allowed through while a different
	// one is refused.
	ownerChatKey string
	// deferredOwnerUpdateDue is the instant a quiet-window refusal deferred the wake's
	// publication to. The wake that consumes the deferral without publishing re-arms it
	// for that instant, so an intervening owner question or subagent request does not
	// end the deferral before the window opens.
	deferredOwnerUpdateDue *time.Time
	// report is the durable artifact publish_report created in this wake. The
	// engine writes the OWNER row (and the message/report join) when the tool
	// result event arrives, so the transcript keeps one writer and the report
	// lands after the tool row it answers.
	report *store.ReportMessage
	// publishedReport reports that the engine delivered this wake's report. A
	// second publish in the same wake is refused: the owner needs one answer, not
	// a stream of drafts.
	publishedReport bool
	// reportFiles are the attachments publish_report resolved. The engine writes
	// them with the OWNER row, exactly like report, when the tool result arrives.
	reportFiles []*store.QualityAgentFile
	// uploads counts the files this wake uploaded, for the per-wake cap.
	uploads int
	// fileDelivery reports that this wake may attach generated files to group
	// replies. It follows the workspace's Agent sandbox switch, like the owner
	// conversation's file tools.
	fileDelivery bool
	// toolUsage records the model usage a tool call spent inside itself (the triage
	// drafting call), keyed by tool call id. The engine writes it on the tool's
	// transcript row so the wake's turns and a tool's nested calls share one ledger.
	// A drafting call never joins a parallel-safe batch, so this map needs no lock.
	toolUsage map[string]*llm.Usage
	// beforeModelCall is the wake's workspace monthly token-limit guard. A tool that
	// spends model tokens inside itself (the drafting call) runs it before starting;
	// a refusal stops the wake with token-budget instead of another model call.
	beforeModelCall func(context.Context) error
	// tokenBudgetExhausted records that the guard refused a model call during this
	// wake, so the wake reports token-budget even when the loop ended before another
	// model turn could observe the refusal.
	tokenBudgetExhausted bool
}

// checkModelCall runs the workspace token-limit guard before a tool-internal model
// call and remembers a refusal for the wake outcome.
func (c *wakeControl) checkModelCall(ctx context.Context) error {
	if c == nil || c.beforeModelCall == nil {
		return nil
	}
	if err := c.beforeModelCall(ctx); err != nil {
		if errors.Is(err, dataquality.ErrWorkspaceTokenBudgetExhausted) {
			c.tokenBudgetExhausted = true
		}
		return err
	}
	return nil
}

// recordToolUsage keeps one tool's internal model spend for the transcript row the
// engine writes when the call ends. A call that reported no usage records nothing.
func (c *wakeControl) recordToolUsage(callID string, usage *llm.Usage) {
	if usage == nil {
		return
	}
	if c.toolUsage == nil {
		c.toolUsage = map[string]*llm.Usage{}
	}
	c.toolUsage[callID] = usage
}

// usageForTool returns the model spend one tool call reported; nil means none.
func (c *wakeControl) usageForTool(callID string) *llm.Usage {
	if c == nil || c.toolUsage == nil {
		return nil
	}
	return c.toolUsage[callID]
}
