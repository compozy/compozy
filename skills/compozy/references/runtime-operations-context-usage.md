# Runtime Operations: Context, Compaction And Usage

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## Context window and bounded rebuilds

CompozyOS never compacts a session itself. The agent owns its live context window: no usage reading,
threshold, or timer makes CompozyOS summarize, archive, or start a child session, and the context
meter has no warning band or threshold. When a session is rebuilt into a new agent session (resume
without native load, runtime or model replacement, account fallback, prompt recovery, `continue`, or
`fork`), the replayed transcript is bounded by `[session.derive] max_replay_bytes` and
`max_message_bytes`. Older messages are dropped first, so the last 8 messages stay while they fit, and the
earliest user message stays ahead of the `[N earlier messages omitted to fit the context budget]` note. The replay header
always says the workspace files and git state are authoritative. When messages were omitted and
`compozy__session_history` is in the session's tool surface, it also names that tool and the session
to read the omitted messages from (for a derived child, the source session). A nested `continue` or
`fork` keeps the omission count and truncation evidence it inherited in the carried-context metadata and
receipt. A replay deferred by a maintenance turn (see Compact now) is a durable obligation, not cache
state. History that earlier releases archived through compaction is visible again, including in the
transcript, search, outline, and fork and rewind anchors (session migration `00009` restores the
transcript projection with the events; events archived by a conversation rewind stay archived).

## Observed native compaction (experimental)

CompozyOS advertises `clientCapabilities.session.compaction` at ACP initialize and observes the
compaction an agent performs on its own context. This follows an unstable upstream ACP contract and
may change. An agent that does not honor the capability produces none of the items below; its own
"Compact conversation" tool call stays an ordinary tool row. For an honoring agent, each compaction id
produces:

- raw `compaction` snapshot rows in the session ledger, one per lifecycle change: `compaction_id`,
  `status` (`in_progress`, `completed`, `failed`, `cancelled`, or a vendor value passed through
  verbatim), an optional `summary` redacted by the configured transcript redaction and then bounded to
  16 KiB (UTF-8 safe, after redaction), and an `error` on failure;
- one `session.compaction_fired` row with `{compaction_id, trigger, context_used, context_size}`, where
  `trigger` is `requested` (CompozyOS started the compaction turn, from Compact now or a Goal) or
  `agent`, and both context fields are `null` when no earlier context reading existed;
- one `compactions[]` usage marker (see the usage section below);
- one Compaction item in the transcript projection.

The read layers differ. `compozy session history` and `GET …/sessions/{id}/history` return the raw
grouped ledger rows (`TurnHistoryPayload`): for a compaction, the snapshot rows for the id plus the
`session.compaction_fired` row, never a folded item. Rows recorded by earlier releases stay opaque and
produce no marker. Only the transcript projection (`GET …/sessions/{id}/transcript` and the Web timeline)
folds one Compaction item per id: a system message whose part has type `data-compozy-compaction` and data
`{kind: "compaction", compaction_id, status, summary?, error?, started_at, ended_at?}`. `status`, `summary`,
and `error` are the latest observed values, `ended_at` is the first terminal snapshot, and a summary over
16 KiB ends with ` [summary truncated]`. Summaries exist only when the agent sends one; Claude does and
Codex does not. After a terminal compaction the context reading is `unknown` until the agent sends a later
usage report. The prompt-response token totals of the same turn never restore it: they keep the token
counters and costs, and only a later genuine usage observation restores the reading.

The Web renders that item as a timeline row by status: "Compacting context…" (in progress), "Context
compacted", "Context compaction failed" (with the agent's error), and "Context compaction cancelled".
Any other status is shown verbatim and never treated as finished. An optional **Summary** disclosure shows
the agent's summary. The context rail's Turns section lists one marker per compaction: "Agent compaction"
or "Requested compaction", the status, and, when known, the tokens before → after (the after figure is the
first later occupancy observation, including one in the same turn). Experimental `compactions[].context_after`
contains `{used, size?, sequence}` from that event after the ID's first terminal snapshot and before the next
compaction's first terminal boundary. Counter-only events and later corrections never move it. While occupancy
is unknown after compaction, experimental `context.cleared_by` names `{compaction_id, sequence}` of the first
terminal boundary; it disappears when an occupancy observation restores the reading. Until the agent's next usage report after a terminal
compaction, the meter reads "Context usage unknown" with "Context compacted. Waiting for the agent's next
usage report."; every other empty reading says "This agent hasn't reported context usage."

