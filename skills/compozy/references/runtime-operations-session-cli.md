# Runtime Operations: Session Commands

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## Workspace Context And Commands

Workspace-scoped commands use one context chain: positional workspace ref, `--workspace`,
`COMPOZY_WORKSPACE`, validated session identity, then cwd discovery. `--workspace` is an override,
not a prerequisite, and accepts an ID, name, or path. Inside a workspace-bound session, omit the
workspace argument unless an explicit override is required. Absent or partial credentials, and
validated global or workspace-less identities, fall through to cwd. Configured credentials that
cannot be validated fail closed.

    compozy session new --agent general --name review-run
    compozy session new --agent codex --cwd /absolute/path/to/worktree --name fix-task
    compozy session prompt <session-id> "Inspect the failing build." --provider cursor --model grok-4.6 --reasoning-effort high --speed fast
    compozy session attachments upload <session-id> ./diagram.png -o json
    compozy session prompt <session-id> "Use this screenshot." --steer --attachment ./diagram.png
    compozy session list --all -o json
    compozy session list --all --type system -o json
    compozy session list --type user --state active --sort last_activity -o json
    compozy session list --resumable -o json
    compozy session list --attention -o json
    compozy session list --badge done --all-workspaces -o json
    compozy session list --summary -o json
    compozy session list --archived -o json
    compozy session list --include-archived -o json
    compozy session status <session-id> -o json
    compozy session health <session-id> -o json
    compozy session inspect <session-id> --include-wake-events -o json
    compozy session recap <session-id> --limit 20 -o json
    compozy session events <session-id> --follow
    compozy session events <session-id> --after 42
    compozy session history <session-id>
    compozy session history <session-id> --last 20 --after 42
    compozy session checkpoints <session-id> --query <text> --limit 50 -o json
    compozy session rewind <session-id> --message-id <message-id> --preview -o json
    compozy session rewind <session-id> --message-id <message-id>
    compozy session continue <session-id> --agent <name> --message "Carry on; run the tests first." -o json
    compozy session fork <session-id> --message-id <message-id> -o json
    compozy session compact <session-id> -o json
    compozy session prompt <session-id> "Summarize the last three tool results."
    compozy session prompt <session-id> --message-file ./request.md -o json
    compozy session runtime set <session-id> --provider cursor --model claude-opus-5 --reasoning-effort high --speed fast --acp-toggle thinking=true
    compozy session runtime clear <session-id>
    compozy session resume <session-id>
    compozy session resume --latest --workspace checkout-api
    compozy session stop <session-id>
    compozy session archive <session-id>
    compozy session archive <session-id> --stop
    compozy session archive <session-id> --stop --with-children
    compozy session unarchive <session-id>
    compozy session remove <session-id> --yes
    compozy session remove <session-id> --with-children --yes
    compozy session repair <session-id> --dry-run -o json
    compozy session soul refresh <session-id> --expected-digest sha256:old -o json
    compozy session approve <session-id> --request-id req_123 --turn-id turn_123 --decision allow-once
    compozy session clarify pending <session-id> -o json
    compozy session interactions <session-id> -o json
    compozy session clarify answer <session-id> <request-id> --choice 1 -o json
    compozy session clarify answer <session-id> <request-id> --text "Use staging" -o json
    compozy session prompt-cancel <session-id> -o json
    compozy session goal set <session-id> "Ship the scoped objective" --provider codex --model gpt-5.6-sol -o json
    compozy session goal replace <session-id> "Ship the revised objective" --expected-run-id <run-id> -o json
    compozy session goal status <session-id> -o json
    compozy session goal pause <session-id> -o json
    compozy session goal resume <session-id> -o json
    compozy session goal clear <session-id> -o json
    compozy session wait <session-id>

`compozy session new` is promptless and accepts no runtime selection. It returns the durable active,
unbound session; use its ID in a later `compozy session prompt`. A first prompt to a never-bound session must
select `--provider` (a released idle session keeps its selection and needs none); `--model`, `--reasoning-effort`, `--speed`, repeatable `--acp-option id=value`,
and repeatable `--acp-toggle id=true|false` refine that prompt's snapshot. `--speed` defaults to
`normal`; live catalog descriptors and valid option combinations remain authoritative. Fast is applied
only when the live descriptor exposes one unambiguous speed option; absent or ambiguous support is
`unsupported`, and provider refusal is `rejected`. Provider configuration updates can revoke an earlier
confirmation: if Fast becomes off, `runtime.effective.speed` becomes `normal` and the requested Fast
resolution becomes `rejected`. The requested selection is retained in `runtime.requested` and rechecked
before the next prompt. A known configuration snapshot that removes the reasoning selector also
removes the effective effort claim. An explicit refusal on a healthy process is attempted once per
new prompt request, without repeating the same intent as rollback or replacing the process.
Reasoning is also read from the latest provider option; `max` and `ultra` are sent unchanged only when
advertised by the selected model.
During ACP session startup or a live model switch, CompozyOS briefly waits for a late
`config_option_update` before returning `reasoning_option_missing` or `reasoning_effort_unsupported`.
Supply the effort via `reasoning_effort` or the provider's ACP option. Supplying both for the same
option is refused even if the option appears after the model switch.

## Attachments

