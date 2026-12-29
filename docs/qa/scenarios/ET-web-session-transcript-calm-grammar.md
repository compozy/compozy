---
id: ET-web-session-transcript-calm-grammar
area: ET
title: Session transcript renders the calm-surface grammar
persona: Théo
journey: J-14
expected: One or multiple live tool rows appear above a calm completed-tools summary. Settled turns fold once; interrupted turns remain open with a truthful stop cause. Absorbed failures keep the group neutral and expose the individual failed row. Find searches the full retained projection, opens the exact field/fold, preserves focus through live updates and archive invalidation, and downloads complete payloads; the message trail supports previews and deliberate jumps.
entry_points: web session window transcript; session transcript REST + SSE
qa_status: untested
bug_ids: BUG-20260906-injected-guidance-missing-history
fix_status: pending
retest_status: pending
fix_commits:
evidence: docs/qa/reports/2026-09-06-sessions-stability.md
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-session-message-reload, ET-tool-result-artifact-recovery, ET-web-session-thread-full-bleed
---

## Live tools after an incoming message

1. Fill the transcript past the viewport and follow the end. Have a peer session send a
   message. Let the receiver complete two reads, pause, then start another read in the same run.
2. Compare the incoming card and the completed group across the pause and the next call.
   Their top edges should stay still within one CSS pixel. The pause has no running label.
   Only the latest active tool group keeps room for the next call. Stop the turn and check
   that the space and running label disappear. If the daemon forcibly closes the session,
   the unfinished call should show as stopped even when the stop has its own turn ID.
   Check that a crash reads as a failure and a timeout does not say you stopped the turn.
   Repeat with a text reply and with a mid-turn steer.
3. Scroll up to read earlier messages. Have a peer and Swarm send updates while tools run.
   The viewport should stay put and Jump to latest should remain available. Repeat just inside
   the 40 px band after an upward gesture. Send an operator prompt to resume following.
4. Deliver three consecutive messages from the same peer. Each arrival should replace
   the latest card without an empty interval or a duplicate. Expand the group and check
   that all three messages are in order.
5. While reading history, open a native subagent whose invocation is on an older page.
   As the drawer loads pages, the same message should stay at the same viewport offset.
   If a page arrives after sending a prompt, the new turn should stay anchored to that prompt.

## Native approvals in tool groups

1. Run two commands and two file reads in one turn. Interleave native approval receipts with
   provider call IDs that differ from the approval IDs. Leave a fifth call running.
2. Confirm one summary counts two commands and two reads. Only the running call sits below it.
3. Expand the group. Both approvals should appear once in arrival order. Collapse it and let
   the turn finish with a text answer. Reopen the turn and locate each receipt with Find.
4. Repeat across a reply and a supervised terminal block. Each must still separate the runs.
   Finish a call with empty output after the terminal. Its status stays neutral while the
   turn streams and changes to success when the turn ends.
5. Start a read and let an unmatched native approval arrive while the read runs. Confirm
   that the approval follows the read before and after it finishes. Repeat with a second
   read starting after the approval. Expand the group and confirm the approval stays
   between the two reads whichever finishes first. The group counts two calls.

The `NativeApprovals` and `NativeApprovalsExpanded` Storybook captures cover steps 1 and 2
and the expanded list in step 3. The live provider and Find walk remains unverified.

## Message trail across senders

1. Open a wide session with the message trail enabled. Send a prompt, confirm a component
   action, receive a peer message (`origin.kind = "session"`) and trigger a Swarm notice
   (`origin.kind = "extension"`). Paste the notice text as a new operator prompt. Compare
   the ticks in order with the retained transcript outline.
2. Confirm that the peer message, Swarm notice, and synthetic wakes (`monitor`,
   `session_reply`, `subagent`, `child_settled`) are excluded from the outline and rail,
   while the direct operator prompts and confirmed component action appear in order with
   operator-only ordinals and totals (`N of M`). Pasting the notice text as an operator
   prompt creates an operator tick while the original notice stays excluded.
