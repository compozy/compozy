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
Browser Quality · S12 · US-015, US-022 · E2E-013

1. Start distinguishable development servers in two worktrees with separate sessions.
2. Open Browser and compare each port, process and session with `compozy browser servers`.
3. Select each server. Verify the page identifies the expected worktree.
4. Confirm `terminal_open` defaults to false. Enable it in the test workspace and start another integrated terminal.
5. Run `"$BROWSER" http://localhost:5173` with the fixture port. Check which page opens.
6. Restore the previous preference and stop both servers.
7. Compare suggestions with the open tabs, dev servers, and recent visits in this project.
8. Select a suggestion with the arrow keys and Enter. Verify that the address opens once.
9. Select an open tab by title. Close it from the row. Check that Recent excludes open addresses.
10. Change the search engine, runtime, viewport, and zoom in Settings. Verify each preference in a new tab.
11. Restore the original settings.
12. Ask an agent to open a persistent background tab. Record its ID and restart the test daemon.
13. Find the muted **Asleep** label in the tab's row on Start and in the matching address suggestion.
14. Select the suggestion. Verify that the page resumes with the same tab ID and no duplicate.
15. Select **Close tab** in the row of a background tab and of a monitored tab. Verify that each tab closes at once with no question.
16. Leave one tab asleep and one awake. Verify that **Close idle tabs** closes only the tab that is asleep.
17. Start two servers in the same session. Verify its name on both rows. Switch projects and verify isolation.
18. Open the address of a local server that does not run. Verify **Waiting for** with that address and **Stop**.
    - Start the server. Verify that the page opens without another action.
    - Stop the server, reload the page and select **Stop**. Start the server. Verify that the page does not open alone and that **Retry** opens it.
    - With a second viewer that only reads, verify the same card without **Stop**.
19. Open a name that does not exist, a page without a network and an address that a hook blocks.
    Verify a different icon and title for each one. The blocked page shows **Go back** and no **Retry**.
20. Open an HTTPS server on `localhost` with a self-signed certificate, on a streamed page and on **This computer**.
    - Compare the fingerprint with the certificate file. Select **Trust and open**. Verify that the page loads.
    - Open the address again. Verify that Browser does not ask.
    - Replace the certificate and reload. Verify that Browser asks again.
    - Keep the card open and replace the certificate again. Select **Trust and open**.
      Verify that nothing is trusted and that the card asks for a new review.
    - Clear the browser profile. Verify that Browser asks again.
21. Open a site with an untrusted certificate on another host in a streamed tab. Verify that the card has no **Trust and open**.

2026-12-19 · Local scope. The operator opened the loopback fixture. TestListWorkspaceDevServers ran. No paired worktree terminals or terminal opener.

## Server recovery and certificate trust

1. Open a closed loopback port. Confirm the address and start time in `waiting_for_server`.
2. Select **Stop** and start the server. Confirm that the tab stays on the failure.
3. Repeat without **Stop**. Confirm one successful load. Switch control during the wait.
4. Open a self-signed HTTPS fixture. Compare the displayed SHA-256 fingerprint with the server certificate.
5. Change the port. Submit the previous challenge via the CLI. Expect a conflict and no retry.
6. Trust the current challenge as the operator. Verify a successful retry in both runtimes.
7. Replace the certificate. Verify a new challenge. Repeat after profile clear and after closing an Incognito tab.
8. Verify that an agent and an App cannot grant trust. Check the operator route on a linked computer.
