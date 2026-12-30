---
id: RT-conversation-rewind
area: RT
title: Rewind repeated prompts and optionally restore files in the same session
persona: Théo
journey: J-rewind-conversation
expected: The same session retains earlier messages and the unsent draft, archives discarded events, and restores only files in the confirmed plan.
entry_points: Web session thread; /rewind; command palette; compozy session checkpoints; compozy session rewind; HTTP/UDS checkpoint and rewind routes; native session tools
qa_status: untested
bug_ids: BUG-20260805-rewind-reader-unavailable; BUG-20260929-rewind-draft-lost-on-row-unmount; BUG-20260929-rewind-offered-after-rewind
fix_status: fixed
retest_status: pending
fix_commits: 19e434715
evidence:
last_report:
overlaps: ET-web-session-fork-from-here; RT-session-lineage-upgrade
---

## Checkpoint rewind

Théo sent two prompts to the wrong session. Use an isolated Git worktree and a disposable session.
Record the session ID, active transcript, working files, Git HEAD and index before the mistaken prompts.
CI evidence and a new walk are pending. Earlier reports below describe previous behavior.

### Discard the prompts and repeat

1. Send four prompts with distinct text. Keep an unrelated draft and attachment in the composer.
2. Select **Rewind to here** on prompt 3. Verify the preview counts turns 3 and 4. Cancel without changes.
3. Confirm **Conversation only**. Verify the same ID, prompts 1 and 2, one epoch increment and unchanged files.
4. Verify the draft and attachment remain. Use **Copy discarded prompt** to copy prompt 3. No replacement runs.
5. Send prompts 5 and 6. Rewind to prompt 5, then to prompt 2. Reload after each rewind.
6. Verify only prompt 1 and its response remain active. The next response must exclude all discarded prompts.
7. Compare default events with `--archive archived` and `--archive all`. Verify one `session.conversation_rewound` per confirmed rewind.
8. Repeat with an attachment-only message. Check its attachment count, Fork and Rewind actions, and absence of text-only actions.
9. Select **Edit message** on retained text. Cancel without changes, then edit and send. Expect one conversation rewind and one replacement.
10. Open `/rewind` and **Rewind to checkpoint…**. Search for text beyond the first page and outside the prompt preview.
11. Select with Enter. Cancel and verify the draft and attachments. Repeat and confirm the selected checkpoint.

### Stop the observed turn

Use separate sessions for a streaming turn, an open approval and an open clarification.
**Fork from here** and **Edit message** stay disabled while **Rewind to here** opens **Stop and rewind**.
Confirm and verify the turn and its decision stop, partial output disappears and no prompt runs.
With queued input, verify rewind stays blocked. Submit an older turn ID after a newer turn starts.
Expect `rewind_fence_conflict` and verify the newer turn continues.

### Check pending password requests between turns

1. Give a session temporary password access. Leave another password request open after the turn ends.
2. Select **Rewind to here**. Check that the preview warns about request cancellation and loss of password access.
3. Verify that **Rewind** stays available and the notice does not mention a running turn.
4. Cancel the preview. Verify that the request and access remain active.
5. Open the preview again and confirm. Verify that the pending request closes and password access ends.
6. Repeat after an agent crash with a pending password request. Verify the warning without restarting the session.

### Confirm file changes

1. Modify, add and delete files across two turns. Include a manual edit, an ignored file and a large untracked file.
2. Compare the checkpoint totals with `compozy session rewind <session-id> --message-id <second-id> --preview --restore-files`.
3. Inspect every file page. Confirm that `deleted` removes new files and `created` restores missing files.
4. Edit a listed file after preview. Expect `rewind_plan_changed`, preserved edits and no conversation cut.
5. Preview again. Confirm **Conversation and files**. Compare bytes and modes with the pre-turn state.
6. Verify the ignored and skipped files, nested repositories, sibling directories, HEAD and index remain intact.
7. Open an overlapping session. Check that preview names only visible conflicts and disables file restore. Confirm **Conversation only**.
8. Repeat in User scope, outside Git and with snapshots disabled or pruned. Verify the conversation remains rewindable.

### Check concurrent writers

