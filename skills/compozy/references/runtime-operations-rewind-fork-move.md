# Runtime Operations: Rewind, Fork, Move And Side Chats

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## Rewind A Conversation

`session checkpoints` lists active user messages, newest first. Select the earliest unwanted
`message_id`. A rewind archives that message and all later active events immediately. The same
session keeps the earlier history and imported context. A fresh ACP context receives bounded
replay. No replacement prompt is sent. Use `--archive archived` or `--archive all` on `events` or
`history` to inspect discarded events. Later active messages and earlier surviving messages remain
valid targets after each rewind. Attachment-only messages have no text to copy.

User sessions with `provenance`, `recovery`, `continue` or `fork` lineage can rewind their own turns.
Governed `spawn` sessions, Goals and other managed sessions cannot. Check session eligibility first.
Queued inputs block rewind. The default command reads transcript coordinates and rewinds only the
conversation. It refuses an active turn. Preview before requesting either optional action.

    compozy session rewind <session-id> --message-id <message-id> --preview --restore-files -o json

Read all file pages with `--files-cursor` from `files_next_cursor`. Check the full plan against
the operator's intent. Restore can overwrite manual edits or remove files created since the target.
The snapshot covers the session directory in its original Git checkout. Ignored paths, nested
repositories and oversized untracked files stay protected. Shared directories, unavailable snapshots
and messages injected mid-turn can restrict rewind to the conversation. Check `head_moved` before
confirmation. Rewind preserves Git HEAD, the index, commits and external effects.

For scripted restoration, submit the preview's `--expected-epoch`, `--expected-generation`,
`--expected-max-sequence` and `--restore-plan-digest` with `--restore-files`. To stop a running
turn and cancel its open decision, add `--stop-if-running --expected-turn-id <active-turn-id>`.
Use one `--idempotency-key` per confirmed request. Repeat the exact request after a lost response.
A confirmed refusal for stale coordinates or files requires a new preview and confirmation.
See `references/native-tools-rewind-fork-move.md` for the same workflow with managed tools.

For `rewind_file_restore_failed`, inspect `details.rolled_back`. If rollback is incomplete, preserve
the checkout and the pinned safety snapshot. The daemon blocks overlapping file restores across
restarts, including after session deletion. Tell the operator to inspect and reconcile the files
before using `compozy session checkpoints recover` or
`POST /api/workspaces/{workspace_id}/checkpoints/recover` with `checkout_root` and `acknowledge: true`.
Use only the exact affected root. A preview can supply `recovery_checkout_root`.
A refusal can supply `details.recovery_checkout_root`. Do not infer the path from the session directory.
Acknowledgment releases the block. It does not repair files. Check `acknowledged_records` and `unpinned_refs` separately.
The daemon retries removal of `pending_cleanup_refs` at startup and during checkpoint cleanup. Remote recovery requires
`files:write`. Never acknowledge recovery on the operator's behalf.

## Continue Or Fork A Session

