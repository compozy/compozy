---
id: BR-browser-export-offline-evidence
area: BR
title: Read a closed tab's journal without the daemon
persona: Marina
journey: J-integrated-browser
expected: The archive contains the expected journal and each relative image opens offline.
entry_points: Browser Journal drawer; /browser/journal
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps:
---

Integrated Browser · S11 · US-018 · E2E-010

1. Navigate a persistent test page, trigger one error and save a screenshot.
2. Filter the drawer by errors, then by session and time. Compare the results with the fixture.
3. Close the last tab and restart the test daemon. Open the workspace Browser Journal.
4. Export the tab with `--format markdown-zip` and `--format json-zip`.
5. Stop the test daemon. Unpack both archives and open each relative image under `assets/`.
6. Verify the evidence contains no Vault plaintext.
