# Report artifacts — Reference

> Maintenance reference for the durable report resource: `backend/component/report/`,
> the report store and API handlers, the conversation card, the report pages, the
> comment surface and the reclaim pass. Wire shapes live in
> [report_service.proto](../../proto/v1/v1/report_service.proto); operator behavior is
> [docs/reports.md](../../docs/reports.md).

## What it is

A **report** is one immutable document: a title, a format (content type), the exact
bytes a producer wrote, an owner, and optionally the agent and conversation
it came from. It is a first-class resource (`workspaces/{workspace}/reports/{report}`)
because every product surface needs a stable identity: the conversation card, the
report list, a shared link, a public link and a comment thread all address the same
row.

Producers:

| Producer | Source | Notes |
| --- | --- | --- |
| `agentrunner`'s `publish_report` tool | `AGENT` | Reads a sandbox workspace file; one publish per wake; owner conversation gets the card |
| `qualityagentrunner` patrol | `SYSTEM` | Renders the patrol markdown; `quality_agent_report.report_id` links the row |
| `ReportService.SaveQualityReport` | `USER` | Stores the same document the quality export downloads; owner is the caller |
| Legacy patrol backfill (maintenance) | `SYSTEM` | One-time conversion of patrol rows that predate the artifact |

There is no public `CreateReport` RPC: a report enters through those paths only, so
format validation, quotas and provenance live in the component rather than in one
upload endpoint.

## Data model invariants

- A report row is **metadata only**; bytes live behind `filestore` under the same
  `blob_store`/`blob_key`/`sha256` shape as delivered files. The key space is shared
  and one physical blob belongs to one row (`idx_report_blob`).
- Creation is **two-phase**: the row is written PENDING, the bytes are stored, then
  `ready_at` is set. Every read requires `ready_at IS NOT NULL AND deleted_at IS NULL`;
  a PENDING row is invisible to every reader and is reclaimed by maintenance.
- **Content is immutable.** There is no revision table: a changed document is a new
  report. `content_sha256` on comments exists so a future versioned report can say
  which revision a comment targeted.
- Idempotency is enforced by two partial unique indexes: `(session_id,
  idempotency_key)` for an agent publish (a wake counter is per session, so the
  session is part of the key) and `(workspace_id, idempotency_key)` for
  SYSTEM/USER creates. A retried publish finds its artifact and finishes a PENDING
  row's byte write instead of creating a second report. The saved-quality-report
  producer puts the owner in its key and hashes a normalised render — the
  generation timestamp and attribution blanked — so two people saving the same
  target report each get their own while one person's retry on the same UTC day
  converges on the first; the stored document keeps its original generation time.
  Soft delete releases the key, so saving the same content again after a delete
  writes a new report instead of returning the tombstone.
- The live set is indexed for the list and reclaimer scans: a partial
  `(workspace_id, created_at DESC, id DESC)` index for every list view, a
  `(source, created_at)` index for the undelivered reclaimers and a
  `(created_at) WHERE ready_at IS NULL` index for stale two-phase writes.
- A retried publish's idempotency key hashes the **raw workspace file bytes**, while
  `report.sha256` hashes the **stored bytes**; Markdown owner-facing citation
  normalization happens between the two, so the same raw file converges on the same
  artifact even though the served text has normalized links.
- Titles and summaries are bounded in the component (200 / 2,000 characters, rune-safe);
  a Markdown title falls back to the first heading. The title is display data and the
  client also names the downloaded file after it.
- A page projection batches its display reads: `ListReports` resolves the page's owner
  names and agent resource ids once (`GetUserDisplayNames` plus one agent list),
  `ListReportComments` resolves the page's authors once, and the single-item paths
  (get, create, update, resolve) read their one row. A new field whose name comes from
  another table joins that batch instead of adding a per-row read; a page is bounded
  but its row count must not become its query count.
- `deleted_at` is a soft delete: reads answer NotFound, the conversation join keeps
  the row so the card renders a tombstone, and the maintenance pass hard-deletes the
  row past the grace window. Bytes are swept by the file-blob anti-join, never by a
  second delete path.

## Formats and viewers

The format registry in `backend/component/report/format.go` is the single source of
truth: content type, extensions, viewer kind, anchor kinds, hard size cap, the
content validator (`Validate`, static-HTML for `text/html`) and the fallback title
rule (`TitleFromContent`, the first Markdown heading). `Create` consults the
registry entry for every format decision; a content-type-shaped branch in the
create path is a leak that the next format would have to edit. The API projects the
descriptor as `ReportFormat` (`viewer`, `anchor_kinds`, `max_bytes`), so the client
chooses a component from that descriptor instead of keeping a content-type table.