`session continue` starts a **new** user session for another agent (optionally with an explicit
runtime via `--provider/--model/--reasoning-effort/--speed/--acp-option`, or one declared route of the
target agent's `fallback_chain` via `--route <n>`; the two are exclusive) with the source conversation
carried over as historical context. The source is only read: no event, epoch, runtime, or running turn
changes. The carried context is the pruned transcript through the last settled turn (a still-running
later turn is excluded with a note), bounded by `[session.derive] max_replay_bytes` /
`max_message_bytes`; omissions are reported as `truncated` and `omitted_count`. It is stored on the new
session and prepended once whenever that session's history is rebuilt (first prompt, provider
replacement, recovery without a native id, rewind restart). `--message` admits the first prompt
(`first_prompt: admitted`) before the new session binds its runtime; without it the context waits for
the first prompt (`staged`). Preview the
numbers first with `GET /api/workspaces/<ws>/sessions/<id>/derive/preview` (`message_count`,
`replay_bytes`, `native_fork_possible`, `native_fork_refusal_reason` when ineligible, and `cut.turn_id`
when `message_id` is given); it never writes. If the source's conversation is held, preview and
derive return `409 derive_source_busy` with `retryable: true` after a bounded wait.
The new session reads `lineage.kind = "continue"` plus `lineage.origin_agent_name` and a `derivation`
object, and is a new top-level session: `lineage.parent_session_id` names the source as provenance, not
as a parent, so it is not the source's child and keeps top-level governance. Session lists still show
a continuation where its predecessor sits: catalog rows and details carry `tree_parent_session_id`
when the continue chain began from a child, and the Web list nests the continuation under that
parent; continuations of top-level sessions and forks stay their own rows. An explicit runtime or route
is also its `runtime.selected` (revision 1), which a prompt without its own runtime binds; `session status` prints `Origin` and `Derivation` lines, and the daemon log records
`session.derived` for it. A continuation with an explicit provider selection never walks the agent's
fallback chain: a launch refusal remains visible in `runtime.failure` on the unbound child and no
prompt runs on another provider. The Web Continue dialog submits the full displayed runtime,
including unchanged defaults; omitted `acp_options` entries inherit from the agent, so its Provider
default control submits the advertised default value. Retries are deterministic: the same `idempotency_key` with the same request
returns the recorded outcome with `replayed: true` (and `child_deleted: true` if the new session was
deleted since); a different request under the same key is `idempotency_conflict`. Fences are optional
and must be sent all three or none (`session_fence_conflict` on mismatch). A chosen route is applied at
the new session's first bind; if it was removed or its command changed, that bind fails with
`route_not_found` and the session stays unbound. Errors carry a stable `code`: `invalid_request`,
`session_not_found`, `session_not_derivable`, `session_archived`, `agent_not_found`,
`message_not_found`, `route_not_found`, `session_turn_in_progress`, `session_fence_conflict`,
`idempotency_conflict`, `derive_source_busy`, `derive_first_prompt_failed`,
`new_work_admission_unavailable`. A failure after the new session was created
(for example a `422` when its first message cannot be admitted) also carries `child_session_id`; open
that session or retry the same key. A provider or model refusal's diagnostic code is also the error
`code` (for example `model_unavailable`). A runtime bind that failed after admission is visible in
the child's `runtime.failure`; the same key returns `422 derive_first_prompt_failed` and the child ID.
A retry replays its recorded outcome even after the source was
deleted or can no longer be read; the CLI resolves the source only through read-only lookups.

When a user session's turn fails as `rate_limited` or `not_authenticated`, the error event's
`provider_error.next_action` is `handoff` with guidance naming `compozy session continue <id> --agent
<name>`. It is an offer only; nothing continues automatically. Spawned and system
sessions keep `retry` / `login`.

A `provider_rate_limited` error has `provider_error.retry_at` when the provider gives its reset time.
Do not prompt the same account and model before that time, because the provider refuses each attempt.
Daemon-written wakes wait for it in the queue with `held_reason: "provider_limit"` and `held_until`.
Select another model or provider, or continue with another agent, when the work cannot wait.

`session fork` (`POST …/sessions/<id>/fork`, `compozy__session_fork`) starts a new session with the
**same** agent, runtime, and account (a source running on an accepted `fallback_chain` route is forked
onto that route when the agent still declares it compatibly). Without `--message-id` it carries the
whole conversation through the last settled turn; with it, through that durable user message **and its
turn** (reply and tool work included). A cut turn that has not settled fails with
`session_turn_in_progress`; a message that is not a durable user message fails with `message_not_found`;
anchors stay valid after a rewind followed by new turns. Retries, fences, and the
carried context behave as for `continue`. When the source is bound, idle, and its agent advertises both
ACP `session/fork` and `session/load`, a whole-session fork uses the agent's own clone
(`seed: native_fork`, `native_state: pending`, preview `native_fork_possible: true`); the new session's
first prompt loads the clone under the same provider identity and the session read then shows
`derivation.native_state` `loaded`, or `failed` with `native_fork_error` when the clone could not load
and the carried context was sent instead. A failed clone request yields `seed: replay` with
`native_fork_error`. The source never receives the clone's traffic.

