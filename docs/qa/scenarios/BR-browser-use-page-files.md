---
id: BR-browser-use-page-files
area: BR
title: Complete a form and inspect its download on a streamed page
persona: Bruno
journey: J-integrated-browser
expected: The rotated page accepts an authorized upload and displays its PDF without exposing other files.
entry_points: Browser → Device Toolbar; file chooser
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps:
---

Integrated Browser · S8 · US-006 · E2E-005 · UT-045

1. Select the iPhone 14 Pro Max preset, rotate it and accept the fixture confirmation dialog.
2. Choose a 5 MiB test file. Verify the fixture reports its expected name and size.
3. Try a file above 50 MiB and a batch above 256 MiB. Check that neither reaches the fixture.
4. Have an agent reuse an expired chooser ID. Expect `browser_no_file_chooser`.
5. Download the fixture result and open its PDF in the streamed tab. Confirm the expected document appears.
6. Repeat the upload on a Remote Computer with permission to operate.
