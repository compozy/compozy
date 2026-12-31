---
id: ET-web-session-message-card
area: ET
title: Follow agent messages from a mark in the session transcript
persona: Bruno
journey: J-13-follow-a-live-run
expected: Each mark opens the correct exchange in the messages drawer while the transcript retains the conversation and every operator request.
entry_points: Web session window; messages drawer; queue strip; Find; global search; question dock and Questions panel
qa_status: partial
bug_ids: compozy/compozy#742; compozy/compozy#1097
fix_status: fixed
retest_status: pending
fix_commits: branch fix/issue-742-session-message-cards
evidence: docs/qa/reports/2026-12-30-agent-messages.md
last_report: docs/qa/reports/2026-12-30-agent-messages.md
overlaps: RT-session-message-origin; RT-session-message-reply; RT-session-message-reload; ET-web-session-transcript-calm-grammar; ET-web-subagent-card
---

## Open the messages drawer

Use sessions A and C as senders and B as the receiver. Start B with an operator prompt.
Repeat the walk in English and Brazilian Portuguese, in light and dark themes.
Capture the transcript and drawer at 390, 1396 and 2084 px after integration.

1. Open B before any messages arrive. Check for a continuous transcript with no empty mark.
2. Send three consecutive messages to B from A, C and A. Let B use a tool between messages without writing text.
3. Check for one mark at the first message, two faces in that order and **3 messages**.
   Focus each face. Check the session title and count. Expect two dots for A and one for C.
4. Press Enter on the number. Check that the drawer starts at A's first message and the mark indicates its open state.
   At desktop width, keep the transcript usable beside the drawer.
5. Check the title, visible time range and message order against the transcript records.
   Incoming messages appear on the left. B's messages appear on the right.
   Check the writer, verb, reader and time. Check each conversation divider for the writer, one line and time.
6. Press the number again. Check that the drawer closes and focus returns to the number.
7. Select C's face. Check that a ring identifies C's first message at this mark.
   Press Escape. Check that focus returns to C's face. Repeat after the mark leaves the virtual list.
   In that case, check that the composer receives focus.
8. Repeat with eight sessions, including two sessions of one agent. Expect six faces and **+2**.
   Distinguish identical faces by title. Send five messages from the same session. Check the four-dot limit.
9. At 390 px, open the drawer with the keyboard. It covers the transcript.
   Use the close button with the keyboard. Check focus and repeat with Escape.
10. Change the language with the drawer open. Check that the same message stays visible and authored text stays intact.
    Check **1 message**, **3 messages**, **1 mensagem** and **3 mensagens**. Check accessible names and the localized times.

## Keep the conversation visible

1. Start a new session with a message from A. Check that the opening task keeps its card.
   Let the receiver answer. The answer stays in the transcript. Neither item contributes to a mark.
2. Send another message. Open its mark. Scroll to the top. Check that the drawer shows the opening task first.
3. In a turn that an agent message starts, have the receiver call `compozy__clarify`.
   Check the question above the composer and in the Questions panel.
4. Select **See the talk** or **Ver a conversa** in each location. Check that the drawer highlights the first initiating message.
   Repeat with several initiating messages. Check that the question remains available to answer.
5. Repeat with an operator prompt and with an initiating message outside loaded history. Neither case offers the action.
6. Place operator input, agent text, a permission request, a report and an error between agent messages.
   Check that each stays visible and separates marks. Check automated extension notices and monitor, child and subagent wakes too.
7. Open a running side chat. Select a mark. Check that the messages drawer replaces the side chat.
   Reopen the side chat. Check that work continued and the messages drawer closed.
8. Repeat with a subagent. Check for one drawer at a time. Switch sessions and check that the messages drawer closes.
9. Check a side chat, a subagent transcript and the inherited conversation of a fork.
   Each transcript without a drawer keeps message cards. Check that none inherits the window's marks.
10. Open a session with a successor. Repeat with a session that moved to another computer.
    Check that each read-only window shows message cards and offers no messages drawer.

## Find a message

