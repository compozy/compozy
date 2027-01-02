---
id: ET-terminal-redaction-boundaries
area: ET
title: Keep secrets, clipboard escapes, and window titles out of everything a terminal retains
persona: Dora
journey: J-supervise-agent-terminal
expected: A redacted answer never echoes and never appears in scrollback, journal, recording, spill artifact, event payload, or log — only a length marker survives; a program cannot read or write the clipboard or inject a title through terminal output; and everything a recording or artifact keeps has already passed the secret scrub.
entry_points: Terminal input request with hidden entry; compozy terminal respond; compozy__terminal_request_input; terminal recording download; terminal spill artifact download; terminal hook payloads; daemon logs
qa_status: untested
bug_ids: BUG-20260901-private-passphrase-session-composer; BUG-20260902-private-input-shell-leak
fix_status: fixed
retest_status: pass
fix_commits: pending-remediation-batch
evidence: /Users/pedronauck/dev/qa-labs/compozy-integrated-terminal-review-r2-20260902-020216-937662-lab/qa-artifacts/qa/screenshots/dora-recorded-private-input.png; /Users/pedronauck/dev/qa-labs/compozy-integrated-terminal-review-r2-20260902-020216-937662-lab/qa-artifacts/qa/logs/stream-lease-redaction-session.md; docs/qa/reports/2026-09-01-integrated-terminal-review-r2.md
last_report: docs/qa/reports/2026-09-01-integrated-terminal-review-r2.md
overlaps: ET-terminal-agent-handoff-input; ET-terminal-journal-fail-closed; RT-secret-redaction-boundary
---

## Compare manual input with an approved field (QA-005)

1. Keep a password request open in a different session. Repeat the manual hidden answer and visible input checks below.
2. Confirm that the manual hidden answer retains its length marker and the visible answer retains its text.
3. Answer a detected hidden prompt with a disposable approved field. Check that the response omits the byte count.
4. Repeat the replay and recording checks after a delayed echo. Search for the complete value and its encoded forms.
5. Remove the terminal. Repeat the search in the journal, artifacts, hooks, logs and support bundle.

## Protect previews, links, and paste (PR #2394)

1. Use a disposable test value in a private request. Inspect the preview response, editor, clipboard, and staged quote.
2. Check that a private input marker suppresses the entire output tail, including adjacent text and the length marker.
3. Print ANSI color, OSC 7, OSC 8, OSC 52, and DCS controls around text.
4. Confirm the text remains untrusted. No control may change the directory, open a target, or populate the clipboard.
5. Paste a tab, multiple lines, and 1,024 ASCII characters. Check the line count and bounded preview.
6. Cancel each paste. Confirm the prompt is unchanged. Approve a harmless sample and check bracketed paste when available.
7. Reject embedded terminal controls. A file drop must quote each path and must never append Enter.
8. Deny a preview with 401 or 403, including a non-JSON error response. Check that **Add to draft** remains disabled.

qa-impact: 2026-09-01 deep-review round 2 changed OSC/DCS filtering and redacted-output drain
ordering. Reset for a focused secret-retention and hostile-escape re-walk.

Planned by integrated-terminal task 09 for the containment guarantees that no task 06–08 scenario
owned end to end. `ET-terminal-agent-handoff-input` confirms a hidden answer is delivered; this file
confirms that nothing the daemon retains ever holds it. Task 10 owns the walk, evidence, and verdict.

Walk:

1. Answer a hidden input request with a recognisable secret while a recording is running, then search
   the live scrollback, the journal row, the downloaded recording, any spill artifact, the emitted
   event payloads, and the daemon log for that value; only a length marker may appear anywhere.
2. Confirm nothing is echoed on screen during the hidden entry, and that after the answer the shell's
   own echo behaviour is exactly what it was before.
3. Reject a hidden request and confirm the same containment applies to the rejection path.
4. Run a program that tries to read and to write the system clipboard through terminal output and
   confirm neither direction reaches the operator's clipboard, for the controller and for a watcher.
5. Confirm the filtered bytes are the same bytes everywhere: what a reattaching viewer replays, what a
   recording plays back, and what the byte counters report must agree after that program ran.
6. Run a program that emits a hostile window title — control characters and an over-long string — and
   confirm the title shown in the window, the tab, and the terminal list is sanitised and bounded.
7. Have an agent read the same screen and confirm the model-facing read additionally neutralises
   escape sequences that could carry instructions, and marks the content as untrusted.