The HTTP and UDS inherited transcript read is
`GET /api/workspaces/{workspace_id}/sessions/{session_id}/transcript/inherited` (or
`GET /api/sessions/{session_id}/transcript/inherited` for Global), where `session_id` is the derived
session. Pages use `limit` and `before_sequence`, ordered by `start_sequence` and starting at the tail
of the cut. The read resolves the immediate source in the child's own workspace and profile.
`404 inherited_transcript_unavailable` means that scope or the source range is no longer available.
The child's `derivation.inherited_message_count` measures visible source entries at the cut. Its
`replay_message_count` and `replay_omitted_count` describe bounded replay, including the fallback for a
native fork. CLI history, `compozy__session_history`, and the child's transcript stream still read
the child's own history.

## Confirm checkout recovery

Only an operator can acknowledge recovery. Inspect the original checkout and its safety refs first.
Use `recovery_checkout_root` and `recovery_token` from the same preview or refusal.

    compozy session checkpoints recover --workspace <workspace> --checkout-root <path> --recovery-token <token> --acknowledge

If the records change, the daemon returns `409 rewind_plan_changed`. Inspect the records again before you use the updated token.
Check `acknowledged_recovery_ids` in the receipt. The daemon retries cleanup for `pending_cleanup_refs`.

## Continue on another computer

A session can move, with its conversation and its code, to another linked computer. The branch,
unpushed commits, staged and unstaged changes (including new files that are not ignored) arrive
byte-identical without a push. Ignored files, running processes, terminals, subagents, side chats
and provider-native state do not move. The target is a new top-level session with lineage kind
`move`. It starts with an arrival notice and the operator's message or the agent's continuation
prompt. The source becomes archived and read-only (a moved session). It refuses writes with
`session_moved`, and during an open move with `session_move_in_progress`. Reads, history, describe
and fork still work. This is not `compozy session move` (folders) and not `move-to-profile`.

If the target provider does not start, the target session stops and the arrival prompt waits in its
input queue. Correct the cause or select another provider, then resume the session. The prompt goes
out once. Do not send it again. While it waits, a new move returns `move_queued_input`.

**Agents propose; only the operator moves.** When the operator asks you to continue on another
computer, call `compozy__session_computer_move_propose` with `computer`, `reason` and
`continuation_prompt`, then end your turn as its `instruction` says. The operator confirms or
dismisses the card. Start, confirm, cancel, card dismiss and worktree release return
`move_operator_only` to an agent caller. Never retry them through the CLI or HTTP. Read state with
`compozy__session_computer_move_status` (`move_id`, or `state: "open"`). It never adopts or drives
a move.

Operator CLI (the controller runs the move; `--computer` selects a remote source):

- `compozy session move-to-computer <session> --to <name|id|local> [--target-profile <p>] [--message <text>] [--add-project] [--yes] [--no-wait] [--json]`.
  Exit codes: 0 moved or accepted, 1 failed after start, 2 refused at preflight, 3 cancelled.
- `compozy session move-to-computer status <move-id> --json` returns the move record with
  `phase_history` and `progress`. `list --open` lists open moves on every reachable computer with
  `controller: this|other|none`. Both only read.
- `compozy session move-to-computer confirm <move-id>` confirms a changed writer list.
  `dismiss <request-id>` dismisses an agent's card. `cancel <move-id>` aborts before the commit,
  else `move_committed`.
- `compozy session release-checkout <session> [--computer <name|id>] [--preview] [--yes]` removes a
  worktree that a moved session kept. It always reads the preview first.

HTTP/UDS: `POST /api/session-moves/preflight`, `POST /api/session-moves` (`202` with `move_id`),
`GET /api/session-moves/{move_id}`, `GET /api/session-moves?state=open`,
`POST /api/session-moves/{move_id}/confirm`, `POST /api/session-moves/{move_id}/cancel`,
`POST /api/session-moves/requests/{request_id}/dismiss`, and on the holding computer
`GET|POST /api/sessions/{id}/release-checkout[/preview]`. `/api/session-moves/peer/*` is
`experimental`. Start, confirm, cancel and dismiss accept only the controller's local operator.
Status and the open list also accept a remote device with `sessions:operate`.