1. Keep a writable turn open. Send a prompt from another session in the same checkout.
2. Expect `shared_workspace` and no file snapshot for the second prompt. Confirm that conversation rewind remains available.
3. Stop and archive the first session. Keep an unrelated terminal open in the parent directory.
4. Send another prompt and preview its checkpoint. Expect file restore to be available.
5. Start a process in a checkout subdirectory. Verify that preview refuses restore and hides external process details.
6. Stop that process. Keep a background process from the target session in the parent directory. Expect a hidden conflict.
7. Stop that process. In a disposable checkout, edit a restored file while the daemon restores the remaining files.
8. Expect `rewind_recovery_incomplete`, the external edit, the original conversation and the safety snapshot. Inspect the checkout before recovery.

### Check process scans during a database write

1. In a test fixture, hold SQLite write admission during a process observation update.
2. Request a checkout scan. Verify that it finishes before you release the write.
3. Release the write. Verify that the next refresh preserves the order of the observations.
4. Simulate an unreadable working directory for a live session process. Verify that preview reports a hidden conflict.
5. Request file restore. Expect `rewind_shared_workspace` and no changes to the session or files.
6. Let an unrelated process exit during enumeration. Verify that this exit alone does not block file restore.
7. On Linux, simulate a failed `stat` read for a live process. Verify that file restore remains unavailable.
8. Delay each scan step past the deadline. Check the daemon log for the step and the context error.

### Check recovery after a writer close fails

1. In a test fixture, fail the database call that closes a completed turn's writer record.
2. Keep the session live. Check that a peer's file checkpoint reports `shared_workspace` while the record stays open.
3. Start another turn in the first session. Let the retry close the first writer. Check that the second writer stays open.
4. Check that the retry used the first turn's original finish time. End the second turn.
5. Send a new peer prompt. Check that its file checkpoint reports `ready`.
6. Repeat the failure and interrupt the daemon before the retry. Check that restart recovery examines the open writer record.
7. Block a retry in the test fixture and start shutdown. Check that shutdown cancels the retry and leaves the record open.

The session regression suite covers the writer IDs, timestamps, checkpoint availability, and restart reconciliation in `TestCheckoutWriterCloseRetry`.

### Capture files in difficult repositories

Use a disposable clone for each case. Read `file_state` and `unavailable_reason` with `compozy session checkpoints <session-id> -o json`.

1. Start a session in a large repository that has no snapshot yet. Set `session.checkpoints.capture_timeout` to `500ms`.
   Send a prompt. Expect the turn to start without a wait for the import, and `failed` with `capture_timeout` on the checkpoint.
2. Send more prompts during the import. Expect the same state, and only one `seed-*` directory for the repository under `$COMPOZY_HOME/checkpoints/`.
3. After the import ends, set the limit back and send a prompt. Expect a `ready` checkpoint that can restore files.
4. Set `core.excludesFile` to a symbolic link to a regular file with one ignore pattern. Send a prompt.
   Expect a `ready` checkpoint. Restore files and verify that the ignored file stays unchanged.
5. Point the link to a missing file. Send a prompt. Expect `failed` with `capture_failed`, and a conversation that remains rewindable.
6. Commit in the checkout while the first import runs, inside the capture time limit. Expect `failed` with `capture_failed` for that checkpoint.
   Send the next prompt. Expect a `ready` checkpoint with the new `head_sha`.

7. After a timeout during capture, verify that the next baseline in that checkout has a 500 ms budget.
   Confirm that another checkout retains the configured budget. Expect the full budget after success or 30 seconds.
8. Change a tracked file and an untracked file twice. Keep the file sizes and modification times.
   Verify that each checkpoint restores the correct bytes. Review the phase durations in the daemon log.
9. Commit `dir/.gitignore` and `dir/a`. Send a prompt. Replace `dir` with a regular file.
10. Preview the checkpoint. Expect `skipped_path_conflict` and no restore digest.
11. Rewind the conversation only. Verify the replacement file stays unchanged.

### Check capture limits across repositories

1. Prepare five disposable repositories with imported checkpoint data and one user session each.
2. Hold four concurrent captures in Git. Send a prompt to the fifth session.
3. Confirm that its capture waits within the configured deadline. The log includes `queue_ms` within `lock_ms`.
4. Let the fifth capture expire in the queue. Expect `capture_timeout` and no checkpoint ref.
5. Release the first four captures. Verify that the fifth session retains the full budget on its next prompt.
6. On macOS with `/usr/sbin/taskpolicy`, start a new import. Verify low disk priority for `pack-objects` and `index-pack`.
7. Confirm the import completes and the next checkpoint permits file restore.