1. Put the search term beyond the preview of a long message behind a mark. Repeat it in visible transcript text.
2. Select the hidden result in Find. Check that the drawer expands the message and scrolls to the highlighted match.
   Check the corresponding mark. At desktop width, check that focus stays in Find.
   At 390 px, check that the sheet takes focus. Press Escape. Check that focus returns to Find.
   Navigate to the visible result. Check that the transcript reaches it and the earlier highlight disappears.
3. Repeat with an agent message in unloaded history. Check the sender's name in Find before you select the result.
   Check that the history loads before the drawer selects the message.
4. Open the same result from global search. Check the session, message and highlight.

## Navigate a long exchange

1. Open a mark in an earlier part of a long session. Select **Previous mark** and **Next mark**.
   Switch to Portuguese. Check **Marca anterior** and **Próxima marca**.
2. Load older messages from the drawer. Check that both views gain history and retain the visible message.
3. Stay above the end while a live message arrives. Check that both reading positions stay fixed.
   Repeat at the end. Check that the drawer follows the new message.
4. Repeat after a cold reload as in [Older history and live updates](RT-session-message-reload.md#older-history-and-live-updates).

## Agent reach (2026-12-28)

1. Send a message from a linked computer. Compare the sender title and computer in the queue, drawer and inspector.
2. Open the sender link. Verify the session and computer, including when the same session ID exists locally.
3. Repeat with a computer unknown to this client. Expect a name without a link.
4. Repeat with a device without a computer address. Expect the device name and the explanation that replies are unavailable.
5. Reload the receiver. Verify that the same message and attribution remain in the drawer.
6. Send a message to a linked computer. Rename that computer. Reload the sender.
   Check the original computer name in the drawer. Its link opens the same computer.
7. Send the same message ID to the same session ID on two computers. A reply from one computer marks only its own send.
8. Open a message from a profile that is not the active profile. Check the face against the sender’s profile.

No manual walk for this change. CI coverage: E2E web `session-messages.spec.ts` E2E-005 injects computer fields into the transcript. Go integration `TestDaemonComputerAgentMessage` covers the real sender.

## Receiver reply marker (#2390)

1. Send a watched question from A to B. Let B write a progress note before its final answer.
2. In B, check that only the answer shows **Sent to {title}**. Press Enter on the title to open A.
3. Queue watched questions from A and C for one turn in B. Check both links on the shared answer.
4. Include two questions from A. Check that A has one link.
5. Let B register a monitor. Check **Interim reply** on its answer. Let the monitor wake B.
6. Check the later answer for its own link without **Interim reply**. Reload and restart the daemon. Check both answers again.
7. Stop B after it writes an answer. Check the marker when the watch fires after the stop.
8. Check empty answers, failure summaries, dropped, expired and unknown outcomes. None can mark earlier text.
9. Open a transcript from an earlier release. Check that the original messages have no new markers.
10. Check both themes at 320 px and desktop width. Switch to Portuguese and check **Enviada para** and **Resposta parcial**.
11. Rename A after the request. Check that the stored marker uses the title from the original request.
12. Rewind B. Check that only retained answers keep their markers. Clear B and check that no old markers return.

Use **SessionThreadMessages / Sent Replies** for the interim and final visual states.

## Attribution and message identity

1. Open both sessions side by side. Send a multiline question, then have the recipient send a
   progress note with `in_reply_to` before the watched turn finishes.
   Check that the explicit answer links to the question while the sender still waits for the automatic reply.
   Check the full question,
   linked sender, reply status and final answer at desktop and narrow widths. Expand a long
   question with **Show more**, then collapse it. Verify each message is readable after reload.
2. Have both sessions send a message with ID `plan`. Answer each direction. Insert an unrelated message before each answer.
   Select the quoted question in each answer. Check that the drawer highlights the correct original in each direction.
   With only the other direction loaded, check for **answers** without a question box.
3. Replay a running send and its result within one turn, including a split around a queued input.
   Expect one outgoing message in the drawer with the original text. In a later turn reuse the provider call ID and
   send identical text. Both turns must remain visible. Repeat with a failed second send.
4. Inspect a message in the drawer and an automated notice with keyboard and pointer. Neither offers **Edit
   message**, **Rewind to here** or **Fork from here**. Send the same text from the composer and
   check the operator's actions and queue attribution in a writable main session.
5. From a workspace session, exchange messages with a session in **User** scope. Record both
   session IDs. Include a truncated reply. On a fresh load, delay the lookup of the other
   session's owner, then repeat with a failed lookup. Check that messages and replies stay readable in the drawer.
   A recorded title or fallback session ID is plain text.
   Tab skips it, clicking it opens nothing and **Read the full turn** is unavailable.
6. Allow the lookup to resolve. Open the title with Enter, then use ⌘/Ctrl-click in a separate
   run. Check the current window and the new window respectively against the recorded **User**
   session ID and scope. **Read the full turn** must open that same session. Repeat with a
   session in another workspace and confirm its workspace and ID. Delete the target and reload.
   The deleted-session label and reply text remain readable without either navigation action.

## Delivery and outcomes

1. Name B **Billing reviewer**. Send a watched question from A to B with `notify_on_complete: true`.
   In A’s drawer, check **asks** and **Billing reviewer has not answered yet**.
   Check **pergunta a** and **Billing reviewer ainda não respondeu** in Portuguese.
2. Have C send A a message before B answers. Check **answers** or **responde a** and a box with the writer and question.
   Select the box. Check the ring on the original. Repeat with the question directly above. Check that the box does not repeat the adjacent question.
3. Send a message without a reply request or link. Check **tells** or **diz a**.
   Within ten minutes of the other side's last message, expect one context line without a box.
   After ten minutes, expect no context line. Check distinct accessible names for the question and context.
4. Send a long message with files. Use **Show more** and **Show less**. Check the files and time.
   Rename a test sender. Check the current title. Delete that test sender. Check the deleted-session label without a link.
5. Queue a watched message while B is busy. Check **From** and the sender's title in the queue strip.
   Check **Steer** and **Remove** with the sender's name. Only operator rows offer editing.
   Check that the queued message contributes nothing to B's mark. Steer it and check one message in the drawer.
   Remove a second watched message from the queue. Check **Dropped** in A's drawer.
6. Pause an always-on recipient. Check **Held until it resumes** in the sender's drawer and the recipient's queue.
   Resume the recipient. Check one delivery and no stale hold.
7. Trigger a refused send at the hop limit. Check **1 not sent** or **1 não enviada** on the mark.
   Repeat in the same mark. Check **2 not sent** or **2 não enviadas**.
   Compare the unsent text and error in the drawer with the failed send. Check that the failed send starts no wait.
8. Check a failed turn, cancellation, dropped request, unknown outcome and expiry. Each outcome has a text label.
   Check **No reply** for expiry and **No reply text.** for an empty answer.
   Select **Read the full turn** for a truncated answer.
   In the session list, check the reason for **Needs attention**.
9. Repeat direct and queued sends with Claude and Codex in both roles, with and without an automatic reply.
   Check live delivery and a cold reload. Once the target is known, no raw tool or data row remains.
   Update the app and runtime. Check that the current Web bundle still shows the same messages.

## Virtual rows

1. Open the drawer with repeated messages from one peer. Delay its detail response.
2. Scroll the messages beyond the viewport and return. Confirm one read continues without cancellation.
3. Rename the peer. Confirm that the next catalog event updates the visible titles.
4. At 390 px, use a long title from another workspace. Check the full title on hover and the link with Enter.
   Check that the workspace, time and outcome remain distinct. Read the complete send error without horizontal scrolling.

## Cards in transcripts without a drawer

Check the original received, sent and reply cards in a nested transcript.
Check the **In reply** button and the same-sender group. Check the accessible article names, links and outcomes.
Check **Steered**, **Interrupted** and **Superseded** only for the corresponding recorded modes.

In **SessionMessages / LongTitles / CompactHeaders**, check a 320 px pane with
8 px side insets. Repeat in both text directions in the transcript. With
**Reply requested** and either **Steered** or **Interrupted**, check that the
sender, each chip and the full time remain visible without overlapping. Tab to
the sender and press Enter to open the source session. Check a long title from
another workspace on received, sent and reply cards. The title may truncate,
but its link, workspace, outcome and time must remain distinct. Widen the pane
and check that the header returns to one line when the items fit.

In the same narrow pane, compare a normal sent message with a failed send.
Keep the normal preview on one line. Read the complete failure and recovery
instruction without hovering or scrolling horizontally. A long session ID
wraps within the card. In a right-to-left transcript, the English error still
reads left to right. Check that the target link and time remain usable.

## Earlier evidence

The [earlier walk](../reports/2026-11-03-stays-on-hardening-qa.md) and its [artifacts](../reports/artifacts/2026-11-03-stays-on-hardening-qa/) cover the previous UI.
The marks and messages drawer still require an integrated walk.
The card steps below describe the earlier UI. They do not apply to writable session windows with a messages drawer.

Use the SessionThreadMessages stories **Swarm and Operator** and **Interleaved Exchanges** for
the visual states. Repeat on a running session for the delivery and reload checks.

Spec: `.compozy/tasks/agent-collaboration/_uiux.md` S1–S4; copy in `COPY.md` §6 "Session Message
Terms". Automated owners: UT-060…UT-067, E2E-001 (session message card), E2E-002 (queued session
message), E2E-003 (reply round trip), and the `session-messages` and queue stories. This scenario
is the real-provider walk with visual parity against the boards.