Source phases: `pending` (`pending_reason` `turn` or `writers_changed`), `freezing`, `exporting`,
`committed`, `moved`, `aborted`. Target phases: `preparing`, `prepared`, `active`, `aborted`.
Session results carry `computer_move` (latest hop: `move_id`, `role`, `phase`, `source`, `target`,
`worktree.disposition` `removed|retained|none|pending` and `retained_until`). An open card appears
as `computer_move_request` (`request_id`, `status` `pending|confirmed`). It does not count as a
pending permission or clarification.

Lifecycle facts for diagnosis:

- A running turn makes the move `pending{turn}`. A human message before the freeze cancels it
  (`move_cancelled_by_input`); agent tool calls and wakes do not.
- At the freeze, a changed writer list returns the move to `pending{writers_changed}` with a new
  `writers_revision`. Nothing stops until the operator confirms that revision.
- Before the commit, the source aborts by itself at `deadline_at` (`session.move.phase_timeout`,
  plus the target setup allowance while setup runs). After the commit, the move always completes;
  any controller's recovery worker delivers the recorded decision.
- `move_operation_in_progress` means the source checkout has an open merge, cherry-pick, revert or
  rebase. Finish or abort it, then try again. `move_timeout` names the step that used all of
  `session.move.phase_timeout`. A large repository can need a longer limit on the two computers.
- The source removes its worktree only when it equals the sent snapshot. Else it keeps it with a
  `reason` (`changed_after_move`, `shared`, `cleanup_failed`, `changed_after_release_preview`).
  The branch ref and the project root never change. The sent copy stays for
  `session.move.retention`.
- Fork of a moved source returns `code_source` (`bundle`, `retained_matching`, `retained_changed`,
  `branch_tip`), `forked_from_moved` and `uncommitted_unavailable`.
- Events: `session.move.requested`, `session.move.progress`, `session.move.committed`,
  `session.moved`, `session.move.failed`, `session.move.writers_changed`. Search them with
  `compozy__observe_search`.
- `move_source_key_unavailable` means the target could not read the source's signing key from
  the account computer list. Retry later. `move_scope_missing` means the operator's device lacks a
  scope on a computer; it must be linked again with full access.

## Side chats

A human `/side <question>` or its alias `/btw <question>` opens a separate user session with
`lineage.kind: "side"` and `parent_session_id` pointing to its main session. Both accept prompt
attachments; a bare `/side` or `/btw` with attachments is valid. The source must be a nonempty,
nonarchived user session, including a stopped one; spawned sessions and sides cannot be sources.
Opening does not write to the source transcript, queue, attention, or runtime. Agent-authored
`/side` and `/btw` stay literal.

Open with `compozy session side open <id> [message] --json` or `compozy__session_side_open`. Supply a
message or at least one `--attachment` (source `att_...` ID or local path). Optional flags are
`--name`, `--agent`, `--provider`, `--model`, `--reasoning-effort`, `--speed`, repeatable
`--acp-option id=value`, and `--idempotency-key`. List with `session side list <id> [--archived] --json`
or `compozy__session_side_list` (`include_archived`). HTTP/UDS use POST/GET
`/api/workspaces/{workspace_id}/sessions/{session_id}/sides`; POST requires `idempotency_key` and a
`message` or `attachments`, and accepts `name`, `agent_name`, and `runtime`. Creation returns 201
`SessionDeriveResponse`; a retry returns 200 with the same child and `derived.replayed: true`. A
committed failure carries `child_session_id`. The answer comes when the first message is admitted, before
the agent starts. Until the agent gets that message, the session payload has `derivation.first_message`
(`text`, `attachments`) and the transcript has no entry for it. With no prompt in progress, the agent did
not get it: send it again with `session prompt`. The next message that the agent gets, this one or another
one, ends `derivation.first_message`. A human prompt `/side q` or `/btw q` instead returns
`prompt.status: "side_opened"`, `delivery: "none"`, and `side: {session_id, seed, source_turn_in_progress}`.

Omitted agent and runtime inherit the source agent, effective runtime, and route. A different agent
uses its own defaults. Omitted runtime fields resolve against the target agent or the source runtime.
Any effective mismatch seeds through bounded replay. Permissions, permission ceiling, cwd, and worktree
always come from the source. Context is frozen at open time, including durable open-turn messages. A
busy source uses replay and a `compozy_turn_in_progress` note; an idle source with a matching runtime
may use a native fork with replay fallback. The first dispatched prompt carries a `compozy_side_chat`
boundary after inherited context. The side starts unnamed unless `name` is supplied.

