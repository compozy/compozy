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

1. Open the fixture beside a session. Repeat the walk on Electron and a streamed page.
2. Select **Annotate** and pick an element. Check its role and name.
3. Try an agent action during selection. Confirm `browser_annotating` protects the active draft.
4. Choose the sibling session and attach the selection. Inspect the chip and cropped PNG before sending.
5. Send the prompt. Repeat with a queued steer during a turn.
6. Reopen the transcript. Verify the target received each annotation once and the other session received none.

2026-12-19 · Local scope. The operator opened and canceled annotation mode. No prompt or queued steer reached a live provider.
