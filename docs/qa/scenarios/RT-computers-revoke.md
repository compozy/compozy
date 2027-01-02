---
id: RT-computers-revoke
area: RT
title: Revoke or narrow a Remote Computers device
persona: Iris
journey: J-operate-remote-computers
expected: A device loses remote authorization after revocation or scope narrowing, including when its computer reconnects to a different Compozy Cloud replica.
entry_points: Settings → Account → Devices; remote session and terminal streams; Compozy Cloud control link
qa_status: pending
---

1. Use two signed-in installations and one linked computer. Run `compozy remote devices list --json` on the host before and after connecting from the second installation. Confirm that the device appears when its first remote session opens and that `last_seen_at` shows the host's connection time. Open a remote terminal from the second installation.
2. From a trusted admin device, remove the second device's terminal scope for the linked computer. On the host, use `compozy remote devices scopes <device> --set sessions:operate`. The terminal stream closes within two seconds with code `4503`. A fresh session can list sessions. Through the bridge, the terminal catalog returns `403 remote_scope_denied` with `details.scope` set to `terminal:operate`.
3. Disconnect the computer from Compozy Cloud and revoke the second device. Reconnect the computer through a different cloud replica. Confirm it reconciles the new snapshot before accepting a lease and the revoked device cannot obtain a new grant.
4. Repeat with the computer left disconnected. Check that existing remote streams close when the last lease expires. Repeat with a 2.3-second delay in a host session read at expiry. Confirm the terminal receives `4402` within two seconds of expiry. After the read, confirm that the host revoked the stored session. On the controller, check that `compozy computer status <name> --json` reports `needs_attention` with diagnosis step `cloud`. Local work continues.
5. Turn off remote access with `compozy remote disable`. Check that the descriptor port refuses connections and the computer is still linked. Enable access, then run `compozy remote unlink` on the signed-in host. Check that its listeners close and its directory entry disappears.
6. Add the linked computer on two controllers with a working direct route and SSH forward. Keep a session stream open. Block the direct address and check that `compozy computer status <name> --json` reports the SSH route within ten seconds. Reconnect the stream through `/c/{id}` with its last event ID and check the transcript for gaps.
7. With Pro on the linked computer, enable the hosted route and remove direct and SSH reachability. Check that the controller uses `cloud` and can list the host's sessions. Block the host's outbound port 7844 and verify the connector diagnosis and recovery. Turn off the hosted route and confirm that its hostname disappears from the account directory.
8. On two linked Pro computers, enable the hosted route and sign in from the same browser profile at both addresses. Open a session stream and a terminal on the first computer and a session stream on the second. Revoke the browser device from an approved account admin installation. Within two seconds of revocation, check that both session streams disconnect and the terminal WebSocket closes with code `4503`. Record the `EventSource` error time for each SSE stream. Only the WebSocket reports a close code. Both pages must show **This device was removed from your account** within three seconds of revocation without a reload.
9. Link a fresh host over SSH without adding a sign-in session on that host. From a trusted admin device, narrow another device's scopes, revoke it, and enable device approval through the bridge. Read back the new policy locally. Confirm both link lifecycle methods return `404 route_not_remote` through the bridge.
10. Drop a successful mint report from the control link. Restart the host and reconnect it through another Cloud replica. Confirm Cloud recovers the mint timestamp and the host waits for a lease newer than the last sequence it accepted.
11. Sign in on the CompozyOS phone app with the same account. In **Settings → Account → Devices**, confirm that the phone shows as "Phone" with its model and has no admin control. Run `compozy remote devices scopes <phone> --set terminal:operate` and confirm `scope_not_allowed_for_device_kind`. Then walk `ET-mobile-revocation-bounds`. A phone uses the 60-second and 5-minute bounds, not the lease bound in step 4. Not walked.
12. In **Settings → Computers**, open the details of a connected computer. **Connection check** shows "All 4 checks passed" without a time. Turn the computer off and open its details again. The section says that the computer is turned off and shows no check. Turn it on: while it connects, the four steps have no result. Repeat in Portuguese. Not walked.
13. Block writes to the host database for some seconds while two signed-in computers send requests and terminal input. Check that both continue during the block. Narrow the scopes of one device after the block and check that its next request obeys the new scopes. Not walked.
14. Over the direct route, open 17 tunnel connections at the same time from one address and never sign in. Check that the last one receives `429 remote_tunnel_limit` and that the others close after about 70 seconds. Then send more than 60 invalid grants in one minute from that address. Check that a new connection receives `429 remote_tunnel_limit`. Check that a computer that is already signed in from the same address keeps its session stream, and that a new sign-in works after one minute. Not walked.

