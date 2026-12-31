# Runtime Operations: Session History And Search

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## Native history pages

`compozy__session_history` limits both matching turns and encoded bytes. Keep filters unchanged between requests.
Use `page.next_before_sequence` for older turns and `page.next_after_sequence` for newer turns.
For `page.partial_turn`, pass its `turn_id` and `after_sequence` to `compozy__session_events` with the same filters.
Use that cursor even when `has_more` is false or `after_sequence` is zero.
This cursor continues the current turn. The other cursors continue with separate turns.

## Session event store ownership

Each `events.db` is bound to one exact session and workspace. Session reads and writes through CLI,
HTTP/UDS, or native tools must match that persisted owner. A missing or mismatched owner refuses the
open before migration or data mutation; CompozyOS does not adopt, rebind, or repair the database.
Owner inspection includes committed WAL contents without modifying an unverified database's
sidecars. A partially checkpointed main file is not evidence of corruption by itself. Transient
owner-read corruption errors are retried only after SQLite verifies integrity; confirmed corruption
is refused. Keep the complete database family intact when diagnosing storage failures.

History migrated from the former operator-home registration appears in the catalog as a User
session (`workspace_id` is empty). Its database still belongs to the original workspace recorded in the
immutable creation witness. CompozyOS validates that witness and the physical owner together;
the empty catalog scope is not permission to adopt another database. Retained version 3–5
creation profiles preserve their original hashes without enabling retired runtime policies.

Read that history through `GET /api/sessions/{session_id}/transcript`, with the same paging
parameters and profile read scope as project history. The same prefix exposes `/status`,
`/events`, `/history` and `/stream`, preserving event filters, archive selection, bounds and
resume cursors. CLI `session status`, `events` (including `--follow`) and `history` resolve that
owner automatically. Project mutation routes and native-tool workspace requirements remain unchanged.
The corresponding owner lookup reports
an empty workspace ID and the legacy name `Global`; treat an empty workspace ID as User.

At startup, a missing or mismatched owner, or a changed physical database identity, produces a
warning with the session and workspace IDs. That store is excluded from boot history processing;
healthy sessions remain available and public reads of the refused store still fail. Migration and
schema failures remain fatal to startup.

Observe reconciliation never recatalogs an orphaned session directory whose metadata names a retired
or unknown session type (any non-empty type this build does not know) or a retired internal spawn
role. It logs `observe.session_recovery_skipped` once per session per observer lifetime, with
`session_id`, `session_type`, `spawn_role`, and `reason` (`unknown_session_type` or
`retired_spawn_role`), and never deletes, moves, or rewrites those files. This boundary is permanent,
not a temporary compatibility shim. Orphaned directories of a known type, including sessions with a
custom advisory spawn role, still recover into the catalog. Global migration `00130` deletes the catalog
rows of legacy `dream` sessions and of `memory-extractor` and `checkpoint-summary` spawn-role sessions
(matched by spawn role, independent of session type); their session directories stay on disk.

If an owner check fails, stop the daemon and preserve the complete containing `COMPOZY_HOME`, including
the database and every SQLite sidecar. Restore a matching complete backup, or create a new session when
discarding the retained state is acceptable. Never edit the owner row, move `events.db` between session
directories, or use `compozy session repair` for this condition; session repair only appends transcript
repair events to an already valid session store.

Read tool output through `compozy session events`, `history` or the HTTP/UDS routes, not with SQL. In
`events.db`, a row with `content_encoding = 1` holds `compozy-blob:v1:<sha256>` references to the
`content_blobs` table in place of long tool literals. Public reads restore the original bytes. A missing or
damaged blob gives a notice in that value only, and the daemon log names the blob.

A first read of a stopped session can upgrade an older history before background maintenance starts.
Use `compozy doctor` to inspect any failure. Preserve the session folder and all database sidecars.

