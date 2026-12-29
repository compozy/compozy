# Runtime Operations: Session Catalog

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## Session labels

Use `compozy session label list -o json` in the chosen computer and profile. Definitions span
projects and User in that profile. Find the displayed root with `compozy session list --include-labels -o json`.
Use its `label_root_id` for `compozy session labels get ROOT -o json`, then
`compozy session labels update ROOT --add LABEL --if-revision ROOT_REV --catalog-revision CATALOG_REV`.
Use returned IDs. Re-read on a stale revision or an interrupted write before deciding whether to retry.

`session label create NAME` creates a standalone label. Use `session label-group create Priority --mode single`
and pass the returned group ID with `--group` to assign one value at a time. Multiple groups allow
several selections. Archive preserves existing assignments. Restore a label before adding it again.
Moving a thread underneath another suspends its values until detach. A replacement takes over the selection.
Forks, independent continuations and cross-profile or cross-computer copies start empty.

Use `--label-view threads` with repeated `--label` IDs for any value per group and all selected groups.
`--without-label-group GROUP` includes roots with other labels. `--unlabeled` requires an empty selection.
Use `--sort label --label-sort-group GROUP` to rank threads before paging and
`--label-group-by GROUP` for Single or Multiple groups. Each bucket counts a root once.
A root can belong to several buckets. Use the thread page total for distinct roots.
Keep pin reads in their own page unit.
On label pages with `--sort last_activity`, use `label_last_activity_at` from each ranked
row or thread owner, including owners returned only in `ancestors`. A rename can change
`updated_at` after a turn has ended.

## Session Folders And Manual Order

Session folders and manual order belong to the caller's profile inside one workspace and are shared
by every client. `compozy__session_folder_list` returns folders in manual order with unarchived
session counts; `compozy__session_folder_create` adds one at the top; `_rename` and `_reorder` (every
folder id exactly once) edit them; `compozy__session_folder_delete` returns its sessions to the
workspace root and never deletes or archives a session. `compozy__session_move` moves one root
session to the end of a folder, or back to the root when `folder_id` is omitted.
`compozy__session_reorder` pins the listed sessions, in order, at the head of a folder or of the root;
members not listed keep their order after them. Subagent sessions follow their parent and are
rejected. `compozy__session_list` with `sort: "manual"` returns this order (folders first, then the
root) and each catalog row carries `folder_id`. CLI fallbacks: `compozy session folder
list|create|rename|delete|reorder`, `compozy session move`, and `compozy session reorder`.

## Session board columns

`compozy session list --column in_review --hide-children` filters the derived board before
pagination and counting. Repeat `--column` or comma-separate `needs_you`, `working`, `waiting`,
`in_review`, and `done`; an unknown column exits 2. The filters combine with workspace, badge and archive
selectors. Selecting a column removes the default active-state filter. Human output includes
BRANCH, PR, CHECKS and REVIEW.

The daemon assigns needs-you badges first, then running/hung/unhealthy to `working`, the
`waiting` badge (idle on a registered wake source) to `waiting` even with an open PR, then
remaining sessions with an open PR to `in_review`, and all others to `done`. Clients must tolerate
board columns they do not know. A parent's
column is independent of its children. `children` aggregates its direct, non-archived, readable
children across every page; `parent_title` can name an archived readable parent.

HTTP/UDS use repeatable `board_column` and `children=exclude`; the latter excludes every child
(lineage kinds `provenance`, `spawn` and `recovery`), whereas `subagents=exclude` excludes only the
subagent role. Forked and continued sessions are top-level: `children=exclude` keeps them, they never
count in their source's `children`, and their `parent_title` names the source as provenance. A
continuation whose chain began from a child carries `tree_parent_session_id`, the parent it nests under
in session lists. Facets expose `board` counts for the
same scope and child visibility, independent of search, badge and selected board column. Changing
columns or child visibility invalidates an existing cursor. Read paths use cached PR facts and
never wait on forge calls.