Session attachments are durable, workspace/session-scoped refs. Upload with
`POST /api/workspaces/:workspace_id/sessions/:session_id/attachments` or
`compozy session attachments upload`. HTTP and UDS share that route contract: the upload response
returns attachment metadata, and `POST /api/workspaces/:workspace_id/sessions/:session_id/prompt`
sends the returned `PromptAttachmentRef` metadata object in `attachments`. In contrast,
`compozy__session_prompt` accepts the `att_...` ID or a file path under the resolved workspace root or
configured `additional_dirs` and can submit an attachment-only prompt. Images require ACP image input
and PDFs require embedded context. Markdown and plain text fall back to text blocks when embedded
context is unavailable. Archive and conversation clear retain attachments; `compozy session remove`
removes a session's attachments, and `compozy workspace remove` removes the workspace attachment tree.

## Mentions In Prompt Text

Prompt text may carry mentions: `@path/to/file.go`, `@dir/` (trailing `/` optional), `@"path with
spaces.md"`, and `@session:<session-id>`. A token starts at text start or after whitespace and ends at
the next whitespace; trailing `.,;:!?)]}'"` are trimmed; tokens inside inline code or fenced blocks are
ignored. The daemon resolves them for every caller (web, `compozy session prompt`,
`compozy__session_prompt`, queue, steer, replace, promote; not gated like slash commands) against the
**receiving** session: paths relative to its working directory (creation-profile CWD, else session
cwd, else execution root) whose real path stays inside it, and sessions of its own workspace and
profile other than itself (archived resolve, deleted do not). Absolute paths, `../` escapes, outward
symlinks, and foreign or self sessions stay plain text; the prompt is still sent. Caps per prompt:
200 candidate tokens, 50 distinct files/folders, 16 sessions. Delivery order in ACP `session/prompt`:
the literal text, then one `<compozy_session_references>` text block when a session resolved, then one
`resource_link` per distinct file/folder (`name` relative, `uri` absolute `file://`, folders end in
`/`; contents are never embedded), then attachments. The references block tells the agent to call
`compozy__session_history` with each `session_id` when that tool is callable; it inlines a bounded
recent history (20 messages, 1,500 chars each, 8,000 per session, 16,000 total) only when the
receiving session has tools disabled and a human operator sent the prompt; otherwise it says history
is unavailable. Links are re-checked for containment at dispatch. Verified mentions appear as
`mentions` (`kind`, `token`, `target`, `label`, UTF-16 `start`/`end`) on user messages in
`compozy session history --json`, `session events --json`, transcript `metadata.mentions`, queued
inputs, and the `input.pre_submit` hook payload; a hook rewrite keeps only tokens still present and
cannot add mentions. The web picker searches files through
`GET /api/workspaces/:workspace_id/sessions/:session_id/files?q=&limit=` (HTTP and UDS, default 50,
max 200; `409 session_directory_unavailable` when the working directory is gone).

## Select The Next Runtime

`session runtime set` persists the complete default selection and never starts a stopped session.
On an active `session_config` session, a same-provider change (model, reasoning, speed, ACP options)
is applied to the live process immediately, even mid-turn: no process replacement, no status flip, no
turn cancellation. Check `runtime.effective` and the `transcript_marker.runtime_changed` event; the
workspace provider option's `runtime_live_apply` says whether a running turn honors it at the agent's
`next_step` or from the `next_turn`. Provider changes and launch-argument providers apply at the next
prompt. A refused live change sets `runtime.failure`, keeps the stored selection, and the next prompt
retries it; if the provider rollback also failed, the next prompt reconfigures before dispatch. `session runtime clear` returns resolution to the effective/agent default.
Clear is not confirmation of ambiguous stored intent. A session from an earlier release can carry an
effective provider mode without separately recorded selection intent, so an automatic and an explicit
mode are indistinguishable; `session runtime set` with the complete provider/model/effort snapshot
replaces that selection, and the next prompt replays the same logical session on a fresh native ACP
session ID. If the runtime refuses a preserved mode, the start keeps the session and transcript and
reports the existing repair guidance instead of dropping or remapping the mode.
Both commands use `runtime.selection_revision` as a compare-and-swap fence; omit
`--expected-revision` to let the CLI read the current value, or pass it for an explicitly fenced write.

## Native Tools And Management Commands

Native session tools include scoped wait, governed spawn, stop, approval, clarification answer, and
prompt cancel. Recap, repair, inspect, and Soul refresh remain CLI/HTTP/UDS management surfaces unless
the live registry exposes a matching tool. `compozy__clarify` asks from inside the active session;
`compozy__session_clarify_answer` answers a pending question on another session authorized by
workspace access policy; its approval authority and self-target restrictions still apply.

## Existing-session execution environment

An idle ordinary project user session can change its execution environment in place through
`compozy__session_worktree_bind` / `compozy__session_worktree_unbind`. Read
`references/worktrees.md` for selectors, expected-binding concurrency, ownership refusals, and
recovery. Session identity and transcript stay unchanged; the old process must exit before the
next turn starts in the new root. Provider cwd, permission/sandbox root, default native-terminal
cwd, and file mentions use the current binding, not the immutable creation profile. Native resume
is preferred; bounded replay preserves conversation context when native load is unavailable.
The first accepted normal turn receives a daemon directory-change note. Busy self-binding is
refused immediately with `session_busy`; it is never deferred.
