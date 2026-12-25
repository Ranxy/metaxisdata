# Feishu link previews

Feishu **link previews** show a custom inline title under a Data Quality Issue or report link in a Feishu message. When a viewer sees a link whose host and path match a URL rule registered on the workspace's Feishu application, Feishu sends a `url.preview.get` callback to the application's long connection; the server answers within Feishu's three-second limit with the title, or with a generic prompt when it cannot identify the viewer or the viewer may not read the target. This release is inline-only: the response carries an inline title, and a preview card is not part of it.

The preview application is the customer's own **workspace-level Feishu application**, configured in Metaxisdata as a Feishu identity provider with **Link previews** switched on from **Settings → Feishu link previews**. A self-hosted deployment provides no shared preview application: the application, its URL rules and its availability belong to the customer's Feishu tenant. It is not an Agent channel application: URL rules are exclusive within a Feishu tenant, and the callback's `open_id` is scoped to the application, so the application that owns the rules must also be the one viewers sign in or connect through. The deliberate security trade-offs are recorded in [security-posture.md](security-posture.md); the separate agent-channel integration is described in [quality-agent-im.md](quality-agent-im.md).

## What a viewer sees

- **Issue links** show an inline title naming the Issue number, the rule title and the current state, for example `Issue #125 · Orders null-rate anomaly · OPEN`. A rule with no title shows its target path instead of the rule title.
- **Report links** show `Report · <title>`.
- Titles are plain text and bounded in length. Simplified Chinese and English titles are returned, with the English title as the fallback for other locales.
- Only Issue detail links and report links under the workspace **External URL** are previewed. Issue detail links have the form `{external_url}/data-quality/issues/workspaces/{workspace}/qualityIssues/{issue}` and report links have the form `{external_url}/reports/{workspace}/{report}`. Other routes, links on another host, public report links and malformed or partial paths are not; if a callback still reaches the server for one, it gets the generic prompt.
- **Generic prompt.** A viewer who is not linked to the preview application, whose linked account is inactive or has sign-in turned off, who may not read the target, or whose link is unknown or could not be resolved sees the generic inline title `Metaxisdata · Sign in to preview` in the Chinese and English locales, with no resource title, number, state or other business data. Other client locales, and a callback that cannot produce any response within its budget, fall back to the plain `Metaxisdata` title. The generic message does not distinguish an unlinked viewer, a denied viewer and a missing resource, so a preview cannot be used to probe whether an account or resource exists.
- **Snapshots.** A preview is what the server returned when the client fetched it. It can lag a later change or outlive a change of access; opening the link loads the live page and the live permission check.
- When no custom preview is returned, Feishu may show a bare link or its own crawl of the page. The product's single-page shell carries no Issue or report data in its document title or meta tags.

## The preview application

### One application per Feishu tenant

- A Feishu app's URL rules and app-scoped `open_id` are scoped to that app. Each Feishu tenant therefore uses its own workspace-level application, configured as one **Feishu identity provider** with **Link previews** switched on from **Settings → Feishu link previews**. Multiple Feishu identity providers can serve previews; each needs its own app, URL rules and availability, and each enabled application gets its own preview connection. Enable previews on one identity provider per application.
- The application is **not an Agent channel application**. A Feishu app that is used for agent channels cannot own link previews: switching on **Link previews** for a provider whose App ID is used by an Agent channel is refused when saving, and a channel later configured with the preview app's App ID stops the preview connection. Use a separate app. An existing Feishu sign-in app that is not an agent channel app can take this role.
- A viewer must have signed in or connected through this identity provider. Being recognized by an agent bot, or being linked through a different Feishu app, is not enough.

### Feishu application requirements

