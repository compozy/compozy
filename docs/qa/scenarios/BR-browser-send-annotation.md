---
id: BR-browser-send-annotation
area: BR
title: Send a selected element to the intended session
persona: Marina
journey: J-integrated-browser
expected: The chosen session retains the element details and cropped image for both a prompt and a queued steer.
entry_points: Browser → Annotate; session composer
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S6 · US-012 · E2E-008
Browser Quality · S7

1. Open the fixture beside a session. Repeat the walk on Electron and a streamed page.
2. Select **Annotate** and pick an element. Check its role and name.
3. Try an agent action during selection. Confirm `browser_annotating` protects the active draft.
4. Choose the sibling session and attach the selection. Inspect the chip and cropped PNG before sending.
   - At 100% zoom and render density 2, check that a 100 × 40 selection produces a 100 × 40 PNG.
5. Send the prompt. Repeat with a queued steer during a turn.
6. Reopen the transcript. Verify the target received each annotation once and the other session received none.
7. Start with no eligible session. Create one from the annotation panel, then attach the selection.
8. Check for one draft chip. **Attach to session** must not submit the prompt.
9. Reject a prompt. Check that its draft still contains one chip.
10. Navigate during a style preview. Check that stale marks disappear and the page accepts input.
11. Repeat with a private tab. Confirm that attachment requires consent.
12. Pick an element just before the initial timeout. Verify the renewed annotation remains active after the original deadline.
13. Let the renewed session expire. Verify styles return to their original values and the unsent comment remains available.
14. Start another annotation. Verify a delayed end event for the previous session cannot dismiss the new panel.
    - On a slow link, scroll a streamed page, click it and select **Annotate** at once. Verify that the panel stays open until you close it.
    - Interrupt the connection until the session ends. Verify that the panel closes after the reconnection and keeps the unsent comment.
15. Open two tabs. Verify only the visible annotation panel requests session destinations. Close it and check that pagination stops.
16. On **This computer**, open a page dialog that closes on Escape. Select **Annotate**, move the pointer over the page and press Escape.
    Verify that select mode ends and the page dialog stays open. Press Escape again. Verify that the page dialog closes.
    Draw a region and a line. Verify that you can see the marks above the page.
17. On **This computer**, select **Annotate** in a wide window. Enter a comment, start a dictation and open **Live styles**.
    Make the window or the split narrower than 48 rem. Verify that the tools move above the lower part of the page.
    Check that you can write, select a session, attach the selection and cancel. The dictation must continue.
    Make the window wide again. Verify that the tools are beside the page with the same comment. Repeat with a larger text size.

## Profile and All Projects coverage

- Open a project tab from All Projects. Send a fixture annotation to its session and inspect the attachment.
- Repeat with User. Verify each image loads from the original owner after a desktop change.
- Remove the owner during selection. Verify the application discards the unresolved selection without a crash.

## Previous evidence

2026-12-19 · Local scope. The operator opened and canceled annotation mode. No prompt or queued steer reached a live provider.

### React source and literal labels

1. Pick a button named `A & B` in a React development build.
2. Inspect the source path in the tooltip and both chips. Check that it omits the web origin and query.
3. Send the annotation. Verify the label reaches the agent with one escape at the context boundary.
