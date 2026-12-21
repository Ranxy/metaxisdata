# Quality agent Feishu channels

A **quality agent channel** connects one quality agent to one Feishu self-built application, so its owner can talk to the agent from Feishu and read the same owner conversation in the product — including the files and reports it delivers — and bound internal groups can read, ask and — in COLLABORATE rooms — draft, propose or request owner-approved actions. This page covers the Feishu app, the channel settings, linking an identity, owner direct messages and file delivery, group chats and file replies, action approvals, report sharing, ownership transfer, retention and troubleshooting.

The agent runtime itself — prompts, budgets, checks, reports and asks — is described in [quality-agents.md](quality-agents.md). Alerts sent by ordinary **notification** channels are a separate path described in [notifications.md](notifications.md); a Feishu alert bot is not an agent channel.

This build enables **owner direct messages with file delivery, read-only and collaborating group chats with file replies, owner-approved actions, approval-card callbacks and explicit report sharing**. A group agent reads the same quality surface as its owner-facing tools within the agent's database scope. It never writes a check, runs a check, adopts a draft or reaches the owner's private conversation directly: in a COLLABORATE room those requests freeze into a plan the owner approves, and a separate runner executes the plan once.

## Before configuring the channel

Each agent needs its own Feishu self-built application. Feishu exposes one bot identity per application, so one application cannot represent two agents as separate members. The bot's name and avatar are configured in Feishu, not here.

Ask a Feishu administrator to:

1. Create a self-built application with the **bot** capability and the following app scopes:
   - `im:message.p2p_msg:readonly` — receive direct messages.
   - `im:message:send_as_bot` — send direct messages, file messages and group replies.
   - `im:resource:upload` or `im:resource` — upload delivered files (owner direct-message and group reply files) and report copies to Feishu. Either scope is sufficient for the file upload endpoint.
   - `im:chat:readonly` or `im:chat:read` — read bot and chat metadata, including whether a group became external.
   - `im:message.group_msg` and `im:chat.members:read` — receive messages from groups the bot is in and read its chat list for reconciliation. Group chats are unavailable without them.
   Do **not** request `im:message.group_msg.include_bot` or contact email or phone scopes: other bots are ignored, and identity is never resolved by email or phone.
2. Configure **Events and callbacks → Events** to use the **long connection** mode, and subscribe to `im.message.receive_v1`, `im.chat.updated_v1`, `im.chat.disbanded_v1`, `im.chat.member.bot.added_v1`, `im.chat.member.bot.deleted_v1`, `im.chat.member.user.added_v1`, `im.chat.member.user.deleted_v1` and `im.chat.member.user.withdrawn_v1`. No public webhook URL is required. Chat lifecycle event delivery is best-effort; the server also reconciles its bindings against `GET /im/v1/chats` periodically, so a missed lifecycle event is corrected on the next pass.
3. Configure **Events and callbacks → Callbacks** to use the **long connection** mode for `card.action.trigger`. Action-approval cards are buttons on the owner's direct-message card; a click is processed asynchronously after the callback's three-second acknowledgement, and the card is updated through the outbound queue. The product's approval screen remains the authority when the callback is unavailable.
4. Publish the application; a scope added or changed takes effect only in a published version. Make it available to the owner and to the members who will use it in Feishu.

The channel reads the bot identity with the application's credentials. It needs outbound HTTPS access to `open.feishu.cn` and an outbound WebSocket to Feishu's long-connection endpoint.

## Adding and binding a channel

Administrators manage channels under **Settings → Agent channels** (`/settings/agent-channels`).

1. **Create** a channel with a display name, the application's App ID and its App Secret. The secret is encrypted at rest, accepted only on write and never returned by any read. The channel starts **Disabled**.
2. **Test** the channel. This reads the bot identity from Feishu and records the bot name and open ID. A failed test is recorded on the channel and reported in the dialog.
3. **Enable** the channel. Enabling is refused until a test has recorded the bot identity. Turning it off stops its long connection, inbound processing and outbound delivery; stored messages remain.
4. **Bind** the channel to one agent. The agent's owner or an administrator may bind. In this release one channel serves one agent and one agent has at most one channel; binding a second channel to the same agent, or a second agent to the same channel, is refused.

The workspace switch **Enable agent channels** under the same settings page is the master switch. It is off by default: while it is off the server opens no long connection and processes no inbound event or outbound message, even if individual channels are enabled. The switch is not a credential: a channel enabled while the master switch is off starts when the master switch is turned on.

Unbinding a channel revokes its live conversation bindings, archives its group rooms, drops their thread subscriptions, cancels pending outbound messages and cancels pending action approvals; it does not delete the Feishu application or the stored conversations. Deleting a channel does the same before removing its bindings, queued messages and identity mappings. Existing owner conversation history remains in the product.

