# Quality agent sandbox workspace — Reference

A quality agent's owner conversation may draft long reports in a private, process-local **workspace**: a directory
under the server's temporary area, reached only through five file tools, one upload tool and one publish tool. The
workspace exists because a report written in a single model turn cannot be checked, corrected or read back;
drafting a file and editing it gives the model a loop, while publishing makes the owner read exactly the bytes the
model last wrote instead of a retelling.

A **file** is the second durable output: `upload_workspace_file` copies one workspace file into the metadata store's
bytes and returns a file id, and `reply_owner` / `publish_report` attach that id to an owner-visible message. Uploading
and delivering are separate steps on purpose — a file may be uploaded and never delivered (it is reclaimed), and a
delivered file is downloadable from the message that carries it.

This page is the runtime behind the `workspace` capability and the workspace-level switch in
[data-quality.md](data-quality.md). It covers only what ships today: the workspace has no shell and runs no
model-supplied command.

## Identity and wiring

- A workspace belongs to one **owner conversation** (the lead session). Every key is
  `(workspace id, agent id, session resource id)`; the manager hashes the triple into a directory name and reuses
  the directory across wakes. Target sessions get no workspace: their job is to report to the lead, not to write
  prose.
- The workspace is **process-local and disposable**. The root defaults to
  `<os temp dir>/metaxisdata-agent-workspaces` and can be moved with `--agent-workspace-root` /
  `METAXISDATA_AGENT_WORKSPACE_ROOT`. Each server process works in its own `run-<pid>` subdirectory under that root,
  so a second process (a rolling restart, a test harness) never clears a running one's drafts; the manager wipes
  only its own subdirectory, and only after proving it owns it with an ownership marker. Nothing under the root is
  backed up, survives a restart, or belongs to the metadata store. An uploaded file and a published report are the
  durable outputs.
- Wiring: `server.NewServer` builds an `agentsandbox.Manager` from the profile, hands it to the session engine,
  and shuts it down with the process. If the root cannot be created, the server logs why, keeps running, and the
  workspace tools stay out of every tool set.
- Two gates decide whether a wake carries the tools; both must be on:
  - the workspace switch `agent_sandbox_enabled` in the workspace's data-quality settings (off by default,
    Settings → Data Quality → Agent sandbox);
  - the agent's `workspace` capability (shown as *Sandbox workspace*).
  Capability composition grants the group; `toolSet` drops it when the switch is off or no manager is wired, and
  the system-prompt fragment is filtered by the same switch, so the model never sees a tool the wake cannot run.

## The workspace

| Property | Value |
| --- | --- |
| Layout | `<root>/<sha256(workspace, agent, session)[:16] as 32 hex characters>/` with mode `0700`; `.tmp/` is the command/scratch area and is hidden from the file tools |
| Path | at most 64 components and 1,024 bytes; no component may start with `.tmp` |
| Total size | 32 MiB per workspace |
| Files | 200 per workspace |
| Single file | 4 MiB readable; 256 KiB per write or edit call |
| Read window | 64 KiB / 2,000 lines; a single line is cut at 2,000 characters |
| Search | 100 matches per call |
| Listing | 200 entries per call |
| Publish | 256 KiB of UTF-8 text per report (the same ceiling as one write) |
| Upload | any bytes up to the workspace's 4 MiB single-file read limit; the workspace's file quota setting can only tighten it |

The file tools take **relative paths only**. An absolute path, a path that escapes the root after cleaning, a NUL
byte, an over-long or too-deep path, or any component starting with the reserved `.tmp` prefix is `invalid_argument`
with a hint that paths are relative to the workspace root. The model never sees the host path of its workspace.

Containment is a property of the Go code, not of an OS sandbox:

- On Linux every model path is opened with `openat2(dirfd, path, RESOLVE_BENEATH|RESOLVE_NO_MAGICLINKS)`, so a
  symlink that would leave the root is refused, and a missing parent is created only through an `openat2`-checked
  directory. Writes stage in the target directory with `O_CREAT|O_EXCL|O_WRONLY, 0600`, `fsync`, then `renameat`,
  so a failed write leaves no half file.
- The fallback for non-Linux builds resolves the full path (including a final symlink) and compares prefixes; it
  exists so the package compiles and the server runs in development. It is not a security boundary, and a
  production deployment is Linux.
- Reads refuse an inode with more than one hard link: `openat2` fences path resolution, not inode identity, and a
  link planted in the workspace would otherwise expose a file outside it.
- Only regular UTF-8 text files are readable. A file whose first 8 KiB contains a NUL or whose bytes are not valid
  UTF-8 is reported as binary; directories, devices and pipes are refused. The file tools never execute a
  program, never open a network socket and never read outside the workspace, so there is no OS sandbox to
  configure for them.

## The tools

All seven are `ScopeProductOnly`, `AuthzInternal` (session ownership, not a workspace permission), and never appear
over MCP. Read-only calls are parallel-safe; writes, the upload and the publish are not, and the wake serializes them.

| Tool | Reads / writes | Result shape |
| --- | --- | --- |
| `list_workspace_files` | reads | sorted entries with size, directories marked with `/`; truncation note |
| `read_workspace_file` | reads | `<path>`, `<content>` with line numbers, and a footer naming the next offset |
| `write_workspace_file` | creates or replaces | `Created`/`Updated file <path> (size)`; the content is not echoed |
| `edit_workspace_file` | edits | one sentence on success; a literal `old_string` must occur exactly once unless `replace_all` is true |
| `search_workspace_files` | reads | `path:line: text` matches from an RE2 expression, optional base-name glob |
| `upload_workspace_file` | uploads | `{file, display_name, content_type, size_bytes}`; delivery needs the returned id |
| `publish_report` | publishes | one sentence; the owner-visible content is the file, not the tool result |

Failures are model-facing and actionable: a missing file says it was not found, a non-unique edit says how many
times the text occurred and to use a longer string or `replace_all`, a full workspace names the ceiling, a
binary *read* says only text can be shown (the upload still takes the bytes). The raw sandbox error never reaches
the model.

## Publishing

`publish_report` reads the file through the workspace's publish path (text, non-empty, at most 256 KiB), validates
a Markdown or static-HTML format, creates the durable report artifact, and appends one transcript row:
`role=ASSISTANT`, `origin=MODEL`, `audience=OWNER`, `intent=REPORT`, sender `lead`, with the report attached. The
report outlives the conversation: it has its own URL, sharing and comments, and it is retained until an owner or an
administrator deletes it (see [report-artifacts.md](report-artifacts.md)). The delivery row and the report are
idempotent by the raw file's content hash (and by the attachment list), so a retried wake does not create or deliver
twice; the agent report quota (a workspace setting) bounds the rolling-day publications.

The tool sets the wake's owner-facing flag, so the model's closing sentence lands as an `INTERNAL` row: the owner
reads the published report once, not the report plus a summary of it. A second publish in the same wake is
refused; a draft that needs more work is edited and published on a later wake. Publishing is the only
`SideEffectPublish` tool in the group; the upload is audited as a propose-class call, and the file tools leave no
ledger row of their own because their transcript tool rows already record the arguments and results.

## Delivering files

Uploading a file and delivering it are two acts, and the transcript schema keeps them apart:

- `upload_workspace_file` reads the exact bytes with `agentsandbox.Workspace.ReadForUpload` (any bytes, not only
  text), computes the display name, content type and SHA-256, enforces the workspace's file quotas, writes the
  metadata row first and then the bytes through the `filestore` backend, and returns a file resource name
  (`workspaces/{workspace}/qualityAgentFiles/{id}`). It writes no message.
