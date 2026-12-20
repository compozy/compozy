---
id: BR-browser-export-offline-evidence
area: BR
title: Read a closed tab's journal without the daemon
persona: Marina
journey: J-integrated-browser
expected: The archive contains the expected journal and each relative image opens offline.
entry_points: Journal drawer; /browser/journal
qa_status: pass
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: evidence/2026-12-19-integrated-browser/offline-md.png;evidence/2026-12-19-integrated-browser/offline-json.png
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S11 · US-018 · E2E-010

1. Navigate a persistent test page, trigger one error and save a screenshot.
2. Filter the drawer by errors, then by session and time. Compare the results with the fixture.
3. Close the last tab and restart the test daemon. Open Journal in Browser.
4. Export the tab with `--format markdown-zip` and `--format json-zip`.
5. Stop the test daemon. Unpack both archives and open each relative image under `assets/`.
6. Verify the evidence contains no Vault plaintext.
7. Restart the test daemon. Search the Journal for an entry outside the first 100 results.
8. Select the closed tab and its session. Set an invalid time range. Verify that the results remain visible.
9. Select Yesterday. Compare the results with the local calendar day. Clear filters and verify that search clears.
10. Select **Agents** and **Errors**. Export both formats. Verify that both archives contain only failed agent operations.
11. Scroll through 1,000 entries. Check day headings and the new entries button while an agent acts.
12. Expand a group of actions. Verify that arrow keys change the drawer details.
13. Select **You**. Verify that **Errors** stays active. Clear **Errors** and verify that **You** stays active.
14. Scroll down and type in the search field. Verify that the list keeps its position until the results change.
15. Keep the Journal open after an export. Verify that the download succeeds and the mutation releases the archive.

2026-12-19 · Local scope. Both archives opened offline with relative image links. The receipt matched. Session and time filters had no live session fixture.