| Setting | Requirement |
| --- | --- |
| Application and version | A self-built application with a published **production** version. Test versions cannot configure link previews. |
| Capability | **Link preview**. |
| Callbacks | **Events and callbacks → Callbacks** in **long connection** mode, with `url.preview.get` subscribed. No public callback URL is needed. The preview connection resolves no bot identity and needs no message or chat events or card-action callback; clear existing event and card-action subscriptions so this app serves only link previews. The Bot capability itself is not used by the preview connection; keep it only if the console or another use of the app needs it. |
| Scopes | `im:url_preview.update` for refresh. No contact, email or phone scope is needed for previews. |
| Redirect URL | `{external_url}/oauth/callback`, the same callback OAuth sign-in and Connect use. |
| URL rules | `{host}{base}/data-quality/issues/**` and `{host}{base}/reports/**` on the **Link preview** page. |
| Availability | Every user who should see previews must be in the app's availability scope. Feishu applies the app's preview rules only inside that scope; a user outside it gets no custom preview. |

### URL rules

- The rule is a host and path with **no scheme**; `{host}` is the host and non-default port of the workspace **External URL**, and `{base}` is its base path (empty when there is none). The setup guide derives both from the External URL. Links themselves must start with `http://` or `https://` to trigger a preview; the server only recognizes links on the External URL's HTTPS origin and base path.
- Use the wildcard form `/**`. In live testing, a rule without a wildcard matched only the exact path and did not cover subpaths, so the `/**` rules above are required for Issue detail and report links. Query strings do not affect matching.
- Rules are exclusive within a Feishu tenant: another self-built app in the same tenant cannot register an overlapping host or path. An app can carry at most 10 rules.
- After adding rules, publish the application and confirm each rule shows **Active**, not `To be published`. In live testing a rule sometimes stayed pending after the first publish and became Active only after a second publish. A rule that is not Active does not take effect even when a version is published.

### External URL

The workspace **External URL** under **Settings → General** must be an `https://` URL with a fully qualified domain name. An IP address, `localhost` or a non-HTTPS URL is refused when **Link previews** is switched on; the **Feishu link previews** page warns and links to **Settings → General** when the value is missing or invalid. Changing the External URL to an invalid value later stops the preview connection until it is fixed. Link previews add no environment variables: the deployment still reads only the variables in [deploy.md](deploy.md).

The URL rules use this host, and the preview callback only accepts links on this origin and base path. The setup guide includes the External URL's non-default port and base path in the rules. Changing the External URL means the old links keep the old host and no longer match the new rules: register and publish the new rules, confirm they are Active, update the redirect URL, and have viewers sign in or connect again if the app itself changed.

The preview callback travels over the app's long connection, so the link host does not need to be reachable from Feishu for a custom preview to work. Users must still be able to open the link, and Feishu's own fallback crawl may fetch the page.

### One connection per application

Feishu delivers each callback to one of an application's connected long-connection clients at random, and the deployment runs one server replica. Keep exactly one connection: do not connect a development client, an old server version or another process with the same App ID, and do not run a second replica. A stale client that receives a callback returns no preview, and Feishu does not retry.

## Viewer identity and access

A preview is personalized per viewer, so the server authorizes each callback against the viewer's app-scoped `open_id`.

### Who is recognized

A viewer receives a personalized title only when all of these hold:

- The viewer signed in or connected through the Feishu identity provider that owns the preview application, so its external account has an `open_id` recorded for this app.
- The external account is active and belongs to the Feishu provider, with an issuer matching the callback's tenant.
- The product user is an active `END_USER`.
- Sign-in is enabled on the external account. Turning sign-in off under **Linked accounts** in the user menu stops the viewer's personalized previews even though the account remains linked.

Preview resolution does not use the contact directory, email, phone number, `union_id`, message sender, chat membership or an agent link code, and another Feishu application's `open_id` never matches. A user is linked by signing in with this provider or by choosing **Connect** for it under **Linked accounts** in the user menu; a link code for an agent bot is for Agent recognition only and does not link the preview application.

A viewer who is not recognized gets the generic prompt, the same output as a viewer whose target is not readable.

### What may be previewed