Hooks `context.pre_compact` (once, at the first snapshot for an id) and `context.post_compact` (once, at
the first terminal snapshot) are observation-only. The first terminal snapshot also fixes `ended_at` and
the usage freshness boundary; a later correction updates the item and the CLI/Goal outcome (which follow
the latest status) but fires nothing again and never moves that boundary. Both are sync-eligible, but the patch is labels-only
(`{"labels": {...}}`) and applied as a no-op, so a hook can annotate but never deny or change a
compaction. They share one payload, `ContextCompactionPayload`: the base, session, and turn context plus
`compaction_id` and `trigger`; the post event adds `status`, `summary?`, and `error?`. Hook introspection and
the SDKs name the aliases `ContextPreCompactPayload|Patch` and `ContextPostCompactPayload|Patch`. Match with
`compaction_trigger` (`requested` or `agent`) in a `[hooks.declarations.matcher]` table.

## Compact now (experimental)

Request the agent's own compaction with `compozy session compact <session-id> [-o json]`,
`POST /api/workspaces/{workspace_id}/sessions/{session_id}/compact` (`compactSession`, body `{}`),
`compozy__session_compact`, or **Compact now** in the Web context rail. CompozyOS sends exactly `/compact`,
or `/compress` when the agent advertises that instead, as its own prompt turn in maintenance delivery
mode: no skill expansion, no augmenters, and no startup instructions. A resume replay deferred by an
earlier runtime replacement or prompt recovery is stored as a durable obligation (`pending_resume_replay`
session metadata), so it survives the maintenance turn, a stop and restart, and a native resume, and is
delivered exactly once with the next ordinary prompt; clear and rewind discard it. The request records a
`session.compaction.requested` event (`session_id`, `command`, `requested_by`) before the turn starts.
`requested_by` is `cli` (a `compozy-cli` User-Agent, which takes precedence), `web` (an
`X-Compozy-Client-ID` header that starts with `web-`, which the Web sends), `http` (any other HTTP or UDS
caller), `tool` (`compozy__session_compact`), or `goal`. HTTP and UDS return `202` with
`{"session_id","prompt_id","command","status":"accepted"}`, where `command` is `compact` or `compress`
without the slash.

