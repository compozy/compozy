# Native Tools: Read And List Sessions

Read `references/native-tools.md` first. It has the safety rules and the list of families.

## Session Toolset

Session tools: `compozy__session_list`, `compozy__session_create`, `compozy__session_prompt`,
`compozy__session_checkpoints`, `compozy__session_rewind_preview`, `compozy__session_rewind`,
`compozy__session_continue`, `compozy__session_fork`,
`compozy__session_compact`, `compozy__session_status`, `compozy__session_history`,
`compozy__session_events`, `compozy__session_search`, `compozy__session_search_all`, `compozy__session_describe`, `compozy__session_health`, `compozy__session_runtime_set`,
`compozy__session_runtime_clear`, `compozy__session_archive`,
`compozy__session_unarchive`, `compozy__session_archive_stopped`, `compozy__session_cleanup`, `compozy__session_later`, `compozy__session_resume_later`, `compozy__session_pin`, `compozy__session_unpin`, `compozy__session_mark_seen`, `compozy__session_mark_seen_batch`, `compozy__session_rename`, `compozy__session_reparent`, `compozy__session_move_to_profile`, `compozy__session_wait`,
`compozy__session_computer_move_propose`, `compozy__session_computer_move_start`,
`compozy__session_computer_move_status`, `compozy__session_computer_move_confirm`,
`compozy__session_computer_move_cancel`, `compozy__session_computer_move_release_checkout`,
`compozy__session_spawn`, `compozy__session_stop`, `compozy__session_approve`,
`compozy__session_clarify_answer`, `compozy__session_prompt_cancel`, `compozy__session_changes`.

`compozy__session_search` reads one session that you know. `compozy__session_search_all` finds the session.
Read **Find a past conversation** in `references/runtime-operations-session-history.md` for the query language and the limits.

## Interrupted turns

Read `restart` on the session before you request a continuation. A daemon stop can leave the session idle.
When `restart.state` is `continuing`, check for an open question before you wait for the turn.
When it is `interrupted`, check `reason`.
Use `compozy__session_continue_interrupted` with `session_id` and the current `interruption_id`.
An agent can override only `interruption_too_old`, `attempt_limit`, and `continuation_failed`. The session access rules still apply.
If the call returns `stale_interruption`, read the session again. Do not substitute a newer ID without checking the turn.
An operator message supersedes the queued continuation. Check previous tool results before you repeat an action.

## Paged Session Reads

Session reads are paged. `compozy__session_events` returns the newest 50 events and
`compozy__session_history` the newest 10 turns when `limit` is omitted or 0; an explicit `limit` is
honored. Every page returns `page` with `limit`, `has_more`, and a continuation cursor: pass
`page.next_before_sequence` as `before_sequence` to read older rows, or start a forward walk with
`after_sequence` (for example `0`) and continue with `page.next_after_sequence`; forward history pages
hold the oldest turns that start after the cursor. The forward history cursor is the first
event sequence of the last returned turn, so interleaved turns are not skipped. Forward reads
scan bounded event chunks and hydrate only the returned turns. Backward history also selects
turns by their first sequence and returns their complete matching events, including later events
interleaved beyond the cursor. `before_sequence`
cannot be combined with `after_sequence`. `compozy__session_describe` applies the same defaults and
returns `events_page` and `history_page`; page further through the dedicated tools.

When a session carries extension-owned metadata, `compozy__session_describe` includes
`session.annotation` with `namespace`, `key`, `kind`, `name`, and `fold` in both result views.
The lead of a group that ended also has `outcome` (`delivered`, `partly`, `cancelled`, or `finished`)
and, when the operator has open items, `left` with their number.

For an agent's answer, call `compozy__session_history` with `session_id`,
`type: "agent_message"`, and `limit: 1`; include `turn_id` when recovering a specific reply.
This existing filter applies before content is read, so tool calls, tool results, and thoughts
are excluded. Concatenate the matching text chunks in sequence order. Keep `type` and other
filters unchanged when following page cursors; cursors refer to the first matching event in a
turn. Omit `type` when the full execution history is needed. A turn limit is not a byte limit:
if the answer itself exceeds the result budget, page its returned artifact normally to `eof`.

## Session List Filters

`compozy__session_list` accepts `board_column: ["needs_you", "working", "waiting", "in_review", "done"]`
and `children: "exclude"` (default `include`). Columns filter before pagination/counting;
unknown values return `tool_invalid_input`. Excluding children removes every session with a parent,
independent of its spawn role. Page payloads include the derived `board_column`, direct-child
`children` counts; `waiting_on` explains the `waiting` badge. Request `result_view: "full"`
for scoped `parent_title`. These
filters participate in the cursor fingerprint. PR facts are display-cache reads, without forge I/O.