- **Issue** — any active workspace member may read an Issue in the workspace; the preview requires the link's workspace to be the current workspace and uses the same read path as the Issue page.
- **Report** — the preview uses the same gate as opening the report: an administrator, the owner, a user or group the report is shared with, or the whole workspace when the report is shared workspace-wide; the report must be ready and not deleted. Sharing changes and group membership apply on the next callback.
- **Everything else** — not a workspace member, a private or deleted report, a missing resource, another workspace, another host, an unsupported route or an internal failure produces the same generic prompt. The server does not distinguish these outcomes to the viewer; the outcome categories appear only in the metrics and the **Feishu link previews** status card.

The title is the only product content a preview carries: the Issue number, rule title and state, or the report title. It does not carry the report summary or body, sample data, SQL, notes, comments, approvals or owner details, and a preview is not an authorization: opening the link always checks the signed-in viewer again.

## Refresh

### What is stored

When a personalized preview is returned, the server records the callback's `preview_token` against the Issue or report and records the viewer's `open_id` with it. The token is per message and link, shared by everyone who sees that link; the content is per viewer. The token is stored encrypted (its lookup digest and ciphertext are separate), and a token keeps the 100 most recent viewers; viewers beyond that are not recorded, so refresh does not target them. A token row and its viewer rows are retained for 30 days from creation; the preview runner's hourly cleanup prunes older rows while the server runs.

### When a refresh is requested

A queued refresh is requested when a covered change commits:

- an Issue is acknowledged, resolved, updated or recovered by the check runner;
- a rule's title changes;
- a report is deleted;
- a report's sharing or visibility changes.

Marking a refresh is best effort. If marking fails, the state change still commits and the error is logged; the preview may stay as it was until the next fetch.

### How a refresh runs

A worker picks due tokens and calls Feishu's preview update endpoint (`batch_update`) with explicit `open_ids`. It never omits `open_ids`: an update without them refreshes the preview for every member of the group and amplifies traffic. Feishu's limits apply: 5 requests per second, one update per token per 5 seconds, at most 10 tokens and 100 `open_ids` per request. The worker batches tokens whose combined viewer set fits the `open_ids` limit. A token with no recorded viewer is skipped rather than sent without targets. A successful update clears the request; a failed update stays queued and is retried after 30 seconds while its row is retained.

Refresh runs only for an application that is currently eligible to serve previews: the provider has **Link previews** switched on, the workspace External URL is valid and the App ID is not an Agent channel app. While an application is ineligible, its due rows are not sent and stay queued for retry until it is eligible again.

Refresh only asks Feishu to fetch the preview again; the new content is still produced by the callback and authorized for that viewer. Clients can miss a refresh: the viewer may be offline, may have left the chat, may hold an expired token or may not refetch. Already-rendered previews cannot be retracted. Removing access or deleting a report stops new personalized previews and makes the next fetch return the generic prompt, but it cannot erase a title already shown on a client. A temporary preview in the message composer has no token: it is answered with the same title but is not stored or refreshed.

## Setup

### The in-app setup page

Each self-hosted deployment configures the customer's own Feishu self-built application, so the guided setup and the enable switch live in the product, under **Settings → Access & permissions → Feishu link previews** (`/settings/feishu-link-preview`). The page needs `metaxisdata.identityProviders.list`. The **Enable link previews** switch is disabled without `metaxisdata.identityProviders.update`, the **Connection status** card is hidden without `metaxisdata.identityProviders.get`, and the **Verify the setup** card appears only when the workspace External URL is valid and the viewer has both `metaxisdata.dataQuality.issues.list` and `metaxisdata.dataQuality.issues.get`, or `metaxisdata.reports.read`.

The page selects one of the workspace's Feishu identity providers (a selector appears when there is more than one) and shows its title and App ID. When none exists, it says that link previews need a Feishu self-built app configured as a Feishu identity provider and offers **Go to Identity providers**. With a provider selected, the page offers **Edit identity provider** and these cards:

- **Link previews** — the **Enable link previews** switch for the selected provider. The toggle saves immediately through the same update path as the identity-provider form, and a refused enable shows the server's message. Enabling is refused when the workspace External URL is not a valid HTTPS FQDN or when the App ID is used by an Agent channel application; turning previews off is always allowed. Without update permission the switch is disabled and the card says it is read-only.
- **Connection status** — the process-local preview connection state and the last `url.preview.get` callback handled by this server process, with **Refresh status**; see **Enable and runtime status**.
- **Verify the setup** — the **Latest issue link** and **Latest report link** from this workspace with **Copy link**, when the External URL is valid and you can list and get Issues or read reports; see **Verify**.
- **Connect your own Feishu app** — the setup guide. It begins with the **External URL prerequisite** (the current URL, or that none is configured) and derives the copyable values for the selected application from the workspace External URL and the provider's App ID: the two URL rules, `url.preview.get`, `im:url_preview.update` and the redirect URL, each with a **Copy** button, with links into the customer's own Feishu developer console for the app, capability, URL rules, callbacks, scopes, security settings and versions. Its introduction states that the app is also the workspace's Feishu sign-in provider, that viewers must sign in or connect through it under the user menu's **Linked accounts**, and that it must not be an Agent channel app.

When the workspace External URL is missing or invalid, the page and the guide warn and offer **Configure external URL**, which opens **Settings → General**. The console requirements and details below remain the reference for what the guide asks you to configure.

### Before you start

- **Deploy first.** The callback handler and refresh worker must be in the running release before the Feishu application starts sending preview callbacks. Run one server replica, and do not leave a development client or an old server version connected with the application's credentials.
- **Set the workspace External URL.** Under **Settings → General**, set the HTTPS FQDN visitors use. The URL rules derive their host from this value, so set it before copying the guide's values. See **External URL**.
- **Configure the Feishu identity provider.** The preview application is the workspace's Feishu sign-in provider. Configure it under **Settings → Identity providers**; after the redirect URL is registered and a version is published, run **Test connection**; see **Identity provider**.
- **Use the customer's own application.** The self-built application belongs to the customer's Feishu tenant. One application per tenant; a different host needs its own URL rules, and a different application can be configured instead. The application cannot be an Agent channel application.

### Guided setup

1. Set the workspace **External URL** under **Settings → General** to the HTTPS FQDN visitors use. An IP address, `localhost` or a plain-HTTP URL is refused for link previews, even though OAuth sign-in can run on loopback for local development. Do not enable `url.preview.get` or URL rules yet.
2. Configure the Feishu identity provider under **Settings → Identity providers** with the application's App ID and App secret. Register the redirect URL `{external_url}/oauth/callback` on the application and publish a version with the administrators and testers in its availability scope; then run **Test connection**. The guide's redirect step confirms the same value.
3. Open **Settings → Feishu link previews**, select the provider, and follow the **Connect your own Feishu app** guide in the customer's Feishu developer console:
   - add the **Link preview** capability;
   - on the **Link preview** page, add the two URL rules `{host}{base}/data-quality/issues/**` and `{host}{base}/reports/**` using the values the guide derives and keep the `/**` suffix;
   - under **Events and callbacks → Callbacks**, choose **long connection** and subscribe to `url.preview.get`; remove message, chat and card-action subscriptions from this application, and do not use it for an Agent channel;
   - add the `im:url_preview.update` permission;
   - confirm the redirect URL `{external_url}/oauth/callback`;
   - publish a production version, include every user who should see previews in the application's availability scope, and confirm each rule shows **Active**, not `To be published`. A test version cannot configure link previews.
4. Turn on **Enable link previews** on the **Feishu link previews** page; the toggle saves immediately. Enabling is refused when the workspace External URL is not a valid HTTPS FQDN or when the App ID is used by an Agent channel application. Once the switch is on, the External URL is valid and the App ID is not an Agent channel app, the server opens the preview connection; press **Refresh status** on the **Connection status** card after saving to see it. See **Enable and runtime status**.
5. Have the intended viewers sign in with this provider or choose **Connect** for it under **Linked accounts** in the user menu. A viewer who has never signed in or connected through this application sees the generic prompt; that is expected coverage, not an error.
6. Send the links from **Verify the setup** in Feishu and refresh the **Connection status** card; see **Verify**.