3. Hover each tick, then use Tab and the arrow keys to verify previews, accessible names,
   and jumps across reloaded unloaded history. Repeat in a session containing only peer,
   extension, and synthetic messages (fewer than two operator messages): the trail stays
   hidden.

## Images of a tool output

1. Ask an agent to read a PNG file and to call an MCP tool that returns two images. In the network
   panel, open the transcript page and the stream. Neither has base64 image data. Each tool output
   has `tool_images` with a type, a size and a digest.
2. Each tool row shows thumbnails of one size below the closed row. The page does not move while
   they load. A thumbnail outside the viewport makes no request until you scroll near it.
3. Open a thumbnail with the mouse and with Enter. The image viewer shows the full image. Escape
   closes it and returns focus to the thumbnail.
4. Reload the page. The browser reads the images from its cache.
5. Return a file that the browser cannot decode, such as HEIC. The row shows a notice with the type,
   the size and Retry, and the other images stay visible. Expand the row. It does not print the
   image blocks as JSON.
6. Save a browser screenshot. The row shows the stored page image only once.
7. Repeat steps 2 and 3 in a User session, in inherited conversation, and in a session on a second
   computer. Read an image address with a session of another profile. The daemon refuses it.
8. Read `GET …/transcript` without `tool_images`. The output still has the image bytes.

## Messaging tool transitions

Watch a send whose target becomes available during streaming. The fallback tool row gives way
to one sent card as soon as the typed part identifies the target. Expand an unprojected send,
delegation, status and cancellation. Verify their target or task, delivery state, result or
error and the underlying details. A cancellation request alone must not claim cancellation.
Check nested sends stay inside the native subagent and the settled transcript keeps separate
turns with identical prose after reload.

2026-08-20 retry: skipped by explicit user instruction. No real-provider transcript was created or inspected.

story: As a person supervising agent work I read a calm, text-first transcript where settled work collapses to semantic summaries and only failures and the live tail demand attention.

QA impact 2026-12-24: the images of a tool output now show below its row, and transcript pages carry
references in place of their bytes. The section "Images of a tool output" is not walked yet.

