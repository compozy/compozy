---
id: BR-browser-restore-window
area: BR
title: Return to a workspace page after a restart
persona: Bruno
journey: J-integrated-browser
expected: The same workspace page returns with its viewport, zoom and appearance while sibling tabs remain independent.
entry_points: Browser dock item; session header
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps:
---

Integrated Browser · S2 · US-001 · E2E-001

1. Open Browser from the dock. Inspect recent URLs and live tabs.
2. Use the session header to open a split. Load the local fixture and search with Cmd+F or Ctrl+F.
3. Set a viewport, dark appearance and zoom. Open another tab in the same workspace.
4. Try an unreachable URL and a blocked scheme there. Return to the fixture after each error.
5. Restart the daemon and focus the original window. Compare its URL and display settings.
6. Close the sibling tab. Confirm the first page still responds.
