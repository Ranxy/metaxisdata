# Quality Agent — Reference

The built-in quality agent is the product's own operator: one agent belongs to an owner, watches the databases and
targets delegated to it, drafts checks for what is uncovered, and works through the checks that cannot settle
themselves. It is not an API subject — it holds an internal principal with no token and no external write API — and
what it may do on a target comes from the delegation recorded for that target, never from having written the rule.

This page is the runtime: identity and configuration, the runners, the model, the composed prompt and tool set, the
writes it may make, the work items it keeps, the delegated authority behind every write, adoption, escalations and the
owner conversation. The checks it creates and the executions it reads are ordinary quality rules and executions;
[data-quality.md](data-quality.md) describes their semantics, and the operator-facing behavior is in
[docs/quality-agents.md](../../docs/quality-agents.md).

## Identity and configuration

A quality agent is an internal identity, not an API subject: one `quality_agent` row holds identity and runtime configuration (state, owner, language, provider profile and model, database scope, capabilities `suggest`/`adopt`/`patrol`/`workspace`, report schedule, adoption guardrails, budgets) linked to a `SERVICE_ACCOUNT` principal used only as the IAM and audit actor. The principal never appears in the user directory or owner pickers, no token is issued, and there is no external agent write API. The only external surface is the read-only MCP tools. The workspace has two switches: `agent_runner_enabled` for the runner and `agent_sandbox_enabled` for the sandbox workspace; per-agent state and budgets govern individual agents.

## The runners

Three runners carry the runtime. `qualityenrollmentrunner` advances the enrollment queue and scans each in-scope database
against the registry digest; each agent+target pair has one enrollment row, scope exit blocks the session as out-of-scope, agent
disablement blocks it as agent-disabled, both self-heal, and an object that disappears from a fully scanned database is marked gone
and its session archived. Enrollment creates the only target sessions; there is no product RPC to create, pause, archive or wake
one. `qualitysessionrunner` claims due sessions under a lease, appends a user message, rebuilds the model input from the transcript
after the compacted summary point, and either continues the conversation with the model or runs a deterministic patrol/event review.
The compaction pressure threshold is derived from the pinned model's context window and output budget, so a model change also moves
when its conversation compacts: old tool results are trimmed first, then the oldest tool-pair-balanced region is summarized, the
system prompt is never compacted, and transcripts are kept. The pressure is a text estimate charged per script at a dense
transcript's rate rather than a prose average; the trigger's output reservation keeps a wake that skips compaction inside the
window. `qualityagentrunner` generates each agent's scheduled report — scope health, targets and coverage, enabled checks, period
verdicts, new/open issues, pending proposals and a markdown body — aggregated over that agent's enrollment target set, idempotent
by `(agent_id, period_key)`, and appends a "report ready" message to the conversation.

## Activity

Each session carries a runtime snapshot — the phase of the current wake (`STARTING`, `THINKING`, `ACTING`,
`REVIEWING`), the tool names of the batch, the model turn and the last heartbeat — written only by the component that
knows the phase. The claim writes `STARTING`, the engine writes `THINKING` on each turn start and `ACTING` on each
tool batch, a deterministic wake writes `REVIEWING`, and every lease-clearing path writes `IDLE`. The session runner
heartbeats every fifteen seconds while a session is claimed, independent of what the wake waits on, so a slow model
or tool call stays fresh; a leased session without a heartbeat for two minutes is reported as stale. The API trusts
the lease over the stored phase, so a missed clear can never make an idle session look busy.

The agent's status is the **lead** session's snapshot, not an aggregate over target subagents: the lead is the one
conversation the owner talks to, and at the documented target scale some subagent is always working, which would make
a fleet state permanently "thinking". `GetQualityAgentActivity` returns the lead's phase, the workspace runtime
switch, whether a due wake has not been claimed yet, the lead's runtime block, and the count of leased target
sessions as a background digest. None of it is a decision input: activity writes never bump `revision` or
`updated_at`, and a failed write never fails a wake. The operator-facing behavior is in
[docs/quality-agents.md](../../docs/quality-agents.md).

## Usage and token accounting

The transcript is the token ledger. Every model call an agent makes is attributed to one `quality_agent_message`
row's `tokens`: a wake's assistant row carries that turn's call, a COMPACTION row carries the summary call, and a
tool row carries a model call the tool made inside itself — today only `draft_checks`, which drafts with the
agent's own pair. A model path that does not land on a transcript row is invisible to both the hourly token budget
and the usage read, so a new tool-internal call must report its usage through the tool result instead of only
logging it. The counts are the provider's reported prompt+completion totals: a provider that reports none
contributes zero, and a call that fails mid-stream or a transcript write that is dropped may not be attributed, so
the totals are a lower bound, not a bill. Because the hourly ceiling sums the same rows, a drafting call is part
of the subagent's token spend: a wake that drafted counts toward `token-budget` like any other model call.

`GetQualityAgentUsage` (owner and administrators, unaudited) reads one agent's accounting:

- today's totals with the lead/subagent split, and the day's wakes and active sessions; today is a partial
  day, so its bucket is not comparable with a completed one;
- the last N daily buckets (`days`, default 30, max 90) cut in the workspace check time zone — the same "day"
  `${today}` uses, and the zone a check's cron schedule defaults to when saved — with a day that has no
  messages filled as zero. The buckets therefore depend on `quality_agent_message` not being pruned; if a
  transcript retention is ever added, it must cover the largest usage window;
- the live snapshot (leased sessions; blocked sessions that hold no lease, so a session retrying inside its
  budget window is not "parked") and the rolling-hour ceilings a subagent is actually held to: token spend
  against four fifths of `tokens_per_hour` (the lead keeps the reserve) and subagent wakes against
  `wakes_per_hour`;
- today's most expensive sessions, bounded, with `sessions_truncated` saying the Team page is the full roster.
  The lead is pinned even when its spend is the smallest.