| Content type | Viewer | Anchor kind | Hard cap | Agent cap |
| --- | --- | --- | --- | --- |
| `text/markdown` | markdown | `markdown` | 1 MiB | 256 KiB |
| `text/html` | html | `html` | 2 MiB | 256 KiB |
| anything else | download | — | rejected at create | — |

Adding a **same-viewer** format is a registry entry, a test, and (if it has a new
anchor shape) a client codec. Adding a **new viewer** is a registry entry, a proto
enum value, a frontend viewer and an anchor codec; the stored rows and tables do not
change. A registered format is never removed: existing rows must stay readable.

HTML reports are **static documents**. `component/report/static.go` parses the
document and refuses `<script>`, event-handler attributes, `<iframe>/<object>/<embed>`,
`<base>`, `<form>`, `<meta http-equiv=refresh>`, `javascript:` and `data:text/html`
URLs. This is a product contract and an actionable publish error; the security
boundary is the sandboxed `srcdoc` iframe plus the inherited CSP (see below).

## Access model

One function decides who may read a report: `report.CanView` (READY, not deleted,
owner, administrator, workspace-visible, or shared directly/through a group). Every
signed-in read path calls it: `GetReport`, `GetReportContent`, `ListReports` (through
the SQL predicate), `ListReportComments` and comment writes. `reports.read` in the
member baseline only makes the RPC callable; it is not the read gate. The anonymous
public link is a separate authorization: `report.PublicLinkReachable` requires a live
link, a READY report and the workspace switch, and `SharedReport` is its whitelist.
The SQL predicate is the list-path implementation of the same rule, and an integration
matrix (owner, direct share, group share, workspace-visible, deleted, another member's
own) pins it so a widened predicate cannot pass unnoticed.

- **Agent reports follow their agent's owner.** `publish_report` sets the owner
  to the agent's owner at publish time; every `UpdateQualityAgentConfig` write
  keeps the agent's reports (`source` AGENT/SYSTEM with its `agent_id`) on the
  owner of the row it just wrote, in that row's transaction. The conversation is
  read by the current owner, so a card that kept the old owner would open a report
  the reader cannot see; the previous owner loses those reports with the agent.
  Taking the target from the updated row rather than the request makes concurrent
  owner writes converge, and the shared transaction means a crash cannot leave the
  agent and its reports on different owners.
- **Management** is a second decision: owner or a caller holding `reports.manageAll`
  (administrators hold it through `workspaceAdmin`). A private report answers 404 to
  someone who cannot see it and 403 to a reader who is not its owner, so existence
  cannot be probed.
- `viewer_permissions` is the client's only source of per-report actions. The values
  are the **short names** `manageAll`, `manage`, `comment`, `read`; the report page
  compares them directly. Do not emit permission-catalog strings here — a mismatch
  silently hides every action in the UI.
- Per-comment actions are `comment`, `edit`, `delete`, `resolve`, computed by
  `commentPermissions`: the edit window is 15 minutes from creation, resolution is a
  thread-level action (not a reply), and the report owner and administrators can
  delete any comment and resolve any thread. There is no per-report comment switch:
  anyone who may read the report may comment.
- The public link is a separate authorization: token digest lookup → report READY and
  live → link active → workspace switch on. Every failure is one NotFound. The
  anonymous projection (`SharedReport`) is a whitelist; it carries no resource name,
  sharing graph, content hash or agent.

## Sharing and public links

- `report_share` stores canonical members (`users/{id}`, `groups/{email}`), and
  workspace visibility is a boolean on the report row. Group membership is read live;
  a share never materializes its members.
- A group may not be deleted while anything still names it, and that guard is one
  transaction: `DeleteGroupGuarded` locks the group row `FOR UPDATE` and, under the
  lock, reads the report shares, the policy bindings, the scoped grants and the
  notification routes whose audience filter selects the group before deleting
  anything. The writers take the other side by locking every group they bind
  `FOR SHARE`: `ReplaceReportShares`, `SetWorkspaceIamPolicy`, `CreateIamGrant`
  and the `notification_route` create/update. The two sides serialize instead of
  racing, so a share, binding, grant or route can never name a deleted group (nor
  resurrect access when the same email is re-created); the writer that loses the
  race fails with an actionable error and changes nothing. A refused delete names
  what is still bound, so the caller can find and remove it.