1. **Receiver card (VC-01/VC-02).** From session A ("Refactor billing", Claude), have the agent call
   `compozy__session_prompt` on session B with `notify_on_complete: true`. Open B: the message is a
   left-aligned framed card with the Claude mark, `From Refactor billing`, `Reply requested`, and
   the time, between B's own right-aligned operator bubbles and plain assistant text. Click the
   link: A opens in this window; ⌘/Ctrl-click opens a new window. The article is named
   `Message from Refactor billing`.
2. **Card states.** Send a long message (clamped at 176 px; Show more / Show less); a steer into a
   live turn (`Steered`); an interrupt (`Interrupted`); a superseded steer (`Superseded`, body one ink
   step down); rename A (B shows the new title); delete A (`From a deleted session`, no link); send
   from a session in another workspace (folder glyph + workspace name); send with attachments. Each
   matches `agent-collaboration-transcript.html#tr-card`. Rename the other session to a title
   longer than the card (e.g. `Preparar BnUI para migração do AdvOS (tema AdvOS + base-ui 1.8 +
   ícones)`) and narrow the window: on the From, Sent to, and Reply from cards the title ellipsizes
   inside its column, hovering it shows the full title, the chips keep their size, and the reply
   state and time stay whole and never overlap the title (#1097).
3. **Queue row (VC-05).** While B is busy, send a queued message from A: the strip row shows the
   Claude mark and `From Refactor billing`, Steer (aria `Steer message from Refactor billing`) and
   Remove (aria `Remove message from Refactor billing`), never edit. Steer moves it into the live turn. Remove it: the row leaves, and A's sent card resolves to `Dropped`. A deleted sender
   reads `From a deleted session`. Operator rows keep Steer / edit / Remove.
4. **Sender side (VC-04/VC-03).** In A, the call reads `Sending to Billing reviewer` with `Sending…`,
   then `Sent to Billing reviewer` · `Waiting for reply` (pulsing dot), never a "Used session
   prompt" tool row. When B's turn ends, `Reply from Billing reviewer` lands with `Completed` and the
   answer, and the sent card reads `Replied`. Drive failed (danger dot and error body), canceled,
   dropped, unknown, an empty answer (`No reply text.`), and a truncated answer (`Reply truncated ·
   Read the full turn`). A call the daemon refuses (hop limit) reads `Could not send to Billing
   reviewer` with the error and no reply state. Monitor and child updates show their own status without the internal instructions.
5. **Accessibility.** Cards are articles named `Message from …` / `Reply from …, {outcome}` /
   `Sent to …, {reply state}`; links are keyboard-operable (Enter); outcome and reply state are
   words, never colour alone.
6. **Visual parity.** Capture each state with `eng-ui-screenshot` and compare with the cited VC ids;
   record differences in the QA report.
7. **Provider matrix and reload.** Repeat steps 1, 3, and 4 with a Claude session and a Codex
   session as both sender and receiver: direct and queued, with and without `notify_on_complete`.
   Each transcript shows the cards above, live and after a cold reload, never a `Used session
   prompt` tool row or a `Data event data-compozy-session-message` row. A Claude send may show
   its tool row only until its streamed arguments name the target. A send that a queued prompt
   splits across two assistant messages still shows one card.
8. **After an update.** Update the runtime and app, reopen the app, and repeat step 1: the
   transcript renders with the new release's Web bundle, not a cached shell of the previous one.

QA impact 2026-10-16 (#742): the public walk found every session message rendered as an operator
bubble or a tool row plus a raw data row. Two causes: the desktop renderer reused a cached
`index.html` from before the update (served without `Cache-Control`), booting the pre-#722
bundle; and the daemon's `data-compozy-session-message` part read only the synthetic test shapes,
so Codex sends (MCP `{server, tool, arguments}` envelope, a result naming no tool, an MCP
CallToolResult) never named a target and Claude sends (string `raw_output`) never carried their
delivery or reply watch. The shell is now revalidated and the projection reads both providers;
existing transcripts are reprojected on open (projection version 3). Automated owners added:
`TestSessionMessageUIProjection` (recorded Claude and Codex shapes, live tracker parity),
`TestTranscriptProjectionUpgrade` (version 2 → 3), `TestStaticRoutesServeEmbeddedIndexForRootAndDeepLinks`,
and the Web timeline and thread suites. The provider matrix and update walk remain open.

QA impact 2026-10-09 (agent-collaboration tasks 03/05): new in this change; no prior verdict.

QA impact 2026-10-31 (#1097): a long title on an openable party link overflowed the From / Sent to /
Reply from header and rendered under the reply state and time. The narrow window walk covers long titles. Automated owners: E2E-004 in `web/e2e/__tests__/session-messages.spec.ts` (layout), the `long party titles (#1097)` cases in `session-messages.test.tsx` (name and tooltip),
and the `LongTitles` story (360px and the 560px card maximum).

QA verification 2026-10-31 (#1102): the targeted isolated project ping/pong, five authorization denials, and live From/Sent/error labels after reload passed. See [scoped report](../reports/2026-10-31-issue-1102-cross-workspace-reply.md) for evidence and coverage limits.

QA impact 2026-11-03 (always-on hardening S12): a message from or to an always-on agent's current main names the agent (its label) instead of the session title. A send whose result is `delivery: held` reads Held until it resumes on the Sent card while the target is still paused. In a paused agent's main session, queued rows the daemon marks `held` show Held until it resumes while the operator's own rows stay editable. Both read backend B5 (`delivery: held`, `SessionInputPayload.held`). Owners: `session-messages.test.tsx` and `queued-prompt.test.ts` (UT-080). Not walked.

QA verification 2026-11-03 (always-on hardening S12, soh/qa 583415ef5): Partial. In paused Ops Lead's main the queued rows read "From Scribe · Can you confirm… · Held until it resumes" and "1 monitor fired · Held until it resumes" (`12-s12-held-message.png`). Paper cuts: the sender avatar is the Claude provider mark rather than Scribe's, and the held monitor row shows a raw "SY synthetic" label. The Sent card leg was not verified: the acpmock sender's transcript renders a generic tool row with raw JSON `"delivery":"held"` (`12b-s12-sent-card.png`), which may only reflect how the fixture's tool call renders.

Re-walk 2026-11-03 on 4056dbcc2 (S12): the held peer row now shows Scribe's own avatar and "From Scribe". The held monitor row reads "1 monitor fired · Held until it resumes" with no "SY synthetic" label (`https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/stays-on-hardening/4056dbcc2/12-s12-held-message.png`). The Sent card leg is still unverified with the acpmock sender.

QA impact 2026-11-08 (#1388): a message from an automation run or another non-operator session
whose name equals its agent reads "From {agent}" (for example "From issue-triage") instead of "From
New session". An operator's untitled sender still reads "From New session". Owner:
`session-messages.test.tsx` (useSessionLabel). Not walked.
