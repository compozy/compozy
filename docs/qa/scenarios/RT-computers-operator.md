---
id: RT-computers-operator
area: RT
title: Operate a linked computer through the controller
persona: Iris
journey: J-operate-remote-computers
expected: Operator actions reach the selected computer and use its state and device scopes.
entry_points: Computers; Sessions List, Kanban and Map; terminal; provider status; Files; Changes; controller HTTP and UDS
qa_status: untested
overlaps: RT-sessions-by-computer-states; ET-web-sessions-by-computer-list; ET-web-sessions-by-computer-kanban
---

## Agent reach (2026-12-28)

### Automatic limits and reservations

1. Add a computer through SSH and another through the account. Confirm both start at **Manual only**.
2. Set `automatic_limit` to 1 through the linked computer's `PATCH /api/host/limits`. Check its config and `GET /api/host/resources`.
3. Reserve the slot twice with one request ID. Confirm both responses contain the same reservation ID.
4. Try another request ID. Expect `409`. Try to release or use the reservation from another controller. Expect `403 invalid_reservation`.
5. After 60 seconds, reserve the slot again. Remove `settings:write` and confirm that a limit change fails.
6. Try capacity and reservations from a phone. Confirm both fail and ordinary session creation still works.

### Controller operation

1. Compare Settings → Computers with `compozy computer list --json` on two Macs. Check each model against About This Mac.
2. Confirm the local ID matches the remote address that the other computer sees. Confirm the platform fallback for unknown models.
3. Change a remote session while List and Kanban are open. Confirm both views refresh without navigation.
4. Disconnect the stream. Check periodic reads during the outage and their end after reconnection.
5. Compare a person’s CLI prompt with a managed prompt. Follow RT-session-message-origin for the expected identities.

CI coverage: Verify `internal/hostmodel` and `use-session-catalog-streams.test.tsx`, Go integration `TestDaemonComputerAgentCLI` and E2E web `remote-computers.spec.ts`. Hardware identification needs real Macs.

1. Link a computer and add it to the controller. On the target, register a Git workspace with a changed file. Compare the file contents, Changes, and worktree records through the bridge and through the target's local API. Create and remove a worktree through the bridge and confirm the changes on the target.
2. Open a terminal on the target and print its working directory and three numbered lines. Disconnect the controller before the last two lines arrive. Reconnect using the last received output cursor. The live shell continues on the target and yields both intervening lines in order.
3. Give the controller and target different sign-in states for the same provider. Check that the controller's remote provider view shows the target's state. Run the provider's sign-in command in a terminal on the target.
4. Send a prompt through the bridge as a person. Verify the receiver records operator input.
   Compare the same action from a managed session as described in RT-session-message-origin.
5. Add a second linked computer to the first computer's controller. Confirm the first computer's local bridge can list sessions on the second computer. Try the same path from a remote connection to the first computer and verify `403 remote_bridge_not_transitive`.
6. Register the same Git origin with different workspace IDs. Enable load balancing. Set both preferences to Normal.
   - With both computers free, set this computer to Less often and leave the other at Normal.
     Check that the preview reports `preferred_computer` and explains the higher preference. Restore Normal on this computer.
   - Set the local limit to 1 and the remote limit to 2. Read `GET /api/host/resources` on both.
   - Run `compozy computer placement --workspace <name>`. Confirm `local_available` and no reservation.
   - Start a local turn. Preview and create with Auto. Confirm the remote workspace and `local_full` with 1 of 1.
   - Repeat with the same key after the load changes. Confirm the same session ID and original reason.
   - Fill both computers. Confirm `all_full` and normal local admission. Check that a named destination still works.
   - Free a local slot and use battery power. Confirm `no_other_computer` and normal local admission without a reservation.
   - Reconnect this computer to power. Set it to Manual only. Free a remote slot. Confirm `local_unavailable` and the remote destination.
   - Restore Normal and fill the local slot. Create a new worktree with Auto. Compare the starting commit with the default branch of origin.
   - Disconnect origin. Confirm a warning and the last fetched commit. Check the reason in both languages.
7. Turn off local execution after adding a remote computer. Try creating a local session, Loop run, and automation run. Each returns `local_execution_disabled`, and the existing local session list still includes its prior records. Set all linked computers to Manual only and verify that the Auto preview returns `no_eligible_computer`.
8. From a permitted agent session, forward `compozy__session_create` to the target project and check `_meta.computer_id`. Create a User session on the target, then forward `compozy__session_list` with only `computer` and compare the result to the target's User list. Repeat the create call from a session denied the tool, then from the allowed session after narrowing the controller device to `files:read`. Confirm the source refusal and the target's `remote_scope_denied` respectively.
9. List sessions through the controller bridge as a local operator on HTTP and UDS. Repeat as an app token and as an identified agent caller. Confirm both refusals happen at the controller.
10. Keep a bridged terminal stream open across credential renewal. Enroll another device on the account while the terminal is running. Confirm new output arrives over the original stream and the target persists the command in its journal.