`GET /api/sessions` and `/api/sessions/facets` accept `exclude_finished_automation=true`, which the
Web list and board send. It hides a settled automation family: a job or trigger ran the root session
directly, that run did not fail, and every hierarchy member is plainly `stopped` with no operator
prompt. Loop sessions are never hidden. The rows are not archived. `q`, `type`, `parent`,
`root`, `archive=only` and `later=only` reads ignore the flag, and facets keep the flag under search.
`compozy session list` and `compozy__session_list` do not send it, so agents still see every run.

`exclude_automation=true` on the same two routes hides every automation job or trigger run family in
any state, starting, running, waiting, failed or finished, unless the operator prompted one of its
members. The root is recognized from the moment it exists, before its run records the session link.
The Web list, board and dock launcher send it unless the window turns on **Show automation runs**.
The same reads ignore it, and Loop sessions are never hidden.

## Rename, Reparent And Move To A Profile

`compozy session rename <id> <name>` changes only a user session's durable display name. It works
for active, stopped, and archived user sessions without starting or replacing ACP and preserves the
session ID, transcript, archive state, and lineage.

`compozy session reparent <id> --parent <parent-id>` nests a session that has no parent under
another user session in the same workspace and profile; `--top-level` undoes it for a session
whose lineage kind is `provenance`. The daemon refuses archived sessions, cycles, subagent
sessions, and continued, forked, or recovery sessions with HTTP 409 and a `session_reparent_*`
code. The session's descendants take the new `root_session_id` and shift `spawn_depth` with it;
runtime, permissions, spawn budget, and auto-stop stay unchanged.

`--top-level` on a stopped spawned worker takes it over: it becomes a root `type=user` session, and
its spawn TTL, parent auto-stop, creator wake, spawn budget, and permission narrowing end. The
operator's request is the authority for dropping that governance: the native tool refuses agent
callers with `session_reparent_operator_required`. A worker that is not stopped with a verified
process exit is refused with `session_reparent_source_running`. A worker that an older release left `failed` with
`session: startup canceled for ...` (a stop that interrupted its launch, such as the spawn reaper
cancelling a resume) is reclassified as a canceled stop on take-over, so it resumes again.

`compozy session move-to-profile <id> <profile>` copies a stopped top-level user session (not nested under another session) into
another active profile and archives the original; a session's own profile never changes. The copy
is a fork owned by the target profile (same agent, title, and conversation) and resolves that
profile's agents, credentials, and config when it starts. A bound worktree is released (branch and
commits kept) and its branch is checked out again in a new worktree owned by the target profile,
which the copy binds. Git-ignored files such as `.env.local` are copied to the new worktree and
replace the versions that `copy_list` or setup makes. Ignored folders named in
`session.move.ignored_regenerable`, such as `node_modules`, are not copied. A checkout with more than
200,000 ignored files or 10 GiB of them, or with ignored files that cannot be read, is refused with
`session_move_to_profile_worktree_ignored_files` before anything changes. Past usage stays with the original's profile. A failure after the archive
rolls back in reverse order (target checkout released, branch checked out again for the original
profile, ignored files returned, original unarchived and rebound); an unfinished rollback returns
`session_move_to_profile_recovery_incomplete` naming what is left, and never deletes the session or
the branch; the rollback is retried by the next move of that session or the next daemon start. A
daemon stop mid-move is settled at the next start: a move whose copy exists completes, any other is
rolled back to the unarchived original on a checkout of its branch. Archived sessions that shared the moved worktree lose
that checkout. Refusals return HTTP 409 with a `session_move_to_profile_*` code: `same_profile`, `own_session`, `not_movable`, `running`, `archived`, `has_children`, `worktree_dirty`, `worktree_detached`, `worktree_shared`, `worktree_run_owned`, `worktree_not_ready`, `worktree_ignored_files`, `worktree_changed`, `recovery_incomplete`.
`compozy session move` is unrelated: it only places a session in a folder.

## Catalog Lists And Streams

The session catalog is counted and workspace-scoped. Internal auto-title sessions never appear in catalog results. HTTP and UDS clients can filter exact public session type with `type=user|system|spawned` (historical `coordinator` sessions remain readable by direct ID); the CLI exposes the same filter as `--type`. Subscribe once to `/api/sessions/catalog-stream` with the list scope. Use each event's `workspace_id` to select the catalog to read. A full read supplies the counts.