Before revoking access, open a signed-in desktop tab and resize it below 1024 px. Check that the phone view loads. In a fresh tab, block the phone module request and repeat the resize. The error screen must offer **Retry**. On the admin installation, open Settings → Account. Check the signed-in email and inspect the `data-device-id` attribute on the browser's row. Unblock the request and select **Retry**. Verify the document reloads into the phone view. Reopen Settings → Account on the admin installation and confirm the same email and browser device ID, with no additional browser device.

E2E-006 uses one signed-in hosted tab. It blocks the first phone module request and checks that **Retry** reloads the document and restores the seeded session list. The controller must show the fixture account and exactly one browser device with the same ID before and after recovery. The test repeats a successful resize from a fresh desktop document, checks the live transcript and phone reload, then revokes that device. The hosted tab must show the removal screen within three seconds of the successful revoke response. The combined two-origin walk in step 8 remains pending.

E2E-007 revokes the second signed-in CLI device from Settings → Account. Its `compozy computer status testhost --json` must show `device_revoked` within three seconds of the revoke response.

Walk this scenario after integrating the host, controller, and hosted browser UI. `IT-072` checks transcript SSE and terminal WebSocket closure on one hosted origin. `IT-077` checks catalog SSE closure and `403 device_revoked` on both hosted origins for one browser device. Record timestamps and redacted event IDs in the QA report.

## Agent ownership after computer removal

1. Move an agent from A to B. Disconnect B after confirmation and before activation.
2. Select **Restore here** on A. Check that Cloud identifies B as the linked owner.
3. Remove B from the account. Restore on A twice. Check that the second request returns the same generation.
4. Reconnect B. Check that its earlier generation cannot activate.
5. Repeat with A offline before confirmation. Remove A. Restore the prepared copy on B.
6. Interrupt Cloud access on B. Check that the agent continues without a lease.

## Cancellation before the first reservation

1. Move a new agent from A to B. Disconnect B after the import, before A receives the receipt.
2. Keep B offline so that the abort fails. Check that A resumes only after Cloud records `released`.
3. Remove A from the account. Reconnect B. Check that B discards the import and cannot restore the agent.
4. Repeat with another agent. Remove B after A receives the receipt but before Cloud reserves the generation.
5. Check that A resumes with its original schedules. Restart A. Check that A does not repeat the reservation.

## New link after cancellation

1. Cancel the first move from A to B before reservation. Wait for B to discard the import.
2. Unlink A. Link the same installation to the same account. Check that A has a new computer ID.
3. Start the move again. Cancel after B prepares the import. Restart both computers.
4. Check that only A runs the agent and its original jobs. Check that B cannot restore either canceled import.
5. Complete a new move. Restart both computers. Only B must run the agent.
6. Unlink B and link it again. Try to move the agent from B to A.
7. Expect `move_superseded` and “Another computer owns this agent.” A new link cannot replace a confirmed owner.
8. With another agent, unlink A after B prepares the import and before Cloud receives the reservation.
9. Link A again. Cancel the move. Restart both computers. Check that only A runs the agent.
10. Repeat without canceling. Check that the restart releases the preparation and B discards the import.
11. Try an older Cloud without preflight. Expect `move_unsupported_version` before either computer pauses.