The sections below give the details behind each step.

### Identity provider

Under **Settings → Identity providers**, create or edit the **Feishu** identity provider for the same application. This form configures sign-in and credentials; it does not carry the **Link previews** switch, and saving an edit keeps the provider's stored preview setting. A note on the form points to **Open Feishu link previews**. Because the form keeps that setting, an edit that leaves previews on passes the same External URL and Agent channel checks; fix an invalid External URL under **Settings → General** first, or turn previews off on the **Feishu link previews** page.

1. Enter the App ID and App secret. The secret is write-only and encrypted; an empty secret on update keeps the stored one.
2. Run **Test connection** once the redirect URL is registered and a version is published. It completes an OAuth sign-in through `{external_url}/oauth/callback`; it validates the credentials and callback, not the URL rules or preview callback, so still send a real link after setup.
3. Enable previews on the **Feishu link previews** page under **Settings → Access & permissions**, also reachable from the **Link previews** action on **Settings → Identity providers**. The switch is saved through the same update path as the provider; enabling is refused when the workspace External URL is not an HTTPS FQDN or when the App ID is also used by an Agent channel application.
4. The server opens the preview connection once the switch is on, provided the External URL is valid and the App ID is not an Agent channel app. Changing the provider's App ID or secret restarts the connection; turning the switch off on the **Feishu link previews** page or deleting the provider stops it. An invalid External URL, or an App ID that becomes an Agent channel app, stops it until corrected. The provider also remains the sign-in provider for its users, so its OAuth settings must stay valid.
5. Have the intended viewers sign in with this provider or **Connect** it under **Linked accounts** in the user menu. A user who has never signed in or connected through this app sees the generic prompt; that is expected coverage, not an error.

### Enable and runtime status

The **Connection status** card on the **Feishu link previews** page shows the runtime state of the selected provider. It is operational state, not configuration, and it is deliberately process-local:

- The state lives in the server process and starts empty when the server starts; a restart clears it, and the card notes that it resets on restart. It is neither stored nor aggregated across replicas: the card answers for the replica handling the request, so a multi-replica deployment has one answer per replica and the card is not a health check for the others. The deployment runs one replica.
- Reading the card needs `metaxisdata.identityProviders.get`; without it the card is hidden.
- The card reads the state when the page opens and when you select another provider, and **Refresh status** re-reads it; the page does not poll. A refresh does not reconnect, call Feishu or fetch a preview. The server retries a failed connection on its own schedule, so a **Connection error** can clear on a later refresh without saving the page again.

The card shows:

- **Preview connection** — a **Connected** or **Not connected** badge. When a failure was recorded, a **Connection error** line carries the last failure text; otherwise, when the connection state has changed, the card shows when it last changed as **Since** followed by the time. **Connected** means the preview long connection for the provider is established. **Not connected** means the process holds no connection; with no recorded failure the card has no **Connection error** line, which also covers the first moments after the switch is saved or after a restart, a switch that is off, and an application the server has not opened a connection for because the External URL is invalid or the App ID is used by an Agent channel application. After a connection fails or exits, the last failure text is kept on the card so the error explains itself.
- **Last preview** — the time of the last `url.preview.get` callback this process handled for the provider's App ID, the outcome label and the link kind. **No preview request handled yet** means this process has handled no callback for the app since the server started. The outcome labels mean:
  - **Resolved** (`ok` in the metrics) — a personalized title was returned.
  - **Viewer not linked** (`unlinked`) — the viewer is not recognized through this application: never signed in or connected through it, sign-in turned off, the account inactive or from another tenant.
  - **Cannot read** (`denied`) — the viewer is recognized but may not read the target.
  - **Unknown link** (`unknown`) — the callback's link or resource was not recognized: a link outside the workspace External URL or in another workspace, an unsupported route, a missing target, or a callback missing required fields.
  - **Error**, **Timed out** or **Server overloaded** (`error`, `timeout`, `overloaded`) — the server could not answer because of an internal failure, its internal deadline or the concurrency bound, and returned the generic title.