If the daemon advertises `session_rows.v1`, use `GET /api/sessions/rows` for `activity_only: true` events.
Supply the list scope and 1 to 100 repeated `session_id` parameters for visible rows.
HTTP and UDS also accept `GET /api/workspaces/{workspace_id}/sessions/rows`.
The route supports the same profile, `include_health`, and `include_capabilities` options as the list.
The response contains each row once in request order. Preserve each list's order and five label fields.
Use a full read if `missing` contains unknown or inaccessible IDs, after reconnects, or for other events.
During progress, refresh the order every 30 seconds. Use full reads on older daemons.

Both list routes and `/api/sessions/facets` accept repeatable `kind`, `agents`, and `model` selectors.
Use `kind` for `root`, `child`, `subagent`, or `always_on`. Use `agents` for exact definition names, or keep using
the single `agent` selector. Use `model` for the effective `provider/model` pair or `provider/*`.
Values within a filter combine with OR. Filters and `q` combine with AND before counting and
paging. The corresponding `kind_match`, `agents_match`, and `model_match` modes accept `is_not`.
In All projects, `workspace_match=is_not` excludes the IDs named by `workspace_ids`. The CLI uses
hyphens in these flag names. Keep the same filter values when following a cursor.

Set `include_ancestors=true&ancestor_scope=thread` for thread context, including the unarchived
parent of an archived session. The daemon returns authorized parents in `ancestors` even when
their archive, Later, pinned, or filter state differs from the page. The default `matching` scope
applies the list filters to ancestors. Ancestors are outside the ranked rows, total, and cursor.
Both scopes honor project selections and `exclude_instance_main`.

`instance_threads=include|exclude|only` on `GET /api/sessions` and `/api/sessions/facets` keeps,
removes, or isolates always-on threads (a main plus the sessions nested under it; forks and
continuations of a main stay outside). `exclude` wins over `exclude_instance_main`; `only` ignores it.
Responses echo `instance_threads`; its absence means the daemon predates the parameter.

For document-wide subscriptions, the session catalog, worktree catalog, and `/api/logs/stream`
also accept WebSocket upgrades. Each text message is one complete SSE frame, preserving named
events and redaction while leaving HTTP/1.1 connections free for commands across browser tabs.
Resume session catalog/log streams with the exact prior event id in `last_event_id`; the
`Last-Event-ID` header takes precedence. Preserve the original scope and filters, and mint a fresh
stream ticket on every hosted browser reconnect. Worktree catalog wakes require refetch on reconnect.

## Bounded session catalog reads

`GET /api/sessions` preserves exact filtered `page.total` by default. HTTP/UDS consumers that only
need cursor continuation may use `skip_total=true`; that response omits `page.total`, never substitutes
a loaded count, and retains `has_more`, `next_cursor`, and `limit`. Beside `page.total`, `page.working`
counts the sessions in that total whose badge is running, and `page.needs_you` those whose badge needs
you, under the same scope and filters; both are omitted with `skip_total=true` and on `sort=pinned`,
which counts pins. Attention/badge filtering happens
before the SQL page cut. Paged reads do not sweep expired attach leases or acquire the writer.

Each row repeats the slash commands, the provider capabilities, and the permission policy of its
session, and they are most of the bytes of a page. Send `include_capabilities=false` to
`GET /api/sessions` or `GET /api/sessions/search` when you do not need them. Then `available_commands`
and the lists of `lineage.permission_policy` are empty, and `runtime.acp_caps` is absent in rows and
ancestors. The default is `true`. The read of one session always has these fields.

For one workspace and profile, pass `folder=<folder-id>` for a session folder or `folder=@root`
for the unfoldered root. A folder carries its thread descendants within the same scope. Each
partition has its own exact total and cursor chain. Keep the same folder and filters while
following its cursor. Omit `folder` for the whole catalog. This selector is on the HTTP/UDS
catalog read. The CLI and the native session list retain their existing filters.

