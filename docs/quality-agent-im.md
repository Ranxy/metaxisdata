# Quality agent Feishu channels

A **quality agent channel** connects one quality agent to one Feishu self-built application, so its owner can talk to the agent from Feishu and read the same owner conversation in the product. This page covers the Feishu app, the channel settings, linking an identity, owner direct messages, ownership transfer and troubleshooting.

The agent runtime itself — prompts, budgets, checks, reports and asks — is described in [quality-agents.md](quality-agents.md). Alerts sent by ordinary **notification** channels are a separate path described in [notifications.md](notifications.md); a Feishu alert bot is not an agent channel.

This build enables **owner direct messages only**. Group chat, cards and action approvals are not enabled: messages from group chats and card callbacks are ignored.

## Before configuring the channel

Each agent needs its own Feishu self-built application. Feishu exposes one bot identity per application, so one application cannot represent two agents as separate members. The bot's name and avatar are configured in Feishu, not here.

Ask a Feishu administrator to:

1. Create a self-built application with the **bot** capability and the following app scopes:
   - `im:message.p2p_msg:readonly` — receive direct messages.
   - `im:message:send_as_bot` — send direct messages.
   - `im:chat:readonly` or `im:chat:read` — read bot and chat metadata.
   - `im:message.group_msg` and `im:chat.members:read` — required for the group integration when it becomes available; harmless while groups are not enabled.
   Do **not** request `im:message.group_msg.include_bot`, contact email or phone scopes, or `im:resource`: other bots are ignored, identity is never resolved by email, and files are not uploaded to Feishu.
2. Configure **Events and callbacks → Events** to use the **long connection** mode, and subscribe to `im.message.receive_v1` (the group and member events can stay subscribed for later). No public webhook URL is required.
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

## Linking your Feishu account

An inbound Feishu identity is resolved only by `(channel, open_id)`. A Feishu `union_id` is stored as an auxiliary fact and never grants access; email, phone and display name are never used. Feishu OAuth is not enabled in this release.

1. Open the agent's **Channels** tab (`/data-quality/agents/{workspace}/{id}/channels`) and choose **Connect Feishu**.
2. Generate a one-time link code. The code is valid for ten minutes and can be used once. Generating a new code retires an earlier unused code for the same member and channel.
3. In Feishu, send a direct message to the agent bot containing exactly `link <code>`, for example `link ABCD2345`.
4. Choose **Check link status** on the Channels tab. The tab shows the linked Feishu display name after the binding is consumed.

The bot answers a successful link in the same direct message. If the member is the agent's current owner, the link also activates the owner direct-message binding, so later mirroring starts from the next message. A non-owner member can link their identity, but direct messages are still accepted only from the owner; non-owner links are used when group chat is enabled in a later release.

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

## Outbound delivery and retries

Mirrored messages and channel notices are written to a durable outbound queue in the same transaction as the owner conversation. The queue splits long text into ordered chunks and assigns each chunk a retry-stable idempotency key; a retry cannot deliver the same chunk twice.

- A rate-limited or transient failure is retried with backoff, respecting the server's retry hint when one is present, up to six attempts. A terminal failure is recorded on the row and visible as the channel's or message's failure.
- A content-policy (DLP), permission, invalid-message or other permanent refusal is not retried. The product copy remains available in the agent conversation.
- A reply that cannot be sent into a thread falls back to a normal message in the same chat.
- On success, the Feishu message id is recorded on the outbound row and on the room message, which is what lets a quote reply reach the ask it quotes.

The queue is processed by the same runner as inbound events. Messages are not delivered while the workspace master switch or the channel is off; pending rows are marked failed when a channel is disabled or a conversation binding is revoked, and a channel unbind or owner transfer cancels pending rows explicitly.

## Owner transfer

The **Channels** tab and the agent's row under **Settings → Quality agents** both offer **Transfer ownership**. The current owner or an administrator may transfer; a new owner must be an active member.

The transfer is one transaction:

- The agent's owner pointer and the agent's reports, including patrol artifacts, move to the new owner.
- The owner conversation history stays with the agent and is readable by the new owner. The previous owner loses access to it and to the reports immediately. An administrator who was the previous owner keeps only administrator reads.
- The previous owner's Feishu direct-message binding is revoked and pending outbound messages are cancelled. Feishu's own direct-message history is not copied. The new owner links Feishu and starts a new direct-message binding; any remaining ask is answered by the new owner.

Changing the owner through `UpdateQualityAgent` is refused; use `TransferQualityAgentOwnership`. This prevents a transfer from skipping the report move, the outbound cancellation and the direct-message revoke.

If the owner account was deleted, owner actions in the product fall back to workspace administrators, matching the rest of the agent surface. Feishu direct messages are not accepted for an ownerless agent, because the sender is matched to a current owner; the next owner assignment transfers ownership normally and the new owner links Feishu.

## Operations and limits

- **One server replica.** The Feishu long connection is owned by the single server process. The event inbox, outbound queue, room history and conversation bindings are in PostgreSQL, so a restart resumes from them, but a second replica would open a second long connection and duplicate processing.
- **Inbound events** are stored once per `(channel, event id)` before processing. A retried event is a no-op; a malformed or unsupported event is marked ignored. Processing happens off the long-connection callback, so the acknowledgement does not wait for the agent. Verification and card tokens are removed from stored event bodies.
- **Retries** use backoff from one minute to six hours; an event or outbound row that exhausts its attempts stays failed with its last error. The channel's `last_error` records credential, connection and test failures.
- **Metrics** expose inbound event results (`metaxisdata_agent_channel_events_total`) and outbound deliveries by kind and outcome (`metaxisdata_agent_channel_outbound_total`) on the deployment's Prometheus endpoint. Labels are closed sets; an unknown value is counted as `other` rather than growing a series.
- **Storage.** Owner room messages, inbound event bodies and outbound rows stay in the metadata database; this build does not prune them, so backups include channel history and queued messages. The database credential key protects app secrets and access tokens are never stored.
- **Logs** carry the channel id, event id, outbound id and error; they never carry the app secret, a link code or message content.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Channel cannot be enabled | Run **Test** first. Enabling requires the bot identity recorded by a successful test, and changing the App ID or Secret clears it. |
| The server does not connect to Feishu | The workspace **Enable agent channels** switch and the channel's own status must both be on, and the channel must be bound to an agent. Check that the server can reach Feishu and that the app's long-connection event mode is published. |
| No reply after a direct message | The sender must be linked and be the current owner, and the agent must be Active with model analysis and a usable provider. A direct message from anyone else gets only the short instruction. |
| The owner's Feishu message is missing in the product | Look for the channel's inbound event row and its error; an unlinked sender, a group message, a bot message or a non-text message is intentionally ignored. |
| A message did not arrive in Feishu | Inspect the outbound row's state and `last_error`: a disabled channel, revoked binding, DLP refusal or exhausted retry budget stops delivery while the product copy remains. |
| Link code fails | Codes expire after ten minutes and are single-use; generating a new code retires an earlier unused one. A Feishu account already linked to another member must be unlinked there first. |
| A quote reply did not answer an ask | The quoted message must be the ask's own mirrored message, the ask must still be open, and the ask must have one question. Multi-part asks are answered in **Needs you**. |
| A new owner sees no direct messages | Ownership transfer revokes the old direct-message binding. The new owner must connect Feishu and send `link <code>` again. |
| Reports moved, but the old owner still sees the agent | An administrator membership still grants administrator reads. Only owner access is removed by the transfer. |

## See also

- [quality-agents.md](quality-agents.md) — the agent runtime, owner conversation, asks, reports and budgets.
- [data-quality.md](data-quality.md) — the check engine behind the agent.
- [security-posture.md](security-posture.md) — the accepted security decisions for channels, owner direct messages and transfer.