The channel's **Group chats** card on the agent's Channels tab lists its group bindings and lets the owner or an administrator approve, resume, suspend or revoke one and change its policies. A group binding's lifecycle is described under **Group chats** below.

## Linking your Feishu account

An inbound Feishu identity is resolved only by `(channel, open_id)`. A Feishu `union_id` is stored as an auxiliary fact and never grants access; email, phone and display name are never used. Feishu OAuth is not enabled in this release.

1. Open the agent's **Channels** tab (`/data-quality/agents/{workspace}/{id}/channels`) and choose **Connect Feishu**.
2. Generate a one-time link code. The code is valid for ten minutes and can be used once. Generating a new code retires an earlier unused code for the same member and channel.
3. In Feishu, send a direct message to the agent bot containing exactly `link <code>`, for example `link ABCD2345`.
4. Choose **Check link status** on the Channels tab. The tab shows the linked Feishu display name after the binding is consumed.

The bot answers a successful link in the same direct message. If the member is the agent's current owner, the link also activates the owner direct-message binding, so later mirroring starts from the next message. A non-owner member can link their identity, but direct messages are still accepted only from the owner; a linked member can take part in bound groups as a member.

An invalid, expired, already-used or mismatched code answers with a short instruction and does not create a binding. A Feishu account already linked to another member is refused. Unlinking on the Channels tab revokes the identity; if the caller was the owner, the owner's direct-message binding and pending messages are revoked too.

## Owner direct messages

The owner's direct-message conversation and the product's owner conversation are the **same conversation**:

- A message the owner sends to the bot is appended to the owner lane with origin **Channel** and wakes the agent. It is visible on the agent's conversation page.
- A message the owner sends in the product is mirrored to the bot. The owner's question, the agent's reply, asks, patrol reports and other owner-visible notices all mirror. Mirrored Markdown is delivered as Feishu rich text; product-root links are rewritten to the workspace `external_url`, and degrade to their labels when no external URL is configured.
- Delivered files travel with their message. After the rich-text copy (or its ordered text chunks), the server uploads and sends each report artifact and each attached agent file as a separate Feishu file message: report artifacts first, in the order the message delivered them, then attached files in their display order. A message with no prose sends its short placeholder text first (the ready report title, or that the agent sent an attachment). An attached file is a workspace file the agent uploaded and attached to an owner reply or its published report. A report artifact is sent as a Markdown or HTML file named from the report title plus `.md` or `.html`; when the title already ends with that extension, it is not added twice.
- The report page and product link remain the report's product delivery, and product access rules are unchanged. The Feishu file is an additional copy visible to the direct-message participants under Feishu's access and retention rules. The owner's direct message carries its files and report copies; a group reply may carry its own generated files (see **Group reply files**), while a group report share never carries a file. No anonymous report link is minted.
- A message that arrived from Feishu is **not** sent back to Feishu. Bot-authored messages are ignored on the inbound path, so a reply cannot trigger another reply.
- Linking does not backfill history. Only messages written after the owner's direct-message binding becomes active are mirrored.

The owner can reply to an ask by quoting the ask message in Feishu. A single-question ask accepts the reply as a custom answer. A multi-part ask must be answered in the product's **Needs you** surface; the bot answers with a short instruction instead of guessing which part the reply answers. A quote that points at another message is ordinary conversation.

A direct message from someone who is not linked, whose linked account is no longer active, or who is not the current owner receives a short instruction once per ten minutes and exposes no agent data. A linked non-owner is told to use a group, or to ask the owner. Messages that are not text, and messages from bots, are ignored; inbound files, images and other non-text messages are never downloaded.

The owner conversation's hourly message limit and advisory lock apply equally to product and Feishu turns. A turn that exceeds the limit answers with a short notice and is not retried. The agent's reply is generated by the normal wake; the owner's direct message does not run a model inside the channel callback.

## Group chats

The owner adds the agent's bot to an internal Feishu group. A group binding belongs to the agent and the channel; one channel can serve several groups, and each group is one room.

### Joining and approval

