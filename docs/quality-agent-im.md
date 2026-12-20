# Quality agent Feishu channels

A **quality agent channel** connects one quality agent to one Feishu self-built application, so its owner can talk to the agent from Feishu and read the same owner conversation in the product, and bound internal groups can talk to the agent read-only. This page covers the Feishu app, the channel settings, linking an identity, owner direct messages, group chats, ownership transfer, retention and troubleshooting.

The agent runtime itself — prompts, budgets, checks, reports and asks — is described in [quality-agents.md](quality-agents.md). Alerts sent by ordinary **notification** channels are a separate path described in [notifications.md](notifications.md); a Feishu alert bot is not an agent channel.

This build enables **owner direct messages and read-only group chats**. Group collaboration (drafting, proposals and approvals) and Feishu card callbacks are not enabled: group chats are read-only and card callbacks are ignored. A group agent reads the same quality surface as its owner-facing tools, within the agent's database scope.

## Before configuring the channel

Each agent needs its own Feishu self-built application. Feishu exposes one bot identity per application, so one application cannot represent two agents as separate members. The bot's name and avatar are configured in Feishu, not here.

Ask a Feishu administrator to:

1. Create a self-built application with the **bot** capability and the following app scopes:
   - `im:message.p2p_msg:readonly` — receive direct messages.
   - `im:message:send_as_bot` — send direct messages and group replies.
   - `im:chat:readonly` or `im:chat:read` — read bot and chat metadata, including whether a group became external.
   - `im:message.group_msg` and `im:chat.members:read` — receive messages from groups the bot is in and read its chat list for reconciliation. Group chats are unavailable without them.
   Do **not** request `im:message.group_msg.include_bot`, contact email or phone scopes, or `im:resource`: other bots are ignored, identity is never resolved by email, and files are not uploaded to Feishu.
2. Configure **Events and callbacks → Events** to use the **long connection** mode, and subscribe to `im.message.receive_v1`, `im.chat.updated_v1`, `im.chat.disbanded_v1`, `im.chat.member.bot.added_v1`, `im.chat.member.bot.deleted_v1`, `im.chat.member.user.added_v1`, `im.chat.member.user.deleted_v1` and `im.chat.member.user.withdrawn_v1`. No public webhook URL is required. Chat lifecycle event delivery is best-effort; the server also reconciles its bindings against `GET /im/v1/chats` periodically, so a missed lifecycle event is corrected on the next pass.
3. Publish the application and make it available to the owner and to the members who will use it in Feishu.

The channel reads the bot identity with the application's credentials. It needs outbound HTTPS access to `open.feishu.cn` and an outbound WebSocket to Feishu's long-connection endpoint.

## Adding and binding a channel

Administrators manage channels under **Settings → Agent channels** (`/settings/agent-channels`).

1. **Create** a channel with a display name, the application's App ID and its App Secret. The secret is encrypted at rest, accepted only on write and never returned by any read. The channel starts **Disabled**.
2. **Test** the channel. This reads the bot identity from Feishu and records the bot name and open ID. A failed test is recorded on the channel and reported in the dialog.
3. **Enable** the channel. Enabling is refused until a test has recorded the bot identity. Turning it off stops its long connection, inbound processing and outbound delivery; stored messages remain.
4. **Bind** the channel to one agent. The agent's owner or an administrator may bind. In this release one channel serves one agent and one agent has at most one channel; binding a second channel to the same agent, or a second agent to the same channel, is refused.

The workspace switch **Enable agent channels** under the same settings page is the master switch. It is off by default: while it is off the server opens no long connection and processes no inbound event or outbound message, even if individual channels are enabled. The switch is not a credential: a channel enabled while the master switch is off starts when the master switch is turned on.

Unbinding a channel revokes its live conversation bindings and cancels pending outbound messages; it does not delete the Feishu application or the stored conversations. Deleting a channel removes its bindings, queued messages and identity mappings. In either case, existing owner conversation history remains in the product.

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
- A message the owner sends in the product is mirrored to the bot. The owner's question, the agent's reply, asks, patrol reports and other owner-visible notices all mirror.
- A message that arrived from Feishu is **not** sent back to Feishu. Bot-authored messages are ignored on the inbound path, so a reply cannot trigger another reply.
- Linking does not backfill history. Only messages written after the owner's direct-message binding becomes active are mirrored.