The daemon converts stopped sessions from earlier releases to this format in the background, and then
makes their `events.db` files smaller. This maintenance has no command or setting, and it gives way when a
session is used. A smaller file after an upgrade is not data loss. Do not copy or replace `events.db` while
the daemon runs.

Treat `transcript_marker.file_mutation_unverified` as a required verification signal: one or more persisted `edit` mutations failed without a later successful mutation for the same path in that turn. Inspect the bounded paths and verify them before trusting completion claims; the marker is advisory and does not replace filesystem inspection.

The HTTP/UDS stream defaults to `transcript_snapshot`, batched `transcript_delta`, and terminal `session_stopped` frames. Reconnect with the last SSE cursor plus the snapshot's `epoch` and `generation`; a fence mismatch returns an explicit reset snapshot. A reconnect at the current watermark receives an empty `transcript_delta` with `has_more: false`; it confirms catch-up without advancing the cursor. During a long turn, deltas arrive up to 250 ms apart; the end of a turn, a session stop, a permission request, and a question arrive at once. The removed `replay` query is invalid. Use `frames=raw` for persisted `SessionEventPayload` rows; `compozy session events --follow` already requests raw frames, and it connects again after the last event when the daemon restarts.

By default, `GET …/transcript`, `GET …/transcript/inherited` and the transcript stream have the base64 bytes of each
image that a tool returned. Add `tool_images=reference` to get `output.tool_images` with `mime`, `digest` and `bytes` instead.
Read one image with `GET …/transcript/images/{digest}?tool_call_id=<toolCallId>`. A `404` means that the transcript no longer
has the image. Raw frames refuse `tool_images=reference`. The CLI and the native tools have no such input.

When the daemon advertises `tool_details.v1`, use `tool_details=reference` on both the transcript page and transcript stream.
The default is `inline`. Raw frames and inherited pages require `inline`.
The daemon omits `raw` from each `tool_call` event in reference mode.
Running calls, CompozyOS messages, subagent tools and calls with at most 4 KiB of content stay complete.
For `details.omitted`, use `details.images` for image references.
Read the full part with `GET …/transcript/tools/{tool_call_id}?entry_id=<message.id>`.
Use the same workspace, session, profile and image mode.
Check the entry ID, call ID, epoch and generation before you use `part`.
Match `part_updated_sequence` with `details.updated_sequence`. Other parts can change the entry sequence independently.
If the part revision is absent, compare `updated_sequence` with the entry sequence.
A rewind can remove the entry and cause HTTP 404.

## Recovering a live session view

Read events after a cursor with a bounded limit to obtain the next events in sequence order.
Raw initial streams require a limit; `compozy session events --follow` supplies a bounded window.
For transcript SSE, preserve the cursor together with its epoch and generation. Apply a
`transcript_snapshot` with `reset: true` as a replacement for that session's cached window;
`reason: "cursor_expired"` identifies a position removed by retention.
A `stream.consumer_degraded` frame does not advance the cursor: drain transcript updates
through its `through_sequence` before treating the view as current. Rewind and clear advance the
projection generation atomically while preserving the active turn; archived event history
remains available explicitly. Log resume positions now use stable monotonic sequences.

## Find a past conversation

Select the search by what you know:

| You know                                               | Use                                                         |
| ------------------------------------------------------ | ----------------------------------------------------------- |
| A text, but not the session                            | `compozy__session_search_all`                               |
| The session, and words of a message                    | `compozy__session_search` with `match: "words"`             |
| The session, and text of a tool title, input or output | `compozy__session_search` with `match: "literal"` (default) |
| A file or a command, but not the session               | `compozy__session_search_all` with `file:` or `cmd:`        |
| A state, an agent or a parent, and no text             | `compozy__session_list`                                     |

`compozy__session_search_all` reads the titles and the messages of one project. It includes archived
sessions and sessions in Later. It is read-only. Input:

- `q` (required, 1–512 bytes): words, `"exact phrases"` and filters. Every word must match, in any order.
  Case and accents make no difference.