`GET /api/sessions/facets` returns exact `all`, `needs_you`, `working`, `finished`, and `idle`
population counts plus `by_workspace` counts. `terminal_approvals` counts pending permission
interactions whose tool ID starts with `compozy__terminal_`, including active sessions exactly once,
within the same eligible profile/workspace/archive scope. It uses the same profile/workspace/archive scope and
canonical badge authority as session rows, excluding the selected badge and text search so chips
remain population counts. Durable counts aggregate metadata; active sessions replace their durable
rows before merging. Attention summaries reuse that aggregation without hydrating historical rows.
`sort=created` orders by creation time descending, then ID descending; it selects the latest-created
session even after older sessions receive activity. `sort=name` orders the visible title using
Unicode lowercase ascending, then creation time and ID descending; unnamed rows use `New session`.
The shell defaults an unset `shell.sessions.sort` to `created`; explicit saved `last_activity` and
`attention` preferences remain unchanged. Nested rows retain the selected catalog order. Name may
reposition a row when its first automatic title arrives after the first turn or when it is renamed;
Created ignores title changes. `sort=navigator` preserves desktop ordering:
needs-you, finished, working, then the remaining population; within each band, attention change
time (or update time) descends and ID ascends. Existing `recent`, `last_activity`, and `attention`
ordering remain unchanged.
Desktop lists request count-free bounded pages and expose Load more. A catalog wake resets loaded
cursor chains to the first page instead of automatically traversing history. Use
`search_fields=title_agent` with `q` to search the visible title (including `New session` fallback) and
agent with the same full Unicode lowercase semantics as the desktop (including final sigma and
dotted capital I); the default public search fields remain unchanged. Exact metadata counts still scale with
the eligible population; the bounded guarantee applies to rich row hydration and automatic pages.

Desktop catalog wakes coalesce over five seconds, pause while hidden/unfocused, and defer failed
reads for thirty seconds. Request logs include a validated opaque `client_id` from
`X-Compozy-Client-ID` so request rates can be grouped by browser instance without inspecting payloads.

Verdict-only daemon-owned `system` sessions are omitted from default public catalogs and operator attention. Use explicit `type=system` / `session list --type system` for audit; add `parent` / `--parent` to inspect the bound Goal session's judges. Existing parentless judges remain discoverable by type. Direct session history reads are unchanged.

## Session pull requests

Use `compozy session pr <id> [-o json]` to read the branch-linked pull request and its lookup status.
`--refresh` requests a forge observation with a 10-second response budget; ordinary reads use cached
facts and schedule eligible stale observations in the background. A root session keeps the branch
captured when its turn settled. A bound session uses its live pending/ready worktree branch; removed
or unavailable worktrees never fall back to the root branch. Default branches and detached HEADs have
no link. Provider failures retain cached facts and expose a sanitized lookup cause. Read
`pull_request_lookup.stale` and `state` (request `result_view: "full"` on native session tools) before treating `ready_to_merge` as current.

## Session changes

Use `compozy session changes <session-id> [-o json]` to read what a session changed in its bound
worktree, else its project root. `--scope branch` (default) compares the working tree, untracked files included,
with its merge base against `--base <ref>` (omitted: the worktree's base ref, then the remote default branch,
then `main`/`master`; the remote default branch when the branch already has newer commits of it);
`--scope uncommitted` compares it with HEAD. Repeat
`--patch <root-relative-path>` (at most 20) to add bounded patches; sensitive files print
`(sensitive)` unless `--reveal` is set. Human output is a status/`+`/`−`/path table with totals;
`-o json` returns the summary (`revision`, `totals`, `files`, `truncated`, optional `pull_request`)
plus `patches`. Domain failures exit 1 and name their code, such as `root_unavailable` for User-scope
sessions, `base_not_found`, `not_a_git_repository`, or `too_many_paths`. Agents inside a session use
`compozy__session_changes` (`references/native-tools-sessions.md#session-changes`). The HTTP/UDS routes are
`GET /api/workspaces/{ws}/sessions/{id}/changes`, `/changes/patches`, `/changes/contents`, and
`/changes/bases`; detail reads require the summary `revision` and return `409 changes_stale` once HEAD
or the base moves.