The owner can reply to an ask by quoting the ask message in Feishu. A single-question ask accepts the reply as a custom answer. A multi-part ask must be answered in the product's **Needs you** surface; the bot answers with a short instruction instead of guessing which part the reply answers. A quote that points at another message is ordinary conversation.

A direct message from someone who is not linked, whose linked account is no longer active, or who is not the current owner receives a short instruction once per ten minutes and exposes no agent data. A linked non-owner is told to use a group, or to ask the owner. Messages that are not text, and messages from bots, are ignored; files and images are not downloaded.

The owner conversation's hourly message limit and advisory lock apply equally to product and Feishu turns. A turn that exceeds the limit answers with a short notice and is not retried. The agent's reply is generated by the normal wake; the owner's direct message does not run a model inside the channel callback.

## Group chats

The owner adds the agent's bot to an internal Feishu group. A group binding belongs to the agent and the channel; one channel can serve several groups, and each group is one room.

### Joining and approval

- When the agent's linked **owner** adds the bot (or owns the group), the binding becomes **Active** immediately and the bot posts one short welcome.
- When anyone else adds the bot, the binding starts **Pending** and the agent stores and answers nothing in that group. The agent's owner (or an administrator when the agent has no active owner) approves or revokes it from the Channels tab; approval activates the binding and posts the same welcome. A pending binding whose approval window (seven days) elapses is revoked and the owner is notified.
- An **external** group (a chat Feishu marks external, or a group that later becomes external) is a hard reject: no binding is created, a stale binding is revoked immediately, pending outbound replies are cancelled and the room is archived. The bot never sends data into an external group.
- A dissolved chat, a bot removed from the group and a group missing from the bot's chat list revoke the binding the same way. A chat that was revoked is not re-bound by reconciliation; adding the bot again creates a new binding and room.
- Reconciliation runs about every ten minutes for each enabled, bound channel. It creates bindings for chats the bot is in but the product has not seen, refreshes titles, promotes a pending binding when the chat's owner is the linked agent owner, expires pending bindings, and revokes bindings whose chat is gone, external or dissolved. A failed chat-list read revokes nothing.
- When the agent is **Paused** or **Disabled**, group messages are not stored and do not wake it; a mention gets a short rate-limited notice. Bindings stay in place, so starting the agent again resumes them.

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
- The agent can read a room, read a subscribed thread, list its subscribed threads, reply in a room or thread, and acknowledge a room or a thread. A reply carries the room version it was based on; if newer messages arrived meanwhile the reply is refused with those messages and the agent decides again. A successful reply advances the agent's cursor for that room and queues one outbound Feishu reply in the thread of the message it answers.
- **Ack guard.** A room acknowledgement is refused while a subscribed thread in that room still has unread replies; the agent must acknowledge the thread first. Acknowledgements are monotonic, and silence is a valid answer: an agent can acknowledge a room without posting.
- The group lane is **read-only**: it can read the agent's quality scope and room history, but cannot run or change checks, draft or adopt checks, ask the owner, use memory, or reach the owner's private conversation. Those write and approval actions belong to a later release.
- Group wakes share the agent's hourly budget through a separate group-lane share, so a busy group cannot starve the owner conversation or the target sessions, and a target session storm cannot block the group lane. The owner lane always runs first when both are due.
- A group reply is sent as a thread reply to the message that triggered it; a chat that does not support threads receives the same text as a normal message instead. The outbound queue keeps its chunks ordered, idempotent and retried as described below, and paces one chat to about five messages a second.

### Read-only conversations and membership notes

The agent's **Conversations** tab (`/data-quality/agents/{workspace}/{id}/conversations`) lists its rooms — the owner direct message and its bound groups — with unread count, last message and binding status, and opens one room read-only at `/conversations/{conversation}`. The conversation view shows sender kind (member, agent, system, guest, external) and mentions, loads older messages and refreshes for new ones; it has no input box. Only the agent's owner and administrators may read conversations; group members have no product-side view in this release.

Room history also records system notes for a rename and for group membership changes; system notes never wake the agent.

## Outbound delivery and retries

Mirrored messages and channel notices are written to a durable outbound queue in the same transaction as the owner conversation or the room reply. The queue splits long text into ordered chunks and assigns each chunk a retry-stable idempotency key; a retry cannot deliver the same chunk twice.