The month read pre-aggregates the transcript per session-day and scans one session's rows index-only, so it is
proportional to the agent's own messages rather than to the workspace's transcript;
`idx_quality_agent_message_session_created` (covering `tokens` and `origin`) is that read's dependency — without it
the query degrades to a sequential scan of every message — and the opt-in scale smoke in
`backend/test/integration/qualityagent` is the guard. The read counts only the agent's own model calls: the
workspace's L1/L2/L3 analyses are separate spend and never appear here. It is also a lower bound in one more direction than a missing provider count: when two concurrent
identical completions are coalesced into one provider call, each caller still receives a usage copy, so that call
can be recorded on two sessions. The patrol report carries no token total in this release; if one is added, it
must be summed over the report's own `[period_start, period_end)` in `ReportTimezone`, not borrowed from the
usage page's calendar days. The accounting stays a product read and never a metric: an agent id is object data,
and a per-agent label would blow the metric cardinality budget. The activity endpoint also stays a phase
snapshot rather than an accounting read: the agent home polls it while the agent is working, while the usage
read runs on page entry, a refresh and a window change only.

## Model

An agent's model is one stored pair: `provider_profile` (the resource name) and `provider_model`. Both are required at write, and a changed pair is validated against the profiles that currently enable that model, so the choice cannot be a profile whose model the server would have to infer — one profile can enable several models at different prices and quality, and the model a wake used must be the model an administrator named. Validation runs only when the pair changes: an edit that leaves a stale pair alone (a rename or another agent field) is accepted, because the runtime already tolerates a stale pair and refusing the edit would make the agent unmanageable. Resolution is per wake, and the resolved configuration — credentials included — is never snapshotted into the session: `Suggester.ResolveAgentConfig` reads the registry, applies the workspace `enable_llm_analysis` gate, and returns the exact pair. The workspace allowlist (`allowed_llm_provider_models`, exact profile+model pairs) restricts Explain SQL only; the analyses and agents choose their pair in their own settings. There is no fallback to the workspace analysis pair and none to another model: an empty pair or a model the profile no longer enables leaves the agent without a model. That shows up as the deterministic conversation, an *unavailable* marker in the settings dialog, and `needs-human` for a triage session that was already admitted; a target that needs triage for the first time is not admitted at all and its enrollment row records `no-model`, which no product read exposes and which raises no owner notification. Because the registry is a process-local cache with a short TTL, a profile changed on another replica is visible to write-time validation and to wakes only after that window. The same resolution serves the wake and its compaction summary, `draft_checks` (which finds the agent by the principal the write is attributed to) and enrollment's triage admission; no agent path may pick a provider of its own.

## Composed prompt and tool set

The prompt and tool set are composed, not hand-written per product: a product spec (`quality-assistant` conversation, `quality-monitor` target session, `quality-triage` coverage) supplies the base prompt and tools, and each selected capability adds a product-layer profile with its prompt fragment and, optionally, tools. `suggest` adds `get_table_context`/`draft_checks` to both target products — a monitoring wake whose check cannot express the intent drafts the one that can — and `list_pending_proposals`/`withdraw_draft` to the conversation; both target products also carry `withdraw_draft` in their base set, because an agent whose suggest capability was removed still has to clean up drafts it queued earlier. `adopt` adds `adopt_pending_drafts`, and `patrol` adds prompt guidance only because reports stay runner-generated. The `workspace` capability is the owner conversation's private file workspace: it grants seven product-only tools — five file tools, `upload_workspace_file` and `publish_report` — contributes a static prompt fragment and buys 24 extra model turns on the conversation product's 120-turn wake budget, and it applies to the conversation product only. `upload_workspace_file` copies one workspace file into the durable file store and returns a file id; `reply_owner` and `publish_report` take an optional `files` list, so a file is delivered only by the message that attaches its id. The upload tool additionally requires a wired file store; the whole group is filtered by the workspace-level `agent_sandbox_enabled` switch: both the tool set and the prompt fragment are filtered by it, so an agent that keeps the capability while an administrator turns the sandbox off sees neither. The workspace runtime, the file limits and the download path are in [agent-sandbox.md](agent-sandbox.md). `get_table_context` carries `allowedRuleTypes`, the check types `draft_checks` can propose on that target — the draft vocabulary narrowed by the same object-type and engine gates the pipeline refuses on — so a wake reads the target's vocabulary instead of discovering it through a refused draft. It is deliberately narrower than what can run there: custom SQL and schema drift run on a view but are never drafted. The composition is a pure function of product, capabilities, adoption configuration, the workspace switch and language, so the SYSTEM row and tool schema stay byte-stable between config changes and provider prefix caching survives; at startup every product tool's declared permission must be one the agent principal can actually hold (the member baseline or the quality agent role), because a tool gated by a permission no role grants would fail for every agent at call time; a configuration change rewrites the SYSTEM row in place and appends a one-time `[configuration change]` note to the next wake instruction, with no forced compaction and append-only history. Every tool goes through the in-process pipeline, which enforces IAM and audits publish-class writes; the workspace file tools change only the sandbox and are recorded by their transcript rows, the upload is audited as a propose-class call, and a delivered file is a message attachment rather than a quality-state write.

## What the agent may write

Exactly four publish-class writes to quality state exist: adopt a pending draft, run a diagnosed check now, pause a check whose own definition cannot
run, and apply the deterministic repair a diagnosis names. `publish_report` is a fifth publish-class tool but does not touch quality
state: it reads one file from the session's sandbox workspace and appends one owner-visible assistant row, which is the only way a
workspace draft reaches the owner. It may carry the ids of files uploaded from the same workspace, and so may `reply_owner`; the
file itself is a `quality_agent_file` row, and the message carries a join-table reference rather than the bytes. The four write
verbs' schemas and per-verb gates live in `agentrunner/spec.go` and `agentpolicy`; `publish_report`, the file tools and the upload
are declared in `agentrunner/workspace.go` and `agentrunner/files.go`. This page states only the
constraints that must not break. The three case verbs are case-scoped and re-read the case
server-side before writing; `control_check` and `repair_check` also re-read participation, pins and the diagnosis, while `run_check`
re-reads the rule and the run budget. `adopt_pending_drafts` is not case-scoped: it runs on an owner-question wake under the adoption
gate. A repair is written as one compare-and-set and is only a repair once a run proves it. A criterion change is a proposal at
`repair` level; at `tune` level it must survive a replay that leaves every failing run failing. `propose_revision` records a field
and value for a person and never writes a check. `withdraw_draft` is the author's exit from the review queue: it retracts one of
the agent's own pending drafts, records no decider, and leaves the identity proposable again. No tool publishes, edits, archives,
resumes, changes settings or rejects a draft a person is reviewing.