- When the agent's linked **owner** adds the bot (or owns the group), the binding becomes **Active** immediately and the bot posts one short welcome.
- When anyone else adds the bot, the binding starts **Pending** and the agent stores and answers nothing in that group. The agent's owner (or an administrator when the agent has no active owner) approves or revokes it from the Channels tab; approval activates the binding and posts the same welcome. A pending binding whose approval window (seven days) elapses is revoked and the owner is notified.
- An **external** group (a chat Feishu marks external, or a group that later becomes external) is a hard reject: no binding is created, a stale binding is revoked immediately, pending outbound replies are cancelled and the room is archived. The bot never sends data into an external group.
- A dissolved chat, a bot removed from the group and a group missing from the bot's chat list revoke the binding the same way. A chat that was revoked is not re-bound by reconciliation; adding the bot again creates a new binding and room.
- Reconciliation runs about every ten minutes for each enabled, bound channel. It creates bindings for chats the bot is in but the product has not seen, refreshes titles, promotes a pending binding when the chat's owner is the linked agent owner, expires pending bindings, and revokes bindings whose chat is gone, external or dissolved. A failed chat-list read revokes nothing.
- When the agent is **Paused**, its active group bindings are **Suspended** and pending action approvals are cancelled; group messages are not stored and do not wake it, and a mention gets a short rate-limited notice. Starting the agent resumes only the bindings that pause suspended, leaving an owner's manual suspension in place. When the agent is **Disabled**, all its conversation bindings are revoked, group rooms are archived, thread subscriptions are dropped, pending deliveries are cancelled and its principal is deactivated; the history remains in the archived rooms until retention removes it.

### What is stored and what wakes the agent

The binding's **wake policy** decides which eligible messages count as new work:

- **All** (default) — every eligible human top-level message, every direct mention and every reply in a subscribed thread.
- **Owner all** — only top-level messages from the agent's owner, plus direct mentions and subscribed threads.
- **Mention only** — only direct mentions of the bot and subscribed threads.

`@all` is never treated as a mention of this bot. Messages authored by the bot itself, system messages and other bots are ignored. The binding's **storage policy** controls history: **Full room** (default) keeps every readable human message; **Relevant only** keeps only messages that can wake the agent.

Who counts as an eligible sender is decided from the product account, never from a Feishu display name or email:

- A **linked, active member** is a user; their messages can wake the agent under the wake policy.
- An **unlinked member** is a guest only when the binding's **Allow guests** switch and the workspace **Feishu guest read-only** switch are both on. A guest message can wake the agent and the agent reads the room like any other request, but the guest must be answered read-only and has no product view or account identity in the room.
- An **unlinked or deactivated user without guest access** is external: in Full room their message is kept as room history marked External and is never relevant; in Relevant only it is dropped. They never reach the model as a request. A mention from them receives one short link instruction per ten minutes, never a quality answer.

Thread replies are linked by Feishu's `thread_id`, falling back to the message being replied to when the first reply carries no thread id. The agent subscribes to a thread when it is mentioned in it, when it replies in it, or when it authored the thread root; later replies in a subscribed thread wake the agent without another mention. A message from an ineligible sender cannot subscribe the agent to a thread. `@all`, system notes and other bots never wake the agent.

### How the agent answers a group

Group traffic goes to the agent's **group lane**, a single session per agent that batches all bound groups; it is separate from the owner's lead conversation.

- One wake handles up to five rooms with three messages each in the batch prompt; rooms beyond that are listed with their unread count and cursor so the agent can pull them with its room tools. The batch names each room, message, sender kind, binding policy and subscribed-thread updates.
- The agent can read a room, read a subscribed thread, list its subscribed threads, reply in a room or thread, and acknowledge a room or a thread. A reply carries the room version it was based on; if newer messages arrived meanwhile the reply is refused with those messages and the agent decides again. A successful reply advances the agent's cursor for that room and queues one outbound Feishu reply in the thread of the message it answers. A reply may also carry generated files; see **Group reply files**.
- **Ack guard.** A room acknowledgement is refused while a subscribed thread in that room still has unread replies; the agent must acknowledge the thread first. Acknowledgements are monotonic, and silence is a valid answer: an agent can acknowledge a room without posting.
- In a **READ_ONLY** room the group lane can only read, answer or stay silent. In a **COLLABORATE** room it may also draft checks, propose a change, or request a publish action; those request tools never execute and need the room and the human message that asked (see **Collaboration and action approvals**). The lane still cannot ask the owner, use memory, message subagents, use the workspace or reports, or reach the owner's private conversation.
- Group wakes share the agent's hourly budget through a separate group-lane share, so a busy group cannot starve the owner conversation or the target sessions, and a target session storm cannot block the group lane. The owner lane always runs first when both are due.
- A group reply is sent as a thread reply to the message that triggered it; a chat that does not support threads receives the same text and files as normal messages instead. The outbound queue keeps its chunks ordered, idempotent and retried as described below, and paces one chat to about five messages a second.

### Group reply files

A group reply can attach generated **Markdown or CSV files** to answer a request, in addition to its required reply text. The file text is generated inline with the reply, not read from a workspace, and the files are delivered as Feishu file messages after the reply text in the same thread. Each file is its own outbox row with its own idempotency key, attempt count, backoff and `last_error`; a failed file does not cancel the reply text or the other files.

