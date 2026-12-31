# Agent messages beside the conversation — 2026-12-30

The candidate passed all three retests in eight browser runs. None failed or skipped.
All four scenarios remain partial. The tables list the untested variants.

The first walk used a real daemon, Chromium and the ACP mock provider on `e3a83dd754`.
On that revision, the [agent](../../../web/e2e/__tests__/agent-messages.spec.ts) and [session](../../../web/e2e/__tests__/session-messages.spec.ts) suites passed 6 and 10 cases respectively. None failed or retried.
The targeted `internal/session` runs passed 36 Go tests and 204 subtests. None failed or skipped.
I reviewed 18 captures from that revision in both themes at 390, 1396 and 2084 px.
The lab used English and Brazilian Portuguese. The teardown manifest recorded `clean: true`.
The strict audit exited with code 2. Check C14 requires the full local gate. The repository reserves that gate for CI.

## Retests on `bd0512345c`

1. **Find 2.** A cold search placed the last line of a 37-line note below the sheet on `c68b83026a`.
   The candidate kept the match visible after 60 frames at 390 × 844 and 1396 × 900.
   Escape returned focus to Find at 390 px. The next result selected the matching operator text.
   Four narrow runs covered English and Brazilian Portuguese. One desktop run covered English.
2. **Find 3.** The first walk showed **You** for an agent message outside the loaded 200 entries.
   In both languages, Find now named the sender before selection. Enter loaded the same note and sender.
3. **Keep 4.** The question dock and Questions panel previously omitted **See the talk**.
   In one run, both controls opened the initiating message live and after a cold reload.
   Each action showed one drawer and one ring around the original message.

## Coverage by scenario

Numbers refer to the steps in each section. Open steps include incomplete variants.

### [ET-web-session-message-card](../scenarios/ET-web-session-message-card.md) · Bruno

| Section                  | Evidence                                                                                                                                                                                                      | Open steps and reason                                                                                                                                                     |
| ------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Open                     | 1–4, 6–10. A, C, A produced one mark. Eight senders showed six faces and +2. Five notes showed four dots. Focus returned to the opener or composer. Language changes preserved the text.                      | 5 needs a comparison of each divider and time with its record.                                                                                                            |
| Keep                     | 1–4, 7. The drawer listed the opening card first and excluded it from the count. A side chat finished behind the drawer on `c68b83026a`.                                                                      | 4 needs multiple initiating messages. 5–6, 8–10 need control turns, notices, subagents, forks and read-only sessions.                                                     |
| Find and Navigate        | Find 1–3 passed on the candidate. Navigate 1–4 used both languages, older pages and live arrivals. See Reload below.                                                                                          | Find 4 needs a global search walk.                                                                                                                                        |
| Reach and Receiver       | E2E-005 injects computer fields. Receiver 3–6, 10 showed one link per sender after restart. Only the interim answer carried its label. Enter opened the sender at 320 and 1396 px in both themes.             | Reach 1–8 need linked computers, devices and profiles. Receiver 1–2, 7–9, 11–12 lack progress text, stop, negative outcomes, old data, rename and rewind.                 |
| Attribution and Delivery | Delivery 1–2, 7. A third party intervened before the linked answer. An adjacent reply omitted the quote. One and two refusals showed the unsent texts and errors without waits. E2E-002 covers queue removal. | Attribution 1–6 lack replay, identity, width and scope variants. Delivery 3–6, 8–9 need boundary times, files, steer, pause, negative outcomes and live Claude and Codex. |
| Virtual rows and cards   | E2E-004 checks a long title against the time.                                                                                                                                                                 | Virtual 1–4 and nested cards need delayed reads, rename, cross-workspace links and bidirectional panes.                                                                   |

### [RT-session-message-origin](../scenarios/RT-session-message-origin.md) · Ada

| Section             | Evidence                                                                                                                                                                                    | Open steps and reason                                                                                                                                                                                                                           |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Same computer       | 1–6. Provider headers matched direct, watched and queued receipts. A retry left one delivery. The explicit answer linked to the request.                                                    | 4 lacks injection and queued restart. 7 lacks a provider walk despite invalid ID checks in `TestPromptOriginHeader`. 8 and Reach 1–7 need remote peers.                                                                                         |
| Delivery and limits | Delivery 1 preserved origin, text and hop 1. Limit 1–4, 7. Reload kept 8 hops. Restart allowed 10 and refused 11. Restoring 8 preserved the earlier completion. The CLI rejected −1 and 65. | Delivery 2–8 and busy 9–16 lack full queue, CLI, conflict, migration and rate checks. Limit 5–6 need two computers.                                                                                                                             |
| Other paths         | One turn kept three distinct headers.                                                                                                                                                       | Outline, extension prompts, Goal and child fairness, always-on 1–5 and same-sender 1–6 need provenance, scheduling, rotation and injection fixtures. Stopped children 1–13 need an always-on parent and shutdown, permission and failure cases. |

### [RT-session-message-reload](../scenarios/RT-session-message-reload.md) · Théo

| Section | Evidence                                                                                                                                                                                                         | Open steps and reason                                                                                                     |
| ------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| Overlap | 2, 4–5. Identical answers remained visible in separate turns. A cold permalink restored the quote, question and outcome. AM-E2E-005 also checks uniqueness.                                                      | 1–3, 5–6 lack a slash command, intervening note during progress, overlapping cursor, split send and old transcript.       |
| Older   | 1–6. Loading older notes extended the mark and moved note 109 by 0.25 px. Each button became unavailable at its boundary. A live note preserved scroll offsets 4167 and 6757. At the end, both gaps stayed zero. | 1, 3 lack a page starting on agent input and an agent-opened first page. 6–7 lack steer reconciliation, rewind and clear. |

### [RT-session-message-reply](../scenarios/RT-session-message-reply.md) · Dora

| Section           | Evidence                                                                                                                                                                                                                                                                                      | Open steps and reason                                                                                                                                                                                              |
| ----------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Match and Recover | Match 1–4, 6 and Recover 1, 12. An empty turn cleared the receiver’s wait. The quote selected the original. Only the automatic answer ended the sender’s wait. Restart recovered a 42-second timer. Only the first wake set `reply_interim` in history and events.                            | Match 5, 7 lack the exact context boundary and old data. Recover 2–11, 13 lack status parity, faults, expiry and supervision variants. Event-window restart, Goal fairness and cross-workspace access remain open. |
| Interim           | 14–15, 17–18. `TestReplyWatchPeriodicSettlement` recovered an answer before 4096 events. `TestReplyWatchFollowUp` retried an unavailable source. `TestReplyWatchSettlesAfterCanceledWait` retained the interim answer.                                                                        | 14–16, 19 need extra monitors, terminal states, mutual waits, expiry and a timer during the consuming turn.                                                                                                        |
| Group             | 1–5, 8. Pine received one answer for two watches. Birch received a separate answer in each turn. Only Pine's second question waited during the timer. Reload showed zero waits. One local watch omitted `reply_watch_ids`. `TestReplyWatchBatchedDispatch` checks grouped IDs after recovery. | 6–7 lack a competing send before reconciliation. 9–11 need another computer.                                                                                                                                       |