### The replay

The replay is the only thing between a `tune` delegation and "turn the red green". It re-judges the check's recent completed
executions (at most twenty, newest first) with the same pure evaluator the runner used, rebuilding each observation from the row
itself: the value it measured, the row counts it came from, the baseline a comparison used, and — for freshness — the fact that a
timestamp existed, since the lag it compared is the recorded value. A verdict that is less alarming than the recorded one is a
loosening: a `FAIL` that becomes a `PASS` is the obvious case, and so is a `NOT_EVALUATED` that becomes one, because "no verdict" is
not a pass. A run that recorded no observation (`ERROR`, `SKIPPED`, or one that never finished) has nothing to re-judge and is not
counted, so an unjudged check cannot be "verified" by an empty replay: no replayable run means unavailable, and unavailable means the
change stays a proposal. The dossier and the verb ask the same question — the dossier reads whether any run can be re-judged, the
verb replays the actual change — so the action list a model reads cannot offer what the write path refuses.

## Escalations, requests and asks

A subagent that cannot settle a work item raises a **request** to its lead. The request carries the target, the case, a kind
(`DECISION`, `PROPOSAL`, `BLOCKED`, `FROZEN`, `ANOMALY`, `QUESTION`), a question and, for a proposal, the concrete field change. One
active request exists per `(agent, dedupe key)`: a repeated escalation refreshes an OPEN request's wording and does not notify twice.
A request is `OPEN` until the lead either answers it or forwards it to the owner.

A subagent's QUESTION carries a stable `question_key` and may carry the options it wants decided; the options and `multi_select`
are stored on the request, listed to the lead, and forwarded unchanged when the lead forwards that one request as an ask. The key is
a short lowercase slug, not an opaque id: a case-scoped
question can omit it and is scoped by the case, while a second decision on the same case names a suffix such as `timeout`.
A case-scoped question must name a case belonging to the same target; a subagent cannot address another target's case. Reusing a key for a
different question is a conflict, not an overwrite; the lead is never shown a silently replaced question.
A fingerprint over target, case, kind and the whitespace-normalized text catches a retry whose key drifted; the comparison is
whitespace-insensitive for the same reason. The key is stored on the request, so the wake instruction lists the target's open
questions as `question_key=...` and marks a case-only or wording-only question as having no key to reuse.

The owner never talks to a subagent. When the lead needs the owner, it raises an **ask** and writes the question into the lead
conversation; an ask can cover several requests through their `ask_id`. An ask carries one or more structured questions, each with
a stable id, optional selectable options and a `multi_select` flag; the prose `question` column stays as the notification and legacy
fallback. A question names the requests it decides: a single-question ask may omit them and cover the whole ask, while a batch names a
non-empty, disjoint subset per question and the subsets cover the ask, so each answer reaches only the requests that question decides. The owner answers with `SendQualityAgentMessage(reply_to = ask, answers = ...)` (or dismisses
with `intent = DISMISS`). The answer is validated against the offered labels and written in one transaction with the ask, its
requests and the subagent messages: the server delivers the answer to every active request behind the ask and wakes those
subagents, so no model has to infer which question a sentence belongs to. The lead sees an `answer_to_ask` envelope naming the ask,
the questions, the selected labels and the requests; the subagent sees an `answer_to_request` envelope naming its request and carrying only the question that request decided; a batch
delivers one such envelope per request, not the whole batch. An ask
resolves when no request under it is still OPEN or FORWARDED; a dismissal closes the ask and its requests as `DISMISSED` and writes a
`request_dismissed` notice to each origin subagent, so none waits for an answer that will not come. The lead finds open questions
with `list_asks` and can withdraw an obsolete one with `cancel_ask`: the ask becomes `CANCELLED` and its forwarded requests
return to `OPEN` for the lead to answer or put in a new ask, so no stale card is left for the owner. The owner may answer a
single-question ask from the composer only after explicitly selecting it there; an unselected composer message stays ordinary
conversation and answers nothing. A
request with no ask can still be answered by the lead directly. Case settlement closes the requests attached to the case and then
any ask they drain.

The runner raises the same kind of request when a case freezes (the repair budget is spent) or when deterministic verification
escalates a case because its check was paused; a blocked session tells the lead with an internal notice instead of creating a
work item. Report anomalies are agent-level asks with no request behind them: they belong to the agent, not to one target, and do not
wake the lead for coordination. Pending-draft approvals are per-target approval asks with a dedupe key; approving them closes the ask
once the target has no pending draft left. Notifications are sent once at ask creation and link to the lead conversation.

The legacy `quality_agent_attention` table and its RPCs are removed. An owner's to-do is an ask; there is no per-target
attention card and no reply path that writes directly to a target session.

`reply_to` is the only answer link. A chat message with no `reply_to` is ordinary conversation: it answers no ask, closes no ask and
is shown to the lead as a message that answers nothing. A closed ask refuses a second answer with `FailedPrecondition`; the
`answer_message_seq` stays as a read-only locator for older rows, not as the routing key. The answer card renders the question's
options and the answered state from `QualityAgentAsk.questions/answers`; the transcript renders the `answer_to_ask` envelope as a
paired Q&A bubble. A payload that does not name every question exactly once is shown as plain text rather than guessed into a Q&A.

## Work items (cases)

A case is the agent's durable work item, separate from the issue ledger: a FAIL is a conclusion about the data and becomes an
issue, while a check that **cannot** produce a verdict — except an empty target, which is a fact — becomes a case. The server opens it,
never the model, with the class the deterministic diagnosis computed; one open case exists per check and target, so a retried batch
cannot open two. A later verdict closes it. A case with a repair pending is verified by the next execution of its check: the case's own
evidence run never verifies it, a repeat of the same failure spends one attempt and freezes at the budget, a different failure
re-diagnoses without spending one, and an unfinished run spends nothing. A class that describes the target is a **fact**, not work:
`dataquality.FactNotWorkClasses` is the one list the intake, the sweep and the escalation guard read, an empty target opens no case and
settles one that exists, `escalate_case` refuses the class with the move to make instead, and the wake does not render it as an item.
The opening and settling rules live in `qualityrunner`'s intake, the verification transitions in `dataquality.VerifyCase`, and the
case store owns the states; this page states only the invariants. A terminal case releases the check, because a frozen case that kept
it would make the check permanently invisible to the agent.

