---
id: RT-session-clarification-roundtrip
area: RT
title: Answer a live agent clarification
persona: Théo
journey: J-answer-agent-requests
expected: A blocking request derives `waiting-for-input`, exposes one sanitized clarification through status and interaction discovery, accepts an offered choice or free text through Web, CLI, HTTP, or UDS, resumes the live tool with `answered`, resolves a restart-orphaned request with `resolved-after-restart`, returns the original winner on duplicate resolution, and keeps all evidence workspace-isolated; an unbounded pending request shows `deadline: null` with no countdown, stays answerable past the 60s mark while keepalive pings flow, and a late answer returns the answer while a finite policy still falls back with `timed_out`.
entry_points: Web session timeline; compozy__clarify; compozy session clarify pending/answer; GET/POST /api/workspaces/:workspace_id/sessions/:session_id/clarifications; compozy config get/set tools.clarify.timeout
qa_status: untested
bug_ids: BUG-20260917-clarify-timeout-config-set
fix_status: fixed
retest_status: pass
fix_commits: working-tree
evidence: /Users/pedronauck/dev/qa-labs/compozy-qa-rt-current-source-20260730-20260730-061631-252740-lab/qa-artifacts/qa; docs/qa/reports/2026-08-16-herdr-parity.md; /Users/pedronauck/dev/qa-labs/compozy-northstar-pay-20260816-141901-835450-lab/qa-artifacts/qa/bootstrap-manifest.json; docs/qa/reports/2026-09-17-clarify-keepalive.md
last_report: docs/qa/reports/2026-09-17-clarify-keepalive.md
overlaps: RT-021; MS-clarify-timeout-policy
---

Start a managed session with hosted native tools, invoke `compozy__clarify` with choices, and answer from
the Web timeline. Repeat with a free-text extension-tool question and answer through a different
public surface. Confirm the live pending projection is exact, a second simultaneous question is
rejected, single-choice CLI numbering starts at one and batch JSON indices start at zero, and another workspace cannot list
or answer the request. Reload the transcript after resolved, timeout, session-stop cancellation, and
daemon-shutdown cancellation transitions; verify each receipt remains truthful and distinct from a
permission request. Exercise keyboard focus, narrow layout, submission failure recovery, and refresh
while pending as the experiential and edge-state sweep.

## Questionnaires and cancellation

1. Ask ten related questions in one blocking native call. Include a description, a recommended
   choice at index zero, a choices-only item and a free-text item. Check that the session shows
   **Waiting for you** without a working indicator. The recommendation must be unselected.
2. Answer two questions, move back and edit one, then open **View all**. Check that all ten
   questions appear in the right panel. Edit a later answer, close the panel and confirm the
   carousel retains the edit. Try keyboard navigation and a narrow window.
3. Reject an incomplete submission through the API. Finish the form in Web. Verify one ordered
   result on the original tool call and no duplicate prompt. Retry with different answers after
   a restart and confirm the stored result wins.
4. Cancel a blank question. Repeat with a partially completed form, dismiss the discard dialog,
   then confirm cancellation. Verify no partial answers, no continuation, one canceled receipt,
   and removal of the waiting indicator. Cross-workspace cancellation must fail.
5. Ask an optional question during an active turn. Verify the session can continue working and
   the tool returns a pending request ID. Answer from the CLI. Observe exactly one continuation
   in the same session. Repeat after the turn ends and with a full queue. A failed submission
   must keep the draft available for retry.
6. Send a batch through UDS and cancel from the CLI. Verify that an ACP or extension caller
   treats cancellation separately from timeout and never applies a suggested choice.

## An answer that comes second

1. Type a written answer in the card and do not send it. Answer the same question from the CLI.
   Send the card at once. Verify that the card stays, reads **Not sent**, names the recorded answer,
   and keeps your text readable and selectable. No control can send it.
2. Open the question in the side panel. The same text and reason are there. Select **Dismiss** and
   check that the card and the panel close.