`compozy__session_list` returns one counted catalog page and accepts workspace, exact state, exact
session `type`, exact agent, exact `parent` (direct children) or `root` (whole tree, root included),
search, resumability, health, archive visibility, sort, cursor, and limit inputs. Archive visibility defaults to `exclude`; use `only` or `include` when the workflow needs
archived rows. Pin visibility (`pinned`) defaults to `include`. A pin carries its session's subtree
(children, their continuations and subagents, not forks): `exclude` drops pinned sessions and every
session they carry, `only` returns just those, and `sort: "pinned"` requires `only`, follows the
operator's Pinned order (a new pin on top) and pages by pin, each page holding whole subtrees, so a
pin with a large subtree returns all of it on its page. Only an active pin carries, and only within
its own workspace and profile; an archived or parked pin still lists itself as pinned.
Use `kind: ["root", "child", "subagent", "always_on"]`, `agents: ["reviewer", "coder"]`, or
`model: ["codex/*", "claude/claude-sonnet-4-6"]` to match any selected value within each filter.
Different filters combine with AND. Use `kind_match`, `agents_match`, and `model_match` with
`"is_not"` to exclude selected values. Use either `agent` or `agents`. Model selectors match the
effective `provider/model`, and `provider/*` matches any model of that provider. Use
`include_ancestors: true, ancestor_scope: "thread"` to include scoped parents outside the page,
even when filters hide them. Read `ancestors` alongside `sessions`. The total and cursor refer to
the filtered session page.

## Pins And Order

Rows report `pinned_at` only for the pinned session itself.
Use `compozy__session_pin` or `compozy__session_unpin` with `session_id` and an optional `workspace`.
Use `@user` for User scope. The CLI commands are `compozy session pin <id>` and `compozy session unpin <id>`.
Pin the parent of a subagent. You can pin an always-on main.
Rotation transfers its pin, order, labels, and folder to the new main.
Use `compozy__session_reorder` with `pinned: true` to reorder only the specified pins.
Use `type: "user"` when a workflow needs operator-created sessions without
daemon-managed system or spawned sessions.

## Session labels

Discover `compozy__session_label_catalog` for the selected computer and profile. Use its revision
as `expected_revision` for `compozy__session_label_manage`. Catalog edits require an operator or
an unrestricted agent with the tool grant. A definition read grants no access to sessions.

Pass `include_labels: true` to `compozy__session_list` and follow the permitted `label_root_id`.
Call `compozy__session_labels_get` with `workspace` and that `session_id`. Pass both
`expected_revision` (from `revision`) and `catalog_revision` to `compozy__session_labels_update`
with `add` or `remove` arrays, or `clear_group` alone. On `session_label_root_required`, check
the owner. On `session_label_stale`, re-read and reconcile changes. Preserve missing or denied targets.

Use `label_view: "threads"` for complete matching threads. The compact result keeps root
`label_ids`, revisions, sort keys, page unit and buckets. For a shared order, send each source its
own `label_catalog_revision`, `label_sort_group` and exact active ID permutation as `label_sort_order`
with `sort: "label"`. Verify the revision echo, thread unit and requested buckets before combining
results. Refresh from the first page after a catalog wake or reconnect. An unsupported peer, a denied
read and a disconnected computer require separate recovery.

## Session pull-request projection

When a registered project's folder is missing, `compozy__session_status` and
`compozy__session_describe`, both with `result_view: "full"`, retain the session payload and add a `workspace_root_missing`
diagnostic. Stopping and archiving remain available; these controls do not need to load the
project's agent files. Creating or executing new work still requires an available root.

`compozy__session_list` and `compozy__session_status` include `branch`, nullable `pull_request`,
and `board_column` by default. Request `result_view: "full"` to inspect nullable `pull_request_lookup`. The PR contains state, nullable draft, head SHA,
complete check counts, review decision, mergeability and `ready_to_merge`. A null lookup means no
branch; `pending`, `error`, and `incomplete` do not establish that no PR exists. Stale successful facts
remain visible during provider outages. Explicit refresh is available through
`POST /api/sessions/{session_id}/pull-request/refresh` or `compozy session pr <id> --refresh`.

## Session changes