The agent has no create-case verb, and this build has no create-case RPC or UI action for a person either: cases come from the
deterministic intake. A `FAIL` is deliberately not one, so the base target and lead prompts state that a failing check is a finding
in the issue ledger, and both surfaces read it with `list_issues`; the target session reads only its own target, the lead must name
a target still in the agent's scope, and the read is bounded. `list_issues` is in the base tool set, not a capability: the boundary is
true for every agent.

The case board is a read-only projection over that table, not a second state machine: nothing writes through it, and a person who
wants to act does so through the check itself or by answering the escalation. The agent's owner and administrators may read it.

## Delegated authority: participation and pins

How far an agent may go on a target is `participation`: `OBSERVE`, `REPAIR` (the delegation default) or `TUNE`. It cascades — the agent row, the database row the operator chose when delegating, then an enrollment-level exception — and an unset slot inherits the level above it rather than resetting, so narrowing one table does not re-declare the rest. The level is per target, so it cannot live in the byte-stable system prompt: the wake instruction states the resolved level and what it permits. A **pin** is the only way to take a check out of the agent's reach, and it is always a person's explicit act: `quality_rule.manual_lock` pins the whole check, `pinned_fields` pins named config paths (a pin on `range` covers `range.min`), and editing a check never creates one. Both are head-only metadata like the frequency tier — they write no revision.

## Blocking is for the runtime, escalating is for a decision

A session blocks only on the runtime: a spent token or wake budget, a transient internal error, a concurrency limit. Those really do
stop everything in the session, and they are retryable. Everything else — a change the delegation withholds, a failure no field
change fixes, a decision that is not the agent's — is a **case escalation**: `escalate_case` moves one work item to its terminal escalated state and
raises one request with the agent's reason as the question. It acts on a work item only. A check that produced a FAIL has none — the
issue ledger already reported it to the owner — so a wake has no case id to name there and must not manufacture one from an execution
it read; the tool's refusal names the id space for exactly that reason. The distinction is the difference between losing one target's
queue and losing one question.

It used to be the other way round, and the cost was visible: eight sessions were parked on decision codes (`RULES_NEVER_EVALUATED`,
`AWAITING_DRAFT_REVIEW`, `EXECUTIONS_NOT_EVALUATED`, …) and nothing could wake them — not a failing check, not a health event, not a
new case, because the claim query only takes enabled or retryably blocked sessions. A parked session was a permanent, invisible
silence of every target it covered. A block notice is closed by the same write that clears the block — a person's resume, the budget window reopening, an enrollment enabling a dormant session all go through `UpdateQualityAgentSessionState` — because an inbox card asking a person to look at a session that is already running is worse than no card. The model may no longer park on such a code (the tool refuses and names `escalate_case`), and a
one-time migration released the sessions the old design had parked that way.

A pin is written by a person through the ordinary rule update (`manual_lock` and `pinned_fields` are two mask paths), on the
check's own row in the checks list: the lock is the button there, and per-field pins are the same metadata through the API. It is
audited like any other rule write, changes no definition, writes no revision, and is revocable in one click. That is deliberate —
the delegation's safety rests on the escape hatch being easier to reach than the thing it guards against.

## Wake rendering and scheduling

The target session's wake instruction renders up to three of its open cases with their class, state and attempt count, and the next wake is the soonest of the engine's answer and the agent's earliest open case action, clamped to a minute so a past-due case cannot make the three-second tick spin. A person resuming a blocked session outranks the budget once: `ResumeQualityAgentSession` writes `manual_resume_at`, the next
budget check spends it instead of refusing the wake, and it is cleared as soon as it is used. It buys one wake, not a standing
exemption. The page confirms the resume four seconds later and, if the runtime parked the session again, says so with the runtime's
own reason — the button used to look like it did nothing, because the session it had just enabled was blocked again before the next
poll.

A wake that read a case and decided there was nothing to do pushes that case's next look out by an hour (`DeferQualityAgentCases`)
before the release path merges it. Without that, the merge saw the same past-due instant after every wake, the clamp turned it into one
wake a minute, and — because the merge is agent-wide — every one of the agent's target sessions woke with it: eight sessions woke
fifty-three times in twelve minutes, each read the same evidence and concluded nothing had changed. Only unfinished cases are deferred; a case waiting for a verification run keeps its own timing, because that run really is due.

The merge happens twice on purpose: the engine's read covers the cases it rendered, and the lease release re-reads so a case another pass opened mid-wake is not left sleeping until the idle cadence.

A wake whose model call fails completes nothing, so it keeps its input unconsumed and the retry still reads the request it could not answer. The runner schedules that retry itself: a wake cut off by its own turn budget or by the wake deadline is a continuation of the same investigation and comes back promptly, a transient failure waits the ten-minute retry cadence, and after three consecutive failed wakes the delay doubles from that cadence up to an hour so a task that can never converge stops spending a turn budget every half minute. A request or event that arrived while the failed wake ran is exempt from that backoff: the engine reports the wake instruction's seq and anything above it is new work. The release path must never read the unconsumed input as newly arrived work — that read cannot tell a request the wake failed to answer from one that arrived while it ran, and it turned a single failed wake into a chain of identical wakes. A session is not parked for repeated model failures: the backoff is the bound, and parking the lead would silence the owner conversation with no owner-recoverable resume.

## Perception: events and check health

Failure and error executions fan out to every session covering the target, always on, idempotent per execution and capped at 20 events per session per hour. A check that finishes `NOT_EVALUATED` is not a failure and produces no such event, so the batch also asks `dataquality.DiagnoseCheckHealth` about every check it ran: a check that ran without concluding becomes a health event (`NEVER_JUDGED`, `NO_VERDICT_EMPTY`, `STALLED`), one per check per UTC day and on the same hourly budget. The classes are deterministic and read the newest execution first, because an empty target is not a broken check and telling those apart is what the agent needs to stop guessing. A wake without a model consumes a health event as a note instead of parking the session: there is no verdict to review, and parking would silence the target exactly when it reports that it never concludes.