8. Write a secret-shaped value into a recording and a spill artifact and confirm both are scrubbed
   before they hit disk, stored under the workspace's own protected directory, and refuse to resolve
   through a symbolic link that points outside it.

2026-09-02 re-walk: passed after remediation. Hidden answers persisted only length markers; the raw
canaries were absent from live and durable surfaces. Hostile OSC title, OSC52, and DCS payloads were
removed while visible text survived consistently. The saved recording and spill artifact were
scrubbed, mode `0600`, workspace-contained, and the artifact endpoint refused a forged external
symbolic link.

2026-09-12 issue 628 verification slice:

9. Start `bash --noprofile --norc` inside the Terminal and type `abc` one character at a time.
   Each character appears without a trusted hidden-input marker. Editors and pagers using the
   same raw no-echo mode have the same automatic classification, regardless of foreground group.
10. Run a canonical no-echo reader and confirm automatic length-only redaction still applies.
11. Run a raw no-echo reader that never prints its input. Submit an explicitly redacted request;
    confirm one delivery and length-only journal/stream metadata. Re-enable echo before answering
    another request and confirm rejection with zero bytes delivered. Echo must remain program-owned.

Raw mode alone cannot identify secrets. Ordinary typing into raw programs is retained as ordinary
input; use explicit redaction for a trusted secret reader. Program-rendered text is output and is
not made private by marking its input redacted.

Issue 628 targeted replay passed on macOS: `TestUnixPTYHardening` exercised real nested bash and
canonical/raw no-echo readers; `TestSessionTypingGrantAndInputRequestLifecycle` verified explicit
raw answers, length-only journal/stream data, and echo-enabled rejection. The existing real
`TestTerminalWireShouldCompleteRealLifecycle` HTTP/WebSocket run typed `abc` one character at a
time in nested bash without a redaction opcode. Existing secret-output-sink tests passed with
`-race`. This slice changes no Web layout or hostile-output filtering behavior. Linux and Windows
runtime parity is owned by the PR CI lanes.

2026-12-23 qa-impact (terminal UX): a hidden prompt of an agent terminal now opens a question without an agent request,
and the operator answers in the conversation. Add the question card, its toast and the system notification to the
surfaces that must never show the answer. Walk the section Password in the conversation of
[ET-session-terminals-beside-chat](ET-session-terminals-beside-chat.md).

## Restart records

1. Use synthetic secrets in arguments, environment variables and a title. Print a synthetic secret across the 64 KiB boundary.
2. Restart the lab daemon and inspect the ended terminal, saved output and logs. Confirm that no synthetic secret appears.
3. Verify that unsafe arguments and environment variables disable **Run again**.
4. Repeat with a synthetic 1Password reference in an environment variable. Leave the original session at rest after restart.
5. Revoke its access. Select **Run again** twice. Expect one credential request and no process.
6. Approve the request. Expect no agent turn or process. Select **Run again** in two clients.
7. Verify one process, the original session in credential history and the operator in the terminal event.
8. Confirm that the saved command and output contain no credential value.
   Repeat steps 4–8 with `compozy daemon stop` and a manual start. Verify that no process starts automatically.
   Check **Run again** in the terminal and restart report. Stop the individual session. Verify that both refuse the command.
9. Delete the original session. Verify that the terminal, list and restart report no longer offer **Run again**.
10. Set `terminal.save_output` to false and restart again. Confirm that output is off.
11. Simulate a crash in the lab. Confirm that the terminal reports the missing output and starts no process.

## Automatic restart safety

1. Pass a synthetic secret in `ready.pattern`, an argument and an environment value in separate marked requests.
2. Expect `restartable_command_has_secret`. Verify that no process, approval, record or log contains the secret.
3. Supply a stdin credential. Expect `restartable_stdin_credential` and no process.
4. Mark an unsafe existing command. Verify that the request fails and the command remains unmarked.
5. Change the approval policy before recovery. Verify `approval_required` without a permission prompt or a new model turn.
6. Interrupt a launch before the daemon saves its process ID. Restart the daemon. Expect `previous_process_uncertain` and no automatic start.
7. In the lab, force a registration failure after process creation. Repeat with a pipe and a PTY.
   Check the terminal card and restart report for `previous_process_uncertain`. Verify that no automatic retry occurs.
8. Verify that the previous process ended. Select **Run again**. Confirm that the command starts once.