- `reply_owner` and `publish_report` take an optional `files` list of those ids; the message becomes the delivery.
  A message may be files only. The store validates every id in the append transaction: same session, READY,
  `ASSISTANT` + `OWNER` row, at most the store's hard ceiling of 20, deduped, ordered as supplied. The workspace's
  per-message quota (5 by default) is enforced by the delivery tool before the append; the id list is
  folded into the message's idempotency key.
- A file that is uploaded but never attached is **not readable by anyone**: the download RPC requires an
  owner-visible message to attach it, and the maintenance pass reclaims interrupted uploads after an hour and
  never-delivered uploads after a day. The reclaimer deletes a candidate row only after locking it and re-checking
  the delivery reference, then removes the bytes; a crash between the two leaves bytes the orphan-blob sweep
  reclaims, while the reverse order could strip a file a concurrent wake just delivered. A delivered file is kept
  for as long as its transcript row (there is no transcript retention yet), so the workspace's daily quota is the
  growth bound.
- The five quotas (per file, per message, per wake, per day count, per day bytes; defaults 4 MiB, 5, 5, 20 and
  128 MiB) are workspace settings under Settings → Data Quality → Agent sandbox. The sandbox-side read limit is
  the hard ceiling of the per-file setting: a workspace can tighten it, never raise it. The download path never
  reads the settings, so changing a quota never hides a file that was already delivered.
- Bytes live behind `backend/component/filestore.Store`; the PostgreSQL backend keeps one `file_blob` row per file
  key, so a future S3 backend registers a second name without changing the tools, the API or the data model.

## Prompt and budget

The capability contributes one static system-prompt section when the switch is on: draft first and edit, keep
paths relative, never state a fact that no tool result supports, publish once the report is final, and treat the
workspace as temporary. It also states the two-step file contract: upload first, attach the returned id to the
message that should deliver it, and upload each file once. The section is part of the
composed system prompt, so a configuration change rewrites the system row in place on the next wake, exactly like
any other capability change.

The capability buys 24 extra model turns (`capabilityProfile.TurnBonus`) on top of the conversation
product's 120-turn wake — the base every product runs — because a report is drafted and edited region by
region, not answered in a handful of calls; a target product gets none because the profile does not apply to
it. The token budget, compaction and context limits are unchanged.

## Invariants — what must not break

| Rule | Why / guard |
| --- | --- |
| A workspace is private to one owner conversation and dies with the server process; nothing in it is backed up or read by another session | manager tests + per-session directory keyed by a hash of the session identity |
| Every model path is workspace-relative, cleaned, and opened beneath the workspace root; a symlink cannot escape it | `agentsandbox` path/symlink tests (Linux) |
| Writes are atomic and quota-checked before they happen; a failed write leaves no half file and an over-quota write changes nothing | write/edit/quota tests |
| Only the owner conversation gets the workspace tools, and only when both the workspace switch and the `workspace` capability (shown as *Sandbox workspace*) are on; the prompt follows the same gates | spec/composition tests + the tool-set filter test |
| A report reaches the owner only through `publish_report`, which reads the finished file, creates the durable artifact and appends one `OWNER` `REPORT` row that delivers it; the closing assistant text stays internal, a wake publishes at most once, and the delivery key is hex because its column is TEXT | workspace wake tests + report component tests |
| A file reaches a person only when an `OWNER` assistant row attaches it; the append transaction re-checks same-session, READY and the audience, and the download RPC re-checks that the file is delivered; an uploaded-but-undelivered file answers NotFound to everyone and is reclaimed by the maintenance pass | store append tests + download integration tests + maintenance tests |
| The upload copies bytes only from the session's workspace, through the same path/inode fence as every other read; the display name is sanitized and the content type is derived server-side, never trusted from the model | `agentsandbox` ReadForUpload tests + `agentrunner` file helper tests |
| The reclaimer deletes a metadata row only after locking it and re-checking that no message delivers it, and removes the bytes afterwards; the orphan-blob sweep converges a crash between the two, and a delivery racing the pass either keeps its file or fails its own append | store reclaim tests + maintenance tests + the integration authorization scenario |
| The five file quotas are workspace settings with hard ceilings; raising the per-file setting above the workspace read limit is refused, and a stored out-of-range value is clamped when read | settings tests + upload tool tests |
| File tools never execute commands, open sockets or read outside the workspace; a deployment without a usable root or blob backend keeps the server running and simply omits the tools | package tests + server wiring review |
| The workspace root never lives under the metadata store's data or backup path; its content is not part of a backup | deployment documentation review |

