# Quality agent Feishu channel runbook

This runbook is for the administrator who connects a quality agent to Feishu, rolls the integration out, watches it, and rolls it back. Observable behavior is documented in [quality-agent-im.md](quality-agent-im.md); the deliberate security decisions are in [security-posture.md](security-posture.md).

## Prerequisites

- A Feishu administrator who can create and publish a self-built application and grant its scopes and event subscriptions.
- A Metaxisdata workspace administrator for channel settings, the master switch and retention.
- An agent owner; every agent needs its own Feishu application because a Feishu bot has one identity.
- One server replica that owns the Feishu long connections. Feishu delivers each event to one connection, so running a second replica duplicates connections and event processing.
- Outbound HTTPS to `open.feishu.cn` and an outbound WebSocket to Feishu's long-connection endpoint. No inbound public URL is required for events or cards. Feishu identity linking uses the one-time direct-message code; OAuth is not enabled in this release and no redirect URI is needed.

## Feishu application

1. Create a **self-built application** and enable its **Bot** capability. Set the bot name and avatar to the agent's identity; the product reads the bot identity from Feishu but cannot change it.
2. Add the minimum application scopes:
   - `im:message.p2p_msg:readonly` — owner direct messages.
   - `im:message.group_msg` — messages in groups the bot is in.
   - `im:message:send_as_bot` — send direct messages, file messages, group replies, approval cards and card updates.
   - `im:resource:upload` or `im:resource` — upload the delivered agent files, group reply files and report copies. Either scope is enough for the file upload endpoint (`POST /open-apis/im/v1/files`).
   - `im:chat:readonly` or `im:chat:read` — chat metadata, chat list and external/dissolved detection.
   - `im:chat.members:read` and `im:chat.members:bot_access` — membership events and reconcile.
   Do not request `im:message.group_msg.include_bot` or contact email or phone scopes: other bots are ignored, and identity is never bound by email or phone.
3. Configure **Events and callbacks → Events** with **long connection** mode and subscribe to `im.message.receive_v1`, `im.chat.updated_v1`, `im.chat.disbanded_v1`, `im.chat.member.bot.added_v1`, `im.chat.member.bot.deleted_v1`, `im.chat.member.user.added_v1`, `im.chat.member.user.deleted_v1` and `im.chat.member.user.withdrawn_v1`.
4. Configure **Events and callbacks → Callbacks** with **long connection** mode for `card.action.trigger`. The approval card buttons are the only card actions; the server acknowledges the callback within three seconds and processes the click asynchronously.
5. Publish the application and get it approved by the Feishu administrator; a new or changed scope takes effect only in a published version. Make the app available to the agent owner and to the members who will use it. A member outside the app's availability range cannot receive or trigger the bot, even if they are in a bound group.
6. Keep the App ID and App Secret out of chat, tickets and logs. Copy the secret directly into the product's write-only credential field.

Chat lifecycle event subscriptions may be delayed or absent in a tenant; the server reconciles its bindings against `GET /im/v1/chats` periodically. A missed lifecycle event is corrected on the next reconcile pass, not by manual database edits.

## Connect the channel

1. In **Settings → Agent channels**, create a channel with a display name and the app's App ID and App Secret. Use **Test** to read the bot identity; enable the channel after the test records it.
2. Bind the channel to the agent. One channel serves one agent and one agent has at most one channel.
3. Turn on the workspace **Enable agent channels** master switch. Individual channels do not connect while it is off.
4. Decide the workspace **Feishu guest read-only** switch. Guest access also needs the binding's **Allow guests** switch; leave both off if unlinked group members should get only the link instruction.
5. Review the retention settings for group room history (default 90 days), inbound event bodies (default 30 days) and terminal outbound rows (default 30 days). Zero uses the server default; values above the ceiling are clamped. Channel retention cleanup runs only while the master switch is on; the maintenance pass reclaims unreferenced agent file and report rows on its own schedule.
6. Optionally set `external_url` under the workspace profile so report shares and Feishu cards include a product link. Without it, messages are sent without a link; owner direct-message and group reply files still go out as files.

## Link the owner and members

1. The agent owner opens the agent's **Channels** tab and chooses **Connect Feishu**, then generates a one-time code.
2. In Feishu, the owner sends the bot a direct message containing exactly `link <code>`. Check the link status on the Channels tab.
3. The owner can now approve or deny action cards from Feishu direct messages, and the owner conversation mirrors in both directions, including delivered files and report copies as Feishu file messages.
4. A non-owner member does the same to become a linked member; they can participate in bound groups according to the binding policy. A member who never links is a guest only when both guest switches are on; otherwise they cannot wake the agent.

## Groups and collaboration rollout

