# Notifications

Most events the platform reports have two destinations: an **in-app inbox**
message for the people concerned, and, when an administrator configures one, an
**outbound channel** that receives the same event outside the product. The inbox
is always on; the outbound side is opt-in. The one exception is the weekly data
quality digest, which is outbound-only and never appears in an inbox (see
[The data quality digest](#the-data-quality-digest)).

## The inbox

The bell at the bottom of the sidebar collects the messages the deployment sends
to you: the outcome of a schema sync you asked for, OpenLineage ingestion
failures, data quality events — an issue opened or recovered, a check that
could not run, a scan that failed many checks at once, or a watched table's
schema changing — quality-agent escalations, group-binding notices, action
approvals, ownership changes, and report activity. An escalation
tells the agent's owner that its session is blocked and needs a decision, that a
suggested rule awaits review, or that a patrol report found failures or new
issues; without an owner it goes to the workspace administrators. A group-binding
notice tells the owner that a bound group needs approval or was suspended or
revoked; an action-approval notice tells the owner that a frozen plan waits for a
decision, linking to the approval page. Report activity
means a report was shared with you or your group, or somebody commented on,
replied to or resolved a thread on a report you own or commented in; the message
links to the report (and to the thread, when it is a comment). Opening the inbox
clears its badge; individual messages are marked read when you click them.
Messages are kept forever and are personal to their recipient.

## Outbound channels

Settings → **Notifications** is the administrator surface.

A channel is one destination and the rules for what it receives:

- **Type** — the protocol and the destination:
  - **Webhook** — a generic HTTP `POST` with a stable JSON body (described below).
  - **DingTalk**, **WeCom**, **Feishu** — group robots. The message is a markdown
    card (DingTalk, WeCom) or text (Feishu); the robot key is part of the URL.
  - **Email** — sent through the workspace SMTP server; recipients are the fixed
    addresses and/or the people the event concerns.
- **Endpoint URL** — where an HTTP delivery is posted (webhook and the three chat
  kinds). It is stored encrypted and is never returned by a read; leave the field
  empty while editing to keep the stored one.
- **Recipients** (email only) — the fixed addresses that always receive the
  message, and an option to also notify the audience the in-app message
  addressed: the rule's owner, the initiator of a sync operation, or the
  workspace administrators for an event that concerns nobody in particular. At
  least one of the two is required. An email channel fails while no SMTP server
  is configured.
- **Subscription** — which event types (data quality, schema sync, OpenLineage,
  report activity; nothing selected means all) and the **minimum severity**. A
  channel below the floor receives nothing; the inbox is unaffected.
- **Message language** — the outbound text is rendered in this language
  (`zh-CN` or `en-US`).
- **Signing** — webhook, DingTalk and Feishu can sign their requests; WeCom's
  robot key is the whole credential. When on, the webhook request carries
  `X-Metaxisdata-Signature: sha256=<hex>` computed with your signing secret over
  the raw body, plus `X-Metaxisdata-Event` and `X-Metaxisdata-Delivery` headers.
  DingTalk and Feishu verify a timestamp and signature (below).
- **Deliver during quiet hours** — the channel ignores the workspace quiet-hours
  schedule; use it for an on-call channel that must page during a maintenance
  window.
- **Only receive events selected by a routing rule** — the channel does not
  receive events from its own subscription; a routing rule has to select it. Team
  channels use this so they do not also receive the whole workspace.

Delivery is asynchronous: the platform queues the event, posts it, and retries a
failure with backoff (1m, 5m, 15m, 1h, 6h). After six attempts the delivery is
**dead**; fix the cause and press **Retry**, which grants a fresh six-attempt
budget. An event addressed to five administrators still reaches a channel once.

### The webhook body

```json
{
  "eventId": "k3j9x0a2b7c1",
  "deliveryId": 42,
  "eventType": "DATA_QUALITY",
  "severity": "ERROR",
  "title": "Data quality: orders id not null failed on prod/app/public/orders",
  "text": "Status: PASS → FAIL · Severity: ERROR · Observed: 12 rows · Failed rows: 12/1000",
  "link": "https://metaxis.example.com/data-quality/executions/workspaces/ws-1/qualityExecutions/981",
  "occurredAt": "2026-10-31T09:12:44Z"
}
```

`link` is present only when the workspace has an **external URL** configured
(Settings → General); the message then points at the issue, execution or
instance page behind the event. The data-quality links carry the whole resource
name, because those detail pages read the name from the path. Redirects are not
followed: a 3xx answer is a failed attempt. The body is a fixed shape: fields are
added, never renamed or removed.

### Verifying the signature

Recompute HMAC-SHA256 over the raw request body with the channel's signing
secret and compare it with the header. The endpoint URL and signing secret are
written once and never shown again; rotate them by editing the channel.

### Chat robots

The three chat kinds speak their vendor's group-robot API:

- **DingTalk** — posts a markdown card to the robot's `.../robot/send`
  endpoint. With signing on, the request carries `timestamp` and `sign` query
  parameters, where `sign = base64(HMAC-SHA256(key=<secret>, data="<timestamp>\n<secret>"))`.
  A robot that is restricted by keyword or IP address does not need signing.
- **WeCom** — posts a markdown message to the robot's `.../webhook/send`
  endpoint; the key is the `key` query parameter, so the whole endpoint is the
  credential and there is nothing else to sign.
- **Feishu** — posts a text message to the custom bot's `.../hook/<token>`
  endpoint. With signing on, the body carries `timestamp` and `sign`, where
  `sign = base64(HMAC-SHA256(key="<timestamp>\n<secret>", data=""))`.

The robot answer's protocol code is part of delivery: an `errcode`/`code` that is
not zero is a failed attempt, even when the HTTP status is 200. WeCom truncates a
long message to its 4096-byte markdown limit. DingTalk and Feishu reject a signed
request whose timestamp is more than an hour off their clock, so keep the
server's clock synchronized (NTP).

### Email

Email delivery needs one workspace-wide SMTP server, configured on the same
page under **Email delivery (SMTP)**: the From address and optional name, host,
port, encryption (none, STARTTLS, or implicit TLS), authentication (none, PLAIN,
LOGIN, or CRAM-MD5), user name and password. Authentication cannot be combined
with unencrypted transport. The password is write-only: stored encrypted, never
returned by a read, redacted from the audit log; leave the field empty while
editing to keep the stored one. **Send test email** sends a message to your own
address and reports whether the SMTP transaction completed. To turn email off,
clear the From address and the host and save; the server deletes the setting, and
every email channel fails until it is configured again.

An email channel lists fixed recipients and/or follows the event's audience. The
audience is resolved when the delivery runs, so an owner who changes their
address receives it at the new one and a deleted account is skipped. One SMTP
transaction carries the fixed addresses and the audience together; a delivery
with more than 50 recipients fails rather than silently dropping people. A
recipient the server rejects is skipped as long as at least one other recipient
accepted the message. Recipients are envelope-only: the `To` header names nobody,
so a shared on-call mailbox does not learn the internal owners' and
administrators' addresses. A completed SMTP transaction is the receipt, so a
sent delivery has no error and no endpoint body. The **Test** action on an email
channel sends one message to that channel's fixed recipients (the SMTP card's
**Send test email** goes to your own address).

### Quiet hours and maintenance windows

A workspace schedule can hold outbound delivery during nights, weekends or a
planned maintenance window. Configure it on the same page under **Quiet hours**:
a time zone, one or more recurring weekly windows (days, start `HH:MM`, end
`HH:MM`; an end at or before the start crosses midnight), and optional one-off
maintenance windows with absolute start and end times. Channels can opt out with
**Deliver during quiet hours**.

Quiet hours **hold, never drop**: a delivery that falls inside a window is put
back to *pending* with its next attempt set to the moment the window ends. It
does not consume an attempt, so the six-attempt budget is not spent waiting, and
the first dispatcher tick after the window sends it. The inbox is unaffected. An
invalid or unreadable schedule is ignored so deliveries proceed, and a window
whose bounds fall in a daylight-saving transition is skipped for that day rather
than stretching into a day-long hold. A maintenance window is capped at 30 days,
so a typo cannot hold alerting indefinitely.

Saving a schedule releases the deliveries the previous one was holding, so
shortening quiet hours during an incident sends them on the next dispatcher tick.
A held delivery shows as *pending*; the Deliveries card shows its next attempt.

### Routing rules

A routing rule selects extra channels for the events whose in-app audience
matches it. Create one under **Routing rules**: match by event type, minimum
severity, rule owners and/or IAM groups (members of the group), then pick the
channels to deliver to. Empty fields are wildcards; a rule with no filters
selects every event. Routes are additive: a normally subscribed channel keeps its
events, while a routed-only channel receives only what a rule selects. A deleted
channel is ignored; the rule's other channels still deliver.

The data quality digest is the one event routing rules never select: it is a
scheduled workspace summary with no audience to match. Subscribe a channel to it
through its event types instead.

### The data quality digest

When an administrator enables the weekly digest under Settings → Data Quality,
the server posts one summary per week to every enabled channel whose event types
include **Data quality digest**. This is **opt-in**: a channel with no event
types (or other types only) gets no digest, so an existing configuration never
starts receiving a new periodic message by itself. The digest goes only to
outbound channels — it does not appear in the inbox.

The payload is a rendered title and plain-text summary: the rolling seven-day
period, executions by verdict, problems opened/recovered/still open, and the
owners and targets with the most to look at, plus a link to the Data Quality
overview when the deployment's external URL is configured. The generic webhook
body carries the same structured summary.

Email channels need at least one fixed address: the digest has no audience of its
own, so **include the audience** cannot resolve recipients for it. Quiet hours
still hold a digest delivery until the window ends (a channel can opt out). A
digest is sent at most once per ISO week; if the server missed the scheduled
minute it still sends within 24 hours, and a longer outage skips that week (one
warning is logged). See
[data-quality.md](data-quality.md#reports-exports-and-the-weekly-digest).

## Deliveries

The **Deliveries** card on the same page lists the most recent attempts: the
queued time, channel, event, state, attempt count, next attempt and last error.
States are *pending* (waiting or waiting for a retry), *sending*, *sent*, and
*dead* (out of attempts). Deliveries are kept 30 days; a channel's queued
deliveries are removed with it.

## Permissions and safety

Reading channels, deliveries, routing rules and quiet hours needs
`metaxisdata.settings.get`; changing a channel, a routing rule, the SMTP setting
or the quiet-hours schedule, testing a channel or email, and retrying a delivery
need `metaxisdata.settings.update`. Those changes and delivery retries are
recorded in the audit log, with the endpoint credential and the SMTP password
redacted. A test send (channel or email) is not audited: it queues nothing and
its response is third-party text that does not belong in the permanent ledger.

The endpoint URL is treated as a credential for every HTTP kind: it is encrypted
at rest with the deployment data key, never returned by an API read, redacted
from audit rows, and replaced with `<endpoint>` in recorded delivery errors. The
SMTP password is encrypted the same way. Because the destination is chosen by a
workspace administrator, the deployment allows requests to any `http`/`https`
address the administrator enters — the same trust boundary as an instance's
database connection; see [security-posture.md](security-posture.md).

Delivery is single-replica, like the rest of the background work: run one server
process. A restart does not lose a queued delivery; an interrupted attempt is
retried after its lease expires.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| No outbound message arrived, but the inbox has one | The channel is disabled, its event types exclude the event, its minimum severity is above the event's, or no channel is configured at all |
| A delivery shows `dead` | The last error names the cause (DNS, TLS, timeout, HTTP status, endpoint body). Fix the endpoint, then **Retry** |
| A delivery says "email delivery is not configured" | Save the **Email delivery (SMTP)** card first; an email channel queues while the server is unset and fails once its retry budget is spent |
| Test send fails but real deliveries work | The test message is sent through the same adapter; a 4xx from the endpoint usually means the endpoint rejects the test's `link` or its body shape |
| Email test fails with "SMTP authentication failed" or "unencrypted connection" | Choose STARTTLS or SSL/TLS; authentication is not allowed over an unencrypted connection. Check the user name and re-enter the password if it was rotated |
| Email test succeeds but an owner did not receive the email | The channel lists fixed recipients only, the owner's account has no address or was deleted, or the message is in spam. Add a fixed team address as the fallback |
| The message has no link | Configure **external URL** in Settings → General |
| A delivery stays *pending* for hours | It is inside a quiet or maintenance window. It is sent when the window ends; the channel bypasses the schedule with **Deliver during quiet hours** |
| A routed team channel receives nothing | The channel is marked routed-only and no rule selects this event, the rule is disabled, the owner is not in the named group, or the event type/severity does not match the rule |
| The endpoint receives a duplicate | Retries are at-least-once: a POST that timed out after the endpoint accepted it is retried. Deduplicate on `eventId`/`deliveryId` |