The link kind is **Issue**, **Report** or **Other link** (`other` covers callbacks that did not resolve to an Issue or report route, including malformed or unsupported links). A callback for a different app that is not configured as this provider does not appear here.

The last preview is one callback, not a health signal. A single successful test link proves that one callback from this application reached this process and resolved one viewer and target; it does not prove every rule, route or viewer. When no callback reaches the server — the switch is off, the subscription or URL rule is wrong, or the link is outside the External URL — the last-preview field stays as it was. The card carries no preview title, link URL or viewer identifier. The metrics described in **Monitoring** below aggregate callbacks and remain the record for rates, alerts and refresh outcomes; the status card is in addition to them.

### Verify

The **Verify the setup** card is shown when the workspace External URL is valid and your account can list and get Issues (`metaxisdata.dataQuality.issues.list` and `metaxisdata.dataQuality.issues.get`) or read reports (`metaxisdata.reports.read`). It offers the **Latest issue link** and **Latest report link** from this workspace with **Copy link**; the Issue link needs both Issue permissions and the report link needs report read, and when there is no Issue or report yet the card offers **Open issues** or **Open reports** instead. Copy a link, paste it into a Feishu chat where a viewer linked through this app can see it, then press **Refresh status** on the **Connection status** card:

- Send an Issue link and a report link from a linked user inside the application's availability scope, in a chat where the viewer can see the link. Both should show their inline title, and **Last preview** should show **Resolved** with kind **Issue** or **Report**. Repeat with a link carrying a query string.
- Send the same links as a viewer who is not linked to this provider: both should show the generic prompt without the Issue or report title, and **Last preview** shows **Viewer not linked**.
- Open a report the viewer may not read (not shared with them or their group, or not ready) and send its link: the viewer should get the generic prompt, with no title or summary, and **Last preview** shows **Cannot read**. A missing or malformed link should give the same prompt with **Unknown link**.
- A viewer outside the application's availability scope gets no custom preview. Add them to the scope and publish a new version if that is not intended.
- Check the health metrics and logs in **Monitoring** below alongside the status card. A personalized title counts as `ok`; callbacks that return the generic prompt count under `unlinked`, `denied`, `unknown`, `error`, `timeout` or `overloaded`, and refresh attempts appear under their outcome.

## Monitoring

With `--metrics-addr` set, the server exports:

- `metaxisdata_feishu_link_preview_requests_total{result,kind}` — callbacks by result and link kind (`issue`, `report`, `other`). `ok` is a personalized title; `unlinked`, `denied`, `unknown`, `error`, `timeout` and `overloaded` are the generic paths. Alert on a sustained `error`, `timeout` or `overloaded` rate, which means callbacks are falling back instead of rendering.
- `metaxisdata_feishu_link_preview_duration_seconds{kind}` — callback latency by link kind. Feishu gives the callback three seconds; the server uses a shorter internal deadline and bounded concurrency, returning the generic title when it cannot finish in time.
- `metaxisdata_feishu_link_preview_inflight` — callbacks currently being handled. A sustained value at the bound explains `overloaded`.
- `metaxisdata_feishu_link_preview_refresh_total{outcome}` — refresh attempts by outcome: `refreshed`, `failed`, or `skipped` for a due token with no recorded viewer or an app that is not currently eligible to serve previews.

The **Connection status** card on the **Feishu link previews** page is in addition to these metrics: it shows this process's current connection state and last callback, while the metrics are the aggregate record to alert on.

