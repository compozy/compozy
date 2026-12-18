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

Before revoking access, open a signed-in desktop tab and resize it below 1024 px. Check that the phone view loads. In a fresh tab, block the phone module request and repeat the resize. The error screen must offer **Retry**. On the admin installation, open Settings → Account. Check the signed-in email and inspect the `data-device-id` attribute on the browser's row. Unblock the request and select **Retry**. Verify the document reloads into the phone view. Reopen Settings → Account on the admin installation and confirm the same email and browser device ID, with no additional browser device.

E2E-006 uses one signed-in hosted tab. It blocks the first phone module request and checks that **Retry** reloads the document and restores the seeded session list. The controller must show the fixture account and exactly one browser device with the same ID before and after recovery. The test repeats a successful resize from a fresh desktop document, checks the live transcript and phone reload, then revokes that device. The hosted tab must show the removal screen within three seconds of the successful revoke response. The combined two-origin walk in step 8 remains pending.

E2E-007 revokes the second signed-in CLI device from Settings → Account. Its `compozy computer status testhost --json` must show `device_revoked` within three seconds of the revoke response.

Walk this scenario after integrating the host, controller, and hosted browser UI. `IT-072` checks transcript SSE and terminal WebSocket closure on one hosted origin. `IT-077` checks catalog SSE closure and `403 device_revoked` on both hosted origins for one browser device. Record timestamps and redacted event IDs in the QA report.