QA pass 2026-10-18 (issue #791, targeted): a real isolated Claude Goal reproduced
one-row-per-call rendering. Goal-attributed hidden receipts and usage now preserve
one `Ran 4 commands` disclosure; clicking it reveals all four original calls while
the next running call remains separate. Ordinary prompt grouping is the canary;
860 px settlement was also inspected. This does not revalidate the other historical
navigation, failure, or typography journeys in this scenario. Evidence and limits:
[issue #791 report](../reports/2026-10-18-issue-791-claude-tool-grouping.md).

errors:

inventory: Needs QA — introduced by the session transcript redesign (calm-surface vocabulary, 2026-07-29).

QA impact 2026-08-03: reset for calm busy-input feedback and the single active-turn working row.

QA impact 2026-08-20: reset by the normie-friendly UI foundation pass. The calm one-line runtime
markers this file asserts changed rendering — `runtime-activity-notice.tsx` meta and the marker kind
string moved from `font-mono` to sans with `tabular-nums`, and the same de-mono pass hit
`chat-message-bubble.tsx`'s system role and `marker.tsx`. The thread's own empty and error copy also
changed: "Start a conversation. The assistant thread replays persisted history and continues live
over the daemon stream." → "Start the conversation. Everything you and the agent do here is saved.",
and "Transcript unavailable" → "Couldn't load this conversation".

QA impact 2026-09-28: reset by the session normie pass. Transcript markers no longer print raw kinds
(`transcript_marker.*`, failure kinds, history-reset generations); they ride on `data-marker-kind`,
`data-failure-kind`, and `data-reset-generation`. The empty thread now reads "Send {agent} a message
to get started."; the error, starting, startup-failure, and sync-failed panes are `Empty` states
("Couldn't load this conversation" + Try again, "Getting {agent} ready…", "{agent} couldn't start" +
Check agent settings). The working row no longer repeats the running tool, and a stop/failure the
turn fold already names adds no second status line.

The calm grammar itself — summary collapse, the last-4 live tail, failures staying individually
visible, "Worked for Ns" as the only border, interrupted turns never folding — is unchanged by the
pass. What needs the walk is whether the transcript still reads as calm now that the system lines are
sans: the pass's premise is that the front door stopped reading like syslog, and the failure mode to
watch for is the opposite one, where de-mono'd meta stops being distinguishable from real content.
The 24px tool rows should be intact — transcript geometry was explicitly excluded from the type lift.

QA pass 2026-08-03: lifecycle markers stayed durable but invisible as warning noise; expected cancellation no longer projected provider failure; active turns rendered exactly one working row above the composer.

QA impact 2026-08-03 (CodeRabbit remediation): reset after a live steer/interrupt walk exposed the singular `transcript_marker.prompt_cancel` as duplicate warning noise.

QA pass 2026-08-03 (CodeRabbit remediation): after the canonical lifecycle filter fix, a fresh load rendered no prompt-cancel warning while preserving the settled replacement conversation and one active-turn Working row.

QA blocked 2026-08-25 (ENG-135): the isolated web shell reached setup, but the transcript journey could not be seeded because `internal/demoseed/seed.go:79` references the unavailable `GlobalDB.ListPresets` method. Focused UI tests passed; real-user transcript verification remains pending until the daemon seed compiles.

QA impact 2026-09-06 (sessions-stability tasks07/08): final task10 owns the new
quiet transcript and long-history navigation walk. Find must search unloaded older
history, load its context, open the containing fold and preserve query focus while
new output streams. The full-history message trail must show one operator-message
tick (compressed beyond its threshold), preview the message and final reply, and
jump under user scroll ownership. Include no-matches, rewind-archive invalidation,
and return-to-bottom states. Backend search/outline parity and workspace denial pass
in memory/task_08.md of the owning spec; these checks do not verify browser behavior.
Historical evidence above remains scoped to the earlier grammar. New visual acceptance
is pending task10 and must follow the task07/task08 normative artboards.

QA 2026-09-06 integrated verdict: Selected new grammar and navigation branches passed: all task07/08 visual rows and substates, actual3,023-message history, unloaded Unicode input and all text/title/output/error/filename fields, exact nested landing, focus/trail/no-match/bottom ownership, full260-line browser download, and generation1→2 archive invalidation while Find remained focused. The report retains each repair/re-walk and the distinction between controlled runtime and deterministic visual fixtures.

QA impact 2026-09-10: the thinking indicator now re-arms an early timer callback until its existing flicker-guard deadline, preventing an indefinitely hidden pending state. The canonical thread-status timing tests and full conversation/runtime suites passed. Evidence and browser verification are owned by `docs/qa/reports/2026-09-10-release-integration-repair.md`.

## Bounded summaries (issue #598)

Use the sanitized `SessionsStability/Working/LongSummaries` story, then repeat the
relevant transcript flow against the isolated browser runtime. At 360, 860, and
1600 px, summaries stay on one line: tool/reasoning/live/activity/Goal text uses a
maximum 24 rem readable measure; headings use at most 20 rem. Smaller containers
shrink these bounds. Session sidebar and desktop tab bar tabs retain their existing tighter
constraints. Full message bodies and intentionally expanded content remain readable.

- Inspect a multiline heredoc, an unbroken path, Unicode graphemes, a provider title
  separate from tool identity, concurrent tools, and running/settled/error states.
- Confirm the Working row remains 22 px high, elapsed time and stop/composer controls
  stay visible, and no horizontal page overflow appears. Repeat at 200% zoom and
  with reduced motion; opening a summary popup must not shift the transcript.
- Use Tab and Enter to inspect live tool/activity details, Escape to return focus,
  and the tool/reasoning/Goal disclosure to inspect complete originals. Window head
  titles reveal their full label on pointer activation or Enter from keyboard focus.
  The action is named `Show full title: <title>` while the heading retains the title
  itself in both its accessible name and text content; it must remain
  distinguishable from a same-named dock navigation action. Selecting the window
  through the command palette must still find its original title.
- Copy a full tool payload and compare its title/input/output with the fixture.
  Find a unique tail omitted from a summary; the matching title/name/input body
  must open in both running and settled tools. Closing the reveal remains reader-owned.

Verification record: [issue #598 report](../reports/2026-09-10-session-summary-truncation.md).
Post-merge action naming, clipboard coverage, and final CI evidence:
[main remediation](../reports/2026-09-10-merged-pr-ci-review-remediation.md).


PR #635 review follow-up: an `error` event carrying only nonblank `text` must render the session
failure alert and preserve that original detail. An empty error stays hidden; an explicitly attributed
timeout/cancel stop stays non-failing unless it carries an independent failure/provider diagnostic.
The session library suite owns classification; the component suite owns alert/detail rendering.
Both cases failed before the production fix and passed afterwards. The existing daemon-served
session E2E owns the surrounding transcript integration; this is not a new live-provider failure trial.

QA impact 2026-09-17 (issue #653): full message bodies now render the prose heading ladder
(H1–H3 at 22 / 18 / 16 px over the 15 px body, H4 at body size in semibold, H5–H6 as a muted
13.5 px label tier), semibold emphasis, accent-strong links with a same-color underline, a 14 px
paragraph rhythm, and framed tables with a tinted header. The calm grammar itself — folding, the
live tail, Find, the message trail — is untouched; transcript row geometry is not part of the change.
Walk: read a long answer with headings, a table, nested lists, links, a blockquote, and a fenced
block at 360, 860, and 1600 px. A wide table must scroll inside its own frame, identifiers in cells
must not break mid-word, and no horizontal page overflow may appear.

QA 2026-09-17 (issue #653), Storybook only: `systems-session-components-messagemarkdown--long-answer`,
`--narrow-column`, and `--rich-content` were inspected with computed styles against `main`. At a
352 px column the table scrolled inside its frame (453 px of content) with no page overflow, and
`message_bodies` stayed on one line. Not walked: a live-runtime transcript in the web session window. The
frontmatter status is left as recorded because the last real-runtime walk predates this change.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

QA impact 2026-10-09 (session-transcript-ui): grouping, live-row, fold, and find semantics are unchanged; the presentation changed. Work-group headers show the dominant kind glyph, which hands its place to a chevron on hover or open (no trailing chevron, no grey check). Opened groups hang their steps off a curved rail. Tool rows read verb + mono object chip with copy and chevron on hover and no success glyph. The live row shimmers the verb beside the same chip. Group sentences count calls by the kind their rows show ("searched once"/"searched N times" replaces "searched N files"). The user message's actions surface on hover. Needs a fresh walk; no QA session ran.

QA impact 2026-10-10 (session-transcript-ui, second MonoCode pass): the settled-turn fold loses its bottom rule. Its clock glyph hands its place to a chevron on hover or open, and an opened fold sets its rows beside one spine with interim prose a step quieter than the answer. Group and fold sentences join their clauses with " · " ("Worked for 4m 12s · Ran 6 commands · Edited 2 files"), and a one-file clause names the file ("Read app.ts"); directory listings count as "Listed N directories". Live reasoning rests as one pulsing line of its latest paragraph and opens only on toggle or inside a disclosed group. Edit and Write rows open a diff card: path, a colored +a −d stat, aligned removed/added/context lines collapsed to 12 with "Show full diff". The error detail turns danger only when the failure ended the turn. Needs a fresh walk; no QA session ran.


QA impact 2026-10-09 (agent-collaboration tasks 03/05): the transcript gains three row shapes — the
left-aligned session message card on agent-sent user turns, the "Reply from" card on
`session_reply` wakes, and the "Sent to" card that replaces `compozy__session_prompt` tool rows
outside work groups and stays visible when a settled turn folds. Re-walk the fold and work-group
steps with a session message in the turn. Coverage for the new rows: `ET-web-session-message-card`.

QA impact 2026-10-18 (issues #800/#802): a long tool call that crosses a Goal turn now shows its
failure on the turn that started it, and the transcript still loads. One malformed part is dropped
and no longer hides the conversation behind "Couldn't load this conversation". A failing
transcript recovery now backs off 5s → 60s instead of refetching every 5s. Verified against the
real events of a session that had hit the error (9,797 events reprojected, client normalization
passes). Needs a fresh live walk.

QA walk 2026-10-19 (#835, scoped): an isolated source-built daemon and deterministic ACP fixture streamed an edit and four native reviewers. The changed-files summary stayed absent throughout child updates, appeared once after settlement, expanded to its file row, and persisted on reload. Live cards remained visible. Focused pass only; other steps and real-provider paths retain their previous status. Report: `docs/qa/reports/2026-10-19-issue-835-transcript-flicker.md`.

Review re-walk 2026-10-19 (#835): fresh-browser stopped history also retains the saved file summary after a one-time authoritative roster read, without interval polling. The live streaming scenario was repeated and passed. See the same scoped report.


## Parent turn liveness (issues #851–#852)

Use a real Claude parent and at least four asynchronous Compozy subagents. Keep
parent Write/Edit/Read/Bash work before delegation, during child work, and after
the last child settles. Observe both the sending composer and an independent
session window with a per-message MutationObserver. The daemon's active turn ID
keeps each parent segment inline between calls and across completion steers;
changed-file roll-ups wait for settlement. Record changed-file and fold state
transitions for every segment, including the pre/post-child windows. Require
zero duplicate-key and render-phase update warnings, no live delegation row once
its terminal receipt/card arrives, and no count reset when stopping a later turn.
Reload and compare the finished transcript. Current run and limits:
[issues 851–854 report](../reports/2026-10-19-issues-851-854.md).

## Steers delivered mid-call (issue #923)

The daemon projects a turn steered mid-call as several assistant messages: the
turn's first chunk, one marker message per delivered steer (landing between a
pending call and its result), and the turn's `-2` continuation. They must read
as one turn: the pieces keep the inline row rhythm, only the turn's last piece
opens the turn gap, and a steer marker whose row draws nothing (its identity is
bound to a loaded bubble, or an older marker of the same identity) mounts no
empty shell. Each distinct subagent wake keeps its own `message_id`; events
persisted before the fix carry `[REDACTED]` and render one steer row.

Walk: in a live parent turn, delegate subagents, let two finish while a
`compozy__subagent_status` call is pending, and watch the live turn, then
reload. Expect no blank band between the user bubble, the tool rows, the
"Steered" rows, and the turn's work summary; repeat with an operator steer
mid-call (its marker row draws nothing because the bubble's meta line owns it).

Verification 2026-10-23 (issue #923), Storybook + component suite only: the
sanitized projection of the reported session renders in
`SessionsStability/Working/SteeredWakesMidTool` and `…/SteeredWakesRedactedIdentity`
with a uniform rhythm (before: an empty 22 px shell and a turn gap after every
piece). Not walked: a live-runtime parent turn with real subagent wakes.

Long transcript, first live tool call (issue #1559): once a session holds more
than one transcript page (200 entries), every new live entry rolls one entry
across each loaded page boundary. The rows already on screen must stay the same
rendered rows: no re-render or re-measure of history, and the viewport stays
pinned to the end while following.

Walk: in a session with several hundred entries whose newest entry is an
inbound session-message card ("Reply requested"), let the turn start and run
its first tool call. Expect the live "Running …" row to appear under the card
in the same painted frame as the end pin, with every older row moving only by
the new row's height and keeping its rendered state; later tool calls of the
turn update the same row in place.

Verification 2026-11-12 (issue #1559): isolated lab daemon with acpmock agents
(~400 entries, a real `compozy__session_prompt` inbound card, a held running
tool) and a Storybook replay of a 1,200-entry real always-on transcript. After
the fix the appended entry no longer re-creates the loaded messages: history
row renders on that frame 15 → 1 and the 54–73 ms long task at the frame is
gone (Storybook replay); painted-frame traces show a single clean transition.
In the lab (~400 entries, a loaded machine) frame timing stayed noisy.
The reported visual jump was not reproduced in either environment before the
fix; see the PR for the measurements.

qa-impact: 2026-11-13 window-tabs-split S10. Per-pane deck tabs are retired; the bounded-summary note now names the desktop tab bar's tabs, whose titles still truncate inside their own tighter bound. Wording only; the summary bounds this scenario verifies are unchanged. Status unchanged.
### Narrow and keyboard review

At 320 and 720 CSS pixels, open a tool with a long name and preview. Confirm the
preview is announced with its trigger, the trigger points to the expanded body,
and touch users can see the available actions before tapping. Tab into a wide
Markdown table, a code block with a long caption and a diff. Scroll each without
moving the session sideways. Copy the code and confirm the caption is excluded.
With reduced motion enabled, check that running, typing and loading indicators
remain visible without spinning or bouncing.

In a 320px session, expand a tool group with a long read path, a mixed command result and a large payload. Check the filename, count and payload size, then focus the output, scroll with the keyboard and toggle Show all and Show less. Download must remain reachable. Inspect a failed artifact and a long activity detail. With reduced motion on, confirm the live label remains readable without spinning or pulsing.

Use the mock agent, because a provider can shorten a long output itself. Let a command print one line of 5,000,000 characters and open its tool row. The window stays responsive. The row shows a part of the line with "Showing the first 64 KB of 4.8 MB". Show more adds text and states the new size, and Download saves the complete output. Repeat with a command that also writes to stderr, with a read of a terminal, and with a tool that takes one very long parameter.

Copy the details of a closed tool row. The text contains the complete original input and output. Open the raw payload of the same row. A long payload shows its first part. Show all adds text, and Download saves the complete payload.

Render one short and one wide Markdown table. Tab past the short table into the wide one and scroll with the arrow keys. Widen the pane until both fit and check that neither adds a tab stop or a generic Table landmark. Narrow the pane again and check that a long composed tool name is readable before expansion, including on touch. In a right-to-left view, inspect a wrapped turn label and the copy button on code with and without a caption. Check both loading blocks and text lines with reduced motion. They must reserve space immediately, stay transparent through the loading delay and then appear without a fade or shimmer.

In a right-to-left pane, inspect the same source wrapped and horizontally scrollable. Confirm that the closing tag and semicolon remain in source order. Copy stays on the left, clear of the first character. Expand changed files and check a path containing an Arabic filename. Review opens the original path. Both totals and individual rows show the addition first, with each sign before its count.

Tab past code that fits, then narrow the pane or stream a longer line. Check keyboard scrolling in both directions as content grows. When the code fits again, only the copy action should take focus.

qa-impact: 2026-12-14 message trail operator filter. `GET .../transcript/outline` (and the right-edge message trail, `compozy session outline`, and `compozy__session_outline`) now excludes non-operator `user` messages — session-origin messages (`compozy__session_prompt`, swarm wakes, subagent/spawn initial prompts), extension-origin notices (`origin.kind = "extension"`), unknown origin kinds, and any synthetic-tagged rows — while retaining direct operator messages, explicit `operator`-origin prompts, and operator-confirmed `component`-origin card messages so tick ordinals and totals (`N of M`) count operator messages only. Status unchanged.

## Uniform vertical spacing across split agent messages

When an agent run spans multiple persisted assistant messages — across differing `turn_id` values such as `clarify:req-...` receipts, permissions, compactions, continuations, or always-on report messages — every visible agent-side row keeps one consistent inline rhythm (`7px` / `--spacing-transcript-inline-gap`) without blank bands or double-stacked margins:

1. **Dock-only pending interactions:** while a pending clarification or generic pending permission lives in the composer dock, its durable transcript message mounts no empty `assistant-message` shell and adds no phantom vertical gap between surrounding tool rows.
2. **Split agent messages and receipts:** a resolved clarification receipt (with its own `clarify:req-...` `turn_id`) and adjacent tool/thinking/prose messages join into one inline rhythm without re-adding top padding or a `18px` turn gap. Operator messages, synthetic wakes (`monitor`, `session_reply`, `subagent`, `child_settled`), and steer-receipt-only messages retain `18px` turn-gap boundaries.
3. **Folded away-digest reports:** when an away digest folds non-leading `session.report` messages so they render no body or indeterminate note, those folded report messages mount no empty `assistant-message` shell between the leading digest card and subsequent messages.
4. **Active running tail:** while the thread or active turn is running, the final agent-side message directly above `Working for ...` uses inline bottom spacing (`7px`) without extra top padding on the status rail; a completed steer-receipt-only message at the tail retains its `18px` turn gap.

Verification 2026-12-20, Storybook + component suite only: verified via `SessionThread` Storybook captures (`QuietTimelineLiveRow` in dark and light themes and `FoldedTurns` in dark theme at `1440×900`, showing uniform inline spacing and clean turn boundaries) and `web/src/components/assistant-ui/__tests__/session-thread.test.tsx` regression coverage for dock-only pending interactions, split `turn_id` receipts, folded away-digest reports, active running tails, and steer-receipt/wake/operator boundaries. Live-runtime walk remains pending; frontmatter `qa_status` stays unchanged.

## Markdown in an answer

1. Ask for a checklist with done and open tasks, with one long task that wraps and one nested task. A
   done task has a filled mark with a check and an open task has an empty mark. The mark takes the place
   of the bullet, and the lines of a wrapped task align. A task in a numbered list keeps its number. In a
   narrow window, a task that starts with a long file path keeps the path on the line of its mark.
2. A screen reader reads each mark as "Done" or "Not done" in the language of the app. A click does not
   change a mark. Reload and check that the state of each task is the same.
3. Ask for a one-line code block with a language and a longer one without a language. The space above and
   below the code is about the same, and a long line does not go under the copy button.
4. Repeat in light and dark themes, in a reasoning panel and in a Markdown file in Files.

QA impact 2026-12-24: this section is new and is not walked.

## Expanded and settled turns

1. Expand parallel calls during a run. Compare the rail and the labels after the calls settle.
2. Align the first text in tool, thought, status, receipt and marker rows. Repeat with reduced motion.
3. Stop a turn and force another to fail. Check the first line of each long status and the spacing below it.
4. Open a command with long output. Scroll the output. Keep Show all and Download visible.
5. Open a failed command. Read its diagnostic once. Check that the raw view still contains both original streams.
6. Expand an empty search. Check that one message describes the result.
7. Read and then write a two-line file with a final newline. Compare the contents, line count and changed file total.
8. Check that separators distinguish the duration from the runtime activity detail.
9. Compare waiting banners with one and two subagents. Check the icon alignment and the filled Stop control.

## Large tool results

1. Compare the closed rows and the changed files with the complete transcript.
2. Check that Find opens the matching field after its content arrives.
3. Follow [Load large tool results on demand](ET-transcript-tool-details-on-demand.md) for latency, retries and scope changes.
