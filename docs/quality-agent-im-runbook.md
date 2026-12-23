# Quality agent IM channel runbook

This runbook is for the administrator who connects a quality agent to an IM provider (Feishu is the only provider this build supports), rolls the integration out, watches it, and rolls it back. Observable behavior is documented in [quality-agent-im.md](quality-agent-im.md); the deliberate security decisions are in [security-posture.md](security-posture.md).

## Prerequisites

- A Feishu administrator who can create and publish a self-built application and grant its scopes and event subscriptions.
- A Metaxisdata workspace administrator for channel settings, the master switch and retention.
- An agent owner; every agent needs its own Feishu application because a Feishu bot has one identity.
- One server replica that owns the Feishu long connections. Feishu delivers each event to one connection, so running a second replica duplicates connections and event processing.
- Outbound HTTPS to `open.feishu.cn` and an outbound WebSocket to Feishu's long-connection endpoint. No inbound public URL is required for events or cards. Identity linking uses the one-time direct-message code: OAuth, directory matching, email/phone matching and admin CSV provisioning are not enabled, so no redirect URI, OAuth client or IdP configuration is needed.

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
4. Decide the workspace **Guest read-only (groups)** switch. Guest access also needs the binding's **Allow guests** switch; leave both off if unlinked group members should get only the link instruction.
5. Review the retention settings for group room history (default 90 days), inbound event bodies (default 30 days) and terminal outbound rows (default 30 days). Zero uses the server default; values above the ceiling are clamped. Channel retention cleanup runs only while the master switch is on; the maintenance pass reclaims unreferenced agent file and report rows on its own schedule.
6. Optionally set `external_url` under the workspace profile so report shares and Feishu cards include a product link. Without it, messages are sent without a link; owner direct-message and group reply files still go out as files.
7. The first authenticated event on the channel freezes its tenant as the issuer; a later event from another tenant is ignored for that channel. The credential test cannot capture the issuer, so use the application only in the intended tenant. Changing the App ID or App Secret (after disabling the channel) clears the issuer and revokes the channel's aliases; the next event captures the new issuer.

## Link the owner and members