Labels carry no user, URL, token or resource identifier. Logs record connection state with the identity provider and App ID, a degraded callback with its outcome and link kind, a refresh failure with the App ID and token count, and the number of expired tokens removed. They do not contain the viewer's `open_id`, the link URL, the preview token or the message and chat identifiers.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| The **Connection status** card says **Not connected** and **Last preview** says **No preview request handled yet** | First check the **Feishu link previews** page for the selected provider: **Enable link previews** is on and saved, the workspace External URL is a valid HTTPS FQDN, and the App ID is not used by an Agent channel application. The status is process-local and starts empty after a restart, so press **Refresh status** and allow a moment for the connection. **Not connected** with no error can also mean the switch is off or the app is not eligible yet; a **Connected** badge only proves the long connection is up, so send the links from **Verify the setup** to test the callback subscription and URL rules. |
| The **Connection status** card shows a **Connection error** line | The text is the last failure reported by the Feishu long connection. Check the App ID and secret, that the application is published, that the server can reach Feishu's long-connection endpoint, and that no other client is connected with the same App ID. The server retries after a failure; press **Refresh status** after the retry and check the server logs for the connection state. |
| **Last preview** shows **Viewer not linked** (`unlinked`) | The viewer is not recognized through this application: they never signed in or connected through this Feishu identity provider, their external account is inactive or has sign-in turned off, the product user is inactive, or the callback's tenant does not match. Send the link as a viewer who signed in or connected through this app; recognition by an agent bot or a link through another app is not enough. |
| **Last preview** shows **Cannot read** (`denied`) | The viewer is recognized but may not read the target. For a report, check it is ready and shared with the viewer or their group; for an Issue, the viewer must be an active workspace member. Change the access, then have the viewer fetch the preview again. |
| **Last preview** shows **Unknown link** (`unknown`) | The callback's link or resource was not recognized: the link is not on the workspace External URL or its base path, points at another workspace, uses an unsupported route, or the target is missing; a callback missing required fields also lands here. Check the External URL, the link form and the URL rules, then send the link from **Verify the setup** again. |
| **Last preview** shows **Error**, **Timed out** or **Server overloaded** (`error`, `timeout`, `overloaded`) | The server could not answer: an internal failure, its internal deadline or the concurrency bound, and the viewer got the generic title. Check the server logs and the link-preview metrics in **Monitoring** below, then retry; alert on a sustained rate of these outcomes. |
| No preview at all; the message shows a bare link or Feishu's own page crawl | The app is published in a production version with **Link preview**; `url.preview.get` is subscribed in **long connection** mode; the link's URL rule is **Active** and covers the path with `/**`; the link starts with `http://` or `https://` and matches the External URL; the viewer is in the app's availability scope; **Enable link previews** is on and saved for the provider on the **Feishu link previews** page and the **Connection status** card says **Connected** (a **Connection error** or **Not connected** explains itself there and in the connection log). Also check that no development client or old version is connected with the same App ID. |
| Feishu shows its own crawl of the page (`MetaxisData`) or the raw link instead of the custom title | The callback did not answer or did not match. Use the checks in the row above; this is Feishu's fallback, not an error from the server. |
| Every viewer gets the generic prompt | No viewer is recognized through this application. Check that users signed in or connected through this identity provider, their external account is active and has sign-in enabled, the product user is active, and the link host and workspace match the External URL and this workspace. **Last preview** on the **Feishu link previews** page names the outcome for the last callback: **Viewer not linked** points at the identity checks, **Cannot read** at access and **Unknown link** at the link. The metrics split `unlinked` from `denied` and `unknown` without naming the user; if they show `error`, `timeout` or `overloaded`, check the server logs and load. |
| Some viewers get the generic prompt while others see titles | Previews are per viewer. The affected viewers are not linked to this application, have sign-in turned off, or are not allowed to read that target; being recognized by an agent bot or linked through another app is not enough. |
| A specific Issue never shows a title | The link must use the Issue detail route under the workspace External URL; the viewer must be an active workspace member. A link outside the External URL, in another workspace or on an unsupported route returns the generic prompt. |
| A specific report shows only the generic prompt | The report must be ready, not deleted and readable by the viewer under the report's own access rule (administrator, owner, shared user or group, or workspace-visible). Share the report or add the group, then have the viewer fetch the preview again. |
| A preview is stale after an Issue is resolved or acknowledged, a rule is renamed, or a report is shared or deleted | Refresh is best effort; the viewer may be offline, may have left the chat, may hold an expired token or may not refetch. The refresh metric shows `refreshed`, `failed` and `skipped`. Clicking the link opens the live page, which is authoritative. |
| A viewer still sees a title after losing access or deleting the report | Already-rendered previews cannot be retracted. The next callback or successful refresh returns the generic prompt; a client that never refetches keeps its old copy. |
| A card or preview buttons do not appear | Expected: this release returns only an inline title, no card. |
| A URL rule is refused or cannot be saved | Rules are exclusive within the tenant; another self-built application already owns the host or path, or the host uses an IP address, `localhost` or a name without a top-level domain. Remove the conflicting rule or use the External URL's host. |
| A rule stays `To be published` after publishing | Publish the application again and confirm each rule is **Active**; a rule can stay pending after the first publish. |
| Link previews cannot be turned on | Enabling on the **Feishu link previews** page is refused when the workspace External URL is not an HTTPS FQDN or when the App ID is also configured as an Agent channel application; the page shows the server's message. Fix the External URL under **Settings → General** or use a separate app. The page lists only Feishu identity providers, so configure one first if the page shows no Feishu provider. |
| Preview stopped after the External URL changed | Old links still point at the old host and do not match the new rules. Register and publish the new URL rules, confirm they are Active, register the new `{external_url}/oauth/callback`, and have users sign in or connect again if the app changed. A **Connection error** or **Not connected** on the **Connection status** card can follow an invalid External URL; fix the value and check the card again. |
| No custom preview for a new user | Add the user, department or group to the app's availability scope and publish a new version; availability changes take effect in a published version. The app's preview rules apply only inside the scope, even when the product has linked their account. |
| Preview works for a while, then stops | Check the **Connection status** card first: a **Connection error** or **Not connected** points at the connection. Check the application has exactly one connection; a second client using the same App ID can take callbacks and return no preview. Confirm the release with the handler is the one running and that the connection was not stopped by a provider change or invalid External URL. |