## Known limits

- The workspace is node-local state. A future multi-replica deployment cannot carry it across replicas; the
  single-process assumption in [runner.md](runner.md) is what makes it correct today. A crashed process leaves its
  `run-<pid>` subdirectory behind; it is unreferenced and disappears with the temporary area.
- The path fence uses `openat2`, so a Linux host needs kernel 5.6 or newer. An older kernel keeps the server
  running without the workspace tools (the manager refuses to create a workspace), rather than weakening the
  fence to a symlink check.
- The workspace holds no shell. Text processing is limited to the file tools (read, edit, search, list). The agent
  can produce text formats (Markdown, CSV, JSON, HTML, SQL, ...) and upload them as files; it cannot generate a
  binary (image, spreadsheet, PDF) without a shell or a writer tool.
- Delivered files are kept for as long as the transcript row that carries them, and transcripts are not pruned in
  this release. The daily quota bounds growth, but a workspace that needs a retention policy has to wait for
  transcript retention; deleting a message would cascade its attachment rows and let the reclaimer collect the
  bytes.
- Uploaded bytes live in the metadata database (PostgreSQL `file_blob`), so they are included in its backups and
  WAL. That is the price of a zero-extra-service deployment; a future S3 backend moves bytes out.
- Published reports are durable artifacts, retained until an owner or an administrator deletes one; the 256 KiB
  per-report cap and the workspace's rolling-day report quota bound growth. A deleted report keeps a tombstone card
  in the conversation, and its row and bytes are reclaimed by the maintenance pass after the grace window.

## Where to look

| Path | Owns |
| --- | --- |
| `backend/component/agentsandbox/` | The workspace manager, path fence, file operations, quotas and limits |
| `backend/component/dataquality/agentrunner/workspace.go` | The seven tool declarations, result rendering, error translation and the workspace prompt |
| `backend/component/dataquality/agentrunner/files.go` | Display-name sanitization, content-type derivation, file addressing and the upload tool's helpers |
| `backend/component/filestore/` | The bytes-only `Store` interface, its registry and the PostgreSQL backend |
| `backend/store/quality_agent_file.go`, `backend/store/file_blob.go` | File rows, attachment rows, quotas, prune queries and the byte backend's SQL |
| `backend/api/v1/data_quality_agent_file.go` | The streaming download handler and its authorization order |
| `backend/runner/maintenance/quality_agent_file.go` | The upload reclaimer and the orphan-blob sweep |
| `backend/component/dataquality/agentrunner/capability.go`, `toolset.go`, `engine.go` | Composition, switch filtering, `SetSandbox`, `SetFileStore`, `Options.SandboxEnabled`, `Options.FileLimits`, `maxTurnsFor` |
| `backend/component/dataquality/agentcapability/catalog.go` | The stable `workspace` capability id |
| `backend/component/dataquality/settings.go`, `backend/api/v1/setting_service.go` | The `agent_sandbox_enabled` switch and the five file quotas |
| `backend/server/server.go`, `backend/config/profile.go`, `backend/bin/server/cmd/root.go` | Manager and filestore wiring, `--agent-workspace-root`, startup wipe and shutdown |
| Tests | `backend/component/agentsandbox/*_test.go`, `backend/component/dataquality/agentrunner/{workspace,files}_test.go`, `spec_test.go`, `backend/test/integration/qualityagent/files_http_test.go` |