- **Who can originate one.** A file reply must answer a message from a linked active workspace member; a top-level reply cannot carry files. A guest, an external sender, another bot, a system note, the agent's own message or an inactive member cannot originate a file reply. The room may be **READ_ONLY** or **COLLABORATE**: a file reply is a read-only answer, not a publish action. A guest still gets normal text answers; the posted file is visible to everyone in the group under Feishu's access rules.
- **Enablement.** File replies need the agent's *Sandbox workspace* capability, the workspace **Agent sandbox** switch on and file storage configured on the deployment. The group lane still has no memory, ask/request, subagent, workspace, report or owner-DM tool, and a file reply does not read a workspace. When file delivery is unavailable, the agent answers in text and says the owner can send the file from the owner conversation.
- **Limits.** A reply carries at most the workspace's per-message file limit (default 5, hard ceiling 20) files, at most 256 KiB per file (or the workspace's lower per-file quota) and 512 KiB in total; the files count against the agent's per-wake and daily upload quotas. An empty or oversize file, a request from someone who cannot originate a file reply, or file delivery that is off is refused.
- **Feishu-only.** The group room's product copy is the reply text: a group file has no product file card and no product download. The temporary quality-agent file row is kept while its file outbound row is pending or sending, then reclaimed after the orphan grace window (about a day) once that row is terminal; the Feishu message and file remain under Feishu's retention.

Group **report shares** remain owner-initiated summary and product link only, never a file. Owner-direct-message report artifacts and attached agent files still upload as before; inbound Feishu files, images and other non-text messages are still ignored and never downloaded.

### Collaboration and action approvals

A binding's **policy** is **READ_ONLY** by default and may be switched to **COLLABORATE** by the owner or an administrator on the Channels tab. The policy is per room, not per agent: one agent can answer read-only in one group and collaborate in another.

