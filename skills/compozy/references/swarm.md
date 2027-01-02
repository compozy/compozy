# Swarm

In an operator-created session, send `/swarm <objective>` or `/swarm:swarm <objective>`. The session becomes the lead. The bundled Swarm skill tells the lead how to divide the objective and brief its members.

- `ext__swarm__start` accepts the objective and a request ID. A session that already leads an open swarm gets that swarm back.
  Pass `landing_worktree_id` to `ext__swarm__start` to integrate work outside the lead's checkout. Select a ready managed worktree in the same workspace and profile. Use one that no extension owns. The start result and status identify this worktree, including after a restart. If startup stops before completion, retry `start` from the same lead. The host checks the saved worktree again. If you cannot recover this worktree, call `ext__swarm__finish` from the original lead with `outcome: "cancelled"` and a summary. This releases the interrupted start. You can then start a new Swarm. Direct members use its current commit for `own` and its checkout for `shared`. Retirement checks the merge there. Helpers still use their parent's checkout. Omit the field to use the lead's checkout.
- `ext__swarm__plan` updates the title, objective line, and assignment groups. A group can have a `kind` (`research`, `build`, `review`, `check`, `docs`, `design`, `mobile` or `other`). The kind selects its icon.
- `ext__swarm__add` creates an annotated child session, records the brief, and admits its first prompt. Choose `workspace: "own"` to work from the landing commit in a separate working copy, or `"shared"` to use the landing checkout. Omit `runtime` to inherit the caller's runtime. Retry an interrupted call from the same session with its original request ID. The result includes `next` guidance (distinct for fresh adds vs live replays, and reminding helper parents that helper reports also wake the lead and need `@<parent>`).
  A member starts to read the feed after its brief. Its first prompt states the path, branch, and base commit of an `own` working copy.
  An assignment label over 120 characters is shortened with a warning. If `add` returns `add_timeout`, `daemon_starting`, or `daemon_draining`,
  check status. If the member is `adding` or absent, call `add` again with the same request ID. If it is `add_failed`, use a new name and a new request ID.
- An `own` working copy can share unchanged files with the caller's checkout where the filesystem supports it. It never receives the caller's uncommitted changes or untracked files. Inputs and results do not change. `worktrees.clone_checkouts` controls it; read `references/worktrees-shared-files.md` for conditions and the log event.
- `ext__swarm__status` reads the roster, usage, and limits. Each member reports `last_turn_at`, `last_message_seq`, `provider_error`, `unread`, `unread_mentions`, and the state of its outstanding `wake`. Pass `compact: true` to omit the objective text and the members in state `retired` or `add_failed`. A live member with `failed` activity stays. Empty fields are absent. Check `usage.complete` and `usage.missing_members` before treating the token total as complete. A member that restarted also has `restarts` and `previous_session_ids`, with the oldest session first. `restarting: true` means that a restart is not finished. `compact: true` omits `previous_session_ids`. Supply `swarm_id` if your session is outside the swarm. An operator can also select a participant with `compozy tool invoke ... --session <id>`.
- `ext__swarm__list` returns open, paused, then finished swarms in the current workspace and profile. Each group lists the newest first. It returns 50 by default. Pass `cursor: next_cursor` with the same filters to continue.
- Check `wakes.failed` for admitted wakes whose turns failed. Check the member's `rate_limit` for a provider delay before you retry.
- `ext__swarm__panel_read` returns the experimental panel tree for a lead or member `session_id`.
  Supply `swarm_id` to select an earlier swarm of that session. A finished swarm's tree is read-only.
  Activity shows stored turn spans and mention counts.
  A cut text, a member row, and an older page have a `part` value. Pass it as `part` to read the rest, without `tab`, `after` or `limit`.
  When the answer has a `next` value, pass it as `cursor` with the same `part`.
  The value `tab: "progress"` is deprecated in v0.9.0. It keeps its full content and prints a warning. v0.10.0 removes it.
  The images are in Overview and in each member.
- `ext__swarm__settings` gets or sets operator defaults for future swarms and the workspace/profile retention period for finished swarms.
- `ext__swarm__pause` holds wakes and lets current turns finish. `ext__swarm__resume` delivers held wakes. When the lead resumes, follow `next` to read any messages held for the lead. Call resume again if the result still reports `held_wakes`. `ext__swarm__stop` also ends running member turns.
- `ext__swarm__restart` replaces the session of a live member with a new one that has a fresh context. The name, working copy, branch, commits and uncommitted files stay. Read "Restart a member" for the rules.
- `ext__swarm__stop_member` stops one member's running turn. `ext__swarm__set_runtime` saves the member's runtime selection.
- `ext__swarm__retire` stops and archives a member and its helpers and terminates their remaining session-owned processes. It removes a clean `own` working copy only when its HEAD is merged into the landing checkout (a cherry-pick or squash keeps the working copy) and does not retry removal on repeat calls. Check the returned reason, path, and `next` guidance when it keeps a working copy, then use `compozy__worktree_remove` (with the worktree ID as `ref`) or `compozy worktree remove <ref>`.
- `ext__swarm__finish` retires the remaining members and adds the final summary to the read-only feed. `ext__swarm__limits` changes limits for the current swarm. Read "Close a swarm with a result" for the result fields.
- `ext__swarm__mark_handled` marks an item that a finished swarm left for the operator, or opens it again. Only the operator can call it. No agent session lists it, and a call from an agent session returns `tool_denied` with the reason `visibility_denied`.