11. Open Sessions in the controller and select **All computers**. Confirm that List and Kanban show the target under **Separate**. Compare counts with the target's catalog and facets using the same scope and population filters.
12. On a linked Pro host, enable the hosted route. With valid edge TLS, verify `compozy remote status --json` reports `ready`, the assigned HTTPS URL serves the app, and the controller can connect over Cloud. In a fixture where the public edge refuses TLS while the connector is connected, expect `retrying` with a TLS diagnosis on the host and `hosted_route_tls_failed` on the controller when Cloud is the only route. Restore TLS and confirm the same hostname becomes ready.

13. Open **Settings → Computers** on a signed-in, unlinked computer. Turn on **Remote access**.
    Verify the switch turns on and `compozy remote status --json` reports a computer ID.
    Turn remote access off and on. Verify the ID stays the same.
14. In a signed-out fixture with the sign-in gate off, turn on **Remote access**.
    Verify that Settings displays a code and a verification link.
    Complete verification in the browser. Confirm **Remote access** turns on in Settings.
    Repeat with a new unlinked fixture and select **Cancel**.
    Before you request another code, confirm that Cloud rejects the cancelled code.
    Repeat by closing Settings. Confirm that Cloud rejects that code, too.
    Drop the sign-in event stream during browser verification. Delay the daemon's link completion.
    Restore the stream. Confirm the app resumes the matching link and **Remote access** turns on.
    Repeat with an expired code and stalled status reads. Confirm the timeout appears and permits a new attempt.
15. Return one 503 for the Cloud computer list. Verify the next read succeeds and the banner stays hidden.
    Return 503 for both the read and retry. Verify the banner appears.
    Restore Cloud access and select **Try again**. Verify the banner clears and offers no **Status** link.

16. In a release-gated fixture, expire the account session before the remote link request reaches the daemon.
    Confirm that the app opens sign-in. Sign in to the same account.
    Fail the first account status read after sign-in. Let the retry succeed.
    Confirm that the app returns to Settings → Computers with **Remote access** on.
17. With remote access off, unlink this computer from another device.
    Before scheduled revalidation, turn on **Remote access**.
    Confirm the daemon clears the old link and Settings links the computer again.
18. In a narrow **Settings → Computers** pane, expand routes and then **Permissions** with the keyboard.
    Confirm full addresses, identity warnings, grant states and the device scope note remain readable.
    Repeat in RTL. In one column, states align at the end. In two or three columns, they sit beside their own labels.
19. Open **Run on** with Auto resolved and a plan-limited computer in the list.
    Verify the resolved name and selected checkmark. Focus **Upgrade** and press Enter.
    Confirm the upgrade action starts and the execution target stays unchanged.

20. On the target, stop the agent runtime of an idle session. Make its next start take more than 6 seconds.
    Send a prompt to that session from the controller. Confirm the controller accepts the prompt and the turn starts.
    Drop one bridged response stream while the tunnel stays open. Confirm `computer_request_failed` and a connected computer.
    Close the tunnel during a bridged request. Confirm `computer_offline`.

21. Limit the network between the controller and the target to 1 Mbit/s. Through the controller, attach a file of 8 MB to a session.
    Check that the upload continues after 30 seconds and that the target stores the complete file.
    Stop the network during a second upload. Check that the request ends about 30 seconds after the last byte.
22. Read a transcript of more than 1 MB through `/c/{computer_id}` with `Accept-Encoding: gzip`.
    Check for `Content-Encoding: gzip` and the same JSON as on the target. Repeat without the header and check for plain JSON.
    Check that session streams continue to show each event at once.
    In a hosted test distribution, make the first read of a versioned script fail. Restore access.
    Repeat the gzip request without restarting the daemon. Verify the decoded script and a subsequent cached response.
23. On the target, open an attachment that contains HTML with a script. Open its `/c/{computer_id}` URL on the controller.
    Check that the script does not run and that `Set-Cookie`, `Location` and `Access-Control-*` headers are absent.
    Make a fixture target answer with a redirect. Check that the controller returns `computer_request_failed`.
    Check that images, video, audio, PDF previews and extension panels of the target continue to load.