1. The owner adds the bot to an internal Feishu group. The owner adding the bot (or owning the group) makes the binding **Active** and posts one welcome. If someone else adds it, the binding is **Pending** until the owner or an ownerless administrator approves it on the Channels tab; pending bindings expire after seven days.
2. Confirm the room policy is **READ_ONLY** and let the owner and members exercise read-only questions and thread replies.
3. Set the wake policy and storage policy deliberately. **All** wakes on every eligible human message, **Owner all** on the owner's messages, **Mention only** on direct mentions and subscribed threads. **Full room** keeps every readable message; **Relevant only** keeps only messages that can wake the agent.
4. For a group that needs collaboration, switch its policy to **COLLABORATE**. A linked active member can then ask the agent to draft checks, propose a revision, or request a run/repair/control/adoption. Those requests create pending action approvals; they do not execute.
5. Exercise one approval end to end in a test group: ask for a control action or a draft adoption, confirm the group receives the waiting notice, approve it from **Needs you** or the owner's Feishu card, and confirm the execution result appears in the room and on the approval page. Then test a denial and a changed target to see `DENIED` and `STALE` results.
6. If a group becomes external, is dissolved or loses the bot, the binding is revoked, queued messages are cancelled and the room is archived. Do not re-add the bot to an external group; external groups are a hard reject.

## Rollout sequence

1. Back up the metadata database and record the current application version and workspace settings.
2. Deploy the server release; the migrations add the action-approval table and the binding pause flag. They are additive and run on startup before the runners start.
3. Turn on the master switch and enable one channel with one agent and one test group. Keep the group READ_ONLY.
4. Link the owner, send a direct message and a group mention, and confirm the inbound event, owner message, room message and outbound row are recorded. Deliver a file or publish a report from the owner conversation, and (when the agent has the *Sandbox workspace* capability and **Agent sandbox** is on) attach a file to a group reply from a linked member's message; confirm the file outbound rows send and metrics report the connection and event counters and count file deliveries.
5. Grant guest access only if the workspace has approved it; otherwise leave both guest switches off.
6. Exercise the approval flow with a non-destructive test action, then expand to the intended groups.
7. Switch a group to COLLABORATE only after the owner and the members have confirmed the read-only behavior.

## Monitoring and alerts

Scrape the deployment's Prometheus endpoint when `--metrics-addr` is set. The agent-channel instruments are:

- `metaxisdata_agent_channel_connections` — open long connections held by this process. Alert when it is zero while an enabled, bound channel exists.
- `metaxisdata_agent_channel_events_total{result}` — inbound results (`received`, `duplicate`, `processed`, `ignored`, `malformed`, `failed`, `accept_error`). Alert on a sustained `failed` or `accept_error` rate.
- `metaxisdata_agent_channel_outbound_total{kind,outcome}` — deliveries by `text`, `card`, `card_update`, `file` (owner and group files and report copies) and outcome. Alert on `failed` and on a growing `retry`.
- `metaxisdata_agent_channel_outbound_pending` — pending and sending outbox rows after the last pass. Alert on a sustained backlog.
- `metaxisdata_agent_group_messages_total{outcome}`, `metaxisdata_agent_group_bindings_total{action}`, `metaxisdata_agent_collab_wakes_total{result}`, `metaxisdata_agent_collab_batch_rooms`, `metaxisdata_agent_collab_batch_messages`, `metaxisdata_agent_room_cursor_lag_messages`, `metaxisdata_agent_group_unread_messages` — group lane health, binding changes and backlog.
- `metaxisdata_agent_action_approvals_total{event}` — `created`, `existing`, `approved`, `denied`, `expired`, `executed`, `failed`, `stale`. Alert on a sustained `failed` or `stale` rate and on an unusual `expired` rate. Lifecycle cancellation does not increment a metric; read the approval row and its `status_reason`.
- `metaxisdata_agent_action_approvals_pending` — pending approvals observed by the last approval run. Alert when pending approvals are older than the decision window.

Useful database checks when the metrics are not sufficient:

- A channel's `last_event_at` and `last_error`; an enabled bound channel with no recent event is a connection or event-subscription problem.
- Terminal `quality_agent_channel_event` rows with `failed` or `ignored` and their `last_error`; a malformed event is terminal by design.
- `quality_agent_outbound_message` rows in `PENDING`/`SENDING`/`FAILED` and their `last_error`; a reply that cannot be sent remains in the product copy. A delivered file or report copy has its own row: a missing upload scope, a refused or empty/oversize file, a deleted file or report, or an exhausted retry budget appears only on that row, while the other rows remain and an owner file keeps its product copy. A group reply file row is created only after the reply target proves a linked active member and file delivery is enabled; a refused request never creates one.
- `quality_agent_action_approval` rows in `PENDING` past `expires_at`, or `APPROVED`/`EXECUTING` with an old `execution_started_at`; the approval runner expires pending rows and reclaims stale executions.
- `quality_agent_conversation_binding` rows whose policy is COLLABORATE and status is not ACTIVE, and group rooms archived by a revoke.
- Audit rows under the `qualityAgent/actionApproval` and `qualityAgent/reportShare` methods for who requested, approved, executed or shared what.