- `ext__swarm__post` records a numbered message and wakes addressed members. `kind` is `note` (the default), `question`, `decision`, `handoff`, `blocked` or `error`.
  The first four wake only the names in the text. `blocked` and `error` from a member also wake the lead.
  Use `blocked` with an explicit mention to record who the member waits for. A `question` that mentions `@operator` stays in the panel until the operator answers.
  `reply_to` is the number of an earlier message. It sets the thread and ends that question or wait.
  `headline` is the one line that the panel shows for the message, at most 120 characters. Without it, the panel shows the first sentence.
- `ext__swarm__read` reads the numbered feed. A page can stop before its requested count. If an oversized entry reports `truncated: true`, use its number as `after` to continue. Check `more` for additional messages. A participant can advance its cursor through the last returned message. An outside session in the same workspace and profile can supply `swarm_id` to read the feed without advancing anyone's cursor. This access also applies to status and to a participant that supplies the ID of another swarm.
  Pass `view: "focus"` to receive full text only for messages that mention, name, or are cited to the participant, or come from the operator.
  Other messages are cut to 500 bytes with `excerpt: true`. Read one in full with `seq`.
  Pass `highlights: true` for questions, decisions, handoffs, problems, results, and messages to or from the operator. It works with `author`, `after` and `limit`, but not with `kind` or `seq`. It does not move the cursor.
- `ext__swarm__done` records a finished assignment, attempts to alert the lead, and returns `next` guidance to end the turn. Its `headline` is the result of the member in plain words. Land the member's work before retiring its working copy. From the CLI, `done` with `--session <member-session-id>` records the report as that member. The feed message and the status `assignment` then contain `reported_by: "operator"`. A CLI `post` records the operator as the author. With `--session <member-session-id>` and `"as_member":true`, the member is the author and the message keeps `reported_by: "operator"`.
- `post` and `done` return `unread_mentions` when messages that address the caller are unread. The list has the 16 oldest numbers. Read them before you end the turn.

## Lead from an always-on agent

Use the active main session. The agent must permit `ext__swarm__*`.
Select `workspace: "own"` for each member. Do not assign helpers.
Read `team.live` and `team.limit` in `ext__swarm__status` before you add members.
The lower of the Swarm and agent limits applies. Only the agent controls spending.
At `daily_budget`, let current turns finish. Wait for the agent to resume before you request more work.
Finish the Swarm to release the main session rotation block.

## Restart a member

The lead restarts a member. A member restarts a helper that it added. The operator, other members and the CLI cannot
restart a member. The lead cannot restart itself. No restart occurs without a call.

Use a restart for a new, unrelated slice, or for a member that repeats small variants without a result.
Mention the member to continue the same slice.

| Field        | Required | Rule                                                               |
| ------------ | -------- | ------------------------------------------------------------------ |
| `name`       | yes      | A live member or helper                                            |
| `brief`      | yes      | 1 to 131,072 bytes. Self-contained and public on the feed          |
| `assignment` | no       | New title, shortened to 120 characters. Default: the present title |
| `runtime`    | no       | Same shape as in `ext__swarm__add`. Default: the present runtime   |
| `request_id` | yes      | Up to 256 bytes. Reuse it to repeat the call                       |

The call stops the running turn and the processes of the member, and then archives the earlier session. Its transcript
stays readable with `compozy__session_trace` and an ID from `previous_session_ids`. The new session gets a first message
with the working copy, the unread mentions and the brief. For an `own` working copy it also has the branch and the count
of uncommitted files. The assignment is open again.
A restart uses no new name and no other place in the live-member limit.

The result has `session_id`, `previous_session_id`, `restarts`, `brief_seq`, `message_sent`, `next` and, for an `own`
working copy, `worktree`. `warnings` tells that the end of a process could not be confirmed. If `message_sent` is `false`, the brief is unread on the feed. Mention the member to start it.

| Error                                         | Next action                                                           |
| --------------------------------------------- | --------------------------------------------------------------------- |
| `member_has_helpers`                          | Land the work of the named helpers and retire them                    |
| `limit_restarts`                              | The member restarted 20 times. Add a member                           |
| `restart_in_progress`                         | Call restart again with the `request_id` in the error                 |
| `restart_timeout`, `restart_incomplete`       | Call restart again with the same `request_id`                         |
| `runtime_unavailable`, `checkout_unavailable` | The member keeps its present session. Correct the cause, use a new ID |
| `restart_interrupted`                         | Swarm canceled the restart. Use a new `request_id`                    |
| `swarm_state`                                 | Resume a paused swarm. If the member is not live, add a new member    |