3. Repeat with a finite timeout that expires before you send. The card says that the question
   closed and keeps your text.
4. Repeat with a text typed in the main composer. The notice starts with "Not sent" and names the
   recorded answer. The text stays in the composer. Send it again: it goes to the agent as an
   ordinary message.
5. Cut the connection after you send and restore it, then send the same answer again. The recorded
   answer is yours, so the card or the composer clears without a notice.

QA impact 2026-07-15: new native and extension clarification flow, Web question card, CLI/HTTP/UDS
answer surfaces, restart-required timeout config, and durable session evidence. Planning flag only;
no QA session ran in this implementation slice.

Phase C planning 2026-07-19: journey moved J-11 → J-answer-agent-requests (the interaction journey
now owns approvals + clarify); settles US-002 (D7, ADR-001).

Phase D remediation 2026-07-19: keep the durable pending question visible when the live
clarification read fails, with an explicit retry before answer controls return. Status remains
`untested` for the next QA cycle.

QA impact 2026-08-16: Task 01 made pending clarifications canonical across daemon restart, added
the `waiting-for-input` badge and status/interaction projections, and made orphan resolution resume
through the durable input queue. Reset to `untested`; task_08 owns the cross-surface walk.

Forensic evidence contract (SD-006) — each item cites timestamp, exact command, observed output:

- SSE question-event capture and the answer commands (CLI and HTTP variants) with the tool-result
  payload carrying the resolved choice.
- A finite-policy timeout run showing the explicit unanswered sentinel (Choice=nil, Text="", Fallback=true)
  treated as a non-answer.
- A >4-choices validation error, a rejected second concurrent question, and a cross-workspace list
  probe returning nothing.

src: .compozy/tasks/hermes-comparison/_user_stories.md#us-003-human-clarification-during-agent-work

QA 2026-08-16 Herdr parity: The full runtime E2E exercised the public HTTP, UDS, CLI, and native-tool paths, including matching persisted projections, restart recovery, scoped denials, bounded wait/notify/cancel/stop races, and stable negative outcomes (65/66/69/75/78, agent_scope_denied, and queue-full).

QA impact 2026-09-17 (clarify-keepalive tasks 01–03): omitted/`0s` `tools.clarify.timeout` is now
unbounded by default and a pending clarification emits `_compozy/clarify_ping` keepalive on a 30s
cadence, so the prior `pass` no longer describes this surface. Reset to `untested`; historical
evidence above is preserved. Task 05 owns the cross-surface walk. No web rows: zero-deadline
rendering is owned by `.compozy/tasks/clarify-timeout`. E2E-001/E2E-002 (see
`.compozy/tasks/clarify-keepalive/_tests.md`) are referenced as live-walk journeys for that
execution, not as automated-test claims.

Outstanding-walk closure 2026-09-18 (docs/qa/reports/2026-09-17-clarify-keepalive.md → Outstanding
Walk Closure): the two legs the 2026-09-17 run named outstanding are now walked. Extension-host
inheritance: `sdk/examples/clarify-tool` installed active in an isolated lab (build 7f5084e20
worktree); operator-surface `tool invoke ext__clarify_tool__ask` produced the exact live pending
projection (`deadline: null`, normalized question/choices, `agent_name attention-agent`), and a
subprocess-stage `tools/call` → host `clarify/ask` → broker-shaped answer resolved the blocked call
to `{"choice":0,"text":"","fallback":false}`; `TestReferenceExtensionsEndToEnd` green as public
corroboration. Live multi-surface race: HTTP answer + CLI `--choice 1` + CLI `--text` + CLI
`session stop` fired concurrently against one live pending request — every loser observed the
deterministic `already-resolved` receipt, no second terminal event, no resurrection after stop.
`qa_status` returns to `pass`. Remaining follow-up (real-provider idle-limit read) stays in the
report's Human Verifications list.

Unbounded-wait and keepalive evidence expectations (all cite timestamp, exact command, observed output):

