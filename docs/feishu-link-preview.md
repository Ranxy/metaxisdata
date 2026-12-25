# Feishu link previews

Feishu **link previews** show a custom inline title under a Data Quality Issue or report link in a Feishu message. When a viewer sees a link whose host and path match a URL rule registered on the workspace's Feishu application, Feishu sends a `url.preview.get` callback to the application's long connection; the server answers within Feishu's three-second limit with the title, or with a generic prompt when it cannot identify the viewer or the viewer may not read the target. This release is inline-only: the response carries an inline title, and a preview card is not part of it.

The preview application is a **workspace-level Feishu application** configured in Metaxisdata as a Feishu identity provider with **Link previews** enabled (the provider's `link_preview_enabled` field). It is not an Agent channel application: URL rules are exclusive within a Feishu tenant, and the callback's `open_id` is scoped to the application, so the application that owns the rules must also be the one viewers sign in or connect through. The deliberate security trade-offs are recorded in [security-posture.md](security-posture.md); the separate agent-channel integration is described in [quality-agent-im.md](quality-agent-im.md).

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

- A Feishu app's URL rules and app-scoped `open_id` are scoped to that app. Each Feishu tenant therefore uses its own workspace-level application, configured as one **Feishu identity provider** with **Link previews** enabled. Multiple Feishu identity providers can enable link previews; each needs its own app, URL rules and availability, and each enabled application gets its own preview connection. Enable previews on one identity provider per application.
- The application is **not an Agent channel application**. A Feishu app that is used for agent channels cannot own link previews: enabling **Link previews** on an identity provider whose App ID is used by an Agent channel is refused when saving, and a channel later configured with the preview app's App ID stops the preview connection. Use a separate app. An existing Feishu sign-in app that is not an agent channel app can take this role.
- A viewer must have signed in or connected through this identity provider. Being recognized by an agent bot, or being linked through a different Feishu app, is not enough.

### Feishu application requirements

| Setting | Requirement |
| --- | --- |
| Application and version | A self-built application with a published **production** version. Test versions cannot configure link previews. |
| Capability | **Link preview**. |
| Callbacks | **Events and callbacks → Callbacks** in **long connection** mode, with `url.preview.get` subscribed. No public callback URL is needed. The preview connection resolves no bot identity and needs no message or chat events or card-action callback; clear existing event and card-action subscriptions so this app serves only link previews. The Bot capability itself is not used by the preview connection; keep it only if the console or another use of the app needs it. |
| Scopes | `im:url_preview.update` for refresh. No contact, email or phone scope is needed for previews. |
| Redirect URL | `{external_url}/oauth/callback`, the same callback OAuth sign-in and Connect use. |
| URL rules | `{host}/data-quality/issues/**` and `{host}/reports/**` on the **Link preview** page. |
| Availability | Every user who should see previews must be in the app's availability scope. Feishu applies the app's preview rules only inside that scope; a user outside it gets no custom preview. |

### URL rules

- The rule is a host and path with **no scheme**; `{host}` is the host, non-default port and base path (if any) of the workspace **External URL**. Links themselves must start with `http://` or `https://` to trigger a preview; the server only recognizes links on the External URL's HTTPS origin and base path.
- Use the wildcard form `/**`. In live testing, a rule without a wildcard matched only the exact path and did not cover subpaths, so the `/**` rules above are required for Issue detail and report links. Query strings do not affect matching.
- Rules are exclusive within a Feishu tenant: another self-built app in the same tenant cannot register an overlapping host or path. An app can carry at most 10 rules.
- After adding rules, publish the application and confirm each rule shows **Active**, not `To be published`. In live testing a rule sometimes stayed pending after the first publish and became Active only after a second publish. A rule that is not Active does not take effect even when a version is published.

### External URL

The workspace **External URL** under **Settings → General** must be an `https://` URL with a fully qualified domain name. An IP address, `localhost` or a non-HTTPS URL is refused when **Link previews** is enabled; changing the External URL to an invalid value later stops the preview connection until it is fixed.

The URL rules use this host, and the preview callback only accepts links on this origin and base path. If the External URL has a port or base path, include them in the rules. Changing the External URL means the old links keep the old host and no longer match the new rules: register and publish the new rules, confirm they are Active, update the redirect URL, and have viewers sign in or connect again if the app itself changed.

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
- Sign-in is enabled on the external account. Turning sign-in off on **Linked accounts** stops the viewer's personalized previews even though the account remains linked.

Preview resolution does not use the contact directory, email, phone number, `union_id`, message sender, chat membership or an agent link code, and another Feishu application's `open_id` never matches. A user is linked by signing in with this provider or by choosing **Connect** for it on **Linked accounts**; a link code for an agent bot is for Agent recognition only and does not link the preview application.

A viewer who is not recognized gets the generic prompt, the same output as a viewer whose target is not readable.

### What may be previewed

- **Issue** — any active workspace member may read an Issue in the workspace; the preview requires the link's workspace to be the current workspace and uses the same read path as the Issue page.
- **Report** — the preview uses the same gate as opening the report: an administrator, the owner, a user or group the report is shared with, or the whole workspace when the report is shared workspace-wide; the report must be ready and not deleted. Sharing changes and group membership apply on the next callback.
- **Everything else** — not a workspace member, a private or deleted report, a missing resource, another workspace, another host, an unsupported route or an internal failure produces the same generic prompt. The server does not distinguish these outcomes to the viewer; the outcome categories are metrics only.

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

Refresh runs only for an application that is currently eligible to serve previews: the provider has **Link previews** on, the workspace External URL is valid and the App ID is not an Agent channel app. While an application is ineligible, its due rows are not sent and stay queued for retry until it is eligible again.

Refresh only asks Feishu to fetch the preview again; the new content is still produced by the callback and authorized for that viewer. Clients can miss a refresh: the viewer may be offline, may have left the chat, may hold an expired token or may not refetch. Already-rendered previews cannot be retracted. Removing access or deleting a report stops new personalized previews and makes the next fetch return the generic prompt, but it cannot erase a title already shown on a client. A temporary preview in the message composer has no token: it is answered with the same title but is not stored or refreshed.

## Setup

### Rollout order

The callback handler must be in the running release before the Feishu application starts sending preview callbacks.

1. Deploy the release that contains the preview handler and refresh worker, and run one server replica. Do not enable `url.preview.get` or URL rules yet, and do not leave a development or old client connected with the app's credentials.
2. Set the workspace **External URL** to the HTTPS FQDN visitors use.
3. In the Feishu console, register `{external_url}/oauth/callback` on the app, include the administrators and testers who will sign in in the app's availability scope, and publish a version, so sign-in and **Test connection** work. Do not add the preview callback or URL rules yet.
4. Configure the Feishu identity provider with the app's App ID and secret and run **Test connection**; then enable **Link previews** on it.
5. Add the **Link preview** capability, the long-connection `url.preview.get` callback, `im:url_preview.update` and the two URL rules; expand the app's availability to include the intended viewers; publish and confirm every rule is **Active**.
6. Send test links and verify.

The sections below give the details for each step.

### External URL

Set **Settings → General → External URL** before enabling previews. Link preview needs an HTTPS URL whose host has a top-level domain; an IP address, `localhost` and plain HTTP are refused, even though OAuth sign-in can run on loopback for local development. Link previews add no environment variables: the deployment still reads only the variables in [deploy.md](deploy.md).

### Feishu application

Use the workspace-level app that is, or will be, the Feishu identity provider; do not use an Agent channel app.

1. Add **Link preview** under the application's capabilities.
2. Under **Events and callbacks → Callbacks**, choose **long connection** and subscribe `url.preview.get`. Remove message, chat and card-action subscriptions from this app; the preview connection does not use the Bot capability.
3. Add the `im:url_preview.update` scope. The redirect URL `{external_url}/oauth/callback` is the one OAuth sign-in uses; if the app is new, register and publish it before running **Test connection**. Preview identity needs no contact, email or phone scope.
4. On the **Link preview** page, add the two URL rules for the External URL's host: `{host}/data-quality/issues/**` and `{host}/reports/**`. Rules carry no scheme and must include any non-default port or base path.
5. In the app's availability settings, include every user, department or group that should see previews, plus the administrators who will run **Test connection** or **Connect**. Availability changes take effect in a published version.
6. Publish a production version. Check each rule's status; publish another version if a rule is still `To be published`. A test version cannot configure link previews. Users outside the availability scope do not get custom previews.

### Identity provider

Under **Settings → Identity providers**, create or edit the **Feishu** identity provider for the same application:

1. Enter the App ID and App secret. The secret is write-only and encrypted; an empty secret on update keeps the stored one.
2. Run **Test connection**. It completes an OAuth sign-in through `{external_url}/oauth/callback`; it validates the credentials and callback, not the URL rules or preview callback, so still send a real link after setup.
3. Turn on **Link previews** and save. Saving is refused when the workspace External URL is not an HTTPS FQDN or when the App ID is also used by an Agent channel application.
4. The server opens the preview connection once the switch is on, provided the External URL is valid and the App ID is not an Agent channel app. Changing the provider's App ID or secret restarts the connection; turning the switch off or deleting the provider stops it. An invalid External URL, or an App ID that becomes an Agent channel app, stops it until corrected. The provider also remains the sign-in provider for its users, so its OAuth settings must stay valid.
5. Have the intended viewers sign in with this provider or **Connect** it on **Linked accounts**. A user who has never signed in or connected through this app sees the generic prompt; that is expected coverage, not an error.

### Verify

- Send an Issue link and a report link from a linked user inside the app's availability scope, in a chat where the viewer can see the link. Both should show their inline title. Repeat with a link carrying a query string.
- Send the same links as a viewer who is not linked to this provider: both should show the generic prompt without the Issue or report title.
- Open a report the viewer may not read (not shared with them or their group, or not ready) and send its link: the viewer should get the generic prompt, with no title or summary. A missing or malformed link should give the same prompt.
- A viewer outside the app's availability scope gets no custom preview. Add them to the scope and publish a new version if that is not intended.
- Check the health metrics and logs listed under **Monitoring**. A personalized title counts as `ok`; callbacks that return the generic prompt count under `unlinked`, `denied`, `unknown`, `error`, `timeout` or `overloaded`, and refresh attempts appear under their outcome.

## Monitoring

With `--metrics-addr` set, the server exports:

- `metaxisdata_feishu_link_preview_requests_total{result,kind}` — callbacks by result and link kind (`issue`, `report`, `other`). `ok` is a personalized title; `unlinked`, `denied`, `unknown`, `error`, `timeout` and `overloaded` are the generic paths. Alert on a sustained `error`, `timeout` or `overloaded` rate, which means callbacks are falling back instead of rendering.
- `metaxisdata_feishu_link_preview_duration_seconds{kind}` — callback latency by link kind. Feishu gives the callback three seconds; the server uses a shorter internal deadline and bounded concurrency, returning the generic title when it cannot finish in time.
- `metaxisdata_feishu_link_preview_inflight` — callbacks currently being handled. A sustained value at the bound explains `overloaded`.
- `metaxisdata_feishu_link_preview_refresh_total{outcome}` — refresh attempts by outcome: `refreshed`, `failed`, or `skipped` for a due token with no recorded viewer or an app that is not currently eligible to serve previews.

Labels carry no user, URL, token or resource identifier. Logs record connection state with the identity provider and App ID, a degraded callback with its outcome and link kind, a refresh failure with the App ID and token count, and the number of expired tokens removed. They do not contain the viewer's `open_id`, the link URL, the preview token or the message and chat identifiers.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| No preview at all; the message shows a bare link or Feishu's own page crawl | The app is published in a production version with **Link preview**; `url.preview.get` is subscribed in **long connection** mode; the link's URL rule is **Active** and covers the path with `/**`; the link starts with `http://` or `https://` and matches the External URL; the viewer is in the app's availability scope; **Link previews** is on in the identity provider and the server holds the connection (the connection log says ready; a stopped or error entry explains why). Also check that no development client or old version is connected with the same App ID. |
| Feishu shows its own crawl of the page (`MetaxisData`) or the raw link instead of the custom title | The callback did not answer or did not match. Use the checks in the row above; this is Feishu's fallback, not an error from the server. |
| Every viewer gets the generic prompt | No viewer is recognized through this application. Check that users signed in or connected through this identity provider, their external account is active and has sign-in enabled, the product user is active, and the link host and workspace match the External URL and this workspace. The metrics split `unlinked` from `denied` and `unknown` without naming the user; if they show `error`, `timeout` or `overloaded`, check the server logs and load. |
| Some viewers get the generic prompt while others see titles | Previews are per viewer. The affected viewers are not linked to this application, have sign-in turned off, or are not allowed to read that target; being recognized by an agent bot or linked through another app is not enough. |
| A specific Issue never shows a title | The link must use the Issue detail route under the workspace External URL; the viewer must be an active workspace member. A link outside the External URL, in another workspace or on an unsupported route returns the generic prompt. |
| A specific report shows only the generic prompt | The report must be ready, not deleted and readable by the viewer under the report's own access rule (administrator, owner, shared user or group, or workspace-visible). Share the report or add the group, then have the viewer fetch the preview again. |
| A preview is stale after an Issue is resolved or acknowledged, a rule is renamed, or a report is shared or deleted | Refresh is best effort; the viewer may be offline, may have left the chat, may hold an expired token or may not refetch. The refresh metric shows `refreshed`, `failed` and `skipped`. Clicking the link opens the live page, which is authoritative. |
| A viewer still sees a title after losing access or deleting the report | Already-rendered previews cannot be retracted. The next callback or successful refresh returns the generic prompt; a client that never refetches keeps its old copy. |
| A card or preview buttons do not appear | Expected: this release returns only an inline title, no card. |
| A URL rule is refused or cannot be saved | Rules are exclusive within the tenant; another self-built application already owns the host or path, or the host uses an IP address, `localhost` or a name without a top-level domain. Remove the conflicting rule or use the External URL's host. |
| A rule stays `To be published` after publishing | Publish the application again and confirm each rule is **Active**; a rule can stay pending after the first publish. |
| Link previews cannot be enabled on the provider | The workspace External URL must be an HTTPS FQDN, and the App ID must not also be configured as an Agent channel application. Fix the value or use a separate app. |
| Preview stopped after the External URL changed | Old links still point at the old host and do not match the new rules. Register and publish the new URL rules, confirm they are Active, register the new `{external_url}/oauth/callback`, and have users sign in or connect again if the app changed. An invalid External URL stops the connection until corrected. |
| No custom preview for a new user | Add the user, department or group to the app's availability scope and publish a new version; availability changes take effect in a published version. The app's preview rules apply only inside the scope, even when the product has linked their account. |
| Preview works for a while, then stops | Check the application has exactly one connection; a second client using the same App ID can take callbacks and return no preview. Confirm the release with the handler is the one running and that the connection was not stopped by a provider change or invalid External URL. |

## Rollback

- **Turn off the switch.** Turn off **Link previews** on the Feishu identity provider. The preview connection stops and the server answers no new callbacks; sign-in through the provider is unaffected. Previews already rendered remain on clients, and a new client may see a bare link or Feishu's fallback crawl. Refreshes stop.
- **Remove the Feishu configuration.** Delete the two URL rules and the `url.preview.get` callback subscription, and remove the **Link preview** capability if this app has no other use for it; publish a new version. Feishu then sends no preview callbacks even if the product switch is on.
- **Keep the data implications in mind.** No data migration or manual cleanup is needed. The stored preview tokens and viewers are operational rows retained for 30 days and pruned by the preview runner's hourly cleanup while the server runs; they do not hold report content. Already-rendered previews are not revoked by either switch.
- **Do not delete the identity provider just to stop previews** unless sign-in through it is also meant to stop: deleting it also removes that sign-in path, and its Feishu accounts survive by tenant and `union_id` but cannot sign in until a provider in the same tenant and developer scope is configured again.

## See also

- [security-posture.md](security-posture.md) — the accepted decisions for cached previews, viewer identity and retained refresh state.
- [quality-agent-im.md](quality-agent-im.md) — identity providers, OAuth sign-in, **Linked accounts** and agent-channel recognition, which is separate from link previews.
- [quality-agent-im-runbook.md](quality-agent-im-runbook.md) — configuring OAuth sign-in providers, linking accounts and account management.
- [reports.md](reports.md) — report sharing, public links and the report access rule.
- [data-quality.md](data-quality.md) — Issues, their states and their links.
- [deploy.md](deploy.md) — running one server process and the deployment's environment variables.