Until a restart finishes, `ext__swarm__set_runtime` for that member and `ext__swarm__add` from it return
`restart_in_progress`. Swarm completes an interrupted restart, or cancels it if the earlier session is not stopped yet.
It then tells the lead. A cancel, a retry or a repair never removes or resets the working copy.

## Close a swarm with a result

`ext__swarm__finish` requires `summary`. The other fields are optional. The panel, the status and the lead row show them.

| Field     | Content                                                                | Limit                                      |
| --------- | ---------------------------------------------------------------------- | ------------------------------------------ |
| `summary` | The full text                                                          | 32,768 bytes                               |
| `outcome` | `delivered`, `partly` or `cancelled`. Without it, the word is Finished | —                                          |
| `result`  | One sentence for a person who does not read code                       | 200 characters, one line                   |
| `links`   | `[{label, url}]`, the most important first                             | 8 links, label 80, `http(s)` URL 2,048     |
| `proof`   | What proves the result                                                 | 160 characters, one line                   |
| `left`    | `[{title, detail?}]`, what only the operator can do                    | 12 items, title 160, detail 600 characters |

A field over its limit returns `too_large`, and the swarm stays open. A finished swarm keeps its first result.
The operator can send `derive_outcome: true` without `summary` and `outcome`. Swarm then writes a standard summary and
derives the outcome from the final task states.

`ext__swarm__status` returns `result` for a finished swarm that has at least one of these fields. Each item of
`result.left` has `id`, `title` and `handled`. `assignments.closed` counts tasks that ended without a report. A member
that stopped has a `cause` with a `code`: `rate_limited`, `sign_in`, `crashed`, `stopped_by_you`, `stopped_by_lead` or `unknown`.

The row of the lead in the session list shows the outcome and the number of open items. When a retention period is set,
the items and the text on the row expire with the swarm.

To see what a member did, read its turns and tool calls with `compozy__session_trace` or `compozy session trace <member-session-id>`.

## Read the delivery state

For both `post` and `done`, `seq` identifies the saved feed entry. Check `not_woken`
for notification issues. A `pending` or `uncertain` wake can still arrive. A
`daemon_starting` or `daemon_draining` wake waits until the daemon accepts work.
Swarm then sends it as its own notice. Do not post again. A
`lost` wake means Swarm could not confirm delivery. Check for a later report
before mentioning the recipient again. A saved `done` report still counts as
finished. End the turn as directed by `next`.

The provider checks live sessions at startup and every 30 seconds. An operator
stop pauses the lead's swarm even if the lead was prompted again before that
check. Resume explicitly. Archiving a lead pauses with `lead_archived`. Restore
it before resuming. If the lead leaves the catalog, the swarm stays paused
with its roster and feed intact until recovery or explicit finish. Archived
members stay retired in the roster after unarchive.

Disabling and enabling Swarm runs the same recovery as a provider restart.
The feed and cursors persist. Swarm reconciles admitted wakes against daemon
receipts, retries safe abandoned reservations, and tells the lead about lost wakes. A new mention can wake the
member. An open swarm with two quiet intervals shows `stalled: true` in
status. The lead gets one notice after the first interval. The notice names the
open assignments. Swarm repeats it only after a member or the operator posts, or a member starts a turn.
If a member ends its turn with an open assignment and no post since the last
instruction, the lead gets one notice for that instruction.

The soft spend limit is unset by default. Usage measures tokens reported since
each participant joined. The total of a member includes its earlier sessions. When known usage reaches `spend_tokens`, the swarm pauses with cause `spend_limit`.
Raise the limit above current usage or set it to `null` before resuming. Finished
history remains marked incomplete when provider receipts or membership dates
are missing.

For operator examples and the limits of each setting, see the Swarm guide.

Finished swarms are kept indefinitely by default. Set a positive
`finished_retention_days` to enable cleanup after that many days. Retention skips open
and paused swarms. Set the period to zero to stop future cleanup. Each swarm can reserve at most 256 member names over its
lifetime, including retired members. If status, list, or the panel reports
`read_only`, use Stop to stop members by their session annotations. Follow
the Swarm database recovery instructions before changing any data files.

## Attach evidence

Pass `captures: [{ path, caption, series }]` to `ext__swarm__post` or
`ext__swarm__done`. Use a file in your working copy or the workspace. Swarm
keeps a copy and a thumbnail with the message, so removing the working copy
does not remove the capture. Use the same series name for successive captures
of the same screen. `series` is optional and defaults to the caption, cut to at most 64 bytes.

Use up to eight captures, 500 bytes per caption and 64 bytes per series name.
This release preserves larger legacy values and returns a warning. These
limits are scheduled to take effect in v0.9.0.

Captures support PNG, JPEG, WebP and GIF, up to 10 MiB each. A swarm can store
up to 1 GiB of captures and thumbnails. If the tool returns
`capture_rejected`, see `details.reason` for the cause. Fix the capture or
remove it from the request and post the message again.
