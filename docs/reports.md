# Reports

A **report** is a durable document: a title, a format and the exact bytes a quality agent published (or a quality export saved), with its own URL, sharing and comments. It is not a chat message — the conversation only carries a card that links to it, so the report keeps working after the conversation is closed, and a forwarded link opens the same document.

## Where reports live

**Data Quality → Reports** lists the reports you can read, in three views:

- **Owned** — reports published for you (an agent's report, or a quality export you saved).
- **Shared with me** — reports another person shared with you directly, with a group you belong to, or with the whole workspace.
- **By agent** — one agent's reports, including its scheduled patrol reports.

The list is ordered newest first and can be narrowed to the window in which a report was created: one day, or a range of days. The window applies to all three views, and an empty result says the window is why.

The same report appears as a card in the quality agent's conversation; clicking the card opens the same page.

## Reading a report

The reading page shows the title, format, owner, creation time and comment count. Markdown reports render as prose; HTML reports render in a sandboxed viewer. **HTML reports are static documents**: they may use inline CSS and SVG (charts are usually inline SVG), but no scripts, forms, frames or external assets. That restriction is what lets the app render an agent-written document safely inside its own page; a report that needs interactivity has to be a different format (not available yet).

A Markdown report shows its **outline** on a wide screen: the list of its headings, so a long report is navigable without scrolling. The outline belongs to reading the report, so it is there whether or not annotation mode is on. Annotating opens the comment rail beside the document on a wide screen; on a narrow screen that rail is a sheet from the bottom of the page instead of a side panel.

**Download** saves the original bytes under the report's title and format extension. The download and the on-screen document are the same bytes.

## Sharing

A report is private by default: only its owner and workspace administrators can read it. The owner (or an administrator) opens **Share** and chooses any combination of:

- **People and groups** — named users, or a group (every current member of the group can read it; membership changes apply immediately).
- **Everyone in the workspace** — every signed-in workspace member.
- **Public link** — see below.

Saving replaces the member list with the one shown. Sharing a report never grants management: recipients can read, download and comment, but cannot re-share, rename or delete it.

## Public links

A public link lets **anyone holding it** read the report without signing in. It is off by default; a workspace administrator enables **Settings → Data quality → Report links** first.

- Creating a link (with an optional lifetime) shows the full URL **once**. If you lose it, rotate the link to get a new one — the old link stops working immediately.
- The public page is read-only: it shows the report and lets the reader download it, but not the workspace's comments, and it cannot be commented on. Its read-only notice offers to sign in, which lands in the workspace (the report list) where a report shared with the reader can be opened and commented on. The page header always carries the generic workspace sign-in, which lands on the workspace default rather than back on this read-only copy: the link reads the same to a signed-in reader, so returning there would look like the sign-in did nothing.
- **A saved quality report is the one document that can carry real row values.** The quality export includes the failed-row samples (bounded, and masked where the stored sample was masked), so forwarding or publicly linking a saved quality report can expose those rows anonymously. Share it as deliberately as the export file itself.
- Revoke the link, rotate it, or turn the workspace switch off to stop it working. Turning the switch off does not delete the link record, but every existing link answers "not found".
- The page is served with `Cache-Control: no-store`, `X-Robots-Tag: noindex` and `Referrer-Policy: no-referrer`, and the server's request log redacts the token. Treat the URL itself as a credential: anyone who sees it can read the report until the link is revoked or expires.

## Comments

The **Annotate** action opens the comment rail (a side panel on a wide screen, a sheet from the bottom on a narrow one). Select text in a Markdown or HTML report, write the comment, and send it; the comment stores the selected text and its location, so reopening the report can find it again. The rail lists the newest threads first and keeps a just-sent comment in place instead of reloading to the top of the list. Clicking a comment scrolls to the quoted text and highlights it; the highlight sits on the text and scrolls with it. Clicking an outline entry scrolls to that heading. A notification link opens the thread it names even when that thread is older than the first page of the rail.

- Comments form threads: one root comment plus replies (two levels). A thread holds at most 50 replies; start a new thread when it is full.
- The author can edit a comment for 15 minutes; after that the comment stays readable but frozen.
- Authors can delete their own comments. The report's owner and administrators can delete any comment on the report and can resolve or reopen a thread.
- A thread's author, the report's owner and administrators can resolve it, which hides it under the default **Open** filter; **All** shows resolved threads.
- Every comment write is audited; neither the comment text nor the quoted report excerpt is copied into the audit ledger.

## Deleting a report

The owner or an administrator can delete a report from its reading page. Deleting is immediate: the report and its comments stop being readable, every share link stops working, and the conversation card becomes a tombstone. The app has no undo; the row is kept for seven days for recovery from a backup and then reclaimed together with its bytes.

One exception: a patrol report is also retained as the quality agent's own markdown copy. If its artifact is reclaimed, the maintenance backfill can rebuild the artifact from that copy, so deleting a patrol report does not remove it from the agent's history. This is recorded in [.agents/docs/security-open-items.md](../.agents/docs/security-open-items.md).

## Retention, quotas and backups

Reports have **no expiry**: they stay until someone deletes them. They are stored in the metadata database (PostgreSQL `file_blob`), so they are included in database backups and WAL.

Growth depends on who produces the report:

- **Agent publishes** are bounded by the agent report quota — per rolling day, per agent, controlled by **Settings → Data quality** (default 10 reports / 32 MiB; at most 50 reports / 256 MiB). A retried publish does not spend the quota twice.
- **Scheduled patrol reports** are bounded by the patrol schedule instead: one SYSTEM report per agent and period. They do not spend the quota because no caller publishes them.
- **Saved quality reports** are a person's explicit action and do not spend the agent quota; they are bounded only by the per-caller request budget and by explicit deletion. Deleting a report frees its storage, not the rolling-day quota it already spent.
- **Comments are permanent**: any comment on a live report is kept until the report itself is reclaimed, and no page has a per-report comment cap.
- **The publish cap** — one agent report is at most 256 KiB; a saved quality report is at most 2 MiB (the page rendering cap).

A workspace administrator can set the quota to zero to fall back to the server default. Changing a quota never hides or deletes a report that already exists.

## Saved quality reports

On a target's quality page, **Save as report** renders the same document as **Export report** and stores it as a report you own. The saved report is shareable and annotatable like any other. A repeat save of the same content on the same UTC day returns the report the first save wrote — it keeps its original generation time — while changed data or a later day writes a new report; deleting it and saving again also writes a new copy.

## Troubleshooting

| Symptom | Likely reason |
| --- | --- |
| A report page says it does not exist | It was deleted, or you never had access. A shared report answers the same 404 to a caller who cannot read it, so access cannot be probed. |
| A public link says it is not available | The link expired or was revoked, the report was deleted, the workspace switch was turned off, or the token is wrong — all answer the same not-found. |
| An agent reports its daily report quota is spent | Its rolling-day count or byte budget is spent. Deleting a report does not give the day back — the window counts every report the agent wrote in it — so wait for the window to roll or raise the quota. |
| A public link cannot be created | The workspace switch is off, or the requested lifetime is beyond the deployment maximum (365 days). |
| Commenting is unavailable | You are reading through a public link, or (in a deployment with scoped permissions) you do not hold comment permission on the report. Comments need a signed-in workspace member. |
| An HTML report was rejected at publish time | It contains a script, event handler, frame, form, base element or meta refresh; HTML reports must be static. |
| "The quoted text could not be found" | The comment was written against different content than the document the client rendered, or the rendered document differs from the one the comment was made on. |
| A reply is refused because the thread is full | Each thread holds at most 50 replies. Start a new thread for a new subject, or delete a reply to free a slot. |

See [security-posture.md](security-posture.md) for the deliberate decisions behind public links, static HTML and comment auditing, and [quality-agents.md](quality-agents.md) for how an agent publishes a report.