### Check capture timeouts and Git LFS

1. Capture unchanged Git LFS files that total at most 256 MiB. Edit one and restore its original bytes.
2. Increase the unchanged Git LFS set above 256 MiB. Capture a new checkpoint.
3. Edit an ordinary file. Confirm that the preview permits its restore and that Git LFS files stay unchanged.
4. Edit a protected file. Expect `skipped_path_conflict` and no restore digest. Verify the edit remains.
   Check that the turn summary omits the protected file and its line counts.
5. Force a timeout during private hashing. Check that no ref appears for the expired capture.
6. After the probe window, repeat the capture. Check `tree_reused` and confirm a later edit prevents reuse.
7. Compare stage durations for both phases in the daemon log. Check the `total` histogram with metric export enabled.
8. In a fresh daemon, cause five failures in ten eligible attempts within 15 minutes.
9. Run `compozy doctor --only runtime.checkpoints -o json`. Expect a warning with five failures and ten attempts.
10. Confirm the warning disappears after the sample expires.

### Recover an interrupted checkpoint shadow initialization

1. Use a disposable Git checkout and an isolated daemon home.
2. Prepare the checkout's shadow with `HEAD` and empty `refs/heads`. Leave `objects` absent.
3. Start the daemon to run checkpoint retention. Verify that the missing directory causes no retention error.
4. Send a prompt from the checkout. Verify that capture creates `objects` and pins a readable baseline.
5. Use a separate shadow with a regular file at `objects`. Restart the daemon and verify that retention reports the read failure.

The `internal/sessioncheckpoint` suite exercises these cases through capture and retention with a temporary Git repository.

### Check other clients and recovery

- Compare CLI, HTTP, UDS and `compozy__session_checkpoints` search results. Check `compozy__session_rewind_preview` before `compozy__session_rewind`.
  Retry the identical confirmed request after a lost response. Verify `rewind.replayed` and one audit event.
- With only `sessions:operate`, verify preview omits paths and the digest. Add `files:read` for both.
  Without `files:write`, file restoration must return `403` before cancellation or writes.
- In a recovery fixture, inspect `details.rolled_back` after a failed restore. An incomplete rollback must block overlapping restores across restart.
  Replace the checkout at the same path in a second fixture. Verify restart preserves its files and the safety pin.
  Inspect `recovery_checkout_root` and `recovery_token`. Introduce another incomplete restore before acknowledgment.
  Confirm `409 rewind_plan_changed` preserves both records. Inspect the new set and reconcile the files.
  Use `compozy session checkpoints recover` with `--recovery-token` and `--acknowledge`. Compare `acknowledged_recovery_ids` with the inspected set.
  Verify the files remain unchanged. If `pending_cleanup_refs` is positive, verify the next cleanup releases the safety refs.
- Create a child with `compozy session new --parent <root-id>`. Confirm `lineage.kind` is `provenance`.
  Rewind its first message without changing the parent. A governed `spawn` child returns `409 rewind_managed_session`.
- After runtime replacement and a maintenance turn, rewind before sending an ordinary prompt.
  Verify only the retained prefix reaches the agent. On upgrade, compacted spans remain visible and rewound events stay archived.

Record the preview, receipt, active and archived reads, file comparison and Web evidence.
The repeated rewind covers [the archived-gap regression](../bugs/BUG-20260929-rewind-offered-after-rewind.md).
The separate fork walk remains in `ET-web-session-fork-from-here`.

## Historical evidence

The [September review](../reports/2026-09-29-session-continue-fork-r1-rewalk.md) predates direct checkpoint rewind.
Its composer behavior and action gates describe that release.

2026-09-28 (session-continue-fork task_08 part C, Lab B upgrade walk): pre-feature leg walked on the
branch build over a home written by `67b86a9b9`. The pre-feature `--parent` child
`sess-e2840770f780c14b` (`lineage.kind: "provenance"` from the backfill) rewound to its first prompt:
exit 0, same id, `transcript_epoch 1`, `draft_text "hello child"`, parent transcript unchanged. The
pre-feature spawned child `sess-b855be48db40d34d` (`spawn`) was refused: CLI exit 65 and HTTP `409`
`managed sessions cannot be rewound`. Evidence: `docs/qa/evidence/2026-09-28-session-continue-fork-upgrade/`.
Verdict stays with the Lab A walk: the web leg and the branch-created `--parent` child leg were not
walked here.