- An unbounded pending projection carries `"deadline": null` (never epoch/1970, never a fabricated
  countdown); the wait passes the 60s mark with `_compozy/clarify_ping` notifications observed every
  30s (`seq` from 1, daemon debug logs keyed by session/request ID), and a late `--choice` answer
  returns the exact answer (`fallback: false`), never the sentinel.
- A finite-policy run with no answer produces the fallback sentinel with `timed_out`; an invalid
  policy value fails with the exact `tools.clarify.timeout` error while the last valid policy stays.
- Answer/cancel/stop races resolve exactly once with deterministic loser errors; a second
  same-session ask conflicts naming the live request; extension-asked questions share the same wait
  and ping with no separate vocabulary; pings never cross sessions.

QA impact 2026-10-30 (#1045, web only): the composer clarification dock keeps the question's line
breaks, is bounded to half the viewport with the question scrolling inside, and has a head chevron
(`aria-expanded`, "Collapse question"/"Expand question") that collapses it to the question's first
line plus count/deadline. Every pending question docks expanded; a collapse lasts until that
question resolves; digit keys 1–9 still answer while collapsed. Below a 28rem dock width the
count/deadline move under the question. Terminal receipts wrap and keep the question's line breaks.
Walk additions: ask a multi-line question (blank lines, `- ` bullets, 15+ lines) on desktop and a
390px-wide viewport; confirm line breaks in the dock and receipt, the 50% height bound with the
choices still visible, collapse/expand, a digit-key answer while collapsed, and that the next
queued question opens expanded. Verified 2026-10-30: `web/e2e/__tests__/session-clarify.spec.ts`
(real daemon + hosted MCP `compozy__clarify` with a multi-line question) passed locally, with dock
and receipt screenshots at 1280×720 and 390×844 in the PR; Storybook geometry probes measured the
dock at exactly 50% of an 800px and 844px viewport with the question scrolling and choices visible.

QA impact 2026-11-10 (provider elicitation): a provider `question`/`AskUserQuestion`/
`request_user_input` over ACP `elicitation/create` now reaches the same clarification dock,
pending projection, and answer surfaces as `compozy__clarify`. Only `user` and `coordinator`
sessions ask; `system` (automation, Loop), `spawned`, and `triage` sessions decline
immediately instead of waiting. A form with a multiselect field, a numeric/boolean field, more
than four choices, or URL mode is declined. Automated evidence: `internal/acp/elicitation_test.go`
(form mapping, decline, timeout, turn cancel, foreign session, wire envelope) and
`internal/session/elicitation_test.go` (headless refusal, scope, canceled turn).
Outstanding walk: answer a real opencode `question` from the dock, and confirm a system session
declines without a pending interaction.

QA impact 2026-11-26 (#2023). ACP elicitation and Antigravity interaction questions follow the
clarification timeout and the active turn's lifetime. The ACP suite covers unbounded waits and
cooperative turn cancellation with the provider request still open. Walk the OpenCode and
Antigravity question paths past five minutes with an unbounded policy. Answer one question, cancel
another question's turn, and confirm both clear the pending card with the matching outcome while
the runtime stays available after a cooperative cancel.

QA impact 2026-11-18 (#1821): while a clarification is pending, a steer or queue send from the
main session composer answers that question as free text through the existing answer endpoint, so
the turn resumes at once instead of waiting for the timeout. The composer placeholder says so. A
send that races a settled question answers the next pending one, or goes out as the original steer
or queue when none waits. A send with files is refused with its draft kept. A provider select
question without a custom-text field refuses text (HTTP 400) and stays answerable by choice, and
the composer keeps the draft with that reason. A lost acknowledgment is checked against the live
pending list and is never re-sent as a prompt. A stopping session and interrupt keep their
behavior. Automated evidence:
`web/src/systems/session/hooks/__tests__/use-session-clarifications.test.tsx`,
`internal/daemon/clarify_bridge_test.go` (choices-only refusal) and
`internal/acp/elicitation_test.go` (choices-only flag).

Walked 2026-11-18 (#1821, PR #1835 at `e9bcd2d5`) in an isolated Playwright lab: worktree daemon
build, temporary home, acpmock agent, `compozy__clarify` called through the hosted MCP client.
Results, all pass:

- A bounded question ("Which environment should deploy first?", Staging/Production) is docked, the
  session shows `waiting-for-input`, and the composer placeholder reads "Type here to answer the
  agent's question".
- A typed composer reply sent with Enter (steer mode) POSTs the answer endpoint (200). The blocked
  tool call returns `{text: "Production, after a one-hour canary", choice: null}` about 20 ms after
  the send, the dock clears, the receipt shows the typed text, the session is `running` again and
  the prompt queue stays empty.
- With a free-text question pending, a reply carrying a file is refused before any request:
  "Not sent — an answer to the agent's question can't carry files. Remove them to answer." The text
  and the file tile stay in the composer and the question stays docked.

Not walked: queue mode, which goes through the same wrapper and is covered by the hook suite. Also
not walked: the ACP select elicitation without a custom field, which acpmock cannot raise; the
broker suite covers its choice-only refusal.

QA impact 2026-11-26 (#1992): answer a hosted `compozy__clarify` card after its issuing turn
finishes naturally. The card remains answerable while pending. The answer starts a new turn in the
same session and includes the question and selected answer. Repeat the answer to confirm the original
choice wins and only one continuation is queued. Answer another question before its turn ends and
confirm the tool receives its answer and the prompt queue stays empty.

Automated coverage is in `TestDaemonE2EAttentionTruthJourneys` (hosted MCP, HTTP, and the next
ACP turn). A later turn holds the continuation in the queue. When that queue is full, HTTP 503
keeps the card pending and the same answer succeeds after capacity is freed.
`TestInteractionResolutionCouplesQueueAndIsIdempotent` checks atomic SQLite resolution,
queue-full rollback, and a duplicate answer. The canonical SQLite transaction suite also checks
that a finite deadline expires a late clarification before a continuation can be queued.
The session lifecycle suite also checks that an answer queues while its issuing run is retiring,
before the session returns to idle.

The provider-specific 30-second return in the original report remains a Codex retest. The
daemon's 30-second keepalive interval does not expire the card. If the provider stops waiting for
the tool before the daemon settles the issuing run, an answer in that interval still takes the tool
result path. The daemon has no acknowledgment of whether the provider used that result.

QA impact 2026-12-01 — clarify-text: verify the pending GET always includes a boolean
`choices_only`, and answer a question with choices using custom text when false. Verify a
choices-only provider rejects text, and durable clarification events do not expose the field.
Integration QA owns this walk.

QA impact 2026-12-09 (clarification multi-select): an ACP `items.anyOf` array now renders as a
multi-select question, marks choices with `aria-pressed`, and confirms through an explicit
"Send answer" button; digits toggle instead of submitting. The provider receives the marked
consts in its declared order and an optional `_custom` text. A mixed form drops unrenderable
fields instead of declining, and more than 8 provider options truncate to the first 8 with a
visible warning. Answer a real provider `question` with `multiple: true` in both the operator
surface and the CLI (`--choices`), confirm the pending projection carries
`multiple`/`truncated_choices`, and verify a generic array or numeric-only form still declines with
the named `_meta` cause. Reset to `untested`; automated evidence lives in
`internal/acp/elicitation_test.go`, `internal/tools/clarify_test.go`,
`internal/daemon/clarify_bridge_test.go`, `internal/api/core/clarify_test.go`, and the Web
questionnaire suite.

QA impact 2026-12-10 (clarification multi-select review): the operator surface enables "Send answer"
for custom text alone on a multiple question that allows free text, and a restart-orphaned answer
keeps its free-text note. A competing answer to the same request returns the winning set and note
instead of collapsing one marked option into `choice`. Walk a custom-only multi-select answer and a
duplicate orphan answer with a note; selection state is covered by the questionnaire store suite.

QA impact 2026-12-15 (clarification multi-select durable-answer corrections): a Codex `user_note`
companion whose parent field cannot render is released as its own free-text question instead of
vanishing with its parent, and the release pass runs after the render pass, so a companion whose
key sorts before its parent is released too. An async elicitation that resumes after a transport
failure restates the marked choice set — the provider values in the provider's declared order plus
the trimmed companion note — so the operator's selection survives the recovery. The winning
answer's free-text companion has its own 2048-byte limit (the structured winner's limit, not the
240-byte display limit) and is redacted before it reaches persistence, so a credential typed into
an answer never lands in the database in plain text. The durable payload budget is an encoded
budget: a choice label is bounded by its JSON-encoded size, a question accepted without room for
its answer is shortened so it keeps that room, and the answer's own overhead is reserved before the
companion is sized. Walk a multi-select answer whose free-text note is long enough to be trimmed,
confirm the stored note carries exactly one truncation marker and never reads as a complete copy,
answer a question with eight options whose labels contain escapable characters, and confirm the
question reaches the operator instead of failing at the durable create. Automated evidence lives in
`internal/store/session_attention_answer_test.go`,
`internal/store/globaldb/global_db_session_index_test.go`,
`internal/acp/elicitation_companion_test.go` and
`internal/acp/async_clarify_answer_text_test.go`. The scenario stays `untested`: no browser walk
ran in this round, and the E2E and integration lanes were skipped, so the multi-select path was
not exercised against a real provider.

Observation 2026-12-15 (out of scope, not a defect of this delivery): the native
`compozy__session_clarify_answer` tool still answers with one `choice` or one `text`
(`internal/daemon/native_tool_session_orchestration_input.go` and
`internal/tools/builtin/sessions_orchestration.go`); it cannot answer a multi-select question with a
marked set. The multi-select answer path reaches the operator through the Web questionnaire, the
HTTP/UDS answer endpoint, the CLI `--choices` flag and the extension `clarify/ask` surface. Widening the
native orchestration tool is a separate surface and stays out of this SPEC's scope.

Reconciliation 2026-12-15 (merge state resolved, not a defect): `origin/main` advanced during this
round with `475b37a44` (#2302, "pause for required decisions and collect session questionnaires"),
which reworked the same clarification surfaces, and then with `20a10be96` (#2305, the Swarm wake
delivery). This branch was reconciled with both by merging `origin/main` and resolving the
conflicting paths by hand, so both intents survive: the questionnaire of #2302 (ordered `questions`
batches, `mode`, `description`, `recommended`, `choice_descriptions`, explicit cancellation) and
the multi-select of #2238 (`multiple`, `choice_indices`, `truncated_choices`). #2305 touched only
the Swarm surfaces and this file; its own change-impact entry coexists with this one.

Scope the reconciliation changed (operator observation, not a defect):

- **The multi-select lost its own surface.** #2302 replaced the clarification dock, its hook and its
  stories with a questionnaire dock and Questions panel, and the survey's choice cap returned to 4.
  The multi-select now rides the questionnaire instead of the dock: a questionnaire question carries
  `multiple`, and the operator marks a set of choices in the dock or the panel.
- **The three corrections that lived in the deleted dock were ported to the questionnaire.** The
  per-instance truncation-notice id (a shared id pointed one question at another question's option
  count), the singular wording for exactly one omitted option ("1 more option wasn't shown."), and
  the marked-set selection with its optional free-text companion. Their automated evidence moved
  with them to `web/src/systems/session/components/__tests__/session-questionnaire.test.tsx`.
- **One correction kept its object.** The companion-of-note release — a Codex `user_note` companion
  whose parent field cannot render is released as its own free-text question — is ACP-side, not
  dock-side, and still lives in `internal/acp/elicitation_companion.go`. It needed no port.
- **The choice cap stays at 8.** #2302 lowered the survey cap to 4; this change's own contract is
  the raised cap, so the reconciled tool schema accepts 8 choices and reports `truncated_choices`
  above it.

Walk a provider `items.anyOf` multi-select through the questionnaire dock: mark two choices, confirm
the pending projection carries `multiple`/`truncated_choices`, send the set with its optional note,
and confirm the provider receives the marked consts in its declared order.

Reconciliation review 2026-12-15 (multi-select answer surfaces): three answer surfaces carried a
defect that the reconciliation review surfaced, and each is now covered by an automated check.

- **The answer contract carries an array.** `choice_indices` is advertised as a required array on
  the native tool output, the answer endpoint and the SDKs. A pending, canceled or batched answer
  carries no marked set, so the field must still be `[]` and never `null`. Read the raw payload of a
  pending and a canceled answer and confirm `choice_indices` is an empty array in both, and that a
  marked answer still carries its indices.
- **The CLI accepts a marked set in a questionnaire.** `--answers '[{"choice_indices":[0,2]}]'`
  reaches the daemon, and a choices-only multi-select question can only be answered that way.
  Confirm the marked set arrives at the daemon, that `--answers '[{"choice_indices":[0,2],"text":"and
  more"}]'` carries the note beside the set, and that `--cancel --choices 1,3` and `--answers ... --
  choices 1` are both refused as mixed answer forms instead of canceling or ignoring the set.
- **The receipt shows the note.** A resolved single-question multi-select answer whose note arrived
  through the CLI or the API shows the marked labels *and* the note. A competing answer to the same
  request returns the winning set and its note.

Durable-mirror review 2026-12-15 (the operator's note never vanishes from the mirror): the durable
`answer_text` mirror dropped the operator's free-text companion silently when the last bytes of
the durable budget could not hold the truncation marker. The note did not reach the operator — the
canonical answer and the stored resolution still carried it — but the durable mirror read like the
operator had never written a note, which is exactly what the marker exists to prevent. The mirror
now keeps the room for the answer's own representation before the companion's body is sized.

- **A shortened note carries the marker.** Read the stored payload of a resolved clarification whose
  question fills the durable budget and confirm the stored note ends with exactly one truncation
  marker. A shortened copy must never read as a complete one.
- **A dropped note is recorded, not absent.** A question whose shape leaves no room for the note
  nor for the marker stores `answer_text_truncated`, and the session's stored winner reports the
  same marker. Confirm the reader can tell a dropped note from a note the operator never gave.
- **A note the operator never gave records nothing.** A clarification answered with a choice alone
  stores no companion and no loss record.
- **A questionnaire keeps the room for its answer.** A questionnaire's labels live inside its items,
  so the create-time fit could not shorten them and the question was accepted with no room for its
  answer. Confirm a questionnaire whose items fill the durable budget still keeps its marked set and
  its note at commit.

Automated evidence: `internal/store/session_attention_answer_truncation_test.go` covers the exact
budget band (the companion's budget between zero and the marker's own size), the payload at the
limit, the recorded loss, the note the operator never gave, and the questionnaire fit; the
durable mirror's own contracts (the multibyte truncation, the single marker, the encoded choice
bound and the reserved answer room) keep their own suites in
`internal/store/session_attention_answer_test.go`. The scenario stays `untested`: no browser walk
is claimed.

Durable-mirror review 2026-12-15, second round (N2 — the canonical answer also has to fit): the
canonical answer — `payload.answer.text` and every questionnaire item's
`payload.answer.answers[].text` — was stored with no bound, so it became the payload's irreducible
floor. Past ~524 KB the fit had nothing left to shorten and the loss record had no room either:
the mirror came back with neither `answer_text` nor `answer_text_truncated`, and the note
vanished from the mirror a second time, silently. The canonical answer now gives up its room like
every other text, and every shortened copy carries the truncation marker.

- **A shortened canonical note carries the marker.** Resolve a clarification whose canonical
  answer is larger than the whole durable budget and read the stored payload. Confirm the stored
  canonical note ends with exactly one truncation marker, and that the stored payload stays inside
  the durable limit.
- **The mirror never comes back with neither note nor marker.** Sweep the canonical answer's own
  size across the durable budget — not the payload's shape — and confirm every size leaves the
  mirror readable: the note survives whole, survives with the marker, or its loss is recorded.
  A silent drop is the defect this closes.
- **A questionnaire's item note follows the same rule.** Confirm a questionnaire whose item notes
  exceed the durable budget keeps its item count and its marked set, and that each shortened item
  note carries the marker.
- **The structured winner is never touched.** Confirm the marked set keeps its meaning after the
  canonical note is shortened: the choice and the marked indices are unchanged.

Automated evidence: `internal/store/session_attention_canonical_answer_test.go` covers the
canonical answer at and beyond the durable budget, the questionnaire item note, the marked set's
survival, the sweep across the budget and the stored JSON the reader sees. The scenario stays
`untested`: no browser walk is claimed.

QA impact 2026-12-10 (#2170, PR #2220) — Codex async `request_user_input_async` after its
issuing turn ends. The card stays answerable once the original turn has finished; answering it
makes codex-acp start a continuation turn inside its app-server on the same ACP session. Walk
the real Codex provider and verify all three legs:

- The adapter-started continuation reaches the transcript: its assistant messages, tool calls,
  and terminal `Done` are persisted under the resumed turn (not dropped as events with no active
  sink), and the session returns to idle exactly once.
- The continuation can use hosted MCP tools: the synthetic resume run carries a real run id and
  generation, so `BindRun` succeeds and hosted tools do not fail with `hosted_mcp_run_required`.
- The continuation finishes cleanly: the external-turn boundary emits the terminal event and the
  sink/run are released; answering a second async card afterwards attaches a fresh turn and the
  prompt queue drains with no duplicate sinks or leaked forwarders.

Also exercise the timing split: answer while the issuing `session/prompt` RPC is still live
(the answer joins that turn via `turn/steer`, no second sink), and answer inside the post-RPC
draining window (`finishing`/quiescence before the synthetic `Done` and sink detach) — the latter
must wait for slot teardown and attach the external resume turn rather than steer into the
detaching sink. Automated evidence: `internal/session/async_clarify_resume_test.go` (live-skip,
closed/finishing attach, slow-teardown wait with the past-deadline mutation window, rollback
kick) and `internal/acp/external_turn_test.go` (`ActivePromptState` reports a `finishing` sink as
terminal), plus the boundary idle/startup and invalid-status tests. Real-provider Codex walk
remains a Human Verification item; the local evidence is headless fakes and narrow package tests.

In a narrow pane, focus an expanded multi-line question, scroll its full text with the keyboard, and confirm the queue position, timeout and answers are reachable. Collapse and reopen before answering.

## User-scope sessions

1. Start a session in the User scope (no project). Ask a blocking `compozy__clarify` question with
   choices. Check that the question card appears, the session shows **Waiting for you**, and
   `GET /api/workspaces/@user/sessions/:session_id/clarifications` lists exactly that request.
2. Answer from the Web card. Verify the tool call resumes with the chosen answer and the transcript
   keeps one resolved receipt after reload.
3. Repeat with a nonblocking question during a live run. Verify the early pending result, then answer
   through `compozy session clarify answer` and confirm one follow-up turn.
4. Try to list or answer the User-scope request through a project route
   (`/api/workspaces/<project>/sessions/:session_id/...`), and a project session's request through
   `@user`. Both return not found and leave the request pending.

Automated evidence: `internal/daemon/clarify_bridge_test.go` (User-scope ask/list/answer, nonblocking
continuation and cross-scope rejection), `internal/api/core/clarify_test.go` (`@user` routes and
cross-scope 404s) and `internal/tools/clarify_test.go` (event validation accepts the User scope).

## Async Codex answers at the end of a turn

1. Answer an asynchronous question while its prompt still runs. Check that the answer uses the current run.
2. Repeat with the original prompt ending before the adapter applies the answer.
3. Check the first text chunk and a hosted tool call on the new turn. Check that each occurs once.
4. Submit another prompt while the new output waits for the old run to end. Check that the resumed run goes first.
5. Submit two answers before the original sink closes. Verify that recovery retains the latest answer and all admitted text.
6. Exceed the staging limit. Verify one terminal transport error after all admitted text, including when the first update exceeds the limit.
7. Wait for idle. Confirm that the session releases the run and admits the next prompt.
8. Start a user prompt as late output arrives. Only the winning turn receives its own messages.
9. End the resumed run during replay. Verify that its tools, usage and overflow error never reach the next prompt.
10. Fail the original prompt after the adapter advertises new commands. Check that the commands persist once without a new run.
11. Fail the resumed sink before it opens. Confirm that the catalog reports the released session.
12. Let an unused answer expire at the configured startup timeout. Late activity must not create a run.
13. End the resumed turn while it reports commands and configuration. Verify that the session retains the latest values.
14. Send text as the resumed turn takes control. Confirm that the transcript contains one copy with the correct turn ID.
15. Let a new triage prompt start before the adapter reports an unsupported mode. Verify that the new prompt stops.
16. Delay the original prompt's cleanup. Call `compozy__terminal_list` after the adapter reports a new active turn.
17. Confirm that the call waits for the resumed run. Check that a live steering request keeps the original run.
18. Repeat with a revoked bind, a canceled request and a replacement run. Verify that no terminal operation starts.
19. Cancel the successor after replay. Check both run IDs. Neither can start a terminal operation.
20. Pause translation, detach the sink and send a newer command set. Verify arrival order and the latest snapshot.
21. Replace the prompt during retirement. Verify that the previous mode cannot replace the new selection.
22. Fill the resume queue. Send command snapshots at the limit and after saturation. Verify the final snapshot and the ingest failure.
23. Exit during attachment. Retain command and configuration changes. Verify that the retired turn emits no text.
24. Buffer a configuration update. Apply a newer control response. Verify the resumed event preserves the newer selection.
25. Announce a hosted tool before attachment. Cancel the handoff. Verify that the approval retains the tool identity.
26. Pause replay after the idle signal. Verify that accepted output precedes completion and a full queue reports failure.
27. Exit the process during the pause. Verify the sink closes without waiting for replay.
28. Switch prompts while a hosted tool announcement is in progress. Keep the approval identity and exclude the old event.
29. Finish decoding after the transfer. Only its live successor can receive the event.
30. Finish decoding during process exit. Confirm that retired commands persist and the old text stays out of the transcript.
31. Send 1,500 user echoes before the original prompt returns. Check the resumed text, tool ownership and next prompt.
32. Block replay after activity for the two-minute attachment budget. Expect a timeout and verify the next prompt works.
33. Move through the offered answers with Tab and with the arrow keys. Each answer in focus shows the
    2px focus ring on its full outline, in the card and in the panel, in both themes.

## Forms of MCP servers

QA impact 2026-12-24. The questions of Claude and Codex show the description of each option. The
form of an MCP server shows its message, asks for an approval when it has no fields, and renders
boolean and plain enum fields. A form that no operator answered returns `cancel` to the server, not
`decline`. Automated evidence: `internal/acp/elicitation_test.go`. Not walked with a real provider.

1. Ask Claude for a choice between three options with a description each. Check that each choice shows its description.
2. Connect an MCP server that sends a form without fields. Check that the question is the message, with "Accept" and "Decline".
3. Accept once and decline once. The server must receive `accept` and then `decline`.
4. Send a form with a boolean field, an enum field and a message. Check that the message is above the first question.
5. Check that the server receives a JSON boolean and the enum value, not the label.
6. Send a form with a required number field. No question appears, the server receives `cancel`, and the daemon log has one `elicitation.declined` warning with the field names.
7. Let a form reach the clarification timeout. The server must receive `cancel` with the reason `timeout`.
