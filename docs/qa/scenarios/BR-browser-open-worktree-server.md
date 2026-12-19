---
id: BR-browser-open-worktree-server
area: BR
title: Open the right worktree server from a terminal
persona: Bruno
journey: J-integrated-browser
expected: The selected port and terminal link open the intended worktree page.
entry_points: Integrated terminal; Browser server list
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S8 · US-004 · E2E-003

1. Start distinguishable development servers in two worktrees with separate sessions.
2. Open Browser and compare each port, process and session with `compozy browser servers`.
3. Select each server. Verify the page identifies the expected worktree.
4. Confirm `terminal_open` defaults to false. Enable it in the test workspace and start another integrated terminal.
5. Run `"$BROWSER" http://localhost:5173` with the fixture port. Check which page opens.
6. Restore the previous preference and stop both servers.

2026-12-19 · Local scope. The operator opened the loopback fixture. TestListWorkspaceDevServers ran. No paired worktree terminals or terminal opener.