1. The agent owner opens **Linked IM accounts** from the avatar menu (or chooses **Open Linked IM accounts** on the agent's **Channels** tab), chooses **Link Feishu**, and generates a one-time code. The page offers a provider only when an enabled channel is bound to an agent.
2. In Feishu, the owner sends any agent bot of that provider a direct message containing exactly `link <code>`. The code is provider-level: any enabled, bound bot can redeem it; a group message never does. The receipt names the product account and says whether direct messages to that bot are available; when the bot belongs to the agent the sender owns, the link also activates the owner direct-message binding. An owner who linked through another agent's bot can message the owned agent's bot next when the account has a stable key; that first message activates the binding.
3. The owner can now approve or deny action cards from Feishu direct messages, and the owner conversation mirrors in both directions, including delivered files and report copies as Feishu file messages.
4. A non-owner member links from the same personal page. The account is recognized by every agent bot of the same provider and issuer, so one link covers every agent those bots serve; the member can participate in bound groups according to the binding policy. A member who never links is a guest only when both guest switches are on; otherwise they cannot wake the agent.
5. A user unlinks an account from **Linked IM accounts**. An administrator unlinks a user's account under **Settings → Users → edit user → Linked IM accounts**; the dialog requires a reason. Unlink is account-level: it stops recognition of that account on every channel of that provider, revokes owner direct messages on the channels the account was recognized on, cancels pending owner messages there, and retires that user's unused codes for the provider. Group bindings, rooms and history stay, and the user's other accounts keep working.
6. To add a second account (another tenant or another IM account), the user sends a new code from that other account. On a channel where they already had an alias, the new account replaces the alias; the earlier account stays linked and may still be recognized on other channels until it is unlinked.

The **IM identity conflicts** card under **Settings → Users** (administrators with `metaxisdata.users.update`) lists conflicts recorded during migration or resolution. Resolve a conflict by unlinking the wrong account or having the affected user link again on the intended channel; the row remains as the record. Do not copy legacy tenant or union identifiers from the card into tickets, logs or prompts.

## Existing links, migration and backfill

The upgrade adds the user-level IM account, alias, link-code and conflict tables and backfills them in the same startup migration before the channel runners start. No manual step is needed for a normal upgrade.

- Existing active per-channel links become accounts and channel aliases; links with the same product user, tenant and a non-empty `union_id` merge so those users are recognized across agents without linking again. Links with no tenant or no `union_id`, or a `union_id` shared by different users, stay channel-scoped; a `union_id` shared by different users under the same tenant is reported in the conflicts card rather than merged. Deleted users' links and revoked legacy rows are not migrated.
- Each channel's issuer is seeded from legacy links whose tenant agrees; a channel with disagreeing legacy tenants keeps no seed until its first authenticated event.
- Legacy link codes stop working at the upgrade; users generate new codes. Existing owner direct-message bindings, group bindings, rooms, outbound rows and pending approvals stay as they are.
- After the upgrade, check the conflicts card once and let users know that an old unused link code must be regenerated.

The IM identity incremental migration is idempotent and may be re-applied manually when the live tables need to catch up with legacy links. Re-applying recreates accounts and aliases for legacy active rows that are missing, never revives an alias an administrator revoked, deduplicates migration conflict rows, and only seeds a channel issuer when the channel has none. It does not change the migration history ledger; do not hand-edit `schema_migration_history`. A normal startup applies it once and records the version.

## Groups and collaboration rollout

1. The owner adds the bot to an internal Feishu group. The agent's owner (recognized through their linked account) adding the bot, or owning the group, makes the binding **Active** and posts one welcome. If someone else adds it, the binding is **Pending** until the owner or an ownerless administrator approves it on the Channels tab; pending bindings expire after seven days.
2. Confirm the room policy is **READ_ONLY** and let the owner and members exercise read-only questions and thread replies.
3. Set the wake policy and storage policy deliberately. **All** wakes on every eligible human message, **Owner all** on the owner's messages, **Mention only** on direct mentions and subscribed threads. **Full room** keeps every readable message; **Relevant only** keeps only messages that can wake the agent.
4. For a group that needs collaboration, switch its policy to **COLLABORATE**. A linked active member can then ask the agent to draft checks, propose a revision, or request a run/repair/control/adoption. Those requests create pending action approvals; they do not execute.
5. Exercise one approval end to end in a test group: ask for a control action or a draft adoption, confirm the group receives the waiting notice, approve it from **Needs you** or the owner's Feishu card, and confirm the execution result appears in the room and on the approval page. Then test a denial and a changed target to see `DENIED` and `STALE` results.
6. If a group becomes external, is dissolved or loses the bot, the binding is revoked, queued messages are cancelled and the room is archived. Do not re-add the bot to an external group; external groups are a hard reject.

## Rollout sequence

1. Back up the metadata database and record the current application version and workspace settings.
2. Deploy the server release; the migrations add the action-approval table, the binding pause flag and the user-level IM account, alias, link-code and conflict tables, and backfill existing links. They are additive and run on startup before the runners start; review the conflicts card once after the upgrade.
3. Turn on the master switch and enable one channel with one agent and one test group. Keep the group READ_ONLY.
4. Link the owner from **Linked IM accounts**, send a direct message and a group mention, and confirm the inbound event, owner message, room message and outbound row are recorded. If a second agent's channel of the same tenant exists, confirm the same linked account is recognized there without a second link. Deliver a file or publish a report from the owner conversation, and (when the agent has the *Sandbox workspace* capability and **Agent sandbox** is on) attach a file to a group reply from a linked member's message; confirm the file outbound rows send and metrics report the connection and event counters and count file deliveries.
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
- `quality_agent_session` rows in `BLOCKED` with `token-budget` (the workspace's monthly agent token limit is spent; sessions re-check hourly without a model call and recover at the next month or on the next hourly check after an administrator raises the limit under **Settings → Quality agents**; a new owner, group or agent input can wake a session sooner) or `wake-guard` (a subagent performed 10 wakes in the last 10 minutes; inspect it and resume it as an administrator, which buys one wake past the guard). Rows left from older builds may still carry `wake-budget` or `concurrency-limit`; those remain retryable and are re-evaluated by the same rules.
- `quality_agent_action_approval` rows in `PENDING` past `expires_at`, or `APPROVED`/`EXECUTING` with an old `execution_started_at`; the approval runner expires pending rows and reclaims stale executions.
- `quality_agent_conversation_binding` rows whose policy is COLLABORATE and status is not ACTIVE, and group rooms archived by a revoke.
- Audit rows under the `qualityAgent/actionApproval` and `qualityAgent/reportShare` methods for who requested, approved, executed or shared what.
- `im_identity_conflict` rows by kind, reason and `occurrences`; migration rows from an upgrade are expected only for a legacy `union_id` genuinely shared by different users under one tenant, while growing runtime kinds mean messages are failing closed until the link is corrected.
- `im_account` and `im_account_alias` rows active versus revoked, and `im_link_code` rows unused and unexpired, used or superseded; a user should have at most one live code per provider.
- Audit rows for the `ImAccountService` procedures and for completed links under `qualityAgent/imLink`; an administrator's unlink carries the reason in the request.
- A channel's `tenant_key` is empty until its first authenticated event and then stays fixed; an event that carries a tenant freezes it before resolution, while alias-only chat metadata cannot validate a stable account until then, and a different tenant's events are ignored after it is set.

## Rollback and recovery

- **Stop the integration without losing data.** Turn off the workspace **Enable agent channels** switch. The runners stop their long connections, outbound delivery and channel retention cleanup; stored rooms, approvals and audit rows remain, and users keep their linked IM accounts. The maintenance pass still reclaims unreferenced agent file and report rows. Files (including group reply files) and report copies already delivered to Feishu stay in the Feishu chat or group under Feishu's retention. Individual channels can also be disabled or unbound; to stop recognizing an account, unlink it.
- **Reduce collaboration safely.** Switch a group's policy back to **READ_ONLY**. The same transaction cancels its PENDING and APPROVED action approvals; approved-but-not-executing plans do not run. Existing room history stays readable.
- **Pause or disable an agent.** Pausing suspends its active group bindings and cancels pending approvals; starting resumes only the bindings the pause suspended. Disabling revokes its bindings, archives its group rooms and cancels pending deliveries. A group suspended by the owner stays suspended across pause/start.
- **Roll back the application binary.** The new tables and columns are additive; an older binary ignores them but resolves identities from the legacy per-channel tables and writes legacy link codes. Links, accounts, aliases and codes created by this release exist only in the new tables, so an older binary does not recognize them; links and codes created while the older binary runs exist only in the legacy tables, so after returning to this release re-apply the IM identity incremental migration (or freeze new linking during the rollback) before relying on those links; codes created by the older binary are not carried over and users generate new ones. Turn off the master switch before replacing the binary, and restore the database backup if a schema downgrade is required. Migrations are forward-only; do not delete or hand-edit migration history.
- **A user was deleted and restored.** Undelete restores the product user and reactivates any owner pointer naming them, but not the IM links; the user links an account again. If the same IM account was linked to another user in the meantime, unlink it there first.
- **An account is linked to the wrong user.** Have the user unlink it, or unlink it from the user's edit dialog with a reason. The IM account can then be linked by the correct user; the conflict card row, if one was recorded, stays as the record.
- **A stuck approval.** If an approval is APPROVED but not executing, the approval runner retries within its polling interval; an execution left EXECUTING by a crash is reclaimed after its lease and revalidated. If the plan is no longer valid it ends STALE; check the check's recent runs, because an interrupted or partially applied execution can also end STALE even though part or all of the write landed. The owner's next request should start a fresh plan.
- **A missed Feishu event.** Do not replay message bodies into the database by hand unless you are restoring from backup. Wait for the next reconcile pass for chat lifecycle changes; a missed message is recovered by the Feishu event retry while its acknowledgement window lasts, or the user repeats it.

## Known limits and deferred extensions

- Feishu lifecycle event delivery is best effort; periodic chat-list reconciliation covers missed events. Message events are deduplicated by channel and event id.
- Card callbacks are acknowledged immediately and processed asynchronously, so a card update may lag the click by a few seconds. The product approval page is authoritative when a card update cannot be sent. An approval card delivered by a server version that did not mark its cards as shared keeps its original content and buttons after a click; the decision still applies, and the product approval page remains authoritative.
- The group lane is read-only in READ_ONLY rooms. In COLLABORATE rooms, draft, proposal and publish requests are available; direct check writes, memory, owner messages, subagents, workspace files, reports and other agents remain unavailable. A group reply may attach generated Markdown or CSV files for a request from a linked active workspace member, in a READ_ONLY or COLLABORATE room, under the group file rules; group welcomes, notices and shared report summaries never carry files.
- Group reply files need the agent's *Sandbox workspace* capability, the workspace **Agent sandbox** switch on and file storage available. A reply carries at most 20 files, 256 KiB per file and 512 KiB in total, and the files count toward the fixed 20-upload-per-wake limit; only a request from a linked active workspace member can originate one, and guests, external senders, the agent and system notes cannot; an empty or oversize file is refused. Group files are Feishu-only: the product room keeps the reply text, there is no product file card or download, and the temporary file row is kept while its file outbound row is pending or sending, then reclaimed after the orphan grace window once that row is terminal, while the Feishu message and file remain under Feishu's retention.
- Owner direct-message copies are uploaded and sent as Feishu file messages, after the rich-text copy: published report artifacts first, then delivered agent files. The app needs `im:resource:upload` or `im:resource` in a published version; Feishu accepts non-empty files up to 30 MB and the server sends generic stream files with no media playback. The fixed limits — 4 MiB per file, 20 files per message and a 256 KiB report cap — stay lower, and one failed file does not cancel the others or remove the product copy.
- Files, images and attachments from Feishu are still not downloaded. A report shared into a group is still summary and product link only, never a file; a group reply may carry its own generated files under the group file rules.
- OAuth, directory matching, email/phone matching and administrator CSV provisioning are not enabled; a link proves control of the IM account only through the one-time direct-message code. A public webhook inbound path is not part of this release; the long connection is the supported path.
- Feishu is the only provider with an adapter. Other provider enum values exist in the identity model, but no second provider runtime, Lark provider or multi-developer merge is supported.
- A user may link several IM accounts; accounts are never merged automatically and linking a new account does not replace the old one. Unlink the account that should stop being recognized. On a channel where the user already has an alias, the new link replaces that channel's alias.
- An account is recognized on every agent channel of the same provider and issuer; there is no per-agent opt-out. Feishu scopes `union_id` to the developer organization, so a different tenant or a different Feishu developer organization is a different account and the person links each one separately.
- A channel is single-tenant: its issuer is frozen from the first authenticated event and a mismatching event is ignored. The credential test cannot supply the issuer, and changing the App ID or App Secret clears it for the next event.
- The conflict report is a record, not a resolution queue: rows stay after the link is corrected and runtime rows keep their occurrence count.
- The legacy per-channel identity tables and the channel-scoped link-code and unlink calls remain for rollback and older clients; the live path reads and writes the account, alias, link-code and conflict tables.
- An in-app group chat, JIT account provisioning, external groups, multiple tenants, Lark or other channel providers, and multi-replica leader election for long connections are separate work. Group members have no product-side conversation view.
- Action approvals are retained for audit and are not removed by the room/event/outbound retention sweeps. A retained approval may refer to a target or draft that has since been deleted; its frozen plan is the historical record.
- Lifecycle cancellation (group suspend/revoke/downgrade, channel unbind/delete, agent pause/disable) makes the approval final in the product but does not refresh the old Feishu card proactively or write a separate audit row/metric. Tell the owner to open the approval page after such a change; a card click refreshes the card when the channel can still deliver the callback.