Switch the agent of a side in place with `session continue <side-id> --replace-source` or
`compozy__session_continue` with `replace_source: true`. The successor keeps `lineage.kind: "side"`,
the main parent, and the permission ceiling. A non-replacing continue or a fork refuses with
`session_side_not_derivable`.

A side may delegate subagents with `compozy__subagent_delegate`. They survive the side turn, wake only
the side, and stay hidden with it. A side refuses Loops (`session_side_loop_unsupported`), Goals,
governed `compozy__session_spawn` (`session_side_spawn_unsupported`), adoption, worktree changes,
Later, pin, folders, forks, and nested sides.

Promote with `session side promote <side-id>`, `compozy__session_side_promote`, or
`POST /api/workspaces/{workspace_id}/sessions/{session_id}/promote`. The result is
`{session, former_parent_session_id}`. The session keeps its ID, history, subagents, and replaced
predecessors, becomes a root (`lineage.kind: ""`), and loses every side restriction. The source
delete no longer reaches it. Promotion refuses a non-side (`session_not_side`), an archived side
(`session_archived`), and an agent on an always-on lineage (`session_reparent_operator_required`).

Delete one side family with `session side delete <side-id>`, `compozy__session_side_delete`
(destructive, approval-gated), or `DELETE /api/workspaces/{workspace_id}/sessions/{session_id}/sides/{side_id}`.
The family is the side, its replaced predecessors, and all their delegated subagents, open or archived.
Legacy provenance children survive. The HTTP route and the native tool require
`expected_family_revision` from the list. The CLI reads it from the list. An empty value refuses
with HTTP 400. A changed family refuses with `session_side_family_changed` before anything stops. A promoted or non-side target refuses with `session_not_side`. A partial failure
returns 500 `session_delete_partial` with `phase`, `deleted_ids`, and `failed_id`. Read the list again.
`rolled_back` keeps all members and files. `rollback_failed` keeps all members, but some files may need
recovery. `post_commit_cleanup` means the deletion committed and cleanup failed. The generic session
DELETE keeps its 204 contract.

Sides and their descendants are hidden from catalog/board/subagent/attention/history-cleanup
populations; their usage remains in agent metrics. A surviving legacy child stays out of workspace
lists and catalogs after its side chat is deleted and remains accessible by ID. GET sides returns a
complete newest-updated-first list without replaced sides. Each item adds `agent_name`, `badge`,
`has_failure`, `last_reply_revision`, `owned_subagent_count`, `delete_family_revision`, and optional
`subagent_summary` to state, prompting, permission/clarify counts, and timestamps.
`last_reply_revision` advances only on a completed visible reply. Observe `session_side_changed` on
the catalog stream (`session_id` is the main, `side_session_id` is the side) and reread the
parent-owned list. Promotion also emits `session_catalog_changed` with `kind: "upserted"`. Hook
context adds optional `lineage_kind` and `parent_session_id`; promoted sessions omit both.

A user-requested source stop stops its sides and their delegated subagents; idle release and shutdown
do not cascade a source stop. Archive stops and archives open sides with the same timestamp, and
restore reopens only those sides. Delete and archived cleanup delete side families before the source,
including already archived sides. Profile move leaves sides with the archived original; the new copy
has none. Later excludes sides. Daemon auto-title helpers remain supported.
The Web keymap action `session.side.toggle` defaults to `meta+alt+KeyS` and `control+alt+KeyS`.
The Web keymap action `session.panel.toggle` defaults to `meta+alt+KeyP` and `control+alt+KeyP`. It
toggles the extension panel of the focused session window. The session's right region shows one
surface at a time: Review, the Inspector or one extension panel.
The Web keymap action `session.terminal.toggle` defaults to `meta+alt+KeyT` and `control+alt+KeyT`. It
shows or hides the terminals of the focused session beside its chat. Hide closes the view only: the
process keeps running, and the terminal stays in `compozy terminal list`.