- A rate-limited or transient failure is retried with backoff, respecting the server's retry hint when one is present, up to six attempts. A terminal failure is recorded on the row and visible as the channel's or message's failure.
- A content-policy (DLP), permission, invalid-message or other permanent refusal is not retried. The product copy remains available in the agent conversation.
- A reply that cannot be sent into a thread falls back to a normal message in the same chat.
- On success, the Feishu message id is recorded on the outbound row and on the room message, which is what lets a quote reply reach the ask it quotes.

Group replies, group welcomes and rate-limited guidance notices use the same queue. A group binding's suspension or revocation cancels its pending rows; a channel unbind or owner transfer cancels the owner direct-message rows explicitly. The queue is processed by the same runner as inbound events. Messages are not delivered while the workspace master switch or the channel is off.

## Owner transfer

The **Channels** tab and the agent's row under **Settings → Quality agents** both offer **Transfer ownership**. The current owner or an administrator may transfer; a new owner must be an active member.

The transfer is one transaction:

- The agent's owner pointer and the agent's reports, including patrol artifacts, move to the new owner.
- The owner conversation history stays with the agent and is readable by the new owner. The previous owner loses access to it and to the reports immediately. An administrator who was the previous owner keeps only administrator reads.
- The previous owner's Feishu direct-message binding is revoked and pending outbound messages are cancelled. Feishu's own direct-message history is not copied. The new owner links Feishu and starts a new direct-message binding; any remaining ask is answered by the new owner.
- Group bindings stay with the agent. The new owner sees and manages them on the Channels tab; the previous owner loses owner access, and if they were linked in Feishu they remain only an ordinary linked member of those groups. A group policy of **Owner all** follows the agent's new owner.

Changing the owner through `UpdateQualityAgent` is refused; use `TransferQualityAgentOwnership`. This prevents a transfer from skipping the report move, the outbound cancellation and the direct-message revoke.

If the owner account was deleted, owner actions in the product fall back to workspace administrators, matching the rest of the agent surface. Feishu direct messages are not accepted for an ownerless agent, because the sender is matched to a current owner; the next owner assignment transfers ownership normally and the new owner links Feishu.

## Retention

Workspace administrators set three retention periods under **Settings → Agent channels**; zero means the server default and values above the ceiling are clamped:

- **Group room history** — default 90 days. The cleanup pass removes only messages the agent has already processed and never removes unread work, unread thread replies, or a thread root that still has a subscription. A revoked group's room is archived and its history remains readable to the owner until retention removes it.
- **Inbound event bodies** — default 30 days after the event became terminal. A failed event still inside its retry budget is kept until it is terminal.
- **Outbound message rows** — default 30 days after a terminal state. Pending and in-flight rows are never removed.

Cleanup runs about once an hour while the master switch is on. It does not run while the switch is off, so turning the switch off retains stored data; turning it on resumes aging out terminal rows.

## Operations and limits

- **One server replica.** The Feishu long connection is owned by the single server process. The event inbox, outbound queue, room history and conversation bindings are in PostgreSQL, so a restart resumes from them, but a second replica would open a second long connection and duplicate processing.
- **Inbound events** are stored once per `(channel, event id)` before processing. A retried event is a no-op; a malformed or unsupported event is marked ignored. Processing happens off the long-connection callback, so the acknowledgement does not wait for the agent. Verification and card tokens are removed from stored event bodies.
- **Retries** use backoff from one minute to six hours; an event or outbound row that exhausts its attempts stays failed with its last error. The channel's `last_error` records credential, connection and test failures.
- **Metrics** expose inbound event results (`metaxisdata_agent_channel_events_total`), outbound deliveries by kind and outcome (`metaxisdata_agent_channel_outbound_total`), group message outcomes (`metaxisdata_agent_group_messages_total`), group binding transitions (`metaxisdata_agent_group_bindings_total`), group-lane wakes (`metaxisdata_agent_collab_wakes_total`), batch size (`metaxisdata_agent_collab_batch_rooms`, `metaxisdata_agent_collab_batch_messages`), room cursor lag (`metaxisdata_agent_room_cursor_lag_messages`) and the unread group backlog observed by the last reconcile (`metaxisdata_agent_group_unread_messages`) on the deployment's Prometheus endpoint. Labels are closed sets; an unknown value is counted as `other` rather than growing a series.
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

## See also

- [quality-agents.md](quality-agents.md) — the agent runtime, owner conversation, group lane, asks, reports and budgets.
- [data-quality.md](data-quality.md) — the check engine behind the agent.
- [security-posture.md](security-posture.md) — the accepted security decisions for channels, owner direct messages, group chats, retention and transfer.