The case is the channel for a check that cannot conclude: the batch opens the case *before* the health events, and an event for a
check that already has an open case is suppressed, because the wake prompt renders open cases and a message repeating one would only
be read and discarded. Nine checks used to arrive as eighteen messages (one health event and one stall event each) and a wake spent
its whole turn budget on them; the same nine checks now arrive as one work list.

A check that has stopped running is invisible to both of those paths, because it produces no execution at all. The scheduler therefore carries a stall sweep, throttled to a minute on its ten-second tick: it starts from the target's schedule instead of from an execution, compares each enabled check's newest completed run with two of the target's cadences (`DiagnoseStaleCheck`, the same stall rule the batch reader applies) and tells the target's sessions about the checks that have stopped. The event is keyed per check per day and shares the failure path's hourly budget, and it names the check rather than an execution, because there is no execution to name. A check younger than its window is pending rather than stalled, so a rule that joined the schedule a minute ago does not page anyone.

## Owner conversation and transcript

Each agent also has one owner conversation (`quality-assistant`): the owner sends messages (owner-only, hourly cap), the agent replies, and when no model is available it returns a deterministic scope summary.

An owner-visible publication is the terminal act of one investigation, not a progress feed. A wake writes at most one owner chat message — `reply_owner` or one ask — and a second chat write in the same wake is refused. `reply_owner` inside the ten-minute owner update window is refused, and the refusal schedules the wake for the instant the window opens and leaves an internal notice there — the notice is pending input, so that wake runs the model with a "publish the withheld update" instruction instead of the silent deterministic review that would re-sleep the lead for a day. The release path does not read the notice as newly arrived work, and a wake that consumes it before the window opens (an owner question or a subagent request can wake the lead earlier) re-arms it for its original instant unless that wake published an owner update or an ask; without that re-arm the intervening wake would end the deferral and the withheld conclusion would be lost. The due wake is the one chance: if it consumed the notice and still did not publish, the deferral ends rather than waking forever; a wake the owner triggered is exempt, because there the message is the answer the owner is already waiting on. The window is measured from the newest model-authored owner chat row (a reply, an answer or an ask); a withdrawal notice, a published report and a runner note are card state and do not start it, and an ask is a decision lane the window never delays. The prompt states the publication bar the bounds cannot judge — every claim backed by a tool result read in the wake, one message per investigation, no interim state and no unverified relay — while the engine enforces the count and the window, because prompt guidance alone decays under a model that is always locally certain. A relayed agent-to-agent message makes the lead due after a one-minute debounce, so reports that arrive while the lead is idle land in one wake; a subagent question, a request notice and an owner message wake the lead immediately.

A reply may carry files the agent uploaded from its sandbox workspace; the message renders them as attachments and the owner (or an administrator) downloads the exact bytes through a streaming RPC. Attachment metadata is a read projection of the file and join tables, not a copy on the message row. The owner conversation stays product content only; the per-target work sessions are a separate product read (`GetQualityAgentSession`, `ListQualityAgentSessions`, `ListQualityAgentSessionMessages`) available to the agent's owner and administrators. The lead session's own internal transcript (system prompt, wake instructions, tool payloads, reasoning) is a **developer read**, not product content: the same two session reads serve it only to administrators and only while the process runtime debug switch (`config.Profile.RuntimeDebug`, the **Settings → General → Debug mode** toggle) is on. With the switch off they answer NotFound for every caller, so the pre-existing behavior — the lead transcript is not readable — is preserved outside debug mode. The switch is process-local and not persisted, so the read and the client tab that shows it can disagree across replicas and disappear on a restart; that is the switch's documented behavior, not a cache. The conversation read (`ListQualityAgentConversationMessages`) pages like the transcript: the newest visible page from an offset token, `after_seq` for polling, `before_seq` for older history. `FrontOfficeOnly` filters in SQL, so a page size counts only owner-visible rows; a `before_seq` page carries no `next_page_token`, and the client keeps asking with the oldest loaded seq while the page comes back full. An anchor may not be combined with a page token — the offset cannot stay put under a live append. A work-session transcript shows the wake, the assistant answer, model reasoning when the provider returned it, every tool call with arguments and result, runner notes and compaction checkpoints; the system prompt and runner notes stay folded. These reads follow the un-audited read baseline; the file download is part of the same read baseline (a delivered file is readable exactly by the callers who can read its message), and only `ResumeQualityAgentSession` remains an administrator-only, audited recovery action. The transcript read starts at the newest page, polls with `after_seq`, and walks older history with `before_seq` (the oldest loaded seq) rather than an offset, so a live append cannot shift the page the reader is walking. The transcript window is a client-side reading surface. It renders a flat row list (`buildAgentTranscriptRows`): a wake header, the messages the reader can act on, and one folded disclosure for the runner's turn-by-turn notes, which are about a third of a long transcript and would otherwise drown out what the agent said. A row outside the visible band is a height-memory placeholder (`useWindowedRows`), so a session with thousands of rows keeps a bounded DOM; the first page renders whole until the landing has measured every row. Its chat pane reuses the transcript's reading surface: windowed rows, the browser-local read cursor, the "new messages" line and the resume landing, with `useRowVisibility` deciding which replies count as seen. The owner conversation is a question-first workbench: the rail lists OPEN asks, a separate history lists ANSWERED, RESOLVED and DISMISSED asks with their recorded answers, and the composer is ordinary conversation even while a question is open. The follower (`useChatScroll`) keeps the pane on the newest message: it follows polled appends while the reader is at the bottom, stops following once they scroll back (a control returns them with the count of what arrived), settles an element at the top of the pane when one must stay put, and keeps the visible message in place when the previous page is prepended. Following is anchored to the newest message, so expanding a tool call or a runner note does not drag the reader back. The read cursor is browser-local (`useTranscriptReadPosition`, a localStorage key per session), never server state: the pane opens on the first message the reader had not read (the top of the loaded page when the unread block is older than it, the newest one once they had read everything), a "new messages" line marks the block that arrived since the previous visit and stays put while they work through it, the message rows after it are tinted, and reaching the newest message is the only read gesture — a reader who pauses inside the block finds the line where they stopped. A browser with no stored cursor for the session opens on the newest message and records that landing as read; a different browser or cleared storage therefore starts the session at its newest message, the accepted trade-off of having no per-user read record on the server. A blocked reason is clamped in the run-state column, which scrolls instead of growing the page, and a short viewport falls back to the shell scroller instead of clipping the transcript.