- The share picker's search (`ListReportShareCandidates`) is per-caller budgeted
  (`ReportShareCandidateRequestLimiter`) because it runs two unindexed `ILIKE`
  scans per call. The number is a loop bound, not a typing pacer — see
  [rate-limiting.md](rate-limiting.md).
- `SetReportSharing` is a replace: the complete member list plus the workspace switch.
  It also rings the inbox of newly added members (a group is expanded at send time).
  The notification key carries the write's generation, so a member removed and
  added again is notified again; the added set is computed inside the replace
  transaction under the report lock, so a retried request finds nobody new and
  stays silent, and two concurrent identical writes notify once.
- `report_share_link` keeps only the token digest and a display fingerprint. A create
  or rotate revokes the previous live link in the same transaction; the plaintext
  token is returned once and the audit ledger redacts it by field name.
- The public page's shell is served with `Cache-Control: no-store`, `X-Robots-Tag:
  noindex` and `Referrer-Policy: no-referrer`, and the request logger redacts the
  token path segment. Anonymous reads are throttled twice: per source address on the
  Connect chain and per token digest in the handler.
- The login redirect that carries a public token back after sign-in is an accepted
  residual risk (the token enters the login URL); see `docs/security-posture.md`.

## Comments

- `report_comment` stores a typed anchor: `anchor_kind` (validated against the
  report's format), `anchor_selector` (protojson of `metaxisdata.store.ReportAnchor`),
  `quoted_text`, and `content_sha256`. The server never interprets a coordinate; the
  client codec creates, locates and highlights it.
- Threads are two levels: a reply points at a root, and a reply to a reply is refused.
  A thread holds at most `report.MaxThreadReplies` live replies, checked inside the
  create transaction under the report row's lock; a full thread answers
  `FailedPrecondition` with actionable wording ("start a new thread"), and deleting
  a reply frees a slot. The cap is what keeps a page's reply payload bounded: every
  root on the page arrives with its whole thread. Deleting a root hides its replies
  because every read starts from live roots, and the report's comment counts exclude
  those hidden replies so the badge and the rail agree. The list pages thread roots
  **newest first**, so a just-created thread is on the first page; a page's replies
  ride along with their root in creation order. The next-page token is a keyset
  cursor naming the last root the page returned, not a row offset, so a thread
  deleted between two pages cannot shift the window and skip the thread after it;
  the size bounds (50 by default, at most 100) belong to the comment list, not to
  the shared list pager.
- A mutation does not re-read the list: a new root is merged at the top and a reply
  under its thread, which is why sending keeps the pages the reader already loaded
  (and why the rail shows loaded-of-total from `comment_count`). A deep link walks
  the pages forward a bounded number of times until it finds the named thread --
  first under the open filter, then once with resolved threads included -- and a
  reply target is located through its thread root's anchor, because a reply has
  none of its own.
- Reads are normal product reads and un-audited. The four writes are audited; the
  request/response field is named `message_body` so the permanent ledger records the
  action and never the prose. `message_body` is also the name a frontend form field
  must use to stay inside the audit redaction rule. The anchor's `quote` and the
  response's `quotedText` are redacted by the same field list: the excerpt is report
  content (it can carry failed-sample-derived data) and is exactly as ledger-
  sensitive as the comment body.
- Markdown anchors are derived from the rendered document: `lib/reportMarkdown.ts`
  assigns stable heading ids (`md-<n>-<slug>`), stores the selected quote's
  `char_offset` in the section's normalized text, and the locate picks the
  occurrence nearest that offset, so a selection on the second of two identical
  sentences lands on the right one. `block_index` is reserved (written as 0). HTML
  anchors come from the bridge's `full` mode: a normalized quote, the selection
  center and the CSS path from `body` to the innermost element holding the quote.
  The locate tries the path first (the child resolves it with `querySelector` in a
  try/catch and only accepts an element that still contains the quote), so a
  repeated quote resolves to the element the reader selected; the text search with
  the selection center is the fallback. The parent bounds and character-filters
  the path before forwarding it. A located markdown quote is highlighted by an
  overlay positioned inside the reading column (document coordinates), so the box
  scrolls with the text; the HTML highlight is a parent-page overlay in content
  coordinates. The sandboxed document is never modified.

## Conversation card

The owner conversation row that delivers a report has empty content and a join row in
`quality_agent_message_report`; the transcript read projects the report metadata. The
append transaction re-reads each report and refuses one that is not READY, deleted, in
another workspace or published from another session. A deleted report stays in the
projection as a tombstone (the read only requires READY); a reclaimed row cascades the
join and the card disappears. Legacy `REPORT` rows with content and no join still
render as markdown.

## Lifecycle and reclamation

- `DeleteReport` soft-deletes and revokes the public link. The conversation card
  becomes a tombstone; every report read is NotFound.
- The maintenance pass (`backend/runner/maintenance/report.go`) has one report item
  that reclaims, in order: PENDING rows older than an hour (a crashed two-phase write),
  soft-deleted rows older than seven days, READY agent reports older than a day that
  no message delivers (a crashed publish), and READY SYSTEM reports older than a day
  that neither a message nor a `quality_agent_report.report_id` names (a crash
  between the patrol artifact's creation and its link). The row goes first; its bytes
  become orphans and the `file_blobs` sweep reclaims them on a later pass. Never
  reverse that order: bytes must outlive the row. The undelivered reclaimers
  anti-join only the delivery and patrol tables, so a SYSTEM report that somebody
  already shared, linked or commented on can still be reclaimed in that crash window
  (a narrow, recorded trade-off in `security-open-items.md`).
- A second item backfills legacy patrol reports a bounded batch at a time, creating
  the artifact and writing `quality_agent_report.report_id`. Both the patrol runner
  and the backfill use `report.PatrolReportIdempotencyKey` (the patrol row's resource
  id), so a row whose artifact exists but was never linked adopts that artifact
  instead of leaving an orphan and writing a second copy. A failed row keeps rendering
  as legacy markdown and is retried next pass; the backfill never blocks patrol
  generation. The patrol row keeps `body_markdown` for its own history, so once a
  reclaimed artifact's link is nulled the backfill can rebuild it; deleting a patrol
  report therefore does not remove the agent's copy.
- Reports have no retention window. The growth bounds differ by producer. An AGENT
  report spends the agent report quota (rolling day, per agent): the component checks
  it after the idempotency lookup and before the byte write, so a retried publish is
  not refused by the quota its own first attempt spent. A SYSTEM report is a patrol
  artifact, so it is bounded by the patrol schedule -- one row per agent and period,
  unique on that pair -- not by a call budget. A USER report is a person's explicit
  action, bounded by the per-principal call budget and by deletion.

## Frontend rendering and the bridge

Markdown reports render with `AsyncMarkdown` (virtualization and batching explicitly
off) after `prepareReportMarkdown` drops a duplicate title heading. HTML reports render
in a `srcdoc` iframe with `sandbox="allow-scripts"` and no `src`: the report document
has an opaque origin and cannot reach the page, cookies or storage.

A Markdown report shows its outline (`ReportOutline`, fed by `markdownOutline` from the rendered headings; the ids it scrolls to are the same ones a comment anchor names) whether or not annotation is on, and it follows the lazy renderer: the observer in `ReportPage` recomputes it when the headings actually paint. A located quote is highlighted by an overlay inside the reading column, so it scrolls with the text; the located range is kept for the highlight's short life and re-measured when the column reflows, because the renderer measures its tables asynchronously after the first paint. A deep link that arrives before that first paint waits for the paint and for the layout to settle before scrolling — without the wait a cold load reports the quote missing or scrolls to where the quote used to be. Annotation mode is a reading mode, not a separate page: it adds the comment rail beside the document on wide screens. Below `lg` that rail is a bottom `Sheet` instead of a stacked panel, opened when annotation starts; closing it (X, overlay or Esc) dismisses the list but keeps annotation on, so the report stays selectable and a floating action reopens it. Both placements render the same `ReportCommentsAside`, so the thread list, filter and composer have one implementation. The public page is read-only and shows no comments: its sign-in action is the promise that a member can open the report and comment on it.

The only script the iframe runs is the app's own same-origin `report-bridge.js`, which
the parent injects before the last safe `</body>` (`lib/reportDoc.ts` tracks comments,
quoted attributes and raw-text elements) with a per-open nonce and a mode. The app's
CSP is unchanged: the inherited `script-src 'self'` allows that one external asset and
blocks anything inline the report might still contain. The parent treats every bridge
message as untrusted data, validates source/origin/marker/nonce/epoch, and only opens
`http`/`https`/`mailto` links itself. Read-only mode forwards no selections; annotation
mode turns on selection, locate and scroll messages, and the parent draws the highlight
overlay. The parent activates only a document it installed: an iframe `load` that does
not follow a `doc` change (a report that navigated itself) is never activated and is
shown as the bridge-unavailable notice, so no new document gets a nonce/epoch.

**Do not add a content route or relax the CSP for reports.** An interactive HTML report
would be a separate format with its own response and policy; the current format is
static by design.

## Testing and gates

- `backend/component/report/*_test.go`: format registry and static-HTML rejection,
  title/quote normalization, anchor validation, `CanView`, token generation and the
  public-link reachability rule.
- `backend/api/v1/report_service_test.go` and `report_comment`-adjacent tests: viewer
  permission mapping (short names), comment page split, share-link expiry, source/
  viewer mapping.
- `backend/store/report*_test.go`: row scanning and the public-link activity rule. The
  comment queries' own shape -- cursor pages that cannot skip a thread, counts that
  skip a deleted root's replies -- needs a database, so it is pinned by the integration
  suite instead.
- `backend/runner/maintenance/maintenance_test.go`: reclaim ordering, patrol backfill
  link/failure/skip, and the pass' bounded batches.
- Integration (`backend/test/integration/qualityagent`, `.../runner`): a real server
  and PostgreSQL drive publish → card → read, sharing (including two concurrent
  writes ringing a new member once), public links, comments (two users,
  notifications, audit redaction, newest-first cursor paging that survives a delete
  between pages, the per-thread reply cap), the group delete's guard (report share,
  policy binding, grant, notification route), patrol artifact adoption, quota,
  delete/tombstone/reclaim, and save-a-quality-report.
- Frontend: `lib/reportDoc`, `lib/reportMarkdown`, `lib/reportHtml`, the viewer,
  comment rail/card, page and shared-dialog tests; `pnpm test:coverage` enforces the
  lib/utils thresholds.
- `frontend/e2e/report-bridge.html` and `frontend/scripts/verify-report-bridge.mjs`
  (`pnpm --dir frontend test:report-bridge`, run in CI) are the browser half: jsdom
  has no layout, no opaque-origin iframe and no real selection, so this check mounts
  the real viewer under the server's CSP, selects a quote in the sandboxed document,
  locates a quote and asserts the parent's highlight overlay. It needs Chrome and
  drives the DevTools Protocol directly, so it adds no browser-automation
  dependency; when it fails, the report reader path is broken even if the jsdom
  suite is green.
- Gates: `gofmt`, `golangci-lint run --allow-parallel-runners`, `go test ./...`, build,
  `make test-integration-migrator`; frontend `biome:check`, `lint`, `i18n`,
  `type-check`, `test run`/`test:coverage`, `test:report-bridge`; `make check-docs`.

## Where to look

| Path | Owns |
| --- | --- |
| `backend/component/report/` | Registry, create/read service, static-HTML validation, token helpers, comment/format rules |
| `backend/store/report.go`, `report_share.go`, `report_link.go`, `report_comment.go` | Rows, list predicates, share/link/comment queries, comment counts, reclaim queries |
| `backend/api/v1/report_service.go`, `report_comment.go`, `report_save.go` | RPCs, object authorization, projections, notifications, metrics |
| `backend/component/dataquality/agentrunner/workspace.go` | `publish_report` tool, result, quota and audit |
| `backend/runner/maintenance/report.go` | Reclaim and patrol backfill pass |
| `backend/server/echo_routes.go` | `/share/:token` shell headers and token log redaction |
| `backend/runner/qualitysessionrunner/qualitysessionrunner.go` | Passes the resolved file/report quotas into a wake |
| `frontend/src/pages/ReportPage.vue`, `ReportsPage.vue`, `PublicReportPage.vue`, `layouts/PublicLayout.vue` | Reading, list, public reading |
| `frontend/src/components/report/` | Viewer, doc builder, comment rail/card, card, share dialog |
| `frontend/src/lib/reportDoc.ts`, `reportMarkdown.ts`, `reportHtml.ts`, `public/report-bridge.js` | srcdoc injection and both anchor codecs |
| `backend/migrator/migration/` | `0098` reports, `0099` shares, `0100` links, `0101` comments, `LATEST.sql` |