- **Propose** — in a COLLABORATE room, a linked active workspace member can ask for `draft_checks` (concrete pending drafts for an explicit target) or `propose_revision` (a validated change to one field of one check). Both require `room` and `request_message_id`, the human room message that asked for the work. A draft belongs to the agent; a proposal is recorded for the owner and does not change the check.
- **Publish requests** — `run_check`, `repair_check`, `control_check` (`PAUSE` only in this release) and `adopt_pending_drafts` never execute. They freeze a concrete plan and create a pending **action approval**. The frozen plan names the target, case/check, field with current and proposed values, the exact draft ids (or the target's current pending draft set), expected rule revision, target schema hash, case state/attempts, rule state, manual lock, pinned fields and participation. `adopt_pending_drafts` refuses an empty set and bounds the frozen set to twenty drafts.
- **Who may request** — only a message authored by an active linked product member in that room is a valid `request_message_id`; the server resolves the requester from that message. A guest, external sender, another bot, a system note or the agent's own message is refused; the room must be ACTIVE and COLLABORATE. The same room, requester, action and frozen plan reuse one active approval while it is pending, approved or executing.
- **What the group sees** — the request posts a deterministic agent room message saying an action approval was requested and is waiting for the owner. The model receives `action_approval_requested` plus the approval name and whether it was newly created; it must not claim the action ran. The request expires after 24 hours.
- **Owner decision** — the owner sees the approval in **Needs you**, on the agent's **Approvals** tab and its detail page, through a `QUALITY_AGENT_ACTION_APPROVAL` notification, and — when Feishu is linked — as a direct-message card with Approve and Deny buttons. Only the current owner (or an administrator while the agent has no active owner) may decide. A group member, another linked user or a group-owner cannot approve by saying "yes", and the model has no approve tool. A card button carries only the approval id and the decision; the operator is resolved from the channel's linked identity and re-checked against the current owner. Repeated clicks are idempotent, and the card is refreshed after the decision or execution.
- **Independent execution** — after approval, a background approval runner claims the plan, re-reads every frozen fact and executes it once through the ordinary application verbs. Run/repair budgets still apply; a control action uses the repair budget; adopting drafts is the owner's human approval, so it bypasses the automatic adoption guardrails and daily ceiling while still enforcing the database scope and rule validation. If a target, check, case, lock, pin, participation, binding or draft set changed, the plan ends **STALE** with the reason. Normally nothing is applied; an interrupted or partially applied execution (for example a pause whose case escalation lost a race) can end STALE after part of the change landed, so the check's recent runs are the evidence. A budget or validation refusal ends **FAILED**; a transient error is retried after the execution lease, and exhausted attempts end FAILED.
- **Result** — the runner posts a deterministic agent message in the group (executed, failed, or not applied or not confirmed because stale), updates the card and records the outcome in the group lane's context. An audit row records the frozen plan, requester, approver, group, execution result and error; it is written after the outcome commits, and a failed audit write is logged rather than replaying the action. The owner can also see the execution result and error on the approval detail page.
- **Cancellation and expiry** — suspending or revoking the group, making it external or dissolved, downgrading its policy to READ_ONLY, unbinding or deleting the channel, and pausing or disabling the agent cancel PENDING and APPROVED approvals; an already EXECUTING plan is allowed to finish. An undecided approval expires after 24 hours. The approval runner expires undecided approvals and refreshes their cards on its next pass. A lifecycle cancellation makes the approval final in the product; a click on an old card refreshes it when the channel still delivers callbacks, and after an unbind or revoke the card may stay until the owner opens the product. A lifecycle cancellation writes no separate audit row and does not increment the `cancelled` metric; the request, decision and execution audit rows remain in the ledger.
- **Owner transfer** — pending approvals address the current owner. The transfer transaction updates the approver snapshot, so the previous owner loses the decision and the new owner sees and decides the pending items; the group bindings and their policy remain with the agent.
- **Isolation** — the group lane still has no memory, ask/request, subagent, workspace, report or owner-DM tool, and no `record_asset_fact`, `escalate_case`, `flag_proposal` or `withdraw_draft`. It reads only the agent's database scope and its rooms; a group reply may attach generated files inline under the group file rules, without a workspace tool. The group lane never writes a check itself; only the approval executor does, and only after the owner decided the frozen plan.

### Report sharing and Ask quote replies

The owner can share one of the **agent's own ready reports** into an active bound group from the report page's Share dialog or the `ShareQualityAgentReport` RPC. The server posts one deterministic agent message carrying the report title, a bounded summary and, when `external_url` is configured, a product link to the report. The report share is summary and product link only: no report file or attachment is uploaded with it, and no anonymous report link is minted. Group members still need product access to open the report. The share is owner-only (or an ownerless administrator), is audited as `qualityAgent/reportShare`, and two shares of the same report to the same group within one minute converge on one message. Only the owner's direct message carries report copies and attached agent files; a group reply can carry its own generated files, but a group report share never does.

An owner can answer a **single-question** ask by quoting the ask's mirrored message in Feishu; the reply is mapped to that ask as a custom answer. A multi-question ask still has to be answered in the product's **Needs you** surface; a quoted reply to it receives a short instruction instead of guessing which question it answers. A quote that points at any other message is ordinary conversation.

### Read-only conversations and membership notes

The agent's **Conversations** tab (`/data-quality/agents/{workspace}/{id}/conversations`) lists its rooms — the owner direct message and its bound groups — with unread count, last message and binding status, and opens one room read-only at `/conversations/{conversation}`. The conversation view shows sender kind (member, agent, system, guest, external) and mentions, loads older messages and refreshes for new ones; it has no input box. Only the agent's owner and administrators may read conversations; group members have no product-side view in this release.

Room history also records system notes for a rename and for group membership changes; system notes never wake the agent. The agent's **Approvals** tab (`/data-quality/agents/{workspace}/{id}/approvals`) lists its action approvals with a status filter, and an approval's detail page shows the frozen plan (target, check, current → proposed, draft ids), requester, source group, risk/impact, expiry, decision and execution result. **Needs you** shows pending approvals beside the owner's asks; the two approval kinds are separate surfaces: an action approval is never shown as a draft-approval ask.

## Outbound delivery and retries

Mirrored messages and channel notices are written to a durable outbound queue in the same transaction as the owner conversation or the room reply. For text, the queue splits long Markdown into ordered chunks and assigns each chunk a retry-stable idempotency key; a retry cannot deliver the same chunk twice. Each text chunk is sent as a Feishu rich-text post, so Markdown and rewritten product links render in the chat.

An owner message that carries report artifacts or attached files queues one further row for each file after its text rows: report artifacts first, then attached files. A group reply that attaches generated files queues one further row for each file after its text rows, in the order the files were attached; those rows post in the reply's thread. Every file row is its own durable outbox row with its own idempotency key, attempt count, backoff and `last_error`; it uploads the file and sends it as a Feishu file message. A retry uploads and sends the file again. On a first delivery the text arrives first; for an owner message, report artifacts follow and then attached files, while a group reply's files follow the reply text in the order they were attached. A retrying row does not hold back the rows after it. Owner direct messages and eligible group replies queue file rows; other group traffic never does. The product file card or report stays available whatever an owner file row does; a group file has no product attachment, and the room keeps the reply text.

- A rate-limited or transient upload or send failure is retried with backoff, respecting the server's retry hint when one is present, up to six attempts. A terminal failure is recorded on the row and visible as the channel's or message's failure. Each file row retries on its own; one failed file does not cancel the text or the other files.
- A content-policy (DLP), permission, invalid-message or other permanent refusal is not retried. For a file row, a missing upload permission, an empty or oversize stored file, or a file or report that was deleted before delivery is recorded on that row with its `last_error`. An owner file's product copy remains available in the agent conversation; a group reply file has no product copy, and the room keeps the reply text.
- A reply that cannot be sent into a thread falls back to a normal message in the same chat.
- On success, the Feishu message id is recorded on the outbound row; for a room message it is also recorded on the room message, which is what lets a quote reply reach the ask it quotes.

Group traffic uses the same queue. A group reply that attaches generated files queues its file rows after the reply text; group welcomes, action-approval notices and result messages, shared report summaries and rate-limited guidance notices are text or card rows and never carry files. Group file rows use the same `file` outbound metric kind and per-file retry rules as owner file rows. Action-approval cards are sent to the owner's direct message; after a decision or execution the card is refreshed by a **card-update** row that patches the same Feishu message, or, when the original card was still queued or already failed, by a fresh decided card. A card-update row whose approval has moved to a newer revision is cancelled before delivery, so an older state cannot overwrite a newer card. A group binding's suspension or revocation cancels its pending rows; a channel unbind, agent disable or owner transfer cancels the owner direct-message rows, including queued file rows, explicitly. The queue is processed by the same runner as inbound events. Messages are not delivered while the workspace master switch or the channel is off.

## Owner transfer

The **Channels** tab and the agent's row under **Settings → Quality agents** both offer **Transfer ownership**. The current owner or an administrator may transfer; a new owner must be an active member.

The transfer is one transaction:

- The agent's owner pointer and the agent's reports, including patrol artifacts, move to the new owner.
- The owner conversation history stays with the agent and is readable by the new owner. The previous owner loses access to it and to the reports immediately. An administrator who was the previous owner keeps only administrator reads.
- The previous owner's Feishu direct-message binding is revoked and pending outbound messages, including queued file messages, are cancelled. Feishu's own direct-message history is not copied, and messages and files already delivered remain in the previous owner's Feishu chat under Feishu's retention. The new owner links Feishu and starts a new direct-message binding; any remaining ask is answered by the new owner.
- Group bindings stay with the agent. The new owner sees and manages them on the Channels tab; the previous owner loses owner access, and if they were linked in Feishu they remain only an ordinary linked member of those groups. A group policy of **Owner all** follows the agent's new owner.
- Pending action approvals move with the agent: the transfer updates their approver snapshot in the same transaction, so the previous owner can no longer approve or deny them and the new owner sees and decides them in **Needs you** and on the Approvals tab. The old owner's Feishu card is not re-sent to the new owner; a new request after the new owner links gets a fresh card.

Changing the owner through `UpdateQualityAgent` is refused; use `TransferQualityAgentOwnership`. This prevents a transfer from skipping the report move, the outbound cancellation and the direct-message revoke.

If the owner account was deleted, owner actions in the product fall back to workspace administrators, matching the rest of the agent surface. Feishu direct messages are not accepted for an ownerless agent, because the sender is matched to a current owner; the next owner assignment transfers ownership normally and the new owner links Feishu.

## Retention

Workspace administrators set three retention periods under **Settings → Agent channels**; zero means the server default and values above the ceiling are clamped:

- **Group room history** — default 90 days. The cleanup pass removes only messages the agent has already processed and never removes unread work, unread thread replies, or a thread root that still has a subscription. A revoked group's room is archived and its history remains readable to the owner until retention removes it.
- **Inbound event bodies** — default 30 days after the event became terminal. A failed event still inside its retry budget is kept until it is terminal.
- **Outbound message rows** — default 30 days after a terminal state. Pending and in-flight rows are never removed. A file message is one outbound row and ages out on the same schedule; an owner file or report it copied keeps its own product retention, and the Feishu message remains in the chat under Feishu's retention. A group reply file has no product attachment: its temporary file row is kept while its file outbound row is pending or sending and is reclaimed after the orphan grace window (about a day) once that row is terminal, while the Feishu message and file remain in the group under Feishu's retention.

Channel retention cleanup runs about once an hour while the master switch is on. It does not run while the switch is off, so turning the switch off retains stored rooms, events and terminal outbound rows; turning it on resumes aging them out. The maintenance pass separately reclaims unreferenced quality-agent file and report rows on its own schedule, regardless of the channel switch; a file whose outbound row is still pending or sending stays.

Action approvals are permanent audit records in this release and are not deleted by the retention sweep; their frozen plan, decision and execution result stay visible on the approval page. A shared report message is ordinary group room history and ages out with the room; a report copy sent to the owner's direct message is an outbound file row and ages out with the outbound rows. The report itself follows the report retention described in [reports.md](reports.md).

## Operations and limits

- **One server replica.** The Feishu long connection is owned by the single server process. The event inbox, outbound queue, room history and conversation bindings are in PostgreSQL, so a restart resumes from them, but a second replica would open a second long connection and duplicate processing.
- **Approval execution is a separate runner.** A dedicated approval runner polls approved plans about every two seconds, claims them with a lease, and executes them independently of the model and the chat session. An approval left EXECUTING by a crash is reclaimed after the lease and revalidated before it runs again; an action already applied makes the retry STALE rather than executing twice.
- **Inbound events** are stored once per `(channel, event id)` before processing. A retried event is a no-op; a malformed or unsupported event is marked ignored. Processing happens off the long-connection callback, so the acknowledgement does not wait for the agent. Verification and card tokens are removed from stored event bodies.
- **Retries** use backoff from one minute to six hours; an event or outbound row that exhausts its attempts stays failed with its last error. The channel's `last_error` records credential, connection and test failures.
- **Metrics** expose inbound event results (`metaxisdata_agent_channel_events_total`), outbound deliveries by kind and outcome (`metaxisdata_agent_channel_outbound_total`; `file` counts owner and group files and report copies), open long connections (`metaxisdata_agent_channel_connections`), undelivered outbox rows (`metaxisdata_agent_channel_outbound_pending`), group message outcomes (`metaxisdata_agent_group_messages_total`), group binding transitions (`metaxisdata_agent_group_bindings_total`), group-lane wakes (`metaxisdata_agent_collab_wakes_total`), batch size (`metaxisdata_agent_collab_batch_rooms`, `metaxisdata_agent_collab_batch_messages`), room cursor lag (`metaxisdata_agent_room_cursor_lag_messages`), the unread group backlog observed by the last reconcile (`metaxisdata_agent_group_unread_messages`), action-approval events (`metaxisdata_agent_action_approvals_total` with `created`, `existing`, `approved`, `denied`, `expired`, `executed`, `failed`, `stale`) and the pending approval backlog (`metaxisdata_agent_action_approvals_pending`) on the deployment's Prometheus endpoint. Labels are closed sets; an unknown value is counted as `other` rather than growing a series.
- **Owner file messages.** Feishu accepts a non-empty file up to 30 MB and the server sends it as a generic stream file message, so Feishu does not play it as audio or video. The agent's own limits are lower: an uploaded file is capped by the workspace file quota (default 4 MiB per file, hard ceiling 4 MiB) and a published report artifact at 256 KiB. An empty or oversize file fails its file row with `last_error`; the product copy remains. Owner direct messages and eligible group replies receive files; other group traffic does not.
- **Group reply files.** A group reply can attach generated Markdown or CSV files only when the agent has the *Sandbox workspace* capability, the workspace **Agent sandbox** switch is on and file storage is available; it carries at most the workspace's per-message file limit (default 5, hard ceiling 20) files, 256 KiB per file (or the workspace's lower per-file quota) and 512 KiB in total, counted against the agent's per-wake and daily upload quotas. Group files are Feishu-only: the room keeps the reply text, there is no product file card or download, and the temporary file row is kept while its file outbound row is pending or sending, then reclaimed after the orphan grace window once that row is terminal, while the Feishu message and file remain under Feishu's retention. See **Group reply files** for eligibility and refusals.
- **Storage.** Owner and group room messages, inbound event bodies and outbound rows stay in the metadata database and age out under the retention periods above, so backups include channel history and queued messages up to those periods. The database credential key protects app secrets and access tokens are never stored.
- **Logs** carry the channel id, event id, outbound id and error; they never carry the app secret, a link code or message content.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Channel cannot be enabled | Run **Test** first. Enabling requires the bot identity recorded by a successful test, and changing the App ID or Secret clears it. |
| The server does not connect to Feishu | The workspace **Enable agent channels** switch and the channel's own status must both be on, and the channel must be bound to an agent. Check that the server can reach Feishu and that the app's long-connection event mode is published. |
| No reply after a direct message | The sender must be linked and be the current owner, and the agent must be Active with model analysis and a usable provider. A direct message from anyone else gets only the short instruction. |
| The owner's Feishu message is missing in the product | Look for the channel's inbound event row and its error; an unlinked sender, a group message in an unbound group, a bot message or a non-text message is intentionally ignored. |
| A message did not arrive in Feishu | Inspect the outbound row's state and `last_error`: a disabled channel, revoked binding, DLP refusal or exhausted retry budget stops delivery while the product copy remains. |
| An owner file or report copy did not arrive in Feishu | The app needs `im:resource:upload` or `im:resource` in a published version; the workspace switch and channel must be on and the owner's direct-message binding active. Inspect the outbound file row's state and `last_error`: a permission or DLP refusal, an empty or oversize file, a deleted file or report, or an exhausted retry budget stops that row; the other files and the product copy remain, and group report shares are summary and product link only. |
| A group reply file did not arrive in Feishu | The reply must answer a linked active workspace member's message (not a guest, external sender, another bot, a system note, the agent's own message or an inactive member), the workspace switch and channel must be on, the group binding must be active, and the agent needs the *Sandbox workspace* capability, the workspace **Agent sandbox** switch and file storage; the app also needs `im:resource:upload` or `im:resource` in a published version. Inspect the outbound file row's state and `last_error`: an empty or oversize file, a disallowed requester or file delivery that is off is refused. The room keeps the reply text; a group file has no product card or download, and a group report share is summary and product link only. |
| Link code fails | Codes expire after ten minutes and are single-use; generating a new code retires an earlier unused one. A Feishu account already linked to another member must be unlinked there first. |
| A quote reply did not answer an ask | The quoted message must be the ask's own mirrored message, the ask must still be open, and the ask must have one question. Multi-part asks are answered in **Needs you**. |
| A new owner sees no direct messages | Ownership transfer revokes the old direct-message binding. The new owner must connect Feishu and send `link <code>` again. |
| Reports moved, but the old owner still sees the agent | An administrator membership still grants administrator reads. Only owner access is removed by the transfer. |
| The bot is in a group but nothing happens | The group binding may be pending, suspended or missing. A missed bot-added event is picked up by the next reconcile pass; check the agent's Channels tab. External and dissolved groups are rejected by design. |
| A pending group is never answered | Pending bindings store nothing and wake nothing until the agent's owner or an administrator approves them on the Channels tab. Pending bindings expire after seven days. |
| A group message does not wake the agent | Check the sender is a linked active member (or a guest with both switches on), the binding's wake policy, and whether the agent is Paused or Disabled. Unlinked senders are history only and get one guidance notice when they mention the bot. |
| The agent does not answer in a group | The group lane needs a model through the agent's provider profile and is bounded by the agent's hourly budgets; inspect the agent's group conversation and budget state, and the outbound row when a reply was queued. |
| A thread follow-up was ignored | The agent subscribes to a thread when mentioned in it, when it replied there, or when it authored the thread root. A reply in a thread the agent never joined is room history only. |
| A group became external | A hard reject revokes the binding and cancels queued replies; the room is archived. Adding the bot again after the group becomes internal creates a new binding. |
| Guests are not answered | Both the workspace **Feishu guest read-only** switch and the binding's **Allow guests** switch must be on. Guests receive read-only answers and have no product view. |
| A group request says the room is read-only | The binding's policy is **READ_ONLY**. The owner or an administrator must switch it to **COLLABORATE** on the Channels tab; the owner can still use the owner direct message for write actions. |
| A publish request did not execute | It creates a pending action approval, not an execution. Check **Needs you**, the Approvals tab or the approval card: the owner must approve it. A denied, expired or cancelled approval runs nothing; a `STALE` result means the target, check, case, lock, pin, participation or draft set changed before execution and the plan was not applied. |
| An approval card click does nothing | The click must come from the current owner's linked Feishu account (or an ownerless administrator); another group member, a non-owner or an unlinked operator is ignored. If the card is old, its state may already have changed; open the approval in the product. Card updates are asynchronous, so allow a moment for the card to refresh. |
| The approval card was not sent | The owner must have linked Feishu and have an active direct-message binding; without one, approvals still appear in **Needs you**, as notifications and on the Approvals tab. |
| An approved action ended FAILED | The owner-approved plan was revalidated; a budget refusal, a rule validation failure or a provider/database refusal is recorded as the approval's error and in the group result. A transient execution failure is retried after a lease. |
| An agent is paused and groups stopped answering | Pausing the agent suspends its active group bindings and cancels pending approvals; starting it resumes only the bindings the pause suspended. A group the owner suspended manually stays suspended until approved. |
| Sharing a report to a group failed | Only one of the agent's own ready reports can be shared, and the target must be an active bound group. A group report share is summary and product link only, never a file; a group reply may carry its own generated files. Group members still need product access to open the link, and no public report link is created. |

## See also

- [quality-agents.md](quality-agents.md) — the agent runtime, owner conversation, group lane, asks, reports and budgets.
- [quality-agent-im-runbook.md](quality-agent-im-runbook.md) — configuring the Feishu app, rollout, rollback, monitoring and support checks.
- [data-quality.md](data-quality.md) — the check engine behind the agent.
- [reports.md](reports.md) — reports, sharing, public links, comments and report retention.
- [security-posture.md](security-posture.md) — the accepted security decisions for channels, owner direct messages and file delivery, group chats and file replies, action approvals, report sharing, retention and transfer.