## Adoption

Adoption has three entry points. The automatic pass is a guardrailed write: an eligible draft from the wake that queued it (adopt and suggest capability, adoption not off, allow-listed type, confidence over the threshold, critical allowed, cap unspent) is created as the agent's principal and owned by its owner, with `PAUSED` or `ACTIVE` deciding the initial state. Eligibility is what that wake created or refreshed, judged against the wake start and `COALESCE(refreshed_at, created_at)`. Skipped or failed items stay pending and raise a target approval ask separating policy skips from write failures; the ledger keeps the error class and a bounded message, and the read model exposes the last 24 hours' adopted, approved and failed counts plus the last failure with its time — `get_target_summary` renders that reason only when the failure falls inside the window, because a cause from last week beside `failedLast24h: 0` reads as the current one. The composed prompt states the gate's own values (eligible types, confidence floor, daily ceiling, critical switch) and that anything outside them waits for a person, so a wake reads the policy instead of inferring it from a skipped adoption. The wake path does not retry drafts above the ceiling, from a failed wake, or with a cleared refresh marker; they stay pending for the next wake, the tool or a person's approval. The owner-requested tool is the model-mediated entry point: `adopt_pending_drafts` exists when the capability and adoption are ready but runs only on an owner-question wake; without draft ids it applies the same guardrails to the target in scope, while named ids are the owner's decision that bypasses the allow-list, confidence and critical switch but never the active agent, owner attribution, scope, daily cap or rule validation; a target session may adopt only its own target, and the conversation must name a target or the drafts. The direct entry point is the owner or administrator approving pending drafts on the agent page or its drafts page: the approval runs through the internal create path, which does not consult the caller's rule-write permission, so the check starts `ENABLED` and the decision is attributed to the person, while the check is owned by the agent's owner (or by the approver when the agent has none). The allow-list, confidence and critical switch are not consulted and the daily ceiling is not charged, but the agent's current database scope still is: a draft whose target left it is skipped. It is ledgered under its own origin (a failed write with its reason), audited in the person's name, bounded per request, and narrowed by an optional target GUID. The draft is claimed and the rule validated through the same create path; a failed create reopens it and a draft no longer pending is skipped. The ceiling therefore counts only `AUTO` and `TOOL` adoptions, never an approval. `AgentAdoptionReady` gates the automatic pass and the tool, not the approval. The advisory lock, ledger and audit row are shared; the tool creates no approval ask because the owner is already in the conversation, and a wake in which it ran skips the automatic post-triage pass. `get_target_summary` returns the last 24 hours' adopted/failed counts, the last failure and the target's pending drafts with id, check type and confidence; `list_pending_proposals` returns those ids too, so the model can name drafts and attribute its own adopted checks.

An agent's drafts are readable on the agent surface as well as in the review queue: `ListQualityAgentDrafts` is
owner-or-administrator, filtered by the proposing `agent_id`, and deliberately does not require the queue's suggest
permission, because approving a draft does not require it either and an approval the approver cannot read is not a
decision. It is a read of the same queue, not a second one — a draft is created or edited in its target workspace, a
person's rejection stays in the review queue, and the page's only write is the existing audited approval. The agent
predicate is the read's guard: it must never list a human suggestion, a label proposal or another agent's draft. The same page approves
at three scopes — the whole queue, one target, or the drafts a person named — all through one audited path: the named request is validated
before anything is written (another agent's draft is a bad request, not a skip), and a draft no longer pending — decided, withdrawn or
superseded meanwhile — is skipped.

## Language

The agent's language is one setting (`en-US`/`zh-CN`, empty follows the owner's profile, then English). It is rendered into every system prompt as a language contract, with a short reminder on each wake because the wake instructions are English; the stored SYSTEM row is updated in place on the session's next wake when the language changes, so a long-lived session does not keep the old contract indefinitely. Server-generated prose (report body, report-ready message, ask title/question framing, fallback replies) uses the same `agentlang.ForAgent` decision; a blocked reason reported by the engine/model is shown as written, not translated. Model-written prose is shown as written. Raw transcript internals (system prompt, wake instructions, runner notes and tool names) remain English.

## Memory

Memory holds only confirmed asset facts: agents write them, a fact for the same subject supersedes the older one, and `get_memory` is the only reader. What a fact *is* is prompt guidance, not a constraint — the tool accepts any sentence, because a hard one-line limit would block the fact someone genuinely needs to record. The guidance says a fact is durable knowledge about the asset, written once in stable wording so a later wake recognizes it, with the reasoning left in the message: without that, a wake's analysis became one 500-character "fact" per wake.

## Invariants — what must not break