2026-09-28 (session-continue-fork task_08 part B1): branch-created provenance leg walked (CLI/API, acpmock). `session new --parent
sess-f5db2af4fddaeb77` child `sess-4b36c06c36de3ded` reports `lineage.kind: "provenance"`; after two turns, `session rewind <child>
--message-id <first> --expected-*` succeeded with the same session id, the child's epoch moved to 1 with no active user message, and the
parent's fences were unchanged. A child spawned by a real Claude session through `compozy__session_spawn` (`lineage spawn`) is refused:
HTTP `409` `managed sessions cannot be rewound`. Evidence: `docs/qa/evidence/2026-09-28-session-continue-fork-b1/prov-rewind.json`, `docs/qa/evidence/2026-09-28-session-continue-fork-b1/rewind-spawned.txt`. The web leg belongs to part B2.

## 2026-09-29 web leg (review round 1) — PASS (after fix)

Théo, lab `…-r1-rewalk-…`, acpmock `lab-runner`, 1440×900.
- Busy gate: while an API-started `block until canceled` turn runs, "Fork from here" and "Rewind to here" on a settled user message are both disabled. After `compozy session prompt-cancel` both are enabled.
- Rewind: the confirmation reads "Rewind this session? … Files, tool effects, and saved memory will not be undone." Confirming cut the same session (epoch 0 → 1, prefix kept), but the composer stayed empty (BUG-20260929-rewind-draft-lost-on-row-unmount, fixed). Retest on a fresh session: the composer holds "Second step". Sending it got "Second step done." on the same session id (fresh ACP context). The transcript is the prefix plus the new turn.
- Fork leaves the source untouched (ET-web-session-fork-from-here re-walk: `max_sequence` unchanged).
- Found, pre-existing, open: BUG-20260929-rewind-offered-after-rewind. After a rewind followed by new turns, "Rewind to here" stays enabled but the daemon refuses it (`400 conversation rewind target is invalid`, documented refusal), and the web shows a generic "Refresh the conversation" toast.
The web leg is closed here; B1/C own the CLI and provenance legs, and the archived-read boundary was last walked in `2026-08-04-session-rewind.md` (unchanged by this branch). Evidence: `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-busy-gate-running.png`, `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-busy-gate-idle.png`, `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-rewind-confirm.png`, `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-rewind-after.png`, `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-rewind-retest-after.png`, `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/rewind-retest.txt`.

QA impact 2026-10-07 (memory removal): the Web confirmation (`session-rewind-message-action.tsx`) dropped its memory fragment and now reads the title "Rewind this session?" with the description "Messages from this point onward will be removed from the active conversation. Files and tool effects will not be undone."; the quote in the 2026-09-29 walk above records the earlier text. Stale verdict reset to untested; historical evidence preserved; no QA session ran.

Issue #872: the Web action is labeled **Edit message** and explains that the selected message returns to the composer while its conversation suffix is removed. Stop an active response, wait for cancellation to settle, edit the sent message, change its text, and send again in the same session. Verify the corrected response and absence of the discarded request from the active transcript. A pre-existing draft and busy/decision fences must still prevent destructive replacement. CLI/API rewind naming is unchanged. Owning browser coverage: `session-hardening.spec.ts`.