## Rollback and recovery

- **Stop the integration without losing data.** Turn off the workspace **Enable agent channels** switch. The runners stop their long connections, outbound delivery and channel retention cleanup; stored rooms, approvals and audit rows remain. The maintenance pass still reclaims unreferenced agent file and report rows. Files (including group reply files) and report copies already delivered to Feishu stay in the Feishu chat or group under Feishu's retention. Individual channels can also be disabled or unbound.
- **Reduce collaboration safely.** Switch a group's policy back to **READ_ONLY**. The same transaction cancels its PENDING and APPROVED action approvals; approved-but-not-executing plans do not run. Existing room history stays readable.
- **Pause or disable an agent.** Pausing suspends its active group bindings and cancels pending approvals; starting resumes only the bindings the pause suspended. Disabling revokes its bindings, archives its group rooms and cancels pending deliveries. A group suspended by the owner stays suspended across pause/start.
- **Roll back the application binary.** The new tables and columns are additive; an older binary ignores them. Turn off the master switch before replacing the binary, and restore the database backup if a schema downgrade is required. Migrations are forward-only; do not delete or hand-edit migration history.
- **A stuck approval.** If an approval is APPROVED but not executing, the approval runner retries within its polling interval; an execution left EXECUTING by a crash is reclaimed after its lease and revalidated. If the plan is no longer valid it ends STALE; check the check's recent runs, because an interrupted or partially applied execution can also end STALE even though part or all of the write landed. The owner's next request should start a fresh plan.
- **A missed Feishu event.** Do not replay message bodies into the database by hand unless you are restoring from backup. Wait for the next reconcile pass for chat lifecycle changes; a missed message is recovered by the Feishu event retry while its acknowledgement window lasts, or the user repeats it.

## Known limits and deferred extensions

- Feishu lifecycle event delivery is best effort; periodic chat-list reconciliation covers missed events. Message events are deduplicated by channel and event id.
- Card callbacks are acknowledged immediately and processed asynchronously, so a card update may lag the click by a few seconds. The product approval page is authoritative when a card update cannot be sent.
- The group lane is read-only in READ_ONLY rooms. In COLLABORATE rooms, draft, proposal and publish requests are available; direct check writes, memory, owner messages, subagents, workspace files, reports and other agents remain unavailable. A group reply may attach generated Markdown or CSV files for a request from a linked active workspace member, in a READ_ONLY or COLLABORATE room, under the group file rules; group welcomes, notices and shared report summaries never carry files.
- Group reply files need the agent's *Sandbox workspace* capability, the workspace **Agent sandbox** switch on and file storage available. A reply carries at most the workspace's per-message file limit (default 5, hard ceiling 20) files, 256 KiB per file (or the workspace's lower per-file quota) and 512 KiB in total, and the files count against the agent's per-wake and daily upload quotas; only a request from a linked active workspace member can originate one, and guests, external senders, the agent and system notes cannot; an empty or oversize file is refused. Group files are Feishu-only: the product room keeps the reply text, there is no product file card or download, and the temporary file row is kept while its file outbound row is pending or sending, then reclaimed after the orphan grace window once that row is terminal, while the Feishu message and file remain under Feishu's retention.
- Owner direct-message copies are uploaded and sent as Feishu file messages, after the rich-text copy: published report artifacts first, then delivered agent files. The app needs `im:resource:upload` or `im:resource` in a published version; Feishu accepts non-empty files up to 30 MB and the server sends generic stream files with no media playback. The workspace file quota and the report cap stay lower, and one failed file does not cancel the others or remove the product copy.
- Files, images and attachments from Feishu are still not downloaded. A report shared into a group is still summary and product link only, never a file; a group reply may carry its own generated files under the group file rules.
- OAuth is not enabled; identity linking uses the one-time direct-message code. A public webhook inbound path is not part of this release; the long connection is the supported path.
- An in-app group chat, JIT account provisioning, external groups, multiple tenants, Lark or other channel providers, and multi-replica leader election for long connections are separate work. Group members have no product-side conversation view.
- Action approvals are retained for audit and are not removed by the room/event/outbound retention sweeps. A retained approval may refer to a target or draft that has since been deleted; its frozen plan is the historical record.
- Lifecycle cancellation (group suspend/revoke/downgrade, channel unbind/delete, agent pause/disable) makes the approval final in the product but does not refresh the old Feishu card proactively or write a separate audit row/metric. Tell the owner to open the approval page after such a change; a card click refreshes the card when the channel can still deliver the callback.