| Rule | Why / guard |
| --- | --- |
| An agent is an internal identity (one row plus an internal principal, no token, no external write API; external consumers get only the eight read-only MCP quality tools), and its sessions are durable: one active session per target, created only by enrollment, readable by the owner and administrators, and resumable only by an administrator | agent/session tests + MCP tool guards |
| An agent's model is one stored `provider_profile` + `provider_model` pair, required at write and validated against the enabled profiles only when it changes; resolution is per wake with no fallback, and a vanished profile or model leaves the agent without a model instead of silently switching | provider config/handler tests + `llm` pair tests + engine tests |
| Every model path of an agent — wake, compaction, triage drafts — and its enrollment admission use that agent's pair through one resolver; the workspace analysis pair never applies to an agent | engine/enrollment/draft tests + wiring review |
| Model reasoning is display-only: it is persisted on the assistant transcript row when the provider returns it, never sent back to the provider, and never counted in the model context | loop/engine tests + conversion test |
| A workspace draft becomes owner-visible only through `publish_report`, which reads the finished sandbox file and appends exactly one `OWNER` `REPORT` row; the closing assistant text stays internal, a wake publishes at most once, and the file tools never execute commands or leave the workspace | workspace wake tests + `agentsandbox` tests |
| A file becomes owner-visible only when an `OWNER` assistant row attaches it; the attachment append re-checks same-session, READY and the audience, the download RPC re-checks that the file is delivered, and an uploaded-but-undelivered file is NotFound to everyone and reclaimed by the maintenance pass | store append tests + download integration tests + `quality_agent_file` maintenance tests |
| The file delivery quotas are workspace settings with hard ceilings; an upload is refused at the per-wake and rolling-day bounds with an actionable `ResourceExhausted`, a retried upload is idempotent by `(session, wake, path, content hash)`, and a delivery's idempotency key folds in its attachment list | upload tool tests + settings tests |
| The agent language is one config value used by the system prompt, the wake reminder and server prose; a language change updates the stored SYSTEM row in place on the next wake, and the prompt instructs the model not to translate identifiers | prompt/language tests + agentlang tests + engine test |
| An ask answer is linked by `reply_to` and question ids, validated against the offered option labels, written atomically with the ask/request/subagent states, and delivered directly to the requests behind the ask; a batch question names a non-empty disjoint request subset and its answer reaches only those requests, while a message without `reply_to` answers no ask, a closed ask refuses a second answer, and an answer payload that cannot be paired is rendered as text rather than guessed | `dataquality/ask.go` tests + store integration + API/HTTP tests + UI card/bubble tests |
| A citation number is rendered where the app writes owner-facing markdown; the internal transcript, human-typed messages and downloaded report files keep the raw `#N` (no renderer there), and a published report's attachment bytes are the file the agent wrote | markdown surface tests; the download keeps the stored bytes | 
| An owner-facing quality reference is the entity's public citation number, resolved by the server into its display and app route: the tool results carry `number`/`ruleNumber`, the prompts require `#<number>`, forbid writing a link or a resource name and forbid inventing a number, and the owner-facing writers (the owner-question answer, `reply_owner`, `createOwnerAsk`, `cancel_ask`) replace any resolvable reference form — a `#N` token, a short or full resource name, an inline-code name or a detail-route link — with the number and the canonical route; a run's label also carries its verdict and time, a draft's route opens the agent's draft queue (or the review queue when no agent proposed it), the plain form a notification or ask detail carries keeps the number, an unknown, unreadable or out-of-scope number stays verbatim, and nothing is ever fabricated. A citation number is guessable, so a resolved link is not evidence: resolution applies the session's target scope and the writer's own read rules, and the reader still has to open the entity. Normalization never touches tool results, tool arguments, ask option labels or internal rows, and the idempotency and ask-dedupe keys are computed from the raw text before normalization | agentrunner reference tests + prompt tests + engine writer tests + drafts page test |
| A wake's writes are reads, proposals (`propose_revision`, `flag_proposal`, `withdraw_draft`), asset facts, lead messages/asks, wake-control and exactly four publish-class verbs: adopt a draft, run a check, pause a check whose own definition cannot run, apply a deterministic repair. The publish-class verbs are server-gated and audited; the three case verbs are case-scoped. `withdraw_draft` is a retraction of the agent's own undecided draft, not a rejection: it records no decider and does not suppress the identity. No publish, edit, archive, resume, settings or reject tool exists; failure events are idempotent and capped | engine/control/owner-adoption tests |
| Activity is observability, never a decision input: the stored phase is written only by the wake, cleared by every lease-clearing path and ignored when the lease is dead; activity writes never bump `revision`/`updated_at`, a failed write never fails a wake, and the agent's status is the lead's snapshot with a target count beside it, never a fleet aggregate | engine/runner/store tests + API activity tests |
| An agent's draft list is the agent's own proposals: owner-or-administrator, filtered by the proposing agent, readable without the suggest permission, and never listing a human suggestion, a label proposal or another agent's draft | agent draft API tests + the agent predicate guard |
| Compaction trims old tool results first, then summarizes balanced tool pairs, never compacts the system prompt and never deletes the transcript; its threshold is derived from the pinned model's context window and output budget and its pressure from a per-script text estimate, and a model too small to compact cannot be pinned to an agent at selection time; memory holds only confirmed asset facts with automatic supersede and `get_memory` is read-only | compaction/engine tests + integration |
| The transcript is the token ledger: every agent model call — wake turn, compaction, tool-internal drafting — is attributed to a transcript row, and the hourly token budget and `GetQualityAgentUsage` both sum it; a call that reports no usage contributes zero, so the totals are a lower bound | drafting-usage engine test + usage store tests + `SumQualityAgentSubagentTokensSince` regression |
| The lead session's internal transcript is an administrator developer read: `GetQualityAgentSession` and `ListQualityAgentSessionMessages` serve it only to administrators and only while the process runtime debug switch is on, and off answers NotFound for every caller; the owner conversation read stays front-office only, and a target work session keeps its owner-or-administrator product rule | `callerCanReadQualityAgentThread` guard tests + `TestHTTPAgentLeadTranscriptIsADebugRead` + `TestDataQualityAgentRealServerIntegration` |
| An owner chat message is a settled publication: a wake writes at most one chat message (`reply_owner` or one ask); `reply_owner` inside the ten-minute window measured from the newest model-authored owner chat row is refused and the wake is rescheduled for the window's opening; a wake the owner triggered and an ask are exempt; notices, reports and runner notes do not start the window; a relayed agent message debounces the lead by a minute while an owner message or a subagent request wakes it immediately; a refusal leaves the pending notice that makes the scheduled wake a model wake, the release path does not read that notice as new work, and a wake that consumes it early re-arms it for the window instant; a retried message is recognized by its idempotency key, and a deduped ask writes no row and spends no slot | engine/prompt/store tests + `agent_owner_messages_total` / `agent_owner_write_refused_total` |
| A wake whose model call fails keeps the input it could not answer unconsumed and retries on a backoff the runner owns; the release path never treats that input as newly arrived work, and a streak that keeps failing backs off to an hour instead of re-waking on the three-second tick | engine/runner scheduling tests |

## Failure modes

| Scenario | Behavior |
| --- | --- |
| An agent's provider or model is missing or no longer enabled | the wake has no model: the conversation answers with the deterministic scope summary, triage parks `needs-human`, the agent is shown as unavailable; never a silent switch. A changed pair the registry cannot run is refused before the agent row exists |

## The patrol report