QA 2026-10-21 (#872): the scoped Web stop/edit/resend leg passed in the isolated browser runtime with the real daemon and ACP mock provider, followed by clear/reload/delete checks. The selected text returned to the composer, its accessible name stayed stable through the reset, and resending produced a new response in the same session. Historical CLI/provenance coverage above was not rerun.


Issue #995 supersedes the Web confirmation/draft guard above. **Edit message** now selects
text locally in the official composer, replacing any existing draft and its attachments.
No dialog or rewind request occurs on selection. The composer identifies edit mode and explains
that sending replaces this message and later replies without undoing files or tool effects.

1. In an idle or stopped user session, type an unsent draft and select a durable message's Edit action.
   Verify exact multiline text, focus in the composer, no dialog, and unchanged active history.
2. Cancel through **Cancel edit**, Escape, and clearing the text; verify the conversation is unchanged.
   Open the `@` menu and the `/` menu during an edit. The first Escape closes the menu and keeps the
   text and the files. The second Escape cancels the edit. An Escape that ends an input method
   composition also keeps the edit. During an active turn, Escape cancels the edit and not the turn.
   Outside an edit, Escape in the composer never stops a running turn (#2588). Start a long turn and
   press Escape in the composer, also with a `/` or `@` menu open. The menu closes, the transcript
   keeps streaming, the **Stop** control stays, and no cancel reaches the daemon. Only **Stop** stops
   the turn. Escape outside a menu then returns the focus to the desktop, as in an idle composer.
   Send a message with text, an image and a PDF, then select its Edit action. Both files return to the
   composer in their order. Send stays disabled until they are saved. Remove one, change the text and
   send: the replacement carries the text and the file that you kept. If a file is no longer stored,
   the composer names it and the edit continues without it. Clear the text while a file remains: the
   edit stays open, and Send replaces the message with the file alone. Remove the last file: the edit ends.
3. Select again, change the text, and submit with Enter and the send button. Verify one rewind before
   one prompt, the retained prefix, exactly one replacement message, and a fresh response in the same session.
4. Hold the rewind response while the transcript removes the original row; the composer still completes
   the send once. Repeated sends while pending must not create another rewind or prompt.
5. Refuse rewind (for example an open decision or stale fence); verify the daemon's reason is shown,
   the edited text remains available, and no replacement prompt is sent.

Owning suites: `session-chat-runtime-provider.test.tsx`, `session-thread.test.tsx`, and the
stop/edit/resend journey in `session-hardening.spec.ts`. Fork keeps its own existing gates.
QA 2026-10-27 (#995): both canonical component suites passed (291 tests). The isolated
browser journey passed against the real daemon and ACP fixture provider: stopped-session
selection replaces the draft and focuses the editor without a dialog; Escape preserves history;
reselection and Enter replace the original message, receive a new response, and retain the
existing clear/reload/delete checks. Component coverage verifies button submission, multiline
text, cancellation by button/clearing, transcript-row removal during rewind, and daemon refusal
with the draft retained. Screenshots: `session-edit-selected` and `session-stop-edit-resend`
in the Playwright browser artifacts. Historical CLI/provenance legs above were not rerun.

Review re-walk 2026-10-27 (#995): the browser journey now holds the real rewind response,
switches to another session, releases the response, and verifies the original session receives
its replacement and response before returning. Both focused runtime/mutation suites passed
(120 tests), including exact rewind request replay after a post-acceptance refetch failure.
The submitted text and attachment references survive navigation through the existing prompt
transport; an uncertain rewind retry retains its original idempotency key and daemon-issued
transcript fence. A definite refusal permits a refreshed fence on the next submission.

## Lost replacement acknowledgment after navigation (#1017)

Extend the stop/edit/resend journey by holding the accepted rewind response, navigating to
another session, and then releasing it. Forward the detached replacement prompt to the real
daemon but drop its acknowledgment. After the replacement response is durable, return to the
original session: the composer must be empty and the unconfirmed row must offer **Retry**.
Retry must submit the original request, including its message identity and idempotency key.
The daemon must report `replayed: true`; the unconfirmed marker disappears and the composer
stays empty. The accepted replacement must not create another turn. A definitive refusal still
preserves the draft, and a newer draft must never be discarded by the earlier send's completion.

Owning regression: the existing stop/edit/resend test in
`web/e2e/__tests__/session-hardening.spec.ts`; it uses Chromium and an isolated daemon serving
`web/dist`, with the existing ACP fixture provider. Only the acknowledgment is disrupted.

Verification 2026-10-29: the targeted browser journey failed on main
`44b3e6dce6db9e218f799d211b8fb05229c46c9c` because the composer retained
`continue after disconnect` alongside Retry. After the hook fix, the same journey passed
(1 test, 11.3s execution), including the replay receipt and existing clear/reload/delete legs.
The mounted-guard effect did not need changing for this reproduction. Focused recovery, runtime,
and action suites passed (131 tests); web typecheck passed and React Doctor scored 100/100.
Browser artifacts include `session-edit-safe-retry` and `session-stop-edit-resend`. Historical
CLI/provenance and live-provider journeys were not rerun.

Tab through Edit message and Rewind to here. Compare each tooltip with the accessible name. Repeat with an attachment-only message.