24. On the target, turn on remote access and stop the daemon. Start another program on the port of `remote.listener`.
    Start the daemon. Check that it runs and that a local session answers a prompt.
    Check that `compozy remote status` and **Settings → Computers** give the reason in English and in Portuguese.
    Check that `compozy remote status --json` returns `diagnosis.code` as `remote_port_in_use`.
    Stop the other program. Check that remote access starts without a restart and that the reason disappears.
    Repeat with a locked credential store and check for `remote_key_store_unavailable`. Not walked.
25. Copy the home folder of a linked computer to a second computer without its credential store entries.
    Start the daemon there. Check for `remote_keys_missing` and working local sessions.
    Block Compozy Cloud and run `compozy remote link`. Check that the command fails and that the reason stays.
    Restore Compozy Cloud. Turn **Remote access** off and on. Check that this computer gets a new ID.
    Check that the first computer keeps its ID and its connections. Not walked.
26. Set `remote.direct.enabled` to `true` and keep a bridged stream open. Change the network of the target.
    Check that the new addresses appear in `compozy remote status --json` within about one minute.
    Check that the controller learns the new addresses and that a connection that still works stays open. Not walked.
27. Hold the answers of the target for 3 seconds during one health check. Check that the bridged stream continues.
    Then stop the network of the target. Check that the controller reports the loss within 10 seconds.
    Keep the network off for 5 minutes. Check that the attempts become less frequent, up to one each minute.
    Restore the network. Check that the computer connects again without **Retry now**. Not walked.
28. On a linked Pro host, block the download of the hosted route connector, then its start, then port 7844.
    Check that `cloud_route.diagnosis_code` names each cause and that Settings shows it in both languages.
    Check that the daemon log has one line for each change of the route state and no credential. Not walked.
29. On the controller, record `compozy config get defaults.agent`. Run `compozy config set defaults.agent other --computer devbox`.
    Confirm exit code 2, `flag_not_applicable` and no change in the configuration of either computer.
    Repeat with `config show`, `whoami`, `version`, `open` and `vault key migrate`.
    Run `compozy skill list --computer devbox` from a folder that devbox does not know. Confirm the list shows the skills of devbox.
    Run `compozy skill list --computer wrong-name`. Confirm `computer_not_found` and no local skill in the output.
    Stop the local daemon and run `compozy extension list --computer devbox`. Confirm an error and no local extension.

Walk the Sessions view with E2E-003. Walk the terminal and provider views with E2E-004.
The controller's protocol 1 floor includes the session catalog filters and the five board counts.
Walk incompatible protocol ranges in `RT-sessions-by-computer-states`.

