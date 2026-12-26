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
    - Enter the address without a trailing slash. Check that the retry address matches the original input.
    - Release agent control. Verify that the navigation hook reports the system actor during the automatic retry and its redirects.
    - Read the tab as JSON. Verify the address and the start time in `waiting_for_server`.
    - Compare the `Waiting` line of `compozy browser get <tab-id>` with the JSON timestamp in local time.
    - Repeat with `COMPOZY_LANG=pt-BR` and verify the `Aguardando` line.
    - Switch control during the wait. Start the server. Verify that the page opens one time without another action.
    - Have an agent open the tab and release control. Start the server. Verify that the tab remains free.
    - Repeat the wait. Have the agent open another address through `compozy__browser_navigate`. Verify that the previous wait ends.
    - Repeat with a new tab. Have the agent close its own tab and verify that the wait ends.
    - Check the [service regression](../../../internal/browser/service_integration_test.go) separately. `TestLocalServerNavigation` sends Stop after load with the current navigation ID.
      Verify that the page loads only once. The agent tool and CLI do not accept this ID.
    - Stop the server, reload the page and select **Stop**. Start the server. Verify that the page does not open alone and that **Retry** opens it.
    - With a second viewer that only reads, verify the same card without **Stop**.
19. Open a name that does not exist, a page without a network and an address that a hook blocks.
    Verify a different icon and title for each one. The blocked page shows **Go back** and no **Retry**.
20. Open an HTTPS server on `localhost` with a self-signed certificate, on a streamed page and on **This computer**.
    - As an agent, navigate from a working native page to this server before you trust its certificate.
      Compare the error code and address in `compozy__browser_navigate` and `compozy__browser_get`. Verify that navigation reports HTTP status zero.
    - Start with a new Incognito tab. Verify that the first request shows the certificate error.
    - Compare the fingerprint with the certificate file. Select **Trust and open**. Verify that the page loads.
    - Repeat after the agent that opened the tab releases control. Verify that the agent does not regain control.
    - Check the navigation hook. Verify that the operator initiated the retry and that the agent session ID is absent.
    - Open the address again. Verify that Browser does not ask.
    - Replace the certificate and reload. Verify that Browser asks again.
    - Keep the card open and replace the certificate again. Select **Trust and open**.
      Verify that nothing is trusted and that the card asks for a new review.
    - Repeat on **This computer** with the CLI. Expect HTTP 409 and no `browser.certificate.trusted` log entry.
    - On the streamed page, verify the replacement fingerprint. Restore the first certificate and resubmit the old ID. Expect a conflict.
    - Change the port and submit the previous challenge with the CLI. Expect a conflict and no page load.
    - Clear the browser profile. Verify that Browser asks again.
    - Trust the certificate in an Incognito tab. Close the tab and open the address in a new one. Verify that Browser asks again.
    - Try the operation as an agent and as an App. Verify that both fail. Repeat as the operator on a linked computer.
21. Open a site with an untrusted certificate on another host in a streamed tab. Verify that the card has no **Trust and open**.
    - Open the same site on **This computer**. Verify that the card has **Trust and open**, that no message box appears,
      and that the page loads with its images and styles after the decision.
      Verify that you can see the full card, and that no white page covers it.
    - On **This computer**, open the address of a stopped server. Verify that you can see the failure and **Retry**.
      Start the server and select **Retry**. Verify that the page is on the screen again.
    - Clear the browser profile and open the site again. Replace the certificate while the card is open.
      Select **Trust and open**. Verify that the card shows the new certificate.
      Restore the first certificate and reload. Verify that Browser asks again.

2026-12-19 · Local scope. The operator opened the loopback fixture. TestListWorkspaceDevServers ran. No paired worktree terminals or terminal opener.
