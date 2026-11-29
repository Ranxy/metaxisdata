# Quality agent sandbox workspace — Reference

A quality agent's owner conversation may draft long reports in a private, process-local **workspace**: a directory
under the server's temporary area, reached only through five file tools and one publish tool. The workspace exists
because a report written in a single model turn cannot be checked, corrected or read back; drafting a file and
editing it gives the model a loop, while the publish step makes the owner read exactly the bytes the model last
wrote instead of a retelling.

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
  backed up, survives a restart, or belongs to the metadata store. A published report is the only durable output.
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
| Publish | 64 KiB of UTF-8 text per report |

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

All six are `ScopeProductOnly`, `AuthzInternal` (session ownership, not a workspace permission), and never appear
over MCP. Read-only calls are parallel-safe; writes and the publish are not, and the wake serializes them.

| Tool | Reads / writes | Result shape |
| --- | --- | --- |
| `list_workspace_files` | reads | sorted entries with size, directories marked with `/`; truncation note |
| `read_workspace_file` | reads | `<path>`, `<content>` with line numbers, and a footer naming the next offset |
| `write_workspace_file` | creates or replaces | `Created`/`Updated file <path> (size)`; the content is not echoed |
| `edit_workspace_file` | edits | one sentence on success; a literal `old_string` must occur exactly once unless `replace_all` is true |
| `search_workspace_files` | reads | `path:line: text` matches from an RE2 expression, optional base-name glob |
| `publish_report` | publishes | one sentence; the owner-visible content is the file, not the tool result |

Failures are model-facing and actionable: a missing file says it was not found, a non-unique edit says how many
times the text occurred and to use a longer string or `replace_all`, a full workspace names the ceiling, a
binary file says only text is supported. The raw sandbox error never reaches the model.

## Publishing

`publish_report` reads the file through the workspace's publish path (text, non-empty, at most 64 KiB) and appends
one transcript row: `role=ASSISTANT`, `origin=MODEL`, `audience=OWNER`, `intent=REPORT`, sender `lead`. That is the
same shape the owner conversation already renders, so the report needs no new table, RPC, proto field or UI. The
row is idempotent by content hash, so a retried wake does not deliver twice.

The tool sets the wake's owner-facing flag, so the model's closing sentence lands as an `INTERNAL` row: the owner
reads the published report once, not the report plus a summary of it. A second publish in the same wake is
refused; a draft that needs more work is edited and published on a later wake. Publishing is the only audited
tool in the group (`SideEffectPublish`); the file tools leave no ledger row because their transcript tool rows
already record the arguments and results.

## Prompt and budget

The capability contributes one static system-prompt section when the switch is on: draft first and edit, keep
paths relative, never state a fact that no tool result supports, publish once the report is final, and treat the
workspace as temporary. The section is part of the composed system prompt, so a configuration change rewrites the
system row in place on the next wake, exactly like any other capability change.

The capability buys eight extra model turns (`capabilityProfile.TurnBonus`); a target product gets none because
the profile does not apply to it. The token budget, compaction and context limits are unchanged.

## Invariants — what must not break

| Rule | Why / guard |
| --- | --- |
| A workspace is private to one owner conversation and dies with the server process; nothing in it is backed up or read by another session | manager tests + per-session directory keyed by a hash of the session identity |
| Every model path is workspace-relative, cleaned, and opened beneath the workspace root; a symlink cannot escape it | `agentsandbox` path/symlink tests (Linux) |
| Writes are atomic and quota-checked before they happen; a failed write leaves no half file and an over-quota write changes nothing | write/edit/quota tests |
| Only the owner conversation gets the workspace tools, and only when both the workspace switch and the `workspace` capability (shown as *Sandbox workspace*) are on; the prompt follows the same gates | spec/composition tests + the tool-set filter test |
| A report reaches the owner only through `publish_report`, which reads the finished file and appends one `OWNER` `REPORT` row; the closing assistant text stays internal and a wake publishes at most once | workspace wake tests |
| File tools never execute commands, open sockets or read outside the workspace; a deployment without a usable root keeps the server running and simply omits the tools | package tests + server wiring review |
| The workspace root never lives under the metadata store's data or backup path; its content is not part of a backup | deployment documentation review |

## Known limits

- The workspace is node-local state. A future multi-replica deployment cannot carry it across replicas; the
  single-process assumption in [runner.md](runner.md) is what makes it correct today. A crashed process leaves its
  `run-<pid>` subdirectory behind; it is unreferenced and disappears with the temporary area.
- The path fence uses `openat2`, so a Linux host needs kernel 5.6 or newer. An older kernel keeps the server
  running without the workspace tools (the manager refuses to create a workspace), rather than weakening the
  fence to a symlink check.
- Only text is supported. A generated CSV, image or spreadsheet needs a downloadable artifact path, which this
  release does not ship.
- The workspace holds no shell. Text processing is limited to the file tools (read, edit, search, list).
- Published reports are ordinary transcript rows and are therefore retained as long as the transcript is; the
  64 KiB cap bounds the growth.

## Where to look

| Path | Owns |
| --- | --- |
| `backend/component/agentsandbox/` | The workspace manager, path fence, file operations, quotas and limits |
| `backend/component/dataquality/agentrunner/workspace.go` | The six tool declarations, result rendering, error translation and the workspace prompt |
| `backend/component/dataquality/agentrunner/capability.go`, `toolset.go`, `engine.go` | Composition, switch filtering, `SetSandbox`, `Options.SandboxEnabled`, `maxTurnsFor` |
| `backend/component/dataquality/agentcapability/catalog.go` | The stable `workspace` capability id |
| `backend/component/dataquality/settings.go`, `backend/api/v1/setting_service.go` | The `agent_sandbox_enabled` workspace switch |
| `backend/server/server.go`, `backend/config/profile.go`, `backend/bin/server/cmd/root.go` | Manager wiring, `--agent-workspace-root`, startup wipe and shutdown |
| Tests | `backend/component/agentsandbox/*_test.go`, `backend/component/dataquality/agentrunner/workspace_test.go`, `spec_test.go` |