The CLI has no flags beyond the inherited `-o`, `--json`, and `--profile`. It streams the compaction
turn's events and waits for it to end. Human output is `Compaction requested: /<command> (prompt
<prompt_id>)` followed by `Compaction <outcome>`; `-o json` prints only
`{"session_id","prompt_id","command","outcome"}`, `-o jsonl` prints that object as one record, and
`-o toon` prints an object named `session_compact`. `outcome` follows the compaction's current status
when the turn ends: `completed`, `failed`, or `cancelled` when that is the latest observed status, so a
correction that arrives before the turn completes (completed to failed, or failed to completed) changes
the outcome. Otherwise it is `turn_completed` when the turn ended without a terminal compaction report,
or `turn_failed` when the turn failed. A session that is not active (stopped or still
starting) fails with `400` `session_not_promptable` and is not resumed. A running turn or another
in-flight request fails with `session_busy`, and an agent advertising neither command fails with
`compaction_unsupported` (both `409`, sending nothing to the agent). The CLI exits `65` on a `400` or
`409`: human mode prints the daemon message on stderr (`error: session: prompt already in progress`), and
`-o json` prints the error payload with the stable `code`. The native tool carries the same two codes
structurally: its tool error has `code` `session_busy` or `compaction_unsupported`, the tool ID, and the
daemon message (not a generic `tool_conflict`); over `POST /api/tools/{id}/invoke` both are `409` responses
carrying those codes. The tool is `mutating` risk, targets one idle session in the
target's workspace and profile under workspace access policy by `session_id`, and returns the accepted receipt only; read the outcome through the
transcript item and events above. A Goal's context-compaction turn uses the same advertised command and
reads the compaction's current terminal status the same way; an agent advertising neither goes straight to
the Goal reseed path.

In the Web, **Compact now** is a button in the meter section of the session context rail, not a popover.
It appears only when the session advertises `compact` or `compress`, and it is disabled while a turn runs,
while its own request is in flight, and when the session is not active. A refusal (`session_busy`,
`compaction_unsupported`) shows the daemon's message inline under the button. The compaction then appears
as a timeline row (labels in Observed native compaction above) and as a "Requested compaction" marker in the rail's Turns
section.

## Usage cost truth

ACP prompt-response counters use `cachedReadTokens` and `cachedWriteTokens`. CompozyOS carries them
as `cache_read_tokens` and `cache_write_tokens` on usage payloads and accumulates them in the session
statistics. An absent count remains unreported; an explicit zero remains zero. Historical statistics
upgrade with unknown cache counts until an adapter reports them.

Starting in v0.6.1, the decoder ignores the removed `cacheReadTokens` and `cacheWriteTokens`
aliases. Send `cachedReadTokens` and `cachedWriteTokens`; missing canonical values remain unreported.
Negative counters, negative context usage,
and a context size of zero or less are discarded with one warning per session.

Object metadata from `usage_update._meta` is available as optional `usage.meta` in live and transcript
payloads and in the canonical event content. CompozyOS removes nested `claim_token` keys and redacts
claim-token values before storage or delivery. Non-object metadata is ignored. Metadata never enters
the token projection or aggregate columns. `usage.sequence`, when present, identifies the carrying
ledger event; an absent sequence does not imply a persisted observation.

## Session Usage

The session usage endpoint
`GET /api/workspaces/{workspace_id}/sessions/{session_id}/usage` returns token totals plus
`cost_status` and `cost_source`. Interpret money by status: `actual` is agent-reported;
`estimated` is a catalog-rate projection; `included` has no amount because a `native_cli` provider
owns subscription billing; `unknown` has no amount because rates or aggregate provenance are
incompatible. Never treat `included` as a confirmed account balance or add `actual` and `estimated`.
Sources are `agent_reported`, `catalog_config`, `models_dev`, `builtin`, or `none`.
ACP monetary reports are session counters. Per-turn `cost_amount` is the increment since the last
recorded report. A lower report contributes zero; its raw value is retained as the next turn's baseline.
The baseline survives runtime release and daemon restart. Adapter-declared per-turn amounts are
exempt from subtraction. A drop omits that one turn's cost (at most one turn per drop). A counter
restart whose first report equals or exceeds the previous total is indistinguishable from continuation
and can also undercount. This is an accounting correction, not a billing invoice.
The upgrade repairs historical session and daily costs from complete per-session ledgers. Missing,
partial or ambiguous evidence becomes `unknown/none`; token counts and turn counts stay unchanged.

Configured model input, output, cache-read, cache-write, and reasoning rates affect subsequent
estimates only; CompozyOS does not reprice stored token statistics after a catalog or config change. Every
nonzero bucket requires its own finite, non-negative rate. Never infer a cache rate from input or a
reasoning rate from output.

Prefer `compozy session usage <session-id> -o json` when an agent needs the same aggregate over UDS.

The same response includes `context.state`: `reported`, `estimated_size`, `unknown`, or `unavailable`.
Context is the latest ledger report, not a token sum. An estimated size comes from the current model
catalog. `stale` means the report precedes a different settled turn. After a terminal compaction the
state is `unknown`, and `used`, `size`, and `ratio` are absent (not `null`), until the agent sends a later
usage report with a context reading; counter-only updates and the prompt-response token totals of the
compaction turn never restore it, and a Goal's own context reader additionally requires a positive `size`
(see `references/loops.md`). Failed context reads retain the aggregate and return
`context: {state: "unavailable"}`.

Use `compozy session usage <session-id> --turns -o json` or `GET …/usage/turns` to inspect each turn
that has usage or a delivery. Each `compactions[]` marker is an observed agent compaction
(`turn_id`, `sequence`, `at`, `compaction_id`, `trigger`, `status`, and optional `context_used` and
`context_size`, which are absent, not `null`, when the earlier reading was unknown), experimental like the
compaction item itself. Legacy `session.compaction_fired` rows without a `compaction_id` never produce a
marker; usage carries no CompozyOS compaction threshold. A
failed turns read returns an error. Listen for `session_usage_changed` on the transcript stream to
refresh these queries; the signal never advances the transcript cursor. Compaction snapshots and
`session.compaction_fired` also emit the signal, so the meter and markers catch up with a compaction
while the turn is still running. Its replay watermark is
independent of transcript projection reads, so concurrent usage commits remain eligible for the next
refresh.

For TOON consumers, aggregate output includes `context_reported_at` and a `context_rows` array with
delivery ownership and freshness. `--turns -o toon` emits separate `session_usage_turns`, `usage`,
`deliveries`, `spans`, and `compactions` arrays joined by `turn_id`; numeric values and timestamps
stay structured rather than being embedded in display text.

## Delivered context receipts

`session usage <id> --turns` and `/sessions/{id}/usage/turns` include confirmed `prompt_delivery`
receipts. `context.injected` estimates text with `bytes_div_4`, retains full owners for unchanged
sections, and reports binary attachment bytes without tokens. An opaque hook-replaced startup prompt
has one System prompt owner. Treat `stale` as possible summarization after a reported context drop;
read the observed `compactions[]` markers to see whether the agent compacted. Use session events to inspect receipt
send times and exact per-turn spans. These receipts cover CompozyOS-owned content, not the agent's
private context, and a failed transport dispatch produces no receipt.
