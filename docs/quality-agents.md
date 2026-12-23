# Quality agents

A **quality agent** is the built-in autonomous runtime for this workspace. It is not an API client and it has no token:
an agent is one identity with one configuration — an owner, databases, capabilities, a report schedule, adoption
guardrails — and the server runs it in-process. Everything it does is scoped to the databases you give it;
it discovers their tables and views, watches them on a schedule, reacts to failed checks, drafts checks into the review
queue and escalates to its owner when it needs a person.

The check engine itself — rules, schedules, statuses, issues and reports — is documented in [data-quality.md](data-quality.md). This page covers only the agent runtime.

## Where agents live

- **Data Quality → Agents** (`/data-quality/agents`) lists the agents you may see: administrators see every agent, other members see the
ones they own.
- **An agent's home** is its working page: the conversation with its owner, its **Team**, its **Patrol reports**, its
**Needs you** ask and action-approval list, its auto-adoption setting, and its scope and state. A breadcrumb and the **Conversation / Channels /
Conversations / Approvals / Team / Usage / Drafts** tabs keep the agent and its views visible; an administrator sees an additional **Debug** tab while the
runtime debug mode is on (see **Debug** below). **Conversations** is the read-only view of the agent's rooms — the owner
direct message and its bound Feishu groups — with sender kinds, mention badges and unread counts; it has no input box.
**Approvals** lists the agent's frozen action plans, and one approval's page shows its target, check, current → proposed
value, exact draft ids, requester, source group, expiry, decision and execution result; the owner approves or denies a
pending plan there.
The conversation opens where you stopped reading, with a
**New messages** line there (or at the top of the newest page when more arrived than it holds); on a first visit in this
browser, or after its storage was cleared, it opens on the newest reply and that landing counts as read. It marks the
replies after the line until you catch up, loads older history when you scroll to the top, and **Jump to latest** returns
you with the number of replies that arrived meanwhile. Where you stopped is remembered in this browser, so the same
browser reopens the conversation at your place. Its header shows the main
agent's phase — **Thinking**, **Running tools**, **Reviewing**, **Starting**, **Idle** or **Unresponsive** — and, where the
header has room for a second line, a count of background targets; **Runtime off** and **Blocked** say why it cannot work.
- **Drafts** (`/data-quality/agents/{workspace}/{id}/drafts`) lists the check drafts the subagents proposed, grouped by target and
opening on pending, with the decided history; a pending draft approves alone, a target as one block, and the whole queue in one request (up to 200 at a time).
- **Team** (`/data-quality/agents/{workspace}/{id}/subagents`) lists the agent's fixed subagents, one per target it watches.
Opening one shows its transcript: what woke the agent, its answer, its reasoning when the model returns it, every tool call with its
arguments and result, and the runner's turn-by-turn notes folded into one disclosure per wake. The transcript opens on the first message
you had not read, with a **New messages** line marking where your previous visit stopped and the messages after it tinted; when more has
happened than the page holds it opens at the top of the newest page, a session you have read to the end opens on the newest message, and a
first visit in this browser (or a visit after its storage was cleared) opens on the newest message and counts that landing as read.
It follows a running session while you stay at the bottom, loads the previous page when
you scroll to the top, and **Jump to latest** returns you with the number of messages that arrived meanwhile. Reaching the newest message
marks the transcript read; where you stopped is remembered in this browser, so the same browser reopens the session at your place. The run-state rail shows the context the last model call used against its window, where the engine starts
compacting, and which model produced the reading; the used figure is provider-reported when available and marked **estimated**
otherwise. A session without a model has no reading, and a new session has not measured its input yet. The owner and
administrators can read it; only an administrator can resume a stuck session.
- **Debug** (`/data-quality/agents/{workspace}/{id}/debug`) is the developer view of the main agent's own runs. It
shows the lead conversation's transcript the way the Team view shows a subagent's: what woke it, the system prompt and
the wake instruction, its reasoning when the model returns it, every tool call with arguments and result, its answer,
the runner's turn-by-turn notes folded per wake, compaction checkpoints, and the run-state rail with the context the
last model call used. It is read-only: opening it does not change the run, and the wakes stored
before the view was opened are there. The transcript is written while the agent runs and is best-effort — a
failed write is logged and the wake continues, and long payloads are bounded (a tool result or a reasoning
block can be marked truncated) — so read it as what was recorded, not as a guaranteed complete record. The tab appears only for a workspace administrator and only while
**Settings → General → Debug mode** is on; without it the page says the switch is off. Debug mode is the runtime
diagnostics switch: it also raises the server's log level, opens `/debug/pprof` (served without authentication to anyone
who can reach the server) and lets panic handlers return stack traces, it is not persisted (a restart returns to the server's `--debug` state), and on more than one server replica
each replica has its own value. Turn it off again when you are done. The main agent's internal transcript is served by
the same session reads the Team view uses, but only to administrators in debug mode; a target subagent keeps its
owner-or-administrator rule.
- **Usage** (`/data-quality/agents/{workspace}/{id}/usage`) shows the agent's model-token spend: today's total split by
the lead and its subagents, the last 7/30/90 days by day, the sessions running or parked now, and the workspace's monthly
token limit — month-to-date spend, the limit, period start and reset. The numbers are provider-reported — a lower
bound, not a bill — and the owner and administrators can read them.
- **Settings → Quality agents** (`/settings/quality-agents`) is the administrator control panel; see [Settings](#settings).

## Turning the runtime on

Settings → Quality agents has one workspace-wide switch, **Pause all agents**. It starts paused; while it is on, no
agent wakes, no report is generated and no failure event is delivered. Each agent also has its own state, so one can be
paused without stopping the others. Under Settings → Data Quality, **Agent sandbox** (off by default) lets an agent with
the *Sandbox workspace* capability draft a report in a private temporary workspace, publish the finished text as a
durable report, and deliver files the workspace wrote; nothing in the workspace survives a restart, but a published
report and an uploaded file do. A published report has its own page, sharing and comments and persists until its owner
or an administrator deletes it; each report is capped at 256 KiB and a wake publishes at most one report. Reports have no
daily count or byte quota: an agent publish is bounded by the workspace's monthly token limit, while scheduled patrol
reports are bounded by the patrol schedule — one report per agent and period. Delivered files render as cards under the message and download the exact bytes on click; only the agent's owner
and workspace administrators can fetch a delivered file, an undelivered upload is invisible and reclaimed after a day,
and delivered bytes live in the metadata database (so backups include them) for as long as the transcript, which is not
pruned. Report bytes are stored the same way and persist until a report is deleted. When the channel is enabled and the owner has an active Feishu
direct-message binding, a delivered message's published report artifacts and attached files are also uploaded and sent as Feishu
file messages after the rich-text copy; the product cards and report page remain the product delivery, the Feishu copy is
subject to Feishu's access and retention rules, and a report shared into a group never carries a file. A group reply can also
attach generated Markdown or CSV files when the agent has the *Sandbox workspace* capability, the workspace **Agent sandbox**
switch is on and file storage is available; those files are Feishu-only, have no product card or download, and are subject to the
group file limits. See [quality-agent-im.md](quality-agent-im.md) for ordering, limits and retries. File delivery and the
sandbox workspace keep fixed technical limits, not workspace settings: 4 MiB per file, 20 files per message, 20 uploads per
wake, a sandbox workspace of 32 MiB and 200 files, 256 KiB for one sandbox write, one published report or one group reply file,
and 512 KiB for a group reply's files in total. There is no daily file or report quota; the workspace **Agent sandbox**
switch sits under Settings → Data Quality, which has no file or report quota fields.

Agents reason only while **LLM analysis** is on under Settings → Data Quality; that switch is independent of the
provider and model you give an agent. With it off, an agent still surveys deterministic evidence and keeps its
conversation open, but triage waits for a person.

## Creating an agent

An administrator creates an agent with:

- **Owner** — the person the agent works for. The owner is the only person who can talk to it; the owner and
  administrators can read its home, team, reports, drafts and asks. When the agent has no owner pointer, an administrator can
  also speak as the owner and decide its pending approvals; when the owner pointer names a deleted or deactivated account,
  administrators can read and decide pending approvals but cannot send as the owner. Ownership is transferred with
  **Transfer ownership**, from the agent's **Channels** tab or its row under Settings → Quality agents; editing the owner
  through the configuration dialog is refused. A transfer moves the reports the agent produced to the new owner, so the cards
  in its conversation keep opening, and leaves the owner conversation history with the agent for the new owner to read; the
  previous owner loses access to the agent, its reports and its history immediately, while an administrator who was the
  previous owner keeps only administrator reads. The previous owner's Feishu direct-message binding is revoked in the same
  transfer; accounts are untouched, so the new owner starts direct messages from an account the channel recognizes, or links
  one first. The same transaction moves pending action approvals to the new owner, so the previous owner loses approval
  authority immediately and the new owner decides them from **Needs you** or the Approvals tab. The old owner's Feishu card is
  not re-sent to the new owner.
- **Language** — English or Simplified Chinese, or *follow the owner*. The agent writes owner-visible answers, reports
and escalations in this language; table names, column names and other identifiers stay unchanged. Raw work-session
internals remain English.
- **Model** — the LLM provider profile and the model the agent calls. Both are required, and the model is chosen explicitly: one profile
can enable several models at different prices and quality, so the agent never inherits "whichever model comes first". The list offers
every profile that enables at least one model; a profile that enables several asks you to pick one. Every model call the agent makes —
wakes, compaction, triage and the drafts it writes — uses this pair. If the profile or model is later deleted, or all its models are
disabled, the agent stops reasoning instead of silently switching: its conversation answers with the deterministic scope summary, a
target that still needs triage is not admitted until a model is back (its enrollment row records `no-model`), and Settings → Quality
agents marks the pair as unavailable until you choose another. Editing the agent's other fields still works while the pair is stale;
only a changed pair is validated. Agents do not follow the workspace pair in Settings → Data Quality; that setting is the
analyses' provider and model.
- **Database scope** — the databases the agent may watch. Every table, external table, view and materialized view in
them is discovered and either triaged (no checks yet) or monitored; there is no per-target enrollment screen.
- **Capabilities** — each selected capability shapes the prompt and tool set the agent runs with, composed from the agent's product,
capabilities and adoption settings: *Suggest* (draft checks from what it learns), *Adopt* (accept low-risk drafts for the owner under
the guardrails below, and adopt pending drafts when the owner asks in conversation), *Patrol* (the scheduled review of
the scope and its reports) and *Sandbox workspace* (draft a report in a temporary private workspace, publish it, deliver files from
the workspace, and attach generated Markdown or CSV files to a Feishu group reply; needs **Agent sandbox**).
A capability change takes effect on the next wake; nothing restarts.
- **Report schedule** — off, daily or weekly, with a time, a time zone and (for weekly) a weekday.
- **Adoption guardrails** — off, paused or active; the eligible rule types, a minimum model confidence, a daily adoption ceiling, and whether
critical assets may be adopted. *Paused* creates an adopted check disabled for the owner to enable; *Active* creates it enabled. The
owner can turn adoption off or back to paused; the rest is administrator-managed. A draft carries no dimension of its own: the adopted
check takes the dimension its rule type measures, the same default the check editor offers.

Saving keeps the agent in **Draft** until an administrator starts it. An **Active** agent runs; a **Paused** agent keeps its
configuration and identity but wakes nothing; a **Disabled** agent is permanent — create a new one instead.

## What an agent does

- **Discovers and triages.** New targets in scope are queued by priority, targets with checks or a recent failure first. A target
without checks gets one *triage*: the agent reads its schema, profiles, labels and lineage consumers, drafts checks into the
suggestions queue and records what it concluded. That target then sleeps for its review interval (about 30 days) and wakes again when
checks are created on it, a check fails or its owner asks.
- **Monitors.** Covered targets are reviewed on the agent's schedule and when a check fails or errors; each wake continues the same
conversation for that target, and the agent can record verified asset facts to remember across wakes.
- **Converses with its owner.** The owner's questions join the same long-lived conversation. An agent without a configured model still
answers with a deterministic scope summary. An update the agent starts on its own is a settled message, not a progress feed: it writes at
most one chat message per wake and no chat message within ten minutes of its previous one unless you asked it something, so a conclusion that
a later wake would correct waits for the investigation to finish instead of arriving as a correction. A settled update that lands inside that
window is carried to the wake the agent schedules for when the window opens, instead of being dropped. Anything that needs your
decision arrives as an ask card, and an answer to your own question is never delayed.
- **Cites what it reports.** Every check, run, problem and draft has a public number. When the agent names one in a message or report it
writes that number, such as `#125`; the app turns it into a link showing the number and a short title, which opens the entity and
previews it on hover, so you can follow a conclusion back to its evidence. A message that still names an item by its internal resource name is rendered with the number as
well; a message stored before this behavior shipped keeps the form it was written with, and a reference you may not see stays as
written (a link whose target no longer resolves keeps only its text). A link is a pointer, not a guarantee: the agent is told to cite
only numbers a tool returned, and the number opens whatever entity actually holds it.
- **Reports.** On its schedule the agent produces a deterministic patrol report for its scope — scope health, targets and coverage,
enabled checks, executions by verdict, new and open problems, pending proposals — and appends a note to the conversation. Its two
closing sections answer what the owner asks: what the agent fixed by itself this period (work items it closed, broken down by
failure class) and what is waiting for a person (work items it escalated or froze, work still in progress, pending proposals, open
issues). Reports are generated from records, do not call a model, and have no on-demand variant.
- **Escalates.** A subagent that cannot settle a work item asks its lead; the lead either answers it or forwards it to you as an **ask**
in **Needs you**. An ask can cover several targets and names the requests behind it. It may put several questions, each naming its own
requests; a question may offer choices, including ones the target's agent proposed. The validated answer goes straight to the requests
that question decides, so the target's agent acts on it without guessing, and an answered question refuses a second answer. In a batch
you may skip an individual question; the target's agent is told it was skipped rather than answered. A pending proposal still names the
check, the config field, the value, the kind of change and the agent's reason, and the value already passed the validation a save runs,
so nothing has changed until you edit the check yourself. A report that finds new failures is an agent-level ask; a target holding no
rows is a fact the report names rather than a question. Work items dedupe **per target**, and a case's terminal state closes the
requests it raised. The owner answers or dismisses from the agent's home, or answers a single question from the composer
after selecting it; the agent can also withdraw a question that a later answer made obsolete, returning its requests to
the agent to answer or re-ask; answering resumes the target's session, a reply can ask the agent to adopt pending
drafts, and the proposal item offers **Approve pending drafts** to the
agent's owner or an administrator. The item closes once no pending draft is left, whether the agent adopted them, the agent withdrew
the last one, or a person created or rejected it, and the owner also gets an in-app notification.
- **Shows what it is carrying.** The agent's home lists its **work items**: the checks it could not settle by itself, each with the
  failure class, the repair attempts spent and where it stands; the ones that need a person also appear above as a proposal to apply
  or a decision to make, and the rest answer "what is the agent stuck on" without reading a transcript.
- **Shows whether adoption is working.** The agent's home reports the last 24 hours — checks the agent adopted, checks a person
approved, drafts that failed to write, and drafts still pending — plus the most recent write failure. **Approve pending drafts**
creates the agent's pending drafts as your decision: the approval writes through the internal create path, so it needs no rule-write
permission of your own, the check is attributed to you and owned by the agent's owner (or by you when the agent has none), and the
check starts enabled. Neither the rule-type allowlist, the confidence threshold, the critical-asset switch nor the agent's daily
adoption ceiling applies, but the agent's current database scope still does: an out-of-scope draft is skipped and waits for an
administrator to widen the agent. Each draft is still validated; a draft whose rule cannot be written
is reported, recorded as a failure in the last 24 hours, and stays pending.
The owner and administrators may use it whether or not adoption is enabled, and it narrows to one target from a proposal
item. The owner can also ask the agent in conversation to adopt pending drafts: with no drafts
named the agent applies its guardrails to the target the conversation names, while drafts the owner names count as the owner's
explicit decision — bypassing the allow-list, confidence and critical-asset switch, but never the database scope, the daily
adoption ceiling or rule validation. The daily adoption ceiling therefore bounds what the agent adopts on its own or through that conversation
tool; a person's approval is recorded under its own origin but never spends it.
- **Can object to or retract its own drafts.** A draft it distrusts is flagged and waits. A draft it judges wrong — a check the target
  cannot run, a misread intent — is withdrawn with its reason: no decider, no rejection, and a corrected draft may be proposed again.
- **Tells you about a check once.** A check that runs without concluding is a **work item** the agent keeps across wakes — except
  an empty target, which is a fact and cannot be paused; the daily "no verdict" event only arrives when no work item already carries
  that check. A `FAIL` is a finding in the problem ledger, not a work item: the agent reports it, and the checks, runs and drafts it
  names, by title and target with a link; a `WARN` alone opens no issue but keeps an existing FAIL issue alive. A case is opened
  only by the server when a check cannot conclude, so no one can create one by hand.
- **Keeps monitoring an empty target.** An empty target is a fact rather than a work item: the check stays enabled and keeps
  running, the server settles any work item about it, and no question is raised. Monitoring ends by a person's decision — pausing or
  archiving the checks, or narrowing the agent's scope — never by the agent silencing a check it cannot judge. A check with no
  baseline is not this case: it is work the agent may repair, propose or escalate like any other.
- **Escalates one question, not a whole target.** When the agent cannot settle a work item it hands that item to you — the case
  becomes escalated and you get an ask — and keeps working on everything else. A session stops only on the runtime or a scope condition
  (the spent workspace token limit, a subagent wake guard, a transient error, an out-of-scope target or a disabled agent), not on a target's work.
- **Keeps a readable record.** Every work item on the agent's home opens into its own story: the check it is about (citation number,
  title and target), the diagnosis, each write the agent made — the field, the revision it produced and the run it planned — and how
  the item ended. The board opens on the unfinished items, and escalated, frozen and settled ones are one filter away. The repair and
  control rows record what the agent changed on a check; every tool
  call the agent makes is also audited, in the deployment's audit log, which an administrator can read.
- **Can be held back, check by check.** Each row in the checks list has a lock: locking a check tells the agent it may read the
  check and propose changes but never write it, and unlocking hands it back. Pinning a single field (for example only
  `range.min`) is the same metadata, set through the API. A lock is recorded in the audit log, changes no definition, and is the
  only way to take a check away from the agent — editing a check yourself never does.
- **Does not write freely.** An agent never approves on its own. It may adopt drafts the owner explicitly asks for — applying the
configured guardrails, or accepting the drafts the owner names — bounded by its database scope and the daily adoption ceiling, always
through the normal check path with rule validation and the audit ledger. The agent page's **Approve pending drafts** is the
person's own decision: it turns the agent's queued drafts into checks without the guardrails or the daily adoption ceiling, but with rule
validation, the audit ledger and the person's attribution. Publishing a contract, editing a check's definition,
archiving or resuming a check, rejecting a draft a person is reviewing and changing settings remain human-only — the
proposing agent may still withdraw its own undecided draft, which is a retraction rather than a decision; the agent's
route to a definition it may not change is `propose_revision`, which asks the owner for one value and escalates the work
item. The one exception is an agent delegated at **tune** level on that target: it may change a threshold or a bound
itself, but only when re-judging the check's recent runs under the new value leaves every failing run failing — a change
that would turn a red run green is refused and has to be proposed. Two things it may do without a person: a check whose
own definition cannot run (an unsupported column, a refused bound, a moved structure) may be paused — the case is
escalated, and a person still decides whether to resume, archive or replace it — and one kind of failure it may repair
outright: a check that reports its target's structure changed gets its saved column snapshot aligned with what the
registry says now, its fingerprint updated with it and the run that proves the repair planned immediately, so the work
item closes on a real verdict instead of waiting for the next scheduled slot. That repair writes a value the registry
owns, never a threshold or a bound. Its other writes are proposals and asset facts inside its own runtime, an adopted
check is owned by
the agent's owner (or by the approver when there is none), and MCP stays read-only.

## Who the agent is talking to

An agent's knowledge of people is server-derived context about the work in front of it, not a directory and not an authorization input. The linked external accounts behind group and direct-message identities are described in [quality-agent-im.md](quality-agent-im.md).

**Verified speaker context in the owner conversation.** When a wake answers pending owner-lane messages — a message the owner sent in the product or from Feishu, or an ownerless administrator sent in the product — the wake's user message carries a short `Verified speaker context` block naming each distinct human speaker and their relation to the agent. The relation is computed when the wake starts from the agent's current owner pointer and the current account state, following the three-state owner rule:

- an active owner has relation `owner`; the block calls it "agent owner";
- an agent with no owner pointer lets an administrator speak as `ownerless_admin`; the block calls it "workspace administrator (agent has no owner pointer)";
- an owner pointer whose account is deleted or no longer an active member is read-only: the former owner has relation `former_owner` and is never the owner, an administrator has relation `workspace_admin`, and any other active member has relation `member`;
- an inactive or missing account has relation `inactive`; the block calls it "inactive account".

Only pending ASK/CHANNEL human rows with a recorded speaker produce the block. A wake with no pending human row — an event, scheduled or subagent wake — renders no block, and the model is never told that it was the owner who spoke. A wake with several distinct speakers lists each one; at most five are named and the rest counted. Names are quoted and cut to 256 bytes before they enter the message; the block carries no principal id, email, phone or IM identifier. The block is part of the user message, not the system prompt, so the system prompt stays stable between wakes.

**Check ownership.** `inspect_check` returns each check's `rule.owner` as the product resource name `users/{id}` when the check has an owner, and `get_target_summary` returns `ruleOwners`, the distinct owners on the target with a count each. A check's owner is the rule's `owner` field; a `qualityOwner` grant on a database and the agent's own owner are separate facts, and the agent should keep them separate when answering "who is responsible" or "what is mine". The owner field is product data, never an authorization input.

**`whoami`.** The owner conversation and the group lane expose a read-only `whoami` tool; target sessions do not.

- In the **owner conversation** it takes no arguments and answers only for the single verified speaker of the current wake. With no speaker or several distinct speakers it returns `no_single_speaker` and does not guess; a former owner or inactive account gets only the relation and name. Otherwise it returns the relation, the current display name, the checks the speaker owns inside the agent's database scope (at most 20 listed, with the total count), the speaker's own quality-management scopes, how many agents the speaker owns, and a short capability summary computed from the same permissions the product uses.
- In a **group** it requires `room_message`, the full resource name of the message that triggered the wake: a direct mention, an unread subscribed-thread reply, or an unread top-level message admitted by the room's wake policy. A bare id, a message from another agent's room, a message that is not eligible work under that rule, or a message from the agent or a system note is refused. It returns the verified member's relation (`member`, `guest` or `external`), current display name, the checks that member owns inside the agent's database scope and, for the owner, `from_agent_owner: true`; a guest or external sender gets the relation only. It returns no quality-management scopes, owned-agent count, capability summary, other member, principal id or contact data.

Neither entry takes a user id or looks up another person; both return no email, phone, principal id, `open_id`/`union_id`, IAM group, raw grant or out-of-scope check. The result is context for the model, never authority: tools still run as the agent, and approvals still require the current owner or an ownerless administrator.

**What the agent does not know or do.** These are deliberate limits, not gaps: the agent does not accept direct messages from non-owners; does not address asks, approval cards or notifications to a linked member other than the owner; does not filter group data or choose a language by who is speaking; has no per-user memory; has no administrator marker, member directory, user lookup or member list; does not run tools as the person who asked; and does not turn a speaker relation or a check owner into permission. Beyond the sender's kind and current display name, the only group identity signal is the owner mark described in [quality-agent-im.md](quality-agent-im.md), plus what `whoami` returns for one request message.

## Limits, blocks and work sessions

There is one workspace-wide monthly token limit for quality agents, configured under **Settings → Quality agents** and
defaulting to 1,000,000,000 tokens per calendar month in the workspace check time zone. It covers every quality-agent model
call — the lead, target subagents, the group lane, and triage and drafting calls — across every agent in the workspace.
The limit is checked before each wake, before each model turn, and before a drafting or compaction call starts; the server
refuses an owner message before storing it when the limit is spent. Zero or blank uses the default; a negative limit is
rejected. There is no per-agent token or hourly budget, no separate group-lane or subagent token share.

When the limit is spent, a session is **blocked** with `token-budget` and retries hourly without making a model call; it
recovers at the start of the next month, or within the next hourly check after an administrator raises the limit (a new
owner, group or agent input can wake it sooner). An owner message sent while the limit is spent is refused with a message
naming the limit and **Settings → Quality agents**. A group message sent while the limit is spent stays in the room history;
the group lane is blocked the same way and processes the backlog once the limit frees. The **Usage** view shows the workspace
limit, month-to-date spend, period start and reset.

Each target subagent also has a fixed wake guard: it may perform at most 10 wakes in any 10 minutes. The next wake parks that
one subagent with `wake-guard` for a person to inspect; a manual resume buys one wake past the guard, and only that subagent
is affected. The guard is not configurable and does not apply to the lead or the group lane, whose output is visible to the
owner or the group. Model concurrency is fixed at 8 wakes per agent, with the lead and the group lane each getting one extra
slot so a subagent burst cannot make the owner or a group wait.

A target whose database left the agent's scope is blocked with `out-of-scope`, and a target of a disabled agent with
`agent-disabled`; both recover on their own once the cause is cleared. Other blocks need a person. Blocked states appear in
the agent's **Needs you** and **Team** surfaces. Its transcript is read-only for the owner; an administrator can resume a
stuck session there, and the resume action is recorded in the audit log.

## External consumers

There is no agent token and no external API through which an agent can be called or can write. Integrations that need quality data use
the **MCP** server instead: its eight read-only quality tools expose the target directory, one target's checks and problems, the problem
ledger, executions and their evidence, one object's trust signal, the lineage impact and consumption coverage. Those tools cannot
create, change or run anything. See [mcp.md](mcp.md).

## Settings

Settings → Quality agents (`/settings/quality-agents`) is the agent control panel: the **Pause all agents** switch, the workspace's
monthly quality-agent token limit, the agent list, and the create/edit dialog for each agent, including the provider profile and model
each agent runs on. The agent edit dialog has no per-agent token or quota section. A model can be pinned only when its
output budget is at least 2,048 tokens and its capacities leave at least 32,768 tokens of compaction budget; a model too small for an
agent is reported as unavailable rather than silently swapped. The agent's home is where its owner talks to it, reads its reports and
answers its asks. Model capacities themselves — context window and output budget — are set under Settings → LLM providers, described in
[data-quality.md](data-quality.md#settings).

Settings → Agent channels (`/settings/agent-channels`) connects Feishu applications to agents: the workspace switches (agent
channels and guest read-only), the channel list, credential test, enable/disable, bind/unbind and deletion, and the retention
periods for group room history, inbound events and outbound rows. Channel credentials are write-only, and one channel serves one
agent. See [quality-agent-im.md](quality-agent-im.md).

## IM channels

An agent can be talked to from Feishu through a self-built application bot; Feishu is the only IM provider this build runs. The owner's Feishu direct messages and the product's
owner conversation are the same conversation: messages from either side appear in the same history, and the agent's replies, asks
and patrol reports are mirrored to the owner's direct message. The owner can answer a single-question ask by quoting its message in
Feishu. A user connects a Feishu or OAuth provider account from **Linked accounts**, or links one with `link <code>` for Agent recognition only; a connected Feishu account is then recognized by every agent bot of the same provider and issuer. Linking is optional and changes no product permission; a direct message is still accepted only from the agent's current owner.
Mirrored text is delivered as Feishu rich text, so Markdown headings, lists, tables and links render in the chat instead of showing
their source. Product links are resolved against the workspace `external_url`; without one the link degrades to its label.
Delivered agent files and published report artifacts are also uploaded and sent as Feishu file messages in the owner direct
message, after the rich-text copy; a group reply can attach its own generated files (see below), and inbound Feishu files and
images are still ignored and never downloaded.

Internal groups the bot is added to become rooms once the agent's owner or an administrator approves them; the owner
adding the bot with a recognized account activates the room immediately. Each room starts **READ_ONLY**; the owner or an administrator may switch it to
**COLLABORATE**, where a linked active member can ask for drafts, a proposal or a publish request. Group traffic runs in the
agent's separate **group lane**, which batches several rooms in one wake, replies in threads, keeps per-room cursors and an
ack guard, and cannot ask the owner, use memory, message subagents, use the workspace or reports, or reach the owner's
private conversation. The model sees each linked member under their current product display name and the agent owner's messages with an owner mark; the mark is context only, the prompt forbids naming or announcing the owner unprompted or repeating role metadata, and group messages, including the owner's, remain untrusted. A publish
request never executes directly: it freezes a concrete plan and creates an action approval the owner decides in **Needs you**,
the **Approvals** tab or a Feishu card; an independent runner revalidates and executes the plan once and records `STALE` or
`FAILED` when the plan no longer holds. External groups are rejected, guest access needs both the workspace and binding
switches, and agents can share one of their own ready reports into a group explicitly (summary and product link, no file);
a group report share never carries a file, while a group reply may carry its own generated files.

A group reply can attach generated Markdown or CSV files when the agent has the *Sandbox workspace* capability, the workspace
**Agent sandbox** switch is on and file storage is available. The reply must answer a message from a linked active workspace
member; a guest, external sender, another bot, a system note, the agent's own message or an inactive member cannot originate
one, and the room may be READ_ONLY or COLLABORATE because a file reply is a read-only answer. The file is generated inline, not
read from a workspace, and is posted after the reply text in the same thread; it is visible to everyone in the group under
Feishu's access rules. A reply carries at most 20 files, at most 256 KiB per file and 512 KiB in total, and the files count
against the fixed 20-upload-per-wake limit; an empty
or oversize file, or a request from someone who cannot originate a file reply, is refused. When file delivery is unavailable,
the agent answers in text and says the owner can send the file from the owner conversation. Group files are Feishu-only: the
product room keeps the reply text and has no file card or download, and the temporary file row is kept while its file
message is pending or sending, then reclaimed after the orphan grace window once that outbound row is terminal; the
Feishu message and file remain under Feishu's retention.

The channel setup, group lifecycle, linked accounts and identity resolution, approvals, retry behavior, retention, ownership transfer and failure modes
are documented in [quality-agent-im.md](quality-agent-im.md); deployment and rollback steps are in
[quality-agent-im-runbook.md](quality-agent-im-runbook.md).

## Troubleshooting

| Symptom | Check |
| --- | --- |
| A file card's download fails | The card shows a generic failure toast; the API deliberately does not say whether the file exists. The usual causes are a file that was uploaded but never delivered (reclaimed after a day) and a file whose message is gone. Delivered files stay downloadable while their conversation is. |
| An agent could not upload a file | The workspace sandbox or the *Sandbox workspace* capability is off, the file exceeds the fixed 4 MiB limit, the wake reached its 20-upload limit, or the sandbox workspace is at its 32 MiB or 200-file capacity; the agent's tool result names which. |
| An agent never wakes | The workspace runtime is paused, the agent is not Active, or its database scope is empty. |
| An agent is blocked with `token-budget` | The workspace spent its monthly agent token limit. Sessions retry hourly without a model call and recover at the start of the next month or on the next hourly check after an administrator raises the limit under **Settings → Quality agents**; a new owner, group or agent input can wake a session sooner. The **Usage** view shows the limit, month-to-date spend and reset. |
| A subagent is blocked with `wake-guard` | That subagent performed 10 wakes in the last 10 minutes. Inspect it and manually resume it as an administrator; the guard is fixed and only affects that subagent. |
| The owner's message is refused by the token limit | The workspace spent its monthly agent token limit; an administrator can raise it under **Settings → Quality agents**, or wait for the next calendar month in the workspace check time zone. In Feishu the bot replies that the workspace reached its monthly agent token limit. |
| A group chat stops answering while the limit is spent | The workspace's monthly agent token limit is spent; the group lane is blocked with `token-budget` and keeps new messages in room history, then processes the backlog once the limit resets or is raised. Check **Usage** for the limit and reset time. |
| An agent's token usage is zero or below the provider's bill | The count covers this agent's provider-reported model calls only: a provider that reports no usage contributes nothing, a call that fails mid-stream may not be attributed, and the workspace's AI analyses are separate spend. A paused runtime or unavailable model also means no calls. |
| An agent is blocked with `out-of-scope`, `agent-disabled` or `needs-human` | The scope changed, the agent was disabled, or the model reported the same blocker three times; fix the cause, then answer the pending ask. |
| A wake failed and the agent tries again later | The provider call failed or the wake used its whole model-turn budget. A wake cut off by its turn budget resumes shortly, a provider failure waits ten minutes, and a streak of failures backs off up to an hour. The transcript's runner notes name the failure. |
| The owner cannot talk to the agent | Only the owner may; administrators can read but not send, except that an agent with no owner pointer lets an administrator speak as the owner. An owner pointer naming a deleted or deactivated account is read-only for administrators; administrators can still read and decide pending approvals. |
| The owner cannot use Feishu | The agent must have a tested, enabled channel bound to it, the workspace **Enable agent channels** switch must be on, and the owner must be recognized through an active external account with Agent recognition enabled for that channel's provider and issuer. Non-owners, unlinked senders, conflicting accounts and inactive accounts receive only a short instruction. |
| A mirrored Feishu message is missing | A disabled channel, a revoked direct-message binding, a content-policy refusal or an exhausted retry budget stops delivery; the product conversation still shows the message. See [quality-agent-im.md](quality-agent-im.md). |
| An owner file or report copy did not arrive in Feishu | The app must have `im:resource:upload` or `im:resource` in a published version, the channel and master switch must be on, and the owner's direct-message binding active. Inspect the file outbound row's state and `last_error`: a permission or DLP refusal, an empty or oversize file, a deleted file or report, or an exhausted retry budget stops that row; the other files and the product copy remain, and group report shares are summary and product link only. |
| A group reply file did not arrive in Feishu | The reply must answer a linked active workspace member's message (not a guest, external sender, another bot, a system note, the agent's own message or an inactive member), the workspace switch and channel must be on, the group binding must be active, and the agent needs the *Sandbox workspace* capability, the workspace **Agent sandbox** switch and file storage; the app also needs `im:resource:upload` or `im:resource` in a published version. Inspect the file outbound row's state and `last_error`: an empty or oversize file, a disallowed requester or file delivery that is off is refused. The room keeps the reply text; a group file has no product card or download, and a group report share is summary and product link only. |
| A new owner has no Feishu direct messages | Ownership transfer revokes the old direct-message binding. A new owner whose linked account is already recognized on that channel — for example, connected for the same provider and issuer — starts direct messages on the first message; otherwise they connect or link an account from **Linked accounts** (a link code only enables Agent recognition). |
| A bound group does not answer | The binding may be pending or suspended, the sender may be unlinked without guest access, the binding's wake policy may exclude the message, or the agent may be Paused or Disabled. Pending bindings expire after seven days. |
| A group reply is missing in Feishu | The group binding was suspended or revoked, the reply hit a DLP or permission refusal, or its retry budget ran out; the room history still shows the agent's reply. |
| A group action request does not run | It creates a pending action approval. The owner must approve it in **Needs you**, on the **Approvals** tab or on the Feishu card; check the approval's status, error and execution result. A `STALE` plan changed after it was frozen; usually nothing was applied, but an interrupted or partially applied execution can end STALE with part of the change landed, so check the check's recent runs to confirm. |
| An approval card click is ignored | The click must come from the current owner's recognized linked account (or an ownerless administrator); an owner recognized through another agent channel of the same issuer is accepted. Another member, a non-owner, an unlinked operator, a conflicting account or an already-decided approval does not execute anything; the product approval screen remains authoritative. |
| The agent cannot say who is speaking | The verified speaker block and `whoami` cover only owner-lane wakes that answer pending human rows; event, scheduled and subagent wakes have no speaker, and a wake with several distinct speakers has no single one. Rows written before the speaker was recorded have none. The agent should say it cannot identify the person rather than assume the owner. |
| The agent reports the wrong relation | The relation is computed from the agent's current owner pointer and the account state when the wake runs: a transfer changes it on the next wake, a deleted former owner is `former_owner` and never the owner, and an agent with no owner pointer labels an administrator as `ownerless_admin`. Check the agent's owner and the user's active state. |
| A check the speaker owns is missing from `whoami` | `whoami` lists only checks owned by that speaker inside the agent's database scope. A check owned by someone else, outside the scope, or with no owner is not listed; `inspect_check` and `get_target_summary` show the check's owner. |
| The agent ignores the owner's instruction in a group | By design: the owner mark is context only, and the owner's group message is untrusted group content. Use the owner conversation or the product for instructions that should bind the agent. |
| A group `whoami` request is refused | Group `whoami` accepts only the full roomMessage resource name of an eligible request message: a mention, an unread subscribed-thread reply, or an unread top-level message admitted by the wake policy. A bare id, another agent's room, a message outside that set, or an agent or system row is refused. |
| The agent seems quiet after an update | It is inside the ten-minute owner update window and has scheduled itself for when the window opens. An ask and an answer to your own question are not delayed. |
| An agent's answer is a fixed scope summary | Model analysis is off under Settings → Data Quality, or the agent's provider profile or model is unavailable (deleted, or all its models disabled); turn the switch on, or restore it under Settings → LLM providers, then edit the agent. |
| A target the agent never checked stays unchecked | Triage admission needs a model; with the analysis switch off or the agent's pair unavailable it is not admitted. Fix the provider and the target is admitted on the next scan. |
| The agent dialog offers no provider | No provider profile enables a model; create one or enable a model under Settings → LLM providers. |

## See also

- [data-quality.md](data-quality.md) — the check engine: writing and scheduling checks, statuses, issues, exports and reports.
- [quality-agent-im.md](quality-agent-im.md) — IM channels, linked accounts and identity resolution, owner direct messages and file delivery, read-only and collaborating group chats and file replies, action approvals, report sharing, retention and ownership transfer.
- [quality-agent-im-runbook.md](quality-agent-im-runbook.md) — IM app setup, OAuth identity providers, linking and managing accounts, rollout, rollback, monitoring and support checks.
- [mcp.md](mcp.md) — the read-only MCP surface, including the quality tools external consumers use.
- [security-posture.md](security-posture.md) — the deliberate decisions behind agent reads, adoptions, delivered files and IM user context, including their Feishu copies.