## Rollback

- **Turn off the switch.** Turn off **Enable link previews** on the **Feishu link previews** page. The preview connection stops and the server answers no new callbacks; sign-in through the provider is unaffected. Previews already rendered remain on clients, and a new client may see a bare link or Feishu's fallback crawl. Refreshes stop.
- **Remove the Feishu configuration.** Delete the two URL rules and the `url.preview.get` callback subscription, and remove the **Link preview** capability if this app has no other use for it; publish a new version. Feishu then sends no preview callbacks even if the product switch is on.
- **Keep the data implications in mind.** No data migration or manual cleanup is needed. The stored preview tokens and viewers are operational rows retained for 30 days and pruned by the preview runner's hourly cleanup while the server runs; they do not hold report content. Already-rendered previews are not revoked by either switch.
- **Do not delete the identity provider just to stop previews** unless sign-in through it is also meant to stop: deleting it also removes that sign-in path, and its Feishu accounts survive by tenant and `union_id` but cannot sign in until a provider in the same tenant and developer scope is configured again.

## See also

- [security-posture.md](security-posture.md) — the accepted decisions for cached previews, viewer identity, retained refresh state and process-local runtime status.
- [quality-agent-im.md](quality-agent-im.md) — identity providers, OAuth sign-in, **Linked accounts** and agent-channel recognition, which is separate from link previews.
- [quality-agent-im-runbook.md](quality-agent-im-runbook.md) — configuring OAuth sign-in providers, linking accounts and account management.
- [reports.md](reports.md) — report sharing, public links and the report access rule.
- [data-quality.md](data-quality.md) — Issues, their states and their links.
- [deploy.md](deploy.md) — running one server process and the deployment's environment variables.