- `workspace`: the project to search. The default is the project of the calling session.
- `archive`: `include` (default), `only` or `exclude`. There is no `later` input. Use `is:later` in `q`.
- `include_self`: `true` adds the calling session and its children. The default is `false`.
- `limit`: rows in each group, 1–50. The default is 10.

Each row is one top-level session. `sessions` match by title, agent, branch or pull request number.
`messages` match by their text, and all the words must be in one message. A session is in only one of these two groups.
A row of `sessions` has a `match` when `match_count` is more than 0. Then the messages also match.

To read around a match:

1. Take `match.session_id`. It can name a child of the session in the row.
2. Call `compozy__session_search` with this ID, `match: "words"` and the words of `q` without the filters.
3. Or call `compozy__session_history` with this ID and use `match.sequence` to find the position.

Filters narrow the results. Put a value with spaces in quotes.

| Filter                                 | Result                                                                               |
| -------------------------------------- | ------------------------------------------------------------------------------------ |
| `from:me`, `from:agent`                | Messages of the operator or of agents. `sessions` is empty.                          |
| `project:<text>`, `agent:<text>`       | A part of the name. `project:user` is work outside a project.                        |
| `after:<date>`, `before:<date>`        | `2026-12-01`, `7d` or `2w`. `after:` includes its day. `before:` leaves its day out. |
| `is:active`, `is:later`, `is:archived` | The state of the session.                                                            |
| `file:<text>`, `cmd:<text>`            | Sessions that used the file or ran the command.                                      |

The values of one key are alternatives. Different keys must all be true. A query must have a word, `file:` or
`cmd:`. Without them, the daemon returns `session_search_query_required`. When the query has `file:` or
`cmd:` and no word, `targets` lists the sessions, and changes come before reads. With a word, these filters narrow
`sessions` and `messages`.

Read these fields before you report that a text does not exist:

- `query.filters`: a filter with a status other than `applied` makes every group empty. Correct the value.
- `truncated`: names the groups with more results. Add a word or a filter.
- `index.state`: when it is not `ready`, some messages can be missing. Title results do not depend on the index.
  The counts of `index` are for the sessions that this search can read, not for the complete computer.

Search has these limits:

- Messages of other sessions and automations have less weight in the order.
- Side chats are not in the results.
- `file:` does not find a file that only a shell command changed. Use `cmd:` for the command.
- The index has no tool output, tool input or reasoning. Search one session with `match: "literal"` for them.
- A message is searchable after it is complete. A fork has only its own messages, not the messages of its source.

Use `badge: "running"` to find working sessions before the result limit.
The HTTP and UDS parameter is `badge`. The CLI option is `--badge`.
Separate several exact badges with commas. A session can match any selected badge.

The CLI twin is `compozy session search --all "<query>" -o json`. It searches the current project.
`--workspace <ref>` selects another project, `--all-workspaces` selects all projects, and `--all-profiles` reads all
profiles. `--archive` and `--later` take `include`, `only` or `exclude`. Do not use `--match` with `--all`. HTTP and UDS use
`GET /api/sessions/search` and `GET /api/sessions/search/preview?session_id=<id>&sequence=<n>&q=<query>`.
The preview has at most 50 `matches` around `sequence`, and `match_offset` counts the matches before them. Send the
sequence of the last match to get the next ones. `from=me` or `from=agent` keeps the matches of one author. Repeat `from` to
keep both.
A connected phone cannot use these routes.

The index is a derived file, `<global db>.search.db`, with mode `0600`. Do not edit it.
Its two commands and their routes are operator-only, because the index covers every profile. An agent identity receives
`403 agent_scope_denied`. The `index` field of a search answer has the state for your scope. When it stays `degraded`,
tell the operator to run `compozy session search-index status` and then `compozy session search-index rebuild`. The
rebuild deletes only the index and reads the sessions again.

## Navigate a session's retained history

