---
id: ET-mobile-session-actions
area: ET
title: Change, set aside, fork, and delete a session from the phone
persona: Iris
journey: J-operate-from-phone
expected: "A long press on a session row shows only the verbs that the session can take now. Rename, Pin, Labels, Later, Archive, and Fork change the session on the computer, and the desktop shows the change. Archive and Move to Later offer Undo. An archive of a working session asks first. Delete asks for confirmation and then for biometrics or the passcode. A refused change puts the old state back and says why. An offline computer offers only Open, Copy, and Share."
entry_points: Long press on a session row; swipe actions of a row; screen reader actions of a row
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-session-list-row-actions; ET-mobile-sessions-list; ET-mobile-operation-boundary; ET-mobile-app-lock
---

Preconditions:

- The devices, account, and computer of [List sessions from all computers on the
  phone](ET-mobile-sessions-list.md).
- Disposable sessions on the computer: one stopped, one with a running turn, and one parent with two
  child sessions. At least one label exists in the profile.

Walk (Business Rule 18c):

1. Long-press a row. The sheet shows the session, then its verbs. **Rename session**: the row and the
   desktop show the new name.
2. **Pin to top**. The row moves to **Pinned** at once. Swipe right and tap **Unpin**.
3. **Labels**. Add two labels, one from a group that takes a single label. Pick another label of that
   group: it replaces the first one. Change a label on the desktop while the sheet is open, then
   change one on the phone. The phone says that the labels changed, and the next tap works.
4. **Move to Later…** with **Tomorrow** and a reason. The row leaves. The desktop shows the date and
   the reason. Tap **Undo**. The row returns.
5. Archive the stopped session. It leaves without a question. Tap **Undo**. It returns.
6. Archive the session with the running turn. The phone asks to stop it. Cancel: the turn continues.
   Archive it again and accept: the turn stops, and **Undo** returns a stopped session.
7. Archive the parent. Choose **Archive this session only**, then undo it. Archive it again with its
   child sessions, and undo it. All three sessions return.
8. **Fork session**. The fork opens with the full conversation and a composer.
9. **Delete session**. Cancel the question, then cancel the biometric check: the session stays each
   time. Accept both: it leaves the phone and the desktop.
10. Remove the screen lock of the phone and try a delete. The phone refuses it and says why.
11. Turn off the network of the computer and pin a session before the phone shows it as offline. The
    pin goes away and an alert says why. After the row shows "Offline", its sheet has no verb that
    changes the session.
12. Repeat steps 1, 5, and 9 with VoiceOver and with TalkBack through the actions of the row.
13. Set the phone app to Portuguese and repeat steps 4, 6, 7, and 9. The verbs, the swipe buttons, the
    questions, the return date, and the notices are in Portuguese. No action clips.
14. Delay the network of the phone. Rename a session, select **Save**, and swipe the sheet down before
    the computer answers. Open another session at once. The other session stays open, and the list
    shows the new name. Repeat with **Move to Later…** and with the model sheet of a session.
15. In **Move to Later…**, pick a date in the next calendar year. The sheet, the row, and the details
    show the year. A date in this year has no year.
16. Add a label "Produção" on the desktop. In **Labels**, type "producao": the label shows.

QA impact 2026-12-25: steps 14 to 16 added for a closed sheet, the year of a date, and a label with
accents. Not walked.

QA impact 2026-12-21: authored by the UI parity round of the CompozyOS Mobile App spec. Not walked.
It has the same build needs as [List sessions from all computers on the
phone](ET-mobile-sessions-list.md).

### Return date

1. Open **Move to Later**. Select **Tomorrow**. Check the date and automatic return in both languages.
2. Clear the date. Confirm that the text now describes manual return.

### Fork after worktree removal

1. Remove the worktree of a stopped session. Select **Fork** from the list, then cancel the folder change.
2. Verify that the binding remains and that no child exists.
3. Repeat and confirm. Check progress, the project folder and exactly one child from the original session.
4. Repeat from the open session and **Fork from here**. Check the selected message and the original request key.
5. Change the binding on the computer before confirmation. Check that the phone preserves that binding and creates no child.
6. Repeat offline and on a computer without phone unbind support. Check the explanations in both languages.
7. Confirm a fork while a message awaits repair. Return to the source. Verify manual retry without a conflict warning.
8. Restore the same worktree between the fork refusal and the session read. Verify one child and no folder change prompt.
9. Restore the worktree while the confirmation is open. Confirm and verify one child in the restored folder.
10. Repeat with a different binding. Check that the phone keeps the new binding and cancels the fork.

QA impact 2026-12-26 (#2595). Not walked.

### Mark seen

1. Open a session that needs approval. Confirm opening the session leaves the approval pending.
2. Select **Mark seen** in the header menu. Confirm the row says it still waits for an answer.
3. Repeat from the list and details with new requests. Answer each request in its session.
4. Expand a delegated subagent in the transcript. Mark it as seen without changing the parent request.
5. Expand a provider-native subagent. Confirm it has no **Mark seen** action.
6. Use an earlier computer that refuses the roster. Confirm the transcript stays visible without errors or repeated requests.
7. Select **Mark all seen** on a parent. Check the marked and pending counts.
8. Repeat in Portuguese. Confirm the list, open session and desktop agree.

### Confirmed changes stay

1. On a computer with many sessions, stop, mark as seen, unarchive, rename and move a session to
   Later. The row shows each result when the computer answers and does not go back to the old state.
2. Repeat, and turn off the network of the computer after its answer. The row keeps the result until
   the next good read.
3. Open the menu of an archived session. It does not offer **Mark all seen**.

Automated owners: `session-actions.test.tsx` and `sessions-list-store.test.ts`. Not walked.
