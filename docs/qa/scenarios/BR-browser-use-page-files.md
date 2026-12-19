---
id: BR-browser-use-page-files
area: BR
title: Complete a form and inspect its download on a streamed page
persona: Bruno
journey: J-integrated-browser
expected: The rotated page accepts an authorized upload and displays its PDF without exposing other files.
entry_points: Browser → Device Toolbar; file chooser
qa_status: pass
bug_ids: BUG-20261219-browser-dialog
fix_status: fixed
retest_status: pass
fix_commits: d2261b1a0;65e229c31
evidence: evidence/2026-12-19-integrated-browser/modalread.json;evidence/2026-12-19-integrated-browser/finalClick.json;evidence/2026-12-19-integrated-browser/finalAnswer.json;evidence/2026-12-19-integrated-browser/modalSequence.json
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S8 · US-006 · E2E-005 · UT-045

1. Select the iPhone 14 Pro Max preset, rotate it and accept the fixture confirmation dialog.
2. Choose a 5 MiB test file. Verify the fixture reports its expected name and size.
3. Try a file above 50 MiB and a batch above 256 MiB. Check that neither reaches the fixture.
4. Have an agent reuse an expired chooser ID. Expect `browser_no_file_chooser`.
5. Download the fixture result and open its PDF in the streamed tab. Confirm the expected document appears.
6. Repeat the upload on a Remote Computer with permission to operate.
7. Trigger a confirmation with a Browser click. Check that the click completes before the answer.
8. Dismiss the pending dialog. Verify that the next page action succeeds.
9. Open a confirmation on mouse down or key down. After an answer, verify one matching release.

2026-12-19 · Local scope. Confirmation and dismissal worked. A 5 MiB upload succeeded. Stale and oversized uploads failed. No remote upload or PDF walk.