Use `compozy__session_search` (`session_id`, optional `workspace`, literal `q`, optional
`limit`) to find projected message content beyond the loaded window. It returns
`matches: [{sequence, turn_id, role, snippet}]` plus `truncated`; default limit 200,
maximum 1000, query 1–4096 bytes. Matching is case-insensitive and treats wildcard characters
literally. An empty array is a valid no-match result. Results use stable message start
sequences in chronological order and never include another workspace's session.
For a user message, the optional `origin` identifies the sender. Older messages can lack this field.
Set `match` to `words` (CLI `--match words`) to find messages that have every word, in any order
and without regard to accents. Quotes keep a phrase together. A `words` search reads only the visible
text of user and assistant messages, and each match adds `segments`, which mark the words found.

Use `compozy__session_outline` (`session_id`, optional `workspace`) for the full retained
sent-message trail, including peer messages and extension notices. Each entry has
`sequence`, `turn_id`, `preview`, `reply_preview`, and `at`. Previews are limited to 160 characters.
Use optional `origin.kind` to distinguish `session` (with `session_id`), `extension` or
`component` (with `provenance`), and `operator`. Leave unmarked entries unattributed.
HTTP/UDS routes are `/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/search`
and `/transcript/outline`; CLI twins are `compozy session search <id> <query> --limit 50 -o json`
and `compozy session outline <id> -o json`.

Use `compozy__session_trace` (`session_id`, optional `workspace`, `limit`, `before`, `after`,
`since`, `until`) to find when each turn and tool call started and ended. A page has the newest
`limit` units: a unit is a call, or a turn without a call. The default is 200 and the maximum is 1000. Each call has `tool`, `kind`, `target`, `status` and its times. The answer never has the tool
input or output. Send `next_before` as `before` to get older calls. Send `next_after` as `after` to
get only the changes, and repeat while `has_more` is true. Merge by turn ID and call ID, and keep the
higher `changed_sequence`. With `reset: true`, drop all earlier pages. The HTTP/UDS route is
`/api/workspaces/{workspace_id}/sessions/{session_id}/trace`; the CLI twin is
`compozy session trace <id> --limit 50 -o json`.

For retained User history migrated from the former home registration, CLI selects `/api/sessions/{session_id}/transcript/search` or
`/transcript/outline` automatically. These HTTP/UDS routes accept only sessions with an empty workspace
and enforce profile read scope. Native session tools address User sessions with `workspace: "@user"`
under the Workspace Boundary rules.
After rewind/clear, re-read navigation against the current transcript fences.

Session resource reads include `stop_cause` with the existing `stop_reason`,
`stop_detail`, `verified` and `escalated` fields. Use the cause to distinguish
`user_requested` from `inactivity`; a session with no stop has no cause. `quota_wait` means that CompozyOS
stopped a silent turn to wait for quota, not that a person stopped it. It is the cause in the turn receipt. A
session has this cause only when that stop failed. The shared
HTTP/UDS/CLI/native projection retains the persisted classification after reload.

Turn cancellation also appends `session.turn_quiesced` to the canonical session
ledger. Its raw payload carries `scope: "turn"`, `turn_id`, `verified`, `escalated`,
`phase`, `elapsed_ms` and `stop_cause`, after verified quiescence and any necessary
provider rebind, before new work is admitted. Read the receipt through existing
session events/observe surfaces; a pre-action `session.stop_escalated` is not proof
of successful termination. Receipt persistence failure retains `stopping` and
rejects new work. Session-scoped stops retain their existing terminal receipt.

Transcript search also returns additive `part_index` and `field` hints for the
first matching field of each projected message. Resolve the zero-based index in
`message.parts`; `field` is `text`, `title`, `tool_name`, `filename`, `error`, `input`
or `output`. The stable entry sequence remains the result identity. Use these
hints to reveal the correct work row instead of inferring a location from snippets.

A queued edit arriving after dispatch started returns409 with `code: "entry_dispatching"`, including when the entry is already sent. The Web preserves the refused edit after the current composer draft. A raw stream replaying an older session_stopped episode stays live when the session has resumed; current session status owns stream termination.