For a reproducible laptop and VM walkthrough, use the [Remote Computers seed](../../../scripts/demo-seed/README.md#record-remote-computers).
Start the indexer on Cloud VM. Publish a guide while viewing Laptop, then inspect the updated report on the VM.
Move the Sidecar session with its uncommitted prefix-search change. Confirm the command returns the same guide on the destination.
30. Open **Settings → Computers → Load balancing** with one connected and one offline computer. Turn it on.
    Confirm each connected row shows its agents and limit, and the offline row shows its last contact and no limit.
    Set **Automatic limit** of this computer to 1. Enter 101 and confirm that the field shows the range and saves nothing.
    Clear the field and confirm that the calculated limit returns. Set it to 1 again.
    Give this device no `settings:write` permission on the linked computer. Confirm that its limit is read-only.
    Keep one agent of this computer in a turn. Open **New session** and select **Auto**.
    Confirm that the panel shows "This computer is at its automatic limit (1 of 1 agents)." and the other computer as **Chosen**.
    Start the session. Confirm that **Session details** names the computer that made the choice in **Runs here because**,
    for example "office-mac was at its automatic limit (1 of 1 agents)."
    Switch languages and confirm that the panel and the details use the new language.
31. Use a linked computer without one project of this computer, and set it to **Manual only**. Open its details.
    Confirm that **Projects** in the **Status** tab lists only the projects that it does not have.
    Confirm that a project without an origin shows "No origin" and no action.
    Remove the Git access of the target to that origin. Select **Add project** and confirm the Git message and **Try again**.
    Restore the access and select **Try again**. Close the details during the clone and open them again.
    Confirm that the row still shows "Adding project…", then the folder, each missing item, and "Auto does not use this computer."
    Set the computer to **Normal** and use a second project that it does not have. In **New session**, select **Auto**.
    Select **Add project** on the "Project not found" row. Confirm that the row changes to its new state after the clone.
    Remove `files:write` from this device on the target. Confirm that **Projects** and the action in Auto are absent.
    Disconnect the computer and confirm that **Projects** is absent.

### Small panes and hosted phone

- Narrow Settings to 360 px. Expand device permissions and inspect a remote computer with a long
  route. Reach Status, Routes, Permissions, Providers and any Update tab by keyboard. Check the
  warning indicators, scope labels and host load reading without changing permissions.
- On a phone, check the wrong account and approval screens with a long hostname. Match the browser
  fingerprint against the desktop. Open the switcher, then check long session titles, pending
  reasons and a multiline command in Approvals. Verify the entire command before deciding.
- In the synthetic approval fixture, compare pending, submitting and empty states. Verify the
  session and terminal navigation targets and the selected terminal announcement. Resize to a
  short landscape viewport and check that retry actions remain reachable.

### Remote state and slow responses

- Open a remote session, Browser and terminal. Restart the controller daemon. Check that each window retains its computer and project.
- Leave a session wait pending for more than six seconds. Complete the turn. Check for the final state.
- Repeat with a slow tool and a transcript read. Cancel an active request and verify that the caller stops waiting.
- Enable automatic direct access with Docker and a VPN active. Verify that the VPN appears and the container bridge does not.
- On Windows, connect through an external Hyper-V switch. Confirm that direct discovery lists the LAN address.
  Check that it omits the WSL, Default Switch, `nat` and `DockerNAT` addresses.

- Give the controller only `sessions:operate`. Choose another agent in the composer, cancel, then use **Continue** with that agent.
  Confirm that the target creates the new session and still refuses the agent management APIs.
- In **Settings → Computers**, give one desktop both Browser permissions. Change a different permission. Confirm the two grants remain.
  Switch languages. Confirm the permission names, descriptions and load balancing priorities use the new language.
  Turn off browser control only. Confirm that viewing still works. Verify that mobile devices only show the sessions permission.
- Open an empty computer list. Confirm there is one **Add computer** action and it opens the dialog.

### Live streams across releases

1. Connect a computer that runs the previous release. Open a session and its panel in a second profile.
2. Send a message. Confirm the transcript and panel update without a reload after the WebSocket upgrade fails.
3. Confirm that Loop events, worktree events and extension logs continue over SSE where available.
4. Repeat with the current release. Confirm that a stream which opened as a WebSocket reconnects as a WebSocket.
5. Revoke access. Confirm that the controller stops the stream and shows the access request.
6. Interrupt the initial WebSocket upgrade. Keep SSE healthy for 90 seconds. Verify that the app keeps one SSE connection.
7. Disconnect SSE. Verify that the app retries WebSocket and resumes the durable stream from the last event ID.
8. Repeat with an older computer. Check that each hosted attempt uses a fresh ticket and SSE resumes after another rejected upgrade.

### Open sessions during a restart

1. Open a session and its panel on a linked computer through the controller.
2. Restart the target daemon. Before the operator routes are ready, inspect a session request.
3. Expect HTTP 503 with `code: daemon_starting`, `retryable: true` and `Retry-After: 2`.
4. Confirm that the window stays open and the panel does not mark the session as deleted.
5. After startup, send a message on the target. Check that the controller shows it without a page reload.
6. Repeat with an older target that returns plain HTTP 404 during startup. Expect the same recovery.
7. Delete the test session on the target. Check that the controller receives HTTP 404 with `code: session_not_found`.
8. Confirm that the controller reports the missing session and stops presence requests.

## Permission switches (2026-12-30)

1. In **Settings → Computers**, turn on two permissions of one computer, one right after the other.
   Both switches move at once and both stay on after the reread.
2. Repeat with a device that can open this computer.
3. Make the second change fail. Its switch goes back, the first one stays on, and a message gives the
   reason.

Automated owner: `-computers-settings-page.test.tsx`. Not walked.

## Evidence and limits — 2027-01-01

The computer distribution baseline (`qa/s0-link-walk.md`) used v0.8.23 on two connected Macs.
Both computers listed each other. A managed user session had Full access.
This walk did not cover a one-way link, an always-on session or the new distribution features.

- Agent reach, step 1 remains untested. CLI and system model identifiers agreed. The walk did not compare Settings with About This Mac.
- Agent reach, step 2 passed for known models. Each computer's local ID matched its remote identity. Neither model needed the fallback.
- Terminal step 2, connected only. After 60 seconds, a read from cursor 40 returned lines 2 and 3 at cursor 44.
  A complete read returned lines 1, 2 and 3. The walk did not disconnect the controller.
- The walk did not cover the operator bridge in step 9, gzip in step 22 or automatic placement.