`compozy__session_changes` (sessions toolset, read risk) reads what a session changed in its
project root, untracked files included: `session_id` (required), optional `workspace`, `scope`
(`branch` diffs the working tree against its merge base with `base`; `uncommitted` diffs it
against HEAD; omitted picks `branch` when HEAD is ahead of the base, else `uncommitted`), `base` (any Git-resolvable ref; omitted uses the
worktree's base ref, then the remote default branch, then `main` or `master`), `patch_paths` (at most 20
root-relative paths), and `reveal`. When the branch already has newer commits of the remote default branch,
the omitted base is that default branch. A repository without a commit reports every file as new in the
`uncommitted` scope. The root is the session's bound worktree, else its project root; it never follows the
provider's resumed CWD. The result is the summary (`root`, `head`, `base`, `totals`, `files` with
status, `old_path` for renames, `+/-` counts and `binary`/`generated`/`sensitive` flags,
`truncated`, `revision`, and the cached `pull_request` when one exists) plus `patches` for the
requested paths. Summaries list at most 3,000 files and keep the full totals; `totals.partial`
marks lower bounds. Each patch is capped at 1 MiB and returns `too_large: true` without text past
it. Sensitive files (`.env`, keys, credentials, and in-root symlinks to them) return
`sensitive: true` and no patch text unless the call sets `reveal: true`; reveal only when the
operator's task needs the content.

Failures come back as a structured `error` with a `code`: `session_not_found` (also for sessions
outside the caller's profile read scope), `root_unavailable` (User-scope sessions and removed
worktrees), `not_a_git_repository`, `base_not_found`, `invalid_scope`, `too_many_paths`,
`invalid_path`, `path_outside_root`, `path_denied` (`.git` and paths resolving into it),
`file_not_found`, `not_a_file`, `changes_stale` (HEAD or base moved; call again), and
`changes_unavailable`. There are no native tools or CLI verbs that list, read, or search project
files; those routes are HTTP/UDS only (see `references/app-sdk.md`). CLI fallback:
`compozy session changes <session-id>` (`references/runtime-operations-session-catalog.md`).

## Session record tools

`compozy__session_status`, `compozy__session_create` and `compozy__session_archive` return the same
compact session record. Optional fields appear only when set:

| Field                                   | When present                            |
| --------------------------------------- | --------------------------------------- |
| `attention`, `waiting_on`               | The session needs the operator or waits |
| `pending_interactions[]`                | Always (empty list when none)           |
| `stop_reason`, `stop_detail`, `failure` | The session stopped or failed           |
| `runtime.failure`                       | The runtime binding failed              |
| `worktree_id`, `branch`                 | A worktree or branch is associated      |
| `pull_request`                          | Always; null when none is associated    |
| `queue`, `children`, `subagent_summary` | The corresponding summary is available  |
| `later`                                 | The session is set aside for later      |

`transcript_epoch`, `runtime.generation` and `runtime.selection_revision` are the fences
`compozy__session_rewind`, `compozy__session_fork`, `compozy__session_continue` and
`compozy__session_runtime_set` take as input. `runtime.selection_revision` is always present.
`transcript_epoch` and `runtime.generation` are omitted while they are 0, exactly as in the full
record: `runtime.generation` until the session is first bound (one `compozy__session_create` just
returned has none), `transcript_epoch` until the first clear or rewind. Pass 0 as the fence in that
case. `lineage` carries `kind`, `parent_session_id`, `root_session_id`, `ttl_expires_at` and `spawn_budget` in the
compact result; the permission policy is in the full result.

Excerpt from a session waiting on a permission prompt:

```json
{
  "session": {
    "id": "sess-example",
    "agent_name": "general",
    "state": "active",
    "badge": "waiting-for-auth",
    "board_column": "needs_you",
    "runtime": {
      "status": "ready",
      "effective": { "provider": "claude", "model": "claude-opus-5-5" }
    },
    "pending_interactions": [
      {
        "session_id": "sess-example",
        "interaction_id": "int-52c1",
        "kind": "permission",
        "provider_request_id": "req-9",
        "title": "Run make test",
        "status": "pending",
        "created_at": "2026-11-10T14:19:40Z"
      }
    ],
    "archived_at": null,
    "created_at": "2026-11-10T14:02:11Z",
    "updated_at": "2026-11-10T14:19:47Z"
  }
}
```

`compozy__session_spawn` compact result — the spawn facts without the permission echo:

```json
// call
{
  "tool": "compozy__session_spawn",
  "input": { "agent_name": "general", "ttl_seconds": 3600 }
}

// result excerpt (compact, default)
{
  "session_id": "sess-child",
  "spawn_role": "worker",
  "spawn_depth": 1,
  "ttl_expires_at": "2026-11-10T15:20:02Z"
}
```

`result_view: "full"` adds `permissions` (`tools`, `skills`, `mcp_servers`, `workspace_paths`), as
before. When the call sends a first `prompt` or creates a worktree, both views carry the same `prompt`
and `worktree` entries.

## Fields That Compact Session Records Keep

Compact session records also retain `stop_cause`, `permission_mode_degraded`,
`attention_dismissible`, `lineage.ttl_expires_at` and `lineage.spawn_budget`.
Compact `compozy__agent_heartbeat_status` retains the policy `snapshot_id`.

Compact session records retain outstanding `reply_watches` with watch ID, target session,
message ID, state and creation time, at the same paths and values as the full record.