The report is a deterministic aggregate, rendered by `component/dataquality/agentreport` and stored with its counts as columns. It
leads with the scope and the period's executions, then answers the two questions an owner actually asks: **what the agent fixed** —
the work items it closed by itself in the period, broken down by failure class — and **what is waiting for you** — the items it
escalated or froze, the ones still in progress, the drafts still pending and the issues still open. The work-item counts are the
agent's own cases, read by agent rather than by target, so a report never counts another agent's work. Both sections state their
honest zero: "nothing was settled by the agent" is different from "the agent fixed nothing because there was nothing to fix", and a
report that hides the difference cannot show whether delegating the database is working.

## When the agent distrusts its own draft

The adoption gate judges a draft's shape: its rule type, the drafting model's confidence, the target's criticality, the daily
ceiling, the scope. It cannot judge whether the model that drafted it believes it — and a model that has read an audit table's
insertion pattern often does not. `flag_proposal` is that doubt's route: the agent names one of its own pending drafts and states
the objection, and the concern is stored beside the payload (head-only metadata, so a later refresh cannot erase it) and shown in
the review queue. A flagged draft is never adopted automatically — the concern outranks the allowlist, because the doubt is about
something the gate cannot see — but it can still be adopted deliberately by the owner, because a flag is a doubt and not a refusal.
The skip is recorded in the adoption ledger with the concern quoted, so the reason a draft stayed pending is answerable later.

Withdrawal is a write like the others: the target must still be inside the agent's delegated scope. A draft whose target left
scope therefore waits for the owner, who still sees it in the review queue and its approval ask.

A flag is a doubt, not an exit: the draft stays in the queue, so the target's approval ask stays open. When the agent concludes the
proposal itself should not exist — the target cannot run the check, the intent was read wrongly, a saved check already covers it — it
retracts the draft with `withdraw_draft` and a reason. A withdrawal removes the draft from the queue, is not a rejection (no decider
is recorded, and the identity stays proposable so a corrected threshold can replace it), and resolves the approval ask once the
target has no pending draft left. Correcting a threshold is the other path: the drafting call refreshes the proposal with the same
identity rather than creating a second copy.

## Budgets and the ledger

Every write an agent makes to a check appends one row to `quality_agent_case_action`: the case, the agent, the target and the
instance (copied rather than joined, so the row survives an archived rule), the kind (`REVISE`, `CONTROL`, `RUN`, `PROPOSE`), the
field, the definition revisions the write produced, the execution it planned, the failure class it acted on and when. The table is
append-only and records applied writes only: a refused write is a metric, and recording it as a spent budget would make a refusal
cost the agent its allowance.

That ledger is what makes a budget possible. Two ceilings exist, both per rolling day, both stored on the agent row with the same
"zero means the server default" convention as the runtime budgets: writes to checks across the agent's whole scope (`REPAIR` and
`CONTROL` share it, because pausing a check and rewriting one are the same churn from an operator's point of view) and immediate
runs per check. The ceilings answer different questions: how much definition churn the delegation tolerates is a property of the
agent, while how often one broken check may be re-run is a property of the check — running ten different checks once is normal,
running one check ten times an hour is noise.

The ceiling exists because a terminal case releases its subject. "Repair, freeze, reopen, repair" would otherwise loop on the
agent's own, with each round looking locally reasonable and no person ever paged. A refusal is `RESOURCE_EXHAUSTED`, names the
ceiling and says what still works — proposing, recording a fact, escalating, and the reset tomorrow — because a bare "no" is what
makes a model retry the same verb or park the session. The budget is checked in the pipeline before validation and the probe and
after the verb is authorized, so a write that would be refused costs nothing; it is recorded after the write succeeded, and a
ledger failure is logged rather than raised, because the check is already changed and losing the row only means one write goes
uncounted.

The ledger is readable: `ListQualityAgentCaseActions` lists one agent's writes newest first, optionally narrowed to one work item, and
the agent home renders it twice — a whole-agent **Activity** list that pages forward, and a per-work-item **History** dialog that
answers "what did it do to this check". Both are owner-and-administrator reads. A write that names a case the agent does not own is
refused rather than answered with an empty page, because "no history" and "not your case" are different facts.

## Instrumentation

Three counters describe how autonomous the agent is: work items opened (by failure class), work-item transitions (by the state
reached) and writes refused (by verb, participation level and effect). The ratios a dashboard wants — autonomy is resolved over
resolved plus escalated and frozen, a reopen rate is a second transition of the same subject — are computed from those counters
rather than recorded as gauges, so the definition can change without a deploy. A refused write is the one signal that the prompt is
inviting the model somewhere the policy will not follow.

## Where to look

| Path | Owns |
| --- | --- |
| `backend/component/dataquality/agentrunner/` | The wake: spec composition, tool dispatch, the engine loop, prompt rendering |
| `backend/component/agentsandbox/` | The owner conversation's private workspace: path containment, quotas, file tools, publish read |
| `backend/component/dataquality/agentpolicy/` | Participation, the effect table and the per-verb decisions |
| `backend/component/dataquality/agentlang/` | The server prose an owner reads (escalations, scope summary) |
| `backend/component/dataquality/agentcapability/` | The capability identifiers a spec and a policy agree on |
| `backend/component/dataquality/diagnosis.go`, `case.go`, `health.go` | Diagnosis, case verification and check health, all pure |
| `backend/api/v1/data_quality_agent_*.go` | The service: sessions, adoption, evidence, cases, the agent verbs, requests and asks |
| `backend/runner/qualityrunner/` | The batch-side intake: events, health events, case opening and closing |
| `backend/component/tools/quality/agent.go` | The product-only tool bodies the model calls (the workspace tools live in `agentrunner/workspace.go` and `agentrunner/files.go` because publishing and uploading write the transcript or the file store) |
| `backend/component/filestore/` | The bytes-only file store interface, its backend registry and the PostgreSQL backend |
| `backend/store/quality_agent_file.go`, `backend/store/file_blob.go` | File and attachment rows, quotas, prune queries and the byte backend's SQL |
| `backend/api/v1/data_quality_agent_file.go` | The streaming file download RPC |
| `backend/store/quality_agent*.go` | Agents, sessions, cases, participation, requests, asks, memory |
| `backend/test/integration/qualityagent/` | Real-store contract, engine loop and HTTP owner-path scenarios; the fake provider is test-only |
